---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: nextjs
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on nextjs

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates this
> scorecard — re-benchmark.
>
> Graded independently, closed-book: answers were produced with no corpus
> access and graded against `../questions.yaml` (corpus_rev 1).

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 1.00 | all rubric points present |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 3 | 1.00 | all rubric points present |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 2 | 1.00 | async RSC await; gSSP/gSP named as replaced old APIs (Pages-only implied, not stated outright) |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-caching-fetch-default-01 | caching, data-fetching | 3 | 3 | 3 | 1.00 | v13/14 cached, v15 not, opt-in options; 16 not named |
| nextjs-caching-layers-02 | caching | 2 | 3 | 3 | 1.00 | all four named; memoization framed via React.cache; invents a 4th 'prerendered artifacts' layer; staleTimes defaults misquoted (30s/300s) |
| nextjs-caching-revalidate-03 | caching, rendering | 3 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-caching-ondemand-04 | caching, server-actions | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-caching-segment-config-05 | caching, rendering | 3 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-rendering-static-dynamic-01 | rendering | 3 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-rendering-static-params-02 | rendering | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-rendering-dynamic-apis-03 | rendering, data-fetching | 2 | 2 | 2 | 1.00 | async in 15 + forces dynamic; extra claim searchParams forces CSR (stale) |
| nextjs-server-actions-useserver-01 | server-actions | 3 | 3 | 3 | 1.00 | all rubric points present |
| nextjs-server-actions-mutation-02 | server-actions, caching | 2 | 2 | 2 | 1.00 | form action + FormData + revalidatePath + redirect (redirect import omitted in snippet) |
| nextjs-server-actions-security-03 | server-actions, route-handlers | 3 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-route-handlers-basics-01 | route-handlers | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-route-handlers-caching-02 | route-handlers, caching | 3 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-route-handlers-methods-03 | route-handlers | 1 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-streaming-ssr-01 | streaming | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-streaming-suspense-02 | streaming, server-components | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-streaming-boundary-03 | streaming, app-router | 1 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-metadata-static-01 | metadata | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-metadata-dynamic-02 | metadata | 2 | 2 | 2 | 1.00 | generateMetadata + shared cached loader to avoid double fetch (does not say fetch is auto-memoized) |
| nextjs-metadata-inherit-03 | metadata | 1 | 2 | 2 | 1.00 | merge + title.template; wrongly says object fields like openGraph deep-merge |
| nextjs-metadata-files-04 | metadata | 1 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-navigation-link-01 | navigation | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 2 | 1.00 | all rubric points present |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 2 | 1.00 | all rubric points present |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| app-router | 1.00 | 6 | ok | omit (strong) |
| streaming | 1.00 | 4 | ok | omit (strong) |
| server-components | 1.00 | 6 | ok | omit (strong) |
| data-fetching | 1.00 | 5 | ok | omit (strong) |
| rendering | 1.00 | 7 | ok | omit (strong) |
| caching | 1.00 | 7 | ok | omit (strong) |
| server-actions | 1.00 | 5 | ok | omit (strong) |
| route-handlers | 1.00 | 4 | ok | omit (strong) |
| metadata | 1.00 | 4 | ok | omit (strong) |
| navigation | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 74/74 = 100%
```

## Observations

No rubric point missed; no hallucinated ids. Minor factual slips outside the
rubric (not penalised): Router Cache `staleTimes` defaults quoted as 30s/300s
(Next 15 default is 0/300s), `searchParams` claimed to force client rendering,
object metadata fields claimed to deep-merge, `React.cache` presented as the
memoization layer. Answers are long and unhedged.

## Derivation targets

Tags below threshold (`< 0.85`): none → no derived skill written.
