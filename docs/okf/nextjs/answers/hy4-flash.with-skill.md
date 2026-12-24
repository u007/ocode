- id: nextjs-app-router-conventions-01
  answer: |-
    `layout.tsx` defines shared UI for a route segment and its descendants: it receives `children`, stays mounted across navigation within that segment (state and effects persist), and the root layout must render `<html>` and `<body>`.
    `page.tsx` defines the unique UI for a route and makes that route publicly reachable; a segment without a page (or route) is not addressable.
    `loading.tsx` supplies the fallback UI shown while the segment's page streams.
    `error.tsx` is a client error boundary for the segment.
    `route.ts` defines custom HTTP handlers for the segment; it cannot coexist with `page.tsx` in the same segment.
    Folders map to URL path segments by nesting: `app/blog/[slug]/page.tsx` maps to `/blog/:slug`. Special file names add no URL segments. Dynamic segments use `[param]`, catch-all `[...param]`, optional `[[...param]]`; route groups `(name)` organize files without affecting the URL; `@slot` and `(.)`/`(..)` handle parallel and intercepting routes.
- id: nextjs-app-router-layout-02
  answer: |-
    Nested layouts compose from the root down: each layout wraps the segment below it via `children`, so a page at `/dashboard/settings` is wrapped by root layout, then `dashboard/layout.tsx`, then the settings page. On client-side navigation between routes that share a layout, React keeps that layout mounted, so its state, effects, and DOM are preserved; only the changing child subtree re-renders.
    `template.tsx` has the same signature as `layout.tsx` but Next creates a new instance on every navigation: state resets, effects re-run, and a new Suspense boundary is created. Use it for per-navigation animations, re-triggering effects, or resetting state. It renders inside the layout and wraps the page.
- id: nextjs-app-router-error-03
  answer: |-
    `error.tsx` must be a Client Component (`'use client'` at the top of the file), exported as a default function receiving `{ error, reset }`, where `reset()` retries rendering the segment.
    It is a React error boundary for that segment: it catches errors thrown during rendering of `page.tsx` and child segments (including errors from Server Components streamed into it) and replaces the page UI while keeping ancestor layouts visible.
    It does NOT catch errors thrown in the layout of the same segment or in ancestor layouts (put `error.tsx` in a parent segment, or `global-error.tsx` at the root, which must render its own `<html>` and `<body>`). It does not handle expected conditions like 404 (`notFound()` renders `not-found.tsx`), and it does not catch errors in `route.ts` handlers. In production, server-side error messages are sanitized before reaching the client.
- id: nextjs-app-router-loading-04
  answer: |-
    Adding `loading.tsx` to a segment makes Next automatically wrap that segment's `page.tsx` (and nested children) in `<Suspense fallback={<Loading />}>` inside the segment's layout. As soon as navigation starts or the request arrives, Next can stream the shell plus the fallback HTML immediately, then stream the resolved page content and swap out the fallback when the async work finishes. It is route-level, coarse-grained streaming; it does not affect `route.ts` handlers.
- id: nextjs-server-components-default-01
  answer: |-
    In the App Router every component is a Server Component by default. Server Components run only on the server, never enter the client bundle, and can directly access server-only data sources and secrets.
    `'use client'` marks a module boundary: that file and everything it imports are included in the client JavaScript bundle and can use state, effects, event handlers, and browser APIs. It does not mean "render only in the browser" — client components are still pre-rendered to HTML on the server during the initial load and then hydrated on the client. Server Components can render Client Components; the reverse requires passing server-rendered subtrees as props/children.
- id: nextjs-server-components-hooks-02
  answer: |-
    Server Components execute once on the server and produce an RSC payload, with no React client-side lifecycle, no DOM, and no browser runtime: there is no state/effect dispatcher for `useState`/`useEffect`, no `window`/`document`, and event-handler functions cannot be serialized across the server/client boundary.
    Fix: extract the interactive leaf into its own file starting with `'use client'`, import it from the Server Component, and pass serializable props (or server-rendered `children`) into it. Access `window` inside `useEffect` in that client component. If a component cannot render on the server at all, load it with `next/dynamic` and `{ ssr: false }`.
