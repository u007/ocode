- id: dotnet-di-lifetimes-01
  answer: |
    Transient: a new instance is created every time the service is resolved, even multiple times within the same request/scope.
    Scoped: one instance per DI scope. In ASP.NET Core the default scope is one HTTP request, so the same instance is reused within that request but a new one is created for the next request. Outside a request, a scope must be created explicitly (e.g. in a background service).
    Singleton: one instance for the lifetime of the application/root provider. Created once (lazily on first resolution or at startup depending on configuration) and shared by all scopes/requests.
- id: dotnet-di-captive-02
  answer: |
    A captive dependency occurs when a longer-lived service (singleton) depends on a shorter-lived service (scoped or transient). The singleton holds a reference to the first scoped/transient instance it receives forever.
    Injecting a scoped service into a singleton is a bug because that scoped instance was intended to live only for one request/scope and be disposed at its end. Captured by the singleton, it is never disposed correctly, is reused across all requests/threads — dangerous for non-thread-safe stateful services like DbContext — causes stale/cross-request data leakage, memory leaks, and disposed-object errors. If scope validation is enabled, resolving it also throws at startup/runtime.
- id: dotnet-di-scope-in-singleton-03
  answer: |
    Inject IServiceScopeFactory (or IServiceProvider) into the singleton, and on each iteration create a new scope: using var scope = scopeFactory.CreateScope(); then resolve the scoped service from scope.ServiceProvider, use it, and dispose the scope at iteration end (which disposes the DbContext). Never constructor-inject the scoped service directly into the singleton. The same pattern applies to scoped services resolved from a long-lived/transient parent.
- id: dotnet-di-keyed-04
  answer: |
    Keyed services, introduced in .NET 8 (Microsoft.Extensions.DependencyInjection). Register implementations with a key: services.AddKeyedScoped<IInterface, ImplA>("a"); services.AddKeyedScoped<IInterface, ImplB>("b"); keys can be string, enum, Type, int, etc.
    Consume by constructor-injecting [FromKeyedServices("a")] IInterface service, or injecting IEnumerable<IKeyedServiceProvider> / IServiceProvider and calling provider.GetKeyedService<IInterface>("a") / GetRequiredKeyedService<T>(key). Unkeyed registration remains separate.
- id: dotnet-config-precedence-01
  answer: |
    IConfiguration merges sources in order added; later sources override earlier ones for the same key (last wins). Typical WebApplication.CreateBuilder() order, lowest to highest precedence: appsettings.json, then appsettings.{Environment}.json, then user secrets (Development only), then environment variables, then command-line arguments.
    Loaded programmatically: sources added later win. Environment variables typically use __ as hierarchy separator (e.g. ConnectionStrings__Default). Keys are case-insensitive.
- id: dotnet-config-options-interfaces-02
  answer: |
    IOptions<T>: singleton-like, bound once at startup, cached. Does not see configuration reloads. Can be injected anywhere, including singletons.
    IOptionsSnapshot<T>: scoped. In ASP.NET Core, a new snapshot is created per request, so it sees reloads that occur between requests but is stable within a request. Cannot be injected into a singleton (scoped lifetime mismatch); only scoped/transient consumers.
    IOptionsMonitor<T>: singleton. Returns current value via .CurrentValue, sees reloads immediately/notification via OnChange callback. Can be injected anywhere including singletons. Use Monitor when a long-lived service must observe config changes.
- id: dotnet-config-secrets-03
  answer: |
    Local development: User Secrets (dotnet user-secrets init / set) — stored outside the project/repo, per-user/per-machine, loaded only in Development, not committed. Environment variables are also common.
    Never commit secrets to appsettings.json in source control.
    Production: inject secrets via environment variables, Azure Key Vault / AWS Secrets Manager / secret manager etc. through a configuration provider, CI/CD secret store, or orchestrator secrets — never in code or committed config files, and rotate them. The app reads them through IConfiguration identically.
