# react knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: react-recon-keys-01
  answer: |
    React uses keys to match the elements you rendered last time with the
    elements you render this time, so it can decide which items moved, were
    added, or were removed. A stable, unique key lets React reuse existing
    component instances and their state instead of tearing them down.

    The array index is a bad key because it is positional, not identity. If the
    list is reordered, filtered, or prepended to, the same item gets a
    different index. React then treats it as a different item: it unmounts and
    remounts components, losing local state (input text, focus, scroll,
    animation) and doing unnecessary DOM work. Index keys are only acceptable
    for a fully static list that is never reordered or edited.

- id: react-recon-diff-02
  answer: |
    React reconciles by comparing the element type and key at each position in
    the tree.

    - Same component/DOM type and same key -> reuse the existing instance and
      update its props/state (no remount).
    - Different type (even if it renders the same output) -> unmount the old
      instance and mount a new one, discarding its state.
    - For lists, keys are compared among siblings: a key that disappears means
      removal, a new key means mount, and a key that stays with a new position
      means move (the instance is kept, only the DOM position changes).

    Changing a component's type or its key is therefore the idiomatic way to
    force a fresh mount.

- id: react-recon-remount-03
  answer: |
    Give the form a `key` derived from the selected user, e.g.
    `<Form key={user.id} user={user} />`. When the key changes, React treats it
    as a different element, unmounts the old instance, and mounts a new one, so
    all internal state (inputs, dirty flags, focus) is reset to initial values.

    This is preferred over manually clearing state in an effect, because it is
    declarative, avoids an extra render cycle, and cannot get out of sync with
    the prop.

- id: react-hooks-rules-01
  answer: |
    The Rules of Hooks:
    1. Only call hooks at the top level of a component or custom hook — never
       inside conditions, loops, or nested functions.
    2. Only call hooks from React functions (components or custom hooks), never
       from plain JavaScript.

    Why conditionals break it: React does not identify hook state by name. It
    stores each hook's state in an ordered list attached to the component's
    fiber and matches them up by the order they were called. If a hook is
    skipped on one render but runs on the next, every subsequent hook shifts by
    one slot. React then reads the wrong state, or throws
    "Rendered more hooks than during the previous render." The rule exists so
    the call sequence is identical on every render.

- id: react-hooks-updater-02
  answer: |
    `setCount(count + 1)` reads `count` from the closure captured when the
    render happened. If you call it several times in one event handler, every
    call sees the same captured value, so all of them compute the same result
    and the final state only advances by one. This is the classic stale-closure
    problem.

    The functional form, `setCount(c => c + 1)`, hands React the previous state
    directly instead of relying on the captured variable. React applies updates
    in order against the latest queued state, so ten calls correctly increment
    by ten. Use the updater form whenever the next state depends on the
    previous one.

- id: react-hooks-memo-03
  answer: |
    `useMemo(fn, deps)` caches the *result* of calling `fn`; `useCallback(fn,
    deps)` caches the *function object itself* (it is equivalent to
    `useMemo(() => fn, deps)`).

    Memoizing helps only when referential equality or re-computation cost
    actually matters:
    - Passing a stable callback/object into a `React.memo`-ized child so it
      does not re-render because of a new function identity.
    - Using the value in a dependency array of another hook or effect.
    - Genuinely expensive computation that would otherwise run on every render.

    It hurts when misused: adding `useMemo`/`useCallback` everywhere adds code
    and memory overhead for no gain, and a cheap value re-created each render
    is usually fine.

- id: react-hooks-reducer-04
  answer: |
    Reach for `useReducer` when:
    - The next state depends on the previous state in a non-trivial way
      (complex transitions, multiple related fields).
    - State is an object or has several sub-values that change together, and you
      want one action to update them atomically.
    - You want the update logic isolated, named, and testable outside the
      component.
    - The same set of actions is dispatched from many places (e.g. a form, a
      workflow, a game state machine).

    `useState` is simpler and fine for a single independent value with
    straightforward updates.

