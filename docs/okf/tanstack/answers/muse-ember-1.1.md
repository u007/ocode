- id: tanstack-query-keys-01
  answer: |
    A query key is an array identifier for a query's cached data, e.g. ['todos', { status: 'done' }]. TanStack Query hashes it deterministically (stable JSON hashing, with object key order normalized) and uses that hash as the cache map key. Two keys refer to the same cache entry iff their hashes are deeply equal: same array order and values. So ['user', 5] always hits the same entry, while ['user', 5] and ['user', 6], or ['todos', 'a', 'b'] vs ['todos', 'b', 'a'], are different entries. All variables that affect queryFn's result belong in the key.
- id: tanstack-query-keys-02
  answer: |
    Hierarchy gives you prefix/group matching for free. invalidateQueries, removeQueries, cancelQueries and setQueryData default to partial (prefix) matching: ['todos'] matches ['todos'], ['todos', 5] and ['todos', { page: 2 }], but not ['todo']. So structuring keys as ['todos'], ['todos', todoId], ['todos', { filters }] lets one broad invalidation refresh the whole family, or a narrower key refresh just one item. It mirrors your data model, makes invalidation predictable, and avoids refetching unrelated queries or missing related ones.
- id: tanstack-query-keys-03
  answer: |
    It breaks correctness and isolation. The cache identity is only ['projects'], so project data for user A is served to user B, switching userId does not create a new entry or necessarily refetch the right data, and two queries returning different users' projects dedupe onto one request/cache slot. Rule: the query key must contain every variable queryFn depends on. Use ['projects', userId] (and include filters, pagination, language, etc.), so a dep change means a new cache entry and a new fetch.
- id: tanstack-query-keys-04
  answer: |
    One network request. TanStack Query dedupes by key: the first mount starts the fetch and stores the in-flight promise in the cache; the second mount with the same hashed key ['user', 5] attaches to the same query/cache entry and shares its result and state updates. Both components re-render when it resolves, with no duplicate queryFn call (assuming it is not already fresh/stale in a way that triggers a background refetch).
- id: tanstack-caching-01
  answer: |
    staleTime: how long fetched data is considered fresh. While fresh, mounts/focus/reconnect do not refetch. Default 0 = immediately stale. gcTime (cacheTime before v5): how long an inactive, unobserved query's cached data is kept in memory before it is garbage-collected and deleted. Default 5 minutes. So staleTime controls refetching of still-cached data; gcTime controls memory retention after no component is using it. Data can be stale but still present and instantly usable, until gcTime elapses with no observers.
- id: tanstack-caching-02
  answer: |
    With staleTime: 0, cached data from a moment ago is already stale, so remounting immediately triggers a background refetch. User-visible behavior: the component usually renders instantly with the cached data (no loading spinner) while a refetch runs in the background, then re-renders when fresh data arrives. It does not wait or blank out, unless the cache was garbage-collected or there was no cached data.
- id: tanstack-invalidation-01
  answer: |
    It marks all queries whose keys prefix-match ['todos'] as invalidated/stale (isInvalidated = true); it does not delete their cached data. Active (mounted/observed) matching queries then refetch immediately; inactive ones are only marked stale and refetch on next mount/use. This forces server truth to be re-fetched for the todos family without discarding data users are currently seeing.
- id: tanstack-invalidation-02
  answer: |
    Use setQueryData when the mutation response already gives you the correct new value (or the exact cache patch) for a known query, e.g. patching ['todos', id] or appending the created item to ['todos']. Tradeoff: you get an instant, flicker-free, network-free update, and it works even for inactive queries; but you must maintain the cache shape yourself, and you risk divergence if the server normalizes/transforms data, computes derived fields, or other clients change the same data. Use invalidateQueries when affected queries are unknown/complex, or you want the server to be the source of truth, at the cost of a refetch and possible loading/flicker.
