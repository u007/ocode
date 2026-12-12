# rust — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: rust-ownership-01
  answer: |
    `let b = a;` moves the `String` into `b`. Using `a` afterward fails to compile with
    "borrow of moved value". `String` does not implement `Copy`, so ownership of the heap
    buffer transfers to `b`; `a` is left uninitialized. To keep using `a`, call `a.clone()`
    (deep copy), or borrow with `&a` instead of moving.

- id: rust-ownership-02
  answer: |
    `Copy` means assignment/dropping is a cheap bitwise memcpy, applied implicitly, leaving
    the original usable. `Clone` is an explicit method call that may do arbitrary (possibly
    expensive) copying; it is opt-in. `Copy` types must also implement `Clone`. A type with
    `Drop` cannot be `Copy`: a bitwise copy would duplicate resources, and running the
    destructor for each copy would double-free. `Copy` semantics assume no cleanup is needed,
    which contradicts custom drop logic, so Rust forbids implementing both.

- id: rust-ownership-03
  answer: |
    Passing `Vec<T>` by value moves it: ownership goes to the function, and using the vector
    afterward is a moved-value error. Options: borrow it (`&Vec<T>` or preferably `&[T]`, or
    `&mut [T]` for mutation), return the `Vec` from the function, clone it, take elements out
    first (`std::mem::take` or `.drain(..)`), or accept it by value deliberately if the
    function consumes it (e.g., builds something and drops the vector).

- id: rust-borrowing-01
  answer: |
    Core rule: at any given time, you may have either any number of shared immutable
    references (`&T`) or exactly one unique mutable reference (`&mut T`), never both; and
    references must not outlive the data they point to. This makes data races, use-after-free,
    and iterator-invalidation/aliasing-mutation bugs compile-time errors instead of undefined
    behavior, enforced statically by the borrow checker.

- id: rust-lifetimes-01
  answer: |
    `'a` expresses that a reference is guaranteed valid for at least the region denoted by
    `'a`; it constrains how long a borrow may be used relative to other borrows. It changes
    nothing about actual value lifetimes and adds zero runtime cost — it is purely
    compile-time information the borrow checker verifies against real scopes.

- id: rust-lifetimes-02
  answer: |
    Elision rules: (1) each elided input reference lifetime gets its own parameter; (2) if
    there is exactly one input lifetime, it is assigned to all elided output lifetimes;
    (3) if a method takes `&self`/`&mut self`, that lifetime is assigned to all outputs.
    For `fn first(s: &str) -> &str` there is one input lifetime, so the output inherits it:
    desugars to `fn first<'a>(s: &'a str) -> &'a str`. Rules 1 and 3 make methods like
    `&self -> &Self` work without annotations.

- id: rust-lifetimes-03
  answer: |
    `&'static T` is a reference valid for the entire program execution (string literals,
    `const`s, deliberately leaked allocations). The bound `T: 'static` means "T contains no
    non-static borrows" — i.e., T may be held indefinitely without dangling: `String: 'static`
    holds, but `&'x u32: 'static` does not (unless `'x: 'static`). It is commonly required by
    APIs like `tokio::spawn` and thread spawning that demand owned, borrow-free data.

- id: rust-lifetimes-04
  answer: |
    For `Box<dyn Error>` the default object lifetime bound is `'static`, so the boxed error
    must own everything it references. If a trait object wraps a borrowed reference
    (`&'x Something`), `'static` would reject it; you must name the lifetime explicitly, e.g.
    `fn parse<'a>(src: &'a str) -> Result<Box<dyn Error + 'a>, ...>` or
    `Box<dyn MyTrait + 'a>`. Bare `&dyn Trait` relies on reference elision for its inner
    lifetime; the explicit `+ 'a` is needed when inference cannot pick a shorter bound.

- id: rust-traits-01
  answer: |
    Generics (`fn f<T: Trait>`) use static dispatch: the compiler monomorphizes a specialized
    copy per concrete `T`. Fastest (inlinable, no indirection), but larger binaries and longer
    compile times, and the concrete type must be known at compile time. Trait objects
    (`&dyn Trait`) use dynamic dispatch via vtable: one piece of code handles any
    implementation, enabling heterogeneous collections (`Vec<Box<dyn Trait>>`) and smaller
    compiles, at the cost of vtable indirection, reduced optimizer visibility, and no generics
    over associated-type-heavy interfaces.

