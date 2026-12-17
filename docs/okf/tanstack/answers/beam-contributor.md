# tanstack knowledge benchmark — answers
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: tanstack-query-keys-01
  answer: |
    A query key is the serializable identifier for a cached query. Two keys refer to the same cache entry when they are deeply/structurally equal, not by object reference.
- id: tanstack-query-keys-02
  answer: |
    Hierarchical keys let broad prefixes represent families of queries. Invalidation with a prefix such as ['todos'] matches all keys starting with that prefix, so related queries can be invalidated or refetched together.
- id: tanstack-query-keys-03
  answer: |
    The cache cannot distinguish requests for different users, so stale or wrong data can be shown and requests can be incorrectly deduplicated. The rule is to include every variable used by queryFn in the query key.
- id: tanstack-query-keys-04
  answer: |
    One network request fires. TanStack Query deduplicates concurrent fetches for the same key and shares the in-flight promise among observers.
- id: tanstack-caching-01
  answer: |
    staleTime controls how long data is considered fresh, which affects refetching on mount, focus, or reconnect. gcTime controls how long an inactive query remains in cache before garbage collection. staleTime is about freshness; gcTime is about cache lifetime.
- id: tanstack-caching-02
  answer: |
    With staleTime 0, cached data is immediately stale, so a remount shows the cached data while triggering a background refetch. The user sees stale data first, then an update when the refetch resolves.
- id: tanstack-invalidation-01
  answer: |
    It marks matching queries as stale and refetches active matching queries by default. Inactive matching queries are marked stale and refetch later when used again. It does not remove cached data.
- id: tanstack-invalidation-02
  answer: |
    Use setQueryData when you already know the updated server result and want an immediate cache update without another request. The tradeoff is manual cache consistency and possible drift; invalidation is safer but costs an extra fetch.
- id: tanstack-mutations-01
  answer: |
    useQuery reads and caches data automatically; useMutation performs writes and is triggered manually with mutate or mutateAsync. In v5, mutation status uses isPending, isSuccess, and isError rather than isLoading.
- id: tanstack-mutations-02
  answer: |
    A mutation changes server state, so invalidating related queries marks them stale and refetches active ones. This keeps the UI synchronized with the backend after the write.
- id: tanstack-mutations-03
  answer: |
    onMutate cancels outgoing refetches, snapshots previous data, applies the optimistic update, and returns the snapshot as context. onError rolls the cache back to the snapshot. onSettled invalidates or refetches the query so the cache syncs with the server regardless of outcome.
- id: tanstack-mutations-04
  answer: |
    mutate is fire-and-forget and uses callbacks; mutateAsync returns a promise that resolves or rejects. A mutation is known to have failed through its isError status, error property, or the rejected mutateAsync promise.
- id: tanstack-query-fn-01
  answer: |
    fetch resolves for HTTP error responses, so TanStack Query sees them as successful. The fix is to check response.ok and throw an Error for non-2xx responses.
- id: tanstack-query-fn-02
  answer: |
    A queryFn should be a pure fetch; side effects can run repeatedly, race, or behave unexpectedly under retries and StrictMode. Handle side effects in component effects, query callbacks where available, or after data is returned.
- id: tanstack-query-fn-03
  answer: |
    Use enabled with a condition such as enabled: !!userId. Until the condition is true, the query does not fetch and remains disabled, with fetchStatus idle and no network request.
- id: tanstack-suspense-01
  answer: |
    useSuspenseQuery suspends the component until data is available and always returns defined data instead of loading flags. The component must be wrapped in a Suspense boundary.
- id: tanstack-suspense-02
  answer: |
    Fetch errors are thrown to the nearest Error Boundary. Handle them with an ErrorBoundary fallback and a reset/retry mechanism; the error is also stored in the query cache.
- id: tanstack-suspense-03
  answer: |
    Each sibling suspends independently, so React can wait for one query before starting the next, creating a waterfall. Avoid it by prefetching in a parent or loader, using useQueries, or combining the fetches.
- id: tanstack-suspense-04
  answer: |
    No. useSuspenseQuery does not support conditional execution with enabled. Use conditional rendering, useQuery with enabled, or fetch the dependency in a parent/loader instead.
- id: tanstack-prefetch-01
  answer: |
    Use ensureQueryData in a loader. prefetchQuery only triggers a fetch and does not return the data, while ensureQueryData returns cached or freshly fetched data for use before render.
- id: tanstack-prefetch-02
  answer: |
    prefetchQuery does not throw fetch errors to the caller, while fetchQuery does. Error handling matters when a loader or caller needs to react to or propagate fetch failures.
- id: tanstack-router-loaders-01
  answer: |
    A route loader runs before the route renders and can await data. The component reads it with useLoaderData. Unlike useEffect fetching, it avoids post-render loading states and request waterfalls.
- id: tanstack-router-loaders-02
  answer: |
    Provide one QueryClient through router context, call ensureQueryData or queryOptions in the loader, and use useQuery with the same key in the component. Both share the same cache, preventing double fetching.
- id: tanstack-router-loaders-03
  answer: |
    On link hover or focus, the router preloads the route. This runs the route's loader and any needed beforeLoad logic, but does not render the component.
- id: tanstack-router-loaders-04
  answer: |
    beforeLoad runs before the loader and is used for guards, redirects, context setup, or auth checks. loader fetches route data. Router context is the shared, type-safe dependency object passed to routes and loaders.
- id: tanstack-router-search-01
  answer: |
    Provide validateSearch on the route with a schema or parser. The router validates and coerces search params, then infers their TypeScript type for the route. Validation prevents invalid params and gives type safety.
- id: tanstack-router-search-02
  answer: |
    Store the filter in the URL and update it through router navigation, such as navigate with a search updater or Link search props. The anti-pattern is keeping URL-backed state only in local component state.
- id: tanstack-router-search-03
  answer: |
    Loaders do not automatically depend on search params for caching and execution. Add loaderDeps to declare which search values the loader needs, then read them from deps in the loader.
- id: tanstack-router-search-04
  answer: |
    Links and navigation to that route are type-checked against the validated search shape. Missing, extra, or wrongly typed search params produce compile-time errors.
- id: tanstack-router-typesafety-01
  answer: |
    File-based routing generates route definitions and routeTree.gen.ts from the file structure. That generated route tree is passed to createRouter, enabling compile-time type safety for paths, params, and search across the app.
- id: tanstack-router-typesafety-02
  answer: |
    It checks that the route path exists, that required params such as postId are provided, and that their types match. Passing a number where a string is expected fails at compile time.
