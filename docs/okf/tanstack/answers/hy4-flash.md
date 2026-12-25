- id: tanstack-query-keys-01
  answer: |-
    A query key is a serializable, usually array-shaped value that uniquely identifies one query and its cached data, conventionally ordered from general to specific (e.g. `['todos', { status: 'done' }]`). Every variable the `queryFn` uses belongs in the key.
    The client hashes the key deterministically (stable JSON serialization, independent of object property order) into a string used as the key in the QueryCache. Two keys hit the same cache entry when their hashes are equal, i.e. deep structural equality with exact values and types (`1` does not equal `'1'`). Non-serializable values cannot be hashed reliably.
- id: tanstack-query-keys-02
  answer: |-
    Hierarchical keys are prefix-addressable. Matching in TanStack Query is by prefix by default, so `['todos']` matches `['todos']`, `['todos', 5]`, and `['todos', { filter: 'done' }]`, but not `['users']`.
    This makes invalidation scalable: `invalidateQueries({ queryKey: ['todos'] })` invalidates the whole todos family in one call, while `invalidateQueries({ queryKey: ['todos', 5] })` targets one item, and `{ exact: true }` restricts to an exact key. The same prefix matching applies to `removeQueries`, `cancelQueries`, `setQueriesData`, `getQueriesData`, and `prefetchQuery` deduplication. Order matters: more general segments must come first.
- id: tanstack-query-keys-03
  answer: |-
    The cache key stays the same across `userId` changes, so switching users reuses the previous user's cached `['projects']` data (and can even leak one user's projects into another user's view). Concurrent components with different `userId` values share one cache entry and one in-flight request, giving wrong data or a race where the last response wins.
    Rule: include every variable the `queryFn` reads or depends on in the key, e.g. `['projects', userId]`. A key must describe the complete input to the query.
- id: tanstack-query-keys-04
  answer: |-
    One network request when both mount simultaneously. The QueryCache deduplicates by key hash: both `useQuery` observers subscribe to the same `Query` object, and TanStack Query deduplicates concurrent fetches of that key into a single `queryFn` invocation. Both components receive the same data and re-render together.
    Caveat: with the default `staleTime: 0`, data is immediately stale, so if one component mounts noticeably later after the first fetch settled, that later mount can trigger a background refetch (`refetchOnMount: true`).
- id: tanstack-caching-01
  answer: |-
    `staleTime` controls freshness: how long cached data is considered valid before TanStack Query refetches it on mount, window focus, or reconnect. Default is `0`, meaning data is stale immediately and refetches are triggered on those events; while data is fresh, those triggers do nothing.
    `gcTime` (renamed from `cacheTime` in v5) controls memory lifetime: how long an inactive query (zero observers) stays in the cache before garbage collection. Default is 5 minutes. Active queries are never garbage-collected regardless of `gcTime`.
    In short: `staleTime` answers "when should I ask the server again?"; `gcTime` answers "when should I forget this data?". If `gcTime < staleTime`, inactive data is evicted while still nominally fresh, so remounting refetches.
- id: tanstack-caching-02
  answer: |-
    With `staleTime: 0` the cached result is immediately stale, but it is still in the cache. On remount the component renders the cached data right away — no pending/loading state (`isPending` is false, `status` stays `'success'`) — and simultaneously kicks off a background refetch because `refetchOnMount` defaults to `true` for stale data.
    User-visible behavior: old data appears instantly (possibly a brief flicker of outdated values), `isFetching` is true during the request, then the UI updates when fresh data arrives. A window focus or reconnect triggers the same background refetch.
- id: tanstack-invalidation-01
  answer: |-
    It finds all queries whose key starts with `['todos']` (prefix match by default; use `exact: true` for one key) and marks them invalid (`isInvalidated: true`), i.e. stale regardless of `staleTime`.
    By default `refetchType: 'active'`, so active queries are refetched immediately while inactive matching queries are simply flagged and will refetch the next time they are mounted/observed. Options allow `refetchType: 'all' | 'active' | 'inactive' | 'none'`.
    It does not delete cached data: existing results stay rendered during the refetch, and the returned promise resolves once the triggered refetches complete.
