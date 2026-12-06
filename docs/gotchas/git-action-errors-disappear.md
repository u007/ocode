---
type: Gotcha
title: Git action errors "come out then disappear by themselves" — TUI truncation, sticky status, and background-refresh error clearing
description: 'Root causes of git push errors vanishing instantly: TUI status bar appended the message after a ~250-col hint line so width-truncation deleted it; status messages auto-cleared; gitRunInDir/cmdNetworkOp discarded stderr; and the web GitPanel poll (10s) plus git_status events cleared the error with setError(null). Includes the sticky-error / timeout-success contract.'
resource: internal/tui/git_model.go; web/src/components/Git/GitPanel.tsx
tags:
  - git
  - tui
  - web
  - ux
  - gotcha
  - stderr
  - truncation
timestamp: 2026-12-06T14:08:44Z
---
# Git action errors "come out then disappear by themselves"

Fixed 2026-09-16. Symptom reported as: **"git push comes out error and disappears by itself."**
Two independent root causes (one TUI, one web) plus a missing success signal and lost stderr.

> **Note on scope:** `docs/acp-zed-spec.md` (the file referenced when the bug was reported) is the
> Zed / Agent Client Protocol spec and contains **no git-action content** — it is unrelated to this
> behaviour. This gotcha documents it instead.

## KEY LESSON / GENERAL RULE

1. **When a status/error banner shares a line with a long static hint string, render the message with
   priority and truncate the hint.** Appending the message *after* the hint lets width-truncation
   silently delete the message — the failure "disappears" with no error on screen.
2. **Any background refresh (poll or event) must never clear a user-action error.** If a periodic
   poll calls `setError(null)` at the top of its fetch, error feedback vanishes on a timer.

## 1. TUI — status bar truncation (`internal/tui/git_model.go`, `gitModel.View`)

The status bar was built as:

```go
statusBar = hints + "   " + errorStyle.Render(m.statusMsg)
statusBar = lipgloss.NewStyle().Width(w).MaxHeight(1).Render(statusBar)
```

`renderHints()` for the Changes panel is **~250 columns** (measured), so after width-truncation the
status message was cut off entirely — the error was never visible on screen.

**Fix** (`git_model.go:~2235-2258`): render the status message **first** (hints become the
`default` fallback branch), truncate with `ansi.Truncate(m.statusMsg, w, "…")`, and colour it red when
it is an error. The `filterActive` branch still renders filter state + hints.

**Regression tests:** `TestGitStatusMessageVisibleDespiteLongHints` (fails at the old code; renders
`m.View(80, 20, ...)` and asserts the message appears) and `TestGitStatusMessageTruncatedToWidth`.

## 2. TUI — status lifetime: sticky errors, auto-clearing successes

Errors must be **sticky** (stay until the next git action); successes auto-clear after **5s** (the
on-screen toast). Helpers in `internal/tui/git_model.go`:

- `gitStatusIsError(text)` — classifies from the **text** (`"failed"`, `"error"`, `"cannot "` prefix,
  `"required"` suffix), **not** a stored flag, so it cannot go stale when other code assigns
  `statusMsg` directly (`git_model.go:801`).
- `setGitStatus(text)` — records terminal state; errors are sticky + raise an OS notification,
  successes schedule the timeout (`git_model.go:831`).
- `gitOKDone(text)` / `gitErrDone(text)` — set status then `cmdRefresh()` (`git_model.go:845-852`).
- `gitStatusTimeout()` — 5s → `gitStatusTimeoutMsg{seq}` (`git_model.go:815`).
- `statusSeq` field — a stale timeout from an earlier action cannot wipe a newer message
  (`git_model.go:143-146`, checked at `:1064`).

Every git mutation routes through these: push/pull/fetch, commit, stage/unstage, discard, stash
push/pop/apply/drop, branch create/delete/merge/checkout, hunk apply, gitignore.

**Tests:** `TestGitErrorMessageIsSticky`, `TestGitSuccessAutoClearsAfterTimeout`,
`TestGitStaleStatusTimeoutDoesNotClearNewMessage`, `TestGitOSNotificationOnlyForErrors`,
`TestGitStatusClassifiesErrors`.

## 3. TUI — lost stderr

`gitRunInDir` and `gitRunTimeout` used `cmd.Output()`, which **discards stderr**, so failures surfaced
only as `exit status 128` with no reason. `cmdNetworkOp` read stdout only.

