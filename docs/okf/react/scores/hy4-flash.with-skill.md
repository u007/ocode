---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: react
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
validation: with-skill
---

# Scorecard — hy4-flash on react (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard —
> re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

> **WITH-SKILL VALIDATION RUN.** Answers: `../answers/hy4-flash.with-skill.md`, produced
> with the body of `../derived/react.hy4-flash.SKILL.md` prepended.
> Baseline: `hy4-flash.md`. No new derived skill comes from this run.

> Target tag for this skill (baseline < 0.85): **effects**.

Graded against `../questions.yaml` question by question with the baseline's
strictness. Calls marked "(judgment)" could reasonably go the other way.

## Provenance

- Run through `opencode-go` with the skill body prepended to the answer prompt.
- No record is marked `delivery: no-tools-line` (0 of 26).

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| react-recon-keys-01 | reconciliation | 2 | 2 | 2 | 1.00 |  |
| react-recon-diff-02 | reconciliation | 2 | 3 | 3 | 1.00 |  |
| react-recon-remount-03 | reconciliation, state | 2 | 2 | 2 | 1.00 |  |
| react-hooks-rules-01 | hooks | 3 | 3 | 3 | 1.00 |  |
| react-hooks-updater-02 | hooks, state | 2 | 2 | 2 | 1.00 |  |
| react-hooks-memo-03 | hooks, perf | 2 | 3 | 3 | 1.00 |  |
| react-hooks-reducer-04 | hooks, state | 1 | 2 | 2 | 1.00 |  |
| react-hooks-use-05 | hooks, rsc, suspense | 1 | 2 | 1 | 0.50 | (judgment) conditional-call point earned. Point 1 withheld under the baseline rule: says `use` works in Server Components "for reading context", which react.dev says is not supported |
| react-effects-deps-01 | effects | 3 | 2 | 2 | 1.00 |  |
| react-effects-cleanup-02 | effects | 2 | 2 | 2 | 1.00 |  |
| react-effects-misuse-03 | effects, state | 3 | 3 | 3 | 1.00 | recovered (baseline 1): derived state, user action in the handler, and the external-system test are all present; the event-handler example is the skill's own |
| react-effects-strictmode-04 | effects | 2 | 2 | 2 | 1.00 |  |
| react-rsc-boundary-01 | rsc | 3 | 3 | 3 | 1.00 |  |
| react-rsc-props-02 | rsc | 2 | 2 | 2 | 1.00 |  |
| react-rsc-data-03 | rsc, suspense | 2 | 2 | 2 | 1.00 |  |
| react-context-rerender-01 | context, perf | 2 | 2 | 2 | 1.00 |  |
| react-context-usage-02 | context, state | 1 | 2 | 2 | 1.00 |  |
| react-perf-memo-01 | perf | 2 | 2 | 2 | 1.00 |  |
| react-perf-list-02 | perf, reconciliation | 2 | 2 | 2 | 1.00 |  |
| react-refs-useref-01 | refs | 2 | 2 | 2 | 1.00 |  |
| react-refs-forward-02 | refs | 1 | 2 | 2 | 1.00 |  |
| react-suspense-01 | suspense | 2 | 2 | 2 | 1.00 |  |
| react-suspense-transition-02 | suspense, perf | 2 | 2 | 2 | 1.00 |  |
| react-state-batching-01 | state | 2 | 2 | 2 | 1.00 |  |
| react-state-lifting-02 | state | 1 | 2 | 2 | 1.00 |  |
| react-state-derived-03 | state, effects | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | with-skill | delta | n | trust | target? |
|-----|---------:|-----------:|------:|--:|-------|---------|
| hooks | 1.000 | 0.944 | -0.056 | 5 | ok | no |
| reconciliation | 1.000 | 1.000 | +0.000 | 4 | ok | no |
| effects | 0.833 | 1.000 | +0.167 | 5 | ok | **yes** |
| rsc | 1.000 | 0.938 | -0.062 | 4 | ok | no |
| context | 1.000 | 1.000 | +0.000 | 2 | low-n | no |
| perf | 1.000 | 1.000 | +0.000 | 5 | ok | no |
| refs | 1.000 | 1.000 | +0.000 | 2 | low-n | no |
| suspense | 1.000 | 0.929 | -0.071 | 4 | ok | no |
| state | 0.857 | 1.000 | +0.143 | 8 | ok | no |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.
Arithmetic: hooks 8.5/9; reconciliation 8/8; effects 12/12; rsc 7.5/8; context 3/3; perf 10/10; refs 3/3; suspense 6.5/7; state 14/14.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 50.5 / 51 = 99.0%
```

Losses: hooks-use-05 −0.5. Baseline 49 / 51 = 96.1%.

## Target-tag verdict

| tag | baseline | with-skill | pass (≥ 0.85)? |
|-----|---------:|-----------:|----------------|
| effects | 0.833 | 1.000 | **PASS** |

**PASS.** The skill is validated on its target tag for `hy4-flash` @ `4`. The one
baseline loss (effects-misuse-03) was recovered.

## Non-target drift (noted, not failed)

- hooks, rsc and suspense drop from 1.00 on one side claim in hooks-use-05
  (judgment). All stay above threshold. The skill does not touch `use`.
