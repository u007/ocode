---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: nestjs
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on nestjs

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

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
| nestjs-routing-04 | controllers-routing | 1 | 2 | 1 | 0.50 | status default wrong: said 200 and @HttpCode(201) for POST (POST defaults 201); async return correct |
| nestjs-lifecycle-01 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-02 | lifecycle | 2 | 2 | 1 | 0.50 | order wrong (beforeApplicationShutdown before onModuleDestroy; omits onApplicationShutdown); enableShutdownHooks correct |
| nestjs-lifecycle-03 | lifecycle | 2 | 2 | 1 | 0.50 | reverse order right; hedged, did not attribute to v11 |
| nestjs-lifecycle-04 | lifecycle | 1 | 2 | 2 | 1.00 |  |
| nestjs-validation-01 | pipes-validation | 3 | 3 | 3 | 1.00 |  |
| nestjs-validation-02 | pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-validation-03 | pipes-validation | 2 | 2 | 1 | 0.50 | instances ok; claimed implicit primitive conversion needs enableImplicitConversion/ParseIntPipe (wrong) |
| nestjs-validation-04 | pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-guards-01 | guards-interceptors | 3 | 3 | 2 | 0.67 | no @UseGuards attach mentioned |
| nestjs-guards-02 | guards-interceptors, pipes-validation | 3 | 3 | 3 | 1.00 |  |
| nestjs-guards-03 | guards-interceptors | 2 | 3 | 2 | 0.67 | no next.handle()/Observable/RxJS detail |
| nestjs-guards-04 | guards-interceptors, di | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-01 | exception-filters | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-02 | exception-filters | 2 | 3 | 3 | 1.00 |  |
| nestjs-filters-03 | exception-filters | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-04 | exception-filters | 1 | 2 | 2 | 1.00 |  |
| nestjs-providers-01 | providers-async | 2 | 2 | 2 | 1.00 |  |
| nestjs-providers-02 | providers-async | 2 | 3 | 3 | 1.00 |  |
| nestjs-providers-03 | providers-async, modules | 2 | 2 | 2 | 1.00 |  |
| nestjs-providers-04 | providers-async, di | 2 | 3 | 3 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|---|--:|--:|---|---|
| modules | 1.00 | 5 | ok | omit (strong) |
| di | 1.00 | 7 | ok | omit (strong) |
| providers-async | 1.00 | 6 | ok | omit (strong) |
| controllers-routing | 0.94 | 4 | ok | omit (strong) |
| pipes-validation | 0.93 | 6 | ok | omit (strong) |
| lifecycle | 0.71 | 4 | ok | **derive** |
| guards-interceptors | 0.83 | 4 | ok | **derive** |
| exception-filters | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 92.5%
```

## Answer-quality notes

- Frequent self-flagged uncertainty ("I'm less certain", "flagging uncertainty") on di-04, routing-02, lifecycle-02/03; hedges cost the v11 attribution point on lifecycle-03.
- Wrong-construct claims: POST default status given as 200 (is 201); shutdown order stated beforeApplicationShutdown before onModuleDestroy; implicit primitive conversion said to need enableImplicitConversion.
- Invented names: "InternalServerExceptionFilter" (filters-04), "getTestingModule()" (providers-04). Not credited as errors against rubric points.

## Derivation targets

Tags below threshold (`< 0.85`): **lifecycle, guards-interceptors** → feed into
`derived/nestjs.qwen__qwen4-35b-a3b.SKILL.md`.
