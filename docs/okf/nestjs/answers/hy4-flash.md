- id: nestjs-modules-01
  answer: |-
    `@Module()` is a class decorator that marks a class as a Nest module and declares its metadata:
    - `imports`: other modules whose exported providers this module needs.
    - `controllers`: controller classes Nest must instantiate and register routes for.
    - `providers`: classes/factories/values instantiated by Nest's DI container and scoped to this module.
    - `exports`: the subset of this module's providers (or re-exported modules) visible to modules that import it.

    A module groups related controllers, services, and providers into a cohesive, encapsulated unit. It defines the DI scope and encapsulation boundary: providers are private to their module unless exported, and Nest builds the application's dependency graph from the module tree. Every app has at least a root module.
- id: nestjs-modules-02
  answer: |-
    `AuthModule` must list `AuthService` in its `exports` array, and `UsersModule` must list `AuthModule` in its `imports` array. Merely providing `AuthService` in `AuthModule` keeps it private; merely adding `AuthService` to `UsersModule`'s `providers` creates a separate instance in the wrong module (usually not what you want, and it will fail if `AuthService` has its own unmet dependencies).

    If you forget the export/import, Nest fails at bootstrap with a dependency resolution error: "Nest can't resolve dependencies of the UsersService (?). Please make sure that the argument AuthService at index [0] is available in the UsersModule context", along with hints about exporting it from AuthModule or importing AuthModule.
- id: nestjs-modules-03
  answer: |-
    A dynamic module is a module whose metadata is produced at runtime by a static method on the module class, returning a `DynamicModule` object (or a Promise of one) containing `module` plus the normal `imports`, `controllers`, `providers`, `exports`, optionally `global`. This lets a module register providers configured by caller-supplied options, environment, or async setup.

    By convention, `forRoot(options)` is called once at the application root (e.g. `AppModule`) to register the core/root configuration and providers, often making the module global; `forFeature(...)` is called in individual feature modules to register feature-specific providers, entities, repositories, or schemas that build on the `forRoot` setup (e.g. `TypeOrmModule.forFeature([User])`). This separation is a convention, not enforced by Nest.
- id: nestjs-modules-04
  answer: |-
    `@Global()` marks a module as global: its exported providers are available to every module in the application without importing it. It is implemented by setting `global: true` on the module metadata (also used in dynamic modules such as `ConfigModule.forRoot({ isGlobal: true })`).

    Use it sparingly because it breaks explicit dependency boundaries and encapsulation. Dependencies become hidden, the module graph is harder to reason about, test, and refactor, and exported provider tokens can collide or create accidental coupling between unrelated features. Reserve it for genuinely cross-cutting infrastructure like configuration, logging, or a database connection.
- id: nestjs-di-01
  answer: |-
    1. `@Injectable()` marks a class as a provider Nest's injector can construct; TypeScript emits constructor parameter type metadata (`design:paramtypes` via `emitDecoratorMetadata` and `reflect-metadata`), which Nest reads to know what dependencies the class needs.
    2. Register the class in a module's `providers` array (or via a custom provider such as `useClass` / `useFactory`).
    3. Nest's injector walks the dependency graph: for each constructor parameter it looks up the corresponding provider in the current module, imported modules' exports, or global modules, instantiates those dependencies recursively (caching singletons), then invokes the class constructor with them.
    4. Constructor injection is the standard idiom; for non-class tokens you add `@Inject(token)` on the parameter. Circular dependencies require `forwardRef()`.
- id: nestjs-di-02
  answer: |-
    Register a custom provider using an arbitrary token (string or symbol) instead of a class, then inject it with the `@Inject()` parameter decorator:
    ```ts
    // providers: [{ provide: 'APP_CONFIG', useValue: { port: 3000 } }]
    constructor(@Inject('APP_CONFIG') private readonly config: { port: number }) {}
    ```
    For a third-party instance or value built from other providers, use `useFactory` with `inject`:
    ```ts
    { provide: 'DB_CLIENT', useFactory: (cfg: ConfigService) => createClient(cfg.get('URL')), inject: [ConfigService] }
    ```
    Export the provider from the module if other modules need it. Many libraries also export token helpers (e.g. `getConnectionToken()`), and an abstract class can serve as a token while injecting an implementation via `useClass`.
