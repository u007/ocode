# nextjs knowledge benchmark — answers WITH final derived skill prepended (run 3 of 3)
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: nextjs-app-router-conventions-01
  answer: |
    Folders define URL segments. `layout` wraps child segments and persists across navigation; `page` makes a route publicly renderable; `loading` provides an instant Suspense fallback; `error` is a client error boundary for the segment; `route` defines an HTTP endpoint (Route Handler). Route groups, dynamic segments, catch-all segments, and parallel/intercepting routes modify URL mapping.
- id: nextjs-app-router-layout-02
  answer: |
    Nested layouts wrap their child segment and persist while navigating among descendants, preserving state and avoiding rerender of unchanged layout levels. `template.tsx` is like `layout.tsx` but creates a new instance on every navigation, resetting state and rerunning effects; use it for per-navigation behavior such as transitions.
- id: nextjs-app-router-error-03
  answer: |
    `error.tsx` must be a Client Component. It catches render errors in its own segment and descendants, including Server Component errors, and exposes `error` and `reset`. It does not catch errors in the same segment's `layout.tsx`, root layout errors, or non-render runtime errors; use `global-error.tsx` for root layout errors.
- id: nextjs-app-router-loading-04
  answer: |
    It automatically wraps the segment's `page` and children in a React Suspense boundary whose fallback is `loading.tsx`. The shell and layouts render immediately while the suspended content streams in.
- id: nextjs-server-components-default-01
  answer: |
    Components are Server Components by default. `"use client"` marks a module as an entry point into the client bundle; everything it imports joins the client bundle too, so it should stay on small leaf components.
- id: nextjs-server-components-hooks-02
  answer: |
    Server Components run on the server, have no client state/effects, and cannot attach browser event handlers or access browser APIs. Move interactive or browser-dependent code into a Client Component marked with `"use client"`, and pass serializable data or children from the Server Component.
- id: nextjs-server-components-props-03
  answer: |
    Props passed from Server to Client Components must be serializable, such as JSON-compatible values, plus Server Actions. React elements/children can also cross the boundary. The idiomatic pattern for keeping server-rendered subtrees inside a client component is to pass them as `children` or props rather than importing server-only components into the client file.
- id: nextjs-data-fetching-rsc-01
  answer: |
    Fetch data directly inside an `async` Server Component, e.g. `const data = await fetch(url).then(r => r.json())`. `getServerSideProps`, `getStaticProps`, and `getInitialProps` do not exist in the App Router; they are replaced by async Server Components.
- id: nextjs-data-fetching-nogssp-02
  answer: |
    Start independent fetches in parallel with `Promise.all`, or initiate fetches where needed and await them as late as possible. Split slow data into separate components wrapped in Suspense so independent sections stream without blocking each other.
- id: nextjs-caching-fetch-default-01
  answer: |
    In Next.js 14, `await fetch(url)` is cached by default. In Next.js 15 and later, `fetch` is not cached by default. On Next.js 15+, opt into caching with `fetch(url, { cache: 'force-cache' })` or `fetch(url, { next: { revalidate: N } })`.
- id: nextjs-caching-layers-02
  answer: |
    Request Memoization deduplicates identical fetch calls within one render pass. Data Cache persists fetch results across requests and supports revalidation. Full Route Cache stores rendered route output. Router Cache caches visited routes on the client.
- id: nextjs-caching-revalidate-03
  answer: |
    `revalidate` marks cached data as stale after a time and revalidates it in the background while serving stale content. Time-based ISR can update cached content after deployment, while fully static content remains unchanged until a new build or explicit revalidation.
- id: nextjs-caching-ondemand-04
  answer: |
    `revalidatePath(path)` invalidates cached data and routes for a path; `revalidateTag(tag)` invalidates fetches tagged with that tag. Call them in Server Actions or Route Handlers after a successful mutation, usually after updating persisted data.
- id: nextjs-caching-segment-config-05
  answer: |
    `export const dynamic` controls whether a route is statically or dynamically rendered (`'auto'`, `'force-dynamic'`, `'force-static'`, `'error'`). `export const revalidate` sets ISR seconds. Set `dynamic = 'force-dynamic'` when the route must render per request, such as when using cookies, headers, or uncached per-request data.
- id: nextjs-rendering-static-dynamic-01
  answer: |
    Next.js statically renders a route by default when it does not use dynamic APIs such as `cookies()`, `headers()`, `params`, or `searchParams`, and its data fetching is cacheable. Using those APIs or uncached dynamic data opts the route into dynamic rendering unless segment config overrides it.
