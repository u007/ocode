# nestjs — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: nestjs-modules-01
  answer: |
    @Module() declares how a module is wired: `imports` lists other modules whose exported providers this module needs; `controllers` lists the request-handler classes; `providers` lists the injectable classes/values available within this module; `exports` lists providers made available to modules that import this one. A Nest module is an organisational unit with its own DI scope — it groups related controllers/providers, encapsulates its providers, and is compiled at bootstrap into a dependency graph.

- id: nestjs-modules-02
  answer: |
    AuthService must be listed in AuthModule's `exports` array, and UsersModule must `imports` AuthModule. If you forget, Nest throws an UnknownDependencyException at startup (it cannot create the instance because the provider is not available in the module context), naming the module that is missing the export/import.

- id: nestjs-modules-03
  answer: |
    A dynamic module is one created at runtime via a static method that returns a `DynamicModule` object carrying configuration (e.g. `TypeOrmModule.forRoot({...})`), instead of being a static `@Module` class. Conventionally `forRoot()` registers the module's root/core configuration and providers once (often global, e.g. `ConfigModule.forRoot`, `TypeOrmModule.forRoot`), while `forFeature()` registers feature-specific providers (e.g. entity repositories for a domain module) and is typically non-global and reusable per feature.

- id: nestjs-modules-04
  answer: |
    `@Global()` makes a module's exported providers available to every other module without them having to import it. Use it sparingly because it breaks module encapsulation: dependencies become implicit, ownership is unclear, and testing/refactoring gets harder since any module can silently rely on the global providers.

- id: nestjs-di-01
  answer: |
    @Injectable() marks a class as instantiable by Nest and eligible for constructor injection. You register it in a module's `providers` array (or via a custom provider). At bootstrap Nest reads the constructor's parameter metadata (type references or explicit `@Inject` tokens), resolves each dependency from the container — instantiating them first (singleton by default) and caching the result — then supplies them as constructor arguments. If a dependency cannot be resolved, Nest throws UnknownDependencyException at startup.

- id: nestjs-di-02
  answer: |
    Register a custom provider with an explicit token: `{ provide: TOKEN, useValue: ... }` / `useFactory` / `useClass`, where TOKEN is a string or symbol (often a dedicated token constant or class). Then inject it with `@Inject(TOKEN)` on the constructor parameter. Example: `providers: [{ provide: 'API_CONFIG', useValue: { url: '...' } }]` and `constructor(@Inject('API_CONFIG') private config: ApiConfig)`.

- id: nestjs-di-03
  answer: |
    DEFAULT (singleton): one shared instance for the whole app — the default. REQUEST: a new instance per incoming request. TRANSIENT: a new instance every time it is injected. DEFAULT is recommended because most services are stateless and sharing one instance is efficient and simplest to reason about; REQUEST/TRANSIENT add per-request/per-injection allocation overhead.

- id: nestjs-di-04
  answer: |
    REQUEST scope propagates upward: a request-scoped provider can only be injected into request-scoped providers/controllers, so making one provider REQUEST forces its injectors to become request-scoped too. That means a fresh instance per request — no caching, more allocation/GC, and measurable performance cost. TRANSIENT does not propagate the same restrictive way: it can be injected without forcing the dependent into request scope (it is simply re-created each time the injecting provider is instantiated).

- id: nestjs-routing-01
  answer: |
    `@Controller('cats')` sets the base route prefix for all handlers in the controller (mounted under the global prefix if one is set). `@Get()/@Post()` etc. map an HTTP verb plus optional sub-path to a handler method. `@Param('id')` extracts a path parameter, `@Query('q')` extracts a query-string parameter, and `@Body()` extracts the parsed request body (passed through pipes).

- id: nestjs-routing-02
  answer: |
    Path parameter: `@Get(':id')` with `@Param('id') id: string`. Nested sub-path: combine the controller prefix with a method path, e.g. `@Controller('cats')` + `@Get('dogs/:id')` yields `/cats/dogs/:id`. In NestJS 11 wildcard routes changed: a bare unnamed `*` no longer matches all routes (including the root `/`) — wildcards must be named, e.g. `@Get('*path')` / `@Get('*splat')`.

