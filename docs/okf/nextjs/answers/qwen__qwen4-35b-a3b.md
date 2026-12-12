# nextjs knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: nextjs-app-router-conventions-01
  answer: |
    App Router uses file-system routing rooted at `app/`. Each folder name maps to a
    URL path segment, and nested folders nest the URL (`app/dashboard/settings/page.tsx`
    -> `/dashboard/settings`). Naming conventions change meaning:
    - `[slug]` dynamic segment, `[...slug]` catch-all (matches any depth),
      `[[...slug]]` optional catch-all (also matches the parent path).
    - `(groupName)` route groups organize code and scopes layouts without adding to the URL.
    - `@slot` declares parallel routes / named slots rendered into layout placeholders.

    Special files:
    - `layout.tsx` - shared UI for a segment and all its descendants. Receives `children`.
      Root layout must render `<html>` and `<body>`. Layouts persist across navigation
      (they are not re-mounted), so state/scroll in a layout survives.
    - `page.tsx` - makes the segment publicly routable and defines its unique UI. Without
      a `page.tsx` (or `route.ts`) the folder is not a visitable route.
    - `loading.tsx` - instant loading UI for the segment. Automatically wraps the segment's
      children in a Suspense boundary, enabling streaming SSR.
    - `error.tsx` - error boundary for the segment. Must be a Client Component; receives
      `error` and `reset`. Catches errors in that segment and its children, not in itself
      or in layouts above it.
    - `route.ts` / `route.tsx` - Route Handler for custom request handling (HTTP method
      exports). Cannot coexist with `page.tsx` in the same folder.

    Other conventions: `template.tsx`, `not-found.tsx`, `default.tsx`, `global-error.tsx`,
    and generated-metadata files (`sitemap.ts`, `robots.ts`, `manifest.ts`, `icon.*`,
    `opengraph-image.*`).

- id: nextjs-app-router-layout-02
  answer: |
    Layouts nest like HTML: a parent layout renders `{children}`, and the child layout for
    a deeper segment fills that slot, so a route renders the chain root -> ... -> leaf.
    Each layout can fetch data, run auth checks, and wrap only its own subtree.

    On client-side navigation within the same layout tree, layouts are **preserved**: they
    are not unmounted or re-rendered, so component state, subscriptions, and scroll
    position inside the layout survive; only the differing segment's content swaps. A
    layout re-runs mainly when the server payload indicates a change or when a `key` on it
    changes (e.g. `key={pathname}` to force a remount). Sibling layouts can wrap the same
    child in parallel routes.

    `template.tsx` behaves almost identically to `layout.tsx` in markup and nesting, but it
    inserts an **extra component instance that is re-created on every navigation**. Effects
    re-run, state resets, DOM nodes are recreated. Use it when you need per-navigation
    side effects: re-triggering enter animations, firing pageview/analytics events,
    resetting form state, or re-running a mount-only data hook. Use `layout.tsx` for
    genuinely persistent chrome (navbars, sidebars, providers).

- id: nextjs-app-router-error-03
  answer: |
    Requirements:
    - Must be a Client Component: start the file with `"use client"`. React error boundaries
      rely on client-side capture (`componentDidCatch` / `getDerivedStateFromError`), which
      Server Components cannot provide.
    - Cannot be `async`, and takes no `children` prop; it receives `{ error, reset }`, where
      `error` is an `Error` (with an optional `digest` hash) and `reset()` remounts the
      segment so you can retry.
    - Placed at the segment whose subtree it should guard; each segment can have its own.

    What it catches: errors thrown during rendering (and in effects/constructors) of
    components in that segment **and its descendant segments**, on both server render and
    client hydration/render. Uncaught errors therefore fall back to the nearest enclosing
    `error.tsx`.

    What it does not catch:
    - Errors thrown inside the `error.tsx` file itself (would need an outer boundary).
    - Errors in layouts **above** it, including the root layout (use `global-error.tsx` for
      root-layout failures; it must render its own `<html>`/`<body>`).
    - Errors in event handlers, in async code outside the React render lifecycle, and in
      `setTimeout`/promise callbacks - classic React boundary limitations.
    - Anything that happens after the response has already streamed past that boundary.

    Note: in production the received error is generic unless `NODE_ENV !== "production"`,
    which is why you log `error.digest` server-side and surface the digest to users.

- id: nextjs-app-router-loading-04
  answer: |
    Adding `loading.tsx` to a segment tells the router to wrap that segment's children in an
    automatically created React `<Suspense>` boundary whose fallback is your loading UI.
    Mechanically:
    - During server render, the router streams the rest of the route (shell, static parts,
      sibling content) immediately, emits the fallback HTML for the suspended segment, and
      later streams in the resolved content as an inline completion that replaces the
      fallback in place. No waiting for the slow data before first paint.
    - On client-side navigation into that segment, the same boundary shows the fallback while
      the new RSC payload resolves.
    - It composes with nesting: `loading.tsx` files at several levels create several,
      independently resolving boundaries.

    Practical notes: the file is a plain (usually synchronous) component, takes no props, and
    is best used for skeletons that match final layout to limit CLS. Because the boundary is
    implicit and covers the whole segment, use it for "this region may be slow" rather than
    for fine-grained placement - explicit `<Suspense>` gives you per-component control.
    `loading.tsx` only helps if something inside actually suspends (an awaited fetch, a lazy
    component); a fully synchronous fast page will never show it.

