---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: tanstack
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on tanstack

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

> **Provenance:** rereview. Closed-book answers, isolated `HOME`, tools denied,
> hy4-flash tuning skills disabled, no tool executed. Graded blind.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| tanstack-query-keys-01 | query-keys | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-02 | query-keys, invalidation | 3 | 2 | 2 | 1.00 | full; wrong side claim: `prefetchQuery` does not prefix-match |
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-04 | query-keys, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-caching-01 | caching | 3 | 3 | 3 | 1.00 |  |
| tanstack-caching-02 | caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-01 | invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-02 | invalidation, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-01 | mutations | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-02 | mutations, invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-03 | mutations | 3 | 3 | 3 | 1.00 |  |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 1 | 0.50 | missed that failure means `mutationFn` throws/rejects |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 | full; wrong side claim: `useQuery` `onSuccess`/`onError` were removed in v5 |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-01 | suspense | 2 | 2 | 2 | 1.00 | full; wrong side claim: `useSuspenseQuery` does not accept `skipToken` |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 1 | 0.50 | ErrorBoundary and reset given; missed the `<Suspense>` pairing and that `queryFn` must still throw |
| tanstack-suspense-03 | suspense, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-04 | suspense | 2 | 2 | 2 | 1.00 | full per rubric; also recommends `skipToken`, which `useSuspenseQuery` does not allow |
| tanstack-prefetch-01 | prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-02 | prefetch | 2 | 2 | 2 | 1.00 | full; wrong side claim: a failed prefetch does leave error state in the cache |
| tanstack-router-loaders-01 | router-loaders, router-typesafety | 3 | 2 | 2 | 1.00 | full; wrong side claim: the loader context has no `search` |
| tanstack-router-loaders-02 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-03 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-04 | router-loaders, router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-01 | router-search | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-search-02 | router-search | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-03 | router-search, router-loaders | 2 | 2 | 2 | 1.00 | full; wrong side claim: the loader cannot read `search`, only `deps` |
| tanstack-router-search-04 | router-search, router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-01 | router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-02 | router-typesafety | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| query-keys | 1.00 | 4 | ok | omit (strong) |
| invalidation | 1.00 | 4 | ok | omit (strong) |
| query-fn | 0.846 | 6 | ok | **derive** |
| caching | 1.00 | 4 | ok | omit (strong) |
| mutations | 0.89 | 4 | ok | omit (strong) |
| suspense | 0.88 | 4 | ok | omit (strong) |
| prefetch | 1.00 | 5 | ok | omit (strong) |
| router-loaders | 1.00 | 5 | ok | omit (strong) |
| router-typesafety | 1.00 | 5 | ok | omit (strong) |
| router-search | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 66/68 = 97.1%
```

## Derivation targets

Tags below threshold (`< 0.85`): **query-fn** → `derived/tanstack.hy4-flash.SKILL.md`.

## Judgment calls near the threshold

- `query-fn` (0.846) depends on two half points (`mutations-04`, `suspense-02`, both the missing throw contract). Restoring either gives 0.923 and no derived skill.
- `suspense` passes at 0.875. `suspense-04` got full rubric credit although it recommends `skipToken`; docking it to 1/2 gives 0.750.
- `router-search` and `router-loaders` pass even if `router-search-03` is docked to 1/2 (0.889, 0.909).
