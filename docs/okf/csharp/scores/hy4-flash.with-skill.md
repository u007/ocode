---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: csharp
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard (with-skill) — hy4-flash on csharp

> Valid ONLY for `hy4-flash` @ `4`, with `derived/csharp.hy4-flash.SKILL.md` prepended. Validation run,
> no new skill derived.

> **Communication style: on.** When on, ocode's default system prompt asks for short replies, so some lost
> points may be brevity rather than missing knowledge. Compare only with scorecards that used the same setting.

Grading rule (same as the baseline): whole rubric points only. A materially wrong claim about the tested
construct withholds the point. A requirement joined to a point by a semicolon is part of that point; a
parenthetical is not.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| csharp-null-01 | types-nullability | 3 | 3 | 3 | 1.00 | `!!` never shipped now stated |
| csharp-null-02 | types-nullability | 3 | 3 | 3 | 1.00 | defaults now stated (baseline miss fixed) |
| csharp-null-03 | types-nullability | 3 | 3 | 2 | 0.67 | (judgment) record/record struct/class equality correct; third point withheld: never says `record struct` positional members are mutable, only that `readonly record struct` is immutable (baseline stated both halves) |
| csharp-null-04 | types-nullability | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-01 | pattern-matching | 2 | 2 | 1 | 0.50 | calls non-exhaustive CS8509 a compile **error**; it is a warning (verified on .NET SDK 9). Second point withheld |
| csharp-pattern-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-04 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-linq-01 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-02 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-03 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-linq-04 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-async-01 | async | 3 | 3 | 2 | 0.67 | (judgment) `default(ValueTask)` now correct, but says `ValueTask` has no `ConfigureAwait` method, stated as a consumption rule; it has one (verified). Consumption point withheld |
| csharp-async-02 | async | 3 | 3 | 3 | 1.00 |  |
| csharp-async-03 | async | 2 | 2 | 2 | 1.00 |  |
| csharp-async-04 | async | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-01 | generics | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-02 | generics | 2 | 3 | 3 | 1.00 |  |
| csharp-generics-03 | generics | 2 | 2 | 2 | 1.00 | "only from the method's arguments", CS0411 example: baseline miss fixed |
| csharp-generics-04 | generics | 1 | 2 | 2 | 1.00 | `EqualityComparer<T>.Default` now given; muddled `==`-on-struct aside retracts itself (noted only) |
| csharp-delegate-01 | delegates-events, linq | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-02 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-03 | delegates-events | 3 | 3 | 3 | 1.00 |  |
| csharp-delegate-04 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-01 | disposal | 3 | 2 | 2 | 1.00 | side claim `using (var a = ...; var b = ...)` does not compile (verified); not a rubric concept |
| csharp-dispose-02 | disposal, async | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-03 | disposal | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-04 | disposal | 2 | 2 | 2 | 1.00 |  |
| csharp-span-01 | collections-spans | 2 | 2 | 2 | 1.00 | `var x = [1, 2]` claim gone |
| csharp-span-02 | collections-spans | 3 | 3 | 3 | 1.00 |  |
| csharp-span-03 | collections-spans | 2 | 2 | 2 | 1.00 |  |
| csharp-span-04 | collections-spans | 2 | 2 | 2 | 1.00 | side claim `List<T>.AsSpan()` does not exist (`CollectionsMarshal.AsSpan` is right); not a rubric concept |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types-nullability | 0.909 | 4 | ok | target: PASS |
| pattern-matching | 0.875 | 4 | ok | non-target |
| linq | 1.000 | 5 | ok | non-target |
| async | 0.917 | 5 | ok | non-target |
| generics | 1.000 | 4 | ok | target: PASS |
| delegates-events | 1.000 | 4 | ok | non-target |
| disposal | 1.000 | 4 | ok | non-target |
| collections-spans | 1.000 | 4 | ok | non-target |

## Stack score

```
stack_score = 70.00 / 73 = 95.9%
```

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | result |
|-----|---------:|-----------:|--------|
| types-nullability (target) | 0.818 | 0.909 | PASS (>= 0.85) |
| generics (target) | 0.786 | 1.000 | PASS (>= 0.85) |
| stack score | 92.5% | 95.9% | n/a |

**Verdict: PASS.**

Non-target drift: pattern-matching 1.00 -> 0.875 (CS8509 called a compile error). async stays 0.917; collections-spans 0.89 -> 1.00.

## Judgment calls

`csharp-null-03`: awarding the third point would give types-nullability 1.000 instead of 0.909. Either way the tag passes.