- id: dotnet-config-options-binding-04
  answer: |
    Define a POCO options class, bind a section: builder.Services.Configure<MyOptions>(builder.Configuration.GetSection("MySection")); or in older style services.Configure<MyOptions>(configuration.GetSection(...)). Inject IOptions<MyOptions>.
    Fail fast: add data annotations ([Required], [Range], etc.) and call .ValidateDataAnnotations().ValidateOnStart() on the options registration (requires Microsoft.Extensions.Options.DataAnnotations / hosting validation); alternatively implement IValidateOptions<T>/ValidateOnStart in .NET 8+ OptionsBuilder. Invalid values then throw OptionsValidationException at startup instead of failing later per-request.
- id: dotnet-pipeline-order-01
  answer: |
    ASP.NET Core middleware compose an onion-like pipeline around the endpoint: request flows through each Use* in registration order, calling next(), down to the endpoint, then response flows back out in reverse. Code before next() runs on way in; code after next() runs on way out.
    Order matters because each middleware depends on state set by earlier ones. UseRouting selects the endpoint and populates HttpContext.Items/route values; UseAuthentication then reads identity and populates HttpContext.User; UseAuthorization inspects user + endpoint metadata (allow-anonymous, policies) to allow/deny. Therefore UseRouting must come before UseAuthentication/UseAuthorization, and UseAuthorization must come before endpoint execution (MapControllers/Map endpoints, which run the selected endpoint). Authentication before routing would not know endpoint metadata; authorization before authentication would have no user.
      Typical order: UseExceptionHandler/HttpsRedirection, UseStaticFiles, UseRouting, UseAuthentication, UseAuthorization, MapControllers/endpoints.
- id: dotnet-pipeline-use-vs-map-02
  answer: |
    Use(fn): registers middleware that can execute code before/after calling next delegate; if it does not call next, it short-circuits the rest of pipeline.
    Run(fn): registers a terminal middleware taking only HttpContext, no next — nothing after a Run executes for that branch/pipeline.
    Map(path, branch): registers a branch pipeline only if request path matches the given segment prefix; the branch is separate, and if matched the main pipeline after Map does not continue (MapUse/MapWhen variants differ).
    Short-circuiting means responding (or not calling next()) without invoking downstream middleware/endpoints — e.g. authentication rejection, static file hit, caching.
- id: dotnet-pipeline-minimal-results-03
  answer: |
    In minimal APIs the runtime inspects the handler return value. Plain objects are serialized as JSON with 200 OK (unless void => 200/204). Returning IResult/Results objects controls status/headers/body explicitly.
    Results.* helpers (Ok, NotFound, BadRequest, Problem, Created, NoContent, etc.) and TypedResults.* give strongly-typed IResult<T...> implementations. Benefits over raw objects: explicit status codes, headers/location for Created, problem details, streamed/file/redirect results, and crucially for TypedResults, compile-time typed return for OpenAPI metadata, better endpoint metadata/discoverability, and type-safe handling; raw object return defaults mostly to 200 JSON.
- id: dotnet-pipeline-filters-vs-middleware-04
  answer: |
    Middleware: global, runs for every request before routing/endpoint selection (depending on placement), works on HttpContext directly, good for cross-cutting concerns applying to all endpoints: exception handling, logging, compression, authentication, correlation IDs.
    Endpoint filters (minimal APIs) / action filters (MVC): run only for endpoints/actions that have them, have access to endpoint-specific metadata, arguments, and result. A filter can inspect/short-circuit arguments, modify the result after invocation, handle endpoint-specific validation/auth/logging, wrap endpoint delegate and access typed arguments/result — middleware cannot easily access bound action arguments or action result object. Filters can also be scoped per-endpoint/group/controller/action. Use middleware for global transport concerns, filters for endpoint-aware logic.
- id: dotnet-efcore-context-lifetime-01
  answer: |
    Correct lifetime is scoped — one DbContext per request/unit-of-work (AddDbContext registers scoped by default). It is also commonly manually scoped per operation in background services.
    A DbContext is not thread-safe: it maintains a change tracker, identity map, and internal state, and its operations assume sequential, non-concurrent use. Concurrent async operations on the same instance can corrupt tracker state, throw InvalidOperationException ("A second operation was started on this context instance before a previous operation completed"), and produce inconsistent data. Use separate context instances per concurrent operation.
