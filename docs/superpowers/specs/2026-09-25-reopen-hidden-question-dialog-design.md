---
type: Design
title: Reopen a locally hidden question dialog
description: 'Implemented design spec: locally hide the QuestionDialog via X/Escape with request-ID-scoped hidden state and reopen it from the transcript''s Open question button.'
tags:
  - web
  - desktop
  - dialog
  - question
  - design
  - state
timestamp: 2026-11-02T04:00:00Z
---
# Reopen a locally hidden question dialog — design

Date: 2026-09-25
Status: **implemented (2026-09-25).** The request-ID-scoped hidden state, the local X/Escape hide, the renamed final action, and the transcript reopen all shipped; see *As-built* below.

## As-built

- Store: `SessionSlice.hiddenQuestionRequestId` (`web/src/stores/chatStore.tsx:240`) with `QUESTION_HIDE` / `QUESTION_SHOW` actions (`:446-447`) and stale-ID guards in the reducer (`:890-916`). `QUESTION_REQUEST` preserves a hide for the same `request_id` (`:890-894`); `QUESTION_ANSWERED` / `QUESTION_DISMISSED` / `QUESTION_RESOLVED` clear only the matching id (`:966`, `:1004`); reset clears it (`:1146`) and `REKEY_SESSION` drops it (`:1020`).
- App: visibility is derived as designed (`web/src/App.tsx:236-237`, `App.tsx:2967-2969` — `pendingQuestion && hiddenQuestionRequestId !== pendingQuestion.request_id && sessionAskVisible`).
- Dialog: `QuestionDialog` takes separate `onHide` (X/Escape, local, no network) and `onCancel` ("Don't answer", still server-final) (`web/src/components/Chat/QuestionDialog.tsx:35`, `:188-197`, `:324`); overlay clicks stay suppressed (`:273-276`).
- Reopen: the transcript's existing **Open question** action dispatches `QUESTION_SHOW` (`web/src/components/Chat/ChatPanel.tsx:1867`).
- **Amendment (2026-10-09) — reopen affordance for a hidden mid-turn ask.** A question ask pauses the turn, so the committed turn-end `messages` broadcast never lands while the ask is pending; the ask's tool card then exists only in the live buffer, which had no reopen affordance. Three `ChatPanel.tsx` changes shipped: (1) the render-entries memo (~`:385`) derives an entry-level `pendingQuestion` from the session's `hiddenQuestionRequestId`/`pendingQuestion` when the transcript sentinel is absent or unparseable, so the committed transcript-level Open question button still renders after an X/Escape hide; (2) that memo's dependency list is now `[messages, slice.hiddenQuestionRequestId, slice.pendingQuestion]` (was `[messages]` only) so the hide triggers the recompute; (3) the live-buffer `ToolBlock` (~`:1912–1928`) now passes `onOpenQuestion` (the same `QUESTION_SHOW` dispatch) when the live part is the pending question's call. No store, server, or approved-behavior change.
- Tests: `web/src/App.askDialogScope.test.tsx`, `web/src/components/Chat/QuestionDialog.test.tsx`, and the `QUESTION_HIDE`/`QUESTION_SHOW` cases in `web/src/stores/chatStore.test.tsx`.
- No backend change, as the design required.

## Problem

The web/desktop `QuestionDialog` already has an `Open question` button for an
unanswered question sentinel, but X/Escape/Cancel all call the server
dismissal endpoint (`/api/questions/cancel`). That rewrites the sentinel to
`QuestionDismissedResult`, clears `pendingQuestion`, releases the pending ask,
and makes reopening impossible. The user wants a button to redisplay an
accidentally dismissed question.

## Approved behavior

1. X and Escape locally hide the dialog without calling
   `/api/questions/cancel`; the server prompt remains pending.
2. The footer destructive action is renamed from `Cancel` to `Don't answer`
   and retains the existing final server-side dismissal semantics.
3. Overlay click remains prevented.
4. The transcript's existing `Open question` button clears the local hidden
   state and reopens the same request.
5. A new request opens normally. Recovery/reconciliation of the SAME request
   must not defeat a local hide. This requires request-ID-scoped hidden state
   rather than a global transient boolean.
6. A final answer, final don't-answer, resolved/superseded request, reset, or
   rekey clears the hidden state with pending state.
7. Navigating away does not discard the hidden state; returning to Chat keeps
   the question pending and the user can use `Open question`.

## State / data flow

- Add request-ID-scoped `hiddenQuestionRequestId: string | null` (or
  equivalently precise naming) to `SessionSlice` (`web/src/stores/chatStore.tsx`).
- Add explicit store actions such as `QUESTION_HIDE` and `QUESTION_SHOW`; use
  request IDs and stale-ID guards.
