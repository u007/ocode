# nextjs knowledge benchmark — answers WITH final derived skill prepended (run 1 of 3)
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: nextjs-app-router-conventions-01
  answer: |
    `layout.tsx` renders shared UI around a segment and its children and persists across navigation; `page.tsx` is the unique leaf UI that makes a route publicly addressable; `loading.tsx` is an instant Suspense fallback shown while the segment loads; `error.tsx` is an error boundary for the segment and its children; `route.ts` exposes an HTTP endpoint (Route Handler) and cannot coexist with `page.tsx` in the same segment. Folders map to URL path segments, with dynamic segments (`[slug]`), catch-all (`[...slug]`), and route groups (`(group)`) that do not affect the URL.
- id: nextjs-app-router-layout-02
  answer: |
    Nested layouts compose: each parent layout wraps its children, and on navigation between routes that share a layout that layout instance is preserved (state and effects are not reset). `template.tsx` is like `layout.tsx` but creates a new instance on every navigation, so state resets and enter animations/effects rerun.
- id: nextjs-app-router-error-03
  answer: |
    `error.tsx` must be a Client Component (`"use client"`) and export a default component receiving `error` and `reset`. It catches rendering errors in its segment and child segments, but not errors in its own same-segment `layout.tsx` (those bubble to the parent) nor errors in the root layout (use `global-error.tsx`).
- id: nextjs-app-router-loading-04
  answer: |
    It automatically wraps the segment's page (and nested children) in a React Suspense boundary whose fallback is the loading component, so the fallback streams immediately while async Server Components resolve; the layout itself is not blocked.
- id: nextjs-server-components-default-01
  answer: |
    Components are Server Components by default. `"use client"` marks a module as a Client Component entry point: that module and everything it imports ships JavaScript and hydrates; it is a boundary into the client bundle, not a per-component flag.
- id: nextjs-server-components-hooks-02
  answer: |
    Server Components run on the server with no browser, no hydration, and no interactivity, so client-only hooks, event handlers, and browser APIs are unavailable. Move the interactive/browser-dependent code into a Client Component marked with `"use client"`, and pass data or server-rendered JSX into it from the Server Component.
- id: nextjs-server-components-props-03
  answer: |
    Props passed from a Server Component to a Client Component must be serializable (primitives, arrays, plain objects, etc.; functions only as Server Actions). To keep a server-rendered subtree inside a client component, pass it as `children` or another ReactNode slot (composition).
- id: nextjs-data-fetching-rsc-01
  answer: |
    Fetch data directly in an `async` Server Component by awaiting `fetch` or a database/ORM call in the component body. `getServerSideProps` and `getStaticProps` do not exist in the App Router; they are replaced by async Server Components (plus `generateStaticParams` for static param generation).
- id: nextjs-data-fetching-nogssp-02
  answer: |
    Start independent requests concurrently, e.g. `const [a, b] = await Promise.all([fetchA(), fetchB()])`, instead of awaiting them sequentially. You can also stream slow parts behind Suspense boundaries. Identical `fetch` calls are memoized within a render pass.
- id: nextjs-caching-fetch-default-01
  answer: |
    Next.js 14 caches `fetch` by default (`force-cache`). Next.js 15 and later do not cache `fetch` by default; opt in with `fetch(url, { cache: 'force-cache' })` or `fetch(url, { next: { revalidate: N } })`.
- id: nextjs-caching-layers-02
  answer: |
    Request Memoization (dedupes identical fetches within one render), Data Cache (persistent cached fetch/ORM results across requests), Full Route Cache (statically rendered HTML/RSC payload at build), and Router Cache (client-side in-memory cache of RSC payloads for navigations).
- id: nextjs-caching-revalidate-03
  answer: |
    `revalidate` sets how long cached data is considered fresh; after it expires, the next request serves stale data while regenerating in the background (stale-while-revalidate/ISR). Fully static content has no revalidation and never updates without a rebuild or on-demand revalidation.
- id: nextjs-caching-ondemand-04
  answer: |
    `revalidatePath(path)` invalidates cached data for a route path; `revalidateTag(tag)` invalidates entries tagged with that tag. Call them on the server, typically inside a Server Action or Route Handler after a mutation, before/alongside redirecting or returning.
- id: nextjs-caching-segment-config-05
  answer: |
    `export const dynamic` controls rendering mode (`'auto'`, `'force-dynamic'`, `'error'`, `'force-static'`); `export const revalidate` sets the ISR revalidation interval in seconds (or `false`). Set `dynamic = 'force-dynamic'` when the route must always render per request, e.g. it reads cookies/headers or uses uncached dynamic data.
- id: nextjs-rendering-static-dynamic-01
  answer: |
    A route is static by default if it uses no dynamic APIs (cookies, headers, searchParams, etc.) and no uncached dynamic data; it becomes dynamic if it reads those APIs or opts out via fetch cache/segment config. Next analyzes the route at build/request time.
