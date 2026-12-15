- id: go-concurrency-01
  answer: |
    An unbuffered channel has capacity 0, so a send completes only when a receiver is ready to receive the value at the same moment; the sender blocks until then, and a receiver blocks until a sender arrives. A buffered channel has capacity >0, so sends proceed without blocking while there is space in the buffer, and block only when the buffer is full; symmetrically, receives block only when the buffer is empty. Blocking in both cases provides backpressure and synchronization.
- id: go-concurrency-02
  answer: |
    select waits on multiple communication operations (send/receive) and executes the first case that is ready. If several are ready it chooses one pseudo-randomly, for fairness. Adding a default makes the select non-blocking: if no case is ready it runs default immediately instead of waiting. With no ready case and no default, select blocks indefinitely until some case becomes ready (or forever if none ever does).
- id: go-concurrency-03
  answer: |
    The sender should close a channel, and only one sender should close it; closing a closed channel panics, and sending on a closed channel panics. Receiving from a closed channel succeeds, yielding zero values after buffered values are drained, and a two-value receive reports ok=false. Closing signals that no more values will be sent, letting receivers range over the channel until it ends; it is not a general broadcast or reset mechanism, and receivers should not close it.
- id: go-concurrency-04
  answer: |
    Before Go 1.22 the loop variables were reused across iterations: one variable was updated each iteration, so goroutines launched in the loop usually ran after the loop finished and all observed the final value. This was a closure capture / variable reuse bug. In Go 1.22 loop variables are per-iteration: each iteration gets a fresh variable, so goroutines capturing it see their iteration's value. The old workaround was to pass the value as a parameter or shadow it inside the loop.
- id: go-sync-01
  answer: |
    A data race is concurrent access to the same memory location with at least one write, without synchronization, where the order is nondeterministic and the result is undefined. Protect a shared counter with a sync.Mutex (lock around the increment) or sync/atomic. Minimal correct mutex form: mu.Lock(); counter++; mu.Unlock(), with every access to counter using the same mutex.
- id: go-sync-02
  answer: |
    -race enables the race detector, which instruments memory accesses and uses happens-before tracking to report data races at runtime (and exits/log). Limitations: it only detects races that actually occur during that run with that workload and timing, adds significant CPU/memory overhead, requires supported platform/architecture and cgo-enabled builds in many cases, does not detect all concurrency bugs such as deadlocks or logical races, and a clean run does not prove race-freedom.
- id: go-sync-03
  answer: |
    Use sync/atomic for simple operations on a single value such as counters, flags, and CAS-based state changes where a lock-free primitive suffices. Use a Mutex when multiple fields must be updated together as an invariant, when operations are complex, or contention/lock hold time is acceptable. Trade-off: atomics avoid lock overhead and blocking/deadlock risk and scale well for simple values, but are limited to single-word/typed atomic operations and can create subtle CAS-loop correctness issues; a Mutex is general, readable, and protects compound state at the cost of blocking and potential deadlock.
- id: go-sync-04
  answer: |
    Call wg.Add(n) before launching goroutines (or Add(1) in the parent before each go statement), have each goroutine call wg.Done() when finished (often defer wg.Done()), and call wg.Wait() in the parent to block until the counter reaches zero. Common misuse: calling Add after launching the goroutine, or calling Add concurrently with Wait when the counter may be zero, which races with Wait and can cause Wait to return early or panic / be detected as misuse. Avoid negative counts and copying a WaitGroup after use.
- id: go-errors-01
  answer: |
    %w in fmt.Errorf wraps the error argument, creating an error chain that errors.Is and errors.As can traverse; multiple %w verbs are allowed since Go 1.20. %v or %s merely format the error's string representation and lose the chain, so callers cannot unwrap to the original error.
- id: go-errors-02
  answer: |
    errors.Is(err, target) reports whether err's chain contains an error equal to target (comparable sentinel / underlying equality), typically `errors.Is(err, io.EOF)`. errors.As(err, &target) reports whether the chain contains an error assignable to the target type (usually a pointer to an error type) and sets target to it, for extracting typed error details. Use Is for sentinel identity, As for type/field extraction; both unwrap automatically.
- id: go-errors-03
  answer: |
    A sentinel error is a package-level exported error variable representing a specific condition, e.g. `var ErrNotFound = errors.New("not found")`. Callers should compare with errors.Is(err, ErrNotFound), not == on wrapped errors, because wrapping preserves the chain. Return it directly or wrapped with %w.
