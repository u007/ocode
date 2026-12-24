---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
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

## Provenance

Closed-book (Rule 0): `ocode run -effort med`, isolated HOME, every tool denied, one
session per sheet, audited (no tool calls); system prompt still held ocode's
communication style, bundled skill catalogue and ocode-memory reference. Answers:
`../answers/hy4-flash.md`. Graded by a separate agent that produced no answers.

Grading rule: a rubric point is awarded when its core concept is present (a missing
half of a compound point is noted). A materially false claim answering part of what
the question asks withholds the point it contradicts, or half a point when no rubric
point covers it. Other errors are noted only.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| tanstack-query-keys-01 | query-keys | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-02 | query-keys, invalidation | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-04 | query-keys, caching | 2 | 2 | 1 | 0.50 | one request, shared Query object and dedup correct; never says staleTime/gc are tracked per key and shared across observers |
| tanstack-caching-01 | caching | 3 | 3 | 3 | 1.00 | aside: "renamed from cacheTime in v4" is loosely worded (the rename is v5) |
| tanstack-caching-02 | caching | 2 | 2 | 2 | 1.00 | (judgment) background refetch and staleTime 0 = immediately stale present; does not say here that raising staleTime suppresses the refetch |
| tanstack-invalidation-01 | invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-02 | invalidation, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-01 | mutations | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-02 | mutations, invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-03 | mutations | 3 | 3 | 3 | 1.00 |  |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 2 | 1.00 | both points present; aside: a `throwOnError` predicate throwing is not how a mutation fails (not material) |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-01 | suspense | 2 | 2 | 1.5 | 0.75 | (judgment) both points present, but claims `useSuspenseQuery` does not support `initialData`; it omits only `enabled`, `placeholderData`, `throwOnError`. Half point off |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 2 | 1.00 | (judgment) Suspense + ErrorBoundary pairing present; `queryFn` must still throw not restated |
| tanstack-suspense-03 | suspense, prefetch | 2 | 2 | 1.5 | 0.75 | (judgment) waterfall and fix correct, but says sibling *separate* boundaries make the waterfall more likely; separate boundaries let each subtree start its fetch. Half point off |
| tanstack-suspense-04 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-01 | prefetch | 2 | 2 | 2 | 1.00 | aside: says `prefetchQuery` logs errors (it swallows them silently) |
| tanstack-prefetch-02 | prefetch | 2 | 2 | 2 | 1.00 | aside: same "logs the error" claim |
| tanstack-router-loaders-01 | router-loaders, router-typesafety | 3 | 2 | 2 | 1.00 | aside: lists `search` among the loader arguments; the loader gets `deps`, not `search` |
| tanstack-router-loaders-02 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-03 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 | aside: calls `preload: 'intent'` the default (the question invites this) |
| tanstack-router-loaders-04 | router-loaders, router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-01 | router-search | 3 | 2 | 2 | 1.00 | aside: says `loader` receives the typed search |
| tanstack-router-search-02 | router-search | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-03 | router-search, router-loaders | 2 | 2 | 1 | 0.50 | `loaderDeps` -> `deps` correct; also says the loader can read a typed `search.page`, which it cannot (no `search` argument). First point withheld |
| tanstack-router-search-04 | router-search, router-typesafety | 2 | 2 | 2 | 1.00 | aside: says `loader` receives typed search (not part of the linking question) |
| tanstack-router-typesafety-01 | router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-02 | router-typesafety | 2 | 2 | 2 | 1.00 | (judgment) route, params and `search` checked; `navigate` and refactor propagation not named |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| query-keys | 0.889 | 4 | ok | omit |
| caching | 0.889 | 4 | ok | omit |
| invalidation | 1.000 | 4 | ok | omit |
| mutations | 1.000 | 4 | ok | omit |
| query-fn | 1.000 | 6 | ok | omit |
| suspense | 0.875 | 4 | ok | omit |
| prefetch | 0.950 | 5 | ok | omit |
| router-loaders | 0.909 | 5 | ok | omit |
| router-search | 0.889 | 4 | ok | omit |
| router-typesafety | 1.000 | 5 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 65.00 / 68 = 95.6%
```

## Judgment calls near the threshold

- `suspense` 0.875 passes. Scoring `suspense-02` 1/2 (as several earlier cards did when `queryFn` must throw is missing) gives 0.750.
- `router-search` 0.889 passes. Also docking `router-search-04` half a point for the loader-`search` claim gives 0.833.
- `caching` 0.889 passes. Scoring `caching-02` 1.5/2 gives 0.833.
- `suspense`: any further half point off one of its four questions gives 0.813.

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No derived skill.
