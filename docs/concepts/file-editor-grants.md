---
type: Concept
title: File Editor Grants — Out-of-Project Access
description: The editor/preview opens files outside the active project through per-request, in-memory grants separated from the agent's file scope; records the LFI-shaped hole the scope split fixed, the three grant entry points (including the ⌘P picker's lexically decided "Outside this project" row), and the tree-anchor rule that the Files tree is anchored to a nested grant rather than a broader saved root.
resource: internal/server/handler_file_grants.go, internal/server/handler_files.go, internal/server/handler_open.go, internal/server/handler_config.go, web/src/lib/outOfProjectFiles.ts, web/src/components/Layout/CoworkSidebar.tsx
tags:
  - security
  - file-access
  - server
  - editor
  - agent-scope
  - grants
timestamp: 2026-12-09T05:17:09Z
---
# File Editor Grants — Out-of-Project Access

The web/desktop **file editor** and **preview** can open a file at an absolute
path *outside* the active project (`~/Downloads/notes.md`, a sibling repo,
`/etc/hosts`). Such a path is **granted** first, and a grant is deliberately a
different thing from every other allowlist this server keeps.

## Three separate allowlists — do not merge them

| List | Consulted by | Lifetime |
|---|---|---|
| `allowedProjectRoots()` | sessions, terminal cwd, file tree/content, `/init`, sysperm | saved `projects.json` (local entries only) |
| `cfg.Ocode.ExtraAllowedPaths` | the file surfaces **and the agent's tool scope** | global config, persistent |
| **editor grants** (`fileGrantStore`) | the file editor/preview surfaces, plus the include-in-context `@path` reference for a checked granted text file (see the 2026-12-04 decision) | in-memory, per server process |

`handler.go:385` carries the field; `handler_file_grants.go:44` defines the
store; `handler_file_grants.go:151` lazily creates it.

### Why grants are NOT `extra_allowed_paths`

`extra_allowed_paths` is written through
`applyExtraAllowedPathsToRuntime` (`internal/server/handler_slash_parity.go:564`) →
`tool.SetPersistentExtraAllowedPaths` (`internal/tool/file.go:117`) →
`tool.PersistentExtraAllowedRoots()` (`internal/tool/file.go:1609`) →
`PermissionManager.AllowedRoots()`. Temporary path-confinement leases are not on
this chain: `AllowedRoots()` never sees them, only the tool layer's
`tool.ExtraAllowedRoots()` does. Adding a path
there so the **editor** can open a file would also stop the **agent** from
asking permission for that path — a silent widening of the agent's read/write
scope. A grant never widens the agent's allowed roots (`internal/tool`). The
only agent-facing effect is the checked `@path` reference in the decision below,
which the agent reads through its normal permission prompt.

`TestFileGrant_DoesNotWidenAgentScope` pins this: after a grant, the path is in
`fileAccessRoots()` but absent from `dbRoots()` and `pathWithinAllowedRoots`.

### Lifetime

Grants are **in-memory and per server process** — they die on restart, so the
user re-grants. A persisted grant would be a standing capability the user did
not ask for; the intent is "open *this* file", not "open this directory
forever". Do not move them into config without re-opening the agent-scope
question.

## The sidebar edits `extra_allowed_paths`, not grants

The chat sidebar's Extra Dirs section (`web/src/components/Layout/CoworkSidebar.tsx`)
edits `extra_allowed_paths`, the agent-scope list in the table above. It does not
create or revoke editor grants. It uses two single-root routes, not the Settings
form's whole-list PUT (see [the gotcha](../gotchas/sidebar-extra-dirs-whole-list-put-erases-roots.md)):

- `POST /api/config/ocode/paths/extra`, body `{"path"}`, is `HandleAddExtraDir`
  (`internal/server/handler_config.go:2115`). Only absolute or `~` paths are
  accepted; anything else is a 400, because a relative root would resolve against
  the server cwd, which is `/` for the Finder-launched desktop app. The stored value
  is the trimmed input as typed. Duplicates are judged by normalized path
  (`sameExtraRoot`, `handler_config.go:2184`, built on `tool.NormalizeRootPath`),
  inside the locked write, so a root another writer saved under another spelling is
  not stored twice. The write is `config.AddExtraAllowedPathGlobal`
  (`ocodeconfig.go:5475`).
