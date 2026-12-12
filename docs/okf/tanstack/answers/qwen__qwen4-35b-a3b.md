# tanstack knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: tanstack-query-keys-01
  answer: |
    A query key is the unique identifier for a cache entry in the QueryClient cache.
    It is an array (e.g. ['todos', 5, 'filter=done']) whose contents fully describe the
    data being cached. The client decides two keys are the same entry by comparing a
    stable, deterministic serialization of the key array (a hash of the serialized form):
    same serialized content => same cache entry, different content => different entry.
    Order and types matter (['a','b'] !== ['b','a']), and the array must be serializable.

- id: tanstack-query-keys-02
  answer: |
    Hierarchical keys let you invalidate or fetch by prefix. Invalidating ['todos']
    matches and invalidates every query whose key starts with ['todos'] (['todos', 5],
    ['todos', 5, 'comments'], etc.), so one call can refresh a whole family of related
    queries. Flat, unrelated keys force you to enumerate each one. It also makes cache
    structure predictable and enables partial matching / selective fetching.

- id: tanstack-query-keys-03
  answer: |
    Two different userIds produce the same key ['projects'], so the second user's
    request would be served the first user's cached data (or vice versa) — a stale/wrong
    data bug. The rule: every variable the queryFn depends on must be part of the key,
    so the key uniquely identifies the data. Fix: ['projects', userId].

- id: tanstack-query-keys-04
  answer: |
    One request. Mounting the same key twice creates two observers on the same cache
    entry; the query is deduplicated and only fetches once (unless the data is already
    fresh, in which case zero requests fire and both observers just read the cache).
    This deduplication is the whole point of keying.

- id: tanstack-caching-01
  answer: |
    staleTime controls freshness: for that long after a fetch, data is considered fresh
    and will NOT be refetched on mount, window focus, or network reconnect. After it
    expires, data is stale and will be refetched (while still being served).
    gcTime (formerly cacheTime) controls retention: how long an unused (no observers /
    inactive) cache entry stays in memory before being garbage collected. In short:
    staleTime = when to refetch; gcTime = when to delete unused cached data.

- id: tanstack-caching-02
  answer: |
    With staleTime: 0 the data is stale immediately. On remount the user instantly sees
    the cached data (stale-while-revalidate), then a background refetch fires; if the
    server data changed, the UI updates after the refetch lands. So: instant paint, then
    a possible silent update/flicker. This is why you usually set a staleTime > 0.

- id: tanstack-invalidation-01
  answer: |
    It marks all matching queries (by key prefix) as stale/invalidated and refetches the
    ones that currently have active observers. It does not delete the data immediately —
    the old data stays visible until the refetch returns (unless you opt into refetchType
    or remove behaviors). Queries with no observers just get flagged stale so they refetch
    next time they're observed.

- id: tanstack-invalidation-02
  answer: |
    Use setQueryData when the mutation response already contains the authoritative new
    state (e.g. the server returns the updated/created entity) and you can update the
    cache directly — it avoids an extra network round trip and gives instant UI updates.
    Tradeoff: you must manually update every affected key (lists, details, counts) and
    risk diverging from the server if other data depends on it; invalidateQueries is
    simpler and always consistent but costs a refetch.

- id: tanstack-mutations-01
  answer: |
    useQuery is declarative and cache-oriented: it runs automatically on mount and keeps
    data fresh. useMutation is imperative for writes: it does not auto-run, has no cache,
    and you trigger it by calling mutate(vars) or mutateAsync(vars). You track it via the
    returned result: status ('idle' | 'pending' | 'success' | 'error' in v5), plus helpers
    like isPending/isSuccess/isError (v5 renamed the old isLoading to isPending). Note:
    in v5 the per-call callbacks (onSuccess/onError/onSettled) are passed to mutate(),
    though the docs' optimistic-update pattern still shows onMutate/onError/onSettled on
    the useMutation options — I'm slightly less certain about the exact callback placement
    across v5 minor versions.

- id: tanstack-mutations-02
  answer: |
    After a successful mutation the server state has changed, so any cached queries that
    depend on it (lists, counts, related details) are now stale. Calling
    queryClient.invalidateQueries in onSuccess marks them stale and refetches active ones,
    so the UI converges to the server's truth without manually updating every key. It's
    the simplest correct way to keep caches consistent after writes.

