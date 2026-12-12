# dotnet knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: dotnet-di-lifetimes-01
  answer: |
    - **Transient**: A new instance is created every time the service is requested/resolved. Use for lightweight, stateless services.
    - **Scoped**: One instance per scope (in a web app, per request). The same instance is reused within that scope but a new one is created for each new scope. Use for services tied to a request/unit of work (e.g., DbContext).
    - **Singleton**: A single instance is created the first time it's resolved and reused for the entire application lifetime. Use for stateless, thread-safe shared services.

- id: dotnet-di-captive-02
  answer: |
    A captive dependency is when a service with a longer lifetime (e.g., singleton) depends on a service with a shorter lifetime (e.g., scoped or transient). Injecting a scoped service (like a DbContext) into a singleton "captures" it — the scoped service becomes effectively a singleton because the singleton lives forever, so the scoped instance is never released per-scope. This breaks isolation (shared state across requests), causes concurrency issues, and defeats the purpose of scoping. DI validation can detect this in development.

- id: dotnet-di-scope-in-singleton-03
  answer: |
    You must create a new scope for each iteration using `IServiceScopeFactory`. Inject `IServiceScopeFactory` into the singleton, then within each iteration call `CreateScope()`, resolve the scoped service from `scope.ServiceProvider`, use it, and let the scope dispose. Alternatively, for DbContext specifically, inject `IDbContextFactory<TContext>` and call `CreateDbContext()` per iteration. Never hold a single scoped instance across iterations.

- id: dotnet-di-keyed-04
  answer: |
    **Keyed services**, introduced in **.NET 8**. Register with `AddKeyedTransient`/`AddKeyedScoped`/`AddKeyedSingleton` using a key (string or object). Resolve with `GetKeyedService<T>(key)` or via `[FromKeyedServices("key")]` attribute on constructor parameters or minimal API parameters. This lets you register multiple implementations of the same interface and select one by key.

- id: dotnet-config-precedence-01
  answer: |
    In a typical ASP.NET Core host, configuration sources are added in order and later sources override earlier ones. The default order (lowest to highest precedence):
    1. appsettings.json
    2. appsettings.{Environment}.json
    3. User secrets (Development only)
    4. Environment variables
    5. Command-line arguments

    When the same key exists in multiple sources, the **last source added wins** (highest precedence). So command-line arguments override environment variables, which override user secrets, etc.

- id: dotnet-config-options-interfaces-02
  answer: |
    - **IOptions<T>**: Singleton. Reads config once at first resolution. Does NOT see config reloads. Can be injected into any service (singleton, scoped, transient).
    - **IOptionsSnapshot<T>**: Scoped. Re-reads config per scope (per request). Sees config reloads. Can only be injected into scoped/transient services, NOT singletons.
    - **IOptionsMonitor<T>**: Singleton. Caches values and receives change notifications. Sees config reloads via `ChangeToken`. Can be injected into any service.

- id: dotnet-config-secrets-03
  answer: |
    **Local development**: Use User Secrets (`dotnet user-secrets`), stored outside the project (in the user profile, e.g., `%APPDATA%\Microsoft\UserSecrets` on Windows or `~/.microsoft/usersecrets` on Linux/macOS). Never commit them to source control.

    **Production**: Use environment variables, Azure Key Vault, AWS Secrets Manager, or other secret management services. Never store secrets in appsettings.json or source control. Use a secrets provider or key vault integrated via configuration.

- id: dotnet-config-options-binding-04
  answer: |
    Bind using `services.Configure<TOptions>(configuration.GetSection("SectionName"))` or `builder.Services.Configure<TOptions>(config)`. Then inject `IOptions<TOptions>` (or Snapshot/Monitor).

    To fail fast on invalid options:
    - `builder.Services.AddOptions<TOptions>().Bind(configuration.GetSection("Section")).ValidateDataAnnotations()` — validates data annotations.
    - `.ValidateOnStart()` — validates at application startup.
    - Implement `IValidateOptions<TOptions>` and register it for custom validation.
    - Use `.Validate(options => ...)` for inline validation.

- id: dotnet-pipeline-order-01
  answer: |
    Middleware executes in the order it's added to the pipeline. Each middleware can perform work before and/or after calling `next`. `UseRouting` must come before `UseAuthentication` and `UseAuthorization` because routing determines which endpoint will handle the request, and authorization relies on endpoint metadata (e.g., `[Authorize]` attributes). `UseAuthentication` must come before `UseAuthorization` because authorization needs the authenticated user. Endpoints execute at the terminal point of the pipeline. Incorrect ordering (e.g., auth before routing) can cause authorization to fail or not apply endpoint-specific policies.

