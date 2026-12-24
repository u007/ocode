---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: ruby
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on ruby

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

**Provenance:** `ocode run -effort med`, isolated `HOME`, every tool denied, one session per sheet,
audited (no tool calls). The system prompt still held ocode's communication style, bundled skill
catalogue and ocode-memory reference.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| ruby-blocks-procvslambda-01 | blocks-procs | 3 | 2 | 2 | 1.00 |  |
| ruby-blocks-yield-02 | blocks-procs | 2 | 2 | 2 | 1.00 |  |
| ruby-blocks-ampblock-03 | blocks-procs | 2 | 2 | 2 | 1.00 |  |
| ruby-blocks-create-04 | blocks-procs | 1 | 2 | 1 | 0.50 | creation point earned; invocation point withheld: offers `.args` as a call form (checked: `NoMethodError` on Ruby 3.3/3.4), `.()` never given |
| ruby-modules-includeextendprepend-01 | modules-mixins | 3 | 3 | 3 | 1.00 |  |
| ruby-modules-ancestors-super-02 | modules-mixins | 2 | 2 | 2 | 1.00 | lookup summary leaves out prepended modules |
| ruby-modules-namespace-03 | modules-mixins | 1 | 2 | 2 | 1.00 |  |
| ruby-modules-refinements-04 | modules-mixins | 1 | 2 | 2 | 1.00 |  |
| ruby-objects-methodmissing-01 | objects-methods | 3 | 2 | 2 | 1.00 |  |
| ruby-objects-send-02 | objects-methods | 2 | 2 | 2 | 1.00 |  |
| ruby-objects-attr-03 | objects-methods | 2 | 2 | 2 | 1.00 |  |
| ruby-objects-visibility-04 | objects-methods | 1 | 2 | 2 | 1.00 |  |
| ruby-enumerable-include-01 | enumerable | 3 | 2 | 2 | 1.00 |  |
| ruby-enumerable-reduce-02 | enumerable | 2 | 2 | 2 | 1.00 |  |
| ruby-enumerable-lazy-03 | enumerable | 2 | 2 | 2 | 1.00 |  |
| ruby-enumerable-comparable-04 | enumerable | 2 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-singleton-01 | metaprogramming | 2 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-ivar-02 | metaprogramming | 1 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-definemethod-vs-mm-03 | metaprogramming | 2 | 2 | 2 | 1.00 |  |
| ruby-metaprogramming-classnew-04 | metaprogramming | 1 | 2 | 2 | 1.00 |  |
| ruby-error-standarderror-01 | error-handling | 3 | 3 | 2 | 0.67 | (judgment) missed: the prescription (rescue `StandardError`, subclass it for custom errors); only says to keep scope tiny and re-raise |
| ruby-error-ensure-retry-02 | error-handling | 2 | 2 | 2 | 1.00 | (judgment) off-rubric error: says method-level `retry` re-evaluates arguments; default arguments are not re-evaluated (checked on 3.3/3.4). Kept: the scored concept (restart from the top, needs a bound) is correct. Withholding it would put `error-handling` at 0.75 instead of 0.88 |
| ruby-error-custom-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| ruby-error-elserescue-04 | error-handling | 1 | 2 | 2 | 1.00 |  |
| ruby-strings-symbols-01 | strings-symbols | 3 | 2 | 2 | 1.00 |  |
| ruby-strings-frozen-02 | strings-symbols | 2 | 2 | 2 | 1.00 |  |
| ruby-strings-quotes-03 | strings-symbols | 1 | 2 | 2 | 1.00 |  |
| ruby-strings-percent-04 | strings-symbols | 1 | 2 | 2 | 1.00 |  |
| ruby-collections-hashdefault-01 | collections-idioms | 2 | 2 | 2 | 1.00 |  |
| ruby-collections-kwargs-02 | collections-idioms | 3 | 2 | 1 | 0.50 | `**` point earned; separation point withheld: says passing keywords where a positional Hash is expected ("or vice versa") raises `ArgumentError`. False: `def m(h); m(a: 2)` returns `{a: 2}` (checked on 3.3/3.4) |
| ruby-collections-splat-03 | collections-idioms | 2 | 2 | 2 | 1.00 |  |
| ruby-collections-safenav-data-04 | collections-idioms | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| blocks-procs | 0.94 | 4 | ok | omit |
| modules-mixins | 1.00 | 4 | ok | omit (strong) |
| objects-methods | 1.00 | 4 | ok | omit (strong) |
| enumerable | 1.00 | 4 | ok | omit (strong) |
| metaprogramming | 1.00 | 4 | ok | omit (strong) |
| error-handling | 0.88 | 4 | ok | omit |
| strings-symbols | 1.00 | 4 | ok | omit (strong) |
| collections-idioms | 0.83 | 4 | ok | **derive** |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 59.00 / 62 = 95.2%
```

## Derivation targets

Tags below threshold (`< 0.85`): **collections-idioms** → `derived/ruby.hy4-flash.SKILL.md`.
