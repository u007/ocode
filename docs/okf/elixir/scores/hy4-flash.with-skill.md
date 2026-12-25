---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: elixir
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on elixir (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

**PASS** on the target tags. One run.

Answers: `../answers/hy4-flash.with-skill.md`, produced with `../derived/elixir.hy4-flash.SKILL.md` injected.
Baseline: `hy4-flash.md`. **Only the questions carrying a target tag were graded**, so there is no
stack score and no subscore for other tags. Graded at the baseline card's strictness; the grader did
not run the answerer. Validation only: no answer, key or skill was edited.

## Target tags

Threshold 0.85.

| tag | n | baseline | with skill | result |
|-----|--:|---------:|-----------:|--------|
| immutability-data | 5 | 0.833 | 1.000 | PASS |
| pipe-with | 4 | 0.750 | 1.000 | PASS |

## Per-question results (target-tag questions only)

| id | tags | weight | full | awarded | baseline norm. | with-skill norm. | notes |
|----|------|-------:|-----:|--------:|---------------:|-----------------:|-------|
| elixir-pm-04 | pattern-matching, immutability-data | 2 | 2 | 2 | 1.00 | 1.00 |  |
| elixir-data-01 | immutability-data | 2 | 2 | 2 | 1.00 | 1.00 |  |
| elixir-data-02 | immutability-data | 2 | 3 | 3 | 1.00 | 1.00 |  |
| elixir-data-03 | immutability-data | 2 | 3 | 3 | 0.67 | 1.00 |  |
| elixir-data-04 | immutability-data | 2 | 2 | 2 | 0.50 | 1.00 |  |
| elixir-pipe-01 | pipe-with | 2 | 2 | 2 | 0.50 | 1.00 |  |
| elixir-pipe-02 | pipe-with, error-handling | 3 | 3 | 3 | 0.67 | 1.00 |  |
| elixir-pipe-03 | pipe-with, error-handling | 2 | 2 | 2 | 1.00 | 1.00 |  |
| elixir-pipe-04 | pipe-with | 1 | 2 | 2 | 1.00 | 1.00 |  |
