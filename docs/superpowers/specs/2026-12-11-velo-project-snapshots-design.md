---
type: Design
title: Velo project snapshots (design)
description: Opt-in per-project velo support for ocode.app. A per-user toggle starts one supervised `velo watch` on a project root and stops it on disable; velo is bundled for macOS, Linux and Windows and for remote SSH hosts, with a system install preferred. Covers per-user settings (never the repo), binary resolution, the supervisor, the HTTP API, remote upload, chat awareness, the strict read-only bash allowlist, self-escalation guards, scanner hygiene, and the test plan.
tags:
  - design-spec
  - velo
  - snapshots
  - remote
  - security
timestamp: 2026-12-11T13:58:56Z
status: approved
---
# Velo project snapshots — design

**Date:** 2026-12-11
**Status:** Approved 2026-12-11; implementation plan at
`docs/superpowers/plans/2026-12-11-velo-project-snapshots/`
**Scope:** Ship `velo` with ocode.app on macOS, Linux and Windows. Add a
per-project, off-by-default toggle. Enabling a project starts one supervised
`velo watch` on that project root; disabling terminates it. The watcher uses a
system-installed velo when present, otherwise a bundled binary. It works for
local and remote SSH projects. The chat learns that velo is enabled and can
read previous copies through it.

## Summary

Velo is a content-addressed directory snapshotter. `velo watch --root R` scans
`R` on a poll interval and stores changed bytes in `R/.velo`. The store keeps
history that `status`, `list`, `log`, `show`, `diff`, `cat` and `hash` can read.
`restore` copies a previous version back.

ocode already has every mechanism this feature needs: a small per-user settings
file with a one-member patch, a server that owns per-project processes, a
versioned bundled-artifact path for remote hosts, a stable `<env>` prompt block,
and a bash permission layer. The design reuses each one instead of adding a
parallel system.

## Goals

- Bundle velo with the desktop app and its remote binaries; build for macOS,
  Linux and Windows.
- Keep the feature off by default. The absent setting means no watcher.
- One watcher per enabled project root. Enable starts it. Disable terminates
  it. A server restart reconciles the setting back to that state.
- Use a system `velo` when present; fall back to the bundled artifact.
- Add `/.velo/` to the project `.gitignore` when missing, on enable and on
  every start.
- Work for remote SSH projects through the remote ocode server.
- Tell the model that velo is enabled, what it does, and how to read history.
- Auto-allow only velo's read-only subcommands, and only for the resolved
  binary path.

## Non-goals

- No velo history UI in v1. A `Velo` sub-tab in the Changes panel is phase 2.
- No `restore`, `tag`, `push`, `pull`, `gc`, `prune`, `migrate` or `init` in
  the auto-allow list, and no UI for them.
- No global master switch. The toggle is per project.
- No editing of `.veloconf.conf` from ocode. Velo owns its own config.
- No deletion of `.velo` on disable. History survives.
- No TUI command in v1. `/velo on|off|status` is phase 2.

## Current behaviour (evidence)

Velo source lives at `~/www/velo` (module `velo`, Go 1.27, deps
`fsnotify`/`x-sys`/`x-term`, no cgo).

- `velo watch` calls `Store.Ensure()` itself, so it creates `<dest>` (default
  `<root>/.velo`). It then takes a non-blocking advisory lock on
  `<dest>/.lock`. A second watcher on the same store fails on that lock
  (`internal/velo/watch.go`, `AcquireLock`).
- SIGINT and SIGTERM stop the watcher after the current pass. A second signal
  exits immediately (`cmd/velo/main.go`, `installStopHandler`).
- `velo gitignore --root R` appends `/.velo/` only when no equivalent line is
  present. It treats `.velo`, `/.velo/` and `.velo/` as present. It creates
  `.gitignore` when absent and does nothing when the store sits outside the
  root (`addStoreToGitignore`).
- Read-only subcommands: `status`, `list`, `log`, `show`, `diff`, `cat`,
  `hash`, `verify`. Mutating subcommands: `watch`, `once`, `init`, `restore`,
  `tag`, `gc`, `prune`, `migrate`, `push`, `pull`, `gitignore`.
- `~/www/velo` has no `LICENSE` file.

ocode surfaces this design builds on:

- Per-user state: `paths.GlobalDataDir()` is the server's data root.
  `internal/config/skill_prefs.go` shows the one-member load-modify-write and
  file-lock pattern to copy for a small JSON settings file.
