---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: csharp
stack_corpus_rev: 1
threshold: 0.85
variant: with-skill
---

# Scorecard (with-skill) — qwen/qwen4-35b-a3b on csharp

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`, with `derived/csharp.qwen__qwen4-35b-a3b.SKILL.md` prepended. Validation run, no new skill derived.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| csharp-null-01 | types-nullability | 3 | 3 | 3 | 1.00 | compile-time/erased, ?/!, #nullable, `!!` never shipped: all present |
| csharp-null-02 | types-nullability | 3 | 3 | 3 | 1.00 | copy vs share, defensive copy/foreach copy, defaults all stated |
| csharp-null-03 | types-nullability | 3 | 3 | 3 | 1.00 | record class init-only vs record struct mutable unless readonly: stated |
| csharp-null-04 | types-nullability | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-01 | pattern-matching | 2 | 2 | 1 | 0.50 | still says non-exhaustive is compile error CS8509 (wrong; warning + runtime SwitchExpressionException); non-target |
| csharp-pattern-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-04 | pattern-matching | 2 | 2 | 2 | 1.00 | no explicit `is not` inversion, flow-scope concept present |
| csharp-linq-01 | linq | 3 | 3 | 2 | 0.67 | deferred/immediate good; no re-runs-per-enumeration statement |
| csharp-linq-02 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-03 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-linq-04 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-async-01 | async | 3 | 3 | 2 | 0.67 | once-only rule ok; never mentions `.AsTask()` |
| csharp-async-02 | async | 3 | 3 | 2 | 0.67 | state machine + deadlock ok; fix (async all the way) not stated |
| csharp-async-03 | async | 2 | 2 | 2 | 1.00 |  |
| csharp-async-04 | async | 2 | 2 | 2 | 1.00 | no WithCancellation/[EnumeratorCancellation], concept ok |
| csharp-generics-01 | generics | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-02 | generics | 2 | 3 | 3 | 1.00 |  |
| csharp-generics-03 | generics | 2 | 2 | 2 | 1.00 | no false return-type inference claim this time |
| csharp-generics-04 | generics | 1 | 2 | 2 | 1.00 |  |
| csharp-delegate-01 | delegates-events, linq | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-02 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-03 | delegates-events | 3 | 3 | 3 | 1.00 |  |
| csharp-delegate-04 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-01 | disposal | 3 | 3 | 3 | 1.00 |  |
| csharp-dispose-02 | disposal, async | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-03 | disposal | 2 | 2 | 2 | 1.00 | no SafeHandle mention |
| csharp-dispose-04 | disposal | 2 | 2 | 2 | 1.00 | id appears twice; first occurrence graded (second is an array/List/params answer, ignored) |
| csharp-span-01 | collections-spans | 2 | 2 | 2 | 1.00 | spread ok |
| csharp-span-02 | collections-spans | 3 | 3 | 3 | 1.00 |  |
| csharp-span-03 | collections-spans | 2 | 2 | 2 | 1.00 |  |
| csharp-span-04 | collections-spans | 2 | 2 | 2 | 1.00 | params collections hedged ('not fully certain') but concept present |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types-nullability | 1.000 | 4 | ok | target |
| pattern-matching | 0.875 | 4 | ok | omit |
| linq | 0.917 | 5 | ok | omit |
| async | 0.833 | 5 | ok | non-target wobble |
| generics | 1.000 | 4 | ok | omit |
| delegates-events | 1.000 | 4 | ok | omit |
| disposal | 1.000 | 4 | ok | omit |
| collections-spans | 1.000 | 4 | ok | omit |

## Stack score

```
stack_score = 69.00 / 73 = 94.5%
```

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | result |
|-----|---------:|-----------:|--------|
| types-nullability (target) | 0.727 | 1.000 | PASS (>= 0.85) |
| stack score | 93.2% | 94.5% | n/a |

Non-target drift (sampling wobble, not acted on): async 1.000 -> 0.833 (ValueTask `.AsTask()` and "async all the way" fix omitted); linq 0.917 -> 0.917; pattern-matching 0.875 -> 0.875.