- id: nestjs-di-03
  answer: |-
    - Default (singleton): one instance per injector/application, created once and shared by all consumers for the app's lifetime.
    - `Scope.REQUEST`: a new instance is created for each incoming request and discarded after the request completes.
    - `Scope.TRANSIENT`: a fresh instance is created each time it is injected, not cached and not tied to a request.

    Singleton is the default and recommended scope because instances are constructed once and reused, minimizing instantiation cost, memory use, and GC pressure. Narrower scopes should be used only when a provider genuinely holds request-specific state.
- id: nestjs-di-04
  answer: |-
    Scoping bubbles up the dependency chain: if a provider injects a `REQUEST`-scoped provider, Nest cannot construct it once at bootstrap because the dependency depends on the incoming request, so Nest makes that consumer request-scoped too (and propagates further up). Everything in that chain is then recreated per request, incurring construction cost, extra per-request sub-injector allocation, and GC pressure — a significant performance hit on hot paths.

    `TRANSIENT` does not behave the same way. A transient provider is not bound to a request, so injecting one into a singleton does not force the singleton to become request-scoped; the singleton simply receives its own instance once at creation. Transient providers are created anew for each injection into each consumer, and they only acquire request-scoped behavior indirectly if they themselves depend on a request-scoped provider within a request-scoped chain.
- id: nestjs-routing-01
  answer: |-
    `@Controller('cats')` registers the class as a controller and sets the base path prefix `'cats'` for all its route handlers. Method decorators `@Get()`, `@Post()`, `@Put()`, `@Delete()`, `@Patch()`, etc. select the HTTP method and append an optional sub-path to the controller prefix, so `@Get('find')` on `@Controller('cats')` maps `GET /cats/find` to that handler.

    Parameter decorators extract parts of the request and pass them as handler arguments: `@Param()` / `@Param('id')` gets path parameters, `@Query()` / `@Query('key')` gets URL query string values, and `@Body()` / `@Body('key')` gets the parsed request body. Nest matches the incoming HTTP method and path against registered routes, then invokes the handler with those decorated values.
- id: nestjs-routing-02
  answer: |-
    Declare path parameters with a colon prefix and add nested segments in the decorator path, for example:
    ```ts
    @Controller('cats')
    class CatsController {
      @Get(':id/toys/:toyId')
      findToy(@Param('id') id: string, @Param('toyId') toyId: string) {}
    }
    ```
    This matches `GET /cats/5/toys/9`.

    In NestJS 11 (with Express 5 / path-to-regexp v8), the old anonymous wildcard `'*'` is no longer valid; wildcard routes require a named wildcard parameter such as `'/*splat'` (e.g. `@Get('/*splat')` or `@All('/*splat')`), with the matched path segments available via `@Param('splat')`. Existing `'*'` routes must be migrated to this named syntax.
- id: nestjs-routing-03
  answer: |-
    TypeScript interfaces are erased during compilation, so they have no runtime representation. Nest builds handler argument metadata at runtime via decorator reflection, and `ValidationPipe` needs an actual runtime class to instantiate with `class-transformer` and validate with `class-validator` decorators (`@IsString()`, `@IsInt()`, etc.). A class survives compilation and can carry both decorators and default values.

    DTO classes also enable automatic payload transformation into typed instances and metadata used by tools like `@nestjs/swagger` to generate OpenAPI schemas. With an interface, decorators cannot be applied and validation/transformation would not work.
- id: nestjs-routing-04
  answer: |-
    By default Nest returns HTTP 200 OK for `GET` (and 201 Created for `POST`) when a handler returns normally. Override the status with `@HttpCode(204)` on the handler (or use `@Res()` to set `response.status(...)` manually), and return error statuses by throwing `HttpException` subclasses.

    Nest natively handles async return values: it `await`s a returned Promise and sends the resolved value, and if a handler returns an RxJS Observable it subscribes and sends the last emitted value when the observable completes (useful for SSE to keep the stream open). The response body is serialized automatically unless `@Res()` is used.
