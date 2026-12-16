---
type: Concept
title: Velo project snapshots
description: Opt-in per-project velo support in ocode.app. A per-user toggle (never the repo) starts one supervised `velo watch` on a project root and stops it on disable. Covers the storage path, binary resolution, the velo install on remote connect, chat awareness, the strict read-only bash allowlist and its self-escalation guards, scanner hygiene, and the failure states.
tags:
  - velo
  - snapshots
  - permissions
  - remote
timestamp: 2026-12-12T18:19:19Z
---
# Velo project snapshots

Velo is a content-addressed directory snapshotter. `velo watch --root R` scans
`R` and stores changed bytes in `R/.velo`; `status`, `list`, `log`, `show`,
`diff`, `cat` and `hash` read that history, and `restore` copies a previous
version back.

ocode ships it **off by default**. A project property, not a global switch,
starts it.

## Enable and disable

- Right-click a project in the sidebar → `Enable Velo watch` / `Disable Velo watch`.
  The menu fetches the status once on open; it never polls every project.
- Settings → Files & Data → `Velo` edits the same entry and shows the live state.
  While the state is `starting` the form shows a spinner, keeps Save disabled, and
  re-reads the status every 1.5s until the state leaves `starting` (the only
  polling; a hint appears after 10s). A `error` message is shown in red.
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

## Failure states

`disabled` (no entry), `starting`, `running`, `external` (lock held by another
watcher), `error` (binary missing, spawn failed, crash). A crash is reported,
not restarted in a loop; the next toggle, session open or server restart
retries. Boot reconcile restores enabled local projects from saved projects and
persisted session roots; the local server never starts a watcher for a remote
root. Server shutdown stops every watcher this process started.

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
