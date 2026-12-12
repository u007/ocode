# csharp knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: csharp-null-01
  answer: |
    Nullable reference types (NRT, C# 8, opt-in via `#nullable enable`, project-level
    `<Nullable>enable</Nullable>`, or CLI `-nullable:enable`) give you compile-time flow
    analysis: the compiler warns (CS8600/CS8602/CS8603/etc.) when a non-nullable reference
    may receive or dereference null. Within an enabled context, `string` means "non-null"
    and `string?` means "may be null".

    Runtime effect of `?`: none. `string?` is still just `string` at runtime; the annotation
    is emitted only as `NullableAttribute`/`NullableContextAttribute` metadata for tooling.
    (Contrast `int?`, which is `Nullable<int>` — a real runtime struct, a different feature.)

    Runtime effect of `!` (null-forgiving): none. It only suppresses the relevant compiler
    warning at that expression; it does not change IL or add a check.

    Runtime effect of `#nullable enable`: none at runtime. It is a compile-time switch that
    turns on the annotations/warnings for the enclosing scope (`disable`, `restore`,
    `warnings not null` also exist). It also affects whether the compiler *emits* the nullable
    metadata attributes.

- id: csharp-null-02
  answer: |
    Value types derive from `ValueType`: they are stored inline (on the stack, or inline
    inside an object/array/field), assignment copies the whole value, and they have default
    value semantics (`Equals` compares fields). Reference types derive from `Object`: the
    variable holds a reference, assignment copies the reference, and equality is reference
    equality unless overridden.

    Surprises with structs in readonly fields / collections:
    - A struct stored in a `readonly` field cannot be mutated through that field — assigning
      to one of its members is a compile error (you cannot write through a readonly field).
      A `readonly struct` type additionally forbids mutating `this` in its own members.
    - A struct obtained from a collection (`list[i]`, `dict[key]`) is a *copy*: mutating a
      member of the returned value is a compile error (CS1612 "cannot modify the return value
      ... because it is not a variable"), or if you copy it out and mutate, the collection is
      unaffected — you must fetch, mutate, and write the whole struct back.
    - Boxing a struct and unboxing later copies: mutations to the box do not propagate to the
      original, and `struct.Equals`/`GetHashCode` on a boxed value pay boxing/allocation costs.
    - `foreach` over a struct list can copy the element; and structs are copied on every
      assignment/pass, which is a common perf trap.

- id: csharp-null-03
  answer: |
    `record class` (C# 9+): a reference type whose compiler synthesizes value-based equality —
    `Equals`, `==`/`!=`, `GetHashCode`, `ToString`, and `PrintMembers` — plus a `with`
    expression for non-destructive mutation and a protected copy constructor. Positional
    records (`record P(int X, int Y)`) generate a deconstructing constructor and `init`-only
    properties. Mutability is whatever you declare: positional params are `init`, but you can
    add `{ get; set; }` members.

    `record struct`: same value-based equality and `with` support, but it is a struct — stored
    inline, copied on assignment, never null, and `readonly record struct` is common. Equality
    is still field-based, not reference-based.

    Plain `class`: reference equality by default (`Object.Equals` compares references), no
    synthesized `==`/`GetHashCode`, no `with`, no positional constructor, and mutability is
    entirely up to the declared members. Use `record` for value-like DTOs/entities you compare
    by content; use `class` for identity-based objects.

- id: csharp-null-04
  answer: |
    `init` (C# 5-era... precisely C# 9 for `init` accessors): an accessor that can only be
    called during object initialization — an object initializer or a constructor. It is
    compile-time enforced (the `IsExternalInit` marker type); after construction the property
    is effectively read-only. `required` (C# 11): a member that *must* be set by any object
    initializer/creation of the type; omitting it is a compile error (CS9035).

    They combine naturally: `public required string Name { get; init; }` means "you must set
    it, and only during initialization." `required` also works on fields and on records
    (including positional records, where the generated properties are `init` and can be marked
    `required`). A `with` expression satisfies `required` because it copies all existing
    values. `required` + `init` together give you construction-time completeness with
    post-construction immutability.

- id: csharp-pattern-01
  answer: |
    A switch *expression* (C# 8) is an expression: it produces a value, uses pattern-based
    arms (`case <pattern> when <guard> => result;`), has no fall-through, and is exhaustive-
    checked. A switch *statement* is a statement: it uses `case` labels with an optional
    `goto case` fall-through, performs control flow, and produces no value.

    Exhaustiveness: for a switch *expression* over an enum, `bool`, or a closed type set, the
    compiler requires every case to be handled — otherwise error CS8509 ("The switch expression
    does not handle some inputs..."). You satisfy it with a `default`/discard `_` arm or by
    covering all values. For a switch *statement* over an enum, unhandled cases are simply
    skipped with no error (and no exhaustiveness warning by default). So the difference is:
    switch expressions force you to account for every input; switch statements do not.

- id: csharp-pattern-02
  answer: |
    Property patterns match an input by testing its members: `case Person { Name: "Ada", Age: > 30 }:`
    matches when the `Name` property equals "Ada" and `Age` is greater than 30. The member
    pattern's inner pattern can be any pattern (constant, declaration, relational, list, etc.),
    and `when` guards can refine it.

    Positional patterns (C# 9) destructure a positional record or a type with a `Deconstruct`
    method: `case Point(0, 0):`, `case (var x, var y):`. They bind by position rather than by
    member name, and work on any type supporting deconstruction (records, tuples, or user
    `Deconstruct` implementations).

    Binding: you bind with declaration patterns (`var x`, `int n`) or by naming an existing
    variable; the bound variable is definitely assigned only in the branch where the pattern
    matched, and its scope is that branch (or the enclosing block for a `case` block). Nested
    patterns combine both: `case Order { Customer: { Id: 1 }, Items: [_, ..] }:`.

- id: csharp-pattern-03
  answer: |
    Relational patterns compare the input with `<`, `>`, `<=`, `>=` against a constant
    (`case int n when n is > 0 and < 10:` or `case > 5:`); they work on types supporting the
    corresponding comparison operator.

    Logical patterns combine patterns: `and`, `or`, `not` (and `not` can prefix a pattern,
    e.g. `case not (1 or 2):`). `and`/`or` short-circuit and can carry declarations on the
    left side, which then scope into the right side (`case > 0 and < 10:`).

    List patterns (C# 11) match sequences: `[1, 2, 3]`, length patterns (`[1, .., 5]` slices
    and requires a minimum length), and the rest/slice `..` (`[_, .. var rest]`,
    `[var first, ..]`). They apply to arrays and spans (and, depending on language version,
    other sequence types); for general `IEnumerable<T>` they are not supported in C# 11.
    A `when` guard can be attached to any pattern clause.

- id: csharp-pattern-04
  answer: |
    `obj is Customer c` is a type pattern with a declaration: it performs the type test and,
    only if it succeeds, declares a new variable `c` of type `Customer` (the narrowed type).
    A plain `is` check plus a cast requires two operations and an explicit cast; the `is` form
    does both in one step and gives you a correctly-typed variable.

    Scope: the bound variable is in scope only where the pattern is known to have matched —
    i.e., in the "true" branch of the `is` expression (the `case` block, or the expression
    after `&&`/`||`/`!` flow). It is definitely assigned there and out of scope (or unassigned)
    otherwise. With `is not Customer c`, the variable is in scope in the negated branch instead.
    It also composes with nullable analysis: `obj is not null c` narrows away null.

- id: csharp-linq-01
  answer: |
    Deferred (lazy) execution: the query is not run when you build it; it builds a pipeline of
    operators and only executes when something enumerates it. Immediate execution runs the
    query at the point of the call.

    Deferred operators are the standard query operators that return `IEnumerable<T>`/
    `IQueryable<T>`: `Where`, `Select`, `SelectMany`, `OrderBy`/`ThenBy`, `GroupBy`, `Join`,
    `Take`/`Skip`, `Distinct`, `Concat`, `Zip`, etc. They execute on enumeration.

    Immediate/terminal operators force execution: `ToList`, `ToArray`, `ToDictionary`,
    `ToLookup`, `Count`, `LongCount`, `Any`, `All`, `First`/`FirstOrDefault`, `Single`,
    `Last`, `Max`, `Min`, `Sum`, `Average`, `Aggregate`, `Contains`, `SequenceEqual`, and
    `ForEach` (on `List<T>`). Also `foreach` itself is the enumerator that triggers deferred
    pipelines. Note that even "immediate" operators are only immediate relative to the call —
    they still walk the deferred pipeline.

- id: csharp-linq-02
  answer: |
    `IEnumerable<T>` executes in-process: the data is pulled (often already loaded into memory)
    and filtered/sorted by .NET delegates. `IQueryable<T>` builds an *expression tree* that a
    provider (e.g., EF Core, or a custom `IQueryProvider`) translates into the backend's query
    language — typically SQL — and only executes when enumerated.

    Danger of mixing: once you call `.AsEnumerable()`, `.ToList()`, `.ToArray()`, or use an
    operator that forces client evaluation, the rest of the pipeline runs in memory instead of
    the database. In EF Core this can pull entire tables into the process (memory blowup, no
    index use) or throw a "no translate" translation error (EF Core 3+ rejects non-translatable
    expressions rather than silently client-evaluating them). Also, `IQueryable` laziness means
    the query is not sent until a terminal operator runs, so ordering of `.Where` vs
    `.AsEnumerable` matters a lot.

- id: csharp-linq-03
  answer: |
    Because most LINQ operators are deferred, the query variable is a *recipe*, not a result.
    Enumerating it twice re-executes the whole pipeline: side effects (logging, `yield` bodies,
    counters, DB calls) run again, results may differ if the underlying data changed, and you
    pay the cost twice. For `IQueryable` it is an extra round trip to the database; for
    one-shot sources (a `Stream`, an `HttpContent`, a `yield` over a disposable) the second
    enumeration can fail or return nothing.

    Avoid it by materializing once — `var list = query.ToList();` (or `ToArray()`,
    `ToDictionary`) — and reusing the materialized collection; or wrap in `Lazy<T>`; or restructure
    so each terminal operation has its own query. Never rely on a deferred query being stable
    across enumerations.

- id: csharp-linq-04
  answer: |
    `First` returns the first element and throws `InvalidOperationException` if the sequence is
    empty. `FirstOrDefault` returns the first element or `default(T)` if empty — it never throws
    for emptiness. `Single` returns the only element and throws if there is more than one
    (and if there are none); `SingleOrDefault` returns the single element or `default(T)`.

    Value-type gotcha: `FirstOrDefault` on `int`, `bool`, `DateTime`, or a struct returns
    `0`/`false`/`default`, which is indistinguishable from "found a default value." So
    `list.FirstOrDefault() == 0` cannot tell you whether the list was empty. Use
    `Nullable<T>`-returning variants (e.g., `FirstOrDefault` on `int?`), check `Any()` first,
    or use `TryGetNonEnumeratedCount`/`Count` when available. Also note `First`/`Single` throw
    rather than return, so they are not safe for "maybe empty" cases.

- id: csharp-async-01
  answer: |
    Use `ValueTask`/`ValueTask<T>` (System.Threading.Tasks.Extensions) when an async operation
    frequently completes *synchronously* — cached results, `Task.CompletedTask`, hot paths where
    you want to avoid allocating a `Task` object. It is a struct, so a synchronously-completed
    result avoids heap allocation; if it does complete asynchronously it wraps a `Task`, so you
    pay a small overhead instead.

    Consumption rules: a `ValueTask` must be consumed exactly once. You may not await it twice
    (the second await is undefined/throws), you may not store it and await it later more than
    once, and you should not block on it with `.Result`/`.Wait()` (that can deadlock or throw).
    Do not return it from a method whose caller might cache or re-await it; prefer `Task<T>` for
    public APIs where the completion mode is unknown or asynchronous is likely. If you must
    reuse, convert with `.AsTask()`. Also `ValueTask` cannot be used as a field of a class and
    cannot be awaited in a `foreach`-style loop safely if it may be re-enumerated.

- id: csharp-async-02
  answer: |
    The compiler rewrites an `async` method into a state machine: a generated struct/class
    implementing `IAsyncStateMachine` with `MoveNext`, `SetStateMachine`, and a builder
    (`AsyncTaskMethodBuilder`, `AsyncVoidMethodBuilder`, etc.). Each `await` becomes a
    resumption point: the awaiter's `GetAwaiter().IsCompleted`/`OnCompleted`/`GetResult` are
    used, and the method returns a `Task`/`Task<T>` immediately — possibly not yet completed.

    Blocking on `.Result`/`.Wait()` blocks the calling thread. If the awaited continuation needs
    to run on that same thread — because a `SynchronizationContext` (UI thread, ASP.NET classic)
    was captured — the continuation is posted to a blocked context and nothing can proceed:
    deadlock. Without a sync context (ASP.NET Core, console) it usually does not deadlock but
    blocks a thread-pool thread, causing thread starvation; `.Result`/`.Wait()` also wrap
    exceptions in `AggregateException`. The fix is to `await` all the way up, or use
    `ConfigureAwait(false)` in library code.

- id: csharp-async-03
  answer: |
    `ConfigureAwait(false)` tells the awaiter not to capture the current `SynchronizationContext`
    (or `TaskScheduler`) and not to resume the continuation on it. The continuation instead runs
    on whatever thread the awaited task completes on (typically a thread-pool thread).

    It is recommended in library code because libraries should not assume or depend on a caller's
    context: capturing the context can cause deadlocks (if the caller blocks on the result) and
    unnecessary context switches. It does not make the work run on a background thread, and it
    does not change the semantics of the operation — only where the continuation is posted. In
    ASP.NET Core / console apps there is no sync context, so it is mostly a no-op there, but it
    is still good hygiene for reusable libraries.

- id: csharp-async-04
  answer: |
    `CancellationToken` is a value type that references a cancellation source
    (`CancellationTokenSource`). You check `token.IsCancellationRequested`, call
    `token.ThrowIfCancellationRequested()` (throws `OperationCanceledException`), or
    `Register`/`Unregister` callbacks. `CancellationTokenSource.Cancel()` (or `CancelAfter`)
    flips the state and runs callbacks; tokens can be linked/combined. Passing the token down
    the call chain lets cooperative cancellation propagate through `Task`s, `await`s, and
    `CancellationToken`-accepting APIs; an unobserved cancellation surfaces as
    `TaskCanceledException`/`OperationCanceledException` on the task.

    `IAsyncEnumerable<T>` is an async lazy sequence exposing `GetAsyncEnumerator()`; `await foreach`
    pulls from it, awaiting each `MoveNextAsync` and disposing via `DisposeAsync`. It lets you
    stream results asynchronously (network, DB cursors, file reads) without blocking a thread
    between items, and it composes with `CancellationToken` and LINQ-to-objects async operators.

- id: csharp-generics-01
  answer: |
    A `where` constraint restricts what type arguments a generic type/method accepts, which lets
    the compiler emit code that uses the constrained members (e.g., `new T()`, `CompareTo`,
    interface members) and gives better overload resolution and error messages.

    Main kinds:
    - `where T : class` — reference type.
    - `where T : struct` — non-nullable value type.
    - `where T : new()` — has a public parameterless constructor.
    - `where T : BaseClass` — derives from a specific class (at most one base-class constraint).
    - `where T : IInterface` — implements an interface (any number, combined with the others).
    - `where T : unmanaged` and `where T : notnull` (C# 9).
    - `where T : allows ref struct` (C# 13) for ref-struct type arguments.
    Multiple constraints are comma-separated; the base-class constraint must come first.
    Without constraints, `T` only supports `Object` members (`ToString`, `Equals`, `GetHashCode`,
    `GetType`).

- id: csharp-generics-02
  answer: |
    Variance lets a generic type be used with a more derived or base type argument than declared.
    `out T` is covariant: `T` is only produced (output positions) — e.g., `IEnumerable<out T>`,
    `Func<out T>`, `IComparer<out T>`? (no — `IComparer` is contravariant). Covariance allows
    `IEnumerable<string>` to be used as `IEnumerable<object>`.

    `in T` is contravariant: `T` is only consumed (input positions) — e.g., `IComparer<in T>`,
    `Action<in T>`, `IEqualityComparer<in T>`. Contravariance allows `IComparer<object>` to be
    used as `IComparer<string>`.

    Variance applies only to generic *interfaces* and *delegates* — not to classes or structs
    (those are invariant). At runtime, covariance/contravariance only works with reference-type
    arguments (value types are sealed, so no conversion); the compiler enforces the usage rules
    (a covariant parameter cannot appear in an input position, etc.). The CLR supports variance
    natively; you declare it with `out`/`in` on the type parameter.

- id: csharp-generics-03
  answer: |
    For a generic method, the compiler infers type arguments from the argument types (and, since
    C# 10, from the target type of the conversion, lambda/`new()` expressions, and method-group
    conversions). Inference proceeds from each argument's type to the corresponding type
    parameter; if a type parameter appears only in the return type or in positions that cannot be
    inferred, it cannot be deduced.

    You must specify type arguments explicitly when:
    - inference fails (a type parameter is not inferable from any argument),
    - the inferred type does not satisfy a constraint,
    - you need a different type than inference would pick (e.g., widening a numeric type),
    - the method is overloaded and the argument types are ambiguous,
    - you are calling with an interface/abstract type and want the base type.

    Syntax: `Method<int>(arg)` or `Method<T>(arg)`; you can also use target-typed inference
    (`List<int> x = Method();`) or `default`/`new()` to help. Explicit specification bypasses
    inference entirely.

- id: csharp-generics-04
  answer: |
    `default(T)` produces the default value of `T`: `null` for reference types and `Nullable<T>`,
    and the zero-initialized value for numeric, `bool`, `enum`, and struct types (all fields
    zeroed recursively). The `default` literal (C# 7.1) is the shorthand: `default`,
    `default(int)`, `default!`.

    Generic code needs it because at compile time `T` is unknown, so you cannot call `new T()`
    (no `new()` constraint) nor write `null`/`0` directly in a type-safe way. `default(T)` gives
    a well-defined "empty" value with no runtime cost — the JIT emits `initobj`/`ldnull` — and it
    is the basis for "is this parameter/field set?" checks, sentinel values, and initializing
    generic buffers. Note `default(T)` is *not* the same as "uninitialized": it is a valid value
    for every `T`.

- id: csharp-delegate-01
  answer: |
    A delegate is a type-safe function pointer: a reference type (deriving from `Delegate`/
    `MulticastDelegate`) that holds references to methods with a matching signature. You declare
    one with `delegate int Op(int x);` or use the built-in generic delegates.

    - `Func<T1, ..., TResult>` — returns a value; up to 16 input type parameters plus the return
      type (`Func<int, string>`, `Func<T, bool>`).
    - `Action<T1, ...>` — returns void; up to 16 input type parameters.
    - `Predicate<in T>` — `bool Predicate<T>(T obj)`, used by `List<T>.Find`, `Exists`,
      `TrueForAll`, `Array.FindAll`; now largely superseded by `Func<T, bool>`.

    Delegates are immutable, combine with `+`/`+=`, subtract with `-`/`-=`, expose
    `GetInvocationList`, and are created from method groups or lambdas. `BeginInvoke`/`EndInvoke`
    exist for the old async pattern but are obsolete; prefer `Task`-based async.

- id: csharp-delegate-02
  answer: |
    `event` wraps a delegate field and restricts outside access: consumers can only subscribe
    (`+=`) and unsubscribe (`-=`) via the generated `add`/`remove` accessors. They cannot invoke
    the delegate (`Invoke`), assign to it, or set it to `null` — which prevents external code
    from firing the event or wiping the whole invocation list.

    The compiler generates thread-safe `add`/`remove` accessors (in modern .NET using
    `Interlocked.CompareExchange`; older versions used a lock), so subscribing/unsubscribing is
    safe. The field itself is private (or protected if you declare a protected event for derived
    classes), so only the declaring type can raise it. By convention events use the
    `EventHandler<T>` pattern with `(object sender, TEventArgs e)`.

- id: csharp-delegate-03
  answer: |
    In C#, a `for` (or `while`) loop variable is a *single* variable shared across all iterations,
    so every lambda created in the loop captures that same variable. When the lambdas run later,
    they all read the final value — the classic "all buttons print 10" bug.

    They are safe when each lambda captures a distinct variable. Options:
    - `foreach` — since C# 5 the iteration variable is per-iteration, so capturing it is safe.
    - Copy the variable inside the loop: `for (int i = 0; i < n; i++) { int local = i; actions.Add(() => Use(local)); }`
      — each lambda captures its own `local`.
    - Or capture a value directly (e.g., pass it as a parameter, or use a closure over a fresh
      object/record).
    The same applies to `async` lambdas and to capturing in nested loops; the rule is that the
    captured variable must be distinct per iteration, or you must snapshot its value.

- id: csharp-delegate-04
  answer: |
    A multicast delegate holds an invocation list of several methods, combined with `+`/`+=`
    (or `Delegate.Combine`) and reduced with `-`/`-=`. Invoking it calls each delegate in order,
    sequentially and synchronously, on the calling thread.

    Return values: only the *last* delegate's return value is returned; earlier ones are
    discarded. If the delegate returns `void`, there is no return value at all.

    Exceptions: if any delegate throws, invocation stops immediately, the remaining delegates are
    not called, and the exception propagates to the caller (the whole invocation fails). To
    isolate failures you must call each delegate individually via `GetInvocationList()`. Note
    that a multicast delegate with no subscribers is `null`, so null-check (or use
    `?.Invoke()`) before invoking.

- id: csharp-dispose-01
  answer: |
    `IDisposable` declares `void Dispose()`, the contract for releasing unmanaged resources
    (handles, streams, native memory) and other deterministic cleanup. The caller decides *when*
    to release, giving deterministic cleanup instead of waiting for the GC.

    `using (var x = Get()) { ... }` is a statement: the variable is scoped to the block, and
    `Dispose` is called at the end of the block — compiled to `try`/`finally`, so it runs even
    if an exception is thrown.

    `using var x = Get();` (C# 8) is a declaration: no braces; the variable is disposed at the
    end of the *enclosing scope* (the block or method body where it is declared), with the same
    `try`/`finally` semantics. So the difference is scope granularity: a `using` statement
    disposes at the end of its own block, a `using` declaration at the end of the surrounding
    block. Both require `IDisposable`; for async cleanup use `await using` with
    `IAsyncDisposable`.

- id: csharp-dispose-02
  answer: |
    `IAsyncDisposable` declares `ValueTask DisposeAsync()`, for types whose cleanup involves
    awaiting — flushing buffers, closing network connections, releasing async resources.
    `await using` (C# 8) is the async counterpart of `using`: it disposes the variable at scope
    exit and *awaits* the disposal. It requires the enclosing method to be `async` and return
    `Task`/`ValueTask` (or be an async lambda/iterator). There is also a `await using` declaration
    form (C# 8/9) equivalent to `using` declaration but async.

    Use `IAsyncDisposable`/`await using` when `Dispose` would have to block on I/O; use
    `IDisposable`/`using` for synchronous cleanup. A type can implement both — `Dispose` for the
    sync path and `DisposeAsync` for the async path — and `Dispose` should call
    `DisposeAsync().AsTask().GetAwaiter().GetResult()` only when safe, or duplicate the logic.
    Note that plain `using` will not compile against an `IAsyncDisposable`-only type; you must
    use `await using`.

- id: csharp-dispose-03
  answer: |
    A finalizer (`~Type()`, compiled to `Finalize`) is called by the GC at an unspecified time
    when the object becomes unreachable, on a dedicated finalizer thread. It is nondeterministic,
    unordered, may never run (or the process may exit first), and you cannot force or schedule it.
    It is a safety net only.

    `Dispose` is deterministic: the caller invokes it promptly and controls the timing.

    A type needs a finalizer only when it owns unmanaged resources *and* there is a real risk
    `Dispose` will not be called — and even then the modern preference is `SafeHandle`/
    `Microsoft.Win32.SafeHandles`, which handles the finalization for you. If a type only manages
    managed resources, it needs no finalizer. When you do add one, use the full dispose pattern
    with `GC.SuppressFinalize(this)` so the finalizer does not run after explicit disposal.

- id: csharp-dispose-04
  answer: |
    The full pattern for a class owning both managed and unmanaged resources:

    ```csharp
    public class Widget : IDisposable
    {
        private bool _disposed;

        public void Dispose()
        {
            Dispose(true);
            GC.SuppressFinalize(this);   // don't run the finalizer
        }

        protected virtual void Dispose(bool disposing)
        {
            if (_disposed) return;       // guard against double dispose
            if (disposing)
            {
                // free managed resources (other IDisposable fields)
            }
            // free unmanaged resources (always)
            _disposed = true;
        }

        ~Widget() => Dispose(false);     // finalizer: unmanaged only
    }
    ```

    Key points: `Dispose()` is public and suppresses finalization; `Dispose(bool)` is
    `protected virtual` so derived classes can extend it; the `_disposed` flag makes it
    idempotent; the finalizer calls `Dispose(false)` so it never touches managed objects (which
    may already be collected) — only unmanaged ones. `GC.SuppressFinalize` avoids the finalizer
    running and improves performance. In modern .NET prefer `SafeHandle` over hand-written
    finalizers, and add `IAsyncDisposable`/`DisposeAsync` when cleanup is asynchronous.

- id: csharp-span-01
  answer: |
    Collection expressions (C# 12) are a unified, target-typed syntax for building collections:
    `int[] a = [1, 2, 3];`, `List<string> b = ["x", "y"];`, `Span<int> s = [1, 2, 3];`. The
    compiler picks the most efficient representation for the target type (array, `List<T>`,
    `Span<T>`, or a custom type via the collection-builder pattern / `IEnumerable`), so the same
    literal works everywhere. They support `new[] { ... }`-style duplication, nested expressions,
    and spread.

    The spread element `..` expands a sequence inline into the collection:
    `int[] combined = [1, ..middle, 9];` splices `middle`'s elements between 1 and 9. It works
    with arrays, spans, and any enumerable/`IEnumerable<T>` source (the compiler materializes as
    needed). A collection expression may contain at most one spread element in a given position
    (multiple spreads are not allowed in C# 12 — verify against your language version), and the
    spread source is evaluated once.

- id: csharp-span-02
  answer: |
    `Span<T>` is a `ref struct` — a managed byref plus length/size — giving a type-safe,
    memory-safe view over contiguous memory (array, `stackalloc`, `string`, another span).
    `ReadOnlySpan<T>` is the immutable view. `Memory<T>`/`ReadOnlyMemory<T>` are the heap-friendly
    counterparts: they can be stored in fields, boxed, used as generic type arguments, and passed
    across `await`.

    `Span<T>` cannot be a field of a class or struct, cannot be boxed, cannot be a generic type
    argument (without `allows ref struct`), and cannot be captured by a lambda, iterator, or async
    state machine — because a `Span` may point to *stack* memory or another byref location, and
    heap objects could outlive that memory. Storing it in a heap-allocated async state machine
    (which is what happens across an `await`) would be unsafe, so the CLR forbids it. Use
    `Memory<T>` when you need to retain or pass the view across an `await`; use `Span<T>` for
    short-lived, stack-local, high-performance slicing.

- id: csharp-span-03
  answer: |
    `stackalloc` allocates a block of memory on the thread's stack and returns a pointer (`T*`)
    or, with `Span<T>`, a span over that memory. It is zero-initialized and freed automatically
    when the method returns — no GC involved, so it is very fast for small temporary buffers.
    Size may be a compile-time constant or a runtime value (bounded).

    Cautions:
    - Large allocations can overflow the stack (default ~1 MB, configurable per thread); there is
      no exception/GC safety net — a stack overflow crashes the process.
    - The memory must not escape the method: returning a `Span<T>` over `stackalloc` memory, or
      storing it somewhere heap-allocated, is undefined behavior (the compiler may allow it; it
      is your responsibility).
    - `stackalloc` with a pointer type requires an `unsafe` context; `stackalloc` into `Span<T>`
      does not.
    - It cannot be used in async/iterator methods (ref-struct restrictions).
    - For larger or escaping buffers prefer `ArrayPool<T>.Shared` / `Memory<T>`.

- id: csharp-span-04
  answer: |
    `T[]` is a fixed-size, contiguous, zero-based array implementing `IList<T>`/`ICollection<T>`;
    its length never changes and it is a reference type. `List<T>` wraps an internal array but is
    dynamic: it grows/shrinks (`Add`, `Remove`, `Insert`, `RemoveAt`), tracks `Count` separately
    from capacity, and exposes richer members (`Find`, `ForEach`, `Contains`, `TrueForAll`-style
    helpers, `Capacity`). `List<T>` is generally more flexible but has extra indirection and
    amortized growth cost; arrays are lighter and have a stable length.

    `params` lets a method accept a variable number of arguments without the caller building an
    array: `void Write(params int[] values)` can be called as `Write(1, 2, 3)`. It must be the
    last parameter in the signature, and only one `params` is allowed per signature. If the
    caller passes an existing `T[]` expression it is passed directly (no copy); otherwise the
    compiler creates a new array at the call site. C# 13 generalized this to "params collections"
    — `params` on any collection type that supports collection-expression construction (e.g.,
    `params ReadOnlySpan<int>`, `params List<int>`), which can avoid the array allocation.
```
