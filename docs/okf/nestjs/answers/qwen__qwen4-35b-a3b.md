# nestjs knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: nestjs-modules-01
  answer: |
    The @Module() metadata declares a module's composition:
    - imports: other modules whose exported providers this module needs.
    - controllers: controller classes that own route handlers for this module.
    - providers: injectable services/factories/values that can be injected within the module.
    - exports: which of this module's providers are visible to modules that import it.
    A Nest module is an @Module()-decorated class that acts as the basic organizational
    unit of the app: it groups related controllers, providers, and configuration into a
    cohesive, encapsulated unit and wires dependencies through the DI container.

- id: nestjs-modules-02
  answer: |
    For UsersModule to inject AuthService, three things must hold:
    1. AuthService is listed in AuthModule's providers.
    2. AuthService is listed in AuthModule's exports (so it crosses the encapsulation boundary).
    3. UsersModule imports AuthModule in its imports array.
    If you forget to export it (or forget to import AuthModule), the provider stays
    encapsulated inside AuthModule and Nest cannot resolve the dependency. At bootstrap it
    throws an error like "Nest can't resolve dependencies of the UsersController (?)" — the
    argument is not available in the current context.

- id: nestjs-modules-03
  answer: |
    A dynamic module is one whose metadata is produced at runtime by a static factory method
    rather than being fully static, so it can accept options at import time. That method
    (conventionally forRoot(), forFeature(), forRootAsync()) returns a DynamicModule object
    like { module: TheClass, imports, providers, exports }.
    Convention:
    - forRoot(): configures the root / app-wide setup. It registers core providers and
      connections that should exist once for the whole app (e.g. ConfigModule.forRoot(),
      MongooseModule.forRoot()), usually imported a single time in AppModule.
    - forFeature(): registers feature/module-scoped providers that depend on the root and can
      be called multiple times to create separate scopes for different features (e.g.
      MongooseModule.forFeature([UserSchema]) registers a model within one module's scope).
    In short: forRoot = global/root configuration; forFeature = per-feature scoping.

- id: nestjs-modules-04
  answer: |
    @Global() marks a module as global: any providers it exports become available
    application-wide without each consuming module having to import it. You typically apply it
    to a dedicated module (e.g. a global ConfigModule) and register it once.
    Use it sparingly because it breaks Nest's encapsulation and explicit dependency graph —
    dependencies become implicit, which makes the codebase harder to understand, refactor, and
    test, and can hide coupling between modules. Explicit imports keep the dependency structure
    clear and intentional.

- id: nestjs-di-01
  answer: |
    Nest uses reflect-metadata to read TypeScript's emitted design-type metadata. When you mark
    a class @Injectable() and register it in a module's providers array, Nest's IoC container
    takes responsibility for instantiating it. When another class lists it as a constructor
    parameter, Nest reads the parameter's design type (via design:paramtypes) to determine the
    token to resolve, then looks that token up — first in the current module's providers, then
    in providers exported by imported modules, then in global modules. It instantiates the
    dependency (singleton by default) and injects the instance into the constructor. If the type
    isn't a resolvable class (e.g. an interface or a non-class value), you supply an explicit
    token with @Inject(TOKEN).

- id: nestjs-di-02
  answer: |
    Register it with a custom token using the provide + useValue/useFactory form, then inject
    with @Inject(TOKEN):

    const CONFIG = 'CONFIG';
    @Module({
      providers: [{ provide: CONFIG, useValue: { url: '...' } }],
      exports: [CONFIG],
    })
    export class AppModule {}

    @Injectable()
    export class MyService {
      constructor(@Inject(CONFIG) private config: AppConfig) {}
    }

    The token can be a string, a Symbol, or even a class used as a token. For computed or async
    values, use useFactory (with optional inject).

- id: nestjs-di-03
  answer: |
    The three scopes:
    - DEFAULT (singleton): one instance per application/module context, created once and shared.
    - REQUEST: a new instance per incoming HTTP request.
    - TRANSIENT: a new instance every time it's injected (per injection point).
    DEFAULT/singleton is the default and is recommended because it's the most efficient: a single
    shared instance means less memory allocation and less garbage-collection pressure, and it suits
    stateless services. REQUEST scope is discouraged for performance reasons (new instance per
    request).

- id: nestjs-di-04
  answer: |
    Nest resolves the dependency graph transitively. If provider A depends on a request-scoped
    provider B, then A must be created per-request to receive a fresh B, so the request scope
    propagates upward through A's consumers — effectively making the chain request-scoped (Nest
    won't let a singleton hold a request-scoped instance). Performance implication: each request
    creates fresh instances, increasing memory allocation and GC pressure and removing instance
    reuse/caching, so throughput drops.
    TRANSIENT does not propagate scope the same way — it simply creates a new instance at each
    injection point without forcing its consumers to become request-scoped. (I'm less certain
    about the exact transient semantics, so flagging that.)

- id: nestjs-routing-01
  answer: |
    @Controller('cats') sets the base route prefix for the controller — every handler inside it
    is mounted under /cats. The HTTP-method decorators (@Get(), @Post(), @Put(), @Delete(),
    @Patch(), etc.) bind an HTTP verb and an optional sub-path to a handler method.
    - @Param('id') extracts a named path parameter from the URL (e.g. /cats/:id).
    - @Query('key') extracts a query-string parameter.
    - @Body() extracts the parsed request body.
    Nest matches an incoming request's method + path against the registered route table and
    dispatches it to the matching handler, passing the extracted values as arguments.

- id: nestjs-routing-02
  answer: |
    A path parameter is declared in the route path with :name and read with @Param('name'):
    @Get(':id') findOne(@Param('id') id: string). A nested sub-path is built by combining the
    controller prefix with the handler path, e.g. @Controller('cats') + @Get(':id/toys') yields
    /cats/:id/toys, or @Get('users/:id/toys') for deeper nesting.
    Wildcard routes changed in NestJS 11: because NestJS 11 moved to Express 5 (path-to-regexp
    v8), an anonymous wildcard * is no longer valid — wildcards must be named, e.g.
    @Get('{*splat}') (or *splat) instead of @Get('*'). (I'm confident about the named-wildcard
    requirement but less sure of the exact recommended syntax.)

- id: nestjs-routing-03
  answer: |
    TypeScript interfaces are erased at compile time — they produce no runtime JavaScript, so
    there's no runtime object for decorators to attach to and no runtime type to inspect. Nest's
    validation (class-validator) and transformation (class-transformer) need a real runtime
    class: decorators like @IsString()/@IsNotEmpty() are applied to class properties, and
    transform: true can instantiate the class and convert its fields. A class exists at runtime
    (and carries design:paramtypes metadata via emitDecoratorMetadata), so the ValidationPipe and
    pipes can validate and transform it. An interface would vanish before validation runs.

- id: nestjs-routing-04
  answer: |
    The default HTTP status is 200 (OK). You override it with the @HttpCode(201) decorator (or by
    taking full control with @Res()), e.g. @Post() + @HttpCode(201) for creation.
    If a handler returns a Promise, Nest awaits it and sends the resolved value as the response
    body. If it returns an Observable (RxJS), Nest subscribes to it and emits the value(s) as the
    response — for a single emission it sends that value; for a stream it can stream the response
    (e.g. SSE). So both Promise and Observable returns are handled transparently.

- id: nestjs-lifecycle-01
  answer: |
    onModuleInit() (from OnModuleInit) fires during the initialization phase, after that module's
    providers have been instantiated — it's called per-module as the app initializes (in dependency
    order). onApplicationBootstrap() (from OnApplicationBootstrap) fires after ALL modules have
    finished initializing, once the whole application is bootstrapped and just before it starts
    listening.
    Use onModuleInit for module-level setup that only needs that module's own providers; use
    onApplicationBootstrap for work that requires the entire application to be ready (e.g. seeding
    data after all modules are up, or connecting to services that depend on other modules).

