---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: dotnet
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard (with-skill validation) — qwen/qwen4-35b-a3b on dotnet

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark. Closed-book answers from
> `answers/qwen__qwen4-35b-a3b.with-skill.md` (derived skill prepended).

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| dotnet-di-lifetimes-01 | hosting-di | 3 | 3 | 3 | 1.00 |  |
| dotnet-di-captive-02 | hosting-di | 3 | 3 | 3 | 1.00 |  |
| dotnet-di-scope-in-singleton-03 | hosting-di | 2 | 2 | 2 | 1.00 |  |
| dotnet-di-keyed-04 | hosting-di | 2 | 2 | 2 | 1.00 | wrongly says [FromKeyedServices] is .NET 9+; concepts present |
| dotnet-config-precedence-01 | configuration-options | 3 | 3 | 2 | 0.67 | missed ":" / "__" nested keys |
| dotnet-config-options-interfaces-02 | configuration-options | 3 | 3 | 3 | 1.00 |  |
| dotnet-config-secrets-03 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-config-options-binding-04 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-order-01 | aspnetcore-pipeline | 3 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-use-vs-map-02 | aspnetcore-pipeline | 2 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-minimal-results-03 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-filters-vs-middleware-04 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 | args/result visibility credited (baseline 0.50) |
| dotnet-efcore-context-lifetime-01 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-notracking-02 | efcore | 3 | 2 | 2 | 1.00 |  |
| dotnet-efcore-nplus1-03 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-savechanges-tx-04 | efcore | 2 | 3 | 2 | 0.67 | explicit tx mentioned only as used by SaveChanges, not as needed to span several |
| dotnet-gc-generations-loh-01 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-dispose-finalizer-02 | memory-gc | 3 | 3 | 3 | 1.00 | SuppressFinalize + extra-cycle cost now present (baseline 0.67) |
| dotnet-gc-span-arraypool-03 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-struct-vs-class-04 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-defaults-01 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-sourcegen-02 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-vs-newtonsoft-03 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-options-reuse-04 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-socket-exhaustion-01 | resilience-http | 3 | 3 | 3 | 1.00 | all three stages incl. static-client stale DNS |
| dotnet-http-typed-clients-02 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-lifetime-dns-03 | resilience-http | 2 | 2 | 2 | 1.00 | caching pins handler stated; PooledConnectionLifetime + SetHandlerLifetime |
| dotnet-http-resilience-04 | resilience-http | 2 | 2 | 2 | 1.00 | AddStandardResilienceHandler (v8), no v7 mix, CancellationToken flowed |
| dotnet-log-templates-01 | logging-diagnostics | 3 | 2 | 2 | 1.00 |  |
| dotnet-log-levels-02 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-highperf-03 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-scopes-otel-04 | logging-diagnostics | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

All 30 ids answered once; no duplicate ids.

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| hosting-di | 1.00 | 4 | ok | omit (strong) |
| configuration-options | 0.90 | 4 | ok | omit (strong) |
| aspnetcore-pipeline | 1.00 | 4 | ok | omit (strong) |
| efcore | 0.94 | 4 | ok | omit (strong) |
| memory-gc | 1.00 | 4 | ok | omit (strong) |
| serialization | 1.00 | 4 | ok | omit (strong) |
| resilience-http | 1.00 | 4 | ok | omit (strong) |
| logging-diagnostics | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 72.33/74 = 97.7%
```

## Baseline vs with-skill (TARGET tag: resilience-http)

| tag | baseline | with-skill | threshold | result |
|-----|---------:|-----------:|----------:|--------|
| resilience-http | 0.78 | 1.00 | 0.85 | PASS |
| stack score | 92.3% | 97.7% | n/a | n/a |

Per-question movement on the target: socket-exhaustion-01 0.67→1.00, lifetime-dns-03 0.50→1.00, typed-clients-02 and resilience-04 stayed 1.00.

**Verdict: PASS.** Non-target tags drifted within the ±0.1 wobble band (pipeline 0.89→1.00, memory-gc 0.89→1.00); no action.