- id: tanstack-mutations-01
  answer: |
    useQuery is declarative, cached, keyed and auto-runs when observed; useMutation is imperative and uncached: it does nothing until you call it, for side effects like POST/PUT/DELETE. Trigger with mutation.mutate(variables) (or mutateAsync). Track via the returned object: in v5, status is 'idle' | 'pending' | 'success' | 'error', with booleans isPending, isSuccess, isError, plus data, error, and variables for the last call. Note v4's isLoading is renamed/replaced by isPending in v5.
- id: tanstack-mutations-02
  answer: |
    Common pattern: onSuccess: () => queryClient.invalidateQueries({ queryKey: ['todos'] }). The mutation changed server state, so cached reads (lists, details, counts) are now stale/wrong. Invalidating marks them stale and refetches active ones, reconciling the UI with the server (new item appears, deleted item disappears, server-computed fields update) without manual cache surgery. It trades an extra refetch for correctness/simplicity.
- id: tanstack-mutations-03
  answer: |
    onMutate (async): cancel in-flight queries for the target key, snapshot previous data (queryClient.getQueryData), optimistically setQueryData with the predicted new value, and return the snapshot/context. onError: roll back by setQueryData(key, context.previousData) (and surface a toast/undo); also may restore other side effects. onSettled: invalidateQueries for that key (success or failure) to refetch and reconcile optimistic data with server truth. Optional onSuccess can also reconcile with the real response. Net: instant UI, clean rollback on failure, authoritative refetch at the end.
- id: tanstack-mutations-04
  answer: |
    mutate(variables) is fire-and-forget: it runs the mutationFn, reports success/failure via callbacks (onSuccess/onError/onSettled) and observable state, and does not return a rejecting promise. mutateAsync(variables) returns a Promise that resolves with the mutation result or rejects with the error, so you can await/try-catch it in an async handler. A mutation knows it failed when mutationFn throws/rejects: status becomes 'error', isError is true, and mutation.error holds the thrown value (and onError callbacks fire). Unhandled mutateAsync rejections will surface as unhandled promise rejections if not caught.
- id: tanstack-query-fn-01
  answer: |
    fetch only rejects on network failure; it resolves normally for HTTP 4xx/5xx, so a 500 body is treated as successful data and no error state is set. Fix: after await fetch(...), throw on !response.ok (ideally with status/body): if (!res.ok) throw new Error(`HTTP ${res.status}`); then return res.json(). Some HTTP-client defaults (e.g. axios) already throw, but bare fetch does not.
- id: tanstack-query-fn-02
  answer: |
    queryFn must be a pure, idempotent data fetcher: TanStack may call it multiple times (mount, deduping, retries, refetch on focus/reconnect, StrictMode double-invocation in dev) and may discard/retry results. setState or other side effects inside it can fire repeatedly, race with cleanup, set state after unmount, trigger render loops, and make failures duplicate (toasts, navigation, writes). Instead, return the data from queryFn and do side effects in response to lifecycle/events: event handlers, useEffect watching data/error, mutation callbacks, or router/error-boundary handling. (v5 removed useQuery onSuccess/onError/onSettled options for this reason.)
- id: tanstack-query-fn-03
  answer: |
    Use enabled: enabled: userId != null (or Boolean(userId)). While enabled is false, the query does not fetch, does not run queryFn, and sits in a disabled pending/idle-fetch state: status 'pending', fetchStatus 'idle', isPending true but isLoading false, data undefined. Once userId is set and the key e.g. ['projects', userId] changes, it enables and fetches normally. Keep userId in the key as well so the enabled query result is tied to that user.
- id: tanstack-suspense-01
  answer: |
    useSuspenseQuery behaves like useQuery but suspends: while data is loading it throws a promise, and on error it throws the error, instead of returning status/isLoading/isError flags. On success data is always defined (no undefined loading branch). It requires a React Suspense boundary ancestor (<Suspense fallback={...}>) to catch the thrown promise, and normally an error boundary for errors. You remove loading/error branching in the component; ancestors handle those states.