- id: react-hooks-use-05
  answer: |
    `use` is the React 19 API for reading a resource during render. It accepts a
    Context object (like `useContext`) or a Promise/thenable (like a
    server-rendered or cached fetch).

    How it differs from the other hooks:
    - It can be called conditionally and inside loops, unlike every other hook,
      so it does not have to follow the Rules of Hooks ordering.
    - It can be called inside async functions (with the usual caveats about
      awaiting).
    - It works in Server Components, where `useState`/`useEffect` do not.
    - When given a Promise, it does not return a value immediately; it throws
      the promise so a `<Suspense>` boundary can show a fallback, and it can be
      wrapped in `try/catch` for errors.

    It is a read-only "consume a resource" primitive, not a state primitive.

- id: react-effects-deps-01
  answer: |
    The dependency array must contain every value from component scope that the
    effect reads and that can change between renders: props, state, and
    variables/functions defined in the component body. Setter functions from
    `useState` are stable and can be omitted. Values that are module-level
    constants or refs do not need to be listed.

    If you omit a used value, the effect closes over a stale copy of it. The
    effect will not re-run when that value changes, so it keeps operating on old
    data — stale subscriptions, wrong timers, and UI that silently drifts out of
    sync. The `exhaustive-deps` ESLint rule exists to catch exactly this. Do not
    silence it; add the missing dependency or restructure the code.

- id: react-effects-cleanup-02
  answer: |
    The cleanup function returned from an effect runs:
    - Before the effect runs again because its dependencies changed.
    - When the component unmounts.

    It is required for anything that creates a side effect outside React:
    subscriptions, event listeners, timers, IntersectionObservers, AbortController
    signals. Without cleanup you leak the old subscription/timer, and each
    dependency change stacks another one on top, causing duplicate callbacks,
    memory leaks, and state updates on unmounted components. Cleanup makes the
    effect idempotent: tear down the previous run, then set up the new one.

- id: react-effects-misuse-03
  answer: |
    Two common misuses:

    1. Deriving state or transforming data for rendering. If a value can be
       computed from props/state during render, do that inline (or with
       `useMemo`). Setting state inside an effect just to compute it causes an
       extra render, flicker, and a race where the UI shows stale data first.

    2. Responding to user events. "When the user clicks X, do Y" belongs in an
       event handler, not an effect. Effects are for synchronizing with external
       systems (network, DOM APIs, subscriptions), not for reacting to
       interactions React already gave you a callback for.

    A related third case: using an effect to "reset state when a prop changes."
    Prefer a `key` to remount, or handle the reset in the event that caused the
    change.

- id: react-effects-strictmode-04
  answer: |
    In development, React 18+ StrictMode mounts, unmounts, and remounts every
    component once on initial mount. Effects therefore run: setup -> cleanup ->
    setup again.

    The purpose is to surface effects that are not resilient: missing cleanup
    functions, non-idempotent setup, and subscriptions that are never torn down.
    If you see duplicate network requests, duplicate log lines, or doubled
    subscriptions, it means your effect assumes it runs exactly once and your
    cleanup is incomplete. The fix is to make the effect idempotent — clean up
    properly so the second run behaves the same as the first. It does not happen
    in production.

- id: react-rsc-boundary-01
  answer: |
    A Server Component renders only on the server. Its output is serialized into
    the HTML/stream sent to the browser; none of its JavaScript ships to the
    client, so it can read files, query a database, or hold secrets safely.

    A Client Component is compiled to JavaScript that runs in the browser. It
    can use state, effects, refs, event handlers, and browser APIs.

    `"use client"` is a directive placed at the top of a file (or module). It
    marks the boundary: everything in that file, and everything it imports,
    becomes part of the client bundle. It does not make the file "a server
    thing" — it explicitly opts the module into the client graph. Conversely,
    files without the directive in a client-boundary app are still Client
    Components unless a framework treats them as server modules; in frameworks
    like Next.js the App Router makes server the default and `"use client"`
    the opt-in.

- id: react-rsc-props-02
  answer: |
    Props crossing from a Server Component into a Client Component must be
    serializable, because they are sent over the wire as data.

    Can cross:
    - Primitives: strings, numbers, booleans, null, undefined.
    - Plain objects and arrays of serializable values.
    - React elements / server-rendered children (passed as the `children` slot,
      rendered on the server and inserted into the client tree).

    Cannot cross:
    - Functions and callbacks (event handlers, closures).
    - Class instances, Date objects in some setups, Map/Set, symbols, or any
      value that cannot be serialized.
    - Server-only resources like database connections.

    If a client component needs behavior, pass serializable data and let the
    client component define its own handlers, or pass a server component as a
    child/slot.

