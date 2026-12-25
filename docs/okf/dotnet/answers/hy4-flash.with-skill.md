- id: dotnet-di-lifetimes-01
  answer: |-
    Transient: a new instance is created on every resolution (including multiple injections within the same scope).
    Scoped: one instance per scope — in ASP.NET Core, one per HTTP request; in other apps, per explicitly created IServiceScope — shared by all services resolved from that scope.
    Singleton: one instance per service provider (root container), created once and shared for the lifetime of the application.
    Key caveat: a singleton resolved from the root provider cannot depend on a scoped service without capturing it; enable ValidateScopes/ValidateOnBuild to catch such lifetime violations at startup.
- id: dotnet-di-captive-02
  answer: |-
    A captive dependency is a longer-lived service holding onto a shorter-lived service. Injecting a scoped service (e.g. DbContext) into a singleton makes the DI container resolve the scoped service once from the root provider and keep it alive for the entire app lifetime — effectively promoting it to singleton.
    Consequences: the DbContext's change tracker grows unbounded and returns stale data, it is not thread-safe when used by concurrent requests, and its state/connection lifetime no longer matches a request. It also violates the scope's disposal contract.
    ASP.NET Core's scope validation (Development / ValidateScopes: true) throws when building such a provider; the fix is to create a scope inside the singleton when needed.
- id: dotnet-di-scope-in-singleton-03
  answer: |-
    Inject IServiceScopeFactory (preferred) into the singleton/BackgroundService, and create an explicit scope inside each loop iteration:
    using (var scope = _scopeFactory.CreateScope()) { var db = scope.ServiceProvider.GetRequiredService<AppDbContext>(); ... }
    The scope and DbContext are disposed at the end of each iteration, giving a fresh, thread-confined unit of work per iteration.
    Do not inject the scoped service directly, and do not cache the resolved DbContext in a field. IServiceProvider can be used similarly, but IServiceScopeFactory is clearer and avoids ambiguity; honor the stoppingToken for cancellation.
- id: dotnet-di-keyed-04
  answer: |-
    Keyed services, introduced in .NET 8. Register with services.AddKeyedTransient/AddKeyedScoped/AddKeyedSingleton<IMyService, ImplA>("a") (the key can be a string, enum, or any object; arbitrary key types need AddKeyedServices).
    Consume via the [FromKeyedServices("a")] IMyService parameter attribute in constructor injection or minimal API handlers, or imperatively via IKeyedServiceProvider.GetKeyedService<IMyService>("a") / GetRequiredKeyedService. Unkeyed and keyed registrations coexist side by side.
- id: dotnet-config-precedence-01
  answer: |-
    With Host.CreateDefaultBuilder / WebApplication.CreateBuilder, sources are added lowest-to-highest precedence:
    1. Default in-memory host settings
    2. appsettings.json
    3. appsettings.{Environment}.json
    4. User Secrets (Development only)
    5. Environment variables
    6. Command-line arguments
    Later providers override earlier ones: IConfiguration reads providers in registration order, so the last source that defines a key wins. Custom providers added via ConfigureAppConfiguration come after the built-in ones in that chain. JSON sources support reloadOnChange, and host configuration is chained into app configuration.
- id: dotnet-config-options-interfaces-02
  answer: |-
    IOptions<T>: singleton; Value is computed once and cached, so it never sees configuration reloads. Safe to inject anywhere, including singletons.
    IOptionsSnapshot<T>: scoped; recomputed once per scope, so it sees reloads on the next scope (next request). Cannot be injected into a singleton (captive dependency).
    IOptionsMonitor<T>: singleton; holds the current value (CurrentValue) updated via change tokens and offers OnChange(Action<TOptions, string>) for reactive reactions to reloads. Safe for singletons; long-lived OnChange registrations should be disposed with their owner.
    All three run named Configure/PostConfigure/Validate delegates.
- id: dotnet-config-secrets-03
  answer: |-
    Local development: use the User Secrets tool (dotnet user-secrets init / set "ConnectionStrings:Default" "..."). Secrets are stored outside the project tree in the user profile (~/.microsoft/usersecrets/<project-guid>/secrets.json), so they are never committed; CreateDefaultBuilder loads them only in the Development environment. They are plain JSON, not encrypted, and are not intended for production.
    Production: inject secrets through environment variables, container/orchestrator secret stores (Kubernetes Secrets, Docker secrets), or a managed vault such as Azure Key Vault / AWS Secrets Manager with managed identity / workload identity, or a mounted secret file. Do not put passwords in appsettings.json or source control; prefer short-lived identity-based credentials over static secrets.