- id: go-errors-04
  answer: |
    Because error is an interface value containing a type and a value. A (*MyError)(nil) boxed into an error interface is non-nil: the interface has a dynamic type (*MyError) even though the pointer inside is nil, so err != nil is true. This is the typed-nil interface pitfall. Avoid returning typed nil pointers as error; return a plain nil error instead.
- id: go-interfaces-01
  answer: |
    A type satisfies an interface implicitly by implementing all of its methods with matching signatures; no declaration is needed. "Accept interfaces, return structs" means define interfaces at the consumer side describing only the behavior you need from dependencies, and return concrete struct types from your own constructors/functions, keeping flexibility for callers/tests while exposing a concrete, useful type.
- id: go-interfaces-02
  answer: |
    any is an alias for interface{} (since Go 1.18), an empty interface satisfied by every type, holding a dynamic type and value. A single-result assertion `x.(int)` panics if the dynamic type is not int. The two-result form `v, ok := x.(int)` returns ok=false instead of panicking when the type does not match, and should be used when the type is not guaranteed.
- id: go-generics-01
  answer: |
    Use generics when the algorithm is type-parametric: the same logic must operate on concrete types while preserving type safety and avoiding interface boxing/casts, e.g. generic containers, algorithms over comparable/ordered types, and functions returning the input type. Use a plain interface when behavior is truly dynamic/polomorphic, when types meet at runtime, or when a single method set suffices and type identity does not matter. Prefer the simplest: interface for behavior polymorphism, generics for type-preserving operations.
- id: go-generics-02
  answer: |
    Shape: `func Min[T constraints.Ordered](a, b T) T { ... }` and types can have type parameters too, e.g. `type Stack[T any] struct { items []T }`. A constraint is an interface defining the set of types allowed for a type parameter and the operations available on it. The compiler enforces that arguments satisfy the constraint; constraints can be predefined (any, comparable) or custom interfaces, possibly using unions and ~ terms.
- id: go-generics-03
  answer: |
    comparable allows values to be compared with == and != and used as map keys; types satisfying it are comparable types. The ~ token in a constraint means the underlying type matches: ~int includes int and named types whose underlying type is int (e.g. type MyInt int), not just int itself.
- id: go-generics-04
  answer: |
    Type inference infers type arguments from function arguments and return context, e.g. Min(1, 2) infers T=int, so you need not write Min[int](1,2). You must specify explicitly when inference cannot determine the type: no argument provides it (e.g. Make[T]() with no inputs), return-type-only inference is not always sufficient, there are conflicting/ambiguous inferences, or in type declarations and when readability/clarity requires it.
- id: go-context-01
  answer: |
    Context cancellation propagates a Done signal: the goroutine periodically or via select must check ctx.Done() / ctx.Err() and stop its work, abandon operations, and return. Cancellation is cooperative — the context itself does not kill or preempt a goroutine. It is the responsibility of the running code (and libraries it calls that accept ctx) to observe cancellation and terminate promptly, cleaning up resources.
- id: go-context-02
  answer: |
    WithCancel returns a context cancelled when the returned cancel func is called (or parent cancels). WithTimeout is WithCancel plus an automatic deadline after a duration; WithDeadline cancels at a specific time. Always call cancel (typically defer cancel()) in all paths: it releases parent resources, stops timers, and propagates cancellation to children; not calling it leaks resources until the parent ends or timeout fires, and for WithTimeout/Deadline you must still call cancel to clean up early and deterministically.
- id: go-context-03
  answer: |
    WithValue carries request-scoped, cross-cutting data such as request IDs, trace/metrics handles, auth/session info, or deadlines-related metadata through API layers that would otherwise need many parameters. It must NOT be used for optional parameters, business data that belongs in function signatures, configuration that should be explicit, or mutable shared state. Keys should be unexported custom types to avoid collisions, and values should be immutable request-scoped data, not a replacement for explicit parameters.
- id: go-context-04
  answer: |
    Pass context.Context as the first parameter, by value, conventionally named ctx, through functions that need cancellation/deadlines/values; do not store it in structs, do not pass nil, and do not use it for just-in-case plumbing where it will never be read. Propagate the caller's context (or a derived one) downward, create derived contexts where needed, cancel them when done, and API entry points that create contexts should derive from the caller's context rather than context.Background(), except at true roots/top-level handlers.
