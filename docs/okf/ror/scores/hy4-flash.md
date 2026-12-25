---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: ror
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
provenance: rereview
---

# Scorecard — hy4-flash on ror

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

Provenance: rereview; closed-book; isolated HOME, tools denied, hy4-flash tuning skills
disabled; no tool executed.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| ror-activerecord-01 | activerecord | 3 | 2 | 2 | 1.00 |  |
| ror-activerecord-02 | activerecord | 2 | 3 | 3 | 1.00 |  |
| ror-activerecord-03 | activerecord | 2 | 3 | 3 | 1.00 |  |
| ror-activerecord-04 | activerecord | 3 | 2 | 2 | 1.00 |  |
| ror-activerecord-05 | activerecord | 1 | 2 | 2 | 1.00 | credited; wrongly says normalizes also runs on read from the database |
| ror-querying-01 | querying | 3 | 3 | 3 | 1.00 |  |
| ror-querying-02 | querying | 3 | 2 | 2 | 1.00 |  |
| ror-querying-03 | querying | 2 | 2 | 2 | 1.00 |  |
| ror-querying-04 | querying | 2 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-01 | callbacks-transactions | 3 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-02 | callbacks-transactions | 2 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-03 | callbacks-transactions | 3 | 2 | 2 | 1.00 |  |
| ror-callbacks-transactions-04 | callbacks-transactions | 1 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-01 | migrations-schema | 2 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-02 | migrations-schema | 2 | 2 | 1 | 0.50 | never says the dump builds a fresh/test DB instead of replaying migrations; also cites `db:structure:load`, removed in Rails 7 |
| ror-migrations-schema-03 | migrations-schema | 3 | 2 | 2 | 1.00 |  |
| ror-migrations-schema-04 | migrations-schema | 2 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-01 | controllers-routing | 3 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-02 | controllers-routing | 3 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-03 | controllers-routing | 2 | 2 | 2 | 1.00 | does not rely on the key's wrong `throw :abort` claim |
| ror-controllers-routing-04 | controllers-routing | 2 | 2 | 2 | 1.00 |  |
| ror-controllers-routing-05 | controllers-routing | 1 | 2 | 2 | 1.00 | credited; `allow_unauthenticated` is really `allow_unauthenticated_access`; no users controller is generated |
| ror-views-helpers-01 | views-helpers | 2 | 2 | 2 | 1.00 |  |
| ror-views-helpers-02 | views-helpers | 2 | 2 | 2 | 1.00 |  |
| ror-views-helpers-03 | views-helpers | 3 | 2 | 2 | 1.00 |  |
| ror-views-helpers-04 | views-helpers | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-01 | concerns-services | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-02 | concerns-services | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-03 | concerns-services | 2 | 2 | 2 | 1.00 |  |
| ror-concerns-services-04 | concerns-services | 1 | 2 | 2 | 1.00 |  |
| ror-caching-jobs-01 | caching-jobs | 2 | 2 | 1 | 0.50 | no `touch: true`; wrongly claims inner changes invalidate outer fragments on their own |
| ror-caching-jobs-02 | caching-jobs | 2 | 2 | 2 | 1.00 |  |
| ror-caching-jobs-03 | caching-jobs | 2 | 2 | 2 | 1.00 |  |
| ror-caching-jobs-04 | caching-jobs | 1 | 2 | 2 | 1.00 | correctly says a passed record is reloaded via GlobalID (key is wrong here) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| activerecord | 1.00 | 5 | ok | omit (strong) |
| querying | 1.00 | 4 | ok | omit (strong) |
| callbacks-transactions | 1.00 | 4 | ok | omit (strong) |
| migrations-schema | 0.89 | 4 | ok | omit (strong) |
| controllers-routing | 1.00 | 5 | ok | omit (strong) |
| views-helpers | 1.00 | 4 | ok | omit (strong) |
| concerns-services | 1.00 | 4 | ok | omit (strong) |
| caching-jobs | 0.86 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = 71.00 / 73 = 97.3%
```

## Answer-key errors (still in `questions.yaml` at corpus_rev 1; the first two are noted in `TODO.md`)

- `ror-controllers-routing-03`: the reference answer says `throw :abort` halts a controller
  `before_action`. It does not; controller callbacks do not catch `:abort`, so it raises
  `UncaughtThrowError`. The rubric points do not require it, so no score changed.
- `ror-caching-jobs-04`: the reference answer and second rubric point credit passing an id with
  avoiding stale data. A passed record is also reloaded through GlobalID. The model was credited
  on the current-row and serialization reasons, and stated the reload correctly.
- `ror-migrations-schema-02`: the reference answer lists check constraints and partial indexes as
  things `schema.rb` cannot express. It can: the Rails 7.1 schema dumper emits
  `t.check_constraint` and index `where:`. Not yet listed in `TODO.md`. No score changed.

## Derivation targets

No tag is below the threshold (`0.85`). No derived skill.
