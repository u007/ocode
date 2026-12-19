---
type: Concept
title: Compaction memory/disk transcript invariant
description: After any successful compaction persistence via replaceSession, the live-persist view must be restarted from the compacted transcript via liveReset, and as.messages must be restored to its pre-splice contents if replaceSession fails, or live writes drop and the turn-end save conflicts with ErrTranscriptConflict.
resource: internal/server/agent_session.go, internal/server/handler.go, internal/server/session_manager.go
tags: [compaction, transcript, persist, invariant, live-persist, ErrTranscriptConflict, session-manager]
timestamp: 2026-12-19T07:30:00Z
status: active
---

# Compaction memory/disk transcript invariant

## The invariant

A compaction that rewrites `as.messages` and persists it through `replaceSession` must keep the live-persist view in sync with disk in two ways:

1. **Restart the live-persist view after a successful persist.** After `replaceSession` succeeds, call `as.liveReset(as.messages)` so `as.live` (set up by `wireLivePersist`) starts from the compacted transcript. Without this, `live` still holds the pre-compaction rows, every subsequent `saveSessionAsync` live write fails the `liveAppendStart` prefix check ("stored rows are not a prefix of the snapshot"), and all live writes are silently dropped. Disk stays frozen at the compacted state while `as.messages` keeps growing with new Step responses.

2. **Restore memory on persist failure.** `as.messages` must be saved to a pre-splice copy before splicing, and restored to that copy if `replaceSession` fails. Otherwise memory is compacted while disk is not, so the next turn-end save sees an in-memory transcript shorter than disk and hits `ErrTranscriptConflict`, dropping the turn's output and releasing the agent.

## Symptom

- The session appears "interrupted": at turn end, `persistTurnTranscript` sees memory longer than disk and returns `ErrTranscriptConflict`.
- Every live write after compaction is dropped with "stored rows are not a prefix of the snapshot".
- Disk stays frozen at the compacted transcript while `as.messages` grows; the turn-end sync save conflicts and the turn's output is lost.

## Root cause

An **agent-swap race**, not just a stale live-save view:

1. `runTurn` holds `as.mu` for the whole turn (`agent_session.go:1543-1548`). So `HandleCompactSession` and `applyCompactResult` can only run between turns.
2. `reconcileProfileAgent` previously copied `as.messages` *without* holding `as.mu`, then swapped the agent via `replaceAgentSession` (`agent_session.go:972-1091`). `replaceAgentSession` says an in-flight turn "continues undisturbed on the old agent" (`agent_session.go:1093-1096`).
3. Likely sequence from the log: the model switch at 07:29:27 triggered `reconcileProfileAgent`, which rebuilt the agent. The compaction then landed on the NEW copy (since `applyCompactResult` looks the session up fresh via `lookupAgentSession`), and wrote 14 rows to disk. The old turn kept appending its 60+ rows on the OLD agent, failed the prefix check every time (stored is now 14 compacted rows, not a prefix of the 60+ row memory), and hit `ErrTranscriptConflict` at turn end — dropping 50 messages and releasing the agent.
4. Log evidence: `session: replace ses_...: shrink 60 -> 14 stored rows` followed by repeated `live snapshot dropped ... stored rows are not a prefix` and `turn-end save ... diverged from a concurrent writer ... dropped suffix 50 msgs` then `hit a transcript conflict; releasing the agent`.

The fix addresses three things:

1. `reconcileProfileAgent` now copies `as.messages` under `as.mu` before `buildAgentSession`, re-locks `as.mu` after `buildAgentSession` to copy any messages appended during the build, and holds `as.mu` across `replaceAgentSession` (lock order `as.mu → h.mu` is allowed). This closes the copy/swap gap and prevents compaction from landing on a retired session.
2. `spliceCompactResultLocked` (`agent_session.go`) and `HandleCompactSession` (`handler.go`) save `orig` before splicing `as.messages` to compacted form, restore `as.messages = orig` if `replaceSession` fails, and call `as.liveReset(as.messages)` (plus `as.liveResetHook` in the agent-session path) after successful persist.
3. `applyCompactResult` and `HandleCompactSession` check `h.agents[agentKey(sessionID)] == as` under `as.mu → h.mu` before splicing; if the agent was swapped, the compaction result is dropped.

## Files and functions

- `internal/server/agent_session.go` — `spliceCompactResultLocked` (`agent_session.go:3153`): covers the async `applyCompactResult` path and the between-step `compactBeforeResume` path. Saves `orig` before splicing, restores `as.messages = orig` on `replaceSession` failure (returns `false`), and calls `as.liveReset(as.messages)` plus `as.liveResetHook` after successful persist.
- `internal/server/handler.go` — `HandleCompactSession` (`handler.go:2470`): covers the manual `/compact` path. Saves `orig` before splicing, restores `as.messages = orig` on `replaceSession` failure, and calls `as.liveReset(as.messages)` in an `else if` branch after successful persist.
- `internal/server/session_manager.go` — `validBootstrapTransition` (line ~906): allows transition to `""` (idle/reset) from any stage, so `reconcileProfileAgent` can reset the stage before rebuilding.
- `internal/server/compact_persist_test.go` — `TestSpliceCompactResultLockedRevertsOnPersistFailure` and `TestHandleCompactSessionRevertsOnPersistFailure`: pin the memory-restore behavior on persist failure.

## Related

- `concepts/compaction-config.md` — compaction timeouts, retry budget, and error classification.
- `concepts/compaction-cancellation.md` — user-initiated cancellation of an in-flight compaction pass.
- `gotchas/session-writers-conflict-recovery.md` — `ErrTranscriptConflict` semantics for concurrent session writers and the ordinary-save-never-shrinks contract.