- id: nestjs-routing-03
  answer: |
    DTOs are classes because TypeScript interfaces are erased at runtime and carry no metadata — Nest needs runtime type information to validate (class-validator), transform (class-transformer), and document them. Decorators can only attach to class properties, so a class DTO lets `ValidationPipe` and Swagger introspect the shape and coerce types; an interface cannot.

- id: nestjs-routing-04
  answer: |
    The default status is 200 OK. Override with `@HttpCode(201)` (or set the status manually via `@Res()`), or throw an HttpException carrying the status. If a handler returns a Promise, Nest awaits it and sends the resolved value; if it returns an Observable/stream, Nest subscribes and pipes the output. Errors propagate to exception filters.

- id: nestjs-lifecycle-01
  answer: |
    `OnModuleInit.onModuleInit()` fires when that module is initialised — after its providers are instantiated, during `app.init()`. `OnApplicationBootstrap.onApplicationBootstrap()` fires after the entire application is initialised (all modules done), just before the app starts listening. Use onModuleInit for per-module setup and onApplicationBootstrap for app-wide readiness tasks.

- id: nestjs-lifecycle-02
  answer: |
    Order: `onModuleDestroy()` → `beforeApplicationShutdown()` → `onApplicationShutdown()`. OS signals (SIGTERM/SIGINT) only trigger these after `app.enableShutdownHooks()`; calling `app.close()` triggers them without that call.

- id: nestjs-lifecycle-03
  answer: |
    They run in reverse of init order: A → B → C. Yes — this reverse-order guarantee for termination hooks is a NestJS 11 change (global modules init first and are destroyed last); earlier versions did not guarantee it.

- id: nestjs-lifecycle-04
  answer: |
    Init hooks fire on `app.init()` (which `app.listen()` calls internally). Yes — Nest awaits a Promise-returning hook before moving on to the next phase/module, so async setup completes before the app continues.

- id: nestjs-validation-01
  answer: |
    ValidationPipe validates incoming request data (body/query/params) against class-validator decorators on your DTO classes, rejecting invalid input with a 400. It relies on class-validator (validation rules) and class-transformer (transformation / `transform: true`). Apply it app-wide with `app.useGlobalPipes(new ValidationPipe({ ... }))` in `main.ts` (or per-controller/route via `@UsePipes`).

- id: nestjs-validation-02
  answer: |
    `whitelist: true` strips any properties not declared in the DTO, keeping only validated/declared fields. `forbidNonWhitelisted: true` throws a 400 BadRequestException when unknown properties are present instead of silently stripping them. Use both to prevent mass-assignment and enforce a strict input contract.

- id: nestjs-validation-03
  answer: |
    `transform: true` makes the pipe use class-transformer to convert the raw plain JSON into a real DTO class instance and coerce values to the property's declared types. With it enabled, a `@Param('id') id: number` arrives as the string '42' but is converted to the number 42 automatically (primitives convert implicitly; nested object types need `@Type(() => ...)`).

- id: nestjs-validation-04
  answer: |
    ParseIntPipe parses a route/query param string into a number (with an optional base) and throws a 400 BadRequestException if it is not a valid number. A globally-registered pipe applies to every route's every parameter (broad, consistent enforcement), while a pipe bound to a single route parameter (`@Param('id', ParseIntPipe)`) only affects that one parameter — targeted, and it overrides the global behaviour for that spot.

- id: nestjs-guards-01
  answer: |
    A guard decides whether a request is allowed to reach the route handler (authentication/authorization). It implements `CanActivate` with `canActivate(context: ExecutionContext)` returning a boolean (or Promise/Observable of it); returning `false` yields a 403 ForbiddenException. Attach it with `@UseGuards(MyGuard)` on a controller, handler, or globally via `app.useGlobalGuards`.