- id: tanstack-invalidation-02
  answer: |-
    Use `setQueryData(queryKey, updater)` when the mutation response already contains the complete, correctly shaped data for a known cache entry (or several via `setQueriesData`), and you want an immediate update with no extra network round-trip. Use `invalidateQueries` when the response is partial, the data shape differs, or many queries/counts/lists are affected.
    Tradeoff: `setQueryData` is fast and deterministic but couples you to the cache's data shape; any missed derived query stays stale, and if the server transformed the data differently (or the write had side effects), the cache drifts from server truth. `invalidateQueries` guarantees convergence with the server at the cost of extra requests and a brief stale/fetching state. Many teams combine them: `setQueryData` in `onSuccess` for instant feedback, then `invalidateQueries` in `onSettled` to resync.
- id: tanstack-mutations-01
  answer: |-
    `useQuery` describes a declarative, keyed read: it fetches automatically, caches by `queryKey`, deduplicates, refetches on focus/mount, and exposes `status` (`'pending' | 'error' | 'success'`) with `isPending`, `isFetching`, `data`, `error`.
    `useMutation` describes an imperative side effect (create/update/delete): no query key, no automatic execution or cache entry, retries default to 0, and you trigger it by calling `mutate(variables)` or `mutateAsync(variables)`. Its `status` is `'idle' | 'pending' | 'error' | 'success'`, tracked with `isPending`, `isSuccess`, `isError`, `error`, `data`, `failureCount`, plus lifecycle callbacks (`onMutate`, `onError`, `onSuccess`, `onSettled`) and `reset()`.
    v5 naming note: for mutations v4's `isLoading` became `isPending`; `useQuery` uses `isPending` for the status and `isLoading` as `isPending && isFetching`.
- id: tanstack-mutations-02
  answer: |-
    A mutation changes server state, so every cached query derived from that state (lists, details, counts, search results) is now potentially outdated. Calling `queryClient.invalidateQueries` in `onSuccess` marks those keys invalid and refetches the active ones, so the UI converges with server truth without hand-editing every affected cache entry.
    It also handles server-computed fields (timestamps, IDs, permissions, sorting) that an optimistic or `setQueryData` update cannot know. `onSettled` is often preferred when you want to resync after failures too, discarding a failed optimistic update.
- id: tanstack-mutations-03
  answer: |-
    `onMutate(variables)` runs before `mutationFn`: (1) `await queryClient.cancelQueries({ queryKey })` stops in-flight fetches from overwriting the optimistic value with old server data; (2) snapshot current data with `queryClient.getQueryData(queryKey)`; (3) apply the predicted result with `queryClient.setQueryData(queryKey, updater)`; (4) return `{ previous }` as context.
    `onError(error, variables, context)` rolls back using `queryClient.setQueryData(queryKey, context.previous)`, optionally showing an error message.
    `onSettled(data, error, variables, context)` runs on both success and failure and calls `await queryClient.invalidateQueries({ queryKey })` to refetch authoritative server state and clean up any optimistic/wrong data. `onSettled` receives the context returned by `onMutate`.
- id: tanstack-mutations-04
  answer: |-
    `mutate(variables)` is fire-and-forget and synchronous: call it from an event handler and don't await it; it does not reject on failure. `mutateAsync(variables)` returns a Promise resolving with the mutation result or rejecting with the error, useful for `await`, `try/catch`, or chaining after success.
    Failure is observable via `isError === true`, `status === 'error'`, the `error` value, `failureCount`/`failureReason`, and the `onError` callback (mutations default to no retries). Calling `mutate` also logs the error to the console by default unless `onError` handles it.
