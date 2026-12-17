# nextjs knowledge benchmark — answers
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: nextjs-app-router-conventions-01
  answer: |
    `layout` provides shared UI wrapping a segment and its children; `page` makes a route publicly accessible and renders its unique UI; `loading` shows fallback UI while the segment loads; `error` is a client-side error boundary for the segment subtree; `route` defines an API endpoint instead of a page. Folders under `app` map to URL path segments, with route groups `(name)` not affecting URLs and `[param]` creating dynamic segments.
- id: nextjs-app-router-layout-02
  answer: |
    Nested layouts compose from root to leaf. Parent layouts persist and keep state across child-route navigations; only the changed child segments rerender or remount. `template.tsx` is like `layout.tsx` but creates a fresh instance on every navigation, so state and effects reset; use it for per-navigation behavior such as analytics or enter/exit animations.
- id: nextjs-app-router-error-03
  answer: |
    `error.tsx` must be a Client Component (`"use client"`) and export a default component receiving `error` and `reset`. It catches render-time errors in its segment and descendant segments. It does not catch errors in its own segment's `layout.tsx`, root layout errors, event-handler errors, or errors outside React rendering.
- id: nextjs-app-router-loading-04
  answer: |
    `loading.tsx` automatically wraps the segment's page and nested children in a Suspense boundary whose fallback is the loading UI. Next.js can immediately stream that fallback while the server renders the real content, improving perceived load time.
- id: nextjs-server-components-default-01
  answer: |
    Components are Server Components by default in the App Router. `"use client"` marks a Client Component boundary, opting that module into the client bundle and enabling hooks, event handlers, and browser APIs.
- id: nextjs-server-components-hooks-02
  answer: |
    Server Components execute only on the server, so they have no React client lifecycle, DOM, or browser APIs. Move interactive or browser-dependent code into a separate Client Component marked `"use client"`, and pass server-fetched data into it as props.
- id: nextjs-server-components-props-03
  answer: |
    A Server Component can pass serializable props to a Client Component, including primitives, arrays, plain objects, React elements/JSX, and Server Actions. To keep a server-rendered subtree inside a client component, pass it as `children` or another slot prop so the server renders it and the client receives the rendered output.
- id: nextjs-data-fetching-rsc-01
  answer: |
    Fetch data directly in async Server Components using `fetch`, a database client, or an ORM. `getServerSideProps` and `getStaticProps` are replaced by this component-level data fetching plus caching and revalidation controls such as `fetch` cache options, `generateStaticParams`, and segment config.
- id: nextjs-data-fetching-nogssp-02
  answer: |
    Start independent fetches in parallel with `Promise.all`, or kick off promises and await them later. Also use Suspense boundaries to stream slow sections independently, and use `cache()` to deduplicate identical requests within a render.
- id: nextjs-caching-fetch-default-01
  answer: |
    In Next.js 14 and earlier, `await fetch(url)` in a Server Component is cached by default (`force-cache`), subject to dynamic rendering signals. In Next.js 15 and later, fetch requests are not cached by default.
- id: nextjs-caching-layers-02
  answer: |
    The App Router caching layers are Request Memoization (deduplicates identical requests during one render), the Data Cache (persistent cached fetch results across requests), the Full Route Cache (statically rendered HTML and RSC payload), and the Router Cache (client-side cache of RSC payloads during navigation).
- id: nextjs-caching-revalidate-03
  answer: |
    `revalidate` marks cached data or a route as stale after an interval and regenerates it, with ISR serving stale content while refreshing in the background. Fully static content is fixed at build time and does not refresh unless rebuilt or explicitly revalidated.
- id: nextjs-caching-ondemand-04
  answer: |
    `revalidatePath(path)` invalidates cached data and pages for a path; `revalidateTag(tag)` invalidates fetches tagged with that tag. Call them on the server, typically from Server Actions or Route Handlers, after a mutation so subsequent requests see fresh data.
- id: nextjs-caching-segment-config-05
  answer: |
    `export const dynamic` controls rendering mode (`auto`, `force-dynamic`, `force-static`, `error`); `export const revalidate` sets the revalidation interval for the segment. Set `dynamic = 'force-dynamic'` when a route must always render on the server, such as user-specific or request-dependent pages.
- id: nextjs-rendering-static-dynamic-01
  answer: |
    Next.js statically renders a route when it has no dynamic signals, such as dynamic APIs, uncached fetches, or `force-dynamic`. Reading cookies, headers, searchParams, or non-generated dynamic params, or using uncached data, opts the route into dynamic rendering.
- id: nextjs-rendering-static-params-02
  answer: |
    `generateStaticParams` returns the parameter values to pre-render for a dynamic route at build time. Its Pages Router equivalent is `getStaticPaths` used with `getStaticProps`.
