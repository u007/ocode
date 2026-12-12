---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: golang
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on golang

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates this
> scorecard — re-benchmark.
>
> Graded open-book against `questions.yaml`; answers were produced closed-book
> via `ocode run` with tools denied (`answers/qwen__qwen4-35b-a3b.md`).

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| go-concurrency-01 | concurrency | 2 | 2 | 2 | 1.00 |  |
| go-concurrency-02 | concurrency, goroutine-leaks | 2 | 3 | 3 | 1.00 | select/default/block incl. deadlock; stray non-ASCII glyph in prose |
| go-concurrency-03 | concurrency, goroutine-leaks | 3 | 3 | 3 | 1.00 | says closed receive returns zero "immediately" (buffer drain not stated); all rubric concepts present |
| go-concurrency-04 | concurrency, sync | 3 | 3 | 3 | 1.00 |  |
| go-sync-01 | sync | 3 | 2 | 2 | 1.00 |  |
| go-sync-02 | sync, testing | 2 | 2 | 2 | 1.00 | dynamic + overhead given; invented "//go:nowritebarrier" suppression claim |
| go-sync-03 | sync | 2 | 2 | 2 | 1.00 |  |
| go-sync-04 | sync, concurrency | 2 | 2 | 2 | 1.00 |  |
| go-errors-01 | errors | 3 | 2 | 2 | 1.00 | chain-break contrast given; wrongly says more than one %w is a runtime error (stale, Go 1.20+) |
| go-errors-02 | errors | 3 | 2 | 2 | 1.00 |  |
| go-errors-03 | errors | 2 | 2 | 2 | 1.00 |  |
| go-errors-04 | errors, interfaces | 3 | 3 | 3 | 1.00 |  |
| go-interfaces-01 | interfaces | 2 | 2 | 2 | 1.00 |  |
| go-interfaces-02 | interfaces | 2 | 2 | 2 | 1.00 | panic vs comma-ok correct; muddled aside on single-value form |
| go-generics-01 | generics, interfaces | 2 | 2 | 2 | 1.00 |  |
| go-generics-02 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-03 | generics | 2 | 2 | 2 | 1.00 |  |
| go-generics-04 | generics | 1 | 2 | 2 | 1.00 | inference + cannot-infer case given; wrongly says partial instantiation is not allowed |
| go-context-01 | context, goroutine-leaks | 3 | 3 | 3 | 1.00 |  |
| go-context-02 | context | 3 | 2 | 2 | 1.00 |  |
| go-context-03 | context | 2 | 2 | 2 | 1.00 |  |
| go-context-04 | context | 1 | 2 | 2 | 1.00 |  |
| go-slices-01 | slices-maps | 3 | 3 | 3 | 1.00 | sharing, return value, Clone/Clip all present |
| go-slices-02 | slices-maps | 3 | 2 | 2 | 1.00 |  |
| go-slices-03 | slices-maps | 2 | 2 | 2 | 1.00 |  |
| go-slices-04 | slices-maps | 2 | 2 | 2 | 1.00 | randomized order + non-addressable; workaround vague but present |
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
| context | 1.00 | 4 | ok | omit (strong) |
| slices-maps | 1.00 | 4 | ok | omit (strong) |
| defer-panic | 1.00 | 4 | ok | omit (strong) |
| goroutine-leaks | 1.00 | 4 | ok | omit (strong) |
| testing | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.
No tag has n < 4, so there are no `(low-n)` flags.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 74.0 / 74 = 100.0%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No
`derived/golang.qwen__qwen4-35b-a3b.SKILL.md` is generated.

## Answer-quality oddities (not penalized by rubric)

- go-concurrency-02: a stray non-ASCII glyph appears mid-sentence in the answer.
- go-errors-01: claims more than one `%w` per `Errorf` is a runtime error (true only before Go 1.20; corpus scope is >=1.21).
- go-generics-04: claims type arguments are all-or-nothing (partial explicit instantiation is legal).
- go-sync-02: cites `//go:nowritebarrier` as a race-detector suppression (wrong construct).
- go-interfaces-02: confused aside about single-value assertion yielding a zero value.
- go-sync-04: says Add-concurrent-with-Wait may panic "WaitGroup misuse" (real only in specific reuse cases); no hedging or invented ids.
