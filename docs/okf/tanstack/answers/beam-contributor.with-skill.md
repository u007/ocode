# tanstack knowledge benchmark — answers WITH derived skill prepended
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: tanstack-query-keys-01
  answer: |
    A query key is a serializable array that identifies one cache entry. The client treats two keys as the same entry when their array structure and values are equal; object property order is ignored, but array order matters.
- id: tanstack-query-keys-02
  answer: |
    Hierarchical keys let a short prefix name a whole family and a longer key name one item. Invalidation matches by prefix, so ['todos'] can invalidate every todo query while ['todos', id] targets one.
- id: tanstack-query-keys-03
  answer: |
    The cache key no longer reflects the data actually fetched, so different users can share or reuse the wrong cached result. Rule: include every variable used by queryFn in the query key.
- id: tanstack-query-keys-04
  answer: |
    One network request fires. Observers with the same key share the in-flight request and cached result.
- id: tanstack-caching-01
  answer: |
    staleTime is how long cached data is considered fresh before a refetch is triggered on mount/focus/reconnect. gcTime is how long inactive cached data is kept before garbage collection after the last observer unmounts.
- id: tanstack-caching-02
  answer: |
    With staleTime 0, the cached data is immediately stale, so remounting triggers a background refetch. The user first sees the stale cached data, then the UI updates when fresh data arrives.
- id: tanstack-invalidation-01
  answer: |
    It marks matching queries stale and refetches active ones; inactive matching queries are marked stale and refetch on their next mount.
- id: tanstack-invalidation-02
  answer: |
    Use setQueryData when you already know the exact new cached value and want an immediate update without a network request. The tradeoff is manual cache maintenance and possible drift versus invalidation's extra fetch but server-authoritative consistency.
- id: tanstack-mutations-01
  answer: |
    useMutation is for writes and does not auto-run; you trigger it with mutate or mutateAsync and track status such as isPending, isSuccess, and isError. In v5, pending is the loading status name rather than isLoading.
- id: tanstack-mutations-02
  answer: |
    It marks dependent queries stale and refetches active ones so the cache reflects the server's post-mutation state instead of stale pre-mutation data.
- id: tanstack-mutations-03
  answer: |
    onMutate cancels outgoing queries, snapshots previous cache, and applies the optimistic update. onError rolls back to the snapshot. onSettled invalidates or refetches to reconcile with the server.
- id: tanstack-mutations-04
  answer: |
    mutate returns nothing and reports failure through onError and isError. mutateAsync returns a promise, so the caller must await or catch its rejection. A mutation fails only when its function throws or returns a rejected promise.
- id: tanstack-query-fn-01
  answer: |
    fetch resolves successfully even for HTTP error statuses, so TanStack Query treats the response as success. Fix by checking response.ok and throwing an error, or using a fetch wrapper that throws on non-2xx responses.
- id: tanstack-query-fn-02
  answer: |
    queryFn may run multiple times, including during refetches or StrictMode, so side effects such as setState can cause duplicate or unexpected updates. Return data from queryFn and handle side effects in the component, useEffect, or mutation callbacks instead.
- id: tanstack-query-fn-03
  answer: |
    Use enabled: !!userId. Until enabled, the query is disabled: it stays pending with fetchStatus idle and does not fetch.
- id: tanstack-suspense-01
  answer: |
    useSuspenseQuery suspends rendering until data is available and does not expose loading/error states directly. The component must be wrapped in Suspense, usually with an error boundary as well.
- id: tanstack-suspense-02
  answer: |
    Fetch errors are thrown to the nearest error boundary. Handle them with an ErrorBoundary fallback and retry/reset behavior; the queryFn must throw on bad responses.
- id: tanstack-suspense-03
  answer: |
    Sibling components can suspend sequentially, making their fetches happen one after another. Avoid it by using useSuspenseQueries in one component or prefetching the data earlier.
- id: tanstack-suspense-04
  answer: |
    No. useSuspenseQuery cannot be disabled with enabled; it must always resolve data. Use useQuery with enabled for dependent or conditional fetching, or conditionally render the suspense component.
- id: tanstack-prefetch-01
  answer: |
    Use ensureQueryData in a loader because it fetches if needed and returns the data, guaranteeing it is available. prefetchQuery only warms the cache, returns no data, and swallows errors.
- id: tanstack-prefetch-02
  answer: |
    fetchQuery returns data and throws on failure, so use it when the caller needs the value or must react to errors. prefetchQuery resolves without data and swallows errors, so use it for best-effort warming.
- id: tanstack-router-loaders-01
  answer: |
    A route loader runs before the route renders and can fetch or prepare data. The component reads it with Route.useLoaderData or useLoaderData. Unlike useEffect fetching, data is available on first render and avoids a loading waterfall.
- id: tanstack-router-loaders-02
  answer: |
    In the loader, call queryClient.ensureQueryData with shared queryOptions, and use the same queryOptions with useQuery or useSuspenseQuery in the component. Both then use the same cache entry.
- id: tanstack-router-loaders-03
  answer: |
    Preloading fetches route data before navigation, commonly on hover or intent, so navigation feels instant. During preload, the route's beforeLoad and loader run.
- id: tanstack-router-loaders-04
  answer: |
    beforeLoad runs before loader and is used for guards, redirects, and preparing context. loader fetches route data. context is the shared object passed to route functions and components for dependencies such as a query client.
- id: tanstack-router-search-01
  answer: |
    Pass a validateSearch schema to the route; it validates and coerces untrusted URL input and supplies defaults or fallbacks. This types useSearch and navigation to the route.
- id: tanstack-router-search-02
  answer: |
    Keep the URL as the source of truth: read with Route.useSearch and update with navigate({ search: (prev) => ({ ...prev, page: 2 }) }) or Link search. The anti-pattern is copying a search param into useState and syncing manually.
- id: tanstack-router-search-03
  answer: |
    A loader is cached by route and params, so search changes do not automatically rerun it. Add loaderDeps to extract the needed search params and make them part of the loader dependency.
- id: tanstack-router-search-04
  answer: |
    useSearch returns the validated typed object, and Link or navigate calls are compile-checked against the search schema, so missing or mistyped params become type errors.
- id: tanstack-router-typesafety-01
  answer: |
    File-based routing generates routeTree.gen.ts, a typed manifest of the route tree. It enables end-to-end type safety for route paths, params, search, and loader data.
- id: tanstack-router-typesafety-02
  answer: |
    It checks that the path exists, that required params such as postId are provided with the expected type, and that required search params are supplied. Missing or incorrectly typed values fail at compile time.