- id: dotnet-pipeline-use-vs-map-02
  answer: |
    - **Use**: Adds a middleware to the pipeline. It can call `next` to continue or short-circuit by not calling `next`.
    - **Run**: Adds a terminal middleware that does NOT call `next`. It's the end of the pipeline.
    - **Map**: Creates a branch in the pipeline that runs only if the request path matches a given prefix. After the branch completes, it rejoins the main pipeline.

    **Short-circuit** means a middleware returns a response without calling `next`, stopping the pipeline (e.g., returning 401 Unauthorized). This prevents subsequent middleware and endpoints from executing.

- id: dotnet-pipeline-minimal-results-03
  answer: |
    When a minimal API handler returns a raw object, it's serialized to JSON with a 200 status code by default. `Results` and `TypedResults` give you explicit control over:
    - Status codes (`Results.Ok()`, `Results.NotFound()`, `Results.Created()`, `Results.BadRequest()`, etc.)
    - Response headers and content type
    - `TypedResults` provides compile-time type safety, ensuring the return type matches the declared content type and status codes, catching errors at compile time rather than runtime.

- id: dotnet-pipeline-filters-vs-middleware-04
  answer: |
    **Endpoint filters** run after endpoint selection and have access to endpoint metadata (route values, endpoint name, display name, metadata). They can inspect/modify the request before the endpoint executes and the response after. They're ideal for endpoint-specific concerns (e.g., validation, caching, logging tied to the endpoint).

    **Middleware** runs before endpoint selection and applies globally. It can't easily access endpoint metadata.

    Filters can do things middleware can't: access endpoint metadata, run per-endpoint logic, and participate in the endpoint execution pipeline with more context. Middleware is better for cross-cutting concerns (logging, exception handling, CORS) that apply before routing.

- id: dotnet-efcore-context-lifetime-01
  answer: |
    DbContext should be **scoped** (one per request/unit of work) in web apps. It's not thread-safe and not safe for concurrent operations because it maintains internal state (change tracker, identity map, connection). Sharing a single instance across threads or concurrent async operations can cause race conditions, corrupted state, and exceptions. Each concurrent operation should have its own DbContext instance. For background services, create a scope per operation or use `IDbContextFactory<TContext>`.

- id: dotnet-efcore-notracking-02
  answer: |
    The **change tracker** monitors entities loaded by the context to detect changes (added, modified, deleted) so `SaveChanges` can generate efficient UPDATE/DELETE statements. It also tracks relationships and identity resolution.

    Use **AsNoTracking()** for read-only queries to improve performance. It disables tracking, so EF doesn't need to store change-tracking metadata, reducing memory usage and speeding up queries. Use it when you only read data and don't need to detect changes or update entities.

- id: dotnet-efcore-nplus1-03
  answer: |
    **Deferred execution**: An `IQueryable` builds up the query expression tree without executing it. The actual SQL is only generated and executed when you enumerate (e.g., `ToListAsync()`, `foreach`, `.Count()`).

    **N+1 problem**: You query a list of parent entities (1 query), then for each parent, access a related collection or navigation property, triggering a separate query per item (N queries). Total: 1 + N queries.

    **Fixes**:
    - Use `.Include()` to eager-load related data in the initial query.
    - Use projection (`.Select()`) to select only needed fields.
    - Use `.ThenInclude()` for nested includes.
    - Batch queries where possible.

- id: dotnet-efcore-savechanges-tx-04
  answer: |
    Yes, a single `SaveChangesAsync()` call is **transactional** by default. EF Core wraps all changes in a single transaction (if the provider supports it). If any operation fails, the entire save is rolled back.

    **Migrations** in EF Core define incremental changes to the database schema (create table, add column, etc.). They track schema evolution over time, allowing you to apply, revert, and synchronize the database schema with your model. Migrations are applied via `dotnet ef migrations add` and `dotnet ef database update`.

