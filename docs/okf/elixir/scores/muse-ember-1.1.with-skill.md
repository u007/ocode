---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: elixir
stack_corpus_rev: 1
threshold: 0.85
validation: with-skill
skill: ../derived/elixir.muse-ember-1.1.SKILL.md
baseline: muse-ember-1.1.md
---

# Validation scorecard — muse-ember-1.1 on elixir (with skill)

Only questions carrying a targeted tag are graded. Non-target tags and the stack score are not computed.

## Per-question results

| id | tags | weight | full | awarded | normalized | baseline | notes |
|----|------|-------:|-----:|--------:|-----------:|---------:|-------|
| elixir-pm-01 | pattern-matching | 3 | 3 | 3 | 1.00 | 0.67 | "not assignment", literal mismatch is an equality check |
| elixir-pm-02 | pattern-matching | 3 | 3 | 3 | 1.00 | 0.67 | guard whitelist stated; aside "`member`/type checks" is garbled, not scored |
| elixir-pm-03 | pattern-matching | 2 | 2 | 2 | 1.00 | 1.00 |  |
| elixir-pm-04 | pattern-matching, immutability-data | 2 | 2 | 2 | 1.00 | 1.00 | `[h \| t]` still not covered; credited as in baseline |
| elixir-data-01 | immutability-data | 2 | 2 | 2 | 1.00 | 1.00 |  |
| elixir-data-02 | immutability-data | 2 | 3 | 3 | 1.00 | 1.00 | struct point credited on fixed module-tied fields; `__struct__`/`defstruct` not named (strict reading would be 2/3, tag about 0.93, still PASS) |
| elixir-data-03 | immutability-data | 2 | 3 | 3 | 1.00 | 0.67 | both return new structures |
| elixir-data-04 | immutability-data | 2 | 2 | 2 | 1.00 | 0.50 | new structure returned, original unchanged |
| elixir-pipe-01 | pipe-with | 2 | 2 | 2 | 1.00 | 0.50 | flattening purpose stated |
| elixir-pipe-02 | pipe-with, error-handling | 3 | 3 | 3 | 1.00 | 0.67 | short-circuit returns the unmatched value |
| elixir-pipe-03 | pipe-with, error-handling | 2 | 2 | 2 | 1.00 | 1.00 |  |
| elixir-pipe-04 | pipe-with | 1 | 2 | 2 | 1.00 | 1.00 |  |

## Target tags: baseline vs with-skill

| tag | baseline | with-skill | n | result |
|-----|---------:|-----------:|--:|--------|
| pattern-matching | 0.80 | 1.00 | 4 | PASS |
| immutability-data | 0.83 | 1.00 | 5 | PASS |
| pipe-with | 0.75 | 1.00 | 4 | PASS |

## Grader notes

All five directives absorbed.
