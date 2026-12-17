---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: nextjs
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
validation: with-skill
runs: 3
---

# Scorecard — beam-contributor on nextjs (with-skill validation, mean of 3 runs)

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

> **The result is the mean of three independent runs** of one frozen skill,
> `../derived/nextjs.beam-contributor.SKILL.md`, because a single run varies by about
> one question per tag. A tag passes if its mean is 0.85 or more.

- Run 1: `../answers/beam-contributor.with-skill.md`
- Run 2: `../answers/beam-contributor.run2.with-skill.md`
- Run 3: `../answers/beam-contributor.run3.with-skill.md`
- Baseline: `beam-contributor.md`

One earlier skill wording, without the `generateMetadata` and fetch-dedup directive, is
archived as iter1 (`beam-contributor.iter1.with-skill.md` in `answers/` and `scores/`).
It is not part of this mean.

All 34 question ids matched in each run. Each question was graded across the three
runs together, so one standard applies.

## Target tags: baseline vs mean

| tag | baseline | mean of 3 | change | pass (mean ≥ 0.85)? |
|-----|---------:|----------:|-------:|---------------------|
| server-components | 0.833 | 0.933 | +0.100 | **PASS** |
| data-fetching | 0.792 | 1.000 | +0.208 | **PASS** |
| metadata | 0.833 | 1.000 | +0.167 | **PASS** |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight)
run 1 = 70.50 / 74 = 95.3%
run 2 = 70.50 / 74 = 95.3%
run 3 = 73.00 / 74 = 98.6%
mean  = 71.33 / 74 = 96.4%   (range 95.3% to 98.6%)
```

Baseline: 68.00 / 74 = 91.9% (one run).

## Per-question results

`run` columns hold the points awarded; `mean` is the mean normalized score.

| id | tags | weight | full | run 1 | run 2 | run 3 | mean | notes |
|----|------|-------:|-----:|------:|------:|------:|-----:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 3 | 3 | 1.00 | run 1 states that route and page cannot share a segment; runs 2 and 3 do not (judgment call, credited: endpoint role is stated, same treatment as route-handlers-basics-01) |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 2 | 2 | 2 | 0.67 | all runs: never says server components ship no JS or can be async. Run 1 says client modules ship JS and hydrate, so the server half is only implied. Boundary incl. imports stated in all |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-fetch-default-01 | caching, data-fetching | 3 | 3 | 3 | 3 | 3 | 1.00 |  |
| nextjs-caching-layers-02 | caching | 2 | 3 | 3 | 3 | 3 | 1.00 | run 1 says the Data Cache holds ORM results; that needs `unstable_cache` (not scored) |
| nextjs-caching-revalidate-03 | caching, rendering | 3 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-ondemand-04 | caching, server-actions | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-segment-config-05 | caching, rendering | 3 | 2 | 2 | 2 | 2 | 1.00 | all runs say `force-dynamic` renders per request; caching effect and `force-static` not explained (judgment call, credited) |
| nextjs-rendering-static-dynamic-01 | rendering | 3 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-rendering-static-params-02 | rendering | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-rendering-dynamic-apis-03 | rendering, data-fetching | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-useserver-01 | server-actions | 3 | 3 | 2 | 2 | 3 | 0.78 | runs 1 and 2 never separate file-level from inline marking; run 3 "function or module" accepted (judgment call) |
| nextjs-server-actions-mutation-02 | server-actions, caching | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-security-03 | server-actions, route-handlers | 3 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-route-handlers-basics-01 | route-handlers | 2 | 2 | 2 | 1 | 2 | 0.83 | run 2 never mentions web `Request`/`Response`. All runs omit the no-`page.tsx`-in-segment rule (credited) |
| nextjs-route-handlers-caching-02 | route-handlers, caching | 3 | 2 | 1 | 2 | 2 | 0.83 | run 1 gives "not cached by default" with no version. Runs 2 and 3 have the versions right. Side errors, not scored: run 1 "otherwise ensure static data" and run 2 "fetch cache options" do not cache the handler on 15+ |
| nextjs-route-handlers-methods-03 | route-handlers | 1 | 2 | 2 | 1 | 2 | 0.83 | run 2 says only "read bodies from `request`", without `json()`/`formData()` (judgment call) |
| nextjs-streaming-ssr-01 | streaming | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-streaming-suspense-02 | streaming, server-components | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-streaming-boundary-03 | streaming, app-router | 1 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-metadata-static-01 | metadata | 2 | 2 | 2 | 2 | 2 | 1.00 | run 1 does not word that Next generates the head tags; run 3 says "from a Server Component" without an explicit client exclusion (judgment calls, credited) |
| nextjs-metadata-dynamic-02 | metadata | 2 | 2 | 2 | 2 | 2 | 1.00 | all runs state the fetch dedup; "runs on the server" not worded in run 3 (credited) |
| nextjs-metadata-inherit-03 | metadata | 1 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-metadata-files-04 | metadata | 1 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-link-01 | navigation | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 2 | 2 | 1.00 | run 2 calls them Client Component hooks without stating the fix; no run mentions `params`/`searchParams` props (judgment call, credited) |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | run 1 | run 2 | run 3 | mean | n | target? |
|-----|---------:|------:|------:|------:|-----:|--:|---------|
| app-router | 0.923 | 0.923 | 0.923 | 0.923 | 0.923 | 6 | no |
| streaming | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | 4 | no |
| server-components | 0.833 | 0.933 | 0.933 | 0.933 | 0.933 | 6 | **yes** |
| data-fetching | 0.792 | 1.000 | 1.000 | 1.000 | 1.000 | 5 | **yes** |
| rendering | 0.912 | 1.000 | 1.000 | 1.000 | 1.000 | 7 | no |
| caching | 0.861 | 0.917 | 1.000 | 1.000 | 0.972 | 7 | no |
| server-actions | 1.000 | 0.909 | 0.909 | 1.000 | 0.939 | 5 | no |
| route-handlers | 1.000 | 0.833 | 0.833 | 1.000 | 0.889 | 4 | no |
| metadata | 0.833 | 1.000 | 1.000 | 1.000 | 1.000 | 4 | **yes** |
| navigation | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | 4 | no |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

Non-target tags with a mean below 0.85: none.

Close calls:

- `route-handlers-basics-01`: no run says `route.ts` and `page.tsx` cannot share a
  segment. Withholding that point in all runs would drop the route-handlers mean from
  0.889 to below 0.85. This is the only single judgment call that flips a mean.
- `metadata-static-01`: withholding the credited point in runs 1 and 3 gives a metadata
  mean of 0.889, still a pass.
- `navigation-hooks-02`: withholding the credited point in all runs gives means of 0.867
  for server-components and 0.857 for navigation, still passes.
- `caching-segment-config-05`: withholding the credited point in all runs gives a caching
  mean of 0.889.
- `app-router-conventions-01`: withholding the exclusivity point in runs 2 and 3 gives an
  app-router mean of 0.872.
