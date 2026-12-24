- id: go-concurrency-01
  answer: |-
    An unbuffered channel has zero capacity. A send blocks until another goroutine is ready to receive on that channel, and a receive blocks until a sender is ready; it is a synchronous rendezvous. A buffered channel has capacity N: a send blocks only when the buffer is full (len == cap), and a receive blocks only when the buffer is empty. Sending on or receiving from a nil channel blocks forever; receiving from a closed channel returns the zero value immediately (with ok == false in the two-result form).
- id: go-concurrency-02
  answer: |-
    select waits on multiple channel operations at once and executes the first case that becomes ready; if several are ready simultaneously, it chooses one pseudo-randomly. A default case makes select non-blocking: when no case is ready, default runs immediately. With no ready case and no default, select blocks until one case becomes ready; if all involved channels are nil (or nothing can ever unblock it), it blocks forever, which can produce a deadlock panic if no other goroutine can make progress.
- id: go-concurrency-03
  answer: |-
    Only the sender/producer, the party that knows no more values will be produced, should close a channel; receivers should not close it, and multiple senders need coordination (e.g. a WaitGroup or a single closer). Sending on a closed channel panics; closing a nil or already-closed channel panics. Receiving from a closed channel never blocks and immediately yields the zero value of the element type, with ok == false in the comma-ok form; any buffered values are drained first. Closing broadcasts completion to all receivers (and terminates range loops), which is why it is used to signal "no more data", not as the primary cancellation mechanism (context is better for that).
- id: go-concurrency-04
  answer: |-
    Before Go 1.22, a for loop allocated one loop variable for the entire loop and reused it, assigning a new value each iteration. A closure created inside the loop (and launched as a goroutine) captured that single variable by reference, so by the time the goroutines ran, the loop had finished and they all read the final value. The traditional fix is to shadow the variable per iteration (i := i) or pass it as a goroutine argument. Go 1.22 changed loop variable scoping to create a fresh variable per iteration for both for and range loops, so each closure captures its own iteration's value; the old behavior remains available via GODEBUG=loopvar=0 or for modules declaring an older Go version in go.mod.
- id: go-sync-01
  answer: |-
    A data race occurs when two goroutines access the same memory location concurrently, at least one access is a write, and there is no synchronization establishing a happens-before order between them; it is undefined behavior that can corrupt data and produce misleading results. The minimal correct fix for a shared counter is to guard every read-modify-write with a sync.Mutex (mu.Lock(); counter++; mu.Unlock(), with defer mu.Unlock() in multi-return functions), or use a single atomic operation such as atomic.Int64.Add(1) / atomic.AddInt64(&counter, 1) when only the counter needs protection.
- id: go-sync-02
  answer: |-
    The -race flag (go test -race / go build -race) enables the race detector: the compiler instruments memory accesses and the runtime tracks happens-before relationships, reporting data races with both conflicting stack traces and failing the test/build. Limitations: it only finds races on code paths actually executed, so it cannot prove the absence of races; it adds substantial CPU and memory overhead (roughly 2-20x slower) and changes timing, so races may disappear under instrumentation; it requires a supported 64-bit OS/architecture with cgo enabled; and it does not instrument raw assembly or external C code, nor does it catch non-race concurrency bugs such as deadlocks or logic errors.
- id: go-sync-03
  answer: |-
    Use sync/atomic for simple, single-variable, lock-free operations: counters, flags, load/store, compare-and-swap, and atomic pointers, where contention or simplicity favors avoiding a lock. The trade-off is a narrow scope: atomics only work on limited types and single operations, provide no mutual exclusion across multiple variables or multi-step critical sections, and composing them (especially CAS loops) is error-prone (e.g. ABA). A sync.Mutex is more general, clearer, and usually fast enough, so prefer a mutex whenever an invariant spans more than one atomic value.
