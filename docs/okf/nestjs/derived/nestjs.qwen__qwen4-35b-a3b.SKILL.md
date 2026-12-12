---
name: nestjs-tuning-qwen-qwen4-35b-a3b
description: Corrective NestJS guidance for areas qwen/qwen4-35b-a3b tests weak on (lifecycle hook order, guard and interceptor mechanics). Loaded only in NestJS repos when this exact model is active.
when_to_use: The active model's canonical id is exactly qwen/qwen4-35b-a3b AND the repo uses NestJS (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-NestJS repos.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: nestjs
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---
# NestJS tuning — qwen/qwen4-35b-a3b

## Lifecycle hooks — shutdown order and v11 behaviour

- Shutdown order is **`onModuleDestroy()` → `beforeApplicationShutdown()` → `onApplicationShutdown()`**. Always name all three; `beforeApplicationShutdown` comes after `onModuleDestroy`, never before.
- OS signals (SIGTERM/SIGINT) trigger these hooks only after `app.enableShutdownHooks()`; `app.close()` triggers them without it.
- **NestJS 11 runs termination hooks in the reverse of init order** (init C → B → A, destroy A → B → C; global modules init first, destroy last). State plainly that this guarantee is a v11 change; earlier versions did not guarantee it. Do not hedge it.
- Init hooks fire on `app.init()` (called internally by `app.listen()`); Nest awaits Promise-returning hooks before the next phase.

## Guards and interceptors — mechanics to state explicitly

- A guard implements `CanActivate` with `canActivate(context: ExecutionContext)` returning boolean (or Promise/Observable of it); `false` yields a 403 `ForbiddenException`. Always say it is attached with **`@UseGuards(MyGuard)`** (controller, handler, or globally) and used for authn/authz.
- An interceptor implements `NestInterceptor` with `intercept(context, next: CallHandler)`. **`next.handle()` returns an RxJS `Observable`** of the handler's result: code before the call runs pre-handler; operators after it (`map`, `tap`, `catchError`, `timeout`) transform the result post-handler. Always mention `next.handle()` and the Observable.
- Pipeline order: middleware → guards → interceptors (pre) → pipes → handler → interceptors (post) → exception filters.
