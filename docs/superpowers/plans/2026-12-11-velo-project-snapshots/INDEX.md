# Velo project snapshots Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (default) or superpowers:subagent-driven-development (long plans of independent tasks) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship an off-by-default, per-project velo watcher in ocode.app that starts on enable, stops on disable, runs locally and over remote SSH, and tells the chat how to read previous file copies.

**Architecture:** A per-user settings file, `velo.json`, keyed by canonical project root. A server-owned `internal/velowatch` manager resolves the binary (user override → PATH → bundled artifact), runs `velo gitignore`, and supervises `velo watch` through the shared `tool.ProcessSupervisor`. The server exposes two routes; the remote server runs the same manager on the host. The agent gets a stable `<env>` section plus a one-shot user-role notice, and a strict read-only bash allowlist. `.velo` is excluded from every project scanner.

**Tech Stack:** Go, `tool.ProcessSupervisor`, the `internal/config` file-lock pattern, React/TypeScript SPA, and the velo CLI (module `velo`, Go 1.27).

**Spec:** `docs/superpowers/specs/2026-12-11-velo-project-snapshots-design.md`

**Detail:** decisions, not code — the implementer writes the implementation.

## Global Constraints

These apply to every part. Each part repeats the ones it needs because parts do not cross-reference.

- Velo is off by default. No entry means no watcher, no `.gitignore` change and no prompt section.
- One watcher per project root, owned by the process that started it. Another process reports `external`.
- The setting lives in `<GlobalDataDir>/velo.json`, never in the repo. A cloned repo cannot enable velo or supply a binary.
- Never auto-allow a binary whose real path is under an agent-writable root (project, temp, extra allowed roots, sandbox writable roots).
- Never hold `h.mu` across a spawn or a stop. The supervisor has its own lock.
- Start `velo watch` only through `tool.StartSupervised`. Helper calls (`version`, `gitignore`) use `exec.CommandContext` with a 10 s timeout.
- `velo gitignore` runs on enable and on every start. Never remove the line on disable. Never delete `.velo`.
- The remote server owns a remote project's watcher. The local server never starts one for a remote root.
- No config knobs beyond `enabled` and `binary`. Velo-native options stay in `.veloconf.conf`.
- `gofmt` clean and `go vet` clean on every touched Go file.
- Web: `cd web && bun check .` passes, and the touched vitest files pass with `bunx vitest run <paths>`.
- Test names: `Test<Subject>_<Behaviour>`.
- This tree is shared with concurrent sessions. Never use `git stash`, `git reset`, `git checkout --`, or `git clean`. Never blanket-commit a file that carries another session's hunks.

## Review Focus

The five input classes most likely to bite a user, and the task whose tests pin each one.

1. **A cloned repo enables velo or supplies a binary.** A checked-in `.ocode/settings.json` must change nothing. Tasks 1 and 2.
2. **An agent installs a binary and gets it auto-allowed.** The agent could point `binary` at `/tmp/x`, then run `/tmp/x status`. Tasks 6 and 7.
3. **Disable orphans the watcher.** A stop must terminate the process ocode started, and must never kill a user-owned watcher. Tasks 4 and 5.
4. **`.velo` pollutes search or churns change detection.** The store holds thousands of object files. Task 10.
5. **A remote host without system velo cannot watch.** The host must receive the bundled copy; a host with system velo must use it. Tasks 12 and 13.

## Parts

| Part | Scope | Tasks |
|---|---|---|
| `01-setting-and-api.md` | Per-user setting store and `/api/velo` endpoints | 1–2 |
| `02-supervisor.md` | Binary resolution, gitignore, watcher manager, server wiring | 3–5 |
| `03-permissions-and-prompt.md` | Self-escalation guard, read-only allowlist, `<env>`, one-shot notice | 6–9 |
| `04-scanner-hygiene.md` | Hard-exclude `.velo` from tree, search, discovery and change detection | 10 |
| `05-packaging-and-remote.md` | Build and bundle artifacts; upload to remote hosts | 11–13 |
| `06-ui.md` | API client, project context menu, Settings → Files & Data → Velo | 14–16 |

## Cross-part contracts

Later parts rely on these exact names. Do not rename them in one part only.

