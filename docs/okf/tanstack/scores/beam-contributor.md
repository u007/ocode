---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: tanstack
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — beam-contributor on tanstack

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

Graded from `../answers/beam-contributor.md`; all 31 question ids matched. Answers
average about 196 characters. Points are awarded whole: a point counts when its main
concept is stated, and a missing secondary detail is recorded in the notes.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| tanstack-query-keys-01 | query-keys | 2 | 2 | 1 | 0.50 | identifies the cached query ("array" not said); "structurally equal" only, no hashing, never says object key order is ignored while array order matters |
| tanstack-query-keys-02 | query-keys, invalidation | 3 | 2 | 1 | 0.50 | prefix match correct; only the broad side, never that a longer key targets one item precisely (judgment call) |
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-04 | query-keys, caching | 2 | 2 | 1 | 0.50 | one request, deduplicated; never says staleTime/gc are tracked per key and shared by observers |
| tanstack-caching-01 | caching | 3 | 3 | 3 | 1.00 | freshness vs cache lifetime stated as separate axes; defaults (0 / 5 min) not stated (judgment call) |
| tanstack-caching-02 | caching | 2 | 2 | 2 | 1.00 | does not add that raising staleTime suppresses the refetch |
| tanstack-invalidation-01 | invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-02 | invalidation, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-01 | mutations | 2 | 2 | 2 | 1.00 | isPending named; lifecycle callbacks not listed (judgment call) |
| tanstack-mutations-02 | mutations, invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-03 | mutations | 3 | 3 | 3 | 1.00 |  |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 1 | 0.50 | mutate vs mutateAsync correct; failure answered by symptoms (isError, error, rejection), never that mutationFn must throw/reject |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 | throw rule given as the fix, not as a general contract |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 | "query callbacks where available": v5 removed them from useQuery (hedged, not scored) |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 | fetchStatus idle named; status pending not named |
| tanstack-suspense-01 | suspense | 2 | 2 | 2 | 1.00 | Suspense boundary named; ErrorBoundary not mentioned |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 1 | 0.50 | nearest ErrorBoundary correct; no Suspense pairing, no "queryFn must still throw" |
| tanstack-suspense-03 | suspense, prefetch | 2 | 2 | 2 | 1.00 | wrong aside: offers useQueries; the suspense form is useSuspenseQueries (not scored) |
| tanstack-suspense-04 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-01 | prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-02 | prefetch | 2 | 2 | 1 | 0.50 | throws vs swallows correct (return value not contrasted here); no staleTime parity, no "prefetch for best-effort warming" |
| tanstack-router-loaders-01 | router-loaders, router-typesafety | 3 | 2 | 2 | 1.00 | typed result not mentioned |
| tanstack-router-loaders-02 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 | wrong aside: "ensureQueryData or queryOptions in the loader"; queryOptions only builds options, it fetches nothing (not scored) |
| tanstack-router-loaders-03 | router-loaders, prefetch | 2 | 2 | 1 | 0.50 | beforeLoad + loader on hover correct; no instant-navigation payoff, no staleTime/caching, no guards-run note |
| tanstack-router-loaders-04 | router-loaders, router-typesafety | 2 | 2 | 2 | 1.00 | "context setup" accepted for extending context; merge into descendants not spelled out |
| tanstack-router-search-01 | router-search | 3 | 2 | 2 | 1.00 | coerce + reject invalid + typed credited; "URL is untrusted input" and defaults not named (judgment call) |
| tanstack-router-search-02 | router-search | 2 | 2 | 1 | 0.50 | URL state updated by navigate/Link credited (useSearch() not named); anti-pattern given as state held only locally, not a useState mirror synced by hand, and no shareable/bookmarkable reason (judgment call) |
| tanstack-router-search-03 | router-search, router-loaders | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-04 | router-search, router-typesafety | 2 | 2 | 1 | 0.50 | Link/navigate checks correct; no typed useSearch(), no schema change breaking call sites |
| tanstack-router-typesafety-01 | router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-02 | router-typesafety | 2 | 2 | 1 | 0.50 | route + params checks correct; does not extend to navigate/search or say refactors surface at every call site |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| query-keys | 0.611 | 4 | ok | **derive** |
| caching | 0.889 | 4 | ok | omit (strong) |
| invalidation | 0.833 | 4 | ok | **derive** |
| mutations | 0.889 | 4 | ok | omit (strong) |
| query-fn | 0.846 | 6 | ok | **derive** |
| suspense | 0.875 | 4 | ok | omit (strong) |
| prefetch | 0.800 | 5 | ok | **derive** |
| router-loaders | 0.909 | 5 | ok | omit (strong) |
| router-search | 0.778 | 4 | ok | **derive** |
| router-typesafety | 0.818 | 5 | ok | **derive** |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 57.50 / 68 = 84.6%
```

## Derivation targets

Tags below threshold (`< 0.85`): **query-keys, invalidation, query-fn, prefetch, router-search, router-typesafety** → feed into
`derived/tanstack.beam-contributor.SKILL.md`.