- id: nextjs-server-components-default-01
  answer: |
    In the App Router every component is a **Server Component by default**. Their code runs
    only on the server, can read files/DB/secrets directly, and ships to the browser only as
    serialized RSC payload (rendered descriptions), never as JavaScript.

    `"use client"` is a file/module-level directive (must appear before any other statement
    except comments/other directives). It does not mean "this component is interactive"; it
    marks a **module boundary**: that module, and everything it transitively imports, joins
    the Client Bundle, is pre-rendered where possible and hydrated/interactive in the browser,
    and may use state, effects, refs, browser APIs, and event handlers.

    Consequences worth remembering:
    - Anything imported *into* a `"use client"` file becomes client code - so keep heavy
      server-only logic and data access out of client modules, or pass it in as props.
    - A `"use client"` module cannot import a Server Component and render it; you pass server
      content in via `children`/props instead.
    - Client Components must still be usable on the server for initial HTML, so guard truly
      browser-only code (`window` access, browser-only libs) behind effects or dynamic
      imports with `ssr: false`.
    - `"use server"` is a different axis: it marks individual functions as server-executed,
      not whole modules as client code.

- id: nextjs-server-components-hooks-02
  answer: |
    A Server Component is not a persistent interactive entity. It executes once on the server
    during render, produces a serialized RSC payload, and is discarded; there is no hydrated
    instance on the client for that module. Therefore:
    - `useState`/`useReducer`/`useEffect`/context consumers need a client component instance,
      a render loop, and an effect scheduler - none exist for server-rendered modules.
    - `onClick` (or any DOM event handler) requires an event system bound to hydrated DOM in
      the browser; server modules have no DOM and no hydration runtime attached to them.
    - `window`, `document`, `localStorage`, `navigator` simply do not exist in the Node runtime
      where Server Components run.

    Fixes:
    - Extract the interactive piece into a `"use client"` component and keep it as small as
      possible; pass serializable props (or `children`) from the parent Server Component.
    - Keep data fetching and secret access in the Server Component and hand results down.
    - For browser-only libraries, dynamically import them inside the client component with
      `{ ssr: false }` or load them in an effect.
    - If you only need a value that varies per request (pathname, query), read it server-side
      from `params`/`searchParams`/`headers()`/`cookies()` instead of a hook.
    - Remember Client Components still SSR by default, so any `window` use during that
      render must be deferred to an effect or guarded.

- id: nextjs-server-components-props-03
  answer: |
    Props crossing the Server -> Client boundary travel as a serialized RSC payload, so they
    must be serializable.

    Generally supported: primitives (string, number, boolean, null, undefined), plain objects
    and arrays, `Date`, `RegExp`, `Map`/`Set`, `Promise`, React elements (already-rendered
    server subtrees), and functions **only** when they are Server Actions (`"use server"`),
    which cross as references/endpoints rather than implementations.

    Not supported: class instances with methods, arbitrary closures/functions, `Symbol`,
    weak collections, and other non-serializable runtime objects. Passing them throws a
    serialization error at the boundary - a common bug is passing a helper function or a DTO
    class from server to client.

    Idiomatic pattern for keeping server-rendered content inside a client component:
    composition via `children` (or a named node prop). The parent Server Component renders
    the server-only subtree and hands it in:

    ```tsx
    // server
    <ClientPanel>
      <ExpensiveServerReport />
    </ClientPanel>

    // "use client"
    export function ClientPanel({ children }: { children: React.ReactNode }) {
      const [open, setOpen] = useState(false);
      return <div onClick={() => setOpen(!open)}>{open && children}</div>;
    }
    ```

    The `children` slot stays a Server Component; the client component controls *when* it is
    shown/hidden without owning its rendering. Alternatives: pass a rendered React element as
    a prop, or lift interactivity into a thin client wrapper around server-rendered markup.

- id: nextjs-data-fetching-rsc-01
  answer: |
    Fetch where you need it. In App Router, Server Components are `async` functions, so you
    `await` your data sources directly in the component (or in a helper it calls):

    ```tsx
    export default async function Page() {
      const posts = await db.post.findMany();   // or await fetch(...)
      return <PostList posts={posts} />;
    }
    ```

    Because rendering happens on the server per request (or at build time when static), you
    never need an intermediate API layer just to move data to the client - the RSC payload
    carries it.

    What replaces the old APIs:
    - `getServerSideProps` -> ordinary async rendering in Server Components, optionally made
      per-request with `cache: 'no-store'`, `export const dynamic = 'force-dynamic'`, or by
      reading `cookies()`/`headers()`/`searchParams`.
    - `getStaticProps` -> build-time prerendering plus `generateStaticParams`, with caching
      controlled by `fetch` options (`next: { revalidate }`, `cache`), `export const
      revalidate`, or `unstable_cache`/`use cache` for cached fragments.
    - Mutations that used to be `pages/api` POSTs -> Server Actions or `route.ts` handlers.

    Data-fetching libraries (React Query, SWR, axios) are still fine, but mostly for client
    components; on the server, colocated `fetch`/DB calls are the norm.

- id: nextjs-data-fetching-nogssp-02
  answer: |
    The waterfall comes from `await`ing sources one after another. Two complementary fixes:

    1) Kick off promises before awaiting, then await together:

    ```tsx
    const profileP = fetchProfile();
    const postsP = fetchPosts();
    const commentsP = fetchComments();
    const [profile, posts, comments] = await Promise.all([profileP, postsP, commentsP]);
    ```

    Never `await` inside a loop over independent items - build the promise list first.

    2) Prefer splitting into sibling async Server Components, each awaiting only its own
    data, and let React stream them. Independent components suspend independently, so the
    server fires their fetches concurrently and the browser receives fast sections first:

    ```tsx
    export default function Page() {
      return (
        <>
          <Header />                              {/* fast */}
          <Suspense fallback={<PostsSkeleton />}><Posts /></Suspense>
          <Suspense fallback={<SidebarSkeleton />}><Sidebar /></Suspense>
        </>
      );
    }
    ```

    This is usually the better architecture: smaller components, better streaming, and no
    manual coordination. Use `Promise.allSettled` when partial failure is acceptable, and
    `React.cache`/dedupe helpers so repeated identical fetches in one render collapse into
    one request. Dedupe alone does not fix a sequential waterfall - only concurrency does.

