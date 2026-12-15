- id: nestjs-modules-01
  answer: |
    A Nest module is an encapsulation and organizational boundary for a cohesive
    feature area: its providers, controllers, and shared dependencies. Nest
    constructs and manages instances within that module graph. In @Module()
    metadata, imports declares other modules whose exported providers this
    module may use; controllers declares HTTP (or other transport) controllers
    instantiated in this module; providers declares injectable classes or
    custom provider definitions available for injection inside this module;
    and exports declares the subset of this module's providers (or imports)
    made visible to importing modules.
- id: nestjs-modules-02
  answer: |
    UsersModule must import AuthModule in its imports array, and AuthModule
    must list AuthService in its exports array. Merely registering
    AuthService as a provider inside AuthModule is encapsulation: it is
    private to AuthModule unless exported. If the export or import is
    forgotten, Nest cannot resolve AuthService in UsersModule and startup
    generally fails with an unknown-dependencies/resolution error.
- id: nestjs-modules-03
  answer: |
    A dynamic module is a module definition computed by a static method that
    returns a ModuleDefinition containing normal module metadata plus dynamic
    providers, imports, exports, and optionally global/a module class. By
    convention, forRoot() configures the root, usually singleton or global
    infrastructure instance, such as a database connection or a client
    configured once. forFeature() configures feature-scoped pieces for a
    particular consuming module, such as registering selected entities or
    repositories. This is a convention of API shape and intended lifetime,
    rather than behavior specially enforced by the decorator.
- id: nestjs-modules-04
  answer: |
    @Global() marks a module's exported providers as available to every
    module in the application without each module importing that module.
    It should be used sparingly because it creates hidden, implicit
    dependencies, couples unrelated modules to the global module, makes the
    encapsulation graph and refactoring harder to understand, and can make
    tests or module reuse less isolated. Explicit imports normally make
    dependencies clearer.
- id: nestjs-di-01
  answer: |
    @Injectable() marks a class as managed by Nest's dependency-injection
    container and records injectable metadata. The class is registered in a
    module's providers array (often under its class token). When Nest creates
    an instance, it reflects constructor parameter types (normally using
    emitted decorator metadata), recursively resolves each parameter token
    from the applicable module context, constructs dependencies in dependency
    order, and passes them through constructor injection. For interfaces,
    values, or ambiguous dependencies, an explicit token or @Inject(token)
    is needed.
- id: nestjs-di-02
  answer: |
    Register a custom provider in a module's providers array with a token
    such as a string, symbol, class, or InjectionToken, for example
    { provide: 'APP_CONFIG', useValue: configObject }. A third-party instance
    can likewise be supplied with useValue, and a computed/third-party value
    can be built with useFactory. Inject it by decorating the constructor
    parameter, for example constructor(@Inject('APP_CONFIG') config: Config) {}.
    The @Inject decorator is essential because a plain object, string, or
    interface has no injectable class type for reflection to use.
- id: nestjs-di-03
  answer: |
    DEFAULT scope creates one instance for the application lifetime, shared
    by all injections. REQUEST scope creates a new instance for each incoming
    request, shared among the components participating in that request
    tree/context. TRANSIENT scope creates a new instance at every injection
    point. DEFAULT is the default and normally recommended because it is the
    most efficient and straightforward model for stateless services; shared
    state, if needed, should be modeled deliberately rather than by making
    services per-request by default.
- id: nestjs-di-04
  answer: |
    REQUEST scope bubbles: if a provider depends on a request-scoped
    provider or injects REQUEST, Nest must make that provider (and providers
    that depend on it, transitively) request-scoped so each request receives
    a fresh, correctly contextualized instance graph. This loses the
    one-instance-for-the-process efficiency of singletons and causes repeated
    construction per request, potentially increasing CPU, memory, and
    garbage-collection pressure. TRANSIENT does not behave the same way:
    a new transient instance is created for each injection, but simply
    depending on a transient provider does not force the dependent provider
    to become transient; a singleton dependent receives its transient
    instance when the singleton is constructed and then keeps that instance.
- id: nestjs-routing-01
  answer: |
    @Controller('cats') sets the controller's base route prefix, so its
    routes are mounted under /cats. @Get(), @Post(), and similar method
    decorators associate a handler with an HTTP method and an additional
    path relative to that prefix. @Param() extracts path parameters such as
    :id, @Query() extracts URL query-string values, and @Body() extracts
    the parsed request body (for a typical HTTP adapter, after body parsing)
    and passes those values to the handler as arguments.
- id: nestjs-routing-02
  answer: |
    A path parameter is declared in the route string, for example
    @Get(':id') for /cats/:id, and combined with a nested sub-path as
    @Get(':id/photos') or @Controller('cats') plus @Get(':id/photos') for
    /cats/:id/photos. NestJS 11, using Express 5/path-to-regexp v8 in the
    default Express integration, changed wildcard syntax: an unnamed '*'
    wildcard is no longer accepted in the old way and wildcards must be
    named, for example '*splat' / '/*splat' style depending on adapter
    syntax. I am less certain of the exact adapter-specific spelling beyond
    the requirement to name the wildcard.