- Project-root resolution and scope validation for a write endpoint:
  `internal/server/handler_skills.go` (`skillPrefsRoot`), plus
  `Handler.allowedProjectRoots`.
- Agent build: `internal/server/agent_session.go` (`buildAgentSession`,
  `browserToolFor`, `ag.SetProjectHost`).
- Remote artifacts: `internal/remote/provision.go` (`prepareLocalBuild`,
  `bundledRemoteArtifact`, `uploadArtifact`, `ActivateAndVerify`,
  `RemoteBinaryPath`). Bundled artifacts live in
  `bin/remote-binaries/<version>/` and in the app's
  `Contents/Resources/remote-binaries/<version>/`.
- The remote server is launched detached with `nohup` and stays running after
  a disconnect (`internal/remote/serve.go`, `internal/remote/workspace.go`).
  The catch-all proxy `/api/remote/{host}/api/{rest...}` forwards new
  endpoints without a route change (`internal/server/server.go`).
- Packaging: `scripts/bundle-macos.sh` copies only the `ocode` and `htrcli`
  artifacts; `scripts/test-desktop-packaging.sh` asserts them. The `Makefile`
  builds `desktop-remote-binaries`.
- Prompt: the environment block is built in `internal/agent/prompt.go`.
  User-role tail injectors live in `internal/agent/delta_inject.go`. A
  one-shot `[ocode:event]` notice is spliced with `tryEnqueueInjection`
  (`internal/server/agent_session.go`).
- Permissions: the bash decision path classifies read-only commands and
  normalizes compound commands (`internal/agent/permissions.go`).
- Process lifecycle: `tool.StartSupervised` and `tool.ProcessSupervisor`
  (`internal/tool/process_supervisor.go`) set a process group, register,
  SIGTERM on Unix, hard-kill on Windows, wait a grace period, then force-kill.
  The TUI and the browser manager already use this path.

## Design

### 1. Per-user setting

The toggle and the binary override live in ocode's per-user data, not in the
project tree. A value committed to a cloned repo must never enable a watcher
or point `binary` at a checked-in executable.

Path: `<GlobalDataDir>/velo.json` on the server that owns the project.

```json
{ "projects": { "/abs/project/root": { "enabled": true, "binary": "" } } }
```

- `enabled` defaults to false when the entry is absent.
- `binary` is an optional absolute path. Empty means automatic resolution.
- The key is the canonical, home-expanded project root private to that server.
- Writes are load-modify-write under a cross-process lock, the same pattern as
  `internal/config/skill_prefs.go`, so the TUI, the web server and the desktop
  app cannot clobber each other.
- Local projects use the local data dir. Remote projects use the remote
  server's data dir on the host; the remote server is the source of truth.
- `.ocode/settings.json` is deliberately not used. A cloned repo must not be
  able to turn this on or supply a binary.
- Velo-native options stay in `.veloconf.conf`. ocode does not copy them.

### 2. Binary resolution

Order, first match wins:

1. `velo.binary` from the per-user setting.
2. `exec.LookPath("velo")` (the system-installed case).
3. The bundled artifact for this `GOOS`/`GOARCH` next to the executable
   (`remote-binaries/<version>/velo-<goos>-<goarch>` on desktop; the
   install-adjacent artifact for a CLI install).
4. Unavailable. Report the reason and do not start anything.

Rules:

- Execute the resolved absolute path with explicit `--root`.
- Never execute a `velo` found through the project's own PATH entry.
- Record `velo version` output in status. Do not gate start on the version.
- Resolve the real path (follow symlinks) before the trust check.
- If the real path sits under an agent-writable root (project root, temp dir,
  extra allowed root, sandbox writable root), the read-only auto-allow is off
  for that project (section 8). A user-set override outside every writable
  root may auto-allow.

### 3. Supervisor

New package `internal/velowatch`. It owns resolution, the process table and the
status state.

State machine per project root:

| State | Meaning |
|---|---|
| `disabled` | setting off; no process |
| `starting` | process launched, first output not yet seen |
| `running` | watch process alive |
| `external` | store lock held by a watcher ocode did not start |
| `error` | binary missing, spawn failed, or the process exited badly |

Start sequence: resolve the binary, run `velo gitignore --root <root>` under a
short timeout, then start `velo watch --root <root>`.

Process handling reuses the shared supervisor. Do not add a bare
`exec.Command`:

- Start with `tool.StartSupervised` on a dedicated `tool.ProcessSupervisor`
  instance (`GracePeriod` 15 s). Register a new `ProcessKindVelo` with a stable
  ID per project root and `ReplaceTerminal: true`.
