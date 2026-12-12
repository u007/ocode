# tanstack — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: tanstack-query-keys-01
  answer: |
    A query key is the array (or hashable value) that uniquely identifies a cache entry in the
    QueryClient's cache map. The client compares keys with its default hash function, which performs
    a deep, structural equality comparison over the array contents — so two keys point at the same
    entry only when they contain identical values in the same order (['todos'] !== ['todos', 1];
    ['a','b'] !== ['b','a']). Object entries inside a key are compared regardless of property order
    (the default hash normalizes object key order). Functions, Dates, and other non-deterministic
    values break this hashing, so keys should contain only plain, serializable data.

- id: tanstack-query-keys-02
  answer: |
    Hierarchical keys encode relationships: ['todos'] is the collection, ['todos', id] is one item,
    ['todos', id, 'comments'] is a sub-resource. Invalidation and filtering match by prefix by
    default, so queryClient.invalidateQueries({ queryKey: ['todos'] }) marks every query whose key
    begins with ['todos'] as stale — the list, each detail query, and nested sub-resources alike.
    That lets you invalidate a whole domain with one call instead of enumerating keys. Narrow with
    { exact: true } when you truly mean only that entry. Structured keys also make selective
    invalidation and cache inspection predictable.

- id: tanstack-query-keys-03
  answer: |
    The key ['projects'] does not encode userId, so the cache cannot tell apart data fetched for
    user A from data fetched for user B. Switching users (or logging in/out) will serve stale,
    wrong-user projects from cache with no refetch — a correctness bug and potentially a data leak.
    The rule: every value the queryFn result depends on must appear in the key, deterministically:
    ['projects', userId]. If the result also depends on filters/pagination, include those too.

- id: tanstack-query-keys-04
  answer: |
    Exactly one network request. While a query with key ['user', 5] is in flight, any additional
    observer registering the same key subscribes to the same in-flight request rather than starting
    a new one (deduplication). The single response fans out to both components. If the entry is
    already fresh per staleTime, even that one request is skipped.

- id: tanstack-caching-01
  answer: |
    staleTime governs freshness: for that long after data arrives, the data is considered fresh and
    mounting observers or window-focus/reconnect events will NOT trigger a background refetch. After
    staleTime elapses the data is stale — still displayed, but refetched on the next trigger.
    gcTime (v5 name; formerly cacheTime) governs retention: how long an inactive query (zero mounted
    observers) stays in the cache before being garbage collected. Once GC'd, remounting means a full
    fetch again. Defaults: staleTime 0, gcTime 5 minutes. Roughly: staleTime = when to refetch;
    gcTime = when to forget. In v5 gcTime also counts time spent refetching in the background, not
    only idle time.

- id: tanstack-caching-02
  answer: |
    With staleTime: 0 every datum is stale immediately. On remount the component paints whatever is
    in cache instantly (if the entry survived gcTime), then Query fires a background refetch because
    the data is stale. User-visible behavior: existing values stay on screen while a silent refresh
    happens underneath — usually invisible, but it causes flicker/flickering spinners when the code
    renders a loading state during refetch, and the data can visibly change under the user. If the
    entry was evicted (unmounted longer than gcTime, or hard reload), the user sees a full loading
    state instead. Setting a staleTime avoids the remount refetch churn.

- id: tanstack-invalidation-01
  answer: |
    It marks every query whose key matches ['todos'] (prefix match by default) as stale — it does not
    delete data and does not synchronously refetch everything. Active queries (currently observed by
    mounted components) are refetched immediately in the background; inactive ones are marked stale
    and refetch the next time they are observed/mounted. Existing data remains visible until new data
    arrives, so the UI never blanks out. The call returns a promise that resolves once the triggered
    refetches settle, so you can await consistency.

- id: tanstack-invalidation-02
  answer: |
    Prefer setQueryData when you already know the authoritative next state — typically the mutation
    returns the updated/created entity (or you can compute it locally, e.g. toggling a flag). The UI
    updates instantly with no extra round trip. The tradeoff: you must manually mirror the server's
    shape for every affected key (list, detail, counts), so cache logic is duplicated and can drift
    from server truth. invalidateQueries is the safe default — one call resyncs all affected queries
    automatically — at the cost of extra requests and a brief stale window. A common hybrid:
    optimistic setQueryData for immediacy, then invalidate on settled/error to reconcile.