- id: dotnet-efcore-notracking-02
  answer: |
    EF Core change tracker detects changes to tracked entities by snapshot comparison, maintains identity map, and determines what to write on SaveChanges. Tracked entities returned from queries are monitored.
    AsNoTracking() disables tracking for that query: entities are not placed in ChangeTracker, no snapshot change detection, no identity resolution. Use it for read-only queries — improves performance/memory, avoids overhead, prevents accidental persistence of modifications, and is appropriate for display/reporting queries where you will not call SaveChanges on those entities.
- id: dotnet-efcore-nplus1-03
  answer: |
    IQueryable<T> is deferred: composing Where/Select/OrderBy etc. builds an expression tree and does not hit the database until execution — enumeration, ToList/ToListAsync, First, Count, materialization.
    ToListAsync() executes the query and materializes results to a List in memory.
    N+1: loading a collection/navigation property lazily or in a loop per parent issues 1 query for parents + N queries for each child's related data (or per-item queries in a loop). Fix by eager loading with Include/ThenInclude, or better a projection Select(...) into DTOs that joins in a single SQL query, and avoiding per-item queries / lazy loading in loops.
- id: dotnet-efcore-savechanges-tx-04
  answer: |
    Yes — a single SaveChanges/SaveChangesAsync call is transactional by default: EF Core wraps all changes in one database transaction; if any part fails, all are rolled back, and on success they commit atomically. Multiple SaveChanges calls are separate transactions unless an explicit transaction (context.Database.BeginTransactionAsync) spans them.
    A migration is a versioned code-first schema change: a snapshot of the model plus Up/Down methods generating SQL DDL to evolve the database schema incrementally from one model version to the next, applied via Update-Database/ migrations bundle so schema history is reproducible across environments.
- id: dotnet-gc-generations-loh-01
  answer: |
    Generational GC assumes most objects die young. Gen 0: short-lived small objects, collected frequently and cheaply. Survivors promote to gen 1, then gen 2 for long-lived objects; gen 2/expensive/full collections rarer because many collections stop at gen 0/1.
    Large Object Heap (LOH, >= ~85,000 bytes): large objects allocated on a separate heap, collected only with gen 2, not compacted by default (creates fragmentation, can survive long), pinned sometimes.
    Large, short-lived allocations are costly because they bypass cheap gen 0 collection, sit on LOH, force gen 2 collections, can cause fragmentation and pinning/compaction pauses, and increase memory pressure — even though they die quickly.
- id: dotnet-gc-dispose-finalizer-02
  answer: |
    IDisposable/Dispose: deterministic, explicit cleanup of managed and unmanaged resources (streams, handles, sockets, DbContexts) as soon as done — call Dispose (using/await using), release promptly, do not rely on GC timing.
    Finalizer (~Class): non-deterministic last-resort cleanup by GC for unmanaged resources if Dispose was forgotten; runs at unknown time on finalizer thread, objects survive an extra GC cycle, can cause resurrection problems, inhibits optimization. Implement only for types directly owning unmanaged resources, as safety net; classes holding them should rely on Dispose of that owner.
    IAsyncDisposable (DisposeAsync): async cleanup for resources needing await (e.g. async flush/close), used via await using; complements sync Dispose.
- id: dotnet-gc-span-arraypool-03
  answer: |
    Span<T>: stack/region view over contiguous memory (array segment, stackalloc buffer) without allocation or bounds-checked copy; allows slicing/parsing without allocating substrings/arrays.
    stackalloc: allocates a buffer on the stack (via Span<T>), freed automatically when method returns, zero heap allocation — good for small temporary buffers.
    ArrayPool<T>.Shared.Return/Rent: pools and reuses arrays instead of allocating new large arrays each time, reducing GC pressure for frequent temporary buffers (must return them/clear sensitive data; pooled array is dirty).
