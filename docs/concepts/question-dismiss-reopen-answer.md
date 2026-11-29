---
type: Concept
title: Question dismiss, reopen and answer
description: Three states of a question tool result, who may move between them (a typed message dismisses an open prompt), the trailing-round gate on server and client, and why reopen is client-local.
resource: internal/server/handler_questions.go
tags:
  - chat
  - asks
  - questions
  - server
  - web
timestamp: 2026-11-28T06:50:05Z
status: active
---
A `question` prompt has three states, and the server stores each one in the same tool-result row. A user can dismiss a pending prompt, and since 2026-11-02 can reopen the dismissal from its transcript card and answer it. Reopening is a client-only step. The server only needs to accept the answer.

## The three states

- **Pending.** The tool result is the `QUESTION_PROMPT:` sentinel. `isQuestionAsk` recognises it.
- **Dismissed.** The tool result is the plain prose `tool.QuestionDismissedResult`. `tool.QuestionDismissed` recognises it. Plain prose survives a session load, so a dismissal persists across restarts.
- **Answered.** The tool result is the answers JSON, written by `applyQuestionAnswer`. Answered is terminal.

## Who may transition

| From | To | Entry point | Gate |
| --- | --- | --- | --- |
| pending | dismissed | `HandleDismissQuestion` (`POST /api/questions/cancel`) | sentinel in the trailing tool round |
| pending | dismissed | a typed message: `runTurn` and the legacy `HandleChatStream` call `dismissOpenQuestions` before the user row is appended | sentinel in the trailing tool round, under `as.mu` |
| pending | answered | `HandleAnswerQuestion` (`POST /api/questions`) | pending or dismissed in the trailing tool round |
| dismissed | answered | `HandleAnswerQuestion` | same as above |

A second dismissal and an answer to an already answered row both return 404, because the row no longer matches the lookup predicate. A prompt superseded by a typed message is no longer in the trailing round, so answering it is also 404. A 409 is returned only when the row changes between lookup and apply. The pulse assistant's write tools reuse both handlers, so it can dismiss a pending prompt and answer a dismissed one.

## Gates on both sides

- **Server.** `findPendingSession` scans the trailing tool round, found with `trailingToolRunStart`, and returns the session with `as.mu` held. There is no explicit `turnActive` check on the answer path. A running turn holds `as.mu`, so the answer waits for it: `findPendingSession` polls for up to `pendingSessionLockWait` (3 s), then re-checks the tail under the lock. A lock still held at that bound, for example during the auto-continue question judge, gets 503 with `Retry-After`, never 404, so a live prompt is not treated as superseded. A user message or any later row ends the tool round, which ends the window in which a dismissal can be answered.
- **Client.** `dismissedQuestionFor` in `ChatPanel` attaches a reopen only when the dismissal sits at or after the index from `trailingToolRunStart` in `chatStore`. The `Answer question` button is hidden while `turnActive` is set.

## Why reopening is client-local

The server has no reopen transition. A reopened prompt is a `QuestionRequest` with `reopened: true`, built from the assistant tool call's arguments by `questionsFromToolCallArgs`, and it lives only in the browser's `pendingQuestion`. Four consequences follow:

- `hideQuestion` and `cancelQuestion` in `useChat` close a reopened prompt by dispatching `QUESTION_RESOLVED` without an API call. The transcript card then shows the reopen button again.
- `AttentionSoundBridge` ignores reopened prompts.
- `SET_MESSAGES` and `MERGE_SNAPSHOT` keep a reopened `pendingQuestion`, because the transcript cannot re-derive it.
- Submitting uses the unchanged `submitQuestionAnswers` and `POST /api/questions`. The `QUESTION_ANSWERED` echo rewrites a dismissed result as well.

## Restart and load

When `HandleAnswerQuestion` receives a `session_id`, it calls `getOrCreateAgentSession` before the lookup. That loads the session from disk through `session.LoadForDir`, so an answer works after a server restart. A load failure returns 404. Pending sentinels are a different case, covered by [pending-ask recovery](../gotchas/pending-ask-recovery-live-session-state.md).

A dismissed tail reads as stopped, not interrupted, as described in [interrupted turn notice](interrupted-turn-notice.md). Answering it runs a normal continuation.

## Dismiss, then answer (fixed 2026-11-05)

Before 2026-11-05 an answer to a reopened dismissal never reached disk. `HandleAnswerQuestion` applied it in memory and called `rewriteAskResult`, which persists the rewrite through `session.RewriteAskResultForDir` and `rewriteAskResultRow`. That guard accepted only ask sentinels, so the stored row stayed the dismissal text while memory held the answer. Every later save then diverged from disk, and the chat kept resetting to the question. The guard now accepts a dismissed question too (`isAskSentinel` or `tool.QuestionDismissed`), so the answer persists. The incident, the log markers and the diagnosis recipe are in [session writers conflict recovery](../gotchas/session-writers-conflict-recovery.md).

## A typed message dismisses an open prompt (fixed 2026-11-28)

Before 2026-11-28 a chat message sent while a question prompt was open was accepted. `runTurn` refused only on a permission ask, so the user row landed after the unanswered `QUESTION_PROMPT` sentinel. That sentinel then fell outside the trailing tool round, so `applyQuestionAnswer` and the pending-ask scan could no longer match it. The prompt could not be answered, and its transcript card read "awaiting your answer" forever.

Now a typed message is a dismissal. `dismissOpenQuestions` (`internal/server/handler_questions.go`) runs before the user row is appended, in both `runTurn` (when not `retryLast`) and the legacy `HandleChatStream`. It rewrites every unanswered question sentinel in the trailing tool round to `tool.QuestionDismissedResult` in memory, mirrors each rewrite with `rewriteAskResult`, broadcasts `question_resolved` per request id, and sends one `messages` snapshot. The send is not refused with 409. The permission refusal is unchanged. The queue path is also unchanged: a queued message still waits for the answer.

The web client matches this. `ChatPanel` fills the pending question and permission maps only from the trailing tool round. A superseded question sentinel before that round renders as a dismissed, non-reopenable result (`QUESTION_DISMISSED_RESULT`), so its card settles instead of waiting.

Sessions stranded before the fix keep their sentinel rows on disk. The client settles their cards, but no stored row is rewritten, and no migration has been run.

## Known gap

In `/rc` bridge mode the server forwards the answer to the TUI. The TUI matches a resolution only against `m.rcPendingQuestion` (the `rcResolveMsg` branch in `internal/tui/model.go`), which is nil after a dismissal, so it drops the answer. This is tracked in `TODO.md`.

## Tests

- `TestApplyQuestionAnswerAcceptsDismissedPrompt`
- `TestRewriteAskResultAcceptsDismissedQuestion` (in `internal/session`, the sqlite guard)
- `TestHandleAnswerQuestionAfterDismissResolvesAndContinues`
- `TestHandleAnswerQuestionAfterDismissSupersededIs404`
- `TestHandleAnswerQuestionAfterDismissLoadsSessionFromDisk`
- `TestSendMessageWhileQuestionPendingDismissesIt` (`internal/server/handler_questions_test.go`)
- ChatPanel.test.tsx: "settles a superseded unanswered question as dismissed, not awaiting an answer"

The `TestHandleAnswerQuestionAfterDismissLoadsSessionFromDisk` test asserts only that the session is loaded.