- id: nestjs-lifecycle-02
  answer: |
    The shutdown hooks are beforeApplicationShutdown() (from BeforeApplicationShutdown) and
    onModuleDestroy() (from OnModuleDestroy). Order: beforeApplicationShutdown() is called first
    (before the app shuts down / before connections close; it receives the exit signal), then
    onModuleDestroy() is called as modules are destroyed.
    To have them fire on OS signals like SIGTERM/SIGINT, you must enable shutdown hooks with
    app.enableShutdownHooks(); otherwise they only run when you call app.close() manually. (I'm
    confident about the two hooks and the enable requirement; the exact relative order I'm stating
    from the "before" semantics.)

- id: nestjs-lifecycle-03
  answer: |
    Destroy hooks run in the reverse of the initialization order — a stack-like LIFO. If init runs
    C -> B -> A, destroy runs A -> B -> C (the last-initialized module is destroyed first).
    Regarding NestJS 11: I'm not fully certain whether the ordering changed in that version;
    reverse ordering is the expected/correct behavior, and I don't want to assert a specific 11
    change I can't confirm. (Flagging uncertainty here.)

- id: nestjs-lifecycle-04
  answer: |
    The init hooks (onModuleInit, onApplicationBootstrap) are triggered by the application
    initialization process — specifically by calling app.init(), or automatically by app.listen()
    (which calls init internally) / when the app is bootstrapped.
    Yes, Nest waits for async hooks: if a lifecycle hook returns a Promise, Nest awaits it before
    continuing to the next hook/step, so the app won't become ready until async initialization
    completes.

