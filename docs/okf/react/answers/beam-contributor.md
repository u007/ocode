# react knowledge benchmark — answers
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: react-recon-keys-01
  answer: |
    React uses keys to match list items across renders so it can reuse the right component instances, DOM nodes, and state. Array indices are usually bad keys because insertions, deletions, or reordering change which item a given index refers to, causing state/DOM mismatches and unnecessary remounts.
- id: react-recon-diff-02
  answer: |
    React compares the element type and key at the same position. If both match, it reuses the existing instance and updates props/state; otherwise it unmounts the old instance and mounts a new one.
- id: react-recon-remount-03
  answer: |
    Give the form a key based on the selected user, e.g. <Form key={userId} />. Changing the key forces React to unmount the old form and mount a fresh one, resetting its internal state.
- id: react-hooks-rules-01
  answer: |
    Hooks must only be called at the top level of React function components or custom hooks, never in loops, conditions, or nested functions, and only from React functions. Conditional calls break React because it relies on call order to associate hook state; changing the order misaligns stored state.
- id: react-hooks-updater-02
  answer: |
    setCount(count + 1) closes over the count from the current render, so multiple updates in one event can all use the same stale value. The functional updater setCount(c => c + 1) receives the latest queued state, so updates compose correctly.
- id: react-hooks-memo-03
  answer: |
    useMemo caches a computed value; useCallback caches a function reference. Memoizing helps when computation is expensive or when stable identity prevents unnecessary child re-renders or effect re-runs. It adds overhead, so it only helps when there is a real performance or referential-equality need.
- id: react-hooks-reducer-04
  answer: |
    Use useReducer for complex state logic, multiple related transitions, updates that depend on previous state in nontrivial ways, or when you want testable centralized update logic. Use useState for simple independent values.
- id: react-hooks-use-05
  answer: |
    React 19's use API reads a promise or context during render and can suspend until the promise resolves. Unlike other hooks, it can be called conditionally and is not bound by the same call-order restrictions.
- id: react-effects-deps-01
  answer: |
    Include every reactive value used inside the effect: props, state, derived values, and functions from component scope. Omitting a used value causes stale closures and missed updates; lint exhaustive-deps exists to catch this.
- id: react-effects-cleanup-02
  answer: |
    Cleanup runs before the next effect execution and on unmount. It removes subscriptions, listeners, timers, and other side effects to prevent leaks, duplicate handlers, and stale updates.
- id: react-effects-misuse-03
  answer: |
    Common misuses: deriving state from props in an effect instead of computing during render; and using an effect to respond to a user event instead of handling it in the event handler. Fix the first by deriving/memoizing in render, and the second by moving logic into the handler.
- id: react-effects-strictmode-04
  answer: |
    StrictMode intentionally mounts, unmounts, and remounts components in development to expose effects that are not idempotent or lack proper cleanup. It tells you to make setup and cleanup symmetric and avoid unguarded global side effects.
- id: react-rsc-boundary-01
  answer: |
    Server Components render on the server and can access backend data without shipping their code to the client. Client Components run in the browser and can use state, effects, and events. "use client" marks a module boundary whose code and imports are included in the client bundle.
- id: react-rsc-props-02
  answer: |
    Props crossing the client boundary must be serializable, such as primitives, arrays, plain objects, and React elements. Functions cannot cross except Server Actions, and class instances or other non-serializable values cannot cross.
- id: react-rsc-data-03
  answer: |
    In a Server Component, fetch data directly with async/await during render on the server. Unlike classic useEffect fetching, this avoids client waterfalls, keeps secrets server-side, and does not require client loading state in the component.
- id: react-context-rerender-01
  answer: |
    An inline { user, setUser } object has a new identity on every render, so all context consumers re-render even when values are unchanged. Memoize the value with useMemo, split contexts, or otherwise preserve stable references.
- id: react-context-usage-02
  answer: |
    Context fits infrequent global values like theme, locale, auth, or current user. It is a poor fit for high-frequency changing data or large app state because it can trigger broad re-renders; use props, state management, or narrower contexts instead.
- id: react-perf-memo-01
  answer: |
    React.memo shallow-compares props and skips re-rendering when they are unchanged. It can fail when parents pass new object, array, or function identities each render, when children change, or when consumed context changes.
- id: react-perf-list-02
  answer: |
    Use virtualization/windowing so only visible rows render, reducing DOM nodes and work. This usually has more impact than memoization for very large lists.
- id: react-refs-useref-01
  answer: |
    useRef is mainly used to access DOM nodes or component instances and to store mutable values that persist across renders. Mutating ref.current does not re-render because React does not track changes to that mutable property.
- id: react-refs-forward-02
  answer: |
    Use forwardRef to pass a parent ref through to a child DOM node. In React 19, function components can receive ref as an ordinary prop, so forwardRef is no longer required.
- id: react-suspense-01
  answer: |
    Suspense shows its fallback while a descendant suspends. A component suspends by throwing a promise, such as from data fetching, lazy loading, or use(); React retries when that promise resolves.
- id: react-suspense-transition-02
  answer: |
    useTransition/startTransition marks an update as non-urgent, keeping the UI responsive during heavy work. React can interrupt or defer the transition and keep urgent updates like typing prioritized.
- id: react-state-batching-01
  answer: |
    React 18 automatically batches state updates across promises, timeouts, and native event handlers, not just React event handlers. Use flushSync from react-dom to force a synchronous update when truly needed.
- id: react-state-lifting-02
  answer: |
    Lift the shared state to the closest common ancestor and pass the value and change callbacks down to both siblings as controlled components.
- id: react-state-derived-03
  answer: |
    Keeping a separate useState copy of a prop duplicates the source of truth and can drift out of sync. Derive the value during render instead, using useMemo if the computation is expensive.
