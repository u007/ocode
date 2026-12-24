---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: ror
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on ror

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
| ror-activerecord-01 | activerecord | 3 | 2 | 2 | 1.00 |  |
| ror-activerecord-02 | activerecord | 2 | 3 | 3 | 1.00 |  |
| ror-activerecord-03 | activerecord | 2 | 3 | 3 | 1.00 |  |
| ror-activerecord-04 | activerecord | 3 | 2 | 2 | 1.00 |  |
| ror-activerecord-05 | activerecord | 1 | 2 | 2 | 1.00 |  |
| ror-querying-01 | querying | 3 | 3 | 3 | 1.00 |  |
| ror-querying-02 | querying | 3 | 2 | 2 | 1.00 |  |
| ror-querying-03 | querying | 2 | 2 | 2 | 1.00 |  |
| ror-querying-04 | querying | 2 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-01 | callbacks-transactions | 3 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-02 | callbacks-transactions | 2 | 2 | 2 | 1.00 | off-rubric aside: `save!` returns `true`, not the record |
| ror-callbacks-transactions-03 | callbacks-transactions | 3 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-04 | callbacks-transactions | 1 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-01 | migrations-schema | 2 | 2 | 2 | 1.00 | lists `change_column_default` as auto-reversible without the `from:`/`to:` condition |
| ror-migrations-schema-02 | migrations-schema | 2 | 2 | 1 | 0.50 | missed: both are the dump loaded to build a fresh/test DB without replaying migrations. Also names `db:structure:load`, removed in Rails 7.0 |
| ror-migrations-schema-03 | migrations-schema | 3 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-04 | migrations-schema | 2 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-01 | controllers-routing | 3 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-02 | controllers-routing | 3 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-03 | controllers-routing | 2 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-04 | controllers-routing | 2 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-05 | controllers-routing | 1 | 2 | 2 | 1.00 |  |
| ror-views-helpers-01 | views-helpers | 2 | 2 | 2 | 1.00 |  |
| ror-views-helpers-02 | views-helpers | 2 | 2 | 1 | 0.50 | unification point earned; says the local default came back in Rails 6.0 (it is 6.1) |
| ror-views-helpers-03 | views-helpers | 3 | 2 | 2 | 1.00 |  |
| ror-views-helpers-04 | views-helpers | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-01 | concerns-services | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-02 | concerns-services | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-03 | concerns-services | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-04 | concerns-services | 1 | 2 | 2 | 1.00 |  |
| ror-caching-jobs-01 | caching-jobs | 2 | 2 | 2 | 1.00 |  |
| ror-caching-jobs-02 | caching-jobs | 2 | 2 | 2 | 1.00 |  |
| ror-caching-jobs-03 | caching-jobs | 2 | 2 | 2 | 1.00 |  |
| ror-caching-jobs-04 | caching-jobs | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| activerecord | 1.00 | 5 | ok | omit (strong) |
| querying | 1.00 | 4 | ok | omit (strong) |
| callbacks-transactions | 1.00 | 4 | ok | omit (strong) |
| migrations-schema | 0.89 | 4 | ok | omit |
| controllers-routing | 1.00 | 5 | ok | omit (strong) |
| views-helpers | 0.89 | 4 | ok | omit |
| concerns-services | 1.00 | 4 | ok | omit (strong) |
| caching-jobs | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 71.00 / 73 = 97.3%
```

## Derivation targets

No tag is below threshold (`< 0.85`). No derived skill.