- id: nextjs-server-components-props-03
  answer: |-
    Props crossing from Server to Client Components must be serializable by the RSC protocol: JSON-compatible primitives, plain objects and arrays, `Date`, `Map`/`Set`, `FormData`, typed arrays, React elements (JSX), Promises (Next can stream resolved values into a client component), and Server Action function references (`'use server'`). Arbitrary functions/callbacks, class instances with methods, DOM nodes, and symbols are not allowed; anything passed is visible to the browser, so never pass secrets.
    Idiomatic way to keep a server-rendered subtree inside a client component: pass it as `children` (or a slot prop) from a parent Server Component, e.g. `<ClientShell>{<ServerData />}</ClientShell>`. The client component receives already-rendered RSC output, so the server-only code stays on the server.
- id: nextjs-data-fetching-rsc-01
  answer: |-
    Fetch directly inside `async` Server Components with standard `fetch()` (or call your DB/ORM directly), using `cache: 'force-cache'`, `cache: 'no-store'`, or `next: { revalidate: N, tags: [...] }` to control caching; also use `React.cache()` to deduplicate shared calls across a render.
    `getServerSideProps` and `getStaticProps` from the Pages Router are replaced by async Server Components plus fetch/segment caching options: `no-store` (or `dynamic = 'force-dynamic'` / `connection()`) corresponds to per-request SSR, `next: { revalidate: N }` or `export const revalidate = N` corresponds to ISR, and build-time prerendering with `generateStaticParams` corresponds to static generation. Server Actions and Route Handlers handle mutations and custom endpoints.
- id: nextjs-data-fetching-nogssp-02
  answer: |-
    Start all independent requests before awaiting any of them: `const [a, b, c] = await Promise.all([getA(), getB(), getC()])`, or create the promises first and await them later. Sequential `await`s create a waterfall.
    In addition, if the sections are independent, move each slow fetch into its own `async` Server Component and give each its own `<Suspense fallback>` so they all start in parallel and stream independently without blocking the page shell. A single `loading.tsx` at the segment level is one coarse boundary and holds the whole page. `React.cache()` deduplicates identical calls across components but does not eliminate a waterfall; `Promise.all` or parallel Suspense boundaries do.
- id: nextjs-caching-fetch-default-01
  answer: |-
    Version dependent. In Next.js 14 and earlier, `fetch()` defaulted to `force-cache`, so `await fetch(url)` was cached (Data Cache) indefinitely.
    In Next.js 15+, the default changed to `no-store`: `await fetch(url)` is NOT Data Cached. Important nuance: an uncached fetch alone does NOT make the route dynamic (with `cacheComponents` off). Without a dynamic API or explicit opt-out, the route is still statically prerendered at build time and that output is cached; the fetch simply executes during the build. To opt into the Data Cache, pass `cache: 'force-cache'` or `next: { revalidate: N }` (and `tags`).
- id: nextjs-caching-layers-02
  answer: |-
    Four layers in the App Router:
    1. Request memoization (React `cache()` / automatic fetch memoization): deduplicates identical fetches or memoized functions within a single server render pass; scoped to one request.
    2. Data Cache: server-side persistent cache of fetch results (and `'use cache'` entries), keyed by URL/options, with `revalidate` and `tags`; survives across requests and can be invalidated on demand.
    3. Full Route Cache: cached rendered HTML and RSC payload for statically prerendered routes on the server/CDN; invalidated by time-based or on-demand revalidation or redeploy.
    4. Router Cache (client-side): browser cache of RSC payloads for visited and prefetched routes to make back/forward and soft navigation fast; per-session memory, adjustable via `staleTimes` (Next 15 defaults to 0 for page segments and does not cache dynamic page payloads).