- id: nextjs-caching-fetch-default-01
  answer: |
    It depends on the major version, and this is the single most common source of confusion.

    - Next.js 13 (App Router) and Next.js 14: **yes**, `fetch` was cached by default. The
      effective default behaved like `cache: 'force-cache'`, and requests were stored in the
      Data Cache and reused across requests/deployments unless you opted out with
      `cache: 'no-store'`, `next: { revalidate: 0 }`, or the request used a dynamic API
      (cookies/headers) that forced dynamic rendering.
    - Next.js 15: **no**, `fetch` is no longer cached by default. The default moved to
      `cache: 'no-store'`-like behavior, so each request hits the origin unless you opt in.

    Opting in (either version):

    ```ts
    await fetch(url, { next: { revalidate: 60 } });            // ISR-like, taggable
    await fetch(url, { cache: 'force-cache' });                // cache indefinitely
    await fetch(url, { cache: 'no-store' });                   // always fresh
    ```

    Remember the two layers are distinct: fetch-level caching (Data Cache) and route-level
    caching (Full Route Cache / prerender). A cached fetch does not by itself make a route
    static, and an uncached fetch inside a statically rendered route can still make the route
    dynamic depending on version and options.

- id: nextjs-caching-layers-02
  answer: |
    Four main layers, plus dedupe/memoization:

    1. **Router Cache** - client-side, in-memory. Stores RSC payloads and rendered segments
       for routes you have visited or prefetched, so back/forward and repeat navigations are
       instant without a network round trip. Lives for the page session; entries age out
       (Next 15 exposes configurable `staleTimes`, defaults roughly 30s dynamic / 300s
       static), and it is cleared by revalidation, `router.refresh()`, hard reloads, or
       deploys.
    2. **Full Route Cache** - server/CDN. Holds the prerendered HTML and RSC payload of
       statically generated routes. Served without invoking your render logic (Vercel serves
       from its CDN; self-hosted from the build output). Invalidated on rebuild or on-demand
       revalidation.
    3. **Data Cache** - holds cached `fetch()` responses keyed by URL plus cache options and
       tags. Persisted locally in `.next/cache/fetch-cache` and, on Vercel, in the Data Cache
       that survives restarts and deployments. This is what `next: { revalidate }` and
       `tags` govern.
    4. **Prerendered/Generated artifacts** - static assets, `sitemap.xml`, `robots.txt`,
       OG images, etc., produced at build time.

    Plus: **request-scoped memoization** (`React.cache`, or `use cache`-style fragment
    caching in recent versions) dedupes identical fetches within a single render pass - it is
    not persisted across requests, so it complements rather than replaces the layers above.

- id: nextjs-caching-revalidate-03
  answer: |
    `revalidate` is a TTL in seconds for cached output. Once elapsed, the next request treats
    the entry as stale: Next serves the stale copy and regenerates in the background
    (stale-while-revalidate), then serves the fresh version afterwards. It can be set per
    `fetch` (`next: { revalidate: 60 }`), per route (`export const revalidate = 60`, or
    `false`/`0` to disable caching), or globally via headers on the platform.

    Difference from fully static content:
    - Fully static (`dynamic = 'force-static'`, no revalidate, no dynamic inputs): the HTML is
      prerendered at build time and served verbatim. It changes only on a rebuild/redeploy or
      explicit on-demand invalidation. Cheapest, fastest, but stale by definition until then.
    - ISR (`revalidate > 0`): the route is still prerendered and CDN-delivered, but Next
      periodically regenerates it from live data without a full rebuild, so content can age
      out automatically. Requires a refetchable data source; costs a regeneration per period
      per route; introduces a window where users see slightly old data.

    Rule of thumb: use ISR when content changes on its own schedule (catalog, blog, docs);
    use on-demand revalidation (`revalidatePath`/`revalidateTag`) when changes are
    user-initiated and must land instantly.

- id: nextjs-caching-ondemand-04
  answer: |
    Both come from `next/cache` and are `async`; both invalidate cache entries so the next
    request regenerates them. Neither returns new data - they are pure invalidation signals.

    - `revalidatePath(path, type?)` - invalidates everything cached for a route path (and
      layouts that include it). `type` is `'page'` (default) or `'layout'`. Coarse, path
      oriented: good when you know exactly which page changed.
    - `revalidateTag(tag)` - invalidates every cached entry associated with a tag. Tags are
      attached at fetch time: `fetch(url, { next: { tags: ['posts'] } })`, or via cached
      helpers. Fine-grained and data-oriented: better when many routes depend on the same
      entity.

    Where to call them: on the server, in the code path that performs the mutation - i.e.
    inside a Server Action after a successful write, or in a `route.ts` handler for POST/PUT/
    PATCH/DELETE. They must not be called from Client Components.

    Typical shape:

    ```ts
    "use server";
    export async function createPost(formData: FormData) {
      // validate, authorize, write to DB
      revalidateTag('posts');
      revalidatePath('/posts');
    }
    ```

    Notes: call them *before* any `redirect()`, since redirect throws and skips subsequent
    code. Recent versions also add `refresh()` to re-render the currently displayed route
    in place. Invalidate broadly enough - missing a tag/path is the usual cause of "stale
    after edit" bugs.

