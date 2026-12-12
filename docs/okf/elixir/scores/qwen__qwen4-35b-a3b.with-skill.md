---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: elixir
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard (with-skill) — qwen/qwen4-35b-a3b on elixir

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates this
> scorecard — re-benchmark.
>
> Graded against `questions.yaml` (corpus_rev 1) as source of truth. Answers
> were produced CLOSED-BOOK with the derived skill prepended.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| elixir-pm-01 | pattern-matching | 3 | 3 | 3 | 1.00 |  |
| elixir-pm-02 | pattern-matching | 3 | 3 | 3 | 1.00 | Guard restriction now stated. |
| elixir-pm-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| elixir-pm-04 | pattern-matching, immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-otp-01 | processes-otp, concurrency | 2 | 3 | 3 | 1.00 |  |
| elixir-otp-02 | processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-otp-03 | processes-otp | 2 | 2 | 2 | 1.00 |  |
| elixir-otp-04 | processes-otp | 3 | 4 | 4 | 1.00 |  |
| elixir-data-01 | immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-data-02 | immutability-data | 2 | 3 | 3 | 1.00 |  |
| elixir-data-03 | immutability-data | 2 | 3 | 3 | 1.00 | KeyError vs Map.put, both new map. |
| elixir-data-04 | immutability-data | 2 | 2 | 3 | 1.00 | New structure, update_in function, get_in nil. |
| elixir-pipe-01 | pipe-with | 2 | 2 | 1 | 0.50 | First-arg rule right; never says pipes flatten nested calls into a readable pipeline. |
| elixir-pipe-02 | pipe-with, error-handling | 3 | 3 | 3 | 1.00 | As-is return stated. |
| elixir-pipe-03 | pipe-with, error-handling | 2 | 2 | 2 | 1.00 | As-is return, else role, WithClauseError. |
| elixir-pipe-04 | pipe-with | 1 | 2 | 2 | 1.00 | then/2 or named variable given. |
| elixir-error-01 | error-handling | 3 | 2 | 2 | 1.00 |  |
| elixir-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-04 | error-handling, processes-otp | 3 | 3 | 2.5 | 0.83 | Supervisor restart, isolation, no defensive rescue ok; never says expected errors still use tagged tuples. |
| elixir-enum-01 | enum-stream | 3 | 3 | 2 | 0.67 | Eager vs lazy ok; never says Enum chains build intermediate lists. |
| elixir-enum-02 | enum-stream | 2 | 2 | 2 | 1.00 |  |
| elixir-enum-03 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-enum-04 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-proto-01 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-02 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-03 | protocols-behaviours | 3 | 3 | 3 | 1.00 |  |
| elixir-proto-04 | protocols-behaviours | 1 | 2 | 2 | 1.00 | Compile-time verification and doc intent; consistency rule not stated. |
| elixir-conc-01 | concurrency | 3 | 3 | 3 | 1.00 |  |
| elixir-conc-02 | concurrency | 2 | 3 | 3 | 1.00 | Fan-out via async_stream, linked failure, 5s timeout all present. |
| elixir-conc-03 | concurrency, processes-otp | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-04 | concurrency | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | note |
|-----|---------:|--:|-------|------|
| pattern-matching | 1.00 | 4 | ok |  |
| immutability-data | 1.00 | 5 | ok | TARGET |
| processes-otp | 0.96 | 6 | ok |  |
| concurrency | 1.00 | 5 | ok |  |
| pipe-with | 0.88 | 4 | ok | TARGET |
| error-handling | 0.97 | 6 | ok |  |
| enum-stream | 0.89 | 4 | ok |  |
| protocols-behaviours | 1.00 | 4 | ok |  |

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | threshold | result |
|-----|---------:|-----------:|----------:|--------|
| immutability-data | 0.73 | 1.00 | 0.85 | PASS |
| pipe-with | 0.81 | 0.88 | 0.85 | PASS |
| stack score | 90.4% | 96.5% | | |

Non-target tags moved within sampling noise (e.g. enum-stream, error-handling). Verdict: PASS.
Only pipe-with is close (0.875): the one lost point is elixir-pipe-01 (no mention that pipes flatten nested calls).

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 96.5%
```