- id: dotnet-gc-generations-loh-01
  answer: |
    The **generational GC** divides objects into three generations (0, 1, 2) based on survival. Gen 0 holds short-lived objects; objects that survive a collection are promoted to Gen 1, then Gen 2. Older generations are collected less frequently, improving performance.

    The **Large Object Heap (LOH)** holds objects >= 85,000 bytes. Large, short-lived allocations are costly because:
    - LOH is not compacted by default (though .NET Core/5+ can compact it with GC settings), leading to fragmentation.
    - Large allocations are expensive to allocate and collect.
    - Frequent LOH allocations cause memory pressure and slower collections.

- id: dotnet-gc-dispose-finalizer-02
  answer: |
    **IDisposable/Dispose**: Deterministic cleanup. You explicitly call `Dispose()` to release resources (files, connections, handles). Use for managed resources that need prompt release.

    **Finalizer** (`~ClassName()` or `Finalize()`): Non-deterministic cleanup called by the GC when an object is unreachable. Use as a safety net for unmanaged resources, but it's slow and unpredictable. Avoid relying on finalizers for critical cleanup.

    **IAsyncDisposable**: Adds `DisposeAsync()` for async cleanup (e.g., closing network streams, awaiting I/O). Useful when disposal requires async operations.

- id: dotnet-gc-span-arraypool-03
  answer: |
    - **Span<T>**: A lightweight, stack-only struct that provides a view over a contiguous region of memory (array, string, stackalloc) without allocation. Avoids copying data.
    - **stackalloc**: Allocates memory on the stack (not the heap), avoiding GC pressure. Use for small, short-lived buffers.
    - **ArrayPool<T>**: Reuses arrays from a pool instead of allocating new ones. Avoids repeated heap allocations for large, frequently-used buffers. Rent and return arrays to reduce GC pressure.

- id: dotnet-gc-struct-vs-class-04
  answer: |
    - **Struct (value type)**: Allocated on the stack (or inline within another object). Copied by value. No heap allocation (unless boxed). Lighter weight.
    - **Class (reference type)**: Allocated on the heap. Reference semantics (variables hold references). Requires GC.

    **Boxing** is converting a value type (struct) to a reference type (object), which causes a heap allocation. This is costly and should be avoided (e.g., by using generics instead of object).

- id: dotnet-json-stj-defaults-01
  answer: |
    To get camelCase property names, set `JsonSerializerOptions.PropertyNamingPolicy = JsonNamingPolicy.CamelCase`.

    To override a single property's serialized name, use the `[JsonPropertyName("customName")]` attribute on the property.

- id: dotnet-json-sourcegen-02
  answer: |
    **System.Text.Json source generation** generates serialization code at compile time instead of using reflection at runtime. You define a `JsonSerializerContext` with `[JsonSerializable]` attributes.

    Benefits:
    - **Performance**: No reflection overhead; faster serialization.
    - **Trimming/AOT compatibility**: Works with Native AOT and trimming because it doesn't rely on runtime metadata that might be trimmed away.
    - **Smaller apps**: Reduces reflection-based code, improving AOT/trimming support.

- id: dotnet-json-stj-vs-newtonsoft-03
  answer: |
    **System.Text.Json**:
    - Faster, built-in, no extra dependency.
    - Better AOT/trimming support.
    - Less flexible in some areas (e.g., dynamic handling, custom converters can be harder).
    - Default in modern .NET.

    **Newtonsoft.Json**:
    - More mature, flexible, widely used.
    - Better support for dynamic types, complex custom converters, and some advanced scenarios.
    - Slower, extra dependency, less AOT-friendly.
    - Still maintained but not the default.

    Choose STJ for performance and modern .NET; Newtonsoft for flexibility or legacy compatibility.

- id: dotnet-json-options-reuse-04
  answer: |
    `JsonSerializerOptions` should be created once and reused because building options (resolving converters, metadata) is expensive. Reusing avoids repeated overhead.

    For **polymorphic serialization** (base/derived types), use `[JsonPolymorphic]` on the base class and `[JsonDerivedType(typeof(DerivedType), "typeName")]` on the base class to specify derived types. This lets STJ serialize/deserialize the correct derived type based on a discriminator.

- id: dotnet-http-socket-exhaustion-01
  answer: |
    Creating `new HttpClient()` per request creates a new `SocketsHttpHandler` each time. Each handler opens sockets that stay in `TIME_WAIT` state after closing, exhausting available ports/sockets under load.

    **IHttpClientFactory** solves this by managing handler lifetimes. It pools and reuses `HttpMessageHandler` instances, controls handler rotation (default ~2 minutes), and ensures sockets are properly disposed and reused, preventing exhaustion. It also integrates with DI and supports typed/named clients.

