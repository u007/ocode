---
name: nextjs-tuning-hy4-flash
description: Corrective Next.js App Router guidance for the area hy4-flash tests weak on (rendering). Loaded only in Next.js repos when this exact model is active.
when_to_use: The active model's canonical id is exactly hy4-flash AND the repo uses Next.js (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-Next.js repos.
# --- Kaizen metadata ---
tuned_for: hy4-flash
tuned_version: "4"
stack: nextjs
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Next.js tuning — hy4-flash

<!-- kaizen:digest -->
- Next 15+: a `fetch` with no cache options is not Data-Cached, but it does NOT make the route dynamic. Without a dynamic API or explicit opt-out the route is still prerendered at build and its output cached.
- `redirect()`'s second argument is only `'push' | 'replace'`. For a 308 use `permanentRedirect()`; `RedirectType.permanent` does not exist.
- Independent slow fetches: offer `Promise.all` AND one async Server Component per fetch, each in its own `<Suspense>`.
<!-- /kaizen:digest -->

## Rendering

- **An uncached fetch is not a dynamic trigger by default** (with `cacheComponents`
  off). In Next 15+, `await fetch(url)` with no options runs during `next build` and
  the result is baked into the prerendered page. To render per request use
  `cache: 'no-store'`, `next: { revalidate: 0 }`, `dynamic = 'force-dynamic'`, or a
  dynamic API (`cookies()`, `headers()`, `searchParams`, `connection()`). Never say
  that the default fetch alone makes a route dynamic.
- **`redirect()` does not choose a permanent status.** `redirect(path, type?)` takes
  `type` = `RedirectType.push` or `RedirectType.replace` only. It serves 307 (303 for
  a no-JavaScript Server Action submission). A permanent 308 is
  `permanentRedirect()`. Both throw, as does `notFound()`, which renders
  `not-found.tsx`: keep them outside `try`/`catch`.
- **Avoiding a waterfall has two tools.** `Promise.all` / start-then-await when one
  component needs all the data. When the sources are independent, also offer moving
  each slow fetch into its own `async` Server Component wrapped in its own
  `<Suspense fallback>`, so they stream in parallel and do not block the shell.
  `React.cache()` deduplicates calls; it does not remove a waterfall.