- id: nextjs-caching-segment-config-05
  answer: |
    Route Segment Config is exported as constants from `page.tsx`, `layout.tsx`, or
    `route.ts`, and applies to that segment (some options inherit downward).

    - `export const dynamic`: controls prerendering/caching eligibility for the segment.
      Values: `'auto'` (default - decide automatically), `'force-dynamic'` (never prerender,
      render per request, equivalent to opting the whole route out of caching),
      `'force-static'` (require static output; error if impossible), `'error'` (fail the
      build if the route would be dynamic).
    - `export const revalidate`: `false`/`0` disables caching for the route (dynamic,
      per-request); a positive number enables ISR with that TTL. Setting it on a layout
      affects its children.
    - Related: `dynamicParams` (`true` default lets unseen `[param]` values render on demand
      and be cached; `false` restricts to `generateStaticParams` and 404s otherwise),
      `fetchCache`, `runtime`, `maxDuration`, `preferredRegion`.

    When to use `dynamic = 'force-dynamic'`:
    - The response is user- or request-specific and must never be shared: dashboards,
      account pages, anything gated by `cookies()`/auth.
    - Data must reflect the database immediately and you cannot rely on tag invalidation
      covering every path.
    - You are debugging accidental static caching, or want to guarantee a webhook/BFF endpoint
      always executes.

    Cost: you lose CDN caching and prerendering, so TTFB rises and origin load increases -
    prefer targeted `cache: 'no-store'` fetches or PPR-style splits before blanket opt-outs.

- id: nextjs-rendering-static-dynamic-01
  answer: |
    At build time Next attempts to prerender every route. A route ends up **statically
    generated** when its render can complete with only build-time-available information: no
    unconditional use of dynamic APIs (`cookies()`, `headers()`, `searchParams`,
    `draftMode()`), no uncached/`no-store` fetches that vary per request, no
    `dynamic = 'force-dynamic'`, and no runtime-dependent branches. Its HTML/RSC payload is
    emitted into the build and served from the CDN/static output.

    A route becomes **dynamically rendered** when rendering requires per-request data: it
    reads cookies/headers/searchParams, awaits a non-cached fetch, uses `force-dynamic`, or
    sets `revalidate: false`. Then the function runs on each request (or on cache miss with
    ISR when `revalidate > 0`).

    Nuances:
    - The build output labels each route `○ Static`, `● SSG`, `ƒ Dynamic`, or `ISR`; that is
      the authoritative check.
    - Conditional dynamic-API usage still forces dynamic rendering for the whole route once
      reached; that is why reading `cookies()` "just in case" at the top of a layout silently
      deoptimizes everything beneath it.
    - With `generateStaticParams` you choose which dynamic paths prerender; `dynamicParams`
      decides whether unknown params still render on demand.
    - Partial Prerendering (experimental, newer versions) mixes a static shell with dynamic
      holes streamed per request.

- id: nextjs-rendering-static-params-02
  answer: |
    `generateStaticParams` enumerates the concrete values for dynamic segments so those paths
    can be prerendered at build time. It lives in the segment (or a layout) and returns an
    array (or a Promise of one) of objects whose keys match the dynamic segment names:

    ```tsx
    // app/blog/[slug]/page.tsx
    export async function generateStaticParams() {
      const posts = await db.post.findMany({ select: { slug: true } });
      return posts.map((p) => ({ slug: p.slug }));
    }
    ```

    For nested dynamic routes you return nested objects, e.g.
    `[{ locale: 'en', slug: 'a' }, ...]`. It runs only on the server, can be async, and must
    return serializable data.

    Interaction with `dynamicParams`: default `true` means paths not listed here still render
    on demand and get cached; `dynamicParams = false` limits serving to the enumerated set and
    returns 404 for anything else - useful for finite catalogs or to prevent unbounded
    on-demand generation from crawler-discovered URLs.

    Pages Router equivalent: `getStaticPaths`, which returned `{ paths, fallback }` where
    `fallback: false` == prerender all and 404 unknown, `true` == serve placeholder then
    populate in background, `'blocking'` == render on first request and cache. `dynamicParams`
    approximates the `fallback` choice, though not identically.

- id: nextjs-rendering-dynamic-apis-03
  answer: |
    In Next.js 15 these became async to enable streaming and Partial Prerendering:

    - `cookies()`, `headers()`, `draftMode()` from `next/headers` now return Promises.
    - The `params` and `searchParams` arguments of pages, layouts, and route handlers are now
      Promises (typed `Promise<{...}>`), so you `await` them before destructuring. An eslint
      rule enforces this.

    Why: previously, touching any of these had to synchronously bail the whole route out of
    static optimization, because the framework could not know what you needed until you read
    it. Making them lazy lets Next defer the decision: a route can ship a prerendered static
    shell and only render the "hole" that consumed the dynamic value per request. Deferring
    the read to the deepest component that actually needs it therefore preserves maximum
    static coverage.

    Effect of reading them in a page: it opts that route (and, if done in a layout, its
    descendants) into dynamic rendering - no Full Route Cache entry, per-request execution,
    and loss of PPR/static-shell benefits if read high in the tree. Reading `searchParams` in
    a page also historically forced client-side rendering of that page unless wrapped in
    Suspense, so gate it behind a boundary. Net guidance: keep dynamic reads as local as
    possible, and prefer passing values down over broad layout-level reads.

- id: nextjs-server-actions-useserver-01
  answer: |
    `"use server"` marks a function as a **Server Action**: it executes on the server, and the
    compiler replaces it with a reference plus a generated, encrypted action ID that the
    client invokes over an HTTP POST. That lets you mutate from forms or client components
    without authoring an API route, with built-in progressive enhancement (works with JS
    disabled when used as a form `action`).

    Differences from `"use client"`:
    - Scope: `"use client"` marks a **module boundary** (that file and its imports join the
      client bundle). `"use server"` marks an individual **function boundary** - the rest of
      the module stays wherever it belongs.
    - Direction: `"use client"` moves execution *to the browser*; `"use server"` moves
      execution *to the server*.
    - Granularity: `"use server"` can be applied at file top level (then the file may only
      export async functions) or inline inside an async function body to wrap specific
      operations. `"use client"` is strictly file-level.
    - Both are compile-time directives interpreted by the RSC/bundler transform, not runtime
      switches; neither implies the other, and a Server Action can be imported into a client
      component and passed as a prop.

    Security note implied by the design: because the action is reachable by POST to a known
    ID, it is a public endpoint - it needs its own authorization and validation (see the
    security question).

