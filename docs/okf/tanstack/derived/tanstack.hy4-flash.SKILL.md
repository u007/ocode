---
name: tanstack-tuning-hy4-flash
description: >
  Corrective TanStack Query knowledge for hy4-flash on the queryFn/mutationFn
  contract: failure means throwing or rejecting, including under Suspense.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves to
  exactly `hy4-flash` AND the repository is a TanStack project
  (`@tanstack/react-query` or `@tanstack/react-router` dependency). For any other
  model or repository, do not load.
tuned_for: hy4-flash
tuned_version: "4"
stack: tanstack
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes
---
# TanStack corrections for hy4-flash

<!-- kaizen:digest -->
**TanStack Query failure contract:** a query or mutation fails only when its `queryFn` / `mutationFn` throws or returns a rejected Promise; say so whenever explaining or handling errors (`fetch` needs an `if (!res.ok) throw`). With `useSuspenseQuery`, wrap the component in `<Suspense>` (loading) and an `<ErrorBoundary>` (failure), and keep the `queryFn` throwing.
<!-- /kaizen:digest -->

## query-fn: state the throw-to-fail contract

- `queryFn` and `mutationFn` share one contract: throw or reject to fail. A
  returned error object, or a resolved `Response` with `ok === false`, is success.
- When asked how a mutation knows it failed, answer with that contract first.
  `isError`, `error` and `onError` are how the failure is observed, not what
  causes it.
- With `useSuspenseQuery`, give all three parts: `<Suspense fallback>` for
  loading, an `<ErrorBoundary>` for errors (with `useQueryErrorResetBoundary`
  for retry), and a `queryFn` that throws on a bad response. Without the throw
  the boundary never fires and the error body renders as data.
