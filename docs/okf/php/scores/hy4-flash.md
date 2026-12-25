---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: php
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on php

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some lost points may be brevity rather than missing knowledge. Compare only with scorecards that used the same setting.

> **Provenance: rereview.** Closed-book answers; isolated HOME, tools denied, hy4-flash tuning skills disabled; no tool executed. Graded without reading the earlier scorecard or derived skill.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| php-types-01 | types | 3 | 3 | 3 | 1.00 | rubric met; wrong side claim: return-type strictness follows the defining file, not the caller |
| php-types-02 | types | 3 | 3 | 3 | 1.00 |  |
| php-types-03 | types | 2 | 3 | 3 | 1.00 | rubric met; wrong side claim: never cannot be part of a union |
| php-types-04 | types | 2 | 3 | 3 | 1.00 |  |
| php-types-05 | types | 1 | 2 | 1 | 0.50 | version point only; says constant types are invariant, but 8.3 allows covariant narrowing |
| php-enums-01 | enums | 2 | 2 | 2 | 1.00 |  |
| php-enums-02 | enums | 2 | 3 | 3 | 1.00 | rubric met; wrong side claim: from('1') on an int-backed enum does work in coercive mode |
| php-enums-03 | enums | 2 | 3 | 3 | 1.00 |  |
| php-enums-04 | enums | 1 | 2 | 2 | 1.00 |  |
| php-oop-01 | oop | 2 | 2 | 2 | 1.00 | rubric met; wrong side claim: by-reference parameters can be promoted |
| php-oop-02 | oop | 3 | 3 | 3 | 1.00 |  |
| php-oop-03 | oop | 2 | 3 | 3 | 1.00 |  |
| php-oop-04 | oop | 1 | 3 | 3 | 1.00 |  |
| php-oop-05 | oop | 1 | 2 | 2 | 1.00 |  |
| php-closures-01 | closures | 2 | 2 | 2 | 1.00 |  |
| php-closures-02 | closures | 2 | 2 | 2 | 1.00 | rubric met; wrong side claim: new Foo(...) is not allowed |
| php-closures-03 | closures | 1 | 2 | 2 | 1.00 | rubric met; side claim on null scope is wrong (null removes scope) |
| php-closures-04 | closures | 2 | 2 | 2 | 1.00 |  |
| php-error-01 | error-handling | 2 | 3 | 3 | 1.00 |  |
| php-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| php-error-03 | error-handling | 2 | 3 | 3 | 1.00 | rubric met; wrong side claim: userland throw inside catch does not set $previous |
| php-error-04 | error-handling | 2 | 3 | 3 | 1.00 |  |
| php-arrays-01 | arrays | 2 | 2 | 2 | 1.00 |  |
| php-arrays-02 | arrays | 2 | 2 | 2 | 1.00 |  |
| php-arrays-03 | arrays | 3 | 3 | 3 | 1.00 |  |
| php-arrays-04 | arrays | 2 | 2 | 2 | 1.00 |  |
| php-null-01 | null-safety | 3 | 2 | 2 | 1.00 |  |
| php-null-02 | null-safety | 2 | 2 | 2 | 1.00 |  |
| php-null-03 | null-safety | 1 | 2 | 2 | 1.00 |  |
| php-null-04 | null-safety | 2 | 3 | 3 | 1.00 |  |
| php-match-01 | match-control | 3 | 3 | 3 | 1.00 |  |
| php-match-02 | match-control | 2 | 2 | 2 | 1.00 |  |
| php-match-03 | match-control | 1 | 2 | 2 | 1.00 |  |
| php-match-04 | match-control | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types | 0.95 | 5 | ok | omit (strong) |
| enums | 1.00 | 4 | ok | omit (strong) |
| oop | 1.00 | 5 | ok | omit (strong) |
| closures | 1.00 | 4 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| arrays | 1.00 | 4 | ok | omit (strong) |
| null-safety | 1.00 | 4 | ok | omit (strong) |
| match-control | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 65.5 / 66 = 99.2%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No derived skill.
