---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: php
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on php

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Answers: `php/answers/hy4-flash.md`, closed-book. As reported by the run's
orchestrator: `ocode run -effort med`, isolated `HOME`, every tool denied, one
session per sheet, audited with no tool calls. The system prompt still held
ocode's communication style, the bundled skill catalogue (which includes an
`htrcli` skill line) and the ocode-memory reference. The grader did not run
the answerer or inspect its session. Graded against `php/questions.yaml`
corpus_rev 1.

A `point` whose core concept is present earns full credit (minor missing
sub-items are noted). A materially wrong claim that a point rests on withholds
it; a wrong aside next to a correct, sufficient answer is noted. Judgment calls
are marked "(judgment)".

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| php-types-01 | types | 3 | 3 | 3 | 1.00 |  |
| php-types-02 | types | 3 | 3 | 3 | 1.00 | correct 8.0 `0 == "foo"` change and `"0e..."` example carry point 3; also lists `0 == ""` as true, false since PHP 8.0 (judgment) |
| php-types-03 | types | 2 | 3 | 3 | 1.00 |  |
| php-types-04 | types | 2 | 3 | 3 | 1.00 |  |
| php-types-05 | types | 1 | 2 | 1 | 0.50 | 8.3 correct; states overrides are invariant ("must declare the exact same type"). Narrowing is allowed (verified on php 8.5) - override point withheld |
| php-enums-01 | enums | 2 | 2 | 2 | 1.00 |  |
| php-enums-02 | enums | 2 | 3 | 3 | 1.00 |  |
| php-enums-03 | enums | 2 | 3 | 3 | 1.00 |  |
| php-enums-04 | enums | 1 | 2 | 2 | 1.00 |  |
| php-oop-01 | oop | 2 | 2 | 2 | 1.00 |  |
| php-oop-02 | oop | 3 | 3 | 3 | 1.00 |  |
| php-oop-03 | oop | 2 | 3 | 3 | 1.00 |  |
| php-oop-04 | oop | 1 | 3 | 3 | 1.00 | says set visibility must be narrower than read; equal is also allowed (minor) |
| php-oop-05 | oop | 1 | 2 | 2 | 1.00 |  |
| php-closures-01 | closures | 2 | 2 | 2 | 1.00 |  |
| php-closures-02 | closures | 2 | 2 | 2 | 1.00 |  |
| php-closures-03 | closures | 1 | 2 | 2 | 1.00 |  |
| php-closures-04 | closures | 2 | 2 | 2 | 1.00 |  |
| php-error-01 | error-handling | 2 | 3 | 3 | 1.00 |  |
| php-error-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| php-error-03 | error-handling | 2 | 3 | 3 | 1.00 |  |
| php-error-04 | error-handling | 2 | 3 | 3 | 1.00 |  |
| php-arrays-01 | arrays | 2 | 2 | 2 | 1.00 | describes a PHP 5 doubly-linked-list layout; PHP 7+ uses an ordered bucket array (side claim, not docked) |
| php-arrays-02 | arrays | 2 | 2 | 1 | 0.50 | 8.1 string-key unpacking correct; claims keyed and positional destructuring entries can be mixed, which is a fatal error (verified on php 8.5) - destructuring point withheld |
| php-arrays-03 | arrays | 3 | 3 | 3 | 1.00 |  |
| php-arrays-04 | arrays | 2 | 2 | 2 | 1.00 | four asked coercions correct; wrongly says resource keys throw `TypeError` (cast to int with a warning; side claim) |
| php-null-01 | null-safety | 3 | 2 | 2 | 1.00 |  |
| php-null-02 | null-safety | 2 | 2 | 2 | 1.00 |  |
| php-null-03 | null-safety | 1 | 2 | 2 | 1.00 |  |
| php-null-04 | null-safety | 2 | 3 | 3 | 1.00 | the `0` case carries point 3; also calls `$x = 1` a disagreement (confused framing) |
| php-match-01 | match-control | 3 | 3 | 3 | 1.00 |  |
| php-match-02 | match-control | 2 | 2 | 2 | 1.00 | cast requirement and loose-vs-strict cases right; also lists `''` as something `switch(0)` would match, false since PHP 8.0 (side item, not docked, judgment) |
| php-match-03 | match-control | 1 | 2 | 2 | 1.00 |  |
| php-match-04 | match-control | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types | 0.955 | 5 | ok | omit (strong) |
| enums | 1.000 | 4 | ok | omit (strong) |
| oop | 1.000 | 5 | ok | omit (strong) |
| closures | 1.000 | 4 | ok | omit (strong) |
| error-handling | 1.000 | 4 | ok | omit (strong) |
| arrays | 0.889 | 4 | ok | omit |
| null-safety | 1.000 | 4 | ok | omit (strong) |
| match-control | 1.000 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

- types: 10.5 / 11 = 0.955
- enums: 7 / 7 = 1.000
- oop: 9 / 9 = 1.000
- closures: 7 / 7 = 1.000
- error-handling: 8 / 8 = 1.000
- arrays: 8 / 9 = 0.889
- null-safety: 8 / 8 = 1.000
- match-control: 7 / 7 = 1.000

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 64.5 / 66 = 97.7%
```

Lost weight: types-05 0.5, arrays-02 1.

## Derivation targets

No tag is below threshold (`< 0.85`). No derived skill.

- Docking the two wrong asides on types-02 and match-02 as well would leave types at 0.864 and match-control at 0.857; no derivation changes.

## Anomalies

- All 34 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 12 words (`php-error-02`, "try catch and finally contain a return the finally return wins and").
  It restates the question and the rule; no contamination signal.