- id: tanstack-query-fn-01
  answer: |-
    `fetch` only rejects on network-level failures (DNS, offline, CORS, aborted requests). An HTTP 500 resolves normally with `response.ok === false`, so TanStack Query treats the resolved response (or parsed body) as successful data and caches it, leaving `isError` false and no error UI.
    Fix: inspect `response.ok` in `queryFn` and throw an `Error` including status/statusText (e.g. `if (!res.ok) throw new Error(`Request failed: ${res.status}`)`), or use an HTTP client that throws on non-2xx responses such as axios, ky, or a custom fetch wrapper.
- id: tanstack-query-fn-02
  answer: |-
    A `queryFn` runs inside the QueryCache, not tied to a component render: it can be invoked by deduplicated observers, background refetches, window focus, retries, prefetches, or cache hydration with no mounted component at all. Calling `setState` there targets a stale or unmounted component, risks leaks and warnings, can create render/fetch loops if that state affects the query key, and breaks SSR. `queryFn` should be a pure, idempotent data-fetching function.
    Instead derive UI state from the query result (`data`, `error`, `isPending`, `isFetching`), use query callbacks (`onSuccess`/`onError`) for cache-side effects, or put component side effects in `useEffect` keyed on `data`/`error`.
- id: tanstack-query-fn-03
  answer: |-
    Use the `enabled` option: `useQuery({ queryKey: ['projects', userId], queryFn: () => fetchProjects(userId), enabled: Boolean(userId) })`.
    While `enabled` is false the query does not fetch or refetch. It sits in `status: 'pending'`, `fetchStatus: 'idle'`, with `isPending: true`, `isFetching: false`, `data: undefined`, `error: null`. Once `userId` becomes truthy and the key changes, `enabled` becomes true and the query fetches.
- id: tanstack-suspense-01
  answer: |-
    `useSuspenseQuery` removes the loading/error states from the hook's return value: while data is pending it throws a promise to React Suspense, and on error it throws the error to an Error Boundary. On a normal render `data` is guaranteed defined (typed as non-undefined), so components don't need `if (isPending)` branches. It also does not support `enabled` or `placeholderData` (use `skipToken` to disable).
    You must wrap the component in a `<Suspense fallback={...}>` boundary above it, plus an Error Boundary for errors.
- id: tanstack-suspense-02
  answer: |-
    Errors are thrown during render, after the query's configured retries are exhausted, so they bubble to the nearest React Error Boundary (`getDerivedStateFromError`/`componentDidCatch`, e.g. `react-error-boundary`). There is no `error` field to branch on inside the component.
    To recover, pair the error boundary with `useQueryErrorResetBoundary` (or `<QueryErrorResetBoundary>`): in the boundary's fallback, call `reset()` to clear the query error state before re-rendering, then offer a retry button that triggers a re-render/reset.
- id: tanstack-suspense-03
  answer: |-
    When a component using `useSuspenseQuery` suspends, React aborts rendering that subtree and does not continue to later siblings until the thrown promise resolves. The sibling's `useSuspenseQuery` therefore doesn't even start its fetch until the first query finishes, producing sequential requests (a request waterfall) rather than parallel ones.
    Avoid it by starting all fetches before the suspending components render: prefetch/ensure all queries in a parent or route loader (e.g. `Promise.all` of `queryClient.ensureQueryData` calls), or call `useSuspenseQueries`/`useQueries` in a single parent so every query is initiated together, then let children read guaranteed cache data.
- id: tanstack-suspense-04
  answer: |-
    No. `useSuspenseQuery` requires data to exist before it returns, so `enabled` is not supported — disabling a suspending query would leave it suspended with no data forever.
    To make it conditional/dependent, pass `skipToken` as the `queryFn` (`useSuspenseQuery({ queryKey: ['user', userId], queryFn: userId ? fetchUser : skipToken })`), which disables the query so it neither fetches nor suspends; data can then be `undefined`, so guard its use or (more commonly) conditionally render a child component that calls `useSuspenseQuery` only once the dependency is available. If you need a hook that returns pending state for a disabled query, use `useQuery` with `enabled`.
