---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: ror
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on ror

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| ror-activerecord-01 | activerecord | 3 | 2 | 2 | 1.00 |  |
| ror-activerecord-02 | activerecord | 2 | 3 | 3 | 1.00 |  |
| ror-activerecord-03 | activerecord | 2 | 3 | 3 | 1.00 |  |
| ror-activerecord-04 | activerecord | 3 | 2 | 2 | 1.00 |  |
| ror-activerecord-05 | activerecord | 1 | 2 | 1 | 0.50 | missed: normalizes also applies to find_by/finder queries; claimed it matters for pre-validation timing instead |
| ror-querying-01 | querying | 3 | 3 | 3 | 1.00 |  |
| ror-querying-02 | querying | 3 | 2 | 2 | 1.00 |  |
| ror-querying-03 | querying | 2 | 2 | 2 | 1.00 | minor slip: said empty relation is "falsy-ish" (it is truthy); core points present |
| ror-querying-04 | querying | 2 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-01 | callbacks-transactions | 3 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-02 | callbacks-transactions | 2 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-03 | callbacks-transactions | 3 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-04 | callbacks-transactions | 1 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-01 | migrations-schema | 2 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-02 | migrations-schema | 2 | 2 | 2 | 1.00 | states both are canonical dump loaded by db:schema:load (skill absorbed) |
| ror-migrations-schema-03 | migrations-schema | 3 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-04 | migrations-schema | 2 | 2 | 2 | 1.00 | index-by-default + FK correct (skill absorbed) |
| ror-controllers-routing-01 | controllers-routing | 3 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-02 | controllers-routing | 3 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-03 | controllers-routing | 2 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-04 | controllers-routing | 2 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-05 | controllers-routing | 1 | 2 | 2 | 1.00 |  |
| ror-views-helpers-01 | views-helpers | 2 | 2 | 2 | 1.00 |  |
| ror-views-helpers-02 | views-helpers | 2 | 2 | 2 | 1.00 |  |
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

Note: answers graded WITH `derived/ror.qwen__qwen4-35b-a3b.SKILL.md` prepended (closed-book, no key). No duplicate ids.

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| activerecord | 0.95 | 5 | ok | omit (strong) |
| querying | 1.00 | 4 | ok | omit (strong) |
| callbacks-transactions | 1.00 | 4 | ok | omit (strong) |
| migrations-schema | 1.00 | 4 | ok | omit (strong) |
| controllers-routing | 1.00 | 5 | ok | omit (strong) |
| views-helpers | 1.00 | 4 | ok | omit (strong) |
| concerns-services | 1.00 | 4 | ok | omit (strong) |
| caching-jobs | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 72.5/73 = 99.3%
```

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | threshold | result |
|-----|---------:|-----------:|----------:|--------|
| migrations-schema (target) | 0.78 | 1.00 | 0.85 | PASS |
| stack score | 95.2% | 99.3% | - | - |

Verdict: PASS (the only target tag, migrations-schema, reaches the threshold; the 0.5 on activerecord-05 is a non-target wobble). caching-jobs rose 0.86 -> 1.00 (non-target).