- id: nestjs-validation-01
  answer: |
    The built-in ValidationPipe validates and transforms incoming request data (body, query,
    params) against DTO classes decorated with class-validator rules, rejecting invalid payloads
    (400) and optionally transforming them. It relies on two libraries: class-validator (the
    validation decorators/rules like @IsString, @IsNotEmpty) and class-transformer (for
    transforming/plainToClass and type conversion).
    Apply it app-wide in main.ts with app.useGlobalPipes(new ValidationPipe()) (you can pass
    options), or per-controller/per-route.

- id: nestjs-validation-02
  answer: |
    whitelist: true strips any properties that aren't decorated/whitelisted in the DTO — unknown/
    extra fields are removed from the object instead of being passed through.
    forbidNonWhitelisted: true goes further: instead of silently stripping unknown properties, it
    throws a validation error (400 Bad Request) when non-whitelisted properties are present.
    Use them to enforce a strict DTO contract and prevent mass-assignment / unexpected or malicious
    extra fields from being accepted into your handlers.

- id: nestjs-validation-03
  answer: |
    transform: true makes the pipe transform the incoming plain JSON into a class instance (using
    class-transformer), applying @Type() decorators and converting field types according to the
    DTO's metadata.
    For a @Param('id') typed as number, the route value arrives as a string (e.g. "42"); with
    transformation enabled (and implicit conversion / type metadata), it gets converted to the
    number 42. Note: converting a primitive route param to a number generally relies on
    enableImplicitConversion: true (or an explicit @Type(() => Number) / ParseIntPipe); transform:
    true alone primarily handles object->class transformation.

- id: nestjs-validation-04
  answer: |
    Built-in pipes like ParseIntPipe (also ParseFloatPipe, ParseBoolPipe, ParseUUIDPipe,
    ParseArrayPipe, DefaultValuePipe) transform and validate a single value: ParseIntPipe converts
    a string to an integer and throws a BadRequestException (400) if it isn't a valid integer (or
    is out of the configured min/max range).
    Practical difference: a globally-registered pipe (via useGlobalPipes) runs on every route/
    argument across the whole application, so it's broad and applies everywhere (good for uniform
    validation, but it affects all handlers and can be a performance/over-application concern). A
    pipe bound to a single route parameter (e.g. @Param('id', ParseIntPipe)) runs only for that
    specific argument/route — it's targeted, explicit, and only affects that one value.

- id: nestjs-guards-01
  answer: |
    A guard decides, based on conditions at the system level (authentication, authorization, roles,
    permissions), whether a given request will be handled by the route handler. It implements the
    CanActivate interface, whose method is canActivate(context: ExecutionContext): boolean |
    Promise<boolean>.
    The return value controls the request: true lets the request continue down the pipeline (to the
    next guard, then pipes and the handler); false (or throwing an exception) blocks it, typically
    resulting in a 403 Forbidden (or 401 if the failure is authentication-related). Guards run after
    middleware and before interceptors/pipes/the handler.

- id: nestjs-guards-02
  answer: |
    The request pipeline order is:
    Middleware -> Guards -> Interceptors (pre-handler) -> Pipes -> Route handler (controller) ->
    Interceptors (post-handler / response mapping) -> Exception filters.
    (Exception filters are invoked whenever an exception is thrown at any stage.)
    Interceptors run relative to the handler by wrapping it: the code before next.handle() in
    intercept() executes before the route handler, and the code after (the returned/mapped
    Observable) executes after the handler completes but before the response is sent. So
    interceptors "surround" the handler.

- id: nestjs-guards-03
  answer: |
    An interceptor is an AOP construct that wraps the route handler, adding behavior before and/or
    after the handler runs. It implements the NestInterceptor interface with the method
    intercept(context: ExecutionContext, next: CallHandler): Observable<any>.
    Two good uses:
    1. Logging / measuring request execution time (and adding correlation IDs).
    2. Transforming the response (or request) data, e.g. serialization, caching, retry, timeout,
       or adding headers/compression.

- id: nestjs-guards-04
  answer: |
    The custom decorator attaches metadata using SetMetadata from @nestjs/core, e.g.
    @Roles(...roles: string[]) { return SetMetadata('roles', roles); } applied to a handler or
    controller.
    The guard reads it by injecting Nest's Reflector class and calling
    reflector.getAllAndOverride<string[]>('roles', [context.getHandler(), context.getClass()]) —
    which checks the route handler first, then the controller class, and returns the metadata (or
    undefined). The class used to read the metadata is Reflector (from @nestjs/core).

