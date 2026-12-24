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

- **Enter** runs the expression unless an IME composition is active (`nativeEvent.isComposing` is true) or the browser reports the IME process key (`nativeEvent.keyCode === 229`); some browsers send a confirming Enter after `compositionend`, so that key is ignored too.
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

`BrowserPanel` only dispatches when the Chrome viewport is actually mounted (`showSurface && host !== null && base !== null`); otherwise it pushes an error console row "No browser page is connected — script not run".

`ChromeViewport`'s `cdp:send` handler intercepts `t: "eval"` and calls `useCdpSocket.sendEval(expression)`. `sendEval` returns false and sends nothing when the CDP socket is not open — an eval is never queued, because a queued eval could run later against a different page after a reconnect. On false, `ChromeViewport` pushes an error console row "Console is not connected — script not run". Otherwise the eval is forwarded to the per-`stateKey` `__cdp` WebSocket. `sendEval` generates the request id itself (`eval-<n>`) and `CdpClientMessage` in `web/src/components/Browser/cdpProtocol.ts` carries `{ t: "eval"; requestId: string; expression: string }`.

On the server (`internal/browse/cdpsocket.go`, `clientMsg.Expression`), the `eval` case asserts the optional `ConsoleEval(context.Context, string) (string, bool, error)` interface on the target and queues `evalRequest{requestID, expression}` on a per-connection buffered `evalQueue` (64). A single eval worker (`crashguard.Go`) per `ServeCDP` connection consumes the queue in submission order and runs one `ConsoleEval` at a time under the 30 s `consoleEvalTimeout` context (which covers an awaited promise too), so a later script sees the state an earlier one set and results arrive in submission order. Results are correlated by `requestId` and sent with `sendBlocking`, so frame bursts cannot drop them; the single FIFO preserves enqueue order only. Page console rows are a separate best-effort telemetry stream (lossy CDP subscription to `Target.handleConsole` in its own goroutine plus `cdpSink.Console` trySend and an async handler), so they may be dropped and are not ordered relative to the evalResult — a script's console rows can arrive after the evalResult or not at all. If the queue is full, the reader loop never blocks; the overflow request gets a correlated error reply `{t: "evalResult", requestId, level: "error", text: "Console eval queue is full — script not run"}` sent through its own `crashguard.Go` plus a blocking send.

The eval worker applies a navigation-generation guard: each `evalRequest` is stamped with the target's main-frame navigation generation (`NavigationGen()`, `mainFrameGen` under the target mutex) at enqueue. Before running, the worker compares the stamped generation with the current one; if the top-level document changed while the eval waited, it replies with an error-level `{t: "evalResult", requestId, level: "error", text: "Page navigated — script not run"}` and never calls `ConsoleEval`, so queued scripts cannot run against a new page. The generation increments on observed main-frame `Page.frameNavigated` events, on requested `Navigate`/`Reload`, and on valid `Back`/`Forward` history changes; child-frame navigation and same-document navigations do not bump it.

The result is a dedicated correlated message `{t: "evalResult", requestId, level: "log"|"error", text, ts}` — NOT an ordinary `console` message. `useCdpSocket` handles `evalResult`: it deletes the matching pending request and pushes a console row via `browserActions.pushConsole`, so results share the console ring and level filters while staying correlated to their submission. If the target does not implement `ConsoleEval`, the server sends an error-level result "Script execution is not available on this tab"; transport errors are reported as error-level text. A synchronous script keeps running in the page after the wait is abandoned, and a never-settling promise is abandoned at the 30 s deadline (the context deadline is respected by the CDP call).

Drop handling: `cdpSocketEntry.send` is a single FIFO channel that is never closed; a separate `done` channel is closed once (idempotent) by `closeDone()`. The writer goroutine drains all already-buffered messages before exiting on `done`, and closes `done` in its own defer as well, so both teardown and early writer exit (e.g. the `isClose` frame on supersede) wake blocked senders. `trySend` stays non-blocking for frames and console events; `sendBlocking` waits for a slot or `done` instead of dropping (no send-on-closed panic; a blocked sender gets the next free slot, so frame `trySend`s cannot starve it). The eval worker sends results with `sendBlocking`, so frame bursts do not drop results. The eval worker's context (`evalCtx`) is cancelled when the writer exits or the connection tears down, so a superseded or closed socket cancels an in-flight eval instead of waiting out the timeout.

Reconnect/loss: a result still cannot cross a closed socket. `useCdpSocket` tracks pending eval request ids per socket; if that socket closes before the `evalResult` arrives (reconnect, detached, or unmount), it pushes one error console row per pending eval: `Console connection closed before this script's result arrived — it may have run: <single-line expression preview, 80 chars max>`. So the loss is reported, not silent; the old result is not recovered.

`*cdp.Target.ConsoleEval` (`internal/browse/cdp/console_log.go`) calls `Runtime.evaluate` on the target's main session with `expression`, `returnByValue: false`, `replMode: true`, `awaitPromise: true`, and `userGesture: true`. REPL mode lets a recalled script redeclare `let`/`const` without a `SyntaxError` and supports top-level `await`. Because REPL mode returns a Promise object instead of resolving it, a result with `subtype: "promise"` and an `objectId` is awaited explicitly with `Runtime.awaitPromise` (returnByValue false); a rejected promise's `exceptionDetails` is reported as error text. Object handles are released with `Runtime.releaseObject` (best effort, fresh 2s context) for the evaluate result, the awaited result, the exception's remote object, and the promise handle.

