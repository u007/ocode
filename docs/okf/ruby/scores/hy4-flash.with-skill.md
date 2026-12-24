---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: ruby
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
validation: with-skill
---

# Scorecard — hy4-flash on ruby (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard —
> re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

> **WITH-SKILL VALIDATION RUN.** Answers: `../answers/hy4-flash.with-skill.md`, produced
> with the body of `../derived/ruby.hy4-flash.SKILL.md` prepended.
> Baseline: `hy4-flash.md`. No new derived skill comes from this run.

> Target tag for this skill (baseline < 0.85): **collections-idioms**.

Graded against `../questions.yaml` question by question with the baseline's
strictness. Calls marked "(judgment)" could reasonably go the other way.

## Provenance

- Run through `opencode-go` with the skill body prepended to the answer prompt.
- No record is marked `delivery: no-tools-line` (0 of 32).
- Ruby claims checked here were run on Ruby 4.0.5, which is newer than the corpus
  scope (< 3.5); the baseline used 3.3/3.4.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| ruby-blocks-procvslambda-01 | blocks-procs | 3 | 2 | 2 | 1.00 |  |
| ruby-blocks-yield-02 | blocks-procs | 2 | 2 | 2 | 1.00 |  |
| ruby-blocks-ampblock-03 | blocks-procs | 2 | 2 | 2 | 1.00 |  |
| ruby-blocks-create-04 | blocks-procs | 1 | 2 | 2 | 1.00 | recovered (baseline 1): `.call`, `[]`, `.()` all given, no `.args` |
| ruby-modules-includeextendprepend-01 | modules-mixins | 3 | 3 | 3 | 1.00 |  |
| ruby-modules-ancestors-super-02 | modules-mixins | 2 | 2 | 2 | 1.00 | prepended modules now included |
| ruby-modules-namespace-03 | modules-mixins | 1 | 2 | 2 | 1.00 |  |
| ruby-modules-refinements-04 | modules-mixins | 1 | 2 | 2 | 1.00 |  |
| ruby-objects-methodmissing-01 | objects-methods | 3 | 2 | 2 | 1.00 |  |
| ruby-objects-send-02 | objects-methods | 2 | 2 | 2 | 1.00 |  |
| ruby-objects-attr-03 | objects-methods | 2 | 2 | 2 | 1.00 |  |
| ruby-objects-visibility-04 | objects-methods | 1 | 2 | 2 | 1.00 | side error: calls `self.setter =` the only explicit-receiver exception; since 2.7 any private method accepts a literal `self.`. Scored concept correct, kept |
| ruby-enumerable-include-01 | enumerable | 3 | 2 | 2 | 1.00 |  |
| ruby-enumerable-reduce-02 | enumerable | 2 | 2 | 2 | 1.00 | side error: says `each_with_object` helps with immutable accumulators such as integers; it returns the initial value there. Scored concept correct, kept |
| ruby-enumerable-lazy-03 | enumerable | 2 | 2 | 2 | 1.00 | side error: lists `take` among the consuming methods, but `Enumerator::Lazy#take` returns another lazy enumerator. Scored concept correct, kept |
| ruby-enumerable-comparable-04 | enumerable | 2 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-singleton-01 | metaprogramming | 2 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-ivar-02 | metaprogramming | 1 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-definemethod-vs-mm-03 | metaprogramming | 2 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-classnew-04 | metaprogramming | 1 | 2 | 2 | 1.00 |  |
| ruby-error-standarderror-01 | error-handling | 3 | 3 | 2 | 0.67 | (judgment) same as baseline: the prescription (rescue `StandardError`, subclass it for custom errors) is not stated |
| ruby-error-ensure-retry-02 | error-handling | 2 | 2 | 2 | 1.00 | (judgment) the bound is only "often with a bounded retry count", weaker than the baseline's wording; credit kept. The baseline's re-evaluated-arguments error is gone |
| ruby-error-custom-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| ruby-error-elserescue-04 | error-handling | 1 | 2 | 2 | 1.00 |  |
| ruby-strings-symbols-01 | strings-symbols | 3 | 2 | 2 | 1.00 |  |
| ruby-strings-frozen-02 | strings-symbols | 2 | 2 | 2 | 1.00 |  |
| ruby-strings-quotes-03 | strings-symbols | 1 | 2 | 2 | 1.00 |  |
| ruby-strings-percent-04 | strings-symbols | 1 | 2 | 2 | 1.00 |  |
| ruby-collections-hashdefault-01 | collections-idioms | 2 | 2 | 2 | 1.00 |  |
| ruby-collections-kwargs-02 | collections-idioms | 3 | 2 | 2 | 1.00 | recovered (baseline 1): one-directional conversion stated correctly (examples run on Ruby 4.0.5) |
| ruby-collections-splat-03 | collections-idioms | 2 | 2 | 2 | 1.00 |  |
| ruby-collections-safenav-data-04 | collections-idioms | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | with-skill | delta | n | trust | target? |
|-----|---------:|-----------:|------:|--:|-------|---------|
| blocks-procs | 0.938 | 1.000 | +0.062 | 4 | ok | no |
| modules-mixins | 1.000 | 1.000 | +0.000 | 4 | ok | no |
| objects-methods | 1.000 | 1.000 | +0.000 | 4 | ok | no |
| enumerable | 1.000 | 1.000 | +0.000 | 4 | ok | no |
| metaprogramming | 1.000 | 1.000 | +0.000 | 4 | ok | no |
| error-handling | 0.875 | 0.875 | +0.000 | 4 | ok | no |
| strings-symbols | 1.000 | 1.000 | +0.000 | 4 | ok | no |
| collections-idioms | 0.833 | 1.000 | +0.167 | 4 | ok | **yes** |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.
Arithmetic: blocks-procs 8/8; modules-mixins 7/7; objects-methods 8/8; enumerable 9/9; metaprogramming 6/6; error-handling 7/8; strings-symbols 7/7; collections-idioms 9/9.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 61 / 62 = 98.4%
```

Losses: error-standarderror-01 −1. Baseline 59 / 62 = 95.2%.

## Target-tag verdict

| tag | baseline | with-skill | pass (≥ 0.85)? |
|-----|---------:|-----------:|----------------|
| collections-idioms | 0.833 | 1.000 | **PASS** |

**PASS.** The skill is validated on its target tag for `hy4-flash` @ `4`. The one
baseline target loss (collections-kwargs-02) was recovered.

## Non-target drift (noted, not failed)

- blocks-procs rose to 1.00 (create-04). error-handling is unchanged at 0.875.
  Withholding the ensure-retry judgment point would put it at 0.750.