- id: dotnet-gc-struct-vs-class-04
  answer: |
    Class (reference type): allocated on heap (gen-managed), variable holds reference; assignment copies reference, mutation affects same object, allocation incurs GC cost, polymorphism/null possible.
    Struct (value type): allocated inline where variable lives — on stack for locals, or inline inside containing object/array on heap; assignment copies all fields (value semantics), no separate heap allocation or GC tracking per instance (no gen promotion), non-nullable, typically immutable/small.
    Boxing: converting a value type to object/interface reference type forces heap allocation wrapping the value (e.g. object o = 42;), also loses value semantics/equality — avoid for GC/performance; generic collections/code avoid boxing.
- id: dotnet-json-stj-defaults-01
  answer: |
    System.Text.Json: use JsonSerializerOptions { PropertyNamingPolicy = JsonNamingPolicy.CamelCase } (default Web defaults use camelCase). In ASP.NET Core apps, JsonOptions respects web defaults.
    Override single property: [JsonPropertyName("exact_name")] on the property, or JsonPropertyOrder etc.; in source-gen/contracts via JsonObjectInfo customization. Note deserialization matching is case-insensitive if PropertyNameCaseInsensitive = true.
- id: dotnet-json-sourcegen-02
  answer: |
    Source generation: a compile-time Roslyn generator analyzes types marked with [JsonSerializable(typeof(T))] in a JsonSerializerContext partial class and generates serialization metadata (polymorphic contracts, property lists) at build time, avoiding reflection.
    Benefits: faster startup/serialization (no reflection discovery/invoke), lower allocations, AOT/trim friendly — generated code is normal C#, not removed by trimmer and does not need reflection which trimming/Native AOT typically disables. Register context via options.TypeInfoResolver = MyContext.Default.
- id: dotnet-json-stj-vs-newtonsoft-03
  answer: |
    System.Text.Json: built into modern .NET, fast/streaming Utf8JsonReader/Writer, span-based, AOT/trim friendly with source gen, lower allocations; but historically fewer features: no built-in handling for some cycles/dynamic/less flexible converters, stricter defaults, some missing features (e.g. XML docs in older versions, more limited polymorphism customization, no JObject dynamic querying by default).
    Newtonsoft.Json (Json.NET): mature, extensive features — flexible converters, JObject/JArray DOM, handling of circular references, polymorphism settings, lenient parsing, rich extensibility; costs extra dependency, slower/reflection-based (trim/AOT issues), larger. Many migrations need STJ for performance/trimming or accept Newtonsoft for compatibility/feature richness.
- id: dotnet-json-options-reuse-04
  answer: |
    JsonSerializerOptions must be reused because first use builds/caches contract metadata and converter/reflection caches internally; creating per-call throws away work, harms performance, increases allocations, and in some paths options are effectively immutable after first serialization. Use a static/shared instance or DI singleton.
    Polymorphic serialization: STJ by default serializes runtime declared type's properties; for base/derived, register derived types: configuration via [JsonPolymorphic(TypeDiscriminatorPropertyName=...)]+[JsonDerivedType(typeof(Derived), "derived")] on base, or source-gen context with derived types, or custom JsonConverter<int>. By default it writes discriminator "$type" style per configuration and deserialization instantiates correct derived type based on it.
- id: dotnet-http-socket-exhaustion-01
  answer: |
    new HttpClient() per request creates a new HttpMessageHandler/socket connection pool each time. Sockets in TIME_WAIT cannot be reused for a while; under load many disposed clients exhaust ephemeral ports -> SocketException ("cannot assign requested address"). Also overhead.
    IHttpClientFactory solves it: manages and pools HttpMessageHandler instances internally with a default 2-min handler lifetime, creates cheap HttpClient instances sharing pooled handlers/connections, handles DNS refresh on handler rotation, and supports named/typed clients, middleware handlers, DI integration.
- id: dotnet-http-typed-clients-02
  answer: |
    Named clients: clientFactory.CreateClient("name") with per-name configuration (base address, headers, handlers) registered via AddHttpClient("name", ...).
    Typed clients (preferred): a user class wrapping HttpClient, registered AddHttpClient<IFooClient, FooClient>(...); HttpClient is injected into its constructor by factory. Advantages over named: strongly-typed API, DI-friendly, discoverable for handlers/logging/resilience, unit-testable/mocking, encapsulated endpoint logic, no string literals scattered in code.
