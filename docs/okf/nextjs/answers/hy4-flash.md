- id: nextjs-app-router-conventions-01
  answer: |-
    In the App Router (app/ directory), special files define UI for a route segment:
    - layout.tsx: shared persistent UI wrapper for the segment and its children. Accepts `children`; root layout must render <html> and <body>. Does not remount on navigation.
    - page.tsx: the unique, publicly accessible UI for a route; the leaf that makes the folder a routable endpoint.
    - loading.tsx: fallback UI the framework wraps around the segment's page in a Suspense boundary while it loads.
    - error.tsx: client-side React error boundary UI for the segment, receiving { error, reset }.
    - route.ts: custom HTTP request handler (GET, POST, etc.) using Web Request/Response APIs; cannot coexist with page.tsx in the same segment.
    Folders map to URL path segments: app/page.tsx -> /, app/blog/page.tsx -> /blog, app/blog/[slug]/page.tsx -> /blog/hello. Brackets mark dynamic ([id]), catch-all ([...slug]), or optional catch-all ([[...slug]]) segments. Route groups (folder) organize files without changing the URL; private folders (_folder) are excluded from routing; @folder defines parallel route slots.
- id: nextjs-app-router-layout-02
  answer: |-
    Nested layouts compose through the `children` prop: the root layout wraps child segment layouts, which wrap the page. On client-side navigation between sibling/child routes, layouts already rendered are NOT unmounted or re-rendered — their React state, DOM nodes, and effects persist. Only the part below the changed segment swaps. Layouts are Server Components by default, receive `params` and `children` (not `searchParams`), and can fetch data.
    template.tsx sits between a layout and its page, but React creates a fresh instance on every navigation: state resets, effects re-run, and the subtree remounts. Use template.tsx for enter/exit animations, resetting state per route, or re-running effects on navigation; use layout.tsx when state must persist.
- id: nextjs-app-router-error-03
  answer: |-
    error.tsx must be a Client Component ("use client" at the top) and default-export a component receiving { error, reset } (reset() tries to re-render the segment). Next.js wraps the segment's page and its nested children in a React Error Boundary using it. In production, server error messages are sanitized; use error.digest for log lookup.
    It catches render-time errors thrown in that segment's page and in nested child segments. It does NOT catch errors thrown in the layout of the same segment or in any ancestor layout — those require an error.tsx higher up or global-error.tsx at the root (which must render <html> and <body>). It also does not catch errors in Route Handlers or errors thrown in event handlers, timers, or async callbacks; catch those explicitly in your own code.
- id: nextjs-app-router-loading-04
  answer: |-
    Adding loading.tsx to a segment makes Next.js automatically wrap that segment's page.tsx (and its children, not the segment's own layout.tsx) in a React <Suspense> boundary with loading.tsx as the fallback. During server rendering, the layout and loading UI stream to the browser immediately while the page's async work resolves; the resolved HTML plus an inline script then stream in to replace the fallback. During client-side navigation, Next.js shows the loading UI while the target route's RSC payload is pending. This gives instant feedback and progressive streaming without blocking the whole shell on slow data.
- id: nextjs-server-components-default-01
  answer: |-
    In the App Router, every component is a Server Component by default. Server Components run only on the server, are rendered into the RSC payload/HTML, and ship zero JavaScript to the browser.
    "use client" at the top of a file declares the module as a Client Component boundary. That module and everything imported into it become part of the client bundle; those components still pre-render to HTML on the server for the initial load but then hydrate in the browser and can use state, effects, event handlers, and browser APIs. It is a boundary marker, not "render only on the client".
- id: nextjs-server-components-hooks-02
  answer: |-
    Server Components never execute in the browser: there is no client React runtime, no hydration, no DOM, no event system, and no component state/lifecycle. Because functions and browser globals cannot exist in the server-only RSC tree, useState/useEffect, onClick handlers, and window/document are unavailable.
    Fix: move the interactive leaf into its own file with "use client" at the top, and import it from the Server Component. Keep the parent and all non-interactive markup/data fetching as Server Components, passing only serializable props (or Server Actions for callbacks) into the client leaf.