- id: tanstack-mutations-03
  answer: |
    onMutate: cancel any in-flight refetches for affected queries, snapshot the current
    data (for rollback), apply the optimistic update via setQueryData, and return the
    snapshot as context.
    onError: use the returned context to roll back the optimistic change (restore the
    snapshot) and optionally show an error.
    onSettled: run regardless of outcome — typically invalidate the affected queries so
    the cache is reconciled with the server (success confirms, error reverts to real data).

- id: tanstack-mutations-04
  answer: |
    mutate is fire-and-forget: it takes variables and optional callbacks, does not return
    a promise, and errors are delivered via the onError callback / result state.
    mutateAsync returns a promise, so you must handle failures with .catch or try/catch.
    A mutation "knows" it failed when its mutationFn's promise rejects: the result becomes
    status 'error' with the error object, and the corresponding callback/rejection fires.

- id: tanstack-query-fn-01
  answer: |
    fetch does not reject on HTTP error statuses — it resolves for 4xx/5xx. So the queryFn
    returns successfully and the query never enters an error state. Fix: check the response
    and throw, e.g. `if (!res.ok) throw new Error('Request failed: ' + res.status)`, or use
    a client that rejects on non-2xx (axios, ky).

- id: tanstack-query-fn-02
  answer: |
    A queryFn should be a pure function that only fetches and returns data. TanStack Query
    may call it multiple times (retries, refetches on focus/reconnect, remounts, React
    StrictMode double-invocation), so side effects like setState would fire repeatedly and
    desynchronize component state. Instead, derive everything from the query result in the
    component (data/isPending/isError) and keep the queryFn side-effect free.

- id: tanstack-query-fn-03
  answer: |
    Use the enabled option: `enabled: !!userId` (and include userId in the key). Until
    userId is known the query does not fetch; in v5 its status is 'pending' but
    fetchStatus is 'idle' (isPending true, isFetching false). Once enabled flips true it
    fetches normally.

- id: tanstack-suspense-01
  answer: |
    useSuspenseQuery suspends the component (throws a promise) until the data resolves,
    so it always returns defined data with no isLoading/isError states. The component must
    be wrapped in a React <Suspense> boundary (and in TanStack Router/Start, typically an
    error boundary too). It's the suspense-based replacement for useQuery when you want
    load-or-suspend semantics.

- id: tanstack-suspense-02
  answer: |
    Errors are thrown during render, so they bubble up to the nearest error boundary
    (TanStack Router's <ErrorBoundary> / TanStack Start error boundary, or a React error
    boundary). You handle them there (e.g. router-level errorComponent / ErrorBoundary
    fallback), not via try/catch inside the component or an isError state.

- id: tanstack-suspense-03
  answer: |
    Each sibling suspends independently; when a shared Suspense boundary is used, the
    boundary can't render its children until the suspending content resolves, and if one
    sibling's data is needed by another component that renders later, the second fetch
    only starts after the first finishes — a waterfall. (I'm moderately confident on the
    exact mechanics here.) Avoid it by: prefetching data in route loaders before render,
    using useQueries to run independent queries in parallel, or lifting/shared-ing the
    query so siblings don't each wait on separate round trips.

- id: tanstack-suspense-04
  answer: |
    No. useSuspenseQuery does not support being conditionally disabled (no `enabled`
    gating like useQuery); it must always fetch, because suspending is its contract.
    For dependent queries use useQuery with enabled, restructure so the dependency is
    resolved before rendering the suspense query, or do the gating in a route loader.

- id: tanstack-prefetch-01
  answer: |
    ensureQueryData. It returns the cached data if it's fresh, otherwise fetches, and it
    returns a promise you can await in the loader — guaranteeing the data is present before
    the component renders. prefetchQuery only fires a background fetch and does not block
    or guarantee freshness, so it can't guarantee availability before render.

- id: tanstack-prefetch-02
  answer: |
    prefetchQuery is fire-and-forget: it swallows errors and never throws (good for
    best-effort warming). fetchQuery returns a promise that rejects on failure, so you must
    handle the error. Error handling matters when the data is critical (e.g. a route loader
    or a blocking fetch) and you need to know about/surface failures; for optional
    prefetches, swallowing is fine.