- id: nextjs-caching-revalidate-03
  answer: |-
    `revalidate` (either `fetch(url, { next: { revalidate: 60 } })` or `export const revalidate = 60` in a segment) gives cached data or a route a TTL in seconds. With time-based ISR / stale-while-revalidate, a request arriving after the TTL is served the stale cached version immediately while Next regenerates the fresh version in the background; if there is no cached version, the request waits for generation. On-demand revalidation can also purge it early. `revalidate = 0` means dynamic/no caching.
    Fully static content (`revalidate = false` or `force-cache` with no revalidation) is generated once at build and served unchanged until a redeploy or explicit `revalidatePath`/`revalidateTag`. ISR keeps the fast static-serving path but lets content update after deployment without rebuilding the whole site.
- id: nextjs-caching-ondemand-04
  answer: |-
    `revalidatePath(path, type?)` invalidates cached data and the Full Route Cache for a specific route path (with `'layout'` to also invalidate nested segments under it). `revalidateTag(tag)` invalidates every Data Cache entry fetched with `next: { tags: [tag] }` and the routes that depend on them.
    Call them inside Server Actions or Route Handlers after a successful mutation (e.g. DB insert/update), then optionally `redirect()`; Next regenerates the affected routes on the next request. Do not call them during render of a Server Component. In Next 15, a fetch needs to actually be cached (`cache: 'force-cache'` or an explicit `revalidate`) for tags to work. For the current client's Router Cache, `router.refresh()` in a client component re-fetches the current route.
- id: nextjs-caching-segment-config-05
  answer: |-
    `export const dynamic` sets the segment's rendering mode: `'auto'` (default, Next decides), `'force-dynamic'` (render on every request, skip static optimization; equivalent to making fetches `no-store`), `'force-static'` (force static prerendering; dynamic APIs return empty values), or `'error'` (throw if a dynamic API is used).
    `export const revalidate` sets the default revalidation interval in seconds for the segment: `false` caches indefinitely until on-demand invalidation, a positive number enables time-based ISR, `0` means dynamic.
    Set `dynamic = 'force-dynamic'` when a route must produce fresh output per request (per-user/session data, live values, or uncached sources) and you do not want to annotate every fetch with `no-store`. Note that calling `cookies()`, `headers()`, `connection()`, or reading `searchParams` already forces dynamic rendering.
- id: nextjs-rendering-static-dynamic-01
  answer: |-
    Next analyzes each route at build time (and can render uncached routes on demand) using segment config and dynamic APIs. A route is statically prerendered when it has no dynamic APIs and no dynamic opt-out — it is built ahead of time and its HTML/RSC payload lives in the Full Route Cache. `generateStaticParams` supplies the param combinations to prerender; with `dynamicParams = true`, other params are generated on first request and cached.
    A route becomes dynamic when it uses dynamic APIs (`cookies()`, `headers()`, `draftMode()`, `connection()`, `searchParams`), `dynamic = 'force-dynamic'`, `revalidate = 0`, or `cache: 'no-store'` / `next: { revalidate: 0 }` fetches. Key Next 15 caveat: a bare `await fetch(url)` with no options does NOT trigger dynamic rendering — with `cacheComponents` off the route is still prerendered at build and cached. Route Handlers follow their own rules (GET cached by default in 14, dynamic by default in 15).
- id: nextjs-rendering-static-params-02
  answer: |-
    `generateStaticParams` in `app/blog/[slug]/page.tsx` returns an array of param objects (e.g. `[{ slug: 'hello' }, { slug: 'world' }]`, often fetched from a CMS/DB) so Next prerenders those dynamic URLs at build time instead of on first request. With `dynamicParams = true` (default), a slug not returned is rendered on demand and cached; with `dynamicParams = false`, unlisted slugs return 404. It works for nested and catch-all dynamic segments too.
    Pages Router equivalent: `getStaticPaths`, paired with `getStaticProps`, whose `fallback: false | true | 'blocking'` controls behavior for unlisted paths.