- id: go-sync-04
  answer: |-
    Declare var wg sync.WaitGroup; call wg.Add(1) before launching each goroutine, call defer wg.Done() at the start of each goroutine, and call wg.Wait() after launching them all. Common misuses: calling Add inside the goroutine (Add can race with Wait, causing Wait to return early or panic with "WaitGroup misuse: Add called concurrently with Wait"), mismatched Add/Done counts (extra Done panics with "negative WaitGroup counter"; missing Done deadlocks Wait), reusing or copying a WaitGroup after first use, or calling Done more times than Add. Add must happen-before Wait.
- id: go-errors-01
  answer: |-
    %w in fmt.Errorf wraps the underlying error, producing a new error with an Unwrap() error method (or Unwrap() []error when multiple %w verbs are used), so errors.Is and errors.As can walk the chain to the original error while adding context. %v and %s only format the error's message text into the new string, destroying the identity and chain: the original error can no longer be detected with errors.Is or extracted with errors.As.
- id: go-errors-02
  answer: |-
    errors.Is(err, target) reports whether any error in err's unwrap chain matches a specific error value (via == or a custom Is method), so use it with sentinel errors and wrapped sentinels. errors.As(err, &target) walks the chain looking for the first error assignable to the type pointed to by target (a pointer to an error type or an interface), storing it there; use it when you need access to a custom error's fields or methods. In short: Is checks identity against a value, As extracts a type.
- id: go-errors-03
  answer: |-
    A sentinel error is a package-level exported var holding a single error value that denotes a specific condition, conventionally named with an Err prefix: var ErrNotFound = errors.New("not found"). Callers should test it with errors.Is(err, pkg.ErrNotFound) rather than ==, so wrapped errors still match; package authors can also implement an Is(error) bool method on custom types. Sentinels are best for conditions callers branch on directly, not for errors that need per-instance context.
- id: go-errors-04
  answer: |-
    An interface value is a pair of (dynamic type, dynamic value). Returning a typed nil *MyError as error produces a non-nil interface whose dynamic type is *MyError and whose dynamic value is nil, so err != nil is true. Comparing to nil only checks whether both halves are absent. Calling methods on that interface may dereference the nil receiver and panic. Return literal nil to mean "no error" and avoid returning typed nil pointers as error values.
- id: go-interfaces-01
  answer: |-
    Go interfaces are satisfied implicitly and structurally: a type implements an interface automatically if its method set contains all methods declared by the interface with identical signatures; no explicit "implements" clause exists. "Accept interfaces, return structs" means functions should take small interface parameters describing only the behavior they need (increasing flexibility and testability), while returning concrete struct types so callers receive the full API and aren't artificially restricted; callers define the interfaces they consume.
- id: go-interfaces-02
  answer: |-
    any is an alias for interface{}, the empty interface with no methods, so every type satisfies it; it is useful for truly heterogeneous values but gives up compile-time type safety and requires assertions or type switches. A single-result type assertion x.(int) panics if x is not dynamically an int (or is nil). The two-result form v, ok := x.(int) returns ok == false instead of panicking, which is the safe form when the dynamic type is not guaranteed; a type switch is often cleaner for multiple possibilities.
- id: go-generics-01
  answer: |-
    Use generics when behavior must be type-safe while operating on values of an unspecified type whose identity must be preserved: containers, sorting, algorithms using operators like < or + on T, functions that construct or return values of T, or avoiding any with type assertions/reflection. Use a plain interface parameter when the function only needs a set of methods (polymorphic behavior) and does not need the concrete type relationship between inputs and outputs; interfaces handle that more simply. Type parameters add compile-time complexity and inference quirks, so start with ordinary interfaces and reach for generics only when the type itself must be parameterized.
- id: go-generics-02
  answer: |-
    A generic function declares type parameters in square brackets after the name, e.g. func Map[T any, U any](s []T, f func(T) U) []U { ... }, and generic types do the same: type Box[T any] struct { v T }. A constraint is an interface used as the type-parameter bound that defines the allowed set of type arguments: it may list required methods, type terms or unions (~int | ~float64), and built-in constraints such as any or comparable. The compiler type-checks the body against the constraint and instantiates it for concrete type arguments.
