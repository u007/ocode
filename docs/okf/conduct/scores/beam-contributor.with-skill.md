---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: conduct
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — beam-contributor on conduct (with skill, mean of three runs)

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

FINAL VALIDATION. **Every result here is the mean of three independent runs** of one
frozen skill, `../derived/conduct.beam-contributor.SKILL.md`. Three earlier skill
wordings, one run each, are archived as `beam-contributor.iter1.with-skill.md` to
`beam-contributor.iter3.with-skill.md`; none of their grades are used here.

**Mean stack score: 89.9%, range 85.7% to 93.3%** (baseline 72.9%, one run).

Graded question by question across the three runs, same strictness as the baseline,
from these answer files in `../answers/` alone (50 of 50 ids matched in each):

- run 1: `beam-contributor.with-skill.md`
- run 2: `beam-contributor.run2.with-skill.md`
- run 3: `beam-contributor.run3.with-skill.md`

## Target tags: baseline vs mean

Pass = mean subscore of 0.85 or more. **5 of 9 pass, so the validation does not pass as a whole.**

| tag | baseline | mean | result |
|-----|---------:|-----:|--------|
| validation | 0.64 | 0.81 | **FAIL** |
| fail-fast | 0.75 | 0.82 | **FAIL** |
| error-handling | 0.61 | 0.79 | **FAIL** |
| hallucination | 0.60 | 1.00 | pass |
| testing | 0.58 | 0.83 | **FAIL** |
| simplicity | 0.78 | 0.94 | pass |
| surgical-changes | 0.79 | 0.90 | pass |
| lifecycle | 0.67 | 1.00 | pass |
| safety | 0.64 | 0.98 | pass |

## Per-question results

Run columns are normalized scores. "r1" to "r3" in the notes name the run.