- id: nextjs-server-components-props-03
  answer: |-
    Props passed from a Server Component to a Client Component must be serializable by React's Flight/RSC protocol: primitives, plain objects and arrays, Date, Map, Set, typed arrays, FormData, Promises, React elements/JSX, Server Action references, and Client Component references. Functions (except Server Actions), class instances, DOM nodes, and arbitrary closures cannot cross the boundary.
    To keep a server-rendered subtree inside a Client Component, use composition: pass the server-rendered JSX as `children` (or a named slot prop) from a Server Component, e.g. <ClientShell><ServerList /></ClientShell>. ClientShell renders {children} and never imports the server component, so that subtree stays on the server and out of the client bundle.
- id: nextjs-data-fetching-rsc-01
  answer: |-
    Fetch data directly inside async Server Components with async/await — using Next.js's extended fetch(url, { next: { revalidate, tags }, cache }) or a server-only DB/ORM client — and pass the results down as props. Route Handlers and Server Actions can also fetch/mutate data.
    getServerSideProps and getStaticProps are Pages Router APIs and do not exist in the App Router. They are replaced by async Server Components combined with: caching and revalidation (fetch cache options, `export const revalidate`, `export const dynamic`, unstable_noStore/connection), generateStaticParams for pre-rendering dynamic routes, cookies()/headers() for request-time data, and Suspense for streaming. Auth/session checks happen inside the component or a server helper.
- id: nextjs-data-fetching-nogssp-02
  answer: |-
    Initiate all independent requests before awaiting any of them, so they run concurrently:
    const [posts, user, stats] = await Promise.all([getPosts(), getUser(), getStats()]);
    Alternatively start each promise first (`const p = getPosts(); const q = getUser();`) and await them later where needed. Sequential `await getPosts(); await getUser();` creates a waterfall. Also avoid splitting each fetch into its own nested async component that blocks its parent on every fetch; use React `cache()` to dedupe shared requests across generateMetadata and the page.
- id: nextjs-caching-fetch-default-01
  answer: |-
    Version-specific: in Next.js 14, `await fetch(url)` in a Server Component is cached by default (`cache: 'force-cache'`, cached indefinitely); opt out with `{ cache: 'no-store' }` or `{ next: { revalidate: 0 } }`.
    In Next.js 15, the default changed to uncached (`no-store`): `await fetch(url)` is NOT cached by default and runs on every request. Opt into caching explicitly with `{ cache: 'force-cache' }`, `{ next: { revalidate: 60 } }`, or `{ next: { tags: ['...'] } }` (or set `export const dynamic = 'force-static'` for the segment).
- id: nextjs-caching-layers-02
  answer: |-
    Four caching layers in the App Router:
    1. Request memoization (React `cache()` and deduped fetches): deduplicates identical calls within a single server render pass; lifetime is one request.
    2. Data Cache: persistent server-side cache of fetch results across requests (and builds), keyed by URL/options, with time-based `revalidate` and tag-based invalidation via revalidateTag.
    3. Full Route Cache: caches the prerendered static HTML and RSC payload for statically rendered routes at build/revalidation time (server-side, keyed by path).
    4. Router Cache (client-side): in-browser cache of RSC payloads for visited and prefetched routes, enabling fast back/forward navigation. In Next.js 15, dynamic page segments have staleTime 0 while shared layouts and static segments stay cached longer; in Next.js 14 it was 30s by default.
- id: nextjs-caching-revalidate-03
  answer: |-
    `revalidate` sets a time-based expiration (ISR / stale-while-revalidate) in seconds, via `fetch(url, { next: { revalidate: 60 } })` or `export const revalidate = 60` in a segment. Cached data/HTML is served immediately; once the interval expires, the next request triggers regeneration in the background (the triggering request may still see stale content, subsequent requests see fresh). `revalidate = 0` means always dynamic; `false` means cache forever.
    Fully static content (force-cache / `export const dynamic = 'force-static'` with no revalidation) is generated at build time and served unchanged until a redeploy or explicit on-demand invalidation. ISR gives static-like speed while refreshing content periodically without a full site rebuild.