- id: nestjs-routing-03
  answer: |
    A DTO class exists at runtime, unlike a TypeScript interface, which is
    erased during compilation. Runtime class metadata enables ValidationPipe
    and class-validator to inspect decorated properties, class-transformer
    to instantiate and transform plain objects into class instances, and
    tools such as Swagger/OpenAPI reflection to discover property types and
    decorators. Classes also provide a concrete metatype for pipes to target.
- id: nestjs-routing-04
  answer: |
    By default, GET handlers return 200 and POST handlers return 201; other
    successful methods ordinarily default to 200. Use @HttpCode(status) on
    the handler to override the success status. Nest awaits a returned
    Promise and uses its resolved value as the response. If the handler
    returns an RxJS Observable, Nest subscribes to it and serializes its
    emitted value (normally the final/last-collated emitted value according
    to Nest's handling) as the response. Returned values are serialized by
    the HTTP adapter, typically as JSON.
- id: nestjs-lifecycle-01
  answer: |
    OnModuleInit (onModuleInit) fires during module/provider initialization,
    after instances have been constructed, and is a place for module-local
    startup work. OnApplicationBootstrap (onApplicationBootstrap) fires
    later, after all modules have completed their OnModuleInit phase and the
    application/module graph is fully initialized, shortly before the
    application is ready to serve traffic. Thus cross-module work that needs
    the whole graph initialized belongs in OnApplicationBootstrap.
- id: nestjs-lifecycle-02
  answer: |
    The shutdown-related lifecycle hooks are OnModuleDestroy
    (onModuleDestroy), BeforeApplicationShutdown
    (beforeApplicationShutdown, which receives the shutdown signal), and
    OnApplicationShutdown (onApplicationShutdown, also receiving the signal).
    In Nest's documented lifecycle order they occur as onModuleDestroy,
    then beforeApplicationShutdown, then onApplicationShutdown during
    shutdown. Calling app.enableShutdownHooks() registers signal handling
    so hooks fire on signals such as SIGTERM and SIGINT; without enabling
    shutdown hooks, process termination does not reliably run them.
- id: nestjs-lifecycle-03
  answer: |
    Destroy/shutdown hooks generally run in the reverse of initialization
    dependency order, unwinding dependents before their dependencies, so
    A, then B, then C in the stated example. I am unsure whether NestJS 11
    introduced that reversal or merely aligned/documented existing behavior;
    do not treat the version-change detail as certain from this answer.
- id: nestjs-lifecycle-04
  answer: |
    Initialization hooks are triggered by Nest during application creation
    and initialization, notably through app.init() or implicitly during
    app.listen()/bootstrap. Nest awaits hooks that return a Promise before
    proceeding to later lifecycle phases and readiness; asynchronous
    initialization work therefore delays startup completion. Hooks are
    generally awaited in lifecycle sequence.
- id: nestjs-validation-01
  answer: |
    ValidationPipe validates incoming plain objects against a DTO class and
    can transform them into instances of that DTO class. It relies primarily
    on class-validator for decorator-based validation and class-transformer
    for plain-object-to-class transformation and type conversion. Apply it
    globally with app.useGlobalPipes(new ValidationPipe(...)) on the created
    Nest application, or equivalently register it through APP_PIPE in a
    module.
- id: nestjs-validation-02
  answer: |
    whitelist: true strips properties from the incoming object that have no
    validation decorators on the DTO. forbidNonWhitelisted: true instead
    causes a validation error when such undecorated properties are present
    (and is normally used together with whitelist). These options reduce
    mass-assignment risk by preventing clients from smuggling unexpected
    fields into handlers/services and make the accepted DTO contract explicit.
- id: nestjs-validation-03
  answer: |
    transform: true enables class-transformer conversion of the plain input
    into an instance of the target DTO class, applying transformations such
    as @Type(() => Number), defaults, and nested-object conversion. For
    primitive parameters, ValidationPipe can convert based on the reflected
    metatype: for example, a @Param('id') declared as number can receive the
    number 123 rather than the raw string '123' when transformation is
    enabled. DTO property conversion still depends on the declared/reflected
    type or explicit transformation metadata.
- id: nestjs-validation-04
  answer: |
    A built-in pipe such as ParseIntPipe transforms and validates a single
    input value before the handler: it converts a numeric string parameter
    to an integer and throws a Bad Request exception if conversion fails.
    A globally registered pipe applies to applicable parameters throughout
    the application, whereas a pipe bound to one route parameter or handler
    applies only there. The bound form is more targeted and predictable and
    avoids applying transformations/validation to unrelated inputs; the
    global form provides consistent app-wide policy.
- id: nestjs-guards-01
  answer: |
    A guard decides whether a request is allowed to proceed before the route
    handler runs. It implements CanActivate with canActivate(context),
    returning boolean, Promise<boolean>, or Observable<boolean>. Returning
    true allows the request to continue; returning false causes Nest to deny
    it, ordinarily by throwing ForbiddenException (403). Guards access the
    HTTP request and route/handler metadata through ExecutionContext.
- id: nestjs-guards-02
  answer: |
    The normal order is: middleware, then guards, then interceptors'
    pre-handler logic, then pipes, then the route handler, then
    interceptors' post-handler logic, with exception filters handling errors
    thrown through the pipeline. Interceptors wrap execution around the
    handler: code before next.handle() effectively runs before the handler
    (after guards and around pipes/handler), and code subscribed to the
    returned Observable runs after the handler produces its result.
- id: nestjs-guards-03
  answer: |
    An interceptor implements NestInterceptor and its
    intercept(context, next) method, where next.handle() returns an
    Observable representing the rest of the handler pipeline. Interceptors
    are good for wrapping/caching calls, logging or timing execution,
    transforming or wrapping responses, enforcing timeouts, and applying
    cross-cutting behavior before and/or after handlers.
- id: nestjs-guards-04
  answer: |
    A custom decorator such as @Roles('admin') commonly calls
    SetMetadata('roles', ['admin']) on the handler or class. The guard
    injects Reflector and reads that metadata with reflector.get('roles',
    context.getHandler()) (or getAllAndOverride/getAllAndMerge when class-
    and handler-level metadata must be considered), then compares required
    roles with roles on the authenticated user, commonly request.user.
- id: nestjs-filters-01
  answer: |
    HttpException is Nest's base HTTP error class, carrying a response body
    and HTTP status code. Built-in exceptions such as BadRequestException,
    UnauthorizedException, and NotFoundException extend it with preset
    statuses and default messages. Throwing one produces an HTTP error
    response for that status, ordinarily JSON containing fields such as
    message, error, and statusCode, and prevents normal handler success.
- id: nestjs-filters-02
  answer: |
    Decorate the filter class with @Catch(ExceptionClassOrTypes) and make it
    implement ExceptionFilter. Its catch(exception, host) method receives
    the thrown exception and an ArgumentsHost; for HTTP use,
    host.switchToHttp() provides getRequest() and getResponse() so the
    filter can format and send the error response.
- id: nestjs-filters-03
  answer: |
    Exception filters resolve in the opposite specificity order from guards,
    interceptors, and pipes: route/handler-level filters are considered
    first, then controller-level filters, then global filters. The first
    matching filter that catches the exception handles it. Register a global
    filter with app.useGlobalFilters(new MyFilter()) or by providing
    { provide: APP_FILTER, useClass: MyFilter }.
- id: nestjs-filters-04
  answer: |
    If the thrown value is not an HttpException and no custom/global filter
    handles it, Nest's default behavior treats it as an unexpected internal
    error: the client receives a 500 Internal Server Error response with a
    generic message such as 'Internal server error', rather than leaking the
    original Error object's message/stack by default.
- id: nestjs-providers-01
  answer: |
    Use an async custom provider, typically
    { provide: DB_CONNECTION, useFactory: async (...) => { const conn =
    await createConnection(...); return conn; }, inject: [...] }.
    Dependencies in inject are passed to the factory. Nest awaits the factory
    during module initialization, so the resolved value (not the Promise) is
    injected and the application is not ready until the async provider has
    completed, assuming initialization is awaited normally.
- id: nestjs-providers-02
  answer: |
    useValue supplies an already-created fixed value or instance (useful for
    constants, configuration objects, third-party instances, and mocks); Nest
    does not construct it through DI. useClass tells Nest to instantiate a
    particular class for a token, useful when mapping an abstraction/token
    to a concrete implementation that itself needs injected dependencies.
    useFactory calls a function, optionally with injected dependencies and
    optionally asynchronously, to compute the provided value; use it for
    dynamic construction, third-party factories, async setup, or conditional
    creation logic.
- id: nestjs-providers-03
  answer: |
    ConfigModule.forRoot() loads and merges configuration sources, commonly
    .env files via dotenv and objects returned by load functions, validates
    and exposes them through an injectable ConfigService (configService.get/
    getOrThrow), and can support a registered/validated schema. isGlobal:
    true makes ConfigModule's exported providers, notably ConfigService,
    available in every module without each module importing ConfigModule.
    Without isGlobal, modules that need ConfigService must import
    ConfigModule themselves.
- id: nestjs-providers-04
  answer: |
    Use Test.createTestingModule({ controllers: [...], providers: [...] })
    from @nestjs/testing, await .compile(), then retrieve instances with
    moduleRef.get(Token) or create a test Nest application. Replace a real
    provider with .overrideProvider(Token).useValue(mock) (or useFactory/
    useClass where appropriate) before .compile(); after compilation,
    moduleRef.get(Token) returns the mock, and overriding the original
    provider prevents its real construction/dependencies from being used in
    the test module.
