# nextjs knowledge benchmark — answers WITH final derived skill prepended (run 2 of 3)
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: nextjs-app-router-conventions-01
  answer: |
    In the App Router, `app/` maps folders to URL segments. `layout.tsx` wraps nested routes and persists across navigation, `page.tsx` makes a segment publicly reachable, `loading.tsx` provides an instant Suspense fallback, `error.tsx` defines an error boundary, and `route.ts` defines an HTTP Route Handler. Route groups `(group)`, dynamic segments `[slug]`, catch-all `[...slug]`, and optional `[[...slug]]` affect routing; folders prefixed with `_` are private.
- id: nextjs-app-router-layout-02
  answer: |
    Nested layouts compose from root to leaf, and a parent layout stays mounted while navigating within its subtree, preserving its state. `template.tsx` is like a layout but creates a new instance on every navigation, so state and effects reset; use it when remounting is desired.
- id: nextjs-app-router-error-03
  answer: |
    `error.tsx` must be a Client Component (`"use client"`) and export a default component receiving `error` and `reset`. It catches runtime errors in its segment's page and descendants during rendering, but not errors in the same segment's layout, the root layout, or errors thrown in event handlers.
- id: nextjs-app-router-loading-04
  answer: |
    Adding `loading.tsx` wraps the segment's page and children in a Suspense boundary whose fallback is the loading UI. Next.js streams that fallback immediately while the segment renders, so navigation feels instant.
- id: nextjs-server-components-default-01
  answer: |
    Components in the App Router are Server Components by default. `"use client"` marks an entry point into the client bundle, and the whole module plus its imports join that bundle; it is not a per-component flag.
- id: nextjs-server-components-hooks-02
  answer: |
    Server Components run only on the server, so they have no component state, effects, event handlers, or browser globals such as `window`. Move interactivity into a Client Component marked with `"use client"`, and pass server data down as props.
- id: nextjs-server-components-props-03
  answer: |
    A Server Component can pass serializable values and React elements/nodes into a Client Component; functions are not serializable except Server Actions. The idiomatic way to keep server-rendered content inside a client component is composition: pass it as `children` or another React node prop.
- id: nextjs-data-fetching-rsc-01
  answer: |
    Fetch data directly inside an `async` Server Component with `await fetch(...)` or by calling an ORM/database. `getServerSideProps`, `getStaticProps`, and `getInitialProps` do not exist in the App Router; they are Pages Router only and are replaced by async Server Components.
- id: nextjs-data-fetching-nogssp-02
  answer: |
    Start independent requests together with `Promise.all`, or split them into separate async components wrapped in their own Suspense boundaries so they stream independently instead of awaiting one after another.
- id: nextjs-caching-fetch-default-01
  answer: |
    In Next.js 14, `await fetch(url)` in a Server Component is cached by default. In Next.js 15 and later, `fetch` is not cached by default; opt in with `fetch(url, { cache: 'force-cache' })` or `fetch(url, { next: { revalidate: N } })`.
- id: nextjs-caching-layers-02
  answer: |
    The App Router caching layers are Request Memoization (dedupes identical fetches during one render), the Data Cache (persists fetch results across requests), the Full Route Cache (stores rendered route output for static routes), and the Router Cache (client-side cache of visited/prefetched routes).
- id: nextjs-caching-revalidate-03
  answer: |
    `revalidate` controls how long cached data or a route may be served before Next.js regenerates it in the background. Time-based revalidation serves stale content while regenerating, whereas fully static content is not regenerated until a rebuild or explicit revalidation.
- id: nextjs-caching-ondemand-04
  answer: |
    `revalidatePath(path)` invalidates cached output for a route, and `revalidateTag(tag)` invalidates fetches tagged with that tag via `next.tags`. Call them on the server, such as inside a Server Action or Route Handler, after a mutation.
- id: nextjs-caching-segment-config-05
  answer: |
    `export const dynamic` controls rendering behavior (`'auto'`, `'force-dynamic'`, `'force-static'`, or `'error'`), and `export const revalidate` sets the route's revalidation interval in seconds. Set `dynamic = 'force-dynamic'` when a route must render per request, such as when it reads cookies, headers, or uncached data.
- id: nextjs-rendering-static-dynamic-01
  answer: |
    Next.js renders a route statically when it does not use dynamic APIs or uncached dynamic data; using `cookies()`, `headers()`, `searchParams`, `no-store` fetches, or `force-dynamic` opts it into dynamic rendering. Route segment config can also force either mode.
- id: nextjs-rendering-static-params-02
  answer: |
    `generateStaticParams` returns the param values to prerender for a dynamic route at build time. The Pages Router equivalent is `getStaticPaths`.