- id: rust-traits-02
  answer: |
    In argument position (`fn f(x: impl Trait)`), the *caller* chooses the concrete type per
    call site — it is sugar for a generic parameter, giving static dispatch. In return
    position (`fn f() -> impl Trait`), the *function author* commits to exactly one hidden
    concrete type, chosen by the implementer and opaque to callers (they can only use the
    trait's methods). Same syntax, opposite direction of type selection.

- id: rust-traits-03
  answer: |
    The orphan rule requires that an `impl` of a foreign trait for a foreign type lives in
    neither crate alone: you may impl `YourTrait for ForeignType` or `ForeignTrait for
    YourType`, but not `ForeignTrait1 for ForeignType2` (modulo type-parameter coverage
    rules). `impl Display for Vec<T>` is banned because both `Display` and `Vec` are from
    std/core — neither is local. Without this, two crates could define conflicting impls and
    break coherence. Standard workaround: a newtype wrapper, `struct Lines(Vec<String>)`,
    then `impl Display for Lines`.

- id: rust-error-01
  answer: |
    Return `Option<T>` when absence is ordinary control flow, not a failure: a lookup miss,
    an optional field, `next()` on an iterator — there is no meaningful "why". Return
    `Result<T, E>` when the operation can fail in ways the caller should inspect, log, retry,
    or propagate with context: I/O errors, parse failures, validation. Rule of thumb:
    "may legitimately not exist" → `Option`; "attempted and failed" → `Result`.

- id: rust-error-02
  answer: |
    On `Ok(v)`, `?` unwraps `v` and evaluates to it. On `Err(e)`, it returns early from the
    enclosing function (which must return `Result`), converting `e` via `From::from(e)` into
    the function's error type, so heterogeneous error types unify automatically. Desugar:
    `match expr { Ok(v) => v, Err(e) => return Err(From::from(e)) }`. It also works on
    `Option`, returning `None` early, and on other try-like types.

- id: rust-error-03
  answer: |
    Panic on unrecoverable programmer errors: violated internal invariants, logically
    impossible states (use `unreachable!`/`todo!` deliberately), arithmetic that "cannot"
    overflow, and in tests/examples/prototypes. `.unwrap()`/`.expect()` are fine in tests and
    scripts where failure means a bug, with `expect` carrying a message. Libraries and any
    code facing users, files, network, or input should return `Result` so callers decide;
    panicking across public API boundaries is hostile because unwinding may be disabled
    (`panic = "abort"`) and failures become unhandleable crashes.

- id: rust-error-04
  answer: |
    Define an enum whose variants wrap each underlying error, implement `std::error::Error`
    (including `source()` for chaining), and provide `From<UnderlyingError>` impls for each so
    `?` converts automatically via `From::from`. Manually writing `Display`, `source`, and all
    `From` impls is tedious; `thiserror` generates them from `#[derive(Error)]`,
    `#[error("...")]`, `#[from]`, and `#[source]` attributes. For ad-hoc application code,
    `anyhow::Error` serves the same role dynamically with `.context()`.

- id: rust-iterators-01
  answer: |
    Iterators are lazy: `map`, `filter`, and similar adapters only construct nested iterator
    structs holding the closures; no element passes through them until a consumer drives the
    chain. Execution happens at a terminal adapter — `collect()`, `for` loops (via `IntoIterator`
    consumption), `sum`, `count`, `fold`, `find`, `any`, etc. — which repeatedly calls `next()`
    and pulls each item through the whole pipeline.

- id: rust-iterators-02
  answer: |
    `iter()` yields `&T` items; the collection stays intact and usable. `iter_mut()` yields
    `&mut T`, granting exclusive mutable access while the collection remains owned elsewhere.
    `into_iter()` yields owned `T` values and consumes (moves) the collection — afterwards the
    original variable cannot be used (arrays iterate by value directly). Choose based on whether
    you read, mutate, or take ownership.

- id: rust-iterators-03
  answer: |
    `collect()` is generic over the target collection, so the compiler often cannot infer which
    type to build ("type annotations needed"). Disambiguate with an annotated binding
    (`let names: Vec<String> = it.collect();`), a turbofish (`it.collect::<Vec<_>>()`), or by
    feeding it a typed context. Collecting into `Result`/`Option` is special: the iteration
    short-circuits on the first `Err`/`None` and aggregates results —
    `Iterator<Item = Result<T, E>>::collect::<Result<Vec<T>, E>>()` yields either all-success
    values or the first error, rather than collecting errors.

- id: rust-iterators-04
  answer: |
    `move` makes the closure take ownership of captured variables (by move or copy) instead of
    borrowing them. Without `move`, capturing a local by reference would leave a dangling
    reference once the function returns, so returning such a closure fails to compile; `move`
    transfers the locals into the closure's environment, letting it outlive the defining scope.
    It also influences which of `Fn`/`FnMut`/`FnOnce` the closure implements (a `move` closure
    consuming owned captures typically becomes `FnOnce`).

- id: rust-smartptr-01
  answer: |
    `Box<T>` heap-allocates `T` behind a unique owning pointer, freeing it automatically on
    drop, with `Deref` giving transparent access. You genuinely need it for: recursive types
    (linked-list/tree nodes — otherwise the type has infinite size), storing trait objects
    (`Box<dyn Trait>`), moving very large data off the stack, and transferring ownership of a
    stable heap location. For simple fixed-size values, `Box` buys nothing.

- id: rust-smartptr-02
  answer: |
    `Rc<T>` uses a non-atomic reference counter, fast but `!Send`/`!Sync` — single-threaded
    only. `Arc<T>` uses atomically-updated counters ("A" for atomic), safe to share across
    threads but measurably slower due to atomic operations and cache-line contention. Prefer
    `Rc` in single-threaded code; reaching for `Arc` everywhere pays synchronization costs you
    don't need. Use them only when shared ownership is genuinely required — clones keep data
    alive until the last reference drops.

- id: rust-smartptr-03
  answer: |
    Interior mutability lets you mutate data behind a shared (`&`) reference through a safe API.
    `RefCell<T>` tracks borrows at runtime with a `BorrowFlag` counter: `borrow()` increments a
    read count, `borrow_mut()` asserts no other borrows exist, and violations panic immediately
    (e.g., "already mutably borrowed") instead of being caught at compile time. Cost versus a
    plain `&mut`: an extra runtime counter field, checked branches on every access, potential
    panics, and loss of compile-time guarantees — in exchange for flexibility like self-referential
    graphs and mutation through shared APIs.

- id: rust-smartptr-04
  answer: |
    Sharing mutable state across owners requires two ingredients: shared ownership (`Rc`) plus
    interior mutability (`RefCell`), since a bare `&T` forbids mutation. `Rc<RefCell<T>>`
    combines both for single-threaded code; `Rc` itself is `!Send`, confining it to one thread.
    The multi-threaded equivalent is `Arc<Mutex<T>>` (or `Arc<RwLock<T>>` for read-heavy loads),
    which is `Send + Sync` so tasks on different threads may touch it safely.

- id: rust-concurrency-01
  answer: |
    `Send`: a type's ownership may be transferred to another thread. `Sync`: `&T` may be shared
    across threads concurrently (equivalently, `T` is safe to reference from multiple threads).
    Both are auto traits the compiler derives structurally: primitives are `Send + Sync`;
    `Rc`, `Cell`, and `RefCell` are `!Send`; raw pointers are neither. Combined with functions
    requiring these bounds (like `tokio::spawn`), the compiler rejects programs whose types could
    race, turning data races — normally undefined behavior — into compile errors.

- id: rust-async-01
  answer: |
    Calling an `async fn` returns a lazy `Future` — a compiler-generated state machine that has
    executed none of the body. It runs only when polled inside an async context or awaited by an
    executor. The standard library ships no executor, so a runtime is required (Tokio, async-std,
    smol) to drive the top-level future: `#[tokio::main]`, `block_on`, or `spawn`.

- id: rust-async-02
  answer: |
    Every value alive across an `.await` is stored inside the generated state machine, so the
    future's `Send`-ness depends on all of them. `Rc` and `std::sync::MutexGuard` are not `Send`,
    making the whole future `!Send`; `tokio::spawn` rejects it because the task may resume on a
    different worker thread. The `MutexGuard` rejection comes from its thread-affinity design,
    not from lifetimes or `'static`. Fixes: drop or scope the non-`Send` value before the await,
    or switch to `Send` types — `Arc`, `tokio::sync::Mutex`.

- id: rust-async-03
  answer: |
    Async executors multiplex many tasks onto few threads via cooperative polling. A blocking
    call (`std::thread::sleep`, heavy CPU loops, synchronous I/O) freezes its worker thread for
    the duration, starving every other task sharing it; enough of these can stall or deadlock the
    whole runtime. Instead: use async-native equivalents (`tokio::time::sleep`, async I/O), offload
    blocking/CPU-heavy work with `spawn_blocking` or dedicated threads fed through channels, and
    keep individual async tasks short and non-blocking.

- id: rust-match-01
  answer: |
    Exhaustiveness means every possible value the scrutinee can hold must be covered by some arm,
    or the compiler emits a non-exhaustive-pattern error. For enums this is especially valuable:
    adding a new variant later breaks every incomplete `match`, forcing the author to handle the
    new case consciously — catching missing logic at compile time rather than letting it fall
    through to a silent default or panic at runtime.

- id: rust-match-02
  answer: |
    `if let`: one pattern worth handling, all other cases deliberately ignored (`if let Ok(v) = r`).
    `let ... else`: require the happy path as a binding and diverge (`return`, `break`, `panic!`)
    otherwise — keeps the success path flat and unindented instead of nesting a whole `match`.
    Full `match`: two or more meaningful branches, or when you want exhaustive checking across
    enum variants. Escalate from `if let` to `let-else` to `match` as branching grows.

- id: rust-match-03
  answer: |
    With `opt: Option<&T>`, the binding `x` in `Some(x)` gets type `&T` (a reference), not `T`.
    This comes from default binding modes (match ergonomics, stabilized in Rust 2021 via RFC 2005):
    when the scrutinee is a reference, the compiler auto-dereferences and adjusts subsequent
    patterns/bindings to reference mode, so older code needing explicit `ref` or manual deref now
    just works.

- id: rust-match-04
  answer: |
    Destructuring pulls inner structure apart directly in the pattern:
    `match resp { (code, body) => ..., Point { x, y } => ... }` binds pieces instead of whole values.
    Guards add a boolean condition after the pattern — the arm fires only if pattern matches AND
    guard is true: `Some(n) if n > 10 => ...`, falling through otherwise. `@` bindings capture the
    whole matched value while still destructuring parts of it: `Some(n @ 1..=5) => ...` binds `n`
    to the number while checking the range; similarly `v @ head :: _` binds the whole vector.
```