- id: nestjs-lifecycle-01
  answer: |-
    `onModuleInit()` fires once per module after all of that module's dependencies have been resolved and injected — i.e., when the module itself is ready. `onApplicationBootstrap()` fires later, after every module's `onModuleInit()` has completed and the whole application's module graph has been initialized, just before the app begins serving requests.

    So `onModuleInit` is for setup that depends only on the host module's providers, while `onApplicationBootstrap` is for work that needs the entire application to be initialized (e.g. starting listeners, seeding data, scheduling jobs). Both are called during `app.init()` (invoked by `NestFactory.create()` / `app.listen()`), in dependency order.
- id: nestjs-lifecycle-02
  answer: |-
    Shutdown hooks, in order:
    1. `onModuleDestroy()`
    2. `beforeApplicationShutdown(signal?: string)`
    3. `onApplicationShutdown(signal?: string)`

    They fire on `app.close()` and on OS termination signals only after you enable graceful shutdown hooks with `app.enableShutdownHooks()` in `main.ts`. Without that call, Nest does not register signal handlers and these hooks will not run on SIGTERM/SIGINT (the process terminates instead). Only HTTP apps and standalone apps with `enableShutdownHooks()` receive signal-triggered hooks; the signal name is passed to the two `...Shutdown` hooks.
- id: nestjs-lifecycle-03
  answer: |-
    In NestJS 11, destroy hooks run in the reverse order of initialization: if init ran C → B → A, shutdown runs A → B → C (dependents are destroyed before the modules they depend on). This changed in NestJS 11 — previously (Nest 10 and earlier) destroy hooks ran in the same order as init hooks, C → B → A.

    Order applies to `onModuleDestroy`, `beforeApplicationShutdown`, and `onApplicationShutdown`. The reverse order is the intuitive teardown order so a module's dependencies remain alive while it cleans up.
- id: nestjs-lifecycle-04
  answer: |-
    Init lifecycle hooks (`onModuleInit`, `onApplicationBootstrap`) are triggered when the application is initialized: `NestFactory.create()` calls `app.init()`, and `app.listen()` calls `init()` if it has not already run. Initialization happens after the DI container has instantiated the module/provider graph, in dependency order.

    Yes — Nest awaits async hooks. If a hook returns a Promise, Nest waits for it to resolve before moving on to the next module/hook or completing bootstrap, so slow or failing async init hooks delay or abort startup (unless `abortOnError: false` is set).
- id: nestjs-validation-01
  answer: |-
    The built-in `ValidationPipe` validates incoming request data (body, query, params) against the handler's DTO class using decorators, transforms plain JSON objects into DTO class instances, strips or rejects unwanted fields depending on options, and throws a 400 Bad Request with validation error details when validation fails.

    It relies on `class-validator` (decorator-based validation) and `class-transformer` (plain-to-class transformation), both of which must be installed. Apply it app-wide in `main.ts` with `app.useGlobalPipes(new ValidationPipe())`, or register it as an `APP_PIPE` provider in a module if it needs injected dependencies.
- id: nestjs-validation-02
  answer: |-
    `whitelist: true` strips any properties from the transformed payload that do not have validation decorators on the DTO class, so unknown/extra fields never reach the handler. `forbidNonWhitelisted: true` goes further: instead of silently dropping those extra properties, it throws a validation error (400 Bad Request) when any non-whitelisted property is present; it implies `whitelist`.

    Use them to enforce the DTO contract and prevent mass-assignment / over-posting attacks, where a client sneaks in extra fields such as `isAdmin` or `id` that get passed to persistence logic.
- id: nestjs-validation-03
  answer: |-
    With `transform: true`, ValidationPipe uses `class-transformer`'s `plainToInstance` to turn the plain request payload into an actual instance of the DTO class (honoring `@Type()` and other transformer decorators) instead of leaving a plain object. Validation decorators then work correctly on that instance, and transformed values are what the handler receives.

    It also triggers primitive conversion based on the handler parameter's TypeScript type metadata: `@Param('id') id: number` arrives as the string `'42'` in the URL, and the pipe converts it to the number `42` so `typeof id === 'number'`. Without `transform: true`, `id` stays a string (unless you use a pipe like `ParseIntPipe` explicitly). Note that transformation applies to params, query, and body.