- id: nestjs-guards-02
  answer: |
    middleware → guards → interceptors (pre) → pipes → route handler → interceptors (post) → exception filters. Interceptors wrap the handler: code before `next.handle()` runs pre-handler, and RxJS operators applied to the returned Observable (`map`, `tap`, `catchError`, `timeout`) run post-handler.

- id: nestjs-guards-03
  answer: |
    An interceptor implements `NestInterceptor` with `intercept(context, next: CallHandler)`. `next.handle()` returns an RxJS Observable of the handler's result, so you can run logic before the call and transform the result after. Good uses: logging/timing requests, transforming or wrapping responses, caching, adding headers, and centralised error handling via `catchError`.

- id: nestjs-guards-04
  answer: |
    The custom decorator attaches metadata with `@SetMetadata('roles', roles)` (e.g. `@Roles('admin')`). The guard reads it by injecting `Reflector` into its constructor and calling `reflector.getAllAndOverride('roles', [context.getHandler(), context.getClass()])` (or `getAllKey`), so route-level metadata overrides controller-level.

- id: nestjs-filters-01
  answer: |
    `HttpException` is the base class for HTTP errors in Nest. The built-in classes (`BadRequestException`, `UnauthorizedException`, `NotFoundException`, `ForbiddenException`, `InternalServerErrorException`, etc.) all extend it, each carrying a default status and message. Throwing one produces an HTTP response with that status code and a body containing the message/error, handled by the built-in or a custom exception filter.

- id: nestjs-filters-02
  answer: |
    Write a class decorated with `@Catch()` (optionally `@Catch(HttpException)` to limit the type) that implements `ExceptionFilter<T>`. Its `catch(exception: T, host: ArgumentsHost)` method receives the thrown exception and the host context; inside you use `host.switchToHttp().getResponse()` to set the status and send the body. Register with `app.useGlobalFilters(new MyFilter())` or `@UseFilters(MyFilter)`.

- id: nestjs-filters-03
  answer: |
    Exception filters resolve in reverse order — route (local) → controller → global — so the most specific filter handles the exception first (the opposite of guards/interceptors/pipes). Register a global filter with `app.useGlobalFilters(new MyFilter())` in `main.ts`.

- id: nestjs-filters-04
  answer: |
    The client receives a 500 Internal Server Error with a generic body — Nest's built-in fallback for unhandled, non-HttpException errors. Stack traces and internal details are not exposed by default; register a custom filter if you want to shape the response.

- id: nestjs-providers-01
  answer: |
    Use a custom provider with `useFactory` pointing at an async function (and `inject: [...]` for its dependencies), e.g. `{ provide: 'DB', useFactory: async () => await createConnection(...), inject: [CONFIG] }`. Yes — Nest resolves async providers during module initialisation and awaits the Promise before the app is considered ready (before bootstrap completes).

- id: nestjs-providers-02
  answer: |
    `useValue` supplies a static value (object/config/constant) — pick it for simple data or mocks. `useClass` tells Nest to instantiate the given class (using its own DI) — pick it when the provider is a class with its own dependencies. `useFactory` runs a function (sync or async) to produce the value, with optional `inject` deps — pick it when the value needs computation, async setup, or depends on other providers.

- id: nestjs-providers-03
  answer: |
    `ConfigModule.forRoot({ isGlobal: true, load: [...], validationSchema })` loads configuration (env files via dotenv, custom loaders, optional Joi validation) and provides `ConfigService`, which exposes `get()`, `getOrThrow()`, etc. `isGlobal: true` makes the module global so `ConfigService` can be injected anywhere without importing `ConfigModule` into each module.

- id: nestjs-providers-04
  answer: |
    Use `Test.createTestingModule({ controllers: [...], providers: [...] })` to build the module, then replace a real provider with a mock via `.overrideProvider(RealService).useValue(mockObject)` (or supply a mock class with `useClass`), then `.compile()`. Retrieve instances with `moduleFixture.get(CatsController)` and assert against them.
```
