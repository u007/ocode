---
type: Concept
title: Stuck-Loop Detector
description: A per-turn judge that stops a long-running turn when it is repeating itself without progress. Covers the check cadence, the judge slot and floors, fail-open behavior, clock semantics, the stop seam, config keys and the Settings UI, and known limits.
resource: internal/agent/loop_stuck_typesafe.go
tags: [loop, stuck, judge, typesafe, agent-loop, decider, settings]
timestamp: 2026-12-22T03:44:53Z
status: active
---

# Stuck-Loop Detector

The stuck-loop detector watches long-running turns. Once the current turn's lapsed time passes the configured threshold, the agent loop asks the `loop_stuck` decision judge every 10 completed loop iterations whether the turn is stuck repeating itself. A confident "stuck" verdict stops the turn from the loop tail — after the round's tool results are published — and hosts then suppress auto-continue and goal resumes for that turn. The detector fails open in every direction: no judge, a disabled rubric, a judge error, an invalid answer, or a below-floor verdict all mean "keep running". There is no fallback to another backend.

## What it is

The detector lives in `internal/agent/loop_stuck_typesafe.go`. It is a per-turn, per-session check: it does not look at earlier turns or at other sessions. A turn is "stuck" when the transcript tail shows repetition without progress — the same tool calls recurring, the same error answered the same way, or no new information across recent loops. Length alone is not stuck, and waiting on something outside the turn (a long-running command, a pending permission, the user) is not looping either.

The judge decides between two verdicts (`stuck` / `progressing`) and, when the verdict is `stuck`, names one reason from a closed set:

| Reason | Meaning |
|---|---|
| `repeating_tool_calls` | The same tool calls with the same arguments recur without new results or progress |
| `same_error_no_change` | The same error keeps recurring and nothing in the transcript shows a changed approach |
| `no_new_information` | Recent loops add no new information: the assistant re-reads or restates what it already has |
| `progressing` | Each recent loop changes state, fixes an error, or answers part of the request |
| `awaiting_external` | The turn is waiting on something outside itself: a long-running command, a pending permission, or the user |

These are `loopStuckReasons` (`internal/agent/loop_stuck_typesafe.go:60`). The judge's rubric is `loopStuckJudgeInstructions` (`internal/agent/loop_stuck_typesafe.go:68`), overridable through the prompt catalog at key `loop_stuck_judge` (`internal/agent/loop_stuck_typesafe.go:48`, `internal/agent/prompt_catalog.go:119`).

## When it checks

Two conditions must both hold before the judge is consulted:

1. **Lapsed threshold:** the current turn has been running at least `LoopStuckThresholdMinutes` (config key `loop_stuck_threshold_minutes`, default 30 minutes). `loopStuckThreshold` (`internal/agent/loop_stuck_typesafe.go:126`).
2. **Cadence boundary:** the loop index `i` (0-based) satisfies `(i+1) % 10 == 0`, i.e. every 10th completed loop iteration (indices 9, 19, 29, …). `loopStuckCheckEveryLoops = 10` (`internal/agent/loop_stuck_typesafe.go:29`). The cadence is deliberately **not configurable** — only the threshold is tunable.

The combined check is `loopStuckCheckDue` (`internal/agent/loop_stuck_typesafe.go:144`). When the threshold is 0 the detector is disabled entirely.

## The judge contract

The judge runs through the `loop_stuck` judge slot (`slotLoopStuck`, `internal/agent/decider.go:37`). That brings the decision to twelve `judgeSlot`s (previously eleven: permission, auto_continue, discovery, doc_search, code_search, network_guard, content_guard, goal, pulse_activation, browser_run, advisor_gate). An unset slot resolves to `defaultJudgeModel`, which is `typesafe/jev-1.16.0` (`internal/agent/decider.go:135`, `internal/config/ocodeconfig.go:1008`), the same default every other slot uses (`internal/config/ocodeconfig.go:1939`).