- id: dotnet-config-options-binding-04
  answer: |-
    Define a plain POCO options class whose property names match the section keys, then bind it:
    services.Configure<MyOptions>(configuration.GetSection("MySection"));
    or services.AddOptions<MyOptions>().Bind(configuration.GetSection("MySection"));
    Consume via IOptions<T> / IOptionsSnapshot<T> / IOptionsMonitor<T>. For one-off reads, configuration.GetSection("MySection").Get<MyOptions>() works.
    Fail fast: annotate the class with DataAnnotations and chain .ValidateDataAnnotations() plus .ValidateOnStart() (and/or .Validate(o => ..., "message")) so OptionsValidationException is thrown at host startup instead of on first use. Accessing options.Value during startup or using ValidateOnStart achieves eager validation.
- id: dotnet-pipeline-order-01
  answer: |-
    The pipeline is a chain of RequestDelegate middleware built in registration order: each middleware runs its pre-next code, calls next(context), then runs post-next code as the response unwinds (onion model). Order determines who sees the request and who can handle errors/short-circuit.
    UseRouting matches the request to an endpoint and populates the Endpoint feature. UseAuthentication builds the ClaimsPrincipal from the request. UseAuthorization evaluates authorization policies against the matched endpoint's metadata and the authenticated user. Therefore UseRouting must precede UseAuthorization (otherwise no endpoint metadata is available), UseAuthentication must precede UseAuthorization (otherwise the user is unauthenticated), and both must precede endpoint execution (UseEndpoints in endpoint routing).
    Typical order: exception handling, HTTPS redirection, static files, routing, CORS, authentication, authorization, endpoints. WebApplication inserts UseRouting at the start and endpoint execution at the end automatically unless you call them explicitly.
- id: dotnet-pipeline-use-vs-map-02
  answer: |-
    Use(Func<RequestDelegate, RequestDelegate>) adds a middleware to the shared pipeline; it receives next and can run code before/after calling next.
    Run(RequestDelegate) adds a terminal middleware with no next parameter; it always ends the pipeline.
    Map(path, branchApp => ...) creates a separate branch pipeline matched by path prefix (MapWhen branches on a predicate). A matched branch executes and does not fall back to the main pipeline.
    Short-circuiting means producing a response without calling next, so all downstream middleware and the endpoint never execute — e.g. static files serving a file, an authentication challenge, a 403 from authorization, or an exception handler writing an error response.
- id: dotnet-pipeline-minimal-results-03
  answer: |-
    At startup, RequestDelegateFactory inspects the handler's return type and generates code to write the response. Returning a plain object serializes it as JSON with 200 OK; a string is written as text/plain; void/Task yields an empty 200; an IResult value is executed via its ExecuteAsync(HttpContext).
    Results / TypedResults (Results.Ok, NotFound, Created, BadRequest, Problem, Redirect, File, Json, Stream, etc.) give explicit control over HTTP status code, headers, content type, links, and RFC 7807 ProblemDetails instead of relying on conventions.
    TypedResults returns concrete IResult-implementing types (e.g. TypedResults.Ok<T>(...) returns Ok<T>), which enables strongly typed handler signatures, no boxing, union return types like Results<Ok<T>, NotFound>, and accurate OpenAPI metadata generation.
- id: dotnet-pipeline-filters-vs-middleware-04
  answer: |-
    Middleware is global, endpoint-agnostic, and works on the raw HttpContext for all requests; use it for cross-cutting concerns such as exception handling, logging, CORS, compression, and HTTPS redirection. It runs outside endpoint selection and cannot see handler arguments or the handler's return value in a typed way.
    Minimal API endpoint filters (.NET 7+) and MVC action filters attach to specific endpoints/controllers, so they can inspect and modify the resolved handler arguments, validate inputs, perform authorization using those arguments, wrap or replace the handler's result, and catch exceptions from the handler (minimal API filters can also short-circuit by returning a value without calling next). MVC additionally has distinct filter stages (authorization, resource, action, exception, result) with ordering.
    Rule of thumb: if the behavior applies to every request regardless of endpoint, use middleware; if it depends on a particular endpoint's parameters or result, use a filter.
