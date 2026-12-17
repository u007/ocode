# nextjs knowledge benchmark — answers WITH derived skill prepended
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: nextjs-app-router-conventions-01
  answer: |
    `layout` wraps child segments and persists across navigation; `page` makes a route publicly reachable; `loading` provides an instant Suspense fallback while the segment loads; `error` is a Client Component error boundary for the segment and its descendants; `route` defines an HTTP endpoint (Route Handler) instead of UI. Folders map to URL path segments, with dynamic segments via `[param]`, catch-all `[...param]`, optional `[[...param]]`, route groups `(group)` that do not affect the URL, and parallel slots `@slot`.
- id: nextjs-app-router-layout-02
  answer: |
    Nested layouts compose: a parent layout wraps its child layout/page, and unchanged parent layouts do not remount during navigation, preserving their state. `template.tsx` is like a layout but creates a new instance and remounts on every navigation, so its state and effects reset; use it when per-navigation remounting is desired.
- id: nextjs-app-router-error-03
  answer: |
    `error.tsx` must be a Client Component (`"use client"`) and default-export a component receiving `error` and `reset`. It catches render errors in that segment's page and descendants, but not errors in the same segment's `layout.tsx`, the root layout, or errors thrown in event handlers outside rendering; use `global-error.tsx` for root-layout errors.
- id: nextjs-app-router-loading-04
  answer: |
    Adding `loading.tsx` makes Next.js wrap the segment's page and children in a Suspense boundary using that file as the fallback, so the shell can render immediately while the slower segment streams in.
- id: nextjs-server-components-default-01
  answer: |
    Components are Server Components by default. `"use client"` marks a module entry point into the client bundle; everything imported by that module also becomes client code, so keep it on small leaf components.
- id: nextjs-server-components-hooks-02
  answer: |
    Server Components run on the server, so they have no React client lifecycle, no hydration, and no browser APIs; `useState`/`useEffect`, event handlers like `onClick`, and `window` are client-only. Move interactive or browser-dependent code into a Client Component marked `"use client"`, and pass server data down as props.
- id: nextjs-server-components-props-03
  answer: |
    A Server Component can pass serializable props to a Client Component, including plain JSON-like values and Server Actions. To keep a server-rendered subtree inside a client component, pass it as `children` or another slot prop rather than recreating it on the client.
- id: nextjs-data-fetching-rsc-01
  answer: |
    Fetch data directly in an async Server Component, for example with `await fetch(...)` or a database/ORM call in the component body. `getServerSideProps`, `getStaticProps`, and `getInitialProps` do not exist in the App Router; they are Pages Router only.
- id: nextjs-data-fetching-nogssp-02
  answer: |
    Start independent requests concurrently: call the fetches before awaiting them, use `Promise.all`, or split each source into its own component wrapped in `<Suspense>` so they resolve in parallel instead of sequentially.
- id: nextjs-caching-fetch-default-01
  answer: |
    In Next.js 14, `await fetch(url)` in a Server Component is cached by default. In Next.js 15 and later, `fetch` is not cached by default; opt in with `fetch(url, { cache: 'force-cache' })` or `fetch(url, { next: { revalidate: N } })`.
- id: nextjs-caching-layers-02
  answer: |
    The App Router caching layers are request memoization (dedupes fetch calls during one render), the Data Cache (persists fetch results across requests/deployments), the Full Route Cache (cached rendered route output for static routes), and the Router Cache (client-side cache of visited route segments).
- id: nextjs-caching-revalidate-03
  answer: |
    `revalidate` marks cached data as stale and allows regeneration after the specified time, serving stale content while refreshing in the background. Time-based revalidation (ISR) can update cached pages after deployment, whereas fully static content does not revalidate unless rebuilt or invalidated.
- id: nextjs-caching-ondemand-04
  answer: |
    Use `revalidatePath(path)` to invalidate cached data for a route path and `revalidateTag(tag)` to invalidate fetches tagged with that tag. Call them on the server, typically in a Server Action or Route Handler after a mutation; `revalidateTag` requires the original fetch to use `next: { tags: [...] }`.
- id: nextjs-caching-segment-config-05
  answer: |
    `export const dynamic` controls whether a segment is static or dynamic (`'auto'`, `'force-dynamic'`, `'error'`, `'force-static'`), and `export const revalidate` sets the ISR interval in seconds or `false`. Set `dynamic = 'force-dynamic'` when the route must always render on request, such as when using cookies, headers, or uncached request-specific data.
- id: nextjs-rendering-static-dynamic-01
  answer: |
    Next.js tries to statically render a route at build time. It becomes dynamic if the code uses dynamic APIs such as `cookies()`, `headers()`, `searchParams`, or uncached/no-store fetches, or if it is forced dynamic via segment config; otherwise it can be served from the Full Route Cache.
