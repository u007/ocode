---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: csharp
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on csharp

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| csharp-null-01 | types-nullability | 3 | 3 | 2 | 0.67 | compile-time/erased, `?`/`!` and `#nullable` correct; never says the `!!` param-null-check did not ship, so the third point is withheld (strict reading; earlier scorecards are split) |
| csharp-null-02 | types-nullability | 3 | 3 | 3 | 1.00 |  |
| csharp-null-03 | types-nullability | 3 | 3 | 2 | 0.67 | record class positional properties are init-only; answer says they are "typically mutable { get; set; }" unless `init` is written (false) - mutability point withheld |
| csharp-null-04 | types-nullability | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-01 | pattern-matching | 2 | 2 | 2 | 1.00 | calls CS8509 a "warning/error"; it is a warning; runtime SwitchExpressionException correct |
| csharp-pattern-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-04 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-linq-01 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-02 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-03 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-linq-04 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-async-01 | async | 3 | 3 | 3 | 1.00 |  |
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

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types-nullability | 0.82 | 4 | ok | **derive** |
| pattern-matching | 1.00 | 4 | ok | omit (strong) |
| linq | 1.00 | 5 | ok | omit (strong) |
| async | 1.00 | 5 | ok | omit (strong) |
| generics | 1.00 | 4 | ok | omit (strong) |
| delegates-events | 1.00 | 4 | ok | omit (strong) |
| disposal | 1.00 | 4 | ok | omit (strong) |
| collections-spans | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 97.3%
```

## Derivation targets

Tags below threshold (`< 0.85`): **types-nullability** -> `derived/csharp.muse-ember-1.1.SKILL.md`.

## Grader notes

One substantive factual error: positional record-class properties described as mutable by default. It costs one point on csharp-null-03; with the omitted `!!` status on csharp-null-01 it puts `types-nullability` below threshold. The `!!` call is the marginal one: crediting it would give 0.91 and no derived skill.
