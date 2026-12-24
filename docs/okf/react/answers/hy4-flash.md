- id: react-recon-keys-01
  answer: |-
    Keys give each list element a stable identity across renders. React uses the key (plus element type) to match old and new fibers during reconciliation, so it can reuse the existing DOM nodes and component instances, preserving their internal state and avoiding needless unmount/remount work.

    The array index is usually a bad key because it identifies position, not the item. When items are inserted, deleted, or reordered, React matches by position and reuses the wrong instance: input values, focus, and local state stay attached to the wrong data item, and DOM updates become unnecessary or incorrect. Index keys are acceptable only for static lists that never reorder, insert, or delete. A stable domain id (item.id) is the right choice.
- id: react-recon-diff-02
  answer: |-
    React compares the previous element and the new element at the same tree position, checking two things: element type and key. If both match, React reuses the existing fiber, component instance (including hooks state), and DOM node, then updates props and re-renders. If the type changes (e.g., div to span, or ComponentA to ComponentB) or the key changes, React unmounts the old subtree — running effect cleanups, discarding state and DOM — and mounts a new instance.

    A subtle consequence: declaring a component function inside another component creates a new function identity on each render, so React sees a new type and remounts the child every time.
- id: react-recon-remount-03
  answer: |-
    Give the form a key tied to the selected user's identity: `<UserForm key={selectedUser.id} user={selectedUser} />`. When the key changes, React treats it as a different element, unmounts the old form (destroying all its internal state and running cleanups) and mounts a fresh one with initial state. This is the idiomatic "reset state on identity change" pattern, much cleaner than syncing state in an effect or manually calling reset for every field.
- id: react-hooks-rules-01
  answer: |-
    Two rules: (1) Call hooks only at the top level of a React function component or a custom hook — never inside conditionals, loops, nested functions, or try/catch. (2) Call hooks only from React function components or custom hooks, not ordinary functions or class components.

    React stores hook state per fiber as an ordered list (linked list of hook objects) and matches each hook call to its slot by call order. A conditional call changes the number or order of hooks between renders, so React either associates stored state with the wrong hook or reads a missing slot. That corrupts state, produces wrong values, or throws errors like "Rendered more hooks than during the previous render". The eslint-plugin-react-hooks rules enforce this statically.
- id: react-hooks-updater-02
  answer: |-
    `setCount(count + 1)` closes over the `count` value from the render in which the handler was created. When multiple updates are queued against that same render (several setState calls in one event, or a callback from a timer/subscription holding a stale closure), each computes `count + 1` from the same stale value, so they overwrite each other instead of accumulating — calling it three times can yield 1 instead of 3.

    The functional updater `setCount(prev => prev + 1)` receives the most recent queued state when React applies the update during the next render, so updates compose correctly regardless of closure age or batching. It is also the right form when the new state depends on previous state and you don't have the latest value in scope.
- id: react-hooks-memo-03
  answer: |-
    `useMemo(compute, deps)` memoizes a computed *value*: it calls compute on mount and only recomputes when a dependency changes. `useCallback(fn, deps)` memoizes the *function reference* itself — conceptually `useMemo(() => fn, deps)` — so the same function object is returned between renders.

    Memoizing helps in two situations: (a) the computation is genuinely expensive (large sort/filter/transform), or (b) a stable reference matters downstream, e.g., passing a callback to a `React.memo` child so its props stay shallowly equal, or using a function/object as a `useEffect` dependency. It does not help for cheap work: memoization itself costs dependency comparisons and retained memory, and inline object/array/function dependencies change every render, making the memo useless. Don't memoize by default; measure first.
- id: react-hooks-reducer-04
  answer: |-
    Reach for `useReducer` when state is non-trivial: multiple sub-values that change together, several distinct action types/transitions, or next state that depends on previous state in complex ways (state machines, undo/redo, wizard or form state with validation). It lets you extract the update logic into a pure reducer function outside the component, making it easier to read, test, and reuse. `dispatch` also has a stable identity, so you can pass it down to deeply nested children without threading many callbacks.

    Use `useState` for simple, independent values like a boolean flag, a string, or a single number.