- id: tanstack-suspense-02
  answer: |
    Fetch errors are thrown during render and propagate to the nearest React error boundary (in TanStack Router, typically the route's errorComponent / ErrorBoundary). The component using useSuspenseQuery does not receive error/isError. Handle them with an error boundary that can display/retry (e.g. reset the boundary / invalidate the query and remount), log/report the error there, and optionally provide route-level default error handling. A Suspense fallback alone does not catch errors.
- id: tanstack-suspense-03
  answer: |
    The first sibling suspends and unmounts/hides the tree below the boundary; the second sibling does not render (so its hook does not run) until the first promise resolves. Its fetch therefore starts only afterwards: a request waterfall. Avoid by starting independent fetches before render: prefetch/ensureQueryData for both in a parent/router loader, preload in a parent component, or fetch both with plain useQuery in parallel in a parent and pass data down / use Suspense only at a higher level. Sibling Suspense components each under their own boundary also lets them render/suspend independently.
- id: tanstack-suspense-04
  answer: |
    No. useSuspenseQuery does not support enabled: false for dependent queries; it always tries to fetch/suspend (enabled is not a supported escape hatch — passing it is ignored/deprecated, and data still suspends until resolved). For dependencies: use plain useQuery with enabled: !!userId, or conditionally render a child component that calls useSuspenseQuery only after the parent has userId, or resolve the dependency in a loader/parent with ensureQueryData before rendering the suspending component.
- id: tanstack-prefetch-01
  answer: |
    Use ensureQueryData when the loader must guarantee data (and return it as loader data) before render. ensureQueryData({ queryKey, queryFn }): if cached data is fresh, returns it; if stale/missing, fetches (like fetchQuery) and returns the data, and errors propagate so the route error boundary can handle them. prefetchQuery: fetches in the background only if needed, returns a promise that resolves to void, and swallows errors — it warms the cache but gives you no data and no guarantee/error signal. So ensureQueryData for loaders that depend on the result; prefetchQuery for speculative warming (hover, idle).
- id: tanstack-prefetch-02
  answer: |
    prefetchQuery: if data is stale/missing it runs queryFn in the background, does not return data, and never throws (errors are swallowed, though the query state may record them); ideal for preload-on-hover/intent where failure should be silent. fetchQuery: if data is fresh returns cached data, otherwise fetches, returns the data, and rejects/throws on error. Difference matters in loaders and critical paths: use fetchQuery/ensureQueryData when the caller needs the value or must react to failure (error boundary/offline handling); use prefetchQuery when you only want a warmed cache and must not break navigation/rendering on failure.
- id: tanstack-router-loaders-01
  answer: |
    A route loader is an async function on the route definition that runs when the route is matched/navigated to (and during preload/SSR), before the route component renders. It can use params, loaderDeps, context and beforeLoad context, and its return value becomes typed loader data read in the component via Route.useLoaderData() (or getRouteApi(routeId).useLoaderData()), optionally streamed/deferred. Unlike a useEffect fetch, it does not run after first render, so there is no mount-then-spinner waterfall, it participates in SSR/preloading/caching, and navigation can wait for / parallelize it with component code loading.
- id: tanstack-router-loaders-02
  answer: |
    Put the QueryClient in the router context (createRouter({ context: { queryClient } })), and in the route loader call queryClient.ensureQueryData({ queryKey, queryFn }) (or prefetchQuery + useSuspenseQuery) and return that data. The component then reads the same key via useQuery/useSuspenseQuery. Because both go through the one QueryClient cache keyed by queryKey, loader and component share the entry: the loader populates/reuses it, the component hits fresh cache and does not refetch — no double-fetch. This is the recommended TanStack Router + Query integration, often paired with SSR dehydration.
- id: tanstack-router-loaders-03
  answer: |
    By default (preload: 'intent' in examples, hover/touch intent), moving the pointer over / touching a <Link> starts preloading the target route so navigation feels instant by the time of the click. During preload the router runs the route's beforeLoad and loader (match-loading work, including loader data fetching via ensureQueryData/prefetch) and loads the route component code chunk — but it does not mount/render the component. If the user never navigates, the data/component are simply cached (subject to preload gesture/staleness settings).
- id: tanstack-router-loaders-04
  answer: |
    beforeLoad runs before loader, for every matching route (parent to leaf), and is for auth/guards/context/redirects: it can throw redirect() if unauthenticated, check permissions, and return extra context. loader runs after beforeLoad and is for data fetching. Router context is the shared object passed at createRouter time (e.g. { queryClient, auth }) accessible to beforeLoad/loader/components via route options/router context. Values returned from beforeLoad are merged/extended into context for child routes and for that route's loader, enabling layered auth/user context flowing down the tree.
- id: tanstack-router-search-01
  answer: |
    Define validateSearch on the route, e.g. validateSearch: (search) => ({ page: Number(search.page ?? 1), filter: typeof search.filter === 'string' ? search.filter : undefined }) — often with a schema library like Zod (zodValidator). TanStack parses the raw URL search, passes it through validateSearch, and the result is the route's typed search params, read via Route.useSearch() / getRouteApi().useSearch(). Validate to coerce strings to numbers/booleans/arrays, apply defaults, strip unknown/invalid values, and make untrusted URL input safe and type-sound instead of any-shaped strings everywhere.
- id: tanstack-router-search-02
  answer: |
    Store filter/page state in the URL search params and update it through the router: navigate({ to: '/posts', search: (prev) => ({ ...prev, page: 2 }) }) or <Link search={...}>. Components read it with useSearch. This keeps state shareable, bookmarkable, and back/forward-button friendly, and lets loaders re-run via loaderDeps. Anti-pattern: local useState for page/filter (+ a useEffect copying it to/from the URL, or ad-hoc window.location/query-string parsing). That desyncs from the URL, breaks deep-linking/sharing/back behavior, and bypasses typed validation.
- id: tanstack-router-search-03
  answer: |
    The loader by default does not automatically react to search changes and its options are built around params/deps/context, so changing ?page=2 alone won't necessarily re-run or re-parameterize the loader. Add loaderDeps: ({ search }) => ({ page: search.page }) on the route. Then in loader: ({ deps: { page } }) => fetchPage(page), and TanStack re-runs the loader (and refetches dependent queries keyed by deps) whenever those deps change. Pair deps with validateSearch so search.page is typed/coerced.
- id: tanstack-router-search-04
  answer: |
    Once validateSearch defines the shape, that shape flows into the route's registered types everywhere: <Link to="/posts" search={{ page: 2 }} /> and navigate({ to, search }) are checked for presence/type of required fields, excess/invalid fields are compile errors, and useSearch()/getRouteApi().useSearch() return exactly those typed params instead of any/string guesses. Renaming/adding a required param breaks call sites at compile time. Combined with params typing, links across the app are end-to-end type-safe against the route definition.
- id: tanstack-router-typesafety-01
  answer: |
    With file-based routing, the file path encodes the route: createFileRoute('/posts/$postId') in routes/posts.$postId.tsx infers the route id, fullPath, params and search types from that declaration. The TanStack router generator scans the routes directory and generates routeTree.gen.ts, which imports all route files and builds the typed route tree passed to createRouter; registering the router type (declare module '@tanstack/react-router' Register) makes RouterInstance see that tree. Because Link, navigate, useParams, useSearch and loaders are all generic over that generated tree, their props/return types are checked against the actual routes — end-to-end type safety from file structure to usage sites. Do not edit routeTree.gen.ts manually; it is regenerated.
- id: tanstack-router-typesafety-02
  answer: |
    The compiler checks, against the registered route tree: (1) '/posts/$postId' exists as a route pattern; (2) params includes exactly the required postId (missing it errors); (3) postId's value matches the inferred param type (string from the $ segment, or a stricter type if customized); (4) no extra/unknown params are passed; and (5) search props match that route's validateSearch shape if provided. Typos in the path, wrong param names, or missing params are compile-time errors, not runtime 404s — navigation is verified before it runs.
