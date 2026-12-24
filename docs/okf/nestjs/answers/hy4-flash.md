- id: nestjs-modules-01
  answer: |-
    A module is a class annotated with `@Module()` that groups related controllers and providers into a DI container, defining how they compose and what is visible to other modules (encapsulation).

    - `imports`: other modules whose *exported* providers this module needs.
    - `controllers`: HTTP request handlers instantiated by Nest and wired to routes.
    - `providers`: injectable classes/values (services, repositories, factories) that Nest can instantiate and inject within this module.
    - `exports`: the subset of this module's providers (or re-exported modules) that become injectable in modules which import this module.
- id: nestjs-modules-02
  answer: |-
    Two things must be true: `AuthModule` must list `AuthService` in its `exports`, and `UsersModule` must list `AuthModule` in its `imports`. Providers are private to their module by default; exporting is what makes one visible outside.

    If you forget either, DI fails at bootstrap with a "Nest can't resolve dependencies of the ..." / unknown dependency error naming the constructor parameter, because `AuthService` has no visible token in `UsersModule`'s context (unless it was registered through a global module).
- id: nestjs-modules-03
  answer: |-
    A dynamic module is a module whose configuration is produced at runtime by a static method on the module class, returning a module definition object (`{ module, imports?, providers?, controllers?, exports? }`). It lets callers pass options (e.g. DB connection settings) and lets providers be built by async factories.

    Convention: `forRoot()` (or `forRootAsync()`) is called once at the application root to register the module's core providers/options; `forFeature()` is called inside feature modules to register feature-specific pieces (e.g. TypeORM repositories for an entity, feature config) that rely on the root registration, and can safely be called multiple times.
- id: nestjs-modules-04
  answer: |-
    `@Global()` marks a module so its exported providers are available to every module in the application without importing it. It should normally be registered once, at the root.

    Use it sparingly because it breaks module encapsulation: dependencies become implicit and hard to trace, exported token names can collide, and modules become harder to test and reuse in isolation. Prefer explicit `imports`/`exports`, or globals only for genuinely cross-cutting infrastructure such as `ConfigModule`.
- id: nestjs-di-01
  answer: |-
    1. `@Injectable()` on a class marks it as a provider and causes TypeScript (with `emitDecoratorMetadata`) to emit `design:paramtypes` metadata, so Nest knows the constructor parameter types at runtime.
    2. The class is registered in a module's `providers` array, which binds its token (the class itself) to a Nest instantiation recipe.
    3. When a controller or another provider declares the class in its constructor, Nest's injector resolves that token, recursively constructs the dependency graph, caches the singleton instance (default scope), and injects the instance.

    Constructor injection is Nest's recommended form; `@Inject()` with a token is used when the type metadata is insufficient.
- id: nestjs-di-02
  answer: |-
    Register a custom provider with an explicit token — a string or symbol (or `InjectionToken`):

    ```ts
    { provide: 'CONFIG', useValue: config }
    // or { provide: 'DB', useFactory: async (cfg: ConfigService) => connect(cfg), inject: [ConfigService] }
    ```

    Put it in the module's `providers` (and in `exports` if other modules need it), then inject with the `@Inject()` parameter decorator: `constructor(@Inject('CONFIG') private readonly config: Config)`. For a class token supplied via `useValue` of a third-party class, `@Inject(ThirdPartyClass)` works too.
- id: nestjs-di-03
  answer: |-
    From `@nestjs/common`'s `Scope` enum:

    - `DEFAULT` (singleton): one instance per module/app, created once and shared by all consumers. This is the default.
    - `REQUEST`: a new instance is created for each request/execution context and discarded when that context ends.
    - `TRANSIENT`: a new instance is created each time it is injected into a consumer (not strictly once per request — a consumer keeps its own instance).

    `DEFAULT` is recommended because cached singletons avoid repeated instantiation and keep the app fast, memory-efficient, and simple; use narrower scopes only when per-request state genuinely requires them.
- id: nestjs-di-04
  answer: |-
    Scope propagates *up* the dependency graph: if a provider is `REQUEST`-scoped, every provider/controller that injects it (directly or transitively) must also become `REQUEST`-scoped, since a singleton cannot hold a per-request instance. Nest handles this automatically by making the whole dependency subtree request-scoped.

    Performance implication: those classes are recreated on every request, adding instantiation cost, GC pressure and latency; they also cannot be retrieved with `app.get()` outside a request context (use `ModuleRef.resolve()` with a context id instead).

    `TRANSIENT` does **not** propagate upward: a singleton can inject a transient provider and simply receives its own dedicated instance created once. Transient providers injected into a request-scoped consumer are still recreated per request, but they don't force other consumers into request scope.
