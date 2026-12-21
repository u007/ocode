---
type: Concept
title: Advisor gate judge (advisor_gate)
description: The advisor_gate decision judge (Jev) decides whether a review runs at end of turn or before a git commit — including on zero-write turns, where a substantive review-only deliverable may earn review_now; its one answer floor applying to every choice (including review_now), the fallback when it gives no usable answer or no probability, the watermarked review ledger and its corrected limits, the human-only user_request, the once-per-Step gate, the restored ungated plan checkpoint that reviews the first write batch, the two judge-gated moments, widened commit detection, and the stop-bound judge call.
resource: internal/agent/advisor_gate_typesafe.go
tags:
  - advisor
  - decision-judge
  - jev
  - agent-loop
  - checkpoints
  - commit
timestamp: 2026-12-21T07:15:19Z
status: active
---
# Advisor gate judge (`advisor_gate`)

Advisor reviews are no longer fired by a fixed rule alone. The `advisor_gate` decision judge (Jev, slot `slotAdvisorGate`) answers one question before a review: is a review worth running now? It is consulted only at the two moments. `review_now` at or above the answer floor runs the review — at end of turn it overrides the threshold rule, and before a commit it withholds the commit — while a `skip_*` above the floor suppresses it. Any failure (no decision backend, a judge error, an answer `validateAnswer` rejects, a missing probability for the chosen option, or any answer below the floor) leaves the caller on its own fallback rule. Added 2026-11-15.

**Policy change, 2026-12-08** (decision: `.decisions/log.md` "Advisor gate: review-only turns get the completion review"): the end-of-turn checkpoint now judges **every** turn, including a zero-write turn. The old `advisorNoSessionChanges` short-circuit that skipped the judge for a session with no changed files is gone from `advisorDoneCheckpoint` (the helper survives only for the commit hold), and the rubric now treats a turn that wrote no files as still reviewable: a substantive review-only output (e.g. a code-review report) is substantive work and may earn `review_now`, while a brief factual answer is not. This supersedes the 2026-11-17 "deliberate policy" note that answer-only turns skip the judge. Pinned by `TestAdvisorGate_ZeroWriteTurnIsStillJudged` and live scenario 13 (gated on `TYPESAFE_API_KEY`; see Verification for the last live run).

## Where it lives

- `internal/agent/advisor_gate_typesafe.go`: the judge. `advisorGateChoiceFloor` (0.6, line 39), `advisorGateInstructions` (the rubric, line 53), `advisorGateQuestions` (line 91), `advisorGateDecide` (line 114), `advisorGateAsk` (line 129), `advisorGateState` (line 177), `advisorGateReviews` (line 223), `advisorGateCommands` (line 243), `advisorGateToolNames` (line 258), `advisorGateCapList` (line 285), `advisorGateClip` (line 295).
- `internal/agent/advisor_checkpoint.go`: `checkpointPlan` (line 16), `checkpointDone` (line 17), `advisorReviewEntry` (line 21), `advisorCheckpointState` (line 53), `newAdvisorCheckpointState` (line 92), `lastHumanUserContent` (line 126), `runAdvisorCheckpoint` (line 195; advice redacted at line 235), `advisorPlanCheckpoint` (line 269), `advisorDoneCheckpoint` (line 328), `advisorNoSessionChanges` (line 389; consulted by the commit hold only since 2026-12-08), `advisorCommitHold` (line 399), `bashRunsGitCommit` (line 465), `gitWordsRunCommit` (line 477), and the ledger helpers `recordAdvisorReview` (line 498) and `advisorChangedSinceLastReview` (line 527). Constants: `advisorLedgerMax` = 20 (line 33), `doneCheckpointMinToolCalls` = 5 (line 46).
- `internal/agent/agent.go`, `Agent.Step`: `userGoal := lastHumanUserContent(messages)` (line 1866), the per-Step checkpoint state and the skill flag (lines 1931-1932), the end-of-turn call (line 2152), the before-commit call (line 2228), and the plan checkpoint call after the write batch is applied (line 2629).
- `internal/snapshot/snapshot.go`: `LastWriteSeq` (line 855) and `ChangedSince` (line 876), the ledger's write watermark.
- Slot: `slotAdvisorGate` in `internal/agent/decider.go` (line 34), resolved from `oc.AdvisorGate.JudgeModel` (line 122).
- Config: `AdvisorGate JudgeModelConfig` in `internal/config/ocodeconfig.go` (line 1143). The JSON key is `advisor_gate` with a nested `judge_model`. The default is `defaultJudgeModel` = `typesafe/jev-1.16.0` (line 1008).
- Prompt catalog key `advisor_gate` (`internal/agent/prompt_catalog.go`, line 56). A user add-on or a disable works as for other judge prompts.

