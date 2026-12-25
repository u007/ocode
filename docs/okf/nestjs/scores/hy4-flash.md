---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: nestjs
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on nestjs

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some lost points may be brevity rather than missing knowledge. Compare only with scorecards that used the same setting.

> **Provenance: rereview.** Closed-book answers; isolated HOME, tools denied, hy4-flash tuning skills disabled; no tool executed. Graded without reading the earlier scorecard or derived skill.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nestjs-modules-01 | modules | 3 | 3 | 3 | 1.00 |  |
| nestjs-modules-02 | modules, di | 3 | 3 | 3 | 1.00 |  |
| nestjs-modules-03 | modules, providers-async | 2 | 3 | 3 | 1.00 |  |
| nestjs-modules-04 | modules | 1 | 2 | 2 | 1.00 |  |
| nestjs-di-01 | di | 3 | 3 | 3 | 1.00 |  |
| nestjs-di-02 | di, providers-async | 2 | 2 | 2 | 1.00 |  |
| nestjs-di-03 | di | 3 | 3 | 3 | 1.00 |  |
| nestjs-di-04 | di | 3 | 3 | 3 | 1.00 |  |
| nestjs-routing-01 | controllers-routing | 3 | 3 | 3 | 1.00 |  |
| nestjs-routing-02 | controllers-routing | 2 | 2 | 2 | 1.00 |  |
| nestjs-routing-03 | controllers-routing, pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-routing-04 | controllers-routing | 1 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-01 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-02 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-03 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-04 | lifecycle | 1 | 2 | 2 | 1.00 | rubric met; also says NestFactory.create() calls app.init(), which is wrong (init hooks run on init()/listen()) |
| nestjs-validation-01 | pipes-validation | 3 | 3 | 3 | 1.00 |  |
| nestjs-validation-02 | pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-validation-03 | pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-validation-04 | pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-guards-01 | guards-interceptors | 3 | 3 | 3 | 1.00 |  |
| nestjs-guards-02 | guards-interceptors, pipes-validation | 3 | 3 | 3 | 1.00 |  |
| nestjs-guards-03 | guards-interceptors | 2 | 3 | 3 | 1.00 |  |
| nestjs-guards-04 | guards-interceptors, di | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-01 | exception-filters | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-02 | exception-filters | 2 | 3 | 3 | 1.00 |  |
| nestjs-filters-03 | exception-filters | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-04 | exception-filters | 1 | 2 | 2 | 1.00 |  |
| nestjs-providers-01 | providers-async | 2 | 2 | 2 | 1.00 |  |
| nestjs-providers-02 | providers-async | 2 | 3 | 3 | 1.00 |  |
| nestjs-providers-03 | providers-async, modules | 2 | 2 | 2 | 1.00 | rubric met; side claim that ConfigModule.forFeature() loads feature env files is loose (it registers config namespaces) |
| nestjs-providers-04 | providers-async, di | 2 | 3 | 3 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| modules | 1.00 | 5 | ok | omit (strong) |
| di | 1.00 | 7 | ok | omit (strong) |
| controllers-routing | 1.00 | 4 | ok | omit (strong) |
| lifecycle | 1.00 | 4 | ok | omit (strong) |
| pipes-validation | 1.00 | 6 | ok | omit (strong) |
| guards-interceptors | 1.00 | 4 | ok | omit (strong) |
| exception-filters | 1.00 | 4 | ok | omit (strong) |
| providers-async | 1.00 | 6 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 69 / 69 = 100.0%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No derived skill.
