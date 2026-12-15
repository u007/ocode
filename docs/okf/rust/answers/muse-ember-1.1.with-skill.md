- id: rust-ownership-01
  answer: |
    `let b = a;` performs a move, not a copy. `String` owns heap memory through its pointer, length, and capacity, and Rust prevents two owners from freeing the same allocation. Ownership of the heap buffer transfers to `b`, and `a` is invalidated. Using `a` afterward is a compile-time use-after-move error. Use `a.clone()` if both variables need independent allocations.
- id: rust-ownership-02
  answer: |
    `Copy` means a value can be duplicated implicitly by a bitwise copy, as
    with integers, `bool`, `char`, and shared references. `Copy: Clone` is
    required, but copying is cheap, allocation-free, and does not run
    user-defined code. `Clone` means duplicate explicitly with `.clone()`;
    its implementation may allocate memory or duplicate owned resources.

    A `Copy` type cannot implement `Drop` because an implicit copy would
    create another owner whose destructor would also run, causing resources
    such as heap allocations or file descriptors to be released twice. Rust
    therefore forbids `Copy` for types needing destructor-based cleanup.
- id: rust-ownership-03
  answer: |
    Passing a `Vec<T>` by value moves ownership into the function parameter. The function owns the vector and normally drops it when it returns, so ownership does not automatically return to the caller and later use is rejected. Options are passing `&Vec<T>` or `&[T]` for shared access, `&mut Vec<T>` for mutation, returning the vector to regain ownership, or explicitly cloning it before passing it.
- id: rust-borrowing-01
  answer: |
    At any moment, data may have either any number of immutable references
    (`&T`) or exactly one mutable reference (`&mut T`), but not both.
    References must also remain valid for their declared lifetime.

    This compile-time aliasing rule prevents use-after-free, dangling
    references, double-free, and data races caused by mutable aliasing.
    It also prevents a value from being accessed while it is being mutably
    modified through another path.
- id: rust-lifetimes-01
  answer: |
    A lifetime annotation such as `'a` expresses a compiler-checked relationship between the lifetimes of references. It states that a returned or stored reference cannot outlive the data it borrows from, allowing the compiler to reject dangling references. It does not extend the actual lifetime of any value or insert runtime lifetime management; it describes constraints the existing lifetimes must satisfy.
- id: rust-lifetimes-02
  answer: |
    Where lifetimes are elided, Rust applies these rules:

    1. Each distinct elided input lifetime becomes a distinct lifetime
       parameter.
    2. If there is exactly one input lifetime, it is assigned to every
       elided output lifetime.
    3. If there is a `self` receiver with a lifetime (`&self` or
       `&mut self`), that receiver's lifetime is assigned to elided output
       lifetimes instead.

    No output lifetime is inferred under the second or third rule when
    multiple non-receiver input lifetimes are present; explicit lifetimes are
    then required. For `fn first(s: &str) -> &str`, rule 2 makes the output
    lifetime equal to the input lifetime.
- id: rust-lifetimes-03
  answer: |
    `&'static T` means the reference itself is valid for the entire program lifetime, so it can only point to genuinely static data such as string literals, statics, or deliberately leaked memory. A bound `T: 'static` means values of type `T` contain no non-static borrowed references. Such a value may be created and dropped quickly, as with an owned `String`, but it cannot contain a short-lived borrow that might dangle.
- id: rust-lifetimes-04
  answer: |
    An omitted trait-object lifetime defaults to `'static` when the trait
    object is in an owned position. Thus `Box<dyn Error>` means
    `Box<dyn Error + 'static>` and can contain only an error whose own data
    may live for `'static`.

    A borrowed trait object such as `&'a dyn Trait` instead uses the
    lifetime of that reference.

    Write `dyn Trait + 'a`, `Box<dyn Trait + 'a>`, or a struct field such as
    `&'a (dyn Trait + 'a)` when the trait object may contain borrowed data
    that lives only for `'a`, or when its lifetime must be shorter than
    `'static`. A stored borrowed trait object also normally requires its
    container to declare and carry that lifetime parameter.
- id: rust-traits-01
  answer: |
    Generics use static dispatch: the trait implementation is monomorphized for each concrete type, enabling inlining and zero-cost runtime dispatch, at the cost of possible code bloat and requiring the concrete type at compile time. Trait objects use dynamic dispatch through a vtable, adding an indirect call and preventing some inlining, but allowing heterogeneous values behind one interface and code that does not know every concrete type in advance.
- id: rust-traits-02
  answer: |
    In argument position, `fn f(x: impl Trait)` is generic syntax: the
    caller chooses any one concrete type implementing `Trait`, and different
    calls may use different concrete types. Each monomorphized call has a
    statically known type.

    In return position, `fn f() -> impl Trait` means the function chooses
    one concrete hidden type implementing `Trait` and returns it opaquely.
    The caller may rely only on the exposed bounds, not on the concrete
    type identity, and the function must return that same concrete type on
    every call.
