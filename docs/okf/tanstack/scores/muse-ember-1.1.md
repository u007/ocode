---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: tanstack
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on tanstack

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| tanstack-query-keys-01 | query-keys | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-02 | query-keys, invalidation | 3 | 2 | 2 | 1.00 | full; wrongly says `setQueryData` prefix-matches (it is exact-key; `setQueriesData` is the prefix one) - not scored |
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-04 | query-keys, caching | 2 | 2 | 2 | 1.00 | one request + shared cache entry; per-key staleTime/gc not named (point's core present) |
| tanstack-caching-01 | caching | 3 | 3 | 3 | 1.00 |  |
| tanstack-caching-02 | caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-01 | invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-02 | invalidation, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-01 | mutations | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-02 | mutations, invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-03 | mutations | 3 | 3 | 3 | 1.00 |  |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-01 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 2 | 1.00 | error boundary; does not restate that queryFn must throw (point's core present) |
| tanstack-suspense-03 | suspense, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-04 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-01 | prefetch | 2 | 2 | 2 | 1.00 | full per rubric; says `ensureQueryData` refetches stale data (it returns cached data unless `revalidateIfStale`) - the corpus reference has the same error |
| tanstack-prefetch-02 | prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-01 | router-loaders, router-typesafety | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-02 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-03 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-04 | router-loaders, router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-01 | router-search | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-search-02 | router-search | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-03 | router-search, router-loaders | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-04 | router-search, router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-01 | router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-02 | router-typesafety | 2 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| query-keys | 1.00 | 4 | ok | omit (strong) |
| invalidation | 1.00 | 4 | ok | omit (strong) |
| query-fn | 1.00 | 6 | ok | omit (strong) |
| caching | 1.00 | 4 | ok | omit (strong) |
| mutations | 1.00 | 4 | ok | omit (strong) |
| suspense | 1.00 | 4 | ok | omit (strong) |
| prefetch | 1.00 | 5 | ok | omit (strong) |
| router-loaders | 1.00 | 5 | ok | omit (strong) |
| router-typesafety | 1.00 | 5 | ok | omit (strong) |
| router-search | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 68.00 / 68 = 100.0%
```

## Derivation targets

No tag is below threshold (`< 0.85`): no derived skill for this stack.
