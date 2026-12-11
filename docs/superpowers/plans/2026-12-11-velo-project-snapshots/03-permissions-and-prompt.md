# Part 03 — Permissions and chat awareness

Close the self-escalation route, allow only velo's read-only commands, tell the
model velo is available, and inject a one-shot notice when the toggle changes.

## Constraints (apply to every part)

- Never auto-allow a binary whose real path is under an agent-writable root (project, temp, extra allowed roots, sandbox writable roots).
- The toggle lives in `<GlobalDataDir>/velo.json`; a cloned repo cannot enable velo or supply a binary.
- The model learns velo through the cached `<env>` block and a one-shot user-role notice. Never system-role.
- A notice never dispatches a turn on its own.
- `gofmt` clean and `go vet` clean. Test names: `Test<Subject>_<Behaviour>`.
- TUI wiring is phase 2. The server (web/desktop) is the v1 surface.

## Task 6: Self-escalation guards

**Risk:** high — the guard is the reason an agent cannot install a binary and
then auto-run it.

**Files:**
- Modify: `internal/agent/permissions.go` (`isPermissionConfigTarget`, `isPermissionAPIPath`)
- Test: `internal/agent/permissions_test.go` (add cases)

**Interfaces:**
- Consumes: `paths.GlobalDataDir()`, the existing self-escalation predicate names in `permissions.go`.

- [ ] **Step 1: Write the failing tests**

Add two cases beside the existing self-escalation cases in
`permissions_test.go`, using the SAME manager setup that test uses for the
`/api/config` case:

Cases: bash writes `<GlobalDataDir>/velo.json`; and bash curls `-X PUT http://127.0.0.1:<port>/api/velo`. Both must be `PermissionAsk` in normal, yolo and sandbox modes.

The existing test file already builds the manager and the raw bash argument;
reuse those helpers rather than adding new ones.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/agent/ -run TestPermissionEscalation_Velo -v`
Expected: FAIL — a write and a loopback call are allowed instead of asked.

- [ ] **Step 3: Extend the two predicates**

- `isPermissionConfigTarget`: return true for `velo.json` when it sits under `paths.GlobalDataDir()`. Keep the existing config-dir switch unchanged.
- The loopback predicate (`permissionApiLoopback`/`isPermissionAPIPath`): add `/api/velo` to the refused prefixes. Over-asking on a loopback GET is intentional.
- Do not add a route-level ask. The user's own UI call to the API is not an agent command, and the route is auth-bound already.

- [ ] **Step 4: Run the tests and the package**

Run: `go test ./internal/agent/ -run TestPermissionEscalation -v`
Expected: PASS.
Run: `go test ./internal/agent/ -run TestPermissions -count=1`
Expected: PASS.

## Task 7: Read-only allowlist

**Risk:** high — an over-broad rule is a permission bypass.

**Files:**
- Create: `internal/velowatch/permissions.go`, `internal/velowatch/permissions_test.go`
- Modify: `internal/agent/permissions.go` (one call site), `internal/agent/velo_allow_test.go`

**Interfaces:**
- Produces: `velowatch.ReadOnlyAllowed(root, command string, isWritable func(realPath string) bool) bool`.
- Consumes: `config.VeloProjectFor`, `ResolveBinary`, the agent's shell splitting (`splitShellFields`, `parseShellCommandLine`) at the call site.

- [ ] **Step 1: Write the failing table test**

Test `TestReadOnlyAllowed`:
- Allowed: `<bin> status`; `<bin> log --oneline --limit 5`; `<bin> show <snap> src/a.go`.
- Denied: `restore`; `--root /`; `--dest /tmp/x`; a `&& rm -rf /` compound; a path escaping the root; a binary under `/tmp`.

Also: a symlink override whose real path is writable is denied (predicate true);
a path argument that is a symlink escaping the root is denied.

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/velowatch/ -run TestReadOnlyAllowed -v`
Expected: FAIL — undefined.

- [ ] **Step 3: Implement the decision**

Rules, all required:
- The project entry is enabled.
- `ResolveBinary` succeeds and its real path equals `argv[0]` exactly.
- `isWritable(realBinary)` is false.
- One simple command only. Reject `;`, `&&`, `||`, `|`, `&`, backticks, `$(`, `<`, `>`, and newlines. (The agent call site may reuse its parser; the pure function can be conservative on the raw string.)
- The subcommand is one of `status`, `list`, `log`, `show`, `diff`, `cat`, `hash`, `verify`.
- No `--root`, `--dest`, `--config`, `--key`, `--rclone`.
- Flags are limited to `--short`, `--oneline`, `--name-status`, `--since`, `--limit`, `--skip`, `--range`, `--hash`, `--file`.
- Every path argument, `--file` value, and the path half of a `snap:path` ref resolves inside the root after `filepath.EvalSymlinks` when it exists, else after `filepath.Clean`.