- id: react-rsc-data-03
  answer: |
    In a Server Component you fetch directly in the component body with
    `async/await` — it is just an async function, so you can await a database
    call or `fetch` where you need the data, and render the result immediately.
    Multiple awaits can run in parallel with `Promise.all`.

    Differences from the classic `useEffect` fetch:
    - No client round trip: the data is fetched on the server before the HTML is
      sent, so there is no loading spinner and no second request from the
      browser.
    - No `useState`/`useEffect`/loading-error boilerplate; errors are handled
      with normal try/catch or error boundaries.
    - Secrets and direct DB access stay server-side.
    - Better for SEO and initial paint, since content is in the HTML.
    - It runs per request on the server, so caching/streaming strategies
      (fetch caching, Suspense streaming) matter instead of client-side effect
      deduplication.

- id: react-context-rerender-01
  answer: |
    Because the value object is created inline, it gets a new identity on every
    render of the provider. React compares context values by reference, so a new
    object means every consumer is considered "changed" and re-renders, even if
    `user` and `setUser` are unchanged. With a frequently re-rendering provider
    this cascades into unnecessary renders across the whole tree.

    Fixes:
    - Wrap the value in `useMemo(() => ({ user, setUser }), [user])` so the
      identity is stable unless `user` actually changes.
    - Split into two contexts: one for the value and one for the setter/dispatch
      (the setter is stable, so consumers of it never re-render).
    - Move fast-changing or high-frequency data out of context into a state
      library or store with selector-based subscriptions.

- id: react-context-usage-02
  answer: |
    Context is the right tool for data that is truly app-wide and changes
    relatively rarely: theme, locale, authenticated user, current feature flags,
    dependency-injection style services. It solves prop drilling for values that
    many nested components need but that do not update on every interaction.

    Context is the wrong tool for:
    - High-frequency or rapidly changing state (a clock, live cursors, form
      typing), because every consumer re-renders on each change and there is no
      built-in selector/subscription granularity.
    - Data that only a few siblings need — lift state instead.
    - Cases where you need fine-grained reactivity, derived caching, or
      cross-component coordination; a store (Zustand, Redux, Jotai, signals) or
      a framework data layer is a better fit.

    Rule of thumb: context for "what kind of app am I in," not for "what is
    happening right now."

- id: react-perf-memo-01
  answer: |
    `React.memo(Component)` wraps a component so React skips re-rendering it
    when the props are shallowly equal to the previous props. It is a pure
    render-output optimization.

    It fails to prevent re-renders when:
    - Props are new objects, arrays, or functions created inline on every parent
      render, so shallow equality fails even though the data is the same.
    - The component consumes a context value that changed — memo does not block
      context-driven re-renders.
    - The parent re-renders and passes a new `children` element, which is a new
      object each time.
    - The component has its own state or refs changing internally.

    The usual fix is to stabilize the props with `useMemo`/`useCallback` (or
    move the expensive subtree down), not just to add `memo`.

- id: react-perf-list-02
  answer: |
    Virtualize the list (windowing). Render only the rows currently visible
    plus a small overscan, using a library like `react-window`, `react-virtual`,
    or `@tanstack/react-virtual`.

    Why this beats memoization: 10,000 rows means 10,000 DOM nodes. The cost is
    in layout, paint, memory, and initial mount — not in re-rendering. Memo
    avoids re-rendering components, but the DOM is still huge, so scrolling and
    first paint stay slow. Virtualization reduces the DOM to a few dozen nodes
    regardless of list length, which addresses the actual bottleneck.

    Companion fixes: pagination or infinite scroll, avoiding expensive per-row
    work, and keeping row components cheap.

- id: react-refs-useref-01
  answer: |
    The two main uses of `useRef`:
    1. Accessing a DOM node directly (focus an input, measure an element,
       integrate with a third-party DOM library).
    2. Storing a mutable value that persists across renders but should not
       trigger a re-render — a timer id, the previous value of a prop, a
       "has mounted" flag, an interval handle.

    Mutating `ref.current` does not re-render because a ref is just a plain
    mutable object (`{ current: ... }`) that React creates once per instance.
    React does not track reads or writes to it, so there is no state change to
    schedule a render. That is the point: use it for values the UI should not
    react to. If the UI needs to update, use state instead.

