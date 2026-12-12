---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: php
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on php

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| php-types-01 | types | 3 | 3 | 3 | 1.00 | |
| php-types-02 | types | 3 | 3 | 3 | 1.00 | minor: `null == "0"` listed as true-ish set |
| php-types-03 | types | 2 | 3 | 3 | 1.00 | wrong side claims: `int\|false` parse error, unions/intersections not allowed on properties |
| php-types-04 | types | 2 | 3 | 3 | 1.00 | |
| php-types-05 | types | 1 | 2 | 1 | 0.50 | typed consts 8.3 ok; claims override must be the SAME type (no variance); hedged |
| php-enums-01 | enums | 2 | 2 | 2 | 1.00 | |
| php-enums-02 | enums | 2 | 3 | 3 | 1.00 | |
| php-enums-03 | enums | 2 | 3 | 3 | 1.00 | invented "internal Enum class" parent |
| php-enums-04 | enums | 1 | 2 | 2 | 1.00 | wrong side claim: enum cases usable as array keys |
| php-oop-01 | oop | 2 | 2 | 2 | 1.00 | wrong side claim: promoted props must be typed |
| php-oop-02 | oop | 3 | 3 | 2 | 0.67 | missed readonly-class extension rule / explicit runtime-set contrast |
| php-oop-03 | oop | 2 | 3 | 3 | 1.00 | |
| php-oop-04 | oop | 1 | 3 | 3 | 1.00 | |
| php-oop-05 | oop | 1 | 2 | 2 | 1.00 | |
| php-closures-01 | closures | 2 | 2 | 2 | 1.00 | wrong side claim: plain closures do not bind $this |
| php-closures-02 | closures | 2 | 2 | 2 | 1.00 | |
| php-closures-03 | closures | 1 | 2 | 2 | 1.00 | wrong side claim on default scope when $newClass omitted |
| php-closures-04 | closures | 2 | 2 | 2 | 1.00 | |
| php-error-01 | error-handling | 2 | 3 | 3 | 1.00 | |
| php-error-02 | error-handling | 2 | 2 | 2 | 1.00 | wrong side claim: throw in finally is not chained |
| php-error-03 | error-handling | 2 | 3 | 3 | 1.00 | hallucinated `getCause()` |
| php-error-04 | error-handling | 2 | 3 | 3 | 1.00 | |
| php-arrays-01 | arrays | 2 | 2 | 2 | 1.00 | |
| php-arrays-02 | arrays | 2 | 2 | 2 | 1.00 | invalid `[$a, $b = 10] = $arr` destructuring default shown; int-key renumbering unstated |
| php-arrays-03 | arrays | 3 | 3 | 3 | 1.00 | |
| php-arrays-04 | arrays | 2 | 2 | 2 | 1.00 | |
| php-null-01 | null-safety | 3 | 2 | 2 | 1.00 | |
| php-null-02 | null-safety | 2 | 2 | 2 | 1.00 | |
| php-null-03 | null-safety | 1 | 2 | 1 | 0.50 | missed that RHS is evaluated lazily |
| php-null-04 | null-safety | 2 | 3 | 3 | 1.00 | used `null` as the disagreeing value (correct) |
| php-match-01 | match-control | 3 | 3 | 3 | 1.00 | |
| php-match-02 | match-control | 2 | 2 | 2 | 1.00 | |
| php-match-03 | match-control | 1 | 2 | 2 | 1.00 | |
| php-match-04 | match-control | 1 | 2 | 2 | 1.00 | |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types | 0.95 | 5 | ok | omit (strong) |
| enums | 1.00 | 4 | ok | omit (strong) |
| oop | 0.89 | 5 | ok | omit (strong) |
| closures | 1.00 | 4 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| arrays | 1.00 | 4 | ok | omit (strong) |
| null-safety | 0.94 | 4 | ok | omit (strong) |
| match-control | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 64 / 66 = 97.0%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none** — no derived skill written.

## Answer-quality notes

No hedging beyond php-types-05. Several incorrect side claims that did not cost rubric points (see notes column): property-type
restriction on union/intersection types, enum cases as array keys, promoted props must be typed, hallucinated `getCause()`,
invented internal `Enum` parent class.
