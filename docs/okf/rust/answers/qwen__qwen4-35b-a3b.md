# rust knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: rust-ownership-01
  answer: |
    `let b = a;` moves the String: ownership transfers to `b`, and `a` is left
    in a moved-from state. Using `a` afterwards (printing it, reading its length)
    is a compile error — "borrow of moved value: `a`". Why: Rust models memory as
    having exactly one owner; the old owner stops being responsible for freeing,
    so a second use of `a` would be a dangling/double-free hazard. If you only want
    to look at the data, borrow it (`let b = &a;`) or clone it (`let b = a.clone();`)
    to keep both usable.

- id: rust-ownership-02
  answer: |
    `Copy` is a marker for types whose "copy" is a bitwise memcpy with no
    resource cleanup: assignment copies implicitly and the source stays fully
    usable. `Clone` is an ordinary trait with a `.clone()` method that may do
    arbitrary (possibly expensive, allocating) work, and it must be called
    explicitly. A type implementing `Drop` cannot be `Copy` because a copied
    value would create a second logical owner while `Drop::drop` would run for
    the original too — guaranteed double-free/double-close. Rust therefore forbids
    `Drop + Copy` (and `Drop` also blocks `Copy` derivation implicitly); such
    types must use `Clone` for duplication.

- id: rust-ownership-03
  answer: |
    Passing a `Vec<T>` by value moves it into the callee, so the caller no longer
    owns it and later use fails to compile (moved value). Options, depending on
    intent: (1) pass a shared borrow `&[T]` (prefer slices over `&Vec<T>`);
    (2) pass `&mut Vec<T>` if the function must modify it and you keep ownership;
    (3) take it by value and return it (or return it through an Out param) if the
    function genuinely consumes/transfers it; (4) `clone()` it if duplication is
    acceptable; (5) restructure so the vector is consumed once and never needed
    again. Avoid `&Vec<T>` in signatures when a slice will do — it over-constrains.

- id: rust-borrowing-01
  answer: |
    Core rule: for any given value you may have either any number of immutable
    references (`&T`) OR exactly one mutable reference (`&mut T`), never both at
    the same time, and no reference may outlive the value it points to. (Raw
    pointers step outside this system.) This statically eliminates whole classes
    of C bugs: data races (concurrent read/write through aliases), use-after-free
    and dangling pointers, iterator invalidation, and "aliasing plus mutation"
    logic errors — all rejected at compile time rather than showing up as
    undefined behavior at runtime.

- id: rust-lifetimes-01
  answer: |
    A lifetime annotation like `'a` expresses a *relationship*: "this reference is
    expected to remain valid at least as long as region `'a`." It constrains the
    borrow checker's proof that borrows don't outlive their data. It does NOT
    extend or change how long anything lives — there is no runtime cost and no
    codegen effect; lifetimes are purely a compile-time description of existing
    scopes. Annotations are usually unnecessary (elision covers most cases) but
    are required when a function has multiple inputs producing an output
    reference, or when storing references in structs/closures.

- id: rust-lifetimes-02
  answer: |
    Three elision rules apply in order: (1) every elided input lifetime gets its
    own distinct lifetime parameter; (2) if there is exactly one input lifetime,
    it is assigned to every elided output lifetime; (3) if there is a `&self` or
    `&mut self` parameter, that receiver's lifetime is assigned to all output
    lifetimes. For `fn first(s: &str) -> &str` there is one input lifetime, so
    rule 2 applies and it desugars to `fn first<'a>(s: &'a str) -> &'a str`.
    If there were two unrelated input references and an output, elision fails and
    you must annotate manually.

- id: rust-lifetimes-03
  answer: |
    `&'static T` is a *reference* that is valid for the entire duration of the
    program — string literals, `const` items, and other permanently-lived data.
    `T: 'static` is a *bound* on a type meaning "this type contains no borrowed
    data with a shorter lifetime" — i.e. it is allowed to live arbitrarily long.
    An owned `String`, `i32`, or `Vec<u8>` satisfies `T: 'static` even though the
    individual value is short-lived, because it owns everything it references.
    So `'static` on a reference asserts duration; `'static` as a bound asserts
    the absence of non-static borrows. Bounds like `T: 'static` show up in
    `Box<dyn Error + 'static>`, `thread::spawn`, and `'static` futures.