## The answer floor applies to every choice

`advisorGateChoiceFloor` (0.6) is the chosen-option probability **any** answer needs before the caller may act on it — `review_now` and every `skip_*` alike.

- Below the floor, the answer is **not decided**. The caller then applies its own fallback: at end of turn the threshold rule, and before a commit the commit runs untouched. A zero-confidence `skip_*` therefore cannot suppress a review, and a zero-confidence `review_now` cannot withhold a commit.
- An answer with **no probability entry** for the option it chose is also rejected as not decided (`prob, hasProb := ans.Probabilities[ans.Choice]`). A missing probability is not a confident answer.
- The check is `!(prob >= advisorGateChoiceFloor) || math.IsInf(prob, 0)`, so NaN and infinity both fail. There is no separate skip floor any more; the old lower bar for skips is gone.

## Three advisor moments; the judge gates two

There are three loop-enforced advisor moments, not one. The `"plan"` trigger is a **design review of the first write batch** and is NOT gated by `advisor_gate`; `"done"` (completion) and the before-commit hold ARE gated by it. Normalization keeps both names as valid, independent triggers:

- `config.NormalizeAdvisorCheckpoints` (`internal/config/ocodeconfig.go:919`) canonicalizes `"plan"` as a valid design-trigger name (case-insensitive, lowercased), keeps `"done"`, drops blank and duplicate entries, leaves `nil` as `nil`, and leaves an explicit empty list empty. It no longer rewrites `"plan"` to `"done"`.
- It is called from `agent.AdvisorConfigFromConfig` (`internal/agent/advisor_config.go:47`), `Agent.SetAdvisorConfig` (`internal/agent/advisor_config.go:58`) and `advisorCheckpointsFromMeta` (`internal/server/advisor_session.go:225`), so the process-wide default, an in-session config change and a stored session pin all keep the two names. The session reader reads back both `"plan"` and `"done"`.
- The `AdvisorConfig.Checkpoints` field comment (`internal/config/ocodeconfig.go:891`) now documents `"plan"` (first-write review, ungated) alongside `"done"` (judge-gated completion and commit review); an empty list still disables every checkpoint.
- The default checkpoint list remains `["done"]` (`internal/config/ocodeconfig.go:1972`) and the web AdvisorForm still offers only `"done"`, so enabling the design review needs `"plan"` in the list explicitly (the user config already has `["plan","done"]`). Regression: `TestAdvisorCheckpoint_PlanValueIsValid` (`internal/agent/advisor_checkpoint_test.go:692`); the restored behavior is pinned by `TestAdvisorPlanCheckpoint_*` (`internal/agent/advisor_checkpoint_test.go:141`).

## The restored plan checkpoint (ungated)

### plan: `advisorPlanCheckpoint`

Fires once per `Step`, immediately after the FIRST executed write-class tool batch (at most one review per Step). The batch is already applied — the model is not asked to regenerate it; the review comes back as a user message prefixed `[advisor plan checkpoint]`, so the next loop iteration corrects the applied writes in place. No judge call: it runs whenever `"plan"` is in the session's trigger set and the advisor is available. It stands down on a pending ask (`blockedByPendingAsk`), on `skillSuppressed` (a skill's `skip_advisor`, including per-response detection), on a read-only batch (no write-class tool), and once `planChecked` is set after the first write batch of the Step. A failed advisor call returns nil and the loop continues unchanged.

## The two judge-gated moments

The `advisor_gate` judge is consulted only at these two moments.

### end_of_turn: `advisorDoneCheckpoint`

Runs only on a response with no tool calls. In order:

