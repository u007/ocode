---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: tanstack
stack_corpus_rev: 1
threshold: 0.85
variant: with-skill
---

# Scorecard (with derived skill) — qwen/qwen4-35b-a3b on tanstack

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. Answers were produced closed-book with
> `derived/tanstack.qwen__qwen4-35b-a3b.SKILL.md` prepended. No duplicate ids in the answers.
> Full marks per question approximated as 2 for the table (normalized is the graded value).

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| tanstack-query-keys-01 | query-keys | 2 | 2 | 2 | 1.00 | object-key-order and array-order stated |
| tanstack-query-keys-02 | query-keys, invalidation | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-03 | query-keys, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-keys-04 | query-keys, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-caching-01 | caching | 3 | 2 | 2 | 1.00 | defaults 0/5min given |
| tanstack-caching-02 | caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-01 | invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-invalidation-02 | invalidation, caching | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-01 | mutations | 2 | 2 | 2 | 1.00 | v5 isPending |
| tanstack-mutations-02 | mutations, invalidation | 2 | 2 | 2 | 1.00 |  |
| tanstack-mutations-03 | mutations | 3 | 2 | 2 | 1.00 |  |
| tanstack-mutations-04 | mutations, query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-01 | query-fn | 3 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-02 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-query-fn-03 | query-fn | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-01 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-02 | suspense, query-fn | 2 | 2 | 1.5 | 0.75 | no queryFn-must-throw (1.5/2) |
| tanstack-suspense-03 | suspense, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-suspense-04 | suspense | 2 | 2 | 2 | 1.00 |  |
| tanstack-prefetch-01 | prefetch | 2 | 2 | 2 | 1.00 | ensureQueryData awaited; prefetch swallows errors |
| tanstack-prefetch-02 | prefetch | 2 | 2 | 1.5 | 0.75 | wrongly says fetchQuery bypasses staleTime (1.5/2) |
| tanstack-router-loaders-01 | router-loaders, router-typesafety | 3 | 2 | 2 | 1.00 | some dubious API claims (.withOptions, prop injection) not rubric points |
| tanstack-router-loaders-02 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-loaders-03 | router-loaders, prefetch | 2 | 2 | 2 | 1.00 | beforeLoad+loader run on preload; staleTime/guards |
| tanstack-router-loaders-04 | router-loaders, router-typesafety | 2 | 2 | 2 | 1.00 | beforeLoad return merged into context |
| tanstack-router-search-01 | router-search | 3 | 2 | 2 | 1.00 |  |
| tanstack-router-search-02 | router-search | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-search-03 | router-search, router-loaders | 2 | 2 | 2 | 1.00 | loaderDeps -> deps explicit |
| tanstack-router-search-04 | router-search, router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-01 | router-typesafety | 2 | 2 | 2 | 1.00 |  |
| tanstack-router-typesafety-02 | router-typesafety | 2 | 2 | 2 | 1.00 | refactor-safety stated |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| query-keys | 1.00 | 4 | ok | omit |
| invalidation | 1.00 | 4 | ok | omit |
| query-fn | 0.96 | 6 | ok | omit |
| caching | 1.00 | 4 | ok | omit |
| mutations | 1.00 | 4 | ok | omit |
| suspense | 0.94 | 4 | ok | omit |
| prefetch | 0.95 | 5 | ok | omit |
| router-loaders | 1.00 | 5 | ok | omit |
| router-typesafety | 1.00 | 5 | ok | omit |
| router-search | 1.00 | 4 | ok | omit |

## Stack score

```
stack_score = 98.5%   (baseline 93.4%)
```

## Baseline vs with-skill (target tag: router-loaders)

| tag | baseline | with-skill |
|-----|---------:|-----------:|
| query-keys | 0.94 | 1.00 |
| invalidation | 1.00 | 1.00 |
| query-fn | 0.96 | 0.96 |
| caching | 0.94 | 1.00 |
| mutations | 1.00 | 1.00 |
| suspense | 0.94 | 0.94 |
| prefetch | 0.85 | 0.95 |
| router-loaders | 0.82 | 1.00 |
| router-typesafety | 0.91 | 1.00 |
| router-search | 0.94 | 1.00 |

Target `router-loaders`: 0.82 -> 1.00, threshold 0.85 reached: **PASS**.
Non-target wobble: suspense-02 (0.75) and prefetch-02 (0.75, wrong claim that fetchQuery bypasses staleTime) unchanged; not skill targets.
