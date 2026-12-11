# Part 02 — Watcher supervisor

Resolve the binary, ensure the ignore line, run one watcher per enabled project
root, and stop it on demand. This part owns the process lifecycle; the HTTP
handlers from Part 01 stay unchanged.

## Constraints (apply to every part)

- Velo is off by default. No entry means no watcher and no `.gitignore` change.
- One watcher per project root, owned by the process that started it. Another process reports `external`.
- Start `velo watch` only through `tool.StartSupervised`. Helper calls use `exec.CommandContext` with a 10 s timeout.
- `velo gitignore` runs on enable and every start. Never delete `.velo` on disable.
- The remote server owns a remote project's watcher. The local server never starts one for a remote root.
- Never hold `h.mu` across a spawn or a stop.
- `gofmt` clean and `go vet` clean. Test names: `Test<Subject>_<Behaviour>`.

## Task 3: Binary resolution and gitignore

**Risk:** high — executes a user-selected path and writes `.gitignore`.

**Files:**
- Create: `internal/velowatch/resolve.go`, `internal/velowatch/gitignore.go`
- Create: `internal/velowatch/resolve_test.go`, `internal/velowatch/gitignore_test.go`
- Modify: `internal/remote/bundled_binary.go` (add an exported wrapper)

**Interfaces:**
- Produces: `velowatch.ResolveBinary(root string, entry config.VeloProject) (binary, version string, err error)`, `velowatch.EnsureGitignore(ctx context.Context, binary, root string) error`, `remote.BundledArtifactPath(name, goos, goarch string) (string, error)`.
- Consumes: `config.VeloProject`, `bundledRemoteArtifact`, `runtime.GOOS/GOARCH`.

- [ ] **Step 1: Write the failing tests**

Use a shell stub named `velo` that records `"$@"` and exits 0. Cover:

Test `TestResolveBinary_OverrideWins`: an executable stub passed as `Binary` is returned as the resolved path, and `version` is the stub's output.

Also assert: a relative `Binary` is rejected; a missing `Binary` falls through
to `PATH` (set a temp dir in `PATH`); with neither, the bundled artifact is used
(stub `remote.BundledArtifactPath` through a package var); no candidate is an
error. A symlinked override resolves to its real path in the return value.

`EnsureGitignore` tests: the stub receives `gitignore --root <root>`; a nonzero
exit returns an error that includes the stub's stderr; success is nil.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/velowatch/ -run 'TestResolveBinary|TestEnsureGitignore' -v`
Expected: FAIL — package does not exist.

- [ ] **Step 3: Implement resolution**

Decisions:
- Order: the override, then `exec.LookPath("velo")`, then a sibling `<dir(os.Executable())>/velo` (`.exe` on Windows), then `remote.BundledArtifactPath("velo", runtime.GOOS, runtime.GOARCH)`, then an error naming all candidates.
- The sibling candidate is how a remote host finds the uploaded `~/.ocode/bin/<ver>/velo` beside `ocode`, and how a CLI install finds an install-adjacent copy.
- An override must be absolute. Return `filepath.EvalSymlinks` of the chosen candidate.
- Run `<binary> version` under `context.WithTimeout(ctx, 10*time.Second)`. Version is best-effort: an error leaves `version` empty and does not fail resolution.
- Do not consult the project directory or a `./velo`.

- [ ] **Step 4: Implement `EnsureGitignore`**

Run `<binary> gitignore --root <root>` with a 10 s context. Return an error
containing the combined output on a nonzero exit. It is idempotent and does
nothing when the store is outside the root.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/velowatch/ -run 'TestResolveBinary|TestEnsureGitignore' -v`
Expected: PASS.

## Task 4: Watcher manager

**Risk:** high — process lifecycle and concurrency.

**Files:**
- Create: `internal/velowatch/manager.go`, `internal/velowatch/manager_test.go`
- Modify: `internal/tool/process_supervisor.go` (add `ProcessKindVelo`)
- Modify: `internal/tool/process_supervisor.go` or a new `internal/tool/proc_export.go` (export the two signal helpers)

**Interfaces:**
- Produces: `velowatch.State` constants, `velowatch.Status`, `velowatch.Options`, `velowatch.Manager` (`Ensure`, `Status`, `SetEnabled`, `Shutdown`), `tool.ProcessKindVelo`, `tool.TerminateProcess(proc *os.Process, ownsGroup bool) error`, `tool.ForceKillProcess(proc *os.Process, ownsGroup bool) error`.
- Consumes: `config.SetVeloProject`, `config.VeloProjectFor`, `ResolveBinary`, `EnsureGitignore`, `tool.StartSupervised`, `tool.ProcessSupervisor`, `crashguard.Go`.

- [ ] **Step 1: Write the failing tests**

Use a stub that writes its PID to a file, prints `watching <root>`, and sleeps
until SIGTERM. Cover:

Test `TestManager_EnableStartsAndDisableStops`: enable with a stub records a PID and reports `running`; disable reports `disabled` and the PID exits.

Also assert: a second enable does not spawn a second PID; a locked stub that
prints `lock <path> is held by another velo process` and exits 1 yields
`StateExternal`; `Shutdown` stops every run; `Status` on an unknown root is
`disabled`; `Status.LastSnapshot` reads `<root>/.velo/LAST` when present.

The stub tests need a small synchronization file (write PID, then sleep) so the
test can prove the process exited.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/velowatch/ -run TestManager -v`
Expected: FAIL — `undefined: NewManager`.

