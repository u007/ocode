---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: vbnet
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard (WITH SKILL) — qwen/qwen4-35b-a3b on vbnet

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| vbnet-syntax-01 | syntax-basics | 2 | 3 | 3 | 1.00 |  |
| vbnet-syntax-02 | syntax-basics, conversions-arrays | 3 | 3 | 3 | 1.00 |  |
| vbnet-syntax-03 | syntax-basics, oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-syntax-04 | syntax-basics | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-01 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-02 | properties | 2 | 2 | 2 | 1.00 | backing field _Name stated, reachable; default via = value |
| vbnet-props-03 | properties | 2 | 2 | 2 | 1.00 | ok; wrongly said get-only auto-prop needs initializer (ctor assignment also allowed) |
| vbnet-props-04 | properties | 1 | 2 | 2 | 1.00 | must take a parameter stated; one default per type |
| vbnet-null-01 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-02 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-null-03 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-04 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-01 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-03 | error-handling | 3 | 2 | 2 | 1.00 |  |
| vbnet-errors-04 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-01 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-02 | linq-query | 2 | 2 | 2 | 1.00 | aggregates now in Into clause (Into g = Group, count = Count()) |
| vbnet-linq-03 | linq-query | 1 | 2 | 2 | 1.00 | concept ok but syntax fabricated (Aggregate n Into result / product accumulator), self-hedged |
| vbnet-linq-04 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-01 | events | 3 | 2 | 2 | 1.00 | auto-wiring, multi-event Handles named; WithEvents class-level only |
| vbnet-events-02 | events | 2 | 2 | 2 | 1.00 | ok; dynamic wiring named, Shared/Structure cases not named |
| vbnet-events-03 | events | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-04 | events | 1 | 2 | 2 | 1.00 |  |
| vbnet-oop-01 | oop | 3 | 2 | 1 | 0.50 | still missed per-member Implements IFoo.Member clause (not a skill target) |
| vbnet-oop-02 | oop | 3 | 3 | 3 | 1.00 |  |
| vbnet-oop-03 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-oop-04 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-01 | conversions-arrays | 3 | 3 | 3 | 1.00 |  |
| vbnet-convarr-02 | conversions-arrays | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-03 | conversions-arrays | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-04 | conversions-arrays, syntax-basics | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| syntax-basics | 1.00 | 5 | ok | omit (strong) |
| conversions-arrays | 1.00 | 5 | ok | omit (strong) |
| oop | 0.88 | 5 | ok | omit (strong) |
| properties | 1.00 | 4 | ok | omit (strong) |
| nullability | 1.00 | 4 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| linq-query | 1.00 | 4 | ok | omit (strong) |
| events | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 67.5/69 = 97.8%
```

## Baseline vs with-skill (skill targets: properties, events)

| tag | baseline | with-skill | threshold | result |
|-----|---------:|-----------:|----------:|--------|
| properties | 0.79 | 1.00 | 0.85 | PASS |
| events | 0.81 | 1.00 | 0.85 | PASS |
| stack score | 92.0% | 97.8% | - | - |

Non-target wobble: linq-query 0.86 -> 1.00 (linq-02 aggregates now in Into); oop 0.88 -> 0.88 (oop-01 per-member Implements still missed). No duplicate ids in the answers.

**Verdict: PASS** (all target tags >= 0.85).
