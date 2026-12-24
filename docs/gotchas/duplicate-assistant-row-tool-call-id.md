---
type: Gotcha
title: Duplicate assistant rows make provider requests 400 with duplicate tool-call IDs
description: A byte-identical duplicated assistant message in the SQLite transcript makes every provider request 400; dropDuplicateAssistantToolCalls dedups by ID + name + args at send time and re-keys legitimately reused IDs to call_reused_<n>.
resource: internal/agent/client.go
tags: [transcript, tool-calls, provider-request, opencode-go, sqlite, repair]
timestamp: 2026-12-24T11:48:39Z
status: active
---

# Duplicate assistant rows break provider requests with duplicate tool-call IDs

## Symptom

Session `ses_2026-12-21-183725-0df71d0b` failed every provider request with:

```
400 messages[448].tool_calls: duplicate tool call ID call_01a29ca35880761eb86c81570eda0b91
```

(opencode-go provider). Every request after the duplicate was rejected, so the session was effectively dead.

## Root cause

The session's SQLite transcript stored the same assistant message twice — byte-identical rows at seq 446 and 447, carrying the same tool call ID — with only one tool result (seq 448). When `internal/agent/client.go` converted history into a provider request, both duplicate rows were sent and opencode-go's duplicate-ID check 400'd the whole request.

## Fix

`dropDuplicateAssistantToolCalls` (`internal/agent/client.go:3005`) runs at send time, before provider conversion, at three call sites:

- `repairToolCallSequence` (`internal/agent/client.go:2914`), which wraps the OpenAI chat/completions path (`convertToOpenAIMessages`, `client.go:3129`) and the Anthropic path (`chatAnthropic`, `client.go:4222`); the dedup call itself is at `client.go:2919`.
- `convertToGoogleSteps` (Google, `client.go:1838`); the dedup call is at `client.go:1839`.
- `chatOpenAIResponsesAttempt` (OpenAI Responses, `client.go:3371`); the dedup call is at `client.go:3372`.

It:

- removes an assistant tool call that duplicates an earlier assistant call with the same ID, function name **and** arguments, and with no tool result for that ID since (`resultSeen`);
- drops the whole duplicate assistant message when all of its calls duplicate (a persisted duplicate assistant row);
- removes duplicate IDs within a single assistant message;
- does **not** treat message content as part of the match — content is no longer compared;
- re-keys a later real call that reuses an ID (after its earlier result, or with different name/arguments) to a fresh unique ID `call_reused_<n>`, and remaps its following tool result's ToolID to the new ID, so both call/result pairs survive without sending the same ID twice.

Verified on the real transcript: 457 raw messages → 456 payload messages, 282 unique call IDs each paired with exactly one result.

Tests: `internal/agent/repair_test.go` covers a repeated ID after its result (`TestRepairToolCallSequence_RepeatedIDAfterResultIsRekeyed`), a reused ID on a different message (`_KeepsReusedIDOnADifferentMessage`), three identical assistant rows (`DropsThreeIdenticalAssistantRows`), partial duplicates in one message (`DropsOnlyDuplicateCallsInOneMessage`), a duplicate copy of a reused-ID message (`DropsDuplicateCopyOfReusedIDMessage`), and the Google steps path (`GoogleStepsDropDuplicateAssistantRows`); `internal/agent/agent_test.go` covers the OpenAI Responses path (`TestOpenAIResponsesDropsDuplicateAssistantCallRows`).

## What is still open

The repair only sanitizes the outgoing payload; it does **not** stop the duplicate row from being persisted. The root cause of the persisted duplicate assistant rows is unknown and is tracked in `TODO.md` ("Open: duplicate assistant rows persisted in session SQLite"). Logs around the failure showed repeated live snapshot drops (stored rows not a prefix of the snapshot) with an unresolved `PERMISSION_ASK` row — a lead, not a confirmed cause. This is captured by the inline `shortcut:` comment in `dropDuplicateAssistantToolCalls`: persisted duplicates are only dropped at request time; the session-store root cause remains in TODO.md.

## Anchors

Line anchors (`client.go:1838`, `:1839`, `:2914`, `:2919`, `:3005`, `:3129`, `:3371`, `:3372`, `:4222`) were re-derived against the working tree on 2026-12-24; re-derive them by symbol (`repairToolCallSequence`, `dropDuplicateAssistantToolCalls`, `convertToGoogleSteps`, `chatOpenAIResponsesAttempt`) if `client.go` changes.