- id: dotnet-efcore-context-lifetime-01
  answer: |-
    A DbContext is a short-lived unit-of-work: create one per operation/request and dispose it promptly. AddDbContext registers it as scoped by default, so ASP.NET Core gives one instance per HTTP request. For background services, Blazor, or parallel work, use IDbContextFactory<TContext> and create a context per unit of work.
    It is not thread-safe because it holds mutable state: the change tracker and tracked entity graph, identity map/navigation fixup dictionaries, the underlying DbConnection and active transaction, and pending command batch. Concurrent operations can corrupt that state, interleave reads/writes or transactions, or throw "A second operation was started on this context instance before a previous operation completed". A singleton DbContext additionally accumulates tracked entities indefinitely and serves stale data.
- id: dotnet-efcore-notracking-02
  answer: |-
    The change tracker records entities materialized by tracking queries, snapshots their original values, fixes up navigation properties and identity resolution (same key = same instance), and computes changes to persist on SaveChanges.
    AsNoTracking() disables all of that for a query: EF still materializes the entities but does not store them in the tracker. This reduces CPU and memory (no snapshots/fixup), avoids accidental updates when SaveChanges is called later, and avoids stale tracked instances.
    Use it for read-only queries, reports, list endpoints, and DTO projections, or when you plan to explicitly Attach/Update the entity later. Note that without tracking, navigation fixup across separate queries does not occur; AsNoTrackingWithIdentityResolution gives deduplication within a single query at slightly higher cost.
- id: dotnet-efcore-nplus1-03
  answer: |-
    IQueryable represents an expression tree; execution is deferred until the query is enumerated (foreach, ToList/ToListAsync, FirstAsync, CountAsync, etc.). This lets you compose Where/OrderBy/Include/Skip before any SQL is sent. ToListAsync() executes the built SQL asynchronously and materializes the results into a List<T>.
    N+1 arises when code loads N parent rows in one query and then accesses a lazy-loaded navigation property for each parent, issuing one extra query per row (1 + N round trips).
    Fixes: eager load with Include/ThenInclude (or split queries via AsSplitQuery for collection includes), project with Select into DTOs/anonymous types so the provider generates a single query with joins/subqueries (usually most efficient), or batch the child loads explicitly. Turning off lazy loading and inspecting EF's logged SQL helps detect the problem.
- id: dotnet-efcore-savechanges-tx-04
  answer: |-
    Yes. SaveChanges/SaveChangesAsync wraps all pending inserts, updates, and deletes in a single implicit database transaction: it commits if all commands succeed and rolls back all of them if any fails, so the unit of work is atomic. If you need atomicity across multiple SaveChanges calls, raw SQL, or other operations, start an explicit transaction with Database.BeginTransactionAsync() and commit/rollback yourself.
    Migrations are schema-versioning, not data writes: each migration is generated C# code describing model-to-model schema changes (create/alter tables, columns, indexes, constraints) with Up/Down methods, recorded in the __EFMigrationsHistory table. Add one with dotnet ef migrations add and apply it with dotnet ef database update or Database.Migrate(), keeping the database schema aligned with the EF model.
- id: dotnet-gc-generations-loh-01
  answer: |-
    The .NET GC is generational: gen 0 holds newly allocated, short-lived objects and is collected most often (cheap, small budget); survivors are promoted to gen 1, then gen 2, which holds long-lived objects and is collected rarely with much more expensive collections. Allocation in the ephemeral segment is essentially a pointer bump, and dead gen 0 objects cost almost nothing to reclaim.
    Objects >= 85,000 bytes (large arrays, big strings) go straight to the Large Object Heap, which is only collected during gen 2 collections and historically was not compacted by default (compaction can be enabled), so it is prone to fragmentation.
    Large short-lived allocations are costly because they skip the cheap gen 0 path, consume big chunks of memory immediately, force frequent expensive gen 2/LOH collections with longer pauses, and fragment the LOH. Mitigate with ArrayPool<T>, streaming, buffer reuse, and avoiding large temporary arrays.
