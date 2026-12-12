---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: elixir
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on elixir

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates this
> scorecard — re-benchmark.
>
> Graded against `questions.yaml` (corpus_rev 1) as source of truth. Answers
> were produced CLOSED-BOOK (`ocode run`, tools denied, empty scratch cwd).

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| elixir-pm-01 | pattern-matching | 3 | 3 | 3 | 1.00 | Match+bind, MatchError, explicitly "not assignment". |
| elixir-pm-02 | pattern-matching | 3 | 3 | 2 | 0.67 | Order, FunctionClauseError ok; never states guards are restricted to a whitelist. |
| elixir-pm-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| elixir-pm-04 | pattern-matching, immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-otp-01 | processes-otp, concurrency | 2 | 3 | 3 | 1.00 |  |
| elixir-otp-02 | processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-otp-03 | processes-otp | 2 | 2 | 2 | 1.00 | Correct. |
| elixir-otp-04 | processes-otp | 3 | 4 | 4 | 1.00 |  |
| elixir-data-01 | immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-data-02 | immutability-data | 2 | 3 | 3 | 1.00 |  |
| elixir-data-03 | immutability-data | 2 | 3 | 0.5 | 0.17 | WRONG: says both add a missing key and are identical; misses that %{m | k: v} raises KeyError. Also falsely claims update syntax needs literal keys. |
| elixir-data-04 | immutability-data | 2 | 2 | 1 | 0.50 | Reads by path, update_in takes a function; never states a new structure is returned; wrongly claims put_in creates intermediate structures. |
| elixir-pipe-01 | pipe-with | 2 | 2 | 2 | 1.00 |  |
| elixir-pipe-02 | pipe-with, error-handling | 3 | 3 | 2 | 0.67 | Flat chaining and <- matching ok; says a failure runs else, not that the non-matching value is returned as-is. |
| elixir-pipe-03 | pipe-with, error-handling | 2 | 2 | 2 | 1.00 | Correct as-is return and else role; says no matching else raises MatchError (actually WithClauseError) - not in rubric. |
| elixir-pipe-04 | pipe-with | 1 | 2 | 1 | 0.50 | Single call / non-first arg ok; fix offered is a comprehension or direct call, never then/2 or a named variable. |
| elixir-error-01 | error-handling | 3 | 2 | 2 | 1.00 |  |
| elixir-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-04 | error-handling, processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-enum-01 | enum-stream | 3 | 3 | 2 | 0.67 | Eager vs lazy ok; never says Enum chains build intermediate lists. |
| elixir-enum-02 | enum-stream | 2 | 2 | 2 | 1.00 |  |
| elixir-enum-03 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-enum-04 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-proto-01 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-02 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-03 | protocols-behaviours | 3 | 3 | 3 | 1.00 |  |
| elixir-proto-04 | protocols-behaviours | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-01 | concurrency | 3 | 3 | 3 | 1.00 |  |
| elixir-conc-02 | concurrency | 2 | 3 | 2 | 0.67 | async/await ok; no multi-task fan-out; claims await re-raises and task is not killed on timeout (it is linked). |
| elixir-conc-03 | concurrency, processes-otp | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-04 | concurrency | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pattern-matching | 0.90 | 4 | ok | omit (strong) |
| processes-otp | 1.00 | 6 | ok | omit (strong) |
| immutability-data | 0.73 | 5 | ok | **derive** |
| pipe-with | 0.81 | 4 | ok | **derive** |
| error-handling | 0.93 | 6 | ok | omit (strong) |
| enum-stream | 0.89 | 4 | ok | omit (strong) |
| protocols-behaviours | 1.00 | 4 | ok | omit (strong) |
| concurrency | 0.93 | 5 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 90.4%
```

## Derivation targets

Tags below threshold (`< 0.85`): **immutability-data, pipe-with** → feed into
`derived/elixir.qwen__qwen4-35b-a3b.SKILL.md`.
