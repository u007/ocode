---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: golang
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — beam-contributor on golang

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates this
> scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

Graded from `../answers/beam-contributor.md`. All 33 question ids matched.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| go-concurrency-01 | concurrency | 2 | 2 | 2 | 1.00 |  |
| go-concurrency-02 | concurrency, goroutine-leaks | 2 | 3 | 3 | 1.00 | "blocks until one case becomes ready" carries the blocking point; never says it can block forever / leak (judgment) |
| go-concurrency-03 | concurrency, goroutine-leaks | 3 | 3 | 3 | 1.00 | "once" and draining buffered values before the zero value not stated |
| go-concurrency-04 | concurrency, sync | 3 | 3 | 2 | 0.67 | shared variable and 1.22 per-iteration copy present; missed the pre-1.22 workaround (`v := v` or pass as argument) |
| go-sync-01 | sync | 3 | 2 | 2 | 1.00 |  |
| go-sync-02 | sync, testing | 2 | 2 | 2 | 1.00 |  |
| go-sync-03 | sync | 2 | 2 | 2 | 1.00 |  |
| go-sync-04 | sync, concurrency | 2 | 2 | 2 | 1.00 | Add-inside-goroutine race present; **wrong cause**: ties the negative-counter panic to a late `Add`, but it comes from more `Done`s than `Add`s |
| go-errors-01 | errors | 3 | 2 | 2 | 1.00 |  |
| go-errors-02 | errors | 3 | 2 | 2 | 1.00 |  |
| go-errors-03 | errors | 2 | 2 | 2 | 1.00 | says `errors.Is`, "not direct equality", but gives no reason (`==` fails once wrapped) (judgment) |
| go-errors-04 | errors, interfaces | 3 | 3 | 3 | 1.00 |  |
| go-interfaces-01 | interfaces | 2 | 2 | 2 | 1.00 |  |
| go-interfaces-02 | interfaces | 2 | 2 | 2 | 1.00 |  |
| go-generics-01 | generics, interfaces | 2 | 2 | 1 | 0.50 | interface side present; generics side is only "type-safe, reusable code", missing the preserved type relationship (same in/out, element types) and avoiding `any` + assertions (judgment) |
| go-generics-02 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-03 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-04 | generics | 1 | 2 | 2 | 1.00 | "no inferring arguments" taken as the not-determined-by-any-argument case; return-only type parameter not named (judgment) |
| go-context-01 | context, goroutine-leaks | 3 | 3 | 2 | 0.67 | missed: cancellation propagates to derived child contexts, and never says `Done()` is closed. "Ignoring it leaks" also unstated; point 3 awarded on the no-force-kill half (judgment) |
| go-context-02 | context | 3 | 2 | 2 | 1.00 |  |
| go-context-03 | context | 2 | 2 | 2 | 1.00 | custom unexported key type not mentioned (parenthetical) |
| go-context-04 | context | 1 | 2 | 2 | 1.00 | imprecise: lists `context.TODO` for process entry points; it is the placeholder for when no context is available yet |
| go-slices-01 | slices-maps | 3 | 3 | 2 | 0.67 | aliasing and return value present; missed `copy` / `slices.Clone` / full-slice expression to get an independent slice |
| go-slices-02 | slices-maps | 3 | 2 | 2 | 1.00 | "must make first" not said; the panic is |
| go-slices-03 | slices-maps | 2 | 2 | 2 | 1.00 | min-length and shared array present; no clone/copy remedy given (judgment) |
| go-slices-04 | slices-maps | 2 | 2 | 2 | 1.00 | sorting keys for a stable order not mentioned (judgment) |
| go-defer-01 | defer-panic | 3 | 2 | 2 | 1.00 |  |
| go-defer-02 | defer-panic | 2 | 2 | 2 | 1.00 |  |
| go-defer-03 | defer-panic, goroutine-leaks | 2 | 2 | 2 | 1.00 |  |
| go-defer-04 | defer-panic, errors | 2 | 2 | 2 | 1.00 |  |
| go-testing-01 | testing | 2 | 2 | 1 | 0.50 | slice of cases + loop present; "often with t.Run subtests" never mentions named cases, isolation or clear per-case failures (judgment) |
| go-testing-02 | testing | 2 | 2 | 2 | 1.00 | pause-until-parent-returns, `tc := tc` and the 1.22 version not named; shared-variable capture pitfall present (judgment) |
| go-testing-03 | testing | 1 | 2 | 2 | 1.00 | LIFO order of Cleanup not mentioned (parenthetical) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| concurrency | 0.92 | 5 | ok | omit (strong) |
| sync | 0.92 | 5 | ok | omit (strong) |
| errors | 1.00 | 5 | ok | omit (strong) |
| interfaces | 0.89 | 4 | ok | omit (strong) |
| generics | 0.86 | 4 | ok | omit (strong) |
| context | 0.89 | 4 | ok | omit (strong) |
| slices-maps | 0.90 | 4 | ok | omit (strong) |
| defer-panic | 1.00 | 4 | ok | omit (strong) |
| goroutine-leaks | 0.90 | 4 | ok | omit (strong) |
| testing | 0.86 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 69.0 / 74 = 93.2%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No derived skill.

Narrow margins: `generics` and `testing` both sit at 0.857, so one more lost
point on any of their questions would put them below threshold. The judgment
calls that would flip a tag if graded the other way:

| question | tag that would drop below threshold |
|----------|-------------------------------------|
| go-concurrency-02 | goroutine-leaks 0.83 |
| go-generics-04 | generics 0.79 |
| go-context-01 (point 3) | context 0.78, goroutine-leaks 0.80 |
| go-slices-03 or go-slices-04 | slices-maps 0.80 |
| go-testing-02 | testing 0.71 |
