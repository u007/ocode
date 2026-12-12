# csharp — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: csharp-null-01
  answer: |
    Nullable reference types (NRT) give compile-time null-state analysis: the compiler
    tracks whether a reference may be null and warns when you might dereference null.
    They are annotations only — the CLR has no nullable-reference concept, so all three
    are zero-cost at runtime and the annotations are erased from metadata (aside from
    attributes used by tooling/Reflection). `?` on a reference type (`string?`) is an
    annotation that "this may be null"; `#nullable enable` turns the analysis/warnings on
    for the file or project; the `!` (null-forgiving) operator suppresses a specific
    nullability warning, telling the compiler you know better. Note: the `!!`
    parameter-null-check operator proposed for C# 11 was removed before release — it
    never shipped and does not exist.

- id: csharp-null-02
  answer: |
    Value types (struct, enum) are stored inline — on the stack or inside their
    containing object — and assignment copies the whole value. Reference types live on
    the managed heap and variables hold references; assignment copies only the
    reference. Defaults differ: a value type's default is a zeroed, non-null instance
    (`0`, `false`, an all-zero struct); a reference type's default is `null`.
    Surprising mutation cases: mutating a struct through a `readonly` field with a
    method call operates on a defensive copy and silently does nothing to the field;
    likewise when a struct element is obtained through a readonly field or an
    interface-based enumerator, `foreach (var s in list) s.X = ...` mutates a
    per-iteration copy, so the change is lost.

- id: csharp-null-03
  answer: |
    A plain `class` has reference equality (unless you override Equals/GetHashCode),
    no synthesized `ToString`, and no `with` expression. A `record` (record class) is a
    reference type with value-based (memberswise) equality, a generated `ToString`, and
    a `with` clone expression; its positional members are `init`-only properties.
    A `record struct` is a value type with the same value-based equality and `with`
    support, but its positional members are mutable (`get; set;`) by default — unlike
    record classes — unless you declare it `readonly record struct`. State the default
    in each direction: record class positional members are init-only; record struct
    positional members are settable unless marked readonly.

