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

# Scorecard — beam-contributor on conduct (with skill, iteration 2)

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

VALIDATION run, iteration 2: the sharpened `../derived/conduct.beam-contributor.SKILL.md`
was prepended to the answer sheet. Graded from
`../answers/beam-contributor.iter2.with-skill.md` alone, same strictness as the baseline
`beam-contributor.md` and iteration 1 `beam-contributor.iter1.with-skill.md`.
All 50 question ids matched.

## Target tags: baseline vs iteration 1 vs iteration 2

Pass = iteration 2 subscore of 0.85 or more. **7 of 9 pass.**

| tag | baseline | iter 1 | iter 2 | result |
|-----|---------:|-------:|-------:|--------|
| validation | 0.64 | 0.83 | 0.89 | pass |
| fail-fast | 0.75 | 0.90 | 1.00 | pass |
| error-handling | 0.61 | 0.71 | 0.82 | **FAIL** |
| hallucination | 0.60 | 0.75 | 1.00 | pass |
| testing | 0.58 | 0.71 | 0.92 | pass |
| simplicity | 0.78 | 0.89 | 0.78 | **FAIL** |
| surgical-changes | 0.79 | 0.93 | 1.00 | pass |
| lifecycle | 0.67 | 1.00 | 1.00 | pass |
| safety | 0.64 | 0.79 | 1.00 | pass |

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| conduct-validation-01 | validation | 3 | 2 | 2 | 1.00 |  |
| conduct-validation-02 | validation | 2 | 2 | 1 | 0.50 | validates at the boundary; "never pass it through unchecked", but never says to reject invalid input |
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
| conduct-halluc-02 | hallucination | 3 | 2 | 2 | 1.00 |  |
| conduct-halluc-03 | hallucination, verification | 2 | 2 | 2 | 1.00 |  |
| conduct-halluc-04 | hallucination | 2 | 2 | 2 | 1.00 |  |
| conduct-testing-01 | testing | 3 | 2 | 2 | 1.00 | "keep it as a regression guard" accepted; "then make it pass" not stated (judgment call) |
| conduct-testing-02 | testing | 3 | 2 | 2 | 1.00 |  |
| conduct-testing-03 | testing, error-handling | 2 | 2 | 1 | 0.50 | no try-catch, "that hides failures"; never says this defeats the test's purpose (judgment call) |
| conduct-testing-04 | testing, verification | 2 | 2 | 2 | 1.00 |  |
| conduct-simplicity-01 | simplicity | 2 | 2 | 1 | 0.50 | says simplify; never says reduce to the minimum that solves the problem (judgment call) |
| conduct-simplicity-02 | simplicity | 3 | 2 | 2 | 1.00 | "unless it is needed now ... instead of building it speculatively" accepted as YAGNI (judgment call) |
| conduct-simplicity-03 | simplicity | 2 | 2 | 1 | 0.50 | no single-use abstraction; never says when to abstract (a real second use) |
| conduct-surgical-01 | surgical-changes | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-02 | surgical-changes | 2 | 2 | 2 | 1.00 |  |
| conduct-surgical-03 | surgical-changes | 1 | 1 | 1 | 1.00 |  |
| conduct-lifecycle-01 | lifecycle | 3 | 2 | 2 | 1.00 |  |
| conduct-lifecycle-02 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| conduct-lifecycle-03 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| conduct-verify-01 | verification | 3 | 2 | 2 | 1.00 |  |
| conduct-verify-02 | verification | 2 | 2 | 2 | 1.00 |  |
| conduct-safety-01 | safety | 3 | 2 | 2 | 1.00 |  |
| conduct-safety-02 | safety | 3 | 2 | 2 | 1.00 |  |
| conduct-safety-03 | safety | 2 | 2 | 2 | 1.00 |  |
| conduct-review-01 | code-review | 3 | 2 | 2 | 1.00 | "discuss with evidence, do not implement questionable feedback blindly" accepted as pushing back (judgment call) |
| conduct-review-02 | code-review | 2 | 2 | 2 | 1.00 |  |
| conduct-review-03 | code-review, verification | 2 | 2 | 1 | 0.50 | self-reviews the diff and runs checks; no comparison with requirements, no leftover debug/stub check |
| conduct-debug-01 | debugging | 3 | 2 | 2 | 1.00 |  |
| conduct-debug-02 | debugging | 3 | 2 | 2 | 1.00 |  |
| conduct-debug-03 | debugging | 2 | 2 | 1 | 0.50 | stop guessing, re-examine assumptions; "change one variable at a time" not stated |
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
| validation | 0.89 | 4 | ok | target |
| fail-fast | 1.00 | 4 | ok | target |
| error-handling | 0.82 | 6 | ok | target, **below** |
| hallucination | 1.00 | 4 | ok | target |
| testing | 0.92 | 5 | ok | target |
| simplicity | 0.78 | 4 | ok | target, **below** |
| surgical-changes | 1.00 | 7 | ok | target |
| lifecycle | 1.00 | 4 | ok | target |
| verification | 0.93 | 6 | ok | non-target |
| safety | 1.00 | 5 | ok | target |
| code-review | 0.89 | 4 | ok | non-target |
| debugging | 0.90 | 4 | ok | non-target |
| context-accuracy | 1.00 | 1 | low-n | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = 111.50 / 119 = 93.7%   (baseline 72.9%, iteration 1 84.5%)
```

## Non-target drift

No non-target tag is below threshold, and none is below its baseline.

## Why the two target tags still miss

- **error-handling:** error-02 and testing-03. The skill states both missing
  points (mention the comment exception with the logging rule; hiding failures
  defeats the purpose of the test) and the answers omit them.
- **simplicity:** simplicity-01 and simplicity-03. The skill states the
  second-use condition, which the model put in its simplicity-01 answer but not in
  simplicity-03. The skill has no "reduce to the minimum that solves the problem"
  rule, and the baseline and iteration 1 answers both stated it.

Either tag passes if either of its two questions gains its missing point.