- id: nextjs-rendering-static-params-02
  answer: |
    `generateStaticParams` returns the param values for a dynamic segment so Next.js can prerender those paths at build time. The Pages Router equivalent is `getStaticPaths` together with `getStaticProps`.
- id: nextjs-rendering-dynamic-apis-03
  answer: |
    In Next.js 15+, `cookies()`, `headers()`, `params`, and `searchParams` are asynchronous and must be awaited. Reading them opts the route into dynamic rendering because their values are request-specific, so the route cannot be fully statically generated.
- id: nextjs-server-actions-useserver-01
  answer: |
    `"use server"` marks a function or module as a Server Action that runs on the server and can be invoked from client code, creating a server endpoint behind the scenes. `"use client"` instead marks client-bundle code that runs in the browser.
- id: nextjs-server-actions-mutation-02
  answer: |
    Define an async function with `"use server"`, pass it to a form's `action`, validate and write the data on the server, then call `revalidatePath`/`revalidateTag` (or `redirect`) to update the UI. Client components can use `useFormStatus` or `useActionState` to show pending state and action results.
- id: nextjs-server-actions-security-03
  answer: |
    A Server Action is a public HTTP endpoint, not a truly local call, so clients can invoke it with arbitrary arguments. Every action must independently validate input, authenticate the user, and authorize the operation; never trust client-supplied data or assume callers are legitimate.
- id: nextjs-route-handlers-basics-01
  answer: |
    A Route Handler is an `app/.../route.ts` file exporting HTTP method functions such as `GET` or `POST` that return a `Response`/`NextResponse`. It replaces the Pages Router's `pages/api` routes.
- id: nextjs-route-handlers-caching-02
  answer: |
    As of Next.js 14, `GET` Route Handlers are not cached by default; earlier versions could cache static GET handlers. To opt into caching, export `dynamic = 'force-static'` and/or set `revalidate`, and avoid dynamic request APIs.
- id: nextjs-route-handlers-methods-03
  answer: |
    Read the body with `await request.json()`, `formData()`, or `text()`; read query params from `new URL(request.url).searchParams` or `request.nextUrl.searchParams`; read dynamic params from the second handler argument `{ params }`, awaiting it in Next.js 15+.
- id: nextjs-streaming-ssr-01
  answer: |
    Streaming SSR sends the HTML response in chunks as parts of the tree resolve, allowing the browser to paint the shell sooner. It improves time-to-first-byte and perceived performance by not waiting for all data before sending anything.
- id: nextjs-streaming-suspense-02
  answer: |
    Wrap the slow section in `<Suspense fallback={...}>` (or use a `loading.tsx`) so the fast shell renders immediately and the slow data streams in later without blocking the whole page.
- id: nextjs-streaming-boundary-03
  answer: |
    `loading.tsx` creates a framework-managed Suspense boundary at the segment level for the page and its children. A manual `<Suspense>` boundary gives finer-grained control, allowing multiple independent fallbacks and partial streaming within a page.
- id: nextjs-metadata-static-01
  answer: |
    In a Server Component, export a `metadata` object from `page.tsx` or `layout.tsx`; Next.js resolves it on the server and injects the corresponding `<head>` tags. It cannot be exported from a Client Component.
- id: nextjs-metadata-dynamic-02
  answer: |
    Export an async `generateMetadata({ params, searchParams })` function from a Server Component; it can fetch data and return a `Metadata` object for the route.
- id: nextjs-metadata-inherit-03
  answer: |
    Metadata merges from the root layout down to the page, with child values overriding parent values. `title.template` in a layout formats descendant titles, such as `"%s | Site"`, while `title.absolute` bypasses the template.
- id: nextjs-metadata-files-04
  answer: |
    Next.js supports file-based metadata conventions such as `favicon.ico`, `icon.*`, `apple-icon.*`, `opengraph-image.*`, `twitter-image.*`, plus `sitemap.ts`/`sitemap.xml` and `robots.ts`/`robots.txt`; these are resolved automatically and can also be generated programmatically.
- id: nextjs-navigation-link-01
  answer: |
    Use `Link` from `next/link` for client-side navigation between App Router routes; it prefetches linked routes in the viewport and avoids a full page reload, unlike a plain `<a>`.
- id: nextjs-navigation-hooks-02
  answer: |
    App Router navigation hooks come from `next/navigation`. `useRouter`, `usePathname`, and `useSearchParams` are client hooks, so they fail in Server Components because Server Components cannot use React hooks or browser router state.
- id: nextjs-navigation-redirect-03
  answer: |
    `redirect(path)` sends the user to another route and `notFound()` renders the nearest not-found boundary with a 404. Both work by throwing internally, so code after them does not run and they must be rethrown if caught in a try/catch.
- id: nextjs-navigation-action-redirect-04
  answer: |
    After a successful Server Action, call `redirect('/new-path')` from `next/navigation`. Because `redirect` throws internally, place it after the mutation and revalidation, not inside a catch block unless you rethrow; also ensure cached data is revalidated before redirecting.