- id: dotnet-http-typed-clients-02
  answer: |
    - **Named clients**: Register multiple `HttpClient` instances with different names and configurations via `AddHttpClient("name")`. Resolve by name.
    - **Typed clients**: Register a class that takes `HttpClient` via constructor injection. The factory creates and configures the `HttpClient` for that class. Register with `AddHttpClient<MyClient>()`.

    **Prefer typed clients** because they:
    - Are testable (easy to mock).
    - Integrate cleanly with DI.
    - Provide type safety and cleaner code.
    - Avoid manual client management.

- id: dotnet-http-lifetime-dns-03
  answer: |
    `HttpClient` holds a `SocketsHttpHandler` that caches DNS resolution. If the handler lives too long, DNS changes (e.g., IP address change) aren't picked up, causing stale DNS.

    **IHttpClientFactory** rotates handlers periodically (default ~2 minutes), so new handlers get fresh DNS. 

    **SocketsHttpHandler** can be configured directly with `PooledConnectionLifetime` and `PooledConnectionIdleTimeout` to control connection pooling and DNS refresh. Setting a reasonable `PooledConnectionLifetime` ensures connections (and DNS) are refreshed, avoiding stale DNS without needing the factory.

- id: dotnet-http-resilience-04
  answer: |
    Use **Polly** (via `Microsoft.Extensions.Http.Resilience` or `Polly.Extensions`) to add resilience policies:
    - **Retries**: `WaitAndRetryAsync` or `RetryAsync`.
    - **Timeouts**: `TimeoutStrategy` or `TimeoutRejectedException`.
    - **Circuit breaker**: `CircuitBreakerAsync` to stop requests after failures.

    In modern .NET, use `AddStandardResilienceHandler()` or configure policies with `AddPolicyHandler`. 

    **Cancellation tokens**: Pass a `CancellationToken` to `SendAsync` to cancel requests. Combine with timeouts — if the token is cancelled or timeout expires, the request is aborted. Use `CancellationTokenSource` with timeouts for coordinated cancellation.

- id: dotnet-log-templates-01
  answer: |
    Use message templates (`"Order {OrderId} shipped"`) instead of string interpolation because:
    - **Lazy evaluation**: The string is only formatted if the log level is enabled. Interpolation always evaluates the string, even if logging is disabled.
    - **Structured logging**: Templates allow structured providers (e.g., Seq, Elasticsearch) to index and query log properties.
    - **Performance**: Avoids unnecessary string allocation and formatting when logging is off.

- id: dotnet-log-levels-02
  answer: |
    Log levels in order (lowest to highest):
    1. Trace
    2. Debug
    3. Information
    4. Warning
    5. Error
    6. Critical
    7. None

    Configure per-category filtering in `appsettings.json`:
    ```json
    {
      "Logging": {
        "LogLevel": {
          "Default": "Information",
          "Microsoft.EntityFrameworkCore": "Warning"
        }
      }
    }
    ```
    Or programmatically with `builder.Logging.AddFilter("Microsoft.EntityFrameworkCore", LogLevel.Warning)`.

- id: dotnet-log-highperf-03
  answer: |
    The **LoggerMessage source generator** (`[LoggerMessage]` attribute) generates high-performance logging methods at compile time. Instead of calling `logger.LogInformation(...)` directly (which involves boxing, delegate allocation, and reflection), the generator creates optimized static methods.

    Benefits:
    - Avoids boxing and allocations.
    - Faster on hot paths.
    - Compile-time checking.
    - Preferred for high-frequency logging where performance matters.

- id: dotnet-log-scopes-otel-04
  answer: |
    **Logging scopes** (`BeginScope`) add contextual information (e.g., request ID, user ID, correlation ID) to all logs within a scope. Useful for correlating logs across requests/services.

    **OpenTelemetry**: .NET integrates with OpenTelemetry for distributed tracing and metrics:
    - **Tracing**: Use `ActivitySource` and `Activity` to create spans, propagate context across services, and export traces to collectors/backends (Jaeger, Zipkin, etc.).
    - **Metrics**: Use `Meter` and instruments (Counter, Histogram) to collect metrics and export to Prometheus, OTLP, etc.
    - Configure via `builder.Services.AddOpenTelemetry()` or `AddOpenTelemetryTracing`/`AddOpenTelemetryMetrics`. Exporters send data to collectors for visualization and analysis.
```