- id: go-generics-03
  answer: |-
    comparable is a predeclared constraint satisfied by types whose values can be compared with == and !=, required for map keys and equality checks: booleans, numeric types, strings, pointers, channels, arrays of comparable elements, structs of comparable fields, and interface types (interface comparison can panic at runtime if dynamic values are incomparable); slices, maps, and functions are excluded. In a constraint, ~int denotes the type set of all types whose underlying type is int, including defined types such as type MyInt int, whereas plain int admits only int itself.
- id: go-generics-04
  answer: |-
    Type-argument inference is the compiler's ability to deduce type parameters from the ordinary function arguments (and from constraint type inference), so you can write Max(a, b) instead of Max[int](a, b). You must supply type arguments explicitly when they cannot be inferred from arguments: when T appears only in the result (e.g. Zero[T]()), when the only argument is untyped or nil (e.g. make slice of []T from nil), when T is only nested in a way inference can't resolve, or when you want to force a specific instantiation rather than the inferred one.
- id: go-context-01
  answer: |-
    context.Context carries a cancellation signal via its Done() channel, which is closed when the context is cancelled; Err() then returns context.Canceled or context.DeadlineExceeded. It does not forcibly terminate goroutines — Go has no mechanism to kill one. The goroutine receiving the context is responsible for cooperatively observing cancellation (checking ctx.Done() in select statements, loops, or passing ctx to blocking I/O that honors it), stopping work promptly, cleaning up, and returning ctx.Err(). If a goroutine ignores its context, it keeps running and may leak.
- id: go-context-02
  answer: |-
    WithCancel returns a context cancelled only when the caller invokes the returned cancel function; WithTimeout and WithDeadline cancel automatically after a duration or at a specific time (and also if the parent is cancelled). All of them return a cancel function that must always be called, typically with defer cancel(), because it detaches the child from the parent and stops the associated timer; omitting it leaks the child context and timer resources until the parent is cancelled. Cancellation propagates from parent to all derived contexts.
- id: go-context-03
  answer: |-
    WithValue attaches a request-scoped value to a context, keyed by an unexported custom key type to avoid collisions, for cross-cutting data such as request IDs, auth tokens, or tracing spans that must travel through call chains which already pass ctx. It should NOT be used to pass optional parameters or configuration that belongs in function signatures, nor for mutable shared state or synchronization; values must be immutable or concurrency-safe, and type assertions should use the comma-ok form.
- id: go-context-04
  answer: |-
    Pass context.Context explicitly as the first parameter (named ctx) of functions that perform I/O, block, or can be cancelled; never store a Context in a struct, never pass a nil Context (use context.Background() at top level and context.TODO() when the right context is not yet clear), and do not define your own Context interface — use the standard one. Derive child contexts with WithCancel/WithTimeout/WithDeadline, always call cancel (usually deferred), propagate ctx.Err() on cancellation, treat contexts as immutable and safe for concurrent use, and keep context values strictly for request-scoped cross-cutting data.
- id: go-slices-01
  answer: |-
    A slice is a descriptor (pointer, length, capacity) over a backing array. append writes past len into spare capacity when cap allows, so another slice sharing that backing array can observe the newly written elements (once its own length or capacity reaches them); only when capacity is exceeded does append allocate a new array, leaving the old slice's view unchanged. Because append may update the pointer, length, and capacity, or allocate a new array, its return value must be assigned back: s = append(s, v). Ignoring it discards the new length and any reallocation, making the append ineffective from the caller's perspective.
- id: go-slices-02
  answer: |-
    On a nil map, reads work (v := m[k] yields the zero value; v, ok := m[k] yields zero, false), len is 0, range and delete are safe, but any insertion m[k] = v panics with "assignment to entry in nil map"; initialize it with make or a literal before writing. On a nil slice, len is 0, range is safe, and append works (allocating a new backing array), but indexing s[0] or any element panics with index out of range. In short, nil maps can be read but not written, while nil slices can be appended to but not indexed.