- id: react-refs-forward-02
  answer: |
    Before React 19 you wrapped the child in `React.forwardRef`, which received
    `(props, ref)` and forwarded the ref to a DOM node or another component.

    In React 19, `ref` is a regular prop for function components. You can simply
    write `function Input({ ref, ...props })` and attach it, with no
    `forwardRef` wrapper. `forwardRef` still works but is deprecated in favor of
    the prop form. React 19 also added ref cleanup functions: a ref callback may
    return a function that React calls when the ref is detached.

    For class components, `ref` still works as before, and `React.createRef` /
    callback refs are unchanged.

- id: react-suspense-01
  answer: |
    `<Suspense fallback={...}>` lets you declare a loading state for a part of
    the tree. While any component inside it is "suspended," React shows the
    fallback instead, and swaps in the real content when the suspension
    resolves. It also lets you coordinate multiple children so they appear
    together.

    What actually causes a component to suspend: the component *throws a
    promise* during render. Common sources:
    - `React.lazy(() => import(...))` for code-splitting — throws the import
      promise.
    - Data-fetching libraries or the React 19 `use` API, which throw a promise
      until the data resolves.
    - Framework-provided resources (streaming SSR, async server components).

    It is not triggered by a component simply being slow to render; suspension
    is an explicit signal that something async is not ready yet.

- id: react-suspense-transition-02
  answer: |
    `useTransition` / `startTransition` mark a state update as non-urgent so the
    UI stays responsive during expensive re-renders.

    Without it, a heavy update (filtering a large list, rendering a big table)
    blocks the main thread, and urgent input like typing or clicking feels
    frozen. With a transition, React renders the new content at lower priority
    and keeps showing the old UI until the new one is ready. The hook returns
    `[isPending, startTransition]`, so you can show a pending indicator or keep
    the previous results visible while the transition is in flight.

    Scheduling change: urgent updates (input, clicks) interrupt and preempt
    transition updates; transitions are interruptible and can be abandoned if a
    more urgent update arrives. It also pairs with Suspense so a suspending
    transition can keep the old content instead of flashing a fallback.

- id: react-state-batching-01
  answer: |
    Automatic batching in React 18 means React groups multiple `setState` calls
    into a single re-render, no matter where they originate. In React 17 and
    earlier, only updates inside React event handlers were batched; updates from
    `setTimeout`, promise callbacks, native event handlers, or async code caused
    separate renders. React 18 batches all of them, which reduces renders and
    avoids intermediate inconsistent UI.

    To force a synchronous flush when you genuinely need the DOM updated before
    continuing (for example, measuring layout right after a state change), use
    `flushSync(() => setX(...))` from `react-dom`. It bypasses batching and
    renders immediately, but it is a performance escape hatch and should be rare
    — usually a sign the design needs rethinking.

- id: react-state-lifting-02
  answer: |
    Lift the state up to their closest common ancestor. The parent owns the
    state, passes the current value down to both children as a prop, and passes
    down setter/callback functions so each child can request a change. When the
    parent state updates, both children re-render with the new value and stay in
    sync.

    This is the standard "shared state lives as high as possible" pattern. If
    the ancestor is far away and the data is broadly needed, consider context or
    a store instead of threading props through many levels.

- id: react-state-derived-03
  answer: |
    It is an anti-pattern because the copy can drift out of sync with the prop.
    `useState` only captures the *initial* value; when `items` changes, the
    state does not update, so you render stale data. You would then need an
    effect to synchronize them, which causes an extra render, a flash of old
    content, and potential infinite loops if written carelessly.

    The fix: derive it during render. Compute the value directly in the component
    body, or wrap an expensive computation in `useMemo`:

    ```jsx
    const visible = useMemo(
      () => items.filter(i => i.active),
      [items]
    );
    ```

    If you truly need "reset when a prop changes," use a `key` on the component
    instead of mirroring state. Reserve state for values that genuinely change
    independently of props (user input, async results), not for copies of props.
```