- id: rust-traits-03
  answer: |
    The orphan rule requires that an implementation be local to the crate defining either the trait or the type. `Display` comes from `std` and `Vec<T>` comes from the standard allocation library, so both are foreign to an application crate. Allowing `impl Display for Vec<T>` there could conflict with another crate also implementing `Display` for `Vec<T>` in a combined program. Define a local trait instead, or wrap `Vec<T>` in a local newtype.
- id: rust-error-01
  answer: |
    Return `Option<T>` when absence is an ordinary possible result and no
    explanation is needed, such as a search that may not find an item.

    Return `Result<T, E>` when an operation can fail in a way the caller may
    need to diagnose or handle, such as I/O, parsing, or network failure.
    `Result` carries error information and composes with `?` for propagation.
    `Option` answers "is there a value?"; `Result` answers "did it succeed,
    and if not, why?"
- id: rust-error-02
  answer: |
    On `Ok(value)`, `?` unwraps and yields `value` so execution continues. On `Err(error)`, it immediately returns from the enclosing function, converting the error with `Err(From::from(error))` when the function's error type differs. Thus the function must return a compatible `Result` or `Option`, and the conversion is performed through the `From` trait.
- id: rust-error-03
  answer: |
    Return `Result` for expected, recoverable failures at a boundary:
    invalid input, missing files, network errors, permission failures, or
    other conditions the caller can reasonably handle.

    Use `panic!`, including through `.unwrap()`, for programming errors and
    violated internal invariants: impossible states, bugs, indexing errors
    caused by incorrect logic, or cases where continuing would be unsafe or
    meaningless. Tests and temporary prototypes may also unwrap to expose
    failures immediately. Panic is not a substitute for ordinary error
    handling.
- id: rust-error-04
  answer: |
    Define one library error enum with a variant for each underlying error, implement `Debug`, `Display`, and `std::error::Error`, expose the wrapped error through `source()`, and implement `From<UnderlyingError>` for the new type so `?` can convert automatically. Crates such as `thiserror` derive these implementations and use attributes such as `#[from]` and `#[error("...")]`, reducing boilerplate while preserving the error chain.
- id: rust-iterators-01
  answer: |
    `map` and `filter` are lazy adapters. Calling them constructs a new
    iterator value containing the previous iterator and the closure; it does
    not consume the source or invoke the closures.

    Work begins when a consumer pulls items from the iterator, for example
    `collect`, a `for` loop, `fold`, `count`, or an explicit `next` call.
    Each pull propagates back through the adapter chain, producing work only
    as demanded.
- id: rust-iterators-02
  answer: |
    `iter()` yields `&T` shared references and leaves the collection usable after iteration. `iter_mut()` yields `&mut T` exclusive references, allowing elements to be mutated while the collection is borrowed. `into_iter()` consumes the collection and yields owned `T` values; for non-`Copy` elements ownership moves out, and the collection cannot be used afterward.
- id: rust-iterators-03
  answer: |
    `collect` is generic through `FromIterator`, and many target types can
    be built from the same items: `Vec<T>`, `HashSet<T>`, `String`, a
    `Result`, and others. When the destination type is not determined by
    context, Rust cannot infer which one to build.

    Specify the target with an annotation such as
    `let xs: Vec<_> = iter.collect();` or with turbofish syntax such as
    `iter.collect::<Vec<_>>()`. Collecting into `Result<Vec<T>, E>` is
    special: iteration stops at the first `Err`, which is returned, while
    success produces `Ok` containing all collected `T` values.
- id: rust-iterators-04
  answer: |
    By default, a closure captures variables by reference, mutably by reference, or by value according to how it uses them. Adding `move` forces captures by value: owned variables are moved into the closure and `Copy` variables are copied. The closure then owns its captures, so it can outlive the surrounding scope or be sent elsewhere, as is necessary when returning a closure or iterator from a function.
- id: rust-smartptr-01
  answer: |
    `Box<T>` is a uniquely owned, sized heap allocation accessed through a
    pointer. Moving a `Box` moves the pointer rather than the pointee, and
    dropping the `Box` drops the allocation's contents.

    It is genuinely needed for recursive types such as
    `enum Tree { Leaf, Node(Box<Tree>, Box<Tree>) }`, whose size would
    otherwise be infinite. `Box` is also needed for heap-allocated trait
    objects such as `Box<dyn Trait>` and can make large enum variants or
    returned values cheaper to move.
- id: rust-smartptr-02
  answer: |
    `Rc<T>` counts references with a non-atomic counter and is neither `Send` nor `Sync`, so it is suitable only within one thread. `Arc<T>` uses an atomic counter and is thread-safe when `T` is `Send` and `Sync`, allowing shared ownership across threads. `Arc` is not always preferable because atomic operations cost more and can cause contention; choose `Rc` for single-threaded sharing.