- id: rust-lifetimes-04
  answer: |
    Trait objects get a default lifetime bound depending on position: behind a
    reference (`&'a dyn Trait`) the object lifetime defaults to that reference's
    `'a`; in owned/boxed or generic positions (`Box<dyn Trait>`, `dyn Trait`
    inside a struct field without a reference) the default is `'static`. You need
    an explicit `+ 'a` when the trait object itself stores borrowed data that
    cannot live for the whole program — e.g. `Box<dyn Error + 'a>` for errors
    that borrow from an input, or `struct Parser<'a> { src: &'a str, cb: Box<dyn
    Fn(&str) + 'a> }` — otherwise the compiler rejects it because the implied
    `'static` bound is unsatisfiable. The bound says "whatever this object
    borrows must outlive `'a`", preventing the object from outliving its data.

- id: rust-traits-01
  answer: |
    Generics (`fn f<T: Trait>(t: T)`) use static dispatch: the compiler
    monomorphizes a specialized copy of `f` per concrete type, calls are direct,
    inlining and full optimization are possible, and there is zero indirection —
    at the cost of longer compile times and larger binaries. Trait objects
    (`&dyn Trait` / `Box<dyn Trait>`) use dynamic dispatch: one copy of the code
    plus a vtable lookup per call, enabling heterogeneous collections
    (`Vec<Box<dyn Trait>>`) and smaller/faster-compiling code, at the cost of
    vtable indirection, less optimization (methods are hard to inline across the
    boundary), and requiring `Sized`-free designs. Choose generics when performance
    and per-type specialization matter; trait objects when you need heterogeneity
    or to cut compile time/binary size.

- id: rust-traits-02
  answer: |
    In argument position (`fn send(msg: impl Display)`), `impl Trait` is sugar for
    an anonymous generic parameter — the *caller* picks the concrete type at each
    call site, and the function body may use it in any way the trait allows
    (also called "universal"/parameter-level impl trait). In return position
    (`fn make() -> impl Iterator<Item = u32>`), the *callee/function body* fixes
    one concrete type, hidden opaquely from the caller — the caller cannot name it
    or rely on which type it is, only on the trait's methods. So: argument position
    = caller chooses (input flexibility), return position = implementor chooses
    (output hiding, e.g. returning a private concrete iterator type).

- id: rust-traits-03
  answer: |
    The orphan rule (coherence) says you may only write `impl Trait for Type` if
    at least one of `Trait` or `Type` is defined in your local crate (or is a
    local fundamental wrapper / covered by a blanket impl). `Display` comes from
    std and `Vec<T>` comes from std, so both sides are foreign — forbidden, because
    another crate could already have written that impl (or std could add it later),
    producing conflicting implementations and breaking global coherence. The
    standard workaround is a newtype: `struct Wrapper(Vec<T>);` then
    `impl Display for Wrapper`, which is legal because `Wrapper` is local.

- id: rust-error-01
  answer: |
    Return `Option<T>` when absence is a normal, expected outcome and there is no
    interesting reason to explain — lookups, optional fields, `Iterator::next`,
    parsing something optional. Callers can branch on `is_some()`/`unwrap_or`.
    Return `Result<T, E>` when failure is possible and *diagnosable*: the caller
    should know what went wrong (I/O error, parse failure, permission denied) and
    typically propagate or log it. Anti-patterns to avoid: using `Option` where the
    missing case carries real diagnostic value, and using `Result<T, ()>`-style
    empty errors just to signal failure. `Option` for "not found", `Result` for
    "failed, here's why".

- id: rust-error-02
  answer: |
    On `Result<T, E>`, the `?` operator expands roughly to: match on the value;
    if `Ok(v)`, evaluate to `v` and continue; if `Err(e)`, convert `e` into the
    enclosing function's error type via `From::from(e)` (that conversion is the
    key part — it lets you propagate a lower-level error into a higher-level one),
    then `return Err(converted);` immediately from the function. Requirements: the
    return type must implement `Try`, and the target error type must implement
    `From<E>`. On `Option`, `?` similarly returns `None` early instead of unwrapping.