- id: tanstack-prefetch-01
  answer: |-
    Use `ensureQueryData`: `await queryClient.ensureQueryData({ queryKey, queryFn })` returns cached data if the entry exists (even if stale) and otherwise fetches, populates the cache, and returns the data, throwing on failure.
    `prefetchQuery` is best-effort cache warming: it returns `Promise<void>` (no data) and swallows errors, so data is not guaranteed by the time the component renders. In a loader where the component must have data immediately — typically with `useSuspenseQuery` on the same key — use `ensureQueryData` (or `fetchQuery` when you also need to force freshness).
- id: tanstack-prefetch-02
  answer: |-
    Both populate the cache and deduplicate with existing queries, respecting `staleTime`. `prefetchQuery` returns `Promise<void>` and catches/swallows errors so speculation never breaks the UI; a failed prefetch stores no error state and can be retried later. `fetchQuery` returns the data and throws on errors.
    Error handling matters when the caller is not merely speculating: in a route loader, button handler, or async flow that needs to know whether loading succeeded (to block navigation, show an error, or fall back), use `fetchQuery` or `ensureQueryData`. For hover preloads and background warming where failure should be silent, use `prefetchQuery`.
- id: tanstack-router-loaders-01
  answer: |-
    A `loader` is an async function on a route definition that the router executes before rendering that route on navigation (and during preloads). It receives `{ params, search, context, abortController, deps, location }` and returns `loaderData`.
    The component reads it with `Route.useLoaderData()` (or `useLoaderData({ from: '/...' })`), fully typed. Because the router awaits the loader before rendering, data is present on the first render: no loading flash, no `useEffect` fetch-after-mount, no manual pending/error plumbing, automatic deduplication and preloading, and SSR support. A `useEffect` fetch runs only after the component mounts, so the first render has no data and requires local loading/error state.
- id: tanstack-router-loaders-02
  answer: |-
    Put the `QueryClient` in the router's `context` (`createRouter({ routeTree, context: { queryClient } })`) so loaders can access `context.queryClient`. In the loader, call `await context.queryClient.ensureQueryData({ queryKey, queryFn })` using the exact same `queryKey` and `queryFn` options that the component's `useQuery`/`useSuspenseQuery` uses.
    The loader fills TanStack Query's cache before render; the component's hook finds fresh cached data under that key and does not refetch, so there is one request and one source of truth. Avoid returning a second copy as loader data and fetching again with a separate key; `prefetchQuery` also works but doesn't return the data or propagate errors.
