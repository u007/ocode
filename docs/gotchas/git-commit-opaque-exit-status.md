---
type: Gotcha
title: '"git commit failed: exit status 1" with no reason (git explains on stdout, not stderr)'
description: git commit writes its reason on stdout; capturing only stderr hides the explanation
tags:
  - git
  - stderr
  - stdout
  - git-runner
  - error-reporting
timestamp: 2026-12-02T12:54:49Z
---
# "git commit failed: exit status 1" with no reason (git explains on stdout, not stderr)

## Symptom

The web/desktop Git panel (and the TUI status bar) showed a bare `git commit failed: exit status 1` with no explanation.

## Root cause

`gitRunInDir` (`internal/server/handler_git.go`) and the TUI twin `runGit` (`internal/tui/git_model.go`) captured stdout with `cmd.Output()` and, on failure, folded **only stderr** into the error.

Git does **not** always put the reason on stderr. `git commit` with nothing staged writes

> "no changes added to commit" (plus the whole "On branch … / Changes not staged" block)

to **STDOUT**. The reason was therefore discarded and the caller surfaced an opaque `exit status 1`.

## Proof (reproduce)

In a scratch repo with an unstaged edit:

```
git commit -m x 2>/dev/null   # prints the explanation, exits 1
git commit -m x 1>/dev/null   # prints nothing, exits 1
```

## Fix / contract

Both runners fold through one shared helper, `gitexec.WithOutput` (`internal/gitexec/gitexec.go`), which uses the same precedence as the remote path (`remoteRunRaw`, `internal/server/handler_remote_work.go`):

> **on failure → prefer stderr, fall back to stdout, then `err.Error()`.**

So the local path now reports, e.g.:

> `git commit failed: exit status 1: On branch main … no changes added to commit (use "git add" and/or "git commit -a")`

The underlying failure is expected git behaviour when nothing is staged; **the bug was the hidden reason, not the failure**.

## Where the contract applies

- Local `gitRunInDir` (server) and `runGit` (TUI) call `gitexec.WithOutput`; remote `remoteRunRaw` shares the precedence but keeps its own fold (it replaces the error with text for transport classification).
- `git log` outside a repo (reason on stderr) still reports "not a git repository" — unaffected.

## The web Git tab does not send an empty-index commit

The web/desktop Commit and Commit & Push buttons, and their Ctrl/⌘+Enter and Ctrl/⌘+Shift+Enter chords, are enabled only when at least one file is **staged**. `canCommit` in `web/src/components/Git/GitPanel.tsx` tests `stagedFiles.length > 0`. It used to test `status.has_changes`, which is also true for unstaged-only or conflicted changes, so the panel could reach the failure above. With nothing staged, both buttons are disabled with the title "Stage changes first". The "Generate commit message" button is not gated this way and still works on unstaged changes.

Why the panel needs the guard: the server commit (`gitCommitLocal`, `internal/server/handler_git_actions.go`) never stages, and the panel always sends an empty path list. A commit with an empty index therefore fails with `no changes added to commit`. A user hit this on a repo whose only change was an unstaged `.gitignore`.

Decision: the panel disables the commit instead of auto-staging everything ("smart commit"). Auto-staging can sweep in files the user did not mean to commit, so staging stays an explicit step.

The server's own behaviour is unchanged. Any other caller of the commit endpoint with an empty index still gets the reason above, and that is the expected git failure.

## Regression tests

- `TestGitCommitFailureSurfacesStdoutReason` (`internal/server/handler_fs_git_test.go`)
- `TestGitRunInDirSurfacesStdoutReason` (`internal/tui/git_model_test.go`)
- `TestWithOutput` (`internal/gitexec/gitexec_test.go`)
- `web/src/components/Git/GitPanel.test.tsx`: "disables both commit buttons and the chords when only unstaged files are present", and "enables Commit with a typed message and a staged file, and commits on click"

Both Go regression tests are mutation-verified: removing the stdout fallback makes them fail with exactly `{"error":"git commit failed: exit status 1"}`.

## Related

- `docs/gotchas/git-action-errors-disappear.md` — covers the **different** TUI stderr-loss bug (a `git status` message disappearing behind long hint strings) and the sticky-error contract.