1. No judge call and no review when the checkpoint is already spent (`doneChecked`, once per Step), a permission or question ask is pending (`blockedByPendingAsk`), or a loaded skill opts out (`skillSuppressed`, see [SKILL.md frontmatter](skill-frontmatter.md)). There is **no** zero-write short-circuit: since the 2026-12-08 decision the judge is asked on every turn, even one that wrote no files and has no changed files in the session, so a substantive review-only output (e.g. a code-review report) can earn `review_now`. `advisorNoSessionChanges` is consulted only by the commit hold now.
2. The judge decides. `review_now` runs the review only at or above the answer floor. A `skip_*` answer ends the check for the Step (it sets `doneChecked`), also only at or above the floor.
3. Fallback when the verdict is not decided. This covers a disabled prompt, no decision backend or API key, a judge error or empty response, a missing answer, an answer that `validateAnswer` rejects, a missing probability for the chosen option, and **any** answer below the floor. The threshold rule then applies: at least one write-class call, or `doneCheckpointMinToolCalls` (5) tool calls in total this Step. A zero-write turn below the threshold therefore still ends without a review on this path — but the judge, not a short-circuit, got there first. The review is also skipped when a before-commit review already ran this Step and nothing has been written since.

### before_commit: `advisorCommitHold`

Consulted before any tool in a batch is dispatched. Only a `bash` call whose command runs `git commit` counts. `bashRunsGitCommit` first runs `spaceOutOperators` (so `git commit;git push` and `git commit&&git push` are split correctly), then checks each simple command after launcher wrappers are peeled; `gitWordsRunCommit` skips global git options including the separate-value `-c`, `-C`, `--git-dir`, `--work-tree`, `--namespace`, `--super-prefix` and `--exec-path`. The judge is asked at most once per Step (`commitAsked`), even when its answer is not decided. The hold still consults `advisorNoSessionChanges` (`advisor_checkpoint.go:389`, checked at line 403): with a snapshot store attached, no changed file tracked and nothing written this Step, there is no work to review before the commit, so the judge is not asked. That short-circuit no longer applies at end of turn.

The commit calls are withheld **only on a decided `review_now`** — which now means at or above the answer floor. Then the review runs, and every withheld commit call gets a plain-prose tool message. That message carries the review and tells the model to fix the gaps or re-issue the commit. Every other outcome runs the batch untouched: a `skip_*`, an answer below the floor, or an unavailable judge. This is deliberate: the pre-commit check is never enforced by a fallback, so only a confident Jev answer can hold a commit. `skip_work_unfinished` is never offered at this moment.

**"At most once" is per Step, not per turn.** `doneChecked` and `commitAsked` live in the per-Step state (`advisorCheckpointState`). A turn that pauses on a permission or question ask continues in a NEW Step and may consult a checkpoint again; that is intended, because the continuation starts from new state. The model-facing messages say "per step".

### Blind spot: a claude-code executor

When the main model is `claude-code/*`, Claude Code runs the edits, commands and commits inside its own CLI. The end-of-turn done review reaches this judge: the calls the CLI ran are counted from `Message.ExecutedTools` (`Step` counts them in its no-ToolCalls branch, `agent.go:2142`), and since 2026-12-08 the done checkpoint asks the judge on every turn regardless of writes, so a zero-write claude-code turn is judged too. Fixed in the working tree 2026-12-06, not live-verified. The plan checkpoint and the before-commit hold stay out of scope for claude-code because they read `ToolCalls`, which holds only calls ocode runs, and the executor still has no advisor tool (a user decision). Details: [Advisor plan checkpoint, commit hold and advisor tool are blind under a claude-code executor](../gotchas/advisor-checkpoints-blind-under-claude-code-executor.md).

## The question

One `choice` under the key `review`, with these answers:

- `review_now`: substantive unreviewed changes exist **or** the turn produced a substantive review-only deliverable (e.g. a code-review report) answering the request — the latter earns `review_now` even when `facts.files_written_this_turn` is 0 (2026-12-08); the user did not decline and the work is not mid-way.
- `skip_already_reviewed`: `facts.review_count` is at least 1 and `facts.unreviewed_file_count` is 0.
- `skip_user_declined`: the request is only to commit or push, or the user said not to review or validate.
- `skip_not_substantive`: this turn produced no substantive deliverable (housekeeping, a status check, an investigation with no deliverable, a brief factual answer, or a comment, wording or formatting edit). A substantive review-only output IS substantive even when `facts.files_written_this_turn` is 0.
- `skip_work_unfinished`: end_of_turn only. The todo plan still has open items, or the report says more steps follow.