| Element | Shape |
|---|---|
| `config.VeloProject` | `struct { Enabled bool; Binary string }` |
| `config.VeloConfig` | `struct { Projects map[string]VeloProject }` |
| `config.VeloConfigPath()` | `(string, error)`; `<GlobalDataDir>/velo.json` |
| `config.LoadVeloConfig()` | `(VeloConfig, error)` |
| `config.VeloProjectFor(root string)` | `VeloProject`; absent means zero value |
| `config.SetVeloProject(root string, entry VeloProject) error` | load-modify-write under `velo.json.lock` |
| `velowatch.State` | `string`; `disabled`, `starting`, `running`, `external`, `error` |
| `velowatch.Status` | `struct { Enabled bool; State State; PID int; Binary, Version, Store, LastSnapshot, Message string }` |
| `velowatch.Manager` | `Ensure(root string) error`, `Status(root string) Status`, `SetEnabled(ctx context.Context, root string, entry config.VeloProject) error`, `Shutdown(ctx context.Context) error` |
| `velowatch.ResolveBinary(root string, entry config.VeloProject) (binary, version string, err error)` | shared by the supervisor and the permission rule |
| `velowatch.ReadOnlyAllowed(root, command string, isWritable func(string) bool) bool` | the bash allowlist decision |
| `server.VeloStatus` | `struct { Enabled bool; State string; PID int; Binary, Version, Store, LastSnapshot, Message string }` with JSON `enabled`, `state`, `pid`, `binary`, `version`, `store`, `last_snapshot`, `message` |
| `server.VeloService` | interface with `Status(root string) server.VeloStatus` and `SetEnabled(ctx, root, config.VeloProject) error` |
| `tool.ProcessKindVelo` | new `ProcessKind` value |
| `tool.TerminateProcess(proc *os.Process, ownsGroup bool) error` / `tool.ForceKillProcess(...)` | exported wrappers over the existing signal helpers |
| `agent.VeloContext` | `struct { Enabled bool; Binary, Store string }` |
| `agent.(*Agent).SetVeloContext(VeloContext)` | invalidates the cached `<env>` block |
| `remote.EnsureVelo(t Transport, goos, goarch string) error` | upload, activate and verify on the host |
| `remote.BundledArtifactPath(name, goos, goarch string) (string, error)` | exported wrapper over `bundledRemoteArtifact` |
| Web `VeloStatus` | `{ enabled: boolean; state: "disabled"|"starting"|"running"|"external"|"error"; pid?: number; binary?: string; version?: string; store?: string; last_snapshot?: string; message?: string }` |
| Web `api.getVeloStatus(project, host?)` | `fetchJSON<VeloStatus>` |
| Web `api.setVelo(project, enabled, binary, host?)` | `fetchJSON<VeloStatus>` |

## Working tree discipline

This repo is shared. At the time of writing, other sessions may hold unstaged or staged hunks in files this plan touches (`Makefile`, `server.go`, `handler.go`, `permissions.go`, `agent.go`, `prompt.go`, `model.go`, `ProjectSidebar.tsx`, `SettingsPanel.tsx`, `client.ts`).

- Diff before staging. Stage only your own hunks.
- Never run a bare `git reset` or `git checkout -- <file>`.
- If your hunks cannot be separated, leave that file uncommitted and report it.
- Path-limited commit only. Do not commit `docs/index.md` or `docs/log.md` while another session is writing them.

## Verification gates

Run after every part, plus the part's own tests.

- `go build ./...`
- `go vet ./internal/...`
- `gofmt -l` prints nothing for files you touched.
- `go test ./internal/config/ ./internal/velowatch/ ./internal/server/ ./internal/agent/ ./internal/tool/ ./internal/remote/ -count=1`
- `go test -race ./internal/velowatch/ ./internal/tool/ -count=1` after Tasks 4 and 5 (process lifecycle).
- `cd web && bun check .` after every UI part.
- `bash scripts/test-desktop-packaging.sh` after Task 11.

## Shipping blockers

- The velo repo (`~/www/velo`) has no `LICENSE`. Confirm MIT with the user and add it before the first bundled release. Do not edit that repo without confirmation.
- Verify the `windows/amd64` velo cross-build before claiming Windows support.

## Status

Every task is implementable as written. Two premises are recorded rather than assumed:

- Velo's lock error text is `lock <path> is held by another velo process: ...`; the supervisor classifies `external` from that substring (Task 4). A future velo wording change must update that test.
- Windows has no SIGTERM. The shared supervisor's `terminateProcess` hard-kills there, which the design accepts because velo writes crash-safely (Task 4).