- id: nextjs-rendering-dynamic-apis-03
  answer: |-
    In Next.js 15+, `cookies()`, `headers()`, `draftMode()`, and the `params`/`searchParams` arguments passed to pages, layouts, and `generateMetadata` are asynchronous (return Promises) to support streaming and an async request context. You must `await` them: `const { slug } = await params`, `const cookieStore = await cookies()`; Next 14 had synchronous versions.
    Reading them opts the route into dynamic rendering at request time, because their values differ per request, so the route cannot be statically prerendered and is rendered on every request. Note there is no way to make `cookies()` static — if you want static output, avoid reading request-specific APIs.
- id: nextjs-server-actions-useserver-01
  answer: |-
    `'use server'` marks server-only action functions. Placed at the top of a module, all exported `async` functions become Server Actions; placed inside a function body in a Server Component, that inline async function becomes an action. Next generates a stable action ID and exposes a callable reference to Client Components while keeping the implementation on the server; invoking it sends a POST request that executes on the server and returns a serializable result plus updated RSC payload.
    `'use client'` is the opposite boundary: it marks code to be bundled and run in the browser, enabling hooks and interactivity. `'use server'` keeps code server-side and provides an RPC-like entry point usable in `<form action={...}>`, `startTransition`, or direct calls from client code.
- id: nextjs-server-actions-mutation-02
  answer: |-
    1. Define `async function createPost(formData: FormData)` in a file with `'use server'` at the top (or inline in a Server Component).
    2. Validate the inputs (e.g. with a schema), check authentication and authorization, then perform the DB write.
    3. Call `revalidatePath('/posts')` or `revalidateTag('posts')` so cached pages show the new data, then `redirect('/posts/' + id)` outside any `try`/`catch`.
    4. In a Server Component render `<form action={createPost}>` with named inputs — this works even without JavaScript (progressive enhancement). In a Client Component, use React 19's `useActionState` to capture returned validation/error state and pending status, `useFormStatus` for the submit button, and optionally `useOptimistic` for instant UI updates.
    Next re-renders the affected route on the server and streams the refreshed UI back in the action response (or `router.refresh()` if calling the action imperatively inside a transition).
- id: nextjs-server-actions-security-03
  answer: |-
    A Server Action is compiled to a public HTTP POST endpoint identified by an action ID; anyone who knows or discovers that ID can invoke it directly with arbitrary arguments, skipping your form, buttons, and client-side checks. Closure/bound arguments are encrypted but still must not be treated as authorization.
    Every action must therefore authenticate the caller, authorize the specific operation and resource (ownership/role checks), and validate/sanitize all arguments and FormData against a schema before any side effect. Never trust client-supplied IDs, prices, or roles; never leak secrets or raw internal errors in return values; rely on Next's built-in Origin/Host CSRF checks and enforce same-site cookie/origin policies for custom setups; rate-limit sensitive actions. Treat it like any other public API endpoint.
- id: nextjs-route-handlers-basics-01
  answer: |-
    A Route Handler is a `route.ts` (or `.js`) file in an App Router segment that exports functions named for HTTP methods — `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS` — taking a Web standard `Request` (or `NextRequest`) and returning a Web standard `Response` (or `NextResponse`).
    It replaces the Pages Router's `pages/api/*` routes. It uses Web APIs instead of Node's `req`/`res`, can be colocated with other route segments, and cannot share a segment with `page.tsx`. Typical uses: REST endpoints, webhooks, and custom form or auth endpoints.
- id: nextjs-route-handlers-caching-02
  answer: |-
    Next.js 13/14: a `GET` handler that does not use the `Request` object or dynamic APIs and returns a `Response`/`NextResponse` was statically evaluated and cached by default at build. Opt out with `export const dynamic = 'force-dynamic'`, `export const revalidate = 0`, accepting the `request` parameter, calling `cookies()`/`headers()`, or returning uncached fetch results.
    Next.js 15+: `GET` Route Handlers are dynamic (not cached) by default. Opt into caching with `export const dynamic = 'force-static'`, `export const revalidate = <seconds>`, or `cache: 'force-cache'` on fetches inside the handler. Other HTTP methods such as `POST` are never cached.
