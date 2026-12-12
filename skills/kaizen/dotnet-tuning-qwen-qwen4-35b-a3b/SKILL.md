---
name: dotnet-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective .NET HttpClient guidance for qwen/qwen4-35b-a3b: the three
  HttpClient lifetimes and the flaw of each (including the static client's
  stale DNS), and why caching a factory-created client defeats handler rotation.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves
  to exactly `qwen/qwen4-35b-a3b` AND the repository is a .NET project
  (a `*.sln`, `global.json`, `*.csproj`, `*.vbproj`, or
  `Directory.Build.props` file — per meta.yaml detection). For any other
  model or non-.NET repo, do not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: dotnet
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---
# .NET corrections for qwen/qwen4-35b-a3b

<!-- kaizen:digest -->
**.NET HttpClient. State the full mechanism, not just "use the factory":**
1. A socket-exhaustion answer names three stages and the flaw of each: (a) `new HttpClient()` + dispose per request leaves sockets in TIME_WAIT and exhausts ports; (b) one shared `static`/singleton HttpClient fixes exhaustion but its pooled connections never re-resolve DNS, so it keeps hitting stale IPs after a failover; (c) IHttpClientFactory pools `HttpMessageHandler`s (no exhaustion) AND rotates them on `HandlerLifetime` (default 2 min) so DNS changes are picked up. Never skip stage (b) or the DNS half of (c).
2. An HttpClient stays bound to the handler it was created with. Caching a factory-created client (or a transient typed client) in a singleton or static field pins that handler, so it never sees rotation and goes stale on DNS like the static client. Say this in words whenever stale DNS or handler lifetime comes up; request a fresh client per use instead. Then give the alternative: a primary `SocketsHttpHandler` with `PooledConnectionLifetime`, optionally disabling factory rotation via `SetHandlerLifetime(Timeout.InfiniteTimeSpan)`. `HandlerLifetime` and `PooledConnectionLifetime` are separate settings.
3. For retries/timeouts/circuit breakers on .NET 8+, use `.AddStandardResilienceHandler()` (or `.AddResilienceHandler(...)`) from `Microsoft.Extensions.Http.Resilience` (Polly v8), chained onto `AddHttpClient`. Do not mix in Polly v7 names (`WaitAndRetryAsync`, `AddPolicyHandler`) for new code. Always flow a `CancellationToken` into the HTTP call.
<!-- /kaizen:digest -->