- id: nestjs-routing-01
  answer: |-
    `@Controller('cats')` sets the base path prefix (`/cats`) for every route handler in that controller (it also accepts options like `scope` or `host`; with no argument the prefix is `/`).

    Method decorators combine an HTTP verb with an optional sub-path: `@Get()` → `GET /cats`, `@Get(':id')` → `GET /cats/:id`, `@Post()` → `POST /cats`. Parameter decorators extract parts of the request and bind them to handler arguments: `@Param()` / `@Param('id')` for path parameters, `@Query()` / `@Query('key')` for query-string parameters, `@Body()` / `@Body('field')` for the parsed request body (and `@Headers()`, `@Req()`, `@Res()`, `@Session()` for other parts). Pipes such as `ValidationPipe` then validate/transform these bound values before the handler runs.
- id: nestjs-routing-02
  answer: |-
    Combine a controller/method prefix with path parameters in the decorator, e.g.:

    ```ts
    @Controller('cats')
    class CatsController {
      @Get(':id/toys/:toyId')
      findToy(@Param('id') id: string, @Param('toyId') toyId: string) {}
    }
    ```

    You can also put parameters in the controller prefix (`@Controller('cats/:catId/toys')`) and read them with `@Param('catId')`.

    Wildcard routes in NestJS 11 (which moves to Express 5 / path-to-regexp v8): an unnamed bare `*` is no longer accepted. Wildcards must be named segments such as `@Get('/*splat')` or `@Get('*path')`, read via `@Param('splat')`; the newer parser also tightened optional-parameter/regex syntax (e.g. `{/:id}` instead of `:id?`). State this as my knowledge of the Express 5 migration rather than a verbatim changelog quote.
- id: nestjs-routing-03
  answer: |-
    TypeScript interfaces are compile-time only: they are erased from the emitted JavaScript, so at runtime Nest sees the parameter type as `Object` and has no class to use for DI metadata, validation, or transformation.

    Classes exist at runtime, so Nest can reflect on them (`design:paramtypes`), instantiate them via `class-transformer` in `ValidationPipe`, and read decorator metadata from `class-validator` (and from Swagger decorators for OpenAPI docs). That is why request DTOs are declared as classes with validation decorators.
- id: nestjs-routing-04
  answer: |-
    Nest defaults to `200 OK` for GET (and most methods) and `201 Created` for `POST`. Override with `@HttpCode(204)` (alias `@HttpStatus()`), or take manual control with `@Res()`.

    If the handler returns a `Promise`, Nest awaits it and sends the resolved value as the response body (nothing if `void`). If it returns an `Observable`, Nest subscribes and sends the last emitted value when the observable completes (no body for `Observable<void>`). Errors rejected/thrown in either case flow into the exception-filters layer.
- id: nestjs-lifecycle-01
  answer: |-
    `onModuleInit()` (`OnModuleInit`) fires once a module's own dependencies have been resolved and its providers instantiated; Nest runs these in dependency-first order across modules, before the app is fully bootstrapped.

    `onApplicationBootstrap()` (`OnApplicationBootstrap`) fires after all modules have been initialized, as the final bootstrap step before the app starts listening for connections. Use `onModuleInit` for setup that other modules/providers may rely on, and `onApplicationBootstrap` for startup work that needs the whole app graph ready (e.g. starting consumers, seeding). Both run once per app instance.
- id: nestjs-lifecycle-02
  answer: |-
    Shutdown hooks, in order: `onModuleDestroy()` → `beforeApplicationShutdown(signal?: string)` → `onApplicationShutdown(signal?: string)`. `beforeApplicationShutdown` runs after all `onModuleDestroy` hooks finish and just before connections are closed; `onApplicationShutdown` runs after closing.

    To have them fire on `SIGTERM`/`SIGINT` (and other termination signals), call `app.enableShutdownHooks()` during bootstrap. Nest then binds signal listeners and runs `app.close()` through those hooks.
- id: nestjs-lifecycle-03
  answer: |-
    Destroy hooks run in the reverse of the initialization order: if init was C → B → A (dependencies first), destroy runs A → B → C, so dependents tear down before the dependencies they still use.

    Yes — this changed in NestJS 11: previously destroy hooks ran in the same order as initialization (C → B → A), which could destroy a dependency before its consumers; v11 reversed the shutdown order. (Based on my knowledge of the v11 lifecycle change.)