- id: rust-error-03
  answer: |
    Panic when the program has entered an unrecoverable, logically impossible
    state — violated internal invariants, broken assumptions after exhaustive
    checking, bugs in examples/tests/prototypes, or "should never happen" cases
    where continuing would be worse than crashing. Return `Result` for expected,
    recoverable failures caused by the outside world: user input, file/network
    errors, missing resources, timeouts — anything a caller can legitimately
    handle or retry. Practical rules: libraries should almost never panic across
    their API boundary (unexpected panics are UB-adjacent in some contexts and
    hostile to callers); `unwrap()`/`expect()` are fine in tests, prototypes, and
    clearly-justified post-condition checks, and `expect("reason")` beats bare
    `unwrap()` because it documents the assumption.

- id: rust-error-04
  answer: |
    Define a custom error enum (or struct) implementing `std::error::Error`
    (which requires `Display` + `Debug`), and provide a `From<UnderlyingError>`
    impl for every error type you want `?` to convert automatically — `?` uses
    `From::from` to lift the inner error into your type. Also expose
    `source()`/`#[source]` so the error chain is preserved for logging. `thiserror`
    removes the boilerplate: `#[derive(Error)]`, `#[error("...")]` generates
    `Display`, `#[from]` generates the `From` impl, `#[source]` wires the chain.
    Caveat: overlapping `From` impls (e.g. two similar error types) cause
    ambiguity/"conflicting implementations" errors, so sometimes you hand-write a
    wrapping variant instead of using `#[from]`.

- id: rust-iterators-01
  answer: |
    Iterators in Rust are lazy: `map` and `filter` merely build adaptor objects
    describing a pipeline; calling them executes nothing and allocates no result.
    No element is processed until an adapter/consumer drives the pipeline by
    repeatedly calling `next()` — e.g. `for`, `.collect()`, `.sum()`, `.count()`,
    `.find()`, `.fold()`, `.any()`. Order matters too: putting `.filter()` before
    `.map()` means the expensive closure runs fewer times, so chaining order is a
    real performance decision.

- id: rust-iterators-02
  answer: |
    `iter()` borrows the collection immutably and yields `&T` items; the
    collection stays intact and usable afterward. `iter_mut()` borrows it
    mutably and yields `&mut T`, letting you modify elements in place while
    retaining ownership. `into_iter()` consumes the collection, yielding owned `T`
    values (elements are moved out); after that the collection is gone. For
    `Vec`/`HashMap` these are the classic three; note that on arrays `[T; N]`,
    `into_iter()` yields values by value in edition 2021+, whereas `iter()` on an
    array yields references. Choosing among them determines whether you need
    ownership, mutation, or just read access.

- id: rust-iterators-03
  answer: |
    `collect()` is polymorphic over the target container, so the compiler must
    infer both the item type and the container type. When nothing downstream pins
    them down (e.g. collecting into a variable whose type isn't otherwise
    constrained, or an empty/ambiguous pipeline), inference fails with "type
    annotations needed". Fixes: turbofish `iter.collect::<Vec<_>>()`, an explicit
    annotation `let v: Vec<i32> = ...collect();`, or arranging context that makes
    the target unique. Special case: `collect()` into `Result<C, E>` (and
    `Option<C>`) works when the item type is `Result<T, E>` — it accumulates `Ok`
    values and short-circuits, returning the first `Err` immediately; collecting
    into `Result<(), E>` is a common "do these effects, fail on first error" idiom.

- id: rust-iterators-04
  answer: |
    Closures normally capture variables by the least restrictive mode the body
    needs (by reference where possible), so a closure returning from a function
    would borrow a local that dies at the end of the scope — hence the suggestion.
    `move` forces the closure to capture by value: it copies or moves each captured
    variable into the closure's own storage, making the closure own its data. That
    is required when returning closures, storing them in structs, or sending them
    to another thread (`spawn`), because the closure must satisfy `'static`/`Send`.
    Note `move` copies even values that are only read, and in edition 2021 captures
    are disjoint (only the specific fields used), so `move` doesn't necessarily
    swallow a whole struct.

