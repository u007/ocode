---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: nextjs
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on nextjs

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some lost points may be brevity rather than missing knowledge. Compare only with scorecards that used the same setting.

> **Provenance: rereview.** Closed-book answers; isolated HOME, tools denied, hy4-flash tuning skills disabled; no tool executed. Graded without reading the earlier scorecard or derived skill.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 1.00 | full; boundary scope given (render errors, not same-segment layout); event handlers not named |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 2 | 1.00 |  |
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
| nextjs-metadata-dynamic-02 | metadata | 2 | 2 | 2 | 1.00 | full; says to share via cache(), does not say fetch is deduped automatically |
| nextjs-metadata-inherit-03 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-metadata-files-04 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-navigation-link-01 | navigation | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 2 | 1.00 | rubric met; wrong side claim: redirect(url, 'permanent') gives 308 (that is permanentRedirect()) |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| app-router | 1.00 | 6 | ok | omit (strong) |
| server-components | 1.00 | 6 | ok | omit (strong) |
| data-fetching | 1.00 | 5 | ok | omit (strong) |
| caching | 1.00 | 7 | ok | omit (strong) |
| rendering | 1.00 | 7 | ok | omit (strong) |
| server-actions | 1.00 | 5 | ok | omit (strong) |
| route-handlers | 1.00 | 4 | ok | omit (strong) |
| streaming | 1.00 | 4 | ok | omit (strong) |
| metadata | 1.00 | 4 | ok | omit (strong) |
| navigation | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 74 / 74 = 100.0%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. The existing derived skill was left unchanged.