- id: tanstack-mutations-01
  answer: |
    useQuery observes/reads server state: it is declarative, keyed, cached, deduplicated, and
    refetches on staleness triggers. useMutation performs writes: it is imperative, not cached, not
    keyed, and runs only when you call it. Trigger with mutate(variables, options?) or
    mutateAsync(variables); track progress from the returned result object (status, data, error,
    variables) or via per-call callbacks (onSuccess/onError/onSettled) / .then/.catch on
    mutateAsync. Status naming in v5: pending, error, success (replacing v4's loading/idle-era
    naming), with boolean helpers isPending/isFetching/isError/isSuccess. Mutations report local
    state only — updating the rest of the app's cache is your job.

- id: tanstack-mutations-02
  answer: |
    A mutation changes server-side state that arbitrary queries may reflect, often in shapes the
    mutation didn't touch (related lists, totals, other views). Calling queryClient.invalidateQueries
    in onSuccess marks those keys stale so every mounted/subscribed component refetches and stays in
    sync — guaranteed eventual consistency without hand-updating each cache entry. It is the simple,
    robust default; the cost is one or more extra requests and a moment where shown data is stale.
    Pair it with an optimistic setQueryData update for instant perceived feedback, invalidating on
    settled (or onError) to reconcile.

- id: tanstack-mutations-03
  answer: |
    Correct optimistic-update pattern:
    - onMutate: cancel in-flight refetches that would overwrite your edit (queryClient.cancelQueries
      for affected keys), snapshot the previous data (getQueryData/setQueryData), apply the optimistic
      change with setQueryData, and RETURN the snapshot — it becomes the mutation context passed to
      onError/onSettled.
    - onError(context): roll back by restoring the snapshot (setQueryData(key, context.previous)) and
      surface the error (toast/state) so the user knows the action failed.
    - onSettled (runs after success OR error): invalidateQueries for the affected keys so the cache
      re-syncs with the server regardless of outcome (or invalidate only onError/onSuccess depending
      on preference). Responsibilities: onMutate = optimistic write + capture rollback state;
      onError = restore; onSettled = final reconciliation.

- id: tanstack-mutations-04
  answer: |
    mutate(variables, options?) is fire-and-forget: errors are delivered to the onError callback (or
    result.error) and it does not throw, so it is convenient for button handlers. mutateAsync(variables)
    returns a Promise that rejects on failure, so you use it with await and try/catch (e.g. inside an
    async submit handler). A mutation "knows it failed" when its mutationFn throws or its promise
    rejects: status becomes 'error', isError is true, and error holds the thrown reason; onSuccess /
    the resolved value only happen when mutationFn resolves. Note mutate() will swallow an unhandled
    rejection unless a callback or .catch handles it.

- id: tanstack-query-fn-01
  answer: |
    fetch only rejects on network-level failures; a 500 (or 404) is a perfectly valid Response, so
    the queryFn resolves successfully and the "error" data is stored as normal data. Fix: check the
    status inside the queryFn and throw explicitly, e.g. if (!response.ok) throw new Error(response.statusText)
    (or a typed ApiError carrying the status/body). Throwing puts the query into error state, which
    the UI can render via isError/error.

- id: tanstack-query-fn-02
  answer: |
    queryFn must be a pure, deterministic function of its arguments — a fetch of remote state. Causing
    side effects like setState violates that contract: it can trigger renders mid-data-phase, fight
    React batching/StrictMode double-invocation, run again on every refetch/retry/observer change,
    and duplicate work across deduplicated observers — while the cached result itself never reflects
    the side effect. Derive everything in the component from the returned data (selectors, useMemo),
    and move genuine side effects to event handlers, effects outside the query, or mutation callbacks.

- id: tanstack-query-fn-03
  answer: |
    Use the enabled option plus a key that encodes the dependency:
    useQuery({ queryKey: ['projects', userId], queryFn: ..., enabled: !!userId }).
    Until userId is known the query never attempts a fetch: it sits in pending state with
    fetchStatus 'idle', data undefined, isPending true, isPaused-like "waiting" semantics. When
    enabled flips true, the query fetches automatically. Do not guard inside the queryFn with an
    early return/throw — enabled is the sanctioned mechanism, and it keeps the loading UX correct.

- id: tanstack-suspense-01
  answer: |
    useSuspenseQuery suspends the component (throws a promise) while the query loads instead of
    exposing isPending/isLoading flags, so the component body only ever runs with data present and
    TypeScript narrows data as defined — no loading branches. Requirements: a React Suspense boundary
    above the component (plus an ErrorBoundary for failures), and in routers TanStack Router's
    built-in pending/error handling can supply it. Its options are restricted: the key must be static
    and it does not support enabled, since suspense semantics assume the fetch must complete before
    render.