- id: tanstack-router-loaders-01
  answer: |
    A loader is a route function that runs before the route component renders, fetches the
    data for that route, and returns it. The component reads it via Route.useLoaderData() /
    useLoaderData (or the loaderData passed to the component). Unlike a useEffect fetch,
    the loader runs during navigation before paint, so there's no loading flash in the
    component, it participates in router prefetching/preloading, and it avoids client-side
    waterfalls.

- id: tanstack-router-loaders-02
  answer: |
    Share one QueryClient instance app-wide, and in the loader call
    queryClient.ensureQueryData({ queryKey, queryFn }) (or prefetchQuery) using the SAME
    queryKey the component's useQuery will use. The loader populates the cache, then the
    component's useQuery with that key finds the data already cached and doesn't refetch —
    one cache, one fetch.

- id: tanstack-router-loaders-03
  answer: |
    On hover/focus (defaultPreload 'intent'), the router preloads the target route by
    running its loader so the data is cached before the user actually navigates — making
    navigation feel instant. The route's loader runs during the preload (the component is
    not rendered). I'm less certain whether beforeLoad also runs during a preload; my
    understanding is the loader is the primary function invoked, and beforeLoad is tied to
    actual navigation — flagging that as uncertain.

- id: tanstack-router-loaders-04
  answer: |
    beforeLoad runs before the loader and is for pre-flight concerns: auth/permission
    checks, redirects (throw redirect(...)), and setting up data the loader needs. The
    loader fetches the route's data. Router context is shared, app-wide data (e.g.
    queryClient, current user, feature flags) made available to every route function and
    component, typically provided via createRootRouteWithContext / RouterContext.

- id: tanstack-router-search-01
  answer: |
    Define validateSearch on the route (a zod/valibot schema or a parse function). The
    router then validates and parses incoming search params, so useSearch/navigate/Link get
    fully typed, validated search. Validate to reject malformed or typo'd params, enforce
    types/coercion/defaults, and keep URL state trustworthy and type-safe everywhere.

- id: tanstack-router-search-02
  answer: |
    Keep it in the URL: read it with useSearch and update it with navigate({ search }) or
    a <Link> with the new search — so the filter/page survives reloads, back/forward, and
    is shareable/bookmarkable. The anti-pattern is storing it in component useState (or
    disconnected global state) so it's lost on refresh and can't be deep-linked.

- id: tanstack-router-search-03
  answer: |
    Loader functions don't automatically receive validated search params. You add
    validateSearch to define/type them, and then make the search available to the loader —
    the established pattern is to use loaderDeps (or pass the search into the query key and
    fetch via queryClient in the loader) so the loader keys off / re-runs for the current
    search. I'm not fully certain of the exact accessor TanStack Router exposes for search
    inside a loader across versions, so I'd verify the precise API before relying on it.

- id: tanstack-router-search-04
  answer: |
    Every place you navigate or link gets compile-time checking: <Link to="...">, navigate(),
    and useSearch are typed against the route's validated search schema — missing required
    params, unknown keys, or wrong-typed values become TypeScript errors, and you get
    autocomplete for valid params. It makes URL state end-to-end type safe across the app.

- id: tanstack-router-typesafety-01
  answer: |
    With file-based routing, a build plugin (e.g. @tanstack/router-plugin / TanStack Start)
    scans the routes directory and generates routeTree.gen.ts, which contains the typed
    route tree: each file path mapped to its route object with inferred params (from $path
    segments), validated search types, loader data types, and the full router type. That
    generated tree is what makes `to`, `params`, `search`, and loader data type-checked
    everywhere (Link, navigate, useParams, useSearch, useLoaderData).

- id: tanstack-router-typesafety-02
  answer: |
    It checks that '/posts/$postId' is a real registered route, that the $postId segment
    exists in that path, and that params supplies exactly the required postId with a
    compatible type (string here). Omitting postId, adding an unknown param, or passing the
    wrong type is a compile error; it also validates search params if the route defines
    validateSearch. So the link is verified correct at build time, not just at runtime.
```
