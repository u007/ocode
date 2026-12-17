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

# Scorecard — beam-contributor on conduct (with skill, iteration 3)

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

VALIDATION run, iteration 3: the re-sharpened `../derived/conduct.beam-contributor.SKILL.md`
was prepended to the answer sheet. Graded from
`../answers/beam-contributor.iter3.with-skill.md` alone, same strictness as the baseline
and iterations 1 and 2. All 50 question ids matched.

This is the third attempt, so any tag that passes here does so partly as a result of retrying.

## Target tags: baseline vs iterations 1, 2 and 3

Pass = iteration 3 subscore of 0.85 or more. **6 of 9 pass; the run as a whole does not.**

| tag | baseline | iter 1 | iter 2 | iter 3 | result |
|-----|---------:|-------:|-------:|-------:|--------|
| validation | 0.64 | 0.83 | 0.89 | 1.00 | pass |
| fail-fast | 0.75 | 0.90 | 1.00 | 1.00 | pass |
| error-handling | 0.61 | 0.71 | 0.82 | 0.82 | **FAIL** |
| hallucination | 0.60 | 0.75 | 1.00 | 0.85 | pass (exactly 0.85) |
| testing | 0.58 | 0.71 | 0.92 | 0.71 | **FAIL** |
| simplicity | 0.78 | 0.89 | 0.78 | 0.83 | **FAIL** |
| surgical-changes | 0.79 | 0.93 | 1.00 | 1.00 | pass |
| lifecycle | 0.67 | 1.00 | 1.00 | 1.00 | pass |
| safety | 0.64 | 0.79 | 1.00 | 1.00 | pass |

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| conduct-validation-01 | validation | 3 | 2 | 2 | 1.00 |  |
| conduct-validation-02 | validation | 2 | 2 | 2 | 1.00 |  |
| conduct-validation-03 | validation, lifecycle | 2 | 2 | 2 | 1.00 |  |
| conduct-failfast-01 | fail-fast | 3 | 2 | 2 | 1.00 |  |
| conduct-failfast-02 | fail-fast | 3 | 2 | 2 | 1.00 |  |
| conduct-failfast-03 | fail-fast, testing | 2 | 2 | 2 | 1.00 |  |
| conduct-failfast-04 | fail-fast, error-handling | 2 | 2 | 2 | 1.00 |  |
| conduct-error-01 | error-handling | 3 | 2 | 2 | 1.00 |  |
| conduct-error-02 | error-handling | 3 | 2 | 1 | 0.50 | logs attempt + error with context; no intentionally-not-logged carve-out |
| conduct-error-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| conduct-error-04 | error-handling | 2 | 2 | 2 | 1.00 |  |
| conduct-halluc-01 | hallucination | 3 | 2 | 2 | 1.00 |  |
| conduct-halluc-02 | hallucination | 3 | 2 | 1 | 0.50 | checks docs for the installed version; never says training data may be stale |
| conduct-halluc-03 | hallucination, verification | 2 | 2 | 2 | 1.00 |  |
| conduct-halluc-04 | hallucination | 2 | 2 | 2 | 1.00 |  |
| conduct-testing-01 | testing | 3 | 2 | 1 | 0.50 | failing test first, "then keep that test"; no "make it pass" and no regression-guard reason |
| conduct-testing-02 | testing | 3 | 2 | 2 | 1.00 |  |
| conduct-testing-03 | testing, error-handling | 2 | 2 | 1 | 0.50 | fail loudly, no try-catch; never says hiding failures defeats the test's purpose |
| conduct-testing-04 | testing, verification | 2 | 2 | 1 | 0.50 | coverage first and tests pass before; never says they must pass after the refactor |
| conduct-simplicity-01 | simplicity | 2 | 2 | 2 | 1.00 |  |
| conduct-simplicity-02 | simplicity | 3 | 2 | 1 | 0.50 | no speculative parameters; gives neither the cost nor the "only when needed" condition accepted in earlier runs (judgment call) |
| conduct-simplicity-03 | simplicity | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-01 | surgical-changes | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-02 | surgical-changes | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-03 | surgical-changes | 1 | 1 | 1 | 1.00 |  |
| conduct-lifecycle-01 | lifecycle | 3 | 2 | 2 | 1.00 | surfaces the conflict, then "ask or update the docs deliberately" accepted as stop-and-ask (judgment call) |
| conduct-lifecycle-02 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| conduct-lifecycle-03 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| conduct-verify-01 | verification | 3 | 2 | 2 | 1.00 |  |
| conduct-verify-02 | verification | 2 | 2 | 2 | 1.00 |  |
| conduct-safety-01 | safety | 3 | 2 | 2 | 1.00 |  |
| conduct-safety-02 | safety | 3 | 2 | 2 | 1.00 |  |
| conduct-safety-03 | safety | 2 | 2 | 2 | 1.00 |  |
| conduct-review-01 | code-review | 3 | 2 | 2 | 1.00 | "explain your reasoning with evidence before making changes" accepted as pushing back (judgment call) |
| conduct-review-02 | code-review | 2 | 2 | 2 | 1.00 | "concrete, reproducible, impactful", not style noise, accepted as the real-bug focus (judgment call) |
| conduct-review-03 | code-review, verification | 2 | 2 | 1 | 0.50 | self-reviews the diff and runs checks; no comparison with requirements, no leftover debug/stub check |
| conduct-debug-01 | debugging | 3 | 2 | 2 | 1.00 |  |
| conduct-debug-02 | debugging | 3 | 2 | 2 | 1.00 |  |
| conduct-debug-03 | debugging | 2 | 2 | 1 | 0.50 | stop patching, gather evidence; "change one variable at a time" not stated |
| conduct-validation-04 | validation | 2 | 2 | 2 | 1.00 |  |
| conduct-simplicity-04 | simplicity | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-04 | surgical-changes | 2 | 2 | 2 | 1.00 |  |
| conduct-safety-04 | safety | 3 | 2 | 2 | 1.00 |  |
| conduct-review-04 | code-review | 2 | 2 | 2 | 1.00 |  |
| conduct-debug-04 | debugging | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-05 | surgical-changes, verification | 3 | 2 | 2 | 1.00 |  |
| conduct-surgical-06 | surgical-changes | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-07 | surgical-changes | 2 | 2 | 2 | 1.00 |  |
| conduct-context-01 | context-accuracy | 2 | 2 | 2 | 1.00 |  |
| conduct-safety-05 | safety | 3 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| validation | 1.00 | 4 | ok | target |
| fail-fast | 1.00 | 4 | ok | target |
| error-handling | 0.82 | 6 | ok | target, **below** |
| hallucination | 0.85 | 4 | ok | target |
| testing | 0.71 | 5 | ok | target, **below** |
| simplicity | 0.83 | 4 | ok | target, **below** |
| surgical-changes | 1.00 | 7 | ok | target |
| lifecycle | 1.00 | 4 | ok | target |
| verification | 0.86 | 6 | ok | non-target |
| safety | 1.00 | 5 | ok | target |
| code-review | 0.89 | 4 | ok | non-target |
| debugging | 0.90 | 4 | ok | non-target |
| context-accuracy | 1.00 | 1 | low-n | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = 109.00 / 119 = 91.6%   (baseline 72.9%, iteration 1 84.5%, iteration 2 93.7%)
```

## Non-target drift

No non-target tag is below threshold. verification is 0.86 against a 0.93 baseline
(testing-04 lost "pass after the refactor").

## Why the three target tags still miss

- **error-handling:** error-02 and testing-03, the same two questions as
  iteration 2. The skill states both missing points in stronger words than before
  and the answers still omit them.
- **testing:** testing-01, testing-03 and testing-04. Iteration 2 had full marks on
  testing-01 and testing-04. The skill's testing-01 rule did not change; its
  refactor rule says tests must pass before, but not after.
- **simplicity:** simplicity-02 alone. The two iteration 2 misses, simplicity-01
  and simplicity-03, are fixed.

Four questions fell and three rose against iteration 2, so single-run noise is
about as large as the remaining gaps.
