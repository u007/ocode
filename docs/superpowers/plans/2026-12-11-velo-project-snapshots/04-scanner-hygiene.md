# Part 04 — Scanner and secret hygiene

A snapshot writes thousands of small object files into `<root>/.velo` on every
interval. Hide the tree from every surface that walks the project, even when the
user asks for hidden files.

## Constraints (apply to every part)

- `.velo` is never listed, searched, discovered or recorded as a change.
- Do not hide a directory the user explicitly created and named `.velo` outside a project root; this rule is project-scoped.
- `gofmt` clean and `go vet` clean. Test names: `Test<Subject>_<Behaviour>`.

## Verified surfaces

- The Files tree and file search already skip hidden directories by default, but `show_hidden=1` / `includeIgnored=1` walks them. Add a hard exclusion that applies regardless.
- The remote file tree runs the same handler on the host, so one change covers local and remote.
- The agent `grep` tool's ripgrep path already searches hidden files with `--hidden`; it honors `.gitignore`, but the hard exclude must not depend on the ignore line the user can delete.
- The fallback walkers (ripgrep missing) only hard-exclude `.git` and `node_modules`.
- `md_discovery` and the Changes-tab bash walk already skip hidden dirs; add the explicit entry and a test so a future refactor does not regress.

## Task 10: Hard-exclude `.velo`

**Risk:** standard — a missing exclusion costs churn and clutter, not corruption.

**Files:**
- Modify: `internal/server/handler_files.go` (tree walk and directory listing)
- Modify: `internal/tool/rgrep.go` (argv hard excludes), `internal/tool/search.go` (both fallback walkers)
- Modify: `internal/changes/bash.go` (`noiseDirNames`), `internal/agent/md_discovery.go` (explicit hidden list)
- Tests: `internal/server/handler_files_test.go`, `internal/tool/rgrep_test.go`, `internal/tool/search_test.go`, `internal/changes/bash_test.go`, `internal/agent/md_discovery_test.go`

**Interfaces:**
- Produces: no new API. The rule is a hard exclusion named `veloStoreDirName = ".velo"` in each package that needs it, or a local literal; keep them consistent.

- [ ] **Step 1: Write the failing tests**

Test `TestHandleFileTree_HidesVeloEvenWhenHiddenShown`: create `.velo/objects` and `visible.go`, request the root with `show_hidden=1`, and assert no `.velo` entry and no path containing `/.velo`.

Also: with `show_hidden=1`, an unrelated `.hidden-dir` still appears (the new
rule is specific, not a blanket hidden ban). `rgrep` argv contains `!.velo`;
the fallback walker skips it; the Changes walk records no `.velo` path; markdown
discovery has no `.velo` ref.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/server/ -run TestHandleFileTree_HidesVelo -v`
Expected: FAIL — `.velo` appears.

- [ ] **Step 3: Add the hard exclusions**

- `handler_files.go`: in the tree walk, before the `showHidden` branch, return `filepath.SkipDir` for a directory named `.velo`. In the `os.ReadDir` listing, `continue` for the same name before the `showHidden` check. Do not add it to `ignoredDirNames` alone; that map is gated on `!showHidden`.
- `rgrep.go`: add `"--glob", "!.velo"` beside `!.git` and `!node_modules`.
- `search.go`: both fallback walkers skip a directory whose name is `.velo`.
- `changes/bash.go`: add `".velo": {}` to `noiseDirNames`.
- `md_discovery.go`: add `.velo` to the explicit hidden-directory list.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/server/ -run TestHandleFileTree_HidesVelo -v`
Run: `go test ./internal/tool/ ./internal/changes/ ./internal/agent/ -run 'Test.*Velo|TestRgrep|TestSearch|TestStatBashRecorder' -count=1`
Expected: PASS. The exact test names follow each package's existing naming; run
the whole packages if the filter is too narrow.

- [ ] **Step 5: Verify no catalog or search path regressed**

Run: `go test ./internal/tool/ ./internal/server/ -count=1`
Expected: PASS.