- id: nextjs-rendering-dynamic-apis-03
  answer: |
    In Next.js 15+, `cookies()`, `headers()`, `params`, and `searchParams` are async APIs. Awaiting them accesses request-specific values; reading cookies or headers, or using non-generated params/searchParams, opts the route out of static prerendering.
- id: nextjs-server-actions-useserver-01
  answer: |
    `"use server"` marks an async function, or all exports in a module, as a Server Action that runs on the server and can be called from the client. Unlike `"use client"`, it does not create a client bundle boundary; it defines a server-side RPC endpoint.
- id: nextjs-server-actions-mutation-02
  answer: |
    Define an async function with `"use server"`, pass it to a form's `action`, validate and sanitize input, mutate data, then call `revalidatePath`/`revalidateTag` or `redirect`. Use `useActionState` or `useFormStatus` in a Client Component to show pending state and errors; the form works without JavaScript via progressive enhancement.
- id: nextjs-server-actions-security-03
  answer: |
    Server Actions are public HTTP endpoints, not truly local calls, so clients can invoke them directly with crafted payloads. Every action must authenticate the user, authorize the operation, validate and sanitize all input, and enforce ownership or permissions before mutating data.
- id: nextjs-route-handlers-basics-01
  answer: |
    A Route Handler is a `route.ts` file exporting HTTP method functions such as `GET` or `POST` for a route segment. It replaces the Pages Router's `pages/api` routes and runs on the server or Edge runtime, returning `Response` or `NextResponse`.
- id: nextjs-route-handlers-caching-02
  answer: |
    In Next.js 14 and earlier, a `GET` Route Handler is cached by default. In Next.js 15 and later, `GET` Route Handlers are not cached by default. To opt into caching, avoid dynamic APIs and set `export const dynamic = 'force-static'` and/or `export const revalidate`.
- id: nextjs-route-handlers-methods-03
  answer: |
    Read the request body with `await request.json()`, `request.text()`, or `request.formData()`; read query params from `request.nextUrl.searchParams`; read dynamic params from the second handler argument `{ params }`, awaiting `params` in Next.js 15+.
- id: nextjs-streaming-ssr-01
  answer: |
    Streaming SSR sends the HTML response in chunks as components and data resolve, using Suspense boundaries. It improves time to first byte and first contentful paint by not waiting for the entire page or all data before sending markup.
- id: nextjs-streaming-suspense-02
  answer: |
    Wrap the slow component in a `<Suspense>` boundary with a fallback. The fast page shell streams immediately, while the slow section streams in later when its data resolves.
- id: nextjs-streaming-boundary-03
  answer: |
    `loading.tsx` creates an automatic Suspense boundary around the whole route segment and its children. A manually placed `<Suspense>` gives granular control, allowing multiple independent fallbacks and streaming within a single page.
- id: nextjs-metadata-static-01
  answer: |
    Export a `metadata` object from a `page.tsx` or `layout.tsx`. Next.js uses it to generate `<head>` tags such as title, description, Open Graph, and viewport settings for that route.
- id: nextjs-metadata-dynamic-02
  answer: |
    Export an async `generateMetadata({ params, searchParams })` function from the page or layout. It can fetch data and return a metadata object; Next.js coordinates it with the page render and deduplicates shared fetches.
- id: nextjs-metadata-inherit-03
  answer: |
    Metadata merges from the root layout down to the page, with deeper values overriding or extending ancestors. `title.template` in a parent, such as `"%s | Site"`, formats child page titles while `title.default` provides a fallback.
- id: nextjs-metadata-files-04
  answer: |
    Next.js supports file-based metadata conventions including `favicon.ico`, `icon`, `apple-icon`, `opengraph-image`, `twitter-image`, `sitemap.ts` or `sitemap.xml`, `robots.ts` or `robots.txt`, and `manifest`. These files are automatically served and referenced in the document head.
- id: nextjs-navigation-link-01
  answer: |
    Use `Link` from `next/link`. It performs client-side navigation without a full page reload, prefetches linked routes, and preserves client state; a plain `<a>` triggers a full document navigation.
- id: nextjs-navigation-hooks-02
  answer: |
    The App Router hooks come from `next/navigation`. `useRouter`, `usePathname`, and `useSearchParams` are client-only because they depend on browser/router state, so they cannot be called in Server Components; move the code into a Client Component.
- id: nextjs-navigation-redirect-03
  answer: |
    `redirect(path)` navigates to another route; `notFound()` renders the nearest not-found UI with a 404 response. Both work by throwing internal errors, so code after them does not run and they should not be swallowed by a generic `try/catch`.
- id: nextjs-navigation-action-redirect-04
  answer: |
    Call `redirect()` from `next/navigation` inside the Server Action after the mutation succeeds. Revalidate affected paths before redirecting, and avoid placing `redirect()` inside a `try` block unless you rethrow it, because it throws internally.
