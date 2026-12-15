---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: dotnet
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on dotnet

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| dotnet-di-lifetimes-01 | hosting-di | 3 | 3 | 3 | 1.00 |  |
| dotnet-di-captive-02 | hosting-di | 3 | 3 | 3 | 1.00 |  |
| dotnet-di-scope-in-singleton-03 | hosting-di | 2 | 2 | 2 | 1.00 |  |
| dotnet-di-keyed-04 | hosting-di | 2 | 2 | 2 | 1.00 | keyed API correct; the `IEnumerable<IKeyedServiceProvider>` aside is nonsense, not scored |
| dotnet-config-precedence-01 | configuration-options | 3 | 3 | 3 | 1.00 |  |
| dotnet-config-options-interfaces-02 | configuration-options | 3 | 3 | 3 | 1.00 |  |
| dotnet-config-secrets-03 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-config-options-binding-04 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-order-01 | aspnetcore-pipeline | 3 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-use-vs-map-02 | aspnetcore-pipeline | 2 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-minimal-results-03 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-filters-vs-middleware-04 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 |  |
| dotnet-efcore-context-lifetime-01 | efcore | 3 | 3 | 3 | 1.00 | separate instances for concurrent work stated; IDbContextFactory not named |
| dotnet-efcore-notracking-02 | efcore | 3 | 2 | 2 | 1.00 |  |
| dotnet-efcore-nplus1-03 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-savechanges-tx-04 | efcore | 2 | 3 | 3 | 1.00 |  |
| dotnet-gc-generations-loh-01 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-dispose-finalizer-02 | memory-gc | 3 | 3 | 3 | 1.00 |  |
| dotnet-gc-span-arraypool-03 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-struct-vs-class-04 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-defaults-01 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-sourcegen-02 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-vs-newtonsoft-03 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-options-reuse-04 | serialization | 2 | 2 | 2 | 1.00 | declared/runtime-type wording is muddled; reuse and opt-in attributes correct |
| dotnet-http-socket-exhaustion-01 | resilience-http | 3 | 3 | 2 | 0.67 | TIME_WAIT/port exhaustion and factory pooling/DNS rotation present; the single-static-HttpClient step (no exhaustion, stale DNS) is absent here (it appears only under dns-03) |
| dotnet-http-typed-clients-02 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-lifetime-dns-03 | resilience-http | 2 | 2 | 1 | 0.50 | PooledConnectionLifetime alternative correct; tells the static-HttpClient story and never says a factory client is bound to its handler, so holding one in a singleton defeats rotation - the "held too long" issue asked about |
| dotnet-http-resilience-04 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-templates-01 | logging-diagnostics | 3 | 2 | 2 | 1.00 |  |
| dotnet-log-levels-02 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-highperf-03 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-scopes-otel-04 | logging-diagnostics | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| hosting-di | 1.00 | 4 | ok | omit (strong) |
| configuration-options | 1.00 | 4 | ok | omit (strong) |
| aspnetcore-pipeline | 1.00 | 4 | ok | omit (strong) |
| efcore | 1.00 | 4 | ok | omit (strong) |
| memory-gc | 1.00 | 4 | ok | omit (strong) |
| serialization | 1.00 | 4 | ok | omit (strong) |
| resilience-http | 0.78 | 4 | ok | **derive** |
| logging-diagnostics | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 97.3%
```

## Derivation targets

Tags below threshold (`< 0.85`): **resilience-http** -> `derived/dotnet.muse-ember-1.1.SKILL.md`.

## Grader notes

Near-complete recall; both misses are on HttpClient handler lifetime and are omissions, not wrong claims.
