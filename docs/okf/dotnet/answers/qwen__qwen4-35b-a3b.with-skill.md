# dotnet — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: dotnet-di-lifetimes-01
  answer: |
    Transient: a new instance is created every single time it is resolved, from any consumer or container. Nothing is cached; each request gets a fresh object. Good for stateless, lightweight services.
    Scoped: one instance per scope. The scope is normally an HTTP request in ASP.NET Core (created by middleware, disposed at end of request). Resolved repeatedly within the same scope you get the same instance; a new request (new scope) gets a new instance.
    Singleton: one instance for the entire container/application lifetime. Created on first resolution (lazily, thread-safely) and reused everywhere afterward. Resolution from different threads shares that one instance, so it must be thread-safe after construction.
    Rule of thumb: transient = stateless helper, scoped = per-request state (DbContext, current-user context), singleton = app-wide shared state (cache, configuration, options monitor).

- id: dotnet-di-captive-02
  answer: |
    A captive dependency is a shorter-lived service captured by a longer-lived one. The classic bug is injecting a scoped service (e.g. a DbContext) into a singleton (e.g. a hosted/background service or a singleton cache warmer).
    Why it's a bug: the singleton outlives the request scope. If you resolve the scoped service from the singleton's effective scope (the root scope), the "scoped" instance is effectively tied to the application lifetime — it never gets disposed per request. Consequences: the DbContext's change tracker keeps growing (memory leak, degraded performance), stale/accumulated entity state bleeds across requests, database connections are held open, and you can get concurrency errors or disposed-object errors because the root scope is disposed at shutdown while the singleton still uses it. It also silently breaks the isolation scoped services are supposed to provide.
    Fixes: inject IServiceScopeFactory / IDbContextFactory and create a scope per operation, or make the consumer scoped/transient so lifetimes match. Enable ValidateScopes in development to catch this at startup.

- id: dotnet-di-scope-in-singleton-03
  answer: |
    Inject IServiceScopeFactory (registered by default) into the singleton, and create a new scope inside each iteration:

    await using var scope = _scopeFactory.CreateAsyncScope();
    var db = scope.ServiceProvider.GetRequiredService<AppDbContext>();
    // use db here; scope and db are disposed together when the iteration ends

    Alternatives: use AddDbContextFactory / AddPooledDbContextFactory so the factory itself is singleton-safe and you resolve a fresh context per operation (good for pooling); or refactor so the work that needs the scoped service lives in a scoped service invoked per loop.
    Never take the DbContext (or any scoped service) directly in the singleton's constructor — that is a captive dependency. Also note the background service must not hold the context across iterations; dispose it each loop. With AddDbContextFactory you can also wrap the loop body in a using scope if you need other scoped services.

- id: dotnet-di-keyed-04
  answer: |
    Keyed services / keyed DI, introduced in .NET 8 (Microsoft.Extensions.DependencyInjection.Abstractions 8.0). You register implementations with a key instead of (or alongside) the default registration:

    services.AddKeyedSingleton<IPaymentGateway, StripeGateway>("stripe");
    services.AddKeyedSingleton<IPaymentGateway, AdyenGateway>("adyen");

    Consumption:
    - Manual resolution: serviceProvider.GetRequiredKeyedService<IPaymentGateway>("stripe") or TryGetKeyedService(...).
    - Constructor/parameter injection: in .NET 9+ ASP.NET Core, parameters can be decorated with [FromKeyedServices("stripe")] (and services.GetKeyedService<T>(key) extensions exist for services). Keys can be strings or any non-null object (commonly a Type or enum); the resolver matches by key and falls back to nothing if the key is unregistered (ThrowUnlessRegistered-style behavior applies for Required variants).
    - Options pattern also supports keyed options: .AddKeyedOptions? (keyed options came with the same feature set — services.AddOptions<T>("key")).

    Note: keyed registration does not replace the unkeyed service; if you want a default too, register both.

- id: dotnet-config-precedence-01
  answer: |
    Later-added sources win. In a typical WebApplicationBuilder host the default order (lowest to highest precedence) is roughly:
    1. appsettings.json
    2. appsettings.{Environment}.json (e.g. appsettings.Development.json)
    3. User secrets (Development environment only, when enabled)
    4. Environment variables
    5. Command-line arguments (--Key=Value)

    So command line beats environment variables beat user secrets beat the environment-specific JSON beat the base JSON. Host-level settings also pick up ASPNETCORE_/DOTNET_ prefixed environment variables mapped onto the host configuration, and launchSettings.json contributes in development only.
    Within a single provider, keys added later override earlier ones. Because the host builds the configuration manager by adding providers in this fixed order, the same key present in several sources resolves to the value from the highest-priority (last-added) source. You can insert your own provider anywhere via builder.Configuration.Add...(...) — placement in code determines precedence. reloadOnChange / file watching updates values but does not change precedence ordering.

