---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: dotnet
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on dotnet

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

Provenance: rereview; closed-book; isolated HOME, tools denied, hy4-flash tuning skills disabled; no tool executed.

Grading rule: a compound rubric point is awarded when its core concept is stated; withheld when the core is absent or only implied, or the answer states something false that contradicts it.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| dotnet-di-lifetimes-01 | hosting-di | 3 | 3 | 3 | 1.00 | full; side claim that ValidateOnBuild instantiates singletons eagerly is wrong |
| dotnet-di-captive-02 | hosting-di | 3 | 3 | 3 | 1.00 |  |
| dotnet-di-scope-in-singleton-03 | hosting-di | 2 | 2 | 2 | 1.00 |  |
| dotnet-di-keyed-04 | hosting-di | 2 | 2 | 2 | 1.00 |  |
| dotnet-config-precedence-01 | configuration-options | 3 | 3 | 3 | 1.00 |  |
| dotnet-config-options-interfaces-02 | configuration-options | 3 | 3 | 3 | 1.00 | full; named options omitted |
| dotnet-config-secrets-03 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-config-options-binding-04 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-order-01 | aspnetcore-pipeline | 3 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-use-vs-map-02 | aspnetcore-pipeline | 2 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-minimal-results-03 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 | full; side claim that an int return is a status code is wrong |
| dotnet-pipeline-filters-vs-middleware-04 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 |  |
| dotnet-efcore-context-lifetime-01 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-notracking-02 | efcore | 3 | 2 | 2 | 1.00 |  |
| dotnet-efcore-nplus1-03 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-savechanges-tx-04 | efcore | 2 | 3 | 3 | 1.00 |  |
| dotnet-gc-generations-loh-01 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-dispose-finalizer-02 | memory-gc | 3 | 3 | 3 | 1.00 |  |
| dotnet-gc-span-arraypool-03 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-struct-vs-class-04 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-defaults-01 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-sourcegen-02 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-vs-newtonsoft-03 | serialization | 2 | 2 | 2 | 1.00 | full; lists JsonDocument under Newtonsoft (it is STJ) |
| dotnet-json-options-reuse-04 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-socket-exhaustion-01 | resilience-http | 3 | 3 | 2 | 0.67 | never says one static/singleton HttpClient fixes exhaustion but ignores DNS changes |
| dotnet-http-typed-clients-02 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-lifetime-dns-03 | resilience-http | 2 | 2 | 1 | 0.50 | never says caching a factory client in a singleton pins its handler and defeats rotation |
| dotnet-http-resilience-04 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-templates-01 | logging-diagnostics | 3 | 2 | 2 | 1.00 |  |
| dotnet-log-levels-02 | logging-diagnostics | 2 | 2 | 2 | 1.00 | full; example names a non-existent EF category (`...EntityFrameworkCore.Hibernate`) |
| dotnet-log-highperf-03 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-scopes-otel-04 | logging-diagnostics | 1 | 2 | 2 | 1.00 |  |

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

Tags below threshold (`< 0.85`): **resilience-http** → `derived/dotnet.hy4-flash.SKILL.md`.