- id: nextjs-server-actions-mutation-02
  answer: |
    Canonical flow:

    1) Define the action. Separate file (shared by several forms) or inline in a Server
       Component:

    ```ts
    // app/posts/actions.ts
    "use server";
    import { revalidatePath } from "next/cache";
    import { z } from "zod";

    const Schema = z.object({ title: z.string().min(3).max(120) });

    export async function createPost(formData: FormData) {
      const parsed = Schema.safeParse({ title: formData.get("title") });
      if (!parsed.success) return { error: "Invalid title" };
      // requireUser() -> authorize
      await db.post.create({ data: { title: parsed.data.title } });
      revalidatePath("/posts");
      redirect("/posts");
    }
    ```

    2) Wire it to a form - simplest and most robust:

    ```tsx
    <form action={createPost}>
      <input name="title" />
      <button type="submit">Create</button>
    </form>
    ```

    With a plain `action`, the browser submits natively, Next runs the action on the server,
    revalidation/refetch delivers new data, and any `redirect()` is followed. Pending state is
    available via `useFormStatus` in a child of the form.

    3) For inline UX (no navigation, field-level errors), use action state:
    `useActionState(createPost, initialState)` (formerly `useFormState`) returning
    `[state, formAction, isPending]`, bind `formAction` to the form, render `state.error`.
    Wrap manual invocations in `startTransition` so React tracks pending/UI updates. Optimistic
    updates via `useOptimistic` when you want instant feedback.

    4) Update UI: rely on `revalidatePath`/`revalidateTag` plus the resulting re-render
    (preferred), or optimistically patch local state. Errors you want displayed should be
    returned as state rather than thrown; unexpected throws surface as 500s handled by the
    nearest `error.tsx`.

- id: nextjs-server-actions-security-03
  answer: |
    The trap: an action *looks* like an imported local function, so it feels internal and
    trusted. In reality Next compiles it into a publicly addressable POST endpoint identified
    by an obfuscated action ID embedded in the page/form. Anyone who obtains that ID - by
    viewing source, replaying a captured request, or guessing - can invoke it directly,
    bypassing your UI entirely. Obfuscation is not authentication, and cross-origin protection
    (Next checks the `Origin`/`Host` headers on action POSTs) is a baseline mitigation, not a
    substitute for your own controls.

    Therefore treat every Server Action like an untrusted public API route and, inside the
    action itself (never relying on client-side checks):
    - Authenticate the session and authorize the specific operation and resource (ownership,
      role, tenant scope) - prevent IDOR by validating that the target ID belongs to the caller.
    - Validate and sanitize all input: parse with a schema (zod/yup), whitelist allowed fields
      instead of spreading `formData` into the ORM (mass assignment), enforce lengths/enums,
      and normalize types.
    - Never trust client-supplied prices, roles, flags, IDs, or redirect targets; derive
      sensitive values server-side.
    - Rate-limit / add idempotency keys for destructive or expensive operations; debounce
      duplicate submissions.
    - Be careful with redirects (avoid open redirects), with error messages (do not leak
      internals or stack traces), and with what you return to the client (no secrets, no PII
      beyond what is needed).
    - Keep side effects minimal and transactional; log with correlation IDs for abuse review.

- id: nextjs-route-handlers-basics-01
  answer: |
    A Route Handler is a file named `route.ts` (or `.tsx`/`.js`) inside `app/` that implements
    custom request handling for a path. You export one function per HTTP verb -
    `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS` - each taking a Web `Request`
    (plus a context object with `params` in Next 15) and returning a Web `Response`. Optional
    segment configs (`dynamic`, `revalidate`, `runtime`, `maxDuration`, `preferredRegion`) sit
    alongside.

    It replaces the Pages Router's `pages/api/**` catch-all API routes: same idea, but
    Web-standard Request/Response instead of NextApiRequest/NextApiResponse, file-based rather
    than directory-driven, and colocated with App Router routes. Old `pages/api` files still
    work for existing apps but are the legacy pattern. A folder cannot contain both `route.ts`
    and `page.tsx`.

    Handlers run on the server; choose Node (default) or Edge with
    `export const runtime = 'edge'`. `next/server` supplies helpers such as `NextResponse`,
    `ImageResponse`, `userAgent`, `ip`, and typed extensions on the request.

    Typical uses: webhooks, public/private JSON APIs, mobile backends, OAuth callbacks, form
    submissions when you want a real endpoint, sitemaps/feeds, dynamic OG images, and proxy/BFF
    endpoints that hide third-party credentials.

- id: nextjs-route-handlers-caching-02
  answer: |
    Again version-dependent, and this flipped alongside `fetch`:

    - Next.js 14 and earlier: `GET` (and `HEAD`) Route Handlers **were cached by default**. If
      the handler used no dynamic APIs and did not opt out, its response was computed at build
      time and served statically, like a static page. Non-GET methods were never cached.
    - Next.js 15: `GET` Route Handlers are **not cached by default** - they execute per request,
      consistent with the `fetch` default change.

    How to opt into caching:
    - Static: `export const dynamic = 'force-static'` (optionally combined with
      `export const revalidate = N` for ISR-style periodic regeneration).
    - Per-fetch: cache downstream calls with `fetch(url, { next: { revalidate: 60, tags: [...] } })`.
    - Explicitly opt out (either version): `export const dynamic = 'force-dynamic'`, or
      `cache: 'no-store'` on the fetches, or read `cookies()`/`headers()`.

    Caveats: caching a GET handler means clients can receive a snapshot older than your data;
    combine with `revalidateTag`/`revalidatePath` after mutations, and remember `private,
    no-store` semantics matter for authenticated responses - never serve user-specific data
    from a shared cache. Also note the Router Cache on the client can still hold prior
    responses for navigations, independent of this setting.