- id: dotnet-http-lifetime-dns-03
  answer: |
    Factory-created clients share pooled handlers. If a handler (and its connection pool / DNS cache) lives forever (e.g. static HttpClient with default Infinite handler lifetime), it never re-resolves DNS, so a changed host IP / load balancer continues to stale IPs and fails.
    IHttpClientFactory rotates handlers after ~2 minutes (handlerLifetime), so new DNS resolution occurs while clients remain cheap. SocketsHttpHandler alternative: configure its PooledConnectionLifetime (e.g. 2 minutes) to expire pooled connections and force DNS re-resolution, without necessarily using factory handler rotation — often combined via factory ConfigurePrimaryHttpMessageHandler.
- id: dotnet-http-resilience-04
  answer: |
    Modern .NET (Microsoft.Extensions.Http.Resilience, .NET 8+ / Polly v8): AddHttpClient(...).AddStandardResilienceHandler() adds retry (with backoff/jitter), circuit breaker, timeout (attempt + total), and rate limiting via resilience pipeline; or compose .AddRetry(), .AddCircuitBreaker(), .AddTimeout() individually, or AddResilienceHandler pipeline. Extensions in Microsoft.Extensions.Resilience.
    Cancellation: pass CancellationToken to GetAsync/SendAsync etc. from caller/HttpContext.RequestAborted/endpoint token; it stops waiting, aborts attempt, propagates through retry/timeout handling. Timeouts synthesize cancellation; caller cancellation should win and not be treated as retryable timeout. Don't reuse tokens across retries incorrectly; create linked tokens per attempt (handled by resilience handler).
- id: dotnet-log-templates-01
  answer: |
    Structured logging: "Order {OrderId} shipped" with orderId argument keeps message template separate from values. Logging providers can capture OrderId as structured property (query/index/search by field, no string parsing), preserve types, avoid formatting cost when level disabled (values not rendered), and enable filtering/templating standards. String interpolation/e.g. $"Order {id}" eagerly builds a string, loses structured property, forces formatting/allocation even if log filtered out, and makes querying harder.
- id: dotnet-log-levels-02
  answer: |
    Levels low to high severity: Trace, Debug, Information, Warning, Error, Critical, None.
    Per-category filtering: configured in appsettings "Logging": { "LogLevel": { "Default": "Information", "Microsoft.EntityFrameworkCore": "Warning", "Microsoft.EntityFrameworkCore.Database.Command": "Warning" }, ... } or via builder.Logging.AddFilter(category prefix, level) / SetMinimumLevel. Category is usually type full name / namespace; longest matching prefix wins, allowing quieting EF Core while keeping application Information.
- id: dotnet-log-highperf-03
  answer: |
    LoggerMessage source generator: annotate a partial method/class with [LoggerMessage(Level, EventId, Message template)] e.g. partial void LogOrder(ILogger logger, int orderId). Generator emits strongly-typed, allocation-minimized logging code with cached delegates/formatters, avoiding boxing/params arrays, template parsing per call, and unnecessary allocations when level disabled (IsEnabled check).
    Preferred on hot paths over logger.LogInformation(...): direct calls allocate object[] args, box value types, parse template, and format even when filtered out. Generated code is fast, low-alloc, compile-time checked.
- id: dotnet-log-scopes-otel-04
  answer: |
    BeginScope (logger.BeginScope(state/object or FormattableString/KVPs)): attaches contextual state to all log messages within that async/logical scope (e.g. correlation/request ID, tenant, order ID once), automatically included by providers without passing per-log. Scopes use AsyncLocal, nest, dispose at scope end.
    OpenTelemetry in .NET: System.Diagnostics.ActivitySource/Activity for distributed tracing (spans/traces propagated via W3C traceparent/tracestate), Meter/Instrument for metrics (counters/histograms/gauges), and ILogger integration for logs. Aspire/OpenTelemetry instrumentation libraries auto-instrument ASP.NET Core, HttpClient, EF Core etc.; exporters (OTLP, Jaeger, Prometheus, Azure Monitor) ship traces/metrics/logs to backends. TracerProvider/MeterProvider configured in DI (AddOpenTelemetry().WithTracing(...).WithMetrics(...)).