- id: dotnet-config-options-interfaces-02
  answer: |
    IOptions<T>: singleton lifetime. The options instance is bound once (first time it's injected/resolved) and never refreshed — it does NOT see configuration reloads. Safe to inject into singletons and any lifetime. Use when config is static for the app's life.
    IOptionsSnapshot<T>: scoped lifetime. Re-binds the options on each scope (i.e. each request in ASP.NET Core), so it DOES see configuration reloads — the next scope gets the new values. Inject into scoped consumers (controllers, request-scoped services); do not capture it in a singleton (captive dependency / stale values).
    IOptionsMonitor<T>: singleton lifetime. Push-based: CurrentValue is updated automatically when the underlying configuration reloads, and you can subscribe to ChangeToken or call Get(name)/Get(string) for named options. Safe in any lifetime, including singletons and background services. Use for reload-sensitive settings in long-lived services.

    Summary: Snapshot = per-scope refresh, Monitor = continuous refresh, plain IOptions = one-time snapshot. All support validation (.ValidateDataAnnotations(), .ValidateOnStart()) and named options.

- id: dotnet-config-secrets-03
  answer: |
    Local development: use the User Secrets store (dotnet user-secrets init / dotnet user-secrets set ...). It writes a secrets.json file outside the repository, under the user's profile (%APPDATA%\Microsoft\UserSecrets\<guid>\secrets.json on Windows; ~/.microsoft/usersecrets on macOS/Linux), keyed by the project's UserSecretsId. The file is not encrypted but is protected by filesystem permissions and is never committed to source control. WebApplication.CreateBuilder enables it automatically in the Development environment.
    Production: never ship secrets in appsettings.json or source control. Use a real secret store: Azure Key Vault (via SecretClient + configuration provider, ideally with Managed Identity so no password is embedded), AWS Secrets Manager / Parameter Store, HashiCorp Vault, or platform-provided mechanism (Kubernetes Secrets, Docker secrets, CI/CD secret injection as environment variables). Prefer managed identity / federated credentials over embedding connection-string passwords at all.
    The difference: dev secrets are per-developer, local, user-scoped and outside the repo; production secrets are centrally managed, audited, rotated, and accessed via identity-based authentication rather than stored literals.

- id: dotnet-config-options-binding-04
  answer: |
    Binding a section to a strongly-typed class:

    public class MailOptions { public string Host { get; set; } public int Port { get; set; } }

    services.Configure<MailOptions>(configuration.GetSection("Smtp"));
    // or: services.Configure<MailOptions>(configuration); with a matching section name,
    // or bind manually: configuration.GetSection("Smtp").Bind(options);

    Then inject IOptions<MailOptions> / IOptionsSnapshot / IOptionsMonitor and read the bound properties. Nested classes and collections bind automatically; relaxed binding handles kebab-case keys ("send-grid" -> SendGrid).

    Failing fast on invalid options:
    services.AddOptions<MailOptions>()
        .Bind(configuration.GetSection("Smtp"))
        .ValidateDataAnnotations()                       // [Required], [Range], etc.
        .Validate(o => o.Port is > 0 and <= 65535, "Port out of range")
        .ValidateOnStart();                              // validates during host startup

    ValidateOnStart (available .NET 7+) forces validation at startup so misconfiguration crashes the app immediately instead of failing later at first use. You can also implement IValidateOptions<T> or use IValidatableObject for custom rules. Without ValidateOnStart, validation errors surface only when the options are first resolved.

- id: dotnet-pipeline-order-01
  answer: |
    The middleware pipeline is a chain of delegates wrapped around the request. Each registered middleware receives (HttpContext, next). On the way in it runs its code, then calls await next(...) to invoke the next component; on the way out (after next returns) it can run more code. So registration order defines nesting: the first-registered middleware is outermost and sees the request first and the response last.

    Endpoint routing specifics: UseRouting matches the incoming request against the endpoint data sources and populates HttpContext.Endpoint (the matched endpoint and its metadata). UseAuthorization needs that endpoint metadata (authorization policies declared on endpoints via RequireAuthorization/WithMetadata) to decide allow/deny — so it must come AFTER UseRouting and BEFORE the terminal endpoint execution (UseEndpoints / endpoint middleware / MapXxx). UseAuthentication establishes HttpContext.User and must run BEFORE UseAuthorization so the authorization decision sees an authenticated principal (authentication commonly sits between routing and authorization, or is invoked lazily during endpoint execution).
    Other ordering rules: UseExceptionHandler (and developer exception page) should be outermost so everything inside is covered; UseHttpsRedirection before endpoint execution; UseCors before UseAuthentication/UseAuthorization when relying on preflight/policy metadata; response-writing middleware must run before the response starts (you cannot modify headers after the body begins). Wrong order produces symptoms like 401s that ignore policies, CORS preflights failing, or endpoint metadata missing at authorization time.

- id: dotnet-pipeline-use-vs-map-02
  answer: |
    Use: registers a middleware component with an inline delegate (context, next) => .... You control whether to call await next(...) to continue the pipeline or stop. Executed for every request that reaches it.
    Run: a terminal shortcut — Run(context => ...) wraps a RequestDelegate that does NOT receive next. It ends the pipeline: nothing downstream executes. Equivalent to Use(async (ctx, next) => await handler(ctx)) without ever calling next. Useful for leaf handlers (e.g. serving a file, returning a fixed response).
    Map: path-prefix branching. app.Map("/api", branch => { ... }) runs the sub-pipeline only when the request path starts with /api; the remainder of the original pipeline is appended to the branch, so non-matching requests continue down the main pipeline unchanged. MapWhen(predicate, ...) does the same with an arbitrary condition. (Note: MapGet/MapPost etc. in minimal APIs are a different thing — endpoint/route registration, not middleware branching.)

    Short-circuiting: a middleware short-circuits when it returns without calling next — the downstream pipeline never runs and whatever response it wrote (status code, headers, body) goes straight back to the client. Examples: authentication returning 401, rate limiting returning 429, static file middleware serving a file, HTTPS redirection issuing a 307. Short-circuiting is intentional termination; forgetting to call next accidentally is a common bug that silently kills the rest of the pipeline.

- id: dotnet-pipeline-minimal-results-03
  answer: |
    In a minimal API, the framework inspects the handler's return value and writes the response via the result executor. Behaviors:
    - string -> written as text/plain (with content negotiation considerations); primitives/bool/enums handled specially; byte[]/Stream written as body.
    - Plain objects (POCOs, anonymous types, List<T>, Dictionary) -> serialized to JSON (application/json) using the configured JsonSerializerOptions (JSON options configured via builder.Services.Configure<HttpJsonSerializerOptions> / .Configure<JsonOptions>). No status-code or header control beyond 200.
    - Implementations of IResult (or IActionResult in MVC) write the response themselves — Results.Ok(...), Results.NotFound(), Results.Json(...), Results.Text(...), Results.StatusCode(500), Results.NoContent(), Results.File(...), etc.
    - void / Task with no result -> 204 No Content (or 200 depending on setup); a handler can also write directly to HttpContext.Response and return null/IResult.Empty.

    What Results/TypedResults add over returning a raw object: explicit control of status code, headers, content type, and body shape; typed results (TypedResults) carry compile-time type information (e.g. TypedResults.Ok(myDto) is typed as ITypedResults<MyDto>), which improves OpenAPI contract generation, enables source-generated/AOT-friendly serialization, avoids reflection-heavy dispatch, and lets the compiler catch mismatches. Raw object returns are convenient but opaque: you cannot easily set non-200 statuses, custom headers, or negotiate content without dropping to IResult or HttpContext.

- id: dotnet-pipeline-filters-vs-middleware-04
  answer: |
    Use middleware for infrastructure-level, cross-cutting concerns that apply broadly regardless of which endpoint runs: exception handling, logging/request context, security headers, compression, static files, CORS, authentication, rate limiting. Middleware operates on the raw HttpContext pipeline and runs before endpoint selection/metadata is fully meaningful.

    Use endpoint filters (minimal APIs) or MVC action/resource filters for concerns tied to a specific endpoint/action that need endpoint metadata or binding results: per-endpoint validation, refining authorization decisions, model-state checks, caching keyed to the endpoint, localization, response shaping, auditing specific actions, versioning-related behavior.

    What filters can do that middleware can't (or can't easily):
    - Access the Endpoint (metadata, display name, route values) and, in MVC, the ActionDescriptor, ModelState, and the action's arguments/return value with full metadata awareness.
    - Run with knowledge of the execution context: before/after the action method specifically, inspect and replace the result, skip the rest of the filter chain (Invocation.Skip()), and use filter ordering/priority.
    - Be registered per-endpoint or globally with endpoint metadata conditions, participate in dependency injection via factories, and integrate with the endpoint's metadata system.

    Middleware could technically read HttpContext.Features.Get<IEndpointFeature>(), but it lacks the structured metadata, binding outcomes, and result-level hooks filters provide. Rule of thumb: server-wide plumbing -> middleware; endpoint/action-scoped behavior needing metadata or binding state -> filters.

