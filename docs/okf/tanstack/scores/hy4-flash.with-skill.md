---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: tanstack
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on tanstack (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

**PASS** on the target tags. One run.

Answers: `../answers/hy4-flash.with-skill.md`, produced with `../derived/tanstack.hy4-flash.SKILL.md` injected.
Baseline: `hy4-flash.md`. **Only the questions carrying a target tag were graded**, so there is no
stack score and no subscore for other tags. Graded at the baseline card's strictness; the grader did
not run the answerer. Validation only: no answer, key or skill was edited.

## Target tags

Threshold 0.85.

| tag | n | baseline | with skill | result |
|-----|--:|---------:|-----------:|--------|
| query-fn | 6 | 0.846 | 1.000 | PASS |

## Per-question results (target-tag questions only)

| id | tags | weight | full | awarded | baseline norm. | with-skill norm. | notes |
|----|------|-------:|-----:|--------:|---------------:|-----------------:|-------|
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 | 1.00 |  |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 2 | 0.50 | 1.00 |  |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 | 1.00 |  |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 | 1.00 | wrong side claim: `fetchQuery`/`prefetchQuery` have no success/error callback options |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 | 1.00 |  |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 2 | 0.50 | 1.00 |  |
