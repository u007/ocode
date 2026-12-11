# Part 05 — Packaging and remote hosts

Build velo for every target, put it in the desktop bundle, and upload it to a
remote host that has no system velo.

## Constraints (apply to every part)

- Velo is off by default. Provisioning a binary does not enable a watcher.
- Use a system `velo` on the host when present; upload the bundled copy only when it is missing.
- The upload goes through the existing remote artifact path: `uploadArtifact` + activate + verify. Never a bare `scp` or `exec.Command`.
- Do not modify `~/www/velo`. The MIT license is a shipping blocker and needs user confirmation.
- `gofmt` clean and `go vet` clean. Test names: `Test<Subject>_<Behaviour>`.

## Task 11: Build and bundle velo

**Risk:** standard — packaging; a missing artifact fails loudly at build or first use.

**Files:**
- Modify: `Makefile` (`VELO_ROOT`, `velo-remote-binaries`, `desktop-remote-binaries`, `desktop-app`)
- Modify: `scripts/bundle-macos.sh` (two artifact loops)
- Modify: `scripts/test-desktop-packaging.sh` and its stubs
- Modify: `internal/remote/bundled_binary.go` (`.exe` suffix for Windows)

**Interfaces:**
- Produces: `velo-<goos>-<goarch>` artifacts in `$(DESKTOP_REMOTE_DIR)` (plus `.exe` on Windows); `remote.BundledArtifactPath` returns the right name per platform.
- Consumes: `VELO_ROOT` as a sibling checkout (`../velo` by default).

- [ ] **Step 1: Add the Makefile target**

Decisions:
- `VELO_ROOT ?= ../velo`, beside `HTRCLI_ROOT`.
- `velo-remote-binaries`: build `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64` and `windows/amd64` with `CGO_ENABLED=0`, `-trimpath -ldflags "-s -w"`, into `$(DESKTOP_REMOTE_DIR)/velo-<os>-<arch>` (`.exe` on Windows).
- Each build runs `(cd "$(VELO_ROOT)" && go build ./cmd/velo)`; a failure names the target and exits nonzero.
- `desktop-remote-binaries` depends on it. `desktop-app` already depends on `desktop-remote-binaries`.
- A missing `VELO_ROOT` fails with a message naming the path.

- [ ] **Step 2: Bundle and test the artifacts**

- `scripts/bundle-macos.sh`: change both `for artifact in ocode htrcli` loops to include `velo`. The existing validation loop and copy loop must stay in sync.
- `scripts/test-desktop-packaging.sh`: write stub `velo-<target>` files, assert they are copied and executable. In the `make desktop-app` section, give the stub `VELO_ROOT` a fake `go` that records velo builds separately; assert 4 ocode builds and 5 velo builds. Keep the existing "web built once" and "HTR prepared once" assertions.
- Windows/Linux desktop installers: add the runtime-platform velo to the payload of the `docker-desktop-*` / `build-desktop-all` targets, beside the ocode binary. Verify by running that target and asserting the artifact exists in the produced bundle.

- [ ] **Step 3: Handle the Windows suffix**

In `remote.BundledArtifactPath`, append `.exe` when `goos == "windows"`, and
make the sibling lookup in `velowatch.ResolveBinary` do the same. A test covers
the Windows name without running Windows.

- [ ] **Step 4: Run the packaging test**

Run: `bash scripts/test-desktop-packaging.sh`
Expected: PASS, with the velo artifact present for every target.
Run: `make velo-remote-binaries VELO_ROOT=../velo`
Expected: five artifacts in `bin/remote-binaries/<version>/` (not run in CI if
the sibling checkout is absent; report that as an environment limit).

## Task 12: Remote upload

**Risk:** high — uploads and executes a binary on another machine.

**Files:**
- Create: `internal/remote/velo.go`, `internal/remote/velo_test.go`
- Modify: `internal/remote/provision.go` (generic activate-and-verify helper)
- Modify: `internal/remote/connect.go` (call it beside `EnsureHTRCli`)

**Interfaces:**
- Produces: `remote.EnsureVelo(t Transport, goos, goarch string) error`.
- Consumes: `bundledRemoteArtifact`, `uploadArtifact`, `activateArtifact`, `RemoteBinDir`, `version.Version`.

- [ ] **Step 1: Write the failing tests**

Use the existing transports in `htrcli_test.go` (`localShellTransport`,
`digestReportingTransport`) and extend one with a copy counter if needed. Do not
invent a new transport abstraction.

Cases to pin:
- A system velo (`command -v velo` succeeds) means no `Copy` call.
- No system velo and no bundled artifact logs and returns nil.
- A successful upload writes the `.partial` name, activates
  `~/.ocode/bin/<ver>/velo`, and runs `velo version`.
- A verify failure returns an error naming the remote path.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/remote/ -run TestEnsureVelo -v`
Expected: FAIL — undefined.

- [ ] **Step 3: Implement `EnsureVelo`**

Decisions:
- Run `command -v velo` first. A success means the host uses its own binary; return nil without copying.
- Otherwise resolve `bundledRemoteArtifact(exe, "velo", goos, goarch)`. Missing is logged and returns nil, like `EnsureHTRCli`.
- Upload with `uploadArtifact(t, version.Version, "velo", local)`, activate, then run `~/.ocode/bin/<ver>/velo version` and require exit 0 and non-empty stdout.
- Add `activateArtifactAndVerify(t, ver, name string, verifyArgs ...string) error`; make the existing `ActivateAndVerify` delegate to it with `"ocode"` and `--version`.
- Do not link velo into `~/.local/bin`; the system path stays the user's own.

- [ ] **Step 4: Wire it into connect**

In `connect.go`, beside the `EnsureHTRCli` progress block, add a `velo` progress
stage. A failure logs and continues; it never blocks the remote connection. The
watcher reports `unavailable` later if neither a system nor a bundled velo
exists.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/remote/ -run 'TestEnsureVelo|TestEnsureHTRCli|TestInstall' -v`
Expected: PASS.

## Task 13: Remote end-to-end check

**Risk:** standard — verifies the two halves meet.

**Files:**
- Test: `internal/remote/velo_test.go` (add the case), `internal/server/handler_velo_test.go` (proxy case if the harness supports it)

**Interfaces:**
- Consumes: `remote.BundledArtifactPath`, `remote.EnsureVelo`. Produces no new API.

- [ ] **Step 1: Add the composition test**

Assert the resolution order on a remote-like install: a `velo` sibling beside
the ocode executable is found before the bundled `remote-binaries` copy, and a
system velo is found first. Use a temp directory and the exported
`BundledArtifactPath`.

- [ ] **Step 2: Run it**

Run: `go test ./internal/remote/ -run 'Test.*Velo' -v`
Expected: PASS.
