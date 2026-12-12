---
name: tanstack-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective TanStack Router knowledge for qwen/qwen4-35b-a3b: route loaders,
  beforeLoad, router context and intent preloading.
when_to_use: >
  Load when the active model's canonical id is exactly `qwen/qwen4-35b-a3b`
  AND the repository uses TanStack (`@tanstack/react-query` or
  `@tanstack/react-router` dependency present).
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: tanstack
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---
# TanStack corrections for qwen/qwen4-35b-a3b

## router-loaders

- Intent preloading (`defaultPreload: 'intent'`, hover/focus on a `<Link>`) runs the target route's
  `beforeLoad` AND `loader` ahead of navigation, so guards and redirects execute during a
  preload too. Never state that `beforeLoad` is skipped on preload.
- Preloaded loader data respects caching: it is reused while fresh (`staleTime` /
  `preloadStaleTime`), so navigation is instant without a duplicate fetch.
- `beforeLoad` runs before `loader` (parent to child). Use it for auth guards and
  `throw redirect(...)`. What it returns is merged into the route context, so it can extend
  context for `loader` and for child routes.
- Router context is a typed object (`createRootRouteWithContext<{ queryClient: QueryClient }>()`),
  passed to `createRouter({ context })` and threaded to every route's `beforeLoad` and `loader`
  and down the tree. The `loader` is for data; `beforeLoad` is for guards and context extension.
- Search params are not loader dependencies by default. Declare them with
  `loaderDeps: ({ search }) => ({ page: search.page })`; the loader then receives them as
  `deps` and reloads when they change.
- Loader plus Query: share one `queryClient` through router context, build the key and
  `queryFn` once in a `queryOptions(...)` helper, call
  `context.queryClient.ensureQueryData(opts)` in the loader and `useQuery(opts)` (or
  `useSuspenseQuery(opts)`) in the component.
