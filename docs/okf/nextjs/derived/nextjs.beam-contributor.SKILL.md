---
name: nextjs-tuning-beam-contributor
description: Corrective Next.js App Router guidance for the areas beam-contributor tests weak on (server-components, data-fetching, metadata). Loaded only in Next.js repos when this exact model is active.
when_to_use: The active model's canonical id is exactly beam-contributor (provider-stripped, e.g. `opencode-go/beam-contributor` → `beam-contributor`) AND the repo uses Next.js (`next` dep in package.json or a `next.config.*` file; see docs/okf/_schema/stack-detection.md). Do not load for other models or non-Next.js repos.
# --- Kaizen metadata ---
tuned_for: beam-contributor
tuned_version: "1.0"
stack: nextjs
source_scorecard: ../scores/beam-contributor.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Next.js tuning — beam-contributor

<!-- kaizen:digest -->
## Server Components

- **Say what the server default gives you, not only that it is the default.** A
  Server Component ships **no JavaScript** for itself and **can be `async`**, so it
  can `await` data in its body. A Client Component ships JS and hydrates, which is
  what makes state, effects, event handlers and browser APIs work.
- **`"use client"` covers the module and everything it imports.** It marks an entry
  point into the client bundle, not one component, so imported files do not need
  their own directive. Keep it on small leaf components, because the whole import
  subtree joins the bundle.

## Data fetching

- **`getServerSideProps`, `getStaticProps` and `getInitialProps` do not exist in the
  `app/` directory; they are Pages Router only.** Say this outright: "replaced by"
  leaves open that they still work. The App Router way is an `async` Server
  Component that awaits the data during render on the server.
- **When you give the `fetch` caching default, also give the opt-in.** Next 14 caches
  `fetch` by default; Next 15 and later do not. To cache a request on Next 15+, write
  `fetch(url, { cache: 'force-cache' })` or `fetch(url, { next: { revalidate: N } })`.
  The default alone does not tell the reader how to get caching back.

## Metadata

- **`metadata` and `generateMetadata` work only in Server Components.** A file with
  `"use client"` cannot export either, because metadata is resolved on the server
  before the page renders. If the page needs interactivity, keep `page.tsx` a Server
  Component that exports the metadata and renders a Client Component. State this
  limit whenever you explain how to set the title or head tags.
- **Use `generateMetadata` when the title or tags depend on params or fetched data.**
  Also say that fetching the same data there and in the page costs one request:
  identical `fetch` calls are **deduplicated (memoized) within a render pass**. For
  an ORM or database call, wrap the loader in React `cache()` to get the same effect.
- **Viewport settings do not belong in `metadata`.** `viewport`, `themeColor` and
  `colorScheme` there are deprecated since Next 14. Export a separate `viewport`
  object or `generateViewport` function, also from a Server Component.
<!-- /kaizen:digest -->