- id: dotnet-gc-dispose-finalizer-02
  answer: |-
    IDisposable.Dispose gives deterministic cleanup of unmanaged resources (file handles, sockets, DB connections) via using/await using, and calls GC.SuppressFinalize(this) so the object does not need finalization. Every type owning an unmanaged resource should implement IDisposable and release promptly.
    A finalizer (~TypeName, compiler-generated override of Object.Finalize) is a non-deterministic safety net run by the GC's finalizer thread after the object becomes unreachable. It delays memory reclamation by at least one extra GC (finalization queue, then f-reachable queue), adds finalizer-queue overhead, and must not touch other managed objects because they may already have been finalized. Prefer SafeHandle or a finalizer only when unmanaged resources could be leaked if Dispose is forgotten.
    IAsyncDisposable adds ValueTask DisposeAsync() for async cleanup (await using), letting resources such as DbContext, streams, and HTTP responses flush/close asynchronously without blocking a thread.
- id: dotnet-gc-span-arraypool-03
  answer: |-
    Span<T> / ReadOnlySpan<T>: a ref struct providing a stack-only view over contiguous memory (array, string, stackalloc, native memory). Slicing and parsing avoid copying data and avoid heap allocations; being stack-only means it cannot be boxed, captured in async methods/closures, or stored in class fields (use Memory<T> for those cases).
    stackalloc: allocates a fixed-size buffer directly on the current stack with zero GC/heap allocation — good for small scratch buffers in parsing/formatting; oversized or unbounded sizes risk stack overflow, so keep sizes bounded.
    ArrayPool<T>.Shared: rents reusable arrays from size-bucketed pools and returns them with Return(), avoiding repeated heap allocations and LOH churn for large or frequent buffers. Always return the array in a finally block, respect that the rented array may be larger than requested, and clear it before returning if it held sensitive data.
- id: dotnet-gc-struct-vs-class-04
  answer: |-
    A class is a reference type: its object lives on the managed heap, variables hold references, assignment copies the reference (so two variables can alias the same object), and the GC reclaims it. Each instance has allocation overhead (object header, alignment) and a separate heap allocation.
    A struct is a value type: it is normally stored inline — on the stack for locals or embedded inside an array or another object — with no separate heap allocation, and assignment copies the entire value. It can still end up on the heap when it is a field of a class, an array element, boxed, or captured in a closure/async state machine. Large structs incur copy costs, and mutable structs are error-prone.
    Boxing is converting a value type to object, an interface it implements, or a non-generic collection: the runtime allocates a heap box holding a copy of the value (unboxing reads it back). Boxing causes extra allocations and GC pressure, and mutations apply to the boxed copy rather than the original.
- id: dotnet-json-stj-defaults-01
  answer: |-
    Set PropertyNamingPolicy = JsonNamingPolicy.CamelCase on JsonSerializerOptions (and PropertyNameCaseInsensitive = true when deserializing). ASP.NET Core's default options already use camelCase via JsonSerializerDefaults.Web (configurable through AddJsonOptions/ConfigureHttpJsonOptions).
    Override one property with [JsonPropertyName("custom_name")] on that member; attribute names take precedence over the naming policy. Related attributes include [JsonIgnore] and [JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)].
- id: dotnet-json-sourcegen-02
  answer: |-
    System.Text.Json source generation is a compile-time Roslyn generator: declare a partial class deriving JsonSerializerContext annotated with [JsonSerializable(typeof(MyType))] (and [JsonSourceGenerationOptions] as needed), and the generator emits serialization metadata and optionally optimized strongly typed serialize/deserialize methods.
    It replaces runtime reflection and dynamic code generation with AOT-friendly compiled code: faster startup, lower memory use, smaller binaries, predictable behavior under trimming (ILLink), and compatibility with Native AOT, where reflection-based code may be trimmed away or fail. It also surfaces unsupported-type errors at compile time. Use JsonSerializer.Serialize(value, MyContext.Default.MyType) or set TypeInfoResolver = MyContext.Default on JsonSerializerOptions.