- id: tanstack-suspense-02
  answer: |
    Errors thrown by the queryFn propagate through React's suspension machinery rather than appearing
    in an error field, so they surface at the nearest ErrorBoundary (React class error boundary,
    react-error-boundary, or TanStack Router's route-level errorComponent). Wrap suspense-consuming
    components in boundaries and handle retry there (boundary reset + refetch). There is no
    isError/error state to branch on inside the component itself.

- id: tanstack-suspense-03
  answer: |
    Waterfalls arise from how suspension serializes mounting: if siblings sit under a shared
    boundary — or if a parent suspends before they can mount — the subtree is blocked/hidden until the
    blocking fetch resolves, and dependent chains (child needs parent's result before its own query
    can start) stack requests one after another instead of firing concurrently. Avoid it by giving
    each independent sibling its own Suspense boundary so they stream in parallel, and better yet by
    prefetching both datasets ahead of render — in a TanStack Router loader with ensureQueryData, or
    in a parent effect — so children find cache hits and never suspend. Aggregating the two into one
    queryOptions/useQueries call also removes the chain.

- id: tanstack-suspense-04
  answer: |
    No. useSuspenseQuery deliberately does not accept enabled (or conditional/skip semantics): its
    contract is that data must exist before the component renders, with a stable, static key. Passing
    enabled would break that guarantee. For dependent queries use useQuery with enabled: !!dep (which
    reports pending/idle until the dependency arrives), or restructure so the component only mounts —
    and thus only calls the suspense hook — once the prerequisite exists (conditional rendering, or
    resolve the dependency in a route loader).

- id: tanstack-prefetch-01
  answer: |
    Use ensureQueryData in the loader. Difference: prefetchQuery warms the cache opportunistically —
    it skips the fetch when fresh-enough data or an in-flight request already exists, and it never
    rejects (errors are swallowed/logged), so it cannot guarantee availability or surface failures.
    ensureQueryData returns the cached data immediately if it is fresh, otherwise fetches and
    resolves with the data, and REJECTS on error — so awaiting it in a route loader guarantees the
    data (or the failure) is resolved before the component renders. For strict "must exist, must
    succeed" cases fetchQuery also works (always fetches, rejects on error); ensureQueryData adds the
    freshness shortcut.

- id: tanstack-prefetch-02
  answer: |
    fetchQuery always executes the queryFn (it bypasses the cache/freshness check) and returns a
    promise that rejects when the queryFn throws. prefetchQuery consults the cache first: if fresh
    data exists or a request is already in flight, it may skip the network entirely and it never
    rejects. Error-handling behavior matters whenever a failure must be observable — e.g. critical
    data loaded in a router loader, where you need to redirect or show an error UI on failure: use
    fetchQuery/ensureQueryData and handle the rejection. prefetchQuery is right for non-critical
    background warming where silence is acceptable.

- id: tanstack-router-loaders-01
  answer: |
    A loader is an async function declared on a route (via .withOptions({ loader }) on a file route,
    or loader in a route definition) that runs as part of the route's lifecycle BEFORE the route
    component renders — during navigation, and also during intent preloading. The component reads the
    resolved value with the typed useLoaderData() hook (or, in recent versions, the route's loader
    data is injected into the component as a prop). Versus a useEffect fetch: the loader completes
    before first paint, so SSR/hydration and instant navigations have no loading flash; the router
    manages cancellation on navigation-away, integrates with preloading and error boundaries; and
    data fetching is declaratively tied to the route instead of an imperative effect that runs after
    mount (and re-runs on every mount/dependency change).

- id: tanstack-router-loaders-02
  answer: |
    Share ONE QueryClient through router context:
    1) createRootRouteWithContext<{ queryClient: QueryClient }>();
    2) createRouter({ routeTree, context: { queryClient } }) with the client created once (same
       instance used elsewhere in the app);
    3) define the query ONCE with queryOptions({ queryKey: [...], queryFn: ... });
    4) in the route loader call await context.queryClient.ensureQueryData(opts) — awaited, so data is
       guaranteed present before render and errors propagate;
    5) in the component call useQuery(opts) or useSuspenseQuery(opts) with the SAME options object —
       identical queryKey means the loader's entry is a cache hit and no second request fires.
    This makes loader and component two observers of one cache entry instead of two independent
    fetches.