- `velo version` and `velo gitignore` run through `exec.CommandContext` with a
  10 s timeout. The watcher itself is long-lived and is not context-bounded.
- Capture stdout and stderr into the debug log. Never inherit the terminal.
- The caller owns `Wait`; on exit it calls `MarkExited` or `MarkKilled`.
- On Unix the shared supervisor sends SIGTERM to the process group, waits the
  grace period, then sends SIGKILL. On Windows `terminateProcess` is a hard
  kill; velo's crash-safe writes make that acceptable there.
- `StartSupervised` starts the child in its own session, so a watcher can
  survive a hard ocode death. That case reports `external` on the next start
  and is never duplicated.

Ownership rules:

- One watcher per project root. A second enable is a no-op.
- A lock-held exit at spawn means `external`. Do not restart it and do not
  duplicate it.
- ocode terminates only watchers it started. Toggling off never kills a
  user-owned `velo watch`.
- Shutdown stops every supervised watcher through the shared supervisor.
- No automatic restart loop in v1. A crash sets `error` with the last log line.
  The next toggle, session open or server restart retries.

Reconciliation:

- On server boot, start every enabled project the server knows about: saved
  local projects, plus persisted session project roots.
- A session built for a disabled project starts nothing.
- A session built for an enabled project calls `Ensure`, which starts the
  watcher if it is not running.
- On the remote server, reconciliation uses its own saved projects and
  persisted sessions. The local server never starts a watcher for a remote
  root.

Multi-process ownership limit: every ocode process on the machine (TUI,
desktop-embedded server, `serve`) may reconcile the same entry. Only the
first process to start a project's watcher owns it. Another process reports
`external` and does not start a duplicate. If the owner exits, the watcher may
keep running (its own session) and remains `external`. v1 accepts this; a
pidfile-based adoption is a follow-up.

### 4. HTTP API

Local server routes, registered in `registerRoutes` behind the existing auth
wrapper:

- `GET /api/velo/status?project=<root>` returns enabled, state, binary,
  version, store path, last snapshot id and a message.
- `PUT /api/velo` accepts `{"project": "...", "enabled": bool,
  "binary": "..."}`. It validates the project against
  `allowedProjectRoots`, persists the per-user entry, starts or stops the
  watcher, and returns the status.

Constraints:

- Reject an empty or unlisted project. Never write to `/`.
- `project` is canonicalized and home-expanded first, the same way
  `skillPrefsRoot` does it.
- The handler must not hold `h.mu` across a spawn or a stop. The supervisor
  has its own lock.

Self-escalation guard:

- Treat `/api/velo*` as a permission-defining surface, like
  `/api/permissions*` and `/api/config/*`. A write asks in every mode when an
  agent makes it (bash `curl`, web fetch); the user's own web/desktop toggle
  click does not ask. The ask names the project and the binary path.
- Add `<GlobalDataDir>/velo.json` to the permission-defining file list so a
  direct write asks in every mode.
- Without this, an agent could point `binary` at a path it can write, then
  get that path auto-allowed (section 8).

Remote projects reuse the existing
`/api/remote/{host}/api/{rest...}` proxy. The remote server exposes the same
two endpoints and supervises the watcher on the host.

### 5. Remote flow

1. The UI sends `PUT /api/remote/{host}/api/velo` with the project root on the
   host and the requested state.
2. The remote server persists the entry in its own `<GlobalDataDir>/velo.json`
   on the host and runs the same supervisor.
3. Binary resolution on the host: the `velo.binary` setting, then
   `command -v velo`, then the uploaded artifact.
4. When the host has no system velo, the local client uploads
   `velo-<hostGOOS>-<hostGOARCH>` to `~/.ocode/bin/<version>/velo` using the
   existing `uploadArtifact` + `ActivateAndVerify` path. `DetectPlatform`
   supplies the host platform.
5. The local server does not start a watcher for a remote root.
6. An older remote server without the endpoint returns 404. The UI reports
   "restart the host to enable velo" and does not fall back to a local watcher.

The remote server is detached and survives a local disconnect, so the watcher
keeps running while the host's ocode server lives. A graceful remote server
stop stops its watchers. A hard kill can orphan one; it then reports
`external` and is never duplicated.

### 6. Packaging

- Velo repo: add a `LICENSE` file (MIT, pending user confirmation). Do not
  modify `~/www/velo` until the user confirms. Shipping needs a license.