- id: dotnet-json-stj-vs-newtonsoft-03
  answer: |-
    System.Text.Json: built into .NET with no package dependency, optimized for high throughput and low allocations, UTF-8 based with async streaming, safer defaults (max depth, no automatic polymorphic type names), and first-class source generation for trimming/Native AOT. Its defaults are stricter: no public fields, no comments or trailing commas, no cyclic reference handling, string enums are opt-in, and DateTime parsing is ISO 8601 oriented. .NET 7+ added polymorphic serialization with type discriminators.
    Newtonsoft.Json: very mature and feature-rich — fields, lenient JSON comments/trailing commas, flexible date parsing, JToken DOM, TypeNameHandling polymorphism, PreserveReferencesHandling for reference loops, rich converters — but slower, more allocation-heavy, reflection-based (poor trimming/AOT fit), and some powerful features are unsafe with untrusted input.
    Choose System.Text.Json for new .NET apps and use Newtonsoft.Json when legacy libraries or specific features require it; both can coexist via AddNewtonsoftJson().
- id: dotnet-json-options-reuse-04
  answer: |-
    JsonSerializerOptions is immutable once first used and internally caches converter/metadata lookups. Creating a new instance per call repeats that setup and inflates CPU and memory, while mutating an already-used instance throws InvalidOperationException. Create one shared/static instance (or JsonSerializerOptions.Web in .NET 8+) and reuse it, or configure a single instance via DI/AddJsonOptions.
    Polymorphism in .NET 7+ is declared on the base type with [JsonPolymorphic] and [JsonDerivedType(typeof(Derived), "derived")], optionally with a TypeDiscriminatorPropertyName; the serializer writes the discriminator and uses it to deserialize into the derived type. You can also omit discriminators to serialize derived properties only, or supply a custom JsonConverter. Avoid unrestricted type-name-based polymorphism with untrusted JSON for security reasons.
- id: dotnet-http-socket-exhaustion-01
  answer: |-
    Each `new HttpClient()` creates its own HttpMessageHandler and connection pool. Creating and disposing a client per request leaves TCP sockets in TIME_WAIT (and tears down TLS sessions) while the machine has a finite pool of ephemeral ports; under load this causes socket exhaustion and connection failures, plus repeated DNS and TLS handshakes.
    IHttpClientFactory solves this by managing a pool of HttpMessageHandler instances with pooled connections and rotating those handlers every HandlerLifetime (default 2 minutes, with a disposal grace period), so connections are reused and DNS changes are picked up. You obtain a cheap new HttpClient per use from the factory.
    Important: a factory-created HttpClient stays bound to the handler it was created with, so caching it (or caching a transient typed client) in a singleton or static field pins that handler and defeats rotation — get a fresh client per use. An alternative is one long-lived client using SocketsHttpHandler.PooledConnectionLifetime.
- id: dotnet-http-typed-clients-02
  answer: |-
    Named clients: register with services.AddHttpClient("github", c => { c.BaseAddress = ...; c.DefaultRequestHeaders...; }) and create via IHttpClientFactory.CreateClient("github"). Useful for ad-hoc calls where configuration varies by name.
    Typed clients: register services.AddHttpClient<GitHubClient>(c => ...) or AddHttpClient<TClient, TImpl>(), where the class takes HttpClient in its constructor and encapsulates the API calls; inject the typed client directly into consumers.
    Prefer typed clients for encapsulation of API logic, strong typing, DI-friendly constructor injection, easier testing, and centralized per-client configuration.
    Caveat: typed clients are transient, and a factory-created client is bound to the handler chosen when it was created. Storing a typed client (or its HttpClient) in a singleton or static field pins that handler so HandlerLifetime rotation never reaches it, causing stale DNS — inject a fresh typed client per use.
- id: dotnet-http-lifetime-dns-03
  answer: |-
    IHttpClientFactory pools HttpMessageHandler instances (which own the connection pools) and rotates them every HandlerLifetime (default 2 minutes): expired handlers stop serving new clients and are disposed after a grace period so in-flight requests finish. Rotation forces new connections, which re-resolve DNS — important for failover, scaling, and blue/green deployments.
    The trap: the HttpClient returned by the factory is permanently bound to the handler it was created with. If you cache that HttpClient, or cache a transient typed client holding it, in a singleton or static field, that handler is pinned forever and rotation never reaches it, so stale DNS persists. Always get a fresh client/typed client from the factory per use.
    Alternative for a long-lived singleton/static client: configure SocketsHttpHandler with PooledConnectionLifetime = TimeSpan.FromMinutes(2) (and optionally PooledConnectionIdleTimeout), so pooled connections are periodically recycled and DNS is re-resolved while keeping a stable handler.