- id: nextjs-caching-ondemand-04
  answer: |-
    `revalidatePath('/blog/[slug]', 'page')` purges the Full Route Cache (HTML + RSC payload) and client Router Cache for that specific path or route pattern, so the next request re-renders it. `revalidateTag('posts')` purges Data Cache entries tagged via `fetch(url, { next: { tags: ['posts'] } })` and the dependent Full Route Cache entries that used them.
    Call both inside Server Actions or Route Handlers after a successful mutation (e.g. DB insert/update, or a CMS webhook) — not during render. Typically call revalidatePath/revalidateTag first, then redirect() if needed. This makes cached pages reflect new data immediately for all users without a redeploy.
- id: nextjs-caching-segment-config-05
  answer: |-
    Route segment config exports (in page.tsx, layout.tsx, or route.ts) control rendering/caching for that segment:
    - `export const dynamic = 'auto' | 'force-dynamic' | 'error' | 'force-static'` chooses dynamic vs static rendering. 'force-dynamic' forces per-request SSR with no Full Route Cache (and fetch defaults to no-store); 'force-static' forces static caching; 'auto' (default) lets Next.js infer from APIs used; 'error' throws if the segment would be dynamic.
    - `export const revalidate = <number> | 0 | false` sets the default revalidation interval in seconds for the segment and fetches that do not specify their own; 0 = dynamic, false = cache forever, number = ISR.
    Set `dynamic = 'force-dynamic'` when a route must compute fresh, request-specific output on every request: authenticated/user-specific dashboards, pages reading cookies()/headers(), or live data that must never be cached. In Next.js 15, reading those dynamic APIs already opts into dynamic rendering, so force-dynamic is often unnecessary. Related configs: dynamicParams, fetchCache, runtime, maxDuration.
- id: nextjs-rendering-static-dynamic-01
  answer: |-
    With `dynamic = 'auto'` (default), Next.js statically prerenders a route at build time and caches its HTML + RSC payload in the Full Route Cache when the render needs no request-specific data. It switches to dynamic (per-request) rendering when the route uses dynamic APIs — cookies(), headers(), draftMode(), searchParams, connection(), unstable_noStore() — reads `Request` in a Route Handler, uses `fetch` with `cache: 'no-store'` or `next: { revalidate: 0 }`, or sets `export const dynamic = 'force-dynamic'`.
    Note that in Next.js 15 `fetch` defaults to no-store, so an uncached fetch makes the route dynamic unless caching is explicitly enabled or `force-static` is set. Static routes can still update through time-based or on-demand revalidation, and Next.js 15 Partial Prerendering can combine a static shell with streamed dynamic holes.
- id: nextjs-rendering-static-params-02
  answer: |-
    `generateStaticParams()` in app/blog/[slug]/page.tsx returns an array of param objects (e.g. [{ slug: 'hello' }, { slug: 'world' }], often fetched from a CMS/DB). At build time Next.js pre-renders a static page and Full Route Cache entry for each returned combination of dynamic segments. By default `dynamicParams = true`, so params not returned are rendered on demand and cached; setting `export const dynamicParams = false` makes unknown params 404.
    The Pages Router equivalent is getStaticPaths (with fallback: true | false | 'blocking'), paired with getStaticProps.
- id: nextjs-rendering-dynamic-apis-03
  answer: |-
    In Next.js 15+, cookies(), headers(), draftMode(), and the `params`/`searchParams` props passed to pages/layouts/metadata return Promises and must be awaited. Making them async lets Next.js keep rendering around the async request context, enabling streaming and Partial Prerendering: the static shell can flush while the dynamic data resolves inside a Suspense boundary.
    Reading them in a page means consuming request-specific data. cookies()/headers()/searchParams opt the route into dynamic rendering on every request, so it cannot be statically cached in the Full Route Cache. `params` must also be awaited, but for params known at build time via generateStaticParams the route can still be statically prerendered. In Next.js 14 these APIs were synchronous; the sync forms are deprecated in 15 and removed in 16.
