---
type: Gotcha
title: 'After Compaction: Publish Status Snapshot + Record Estimate or Context Gauge Goes Stale'
description: 'Gotcha: after a splice, republish the status snapshot and clear Usage on the kept tail before estimating, or the Context gauge reads stale pre-compaction tokens'
tags:
  - compact
  - gotcha
  - status-snapshot
  - context-gauge
  - lock-discipline
timestamp: 2026-12-25T16:15:07Z
---
# After Compaction: Publish Status Snapshot + Record Estimate or Context Gauge Goes Stale

**Type:** Gotcha  
**Description:** After splicing the transcript during compaction, the server must publish a status snapshot and the agent must record a post-splice context estimate. Without both, the web Context gauge shows stale pre-compaction values. The compaction notice is a persisted `[ocode:compaction-summary]` system message, not a composer bar.  
**Tags:** compact, gotcha, status-snapshot, context-gauge, lock-discipline

---

# After Compaction: Publish Status Snapshot + Record Estimate or Context Gauge Goes Stale

## The Problem

The CoworkSidebar "Context" gauge reads `tuiStatus.context_current_tokens`. After compaction splices the transcript, the pre-compaction token count remains in the status snapshot until the next explicit snapshot publish. The user sees a misleadingly high context usage until the next turn or tab refetch.

## Root Cause

Two causes produced the same symptom. Both are fixed; each still needs its own guard.

1. **Stale post-splice estimate.** `CurrentContextEstimate` (`internal/agent/compact.go:1039`) trusts `Message.Usage` on messages after the latest compaction summary. A splice keeps the retained tail as the same `Message` values, so their pre-compaction `Usage` (the old, larger prompt size) became the base of the post-compaction estimate. `runCompactWithCtx` stored that value in `compactedContextTokens`, and the gauge showed it.
2. **Missing republish.** Some splice paths did not publish a status snapshot after splicing (the between-step path, and the TUI status broadcast), so the old value stayed on screen until the next explicit publish.

## The Fix

### 1. Clear Usage on the kept tail at every splice

`Usage` is `json:"-"` (in-memory only), and the accounting already counted those messages when their `Step` finished, so clearing it on the spliced copies loses nothing. Clear sites:

- `runCompactWithCtx` (`internal/agent/agent.go:3874`) clears `Usage` on the spliced copies before `CurrentContextEstimate` runs (`agent.go:3876`) and stores the result (`agent.go:3877`).
- `spliceCompactResultLocked` (`internal/server/agent_session.go:3190`) covers the async and between-step paths.
- `HandleCompactSession` (`internal/server/handler.go:2601`) covers the manual `/compact` endpoint.

The TUI does not clear. `applyCompactionResult` (`internal/tui/model.go:21300`) marks the kept tail `usageStale`, and `buildAgentMessagesSnapshot` (`internal/tui/model.go:21103`) drops `Usage` for stale messages. `raw.Usage` is kept for cost accounting.

### 2. Republish the status snapshot after every splice

- `HandleCompactSession` calls `h.publishTurnStatusSnapshot(id)` (`internal/server/handler.go:2651`).
- `applyCompactResult` calls it after releasing `as.mu` (`internal/server/agent_session.go:3322`).
- `compactBeforeResume` (between-step compaction, runs under `as.mu`, `internal/server/agent_session.go:3236`) calls it before returning (`internal/server/agent_session.go:3259`).
- TUI: the `compactFinishedMsg` success branch calls `m.broadcastTUIStatus()` after `m.replaceSession()` (`internal/tui/model.go:6107`).

### 3. Post-splice estimate in the fallback chain

`CompactedContextTokens()` (`internal/agent/agent.go:4090`) returns the estimate recorded by `runCompactWithCtx`. Both server entry points fall back to it when the provider reading is 0:

- `applySessionContext` (`internal/server/handler_session_state.go:391`) for status snapshots.
- `HandleSessionContext` (`internal/server/handler.go:2857`) for `/context`, labelled `"estimated"`.
- TUI `buildTUIStatusSnapshot` (`internal/tui/model.go:17774`): `LastInputTokens` then `CompactedContextTokens`, then `m.lastInputTokens` (`internal/tui/model.go:17778`).

## Lock Discipline

`applySessionContext` reads from the agent **without holding `as.mu`**. This is safe because:
- `publishTurnStatusSnapshot` is invoked from `runTurn` / permission-continuation / `compactBeforeResume` while they hold `as.mu`
- Both `LastInputTokens` and `CompactedContextTokens` are `atomic.Int64`
- Holding a lock in `applySessionContext` would deadlock because the caller already holds `as.mu`

**Rule:** never add a mutex lock inside `applySessionContext` for agent reads — use atomics only.

## The Marker Contract

After successful compaction, the server stores a synthetic system message with content starting `[ocode:compaction-summary]`. This is the **only durable record** of compaction — it survives page reloads and SSE broadcasts.

The frontend renders it as a `CompactionNotice` (collapsible, inline in the transcript via `MessageBubble.tsx`). The old composer `CompactionStatus` "Complete" bar was removed. On success, `handleCompact` calls `clearCompaction(sessionId)` — no completion message is returned.

**Do not** re-add a "complete" composer state or a transient toast for compaction. The `[ocode:compaction-summary]` system message IS the notice.

## Regression Tests

- `TestCompactedEstimateIgnoresPreCompactionUsage` (`internal/agent/compact_stale_usage_test.go:11`) fails without the Usage clear: `CompactedContextTokens` came out as 150000.
- `TestCompactBeforeResumePublishesContextStatus` (`internal/server/compact_status_test.go:118`) covers the between-step publish.
- `TestCompactionRefreshesContextGauge` (`internal/tui/compact_anchored_repro_test.go:226`) covers the TUI broadcast and snapshot fallback.

## Related Files

| File | Anchor | Role |
|------|--------|------|
| `internal/agent/compact.go` | `CurrentContextEstimate` (`:1039`) | Estimate rule; trusts `Usage` on messages after the latest summary |
| `internal/agent/agent.go` | `runCompactWithCtx` (`:3691`), Usage clear (`:3874`), store (`:3877`), field (`:1038`), `CompactedContextTokens` (`:4090`) | Splice, clear, post-splice estimate |
| `internal/server/handler.go` | `HandleCompactSession` (`:2482`), Usage clear (`:2601`), publish (`:2651`); `HandleSessionContext` (`:2818`), fallback (`:2857`) | Manual `/compact`; `/context` |
| `internal/server/agent_session.go` | `spliceCompactResultLocked` (`:3170`), Usage clear (`:3190`); `compactBeforeResume` (`:3236`), publish (`:3259`); `applyCompactResult` (`:3272`), publish (`:3322`) | Splice and republish paths |
| `internal/server/handler_session_state.go` | `applySessionContext` (`:375`), fallback (`:391`) | Status gauge fallback |
| `internal/tui/model.go` | `compactFinishedMsg` broadcast (`:6107`); `buildAgentMessagesSnapshot` drop (`:21103`); `applyCompactionResult` `usageStale` (`:21300`); `buildTUIStatusSnapshot` fallback (`:17774`) | TUI splice, Usage handling, gauge fallback |
| `web/src/components/Chat/CompactionNotice.tsx` | (none) | Renders the `[ocode:compaction-summary]` notice |
| `web/src/components/Chat/MessageBubble.tsx` | (none) | Wires CompactionNotice into message stream |
| `web/src/lib/compactionState.ts` | (none) | Composer state (active/error only; `clearCompaction` added) |
| `web/src/components/Chat/CompactionNotice.tsx` | Renders the `[ocode:compaction-summary]` notice |
| `web/src/components/Chat/MessageBubble.tsx` | Wires CompactionNotice into message stream |
| `web/src/lib/compactionState.ts` | Composer state (active/error only; `clearCompaction` added) |