- id: rust-smartptr-01
  answer: |
    `Box<T>` allocates its value on the heap and gives you unique ownership
    through a pointer-sized handle; it implements `Deref`/`DerefMut` so it behaves
    like `&mut T`, and frees the allocation on drop. Genuinely-needed cases:
    recursive types, where the size would be infinite without indirection
    (`enum List { Cons(i32, Box<List>), Nil }`); storing trait objects
    (`Box<dyn Trait>`), since unsized types must live behind a pointer; moving
    large structs cheaply; and handing fixed-size buffers to C/FFI. If a value fits
    on the stack and isn't recursive/unsized, a plain value is usually better —
    Box adds an allocation and an indirection.

- id: rust-smartptr-02
  answer: |
    Both provide shared ownership with a reference count that drops the value when
    the count hits zero. `Rc<T>` uses a non-atomic counter and is `!Send`/`!Sync`,
    so it is single-threaded only but cheap (plain increments/decrements). `Arc<T>`
    uses atomically-ordered operations (`fetch_add`, compare-exchange on decrement)
    making it thread-safe, at the cost of atomic overhead and memory-ordering
    barriers on every clone/drop. Don't reach for `Arc` by default in single-threaded
    code — the atomics are pure waste. Also remember neither permits mutation by
    itself (pair with `RefCell`/`Mutex`), and both leak on reference cycles unless
    you break them with `Weak`.

- id: rust-smartptr-03
  answer: |
    Interior mutability means mutating data through a shared/immutable reference
    (`&T`), deferring the borrow-safety check from compile time to runtime.
    `RefCell<T>` keeps a borrow-state flag (reading/writing counts) and exposes
    `borrow()`/`borrow_mut()`; each call checks the current state and *panics* if
    the rules would be violated — e.g. calling `borrow_mut()` while an immutable
    borrow is alive, or a second `borrow_mut()`. The cost versus a plain `&mut T`:
    a runtime check on every access, a potential panic instead of a compile error,
    and slightly more memory/indirection. The upside is that structures with
    self-referential or graph-like ownership become expressible.

- id: rust-smartptr-04
  answer: |
    Shared ownership alone (`Rc<T>`) gives many owners but no mutation, since each
    owner sees `&T`; wrapping in `RefCell<T>` adds checked interior mutability, so
    `Rc<RefCell<T>>` gives "many owners, possibly mutating, single-threaded" — the
    canonical observable-cell graph idiom. The multi-threaded equivalents replace
    the runtime-checked cell with a lock and the non-atomic counter with an atomic:
    `Arc<Mutex<T>>` for exclusive access, or `Arc<RwLock<T>>` when many readers are
    expected. `Arc` supplies thread-safe refcounting; `Mutex`/`RwLock` supply
    synchronized mutation, and the compiler's `Send`/`Sync` checks confirm the
    combination is safe to share across threads.

- id: rust-concurrency-01
  answer: |
    `Send` marks a type whose ownership can be safely transferred to another
    thread (`T` can be moved across threads). `Sync` marks a type that can be
    safely shared by reference between threads — equivalently, `&T` is `Send`, so
    multiple threads may hold references to it. Both are auto traits, composed
    structurally: a struct is `Send`/`Sync` iff all its fields are. Rust exploits
    them at API boundaries: `thread::spawn`/`tokio::spawn` require the future/closure
    to be `Send + 'static`, and sharing `&T` across threads requires `T: Sync`.
    Because `Rc`, `Cell`, `RefCell`, and raw pointers are deliberately `!Send`/`!Sync`,
    programs that would data-race simply fail to compile — races become type errors
    instead of runtime corruption.

- id: rust-async-01
  answer: |
    An `async fn` returns an opaque future — a generated state machine
    (`impl Future<Output = T>`) — and creating it is lazy: calling the function
    only builds the future, running none of its body. To execute it you must drive
    it to completion: `.await` it (which polls it within the current task), spawn
    it on an executor (`tokio::spawn`, `join!`, `select!`), or block the current
    thread on it with `block_on`/`LocalPool::run` style APIs. Without an executor
    polling the future, nothing happens — the body never advances past its first
    suspension point.

