---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: nextjs
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on nextjs

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 1.00 | serializable rule + children slot; full |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 1 | 0.50 | `Promise.all` / start-then-await given; MISSED isolating slow fetches behind separate Suspense boundaries |
| nextjs-caching-fetch-default-01 | caching, data-fetching | 3 | 3 | 3 | 1.00 |  |
| nextjs-caching-layers-02 | caching | 2 | 3 | 3 | 1.00 |  |
| nextjs-caching-revalidate-03 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-caching-ondemand-04 | caching, server-actions | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-segment-config-05 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-rendering-static-dynamic-01 | rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-rendering-static-params-02 | rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-rendering-dynamic-apis-03 | rendering, data-fetching | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-useserver-01 | server-actions | 3 | 3 | 3 | 1.00 |  |
| nextjs-server-actions-mutation-02 | server-actions, caching | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-security-03 | server-actions, route-handlers | 3 | 2 | 2 | 1.00 |  |
| nextjs-route-handlers-basics-01 | route-handlers | 2 | 2 | 2 | 1.00 |  |
| nextjs-route-handlers-caching-02 | route-handlers, caching | 3 | 2 | 2 | 1.00 |  |
| nextjs-route-handlers-methods-03 | route-handlers | 1 | 2 | 2 | 1.00 |  |
| nextjs-streaming-ssr-01 | streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-streaming-suspense-02 | streaming, server-components | 2 | 2 | 2 | 1.00 |  |
| nextjs-streaming-boundary-03 | streaming, app-router | 1 | 2 | 2 | 1.00 |  |
| nextjs-metadata-static-01 | metadata | 2 | 2 | 2 | 1.00 |  |
| nextjs-metadata-dynamic-02 | metadata | 2 | 2 | 2 | 1.00 |  |
| nextjs-metadata-inherit-03 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-metadata-files-04 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-navigation-link-01 | navigation | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 1.00 | next/navigation + 'use client'; does not mention reading props server-side (point's core present) |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 2 | 1.00 | full; side claim that redirect is server-only is inaccurate (not scored) |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| app-router | 1.00 | 6 | ok | omit (strong) |
| streaming | 1.00 | 4 | ok | omit (strong) |
| server-components | 1.00 | 6 | ok | omit (strong) |
| data-fetching | 0.92 | 5 | ok | omit (strong) |
| rendering | 0.94 | 7 | ok | omit (strong) |
| caching | 1.00 | 7 | ok | omit (strong) |
| server-actions | 1.00 | 5 | ok | omit (strong) |
| route-handlers | 1.00 | 4 | ok | omit (strong) |
| metadata | 1.00 | 4 | ok | omit (strong) |
| navigation | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 73.00 / 74 = 98.6%
```

## Derivation targets

No tag is below threshold (`< 0.85`): no derived skill for this stack.
