---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: elixir
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on elixir

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

Provenance: rereview; closed-book; isolated HOME, tools denied, hy4-flash tuning skills disabled; no tool executed.

Grading rule: a compound rubric point is awarded when its core concept is stated; withheld when the core is absent or only implied, or the answer states something false that contradicts it.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| elixir-pm-01 | pattern-matching | 3 | 3 | 2 | 0.67 | never says `=` is not assignment (no equality-check case such as `1 = x`); only repeats "match operator" from the question |
| elixir-pm-02 | pattern-matching | 3 | 3 | 3 | 1.00 |  |
| elixir-pm-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| elixir-pm-04 | pattern-matching, immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-otp-01 | processes-otp, concurrency | 2 | 3 | 3 | 1.00 |  |
| elixir-otp-02 | processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-otp-03 | processes-otp | 2 | 2 | 2 | 1.00 |  |
| elixir-otp-04 | processes-otp | 3 | 4 | 4 | 1.00 |  |
| elixir-data-01 | immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-data-02 | immutability-data | 2 | 3 | 3 | 1.00 |  |
| elixir-data-03 | immutability-data | 2 | 3 | 2 | 0.67 | never says both forms return a new map |
| elixir-data-04 | immutability-data | 2 | 2 | 1 | 0.50 | never says a new structure is returned; claims `put_in` creates missing keys along the way (intermediates raise); uses `Enum.at` as an accessor |
| elixir-pipe-01 | pipe-with | 2 | 2 | 1 | 0.50 | first-argument rule right; nothing on flattening nested calls into a pipeline |
| elixir-pipe-02 | pipe-with, error-handling | 3 | 3 | 2 | 0.67 | never says the first non-matching value is returned from `with` (only implied) |
| elixir-pipe-03 | pipe-with, error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-pipe-04 | pipe-with | 1 | 2 | 2 | 1.00 |  |
| elixir-error-01 | error-handling | 3 | 2 | 2 | 1.00 |  |
| elixir-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-03 | error-handling | 2 | 2 | 2 | 1.00 | full; writes `rescue ErrorType => e`, which is not Elixir syntax |
| elixir-error-04 | error-handling, processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-enum-01 | enum-stream | 3 | 3 | 3 | 1.00 |  |
| elixir-enum-02 | enum-stream | 2 | 2 | 2 | 1.00 |  |
| elixir-enum-03 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-enum-04 | enum-stream | 2 | 3 | 3 | 1.00 | full; multiple-generator nesting not explained |
| elixir-proto-01 | protocols-behaviours | 2 | 2 | 2 | 1.00 | full; lists `Access` as a protocol (it is a behaviour) |
| elixir-proto-02 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-03 | protocols-behaviours | 3 | 3 | 3 | 1.00 |  |
| elixir-proto-04 | protocols-behaviours | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-01 | concurrency | 3 | 3 | 3 | 1.00 |  |
| elixir-conc-02 | concurrency | 2 | 3 | 2 | 0.67 | running several tasks in parallel not mentioned |
| elixir-conc-03 | concurrency, processes-otp | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-04 | concurrency | 2 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pattern-matching | 0.90 | 4 | ok | omit (strong) |
| immutability-data | 0.83 | 5 | ok | **derive** |
| processes-otp | 1.00 | 6 | ok | omit (strong) |
| concurrency | 0.93 | 5 | ok | omit (strong) |
| pipe-with | 0.75 | 4 | ok | **derive** |
| error-handling | 0.93 | 6 | ok | omit (strong) |
| enum-stream | 1.00 | 4 | ok | omit (strong) |
| protocols-behaviours | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 92.5%
```

## Derivation targets

Tags below threshold (`< 0.85`): **immutability-data, pipe-with** → `derived/elixir.hy4-flash.SKILL.md`.
