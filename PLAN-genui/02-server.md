# 02 — Server

Anchors: `internal/server/handler_questions.go`, `handler_session_state.go`, `handler.go` (OnMessage emit),
`agent_session.go` (`findPendingSession`, `rewriteAskResult`, `dispatchAskContinuation`), `event_bus.go`.

1. Generalise `parseQuestionAsk` / `isQuestionAsk` / `tailIsQuestionAsk` / `QuestionEvent` to carry `kind`
   and, for `ui`, the spec and hook name read from the tool call. Default kind is `question`, so existing
   payloads and tests are unchanged. Run `handler_questions_test.go` now.
2. `pendingAsksFromMessages` returns ui asks in the same `questions` list with `kind: "ui"`.
3. `HandleAnswerQuestion`: for kind `ui`, answers are opaque JSON. Validate BEFORE anything runs:
   `$bindState` pointer paths collected from the spec (plus `spec.state`), value types, total size cap.
   The handler rewrites the row synchronously to a no-sentinel interim result, so `/state` never re-lists the ask. Reject with 400 on mismatch.
   The `/rc` bridge, `parkedQuestionFor` and Pulse/peer paths refuse kind `ui` (part 05).
4. Continuation: in `dispatchAskContinuation`, after the 202 and `question_resolved` broadcast, if the ask has a
   hook name: run the hook (part 04) with a deadline under the turn context (Stop cancels it). Build the result
   JSON, then replace the interim row with the final result, broadcast `messages`, then Step. A hook failure or timeout
   is recorded in `hook.error` and the turn still resumes so the model sees it. Never silently drop it.
5. Heartbeat (`startTurnHeartbeat`) covers the hook wait. Cancel must not leave a running child process.
6. Dismiss and dismiss-on-type reuse the question path unchanged.
