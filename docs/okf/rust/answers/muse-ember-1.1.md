- id: rust-ownership-01
  answer: |
    `String` owns heap memory, so `let b = a;` moves ownership rather than copying the heap allocation. The pointer, length, and capacity are transferred to `b`, and `a` is invalidated. Using `a` afterward is a compile error because that would allow two owners to free the same allocation. Use `a.clone()` if both values must remain usable.
- id: rust-ownership-02
  answer: |
    `Copy` is implicit bitwise copying for simple values such as integers and booleans; the compiler copies them automatically and the original remains usable. `Clone` is explicit via `.clone()` and may allocate or perform a deep copy. `Copy` requires `Clone`. A type implementing `Drop` cannot also be `Copy` because duplicated values would each run the destructor for the same resource, causing a double free or other invalid cleanup.
- id: rust-ownership-03
  answer: |
    Passing `Vec<T>` by value moves ownership into the callee. When the callee returns, the vector is dropped, so the caller can no longer use it. Options include passing `&Vec<T>` or `&[T]` for shared access, `&mut Vec<T>` for mutation, returning the vector to regain ownership, or cloning it when an independent copy is acceptable.
- id: rust-borrowing-01
  answer: |
    At any time a value may have either any number of shared references or exactly one mutable reference, and every reference must remain valid. This aliasing rule, together with lifetimes, prevents data races, use-after-free, dangling references, double frees, and mutation while borrowed at compile time.
- id: rust-lifetimes-01
  answer: |
    A lifetime annotation such as `'a` expresses a constraint that one reference must live at least as long as another. It describes relationships between references so the borrow checker can reject dangling references. It does not change how long a value actually lives; actual lifetimes are determined by scopes and are usually inferred.
- id: rust-lifetimes-02
  answer: |
    Lifetime elision assigns inferred lifetimes using three rules. First, each input reference parameter receives its own fresh lifetime. Second, if there is exactly one input lifetime, it is assigned to every output lifetime. Third, if there is a `&self` or `&mut self` receiver, its lifetime is assigned to outputs. Thus `fn first(s: &str) -> &str` ties the output to the sole input. If several unrelated inputs could supply an output, explicit lifetimes are required.
- id: rust-lifetimes-03
  answer: |
    `&'static T` is a reference guaranteed to remain valid for the entire program, such as a string literal. By contrast, `T: 'static` means the type `T` contains no non-static borrowed references, so owned values like `String` satisfy it even though they are not immortal. It includes types whose references all have the `'static` lifetime and can therefore be held indefinitely.
- id: rust-lifetimes-04
  answer: |
    The default lifetime bound for a trait object, especially `Box<dyn Trait>`, is `'static`, meaning the object must own its data or reference only static data. If the underlying value borrows non-static data with lifetime `'a`, write `Box<dyn Trait + 'a>` or an equivalent bound so that lifetime is accepted. Returned trait objects referring to input data commonly need `+ 'a`.
- id: rust-traits-01
  answer: |
    Generics use static dispatch: the compiler monomorphizes a separate copy for each concrete type, enabling inlining and optimization but potentially increasing compile time and binary size. Trait objects use dynamic dispatch through a vtable, allowing heterogeneous values behind one interface and only one implementation, but adding runtime dispatch cost and requiring an object-safe trait.
- id: rust-traits-02
  answer: |
    In argument position, `impl Trait` is shorthand for an anonymous generic parameter chosen by the caller; different calls may pass different concrete types. In return position, the function chooses one hidden concrete type satisfying the trait, and the caller can use only the promised operations. A function cannot return different concrete types from different branches in return position, so dynamic dispatch usually requires something like `Box<dyn Trait>`.
- id: rust-traits-03
  answer: |
    The orphan rule, or coherence rule, prevents implementations that could conflict across crates. You may implement a foreign trait for a foreign type in neither case. Since both `Display` and `Vec<T>` are foreign to your crate, `impl Display for Vec<T>` is forbidden. The usual workaround is a local newtype wrapper around the foreign type.
- id: rust-error-01
  answer: |
    Use `Option<T>` when absence is an expected ordinary outcome and no explanation is needed, such as looking up an item that may not exist. Use `Result<T, E>` when failure is recoverable and the caller needs to know why it failed or handle different error cases.
- id: rust-error-02
  answer: |
    On a `Result`, `?` unwraps an `Ok` value and continues execution. On an `Err(e)`, it immediately returns from the enclosing function, converting `e` with `From::from(e)` into the function's declared error type. It therefore requires a compatible `From` conversion and effectively short-circuits the function.
- id: rust-error-03
  answer: |
    Use `panic!` or `.unwrap()` for unrecoverable programmer errors and violated invariants that should never occur in correct execution, such as an impossible internal state. Return `Result` for expected recoverable failures such as I/O errors, invalid user input, missing files, or network problems. Panicking is inappropriate as ordinary control flow in libraries because it unwinds or aborts instead of letting callers handle the failure.
- id: rust-error-04
  answer: |
    The error type should implement `std::error::Error` and `Display`, expose the underlying failures through `source()`, and provide `From` conversions from each wrapped error so `?` can convert them automatically. Crates such as `thiserror` derive this boilerplate from an enum whose variants wrap the underlying errors, typically with `#[from]`.
