---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: elixir
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on elixir

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

**Provenance:** `ocode run -effort med`, isolated `HOME`, every tool denied, one session per sheet,
audited (no tool calls). The system prompt still held ocode's communication style, bundled skill
catalogue and ocode-memory reference.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| elixir-pm-01 | pattern-matching | 3 | 3 | 3 | 1.00 | binds on match, `MatchError` on failure; non-assignment shown through the literal `:ok` check and the pin/rebind remark |
| elixir-pm-02 | pattern-matching | 3 | 3 | 3 | 1.00 |  |
| elixir-pm-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| elixir-pm-04 | pattern-matching, immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-otp-01 | processes-otp, concurrency | 2 | 3 | 3 | 1.00 |  |
| elixir-otp-02 | processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-otp-03 | processes-otp | 2 | 2 | 2 | 1.00 | off-rubric aside: OS signals do not arrive in `handle_info` by default |
| elixir-otp-04 | processes-otp | 3 | 4 | 4 | 1.00 |  |
| elixir-data-01 | immutability-data | 2 | 2 | 2 | 1.00 |  |
| elixir-data-02 | immutability-data | 2 | 3 | 3 | 1.00 | off-rubric aside: `Enum.reduce/3` takes no options |
| elixir-data-03 | immutability-data | 2 | 3 | 2 | 0.67 | missed: both forms return a new map / neither mutates; says it only of `Map.put` |
| elixir-data-04 | immutability-data | 2 | 2 | 2 | 1.00 | (judgment) both points present. Off-rubric error: says the path form works on structs through `Access`; structs and plain lists do not implement it by default. Not withheld: neither point scores the mechanism and the reference answer also lists structs |
| elixir-pipe-01 | pipe-with | 2 | 2 | 1 | 0.50 | first-argument rule correct; nothing on flattening nested calls into a readable pipeline |
| elixir-pipe-02 | pipe-with, error-handling | 3 | 3 | 3 | 1.00 |  |
| elixir-pipe-03 | pipe-with, error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-pipe-04 | pipe-with | 1 | 2 | 2 | 1.00 | non-first position + `then/2`; single-call case not mentioned |
| elixir-error-01 | error-handling | 3 | 2 | 2 | 1.00 |  |
| elixir-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| elixir-error-03 | error-handling | 2 | 2 | 2 | 1.00 | (judgment) off-rubric syntax errors: `catch` clauses are `:throw, value ->` / `:exit, reason ->`, not `throw: value`; `SomeError -> e` is not a rescue binding |
| elixir-error-04 | error-handling, processes-otp | 3 | 3 | 3 | 1.00 |  |
| elixir-enum-01 | enum-stream | 3 | 3 | 3 | 1.00 |  |
| elixir-enum-02 | enum-stream | 2 | 2 | 2 | 1.00 |  |
| elixir-enum-03 | enum-stream | 2 | 3 | 3 | 1.00 |  |
| elixir-enum-04 | enum-stream | 2 | 3 | 3 | 1.00 | generator pattern-match filtering not mentioned |
| elixir-proto-01 | protocols-behaviours | 2 | 2 | 1 | 0.50 | missed: new or third-party types can implement the protocol (open/extensible). Also wrongly lists `Access` as a protocol (it is a behaviour) |
| elixir-proto-02 | protocols-behaviours | 2 | 2 | 2 | 1.00 |  |
| elixir-proto-03 | protocols-behaviours | 3 | 3 | 3 | 1.00 |  |
| elixir-proto-04 | protocols-behaviours | 1 | 2 | 2 | 1.00 |  |
| elixir-conc-01 | concurrency | 3 | 3 | 3 | 1.00 |  |
| elixir-conc-02 | concurrency | 2 | 3 | 2 | 0.67 | missed: running several tasks in parallel and awaiting them |
| elixir-conc-03 | concurrency, processes-otp | 1 | 2 | 2 | 1.00 | off-rubric aside: `Agent.put/2` does not exist |
| elixir-conc-04 | concurrency | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pattern-matching | 1.00 | 4 | ok | omit (strong) |
| immutability-data | 0.93 | 5 | ok | omit |
| processes-otp | 1.00 | 6 | ok | omit (strong) |
| concurrency | 0.93 | 5 | ok | omit |
| pipe-with | 0.88 | 4 | ok | omit |
| error-handling | 1.00 | 6 | ok | omit (strong) |
| enum-stream | 1.00 | 4 | ok | omit (strong) |
| protocols-behaviours | 0.88 | 4 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 67.67 / 71 = 95.3%
```

## Derivation targets

No tag is below threshold (`< 0.85`). No derived skill.