- id: nextjs-route-handlers-methods-03
  answer: |
    Signature (Next 15):

    ```ts
    // app/api/posts/[id]/route.ts
    import { NextResponse } from "next/server";

    export async function GET(
      request: Request,
      ctx: { params: Promise<{ id: string }> }
    ) {
      const { id } = await ctx.params;              // dynamic segment (await in v15)
      const url = new URL(request.url);
      const q = url.searchParams.get("q");          // query string
      const body = await request.json();            // body: POST/PUT/PATCH
      return NextResponse.json({ id, q });
    }
    ```

    - Body: consume once, choose by content type - `request.json()`, `request.formData()` for
      multipart/urlencoded, `request.text()`, or `request.arrayBuffer()`/`blob()` for uploads.
      The stream is single-use, so store the parsed result if you need it twice. Validate size
      and shape.
    - Query params: `new URL(request.url).searchParams`, or `request.nextUrl.searchParams`
      via the `next/server` type augmentation (gives parsed helpers like `nextUrl.pathname`).
    - Dynamic params: segment naming drives the shape - `[id]` -> `params.id`,
      `[...slug]` -> `params.slug` (array of segments), `[[...slug]]` -> optional array. In
      Next 14 `params` was a plain object; in 15 it is a Promise, so `await` it.
    - Headers/client info: `request.headers`, `request.ip` (Node runtime), or `userAgent(request)`;
      cookies via `await cookies()` from `next/headers` (readable and settable in handlers,
      unlike in Server Components where setting is restricted).
    - Responses: `NextResponse.json(data, { status, headers })`, `Response.json(...)`, or a raw
      `new Response(body, init)`; use `NextResponse.next()`/`redirect()` for passthrough flows.