- id: nextjs-route-handlers-methods-03
  answer: |-
    Request body: call `await request.json()`, `await request.formData()`, `await request.text()`, or `await request.arrayBuffer()` on the `Request` (in Next 15 `request.body` is a `ReadableStream`).
    Query params: `new URL(request.url).searchParams.get('key')`, or `request.nextUrl.searchParams` if typed as `NextRequest`.
    Dynamic route params: the second argument of the method, `{ params }`. In Next 15 `params` is a Promise — `export async function GET(request: Request, { params }: { params: Promise<{ id: string }> }) { const { id } = await params; }` (it was a plain object in Next 14). Return `Response.json(data, { status })` or `NextResponse.json(data)`.
- id: nextjs-streaming-ssr-01
  answer: |-
    Streaming SSR sends the HTML response in chunks as Server Components finish, instead of waiting for all data on the server before sending the first byte. Suspense boundaries split the tree: Next immediately flushes the shell (layouts, fast content, loading fallbacks) and then streams rendered chunks with inline scripts that swap fallbacks for real content as async segments resolve.
    Benefits: much lower TTFB and faster first paint/contentful paint for the shell, users see useful UI right away rather than a blank page, slow data sections no longer hold back fast ones, and nested boundaries let you control rendering priority.
- id: nextjs-streaming-suspense-02
  answer: |-
    Keep the fast parts of the page outside any slow `await`. Move the slow data section into its own `async` Server Component and wrap it in `<Suspense fallback={<Skeleton />}>`; the page itself returns immediately with the shell and skeleton, and Next streams that section when its fetch resolves.
    For multiple independent slow sections, create one async component plus its own Suspense boundary per section so all requests start in parallel and each can appear as soon as it is ready; `Promise.all` inside one component is the alternative when a single component needs all results. Avoid awaiting slow data in a parent layout or `generateMetadata`, which would block the entire response. A `loading.tsx` would work but gates the whole segment, not just the slow part.
- id: nextjs-streaming-boundary-03
  answer: |-
    `loading.tsx` is a file convention that creates a single Suspense boundary around the entire segment's `page.tsx` (and its children) inside the segment's layout. It is automatic for all pages in that segment and coarse-grained: any slow await anywhere in the page shows that one fallback.
    A `<Suspense>` boundary you place yourself is explicit and fine-grained: you choose exactly which async component it wraps, where it sits in the tree, and what its fallback is, so you can have several independent fallbacks streaming in parallel around a fast shell. Use `loading.tsx` for route-level loading UI and `<Suspense>` for partial streaming or section-specific skeletons.
- id: nextjs-metadata-static-01
  answer: |-
    Export a static `metadata` object of type `Metadata` from a `layout.tsx` or `page.tsx` Server Component: `export const metadata: Metadata = { title: 'My Page', description: '...', openGraph: { ... } }`. Next renders the corresponding `<head>` tags (title, meta, Open Graph, Twitter, etc.) and manages deduplication.
    `metadata` can only be exported from Server Component files, not from a `"use client"` file. Static icon/OG/sitemap/robots files and file conventions are also supported for `<head>` and discovery metadata; use `generateMetadata` when values depend on data.
- id: nextjs-metadata-dynamic-02
  answer: |-
    Export `async function generateMetadata({ params }): Promise<Metadata>` in the same segment as `page.tsx`, `await params` (Next 15), fetch the post (wrap the fetch in React `cache()` so the page can reuse it without a duplicate request), and return `{ title: post.title, description: post.excerpt, openGraph: ... }`. Call `notFound()` if the post does not exist.
    Next resolves metadata before streaming that segment's content so the `<head>` tags are correct; `generateMetadata` must live in a Server Component file and cannot be exported from a Client Component.
