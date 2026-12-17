---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: tanstack
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard (with derived skill) — beam-contributor on tanstack

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

Validation run: graded from `../answers/beam-contributor.with-skill.md`, produced
closed-book with `../derived/tanstack.beam-contributor.SKILL.md` prepended. All 31
question ids matched. Points are awarded whole, as in the baseline: a point counts when
its main concept is stated, and a missing secondary detail is recorded in the notes.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| tanstack-query-keys-01 | query-keys | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-02 | query-keys, invalidation | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-04 | query-keys, caching | 2 | 2 | 2 | 1.00 | shared in-flight request and cached result credited; per-key staleTime/gc not named (judgment call) |
| tanstack-caching-01 | caching | 3 | 3 | 2 | 0.67 | both times defined correctly; no freshness-vs-retention contrast as independent axes and no defaults (0 / 5 min) |
| tanstack-caching-02 | caching | 2 | 2 | 2 | 1.00 | does not add that raising staleTime suppresses the refetch |
| tanstack-invalidation-01 | invalidation | 2 | 2 | 2 | 1.00 | does not say cached data is kept |
| tanstack-invalidation-02 | invalidation, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-01 | mutations | 2 | 2 | 2 | 1.00 | lifecycle callbacks not listed |
| tanstack-mutations-02 | mutations, invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-03 | mutations | 3 | 3 | 3 | 1.00 | returning the snapshot as context not stated (judgment call) |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-01 | suspense | 2 | 2 | 1 | 0.50 | suspends until data is available, no loading state; never says data is guaranteed defined, the detail the rubric singles out (judgment call) |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 2 | 1.00 | ErrorBoundary and "queryFn must throw" stated; Suspense pairing not named here (judgment call) |
| tanstack-suspense-03 | suspense, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-04 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-01 | prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-02 | prefetch | 2 | 2 | 2 | 1.00 | return/throw contrast and when-to-pick stated; staleTime parity not stated (judgment call) |
| tanstack-router-loaders-01 | router-loaders, router-typesafety | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-02 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 | same options, one cache entry; QueryClient via router context not named here |
| tanstack-router-loaders-03 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 | instant navigation stated; caching/staleTime not mentioned |
| tanstack-router-loaders-04 | router-loaders, router-typesafety | 2 | 2 | 2 | 1.00 | "preparing context" accepted for extending context; context not called typed (judgment call) |
| tanstack-router-search-01 | router-search | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-search-02 | router-search | 2 | 2 | 2 | 1.00 | shareable/bookmarkable reason not stated |
| tanstack-router-search-03 | router-search, router-loaders | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-04 | router-search, router-typesafety | 2 | 2 | 2 | 1.00 | typed useSearch stated; schema change breaking call sites not spelled out (judgment call) |
| tanstack-router-typesafety-01 | router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-02 | router-typesafety | 2 | 2 | 1 | 0.50 | path, params and required search checked; navigate() and refactors surfacing at every call site not stated (judgment call) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | role |
|-----|---------:|--:|-------|------|
| query-keys | 1.000 | 4 | ok | target |
| caching | 0.889 | 4 | ok | non-target |
| invalidation | 1.000 | 4 | ok | target |
| mutations | 1.000 | 4 | ok | non-target |
| query-fn | 1.000 | 6 | ok | target |
| suspense | 0.875 | 4 | ok | non-target |
| prefetch | 1.000 | 5 | ok | target |
| router-loaders | 1.000 | 5 | ok | non-target |
| router-search | 1.000 | 4 | ok | target |
| router-typesafety | 0.909 | 5 | ok | target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 65.00 / 68 = 95.6%   (baseline 84.6%)
```

## Baseline vs with-skill, target tags (pass = 0.85 or more)

| tag | baseline | with-skill | change | result |
|-----|---------:|-----------:|-------:|--------|
| query-keys | 0.611 | 1.000 | +0.389 | pass |
| invalidation | 0.833 | 1.000 | +0.167 | pass |
| query-fn | 0.846 | 1.000 | +0.154 | pass |
| prefetch | 0.800 | 1.000 | +0.200 | pass |
| router-search | 0.778 | 1.000 | +0.222 | pass |
| router-typesafety | 0.818 | 0.909 | +0.091 | pass |

All six target tags pass.

## Non-target tags (resampled, for information)

| tag | baseline | with-skill | change |
|-----|---------:|-----------:|-------:|
| caching | 0.889 | 0.889 | +0.000 |
| mutations | 0.889 | 1.000 | +0.111 |
| suspense | 0.875 | 0.875 | +0.000 |
| router-loaders | 0.909 | 1.000 | +0.091 |

No non-target tag is below threshold.
