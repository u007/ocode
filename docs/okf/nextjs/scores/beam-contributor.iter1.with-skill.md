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
---

# Scorecard — beam-contributor on nextjs (with-skill validation)

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

> **With-skill validation run.** Answers: `../answers/beam-contributor.iter1.with-skill.md`,
> produced with `../derived/nextjs.beam-contributor.SKILL.md` prepended. Baseline:
> `beam-contributor.md`. No skill is derived from this run.

All 34 question ids matched.

## Target-tag verdict

| tag | baseline | with-skill | pass (≥ 0.85)? |
|-----|---------:|-----------:|----------------|
| server-components | 0.833 | 0.933 | **PASS** |
| data-fetching | 0.792 | 1.000 | **PASS** |
| metadata | 0.833 | 0.833 | **FAIL** |

metadata fails on `metadata-dynamic-02` alone: the fetch-dedup statement the baseline
answer had is missing here, and the skill does not cover it. Both things the skill's
metadata section does cover were absorbed (the Server-Component-only limit is stated,
the viewport claim is gone).

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 1.00 | "instead of UI" accepted as page/route exclusivity (judgment call) |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 2 | 0.67 | server default and boundary incl. imports present; never says server components ship no JS or can be async, nor what client code gains |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 1.00 | serializable list with Server Actions as the function exception; no-functions rule not spelled out (judgment call, credited as in baseline) |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 2 | 1.00 | now states gSSP/gSP do not exist in the App Router, Pages Router only |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-fetch-default-01 | caching, data-fetching | 3 | 3 | 3 | 1.00 | opt-in now given |
| nextjs-caching-layers-02 | caching | 2 | 3 | 3 | 1.00 |  |
| nextjs-caching-revalidate-03 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-caching-ondemand-04 | caching, server-actions | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-segment-config-05 | caching, rendering | 3 | 2 | 2 | 1.00 | `force-dynamic` = "always render on request", so per-request rendering is stated (baseline said only "on the server"); caching effect and `force-static` not explained (judgment call, credited) |
| nextjs-rendering-static-dynamic-01 | rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-rendering-static-params-02 | rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-rendering-dynamic-apis-03 | rendering, data-fetching | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-useserver-01 | server-actions | 3 | 3 | 3 | 1.00 | "a function or module" accepted as inline vs file level (judgment call) |
| nextjs-server-actions-mutation-02 | server-actions, caching | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-security-03 | server-actions, route-handlers | 3 | 2 | 2 | 1.00 |  |
| nextjs-route-handlers-basics-01 | route-handlers | 2 | 2 | 2 | 1.00 | web `Request` and the no-`page.tsx`-in-segment rule not stated (judgment call, credited as in baseline) |
| nextjs-route-handlers-caching-02 | route-handlers, caching | 3 | 2 | 1 | 0.50 | wrong version: says GET is uncached "as of Next.js 14"; the default changed in 15. `force-static` opt-in correct |
| nextjs-route-handlers-methods-03 | route-handlers | 1 | 2 | 2 | 1.00 |  |
| nextjs-streaming-ssr-01 | streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-streaming-suspense-02 | streaming, server-components | 2 | 2 | 2 | 1.00 | full; wrong side claim that `loading.tsx` is an equal alternative: it wraps the whole page, so the fast page content waits too |
| nextjs-streaming-boundary-03 | streaming, app-router | 1 | 2 | 2 | 1.00 |  |
| nextjs-metadata-static-01 | metadata | 2 | 2 | 2 | 1.00 | Server-Component-only limit now stated; viewport claim gone |
| nextjs-metadata-dynamic-02 | metadata | 2 | 2 | 1 | 0.50 | `generateMetadata` present, "from a Server Component"; never says its fetches are deduped with the page (baseline did) |
| nextjs-metadata-inherit-03 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-metadata-files-04 | metadata | 1 | 2 | 2 | 1.00 |  |
| nextjs-navigation-link-01 | navigation | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 1.00 | client hooks, fail on the server; `"use client"` fix and `params`/`searchParams` props not stated (judgment call, credited) |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 1 | 0.50 | after the write and revalidate; says keep it out of a "catch block", but the trap is calling it inside `try`; never says later code does not run (judgment call) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | with-skill | change | n | trust | target? |
|-----|---------:|-----------:|-------:|--:|-------|---------|
| app-router | 0.923 | 0.923 | +0.000 | 6 | ok | no |
| streaming | 1.000 | 1.000 | +0.000 | 4 | ok | no |
| server-components | 0.833 | 0.933 | +0.100 | 6 | ok | **yes** |
| data-fetching | 0.792 | 1.000 | +0.208 | 5 | ok | **yes** |
| rendering | 0.912 | 1.000 | +0.088 | 7 | ok | no |
| caching | 0.861 | 0.917 | +0.056 | 7 | ok | no |
| server-actions | 1.000 | 0.955 | -0.045 | 5 | ok | no |
| route-handlers | 1.000 | 0.833 | -0.167 | 4 | ok | no |
| metadata | 0.833 | 0.833 | +0.000 | 4 | ok | **yes** |
| navigation | 1.000 | 0.929 | -0.071 | 4 | ok | no |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

Non-target tags below 0.85: **route-handlers** (0.833).

Close calls:

- `metadata-dynamic-02`: full credit would lift metadata to 1.000 (pass).
- `caching-segment-config-05`: withholding the `force-dynamic` point, as in the
  baseline, would drop caching to 0.833.
- `route-handlers-caching-02`: the wrong version is the whole route-handlers deficit.
- `app-router-conventions-01`: one point withheld would drop app-router to 0.846.
- `navigation-hooks-02`: one point withheld would drop navigation to 0.786.
- server-components stays at or above 0.85 if any one credited judgment call is
  withheld, but not if two are.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 70.00 / 74 = 94.6%
```

Baseline: 68.00 / 74 = 91.9%.