- id: nextjs-metadata-inherit-03
  answer: |-
    Metadata is merged from parent layouts down to the leaf page, with fields overriding as they go: a child's `title` replaces the layout's `title`, and keys the child omits are inherited from ancestors. The merge is shallow for nested objects such as `openGraph` (a child's `openGraph` replaces the parent's rather than deep-merging).
    `title.template` on a layout or page wraps descendant titles: `title: { template: '%s | My Site', default: 'My Site' }`, where `%s` is replaced by the child title and `default` is used when no child title is set (or as the segment's own title). `title: { absolute: '...' }` bypasses the template.
- id: nextjs-metadata-files-04
  answer: |-
    Next supports file-based metadata conventions in route segments: `favicon.ico`, `icon.(ico|jpg|png|svg|tsx)`, `apple-icon.(png|jpg|tsx)`, `opengraph-image.(png|jpg|gif|tsx)`, `twitter-image.(png|jpg|gif|tsx)`, `manifest.(json|ts)`, plus root `sitemap.(xml|ts)` and `robots.(txt|ts)`. The `.tsx` variants can generate images dynamically with `ImageResponse` from `next/og`; `generateImageMetadata` can produce multiple variants.
    `app/sitemap.ts` returns `MetadataRoute.Sitemap` and `app/robots.ts` returns `MetadataRoute.Robots` (can be `async`). Viewport and theme-color settings go in a `viewport` export from a layout or page. These conventions override the equivalent static files.
- id: nextjs-navigation-link-01
  answer: |-
    Use `<Link href="/path">` from `next/link` for route transitions, `useRouter().push()` for programmatic navigation in Client Components, and `redirect()` on the server.
    `<Link>` renders a real `<a>` with an `href` (so accessibility, SEO, copy-link, and right-click still work) but intercepts clicks for client-side soft navigation through the App Router: no full document reload, shared layouts stay mounted, state is preserved, and the target route is prefetched in the background when the link enters the viewport in production, making navigation near-instant. It also supports `replace`, `scroll`, and `prefetch`. A plain `<a>` triggers a full browser reload and discards client state.
- id: nextjs-navigation-hooks-02
  answer: |-
    They come from `next/navigation` (`useRouter`, `usePathname`, `useSearchParams`, `useParams`, `useSelectedLayoutSegment`, `useSelectedLayoutSegments`), not `next/router`, which belongs to the Pages Router.
    They are React hooks depending on client-side router context and browser history managed by the App Router runtime, which does not exist when Server Components render on the server; calling hooks in a Server Component fails. Put them in a `"use client"` component. Also, `useSearchParams()` in a client component must be wrapped in a `<Suspense>` boundary on statically rendered routes, otherwise static prerendering fails.
- id: nextjs-navigation-redirect-03
  answer: |-
    `redirect(url)` throws a special `NEXT_REDIRECT` error to abort rendering and send the user to another URL; it defaults to HTTP 307 (303 for a no-JS Server Action form submission) and accepts a second argument of only `'push'` (default) or `'replace'` to control history. For a permanent 308 use `permanentRedirect()` — `RedirectType.permanent` does not exist.
    `notFound()` throws `NEXT_NOT_FOUND`, resulting in a 404 response and rendering the nearest `not-found.tsx`.
    Gotcha: because both throw, keep them outside `try`/`catch` (or rethrow caught redirect/not-found errors), otherwise you swallow the navigation. They can be called in Server Components, Server Actions, and Route Handlers, but not in Client Components (use `useRouter` there).
- id: nextjs-navigation-action-redirect-04
  answer: |-
    Call `redirect('/new-page')` from `next/navigation` inside the Server Action after the write succeeds (use `permanentRedirect()` for a 308). Next returns the redirect together with the refreshed RSC payload so the browser navigates to the new page with up-to-date data; call `revalidatePath`/`revalidateTag` before redirecting if other cached routes need invalidation.
    Watch out: `redirect()` throws internally, so never call it inside a `try`/`catch` (rethrow if you must catch), and do not call it conditionally on unvalidated input. For validation failures, return serializable error state with `useActionState` instead of redirecting, and redirect only on success. In no-JS form submissions the redirect uses HTTP 303.
