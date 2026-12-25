---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: csharp
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on csharp

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some lost
> points may be brevity rather than missing knowledge. Compare only with scorecards that used the
> same setting.

Provenance: rereview of the stored answers (graded blind to the earlier scorecard and derived skill).
Answers were produced closed-book, in an isolated HOME with tools denied and the hy4-flash tuning
skills disabled; no tool executed.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| csharp-null-01 | types-nullability | 3 | 3 | 3 | 1.00 | `!!` history not mentioned (not asked) |
| csharp-null-02 | types-nullability | 3 | 3 | 2 | 0.67 | default values (zeroed struct vs null) not stated |
| csharp-null-03 | types-nullability | 3 | 3 | 3 | 1.00 | record struct mutability only implied via `readonly record struct` |
| csharp-null-04 | types-nullability | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-01 | pattern-matching | 2 | 2 | 1 | 0.50 | says exhaustiveness is required at compile time; CS8509 is only a warning |
| csharp-pattern-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-04 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-linq-01 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-02 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-03 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-linq-04 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-async-01 | async | 3 | 3 | 3 | 1.00 | also claims ValueTask has no ConfigureAwait (false, not scored) |
| csharp-async-02 | async | 3 | 3 | 3 | 1.00 |  |
| csharp-async-03 | async | 2 | 2 | 2 | 1.00 |  |
| csharp-async-04 | async | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-01 | generics | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-02 | generics | 2 | 3 | 3 | 1.00 |  |
| csharp-generics-03 | generics | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-04 | generics | 1 | 2 | 2 | 1.00 |  |
| csharp-delegate-01 | delegates-events, linq | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-02 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-03 | delegates-events | 3 | 3 | 3 | 1.00 |  |
| csharp-delegate-04 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-01 | disposal | 3 | 2 | 2 | 1.00 |  |
| csharp-dispose-02 | disposal, async | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-03 | disposal | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-04 | disposal | 2 | 2 | 2 | 1.00 |  |
| csharp-span-01 | collections-spans | 2 | 2 | 2 | 1.00 |  |
| csharp-span-02 | collections-spans | 3 | 3 | 3 | 1.00 |  |
| csharp-span-03 | collections-spans | 2 | 2 | 2 | 1.00 |  |
| csharp-span-04 | collections-spans | 2 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types-nullability | 0.91 (90.9%) | 4 | ok | omit |
| pattern-matching | 0.88 (87.5%) | 4 | ok | omit |
| linq | 1.00 (100.0%) | 5 | ok | omit |
| async | 1.00 (100.0%) | 5 | ok | omit |
| generics | 1.00 (100.0%) | 4 | ok | omit |
| delegates-events | 1.00 (100.0%) | 4 | ok | omit |
| disposal | 1.00 (100.0%) | 4 | ok | omit |
| collections-spans | 1.00 (100.0%) | 4 | ok | omit |

## Stack score

```
stack_score = 71.000 / 73 = 97.3%
```

## Close calls

- null-01 and null-03 are awarded in full (the `!!` history is not asked; record-struct mutability is
  implied). Withholding either one would put `types-nullability` at 0.82, below threshold.

## Derivation targets

No tag is below the threshold (0.85).