- id: nestjs-lifecycle-04
  answer: |-
    Init hooks are triggered by `app.init()`, which is called either explicitly or implicitly by `app.listen()` / `NestFactory.create(..., { ... })` during bootstrap, after the DI container has instantiated providers.

    Yes: Nest awaits async hooks that return a Promise before proceeding to the next hook/module, so initialization is sequential and the app is not considered ready until all awaited hooks resolve (a rejection aborts bootstrap).
- id: nestjs-validation-01
  answer: |-
    `ValidationPipe` validates incoming request payloads (body, query, params) against the target DTO class's decorator rules, transforms plain JSON into class instances, and throws a `400 Bad Request` with the validation errors when invalid. It relies on `class-validator` (decorators and validation) and `class-transformer` (`plainToInstance`).

    Apply app-wide in `main.ts` with `app.useGlobalPipes(new ValidationPipe())`, or register `{ provide: APP_PIPE, useClass: ValidationPipe }` in a module when the pipe needs dependency injection.
- id: nestjs-validation-02
  answer: |-
    - `whitelist: true` strips any property from the validated object that has no validation decorator in the DTO.
    - `forbidNonWhitelisted: true` instead rejects the request with a 400 error when extra, non-whitelisted properties appear (it implies whitelisting behavior).

    Use them together to stop clients from sending unexpected fields (mass-assignment protection, e.g. injecting `isAdmin`) and to guarantee handlers only see declared DTO properties.