- `Makefile`: add `VELO_ROOT ?= ../velo`. Build `velo-<os>-<arch>` for
  linux/amd64, linux/arm64, darwin/amd64, darwin/arm64 and windows/amd64 into
  `bin/remote-binaries/<version>/`. Make `desktop-app` depend on the target.
- `scripts/bundle-macos.sh`: add `velo` to both artifact loops (validation and
  copy).
- `scripts/test-desktop-packaging.sh`: require the `velo` artifact for every
  target.
- Windows and Linux desktop packaging: include the runtime-platform velo in
  the installer.
- A plain CLI install without the desktop bundle resolves a system velo, then
  an install-adjacent artifact, then reports unavailable.
- Verify a windows/amd64 cross-build first. Velo has a Windows lock
  implementation and fsnotify support, but this has not been exercised.
  windows/arm64 is out of scope.

### 7. Chat awareness

At agent build, when the project is enabled, add a `Velo:` section to the
`<env>` block. The agent receives the facts through a setter (for example
`SetVeloContext`), so the prompt stays a pure function of stable inputs. The
section states:

- velo is a content-addressed snapshot tool for this project;
- the absolute binary path and the `<root>/.velo` store;
- the read commands (`status`, `log --oneline`, `show <snap> [path]`,
  `diff [snap]`, `cat <snap>:<path>`);
- `restore` changes files and needs user confirmation;
- `.velo` keeps copies of `.env`, `.env.*` and deleted files. Disabling velo
  or deleting a file does not remove them. The section says so.

Mid-session toggle: set a one-shot pending notice. The next turn's user-role
tail injector emits `[ocode:velo]` with the facts for the NEW state and clears
the flag. It covers enable and disable, so the model never keeps believing
velo is on after the toggle goes off. Never system-role. Never dispatch a turn
on its own for the notice.

The model uses the existing `bash` tool. Section 8 removes the permission ask
for read-only velo commands.

### 8. Permission auto-allow

Add a narrow rule to the bash decision path. It allows a command only when all
of these hold:

- the project's velo is enabled;
- the command's binary is the exact resolved velo path (not a bare `velo` and
  not a PATH-relative name);
- the subcommand is one of `status`, `list`, `log`, `show`, `diff`, `cat`,
  `hash`, `verify`;
- the command is a single simple command. Every constituent of a compound
  command must pass the same test. Reuse the existing compound-command
  normalization;
- no redirecting flag is present: `--root`, `--dest`, `--config`, `--key` and
  `--rclone` always ask;
- every path argument (including `--file` and a `snap:path` ref) resolves
  inside the project root. A path outside it asks;
- any flag outside a small read-only allowlist (`--short`, `--oneline`,
  `--name-status`, `--since`, `--limit`, `--skip`, `--range`, `--hash`,
  `--file`) asks.

Everything else still asks: `watch`, `once`, `init`, `restore`, `tag`, `gc`,
`prune`, `migrate`, `push`, `pull`, `gitignore`, unknown subcommands, any
out-of-root path, and any binary under an agent-writable root.

The last rule is the trust boundary. Resolve the real path first (follow
symlinks). Auto-allow the bundled artifact, a PATH binary, or a user-set
override, provided the real path is outside the project root, temp dirs, extra
allowed roots and sandbox writable roots. A binary under any writable root
asks. This stops an agent from writing a fake `velo` there, pointing the
setting at it, and getting it auto-allowed, and a symlink cannot hide it. It
also stops `velo diff --dest /` and `velo status --root /` from reading
outside the project without a prompt.

### 9. UI

Primary toggle:

- `web/src/components/Layout/ProjectSidebar.tsx` project context menu gains a
  `Velo` submenu: `Enable watch`, `Disable watch`, `Status`.
- Opening the menu fetches the project's status (one request); the menu shows
  `Velo: running|external|error|disabled` and enables only the valid action.
- The menu action carries the project host for a remote project and calls the
  proxied endpoint.
- A persistent status badge on the project row is phase 2. It needs live data
  for every project, and a per-project poll is forbidden.

Configuration panel:

- New `VeloForm` under Settings → Files & Data → `Velo`.
- Fields: binary override (per selected project), enable toggle, live status.
- The panel reads and writes the same per-user entry. It does not keep a
  second copy. It warns that `.velo` stores copies of `.env` and deleted
  files, and that disabling velo does not remove them.

Polling:

- Status is fetched on menu open and on an interval only while the panel or a
  menu is visible. It never fans out over every project.

Phase 2: a `Velo` sub-tab in `web/src/components/Changes/ChangesPanel.tsx`
that lists snapshots and shows a diff. TUI `/velo on|off|status`.

