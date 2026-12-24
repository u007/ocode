---
type: Concept
title: Velo project snapshots
description: Opt-in per-project velo support in ocode.app. A per-user toggle (never the repo) starts one supervised `velo watch` on a project root and stops it on disable. Covers the storage path, binary resolution, the velo install on remote connect, chat awareness, the strict read-only bash allowlist and its self-escalation guards, scanner hygiene, failure states, and the file version history tab/API with its restore safety invariants.
tags:
  - velo
  - snapshots
  - permissions
  - remote
timestamp: 2026-12-24T06:25:00Z
---
# Velo project snapshots

Velo is a content-addressed directory snapshotter. `velo watch --root R` scans
`R` and stores changed bytes in `R/.velo`; `status`, `list`, `log`, `show`,
`diff`, `cat` and `hash` read that history, and `restore` copies a previous
version back.

ocode never runs `velo init`: `velo watch --root R` creates the store and takes
the first snapshot itself on start (`velo init` would only add the
`.veloconf.conf` template).

ocode ships it **off by default**. A project property, not a global switch,
starts it.

## Enable and disable

- Right-click a project in the sidebar → `Enable Velo watch` / `Disable Velo watch`.
  The menu fetches the status once on open; it never polls every project.
- Settings → Files & Data → `Velo` edits the same entry and shows the live state.
  While the state is `starting` or `initializing`, the form shows a spinner and
  re-reads the status every 1.5s until initialization ends. `initializing` means
  the watcher is starting or has not yet reported its first snapshot (`GET
  /api/velo/status` exposes it as `initializing`). Save stays disabled while
  `starting`; a slow-start hint appears after 10s. A `error` message is shown in
  red.
- The chat StatusBar (bottom of the chat session) shows a small spinner and
  `velo initializing` for the active session's project while its watcher is
  `starting` or `initializing`. It polls every 1.5s only during initialization
  and re-reads when a toggle dispatches the `ocode:velo-changed` window event.
- Enabling starts exactly one supervised `velo watch` for that root. Disabling
  terminates the watcher ocode started. `.velo` and the `.gitignore` line stay:
  disabling never deletes history.
- Enable is asynchronous. The config save is synchronous and is the only thing
  `PUT /api/velo` can fail on (HTTP 500). The spawn runs in the background, so the
  response carries `state: starting`. A spawn failure (missing binary, crash at
  start) shows as `state: error` with a `message` in `GET /api/velo/status`, not as
  an HTTP error. Disable waits for the watcher to exit, bounded by the request.
- A user-owned `velo watch` that already holds the store lock is reported
  `external`; ocode starts no duplicate and never kills it.

## Storage

`<GlobalDataDir>/velo.json`, keyed by canonical project root:

`{"projects": {"/abs/root": {"enabled": true, "binary": ""}}}`

- It is **per user**, never `<project>/.ocode/settings.json`. A cloned repo
  cannot enable a watcher or supply a binary.
- Writes are a locked load-modify-write. An entry that is disabled with no
  binary override is deleted.
- `binary` is an optional absolute override; empty means automatic.

## Binary resolution

First match wins: the override → `velo` on `PATH` → a `velo` sibling of the
running ocode binary (how a remote host finds `~/.ocode/bin/<ver>/velo`) → the
desktop-bundled `remote-binaries/<version>/velo-<os>-<arch>` (`.exe` on
Windows). Paths are symlink-resolved. The version is recorded, never gated on.

`velo gitignore --root <root>` runs on enable and every start. It is
idempotent and no-ops when the store is outside the root. The line is never
removed on disable.

## Remote projects

A remote project is a full ocode server on the host, so that server owns the
watcher locally.

The velo binary is installed when the host connects, not when a project is
enabled. Both connect paths call `EnsureVelo`: the CLI connect
(`internal/remote/connect.go`) and the web/desktop connect
(`RemoteWorkspace.ensureBinary` in `internal/remote/workspace.go`). If the host
has no system `velo`, the local client uploads the bundled artifact to
`~/.ocode/bin/<version>/velo`, activates it, and verifies `velo version`. A host
with a system velo is left untouched. An install failure is logged and does not
fail the connect; the remote server then has no binary to resolve, so enable
reports the missing-binary error.