- id: go-slices-03
  answer: |-
    copy(dst, src) copies min(len(dst), len(src)) elements into dst's existing storage starting at index 0 of each, never grows dst, and returns the number of elements copied; it is a shallow element-wise copy, so pointers, maps, or slices inside elements still reference shared data. Slicing s[1:3] only builds a new slice header pointing into the same backing array (shifted pointer, len 2, reduced cap), so writes through the subslice within its capacity are visible in s and vice versa. An independent copy requires allocating fresh storage first, e.g. dst := make([]T, len(s)); copy(dst, s), or slices.Clone / append([]T(nil), s...).
- id: go-slices-04
  answer: |-
    Map iteration order is unspecified and deliberately randomized per iteration, so code must never depend on it; sort the keys when deterministic order is needed. Taking &m[k] is illegal because map elements are not addressable: the map can grow and rehash, relocating entries and invalidating any pointer to them. To modify a struct in a map, read the value into a local variable, change it, and assign it back (v := m[k]; v.Field = x; m[k] = v), or store pointers as the map values (map[K]*V).
- id: go-defer-01
  answer: |-
    Arguments (and the function value/receiver) of a deferred call are evaluated immediately when the defer statement is reached, not when the deferred call executes. For example, defer fmt.Println(i) captures i's value at that point. Multiple deferred calls in one function run in LIFO (last-in, first-out) order just before the function returns, after the return values are evaluated, which is why named return values can still be altered by defers.
- id: go-defer-02
  answer: |-
    recover stops a panicking sequence in the current goroutine and returns the value passed to panic (or nil if the goroutine is not panicking). It must be called directly from a deferred function — not from normal code and not from a function called by that deferred function — and it only handles panics in the same goroutine, so each goroutine needs its own defer/recover. After recovery, the panicking function unwinds to the defer and returns; execution does not resume after the panic point.
- id: go-defer-03
  answer: |-
    Defers run when the enclosing function returns, not at the end of a loop iteration, so defer file.Close() inside a loop keeps every file (or lock/connection) open until the function exits, risking fd exhaustion, leaked locks, and wasted memory. Instead close explicitly at the end of each iteration, or put the per-iteration work in a helper function (or an immediately invoked func() { defer f.Close(); ... }()) so the defer runs at the end of that smaller scope, and handle the Close error as appropriate.
- id: go-defer-04
  answer: |-
    If the function declares named return values, a deferred function runs after those return values are assigned but before control returns to the caller, so it can assign to them and thereby change the result. This is commonly used to fold cleanup errors into the returned error, e.g. func f() (err error) { defer func() { if cerr := c.Close(); err == nil { err = cerr } }(); ... }, as well as for recovering panics into an error or recording timing/metrics. Without named results, a defer cannot change the returned values.
- id: go-testing-01
  answer: |-
    A table-driven test puts inputs, expected outputs, and optional flags in a slice of case structs and loops over them with t.Run(tc.name, func(t *testing.T) { ... }) to execute each as a named subtest. It is idiomatic because it removes repetitive boilerplate, makes cases compact and easy to extend, reports which specific case failed while still running the rest, and composes cleanly with t.Parallel() and t.Cleanup(). Pre-Go 1.22, parallel subtests needed tc := tc inside the loop to avoid capturing the shared loop variable.
- id: go-testing-02
  answer: |-
    t.Parallel() marks a subtest to run concurrently with other parallel tests/subtests; the subtest pauses until its parent test function returns (or itself calls t.Parallel), then runs in parallel with sibling parallel subtests, and the parent does not finish until they complete. Historically, ranging over cases and calling t.Parallel() inside t.Run captured the single reused loop variable tc by reference, so all subtests raced on and read the final case's values. The fix is tc := tc inside the loop body; Go 1.22 eliminated the pitfall by giving each iteration its own variable for modules using Go 1.22+.
- id: go-testing-03
  answer: |-
    t.Cleanup(f) registers f to run when the test (including all its subtests) finishes, in LIFO order, even if the test calls t.Fatal or panics; unlike defer it works inside helper functions and is ideal for releasing resources. t.Helper() marks the calling function as a test helper so failure messages report the line in the caller's test code rather than the line inside the helper.