- id: nextjs-rendering-dynamic-apis-03
  answer: |
    In Next.js 15+, `cookies()`, `headers()`, `params`, and `searchParams` are async and must be awaited. Reading `cookies()` or `headers()` forces the route to render dynamically per request, while `searchParams` usage also opts the route out of static rendering.
- id: nextjs-server-actions-useserver-01
  answer: |
    `"use server"` marks functions as Server Actions that execute on the server and are callable from client code. Unlike `"use client"`, which marks a client bundle entry point, it marks server-side RPC endpoints rather than client-rendered UI.
- id: nextjs-server-actions-mutation-02
  answer: |
    Define an `async` function with `"use server"`, pass it to a form's `action` or call it from an event handler, validate and authorize the input, mutate the database, then call `revalidatePath`/`revalidateTag` and optionally `redirect`. The form works progressively without client JavaScript.
- id: nextjs-server-actions-security-03
  answer: |
    A Server Action is ultimately an HTTP endpoint, so clients can call it with arbitrary data. Every action must validate and sanitize input and perform authentication and authorization checks, just like a public API route.
- id: nextjs-route-handlers-basics-01
  answer: |
    A `route.ts` file exports functions named after HTTP methods, such as `GET` or `POST`, to handle requests for that route segment. It replaces the Pages Router's `pages/api` routes.
- id: nextjs-route-handlers-caching-02
  answer: |
    In Next.js 14, a `GET` Route Handler is cached by default unless it uses dynamic APIs or uncached data. In Next.js 15 and later, `GET` handlers are not cached by default; opt in with `export const dynamic = 'force-static'` and/or fetch cache options.
- id: nextjs-route-handlers-methods-03
  answer: |
    Export named method functions such as `GET(request, { params })`. Read JSON/form/text bodies from `request`, query params from `new URL(request.url).searchParams`, and dynamic params from the context object's `params`, awaiting it in Next.js 15+.
- id: nextjs-streaming-ssr-01
  answer: |
    Streaming SSR sends the page HTML in chunks as Server Components resolve, using Suspense boundaries. It improves time to first byte and lets the browser render progressively instead of waiting for the whole page.
- id: nextjs-streaming-suspense-02
  answer: |
    Wrap the slow section in `<Suspense fallback={...}>` around an async component, so the fast parts render immediately while the slow data streams in later.
- id: nextjs-streaming-boundary-03
  answer: |
    `loading.tsx` automatically creates a Suspense boundary around the entire route segment. A manual `<Suspense>` boundary gives finer control over placement and enables multiple independent streaming sections with separate fallbacks.
- id: nextjs-metadata-static-01
  answer: |
    Export a `metadata` object from a Server Component in `page.tsx` or `layout.tsx`; Next.js merges it into the document head. It cannot be exported from a Client Component.
- id: nextjs-metadata-dynamic-02
  answer: |
    Use an async `generateMetadata` function in a Server Component when title or tags depend on params or fetched data. Fetching the same data in `generateMetadata` and the page is deduplicated within the render pass for `fetch`; for ORM/database calls, wrap the loader in React `cache()`.
- id: nextjs-metadata-inherit-03
  answer: |
    Metadata composes from root layout to leaf page, with deeper values overriding or extending ancestors. A layout's `title.template`, such as `"%s | Site"`, formats titles produced by descendant pages.
- id: nextjs-metadata-files-04
  answer: |
    Besides `metadata`, Next.js supports special metadata files such as `favicon.ico`, `icon`, `apple-icon`, `opengraph-image`, `twitter-image`, `sitemap.ts`/`sitemap.js`, `robots.ts`/`robots.js`, and `manifest`. They generate the corresponding tags or files automatically.
- id: nextjs-navigation-link-01
  answer: |
    Use `next/link`'s `<Link href="...">` for client-side navigation with prefetching and no full page reload; a plain `<a>` triggers a full browser navigation.
- id: nextjs-navigation-hooks-02
  answer: |
    The App Router navigation hooks come from `next/navigation`. `useRouter`, `usePathname`, and `useSearchParams` are Client Component hooks, so they cannot run in Server Components, which have no client router context.
- id: nextjs-navigation-redirect-03
  answer: |
    `redirect(path)` short-circuits to another route, and `notFound()` triggers the nearest `not-found` UI with a 404. Both work by throwing internally, so code after them does not run and they should not be caught in `try/catch`.
- id: nextjs-navigation-action-redirect-04
  answer: |
    In a Server Action, call `redirect('/new-path')` after mutating and revalidating. Watch out that `redirect` throws and must not be caught; place it after `revalidatePath`/`revalidateTag` and avoid wrapping it in `try/catch`.
