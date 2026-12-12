---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: nestjs
stack_corpus_rev: 1
threshold: 0.85
variant: with-skill
---

# Scorecard (with-skill) - qwen/qwen4-35b-a3b on nestjs

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`, with derived skill `nestjs.qwen__qwen4-35b-a3b.SKILL.md` prepended. Closed-book. Every id appears once.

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
| nestjs-routing-04 | controllers-routing | 1 | 2 | 1 | 0.50 | status default 200 (POST is 201); async ok |
| nestjs-lifecycle-01 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-02 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-03 | lifecycle | 2 | 2 | 2 | 1.00 |  |
| nestjs-lifecycle-04 | lifecycle | 1 | 2 | 2 | 1.00 |  |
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
| nestjs-providers-03 | providers-async, modules | 2 | 2 | 2 | 1.00 |  |
| nestjs-providers-04 | providers-async, di | 2 | 3 | 3 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | note |
|---|--:|--:|---|---|
| modules | 1.00 | 5 | ok | omit |
| di | 1.00 | 7 | ok | omit |
| providers-async | 1.00 | 6 | ok | omit |
| controllers-routing | 0.94 | 4 | ok | omit |
| pipes-validation | 1.00 | 6 | ok | omit |
| lifecycle | 1.00 | 4 | ok | TARGET |
| guards-interceptors | 1.00 | 4 | ok | TARGET |
| exception-filters | 1.00 | 4 | ok | omit |

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | threshold | result |
|---|--:|--:|--:|---|
| lifecycle | 0.71 | 1.00 | 0.85 | PASS |
| guards-interceptors | 0.83 | 1.00 | 0.85 | PASS |
| stack score | 92.5% | 99.3% | - | - |

## Verdict

PASS: both target tags reach the threshold. Shutdown order (all three hooks), v11 reverse-order attribution, @UseGuards and next.handle()/Observable were all stated unhedged. Non-target tags unchanged except routing-04 (POST default status still wrong, same as baseline).