- id: dotnet-http-resilience-04
  answer: |-
    In .NET 8+, use Microsoft.Extensions.Http.Resilience and chain .AddStandardResilienceHandler() on the AddHttpClient(...) builder: it supplies a default resilience pipeline with total timeout, per-attempt timeout, retry with exponential backoff/jitter, circuit breaker, and rate limiting. For finer control, use AddResilienceHandler with a ResiliencePipelineBuilder (Polly v8) configuring RetryStrategyOptions, CircuitBreakerStrategyOptions, and TimeoutStrategyOptions; older apps used Microsoft.Extensions.Http.Polly's AddTransientHttpErrorPolicy / AddPolicyHandler.
    Retry only transient failures (network errors, 408, 429 honoring Retry-After, 5xx except 501) with bounded attempts and backoff; be careful retrying non-idempotent writes. Set HttpClient.Timeout as the overall ceiling and per-attempt timeouts inside the pipeline.
    Pass CancellationToken (e.g. HttpContext.RequestAborted or a linked token with shutdown) to SendAsync/GetAsync so client disconnects or host shutdown cancel in-flight requests and stop retries promptly; do not treat cancellation as a retryable error.
- id: dotnet-log-templates-01
  answer: |-
    `logger.LogInformation("Order {OrderId} shipped", orderId)` is a structured message template: the logger parses the named placeholder and attaches OrderId as a typed key-value property of the log event, so sinks can index, filter, query, and alert on it without string parsing. You can also use @ for destructuring complex objects and format specifiers.
    Interpolation (`$"Order {orderId} shipped"`) collapses the event into an unstructured string, loses the property name and type, and cannot be enriched or queried structurally. It also evaluates the interpolation and any expensive ToString()/computation even when the log level is disabled, whereas the template path skips formatting entirely when IsEnabled is false.
- id: dotnet-log-levels-02
  answer: |-
    Levels in ascending severity: Trace (0), Debug (1), Information (2), Warning (3), Error (4), Critical (5), None (6). A minimum level emits all messages at or above it.
    Filtering is by category (typically the class's full namespace/type name) using longest/most-specific prefix match. In appsettings.json:
    "Logging": { "LogLevel": { "Default": "Information", "Microsoft.AspNetCore": "Warning", "Microsoft.EntityFrameworkCore": "Warning" } }
    Per-provider overrides go under e.g. "Logging:Console:LogLevel"; environment variables like Logging__LogLevel__Microsoft.EntityFrameworkCore=Warning also work. In code: builder.Logging.AddFilter("Microsoft.EntityFrameworkCore", LogLevel.Warning), AddFilter<T>(...), or SetMinimumLevel. EF Core's noisy query SQL logs can also be controlled with LogTo and EnableSensitiveDataLogging.
- id: dotnet-log-highperf-03
  answer: |-
    [LoggerMessage] (Microsoft.Extensions.Logging source generator, .NET 6+) lets you declare log methods as static partial methods in a static partial class with EventId, Level, and Message template, e.g. [LoggerMessage(EventId = 1, Level = LogLevel.Information, Message = "Order {OrderId} shipped")] static partial void OrderShipped(ILogger logger, int orderId);
    The generator emits the IsEnabled check and a cached, strongly typed log state/formatter at compile time, avoiding runtime template parsing, params arrays, and boxing of value-type arguments on every call. This makes it substantially cheaper than calling logger.LogInformation on hot paths while keeping structured logging semantics.
- id: dotnet-log-scopes-otel-04
  answer: |-
    BeginScope creates an ambient, disposable key/value logging scope (backed by AsyncLocal) attached to every log entry emitted inside the using block, such as RequestId, TransactionId, or UserId, for correlation and filtering. Scopes nest, ASP.NET Core creates one per request with RequestId/RequestPath, and providers that support scopes include them with each entry.
    OpenTelemetry .NET provides vendor-neutral telemetry: ActivitySource/Activity for distributed tracing with W3C TraceContext propagation across HTTP calls (via ASP.NET Core and HttpClient instrumentation), and Meter for metrics such as counters and histograms; an OTLP exporter sends data to a collector/backend. Configure via services.AddOpenTelemetry().WithTracing(...).WithMetrics(...) (.NET 8+) or the OpenTelemetry.Extensions.Hosting packages, and bridge ILogger to OpenTelemetry logs. Correlate logs with traces through Activity.Current's trace/span IDs.
