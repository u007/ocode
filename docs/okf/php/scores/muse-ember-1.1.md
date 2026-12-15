---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: php
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on php

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| php-types-01 | types | 3 | 3 | 3 | 1.00 |  |
| php-types-02 | types | 3 | 3 | 3 | 1.00 |  |
| php-types-03 | types | 2 | 3 | 3 | 1.00 |  |
| php-types-04 | types | 2 | 3 | 3 | 1.00 |  |
| php-types-05 | types | 1 | 2 | 1 | 0.50 | 8.3 correct; states overrides must keep exactly the same type (invariant). Typed class constants are covariant: narrowing is allowed - override point withheld |
| php-enums-01 | enums | 2 | 2 | 2 | 1.00 |  |
| php-enums-02 | enums | 2 | 3 | 3 | 1.00 |  |
| php-enums-03 | enums | 2 | 3 | 3 | 1.00 | claims enum methods may be `abstract` (false); rubric points present |
| php-enums-04 | enums | 1 | 2 | 2 | 1.00 |  |
| php-oop-01 | oop | 2 | 2 | 2 | 1.00 |  |
| php-oop-02 | oop | 3 | 3 | 3 | 1.00 |  |
| php-oop-03 | oop | 2 | 3 | 3 | 1.00 |  |
| php-oop-04 | oop | 1 | 3 | 3 | 1.00 |  |
| php-oop-05 | oop | 1 | 2 | 2 | 1.00 |  |
| php-closures-01 | closures | 2 | 2 | 2 | 1.00 |  |
| php-closures-02 | closures | 2 | 2 | 1 | 0.50 | produces a Closure without calling; does not say it replaces string/array callables with a type-safe reference |
| php-closures-03 | closures | 1 | 2 | 2 | 1.00 |  |
| php-closures-04 | closures | 2 | 2 | 2 | 1.00 |  |
| php-error-01 | error-handling | 2 | 3 | 3 | 1.00 |  |
| php-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| php-error-03 | error-handling | 2 | 3 | 3 | 1.00 |  |
| php-error-04 | error-handling | 2 | 3 | 3 | 1.00 | says the handler respects `@` suppression (handlers are still called); not scored |
| php-arrays-01 | arrays | 2 | 2 | 2 | 1.00 |  |
| php-arrays-02 | arrays | 2 | 2 | 2 | 1.00 |  |
| php-arrays-03 | arrays | 3 | 3 | 3 | 1.00 |  |
| php-arrays-04 | arrays | 2 | 2 | 2 | 1.00 |  |
| php-null-01 | null-safety | 3 | 2 | 2 | 1.00 |  |
| php-null-02 | null-safety | 2 | 2 | 2 | 1.00 |  |
| php-null-03 | null-safety | 1 | 2 | 2 | 1.00 | dates `??=` to 8.0 (it is 7.4); not scored |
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
| closures | 0.86 | 4 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| arrays | 1.00 | 4 | ok | omit (strong) |
| null-safety | 1.00 | 4 | ok | omit (strong) |
| match-control | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 97.7%
```

## Derivation targets

No tag is below threshold (`< 0.85`). No derived skill.

## Grader notes

Very strong. A few factual slips outside the scored points (abstract enum methods, `??=` version, `@` handling).