- `QUESTION_REQUEST` hydrates `pendingQuestion`. It opens a new ID, but
  preserves hidden state when re-requesting the same already-hidden ID.
  `QUESTION_SHOW` is the explicit user reopen path.
- `QUESTION_HIDE` marks only the matching pending request hidden and is a
  no-op for stale IDs.
- `QUESTION_RESOLVED`, `QUESTION_ANSWERED`, and `QUESTION_DISMISSED` clear
  hidden state only for the matching current request; broad
  resolution/reset/rekey clears it safely.
- App derives dialog visibility from
  `pendingQuestion && hiddenQuestionRequestId !== pendingQuestion.request_id && sessionAskVisible`.
- `QuestionDialog` (`web/src/components/Chat/QuestionDialog.tsx`) receives
  separate `onHide` (X/Escape) and `onCancel` (Don't answer) callbacks.
  `onHide` is synchronous/local; `onCancel` retains async failure behavior.
- ChatPanel's existing `Open question` button dispatches explicit show rather
  than a synthetic fresh request.

## Error / consistency handling

- Local hide cannot fail and performs no network call.
- Final `Don't answer` keeps current loading suppression, error reporting,
  stale 404/409 handling, optimistic transcript rewrite, and server broadcast
  behavior.
- A recovered pending ask can still be answered after reopening; if it became
  stale, the existing answer path's 404/409 logic clears it.
- Hidden state is session-local UI state and must never be persisted as prompt
  state.

## Components / files expected

- `web/src/stores/chatStore.tsx` — SessionSlice: field, actions, reducer,
  initialization, reset, rekey.
- `web/src/hooks/useChat.ts` — selector and hide callback if needed.
- `web/src/App.tsx` — dialog open derivation.
- `web/src/components/Chat/QuestionDialog.tsx` — callbacks/labels.
- `web/src/components/Chat/ChatPanel.tsx` — open button dispatches show.
- Focused tests for each of the above.

No backend endpoint/schema/API change.

## Testing / TDD

Write failing tests first.

- Store tests: hide/show matching IDs, stale hide/show no-op, same-ID
  recovery remains hidden, new-ID recovery opens, answer/dismiss/resolved/
  reset/rekey cleanup.
- QuestionDialog tests: X/Escape call `onHide` and not `onCancel`; `Don't
  answer` calls `onCancel`; loading behavior unchanged.
- ChatPanel test: existing `Open question` action shows same hidden request.
- App/scope regression: hidden ask does not mount while another surface is
  active and returns as hidden, not auto-open.
- Run targeted Vitest, typecheck, and relevant full Chat/App suites. Account
  for known unrelated concurrent-WIP failures by reporting exact fail sets.

## Documentation

- Update inline comments and `skills/ocode-web/SKILL.md` during
  implementation.
- The OKF docs already align; note that the recovery-path caveat
  (`gotchas/pending-ask-recovery-live-session-state.md` — recovery currently
  reopens unconditionally) is addressed by request-scoped hidden state: a
  recovery re-dispatch of the same `request_id` preserves the local hide.
- No public API/schema/migration.

## Non-goals

- ~~No reversible server dismissal (the server-side `Don't answer` stays final).~~ Reversed 2026-11-02, see Amendment 2026-11-02.
- No read-only history viewer for dismissed questions.
- ~~No backend changes (endpoint, schema, or broadcast).~~ Narrowed 2026-11-02: the answer path accepts a dismissed tail and loads the session first, see Amendment 2026-11-02.
- No TUI behavior change.

## Amendment 2026-11-02: dismissed question is reopenable

Date: 2026-11-02. This amendment supersedes the two struck non-goals above and the "final server-side dismissal" wording in Approved behavior item 2. Shipped on the web and desktop client and in the server answer path.

- **Reopen from the card.** While the dismissed `question` call is the trailing tool round, its transcript card shows the header "dismissed · you can still answer" and an `Answer question` button. The button is hidden while a turn is active.
- **Client-local reopen.** Clicking the button dispatches `QUESTION_REQUEST` with a prompt rebuilt from the call's arguments and `reopened: true`. Closing a reopened prompt dispatches `QUESTION_RESOLVED` without an API call. It does not ring the attention sound.
- **Answer through the unchanged endpoint.** Submitting uses `POST /api/questions`. `applyQuestionAnswer` and the `HandleAnswerQuestion` lookup accept a dismissed tail. A request with `session_id` loads the session from disk first, so the answer works after a server restart.
- **Cancel endpoint unchanged.** `POST /api/questions/cancel` behaves as before. A repeat dismissal returns 404 because the row no longer matches the pending-sentinel lookup.
- **Known gap.** The TUI `/rc` bridge drops an answer for an already-dismissed prompt. Tracked in `TODO.md`.

Design rationale and the gate on both sides: [question dismiss, reopen and answer](../../concepts/question-dismiss-reopen-answer.md).
