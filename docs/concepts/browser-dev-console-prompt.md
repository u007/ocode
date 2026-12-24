---
type: Concept
title: Browser DevConsole console prompt
description: The human-facing multiline script prompt below the DevConsole Console tab's output — Enter/Ctrl+Enter run, Shift+Enter newline, ArrowUp/Down history with draft restore, and how expressions reach the page over CDP.
resource: web/src/components/Browser/DevConsole.tsx; internal/browse/cdpsocket.go; internal/browse/cdp/console_log.go
tags:
  - concept
  - web
  - browser
  - devtools
  - console
timestamp: 2026-12-24T13:31:54Z
---

# Browser DevConsole console prompt

The embedded browser's DevConsole has a Console tab whose output log is followed by a fixed multiline textarea prompt (`onEvaluate` prop in `web/src/components/Browser/DevConsole.tsx`). A human types a JavaScript expression there and runs it against the page; the echo and the result both land in the same filtered, ring-capped console output.

## Entering and running an expression

- **Enter** runs the expression when the IME composition is not active (`nativeEvent.isComposing` is false).
- **Ctrl/Cmd+Enter** also runs it, an alternative for keyboards where the plain Enter binding is awkward.
- **Shift+Enter** inserts a newline without running, so multiline expressions can be composed.
- **Blank or whitespace-only input** is ignored, and the Run button is disabled while the textarea is empty.
- The textarea **auto-grows** with the number of lines, up to `CONSOLE_INPUT_MAX_ROWS` (6) lines.
- Console rows render with `whitespace-pre-wrap`, so multiline expressions and multiline results keep their newlines.

## History

History is component state, scoped to one mounted DevConsole, capped at 200 entries, and consecutive duplicate expressions are not stored.

- **ArrowUp** recalls older expressions, but only when the selection is collapsed and the caret is on the first line (no newline before the caret). Recalled text places the caret at the end.
- **ArrowDown** moves forward through history and restores the unsent draft from the last line.
- Arrow keys inside deeper lines move the caret normally; with a selection active, history is not touched.

## How an expression reaches the page

`BrowserPanel` passes `onEvaluate`. On submit it:

1. pushes a `> <expression>` console event into `browserActions.pushConsole`, so the echo lands in the same filtered/ring-capped console output; and
2. dispatches a `window` event `cdp:send` with `{t: "eval", expression, stateKey}`.

`ChromeViewport` forwards `cdp:send` to the per-`stateKey` `__cdp` WebSocket. `CdpClientMessage` in `web/src/components/Browser/cdpProtocol.ts` gained `{ t: "eval"; expression: string }`.

On the server (`internal/browse/cdpsocket.go`, `clientMsg.Expression`), the `eval` case asserts the optional `ConsoleEval(context.Context, string) (string, bool, error)` interface on the target, runs it via `crashguard.Go` off the reader loop under a 30 s `consoleEvalTimeout` context, and sends the outcome as an ordinary `{t: "console", level: "log"|"error", args: [text], ts}` message via `entry.trySend`. There is no new server→client message type: `useCdpSocket` already routes `console` messages to `browserActions.pushConsole`, so results share the console ring and level filters. If the target does not implement `ConsoleEval`, the server sends an error console event "Script execution is not available on this tab"; transport errors are reported as error-level console text.

`*cdp.Target.ConsoleEval` (`internal/browse/cdp/console_log.go`) calls `Runtime.evaluate` on the target's main session with `expression`, `returnByValue: true`, `awaitPromise: true`, and `userGesture: true`. Result formatting (`consoleEvalText`): strings print raw, objects/arrays print as compact JSON, `undefined`/`null`/unserializable values (NaN, Infinity, -0) print their names with a description fallback. A script exception sets `isError` and uses `exceptionDetails.exception.description` (or text/value fallback, default "Uncaught"). Text is truncated to `consoleTextRunes` (1000 runes), like console entries. Result text is not executed or interpreted by the SPA; React escapes it.

## Scope

This is the human-facing embedded browser panel's own console prompt, distinct from the agent `browser` tool's `eval` action and the human-only `cdp`/`command` escape hatches. It has no permission ask because a human is typing directly in the browser tab. The evaluation runs in the page's main world on that tab's own Chrome session (local or remote host, same per-`stateKey` socket).

## Tests

- `web/src/components/Browser/DevConsole.test.tsx` — Enter/Shift+Enter, Ctrl+Enter + Run button + blank ignored, IME, history + draft restore, multiline first/last-line boundaries, selection.
- `web/src/components/Browser/BrowserPanel.test.tsx` — submitting dispatches `{t:"eval", expression, stateKey}` and echoes `> expression` via `pushConsole`.
- `internal/browse/cdpsocket_test.go` — `TestCDP_EvalRunsScriptAndReportsConsoleEvents`: exact multiline expression forwarded, log result, script error, transport error.
- `internal/browse/cdp/console_log_test.go` — `TestConsoleEvalRunsInMainWorldAndFormatsValues`: flags/session, value formatting cases, exception description/thrown value, truncation, CDP failure.