- id: tanstack-router-loaders-03
  answer: |-
    With the default `preload: 'intent'` (after `preloadDelay`), hovering or focusing a `<Link>` asks the router to preload the destination route so navigation feels instant. Preloading runs the route's matching/data-loading pipeline — `beforeLoad`, `loaderDeps`, and `loader` — and stores the result in the router's loader cache (and in TanStack Query's cache if the loader calls `ensureQueryData`).
    It does not render the destination component or its `pendingComponent`/`errorComponent`; those only render on an actual navigation, and no pending UI appears if the preload already finished.
- id: tanstack-router-loaders-04
  answer: |-
    `beforeLoad` runs before `loader` on navigation and preload; it is for guards and setup — auth checks, redirects (`throw redirect(...)`), and extending `context` by returning an object that is merged into the context available to child routes and their loaders. It does not provide `loaderData` to the component.
    `loader` fetches/prepares the route's data and its return value becomes `Route.useLoaderData()`.
    `context` is the typed dependency bag threaded through the router: initialized in `createRouter({ context })`, enriched by `beforeLoad` returns, and read as `context` in `beforeLoad`/`loader` or via `useRouteContext()` in components (commonly holding `queryClient`, auth client, or user info).
- id: tanstack-router-search-01
  answer: |-
    Add `validateSearch` to the route options: `validateSearch: (search: Record<string, unknown>) => ({ page: Number(search.page ?? 1) })`, or use a schema validator adapter such as `zodValidator` with Zod. The return type of `validateSearch` becomes the route's typed `search` object, available in `loader`, `loaderDeps`, `useSearch()`, and navigation APIs.
    Validate because URL search params are untrusted user input arriving as strings (or string arrays): you must coerce types, apply defaults, and reject invalid values (throwing triggers the error/404 handling) so bad URLs cannot crash loaders, and so TypeScript has accurate types for search params everywhere.
- id: tanstack-router-search-02
  answer: |-
    Treat the URL as the single source of truth: declare the param in `validateSearch`, read it with `Route.useSearch()`, and update it through `navigate({ search: (prev) => ({ ...prev, page: nextPage }) })` or `<Link search={{ page: nextPage }} />`. The functional updater preserves other search params, and navigation keeps back/forward, reload, and shareable links working.
    Anti-patterns: storing URL-worthy state solely in `useState` (lost on reload, not shareable, breaks back button), duplicating it in both local state and URL with a syncing `useEffect`, hand-building query strings via `window.location.search`, or putting unrelated transient UI state in the URL.
- id: tanstack-router-search-03
  answer: |-
    Search params are route-specific and untyped at the router-cache level unless declared. A loader can receive `search`, but the router decides when to re-run and cache a loader based on its declared dependencies (route ID, params, `loaderDeps`), not arbitrary properties read from `search`. Without declaring the dependency, changing `page` can reuse the cached loader result instead of re-running the fetch.
    Add `loaderDeps: ({ search }) => ({ page: search.page })` alongside `validateSearch`, and read `deps.page` (or `search.page`) inside the loader. This makes the loader re-run when `page` changes and keys preloads correctly.
- id: tanstack-router-search-04
  answer: |-
    The validated return type of `validateSearch` becomes part of the generated route tree's type for that route, so all navigation is checked at compile time: `<Link to="/posts" search={{ page: 2 }} />`, `navigate({ to: '/posts', search: ... })`, `router.navigate`, and `Route.useSearch()` (or `useSearch({ from: '/posts' })`) all know the exact search shape.
    Missing required search params, wrong value types, misspelled or extra keys produce TypeScript errors and autocomplete suggestions; `loaderDeps` is typed from the same search type.
- id: tanstack-router-typesafety-01
  answer: |-
    With file-based routing, the Vite plugin (or `tsr generate` CLI) scans `src/routes`, wires each file to `createFileRoute('/path')`, and generates `routeTree.gen.ts`. That generated file exports the typed `routeTree` object and the `RouteTree` / `FileRoutesByPath` types describing every route's path, params, search schema, loader data, and context.
    Passing `routeTree` to `createRouter({ routeTree })` parameterizes the router by that tree, so `<Link>`, `navigate`, `useParams`, `useSearch`, `useLoaderData`, and `useRouteContext` infer valid routes and types across the app. Regenerating the file whenever routes change keeps compile-time checks and autocomplete in sync with the actual route directory.
- id: tanstack-router-typesafety-02
  answer: |-
    It is checked against the generated route tree: (1) `"/posts/$postId"` must be an existing route path, with autocomplete for valid `to` values — a typo or nonexistent path fails compilation; (2) `params` is required for that route and must contain exactly its declared dynamic params, here `postId` as a string — missing `postId`, unknown keys, or wrong types are compile errors; (3) if the route defines `validateSearch`, required `search` properties are also checked, along with other typed link options like `hash`, `state`, `preload`, and `replace`.
    In short, invalid URLs, missing params, and mismatched search params fail at build time instead of at runtime.