- id: nextjs-rendering-static-params-02
  answer: |
    `generateStaticParams` returns the param values to pre-render for a dynamic route at build time. The Pages Router equivalent is `getStaticPaths`.
- id: nextjs-rendering-dynamic-apis-03
  answer: |
    In Next.js 15+, `cookies()`, `headers()`, `params`, and `searchParams` are asynchronous and must be awaited because request data is resolved asynchronously. Reading them opts the route into dynamic, per-request rendering.
- id: nextjs-server-actions-useserver-01
  answer: |
    `"use server"` marks an async function or module as a Server Action that executes on the server and can be invoked from client code. Unlike `"use client"`, which enters the client bundle, it keeps execution server-side and exposes a callable endpoint.
- id: nextjs-server-actions-mutation-02
  answer: |
    Define an async function with `"use server"`, bind it to a form's `action`, write to the database inside it, then call `revalidatePath`/`revalidateTag` and optionally `redirect`. The form works without JavaScript; client components can use pending state via `useFormStatus`.
- id: nextjs-server-actions-security-03
  answer: |
    A Server Action is a public HTTP endpoint, not a truly local call, so clients can invoke it with arbitrary input. Every action must validate and sanitize input, authenticate the user, and authorize the requested operation.
- id: nextjs-route-handlers-basics-01
  answer: |
    A `route.ts` file exports HTTP method functions such as `GET` and `POST` and handles requests with Web `Request`/`Response` objects. It replaces Pages Router `pages/api` routes in the App Router.
- id: nextjs-route-handlers-caching-02
  answer: |
    In Next.js 14 and earlier, `GET` Route Handlers are cached by default when static; in Next.js 15 and later, they are not cached by default. Opt into caching with `export const dynamic = 'force-static'` (and avoid dynamic APIs) or use `revalidate`.
- id: nextjs-route-handlers-methods-03
  answer: |
    Read the body with `await request.json()`, `request.formData()`, or `request.text()`. Read query params from `request.nextUrl.searchParams` or `new URL(request.url).searchParams`. Read dynamic route params from the handler's second argument, `context.params`, awaiting it in Next.js 15+.
- id: nextjs-streaming-ssr-01
  answer: |
    Streaming SSR sends the HTML response in chunks as parts of the tree finish rendering instead of waiting for the whole page. This improves time to first byte and lets users see and interact with available content sooner.
- id: nextjs-streaming-suspense-02
  answer: |
    Wrap the slow section in its own `<Suspense fallback={...}>` boundary and fetch inside that component. The page shell renders immediately while the slow section streams in when ready.
- id: nextjs-streaming-boundary-03
  answer: |
    `loading.tsx` creates an automatic route-level Suspense boundary around the whole segment. A manual `<Suspense>` boundary is more granular and can stream individual components or sections within the page.
- id: nextjs-metadata-static-01
  answer: |
    Export a `metadata` object or `generateMetadata` function from a Server Component `layout.tsx` or `page.tsx`. Next.js resolves it on the server and injects the resulting tags into `<head>`. Viewport settings belong in a separate `viewport` export.
- id: nextjs-metadata-dynamic-02
  answer: |
    Use `generateMetadata`, an async function that can await route params and fetch data to return metadata. Identical fetch calls are deduplicated within a render pass; for non-fetch loaders, wrap them in React `cache()`.
- id: nextjs-metadata-inherit-03
  answer: |
    Metadata merges from parent to child, with child fields overriding parent fields. `title.template` in a parent formats child titles, commonly as `"%s | Site Name"`.
- id: nextjs-metadata-files-04
  answer: |
    Next.js supports special metadata files in the app directory, including `favicon.ico`, `icon`, `apple-icon`, `opengraph-image`, `twitter-image`, `sitemap`, `robots`, and `manifest`. Some can be static files or code files exporting generated content.
- id: nextjs-navigation-link-01
  answer: |
    Use `Link` from `next/link`. It performs client-side navigation, prefetches linked routes in the viewport, and avoids a full page reload; a plain `<a>` triggers a full document navigation.
- id: nextjs-navigation-hooks-02
  answer: |
    App Router hooks come from `next/navigation`. They rely on client routing context and state, so they cannot run in Server Components; use them in Client Components.
- id: nextjs-navigation-redirect-03
  answer: |
    `redirect()` sends the user to another route; `notFound()` renders the nearest `not-found` UI. Both work by throwing internally, so code after them does not run and they should be rethrown if caught in a try/catch.
- id: nextjs-navigation-action-redirect-04
  answer: |
    Call `redirect()` from `next/navigation` inside the Server Action after the mutation succeeds. Because it throws internally, do not swallow it in try/catch; revalidate before redirecting if cached data changed.