- id: rust-iterators-01
  answer: |
    Iterator adapters such as `map` and `filter` are lazy; they construct an iterator pipeline without calling the closures. Work begins when a consuming operation such as `collect`, `sum`, `for`, or `next` pulls items through the iterator.
- id: rust-iterators-02
  answer: |
    `iter()` yields `&T` shared references and leaves the collection usable. `iter_mut()` yields `&mut T` exclusive references, allowing mutation while the collection remains owned by the caller. `into_iter()` consumes the collection and yields owned `T` values by move.
- id: rust-iterators-03
  answer: |
    `collect()` is generic over the destination collection type, so Rust often cannot infer what to build. Specify it with a type annotation, such as `let v: Vec<_> = iter.collect();`, or with a turbofish, `iter.collect::<Vec<_>>()`. Collecting an iterator of `Result<T, E>` into `Result<C, E>` is special: it succeeds only if every item is `Ok`, producing a collection of the `T` values, and otherwise short-circuits with the first error.
- id: rust-iterators-04
  answer: |
    `move` forces the closure to capture variables by value, moving owned captures into the closure instead of borrowing them. The compiler suggests it when a returned or otherwise longer-lived closure would otherwise borrow a local that may not live long enough. After a non-`Copy` capture is moved, the original variable is no longer usable.
- id: rust-smartptr-01
  answer: |
    `Box<T>` stores a value on the heap behind a pointer, giving a sized handle to data that may be large or recursively defined. A genuine need is a recursive enum such as `enum List { Cons(i32, Box<List>), Nil }`, which otherwise has infinite size. Boxes are also used for trait objects and to move large values cheaply.
- id: rust-smartptr-02
  answer: |
    `Rc<T>` uses a non-atomic reference count and is confined to one thread. `Arc<T>` uses an atomic reference count so the value can be shared and sent across threads when `T` is `Send` and `Sync`. `Arc` is not always preferable because atomic updates can be slower, more contended, and prevent some optimizations; use `Rc` for single-threaded shared ownership.
- id: rust-smartptr-03
  answer: |
    Interior mutability means mutating data through a shared reference. `RefCell<T>` achieves this with an internal runtime borrow flag, checked when `borrow()` or `borrow_mut()` is called; violating the aliasing rules panics at runtime. Compared with `&mut`, it adds runtime checking and possible panics, and it is not thread-safe.
- id: rust-smartptr-04
  answer: |
    `Rc<RefCell<T>>` combines shared ownership with interior mutability for single-threaded code. The multi-threaded equivalent is usually `Arc<Mutex<T>>`, or `Arc<RwLock<T>>` when concurrent reads matter, where atomics and locking synchronize access across threads.
- id: rust-concurrency-01
  answer: |
    `Send` means ownership of a value can be transferred safely to another thread. `Sync` means shared references to the value can be accessed safely from multiple threads. These are automatically derived marker traits, and types containing non-`Send` or non-`Sync` fields lose the corresponding property. Because unsynchronized mutation through shared references is prevented by the borrow rules and non-thread-safe synchronization types are rejected at thread boundaries, data races become compile errors.
- id: rust-async-01
  answer: |
    Calling an `async fn` does not execute its body; it returns a future, a state machine implementing `Future`, that captures its arguments. The future must be polled by an executor or runtime, such as Tokio, or awaited within another future being driven by that executor, before progress is made.
- id: rust-async-02
  answer: |
    `Rc` is not `Send`, so a future holding it across an `.await` is usually not `Send` and cannot be passed to `tokio::spawn`, which requires `Send`. A standard `MutexGuard` is also typically not `Send` because unlocking must occur on the thread that locked it, and holding a lock across an await can block other tasks. Drop the guard before awaiting or use appropriately synchronized owned state.
- id: rust-async-03
  answer: |
    Blocking calls and heavy CPU work occupy an executor worker thread, preventing other tasks assigned to that thread from running and potentially starving the runtime. Use asynchronous operations such as `tokio::time::sleep` instead of `std::thread::sleep`, and move blocking or CPU-intensive work to `spawn_blocking` or a dedicated thread pool.
- id: rust-match-01
  answer: |
    Exhaustiveness means a `match` must cover every possible pattern or enum variant. This is especially valuable for enums because adding a variant forces the compiler to report every match that lacks a handler, preventing unhandled states from silently falling through.
- id: rust-match-02
  answer: |
    Use `if let` when one pattern is interesting and all other cases can be ignored or handled simply. Use `let ... else` when a pattern must match or execution must diverge with `return`, `break`, `continue`, or `panic`, avoiding nested code for the success path. Use a full `match` for multiple patterns, guards, or when every case needs distinct handling.
- id: rust-match-03
  answer: |
    If `opt` is `Option<T>`, then matching on `&opt` with `Some(x)` binds `x` as `&T`. This results from match ergonomics, also called default binding modes, which automatically introduces reference bindings when a reference is matched against non-reference patterns.
- id: rust-match-04
  answer: |
    Destructuring binds parts of tuples, structs, and enum variants, for example `Point { x, y }` or `Some((a, b))`, optionally ignoring fields with `..`; nested destructuring can peel several layers at once. Match guards add an `if` condition after a pattern, such as `n if n > 0 => ...`, and execution falls through to later arms when the guard is false. `@` bindings bind the whole matched value while also destructuring it, such as `Some(value @ 1..=5)` or `err @ MyError::Io(_)`.