- `DELETE /api/config/ocode/paths/extra?path=…` is `HandleRemoveExtraDir`
  (`handler_config.go:2156`). `config.RemoveExtraAllowedPath` (`ocodeconfig.go:5490`)
  removes every entry for the same root (normalized, as above) from the **project**
  `.ocode/settings.json` first, then from the **global** config. Both are needed:
  `LoadOcodeConfig` merges the project file into the runtime list, so a root removed
  from only one file comes back on the next load. The project file goes first, so a
  malformed file fails before anything changes, and a failure after it leaves the root
  listed for a retry. Other keys in `settings.json` are kept.

Both handlers call `applyExtraAllowedPathsToRuntime` with the full effective list
(`tool.SetPersistentExtraAllowedPaths`, a full replace), so the permission scope and
the file tools see the change without a restart. Both return
`{"extra_allowed_paths": …}`. The web client is `addExtraAllowedPath` and
`removeExtraAllowedPath` (`web/src/api/client.ts:2384-2390`). Both take the
session host, so a remote (SSH/WSL) project writes the remote host's config. A
remote host still running an older binary has no such routes and returns 404, so
add and remove fail loudly until the host is restarted onto the new binary. See
[Remote config sync clobbers `extra_allowed_paths`](../gotchas/remote-config-sync-clobbers-extra-allowed-paths.md),
"Rollout caveat".

## Decision: agent scope stays separate (2026-12-04)

Current rule: a granted file is read by the LLM by path, through the normal
permission prompt. The agent's allowed roots are unchanged, so grants never
widen them. This section supersedes the earlier wording "grants never reach the
agent": a checked granted file now reaches the chat as a path reference. The
allowed-roots split still holds. Full entries:
[`.decisions/log.md`](../../.decisions/log.md), "2026-12-04 Editor file grants:
do not reach the agent's file scope" (allowed roots) and "2026-12-04 Checked
granted files: the LLM may read them" (read by path). The per-session agent
grant (read and write, host-bound for remote) stays unimplemented.

What the rule means:

- **Read by path, no content injection.** A granted tab shows the
  include-in-context checkbox. When checked, its absolute path is sent to the
  active chat session as an `@path` text reference, and the LLM reads the file
  with its own read tool. The server never injects file content. Text files are
  sent as path references only. The client builds the reference in
  `bucketContextPaths` (`web/src/components/Files/editorTabsPersistence.ts`) and
  App.tsx passes it through `contextFilePathsByProject`.
- **Permission still applies.** A read of a granted path outside the agent's
  roots asks for permission (`tool.read.out_of_scope`, `internal/agent/permissions.go`).
  Nothing is read prompt-free because of a grant.
- **Granted images are excluded.** `contextToggleHidden`
  (`editorTabsPersistence.ts`) hides the checkbox on a granted image, and
  `bucketContextPaths` skips it. The extension set mirrors `imageExtensions` in
  `internal/agent/images.go`. The server embeds `@image` references with no
  permission check (`IsImageFile` in `internal/agent/images.go`, called from
  `internal/agent/client.go`), so an image path must never be sent.
- **Not granted.** Write access, prompt-free reads and granted images are out of
  scope. Revisit only if the user asks for one of them.
- **Open-folder scope.** The Files tab's "Open folder…" root-selector item
  (`web/src/components/Files/FileTree.tsx`, dialog in `OpenFolderDialog.tsx`)
  grants any absolute folder to the editor. That grant is not bounded by the
  agent's accessible-files list. The agent's list is a separate scope and can
  hold any path.