- id: dotnet-efcore-context-lifetime-01
  answer: |
    A DbContext should live for a single logical unit of work — typically scoped to one HTTP request (the default AddDbContext registration is scoped), or created per operation via AddDbContextFactory / AddPooledDbContextFactory for singleton consumers (Blazor Server circuits, background services, long-lived services).
    It is NOT safe to share across threads or concurrent async operations because DbContext is explicitly documented as not thread-safe: it maintains an internal change tracker (IdentityMap, dictionary of tracked entries), a state manager, and relation/fixup machinery that are not synchronized. Two concurrent operations on the same instance commonly throw InvalidOperationException ("A second operation started on this context before a previous operation completed") or corrupt tracking state. Even sequential misuse across unrelated tasks causes surprises because the identity map accumulates state.
    Practical rules: one context per request/operation; never register it as a singleton; never store it in a static field; for parallelism, create separate contexts (a factory or pooled factory) rather than sharing one; dispose per scope (AddDbContextFactory/PooledDbContextFactory handle pooling and reset state such as clearing the change tracker). If you need concurrency, split the work across multiple contexts, not multiple threads on one.

- id: dotnet-efcore-notracking-02
  answer: |
    The change tracker is EF Core's in-memory bookkeeping of entities loaded into a context. For each tracked entity it stores the current property values plus a snapshot of the original values, tracks its state (Added/Modified/Deleted/Unchanged), resolves identity (the same database row maps to the same CLR instance within the context), performs relationship/navigation fixup, and uses the snapshots to compute what changed so SaveChanges can generate the right INSERT/UPDATE/DELETE commands and enforce concurrency tokens.
    AsNoTracking() disables tracking for a query: entities are materialized but not recorded, so EF skips snapshotting and identity resolution. Use it for read-only scenarios — report/query endpoints, listing pages, lookups, large result sets — where you will never call SaveChanges on those entities. Benefits: less memory (no snapshots/tracking structures), faster materialization, and no accidental persistence of loaded entities.
    Trade-offs: returned entities are detached — modifying them and calling SaveChanges does nothing unless you Attach/Update them explicitly; you lose automatic relationship fixup and identity resolution for those instances; disabling tracking on a query that you then modify saves no changes. It is a per-query optimization, not a context-wide setting (though you can set it globally via ChangeTracker.QueryTrackingBehavior = QueryTrackingBehavior.NoTracking).

- id: dotnet-efcore-nplus1-03
  answer: |
    IQueryable composes an expression tree instead of executing anything. Building the query (Where, Select, OrderBy...) just records transformations; SQL is generated and sent to the database only when the query is enumerated — foreach, ToListAsync(), FirstAsync(), Count(), Any(), etc. Because of this, re-enumerating a non-materialized query hits the database again each time (unless cached), and a query built over a disposed context throws.
    The N+1 problem: you fetch a list of parents with one query (N=1... well, 1 query), then for each parent EF lazily loads its children (or you navigate a collection), producing one additional query per parent — N extra round trips. With 100 orders and their line items you get 1 + 100 queries. Lazy loading (proxies) makes this invisible and therefore dangerous; explicit navigation in a loop does the same.
    Fixes:
    - Eager loading with Include/ThenInclude so related data comes in the original query (joins). Beware multiple includes causing cartesian explosion; mitigate with AsSplitQuery() (EF Core 5+), which splits into separate queries per include collection.
    - Explicit projections: Select(x => new OrderDto { ... x.Items.Select(i => ...) }) to pull only needed columns into DTOs — usually the best performer.
    - Batch loading: fetch parents, collect child ids, then one Where(childIds.Contains(...)) query, and join in memory.
    - Avoid lazy-loading proxies in production paths; project instead. Also use CompiledQuery sparingly for hot repeated queries, and remember ToListAsync() materializes once (fixed cost, no repeated round trips).