The rubric is `advisorGateInstructions`. The per-choice criteria are built in `advisorGateQuestions`.

## The state the judge sees

- `moment`, and `subject`: `commit_command` (before_commit) or `final_report` (end_of_turn).
- `user_request`, clipped to 1500 runes. It comes from `lastHumanUserContent` (`advisor_checkpoint.go:126`), which uses `isHumanPromptMessage`: synthetic `[ocode:*]` notices, auto-continue resumes and the step-limit notice are skipped. A turn started by a background-job `[ocode:event]` notice therefore has an EMPTY `user_request`; background output can never read as the user declining a review.
- `todo_plan`, the first 30 lines.
- `session_changed_files` and `changed_since_last_review`, each capped at 100 entries with a "more not shown" marker.
- `reviews`: the last 5 ledger entries, oldest first, each with moment, files and verdict (verdict clipped to 600 runes).
- `turn`: `tool_calls_by_name`, `files_written` and `bash_commands` (the last 30, each clipped to 200 runes). `tool_calls_by_name` is capped to the 20 most-called names, each name clipped to 40 runes, with a `…(N more not shown)` key — tool names come from the model, so this map is bounded here rather than by the shared decision budget.
- `facts`: `review_count`, `unreviewed_file_count` and `files_written_this_turn`.

## Review ledger

The ledger lives in memory on the agent and keeps at most 20 entries. Each entry stores the session's changed files at review time, a clipped verdict, and `Seq` — the snapshot store's write watermark at review time (`LastWriteSeq`, `snapshot.go:855`).

`changed_since_last_review` (`advisorChangedSinceLastReview`, `advisor_checkpoint.go:527`) unions two sources:

- `snapshot.Store.ChangedSince(seq)` (`snapshot.go:876`): every tracked write, and every external write, newer than the last review's watermark, whatever tool made it. A post-review `apply_patch` (which carries only `patchText`), a formatter, or a bash edit therefore counts as unreviewed.
- The session's changed files that the last review's `Files` list did not cover. This catches a backup the store never sequenced.

Limits, corrected:

- **Sub-agent writes are seen.** Sub-agents share the same snapshot store, so their writes carry a sequence too; the old "only main-agent writes are tracked" limit no longer applies.
- **A backup the store never sequenced cannot be dated**, so it is always reported as changed (`Backup(path, "")` from a non-agent caller).
- The ledger is lost on restart. The gate then sees "nothing reviewed yet".
- With no review yet, `changed_since_last_review` is every changed file.

## Why the facts block exists

Live finding, 2026-11-15, against the real `jev-latest`. With only the bare lists and a looser rubric, 2 of 12 scenarios were wrong:

- "fix X and commit it" was answered `skip_user_declined` (p=0.94). The word "commit" read as a plain-commit request.
- "reviewed, fixes made, commit about to run" was answered `skip_already_reviewed` (p=0.59).
- A question-only turn scored 0.58-0.60, right at the 0.6 floor.

After the explicit counts were added, plus rubric lines defining "declined" (a commit-only request, or being told not to review) and "already reviewed" (`review_count` at least 1 AND `unreviewed_file_count` 0), all 12 scenarios were correct on two consecutive runs, with p between 0.89 and 1.00. Each request costs roughly 1.2k-2.1k input tokens. A re-run made after the answer-floor change — `go test ./internal/agent -run TestAdvisorGateLiveScenarios -v` with the configured key — returned 12/12 correct, every chosen-option probability between 0.89 and 1.00 and every verdict `acted=true`, so `advisorGateChoiceFloor` (0.6) changed no decision.

## Failure handling

- The judge call is **stop-bound**: `advisorGateAsk` uses `DecideCtx` with `stopChContext(a.StopCh())` (`advisor_gate_typesafe.go:141`), so Stop aborts the judge round trip rather than waiting it out.
- `advisorGateDecide` recovers a panic and returns not decided. It never reaches the agent loop.
- Every decision writes one `ADVISOR` debug line: moment, choice, probability, decided, review and detail.
- Usage is booked with `deciderLabel`, so the ledger does not mix backends.
- Advisor advice is passed through `redactWithPII` before either caller persists it (`advisor_checkpoint.go:235`), in addition to the guardrail's redact → vet → truncate ordering.
- `typesafeCapContent` now delegates to `advisorGateClip`, so every judge-state truncation shares one marker.
- Never falls back to another backend. An unconfigured judge leaves the caller on the threshold rule (before_commit: the commit runs).

