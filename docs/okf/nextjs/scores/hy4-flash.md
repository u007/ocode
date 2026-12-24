---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: nextjs
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on nextjs

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Closed-book (Rule 0): `ocode run -effort med`, isolated HOME, every tool denied, one
session per sheet, audited (no tool calls); system prompt still held ocode's
communication style, bundled skill catalogue and ocode-memory reference. Answers:
`../answers/hy4-flash.md`. Graded by a separate agent that produced no answers.

Grading rule: a rubric point is awarded when its core concept is present (a missing
half of a compound point is noted). A materially false claim answering part of what
the question asks withholds the point it contradicts, or half a point when no rubric
point covers it. Other errors are noted only.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| nextjs-app-router-conventions-01 | app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-app-router-layout-02 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-error-03 | app-router | 2 | 2 | 2 | 1.00 |  |
| nextjs-app-router-loading-04 | app-router, streaming | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-components-default-01 | server-components, app-router | 3 | 3 | 3 | 1.00 |  |
| nextjs-server-components-hooks-02 | server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-server-components-props-03 | server-components, data-fetching | 2 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-rsc-01 | data-fetching, server-components | 3 | 2 | 2 | 1.00 |  |
| nextjs-data-fetching-nogssp-02 | data-fetching, rendering | 2 | 2 | 1 | 0.50 | `Promise.all` / start-then-await correct; never offers separate Suspense boundaries, and talks about nested async components and `cache()` instead |
| nextjs-caching-fetch-default-01 | caching, data-fetching | 3 | 3 | 3 | 1.00 | (judgment) correct defaults per version and opt-in; "runs on every request" overstates, but matches the key's "behaves like no-store" |
| nextjs-caching-layers-02 | caching | 2 | 3 | 3 | 1.00 |  |
| nextjs-caching-revalidate-03 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-caching-ondemand-04 | caching, server-actions | 2 | 2 | 2 | 1.00 |  |
| nextjs-caching-segment-config-05 | caching, rendering | 3 | 2 | 2 | 1.00 |  |
| nextjs-rendering-static-dynamic-01 | rendering | 3 | 2 | 1 | 0.50 | (judgment) lists the dynamic triggers correctly, then states that a default Next 15 fetch makes the route dynamic. It does not: the route is still prerendered unless `no-store`, a dynamic API etc. First point withheld |
| nextjs-rendering-static-params-02 | rendering | 2 | 2 | 2 | 1.00 |  |
| nextjs-rendering-dynamic-apis-03 | rendering, data-fetching | 2 | 2 | 2 | 1.00 |  |
| nextjs-server-actions-useserver-01 | server-actions | 3 | 3 | 2 | 0.67 | says inline `"use server"` goes inside a function in a Client Component; that is not allowed. File-vs-inline point withheld |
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
| nextjs-navigation-hooks-02 | navigation, server-components | 2 | 2 | 2 | 1.00 | (judgment) `next/navigation` and client-only present; server alternative given only as "pass as props", `params`/`searchParams` not named |
| nextjs-navigation-redirect-03 | navigation, rendering | 2 | 2 | 1 | 0.50 | throw/try-catch gotcha correct; invents `RedirectType.permanent` for a 308 (`permanentRedirect()` does that; `RedirectType` is push/replace). First point withheld |
| nextjs-navigation-action-redirect-04 | navigation, server-actions | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| app-router | 1.000 | 6 | ok | omit |
| server-components | 1.000 | 6 | ok | omit |
| data-fetching | 0.917 | 5 | ok | omit |
| caching | 1.000 | 7 | ok | omit |
| rendering | 0.794 | 7 | ok | **derive** |
| server-actions | 0.909 | 5 | ok | omit |
| route-handlers | 1.000 | 4 | ok | omit |
| streaming | 1.000 | 4 | ok | omit |
| metadata | 1.000 | 4 | ok | omit |
| navigation | 0.857 | 4 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 69.50 / 74 = 93.9%
```

## Judgment calls near the threshold

- `rendering` 0.794 fails. It rests on two judgment calls: awarding `rendering-static-dynamic-01` in full (earlier cards treated a passing "uncached fetch is dynamic" mention as tangential) gives 0.882; awarding only `navigation-redirect-03` gives 0.853.
- `navigation` 0.857 passes. Scoring `navigation-hooks-02` 1/2 gives 0.714.
- `data-fetching` 0.917 passes. Also docking a point from `caching-fetch-default-01` for "runs on every request" gives 0.833.

## Derivation targets

Tags below threshold (`< 0.85`): **rendering** -> `derived/nextjs.hy4-flash.SKILL.md`.
