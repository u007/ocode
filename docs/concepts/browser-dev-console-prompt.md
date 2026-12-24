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

`ChromeViewport`'s `cdp:send` handler intercepts `t: "eval"` and calls `useCdpSocket.sendEval(expression)`. `sendEval` returns false and sends nothing when the CDP socket is not open — an eval is never queued, because a queued eval could run later against a different page after a reconnect. On false, `ChromeViewport` pushes an error console row "Console is not connected — script not run". Otherwise the eval is forwarded to the per-`stateKey` `__cdp` WebSocket. `CdpClientMessage` in `web/src/components/Browser/cdpProtocol.ts` gained `{ t: "eval"; expression: string }`.

On the server (`internal/browse/cdpsocket.go`, `clientMsg.Expression`), the `eval` case asserts the optional `ConsoleEval(context.Context, string) (string, bool, error)` interface on the target, runs it via `crashguard.Go` off the reader loop under the 30 s `consoleEvalTimeout` context (which covers an awaited promise too), and sends the outcome as an ordinary `{t: "console", level: "log"|"error", args: [text], ts}` message via `entry.trySend`. There is no new server→client message type: `useCdpSocket` already routes `console` messages to `browserActions.pushConsole`, so results share the console ring and level filters. If the target does not implement `ConsoleEval`, the server sends an error console event "Script execution is not available on this tab"; transport errors are reported as error-level console text. A synchronous script keeps running in the page after the wait is abandoned, and a never-settling promise is abandoned at the caller's deadline (the context deadline is respected by the CDP call).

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
- `internal/browse/cdpsocket_test.go` — `TestCDP_EvalRunsScriptAndReportsConsoleEvents`: exact multiline expression forwarded, log result, script error, transport error.
- `internal/browse/cdp/console_log_test.go` — `TestConsoleEvalRunsInMainWorldAndFormatsValues`: replMode/reference evaluate params, object/array serialization, DOM/Window/Map descriptions, promise awaiting + rejection, `releaseObject` calls, serializer fallback, ellipsis truncation.
- `internal/browse/cdp/console_eval_chrome_test.go` — `TestConsoleEvalRealChrome` (gated on `OCODE_CHROME_PATH`): replay/redeclare, top-level await, promises, circular objects, DOM/Window/Map, thrown values, and the never-settling deadline.

## Known limits

Eval result console rows use the shared 32-slot socket buffer and `trySend` (like all console events), so a result can be dropped under heavy frame pressure or if the socket reconnects mid-eval. Each eval runs in its own goroutine, so rapid submissions can complete out of order — results have no correlation id.