- **Checkbox on other tabs.** `editorTabBarItems` in `App.tsx` sets
  `hideContextToggle` through `contextToggleHidden`: a non-granted tab of another
  project hides it, and so does a granted image. `EditorTabBar.tsx` honours the
  flag.
- **The pin.** `TestFileGrant_DoesNotWidenAgentScope`
  (`internal/server/handler_file_grants_test.go`) pins the allowed-roots split
  (see "Why grants are NOT `extra_allowed_paths`" above). It still holds. If it
  must change, the allowed-roots decision is being reversed, not refactored.

## Endpoints

Registered in `Server.registerRoutes()` (`server.go:530-532`), all behind `authMiddleware`:

- `POST /api/files/grant` — body `{"path": "..."}` → `{"root","path","granted","roots"}`.
  `path` is the requested file spelled under the canonical `root` (symlinks resolved;
  the root itself when the path named a directory) via `canonicalGrantFile`, so the web
  can place it relative to the root.
- `DELETE /api/files/grant` — revokes
- `GET /api/files/grants` — lists

`canonicalGrantRoot` (`handler_file_grants.go:61`) makes the granted root
**symlink-resolved**, and a path naming a **file** grants its **parent
directory** (so sibling files in that directory are reachable). Handlers:
`HandleGrantFilePath` (`:164`), `canonicalGrantFile` (`:197`, the `path` the grant
response returns), `HandleRevokeFilePath` (`:215`), `HandleListFileGrants` (`:236`).

### Access probe (`GET /api/files/access`)

`GET /api/files/access?path=…&project_root=…&host=…` (route at `server.go:522`;
`Server.handleFileAccess` calls `Handler.HandleFileAccess`, `handler_files.go:1424`)
answers one question: would the editor serve this path? It is **containment
only**. A local path runs the same resolver as the raw endpoint
(`resolveEditorFilePath`, `handler_files.go:1077`), so it honors the same grants. A
remote path (`host=`) runs `remoteRawContainment` (`handler_remote_files.go:741`),
the helper `remoteFileRaw` also uses. The response is `200 {"ok":true}`, or `400`
with the resolver's message. The probe never stats, reads or type-checks the file.

It exists because preview-only kinds (image, pdf, office, media) skip the content
fetch, so the tab must ask the server before it appears. `HEAD` on
`/api/files/raw` is not used: refusals are 400 bodies, and `HEAD` has no body. The
client is `api.checkFileAccess` (`web/src/api/client.ts`), wrapped by
`isOutsideProjectRoot` (`web/src/components/Preview/outsideRootAccess.ts`), which
returns true only for an outside-root refusal.

## One resolver, two scopes

`resolveProjectFilePath` (`handler_files.go:1066`) delegates to
`resolveProjectFilePathScoped` (`:1081`) with a `filePathScope`
(`handler_files.go:1028`):

- **`scopeProjectRoots`** — the SQLite browser. `resolveDBPath`
  (`handler_db.go:91`) keeps its OWN unconditional `pathWithinAllowedRoots`
  (`handler_db.go:50`) check and must **not** accept grants: the DB surface gains
  write capability later, so its blast radius is different.
- **`scopeEditorRoots`** — `resolveEditorFilePath` (`handler_files.go:1077`), used
  by `HandleFileContent` (`:1235`), `HandleFileRaw` (`:1357`),
  `HandleSaveFileContent` (via `writeScopeRoot`, `:1180`) and
  `HandleMediaToken` (`:1591`). `resolveOpenPath` shares the rules
  (`handler_open.go:96`, `:121`).

`grantedRootFor` (`:1135`) is the only way a request may name a directory outside
every project root. `fileAccessRoots` (`:1154`) = project roots + extra allowed
paths + grants; `pathWithinAnyFileRoot` (`:1223`) checks resolved **or** lexical
containment (the Files tab browses symlinked folders).

`HandleFileRaw` used to carry an **inline duplicate** of the containment logic;
it now calls the shared resolver, so the two cannot drift.

## The closed LFI-shaped hole

