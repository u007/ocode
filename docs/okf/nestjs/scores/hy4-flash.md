---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: nestjs
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on nestjs

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Closed-book (Rule 0): `ocode run -effort med`, isolated HOME, every tool denied, one
session per sheet, audited (no tool calls); system prompt still held ocode's
communication style, bundled skill catalogue and ocode-memory reference. Answers:
`../answers/hy4-flash.md`. Graded by a separate agent that produced no answers.

Grading rule: a rubric point is awarded when its core concept is present (a missing
half of a compound point is noted). A materially false claim answering part of what
the question asks withholds the point it contradicts, or half a point when no rubric
point covers it. Other errors are noted only.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nestjs-modules-01 | modules | 3 | 3 | 3 | 1.00 |  |
| nestjs-modules-02 | modules, di | 3 | 3 | 3 | 1.00 |  |
| nestjs-modules-03 | modules, providers-async | 2 | 3 | 3 | 1.00 |  |
| nestjs-modules-04 | modules | 1 | 2 | 2 | 1.00 |  |
| nestjs-di-01 | di | 3 | 3 | 3 | 1.00 |  |
| nestjs-di-02 | di, providers-async | 2 | 2 | 2 | 1.00 |  |
| nestjs-di-03 | di | 3 | 3 | 3 | 1.00 | aside: "one instance per module/app" for singleton |
| nestjs-di-04 | di | 3 | 3 | 3 | 1.00 |  |
| nestjs-routing-01 | controllers-routing | 3 | 3 | 3 | 1.00 |  |
| nestjs-routing-02 | controllers-routing | 2 | 2 | 2 | 1.00 | overstates: bare `*` "no longer accepted" (v11 converts it with a warning) |
| nestjs-routing-03 | controllers-routing, pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-routing-04 | controllers-routing | 1 | 2 | 1 | 0.50 | 200/201 and async handling correct; invents `@HttpStatus()` as an alias of `@HttpCode`. First point withheld |
| nestjs-lifecycle-01 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-02 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-03 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-04 | lifecycle | 1 | 2 | 1 | 0.50 | await half correct; says `NestFactory.create` also implicitly runs `app.init()`, which it does not. Trigger point withheld |
| nestjs-validation-01 | pipes-validation | 3 | 3 | 3 | 1.00 | aside: implies instances are returned without `transform: true` |
| nestjs-validation-02 | pipes-validation | 2 | 2 | 1 | 0.50 | says `forbidNonWhitelisted` implies whitelisting; without `whitelist: true` it does nothing (checked against class-validator 0.14). Second point withheld |
| nestjs-validation-03 | pipes-validation | 2 | 2 | 2 | 1.00 | (judgment) both points present; muddled hedge about needing implicit conversion enabled |
| nestjs-validation-04 | pipes-validation | 2 | 2 | 2 | 1.00 |  |
| nestjs-guards-01 | guards-interceptors | 3 | 3 | 2 | 0.67 | `CanActivate`, 403 and authz use present; `@UseGuards` never named |
| nestjs-guards-02 | guards-interceptors, pipes-validation | 3 | 3 | 3 | 1.00 |  |
| nestjs-guards-03 | guards-interceptors | 2 | 3 | 3 | 1.00 | (judgment) before/after handler and RxJS operators on the returned Observable present; `next.handle()` not named |
| nestjs-guards-04 | guards-interceptors, di | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-01 | exception-filters | 2 | 2 | 2 | 1.00 |  |
| nestjs-filters-02 | exception-filters | 2 | 3 | 2 | 0.67 | invents an `AsyncExceptionFilter` interface (interface point withheld); `@UseFilters` also not named |
| nestjs-filters-03 | exception-filters | 2 | 2 | 2 | 1.00 | aside: `APP_FILTER` imports from `@nestjs/core`, not `@nestjs/common` |
| nestjs-filters-04 | exception-filters | 1 | 2 | 2 | 1.00 |  |
| nestjs-providers-01 | providers-async | 2 | 2 | 2 | 1.00 |  |
| nestjs-providers-02 | providers-async | 2 | 3 | 3 | 1.00 |  |
| nestjs-providers-03 | providers-async, modules | 2 | 2 | 2 | 1.00 |  |
| nestjs-providers-04 | providers-async, di | 2 | 3 | 3 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| modules | 1.000 | 5 | ok | omit |
| di | 1.000 | 7 | ok | omit |
| controllers-routing | 0.938 | 4 | ok | omit |
| lifecycle | 0.929 | 4 | ok | omit |
| pipes-validation | 0.929 | 6 | ok | omit |
| guards-interceptors | 0.900 | 4 | ok | omit |
| exception-filters | 0.905 | 4 | ok | omit |
| providers-async | 1.000 | 6 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 65.33 / 69 = 94.7%
```

## Judgment calls near the threshold

- `guards-interceptors` 0.900 passes. Scoring `guards-03` 2/3 for the missing `next.handle()` gives 0.833.
- `exception-filters` 0.905 passes. Also withholding the response/bind point of `filters-02` for the missing `@UseFilters` (1/3) gives 0.810. Awarded because response access is that point's core, as in several earlier cards; `guards-01` differs in that attaching and authz share its point and attachment is how a guard takes effect.
- `controllers-routing` 0.938 passes. Withholding the wildcard point of `routing-02` for "no longer accepted" gives 0.813. Awarded because it overstates the change without contradicting it.

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No derived skill.