The remote server is detached, so the watcher survives a local disconnect.

An older remote server without the velo endpoint answers 404. The sidebar
status read and the sidebar enable/disable update both show "Restart the host to
enable Velo". The Settings Velo form still shows the raw error.

## Chat awareness

At session build, an enabled local project adds a `Velo:` section to `<env>`:
what velo is, the absolute binary and store, and the probe commands spelled
with that absolute path (the allowlist requires it). A mid-session toggle calls
`SetVeloContext` and queues a one-shot user-role `[ocode:velo]` notice, so the
next prompt reflects the new state; the notice covers enable and disable and is
never persisted. Only Step's model request consumes it; compaction and the TUI
pre-send path leave it pending. `.velo` keeps copies of `.env`, `.env.*` and deleted files,
and disabling does not remove them; the prompt and the UI say so.

## Read-only allowlist and guards

Read-only velo commands may skip the permission ask only when all hold: the
project is enabled; the binary is the exact symlink-resolved velo path; the real
binary is outside every agent-writable root (project, temp, extra allowed roots,
sandbox writable roots); one simple command with a strict per-rune allowlist
(no quotes, `$`, `~`, `\`, braces, globs, separators, control chars); a verb in
`status|list|log|show|diff|cat|hash|verify`; only read-only flags with no
value-slot smuggling; and every path/`--file`/`snap:path` argument inside the
root. An explicit `/ban` prefix and `permissions.tools.bash = deny` win.

Sensitive paths always ask. Every positional, `--file` value and the path half
of a `snap:path` ref is checked with `redact.IsSensitiveFile`, the predicate the
read-tool masking uses (`.env`, `.env.*`, `*.pem`, `*.key`, `id_*` keys,
`*credentials*`, `secrets.*`, `.npmrc`, `auth.json`, and so on). A match falls to
the normal ask, so `cat <snap>:.env` is never silently auto-allowed. The check is
deliberately broader than the agent's own list (for example `.env.example` also
asks); a narrower list here would drift from the masking predicate.

The decision path never executes the binary: it uses the path-only resolver.
`<GlobalDataDir>/velo.json` is a self-escalation surface: bash writes and
`write`/`edit`/`multiedit`/`multi_file_edit`/`replace_lines`/`delete`/
`apply_patch`/`format`/`imagegen`/`audiogen`/`videogen` (`output_path`) all Ask, with `~` and `:line` spellings normalized the
same way the tools normalize them.

## Scanner hygiene

`.velo` is hard-excluded from the Files tree and file search (even with
`show_hidden`), both grep fallback walkers, `rgrep`'s argv, the Changes bash
walk, `md_discovery`, the repo overview and the secret scanner. A snapshot
write must not appear as a source change.

## File version history

- Right-click a file in the Files tree (tree or columns view) → `History` opens a
  read-only tab. The item appears only when the browsed root is the active
  project and its Velo watcher is enabled; status is re-read on root change and
  whenever a context menu opens (so a right-click already in flight when Velo is
  enabled shows the item on the next open; there are no retries).
- The tab (`VeloHistoryTab.tsx`) lists snapshots that touched the file, newest
  first, 50 per page with `Load more versions`, with Added/Modified/Deleted/
  Renamed status and tags. Selecting one compares that snapshot's copy of the
  file with the current working file: `GET /api/velo/file-diff` returns
  server-side deterministic line hunks (go-diff line mode, `DiffTimeout = 0`,
  3 context lines; files over 2 MiB or 4000 lines report `too_large` and only
  whole-file restore is offered; binary reports `binary`). Pagination dedupes
  snapshot ids on append and tracks the server offset separately, so a new
  snapshot arriving between pages cannot duplicate rows or keys.
- A `Previous change` toggle compares the previous row in this file's own
  history (never the project's previous snapshot, which may not touch the file)
  with the selected version, showing what that version itself changed. It is
  read-only: restore controls are disabled and the response carries
  `against=<previousSnapshot>` with the against snapshot as the hunk old side
  and the selected snapshot as the new side. The oldest loaded row has no
  predecessor, so the toggle is disabled (with a "Load more versions" hint when
  another page exists); switching from previous mode to a row without a
  predecessor falls back to Compare with current.
- `Restore file` replaces the whole working file with the snapshot's copy;
  `Restore chunk` replaces the current lines in that hunk's change region with
  the snapshot side's lines. Both go through a confirmation dialog, refresh the
  diff/list after success, and reload matching clean editor tabs immediately;
  dirty editor tabs keep their buffer and get the existing external-change
  warning (a warning is shown before restoring too).
- Endpoints (behind `authMiddleware`; remote projects proxy to the host's own
  server; `/api/velo/*` stays Ask-guarded for agents):
  `GET /api/velo/file-history?project=&path=&skip=&limit=` (a disabled project
  returns `enabled:false` with empty versions),
  `GET /api/velo/file-diff?project=&path=&snapshot=&against=` (`against` defaults
  to `current`; a snapshot id compares that earlier version with `snapshot`),
  `POST /api/velo/restore`, `POST /api/velo/restore-chunk`. An older remote host
  answering 404 gets an "update and restart it" hint in the tab.
- Safety invariants (`internal/velowatch/history.go`): list/diff use
  `velo log`/`velo show`; the snapshot must contain an exact file entry (velo
  restore matches paths by prefix, so a directory path cannot widen a restore).
  Writes reject `..`, symlink final components and symlinked parents escaping
  the root, and hold `saveLockFor(realTarget)`. Both restores require
  `current_hash` (sha256 of raw working bytes, `"missing"` when absent) → 409 on
  mismatch; missing snapshot/file → 404; disabled → 409. Before writing,
  `velo once` snapshots the pre-restore state and the newest snapshot's copy is
  hash-verified to equal the current bytes; a file velo skipped
  (ignored/binary/oversize) or changed during the snapshot is refused rather
  than overwritten, and the hash is re-checked after the snapshot and before
  writing. The per-file `saveLockFor` lock only serializes ocode editor saves:
  a terminal or agent tool write can still land in the tiny window between the
  final hash re-check and the write. Chunk restore also requires the requested
  range to match a freshly recomputed hunk, and preserves CRLF, a missing final
  newline and file mode via atomic temp+rename. The pre-restore snapshot keeps
  overwritten content recoverable in history.
- Tab behavior: kind `velo-history` has its own host/project-qualified id
  (`velo-history-<scope>::<path>`) so it coexists with the file tab; it is
  persisted with `kind` and restored without fetching; never saved
  (`saveEditorTab` is a no-op), never attaches to chat context, is skipped by
  the external-change poll and editor-tabs sync, stays open when the file is
  deleted (so a deleted file can still be restored), and renames with a
  kind-aware id.

## Failure states

`disabled` (no entry), `starting`, `running`, `external` (lock held by another
watcher), `error` (binary missing, spawn failed, crash). A crash is reported,
not restarted in a loop; the next toggle, session open or server restart
retries. Boot reconcile restores enabled local projects from saved projects and
persisted session roots; the local server never starts a watcher for a remote
root. Server shutdown stops every watcher this process started.
`initializing: true` is an observation flag, not a state: it is set while
`starting` and while a freshly launched watcher has not yet emitted its first
snapshot line (a root that already had `.velo/LAST` or `.veloconf.conf` at
launch starts as `running`, not `initializing`).

## Limits

- A boot reconcile racing shutdown can attempt `Ensure` on a closed supervisor;
  the child is killed and the failure logged.
- A compaction between a toggle and the next user turn can consume the one-shot
  notice (the durable `<env>` state stays correct).
- Linux/Windows desktop installers do not yet stage the velo payload; those
  builds resolve a system or sibling velo only.
- Remote Windows is not provisioned today (`DetectPlatform` accepts only
  linux/darwin); a Windows remote would need the `.exe` name threaded through
  the remote install path.
- `~/www/velo` has no `LICENSE`; confirm one before shipping a bundle.
