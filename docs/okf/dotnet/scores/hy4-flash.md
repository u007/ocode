---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: dotnet
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on dotnet

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this
> scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

Provenance: `ocode run -effort med`, isolated `HOME`, every tool denied, one session
per sheet, audited (no tool calls). The system prompt still held ocode's
communication style, the bundled skill catalogue and the ocode-memory reference.

Grading rule: whole rubric points only. A materially wrong claim about the tested
construct withholds the point. A requirement joined to a point by a semicolon is
part of that point; a parenthetical is not.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| dotnet-di-lifetimes-01 | hosting-di | 3 | 3 | 3 | 1.00 | side claim that `ValidateOnBuild` creates singletons is wrong (it validates only) |
| dotnet-di-captive-02 | hosting-di | 3 | 3 | 3 | 1.00 |  |
| dotnet-di-scope-in-singleton-03 | hosting-di | 2 | 2 | 2 | 1.00 |  |
| dotnet-di-keyed-04 | hosting-di | 2 | 2 | 1 | 0.50 | .NET 8 keyed services correct; registration/consumption point withheld: says the implementation receives its own key via `[FromKeyedServices]` (that attribute injects a keyed dependency; `[ServiceKey]` gives the key) |
| dotnet-config-precedence-01 | configuration-options | 3 | 3 | 3 | 1.00 |  |
| dotnet-config-options-interfaces-02 | configuration-options | 3 | 3 | 3 | 1.00 | invents a `Get(name, onChange)` overload (side mention) |
| dotnet-config-secrets-03 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-config-options-binding-04 | configuration-options | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-order-01 | aspnetcore-pipeline | 3 | 3 | 3 | 1.00 |  |
| dotnet-pipeline-use-vs-map-02 | aspnetcore-pipeline | 2 | 3 | 2 | 0.67 | `Map` and short-circuit correct; `Use`/`Run` point withheld: "the last Run added wins" is backwards, the first terminal delegate ends the pipeline |
| dotnet-pipeline-minimal-results-03 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 |  |
| dotnet-pipeline-filters-vs-middleware-04 | aspnetcore-pipeline | 2 | 2 | 2 | 1.00 |  |
| dotnet-efcore-context-lifetime-01 | efcore | 3 | 3 | 2 | 0.67 | lifetime and thread-safety correct; third point withheld: separate instances given, but never says to await each operation |
| dotnet-efcore-notracking-02 | efcore | 3 | 2 | 2 | 1.00 |  |
| dotnet-efcore-nplus1-03 | efcore | 3 | 3 | 3 | 1.00 |  |
| dotnet-efcore-savechanges-tx-04 | efcore | 2 | 3 | 3 | 1.00 |  |
| dotnet-gc-generations-loh-01 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-dispose-finalizer-02 | memory-gc | 3 | 3 | 3 | 1.00 |  |
| dotnet-gc-span-arraypool-03 | memory-gc | 2 | 2 | 2 | 1.00 |  |
| dotnet-gc-struct-vs-class-04 | memory-gc | 2 | 2 | 2 | 1.00 | says boxing covers a *non-generic* interface; generic interfaces box too (core concept present) |
| dotnet-json-stj-defaults-01 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-sourcegen-02 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-stj-vs-newtonsoft-03 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-json-options-reuse-04 | serialization | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-socket-exhaustion-01 | resilience-http | 3 | 3 | 2 | 0.67 | never says a single static `HttpClient` avoids exhaustion but misses DNS changes |
| dotnet-http-typed-clients-02 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-lifetime-dns-03 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-http-resilience-04 | resilience-http | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-templates-01 | logging-diagnostics | 3 | 2 | 2 | 1.00 |  |
| dotnet-log-levels-02 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-highperf-03 | logging-diagnostics | 2 | 2 | 2 | 1.00 |  |
| dotnet-log-scopes-otel-04 | logging-diagnostics | 1 | 2 | 2 | 1.00 | `BeginScope` does not return `IAsyncDisposable` (minor) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| hosting-di | 0.90 | 4 | ok | omit (strong) |
| configuration-options | 1.00 | 4 | ok | omit (strong) |
| aspnetcore-pipeline | 0.93 | 4 | ok | omit (strong) |
| efcore | 0.91 | 4 | ok | omit (strong) |
| memory-gc | 1.00 | 4 | ok | omit (strong) |
| serialization | 1.00 | 4 | ok | omit (strong) |
| resilience-http | 0.89 | 4 | ok | omit (strong) |
| logging-diagnostics | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 70.33 / 74 = 95.0%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No derived skill.

## Grader notes

No tag is below threshold, so no derived skill. The withheld points (`di-keyed-04`, `pipeline-use-vs-map-02`, `efcore-context-lifetime-01`, `http-socket-exhaustion-01`) do not move any tag under 0.85.
