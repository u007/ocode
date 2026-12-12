---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: dotnet
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on dotnet

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark. Closed-book answers from
> `answers/qwen__qwen4-35b-a3b.md`.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| dotnet-di-lifetimes-01 | hosting-di | 3 | 3 | 3 | 1.00 |  |
| dotnet-di-captive-02 | hosting-di | 3 | 3 | 3 | 1.00 | scope validation credited for fix point |
| dotnet-di-scope-in-singleton-03 | hosting-di | 2 | 2 | 2 | 1.00 |  |
| dotnet-di-keyed-04 | hosting-di | 2 | 2 | 2 | 1.00 |  |
| dotnet-config-precedence-01 | configuration-options | 3 | 3 | 2 | 0.67 | missed ':' / '__' nested keys |
| dotnet-config-options-interfaces-02 | configuration-options | 3 | 3 | 3 | 1.00 | named options / CurrentValue not named |
| dotnet-config-secrets-03 | configuration-options | 2 | 2 | 2 | 1.00 | Development-only not stated |
| dotnet-config-options-binding-04 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-order-01 | aspnetcore-pipeline | 3 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-use-vs-map-02 | aspnetcore-pipeline | 2 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-minimal-results-03 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 | OpenAPI/testing benefit not named |
| dotnet-pipeline-filters-vs-middleware-04 | aspnetcore-pipeline | 2 | 2 | 1 | 0.50 | filter described by endpoint metadata, not bound arguments/result; claims middleware cannot see endpoint metadata |
| dotnet-efcore-context-lifetime-01 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-notracking-02 | efcore | 3 | 2 | 2 | 1.00 |  |
| dotnet-efcore-nplus1-03 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-savechanges-tx-04 | efcore | 2 | 3 | 2 | 0.67 | missed explicit transaction to span multiple SaveChanges |
| dotnet-gc-generations-loh-01 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-dispose-finalizer-02 | memory-gc | 3 | 3 | 2 | 0.67 | no SuppressFinalize / extra-GC-survival cost |
| dotnet-gc-span-arraypool-03 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-struct-vs-class-04 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-defaults-01 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-sourcegen-02 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-vs-newtonsoft-03 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-options-reuse-04 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-socket-exhaustion-01 | resilience-http | 3 | 3 | 2 | 0.67 | no static-HttpClient/DNS-flaw stage; factory DNS benefit implicit |
| dotnet-http-typed-clients-02 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-lifetime-dns-03 | resilience-http | 2 | 2 | 1 | 0.50 | never says caching a client in a singleton defeats handler rotation |
| dotnet-http-resilience-04 | resilience-http | 2 | 2 | 2 | 1.00 | mixes Polly v7 API names with v8 handler |
| dotnet-log-templates-01 | logging-diagnostics | 3 | 2 | 2 | 1.00 |  |
| dotnet-log-levels-02 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-highperf-03 | logging-diagnostics | 2 | 2 | 2 | 1.00 | claims LogInformation uses reflection |
| dotnet-log-scopes-otel-04 | logging-diagnostics | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| hosting-di | 1.00 | 4 | ok | omit (strong) |
| configuration-options | 0.90 | 4 | ok | omit (strong) |
| aspnetcore-pipeline | 0.89 | 4 | ok | omit (strong) |
| efcore | 0.94 | 4 | ok | omit (strong) |
| memory-gc | 0.89 | 4 | ok | omit (strong) |
| serialization | 1.00 | 4 | ok | omit (strong) |
| resilience-http | 0.78 | 4 | ok | **derive** |
| logging-diagnostics | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 68.33/74 = 92.3%
```

## Derivation targets

Tags below threshold (`< 0.85`): **resilience-http** → feed into
`derived/dotnet.qwen__qwen4-35b-a3b.SKILL.md`.
