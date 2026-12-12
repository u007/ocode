---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: csharp
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on csharp

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| csharp-null-01 | types-nullability | 3 | 3 | 2 | 0.67 | NRT/`?`/`!`/`#nullable` all correct; never mentions `!!` never shipped |
| csharp-null-02 | types-nullability | 3 | 3 | 2 | 0.67 | copy semantics + collection/foreach copy ok; never states defaults (zeroed value type vs null reference); says readonly-field member assignment is a compile error, no defensive-copy |
| csharp-null-03 | types-nullability | 3 | 3 | 2 | 0.67 | equality/with/class contrast ok; does not say record struct positional members are mutable unless `readonly record struct` |
| csharp-null-04 | types-nullability | 2 | 2 | 2 | 1.00 | stray "C# 5-era..." self-correction; later bogus `obj is not null c` elsewhere |
| csharp-pattern-01 | pattern-matching | 2 | 2 | 1 | 0.50 | says non-exhaustive is error CS8509 (wrong: warning + runtime SwitchExpressionException); arm syntax written as `case ... =>` |
| csharp-pattern-02 | pattern-matching | 2 | 2 | 2 | 1.00 | positional patterns dated C# 9 (really 8), minor |
| csharp-pattern-03 | pattern-matching | 2 | 2 | 2 | 1.00 | |
| csharp-pattern-04 | pattern-matching | 2 | 2 | 2 | 1.00 | invented `obj is not null c` |
| csharp-linq-01 | linq | 3 | 3 | 2 | 0.67 | deferred/immediate lists good; never says a deferred query re-runs per enumeration (only in linq-03) |
| csharp-linq-02 | linq | 3 | 3 | 3 | 1.00 | |
| csharp-linq-03 | linq | 2 | 2 | 2 | 1.00 | |
| csharp-linq-04 | linq | 2 | 2 | 2 | 1.00 | |
| csharp-async-01 | async | 3 | 3 | 3 | 1.00 | false aside: ValueTask "cannot be a field of a class" |
| csharp-async-02 | async | 3 | 3 | 3 | 1.00 | |
| csharp-async-03 | async | 2 | 2 | 2 | 1.00 | |
| csharp-async-04 | async | 2 | 2 | 2 | 1.00 | |
| csharp-generics-01 | generics | 2 | 2 | 2 | 1.00 | |
| csharp-generics-02 | generics | 2 | 2 | 2 | 1.00 | mid-answer false start on IComparer, self-corrected |
| csharp-generics-03 | generics | 2 | 2 | 2 | 1.00 | claims return-type target-typed inference (`List<int> x = Method();`) works, which is wrong |
| csharp-generics-04 | generics | 1 | 2 | 2 | 1.00 | no EqualityComparer<T>.Default, main concept present |
| csharp-delegate-01 | delegates-events, linq | 2 | 2 | 2 | 1.00 | |
| csharp-delegate-02 | delegates-events | 2 | 2 | 2 | 1.00 | |
| csharp-delegate-03 | delegates-events | 3 | 3 | 3 | 1.00 | |
| csharp-delegate-04 | delegates-events | 2 | 2 | 2 | 1.00 | |
| csharp-dispose-01 | disposal | 3 | 3 | 3 | 1.00 | |
| csharp-dispose-02 | disposal, async | 2 | 2 | 2 | 1.00 | |
| csharp-dispose-03 | disposal | 2 | 2 | 2 | 1.00 | |
| csharp-dispose-04 | disposal | 2 | 2 | 2 | 1.00 | |
| csharp-span-01 | collections-spans | 2 | 2 | 2 | 1.00 | false claim: only one spread allowed per collection expression |
| csharp-span-02 | collections-spans | 3 | 3 | 3 | 1.00 | |
| csharp-span-03 | collections-spans | 2 | 2 | 2 | 1.00 | |
| csharp-span-04 | collections-spans | 2 | 2 | 2 | 1.00 | |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types-nullability | 0.727 | 4 | ok | **derive** |
| pattern-matching | 0.875 | 4 | ok | omit |
| linq | 0.917 | 5 | ok | omit |
| async | 1.000 | 5 | ok | omit |
| generics | 1.000 | 4 | ok | omit |
| delegates-events | 1.000 | 4 | ok | omit |
| disposal | 1.000 | 4 | ok | omit |
| collections-spans | 1.000 | 4 | ok | omit |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 68 / 73 = 93.2%
```

## Derivation targets

Tags below threshold (`< 0.85`): **types-nullability** → feed into
`derived/csharp.qwen__qwen4-35b-a3b.SKILL.md`.