- id: nestjs-validation-04
  answer: |-
    `ParseIntPipe` is a built-in pipe that checks a single argument is a valid integer string and converts it to a number, throwing a 400 Bad Request (`Validation failed (numeric string is expected)`) otherwise. Similar built-ins include `ParseBoolPipe`, `ParseUUIDPipe`, `ParseArrayPipe`, `ParseEnumPipe`, and `DefaultValuePipe`. Unlike `ValidationPipe`, which typically validates a whole DTO against decorator rules, these pipes do focused per-argument validation/transformation.

    A globally registered pipe (`app.useGlobalPipes(...)` or `APP_PIPE`) runs on every handler argument across the app, giving consistent default behavior and central configuration. Binding `@Param('id', ParseIntPipe)` applies only to that one parameter, giving targeted conversion and precise error control without affecting the rest of the app. Pipes execute global → controller → route → parameter order, so parameter-level pipes run last on that argument.
- id: nestjs-guards-01
  answer: |-
    A guard decides whether a request is allowed to reach the route handler — typically for authentication and authorization. It implements the `CanActivate` interface: `canActivate(context: ExecutionContext): boolean | Promise<boolean> | Observable<boolean>`.

    It can inspect the request via `context.switchToHttp().getRequest()` and read route metadata using `Reflector`. Returning `true` lets execution continue to the next layer; returning `false` (or throwing) makes Nest reject the request with a 403 Forbidden response. Guards run after middleware and before interceptors/pipes.
- id: nestjs-guards-02
  answer: |-
    Incoming request order:
    1. Middleware
    2. Guards
    3. Interceptors — pre-handler code (`next.handle()` not yet called)
    4. Pipes (argument validation/transformation)
    5. Route handler
    6. Interceptors — post-handler code (RxJS operators on the returned observable)
    7. Response sent

    Exception filters sit outside/wrap this whole chain: an exception thrown in middleware, a guard, an interceptor, a pipe, or the handler is caught by the applicable exception filter and turned into an error response. Interceptors therefore run both before and after the handler, wrapping its execution.
- id: nestjs-guards-03
  answer: |-
    An interceptor wraps route handler execution to add cross-cutting behavior around it. It implements `NestInterceptor` with `intercept(context: ExecutionContext, next: CallHandler): Observable<any>`, where `next.handle()` returns an Observable of the handler's result that you can transform with RxJS operators.

    Common uses include: transforming or standardizing responses (e.g. wrapping data in an envelope, serializing/omitting fields), logging, auditing, metrics and timing, caching, transaction/connection cleanup (`finalize`), and mapping errors (`catchError`). Any two of these — e.g. response transformation and logging/caching — are classic examples.
- id: nestjs-guards-04
  answer: |-
    Define the decorator with `SetMetadata` from `@ nestjs/common` (no space in real code: `@nestjs/common`): `export const Roles = (...roles: string[]) => SetMetadata('roles', roles);`. Then inject `Reflector` (from `@nestjs/core`) into the guard and read the metadata for the current route in `canActivate(context: ExecutionContext)`:
    `const roles = this.reflector.getAllAndOverride<string[]>('roles', [context.getHandler(), context.getClass()]);`
    or `reflector.get<string[]>('roles', context.getHandler())` for handler-only metadata.

    `getAllAndOverride` checks handler metadata first, then controller metadata, which lets a controller set default roles overridden per route. The guard then compares those required roles against the user attached to the request (e.g. `context.switchToHttp().getRequest().user`) and returns `true`/`false`.
- id: nestjs-filters-01
  answer: |-
    `HttpException` is Nest's base HTTP error class (extends `Error`), constructed with an HTTP status code and a response payload/message, e.g. `new HttpException('Forbidden', HttpStatus.FORBIDDEN)`. Built-in exceptions such as `BadRequestException`, `UnauthorizedException`, `ForbiddenException`, `NotFoundException`, `ConflictException`, and `InternalServerErrorException` all extend `HttpException` and supply a fixed default status code and message.

    Throwing one aborts normal execution, is caught by Nest's exception layer (default `BaseExceptionFilter`), and produces an HTTP response with that status code and a JSON body such as `{ "statusCode": 404, "message": "Not Found", "error": "Not Found" }`. Custom exception filters can replace that response format.
