---
type: Concept
title: Deferred /rc requests while the TUI is busy
description: How a web /rc request that arrives while the TUI is streaming, running a shell command or holding an ask is deferred and replayed, why deferral leaves the listener unarmed, and why a rewind request is refused with 503 instead of deferred.
resource: internal/tui/model.go
tags:
  - tui
  - rc-bridge
  - web
  - rewind
timestamp: 2026-12-09T05:07:33Z
status: active
---
# Deferred /rc requests while the TUI is busy

A TUI running `/rc` shares its session with the web UI. Web requests reach the TUI
through `rcCh` (`internal/tui/model.go:25499`, `make(chan server.RCRequest, 4)`), and a
single listener armed by `waitForRCRequest` receives them. The `rcRequestMsg` handler
(`model.go:5206`) must never start an agent turn while another one is running: calling
`askAgent` there would start a second concurrent agent loop. A busy request is
deferred instead.

## What counts as busy

`rcRequestBusy()` (`model.go:17674`) is true when any of these holds:

- a streaming turn (`m.streaming`);
- a `!` shell command in flight (`shellInFlight()`);
- an open permission or question ask (`anyAskPending()`).

A peer pause is **not** busy. The request runs, and `markHumanTurn` (`model.go:203`)
clears `peerPausedBy`, because a human-originated turn lifts a peer pause.

## Deferral

A request that is not a rewind, arriving while busy, is appended to
`deferredRCRequests` (`model.go:5239`; field at `model.go:1512`) and logged. It gets no
reply yet.

Deferral **consumes** the `/rc` listener and does not re-arm it. While a request is
deferred, no listener is armed. Later web requests wait in `rcCh`. The buffer holds
four. When it is full, the server's non-blocking send takes its `default` branch and
returns `503 TUI is busy, try again` (`internal/server/handler.go:1935`; the SSE path
does the same at `internal/server/handler_sse.go:161`).

## Replay and re-arming

- `replayDeferredRCRequest()` (`model.go:17699`) starts one deferred request per
  busy-to-idle transition, in arrival order. It returns nil while the session is still
  busy, which leaves the request for the transition that clears it. The transitions that
  call it are the stream-done arms (including cancel and error), the shell-finished
  handler, the compaction drain tail, and the RC-turn settle.
- `rcSettleListen()` (`model.go:17683`) is the tail of every RC-turn settle. It replays
  the next deferred request if there is one. Otherwise it re-arms the single `/rc`
  listener, and it does so only when no deferred request is waiting.

A replayed turn does not re-arm the listener itself. Its own settle does, so exactly one
listener is armed at a time. If a deferred request is still waiting on an open ask, the
listener stays unarmed until the transition that clears the ask replays it.

## Rewind requests are never deferred

A request that carries a `RewindToken` and arrives while busy is refused, not queued
(`model.go:5221-5231`). The TUI sends `session.ErrPendingRewindBusy` on the request's
`AckCh` and does not add it to the deferred list.

The reason is the HTTP handler's timeout. The rewind branch of the handler sends to
`rcCh` and then waits only 10 s on the ack (`internal/server/handler.go:1871-1873`). A
rewind replayed later would commit a rewind the client already got a timeout for.

`pendingRewindHTTPError` (`internal/server/handler_rewind.go:101`) maps
`ErrPendingRewindBusy` to `503 TUI is busy, try again`. The web client keeps its
restore token armed on a 503 and asks the user to retry
(`web/src/hooks/useChat.ts:246`). The error is a server contract
(`internal/session/pending_rewind.go:63`): any other consumer of a bridged rewind error
must treat it as retryable, not terminal.

## Tests

`internal/tui/rc_deferred_update_test.go` covers the deferral path: deferral while
streaming and while the queue is blocked, the idle run, a peer-paused idle run, a
rewind refused rather than queued, the unarmed listener during deferral, replay at
stream-done and shell-finished, and in-order replay with one listener. The rewind
commit paths are in `internal/tui/rc_rewind_test.go` and
`internal/tui/rc_rewind_update_test.go`. These tests are stubbed; no live web-to-TUI
run is cited here.

## Related

- [Session rekey and /reset-id](session-rekey-reset-id.md): a bridged `/rc` session refuses `/reset-id`.
- [TUI slash command queuing](tui-slash-command-queuing.md): the queue rule for typed input.
- [Question dismiss and reopen](question-dismiss-reopen-answer.md): how `/rc` answers a question ask.