**Floors (this slot's own, never the permission floor):**
- Confidence ≥ 0.85 (`loopStuckMinConfidence`, `internal/agent/loop_stuck_typesafe.go:35`)
- Chosen-option probability ≥ 0.85 (`loopStuckChoiceFloor`, `internal/agent/loop_stuck_typesafe.go:40`)

Both must clear; `validateAnswer` gates the answer shape (`internal/agent/loop_stuck_typesafe.go:197`). JEV's `confidence` is a distribution-shape statistic that runs below `probabilities[choice]`, so both numbers are required, as the advisor gate does.

**Fail-open, no fallback:** every failure mode returns "keep running" — no decider configured, the rubric disabled via `config.PromptDisabled(loopStuckPromptKey)` (`internal/agent/loop_stuck_typesafe.go:167`), a judge error, a nil response, or an invalid/below-floor answer (`internal/agent/loop_stuck_typesafe.go:163-220`). There is deliberately no fallback to another backend. `decider.resolveDecider` is nil when the slot's model has no usable credential, and that nil is the normal "judge disabled" state, not an error (`internal/agent/decider.go:151`).

**State budget:** the decision state carries `original_request` (the last human user content, capped via `typesafeCapContent`), `elapsed_minutes`, and `transcript_tail` (the last 24 messages via `typesafeTranscriptTail`, `loopStuckTailN = 24` at `internal/agent/loop_stuck_typesafe.go:31`). Both decision clients run `prepareDecisionState` internally, so the shared marshalled-state budget, signalled projection, and refusal rules apply to this judge exactly as to the permission and other judges (`internal/agent/state_budget.go`). Usage is recorded through `RecordSideUsage` (`internal/agent/loop_stuck_typesafe.go:190`).

## Clock semantics

The clock is `turnStartedAtUnixNano` (`internal/agent/agent.go:1019`). It is set at `Step` entry **only on a genuine human turn** — the last message is user-role and not `[ocode:`-prefixed (`internal/agent/agent.go:1960`). Synthetic resumes (auto-continue, goal, question answers) do **not** reset the clock; they keep counting from the turn that started the chain. `loopStuckHit` is reset to false at the start of each `Step` (`internal/agent/agent.go:1948`).

Why: a goal or auto-continue resume is a continuation of the same turn, not a fresh request. Resetting the clock there would let a turn ping-pong between synthetic resumes forever without the detector ever arming. Counting from the human turn's start keeps the threshold meaningful for the whole chain.

Elapsed time is computed as `now - turnStartedAtUnixNano` at each cadence check (`internal/agent/loop_stuck_typesafe.go:156`).

## The stop seam

The check runs at the **loop tail**, after the advisor plan checkpoint and after the round's tool results are published (`internal/agent/agent.go:2777-2780`). That placement matters:

- A stuck stop needs no cancelled-round repair: every `tool_call` already has its tool message, so no `tool_call` is left orphaned and `recoverOrphanedToolCalls` never re-executes a stopped tool.
- `loopStuckHit` is set and a Notice-carrying assistant message is appended to `newMsgs` and delivered via `OnMessage`. `Step` then returns.

The detail text is:

> stopped — the stuck-loop detector judged this turn stuck in a loop after <elapsed> (<judge label>, <conf>% confidence); <reason label>

(`internal/agent/loop_stuck_typesafe.go:211`; the reason label is appended only when the reason answer validates, `:212-218`.)

**Hosts** surface and act on it:
- Server `autoContinueShouldResume` returns early with `LoopStuckHitDetail` and `stopReason loop_stuck` (`internal/server/agent_session.go:1979`, `:1987-1988`, `:1939`).
- The goal branch is suppressed when `LoopStuckHit` (`internal/server/agent_session.go:1813`).
- The settle surfacing prints `LoopStuckHitDetail` before `StepLimitHitDetail` (`internal/server/agent_session.go:1842`).
- TUI: all three `stepLimitHit` computations are ANDed with `!LoopStuckHit()` (`internal/tui/model.go:5665`, `:5735`, `:5916`). `rcGoalJudge` (`:297`), `maybeDispatchAutoContinueJudge` (`:244`) and `maybeDispatchGoalJudge` (`:274`) are wrapped so a stuck stop dispatches neither goal nor auto-continue judge. `agentAutoContinueDeclineDetail` returns `LoopStuckHitDetail` first when stuck (`:340-354`).

## Config keys and Settings UI

| Key | Meaning | Default |
|---|---|---|
| `loop_stuck_threshold_minutes` | Per-turn lapsed-time threshold; 0 = off; negative normalizes to 30 at load | 30 |
| `loop_stuck.judge_model` | Decision-judge model for the `loop_stuck` slot | `typesafe/jev-1.16.0` |

`DefaultLoopStuckThresholdMinutes = 30` (`internal/config/ocodeconfig.go:1038`). The field is `LoopStuckThresholdMinutes int` with `json:"loop_stuck_threshold_minutes,omitempty"` (`internal/config/ocodeconfig.go:1327`). The `loop_stuck.judge_model` default is `defaultJudgeModelConfig()` (`internal/config/ocodeconfig.go:1939`); load treats an absent key as the default, an explicit `0` as off, and a negative as the default (`internal/config/ocodeconfig.go:2713-2723`).

`HandleGetLimitsConfig` (`internal/server/handler_config.go:2280`) reports `loop_stuck_threshold_minutes`. `HandleSetLimitsConfig` (`internal/server/handler_config.go:2302`) persists it: the PUT field is `*int` (`internal/server/handler_config.go:2309`), so an absent key (older cached SPA) keeps the current value instead of silently disabling; a negative value returns 400 (`internal/server/handler_config.go:2329`). A successful save fans out to live agents through `applyLimitsToLiveSessions(maxSteps, maxConcurrent, loopStuckThresholdMinutes)` (`internal/server/handler_config.go:2345`, `:3255-3262`), which sets the atomic threshold on each live agent without taking `as.mu`.

Web surfaces:
- `web/src/components/Settings/LimitsForm.tsx` — input "Stuck-loop check after (minutes of turn time, 0 = off)", `min=0`, client-side negative guard (`:108`, `:114`).
- `web/src/api/client.ts` — `loop_stuck_threshold_minutes` in the limits types (`:2433`, `:2440`).
- `web/src/components/Chat/commands.ts` — the `/max-step` and `/agents limit` slash commands spread `...cur` so they preserve the field (`:428-429`, `:1951`, `:3127`).

## Limits

- **The decision-only backend can be absent.** With no TypeSafe client or no API key for the slot, `resolveDecider` returns nil and turns go unchecked — the detector fails open, not closed (`internal/agent/decider.go:151`, `internal/agent/loop_stuck_typesafe.go:170-173`).
- **A below-floor or rejected verdict never stops the turn.** Confidence or chosen-option probability under 0.85, an invalid answer shape, or a judge error all return "keep running" (`internal/agent/loop_stuck_typesafe.go:203-209`).
- **The check only runs at loop boundaries.** A single very long tool call (or one long wait) delays the check until the next cadence boundary after the threshold is crossed; there is no wall-clock watchdog inside a tool call (`internal/agent/loop_stuck_typesafe.go:144-157`).
- **The cadence is fixed at 10 loops.** Only the threshold is configurable; the every-10-iterations cadence is deliberate (`internal/agent/loop_stuck_typesafe.go:29`).
- **A turn that begins without a genuine human message never arms the clock.** After a restart, the first `Step` can end on a synthetic/tool tail with no human message; then `turnStartedAtUnixNano` stays at zero (`internal/agent/agent.go:1952-1961`), and `loopStuckCheckDue` returns false while the stored start is 0 (`internal/agent/loop_stuck_typesafe.go:153-155`). The detector never runs for that turn or its synthetic resume chain — fail open by construction, not closed.
- **A peer tell restarts the clock like a typed message.** A peer agent's message (`[external-agent:<name>]`) is a user turn and is deliberately not `[ocode:`-prefixed, so the genuine-human gate at `internal/agent/agent.go:1954` resets `turnStartedAtUnixNano` for it — matching the peer-control rules that treat a peer tell as a user turn.
