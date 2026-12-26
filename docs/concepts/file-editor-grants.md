---
type: Concept
title: UI File Access — Whole Machine, Agent Scope Separate
description: UI file browser, editor and SQLite browser read and write any absolute path on the browsed machine with no grant; only the AI agent is limited to project roots and extra_allowed_paths.
resource: internal/server/handler_files.go, internal/server/handler_file_grants.go, internal/server/handler_db.go, internal/server/handler_open.go, internal/server/handler_config.go, internal/agent/permissions.go, internal/server/server.go, web/src/hooks/useEditorTabs.ts, web/src/components/Files/editorTabsPersistence.ts
tags:
  - security
  - file-access
  - server
  - editor
  - agent-scope
timestamp: 2026-12-24T18:33:49Z
---
# UI File Access — Whole Machine, Agent Scope Separate

**Decision (2026-12-25, user):** the UI file browser and viewer have full
filesystem access on the machine they browse, local or a saved SSH/WSL host.
There is no grant prompt. Only the **AI agent** is limited to the project roots
and `extra_allowed_paths`. Full entry:
[`.decisions/log.md`](../../.decisions/log.md), "2026-12-25 UI file browser has
full filesystem access; only the AI stays confined".

This replaces the earlier per-request editor grant design. No file needs a grant
to open, so the grant prompt, the "closed LFI-shaped hole" rule and the
grant-gated scope split are gone.

## What the UI reaches

These endpoints accept any absolute path: content, raw, access, stat, media
token, save, open (including `mode: "reveal"`), tree, search, the file-system
actions, and the SQLite `/api/db/*` routes. They still refuse:

- a `..` component in the raw value (`containsDotDot`);
- a relative path that escapes its `project_root`. With no `project_root`, a
  relative path resolves against the server's work directory;
- a remote host with no saved project.

Writes: an absolute path outside `project_root` is saved in its own parent
directory (`writeScopeRoot`). The write then checks containment against the
symlink-resolved target. A stale `expected_hash` is 409.

Mutations keep their guards: `.git` paths, deleting or renaming a root,
`expected_hash` conflicts, and `dbWriteGuard` on SQLite writes.

`~` is expanded by the server that owns `$HOME` (`projects.ExpandHome` in
`resolveEditorFilePath`, `internal/server/handler_files.go`). No grant is needed
for the expanded path.

The Files tree browses the folder named by `GET /api/files/tree?root=`
(`fileTreeBrowseRoot`). Node paths are relative to that `root`. A broader anchor
makes them start with `..`, which every read refuses, so the anchor must be the
folder the tab browses.

## UI root list

`POST` and `DELETE /api/files/grant` and `GET /api/files/grants` add folders to
the Files tab's root list. A file is never opened through it. Its parent folder
is recorded, so the file's siblings are reachable too. `canonicalGrantRoot`
resolves symlinks first. The list lives in memory per server process
(`fileGrantStore`, `internal/server/handler_file_grants.go`).

The "Open folder…" dialog (`openFolderGrant` in
`web/src/components/Files/FileTree.tsx`) and `openFolderPath` in
`web/src/hooks/useEditorTabs.ts` call it, then switch the tree root. Files open
in place with no grant.

## Agent scope (unchanged)

The agent's allowed roots are `allowedProjectRoots()` plus the **session
project's** `extra_allowed_paths` from `.ocode/settings.json` (per project, not
global). Global `ocodeconfig.json` `extra_allowed_paths` entries are legacy and
ignored; they are dropped on the next global config write. The UI root list is
not in them. An agent file read or write outside those roots asks for
permission. Browsing or opening files in the UI never widens that scope. Only
the Extra Dirs section and Settings edit `extra_allowed_paths`.

- **Extra Dirs.** The chat sidebar's Extra Dirs section and Settings → Paths &
  Uploads call `GET/PUT /api/config/ocode/paths`, `POST
  /api/config/ocode/paths/extra` (`HandleAddExtraDir`) and `DELETE
  /api/config/ocode/paths/extra?path=` (`HandleRemoveExtraDir`) with the active
  project (`?project=` or `?session_id=`; an unknown project or session is a
  400). Add accepts only absolute or `~` paths; a relative root would resolve
  against the server cwd, which is `/` for the desktop app. Duplicates are
  judged by normalized path (`sameExtraRoot`). Each route reads/writes only
  that project's `.ocode/settings.json` (`LoadProjectExtraAllowedPaths`,
  `Add/Remove/SaveProjectExtraAllowedPaths` under the settings file lock) and
  refreshes only that project's live agents (`refreshProjectExtraAllowedPaths`).
  A new agent loads its project list in `PermissionManager.SetWorkDir` and
  carries it into tool confinement through `WithExtraAllowedRoots`; the
  process-global tool allowlist is no longer populated from config. A remote
  host on an older binary has no such project scoping and needs an update. See
  [sidebar Extra Dirs](../gotchas/sidebar-extra-dirs-whole-list-put-erases-roots.md)
  and [remote config sync](../gotchas/remote-config-sync-clobbers-extra-allowed-paths.md).
- **Agent loopback guard.** Bash, webfetch and browser-navigate calls by the
  agent that target loopback `/api/files`, `/api/fs` or `/api/db` always ask
  (`localAPIEscalation`, `isPermissionAPIPath`, `internal/agent/permissions.go`).
  Not covered: an interpreter script that makes the HTTP call itself, MCP tools,
  and a page's own script.
- **Images.** The server embeds `@image` references with no permission check
  (`internal/agent/images.go`), so an image outside the project is never sent as
  context. `outsideReferenceBlocked` in
  `web/src/components/Files/editorTabsPersistence.ts` enforces it. Any other
  outside text path may still be sent as a checked `@path` reference, which the
  agent reads through its normal permission prompt.

## Search and writes

- **Search ignore files.** For a `?path=` search, the ignore files load from the
  project root that contains the request (`fileTreeRootFor`, then `ignoreRoot`
  in `parseSearchParams` and `searchFiles`, `internal/server/handler_files.go`),
  even when the anchor is a subfolder inside it. The root `.gitignore` still
  applies.
- **Writes stay strict on symlinks.** `HandleSaveFileContent` and
  `HandleSaveFileRaw` resolve the target's parent through symlinks and re-check
  containment against the resolved root. `HandleSaveFileRaw` also refuses a
  symlinked final component.

## Other guards

- **Cross-site writes.** `isCrossSiteWrite` (`internal/server/server.go`, called
  from `corsMiddleware`) refuses a non-GET `/api/` request with
  `Sec-Fetch-Site: cross-site` unless its origin is allowed.
- **No login, no limit.** A server with no login lets anyone who can reach it
  read and write any file. This is accepted.

## Verification

Unit tests only; not live-verified. `internal/server/handler_file_grants_test.go`
holds the `TestFileGrant_*` cases. `TestFileGrant_DoesNotWidenAgentScope` pins the
agent-scope split, `TestFileGrant_TraversalStillRefused` covers `..`, and
`TestFileGrant_TreeAnchorsToGrantNestedInSymlinkedProject` covers the tree anchor.

## See also

- [Office add-in path presets](office-addin-path-presets.md): the Settings-side
  project-scoped writer of `extra_allowed_paths`, the agent-scope list.