Before the scope split, an **absolute path with no `project_root`** was returned
verbatim with **no containment check at all** on `GET /api/files/content` and
`GET /api/files/raw` — a file outside every root read back 200. The web always
sent a `project_root`, so the UI never hit it, but the endpoint was reachable.
`scopeEditorRoots` now confines that case
(`handler_files.go:1223` → `pathWithinAnyFileRoot`). Do not restore the old
early return.

## Read vs write asymmetry

Reads accept resolved **or lexical** containment so a symlinked folder inside the
project stays browsable. Writes stay strict: `writeScopeRoot` picks the most
specific containing root, then the save path resolves the target's **parent**
symlinks and re-checks containment against the real root. `expected_hash`
conflicts still 409. A `..` component in the **raw** request value is rejected in
every scope (`containsDotDot`, checked before `Join`/`Clean`, because
`link/../escape` collapses lexically but the OS resolves `..` after following
`link`).

## Tree and search, but not the secret surface

`fileTreeRootForEditor` (`handler_files.go:858`) is the anchor for the tree and
search. It starts from `fileTreeRootFor` (the project and extra roots), adds the
grants, and can return a grant in place of the project root (rule below). It is
used by `HandleFileTree` and `parseSearchParams` (`handler_files.go:429`).
`resolveSecretPath` deliberately keeps plain `fileTreeRootFor`: encrypting or
decrypting a directory is a far stronger action than browsing it.

## Tree anchor: the browsed root, not a broader saved root

`HandleFileTree` anchors every node's `path` to the root it returns. The tree
request carries only `?path=`, and the web joins each node's `path` onto its
active root (`treePathForRequest`, `web/src/components/Files/FileTree.tsx`). So
the anchor must be the root the Files tab is browsing. A broader anchor makes
node paths relative to the wrong root: they start with `..`, and every read
refuses them (`containsDotDot` in `resolveProjectFilePathScoped`;
`resolveOpenPath` after a lexical clean, when the joined path lies outside the
root).

The field case: an editor grant `/private/tmp/…/look` and a saved project `/tmp`
(a symlink to `/private/tmp` on macOS). `fileTreeRootFor` matched the saved root
first, by resolved containment, so the grant was never consulted. Nodes were
anchored to `/tmp` while the walk base was `/private/tmp/…`, so `filepath.Rel`
produced `../private/tmp/…`. Opening or previewing a file, and Open in Finder,
then failed with `path is outside the project root`. The desktop log showed
`[open] rejected path "…/look/../private/tmp/…/phone_06_land_a.png"`.

The rule: `fileTreeRootForEditor` returns the most specific containing grant when
there is no project or extra-root match, or when the grant lexically contains
the requested root and sits inside the matched root
(`containedLexical(root, best) && containedIn(best, dir)`, `handler_files.go:982`).
The lexical condition keeps a request spelled through the project's own symlink
form (`/tmp/sub`) anchored to the project. The rule is about anchor identity,
not symlinks: a broader anchor gives wrong relative paths even without one. File
search uses the same function.

Known limit: a grant that resolves to exactly the same directory as a saved root
spelled through a symlink is still anchored by whichever form the request used.
No report of this yet.

**Ignore files come from the containing project root.** For a `?path=` search, `parseSearchParams` (`internal/server/handler_files.go:429`) records the project root that contains the request as `ignoreRoot`. It takes that root before a granted subfolder narrows the anchor (`handler_files.go:474-478`). `searchFiles` (`handler_files.go:586`) loads the ignore files from that root and matches each path relative to it. A search whose anchor a grant narrowed to a subfolder therefore still honours the root `.gitignore`.

Known open issue, not fixed: `?path=web` does not scope the walk to the `web` subfolder. The walk starts at the anchor (`_ = filepath.WalkDir(anchor, ...)`, `handler_files.go:612`), and for a `?path=` request that anchor is the root `fileTreeRootForEditor` returns, not the requested subfolder.

Pinned by `TestFileGrant_TreeAnchorsToGrantNestedInSymlinkedProject`
(`internal/server/handler_file_grants_test.go:394`), which failed with
`"path":"../real/sub/a.png"` under the old rule.