- id: nestjs-filters-01
  answer: |
    HttpException is the base class for all HTTP exceptions in NestJS. The built-in exception
    classes — BadRequestException (400), UnauthorizedException (401), NotFoundException (404),
    ForbiddenException (403), InternalServerErrorException (500), etc. — all extend HttpException,
    inheriting its status/message/error fields and getStatus()/getResponse() behavior.
    Throwing one is caught by Nest's exception filter, which produces an HTTP response with that
    status code and a JSON body (typically { statusCode, message, error }), instead of an unhandled
    crash.

- id: nestjs-filters-02
  answer: |
    Write a custom filter with the @Catch() decorator (optionally scoped to specific exception
    types, e.g. @Catch(HttpException) or @Catch() for everything) and implement the ExceptionFilter
    interface. Its method is catch(exception: any, host: ArgumentsHost).
    The catch method receives the thrown exception as its first argument and an ArgumentsHost as
    the second. Inside, you typically do host.switchToHttp() to get the Request/Response, then set
    the status and send a body, e.g.
    response.status(exception.getStatus()).json({...}).
    Register it with app.useGlobalFilters(...) or the APP_FILTER provider.

- id: nestjs-filters-03
  answer: |
    Exception filters resolve in the reverse order compared to guards/interceptors/pipes:
    route-scoped -> controller-scoped -> global (most specific first), so the most specific filter
    handles the exception.
    To register a global filter, call app.useGlobalFilters(new MyExceptionFilter()) in main.ts, or
    provide it via the APP_FILTER token in a module: { provide: APP_FILTER, useClass:
    MyExceptionFilter }.

- id: nestjs-filters-04
  answer: |
    A plain Error is not an HttpException, so Nest's built-in filters handle it via the
    internal-server-error path (InternalServerExceptionFilter). The client receives an HTTP 500
    (Internal Server Error) response, typically a JSON body like
    { "statusCode": 500, "message": "Internal Server Error" }.
    The actual error message/stack trace is hidden in production (for security) but may be surfaced
    in development/non-production environments. So the client gets a generic 500, not your error
    details.

- id: nestjs-providers-01
  answer: |
    Create an async provider with useFactory that returns a Promise (optionally with inject for
    dependencies):

    {
      provide: 'DB_CONNECTION',
      useFactory: async () => await createConnection(config),
      inject: [CONFIG_TOKEN],
    }

    Yes, Nest waits for it: during the initialization phase (app.init() / before listen), the IoC
    container resolves async providers and awaits their Promises, so the application isn't ready
    (and lifecycle hooks complete) only after the Promise resolves. This is how DB connections and
    other async resources are safely established before the app serves traffic.

- id: nestjs-providers-02
  answer: |
    - useValue: supplies an already-existing value/instance directly (a config object, constant, or
      pre-built instance). Nest does not construct it. Pick it when the value is ready-made and
      static.
    - useClass: tells Nest to instantiate the given class itself via the DI container (constructor
      injection applies). Pick it for the common case where the provider is a class Nest should
      manage.
    - useFactory: computes the value with a factory function, with optional inject to pull in other
      providers. Pick it when the value needs complex logic, async initialization (returning a
      Promise), or combining several dependencies.

- id: nestjs-providers-03
  answer: |
    @nestjs/config's ConfigModule (via ConfigModule.forRoot()) loads configuration from .env
    file(s) and/or process.env, and exposes it through the injectable ConfigService. You inject
    ConfigService and read values with methods like configService.get<string>('KEY'),
    get<number>('PORT'), etc.
    Setting isGlobal: true (i.e. ConfigModule.forRoot({ isGlobal: true })) registers the module as
    @Global(), so its exported ConfigService is available throughout the entire application without
    each module having to import ConfigModule. Without it, every consuming module must import
    ConfigModule (or the relevant config feature module) to inject ConfigService.

- id: nestjs-providers-04
  answer: |
    Use Test.createTestingModule() from @nestjs/testing to build a module for a unit test, then
    override a provider with a mock and compile:

    const moduleRef = await Test.createTestingModule({
      providers: [UsersService, DatabaseService],
    })
      .overrideProvider(DatabaseService)
      .useValue({ findAll: () => Promise.resolve([]) }) // or .useClass(MockDatabase)
      .compile();

    const service = moduleRef.get(UsersService);

    You can also use getTestingModule() for a quick module, overrideModule() to swap whole modules,
    and jest.fn()/jest.Mock for mock methods. .compile() builds the testing module and .get()
    retrieves instances.
```
