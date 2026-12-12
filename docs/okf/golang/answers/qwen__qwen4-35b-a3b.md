# golang knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: go-concurrency-01
  answer: |
    An unbuffered channel (make(chan T)) has no storage: a send blocks until a
    receiver is ready to take the value, and a receive blocks until a sender is
    ready. Send and rendezvous — the two hand off directly, in lockstep.
    A buffered channel (make(chan T, n)) holds n values: a send does not block
    until the buffer is full, and a receive does not block until it is empty.
    So: unbuffered send blocks whenever no receiver is currently waiting;
    buffered send blocks only when the buffer is full and no receiver is waiting.
    Receiving from a buffered channel blocks only when it is empty and no sender
    is waiting. Both behave identically once closed/nil rules apply.

- id: go-concurrency-02
  answer: |
    select waits on multiple channel operations (send/receive/close-check) and
    executes whichever case becomes ready first; if several are ready, it picks
    one uniformly at random (deliberately, to avoid starvation). If no case is
    ready, select blocks the goroutine until one is.
    Adding a default case makes the select non-blocking: if no case is ready at
    the moment it is evaluated, default runs immediately instead of blocking.
    Without a default and with nothing ready, the goroutine blocks — and if that
    is the only runnable goroutine, the runtime reports "all goroutines are
    asleep - deadlock!". A nil channel case is永远 not ready, which is a common
    trick for disabling a case conditionally.

- id: go-concurrency-03
  answer: |
    Only the sender should close a channel, and ideally the single goroutine that
    sends the last value — never the receiver, and never from multiple senders
    racing (you cannot know who is last). Never close twice: closing a closed
    channel panics ("close of closed channel"). Sending on a closed channel also
    panics; receiving from a closed channel does not panic — it immediately
    returns the zero value with ok == false.
    Closing is used to broadcast termination: it lets every receiver observe
    "no more values" and lets range over a channel end. That is why you close
    instead of sending a sentinel. Don't close unless you need that broadcast;
    a dedicated done channel or context is often clearer. Closing is also what
    lets a nil-channel select case stay permanently disabled.

- id: go-concurrency-04
  answer: |
    Cause: before Go 1.22 the loop variable was a single variable reused across
    all iterations. Goroutines capture that variable by reference, so by the time
    they ran, the loop had finished and every goroutine observed the final value.
    Change in Go 1.22: each iteration now gets a fresh variable instance scoped to
    that iteration, so a goroutine started in iteration i sees that iteration's
    value. This applies to for, for/range, and classic three-clause loops, and is
    controlled by the language version in go.mod (GODEBUG loopvar), so old modules
    keep the old semantics for compatibility.
    Pre-1.22 workarounds were: pass the value as a goroutine parameter, shadow it
    with i := i, or declare it inside the loop body.

- id: go-sync-01
  answer: |
    A data race is two goroutines accessing the same memory location concurrently
    where at least one access is a write and there is no synchronisation ordering
    them. It is undefined behaviour: results are unpredictable (torn/stale reads),
    and it is far more dangerous than a mere wrong number because it can corrupt
    invariants invisibly.
    Minimal correct protection for a counter: guard the increment with a mutex —
      var mu sync.Mutex; var count int
      mu.Lock(); count++; mu.Unlock()
    or, simpler and faster for a single counter, use an atomic:
      var count atomic.Int64; count.Add(1)   // Go 1.19+ typed atomics
    Note that count++ is a read-modify-write, not a single atomic instruction, so
    unsynchronised it races even though it looks like one statement.

