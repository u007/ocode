---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: vbnet
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on vbnet

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| vbnet-syntax-01 | syntax-basics | 2 | 3 | 3 | 1.00 | explicit ` _` continuation given; implicit continuation not mentioned |
| vbnet-syntax-02 | syntax-basics, conversions-arrays | 3 | 3 | 3 | 1.00 |  |
| vbnet-syntax-03 | syntax-basics, oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-syntax-04 | syntax-basics | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-01 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-02 | properties | 2 | 2 | 1 | 0.50 | backing field given as C#'s `<Name>k__BackingField`; VB names it `_Name`. Initializer point present |
| vbnet-props-03 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-04 | properties | 1 | 2 | 2 | 1.00 |  |
| vbnet-null-01 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-02 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-null-03 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-04 | nullability | 2 | 2 | 2 | 1.00 | value-equality concept present; String `Nothing` = "" quirk not named |
| vbnet-errors-01 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-03 | error-handling | 3 | 2 | 2 | 1.00 |  |
| vbnet-errors-04 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-01 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-02 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-03 | linq-query | 1 | 2 | 2 | 1.00 |  |
| vbnet-linq-04 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-01 | events | 3 | 2 | 1 | 0.50 | WithEvents+Handles auto-wiring and rewiring correct; never says one `Handles` clause can list several events |
| vbnet-events-02 | events | 2 | 2 | 2 | 1.00 | dynamic-wiring cases credited (rubric lists them as alternatives); `Shared` events and `Structure` sources not named |
| vbnet-events-03 | events | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-04 | events | 1 | 2 | 2 | 1.00 |  |
| vbnet-oop-01 | oop | 3 | 2 | 1 | 0.50 | one base / many interfaces correct; omits the per-member `Implements IFoo.Member` clause |
| vbnet-oop-02 | oop | 3 | 3 | 2 | 0.67 | calls `NotOverridable` the default state for members not marked `Overridable`; it is only legal on an `Overrides` member (BC31088 otherwise) and seals that override - point withheld |
| vbnet-oop-03 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-oop-04 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-01 | conversions-arrays | 3 | 3 | 3 | 1.00 |  |
| vbnet-convarr-02 | conversions-arrays | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-03 | conversions-arrays | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-04 | conversions-arrays, syntax-basics | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| syntax-basics | 1.00 | 5 | ok | omit (strong) |
| properties | 0.86 | 4 | ok | omit (strong) |
| nullability | 1.00 | 4 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| linq-query | 1.00 | 4 | ok | omit (strong) |
| events | 0.81 | 4 | ok | **derive** |
| oop | 0.79 | 5 | ok | **derive** |
| conversions-arrays | 1.00 | 5 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 92.8%
```

## Derivation targets

Tags below threshold (`< 0.85`): **events, oop** -> `derived/vbnet.muse-ember-1.1.SKILL.md`.

## Grader notes

VB-specific gaps: backing field name, per-member `Implements`, where `NotOverridable` is legal, and multi-event `Handles`.
