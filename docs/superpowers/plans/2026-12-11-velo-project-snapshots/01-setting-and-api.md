# Part 01 — Per-user setting and `/api/velo`

Store the toggle outside the repo, then expose it through two endpoints. This
part ships with a stub service, so it is reviewable before any process code
exists.

## Constraints (apply to every part)

- Velo is off by default. No entry means no watcher, no `.gitignore` change and no prompt section.
- The setting lives in `<GlobalDataDir>/velo.json`, never in the repo. A cloned repo cannot enable velo or supply a binary.
- No config knobs beyond `enabled` and `binary`.
- Never hold `h.mu` across a spawn or a stop.
- `gofmt` clean and `go vet` clean. Test names: `Test<Subject>_<Behaviour>`.

## Task 1: Velo settings store

**Risk:** high — persistence; a malformed file must never be silently overwritten.

**Files:**
- Create: `internal/config/velo.go`
- Test: `internal/config/velo_test.go`

**Interfaces:**
- Produces: `VeloProject` (fields `Enabled bool`, `Binary string`), `VeloConfig` (`Projects map[string]VeloProject`), `VeloConfigPath() (string, error)`, `LoadVeloConfig() (VeloConfig, error)`, `VeloProjectFor(root string) VeloProject`, `SetVeloProject(root string, entry VeloProject) error`.
- Consumes: `paths.GlobalDataDir()`, the unexported `lockFilePath` in `internal/config/ocodeconfig.go`.

- [ ] **Step 1: Write the failing tests**

Tests:
- `TestVeloConfig_AbsentMeansDisabled`: with an isolated home, `VeloProjectFor("/work/proj")` returns the zero value.
- `TestVeloConfig_SetThenLoad`: after `SetVeloProject` stores `{Enabled:true, Binary:"/opt/velo"}`, `VeloProjectFor` returns the same entry.

Add a malformed-file case: write `{` to `VeloConfigPath()` and assert both
`LoadVeloConfig` and `SetVeloProject` return an error without rewriting the file.

Add the cloned-repo case: write `<root>/.ocode/settings.json` with
`{"velo":{"enabled":true,"binary":"/tmp/evil"}}` and assert
`VeloProjectFor(root)` is still the zero value. The repo file is never read.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/config/ -run TestVeloConfig -v`
Expected: FAIL — `undefined: VeloProjectFor`.

- [ ] **Step 3: Implement the store in `internal/config/velo.go`**

Decisions:
- Path is `filepath.Join(paths.GlobalDataDir(), "velo.json")`.
- Keys are canonical roots: `filepath.Clean`, reject an empty root.
- `SetVeloProject` is a load-modify-write under `lockFilePath(path+".lock")`, the same primitive as the project skill preferences.
- Write atomically: temp file in the same directory, then rename.
- Preserve unknown top-level keys by decoding into `map[string]json.RawMessage` and splicing only `projects`. A malformed file is an error, never a reset.
- An entry with `enabled:false` and an empty binary is deleted, not written as `{}`.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/config/ -run TestVeloConfig -v`
Expected: PASS, including the malformed-file and delete-on-default cases.

- [ ] **Step 5: Run the package tests**

Run: `go test ./internal/config/ -count=1`
Expected: PASS. If another test now sees the shared data dir, it must call
`setHomeTree`; report any unrelated failure rather than editing it.

## Task 2: `/api/velo` endpoints

**Risk:** high — public API; a wrong project root writes the wrong setting.

**Files:**
- Create: `internal/server/handler_velo.go`
- Test: `internal/server/handler_velo_test.go`
- Modify: `internal/server/server.go` (register two routes), `internal/server/handler.go` (service field and setter)

**Interfaces:**
- Produces: `server.VeloStatus` (JSON fields `enabled`, `state`, `pid`, `binary`, `version`, `store`, `last_snapshot`, `message`), `server.VeloService` (`Status(root string) VeloStatus`, `SetEnabled(ctx context.Context, root string, entry config.VeloProject) error`), `Handler.SetVeloService(VeloService)`, `Handler.HandleVeloStatus`, `Handler.HandleSetVelo`.
- Consumes: `config.VeloProject`, `Handler.allowedProjectRoots`.
- The production adapter from `velowatch.Manager` is written in Part 02.

- [ ] **Step 1: Write the failing handler tests**

Use the existing handler-test pattern (see `handler_skills_test.go`): build a
handler with a temp project root, register it in `allowedProjectRoots` the same
way that test does, and call the handler methods directly.

Tests:
- `TestHandleVeloStatus_DefaultDisabled`: a GET for the temp root returns 200 and a decoded status of `enabled:false`, `state:"disabled"`.
- `TestHandleSetVelo_PersistsThroughService`: a PUT with `{project, enabled:true, binary:"/opt/velo"}` returns 200 and the fake service receives that entry.

Also assert: an empty `project` is 400; a project outside
`allowedProjectRoots` is 400; malformed JSON is 400; the response is JSON
(`Content-Type: application/json`).

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/server/ -run TestHandleVelo -v`
Expected: FAIL — `undefined: VeloStatus`.

- [ ] **Step 3: Implement the handlers**

Decisions:
- `GET /api/velo/status?project=<root>` and `PUT /api/velo` with body `{"project","enabled","binary"}`.
- Validate the project the way `skillPrefsRoot` does: home-expand, make absolute, and require an exact member of `allowedProjectRoots`. Never fall back to `h.workDir` for an explicit project.
- The GET path never mutates. The PUT path persists through `VeloService` and returns the fresh status.
- `SetVeloService(nil)` installs `noVeloService{}`, which returns `state:"disabled"` and an error from `SetEnabled` ("velo supervisor unavailable"); the handler maps that error to 503.
- Do not hold `h.mu` in either handler.

- [ ] **Step 4: Register the routes**

In `registerRoutes`, behind `s.authMiddleware`:
`GET /api/velo/status` → `HandleVeloStatus`, `PUT /api/velo` → `HandleSetVelo`.
The existing `/api/remote/{host}/api/{rest...}` catch-all needs no change.

- [ ] **Step 5: Run the handler tests and the package**

Run: `go test ./internal/server/ -run 'TestHandleVelo|TestHandleSetVelo' -v`
Expected: PASS.
Run: `go test ./internal/server/ -count=1`
Expected: PASS.