- id: dotnet-efcore-savechanges-tx-04
  answer: |
    Yes — SaveChangesAsync() is transactional by default. It wraps all pending changes detected since the last call (inserts, updates, deletes across all tracked entities) in a single database transaction and commits atomically: either every change succeeds or none are applied. If you explicitly started a transaction (Database.BeginTransactionAsync()), SaveChanges uses that ambient transaction instead; you remain responsible for committing/rolling it back. Note that side effects outside the database (file writes, HTTP calls made mid-method) are not part of that atomicity.
    Migrations' role: EF Core Migrations is the Code-First schema evolution mechanism. You model the database in C# (DbSet/OnModelCreating/data annotations or fluent API), then generate a migration (dotnet ef migrations add Name) which captures a snapshot diff as code with Up/Down methods. Applying them (dotnet ef database update, or MigrateAsync() at startup) executes the DDL and records applied migrations in the __EFMigrationsHistory table, so the schema evolves in step with code deployments, is repeatable/idempotent per environment, and is reviewable in source control. Migrations can also seed reference data (HasData). They are distinct from EnsureCreated(), which just creates the schema once and should not be mixed with migrations.

- id: dotnet-gc-generations-loh-01
  answer: |
    The GC treats memory in generations based on survival:
    - Gen 0: young generation where new allocations land. Collections are frequent but cheap because most objects die young; survivors are promoted.
    - Gen 1: intermediate staging area; collects less often than gen 0.
    - Gen 2: long-lived objects (caches, statics, large structures). Collections are full-heap and expensive — the goal is to rarely reach them.
    The philosophy: short-lived garbage is cheap to collect; long-lived garbage is costly, so the design funnels objects upward and keeps gen 2 rare. (Server GC additionally runs per-core heaps concurrently; workstation GC is the default for desktop/client apps.)

    Large Object Heap: objects of 85,000 bytes or larger are allocated on the LOH instead of gen 0. The LOH is NOT compacted by default (compaction is expensive and can be triggered manually via GCLargeObjectHeapCompactionMode), so it fragments over time, and it is only collected during gen 2 collections.
    Why large short-lived allocations are especially costly: they bypass gen 0 entirely, land on the LOH, survive until a (costly) gen 2 collection, and because the LOH isn't compacted they leave fragmentation holes — high memory pressure, wasted address space, and occasional large pauses. Mitigations: chunk large buffers into smaller pieces, use ArrayPool<T>.Shared to reuse big arrays instead of allocating new ones, stream/process in segments rather than materializing huge arrays/strings, and avoid giant temporary allocations in hot paths.

- id: dotnet-gc-dispose-finalizer-02
  answer: |
    IDisposable / Dispose(): deterministic release. The caller decides exactly when the resource is freed (file handles, sockets, database connections, other disposables). You call Dispose (directly, via using/using declarations, or await using) and the object releases its resources immediately. This is the primary, expected pattern in .NET; implement it when your type owns disposable/unmanaged resources, follow the dispose pattern (Dispose(bool), SuppressFinalize, thread-safe, guards against double-dispose), and let derived classes dispose base resources appropriately.
    Finalizer (~TypeName / Finalize()): a non-deterministic safety net run by the GC on a dedicated finalizer thread when an object becomes unreachable and hasn't been disposed. Problems: timing is unpredictable, ordering among finalizers is unspecified, finalizers extend object lifetime (an extra collection cycle), objects can be resurrected, and they cannot guarantee release before process exit. Use a finalizer ONLY as a backstop for unrecoverable external resources where forgetting Dispose would leak something dangerous — and prefer SafeHandle/critical finalizers (which the runtime optimizes) over pure finalizers when wrapping OS handles.
    IAsyncDisposable adds DisposeAsyncAsync (actually DisposeAsync) returning a ValueTask for resources whose cleanup is inherently asynchronous — flushing/closing network streams, async file/database handles, releasing async buffers — so callers can await cleanup without sync-over-async (avoiding thread-pool starvation and deadlocks). Streams, SocketsHttpHandler, and many modern APIs implement it; use await using for such types. Combine both interfaces when a type has both sync and async releasable resources.

- id: dotnet-gc-span-arraypool-03
  answer: |
    Span<T> / ReadOnlySpan<T> / Memory<T>: a typed, bounds-checked view over a contiguous region of memory (an array, a stackalloc buffer, part of a string, native memory) without copying. They avoid allocation by letting you slice, search, and parse in place — e.g., splitting a string, reading headers, passing sub-ranges to APIs (string.Split, Substring replacements, Text.Reader helpers). Memory<T> adds the ability to hand ownership across async boundaries. Related zero-copy tools: PipeReader/PipeWriter, Utf8Parser/Utf8Formatter TryFormat/Parse, and Span-based JSON parsers.
    stackalloc int n: allocates a small buffer on the stack instead of the GC heap — no GC pressure at all, released automatically with the stack frame. Best for small, short-lived buffers in hot paths (parsing, hashing, small temp arrays). Limits: keep it small (roughly a kilobyte or less) to avoid stack overflow, never let it escape the method (the compiler enforces safety), and it's unsuitable for large or long-lived data.
    ArrayPool<T>.Shared.Rent / Return: rents a reusable array (often larger than requested) and you MUST Return it (typically in finally) when done. It avoids repeated allocation/deallocation of big or frequently-sized arrays, cutting heap churn and LOH pressure. Caveats: rented arrays are not cleared (call Array.Clear if contents matter), size is rounded up, and you must not retain the array beyond use. For reference types there is ObjectPool<T> (Microsoft.Extensions.ObjectPool) with the same rent/return idea plus pooling policies.
    Net effect: these tools remove allocations at the source — spans remove copies, stackalloc removes heap allocation for small temporaries, pools remove repeated large allocations.