Result formatting (`consoleEvalScalarText`, `consoleEvalResultText`, `consoleSerializeFn`): primitives/`undefined`/`null`/unserializable values print as before; plain `className: "Object"` objects and `className: "Array"` (subtype array) are serialized through `Runtime.callFunctionOn` with a `JSON.stringify` replacer that marks cycles as `"[Circular]"` (and returns null on failure, falling back to the CDP description). DOM nodes keep their CDP description (e.g. `body`), Window prints `Window`, Map/Set/Date/Error/RegExp print their CDP description. A class result that is not `Object`/`Array` is never walked by the serializer (walking `window` would be huge).

Text is truncated to `consoleTextRunes` (1000 runes) and the truncated row now appends `…` so the cut is visible (999 runes + ellipsis = 1000). Result text is not executed or interpreted by the SPA; React escapes it.

## Scope

This is the human-facing embedded browser panel's own console prompt, distinct from the agent `browser` tool's `eval` action and the human-only `cdp`/`command` escape hatches. It has no permission ask because a human is typing directly in the browser tab. The evaluation runs in the page's main world on that tab's own Chrome session (local or remote host, same per-`stateKey` socket).

## Tests

- `web/src/components/Browser/DevConsole.test.tsx` — Enter/Shift+Enter, Ctrl+Enter + Run button + blank ignored, IME (`isComposing` and `keyCode === 229`), history + draft restore, multiline first/last-line boundaries, selection.
- `web/src/components/Browser/BrowserPanel.test.tsx` — eval dispatch only when the viewport is mounted (`showSurface && host !== null && base !== null`), the no-viewport error row, and the `> expression` echo via `pushConsole`.
- `web/src/components/Browser/useCdpSocket.test.tsx` — `sendEval` returns false and sends nothing when the CDP socket is not open (never queued).
- `web/src/components/Browser/ChromeViewport.test.tsx` — eval forwarding to `sendEval`, the "Console is not connected — script not run" error row on a closed socket, and per-`stateKey` isolation.
- `internal/browse/cdpsocket_test.go` — `TestCDP_EvalRunsScriptAndReportsResults` (requestId-correlated evalResult for log/error/transport), `TestCDP_EvalsRunInSubmissionOrder` (second eval does not start while the first is gated; results keep order), `TestCDP_EvalResultFollowsScriptConsoleLogs` (pins FIFO order only when a synthetic console event is enqueued synchronously during the eval — it does not cover the real CDP console path; page console rows via `Runtime.consoleAPICalled`/`Target.handleConsole` are lossy and unordered relative to the evalResult), `TestCDPSocketEntryBlockingSendWaitsForSpace` (full buffer: a blocked sender is served before a frame `trySend`), `TestCDPSocketEntryBlockingSendWakesOnClose` (`closeDone` wakes with `false`, `trySend` after teardown is safe, `closeDone` is idempotent), `TestCDP_SupersedeCancelsBlockedEval` (superseding the socket cancels the old blocked eval), `TestCDP_QueuedEvalSkipsAfterNavigation` (a queued eval never runs after the top-level page navigated; an error-level `evalResult` "Page navigated — script not run" is returned instead).
- `web/src/components/Browser/useCdpSocket.test.tsx` — `sendEval` generates `eval-<n>` and sends a correlated `eval` frame only while the socket is open (never queued); `evalResult` routes to `consoleEvents` keyed by requestId and clears the pending eval; a socket close before `evalResult` pushes one error console row per pending eval with an 80-char single-line expression preview.
- `internal/browse/cdp/console_log_test.go` — `TestConsoleEvalRunsInMainWorldAndFormatsValues`: replMode/reference evaluate params, object/array serialization, DOM/Window/Map descriptions, promise awaiting + rejection, `releaseObject` calls, serializer fallback, ellipsis truncation; `TestNavigationGenTracksMainFrameNavigations` (`NavigationGen` bumps on main-frame `Page.frameNavigated`, `Navigate`/`Reload`, and valid `Back`/`Forward`; child-frame and same-document navs do not).
- `internal/browse/cdp/console_eval_chrome_test.go` — `TestConsoleEvalRealChrome` (gated on `OCODE_CHROME_PATH`): replay/redeclare, top-level await, promises, circular objects, DOM/Window/Map, thrown values, and the never-settling deadline.

The Go tests ran with `go test -race`.

## Known limits

- A reconnect (or detach/unmount) mid-eval cannot deliver the result to the old socket: each pending eval is reported as lost with an error console row (`Console connection closed before this script's result arrived — it may have run: <single-line preview, 80 chars max>`); the pending result is reported lost but not recovered, and a script may still be running in the page.
- Serialized evals mean one slow or never-settling promise delays every later queued eval up to the 30 s `consoleEvalTimeout`; a synchronous script keeps running in the page after the wait is abandoned.
- Queue overflow: more than 64 queued evals is rejected with a correlated error row `"Console eval queue is full — script not run"` rather than being dropped silently.
- Script console rows are lossy and unordered: page console output (`Runtime.consoleAPICalled`) arrives through CDP's lossy `Target.handleConsole` subscription in its own goroutine, then `cdpSink.Console` trySend and an async handler, so rows can be dropped and can arrive after the evalResult — only eval results are ordered (submission order, correlated by `requestId`) and protected from frame-pressure drops (`sendBlocking`).

The prompt has not been checked live in the running app.
