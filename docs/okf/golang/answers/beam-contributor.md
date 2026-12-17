# golang knowledge benchmark — answers
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 1 sheet(s), one session each.

- id: go-concurrency-01
  answer: |
    An unbuffered channel has capacity 0: a send blocks until a receiver is ready, and a receive blocks until a sender is ready. A buffered channel has capacity N: a send blocks only when the buffer is full, and a receive blocks only when the buffer is empty.
- id: go-concurrency-02
  answer: |
    select waits on multiple channel operations and runs one ready case; if several are ready, it picks pseudo-randomly. A default case makes it non-blocking. With no ready case and no default, select blocks until one case becomes ready.
- id: go-concurrency-03
  answer: |
    Only the sender/producer should close a channel. Sending to a closed channel panics; receiving returns the zero value with ok false, and range ends. Closing signals that no more values will be sent.
- id: go-concurrency-04
  answer: |
    Historically, a for loop reused one loop variable, so goroutines capturing it all saw its final value. Go 1.22 gives each iteration its own loop variable, so closures capture the value for that iteration.
- id: go-sync-01
  answer: |
    A data race is concurrent access to the same memory where at least one access is a write and there is no synchronization. For a shared counter, use sync/atomic.AddInt64 or protect increments with a sync.Mutex.
- id: go-sync-02
  answer: |
    -race enables the race detector, which instruments memory accesses and reports detected races. It is dynamic, so it only finds races on executed paths; it adds CPU and memory overhead and is usually not used in production.
- id: go-sync-03
  answer: |
    Use sync/atomic for simple, independent numeric or pointer operations where low overhead matters. Use sync.Mutex for protecting multiple fields or invariants. Atomic operations are cheaper but support fewer operations; mutexes are general-purpose.
- id: go-sync-04
  answer: |
    Call wg.Add(n) before launching goroutines, call wg.Done() (often via defer) in each goroutine, then wg.Wait(). A common misuse is calling Add inside the goroutine or after Wait, which can race or panic from a negative counter.
- id: go-errors-01
  answer: |
    %w wraps the error into the new error so errors.Is and errors.As can traverse the chain. %v and %s only format the error as text and do not preserve unwrapping.
- id: go-errors-02
  answer: |
    errors.Is checks whether an error in the chain matches a target error by equality. errors.As finds the first error in the chain assignable to a target type and assigns it. Use Is for sentinel errors and As for typed errors.
- id: go-errors-03
  answer: |
    A sentinel error is a package-level variable created with errors.New, such as var ErrNotFound = errors.New("not found"). Callers should compare with errors.Is(err, ErrNotFound), not direct equality.
- id: go-errors-04
  answer: |
    An interface value is non-nil if either its type or value is non-nil. A nil *MyError stored in an error interface has a non-nil type, so err != nil is true. Return an untyped nil to make the error nil.
- id: go-interfaces-01
  answer: |
    A type satisfies an interface implicitly by implementing all required methods with matching signatures. "Accept interfaces, return structs" means parameters should be interfaces for flexibility, while return types should be concrete structs for clarity.
- id: go-interfaces-02
  answer: |
    any is the empty interface and can hold any value. A single-result type assertion x.(int) panics if x is not an int; the two-result form returns the value and a boolean ok flag.
- id: go-generics-01
  answer: |
    Use generics for type-safe, reusable code over multiple concrete types. Use an interface parameter when you need runtime polymorphism or behavior-based abstraction rather than compile-time type specialization.
- id: go-generics-02
  answer: |
    A generic function has the shape func Name[T Constraint](x T) T { ... }. A constraint restricts the type arguments, such as any, comparable, or an interface defining allowed types and operations.
- id: go-generics-03
  answer: |
    comparable allows == and != comparisons and is required for map keys. The ~ token means types whose underlying type matches, including named types based on that underlying type.
- id: go-generics-04
  answer: |
    Type-argument inference deduces type parameters from function arguments. You must specify type arguments explicitly when inference is impossible or ambiguous, such as with no inferring arguments.
- id: go-context-01
  answer: |
    context cancellation provides a signal through ctx.Done(); it does not force a goroutine to stop. The goroutine author must select on ctx.Done() and return. Responsibility for stopping belongs to the running goroutine.
- id: go-context-02
  answer: |
    WithTimeout and WithDeadline cancel automatically after a time or deadline; WithCancel cancels only when cancel is called. You must call cancel to release timers and resources and propagate cancellation, usually via defer.
- id: go-context-03
  answer: |
    context.WithValue carries request-scoped values across API boundaries. It should not be used for optional function parameters, large data, control flow, or passing dependencies that belong in explicit parameters.
- id: go-context-04
  answer: |
    Pass context.Context as the first parameter named ctx, propagate it to callees, never store it in a struct, never pass nil, and use context.Background or context.TODO at process entry points.
- id: go-slices-01
  answer: |
    Slices can share a backing array, so append may reuse capacity and overwrite elements visible through another slice. append's return value is load-bearing because it may be a new slice header with a new backing array.
- id: go-slices-02
  answer: |
    Reading from a nil map returns the zero value without panic. Writing to a nil map panics. A nil slice has length zero, can be appended to, but indexing it panics.
- id: go-slices-03
  answer: |
    copy copies min(len(dst), len(src)) elements from src into dst and returns the count. Slicing shares the backing array and capacity, so mutations through either slice affect the same underlying data.
- id: go-slices-04
  answer: |
    Go map iteration order is unspecified and randomized. You cannot take the address of a map element because map values may move during growth, so their addresses are not stable.
- id: go-defer-01
  answer: |
    Arguments to a deferred call are evaluated when the defer statement runs, not when the deferred call executes. Multiple deferred calls run in last-in, first-out order.
- id: go-defer-02
  answer: |
    recover stops a panic and returns its value. It must be called directly inside a deferred function and only covers the goroutine where that deferred function runs.
- id: go-defer-03
  answer: |
    defer file.Close inside a loop delays closing until the function returns, which can exhaust file descriptors. Close the file explicitly at the end of each iteration, or move the work into a helper function.
- id: go-defer-04
  answer: |
    A deferred function can modify named return values through a closure. This is commonly used for logging, metrics, transaction rollback or commit, and wrapping errors.
- id: go-testing-01
  answer: |
    A table-driven test uses a slice of structs containing inputs and expected outputs, then loops over cases, often with t.Run subtests. It is idiomatic because it is concise, exhaustive, and easy to extend.
- id: go-testing-02
  answer: |
    t.Parallel marks a subtest as eligible to run in parallel with other parallel subtests. Historically, capturing a loop variable in the subtest closure caused all subtests to use the final iteration value.
- id: go-testing-03
  answer: |
    t.Cleanup registers a function to run after the test or subtest finishes. t.Helper marks a function as a test helper so failure reports point to the caller rather than the helper.
