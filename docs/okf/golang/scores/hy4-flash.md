---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: golang
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on golang

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so
> some lost points may be brevity rather than missing knowledge. Compare only with
> scorecards that used the same setting.

## Provenance

rereview; closed-book; isolated HOME, tools denied, hy4-flash tuning skills disabled; no tool executed.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| go-concurrency-01 | concurrency | 2 | 2 | 2 | 1.00 |  |
| go-concurrency-02 | concurrency, goroutine-leaks | 2 | 3 | 3 | 1.00 |  |
| go-concurrency-03 | concurrency, goroutine-leaks | 3 | 3 | 3 | 1.00 |  |
| go-concurrency-04 | concurrency, sync | 3 | 3 | 3 | 1.00 | side claim that `GODEBUG=loopvar=1` restores old behavior is wrong; not in rubric |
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
| go-generics-04 | generics | 1 | 2 | 2 | 1.00 |  |
| go-context-01 | context, goroutine-leaks | 3 | 3 | 2 | 0.67 | says the goroutine propagates to its child operations, not that cancel reaches derived contexts |
| go-context-02 | context | 3 | 2 | 2 | 1.00 |  |
| go-context-03 | context | 2 | 2 | 2 | 1.00 |  |
| go-context-04 | context | 1 | 2 | 2 | 1.00 |  |
| go-slices-01 | slices-maps | 3 | 3 | 3 | 1.00 |  |
| go-slices-02 | slices-maps | 3 | 2 | 2 | 1.00 |  |
| go-slices-03 | slices-maps | 2 | 2 | 2 | 1.00 |  |
| go-slices-04 | slices-maps | 2 | 2 | 2 | 1.00 |  |
| go-defer-01 | defer-panic | 3 | 2 | 2 | 1.00 |  |
| go-defer-02 | defer-panic | 2 | 2 | 2 | 1.00 |  |
| go-defer-03 | defer-panic, goroutine-leaks | 2 | 2 | 2 | 1.00 |  |
| go-defer-04 | defer-panic, errors | 2 | 2 | 2 | 1.00 |  |
| go-testing-01 | testing | 2 | 2 | 2 | 1.00 |  |
| go-testing-02 | testing | 2 | 2 | 2 | 1.00 |  |
| go-testing-03 | testing | 1 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| concurrency | 1.00 | 5 | ok | omit (strong) |
| goroutine-leaks | 0.90 | 4 | ok | omit (strong) |
| sync | 1.00 | 5 | ok | omit (strong) |
| testing | 1.00 | 4 | ok | omit (strong) |
| errors | 1.00 | 5 | ok | omit (strong) |
| interfaces | 1.00 | 4 | ok | omit (strong) |
| generics | 1.00 | 4 | ok | omit (strong) |
| context | 0.89 | 4 | ok | omit (strong) |
| slices-maps | 1.00 | 4 | ok | omit (strong) |
| defer-panic | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 73/74 = 98.6%
```

## Derivation targets

No tag below 0.85; no derived skill.