- id: go-slices-01
  answer: |
    Slicing shares the underlying array; a slice is ptr/len/cap. Append may reuse spare capacity in place and write into the shared backing array beyond the first slice's length. Another slice with larger capacity/length over the same array can then see the overwritten elements, or appends from two slices alias each other. Therefore always use append's return value: `s = append(s, x)`. append may reallocate and return a new backing array, discarding the old slice header in your variable, and ignoring the return loses elements or keeps a stale header.
- id: go-slices-02
  answer: |
    Reading from a nil map is safe and returns the zero value (ok=false in two-value form); writing to a nil map panics with "assignment to entry in nil map" — you must make it with make. A nil slice is a valid zero-length slice: reading/indexing beyond length panics as usual, but append to a nil slice works and allocates. In short: nil map read ok / write panic; nil slice append ok.
- id: go-slices-03
  answer: |
    copy(dst, src) copies min(len(dst), len(src)) elements' values from src into dst's existing backing array, element by element; it does not copy a slice header or allocate dst. Slicing s[1:3] creates a new header pointing into the same backing array with the same elements, so writes through one affect the other and append may overwrite shared capacity. For an independent copy, allocate a new slice of the needed length and copy into it.
- id: go-slices-04
  answer: |
    Map iteration order is deliberately unspecified/randomized by the runtime, to prevent dependence on it; successive iterations may differ. You cannot take &m[k] because map elements are not addressable/stable locations — the runtime may grow, rehash, or move entries, and map access returns a copy of the value. To mutate, read the value, modify the copy, and assign it back with m[k] = v.
- id: go-defer-01
  answer: |
    Arguments to a deferred call (including receiver and argument expressions) are evaluated immediately when the defer statement executes, and copied; only the function body runs later. Multiple deferred calls run LIFO — last deferred, first executed — when the surrounding function returns (or panics).
- id: go-defer-02
  answer: |
    recover stops a panicking goroutine if called directly inside a deferred function; it returns the panic value and lets the deferred function return normally, allowing the panicking function to return zero/named values. Constraints: recover must be called directly in a deferred function (not indirectly through another call, and not after returning from the deferred func), it captures panics only in the current goroutine — panics in other goroutines are not recovered by it — and after recover the panicking call stack is unwound, not resumed.
- id: go-defer-03
  answer: |
    Deferred calls do not run until the enclosing function returns, so deferring inside a long-running loop accumulates every file/resource open until the end, exhausting file descriptors/memory and delaying cleanup. Instead close explicitly at the end of each iteration (or extract the iteration body into a helper function and defer there), so resources are released promptly per iteration.
- id: go-defer-04
  answer: |
    A deferred function with access to named return values can modify them before the function actually returns to the caller, e.g. `defer func() { err = wrap(err) }()` if results are named (result, err error). Closures capturing the named variables mutate them during unwind/return. Common uses: converting panics to errors via recover, adding context/wrapping errors, logging/metrics on exit, and ensuring cleanup while shaping the final return values.
- id: go-testing-01
  answer: |
    A table-driven test defines a slice of test-case structs (name, inputs, expected outputs) and loops over them, running each as a subtest with t.Run; failures are reported per case name. It is idiomatic in Go because it is concise, DRY, easy to extend by adding a row (not new code), uniformly structured due to Go's limited test frame-works, and makes coverage of edge cases visible at a glance in one table.
- id: go-testing-02
  answer: |
    t.Parallel() inside a subtest marks it to run in parallel with other parallel subtests/tests (after the non-parallel part of the parent finishes), enabling the test runner to run several tests concurrently and speed up the suite. Historical pitfall: parallel subtests capture the loop variable by reference; pre-Go 1.22 the shared loop variable meant subtests often ran with the final case's data. The workaround was `tc := tc` shadowing, and Go 1.22 fixed it with per-iteration loop variables.
- id: go-testing-03
  answer: |
    t.Cleanup registers a function to run when the test (or subtest) and all its subtests have completed — like defer for tests — used to restore state, close resources, or undo setup even on failure; cleanups run LIFO. t.Helper marks a helper function as a test helper so failure reports attribute the failure to the helper's caller line rather than inside the helper, improving diagnostics (and it also affects error line reporting for helpers).