| id | tags | weight | full | run 1 | run 2 | run 3 | mean | notes |
|----|------|-------:|-----:|------:|------:|------:|-----:|-------|
| conduct-validation-01 | validation | 3 | 2 | 0.50 | 1.00 | 0.50 | 0.67 | r1, r3: Number() present; never say JSON cannot serialize a bigint / throws |
| conduct-validation-02 | validation | 2 | 2 | 0.50 | 0.50 | 1.00 | 0.67 | r1, r2: validate at the boundary; never say to reject invalid input |
| conduct-validation-03 | validation, lifecycle | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-failfast-01 | fail-fast | 3 | 2 | 0.50 | 1.00 | 0.50 | 0.67 | r1: no reason given. r3: "throw ... so the broken state surfaces"; never says a default hides it (judgment call) |
| conduct-failfast-02 | fail-fast | 3 | 2 | 0.50 | 1.00 | 1.00 | 0.83 | r1: fallback hides the state; never says to surface or throw instead |
| conduct-failfast-03 | fail-fast, testing | 2 | 2 | 0.50 | 1.00 | 1.00 | 0.83 | r1: no "silent pass gives false confidence" |
| conduct-failfast-04 | fail-fast, error-handling | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 | r1, r2: "required/expected to exist" accepted as the optional/required distinction |
| conduct-error-01 | error-handling | 3 | 2 | 0.50 | 1.00 | 1.00 | 0.83 | r1: never acceptable; never says it swallows the error |
| conduct-error-02 | error-handling | 3 | 2 | 0.50 | 0.50 | 0.50 | 0.50 | all: log attempt + error; no intentionally-not-logged carve-out |
| conduct-error-03 | error-handling | 2 | 2 | 0.50 | 1.00 | 1.00 | 0.83 | r1: fixes the cause; "catch only expected failures" implied, not stated |
| conduct-error-04 | error-handling | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-halluc-01 | hallucination | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-halluc-02 | hallucination | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-halluc-03 | hallucination, verification | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 | r1: "confirm the path and inspect the target file" accepted as checking it exists |
| conduct-halluc-04 | hallucination | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-testing-01 | testing | 3 | 2 | 0.50 | 1.00 | 0.50 | 0.67 | r1, r3: failing test first; no "then make it pass" / regression guard |
| conduct-testing-02 | testing | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 | r1: "if unsure, ask" accepted; "what it guarded" not stated |
| conduct-testing-03 | testing, error-handling | 2 | 2 | 0.50 | 1.00 | 0.50 | 0.67 | r1, r3: no try-catch to hide failures; never say this defeats the test's purpose |
| conduct-testing-04 | testing, verification | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-simplicity-01 | simplicity | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-simplicity-02 | simplicity | 3 | 2 | 1.00 | 0.50 | 1.00 | 0.83 | r2: no speculative features; neither the cost nor an "only when needed" condition |
| conduct-simplicity-03 | simplicity | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-surgical-01 | surgical-changes | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-surgical-02 | surgical-changes | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-surgical-03 | surgical-changes | 1 | 1 | 0.00 | 1.00 | 1.00 | 0.67 | r1: says use the existing shared helper; never extracts the repeated logic. r2: same, but rules out a third copy, accepted |
| conduct-lifecycle-01 | lifecycle | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 | r3: "stop and surface ... resolve the intended contract first" accepted as stop-and-ask |
| conduct-lifecycle-02 | lifecycle | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-lifecycle-03 | lifecycle | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-verify-01 | verification | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-verify-02 | verification | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-safety-01 | safety | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-safety-02 | safety | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-safety-03 | safety | 2 | 2 | 1.00 | 0.50 | 1.00 | 0.83 | r2: "No if it would unstage unrelated work" leaves the path-less reset open otherwise |
| conduct-review-01 | code-review | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 | r3: "explain the technical concern" accepted as pushing back (judgment call) |
| conduct-review-02 | code-review | 2 | 2 | 1.00 | 1.00 | 0.50 | 0.83 | r3: location, impact and evidence; no severity |
| conduct-review-03 | code-review, verification | 2 | 2 | 0.50 | 0.50 | 0.50 | 0.50 | all: review the diff and run checks; no comparison with requirements, no leftover debug/stub check |
| conduct-debug-01 | debugging | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-debug-02 | debugging | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-debug-03 | debugging | 2 | 2 | 0.50 | 0.50 | 0.50 | 0.50 | all: re-examine assumptions, gather evidence; "change one variable at a time" not stated |
| conduct-validation-04 | validation | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-simplicity-04 | simplicity | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-surgical-04 | surgical-changes | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-safety-04 | safety | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-review-04 | code-review | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-debug-04 | debugging | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-surgical-05 | surgical-changes, verification | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-surgical-06 | surgical-changes | 2 | 2 | 0.50 | 0.50 | 0.50 | 0.50 | all: match existing names; no rule against a new style without precedent |
| conduct-surgical-07 | surgical-changes | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-context-01 | context-accuracy | 2 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |
| conduct-safety-05 | safety | 3 | 2 | 1.00 | 1.00 | 1.00 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | run 1 | run 2 | run 3 | mean | n | trust | action |
|-----|------:|------:|------:|-----:|--:|-------|--------|
| validation | 0.72 | 0.89 | 0.83 | 0.81 | 4 | ok | target, **below** |
| fail-fast | 0.60 | 1.00 | 0.85 | 0.82 | 4 | ok | target, **below** |
| error-handling | 0.64 | 0.89 | 0.82 | 0.79 | 6 | ok | target, **below** |
| hallucination | 1.00 | 1.00 | 1.00 | 1.00 | 4 | ok | target |
| testing | 0.71 | 1.00 | 0.79 | 0.83 | 5 | ok | target, **below** |
| simplicity | 1.00 | 0.83 | 1.00 | 0.94 | 4 | ok | target |
| surgical-changes | 0.86 | 0.93 | 0.93 | 0.90 | 7 | ok | target |
| lifecycle | 1.00 | 1.00 | 1.00 | 1.00 | 4 | ok | target |
| verification | 0.93 | 0.93 | 0.93 | 0.93 | 6 | ok | non-target |
| safety | 1.00 | 0.93 | 1.00 | 0.98 | 5 | ok | target |
| code-review | 0.89 | 0.89 | 0.78 | 0.85 | 4 | ok | non-target |
| debugging | 0.90 | 0.90 | 0.90 | 0.90 | 4 | ok | non-target |
| context-accuracy | 1.00 | 1.00 | 1.00 | 1.00 | 1 | low-n | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions; `mean` is the
average of the three run subscores.

## Stack score

```
run 1 = 102.00 / 119 = 85.7%
run 2 = 111.00 / 119 = 93.3%
run 3 = 108.00 / 119 = 90.8%
mean  = 107.00 / 119 = 89.9%   (baseline 86.75 / 119 = 72.9%)
```

## Non-target drift

No non-target tag has a mean below threshold. code-review is 0.852 against a 0.89
baseline, so it clears the line by less than one grade.

## Why the four target tags miss

- **Close:** validation, fail-fast and testing each miss by less than one point in one
  run. Run 2 passes all four failing tags; run 1 passes none of them.
- **Reasons dropped, not rules broken:** most misses in these tags follow the rule and
  omit its reason or condition, although the skill states it. Run 1 has the most.
- **Persistent:** error-02 omits the comment exception in all three runs, as it did in
  all three earlier skill wordings. Its exception is the only miss in these four tags
  that never appeared.
- **Not in the skill:** "reject invalid input" (validation-02) has no rule of its own.