**Fix:** fold stderr into the error text; `cmdNetworkOp` uses `cmd.CombinedOutput()`
(`git_model.go:753-756`). **Test:** `TestGitRunInDirSurfacesStderr` (asserts
`"not a git repository"` appears in the error).

## 4. TUI — OS notification policy

Failures additionally raise a desktop notification via `github.com/gen2brain/beeep` (already a dep,
used for the bell fallback). **Successes deliberately do NOT raise an OS notification** — they would
spam the notification centre; the on-screen 5s status message is the toast. `notifyGitAction` is a
**package-level var** so tests can stub it and never spawn `osascript`/`notify-send`
(`git_model.go:780`).

## 5. WEB — same bug (`web/src/components/Git/GitPanel.tsx`)

`load()` began with `setError(null)` and ran on a **10-second `REFRESH_INTERVAL` poll** and on every
`git_status` eventBus event — so a failed push's error was wiped within seconds.

**Fix:** `load({ background: true })` for the poll and bus-driven refreshes (`GitPanel.tsx:526` poll, `:557-558` bus-driven). Background loads never clear a user-visible error (`if (!background) setError(null)` at `GitPanel.tsx:439` and `:464`) and never surface a transient poll failure (`GitPanel.tsx:512`). Added a green success notice
(`data-testid="git-notice"`, `GitPanel.tsx:1573`) that auto-clears after 5 seconds (`showNotice`, `GitPanel.tsx:416-422`).

**Test:** web regression `"keeps a failed push error visible across background refreshes"` — verified
to fail at the old code via `emitGitStatus()` (invokes the real registered `git_status` handler), and
`GitPanel.test.tsx` is 11/11.

## 6. WEB — sidebar git actions share the toast (`web/src/lib/projectGitActions.ts`)

The sidebar right-click Git fetch / pull / push run `runProjectGitAction(op, target)` outside the Git
tab, so they report through the global `ActionErrorToast`, not the panel's `error` / `notice` state.

- **Not-a-repo pre-check:** `api.getGitStatus` runs first. `is_repo: false` reports
  `"<name> is not a git repo"` as a sticky error and stops before any mutation. Without the check the
  user would get the server's `400 "not a git repository"` (`internal/server/handler_git_actions.go`)
  shown as a git failure.
- **Errors stay, successes clear:** `reportActionError` / `reportActionErrorMessage` set tone `error`
  (no timer). `reportActionNotice` sets tone `success`, which `ActionErrorToast` clears after 5 s. The
  "already running" refusal also uses the success tone, so it clears too. There is one slot: a new
  report replaces the current one.
- **Re-entry:** an in-flight `Set` keyed by host and path refuses a second run on the same project.
- **Refresh frame:** every run ends by publishing a real `GitStatus` on the `git_status` bus
  frame, built by `gitStatusEvent` (`web/src/lib/gitStatusEvent.ts`). A success publishes the
  status the op returned. A failed op re-reads the status from the server and publishes that; if
  the re-read fails, nothing is published, so no frame claims a state nobody read. The
  not-a-repo pre-check publishes the status it read.
- **Delivery:** `emitLocal` (`web/src/lib/eventBus.ts:142`) hands the frame to this window's
  handlers only, for that event name. Each handler is isolated: one that throws is logged with
  `console.error`, and the rest still receive the frame. Every `git_status` listener in the window
  receives it. The GitPanel handler (`GitPanel.tsx:557-558`) matches on `project` only, not `host`.
- **Consumers read a real payload:** the sidebar branch read (`web/src/components/Layout/CoworkSidebar.tsx:314`)
  goes through `branchFromGitStatusEvent`, which throws a named `TypeError` on a payload that is not
  a GitStatus. A producer bug shows up as that logged error, not as an `undefined` branch.
- **Shared commit-count text:** `commitsTransferred` and `networkActionMessage` live in this file.
  `GitPanel.tsx` imports `networkActionMessage` (`GitPanel.tsx:25`), so the toast and the panel cannot
  disagree about how many commits moved.

## Validation

- `internal/tui` suite green
- `internal/server -run TestGit` green
- web `tsc` clean; `GitPanel.test.tsx` 11/11

## Related gotchas

- [`sandbox-git-push-ssh-agent-tty.md`](sandbox-git-push-ssh-agent-tty.md) — why sandbox `git push` can fail (SSH agent / TTY)
- [`git-ext-transport-auto-allow-bypass.md`](git-ext-transport-auto-allow-bypass.md) — git auto-permission security bypass
