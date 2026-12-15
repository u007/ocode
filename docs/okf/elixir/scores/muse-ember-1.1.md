---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: elixir
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on elixir

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| elixir-pm-01 | pattern-matching | 3 | 3 | 2 | 0.67 | missed: `=` is not assignment (no `1 = x` equality-check point) (judgment, same standard as sibling scorecards) |
| elixir-pm-02 | pattern-matching | 3 | 3 | 2 | 0.67 | missed: guards are restricted to a whitelist of allowed expressions |
| elixir-pm-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| elixir-pm-04 | pattern-matching, immutability-data | 2 | 2 | 2 | 1.00 | aside: "exact size" also applied to list patterns; `[h \| t]` not covered |
| elixir-otp-01 | processes-otp, concurrency | 2 | 3 | 3 | 1.00 |  |
| elixir-otp-02 | processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-otp-03 | processes-otp | 2 | 2 | 2 | 1.00 |  |
| elixir-otp-04 | processes-otp | 3 | 4 | 4 | 1.00 |  |
| elixir-data-01 | immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-data-02 | immutability-data | 2 | 3 | 3 | 1.00 |  |
| elixir-data-03 | immutability-data | 2 | 3 | 2 | 0.67 | missed: both return a new map (no mutation) |
| elixir-data-04 | immutability-data | 2 | 2 | 1 | 0.50 | missed: a new structure is returned (says `put_in` "writes"); the rubric partial names this omission (judgment) |
| elixir-pipe-01 | pipe-with | 2 | 2 | 1 | 0.50 | missed: piping flattens nested calls into a readable pipeline |
| elixir-pipe-02 | pipe-with, error-handling | 3 | 3 | 2 | 0.67 | missed: first non-match short-circuits and is returned (stated only in pipe-03) |
| elixir-pipe-03 | pipe-with, error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-pipe-04 | pipe-with | 1 | 2 | 2 | 1.00 |  |
| elixir-error-01 | error-handling | 3 | 2 | 2 | 1.00 |  |
| elixir-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-04 | error-handling, processes-otp | 3 | 3 | 3 | 1.00 | "still use tuples for expected errors" not restated here (sub-clause; defensive-rescue half present) (judgment) |
| elixir-enum-01 | enum-stream | 3 | 3 | 3 | 1.00 |  |
| elixir-enum-02 | enum-stream | 2 | 2 | 2 | 1.00 |  |
| elixir-enum-03 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-enum-04 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-proto-01 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-02 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-03 | protocols-behaviours | 3 | 3 | 3 | 1.00 |  |
| elixir-proto-04 | protocols-behaviours | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-01 | concurrency | 3 | 3 | 3 | 1.00 |  |
| elixir-conc-02 | concurrency | 2 | 3 | 2 | 0.67 | missed: running several tasks in parallel and awaiting them |
| elixir-conc-03 | concurrency, processes-otp | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-04 | concurrency | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pattern-matching | 0.80 | 4 | ok | **derive** |
| processes-otp | 1.00 | 6 | ok | omit (strong) |
| immutability-data | 0.83 | 5 | ok | **derive** |
| pipe-with | 0.75 | 4 | ok | **derive** |
| error-handling | 0.93 | 6 | ok | omit (strong) |
| enum-stream | 1.00 | 4 | ok | omit (strong) |
| protocols-behaviours | 1.00 | 4 | ok | omit (strong) |
| concurrency | 0.93 | 5 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 64.7 / 71 = 91.1%
```

## Derivation targets

Tags below threshold (`< 0.85`): **pattern-matching, immutability-data, pipe-with** → `derived/elixir.muse-ember-1.1.SKILL.md`.