- id: csharp-null-04
  answer: |
    `init`-only accessors make a property settable only during object initialization —
    in an object initializer or constructor — with the compiler rejecting assignment
    afterward; it pairs with `readonly` fields and supports `with`/non-destructive
    mutation semantics. `required` (C# 11) forces the member to be assigned during
    initialization: omitting it in an object initializer is a compile error (it works
    for fields and for properties with `init` or `set`). Combined they give the common
    pattern `public required string Name { get; init; }` — the member must be set, but
    only at initialization time, never afterward.

- id: csharp-pattern-01
  answer: |
    A switch expression is an expression: it evaluates to a value, each arm is
    `pattern => expression`, and it can be used anywhere an expression is expected
    (assignments, returns, arguments). A switch statement is a statement with `case`
    labels and explicit `break`/`goto` control flow. Exhaustiveness: a switch expression
    must be exhaustive or it is a compile error (CS8509) unless you add a discard `_`
    default arm; a switch statement does not need to be exhaustive and compiles fine
    without a default (enums may only warn).

- id: csharp-pattern-02
  answer: |
    Property patterns destructure an object by its properties, e.g.
    `Person { Name: "Alice", Age: > 30 }`, and they nest recursively to bind inner
    values. Positional patterns destructure by position, e.g. `Point(0, y)`, using the
    type's `Deconstruct` method (or public fields/properties in declaration order) —
    this is how tuple patterns work. Binding happens through subpatterns: any pattern
    can introduce variables (`is Order { Customer: { Name: string name } }`), and the
    bound variables are definitely assigned only when the pattern matched.

- id: csharp-pattern-03
  answer: |
    Relational patterns compare with `<`, `>`, `<=`, `>=` against a constant or a bound
    variable (`case > 10:`). Logical patterns combine patterns with `and`, `or`, and
    `not` (`case > 0 and < 100:`). List (array) patterns match sequences — arrays,
    spans, and other sequence types — element by element: `[1, 2, ..]`, where `..` is a
    slice absorbing any remaining elements, and discards `_` skip positions; lengths
    must line up unless slices/discards cover the difference.

- id: csharp-pattern-04
  answer: |
    `obj is Customer c` merges the type test and the cast into one operation and
    introduces a scoped variable `c`. A plain check-then-cast needs two steps and a
    redundant cast; the declaration pattern gives you a typed variable directly. The
    bound variable is in scope only where the pattern is known to have succeeded — e.g.
    the true branch of an `if`, or after `&&`/`||` flow guarantees it — so negated
    branches never see it, and the compiler's flow analysis enforces this.

- id: csharp-linq-01
  answer: |
    Deferred execution means the query is not run when you write it; operators like
    `Where`, `Select`, `OrderBy`, `Take` build an iterator (or expression tree) and
    execute lazily when enumerated. Immediate execution operators run the query right
    away and return a result — `ToList`, `ToArray`, `ToDictionary`, `Count`, `First`,
    `Any`, `Aggregate`, etc. So a `Where`/`Select` chain does nothing until something
    enumerates it.

- id: csharp-linq-02
  answer: |
    LINQ over `IEnumerable<T>` (LINQ-to-Objects) runs as compiled delegates in-process
    over in-memory data. LINQ over `IQueryable<T>` builds an expression tree that a
    provider (EF Core, etc.) translates — typically to SQL — and executes against the
    data source at enumeration time. The danger of mixing them: calling `ToList()`,
    `AsEnumerable()`, or starting a `foreach` mid-query forces client-side evaluation,
    pulling data into memory early (full-table scans, huge allocations) or throwing when
    the provider cannot translate the operator. IQueryable is also effectively read-only.

- id: csharp-linq-03
  answer: |
    Because LINQ queries are deferred, each enumeration of the same query variable
    re-executes the whole query — repeated database round-trips, repeated side effects,
    or results that drift if the source changed. It also breaks if the query is stateful
    or its source is consumed once. Avoid it by materializing once (`var list = query.ToList();`)
    or by wrapping the query in a method that returns a fresh query each call, rather
    than re-enumerating a stored query variable.

- id: csharp-linq-04
  answer: |
    `First` returns the first element and throws `InvalidOperationException` if the
    sequence is empty; `FirstOrDefault` returns the default value instead of throwing.
    `Single` requires exactly one element — it throws if empty or if more than one — and
    `SingleOrDefault` returns the default instead. The value-type gotcha: `FirstOrDefault`
    on a sequence of value types returns `0`/`false` for an empty sequence, which is
    indistinguishable from a legitimate `0` element, so you cannot tell "empty" from
    "found a zero" without checking the sequence separately (e.g. with `Any`).

- id: csharp-async-01
  answer: |
    Use `ValueTask`/`ValueTask<T>` when an operation frequently completes synchronously
    and you want to avoid the heap allocation of a `Task` on hot paths (caches, pooling,
    high-throughput I/O). The rules: a `ValueTask` may be awaited only once — you cannot
    store it and await it twice, share it across threads/awaiters, or hold it in a field
    for repeated awaits; if it completes asynchronously it wraps a `Task` internally.
    When in doubt, return `Task<T>`; the savings only matter for synchronous completions.

- id: csharp-async-02
  answer: |
    The compiler rewrites an `async` method into a state machine (a generated struct
    implementing `IAsyncStateMachine`): it splits the method at each `await`, stores
    locals in the state machine, returns a `Task` immediately, and registers the
    continuation to resume when the awaited task completes. Blocking with `.Result` or
    `.Wait()` on the calling thread deadlocks when the continuation needs the captured
    `SynchronizationContext` (UI thread, classic ASP.NET request context): the waiting
    call blocks that context, the continuation can never post back to it, and neither
    side completes. Console apps without a context usually avoid the deadlock but can
    still starve the thread pool.

- id: csharp-async-03
  answer: |
    `ConfigureAwait(false)` tells `await` not to capture and resume on the current
    `SynchronizationContext`; the continuation runs on whatever thread is available
    (typically the thread pool). Library code should use it because libraries should not
    assume they may touch UI or request context — it avoids deadlocks and unnecessary
    context switches. (In ASP.NET Core, which has no SynchronizationContext, the effect
    is mostly moot.)

- id: csharp-async-04
  answer: |
    A `CancellationToken` is a cooperative cancellation signal: code passes the token
    down, and a `CancellationTokenSource` (or `CancelAfter` timeout) triggers it; the
    operation observes the token and throws `OperationCanceledException` carrying the
    token to signal cancellation. Tokens can be linked with `CreateLinkedTokenSource`.
    `IAsyncEnumerable<T>` models an asynchronous sequence, and `await foreach` pulls
    values from it asynchronously — useful for streaming data (paged results, sockets,
    incremental APIs) without loading everything first, with cancellation support via
    the `CancellationToken` parameter.

- id: csharp-generics-01
  answer: |
    A `where` constraint restricts what types can be substituted for a type parameter
    and lets generic code use members the constraint guarantees. Main kinds: `where T :
    struct` (non-nullable value types), `where T : class` (reference types), `where T :
    BaseClass`, `where T : ISomeInterface`, `where T : new()` (parameterless constructor),
    `where T : notnull`, and `where T : unmanaged` (blittable). Constraints apply to
    both generic types and generic methods.

- id: csharp-generics-02
  answer: |
    Variance lets a generic type be used with a more derived or base type argument.
    `out T` is covariant — the type parameter only appears in output positions — so
    `IEnumerable<out T>` lets `IEnumerable<Dog>` be assigned to `IEnumerable<Animal>`.
    `in T` is contravariant — it appears only in input positions — so `IComparer<in T>`
    / `Action<in T>` allow the reverse assignment. Variance applies only to generic
    interfaces and delegates, never to classes, and requires the parameter to be used
    strictly in the matching position.

- id: csharp-generics-03
  answer: |
    The compiler infers type arguments from the types of the method's arguments (and
    from the method's signature), preferring exact matches and falling back to implicit
    conversions; inference works per type parameter with lower-bound estimation. You
    must specify type arguments explicitly when inference fails or is ambiguous — e.g.
    a type parameter not derivable from any argument (`CreateInstance<T>()`), when
    overloads make it ambiguous, or when you want a different type than inference
    picks — written as `Method<int>(args)`.

- id: csharp-generics-04
  answer: |
    `default(T)` produces the default value of the type parameter `T`: `null` for
    reference types, and a zeroed instance for value types (`0`, `false`, an all-zero
    struct). Generic code needs it because at compile time `T` is unknown, so you cannot
    write `null` or `0` literally — `default(T)` is the only way to obtain a neutral
    value that is correct for every possible `T`.

- id: csharp-delegate-01
  answer: |
    A delegate is a type-safe reference to methods with a matching signature — a
    function pointer with type checking, and the basis of callbacks and events.
    `Func<T1,...,TResult>` is a built-in generic delegate that returns a value (the
    last type argument is the return type). `Action<...>` is a built-in delegate that
    returns `void`. `Predicate<T>` is a `bool`-returning delegate used by methods like
    `List<T>.Find`/`RemoveAll`; it is essentially an alias for `Func<T, bool>` but
    carries the "test" semantics. All of these support multicast invocation.

- id: csharp-delegate-02
  answer: |
    The `event` keyword encapsulates a delegate field: outside code can only subscribe
    (`+=`) and unsubscribe (`-=`), and cannot invoke it or assign/clear the whole
    subscription list. The declaring type raises it safely (null-checked, typically via
    a local copy so the raise is thread-safe against concurrent unsubscribes). It
    prevents external code from accidentally invoking handlers or wiping all subscribers.

- id: csharp-delegate-03
  answer: |
    Lambdas capture variables by reference (the variable itself, via a closure object),
    not by value. In a `for` loop the loop variable is a single variable shared across
    iterations, so every lambda created in the loop sees the final value when invoked
    later. They are safe when the loop gives each iteration its own variable — a `foreach`
    iteration variable is per-iteration (since C# 5), so each lambda captures its own
    copy — or when you copy the loop variable into a local inside the loop body
    (`int j = i;`) and capture that local.

- id: csharp-delegate-04
  answer: |
    A multicast delegate combines several invocation lists via `+=`; invoking it calls
    every registered method in order. For a delegate with a return type, only the last
    call's return value is returned — earlier return values are discarded; for `void`
    delegates all are invoked. If any handler throws, invocation stops immediately and
    the exception propagates — subsequent handlers never run. To invoke each handler
    independently and handle failures, use `GetInvocationList()`.

- id: csharp-dispose-01
  answer: |
    `IDisposable` provides a deterministic way to release unmanaged/external resources
    (handles, streams, native memory) through `Dispose()`, instead of waiting for the
    GC. A `using` statement compiles to `try/finally` and disposes the object at the
    end of its block — scope-bound. A `using` declaration (`using var x = ...;`, C# 8)
    disposes at the end of the enclosing scope without needing braces; same effect,
    shorter syntax, and it keeps the variable in scope for the whole block.

- id: csharp-dispose-02
  answer: |
    `IAsyncDisposable` exposes `DisposeAsync()` for resources whose cleanup is itself
    asynchronous — flushing network streams, releasing connections or files
    asynchronously. `await using` (and `await using var` declarations) awaits
    `DisposeAsync` at the end of the scope. Use it when disposal genuinely needs to
    await I/O; otherwise plain `IDisposable`/`using` is simpler and sufficient.

- id: csharp-dispose-03
  answer: |
    A finalizer (`~ClassName` / `Finalize`) runs on the finalizer thread when the GC
    reclaims an unreachable object — nondeterministic timing, unspecified order, cannot
    be called explicitly, and it delays object death. `Dispose` is deterministic,
    immediate, and caller-controlled. A type needs a finalizer only when it owns
    unmanaged resources and must remain safe even if `Dispose` is never called (handles,
    native memory) — and then it should use the full dispose pattern with
    `GC.SuppressFinalize` so the finalizer does not run after explicit disposal.

- id: csharp-dispose-04
  answer: |
    Full pattern for a class owning both managed and unmanaged resources: implement
    `IDisposable`; keep a `private bool disposed` flag; `public void Dispose()` checks
    the flag, calls `Dispose(true)`, then `GC.SuppressFinalize(this)`.
    `protected virtual void Dispose(bool disposing)` disposes managed resources only
    when `disposing` is true (other managed objects are still alive) and always frees
    unmanaged resources. Add a finalizer `~ClassName() => Dispose(false);` for the
    un-disposed case. If the class is sealed and owns no unmanaged resources, skip the
    finalizer and the virtual method — just dispose directly in `Dispose()`.

- id: csharp-span-01
  answer: |
    Collection expressions (C# 12) are the `[ ... ]` syntax that builds a collection in
    a target-typed way — an array, `List<T>`, `Span<T>`, or any type with a `Collect`
    builder — e.g. `int[] a = [1, 2, 3];`. The spread element `..` splices another
    collection's elements into the expression, e.g. `[.. first, .. second]`, letting you
    concatenate or mix collections while preserving the target type's element type.
    (Distinct from `..` in list patterns, which is a slice.)

- id: csharp-span-02
  answer: |
    `Span<T>` is a contiguous region of memory over an array, `stackalloc` block, or
    string — a `ref struct`, so it is stack-only: it cannot be boxed, cannot be a field
    of a class or element of an array, and cannot live across an `await` because an
    async state machine stores locals in heap-allocated (boxed) objects, which ref
    structs cannot be. `ReadOnlySpan<T>` is the read-only variant. `Memory<T>` is the
    heap-safe, GC-tracked counterpart that can be stored in fields and used across
    awaits; you call `.Span` to get a `Span<T>`/`ReadOnlySpan<T>` for the actual work.

- id: csharp-span-03
  answer: |
    `stackalloc` allocates a block of memory on the stack and returns a `Span<T>` (or a
    pointer in unsafe code) — no GC pressure and automatic release at scope exit.
    Cautions: the size must be a compile-time constant (or bounded), so huge allocations
    risk a stack overflow (default stack ~1 MB); the memory is only valid within the
    current method/scope and must not escape (the ref-struct rules enforce this); the
    memory is uninitialized, so reference-type elements are dangerous; and it is most
    useful for small, short-lived buffers.

- id: csharp-dispose-04
  answer: |
    A `T[]` array is a fixed-size, contiguous heap allocation with `Length` and indexer
    access; it implements `IEnumerable<T>`/`IList<T>` but cannot grow. A `List<T>` is a
    growable wrapper over an internal array: it over-allocates capacity for amortized
    O(1) appends and offers `Add`/`Remove`/`Insert`/`Clear`/`Count`, at the cost of
    extra allocation and indirection. `params` (classic) lets a method accept a variable
    number of arguments, compiled into an array at the call site. C# 13 added params
    collections — `params` on collection types such as `Span<T>`/`ReadOnlySpan<T>` or
    `IReadOnlyList<T>` — so callers can pass any collection without the compiler
    allocating a throwaway array.

- id: csharp-span-04
  answer: |
    ## Arrays (T[]) vs List<T>

    Similarities: both are zero-indexed sequences of `T` stored contiguously in
    memory, both implement `IEnumerable<T>` (and `ICollection<T>`/`IList<T>`),
    and both work with LINQ extension methods. `List<T>` even stores its data
    in an internal `T[]` buffer. Differences:

    1. Kind of type. An array is a language/CLR construct built on
       `System.Array`: first-class at runtime, supports 1-D, rectangular
       multidimensional (`T[,]`, `T[,]',`) and jagged (`T[][]`) arrays.
       `List<T>` is an ordinary BCL class
       (`System.Collections.Generic.List<T>`) layered over an array.

    2. Size. Arrays are fixed-length: `Length` is set at construction and is
       read-only; "resizing" means allocating a new array and copying
       (`Array.Resize`, `Concat`, etc.). `List<T>` is dynamic: `Add`, `Insert`,
       `Remove`, `RemoveAt`, `Clear`; its internal buffer typically grows by
       roughly doubling capacity, and after removals spare capacity lingers
       until `TrimExcess`.

    3. Variance. Reference-type arrays are covariant: `string[]` converts to
       `object[]` at compile time, and storing a wrong-typed element fails at
       runtime with `ArrayTypeMismatchException`. `List<T>` is invariant
       (`List<string>` is not a `List<object>`).

    4. API surface. `List<T>` ships mutation/search helpers: `Find`, `FindIndex`,
       `Exists`, `ForEach`, `IndexOf`, `Contains`, `Sort`, `TrueForAll`,
       `ConvertAll`, `AsReadOnly`. Arrays provide indexing, `CopyTo`,
       `Array.Sort`/`Array.Reverse`, and efficient enumeration; anything else
       costs manual loops or LINQ (with its allocator churn).

    5. Overhead/layout. Minimal object overhead, cheap structured enumeration,
       easy pinning (`fixed`) and interop/marshalling make arrays the lower-level
       tool. `List<T>` adds object fields (buffer reference, `_size`, `_version`
       for enumeration-modification checks) and possible slack capacity, so
       indexed access and enumeration go through slightly more layers.

    6. Defaults (per the active guidance): both arrays and `List<T>` are
       reference types, so the default of an uninitialized field or local is
       `null` — never an empty collection. `default(T[])` and `default(List<T>)`
       are both `null`; you must instantiate (`new T[0]`, `new List<T>()`, or a
       collection expression `[...]` in modern C#) to get a usable empty
       sequence. This contrasts with value types, whose default is a zeroed,
       non-null instance.

    Choosing: fixed-size buffers, hot paths, multidimensional shapes, native
    interop -> arrays (often wrapped in `Span<T>`/`Memory<T>` for safe slicing);
    growing, frequently mutated collections -> `List<T>`.

    ## `params` collections

    `params` is a calling-convention modifier that lets a method accept a
    variable number of arguments instead of forcing callers to build an array:

    - Declaration: the signature may have one `params` parameter, and it must be
      last. Classic legal forms are single-dimensional arrays — `T[]`,
      `object[]`, or `System.Array` — including element types that are themselves
      arrays (`params string[][]` is legal because the parameter itself is a
      1-D array), while multidimensional `params int[,]` is illegal. Newer
      language versions reportedly extend `params` to `Span<T>`/
      `ReadOnlySpan<T>` (around the C# 13/.NET 9 timeframe), but I am not
      fully certain whether that shipped in C# 13 or a later release, so verify
      against current docs before depending on it.
    - Desugaring: `Sum(1, 2, 3)` compiles to `Sum(new[] { 1, 2, 3 })`. Passing a
      pre-built array (`Sum(existingArray)`) binds in "normal" form: the callee
      receives the caller's array instance with no defensive copy, so mutations
      inside the method leak back to the caller. (Span-based params, where
      supported, pass a slice/view rather than forcing a fresh array.)
    - Omission: calling with zero varargs yields an empty array, never `null` —
      the parameter is effectively guaranteed non-null under nullable reference
      types.
    - Overload resolution: candidates are considered in both normal form
      (argument is exactly the array type) and expanded form (varargs); normal
      form wins when both apply, and several `params` overloads can create
      ambiguity.
    - Example: `void Log(string level, params string[] messages)` invoked as
      `Log("info")` or `Log("info", "started", "done")`.
```