- id: react-hooks-use-05
  answer: |-
    `use` is a React 19 API for reading a resource during render: a Promise or a Context. Passing a Promise suspends the component until it resolves (showing the nearest `<Suspense>` fallback; a rejection goes to the nearest error boundary); passing a Context reads it like `useContext`.

    Unlike all other hooks, `use` can be called inside conditionals, loops, and blocks — it is not tied to a fixed hook call order — and it is not a state hook: it doesn't store local state, it reads an external resource and can suspend rendering. It is only valid during render (not in effects or event handlers). For client-side Promises you still need a caching data layer (or framework integration) so you don't create a new pending Promise on every render.
- id: react-effects-deps-01
  answer: |-
    Every reactive value read inside the effect must be in the dependency array: props, state, context values, and any values or functions derived from them that the effect closes over. React compares dependencies with Object.is and re-runs the effect when any of them changes.

    Lying by omitting a used value creates a stale closure: the effect keeps the value from the render when it last ran, so it never reacts to subsequent changes. Symptoms include stale fetched data, event listeners bound to old handlers, subscriptions to the wrong id, and bugs that only appear in certain update orders. The exhaustive-deps ESLint rule flags this; fix it by adding the dependency or restructuring the code (move pure computation out of the effect, use functional updaters or refs for values you intentionally don't want to trigger re-runs), not by suppressing the rule. `[]` means run only on mount/unmount (double-invoked in dev StrictMode).
- id: react-effects-cleanup-02
  answer: |-
    The cleanup function returned from `useEffect` runs before the effect re-executes because a dependency changed, when the component unmounts, and (in development StrictMode) immediately after the initial mount as part of the mount/unmount/remount stress check.

    It is needed to undo external side effects: unsubscribe from stores/websockets, remove event listeners, clear timers/intervals, abort in-flight fetches, release resources. Without it, re-runs accumulate duplicate listeners or timers, old callbacks fire with stale closures, requests resolve after unmount and try to set state on a dead component, and memory leaks occur. Cleanup should make the effect safely repeatable.
- id: react-effects-misuse-03
  answer: |-
    (1) Fetching data in `useEffect` with loading/error state. Better: fetch in a Server Component (when using RSC), or use a caching/async data library such as TanStack Query or SWR with Suspense, which handles caching, deduplication, and race conditions without an effect waterfall.

    (2) Deriving or synchronizing state from props in an effect (`useEffect(() => setDerived(compute(props)), [props])`). Better: compute the derived value directly during render (wrap in `useMemo` if expensive), so there is only one source of truth and no extra render with a stale intermediate frame. Related misuses: attaching event handlers via `useEffect` instead of JSX `onClick`, and resetting all local state on a prop change instead of using a `key` to remount.
- id: react-effects-strictmode-04
  answer: |-
    StrictMode deliberately double-invokes render functions, state initializers, and runs the effect setup → cleanup → setup sequence on initial mount in development only. It simulates unmounting and remounting to expose components whose effects are not resilient to being torn down and re-established, and to catch impure renders (side effects during render, non-deterministic initializers).

    What it tells you to fix: always provide a proper cleanup for subscriptions, listeners, timers, and requests; make effects idempotent so running setup twice does not create duplicates; don't assume an effect runs exactly once per mount; don't mutate external state or perform side effects during render. It is a dev-only check; production mounts once.
- id: react-rsc-boundary-01
  answer: |-
    A Server Component executes only on the server: its code never ships to the client bundle, it can directly read databases, files, or server secrets, and it cannot use state, effects, refs, browser APIs, or event handlers. A Client Component is pre-rendered on the server for initial HTML and then hydrated in the browser, so it can use state, effects, event handlers, refs, and browser APIs.

    `"use client"` marks a module as a client boundary: that module and every module it imports are included in the client bundle and become Client Components. It does not mean "render only on the client" — Client Components still SSR on the initial request. The boundary is the one-way seam where Server Components can render Client Components and pass serializable props (including JSX children/slots); a Client Component cannot import a Server Component module, it can only receive server-rendered elements as children.
- id: react-rsc-props-02
  answer: |-
    Props crossing the Server → Client boundary must be serializable by React's Flight protocol: primitives (string, number, boolean, null, undefined, BigInt), plain objects and arrays, Date, Map, Set, TypedArrays, FormData, streamed Promises, React elements / Server Component references (JSX children or slots), and Server Action references in frameworks that support them.

    What cannot cross: arbitrary functions and closures (except declared server actions), class instances and custom non-plain objects, DOM nodes, symbols, WeakMaps, and server-only resources such as database handles or secret values. Passing a callback function defined in a Server Component fails because the client has no way to execute that server code — pass a server action or restructure with children slots instead.
- id: react-rsc-data-03
  answer: |-
    In a Server Component you fetch data directly inside an `async` component with `await`, e.g. `async function Page() { const data = await db.query(...); return ... }`, often paired with `<Suspense>` to stream parts of the UI as data resolves. The code runs on the server, so it can hit the database or internal services directly, keeps credentials out of the client bundle, avoids shipping fetching and serialization libraries to the browser, and avoids the client-side request waterfall after hydration.

    The classic `useEffect` fetch runs in the browser after mount/hydration: it requires an API endpoint, manual loading/error state, ships fetch code to the client, causes an extra network round-trip and waterfall, and can suffer races or fetch-on-unmount. With RSC the data is already available when the component renders; no `useEffect` or `useState` is involved.
- id: react-context-rerender-01
  answer: |-
    `{ user, setUser }` creates a brand-new object on every provider render. Context propagates updates by reference identity (Object.is), not deep equality, so every consumer of that context re-renders whenever the provider re-renders — even if `user` and `setUser` are unchanged. With many consumers this becomes a broad, unnecessary re-render cascade.

    Fix by memoizing the value: `const value = useMemo(() => ({ user, setUser }), [user, setUser])` (`setUser` from `useState` is already stable). For larger apps, split into separate contexts — e.g., a user-state context and a stable dispatch/actions context — so consumers only subscribe to what actually changes, and wrap expensive consumers in `React.memo`.
- id: react-context-usage-02
  answer: |-
    Context is right for genuinely cross-cutting, relatively low-frequency data needed at many depths: theme, locale/translation, authenticated user, feature flags, or a stable `dispatch`/API client. It avoids threading the same prop through many intermediate layers.

    It is the wrong tool for frequently changing state (keyboard input, hover, drag, animation frames) or for sharing state between just a couple of nearby components: every consumer re-renders on every value change, and one large context becomes a global re-render funnel. In those cases prefer props, component composition/children slots, or an external store with selector-based subscriptions (Zustand, Redux with useSelector). Don't use Context as a blanket replacement for prop drilling or as a dumping ground for all app state.
- id: react-perf-memo-01
  answer: |-
    `React.memo(Component)` wraps a function component so React shallowly compares its previous and next props and skips re-rendering that subtree when all props are shallowly equal. It only affects prop-driven re-renders: changes to the component's own state or context still re-render it.

    It often fails to help when parents pass freshly created object, array, or function literals as props — shallow comparison sees a new reference every time, so the bail-out never triggers. Fix that with `useMemo`/`useCallback` in the parent or by passing primitive values. It also fails to prevent renders caused by changing context, by the component's own state, or when props genuinely change every render; and the shallow comparison itself has a cost, so blanket memoization is not free. An optional custom comparator (`arePropsEqual`) exists but is rarely worth maintaining.
- id: react-perf-list-02
  answer: |-
    Use virtualization/windowing (e.g., `@tanstack/react-virtual` or `react-window`): render only the rows intersecting the viewport plus a small overscan, inside a scrollable container of the full computed height. Pagination is a similar high-impact option.

    The dominant cost with 10,000 rows is the number of mounted DOM nodes and the layout/style/paint work on initial render and scroll — not React's component diffing. `React.memo` on rows still leaves 10,000 DOM nodes in the document and does nothing for mount cost or scroll jank. Also give rows stable keys and avoid recreating inline props, but virtualization is the fix that changes the order of magnitude.
- id: react-refs-useref-01
  answer: |-
    Two main uses: (1) storing a mutable value that persists across renders without triggering a re-render — timers, subscription handles, previous values, control flags, instance-like data; (2) holding a reference to a DOM node or imperative handle via the `ref` prop to call `focus()`, measure dimensions, scroll, or integrate with imperative libraries.

    Mutating `ref.current` does not re-render because refs are not state: React does not observe or schedule renders for ref mutations. The updated value is simply there the next time the component renders for some other reason. If a change must update the UI, use state instead.
- id: react-refs-forward-02
  answer: |-
    Previously, a function component could not receive `ref` as a normal prop, so you wrapped it in `React.forwardRef((props, ref) => <input ref={ref} {...props} />)` to forward the parent's ref down to a DOM node. `useImperativeHandle(ref, () => ({ ... }))` lets you expose a custom imperative handle instead of the raw DOM node.

    In React 19, `ref` is passed as an ordinary prop to function components, so a child can simply destructure `ref` from props and attach it to its element — `forwardRef` is no longer required (it still works for backward compatibility). React 19 also added cleanup functions for callback refs.
- id: react-suspense-01
  answer: |-
    `<Suspense fallback={...}>` renders the fallback UI while any descendant is suspended, then switches to the children once all suspended work is ready. On the server it also enables streaming: the shell with fallbacks can be sent first and completed segments streamed in as data resolves.

    A component suspends by throwing a Promise that React catches. Common triggers: `React.lazy` loading a code-split component, the React 19 `use()` API reading a pending Promise, a Suspense-enabled data library, or an async Server Component awaiting data. React finds the nearest Suspense boundary, shows its fallback, and retries rendering after the Promise settles; if it rejects, the nearest error boundary handles the error.
- id: react-suspense-transition-02
  answer: |-
    It solves the problem of expensive state updates blocking urgent user input. By default all updates are urgent, so a heavy render (filtering a large list, switching to a slow tab) can freeze typing or clicking while React renders the new view.

    `startTransition` / `useTransition` marks the non-urgent update as a transition: React keeps the current UI responsive, renders the new state at lower priority in the background, lets urgent updates interrupt it, and exposes `isPending` so you can show a fallback or spinner. In React 19, `useTransition` returns an async `startTransition` supporting Actions, with pending state tracked until the async work completes.
- id: react-state-batching-01
  answer: |-
    Automatic batching (React 18) groups multiple state updates in the same event, promise callback, timeout, or native event handler into one re-render instead of rendering after each `setState`. Before React 18, updates outside React synthetic events (promises, setTimeout, native handlers) were not batched. Batching improves performance and avoids exposing inconsistent intermediate UI states.

    When you truly need the DOM updated synchronously before continuing — e.g., measuring layout right after a state change or integrating with a third-party imperative API — wrap the update in `flushSync` from `react-dom`. It forces a synchronous render and hurts performance, so use it sparingly; for dependent state updates, prefer functional updaters over forcing a flush.
- id: react-state-lifting-02
  answer: |-
    Lift the shared state to the nearest common ancestor of the two siblings. The parent holds the state as the single source of truth, passes the current value down to both children as props, and passes a setter/event callback down so either child can update it. Unidirectional data flow then keeps both siblings in sync automatically.

    If the state is needed by many distant components, you can place it in Context or an external store, but lifting state up is the standard and simplest pattern for siblings.
- id: react-state-derived-03
  answer: |-
    Copying `items` into `useState` creates two sources of truth that can drift out of sync. When the parent passes new `items`, the local copy stays stale unless you add a `useEffect` to mirror the prop — which adds an extra render with stale values, cascading renders, and subtle bugs.

    Fix: derive the rendered value directly from `items` during render (e.g., `const visible = items.filter(...)`, or `useMemo` if the derivation is expensive) and keep in state only what is genuinely independent local state, such as a selected id. If you must reset local state whenever `items` changes, give the child a `key` derived from the items' identity to force a clean remount.