- id: rust-smartptr-03
  answer: |
    Interior mutability means mutation through a shared reference that
    appears immutable from the type-system outside, usually through checked
    or unsafe internal mechanisms.

    `RefCell<T>` stores a runtime borrow flag and count. `borrow()` returns
    a shared guard and `borrow_mut()` returns an exclusive guard, letting
    code obtain `&mut T` from `&RefCell<T>`. The compiler no longer checks
    exclusivity at compile time; violating the runtime borrowing rules
    panics. Compared with ordinary `&mut`, `RefCell` therefore adds runtime
    checks, possible panics, and guard-lifetime restrictions, and it is not
    `Sync` for sharing between threads.
- id: rust-smartptr-04
  answer: |
    `Rc<T>` permits several owners to hold shared references, but normally those references are immutable. `RefCell<T>` moves borrow checking to runtime and can produce a `&mut T` from a shared reference when no conflicting borrow exists, so `Rc<RefCell<T>>` provides shared mutable ownership in one thread, panicking if borrow rules are violated at runtime. The multi-threaded equivalent is usually `Arc<Mutex<T>>` or `Arc<RwLock<T>>`.
- id: rust-concurrency-01
  answer: |
    `Send` marks a type whose ownership can safely be transferred to another
    thread. `Sync` marks a type for which `&T` can safely be shared between
    threads. Both are usually derived automatically from a type's fields.

    Rust combines these guarantees with its borrowing rule: mutable access
    is exclusive, shared access across threads requires `Sync`, and moving
    access to another thread requires `Send`. Unsafe synchronization
    primitives must manually uphold thread-safety contracts. As a result,
    ordinary data races—concurrent unsynchronized reads and writes—are
    rejected at compile time, although logical race conditions can remain.
- id: rust-async-01
  answer: |
    Calling an `async fn` returns an inert `Future` containing the not-yet-started state machine; it does not execute the body. `std` ships no executor: it defines `Future`, `Poll`, `Context`, and `Waker`, but nothing that drives a future to completion. A runtime or hand-written executor—such as Tokio, async-std, smol, or `futures::executor::block_on`—must poll the future until it returns `Ready`.
- id: rust-async-02
  answer: |
    `tokio::spawn` requires the future to be `'static` and `Send`, because
    Tokio may move or poll it on different worker threads when it resumes
    after an `.await`.

    `Rc` is not `Send` because its reference count is not atomic, so cloning
    or dropping it concurrently on another thread could corrupt the count.
    A `std::sync::MutexGuard` is also not `Send`: allowing the guard to move
    to another thread could effectively unlock a mutex from a different
    thread than the one that locked it. Holding either across `.await` makes
    the future fail the `Send` bound required by `tokio::spawn`. A
    single-threaded runtime can use `spawn_local`, or the values can be
    replaced with thread-safe owned data such as `Arc`.
- id: rust-async-03
  answer: |
    Async tasks use cooperative scheduling: a task yields its worker thread only when an `.await` returns `Pending` and its `poll` returns. `std::thread::sleep`, blocking I/O, and heavy CPU loops never reach such a yield point and cannot be preempted, so every other task assigned to that worker stalls. Use async equivalents such as `tokio::time::sleep(..).await` for waiting, and move blocking or CPU-bound work to `spawn_blocking` or a dedicated thread pool.
- id: rust-match-01
  answer: |
    A `match` is exhaustive when its patterns cover every possible value of
    the scrutinee. For an enum, every variant must be handled, either
    specifically or through a wildcard.

    This is especially valuable for enums because the compiler rejects a
    match if a variant is unhandled and reports it when a new variant is
    added. Refactoring therefore surfaces every place that may need a new
    case instead of silently falling through.
- id: rust-match-02
  answer: |
    Use `if let` when one pattern is interesting and other cases can be ignored or handled with a simple `else`. Use `let ... else` when a required pattern must match and the alternative diverges with `return`, `break`, `continue`, or `panic`; this avoids nesting the remaining code. Use `match` for several patterns, computed result values, guards, or where compiler-checked exhaustiveness is important.
- id: rust-match-03
  answer: |
    In `match &opt { Some(x) => ... }`, `x` has type `&T`, assuming
    `opt: Option<T>`. This occurs through match ergonomics, implemented by
    default binding modes.

    Because the scrutinee is a reference but the pattern is not, Rust adapts
    the pattern by match ergonomics and implicitly binds through a reference
    rather than moving the inner value out of borrowed data. The binding mode
    therefore becomes `ref`, so `x: &T`.
- id: rust-match-04
  answer: |
    Destructuring decomposes values into components, such as `Some(Point { x, y })` or tuple patterns. A match guard adds a condition after a pattern, such as `n if n > 10`, restricting when that arm applies. An `@` binding both matches a subpattern and binds the matched value, such as `Some(range @ 0..=9)`, making `range` available inside the arm. Together they allow structured matching, conditional matching, and naming matched parts.