## Web contract

`web/src/lib/outOfProjectFiles.ts` owns the client half:

- `isOutsideRootError` recognises the server's containment refusals so the UI can
  offer a grant instead of failing silently — which requires
  `useEditorTabs.fetchFileContent` to throw the server's `{"error": ...}` body,
  not a generic "Failed to load file".
- `relativeToRoot` enforces the separator boundary. The granted root becomes the
  tab's `projectRoot` and the file is opened **relative to it**, so every later
  read (editor content, preview viewers, media token) is anchored without special
  cases. A bare `slice(root.length)` would turn `root=/a/b` + `/a/bc/d` into
  `c/d`. It normalises `.`/`..` lexically (a path escaping the root returns
  `null`), accepts mixed `/` and `\` for Windows-style paths, folds case only for
  Windows drive/UNC roots (POSIX stays case-sensitive), and keeps `/` and `C:\`
  as real roots (the remainder is relative to them).
- `openOutsideProject` computes that relative path from the server's `path` and
  `root` (both canonical), never from the typed path, and there is **no fallback**
  to the absolute path. A `null` from `relativeToRoot` throws
  `Cannot open <typed>: it is not inside the granted folder <root>.`, which
  `App.tsx` surfaces through `reportActionErrorMessage`.
- `OpenPathDialog` is where a typed path is granted, and it now has three entry
  points: the Files-tab header button, a chat file link whose absolute path the
  server refused (pre-filled), and the ⌘P picker's **"Outside this project"** row
  (seeded with the typed path).
- The picker row is decided **lexically** by `outsideProjectPath` in
  `FilePicker.tsx`, never from a stat: `GET /api/files/stat` answers
  `exists:false` both for a path that is missing and for one outside the project
  root, so a stat-driven affordance could never appear for an outside path. An
  absolute path *inside* the project is never listed twice. A pasted **folder**
  takes the same grant and ends as an `ocode:open-folder` root switch (see
  "Opening a folder" below), not an editor tab. Test:
  `web/src/components/Files/FilePicker.grantRow.test.tsx`.

Remote (SSH/WSL) grants route through `remoteApiBase(host)`, so they land in the
**remote** server's own grant list.

## Opening a folder (directory grant)

A path that names a **directory** (rather than a file) is also grantable: `canonicalGrantRoot`
returns the directory itself and `canonicalGrantFile` returns the root, so the grant's relative
path is `.`. The client treats such a grant as a successful "open folder": no editor tab is
created, the granted directory is added to the Files tab's root selector (via
`/api/files/grants`), and the tree switches its active root to it. The agent's allowed
roots are unaffected. A folder grant creates no editor tab, so it has no include-in-context
checkbox and sends nothing to the chat.

## Outside-root paths reach the grant prompt from every surface (2026-11-03)

Every surface that opens a file asks the server before it shows the file. Only an
outside-root refusal becomes a grant offer; any other failure keeps the surface's
own error. Preview-only kinds (`PREVIEW_ONLY_KINDS`: pdf, docx, pptx, excel, image,
audio, video) and legacy `.doc`/`.ppt` skip the `/api/files/content` fetch, which is
the only containment check a text file gets before its tab exists. So each surface
probes the access route first:

- **Files tab.** `useEditorTabs` `handleOpenFile`'s preview-only branch calls
  `api.checkFileAccess`. On any failure it releases the open claim, logs, and
  returns `false`. `App.tsx`'s `openFileAndShow` then calls
  `requestOpenOutsideProject(path)`, but only for an absolute path opened with
  `fallbackQuickOpen` (chat file links). Other callers get no offer. The branch
  returns `false` for every probe failure, not only containment refusals, so an
  absolute path that failed for another reason also reaches the grant dialog. Test: `web/src/hooks/useEditorTabs.outsideProject.test.ts`.
- **Sidebar `PreviewHost` and the session's top-strip preview tab (`PreviewTabPage.tsx`).**
  Both probe the selected doc of any kind with `isOutsideProjectRoot`. On an
  outside-root refusal they show `OutsideRootGrantPrompt`
  (`web/src/components/Preview/OutsideRootGrantPrompt.tsx`) instead of the viewer.
- **Clicking the prompt's button is the confirmation.** It calls
  `api.grantFilePath`, then the pane re-anchors the doc to the granted root
  (`anchorForGrant`, `web/src/lib/outOfProjectFiles.ts`). Nothing is granted
  automatically.
- **Relative outside paths.** The prompt names the file's absolute path.
  `resolveAgainstRoot` resolves the request against the anchor root first, and the
  grant is made with that absolute path.
- **`grantedFrom`.** A granted sidebar doc records the root it was granted from.
  `docBelongsHere` accepts a doc whose `grantedFrom` matches the pane's root, so a
  granted doc survives a remount with the granted root.
- **Restore is silent.** A restored sidebar doc whose probe is outside-root is
  cleared with no prompt on page load. Restored editor tabs that fail the access
  check are dropped quietly by the restore effect in `useEditorTabs.ts`.

Known gaps (5a and 5b are tracked in `TODO.md`):

- If the sidebar panel unmounts while its probe is in flight, the activation is
  still consumed once. An inside-project result is saved to the session's sidebar
  state and restored on the next mount. An outside-root result is dropped, because
  the grant prompt needs a mounted panel; the file must be opened again.
- The remote branch of `HandleFileAccess` has no direct test. It shares
  `remoteRawContainment` with `remoteFileRaw`.
- Grants are in-memory, so after a server restart a granted tab or sidebar doc is
  dropped on reload and must be re-granted.

The lexical-check gaps from the earlier round (symlinked spellings such as
`/var` vs `/private/var`, and no check when `projectRoot` is undefined) are closed
by the server probe.

## Home-directory `~` links

A chat link to `~/...` opens through the same editor path as any out-of-project
file (`MarkdownLink` → `openFile` → the Files tab). The browser cannot read
`$HOME`, so the server expands the `~`:

- `resolveProjectFilePathScoped` expands it with `projects.ExpandHome` **before**
  the containment checks. An expanded path outside every project root is still
  refused (`path is outside the project root`), so a `~` link needs an editor
  grant exactly like any other absolute out-of-project path.
- `canonicalGrantRoot` and `canonicalGrantFile` expand it too. Before this,
  `filepath.Abs` resolved `~/x` against the server's cwd, so the grant step
  pointed at the wrong directory.
- `resolveOpenPath` (OS-app open and reveal) does **not** expand `~`. The desktop
  open-external bridge stays http(s)-only, so local files never reach the OS
  browser through it.

Pinned by `TestFileGrant_HomeTildePathExpandsThenContained`
(`internal/server/handler_file_grants_test.go`). Why other link shapes stay
no-op: [chat file links silent no-op](../gotchas/chat-file-links-silent-noop.md).

Prose auto-linkification is a separate path from an authored `[x](~/...)` href:
[the prose auto-linkifier](../gotchas/chat-file-links-silent-noop.md#prose-auto-links-vs-markdown-hrefs).

## Verification

`internal/server/handler_file_grants_test.go` (the `TestFileGrant_*` cases:
read/save outside, sibling file, containment after revoke, traversal, save
cannot escape, list, tree root, the symlinked tree anchor above,
absolute-path-without-root scoping, agent-scope separation),
`web/src/lib/outOfProjectFiles.test.ts`,
`web/src/hooks/useEditorTabs.outsideProject.test.ts`,
`web/src/components/Files/OpenPathDialog.test.tsx`. Live-verified against a
running server: refuse → grant → read → save → traversal still 400 → revoke →
refuse.

## See also

- [Office add-in path presets](office-addin-path-presets.md) — the Settings-side
  consumer of `extra_allowed_paths` (the list this page deliberately keeps
  separate from editor grants), including the save-time macOS access request.
