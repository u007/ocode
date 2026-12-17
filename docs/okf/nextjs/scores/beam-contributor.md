---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: nextjs
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — beam-contributor on nextjs

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

Graded from `../answers/beam-contributor.md`. All 34 question ids matched.
Answers average about 259 characters.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 1.00 | "instead of a page" accepted as page/route exclusivity; loading called "fallback UI", Suspense not named (judgment call) |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 2 | 0.67 | server default and client-bundle module boundary present; never says server components ship no JS or can be async. Does not say the boundary covers imports (judgment call, credited) |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 1.00 | serializable list with Server Actions as the function exception; no-functions rule not spelled out (judgment call, credited) |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 1 | 0.50 | async server fetch present; says gSSP/gSP "are replaced", which repeats the question, never that they do not exist in `app/` (judgment call) |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-fetch-default-01 | caching, data-fetching | 3 | 3 | 2 | 0.67 | both version defaults correct; no opt-in (`force-cache` / `next.revalidate`) for Next 15+ |
| nextjs-caching-layers-02 | caching | 2 | 3 | 3 | 1.00 |  |
| nextjs-caching-revalidate-03 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-caching-ondemand-04 | caching, server-actions | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-segment-config-05 | caching, rendering | 3 | 2 | 1 | 0.50 | segment exports covered; `force-dynamic` only "always render on the server", not per request or uncached; `force-static` listed, not explained (judgment call) |
| nextjs-rendering-static-dynamic-01 | rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-rendering-static-params-02 | rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-rendering-dynamic-apis-03 | rendering, data-fetching | 2 | 2 | 2 | 1.00 | full; "non-generated searchParams" is inaccurate, `searchParams` is always request-time (not scored) |
| nextjs-server-actions-useserver-01 | server-actions | 3 | 3 | 3 | 1.00 |  |
| nextjs-server-actions-mutation-02 | server-actions, caching | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-security-03 | server-actions, route-handlers | 3 | 2 | 2 | 1.00 |  |
| nextjs-route-handlers-basics-01 | route-handlers | 2 | 2 | 2 | 1.00 | method exports and `Response` present; web `Request` and the no-`page.tsx`-in-segment rule not stated (judgment call, credited) |
| nextjs-route-handlers-caching-02 | route-handlers, caching | 3 | 2 | 2 | 1.00 |  |
| nextjs-route-handlers-methods-03 | route-handlers | 1 | 2 | 2 | 1.00 |  |
| nextjs-streaming-ssr-01 | streaming | 2 | 2 | 2 | 1.00 | chunked streaming through Suspense; "shell first" not worded (credited) |
| nextjs-streaming-suspense-02 | streaming, server-components | 2 | 2 | 2 | 1.00 |  |
| nextjs-streaming-boundary-03 | streaming, app-router | 1 | 2 | 2 | 1.00 |  |
| nextjs-metadata-static-01 | metadata | 2 | 2 | 1 | 0.50 | export and generated head tags present; never says it is unavailable in client components. Wrong claim: lists viewport as a `metadata` setting (deprecated since Next 14, separate `viewport` export) |
| nextjs-metadata-dynamic-02 | metadata | 2 | 2 | 2 | 1.00 | dedup stated; "runs on the server" not worded (credited) |
| nextjs-metadata-inherit-03 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-metadata-files-04 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-navigation-link-01 | navigation | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 1.00 | client-only rule present; does not mention reading `params`/`searchParams` props on the server (credited) |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| app-router | 0.923 | 6 | ok | omit (strong) |
| streaming | 1.000 | 4 | ok | omit (strong) |
| server-components | 0.833 | 6 | ok | **derive** |
| data-fetching | 0.792 | 5 | ok | **derive** |
| rendering | 0.912 | 7 | ok | omit (strong) |
| caching | 0.861 | 7 | ok | omit (strong) |
| server-actions | 1.000 | 5 | ok | omit (strong) |
| route-handlers | 1.000 | 4 | ok | omit (strong) |
| metadata | 0.833 | 4 | ok | **derive** |
| navigation | 1.000 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

Close calls:

- `data-fetching-rsc-01`: full credit would lift server-components to 0.933 and
  data-fetching to 0.917, so neither would be derived.
- `server-components-default-01`: withholding the boundary point because imports are
  not mentioned would drop app-router to 0.846 (derive).
- `app-router-conventions-01`: one point withheld (Suspense fallback not named) would
  also drop app-router to 0.846 (derive).
- `metadata-static-01`: full credit would lift metadata to 1.000.
- caching has little margin (0.861): one more lost point on most of its questions
  would put it below threshold.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 68.00 / 74 = 91.9%
```

## Derivation targets

Tags below threshold (`< 0.85`): **server-components** (0.833, n=6), **data-fetching** (0.792, n=5), **metadata** (0.833, n=4)
→ `derived/nextjs.beam-contributor.SKILL.md`.