The agent call site: in `internal/agent/permissions.go`, for a `bash` call and
before the ask fallback, compute
`isWritable := func(p) bool { return isWithinAllowedScope(pm, p) || isUnderTempDir(p) || isSandboxWritable(pm, p) }`
using the package's existing predicates (if a sandbox-writable predicate does
not exist, add it beside `isWithinAllowedScope`; do not skip that root). Return
allow when `velowatch.ReadOnlyAllowed(pm.workDir, command, isWritable)`. Place
it after the self-escalation and harmful-command checks.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/velowatch/ -run TestReadOnlyAllowed -v`
Run: `go test ./internal/agent/ -run 'TestVeloReadOnly|TestPermissions' -count=1`
Expected: PASS.

## Task 8: `<env>` section

**Risk:** standard — prompt-cache stability; the block must be stable per agent.

**Files:**
- Modify: `internal/agent/agent.go` (`VeloContext`, setter, cached fields, `envHash`), `internal/agent/prompt.go` (`environmentPrompt`)
- Test: `internal/agent/prompt_test.go` (or a new `velo_prompt_test.go`)

**Interfaces:**
- Produces: `agent.VeloContext` (`Enabled bool`, `Binary string`, `Store string`), `(*Agent).SetVeloContext(VeloContext)`, and a `Velo:` section in `<env>`.
- Consumes: the cached env comparison in `environmentPrompt`.

- [ ] **Step 1: Write the failing test**

Test `TestEnvironmentPrompt_VeloSectionOnlyWhenEnabled`: with an enabled context, `environmentPrompt()` contains `Velo:`; after `SetVeloContext(VeloContext{})`, it does not.

- [ ] **Step 2: Run it to verify it fails**

Run: `go test ./internal/agent/ -run TestEnvironmentPrompt_Velo -v`
Expected: FAIL — undefined.

- [ ] **Step 3: Implement**

Decisions:
- `VeloContext` is copied under `projectCtxMu`; `SetVeloContext` invalidates the cached prompt only when the value changes.
- Add the three fields to `envHash` inputs, so a same-date cache hit cannot serve a stale block.
- The section content: what velo is; the absolute binary and `<root>/.velo`; read commands (`status`, `log --oneline`, `show <snap> [path]`, `diff [snap]`, `cat <snap>:<path>`); `restore` needs user confirmation; `.velo` keeps copies of `.env`, `.env.*` and deleted files, and disabling does not remove them.
- Wording is stable, one block, no per-turn values.

- [ ] **Step 4: Wire the server**

In `buildAgentSession`, after `ag.SetWorkDir`/`SetProjectHost`, build the context
from `config.VeloProjectFor(projectRoot)`. Resolve the binary best-effort; when
resolution fails, set `Enabled: false` (the menu reports the error). Do not call
`Ensure` here; Part 02 already does for local projects.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/agent/ -run 'TestEnvironmentPrompt_Velo|TestEnvironmentPrompt' -count=1`
Expected: PASS.

## Task 9: One-shot toggle notice

**Risk:** standard — prompt/cache behaviour; must never dispatch a turn.

**Files:**
- Modify: `internal/agent/delta_inject.go` (`injectVeloNotice`), `internal/agent/agent.go` (pending field and setter, call in `PrepareMessages`), `internal/server/handler_velo.go` (post-PUT notify)
- Test: `internal/agent/velo_notice_test.go`, `internal/server/handler_velo_test.go`

**Interfaces:**
- Produces: `(*Agent).SetVeloNotice(text string)`, `injectVeloNotice(messages []Message, a *Agent) []Message`.
- Consumes: the user-role tail injector chain in `PrepareMessages`.

- [ ] **Step 1: Write the failing tests**

Test `TestVeloNotice_OneShotUserRole`: after `SetVeloNotice`, the first `PrepareMessages` contains one user-role `[ocode:velo]` message; the second does not.

- [ ] **Step 2: Run it to verify it fails**

Run: `go test ./internal/agent/ -run TestVeloNotice -v`
Expected: FAIL.

- [ ] **Step 3: Implement the injector**

- A pending notice string lives under `projectCtxMu`; `SetVeloNotice` sets it.
- `injectVeloNotice` appends one user-role message when non-empty, then clears it under the lock. Call it in `PrepareMessages` after `injectNotesTail`, before the other volatile tails. The message exists only in the prepared list; it is never persisted to the transcript.
- The text is built by the server: it states the NEW state (enable or disable), the binary and store, the read commands, and the `.env`/deleted-file warning.
- Never dispatch a turn for this notice.

- [ ] **Step 4: Wire the server**

In `HandleSetVelo`, after a successful `SetEnabled`, snapshot live session ids
under `h.mu`, release it, resolve each session's project root with
`h.sessionProjectRoot`, and call `SetVeloNotice` on the matching sessions. A
failure to find a session is not an error.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/agent/ -run TestVeloNotice -v`
Run: `go test ./internal/server/ -run TestHandleSetVelo -v`
Expected: PASS.