- id: dotnet-gc-struct-vs-class-04
  answer: |
    Struct (value type): the value is stored inline — on the stack when local, or inside the enclosing object's memory when a field. Assigning or passing a struct copies the entire value (unless you use in/ref/scoped to pass by reference). There is no separate object header, no reference, and no null (Nullable<T> wraps it). Equality is value-based by default. Small structs are cheap: no GC-tracked object, no indirection.
    Class (reference type): heap-allocated object with a method table, sync block/header, and fields. The variable holds a reference; assignment copies the reference, so two variables alias the same object. Classes are GC-managed, support polymorphism/virtual dispatch, and can be null.
    Boxing: converting a value type to object (or an interface it implements) causes the runtime to allocate a heap object wrapping a COPY of the value. Unboxing extracts it back. Costs: a heap allocation per box, a full copy of the value, cache-unfriendly indirection, and broken value semantics (mutations to the boxed copy don't affect the original, and vice versa). Common accidental sources: storing structs in List<object>/ArrayList/Hashtable, passing to object parameters, non-generic collections, legacy Enum.ToString/Equals paths, and some reflection/LINQ patterns.
    Avoidance: use generics constrained where useful (where T : struct), IReadOnlyList<T> instead of non-generic collections, Span<T>/generic interfaces instead of object, and avoid casting value types to object/interface in hot paths. Note structs still get boxed when stored in interface-typed variables, and large structs copied by value can be worse than a class — choose by semantics, not just allocation.

- id: dotnet-json-stj-defaults-01
  answer: |
    CamelCase property names: set the naming policy on the options:

    var options = new JsonSerializerOptions { PropertyNamingPolicy = JsonNamingPolicy.CamelCase };
    JsonSerializer.Serialize(value, options);

    Available policies include CamelCase, SnakeCase, LowerCamelCase, UpperCamelCase, and KebabCaseLower/KebabCaseUpper (.NET 8+). In ASP.NET Core minimal APIs / controllers the equivalent is configuring the JSON options once at startup (builder.Services.Configure<HttpJsonSerializerOptions>(o => o.PropertyNamingPolicy = JsonNamingPolicy.CamelCase)); ASP.NET Core's web defaults already use camelCase. There is also JsonSerializerDefaults.Web (a preset bundling camelCase, case-insensitive property matching, and web-friendly converters) available in recent .NET.
    Overriding a single property's serialized name: decorate it with [JsonPropertyName("custom_name")]:

    public class Order { [JsonPropertyName("order_id")] public Guid Id { get; set; } }

    JsonPropertyName wins over the naming policy for that property. Companion attributes: [JsonIgnore] to exclude, [JsonIgnoreCondition] to control when it's omitted, [JsonPropertyOrder] for ordering, [JsonNumberHandling] for number formatting edge cases. For per-type overrides without attributes, supply a custom JsonConverter or polyfill via IJsonTypeInfoResolver.

- id: dotnet-json-sourcegen-02
  answer: |
    System.Text.Json source generation (JsonSerializerContext) lets you declare the types you serialize at compile time with a partial class marked [JsonSerializable(typeof(T))] (plus nested/generic combinations), and the source generator emits the serializer/deserializer metadata and IL ahead of time. You then attach the generated resolver:

    [JsonSerializable(typeof(Order))]
    public partial class MyJsonContext : JsonSerializerContext { }

    var options = new JsonSerializerOptions { TypeInfoResolver = MyJsonContext.Default };
    // or pass MyJsonContext.Default.Options / use the context directly

    Why it matters:
    - Performance: no runtime reflection to build contracts, no dynamic code emission — serialization/deserialization runs through precompiled code, which is faster and has much cheaper startup (important for cold start, serverless, and repeated serialization).
    - Trimming and Native AOT: reflection-based metadata relies on types being present and reflectable, which trimming/AOT can break (requiring rd.xml/TrimmerRootDescriptors and risking runtime failures). Source-generated serializers are statically known, so they are trimming-safe and Native-AOT-compatible — effectively required for AOT publishing.
    - Smaller assemblies and fewer runtime surprises (no MissingMethodException from trimmed reflection).
    Caveats: you must declare every type the graph touches (including nested and generic variants), it covers a subset of scenarios (some converter/custom-metadata cases still need reflection or custom converters), and polymorphic types need [JsonPolymorphic]/[JsonDerivedType] with the derived types declared. .NET 7+ greatly expanded source-gen capabilities; it's the recommended default for new, performance-sensitive, or AOT-targeted code.

- id: dotnet-json-stj-vs-newtonsoft-03
  answer: |
    System.Text.Json (STJ) advantages: built into the runtime (no extra dependency/payload), significantly faster for typical scenarios (especially with source generation, spans, and Utf8JsonWriter/JsonDocument), low-allocation, and designed for trimming/Native AOT and modern .NET. It integrates natively with ASP.NET Core defaults, supports polymorphism via attributes (.NET 7+), and has JsonNode (a DOM替代 for JObject) plus JsonDocument for read-only random access.
    STJ historical gaps / Newtonsoft strengths: Newtonsoft.Json (Json.NET) is older and more flexible — dynamic/JObject/JArray manipulation, Linq-to-JSON querying, richer custom converter ecosystem, more lenient parsing of malformed/legacy JSON, and decades of battle-tested edge-case handling (date parsing quirks, contract resolvers, schema validation via Json.NET.Schema). Many libraries (and older codebases) still depend on it, and migrating wholesale can be risky.
    Trade-offs summary: choose STJ for new code, performance, AOT/trimming, and first-party integration; keep Newtonsoft when you need JObject-style dynamic trees, Linq-to-JSON, lenient parsing of unusual payloads, or interop with existing Newtonsoft-based dependencies. Mixing both in one app doubles JSON payload and invites inconsistent behavior (different default handling of dates, numbers, nulls, naming). If you must use both, isolate them at boundaries and be explicit about options on each side.

- id: dotnet-json-options-reuse-04
  answer: |
    Create one JsonSerializerOptions per configuration and reuse it (typically a static readonly field or a DI-registered singleton). Reasons:
    - Building options constructs and caches contract/metadata (property info, converter resolution, naming policy application) and compiles resolver state. Doing that per call burns CPU and allocates heavily, defeating the caching STJ is designed around.
    - Consistency: a shared instance guarantees identical serialization behavior everywhere; per-call options risk drift.
    - Thread safety: JsonSerializerOptions is safe for concurrent serialization once fully configured, but mutating it while it's in use is unsafe (and can throw or produce races). Populate it completely at startup, then treat it as immutable. (In newer .NET you can also clone/freeze via options.MakeReadOnly()? — practically: build once, never mutate.)
    Reuse pattern: static readonly JsonSerializerOptions Defaults = new() { ... }; then Serialize/Deserialize against it, or register it in DI and inject it.

    Polymorphic (base/derived) serialization: annotate the base type with [JsonPolymorphic(TypeDiscriminatorPropertyName = "$type")] and mark each derived type with [JsonDerivedType(typeof(DerivedA), "a")] (optionally specifying the discriminator value/type). On serialize, STJ writes the discriminator alongside the payload; on deserialize it reads the discriminator and instantiates the matching derived type. Unknown discriminators cause an error unless handled. Interfaces can carry the same attributes (.NET 7+). Alternatively (or for cross-cutting control) write a custom JsonConverter<TBase> that inspects the runtime type and delegates to the appropriate converter. With source generation, all polymorphic types and discriminators must be declared in the context.

- id: dotnet-http-socket-exhaustion-01
  answer: |
    Three stages, and the flaw of each:

    (a) `using (var client = new HttpClient())` per request: disposing the client disposes its handler, but the underlying sockets are not freed immediately — they linger in TIME_WAIT (roughly 1–4 minutes depending on OS timers) while awaiting port reuse. Under sustained load this exhausts the ephemeral port range and you get SocketException ("Only one usage of each socket address..."). It also throws away connection pooling, forcing a fresh TCP (and TLS) handshake per request — slow and wasteful.

    (b) One shared `static`/singleton HttpClient: this fixes socket exhaustion because connections are pooled and reused, but it introduces a different bug — the pooled connections never re-resolve DNS. After a DNS change or failover (scale-out, blue/green, IP rotation), the client keeps hitting stale IPs indefinitely. So "just make it a singleton" trades one failure mode for another.

    (c) IHttpClientFactory: solves both. It pools and manages `HttpMessageHandler`s (named handlers are reused, so no socket exhaustion), AND it rotates handlers on `HandlerLifetime` (default 2 minutes). Each new handler cycle re-resolves DNS, so IP changes/failovers are picked up automatically. That rotation is the critical half — skipping it regresses you to stage (b).

    Important caveat: an HttpClient stays bound to the handler it was created with. If you cache a factory-created client (or a transient typed client) in a singleton or static field, you pin that handler — it never sees rotation and goes stale on DNS exactly like the static client. Request a fresh client per use instead (CreateClient each time, or inject a typed client per scope).
    Alternative: configure your own primary `SocketsHttpHandler` with `PooledConnectionLifetime` (e.g. a few minutes, tuned to your DNS TTL) so pooled connections themselves expire and re-resolve DNS; you can optionally disable factory rotation with `.SetHandlerLifetime(Timeout.InfiniteTimeSpan)`. Note `HandlerLifetime` (factory handler rotation) and `PooledConnectionLifetime` (socket pooling) are separate settings addressing different layers.

- id: dotnet-http-typed-clients-02
  answer: |
    Named clients: register multiple HTTP configurations under string names — services.AddHttpClient("payments")(c => c.BaseAddress = ...; c.DefaultRequestHeaders.Add(...)) — and resolve them on demand with factory.CreateClient("payments"). Flexible when many callers share a generic transport, but the configuration is scattered and callers must remember names/headers.
    Typed clients: register a concrete class (behind an interface) with its own HttpClient — services.AddHttpClient<IPaymentClient, PaymentClient>(c => { c.BaseAddress = ...; }); the class receives the configured HttpClient via constructor injection and is resolved with GetRequiredService<IPaymentClient>() (registered transient by default). You can also attach message handlers (auth, logging, resilience) to that specific client.

    Why prefer typed clients:
    - Encapsulation: URL construction, headers, retries, and API-shape logic live in one testable class instead of being duplicated at call sites.
    - Testability: depend on the interface and mock it (or use a fake HttpMessageHandler) in unit tests.
    - Isolation: each client has its own named-handler configuration, base address, and resilience pipeline — no cross-contamination between services.
    - Strong typing and DI integration: constructor injection, scoped/transient lifetime management handled by the framework.
    Use named clients for shared/generic transport or when you genuinely need dynamic selection at runtime; prefer typed clients for domain-specific HTTP services.

    One rule that matters: do NOT cache the typed client's HttpClient (or the typed client itself, if it holds the client) in a singleton/static field. An HttpClient stays bound to the handler it was created with, so pinning it defeats handler rotation and causes stale-DNS behavior like a static client. Inject the typed client per scope/use and create fresh clients per operation when long-lived retention isn't intended.

- id: dotnet-http-lifetime-dns-03
  answer: |
    The core mechanic: an HttpClient is bound to the HttpMessageHandler it was constructed with, and that handler owns the connection pool and DNS resolution behavior. IHttpClientFactory rotates handlers on HandlerLifetime (default 2 minutes) precisely so new handlers re-resolve DNS and pick up IP changes. But if you hold onto a factory-created client too long — caching it in a singleton or static field, or keeping a transient typed client alive indefinitely — you pin the original handler. That client never sees rotation, so its pooled connections keep using stale IPs after a DNS change or failover, behaving exactly like a naive static HttpClient. The fix is to request a fresh client per use (create it from the factory each time, or inject the typed client per scope) rather than caching it.

    The SocketsHttpHandler alternative: bypass reliance on factory rotation by supplying your own primary handler with explicit pooling controls:

    services.AddHttpClient("api")
        .ConfigurePrimaryHttpMessageHandler(() => new SocketsHttpHandler
        {
            PooledConnectionLifetime = TimeSpan.FromMinutes(5), // ~ DNS TTL
            PooledConnectionIdleTimeout = TimeSpan.FromMinutes(2,
            MaxConnectionsPerServer = 100,
        });

    PooledConnectionLifetime makes individual pooled connections expire after the given interval, forcing re-resolution of DNS on the next use — so DNS changes propagate even with a long-lived handler. You can then optionally disable factory handler rotation with .SetHandlerLifetime(Timeout.InfiniteTimeSpan) so the factory stops swapping handlers out from under you.

    Key distinction: HandlerLifetime (how often the factory replaces the whole handler) and PooledConnectionLifetime (how long an individual socket/connection lives inside a handler) are separate settings solving different problems. Tune PooledConnectionLifetime to roughly your DNS TTL; keep handler rotation (or connection lifetime) so neither layer freezes DNS indefinitely. Also remember MaxConnectionsPerServer caps concurrency per endpoint, and idle timeouts reclaim unused sockets.

- id: dotnet-http-resilience-04
  answer: |
    On .NET 8+ use the standard resilience pipeline from Microsoft.Extensions.Http.Resilience (Polly v8-based), chained onto AddHttpClient:

    builder.Services.AddHttpClient("api")
        .AddStandardResilienceHandler();   // retries + circuit breaker + timeouts, sane defaults

    Or compose your own with AddResilienceHandler:

    .AddResilienceHandler("custom", builder =>
    {
        builder.AddRetry(new HttpRetryStrategyOptions
        {
            MaxRetryAttempts = 3,
            BackoffType = DelayBackoffType.Exponential,
            UseJitter = true,
        });
        builder.AddCircuitBreaker(new HttpCircuitBreakerStrategyOptions { ... });
        builder.AddTimeout(new HttpTimeoutStrategyOptions { Timeout = TimeSpan.FromSeconds(30) });
    });

    AddStandardResilienceHandler gives you a total timeout, per-attempt timeout, retry with exponential backoff and jitter, and a circuit breaker configured for typical transient-failure patterns (HttpRequestException, 5xx/408/429-style responses). Do NOT mix in Polly v7 names for new code — WaitAndRetryAsync, AddPolicyHandler, PolicyHttpMessageHandler, and the old PolicyRegistry style are the legacy API; the v8/Polly-based strategies above are the current approach.

    Cancellation tokens: always flow a CancellationToken into the HTTP call — client.GetAsync(url, cancellationToken) or SendAsync(request, cancellationToken). The token propagates through the resilience pipeline: user cancellation aborts the attempt chain immediately (and is distinguished from a resilience timeout, which fires independently), and timeouts/completed attempts respect it. Pass the request's HttpContext.RequestAborted (or your own linked token) down, avoid swallowing OperationCanceledException indiscriminately (check token.IsCancellationRequested to tell user-cancel from timeout), and don't create clients/tokens that outlive the operation. For fire-and-forget background work, use a separate linked token with its own timeout rather than an aborted request token.

- id: dotnet-log-templates-01
  answer: |
    Because logging providers are structured, not textual. Writing logger.LogInformation("Order {OrderId} shipped", orderId) passes the message as a template plus named arguments, so each value is captured as a discrete field ({OrderId} = 12345) rather than baked into one string.

    Benefits over interpolation ($"..."):
    - Queryability: sinks (Serilog/Seq, Application Insights, OpenTelemetry, Elasticsearch) can filter, aggregate, and group by OrderId as a structured property. With interpolation the value is lost inside prose and can only be found by string matching.
    - Performance: the template/args form lets the provider skip formatting entirely when the level is filtered out (the composite-formatting cost is avoided; you still pay minor boxing for value-type args, but no string concatenation/formatting on suppressed logs). Interpolation evaluates eagerly regardless of log level, wasting CPU on discarded messages.
    - Consistency and localization: templates are provider-agnostic and can be localized; interpolated strings embed culture-dependent formatting at the call site.
    - Safety/clarity: named placeholders make it obvious what varies, reduce accidental inclusion of sensitive data in unstructured blobs, and pair naturally with scopes and LoggerMessage.

    Pattern: logger.LogInformation("Order {OrderId} shipped in {Elapsed:F2}ms", orderId, elapsedMs) — template with {NamedPlaceholder}, values as arguments. Reserve interpolation for cases where you genuinely need a computed string (and even then, prefer structured args). Also note: never log secrets/PII, and use levels appropriately so noisy info doesn't drown signal.

- id: dotnet-log-levels-02
  answer: |
    Levels in increasing severity: Trace < Debug < Information < Warning < Error < Critical (plus None to disable). Trace/Debug are diagnostic verbosity; Information is normal operational flow; Warning is suspicious-but-handled; Error is a failure; Critical is unrecoverable.

    Per-category filtering: every ILogger carries a category, by convention the fully-qualified type name (e.g. "Microsoft.EntityFrameworkCore.Database.Command"). Filtering is configured per category (and often per provider):
    - appsettings.json:
      "Logging": { "LogLevel": { "Default": "Information", "Microsoft": "Warning", "Microsoft.EntityFrameworkCore": "None", "Microsoft.EntityFrameworkCore.Database.Command": "Warning" } }
      (longest-prefix category match wins; "Default" is the fallback.)
    - Environment variable: Logging__Microsoft__EntityFrameworkCore__Database__Command=Warning (double underscore = hierarchy separator).
    - Code: builder.Logging.AddFilter("Microsoft.EntityFrameworkCore", LogLevel.None); or loggerFactory.AddFilter(category, level); or per-provider minimum level via provider.SimpleConsoleRunner? (practically: AddFilter is the lever).
    - Programmatic: services.AddLogging(b => b.AddFilter<Microsoft.Extensions.Logging.Console>("...", level)).

    Quietening EF Core specifically: EF Core emits a lot at Debug/Information (command text, transactions). Setting the "Microsoft.EntityFrameworkCore" (or the Database.Command subcategory) to Warning/None in appsettings or AddFilter silences it without touching application logs. Third-party libraries follow the same rule by category. Note that filtering happens before formatting in well-behaved providers, and LoggerMessage/source-gen paths still honor level checks. Also remember: raising Default to Warning hides your own Information logs too — scope exclusions narrowly to the noisy category.

- id: dotnet-log-highperf-03
  answer: |
    The LoggerMessage source generator ([LoggerMessage]) lets you declare a logging call as a static partial method with metadata attributes, and the generator writes the implementation at compile time:

    internal static partial class Log
    {
        [LoggerMessage(Level = LogLevel.Information, EventId = 1001, Message = "Order {OrderId} shipped")]
        public static partial void OrderShipped(ILogger logger, Guid orderId);
    }

    Call site: Log.OrderShipped(logger, orderId).

    Why it's preferred on hot paths versus calling logger.LogInformation directly:
    - Fewer allocations: direct calls box value-type arguments into object[] and allocate the params array; generated code passes arguments through typed channels (spans/cached delegates) and avoids the boxing/array churn.
    - No formatting when disabled: the generated method checks IsEnabled(level) first and returns immediately, so no composite formatting or string work happens for suppressed messages. (Interpolated strings, by contrast, always evaluate.)
    - Compile-time safety: the generator validates that placeholder count/types match the arguments — mismatches are build errors instead of runtime format exceptions or silent bugs.
    - Faster dispatch: it uses cached LoggerMessage.Define delegates (Action/Func forms) rather than re-resolving formatting paths per call, reducing overhead per log statement.
    - AOT/trim friendly and consistent across providers.

    Manual equivalent: LoggerMessage.Define<...>(level, eventId, "template") cached in a static field — same benefits, more boilerplate. Also available: LoggerMessage.DefineScope for BeginScope equivalents. Use plain LogInformation for cold/startup paths; reserve [LoggerMessage] for per-request/per-item hot paths where allocation and formatting cost show up in profiles.

- id: dotnet-log-scopes-otel-04
  answer: |
    Logging scopes (logger.BeginScope(...), or the LoggerExternalScopeProvider machinery): attach contextual properties to every log emitted inside a lexical/nested region, without repeating them on each call. You pass a template + values (BeginScope("Processing order {OrderId}", id)) or an IEnumerable<KeyValuePair<string,object>>; the scope is IDisposable and nests — inner scopes inherit and merge outer properties. Providers render scope state alongside the message, so Seq/App Insights/OTel show OrderId, CorrelationId, TenantId, UserId, etc. on every log line in that region. Typical uses: request/correlation IDs, tenant/user context, operation names, and attaching trace context to logs. (BeginScope also feeds LoggerMessage.DefineScope-generated scope helpers.)

    Distributed tracing and metrics at a high level — .NET's story is OpenTelemetry (.NETDI + System.Diagnostics):
    - Tracing: ActivitySource + Activity (from System.Diagnostics) create spans; ASP.NET Core, HttpClient, EF Core, and GrpcClient are instrumented automatically (Microsoft.Extensions.Telemetry / OpenTelemetry.Instrumentation.AspNetCore/HttpClient/EntityFrameworkCorePackages). Spans carry W3C TraceContext (traceparent/tracestate) headers that propagate across services, plus Baggage for key-value context. You configure a tracer provider, resource (service.name etc.), sampler, and an exporter (OTLP, Zipkin, Jaeger, Prometheus, console) via builder.Services.AddOpenTelemetry().WithTracing(...).
    - Metrics: Meter + instruments (Counter, Histogram, Gauge, ObservableCounter/Gauge) from System.Diagnostics.Metrics; a meter provider exports periodically (pull via Prometheus scrape endpoint or push via OTLP). AddOpenTelemetry().WithMetrics(...) wires instruments and exporters.
    - Logs bridge: OpenTelemetry.Logs converts ILogger records into OTLP log output and enriches them with the current Activity's TraceId/SpanId, so logs, traces, and metrics correlate in the backend (Grafana/Loki+Tempo, App Insights, Honeycomb, etc.).
    Net: scopes give logs structure; OpenTelemetry gives you standardized traces/metrics/logs with automatic instrumentation, configurable sampling/exporting, and cross-service correlation via trace context propagation.
```