- id: nextjs-server-actions-useserver-01
  answer: |-
    "use server" at the top of a module marks all exported async functions as Server Actions; placed at the top of an async function inside a Client Component, it marks that single inline function as one. They always execute on the server, and Next.js generates a POST endpoint and a client reference stub so Client Components or <form action> can invoke them as if calling a local function. They can read cookies/headers, mutate databases, and call revalidatePath/revalidateTag/redirect; arguments and return values must be serializable.
    "use client" is the opposite boundary: it marks components to be bundled/hydrated in the browser with hooks, state, and event handlers. A Server Action is server-only executable code referenced from client code; a Client Component is client-side React code.
- id: nextjs-server-actions-mutation-02
  answer: |-
    1. Define an async action, e.g. in app/actions.ts with "use server" at the top: export async function createPost(formData: FormData) { await requireUser(); validate(formData); await db.post.create(...); revalidatePath('/posts'); redirect('/posts/' + id); }.
    2. In a Server Component, render <form action={createPost}> with named inputs — works even with JavaScript disabled. In a Client Component, use <form action={createPost}> with useActionState/useFormStatus (or React 18's useFormState) for validation errors and a pending state, and useOptimistic for optimistic UI.
    3. On submit, Next.js POSTs the serialized FormData to the action endpoint; the action runs on the server, writes data, and invalidates caches via revalidatePath/revalidateTag.
    4. Next.js returns the updated RSC payload (or a redirect directive), so the page refreshes without a full document reload; redirect() sends the user to the new record's page. Return structured validation state instead of throwing for expected errors.
- id: nextjs-server-actions-security-03
  answer: |-
    Server Actions are not private local calls: Next.js exposes each action as a public HTTP POST endpoint with a generated ID, and anyone can invoke it directly with arbitrary serialized arguments, bypassing your UI and hidden form fields. Therefore treat every action like a public API route:
    - Authenticate and authorize on the server (check session, roles, and resource ownership) before any mutation.
    - Validate and sanitize all inputs with a schema (e.g. Zod); never trust client-supplied userId, price, or role.
    - Use parameterized queries to avoid injection, and avoid leaking raw errors or sensitive data in return values.
    - Rely on but do not substitute Next.js's built-in Origin/Host CSRF check; add rate limiting for abuse-prone actions.
    Also remember redirect()/notFound() throw internally — do not swallow those errors in a broad catch.
- id: nextjs-route-handlers-basics-01
  answer: |-
    A Route Handler is a route.ts (or .js) file inside app/ that exports async functions named for HTTP methods — GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS — each taking a Request (or NextRequest) and returning a Response (or NextResponse). It lets you build custom server-side HTTP endpoints, webhooks, and API routes using standard Web APIs, with access to dynamic params, cookies(), headers(), and Request bodies.
    It replaces the Pages Router's pages/api/* routes, which used Node-style req/res objects. A route.ts cannot live in the same segment as page.tsx; route handlers are outside the layout hierarchy. Example: app/api/users/route.ts -> /api/users.
- id: nextjs-route-handlers-caching-02
  answer: |-
    Next.js 14: GET Route Handlers were cached (statically prerendered) by default when they did not use dynamic APIs such as Request.url, cookies(), or headers(); opt out with `export const dynamic = 'force-dynamic'`, `export const revalidate = 0`, or dynamic fetch options.
    Next.js 15: GET Route Handlers are NOT cached by default — they run on every request. Opt into caching with `export const dynamic = 'force-static'` (optionally with `export const revalidate = 60` for time-based revalidation) or `export const fetchCache = 'force-cache'` for underlying fetches. Non-GET handlers are never cached.
- id: nextjs-route-handlers-methods-03
  answer: |-
    Body: `await request.json()` for JSON, `await request.formData()` for multipart or URL-encoded form submissions, `await request.text()` or `await request.arrayBuffer()` for raw payloads.
    Query params: `new URL(request.url).searchParams.get('q')`, or `request.nextUrl.searchParams` when the parameter is typed as NextRequest.
    Dynamic route params: the handler's second argument is `{ params }`; in Next.js 15 it is async, so `export async function GET(request, { params }) { const { id } = await params; }` (synchronous object in Next.js 14).
    Headers/cookies: `request.headers`, `request.cookies` on NextRequest, or headers()/cookies() from next/headers. Return JSON via NextResponse.json(data, { status }).
- id: nextjs-streaming-ssr-01
  answer: |-
    Streaming SSR renders and sends HTML in progressive chunks as each part finishes, instead of waiting for all page data to resolve before sending the first byte. In the App Router, Next.js splits the tree at <Suspense> boundaries (including those generated by loading.tsx): the static shell and fallback UI stream immediately, and as each suspended async Server Component resolves, its HTML plus a small inline script stream in to swap the fallback and hydrate that part.
    Benefits: faster TTFB/FCP/LCP, the user sees the layout and fast content right away, a slow data source does not block the entire page, and SEO crawlers still receive the complete HTML content once streaming completes.
- id: nextjs-streaming-suspense-02
  answer: |-
    Keep the fast content directly in the page and isolate the slow fetch in a child component wrapped in its own Suspense boundary:
    export default function Page() { return (<><Header/><Suspense fallback={<Skeleton/>}><SlowSection/></Suspense></>); }
    Put the `await` for the slow data inside SlowSection, not in Page, so Page does not block. The shell and fast sections stream immediately while SlowSection suspends; when its promise resolves, its HTML streams in and replaces the skeleton. Use nested boundaries for multiple independent slow regions so they stream as each completes.
- id: nextjs-streaming-boundary-03
  answer: |-
    loading.tsx is a route-segment convention: Next.js automatically creates one <Suspense> boundary around that segment's page.tsx and its descendants, using the file as the fallback. It also provides pending UI during client-side navigation to that segment, covers the whole segment at once, and does not wrap the segment's own layout.tsx.
    A manual <Suspense> boundary is JSX you place anywhere inside a page, layout, or component. It can wrap a single data-dependent component, allows multiple independent fallbacks within one route, and lets the rest of the same page render and stream immediately. Use loading.tsx for simple route-level skeletons and manual <Suspense> for fine-grained, per-section streaming or boundaries inside a shared layout.
- id: nextjs-metadata-static-01
  answer: |-
    Export a static `metadata` object from a layout.tsx or page.tsx Server Component:
    import type { Metadata } from 'next';
    export const metadata: Metadata = { title: 'My Page', description: '...', openGraph: { ... } };
    Next.js automatically generates the corresponding <head> tags (<title>, <meta>, link tags) — you do not hand-write <head> in App Router pages (the root layout renders <html> and <body>, and Next manages head). Use `export const viewport: Viewport = { ... }` for viewport/theme-color settings. Static metadata is included in the prerendered HTML.
- id: nextjs-metadata-dynamic-02
  answer: |-
    Export `async function generateMetadata({ params, searchParams })` from the page or layout, await params (a Promise in Next.js 15+), fetch the entity (e.g. the blog post by slug), and return a Metadata object with its title, description, openGraph, etc. Next.js calls it during the render to emit <head> tags.
    Wrap the shared fetch in React's `cache()` so generateMetadata and the page component do not duplicate the request. generateMetadata only works in Server Components (and cannot be in a Client Component file). It also receives a `parent` Promise if you need to merge parent metadata manually.
- id: nextjs-metadata-inherit-03
  answer: |-
    Metadata composes from the root layout down through nested layouts to the page: Next.js merges the metadata objects along the segment chain, with values from deeper (closer-to-page) segments overriding duplicate keys from ancestors, while fields defined only in a parent (e.g. a site-wide description or metadataBase) still apply.
    `title.template` (e.g. title: { template: '%s | Acme', default: 'Acme' } in the root layout) wraps child titles so `title: 'Blog'` becomes 'Blog | Acme'; it applies to descendant segments, not the segment defining it. `title.default` supplies a title for segments that don't set one, and `title: { absolute: 'Full Title' }` bypasses the template. metadataBase sets the base URL for resolving relative OG/Twitter image URLs.
- id: nextjs-metadata-files-04
  answer: |-
    Next.js recognizes special files in app/ for metadata and generated assets:
    - favicon.ico, icon.(ico|png|jpg|svg), apple-icon.(png|jpg): favicons and icons (also dynamic icon.tsx / apple-icon.tsx using ImageResponse from next/og).
    - opengraph-image.(png|jpg|gif|tsx) and twitter-image.(png|jpg|gif|tsx): social preview cards, statically or dynamically generated.
    - sitemap.ts (or sitemap.xml) -> /sitemap.xml, returning MetadataRoute.Sitemap.
    - robots.ts (or robots.txt) -> /robots.txt, returning MetadataRoute.Robots.
    - manifest.ts (or manifest.webmanifest) -> /manifest.webmanifest for PWA metadata.
    These file conventions complement the `metadata` export and can be placed at the root or in nested segments.
- id: nextjs-navigation-link-01
  answer: |-
    Use `<Link href="/about">` from `next/link` for declarative navigation; in Client Components you can also call `useRouter().push()`/`replace()` from next/navigation, and on the server use redirect().
    <Link> renders an <a> for accessibility and SEO but enables client-side soft navigation: it prefetches the target route's RSC payload in the background (on viewport or hover, tunable with the `prefetch` prop), swaps the route without a full page reload, preserves shared layouts and client state, and handles scroll restoration. A plain <a> triggers a full document request, discarding client state and losing prefetch benefits. Useful props include replace, scroll, prefetch, and href objects with query params.
- id: nextjs-navigation-hooks-02
  answer: |-
    App Router navigation hooks come from `next/navigation`: useRouter, usePathname, useSearchParams, useParams, useSelectedLayoutSegment, useSelectedLayoutSegments. (`next/router`'s useRouter is Pages Router-only.)
    They are React hooks tied to the client-side router context and browser history, and require a Client Component ("use client") to run with hydration/dispatch. Server Components execute once on the server with no hooks, no client router context, and no browser history, so calling these hooks there throws. Pass server-known values as props instead; note useSearchParams() in a Client Component on a statically rendered route needs a <Suspense> boundary.
- id: nextjs-navigation-redirect-03
  answer: |-
    redirect(url, type?) from next/navigation aborts rendering by throwing a special NEXT_REDIRECT error that Next.js turns into an HTTP redirect (307 temporary by default, 308 with RedirectType.permanent) or a client-side navigation when called in a Client Component. notFound() throws NEXT_NOT_FOUND, producing a 404 status and rendering the nearest not-found.tsx boundary (or the default 404).
    Gotchas: because both work by throwing, code after the call does not run, and a broad try/catch will swallow the redirect/notFound signal unless you rethrow it. In Server Components, once streaming has flushed the HTTP status can no longer be changed, so the browser may see a 200 while receiving redirect content; prefer calling them in Server Actions, Route Handlers, or before streaming starts for correct status codes.
- id: nextjs-navigation-action-redirect-04
  answer: |-
    Call `redirect('/posts/' + id)` inside the Server Action after the write succeeds and after any `revalidatePath('/posts')` / `revalidateTag('posts')` calls. Next.js includes a redirect directive in the action response, and the client router performs a soft navigation to the new route with fresh RSC data, without a full reload.
    Watch out: redirect() throws NEXT_REDIRECT, so keep it outside try/catch blocks that handle validation/DB errors (or rethrow caught redirect errors); otherwise the redirect is silently swallowed. Do not return UI state after calling it, and always authorize and validate on the server before the mutation — a client-side router.push() alone is not a substitute. Calling redirect from a Server Action (rather than mid-stream in a Server Component) also gives proper redirect semantics.