- id: go-sync-02
  answer: |
    -race builds the program with ThreadSanitizer instrumentation and reports data
    races as they happen at runtime, printing goroutine stacks for both accesses.
    Limitations: it only detects races that actually execute during the run, so
    untested paths hide bugs; it is not a proof of correctness. It costs significant
    performance (typically several-fold slowdown) and large memory overhead
    (several-fold), which can change timing and mask races. It requires a supported
    platform/architecture (linux/darwin/windows on amd64/arm64; historically CGO was
    required). It does not detect deadlocks, lost wakeups, or logical/"semantic"
    races where the synchronisation exists but the design is wrong. Suppressions
    exist (//go:nowritebarrier and friends) but are advanced and risky.

- id: go-sync-03
  answer: |
    Use sync/atomic for simple scalar state that fits in one machine word and needs
    only single operations: counters, flags, generation/version numbers, state
    machines driven by CAS, atomic.Pointer for swapping pointers, lock-free queues.
    It avoids lock handoff cost and contention on hot paths.
    Trade-offs: atomics expose you to memory-ordering reasoning (Go's sync/atomic
    is sequentially consistent, but combining atomics into multi-step protocols is
    subtle and easy to get wrong), they cannot protect an invariant spanning several
    fields, and code becomes less readable and harder to audit. If you must guard
    more than one variable or run non-trivial logic, a mutex is usually the right,
    safer choice. Under heavy contention a well-used mutex can even beat contended
    atomics.

- id: go-sync-04
  answer: |
    Pattern: call wg.Add(n) (or Add(1) per goroutine) in the parent BEFORE starting
    the goroutines, then in each goroutine defer wg.Done(), and call wg.Wait() in
    the parent to block until the counter reaches zero. Reset/reuse only after Wait
    returns and no goroutine is pending.
    Common misuses: calling Add inside the spawned goroutine — Wait can then run
    before Add is registered, so Wait returns early, and the runtime may panic with
    "WaitGroup misuse: Add called concurrently with Wait"; calling Wait before all
    Adds; forgetting Done (deadlock, "all goroutines are asleep"); double Done or
    Done without Add (panic "sync: negative WaitGroup counter"); copying a WaitGroup
    value (it contains noCopy and vet catches it). Also: a goroutine that panics
    before its deferred Done still leaves Wait blocked unless Done is scheduled
    safely.

- id: go-errors-01
  answer: |
    %w in fmt.Errorf wraps the error: it formats the error's message AND records it
    in the resulting error's unwrap chain, so errors.Is and errors.As can find it
    later. %v and %s only format the error into a string and throw away the value —
    the chain is broken and the cause is no longer discoverable programmatically.
    Rules: exactly one %w per Errorf call (more than one is a runtime error from
    fmt), the wrapped operand must implement error, and wrapping preserves the
    message text so callers can still log it naturally.

- id: go-errors-02
  answer: |
    errors.Is(err, target) walks the unwrap chain asking "is this error the same as
    target?" using == and, if the error implements Is(error) bool, that method too.
    Use it for sentinel/classification checks: errors.Is(err, os.ErrNotExist),
    io.EOF, sql.ErrNoRows, or your own ErrNotFound.
    errors.As(err, &target) walks the chain looking for the first error assignable
    to the type pointed to by target and assigns it, returning true/false. Use it
    when you need the error's payload/fields: *os.PathError, *json.SyntaxError,
    *net.OpError, a custom *ValidationError with codes. target must be a non-nil
    pointer to error or to a concrete error type, otherwise it panics.
    Rule of thumb: match identity with Is, extract structure with As.

- id: go-errors-03
  answer: |
    A sentinel error is a package-level exported variable holding a single canonical
    error value used as a fixed identifier for a class of failure:
      var ErrNotFound = errors.New("not found")
    (errors.New, or a fmt.Errorf-free construction; it is not wrapped further at
    the definition site). Callers compare against it with errors.Is(err,
    pkg.ErrNotFound), which also works through wrapped chains — plain == only works
    for unwrapped errors, so Is is the idiomatic and future-proof choice.
    Sentinels suit stable, documented, enumerable outcomes (EOF, not found, already
    exists, permission denied). They carry no extra data; use a typed error struct
    when the caller needs details.

- id: go-errors-04
  answer: |
    Because an interface value stores both a dynamic type and a dynamic value, and
    nilness of the value does not propagate to the interface. Returning (*MyError)(nil)
    produces an interface with type *MyError and value nil, which is non-nil as an
    interface, so err != nil is true even though the pointer is nil. This is the
    classic "typed nil in interface" trap.
    Fixes: check for the nil pointer before returning and return a bare nil literal;
    never return a concrete typed error from a function whose error return may be
    unset; or funnel through a helper that converts typed-nil to nil. Avoid
    reflection-based nil checks in normal code.

- id: go-interfaces-01
  answer: |
    Satisfaction is implicit and structural: a type satisfies an interface if its
    method set contains every method the interface declares. There is no
    "implements" keyword. A value type's method set includes only value-receiver
    methods; a pointer type's method set includes both value- and pointer-receiver
    methods, so pointer methods mean only *T satisfies the interface. Interfaces are
    satisfied by any type, including types you did not write.
    "Accept interfaces, return structs" means depend on the smallest abstract
    behaviour you need (io.Reader, a one-method interface) so implementations are
    swappable and testable with fakes, while returning concrete types gives callers
    the fullest API and avoids constraining them with an interface you invented.
    Define interfaces at the point of use, not upfront.

- id: go-interfaces-02
  answer: |
    any is an alias for interface{} — the interface with no methods, so every type
    (including nil) satisfies it. It erases static typing: you get the value back
    only after asserting, and the compiler will not help you.
    The single-result form x.(int) panics if x does not hold an int. The two-result
    form v, ok := x.(int) sets ok to false instead of panicking, which is the safe
    way to test. Same distinction applies when asserting to an interface type.
    Dangers: unchecked assertions crash production; a failed assertion silently
    yields the zero value in the single-value form used as v := x.(int) only when
    assigned to two variables — mixing up the forms is a common bug. Prefer type
    switches or the ok form, and treat any-as-a-container as a design smell
    (prefer generics or concrete types where possible).

- id: go-generics-01
  answer: |
    Reach for type parameters when the abstraction must preserve the concrete type:
    containers and algorithms over slices/maps (filters, maps, reduce, group),
    min/max/clamp, comparisons and arithmetic that interfaces cannot express without
    reflection, avoiding boxing/interface conversions in hot paths, and libraries
    that must compile-time-check the element type.
    Prefer a plain interface parameter when you only need dynamic dispatch on
    behaviour (io.Reader, error, http.Handler), when values are heterogeneous, when
    the type is decided at runtime (plugins, registries, decoding), or when the
    existing interface already models the capability. Generics add compile-time and
    readability cost, cannot put type parameters on methods of a non-generic type,
    and do not replace interfaces for polymorphic behaviour. Mixed use (generic
    functions constrained by interfaces) is the normal sweet spot.

- id: go-generics-02
  answer: |
    Shape:
      func Reduce[T any, U any](s []T, initial U, f func(U, T) U) U {
          acc := initial
          for _, v := range s {
              acc = f(acc, v)
          }
          return acc
      }
    The bracketed list after the func name declares type parameters; U is used at
    the call site or inferred.
    A constraint is the interface (or set of interfaces / builtin constraint) that
    limits which types may be substituted: it defines the operations legal on the
    type parameter. Examples: any (no operations), comparable (equality),
    ~int | ~float64 (numeric union), or a named interface like
    type Stringer interface { String() string }. At each instantiation the compiler
    checks the concrete type satisfies the constraint, and the body may only use the
    constraint's methods/operators.

- id: go-generics-03
  answer: |
    comparable is a predeclared constraint permitting == and != on values of the
    type parameter (and hence using them as map keys). Types supporting equality are
    allowed; slices, maps, and functions are not comparable, so they cannot satisfy
    comparable directly. Note comparable grants equality only — not <, >, <=, >=.
    The ~ prefix means "any type whose underlying type is ...": ~int matches int
    plus every named type declared as type Celsius int, whereas bare int matches
    only int itself. ~foo is therefore shorthand for the union of all named types
    with underlying type foo, and it is how you write constraints that accept user
    definitions of a base type.

- id: go-generics-04
  answer: |
    Inference lets the compiler deduce type arguments from the actual arguments at
    the call site — from parameter types, element types of composite literals, and
    signatures of function literals passed in — so you can write
    slices.Contains(xs, v) or Map(items, transform) without naming T or U.
    You must specify them explicitly when inference cannot determine them: no
    argument determines the parameter (e.g. only a return type depends on it),
    arguments are untyped nil or ambiguous constants, multiple type parameters
    collapse to the same deduction, or you deliberately want a different
    instantiation than the one inferred (widening a named type to its underlying
    type, or forcing a specific type for an empty-interface parameter). Explicit
    instantiation is all-or-nothing: you either supply all type arguments or let
    inference handle them; you cannot mix.

- id: go-context-01
  answer: |
    context carries a done channel that is closed when the context is cancelled
    (explicitly, by deadline, or by its parent). A goroutine cooperatively observes
    this by selecting on ctx.Done() alongside its work, checking ctx.Err() at
    checkpoints, or passing ctx into I/O and sub-calls that honour it. Cancelling
    unblocks those selects and the goroutine then returns, releasing resources.
    Crucially, context cannot preempt or kill a goroutine — there is no forced
    termination. Stopping is entirely the responsibility of the code that owns the
    goroutine: it must watch for cancellation, unwind cleanly, and propagate the
    cancellation to anything it started. Ignoring ctx.Done() leaks the goroutine
    and its resources.

- id: go-context-02
  answer: |
    WithCancel gives a context you cancel yourself by calling cancel(); it is
    cancelled only when you (or the parent) say so. WithTimeout(ctx, d) and
    WithDeadline(ctx, t) are automatic variants: they cancel after a relative
    duration or at an absolute instant, implemented on top of the same mechanism
    (a deadline-aware child plus a timer). All of them inherit the parent's
    cancellation and values, and cancelling the child never cancels the parent.
    You must always call cancel because it releases resources: it stops the timer
    and removes the child from the parent's child set. Skipping it leaks a timer
    and keeps the parent holding references until the deadline elapses — a real
    leak in long-lived servers and tight loops. cancel is idempotent and safe to
    call multiple times, so defer cancel() is the idiomatic pattern; be careful in
    loops where a defer would pile up until function exit.

- id: go-context-03
  answer: |
    WithValue derives a child context carrying an immutable key/value pair so
    request-scoped metadata can flow down a call chain without threading extra
    parameters through every signature. Legitimate uses: request/trace IDs,
    authenticated principal/tenant ID, correlation IDs, per-request feature flags
    or locale, values that genuinely belong to the incoming request and must cross
    package boundaries (middleware -> handler -> service).
    It should NOT be used for optional function parameters, ordinary arguments,
    configuration that belongs in a struct, anything whose absence should be an
    error, or cross-cutting business logic — those become invisible dependencies.
    Keys must be unexported types of your own package (never a bare string or a
    pointer to a shared package variable) to avoid collisions, and retrieval requires
    a type assertion since the API is untyped. Values travel with the context, so
    large payloads and secrets are poor choices.

- id: go-context-04
  answer: |
    Conventions: pass ctx as the first parameter, conventionally named ctx, of type
    context.Context; pass it explicitly through every layer that performs I/O,
    cancellation-sensitive work, or calls into packages that expect it. Do not store
    a context in a struct field, do not pass nil (use context.Background() at the
    top of main/tests or context.TODO() where unfinished), and do not create a
    context inside a function that merely forwards it. Derive per-request or
    per-operation contexts with WithCancel/WithTimeout at the boundary that owns the
    lifetime, and cancel with defer. One context per request/call, not one global.
    Do not pass both ctx and a separate done channel or error channel — ctx replaces
    them. Document in the signature that ctx is required, and respect ctx.Err()
    rather than inventing your own timeout signalling.

- id: go-slices-01
  answer: |
    A slice is a header — pointer, length, capacity — over a shared backing array.
    Two slices created by slicing, reslicing, or assignment share that array. When
    you append to a slice that still has spare capacity, append writes into the
    unused tail of the shared array rather than allocating, so it overwrites
    elements visible through the other slice header. Example:
      s := make([]int, 2, 4); a := s; _ = append(a, 99)  // writes slot 2 of s's array
    Meanwhile, when capacity is exceeded, append allocates a new array and copies —
    so the aliasing relationship silently changes. That is why append's return value
    is load-bearing: you must assign it back (s = append(s, x)), otherwise you keep
    the old header, lose the appended element, and possibly keep pointing at stale
    storage. Ignoring the result is a classic silent-corruption bug. Use
    slices.Clip/slices.Clone or explicit copies when you need genuine isolation.

- id: go-slices-02
  answer: |
    Nil map: reading is safe — m[k] returns the zero value for the element type and
    ok is false; ranging iterates zero times; len is 0. Writing panics at runtime
    with "assignment to entry in nil map", because there is no backing hmap. You must
    make(map[K]V) or use a composite literal before assigning.
    Nil slice: len and cap are 0, ranging iterates zero times, and indexing panics
    (index out of range) — but append works fine, allocating as needed, and nil is
    comparable to nil. So a nil slice is a perfectly usable accumulator, while a nil
    map is read-only until initialised. This asymmetry is intentional: maps need
    allocation to store, slices do not need allocation to be empty.

- id: go-slices-03
  answer: |
    copy(dst, src) copies min(len(dst), len(src)) elements, element by element, from
    src into dst, and returns the number copied. It never grows dst, never touches
    dst's capacity beyond its length, and the two slices remain independent
    afterwards (no shared backing array). For element types that are references
    (pointers, slices, maps, interfaces) the copy is shallow — the referenced objects
    are still shared.
    Slicing s[1:3] does not copy anything: it builds a new slice header pointing at
    the same backing array with adjusted low/high/cap. Writes through the new slice
    are visible in the original, and appends may stomp on it (see the aliasing
    question). Three-index form s[low:high:max] additionally caps the capacity so
    appends cannot reach past max. Out-of-range bounds panic. For an independent copy
    allocate and copy, or use slices.Clone.

- id: go-slices-04
  answer: |
    Map iteration order is deliberately unspecified and randomised: the runtime
    shuffles the starting bucket and order on each range, so two ranges over an
    identical map can yield different sequences, and repeated runs differ. Code must
    never depend on map order; sort the keys if deterministic output is required.
    You cannot take &m[k] because map elements are not stable addresses: entries live
    in buckets that are reorganised, split, and relocated as the map grows and
    shrinks (and during deletion tombstone handling), so a pointer to an element
    could dangle or point at recycled storage. The spec therefore makes map elements
    non-addressable. Workarounds: store a pointer or *struct as the value, store a
    mutable struct value and mutate through a returned copy, or keep a separate
    pointer map. Note also that concurrent map access is a runtime-fatal data race,
    not just UB — use sync.RWMutex or sync.Map.

- id: go-defer-01
  answer: |
    The arguments to a deferred call are evaluated immediately, at the defer
    statement — not when the deferred function runs. So defer f(x) snapshots x's
    current value; later mutations of x are not seen unless you pass a pointer or
    close over the variable. (The function itself is also resolved at defer time.)
    Multiple deferred calls in one function run in LIFO order — last registered,
    first executed — when the surrounding function returns, whether by normal
    return, an explicit return statement, or an unrecovered panic (defers still run
    during panicking unwinding). os.Exit and runtime.Goexit-like abrupt terminations
    skip pending defers. Defers registered inside a loop accumulate until the
    enclosing function returns, which is the source of the fd-leak bug.

- id: go-defer-02
  answer: |
    recover() stops a panicking sequence and returns the value passed to panic
    (nil if not panicking); after it returns, the deferred function continues and
    the panic is considered handled. Constraint: recover must be called directly by
    a function that was deferred — recover() inside a nested helper called by that
    deferred function returns nil and does not stop the panic. Typical form:
      defer func() { if r := recover(); r != nil { log(...) } }()
    Coverage is per-goroutine: a deferred recover only handles panics in its own
    goroutine. A panic in any other goroutine cannot be recovered from here and will
    crash the whole program. Practical use: per-request recovery middleware, worker
    pools that must survive a bad task, and cleanup that must run before re-raising.
    Recovering swallows the stack, so log it before continuing; re-panicking is
    sometimes better than silently continuing.

- id: go-defer-03
  answer: |
    Deferred calls run when the enclosing function returns, not at the end of the
    loop iteration. So defer file.Close() inside a long loop means every opened file
    stays open until the function exits: descriptors and memory accumulate, you hit
    "too many open files", and any lock or resource held per iteration stays held.
    It also obscures error handling for Close.
    Fixes: close explicitly at the end of each iteration and check the error; or
    wrap the iteration body in a small helper/closure function so the defer runs per
    iteration (func process(path string) error { f, err := os.Open(path); if err != nil { return err }; defer f.Close(); ... }); or restructure to open once outside the
    loop when the work allows it. The general rule: defer for function-scoped
    resources, not loop-scoped ones.

- id: go-defer-04
  answer: |
    Name the results in the signature, and a deferred function can assign to them
    before the function actually returns:
      func Do() (err error) {
          defer func() { if err != nil { err = fmt.Errorf("do: %w", err) } }()
          ...
      }
    The named result is set by the return statement first, then deferred functions
    run in LIFO order and may overwrite it; the caller sees the modified value.
    Common uses: consistently wrapping/annotating errors with context, converting a
    successful-looking result into an error when validation fails, ensuring a
    fallback/default value, recording status codes or metrics, and transaction
    patterns (commit on success, rollback on error). Caveats: it makes control flow
    less obvious, later defers see earlier defers' changes, and it interacts
    confusingly with panics — use sparingly and document.

- id: go-testing-01
  answer: |
    A table-driven test describes cases as data — a slice of structs with name,
    inputs, expected output, and expected error — then loops over them running each
    as a subtest via t.Run(tc.name, func(t *testing.T) { ... }).
    It is idiomatic because it separates the test logic from the case data, making
    new cases a one-line addition; gives uniform, clearly named subtest output so
    failures point at the exact case; keeps the assertion code written once instead
    of copy-pasted; composes with t.Parallel() for concurrency and with
    table-level setup; and encourages thinking about edge cases up front. Modern Go
    passes the case as a parameter (t.Run(tc.name, func(t *testing.T) {...}) with tc
    bound per iteration) so subtests are safe under parallel execution.

- id: go-testing-02
  answer: |
    t.Parallel() marks the test or subtest as parallel: it pauses at that point and
    resumes only after the sequential (non-parallel) portion of its parent finishes,
    then runs concurrently with other parallel siblings, subject to the -parallel
    limit (default GOMAXPROCS). This speeds up suites whose cases are independent
    and requires that cases not share mutable state.
    Historical pitfall: the loop variable. Subtests captured the loop variable by
    reference and were deferred until after the loop ended, so every parallel
    subtest saw the last case's data — tests appeared to pass or fail for the wrong
    reason. Pre-Go 1.22 the fix was tc := tc inside the loop or passing tc as an
    argument to the closure; Go 1.22 gave each iteration its own variable, removing
    the trap for modules at language version 1.22+. Shared global state (files,
    ports, env vars) remains a real hazard once tests run in parallel.

- id: go-testing-03
  answer: |
    t.Cleanup(fn) registers fn to run when the test (and all of its subtests)
    completes, regardless of pass/fail/skip/t.Fatal. Cleanups run LIFO after the
    test function and its subtests finish, giving per-test teardown scoped to that
    test — the natural replacement for TestMain boilerplate and for manual
    defer-in-every-test cleanup. A failing or panicking cleanup marks the test as
    failed. Register cleanup as early as possible so partial setup is still torn down.
    t.Helper() marks the calling function as a test helper: when it calls
    t.Error/t.Fatalf/t.Logf, reported file and line numbers point to the caller's
    code rather than inside the helper, and stack traces/coverage tooling treat it
    accordingly. Convention: call t.Helper() as the first statement of any
    assertion/setup helper so failures are attributable.
```
