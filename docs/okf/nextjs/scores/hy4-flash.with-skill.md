---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: nextjs
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard (with-skill) — hy4-flash on nextjs

> Valid ONLY for `hy4-flash` @ `4`, with `derived/nextjs.hy4-flash.SKILL.md` prepended. Validation run,
> no new skill derived.

> **Communication style: on.** When on, ocode's default system prompt asks for short replies, so some lost
> points may be brevity rather than missing knowledge. Compare only with scorecards that used the same setting.

Grading rule (same as the baseline): a rubric point is awarded when its core concept is present (a missing
half of a compound point is noted). A materially false claim answering part of what the question asks withholds
the point it contradicts, or half a point when no rubric point covers it. A claim that matches the answer key is
not docked. Other errors are noted only.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 1.00 | event handlers not named (noted only) |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 2 | 1.00 | `Promise.all` and one Suspense boundary per fetch: baseline miss fixed |
| nextjs-caching-fetch-default-01 | caching, data-fetching | 3 | 3 | 3 | 1.00 |  |
| nextjs-caching-layers-02 | caching | 2 | 3 | 3 | 1.00 |  |
| nextjs-caching-revalidate-03 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-caching-ondemand-04 | caching, server-actions | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-segment-config-05 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-rendering-static-dynamic-01 | rendering | 3 | 2 | 2 | 1.00 | bare `fetch` correctly does not force dynamic: baseline miss fixed |
| nextjs-rendering-static-params-02 | rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-rendering-dynamic-apis-03 | rendering, data-fetching | 2 | 2 | 2 | 1.00 | (judgment) lumps `params` in with APIs that force dynamic rendering (wrong with `generateStaticParams`; baseline had this right); matches the answer key, not docked |
| nextjs-server-actions-useserver-01 | server-actions | 3 | 3 | 3 | 1.00 | inline form now placed in a Server Component: baseline miss fixed |
| nextjs-server-actions-mutation-02 | server-actions, caching | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-security-03 | server-actions, route-handlers | 3 | 2 | 2 | 1.00 | side claim that `.bind` arguments are encrypted is wrong (only closures are); noted only |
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
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 1.00 | (judgment) `next/navigation` and `"use client"` present; no server-side alternative (`params`/`searchParams`) at all |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 2 | 1.00 | (judgment) `permanentRedirect()` for 308, `RedirectType.permanent` denied: baseline miss fixed. Says not usable in Client Components (it is, during render) and that `push` is the default (only in Server Actions); matches the key / tangential, not docked |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| app-router | 1.000 | 6 | ok | non-target |
| server-components | 1.000 | 6 | ok | non-target |
| data-fetching | 1.000 | 5 | ok | non-target |
| caching | 1.000 | 7 | ok | non-target |
| rendering | 1.000 | 7 | ok | target: PASS |
| server-actions | 1.000 | 5 | ok | non-target |
| route-handlers | 1.000 | 4 | ok | non-target |
| streaming | 1.000 | 4 | ok | non-target |
| metadata | 1.000 | 4 | ok | non-target |
| navigation | 1.000 | 4 | ok | non-target |

## Stack score

```
stack_score = 74.00 / 74 = 100.0%
```

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | result |
|-----|---------:|-----------:|--------|
| rendering (target) | 0.794 | 1.000 | PASS (>= 0.85) |
| stack score | 93.9% | 100.0% | n/a |

**Verdict: PASS.**

Non-target drift: none below threshold. data-fetching 0.917 -> 1.00, server-actions 0.909 -> 1.00, navigation 0.857 -> 1.00.

## Judgment calls

Docking half a point on `navigation-redirect-03` and one on `rendering-dynamic-apis-03` would give rendering 0.882, still a pass.