- id: nextjs-streaming-ssr-01
  answer: |
    Streaming SSR means the server does not wait for the entire component tree to finish
    rendering before responding. It flushes HTML in chunks as soon as each part is ready
    (React's `renderToPipeableStream` under the hood, over chunked transfer encoding). The
    browser receives the shell - layout, nav, headings, skeletons - paints and begins
    hydrating it immediately; when a suspended section resolves, its content arrives in a
    later chunk along with a small inline script that swaps the fallback for the real markup
    in place.

    What it buys over render-then-send:
    - Much lower Time to First Byte and First Contentful Paint; perceived speed improves even
      when total server time is unchanged.
    - Slow queries no longer block the whole page - only the region that depends on them waits.
    - Progressive hydration spreads JS work instead of one big blocking burst.
    - Crawlers still get real HTML content, and users on slow connections see structure sooner.
    - It is the foundation for Partial Prerendering (static shell + streamed dynamic holes) and
      for passing unresolved Promises from Server Components to Client Components, which
      resolve without blocking initial paint.

    Requirements: App Router, plus actual suspension points (`loading.tsx`, `<Suspense>`, or
    awaited async server components positioned so fast content precedes slow content). A page
    with nothing slow gains little.

- id: nextjs-streaming-suspense-02
  answer: |
    Decompose the page so the slow part is its own unit and give it an explicit boundary:

    ```tsx
    // app/page.tsx (fast parts render immediately)
    import { Suspense } from "react";
    import { SlowFeed, FastHeader } from "./components";

    export default function Page() {
      return (
        <>
          <FastHeader />
          <Suspense fallback={<FeedSkeleton />}>
            <SlowFeed />
          </Suspense>
        </>
      );
    }

    // components/slow-feed.tsx
    export async function SlowFeed() {
      const items = await getSlowData();   // suspends; only this region waits
      return <ul>{items.map(...)}</ul>;
    }
    ```

    Key discipline: do not `await` the slow data at the top of the page component before
    rendering the fast parts - that serializes everything again. Push the `await` into the
    child component that needs it. Place fast content earlier in the tree so it flushes first.

    Variants:
    - Use `loading.tsx` in the segment for a zero-code automatic boundary (coarser).
    - Several independent `<Suspense>` boundaries let unrelated slow regions resolve in
      parallel; combine with `Promise.all` *inside* the slow component when it has multiple
      concurrent sources.
    - Match fallback dimensions to final content to avoid layout shift.
    - For client-side slowness, the same pattern applies with `React.lazy`/`dynamic()` plus
      Suspense, or with React Query's `suspend`/`placeholderData`.

- id: nextjs-streaming-boundary-03
  answer: |
    Both create Suspense boundaries; the difference is authorship, granularity, and reach.

    `loading.tsx` (file convention):
    - Automatic and declarative - drop the file in the segment, no code wiring.
    - Wraps that segment's children (page and nested content) as one boundary, applied for both
      server renders and client navigations into the segment.
    - Best for "this whole region may be slow" and for skeleton parity per route.
    - Limits: coarse placement (one fallback for the segment), can only exist at segment
      boundaries, and nested `loading.tsx` files are the only way to get finer granularity.
      It cannot express "show fallback for this widget but not that one" inside a page.

    Explicit `<Suspense fallback={...}>` in your own code:
    - Precise: place boundaries around individual components or subtrees, anywhere in the tree,
      multiple times per page.
    - Tailored fallbacks per region, composed with `React.lazy`/`dynamic()`, and reusable across
      routes because the boundary travels with the component.
    - Works for client-side boundaries too (data fetched in effects, lazily loaded editors).
    - Costs: manual, must be reasoned about for ordering (fast content first), and easy to
      misplace so that a parent `await` defeats it.

    Practical rule: use `loading.tsx` for route-level defaults; use explicit Suspense when a
    single page has several differently-paced regions or when the boundary belongs to a shared
    component.

- id: nextjs-metadata-static-01
  answer: |
    Export a `metadata` object (a plain object or a function returning one) from
    `layout.tsx`/`page.tsx`. It only works in Server Components - Client Components cannot
    export metadata. Next injects the resulting `<title>` and `<meta>`/`<link>` tags into the
    document `<head>`.

    ```tsx
    // app/layout.tsx
    import type { Metadata } from "next";

    export const metadata: Metadata = {
      title: { default: "Acme", template: "%s | Acme" },
      description: "Docs and product site",
      keywords: ["acme", "docs"],
      authors: [{ name: "Acme" }],
      openGraph: { type: "website", siteName: "Acme", title: "Acme", images: "/og.png" },
      twitter: { card: "summary_large_image" },
      robots: { index: true, follow: true },
      alternates: { canonical: "/" },
    };
    ```

    Since Next 14, viewport-related tags are split into a separate `viewport` export
    (`export const viewport: Viewport = { themeColor, width, initialScale }`, or
    `generateViewport`) so that changing theme color does not trigger a full head re-render and
    layout shift. Other supported areas: `icons`, `manifest`, `applicationName`, `formatDetection`,
    `robots`, `verification`, `other` for arbitrary tags, plus `metadataBase` so relative URLs
    (canonical, OG images) resolve to absolutes. Put site-wide values in the root layout and
    route-specific values in the page, where they override inherited fields.

- id: nextjs-metadata-dynamic-02
  answer: |
    Use `generateMetadata`, an async function exported from the same page/layout, which receives
    the awaited route params (and can access parent metadata):

    ```tsx
    // app/blog/[slug]/page.tsx
    import type { Metadata } from "next";

    export async function generateMetadata({
      params,
    }: {
      params: Promise<{ slug: string }>;   // Next 15: awaited
    }): Promise<Metadata> {
      const { slug } = await params;
      const post = await getPost(slug);
      if (!post) notFound();

      return {
        title: post.title,
        description: post.excerpt,
        openGraph: {
          title: post.title,
          description: post.excerpt,
          images: [{ url: post.ogImage, width: 1200, height: 630, alt: post.title }],
          type: "article",
          publishedTime: post.publishedAt,
        },
        alternates: { canonical: `/blog/${slug}` },
      };
    }
    ```

    Notes:
    - `generateMetadata` and a static `metadata` export can coexist; their results are merged.
    - The second argument provides resolvers (`generateMetadata(params, parent)`) to reuse values
      inherited from layouts.
    - Do not fetch in both `generateMetadata` and the page separately; share via a cached
      loader (`React.cache`, tagged fetch) so the data is fetched once.
    - Because metadata generation runs per request for dynamic routes, keep it cheap or cached;
      uncached work here contributes to dynamic rendering.
    - Throwing/`notFound()` here behaves like elsewhere in the segment.

- id: nextjs-metadata-inherit-03
  answer: |
    Metadata is composed hierarchically, like layouts. The root layout supplies site-wide
    defaults; each nested layout and page may override the fields it cares about. Resolution is
    effectively "nearest definition wins," with inheritance filling gaps: a page with no `title`
    inherits its layout's, which inherits the root's. Object fields are merged rather than
    wholesale replaced in most cases (e.g. `openGraph`/`twitter` details combine, with the more
    specific level taking precedence for keys it sets). Relative URLs are resolved against
    `metadataBase`, typically defined once in the root layout.

    `title.template` exists so nested pages do not each have to spell out the suffix. Set it in a
    layout:

    ```tsx
    // app/layout.tsx
    export const metadata: Metadata = {
      title: { default: "Acme", template: "%s | Acme" },
    };

    // app/blog/[slug]/page.tsx
    export const metadata: Metadata = { title: "My Post" };
    // renders: <title>My Post | Acme</title>
    ```

    Rules of thumb: `default` is used when a segment provides no title; `template` is applied to
    child titles that are plain strings; `absolute` (or a title already containing the template
    pattern) suppresses the template so you do not get "X | Acme | Acme". Templates apply per
    level, so a nested layout with its own template overrides the parent's for its subtree.

- id: nextjs-metadata-files-04
  answer: |
    Next supports conventional files in `app/` that either act as static assets or are executed
    to generate a response:

    - Icons: `favicon.ico`, plus `icon.<ext>` and `apple-icon.<ext>` (ico/png/jpg/jpeg/gif/webp/
      svg). Multiple variants yield multiple `<link rel="icon">` tags; the framework sets
      sizes/types automatically.
    - Social images: `opengraph-image.<ext>` and `twitter-image.<ext>` (or `.js/.ts/.tsx/.jsx`
      to generate them). Defaults are sensible (1200x630 for OG); you can export `alt`,
      `size`, and `contentType` from the file.
    - `sitemap.ts`: `export default function sitemap(): MetadataRoute.Sitemap` returning entries
      with `url`, `lastModified`, `changeFrequency`, `priority`; serves `/sitemap.xml`. Add
      `alternates.languages`/`i18n` fields for hreflang.
    - `robots.ts`: `export default function robots(): MetadataRoute.Robots` with `rules`
      (userAgent, allow/disallow), optional `sitemap` and `host`; serves `/robots.txt`.
    - `manifest.ts`: `export default function manifest(): Manifest` for the PWA web app manifest.

    Programmatic generation: the `.tsx/.ts` variants of `icon`/`opengraph-image` receive
    `{ params, contentType }` and return an `ImageResponse` from `next/og`, letting you compose
    text/images per entity (great for per-post OG cards). These generated routes respect segment
    configs like `dynamic`/`revalidate`, so they can be static or ISR.

    Complementary metadata fields belong in the `metadata` export: `metadataBase` (absolute URLs),
    `robots` (noindex/nofollow), `alternates` (canonical, languages), `verification`, `other`.

- id: nextjs-navigation-link-01
  answer: |
    Declarative: import `Link` from `next/link` and give it `href` - usable in both Server and
    Client Components (it is a client-aware component internally). Imperative: in Client
    Components use `useRouter()` from `next/navigation` (`push`, `replace`, `back`, `forward`,
    `refresh`, `prefetch`); on the server use `redirect()` or `permanentRedirect()`, and in
    Server Actions call `redirect()` after the mutation.

    What `<Link>` does beyond `<a>`:
    - Intercepts the click and performs a client-side transition: fetches the target route's RSC
      payload and swaps only the changed segments, without a full document reload. Layout state,
      provider context, and untouched component state survive.
    - Prefetches the destination in the background based on viewport visibility, so navigation
      usually feels instant. You can tune or disable it with `prefetch`.
    - Integrates with the Router Cache and history management (`replace`, scroll restoration
      control via `scroll`).
    - Renders a real `<a>` underneath (crawlable, modifier-click friendly, middle-click opens new
      tab) unless you use `legacyBehavior` for Pages-Router-style custom anchors.

    A plain `<a>` triggers a genuine browser navigation: new document, all assets and client
    state lost, full server render, no prefetch. Use `<a>` only for external origins or
    downloads.

- id: nextjs-navigation-hooks-02
  answer: |
    They come from `next/navigation`: `useRouter`, `usePathname`, `useSearchParams`,
    `useParams`, `useSelectedLayoutSegment`, `useSelectedLayoutSegments`, plus utilities like
    `useReportWebVitals` and `useServerInsertedHTML`.

    Why they fail in a Server Component: they are React hooks that read a client-side router
    context - browser history, the subscription to route changes, the current pathname/search
    held in memory by the router that lives in the page's JavaScript. A Server Component runs
    only on the server, in Node, where there is no `window`, no history object, no hydrated
    component instance, and no hook lifecycle. Calling them therefore throws (the familiar
    "you're importing a component that needs ... useState / it only works in a Client
    Component" family of errors) or is unusable by construction.

    Fixes:
    - Extract the consuming piece into a `"use client"` component and pass what it needs down;
      keep it narrow so the client boundary stays small.
    - Or read the server-side equivalents: `params` and `searchParams` props on pages/layouts,
      `headers()`, `cookies()`, or the incoming URL in a route handler.
    - Note `useSearchParams()` in a statically rendered page requires a Suspense boundary,
      otherwise the whole page is forced to render on the client; `usePathname`-driven UI has
      the same caveat.

- id: nextjs-navigation-redirect-03
  answer: |
    `redirect(url)` and `notFound()` signal control flow by **throwing** special internal errors
    (`NEXT_REDIRECT`, `NEXT_NOT_FOUND`) that Next intercepts while handling the request.

    - `redirect(url)` aborts the current render/action and returns an HTTP redirect the browser
      follows - temporary by default (307), with `permanentRedirect()` issuing 308. In recent
      versions it accepts a second argument controlling whether the client router pushes or
      replaces the history entry. Usable in Server Components (auth gates, locale prefixes),
      layouts, route handlers, and Server Actions.
    - `notFound()` aborts rendering and causes Next to render the nearest `not-found.tsx`
      (walking up segments to the root one if absent) with a 404 status. Root-level
      `not-found.tsx` also serves as the catch-all for unmatched routes.

    Gotchas:
    - Because they throw, wrapping them in `try/catch` that swallows the error breaks the flow -
      the redirect silently never happens. Keep them outside try blocks, or rethrow.
    - Nothing after the call executes; it is not a return. Structure code accordingly (finish DB
      writes and cache invalidation *before* redirecting).
    - They cannot be used once the response has started streaming / headers are sent; a late
      call surfaces as an error instead of a redirect.
    - In Server Actions, redirect ending the action is intentional and safe; in Client
      Components use `router.push/replace` instead.
    - `notFound()` inside a route handler is not the same mechanism - return a 404 `Response`
      there.
    - Guard against redirect loops and open redirects (validate external targets).

- id: nextjs-navigation-action-redirect-04
  answer: |
    Call `redirect()` from `next/navigation` inside the Server Action, after the work succeeds:

    ```tsx
    "use server";
    import { redirect } from "next/navigation";
    import { revalidatePath } from "next/cache";

    export async function createProject(formData: FormData) {
      // validate + authorize
      const project = await db.project.create({ data: {...} });
      revalidatePath("/projects");     // before redirect - order matters
      redirect(`/projects/${project.id}`);
    }
    ```

    The thrown redirect propagates out of the action; Next converts it into a redirect response
    that the client router honors as a soft navigation, so you normally do **not** also call
    `router.push` on the client. With `<form action={createProject}>` this works with or without
    JavaScript.

    Watch out for:
    - Ordering: `redirect` throws, so any `revalidatePath`/`revalidateTag`, logging, or cleanup
      after it never runs. Put invalidation first.
    - Do not wrap the redirect in a broad `try/catch` meant for domain errors - you would eat
      the redirect. Catch specific errors, or rethrow unknown ones.
    - Validation failures should be returned as action state (`useActionState`, formerly
      `useFormState`) so the form can display field errors, not converted into redirects.
    - Paths are relative to the app (respecting `basePath`); validate any user-supplied target
      to avoid open redirects.
    - In Client Components (outside an action), use `router.push/replace` instead; `redirect()`
      there is not the right tool.
    - If you use optimistic UI or `useFormStatus`, remember pending state ends when the redirect
      completes; ensure the destination page does not immediately 404 because revalidation has
      not yet propagated.
```