- id: nextjs-rendering-static-params-02
  answer: |
    `generateStaticParams` returns the list of param values to pre-render for a dynamic route at build time. The Pages Router equivalent is `getStaticPaths` (used with `getStaticProps`).
- id: nextjs-rendering-dynamic-apis-03
  answer: |
    In Next.js 15+, `cookies()`, `headers()`, `params`, and `searchParams` are asynchronous (Promises) and must be awaited. Reading them opts the route into dynamic rendering and prevents static rendering unless handled via `generateStaticParams` where applicable.
- id: nextjs-server-actions-useserver-01
  answer: |
    `"use server"` marks async functions as Server Actions callable from the client over the network. Unlike `"use client"`, which marks a client module boundary, it exposes server-side functions as RPC endpoints rather than shipping them to the browser.
- id: nextjs-server-actions-mutation-02
  answer: |
    Define an async function with `"use server"`, pass it to a `<form action={action}>` (or call it from an event handler), receive `FormData`, validate input, mutate data, then call `revalidatePath`/`revalidateTag` and/or `redirect`. Use `useActionState`/`useFormStatus` for pending and error UI. Progressive enhancement works without JS.
- id: nextjs-server-actions-security-03
  answer: |
    Server Actions are public HTTP endpoints, not private local calls, so clients can invoke them with arbitrary input. Every action must authenticate/authorize the user, validate and sanitize all inputs, and enforce business rules, just like an API route.
- id: nextjs-route-handlers-basics-01
  answer: |
    A Route Handler is a `route.ts` file exporting HTTP method functions (`GET`, `POST`, etc.) for a route segment, returning a `Response`/`NextResponse`. It replaces Pages Router `pages/api` routes.
- id: nextjs-route-handlers-caching-02
  answer: |
    A `GET` Route Handler is dynamic (not cached) by default. To cache it, export `dynamic = 'force-static'` (and optionally `revalidate`), or otherwise ensure static data; POST/other methods are not cached.
- id: nextjs-route-handlers-methods-03
  answer: |
    Read the body with `await request.json()` or `await request.formData()`; query params via `request.nextUrl.searchParams` (or the request URL); dynamic route params from the second argument's `params` (await it in Next 15+).
- id: nextjs-streaming-ssr-01
  answer: |
    Streaming SSR sends the HTML/RSC payload in chunks as parts resolve instead of waiting for the whole page, letting the browser paint the shell early and improving TTFB/FCP while slow sections load.
- id: nextjs-streaming-suspense-02
  answer: |
    Wrap the slow section in a `<Suspense>` boundary with a fallback and keep its data fetch inside that component, so the fast parts render immediately and the slow part streams in when ready.
- id: nextjs-streaming-boundary-03
  answer: |
    `loading.tsx` creates an automatic Suspense boundary at the segment level with a single fallback for the whole page. A custom `<Suspense>` gives granular control, multiple independent fallbacks, and nested streaming within a page.
- id: nextjs-metadata-static-01
  answer: |
    In a Server Component (page or layout), export a `metadata` object with fields like `title`, `description`, etc. It cannot be exported from a `"use client"` file.
- id: nextjs-metadata-dynamic-02
  answer: |
    Use `generateMetadata` (async) in a Server Component; it can await params and fetched data. Identical `fetch` calls are deduplicated within the render pass; wrap ORM/DB loaders in React `cache()` for the same effect.
- id: nextjs-metadata-inherit-03
  answer: |
    Metadata shallow-merges from parent layouts to child pages, with child values overriding parents. `title.template` in a layout formats child titles (e.g. `"%s | Site"`), with `title.default` for when no child title is set.
- id: nextjs-metadata-files-04
  answer: |
    File conventions: `favicon.ico`, `icon`, `apple-icon`, `opengraph-image`, `twitter-image`; generated files via `sitemap.ts`/`robots.ts` (or `.js`); plus `manifest.ts`/`manifest.json`. These are resolved automatically by Next.js.
- id: nextjs-navigation-link-01
  answer: |
    Use `next/link`'s `<Link>` for client-side navigation; it prefetches in the viewport and avoids a full page reload, preserving client state. A plain `<a>` triggers a full document navigation.
- id: nextjs-navigation-hooks-02
  answer: |
    Hooks come from `next/navigation`. They fail in Server Components because they rely on client router state/hydration; use them only in Client Components.
- id: nextjs-navigation-redirect-03
  answer: |
    `redirect()` navigates to a URL; `notFound()` renders the not-found UI (404). Gotcha: both throw internally, so code after them doesn't run and they must be rethrown if caught in `try/catch`.
- id: nextjs-navigation-action-redirect-04
  answer: |
    Call `redirect('/new-path')` inside the Server Action after the mutation (and revalidation). Watch out: `redirect` throws, so don't swallow it in `try/catch` without rethrowing, and don't put dependent code after it expecting it to run.
