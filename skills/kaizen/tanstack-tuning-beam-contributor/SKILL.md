---
name: tanstack-tuning-beam-contributor
description: >
  Corrective TanStack Query v5 and Router v1 rules for beam-contributor: query
  keys, invalidation, the throw-to-fail contract, prefetching, search params and
  typed navigation.
when_to_use: >
  Load when the active model's provider-stripped id is exactly
  `beam-contributor` AND the repository uses TanStack (`@tanstack/react-query`
  or `@tanstack/react-router` dependency present). Do not load for any other
  model or repository.
tuned_for: beam-contributor
tuned_version: "1.0"
stack: tanstack
source_scorecard: ../scores/beam-contributor.md
threshold: 0.85
revalidate_when: model_version changes
---
# TanStack corrections for beam-contributor

<!-- kaizen:digest -->
**A rule needs its reason.** When you explain or recommend a TanStack pattern, state the rule, why it holds, and its limit or counterpart, even in a short reply.

## query-keys

- A query key is a serializable **array**, hashed deterministically. **Object property order is ignored** (`{a, b}` equals `{b, a}`), but **array order matters** (`['todos', 1]` is not `[1, 'todos']`). "Structurally equal" alone is incomplete.
- Order keys from generic to specific: `['todos']`, then `['todos', 'detail', id]`. State both benefits: a short prefix covers the **whole family**, and a longer key targets **one item precisely**.
- The key identifies one cache entry shared by all its observers. They share the in-flight request, the data and its age, and garbage collection is **per entry, not per component**: it starts only after the last observer unmounts.

## invalidation

- `invalidateQueries` matches by key prefix. Choose the scope on purpose: `['todos']` for every list and detail, `['todos', 'detail', id]` for one item. Add `exact: true` to exclude longer keys. Name both the broad and the precise option, because over-broad invalidation causes needless refetches.

## query-fn

- One failure contract covers `queryFn` and `mutationFn`: the call fails only when the function **throws or returns a rejected promise**. A returned error object, or a `fetch` response with `ok === false`, counts as success. `isError`, `error` and `onError` are the symptoms; when asked how a failure is detected, state this cause first.
- `mutate` returns nothing and reports errors through `onError` and `isError`. `mutateAsync` returns a promise, so the caller must catch its rejection.
- With `useSuspenseQuery`, pair the two boundaries: `<Suspense>` handles loading and an error boundary handles failure. The `queryFn` **must still throw** on a bad response, otherwise the boundary never fires and the error body renders as data.

## prefetch

- `fetchQuery` **returns the data and throws** on failure: use it when the caller needs the value or must react to the error. `prefetchQuery` resolves to **no data and swallows errors**: use it for best-effort warming, because the query that mounts later can fetch again and surface the error.
- Both **respect `staleTime`**: they skip the network while cached data is fresh. With the default of 0 they fetch on every call.
- `queryOptions(...)` only builds a typed options object; **it fetches nothing**. In a loader, call `context.queryClient.ensureQueryData(opts)` and pass the same `opts` to `useSuspenseQuery` or `useQuery` in the component, so both use one cache entry.
- To run several suspense queries in one component in parallel, use `useSuspenseQueries`, not `useQueries`, which does not suspend.
- Router preloading on hover is opt-in: `defaultPreload: 'intent'` or `<Link preload="intent">`. It runs the target route's `beforeLoad` and `loader` before the click, so navigation **feels instant**. Also state the limits: fresh preloaded loader data is reused rather than refetched (`preloadStaleTime`, 30 seconds by default), and **`beforeLoad` guards and redirects run during a preload too**, so keep them free of side effects.
- When Query owns the cache, set `defaultPreloadStaleTime: 0` so that Query's own `staleTime` decides freshness.

## router-search

- For state that belongs in the URL, name both directions: **read with `Route.useSearch()`**, update with `navigate({ search: (prev) => ({ ...prev, page: 2 }) })` or `<Link search={...}>`.
- The anti-pattern is **copying a search param into `useState` and syncing the two by hand**: the copies drift apart. With the URL as the only source of truth, the state is shareable, bookmarkable and survives a reload.
- When you recommend `validateSearch`, give the reason: the URL is **untrusted, user-editable input**. Validation coerces types and supplies defaults or fallbacks (for example Zod `.default()` and `.catch()`) for missing or malformed values.
- A validated search schema types the read side as well as the links: `useSearch()` returns the typed object, and **changing the schema produces compile errors at each affected read and navigation**.

## router-typesafety

- Typed navigation covers more than `<Link>`. The same compile-time checks on path, params and required `search` apply to **`navigate()` and `redirect()`**.
- State the payoff: renaming a route, param or search field surfaces as a **type error at every call site that uses it**, so a refactor cannot silently leave a broken link.
<!-- /kaizen:digest -->