- [ ] **Step 3: Add the supervisor seams**

- `ProcessKindVelo ProcessKind = "velo"`.
- `TerminateProcess` and `ForceKillProcess` are thin exported wrappers over the existing `terminateProcess` and `forceKillProcess` in `proc_unix.go`/`proc_windows.go`.
- Do not change `StartSupervised`'s wait contract: the manager owns `cmd.Wait`.

- [ ] **Step 4: Implement the manager**

Decisions:
- Stable ID: `"velo-" + first 12 hex chars of sha256(clean root)`.
- `SetEnabled` persists through `config.SetVeloProject`, then starts or stops.
- Start: resolve, `EnsureGitignore`, then `exec.CommandContext(context.Background(), binary, "watch", "--root", root)`.
- Capture stdout/stderr in a tail writer that keeps the last 64 lines, writes each line through the injected `Logf`, and records the last line for status. Never inherit the terminal.
- `tool.StartSupervised(m.sup, cmd, reg)` with `Kind: ProcessKindVelo`, `ReplaceTerminal: true`.
- `crashguard.Go` runs `cmd.Wait()`, then marks `MarkExited`/`MarkKilled`, closes the run's done channel, and sets the final state: `external` when the tail contains `held by another velo process`, `disabled` when the run was stopping, otherwise `error` with the last line.
- Stop: set `stopping`, call `tool.TerminateProcess(cmd.Process, true)`, wait on the done channel with a 15 s bound, then `tool.ForceKillProcess` and wait 5 s. Never signal a process the manager did not start.
- `Shutdown` stops every run this way, then calls `m.sup.Shutdown(ctx)` as a backstop.
- `Status` reads the in-memory run; an unknown root reads `config.VeloProjectFor` and reports `disabled` or `error` (enabled but never started). `LastSnapshot` is the trimmed content of `<root>/.velo/LAST` when it exists.
- The `binary` override is stored per project; the manager never edits `.veloconf.conf`.

- [ ] **Step 5: Run the tests and the race gate**

Run: `go test ./internal/velowatch/ -run TestManager -v`
Expected: PASS.
Run: `go test -race ./internal/velowatch/ ./internal/tool/ -count=1`
Expected: PASS. Leave the race run enough time; it is a real gate.

## Task 5: Server wiring

**Risk:** high — server lifecycle; a boot reconcile must not block or fan out
under a lock.

**Files:**
- Create: `internal/server/velo_wiring.go`, `internal/server/velo_wiring_test.go`
- Modify: `internal/server/handler.go` (create the manager in `NewHandler`), `internal/server/handler_shutdown.go` (stop it), `internal/server/agent_session.go` (`Ensure` on build)
- Modify: `internal/server/handler_velo.go` (adapter through `SetVeloService`)

**Interfaces:**
- Produces: `server.veloManagerAdapter` implementing `VeloService`; `Handler.ReconcileVelo(ctx)`; `Handler.veloManager()`.
- Consumes: `velowatch.NewManager`, `projects.Store.List`, `Handler.SetVeloService`.

- [ ] **Step 1: Write the failing tests**

Test `TestReconcileVelo_StartsEnabledLocalProjects`: a local saved project with an enabled entry and a stub binary reports `running` after `ReconcileVelo`.

Also assert: a project with a non-empty `Host` is skipped; a disabled project
starts nothing; `Handler.Shutdown(ctx)` stops a running watcher; a session
build for an enabled local project calls `Ensure`.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/server/ -run TestReconcileVelo -v`
Expected: FAIL — `undefined: ReconcileVelo`.

- [ ] **Step 3: Wire the manager**

- `NewHandler` creates one `velowatch.Manager` with a dedicated `tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 15 * time.Second})` and `log.Printf` as `Logf`.
- `Handler.SetVeloService(h.veloManagerAdapter())` so Part 01's handler reaches it. The adapter maps every `velowatch.Status` field into `server.VeloStatus`; the HTTP layer never exposes a `velowatch` type.
- `ReconcileVelo(ctx)` snapshots `h.projects.List()` outside `h.mu`, then calls `Ensure` for each project with `Host == ""` and an enabled entry. A failure is logged, never fatal. The remote server runs the same function against its own saved projects; no local code differs, and the local server skips every `Host != ""` row.
- In `buildAgentSession`, after `ag.SetWorkDir(projectRoot)` and `ag.SetProjectHost(...)`, call `Ensure` only when `h.projectHostFor(projectRoot) == ""`. Do it outside `h.mu`.
- In `Handler.Shutdown`, call `h.veloManager().Shutdown(ctx)` after the agents and before the remote-host teardown. It must not block past `ctx`.

- [ ] **Step 4: Run the tests and the package**

Run: `go test ./internal/server/ -run TestReconcileVelo -v`
Expected: PASS.
Run: `go test ./internal/server/ ./internal/agent/ -count=1`
Expected: PASS.
