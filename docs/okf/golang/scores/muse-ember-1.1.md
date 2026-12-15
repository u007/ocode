---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: golang
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on golang

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| go-concurrency-01 | concurrency | 2 | 2 | 2 | 1.00 |  |
| go-concurrency-02 | concurrency, goroutine-leaks | 2 | 3 | 3 | 1.00 | "blocks indefinitely ... or forever" taken as the blocking point; no leak named (minor) |
| go-concurrency-03 | concurrency, goroutine-leaks | 3 | 3 | 3 | 1.00 |  |
| go-concurrency-04 | concurrency, sync | 3 | 3 | 3 | 1.00 |  |
| go-sync-01 | sync | 3 | 2 | 2 | 1.00 |  |
| go-sync-02 | sync, testing | 2 | 2 | 2 | 1.00 |  |
| go-sync-03 | sync | 2 | 2 | 2 | 1.00 |  |
| go-sync-04 | sync, concurrency | 2 | 2 | 2 | 1.00 |  |
| go-errors-01 | errors | 3 | 2 | 2 | 1.00 |  |
| go-errors-02 | errors | 3 | 2 | 2 | 1.00 |  |
| go-errors-03 | errors | 2 | 2 | 2 | 1.00 |  |
| go-errors-04 | errors, interfaces | 3 | 3 | 3 | 1.00 |  |
| go-interfaces-01 | interfaces | 2 | 2 | 2 | 1.00 |  |
| go-interfaces-02 | interfaces | 2 | 2 | 2 | 1.00 |  |
| go-generics-01 | generics, interfaces | 2 | 2 | 2 | 1.00 |  |
| go-generics-02 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-03 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-04 | generics | 1 | 2 | 2 | 1.00 | aside: claims inference uses "return context", which Go does not do |
| go-context-01 | context, goroutine-leaks | 3 | 3 | 2 | 0.67 | missed: cancellation propagates to derived child contexts (stated only in context-02) |
| go-context-02 | context | 3 | 2 | 2 | 1.00 |  |
| go-context-03 | context | 2 | 2 | 2 | 1.00 |  |
| go-context-04 | context | 1 | 2 | 2 | 1.00 |  |
| go-slices-01 | slices-maps | 3 | 3 | 2 | 0.67 | missed: `copy` / `slices.Clone` / full-slice expr as the way to get an independent slice |
| go-slices-02 | slices-maps | 3 | 2 | 2 | 1.00 |  |
| go-slices-03 | slices-maps | 2 | 2 | 2 | 1.00 |  |
| go-slices-04 | slices-maps | 2 | 2 | 2 | 1.00 | "sort keys for stable order" not said; randomized order and addressability both present (judgment) |
| go-defer-01 | defer-panic | 3 | 2 | 2 | 1.00 |  |
| go-defer-02 | defer-panic | 2 | 2 | 2 | 1.00 |  |
| go-defer-03 | defer-panic, goroutine-leaks | 2 | 2 | 2 | 1.00 |  |
| go-defer-04 | defer-panic, errors | 2 | 2 | 2 | 1.00 |  |
| go-testing-01 | testing | 2 | 2 | 2 | 1.00 |  |
| go-testing-02 | testing | 2 | 2 | 2 | 1.00 |  |
| go-testing-03 | testing | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| concurrency | 1.00 | 5 | ok | omit (strong) |
| sync | 1.00 | 5 | ok | omit (strong) |
| errors | 1.00 | 5 | ok | omit (strong) |
| interfaces | 1.00 | 4 | ok | omit (strong) |
| generics | 1.00 | 4 | ok | omit (strong) |
| context | 0.89 | 4 | ok | omit (strong) |
| slices-maps | 0.90 | 4 | ok | omit (strong) |
| defer-panic | 1.00 | 4 | ok | omit (strong) |
| goroutine-leaks | 0.90 | 4 | ok | omit (strong) |
| testing | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 72.0 / 74 = 97.3%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No derived skill.