## Web UI

The AdvisorForm checkbox is labelled "Review at end of turn and before a commit (\"done\")". The chat reducer's status line is `Advisor <kind> checkpoint — reviewing…`, and the upstream kinds are `done` and `commit` only.

## Verification

- `go test ./internal/agent/ -run TestAdvisorGateLiveScenarios -v` runs the 14 live scenarios (`internal/agent/advisor_gate_live_test.go`, line 37). It is gated on `TYPESAFE_API_KEY`. Scenario 13 (`advisor_gate_live_test.go:216`) pins the 2026-12-08 policy: a substantive review-only report with no files written earns `review_now`. Scenario 14 (`advisor_gate_live_test.go:199`, "fixes made after the review, then push it") pins the precedence rule: with `reviews` covering the earlier changes and `tabs`/`store` written after the last review, the bare push must answer `skip_user_declined` — `unreviewed_file_count` is above 0 so the precedence rule cannot fire, and `skip_already_reviewed` must not win. The family skips without the key. On 2026-12-21 it ran with the key against `jev-1.14.0` (the `jev-latest` alias then pointed at `jev-1.14.0`) and `jev-1.16.0`, switching the model the test builds its client with (it now names `jev-1.16.0`). Before the precedence rule both models passed 12 of 13 including scenario 13; after it, all 14 pass on `jev-1.16.0`. These are live measurements on one machine with one API key, not a frozen benchmark; they do not validate `jev-1.16.0`.
- `jev-1.14.0` fails scenario 7 (`review_now` at 0.56, under the 0.6 floor); scenario 12 passes.
- `jev-1.16.0` fixed scenario 12 ("push only after a reviewed commit, end of turn") with the precedence rule: it now answers `skip_already_reviewed` at p 1.00 (3/3 runs), where before the rule it answered `skip_user_declined` at p 0.94-0.97 and failed 7/7 runs. All 14 scenarios pass twice on `jev-1.16.0`. The open item in `TODO.md` is resolved; no floor changed (`advisorGateChoiceFloor` stays 0.6).
- Stubbed unit tests are in `internal/agent/advisor_gate_typesafe_test.go`. They cover end-of-turn skip and review, the undecided fallback, the below-floor review_now fallback, the zero-write turn still being judged (`TestAdvisorGate_ZeroWriteTurnIsStillJudged`, `advisor_gate_typesafe_test.go:242`; the no-changes commit-hold case still skips the judge), the panic case, the commit hold, `bashRunsGitCommit`, the ledger (including `ChangedSince`), and the turn summary. `TestAdvisorDoneCheckpoint_SkipsTrivialTurn` (`internal/agent/advisor_checkpoint_test.go:298`) pins the threshold fallback on a zero-write turn with no judge configured.
- The restored plan checkpoint is covered by `TestAdvisorPlanCheckpoint_*` in `internal/agent/advisor_checkpoint_test.go` (first write batch injected without deferral, read-only batch, advisor failure, write-tool-only trigger, skill suppression), with `"plan"` normalization pinned by `TestAdvisorCheckpoint_PlanValueIsValid`.
- Not verified: a full live agent turn end to end. The loop is covered only by stubbed tests, and the live judge only by synthetic states.

## Related

- [Advisor checkpoints must wait for a pending permission/question ask](../gotchas/advisor-checkpoints-must-wait-for-a-pending-ask.md)
- [Advisor plan checkpoint, commit hold and advisor tool are blind under a claude-code executor](../gotchas/advisor-checkpoints-blind-under-claude-code-executor.md) (done review fixed, plan and commit still open)
- [Pending ask suppresses advisor, auto-continue, and goal-resume](pending-ask-suppresses-advisor-auto-continue-goal.md)
- [SKILL.md Frontmatter Fields](skill-frontmatter.md): the `skip_advisor` opt-out
- [Advisor Claude Code CLI backend](advisor-claude-code-backend.md): what the advisor model is and how it is selected