- id: nestjs-filters-02
  answer: |-
    Decorate the class with `@Catch()` — with no arguments to catch all exceptions, or with specific exception classes such as `@Catch(HttpException)` or `@Catch(NotFoundException, BadRequestException)`. Implement the `ExceptionFilter` interface: `catch(exception: T, host: ArgumentsHost): void` (can be async).

    The `catch` method receives the thrown `exception` and `host: ArgumentsHost`; call `host.switchToHttp()` to get the `Response` and `Request` objects, then build and send the custom error response with `response.status(status).json({...})`. The filter class can also inject dependencies and be bound at route, controller, or global scope.
- id: nestjs-filters-03
  answer: |-
    Exception filters resolve in the reverse order of pipes/guards/interceptors: route-level → controller-level → global (most specific wins). A filter declared with `@UseFilters()` on a handler takes precedence over one on the controller, which takes precedence over a global filter; `@Catch(SomeException)` further narrows which exceptions a filter handles.

    Register a global filter with `app.useGlobalFilters(new HttpExceptionFilter())` in `main.ts`, or as a DI-enabled provider using `{ provide: APP_FILTER, useClass: HttpExceptionFilter }` in a module.
- id: nestjs-filters-04
  answer: |-
    A plain `Error` is not an `HttpException`, so without a custom filter Nest's default exception filter treats it as an unhandled/internal server error. The client receives HTTP 500 Internal Server Error with a generic JSON body, typically `{ "statusCode": 500, "message": "Internal server error" }`.

    The stack trace and actual error message are logged on the server but not exposed in the response, avoiding leakage of internal details. To return a custom status/body for plain errors, write a `@Catch()` filter that handles non-`HttpException` errors.
- id: nestjs-providers-01
  answer: |-
    Use a custom provider with an async `useFactory`:
    ```ts
    {
      provide: 'DB_CONNECTION',
      useFactory: async (config: ConfigService) => createConnection(config.get('DB_URL')),
      inject: [ConfigService],
    }
    ```
    Nest awaits the Promise returned by the factory while resolving the module's dependencies. The resolved value is stored as the provider's instance and injected into consumers, and the application does not finish initializing (or start listening) until the Promise resolves; if it rejects, bootstrap fails by default (unless `abortOnError: false` is passed to `NestFactory.create`).
- id: nestjs-providers-02
  answer: |-
    - `useValue`: binds a fixed value, object, or already-created instance — ideal for constants, configuration objects, third-party clients, and mocks/stubs in tests.
    - `useClass`: tells Nest to instantiate the specified class as the provider — useful for default class providers, substituting an alternative implementation for a token (e.g. an abstract class or interface token), or swapping implementations per environment.
    - `useFactory`: calls a function (sync or async, with dependencies listed in `inject`) to compute the provider value — best when construction depends on other providers, config, or async setup such as a DB connection.

    Related form: `useExisting` creates an alias to another provider so both tokens share one instance.
- id: nestjs-providers-03
  answer: |-
    `ConfigModule.forRoot()` loads configuration from `.env` files and `process.env` (with options like `envFilePath`, `validationSchema`, `cache`, `isGlobal`) and registers `ConfigService`, which exposes values via `configService.get('KEY')`, `getOrThrow()`, and typed/namespace variants. Normally you must import `ConfigModule` into each module that wants to inject `ConfigService`.

    `isGlobal: true` makes `ConfigModule` global, so `ConfigService` (and its exported providers) can be injected anywhere in the application without importing `ConfigModule` in every feature module. `ConfigModule.forFeature()` additionally loads feature-specific env files.
- id: nestjs-providers-04
  answer: |-
    Use `Test` from `@nestjs/testing`:
    ```ts
    const moduleRef = await Test.createTestingModule({
      imports: [SomeModule],
      controllers: [UsersController],
      providers: [UsersService],
    })
      .overrideProvider(UsersRepository)
      .useValue({ findOne: jest.fn().mockResolvedValue(user) }) // or useFactory / useClass
      .compile();

    const service = moduleRef.get(UsersService);
    ```
    `Test.createTestingModule()` builds a testing module (normally mirroring the real module's imports/controllers/providers), and `.overrideProvider(Token).useValue(mock)` (or `.useFactory()`, `.useClass()`) replaces the real provider with a mock before `.compile()`. Then retrieve the unit under test with `moduleRef.get()` / `resolve()`, or call `moduleRef.createNestApplication()` for HTTP/e2e tests with `supertest`.