### 10. Failure states

| Condition | Behaviour |
|---|---|
| binary missing | `error`, message with install/rebuild hint |
| store lock held | `external`, no duplicate, toggle-off leaves it |
| not a git repo | skip `.gitignore`; watcher still runs |
| store outside root | `velo gitignore` reports nothing to ignore |
| encryption key missing | velo exits; `error` with its message |
| spawn fails | `error`; no retry loop |
| server shutdown | stop every supervised watcher |
| remote server unreachable | status unknown; do not start a local watcher |
| older remote server | 404; UI asks for a host restart |
| project removed | stop its watcher |

### 11. Scanner and secret hygiene

A snapshot writes many small files into `<root>/.velo` every interval. ocode
must ignore that tree so it does not churn:

- Add `.velo/` to the ignore defaults of the project file watcher/notifier,
  the Changes-tab bash change detection, both file-search paths (ripgrep and
  the fallback walker), `md_discovery`, and the Files tree.
- Test that one snapshot write fires no watcher event and appears in no search
  or discovery result.

`.velo` is also a second copy of the working tree. It holds `.env`, `.env.*`
and files the user deleted. ocode does not encrypt it. Disclose this in the
`<env>` section and the UI tooltip. Never claim the store is safe to share.

## Decisions (approved 2026-12-11)

| Decision | Choice |
|---|---|
| Toggle placement | Project context menu plus Settings → Files & Data → Velo |
| Setting storage | Per-user `velo.json` keyed by project root; never the repo |
| Self-escalation guard | `/api/velo*` and `velo.json` ask in every mode |
| Auto-allow trust | Bundled, PATH or user override; real path outside writable roots |
| Chat access | `<env>` section plus one-shot `[ocode:velo]` notice; bash for calls |
| Read-only permission | Resolved path, read-only subcommand, no redirect flags, in-root paths only |
| Platforms | macOS, Linux and Windows (windows/amd64); remote linux/darwin |
| License | MIT, pending user confirmation; do not edit `~/www/velo` yet |
| Lifecycle | Enabled starts one watcher; disabled terminates it; history kept |
| Gitignore | `velo gitignore` on enable and every start; never removed on disable |

## Test plan

- Settings: patch preserves unknown keys; absent entry means off; invalid
  project rejected; remote write lands in the host's per-user file.
- Cloned repo: a checked-in `.ocode/settings.json` with `velo.enabled` or
  `velo.binary` changes nothing; the repo cannot start a watcher.
- Resolution: setting path wins, then PATH, then bundled artifact; a
  project-local binary is refused the auto-allow.
- Supervisor: `StartSupervised` registration; start and stop with a stub
  velo; lock-held becomes `external`; SIGTERM then SIGKILL on a stubborn stub;
  status transitions; shutdown stops all; no duplicate start; Windows hard
  kill path.
- Gitignore: added when absent, not duplicated when present, skipped for a
  non-git project.
- API: GET status and PUT toggle; `allowedProjectRoots` enforcement; 404 path
  for an old remote.
- Remote: a host with no system velo receives the uploaded artifact and runs
  it; a host with system velo does not upload.
- Prompt: `<env>` contains the Velo section only when enabled; the mid-session
  notice is user-role, appears once, clears, and covers both enable and
  disable.
- Permissions: each read-only subcommand allows; each mutating subcommand asks;
  a compound with a mutating or unknown constituent asks; `--dest`/`--root`
  and any out-of-root path ask; a binary under the project root, a temp dir,
  an extra allowed root or a sandbox writable root asks; a symlink from
  outside into a writable root asks.
- Self-escalation: an agent `PUT /api/velo` and a direct write to
  `velo.json` through bash or a write tool ask in every mode; neither can
  install a binary and then get it auto-allowed. A user UI click does not ask.
- Scanner hygiene: a `.velo` write fires no watcher event, no search hit and
  no discovery result.
- Packaging: the bundle script includes `velo` for every target; the packaging
  test asserts it.
- Manual: enable on a temp git repo, edit a file, confirm a snapshot appears;
  disable, confirm the process is gone and `.velo` remains; repeat on a remote
  SSH project.

## Open items

- Confirm the MIT license with the user, then add `LICENSE` to `~/www/velo`
  before the first bundled release.
- Verify the windows/amd64 cross-build before claiming Windows support.
- Phase 2: Changes sub-tab and TUI command.
- Multi-process ownership is best-effort in v1 (section 3). A pidfile-based
  adoption is a follow-up.