- id: tanstack-router-loaders-03
  answer: |
    With defaultPreload: 'intent', hovering or focusing a <Link> preloads the target route ahead of
    the actual navigation. During a preload the route's beforeLoad runs AND the loader runs (for the
    target route and its parent chain) — so auth guards and redirects execute during the preload, not
    just at navigation time; it is wrong to say beforeLoad is skipped on preload. The fetched loader
    data is stored respecting caching (staleTime / preloadStaleTime), so when the user actually
    commits the navigation the fresh data is reused and the transition is instant with no duplicate
    fetch.

- id: tanstack-router-loaders-04
  answer: |
    beforeLoad runs before the loader, ordered parent-to-child down the matched route chain. It is
    for side-effect-free concerns that must gate a route: authentication/authorization checks,
    throwing redirect({ to, ... }) to bounce unauthorized users, and enriching the route's context.
    Whatever beforeLoad returns is merged into the route context, available to that route's loader
    and to child routes. The loader, by contrast, is purely for fetching the data the view needs.
    Router context is a typed, app-wide object created with
    createRootRouteWithContext<{ queryClient: QueryClient }>() and supplied via
    createRouter({ context }); it is threaded into every route's beforeLoad and loader (accessible as
    context) and passed down the tree — the standard way to reach the shared QueryClient from route
    code.

- id: tanstack-router-search-01
  answer: |
    Declare validateSearch on the route: a function receiving the raw search (from the URL) and
    returning a normalized, typed object — commonly with a schema, e.g. validateSearch: (search) =>
    SearchSchema.parse(search) using zod (or manual coercion with defaults). Validate because the URL
    is untrusted input: anyone can craft ?page=abc, params can be missing or wrongly typed, and
    unvalidated access causes runtime crashes or NaN propagating into queries. Validation yields:
    guaranteed-shape typed search everywhere (useSearch, navigate, links infer the type), stripping of
    unknown params, sensible defaults, and protection against malformed-link bugs.

- id: tanstack-router-search-02
  answer: |
    Put the filter in the URL as validated search params: declare it via validateSearch, read it with
    useSearch, and update it with the router (navigate({ to, search: (prev) => ({ ...prev, page: n }) })
    or a <Link> with the search prop). This makes the state shareable/bookmarkable, survives reload,
    and integrates with browser back/forward. The anti-pattern is holding that UI state only in
    component useState/local state: it desynchronizes from the URL, resets on refresh, breaks sharing
    and history navigation, and creates a second source of truth. (Corollary: never hand-edit
    location.search or read raw search without validation.)

- id: tanstack-router-search-03
  answer: |
    Loaders intentionally do not receive search params implicitly — otherwise every search change
    would trivially re-run loaders and bust caching. You opt in with loaderDeps:
    loaderDeps: ({ search }) => ({ page: search.page }) — picking only the values the fetch depends
    on. The loader then destructures deps (loader: ({ context, deps }) => ...) and uses deps.page in
    the fetch/query key; the router shallow-compares deps and re-runs the loader when they change, so
    the data reloads exactly when the relevant param changes.

- id: tanstack-router-search-04
  answer: |
    You get the validated search type propagated app-wide for that route: useSearch(/posts) is typed
    as your parsed schema, router.navigate and <Link to="/posts"> search props are checked against
    it (including required fields and types), and to/search building via typed helpers (ToPathName,
    useNavigate, Link's search) enforces it. Missing or mistyped search values become compile errors
    with autocomplete, rather than runtime surprises from malformed URLs. Combined with typed params
    and the generated route tree, links and navigations across the app are end-to-end checked.

- id: tanstack-router-typesafety-01
  answer: |
    With file-based routing, the CLI/Vite plugin scans the routes directory and generates
    routeTree.gen.ts — a module exporting the full route tree as const literals: every path string,
    each route's param names/types and its validated search type, plus the registered loaders/hooks
    wiring. Importing it into createRouter (routeTree from './routeTree.gen') feeds those literal
    types into the router generics, so to, params, and search are inferred statically: passing a path
    not in the tree, omitting a required $param, or sending the wrong search shape fails compilation.
    The file regenerates automatically whenever route files are added, removed, or changed.

- id: tanstack-router-typesafety-02
  answer: |
    That Link is compile-time checked against the generated route tree:
    - '/posts/$postId' must be a path that exists in routeTree.gen.ts (typos and deleted routes fail);
    - params must supply exactly the route's dynamic segments with compatible types — omitting postId,
      misspelling it, or passing the wrong type (e.g. a number where the route parses a string, or an
      unexpected extra segment) is an error;
    - if the route declares validateSearch, its search prop (when used) is type-checked too;
    - relative 'to' resolution ('.', '..') is validated against the current route.
    Renaming or removing the $postId segment therefore breaks every link that references it at build
    time, not in production.
```
