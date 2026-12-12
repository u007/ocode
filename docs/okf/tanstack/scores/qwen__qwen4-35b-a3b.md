---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: tanstack
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on tanstack

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| tanstack-query-keys-01 | query-keys | 2 | 2 | 1.5 | 0.75 | omits object-key-order insensitivity |
| tanstack-query-keys-02 | query-keys, invalidation | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-04 | query-keys, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-caching-01 | caching | 3 | 3 | 2.5 | 0.83 | no defaults (0/5min) |
| tanstack-caching-02 | caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-01 | invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-02 | invalidation, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-01 | mutations | 2 | 2 | 2 | 1.00 | hedged on callback placement |
| tanstack-mutations-02 | mutations, invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-03 | mutations | 3 | 3 | 3 | 1.00 |  |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-01 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 1.5 | 0.75 | no queryFn-must-throw |
| tanstack-suspense-03 | suspense, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-04 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-01 | prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-02 | prefetch | 2 | 2 | 1.5 | 0.75 | no staleTime mention |
| tanstack-router-loaders-01 | router-loaders, router-typesafety | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-02 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-03 | router-loaders, prefetch | 2 | 2 | 1 | 0.50 | wrongly doubts beforeLoad runs on preload; no staleTime/guards |
| tanstack-router-loaders-04 | router-loaders, router-typesafety | 2 | 2 | 1.5 | 0.75 | context extension via beforeLoad not stated |
| tanstack-router-search-01 | router-search | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-search-02 | router-search | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-03 | router-search, router-loaders | 2 | 2 | 1.5 | 0.75 | hedged; loaderDeps only as vague pattern, no accessor |
| tanstack-router-search-04 | router-search, router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-01 | router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-02 | router-typesafety | 2 | 2 | 1.5 | 0.75 | no refactor-safety point |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| query-keys | 0.94 | 4 | ok | omit (strong) |
| invalidation | 1.00 | 4 | ok | omit (strong) |
| query-fn | 0.96 | 6 | ok | omit (strong) |
| caching | 0.94 | 4 | ok | omit (strong) |
| mutations | 1.00 | 4 | ok | omit (strong) |
| suspense | 0.94 | 4 | ok | omit (strong) |
| prefetch | 0.85 | 5 | ok | omit (strong) |
| router-loaders | 0.82 | 5 | ok | **derive** |
| router-typesafety | 0.91 | 5 | ok | omit (strong) |
| router-search | 0.94 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 93.4%
```

## Derivation targets

Tags below threshold (`< 0.85`): **router-loaders** → feed into
`derived/tanstack.qwen__qwen4-35b-a3b.SKILL.md`.

Note: prefetch sits at 0.85 (not below). Answer-quality: no hallucinated ids; several
explicit hedges (mutations-01, suspense-03, router-loaders-03, router-search-03); one
wrong-construct claim (beforeLoad assumed not to run on intent preload).