- id: rust-async-02
  answer: |
    Spawned futures must satisfy `Send + 'static`. `Rc` is `!Send`/`!Sync`, so a
    future holding an `Rc` across an `.await` point is not `Send`; a `MutexGuard`
    is likewise `!Send` (it embodies an active lock borrow tied to a lifetime), and
    it typically isn't `'static` either because it borrows the mutex. The compiler
    therefore refuses `tokio::spawn(fut)`. Fixes: use `Arc` + async-aware mutexes
    (`tokio::sync::Mutex`), drop guards/`Rc`s before awaiting, restrict the borrow
    scope so nothing non-`'static` crosses the await, or run the work on the current
    thread without spawning (`LocalSet`, `spawn_local`).

- id: rust-async-03
  answer: |
    Async runtimes multiplex many tasks onto a small pool of OS threads. A blocking
    call (`thread::sleep`, synchronous file/network I/O, heavy CPU loops) occupies
    its worker thread for the whole duration, so other tasks scheduled on that
    thread cannot be polled — throughput collapses, latency spikes, and heartbeats/
    timers can be starved. CPU-bound work is worse still: it never yields, blocking
    the poll loop indefinitely. Remedies: use async-native equivalents (`tokio::time::sleep`,
    async I/O), offload blocking operations to `spawn_blocking` (a dedicated
    blocking pool), move CPU-heavy work to separate threads/processes or chunk it so
    the executor regains control, and reserve the async runtime for I/O-bound concurrency.

- id: rust-match-01
  answer: |
    Exhaustiveness means a `match` must have an arm covering every possible value
    of the scrutinee's type; otherwise the compiler raises a non-exhaustive-pattern
    error (you may add `_ =>` or `unreachable!()` to close it, but you must decide).
    This is especially valuable for enums because the set of variants is closed and
    known: when someone adds a new variant, every existing `match` breaks at compile
    time, forcing authors to consider the new case instead of silently skipping it.
    The result is total, reviewable branching — new enum members cannot introduce
    unhandled-state bugs by accident.

- id: rust-match-02
  answer: |
    Use `if let` when exactly one pattern matters and the other cases are
    intentionally ignored (optionally with `else` for a fallback) — lightest weight,
    but it hides the "what about the rest?" question. Use `let ... else` when you
    need to *bind* on success and bail/diverge otherwise: the else block must
    diverge (`return`, `break`, `continue`, `panic!`), which reads cleaner than
    `match`/`unwrap` for early-exit validation and keeps happy-path indentation flat.
    Use a full `match` when multiple variants need distinct handling, when you want
    exhaustiveness checking, when patterns are nested/guarded, or when the branches
    produce a value. Rule of thumb: one case + ignore rest = `if let`; one case +
    abort = `let ... else`; several real cases = `match`.

- id: rust-match-03
  answer: |
    With `match &opt { Some(x) => ... }` where `opt: Option<T>`, the binding `x`
    has type `&T` — a reference to the inner value, not an owned `T`. This comes
    from default binding modes (match ergonomics, RFC 2005): when the scrutinee is
    a reference, the compiler auto-dereferences it and shifts subsequent bindings
    into the corresponding reference mode, so you don't have to write `ref` or
    destructure manually. (If you match on an owned `Option<T>` where `T: Copy`,
    `x` would be `T`; matching by value on non-Copy types would move.) The feature
    effectively inserts derefs and `ref`/`ref mut` bindings implicitly.

- id: rust-match-04
  answer: |
    Destructuring: patterns can nest to pull apart composite values in one step —
    `match p { Point { x, y } => ... }`, `match r { (Ok(n), true) => ... }`,
    `Some(Some(inner)) => ...`, or slicing/array patterns — so you bind the pieces
    you care about directly instead of field-by-field accessor chains.
    Match guards: an arm may carry `pattern if condition =>`, adding an arbitrary
    boolean test evaluated after the pattern matches; if the guard is false, matching
    continues to the next arm (useful for value-range or relational logic that
    patterns can't express, though it trades away some exhaustiveness clarity).
    `@` bindings: `name @ pattern` binds the *whole* matched value to `name` while
    still requiring it to match `pattern` — e.g. `Some(n @ 1..=5) => n`, or in
    or-patterns like `1..=5 | n @ 10..=20`, letting you keep both the structural
    test and a handle to the original value.
```
