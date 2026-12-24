---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: golang
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on golang

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard —
> re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short
> replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Closed-book run as reported to the grader: `ocode run -effort med`, isolated
`HOME`, every tool denied, one session per sheet, audited with no tool calls. The
system prompt still held ocode's communication style, bundled skill catalogue and
ocode-memory reference. Graded from `../answers/hy4-flash.md` (33/33 ids
present). A point is withheld when its concept is absent or the answer makes a
materially wrong claim about the same construct; calls marked "(judgment)" could
reasonably go the other way.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| go-concurrency-01 | concurrency | 2 | 2 | 2 | 1.00 |  |
| go-concurrency-02 | concurrency, goroutine-leaks | 2 | 3 | 3 | 1.00 |  |
| go-concurrency-03 | concurrency, goroutine-leaks | 3 | 3 | 3 | 1.00 |  |
| go-concurrency-04 | concurrency, sync | 3 | 3 | 3 | 1.00 | aside: claims `GODEBUG=loopvar=0` restores the old semantics (no such setting) |
| go-sync-01 | sync | 3 | 2 | 2 | 1.00 |  |
| go-sync-02 | sync, testing | 2 | 2 | 2 | 1.00 |  |
| go-sync-03 | sync | 2 | 2 | 2 | 1.00 |  |
| go-sync-04 | sync, concurrency | 2 | 2 | 2 | 1.00 | aside: calls reusing a `WaitGroup` a misuse (reuse after `Wait` returns is allowed) |
| go-errors-01 | errors | 3 | 2 | 2 | 1.00 |  |
| go-errors-02 | errors | 3 | 2 | 2 | 1.00 |  |
| go-errors-03 | errors | 2 | 2 | 2 | 1.00 |  |
| go-errors-04 | errors, interfaces | 3 | 3 | 3 | 1.00 |  |
| go-interfaces-01 | interfaces | 2 | 2 | 2 | 1.00 |  |
| go-interfaces-02 | interfaces | 2 | 2 | 2 | 1.00 |  |
| go-generics-01 | generics, interfaces | 2 | 2 | 2 | 1.00 |  |
| go-generics-02 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-03 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-04 | generics | 1 | 2 | 1 | 0.50 | (judgment) the result-only type parameter case is right, but it also says an "untyped or nil" argument forces explicit type arguments. Untyped constants infer through their default type: second point withheld |
| go-context-01 | context, goroutine-leaks | 3 | 3 | 2 | 0.67 | (judgment) `Done()` closed, cooperative observe-and-return, and no forced kill ("may leak") present. Propagation to derived child contexts is absent here (stated only in context-02): point 1 withheld |
| go-context-02 | context | 3 | 2 | 2 | 1.00 |  |
| go-context-03 | context | 2 | 2 | 2 | 1.00 |  |
| go-context-04 | context | 1 | 2 | 2 | 1.00 |  |
| go-slices-01 | slices-maps | 3 | 3 | 2 | 0.67 | in-capacity aliasing and assign-the-return-value present; no `copy` / `slices.Clone` / full-slice expression to get an independent slice (appears only in slices-03) |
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

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| concurrency | 1.000 | 5 | ok | omit (strong) |
| sync | 1.000 | 5 | ok | omit (strong) |
| errors | 1.000 | 5 | ok | omit (strong) |
| interfaces | 1.000 | 4 | ok | omit (strong) |
| generics | 0.929 | 4 | ok | omit (strong) |
| context | 0.889 | 4 | ok | omit (strong) |
| slices-maps | 0.900 | 4 | ok | omit (strong) |
| defer-panic | 1.000 | 4 | ok | omit (strong) |
| goroutine-leaks | 0.900 | 4 | ok | omit (strong) |
| testing | 1.000 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 71.50 / 74 = 96.6%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No
`derived/golang.hy4-flash.SKILL.md` is created for this evaluation.
