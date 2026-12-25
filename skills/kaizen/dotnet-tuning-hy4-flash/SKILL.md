---
name: dotnet-tuning-hy4-flash
description: Corrective .NET guidance for HttpClient lifetime and DNS. Loaded only in .NET repos when this exact model is active.
when_to_use: The active model's canonical id is exactly hy4-flash AND the repo uses .NET (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-.NET repos.
tuned_for: hy4-flash
tuned_version: "4"
stack: dotnet
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes
---
# .NET tuning — hy4-flash

<!-- kaizen:digest -->
## HttpClient: lifetime and DNS

- Explaining socket exhaustion, cover all three: (1) `new HttpClient()` + dispose per request leaves sockets in TIME_WAIT and exhausts ports; (2) one `static`/singleton `HttpClient` fixes exhaustion but, by default, keeps its pooled connections and never picks up DNS changes; (3) `IHttpClientFactory` pools handlers AND rotates them, fixing both.
- A factory-created client stays bound to the handler it was created with. Caching it (or a typed client, which is transient) in a singleton or static field pins that handler, so rotation never reaches it. Say this whenever stale DNS or `HandlerLifetime` comes up; get a fresh client per use.
- Alternative for long-lived clients: `SocketsHttpHandler.PooledConnectionLifetime`.
<!-- /kaizen:digest -->