- id: nestjs-validation-03
  answer: |-
    `transform: true` tells `ValidationPipe` to return class-transformer instances of the DTO (`plainToInstance`) instead of plain objects, so DTO methods and decorators work on the value; it also enables implicit conversion of primitive handler parameters to their declared TypeScript types.

    Consequently, `@Param('id') id: number` receives a `number` (e.g. `42`, not `"42"`), assuming implicit primitive conversion is enabled (it is governed by the pipe's transform options / `transformPrimitive` in newer Nest versions; `ParseIntPipe` is the explicit alternative). Note that automatic primitive coercion changes runtime types, so validate accordingly.
- id: nestjs-validation-04
  answer: |-
    Built-in parsing pipes (`ParseIntPipe`, `ParseBoolPipe`, `ParseUUIDPipe`, `ParseArrayPipe`, `ParseEnumPipe`, `DefaultValuePipe`) convert and validate a single argument in place, throwing `400 Bad Request` on failure; `ParseIntPipe` turns `"42"` into `42` or rejects non-numeric strings.

    A globally registered pipe applies to every handler argument in every controller (typical use: one `ValidationPipe` with shared options). A parameter-bound pipe such as `@Param('id', ParseIntPipe) id: number` applies only to that argument, letting you enforce exact types on individual params, combine pipes (e.g. `ParseIntPipe`, `DefaultValuePipe`), or parse params when no class DTO is involved without affecting other routes.
- id: nestjs-guards-01
  answer: |-
    A guard determines whether a given request is authorized to proceed (e.g. authentication/roles). It implements the `CanActivate` interface: `canActivate(context: ExecutionContext): boolean | Promise<boolean> | Observable<boolean>`.

    Returning `true` lets execution continue to the next layer; returning `false` (or throwing) causes Nest to reject the request with a `403 Forbidden` (`ForbiddenException`). Guards run after middleware and before interceptors/pipes, and have access to `ExecutionContext` to inspect the request, handler and controller class.
- id: nestjs-guards-02
  answer: |-
    Request path: middleware → guards → interceptors (pre-handler) → pipes → route handler → interceptors (post-handler) → response sent. Exception filters sit outside this flow and catch errors thrown at any stage (including middleware/guards/pipes/handler/interceptors), producing the final error response.

    Interceptors wrap the handler: their `intercept()` code before `next.handle()` runs before pipes and the handler, and they can transform the returned Observable after the handler executes (so they surround both pipes and handler).
- id: nestjs-guards-03
  answer: |-
    An interceptor implements `NestInterceptor`: `intercept(context: ExecutionContext, next: CallHandler): Observable<any>`. It can execute code before/after the handler and inspect, map, or replace the handler's returned Observable stream (using RxJS operators).

    Typical uses: (1) response transformation/serialization — wrapping or stripping fields from responses; (2) cross-cutting observability such as logging, auditing and timing. Also commonly used for caching, automatic transactions, and converting exceptions from downstream streams.
- id: nestjs-guards-04
  answer: |-
    Define a decorator with `SetMetadata`, e.g. `export const Roles = (...roles: Role[]) => SetMetadata('roles', roles);` and place `@Roles('admin')` on a controller or handler.

    The guard injects `Reflector` from `@nestjs/core` and reads the metadata with `this.reflector.getAllAndOverride<Role[]>('roles', [context.getHandler(), context.getClass()])` (or `get()`/`getAllAndMerge()`), then compares it with the roles on `context.switchToHttp().getRequest().user`. `Reflector` is the class that reads handler/class metadata set by `SetMetadata`.
- id: nestjs-filters-01
  answer: |-
    `HttpException` is Nest's base exception class for HTTP errors, constructed as `new HttpException(response, status)` where `response` is a string or object.

    Built-in exceptions (`BadRequestException` 400, `UnauthorizedException` 401, `ForbiddenException` 403, `NotFoundException` 404, `ConflictException` 409, `InternalServerErrorException` 500, etc.) all extend `HttpException` with fixed status codes and default messages. Throwing one is caught by Nest's exception layer and converted into an HTTP response with that status code and a JSON body such as `{ statusCode, message, error }` (or your custom object payload).
- id: nestjs-filters-02
  answer: |-
    Decorate the class with `@Catch()` (optionally listing exception types, e.g. `@Catch(HttpException)` or `@Catch(NotFoundException, QueryFailedError)`) and implement `ExceptionFilter` (or `AsyncExceptionFilter` for async `catch`):

    `catch(exception: T, host: ArgumentsHost): void`

    The second argument is `ArgumentsHost`, which lets you get the transport context — typically `host.switchToHttp().getResponse()` and `.getRequest()` — and call `response.status(...).json(...)` to send a custom error payload. `@Catch()` with no arguments catches all exceptions.
- id: nestjs-filters-03
  answer: |-
    Exception filters resolve in the opposite direction from guards/interceptors/pipes: route-level → controller-level → global-level (innermost first, global as fallback); the first matching filter handles the exception.

    Register a global filter in `main.ts` with `app.useGlobalFilters(new HttpExceptionFilter())`, or DI-aware via `{ provide: APP_FILTER, useClass: HttpExceptionFilter }` in a module (using `APP_FILTER` from `@nestjs/common`).
- id: nestjs-filters-04
  answer: |-
    With no custom filter, Nest's built-in base filter treats a plain `Error` as an unknown/internal error: it logs the error to the console and returns HTTP `500 Internal Server Error` with the generic body `{"statusCode":500,"message":"Internal server error"}`. The original message and stack trace are not exposed to the client.
- id: nestjs-providers-01
  answer: |-
    Use a custom provider with an async `useFactory` and `inject` for its dependencies:

    ```ts
    { provide: 'DB_CONNECTION', useFactory: async (cfg: ConfigService) => createConnection(cfg), inject: [ConfigService] }
    ```

    A factory returning a Promise is awaited by Nest during DI resolution; its resolved value becomes the provider's value. Yes, Nest waits for all async providers during bootstrap (`app.init()`/`app.listen()`), so the app is not ready until they resolve — and if such a promise rejects, bootstrap fails.
- id: nestjs-providers-02
  answer: |-
    - `useValue`: bind a fixed value/object/constant, mock, or already-created third-party instance; Nest does not instantiate or manage it. Pick this for static config, constants, or test doubles.
    - `useClass`: tell Nest to instantiate the given class as the provider (with its own DI), often to swap an interface/abstract token for a concrete implementation or a mock in tests. Pick this when Nest should manage construction and dependencies.
    - `useFactory`: compute the value by calling a function with `inject`ed dependencies; may be `async`. Pick this for values that depend on other providers, environment/config, or async setup such as a DB connection.
- id: nestjs-providers-03
  answer: |-
    `ConfigModule.forRoot(...)` loads `.env` files and environment variables (with options for `envFilePath`, `ignoreEnvFile`, `load` for custom config factories, `validationSchema`, `cache`, `isGlobal`) and registers `ConfigService`, which you inject and query with `configService.get('DATABASE_URL')` (typed generic / dot-path with caching).

    `isGlobal: true` makes `ConfigModule`'s exports (notably `ConfigService`) available everywhere without importing `ConfigModule` into each feature module; otherwise every module that needs `ConfigService` must import `ConfigModule` in its `imports`.
- id: nestjs-providers-04
  answer: |-
    Use `@nestjs/testing`'s `Test.createTestingModule({ imports, controllers, providers })` to assemble the module graph for a test, then call `.compile()` to get a `TestingModule` and resolve instances with `moduleRef.get(MyService)` (or `resolve()` for scoped providers).

    Replace a real provider using chaining before `.compile()`:
    `.overrideProvider(RealService).useValue(mockService)` (also `.useClass(MockService)` or `.useFactory(...)`). For HTTP-level tests, call `moduleRef.createNestApplication()` / `init()` and drive it with supertest.
