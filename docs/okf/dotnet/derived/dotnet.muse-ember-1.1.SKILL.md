---
name: dotnet-tuning-muse-ember-1.1
description: Corrective .NET guidance for HttpClient lifetime, sockets and DNS. Loaded only in .NET repos when this exact model is active.
when_to_use: The active model's canonical id is exactly muse-ember-1.1 AND the repo uses .NET (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-.NET repos.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: dotnet
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.85
revalidate_when: model_version changes
---
# .NET tuning — muse-ember-1.1

<!-- kaizen:digest -->
## HttpClient lifetime (resilience)

When explaining or reviewing `HttpClient` creation, cover all the stages:

1. `new HttpClient()` per request, then disposed: sockets pile up in `TIME_WAIT` and ports run out.
2. One shared static `HttpClient` with default handler settings: no exhaustion, but pooled connections can live indefinitely, so **DNS changes are never picked up**.
3. `IHttpClientFactory`: pools handlers and rotates them on `HandlerLifetime` (default 2 minutes), solving both.

- A factory-created client is **bound to the handler it was given at creation**. Storing it (or a typed client) in a singleton or static field pins that handler, so rotation never reaches it and DNS goes stale again. Create clients per use, and do not capture typed clients in singletons. Changing `SetHandlerLifetime` does not help a client that is already held.
- For a long-lived client, set `SocketsHttpHandler.PooledConnectionLifetime` so connections are recycled (with the factory: configure it as the primary handler and set `SetHandlerLifetime(Timeout.InfiniteTimeSpan)`).
<!-- /kaizen:digest -->
