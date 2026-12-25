---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: vbnet
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on vbnet

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

Provenance: rereview; closed-book; isolated HOME, tools denied, hy4-flash tuning skills disabled; no tool executed. The grader saw the existing derived VB.NET skill while looking up the skill format, before grading; points were decided from the answer text and rubric.

Grading rule: a compound rubric point is awarded when its core concept is stated; withheld when the core is absent or only implied, or the answer states something false that contradicts it.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| vbnet-syntax-01 | syntax-basics | 2 | 3 | 3 | 1.00 |  |
| vbnet-syntax-02 | syntax-basics, conversions-arrays | 3 | 3 | 3 | 1.00 |  |
| vbnet-syntax-03 | syntax-basics, oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-syntax-04 | syntax-basics | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-01 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-02 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-03 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-04 | properties | 1 | 2 | 2 | 1.00 |  |
| vbnet-null-01 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-02 | nullability | 2 | 2 | 1 | 0.50 | states VB has no `?` shorthand (false: `Integer?` is valid) |
| vbnet-null-03 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-04 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-01 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-03 | error-handling | 3 | 2 | 2 | 1.00 |  |
| vbnet-errors-04 | error-handling | 2 | 2 | 2 | 1.00 | full; does not say `On Error` and `Try` cannot mix in one method |
| vbnet-linq-01 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-02 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-03 | linq-query | 1 | 2 | 2 | 1.00 |  |
| vbnet-linq-04 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-01 | events | 3 | 2 | 2 | 1.00 |  |
| vbnet-events-02 | events | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-03 | events | 2 | 2 | 2 | 1.00 | full; declares a `Private` field inside the `Custom Event` block, which is not valid there |
| vbnet-events-04 | events | 1 | 2 | 2 | 1.00 |  |
| vbnet-oop-01 | oop | 3 | 2 | 1 | 0.50 | presents class-level `Implements` and per-member `Implements` as alternatives; VB requires both |
| vbnet-oop-02 | oop | 3 | 3 | 3 | 1.00 |  |
| vbnet-oop-03 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-oop-04 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-01 | conversions-arrays | 3 | 3 | 2 | 0.67 | says TryCast accepts reference/nullable types (nullable targets do not compile) |
| vbnet-convarr-02 | conversions-arrays | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-03 | conversions-arrays | 2 | 2 | 1 | 0.50 | claims `Dim a(1 To 10)` is valid (it does not compile) |
| vbnet-convarr-04 | conversions-arrays, syntax-basics | 2 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| syntax-basics | 1.00 | 5 | ok | omit (strong) |
| conversions-arrays | 0.83 | 5 | ok | **derive** |
| oop | 0.88 | 5 | ok | omit (strong) |
| properties | 1.00 | 4 | ok | omit (strong) |
| nullability | 0.90 | 4 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| linq-query | 1.00 | 4 | ok | omit (strong) |
| events | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 93.5%
```

## Derivation targets

Tags below threshold (`< 0.85`): **conversions-arrays** → `derived/vbnet.hy4-flash.SKILL.md`, which already covers both failures (TryCast on value types, array lower bounds); left unchanged.
