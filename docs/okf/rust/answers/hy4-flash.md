- id: rust-ownership-01
  answer: |-
    `let b = a;` moves the `String`: ownership of the heap buffer transfers to `b`, and `a` is invalidated (a "partially moved" value). Using `a` afterward is a compile error (E0382, "use of moved value").
    `String` is not `Copy` because it owns a heap allocation; if both `a` and `b` were considered owners, both would free the same buffer on drop (double free). To keep using `a`, borrow it (`let b = &a;`) or explicitly duplicate the data (`let b = a.clone();`).
- id: rust-ownership-02
  answer: |-
    `Copy` means a value can be duplicated implicitly by a simple bit-for-bit copy on assignment or argument passing; the original stays usable and no code runs. `Clone` is an explicit `.clone()` call that may run arbitrary code and allocate, producing a new owned value.
    All `Copy` types must also implement `Clone` (`Copy: Clone`), and a type implementing `Drop` cannot be `Copy`: copying would create two owners of the same resource, so `Drop` would run twice on what was logically one value (double free / double release). `Copy` is for types with no unique owned resource or cleanup, such as integers, `bool`, `char`, and `Option<i32>`.
- id: rust-ownership-03
  answer: |-
    Passing `v` by value moves the `Vec<T>` into the function; the callee owns it and drops its buffer when the function returns (unless it moves it back out). After the call the caller's `v` is invalid, so using it is E0382.
    Options: pass a shared borrow `&Vec<T>` or, more idiomatically, `&[T]` when only reading; pass `&mut Vec<T>` when the function must mutate it; call `v.clone()` before passing if you need two independent vectors; or have the function take the vector and return it (possibly as part of a tuple/result) so ownership comes back.
- id: rust-borrowing-01
  answer: |-
    Core rule: at any point you may have either one mutable reference (`&mut T`) or any number of immutable references (`&T`), never both; and every reference must always be valid (it cannot outlive the value it points to).
    This alias-or-mutate exclusivity is checked at compile time and eliminates data races (concurrent unsynchronized mutation), iterator invalidation during mutation of a collection, dangling/use-after-free references, and the class of bugs where a seemingly innocent read is invalidated by a hidden mutation elsewhere.
- id: rust-lifetimes-01
  answer: |-
    A lifetime annotation like `'a` is a name for a borrow region used to relate the valid lifetimes of references in a signature or type, e.g. `fn longest<'a>(x: &'a str, y: &'a str) -> &'a str` says the returned borrow is valid for the shorter of the two inputs.
    It does not extend, shorten, or otherwise change how long any value lives or when it is dropped. It only gives the borrow checker constraints to verify that no reference outlives the data it points to.
- id: rust-lifetimes-02
  answer: |-
    Three elision rules: (1) each elided lifetime in input position becomes a distinct lifetime parameter; (2) if there is exactly one input lifetime (elided or not), all elided output lifetimes are assigned that lifetime; (3) if there are multiple input lifetimes but one is `&self` or `&mut self`, all elided output lifetimes get the lifetime of `self`.
    `fn first(s: &str) -> &str` has one input lifetime, so rule 2 gives the output the same lifetime as `s`, meaning the returned slice is valid only as long as `s` is borrowed.
- id: rust-lifetimes-03
  answer: |-
    `&'static T` describes a specific reference whose borrow is valid for the entire lifetime of the program; such references typically point to string literals, `static`/`const` items, or deliberately leaked data, and can be stored indefinitely.
    `T: 'static` is a bound on the *type* `T`, not on a borrow: it means `T` contains no references that are shorter than `'static` (it owns all its data or only holds `'static` references). A `T: 'static` value can still be created and dropped at any moment; it does not mean values of type `T` live forever. This bound is used by APIs like `tokio::spawn`, which must be able to hold the future independently of local scopes.
- id: rust-lifetimes-04
  answer: |-
    A trait object has a default "object lifetime bound" determined by its owner: for `Box<dyn Error>` (no lifetime in the owning type) the default is `'static`, so it means `Box<dyn Error + 'static>` — the concrete error type may not contain non-`'static` borrows. For `&'a dyn Error`, the default is `'a` (`&'a (dyn Error + 'a)`).
    You need an explicit `+ 'a`, as in `Box<dyn Error + 'a>`, when the underlying error type stores a borrowed reference with lifetime `'a` (e.g. `struct MyErr<'a>(&'a str)`), and the function signature must tie `'a` to the borrows involved. Thread-safe variants often add `+ Send + Sync + 'static` (or `+ 'a`).
- id: rust-traits-01
  answer: |-
    `fn f<T: Trait>(t: T)` uses static dispatch: the compiler monomorphizes a separate function for each concrete `T`, so calls can be inlined with zero runtime indirection, at the cost of code bloat and longer compile times.
    `&dyn Trait` uses dynamic dispatch through a vtable: one compiled function body, a runtime indirect call, smaller binaries, and heterogeneous collections (`Vec<Box<dyn Trait>>`), but with per-call overhead and the requirement that the trait be object-safe (no generic methods, no `Self: Sized` methods, etc.). Choose generics for performance and when the type is known at compile time; choose trait objects when the concrete type must vary at runtime.
- id: rust-traits-02
  answer: |-
    In argument position, `impl Trait` is syntactic sugar for an anonymous generic type parameter: `fn f(x: impl Trait)` ≈ `fn f<T: Trait>(x: T)`. The *caller* chooses the concrete type, and each call can pass a different one.
    In return position, `impl Trait` is an opaque return type: the *function/callee* chooses one fixed concrete type that implements `Trait`, and the caller cannot name it or rely on any other trait it implements. This lets you return closures or iterators without boxing or exposing the concrete type, while still avoiding dynamic dispatch.
- id: rust-traits-03
  answer: |-
    The orphan rule (coherence) says you may implement a trait for a type only if at least one of them is local to your crate (with further restrictions on uncovered type parameters in impl headers).
    `Display` is defined in `std` and `Vec<T>` is also defined in `std`, so neither is local to your crate; `impl<T: fmt::Display> fmt::Display for Vec<T>` is rejected. If downstream crates could add such impls, two crates could define conflicting impls for the same type/trait pair and the compiler could not guarantee uniqueness. The standard workaround is a newtype wrapper: `struct MyVec<T>(Vec<T>);` and implement `Display` for `MyVec<T>`.
- id: rust-error-01
  answer: |-
    Use `Option<T>` when the only possible "failure" is absence and there is no extra information to convey — e.g. looking up a key in a map, `Iterator::next()`, or parsing an index that may be out of range. The caller either has a value or does not.
    Use `Result<T, E>` when the operation can fail for reasons that matter to the caller (I/O errors, invalid syntax, permission denied, network failure) and the `Err` variant carries a cause to report, log, or handle differently. If you would be tempted to put an error message inside an `Option`, that is a sign you want `Result`.
- id: rust-error-02
  answer: |-
    On `Ok(v)`, `?` unwraps and evaluates to `v`, continuing execution. On `Err(e)`, `?` returns early from the enclosing function with `Err(From::from(e))` — it converts `e` into the function's declared error type using `From`/`Into` (equivalent to `.map_err(Into::into)?` or roughly `match res { Ok(v) => v, Err(e) => return Err(e.into()) }`).
    It only works in functions whose return type supports `Try` with a compatible residual (typically `Result<T, E2>` where `E2: From<E>`; also `Option` returns `None`, and `()`/other types via `FromResidual`). This automatic `From` conversion is why library error enums implement `From` for underlying error types.
- id: rust-error-03
  answer: |-
    `panic!` (or `.unwrap()` / `.expect()`) is for programmer errors and unrecoverable invariant violations where there is no sensible way to continue — e.g. indexing with a provably valid invariant, impossible states, or tests/one-off scripts where crashing fast is fine.
    For expected, recoverable failures (user input, I/O, network, parsing, missing resources), return `Result` so the caller decides how to handle it; panicking in library code turns recoverable conditions into thread crashes and makes error handling impossible. Prefer `.expect("why this cannot fail")` over `.unwrap()` in production when panicking on an invariant, and avoid `panic` across FFI boundaries.
- id: rust-error-04
  answer: |-
    Define a single enum whose variants wrap the underlying error types, implement `fmt::Display` and `std::error::Error` (including `source()` to preserve the error chain), and implement `From<E>` for each wrapped error so `?` converts automatically into your error enum.
    `thiserror` derives all of this from annotations: `#[derive(Error, Debug)]`, `#[error("failed to read: {0}")]` for messages, `#[from]` to generate `From<E>` impls (and set `source`), `#[source]` for explicit sources, and `#[error(transparent)]` for forwarding. This removes hundreds of lines of boilerplate while keeping a typed, composable error enum.
- id: rust-iterators-01
  answer: |-
    Rust iterators are lazy: `map` and `filter` are adapter structs that store the underlying iterator and the closure; they do not pull any items or execute the closures when constructed. The chain only runs when a consumer drives it by calling `next()` repeatedly — e.g. `collect()`, `for` loop, `sum()`, `count()`, `any()`, `for_each()`.
    When driven, items flow one at a time: `expensive(x)` runs only for items actually pulled (and `filter`'s closure receives `&T` of the mapped item, since filtering must not consume it). This enables short-circuiting and avoids doing work on elements you never use.
- id: rust-iterators-02
  answer: |-
    `iter()` yields `&T` — immutable borrows of each element; the collection stays owned and usable afterward (and can be iterated again).
    `iter_mut()` yields `&mut T` — exclusive mutable borrows, letting you modify elements in place; the collection stays owned but is mutably borrowed for the loop.
    `into_iter()` consumes the collection and yields owned `T` values, moving (and eventually dropping) the collection itself. Exception to keep in mind: calling `.into_iter()` on `&Vec<T>` yields `&T` because `IntoIterator` is implemented for references too.
- id: rust-iterators-03
  answer: |-
    `collect()` is generic over `B: FromIterator<Item>`. If nothing constrains `B` (for example returning it into a generic context or binding to `_`), the compiler cannot know which collection to build and reports "type annotations needed".
    Fix it with a type annotation (`let v: Vec<_> = iter.collect();`), a turbofish (`iter.collect::<Vec<_>>()`), or an explicit function return type. Collecting into `Result<V, E>` is special: `Result` implements `FromIterator<Result<T, E>>` by short-circuiting at the first `Err` and otherwise collecting the `Ok` values into `V`, so `Iterator<Item = Result<T, E>>` becomes `Result<Vec<T>, E>` in one step and composes directly with `?`.
- id: rust-iterators-04
  answer: |-
    By default a closure captures variables by the weakest borrow that works (`&T`, then `&mut T`), so a closure that uses a local variable borrows that local. Returning it from the function (or moving it into a spawned thread/task) would leave a borrow of a stack variable that dies at the end of the function.
    `move` forces the closure to take ownership of everything it captures, copying or moving those values into the closure's own environment instead of borrowing them. The closure then owns its state (and can be `Send`/`'static` if its captures are), so it can outlive the scope that created it. Note that `move` also copies `Copy` captures rather than borrowing them.
- id: rust-smartptr-01
  answer: |-
    `Box<T>` is a heap-allocated, uniquely owned pointer to `T`; it derefs to `T`, has no reference-counting overhead, and frees the heap memory when dropped. It also gives a fixed-size handle to an otherwise unknown-size or huge value.
    Genuine needs include recursive types (`enum List { Nil, Cons(i32, Box<List>) }`, where without indirection the size would be infinite), trait objects (`Box<dyn Error>`, `Box<dyn Trait>`), avoiding moving very large values on the stack, and `Pin<Box<T>>` for self-referential or pinned async state machines.
- id: rust-smartptr-02
  answer: |-
    Both provide shared ownership via reference counting: cloning the pointer increments the count, and the pointee is dropped when the last handle is dropped. `Rc<T>` uses non-atomic integer operations and is single-threaded (`!Send`, `!Sync`).
    `Arc<T>` (atomic `Rc`) uses atomic fetch/add operations, making it safe to share across threads when `T` allows (`Arc<T>: Send`/`Sync` requires `T: Send + Sync`). Do not always use `Arc`: the atomic operations cost more, so `Rc` is preferable when all sharing is on one thread.
- id: rust-smartptr-03
  answer: |-
    Interior mutability means mutating data through a shared or immutable reference `&T`, turning the compile-time "aliasing XOR mutation" check into a runtime check (or atomic operations).
    `RefCell<T>` offers `borrow() -> Ref<T>` for shared access and `borrow_mut() -> RefMut<T>` for exclusive access, maintaining a runtime borrow counter and panicking if you hold a mutable borrow alongside any other borrow (or two mutable borrows). The cost versus a plain `&mut T` is a small runtime counter/check, the possibility of a runtime panic instead of a compile error, and `!Sync` (it is not thread-safe).
- id: rust-smartptr-04
  answer: |-
    `Rc<T>` gives multiple owners of the same value, while `RefCell<T>` allows mutation through `&T` with runtime borrow checking. `Rc<RefCell<T>>` therefore gives shared, mutable state in single-threaded code (common in graph/tree structures with multiple parents, cyclic references, or UI/DOM-like models where compile-time uniqueness cannot be expressed).
    The multi-threaded equivalent is `Arc<Mutex<T>>` (or `Arc<RwLock<T>>` for many readers, or `Arc<Atomic*>` for simple scalars), where `Arc` handles shared ownership across threads and the lock enforces exclusive mutation.
- id: rust-concurrency-01
  answer: |-
    `Send` is an auto marker trait meaning ownership of `T` can be safely transferred to another thread (e.g. sent through a channel or into `thread::spawn`). `Sync` means it is safe to share `&T` across threads concurrently; formally `T: Sync` iff `&T: Send`.
    Rust attaches `Send`/`Sync` bounds to concurrency APIs (`thread::spawn`, `tokio::spawn`, `Arc<T>` being `Send`/`Sync`, etc.). Types like `Rc<T>`, `RefCell<T>`, and raw pointers are `!Send`/`!Sync`, so attempting to move or share them across threads fails compilation. This makes data races — unsynchronized concurrent access with at least one write — a compile-time error rather than a runtime bug.
- id: rust-async-01
  answer: |-
    Calling an `async fn` does not execute its body; it returns an anonymous `impl Future<Output = T>` value, a lazy state machine holding the arguments and suspended state.
    To run it, the future must be polled to completion: commonly by `.await`-ing it inside another async function (which itself must be driven by a runtime), or by passing it to an executor such as `tokio::runtime::Runtime::block_on`, `tokio::spawn`, or `futures::executor::block_on`. Until polled, nothing inside the function happens.
- id: rust-async-02
  answer: |-
    `tokio::spawn` requires the future to be `Send + 'static`: the runtime may move the task between worker threads and must be able to keep it beyond the lifetime of the spawning stack frame.
    `Rc` is `!Send` because its reference count is non-atomic, so holding one across an `.await` makes the whole generated future `!Send`. `std::sync::MutexGuard` is also `!Send` (and borrows the mutex locally), so holding it across `.await` breaks `Send` and often `'static`. Fix by using `Arc` instead of `Rc`, dropping guards before any `.await`, or using `tokio::sync::Mutex` (whose guard is `Send` if `T: Send`) and avoiding borrows of local data in spawned futures.
- id: rust-async-03
  answer: |-
    Async runtimes multiplex thousands of tasks onto a small pool of worker threads. A blocking call such as `std::thread::sleep`, blocking I/O, or long CPU computation occupies a worker thread and prevents every other task scheduled on it from making progress, causing latency spikes, thread starvation, and even deadlocks (especially on a single-threaded runtime).
    Instead use async-aware equivalents (`tokio::time::sleep`, `tokio::fs`, `tokio::net`), and offload truly blocking work or heavy CPU-bound computation to `tokio::task::spawn_blocking` (or a dedicated `std::thread` / blocking thread pool) so the async workers stay free to poll other futures.
- id: rust-match-01
  answer: |-
    Exhaustive means every possible value of the matched type must be handled by some arm (explicitly or via a catch-all `_`); the compiler rejects a `match` that omits a case.
    For enums this is especially valuable: when you add a new variant, every `match` on that enum fails to compile until you decide what to do with the new variant. This turns silent logic omissions into compile errors and makes enum evolution safe across a codebase.
- id: rust-match-02
  answer: |-
    Use `if let` when you care about one specific pattern and want to ignore all other cases, optionally with a simple `else`; it avoids the boilerplate of `match` with `_ => ()`.
    Use `let ... else` for straight-line code and early exits: bind a value on success, otherwise `return`, `break`, `continue`, or `panic!`, which keeps the happy path unindented.
    Use a full `match` when you must handle several patterns/variants explicitly, want exhaustiveness checking on an enum, or need different behavior in more than one non-trivial branch.
- id: rust-match-03
  answer: |-
    With `match &opt { Some(x) => ... }`, `x` has type `&T` (a reference to the inner value), not an owned `T`.
    This is due to match ergonomics (RFC 2005, default binding modes): matching a pattern against a reference automatically dereferences and switches the default binding mode to `ref`, so bindings become references instead of moves. Use `match opt` to move out the inner `T`, `match &mut opt` to get `x: &mut T`, or explicit `&`/`ref`/`ref mut` patterns to opt out of default binding modes.
- id: rust-match-04
  answer: |-
    Destructuring breaks a value into its parts while matching its shape: `let Point { x, y } = p;`, `match opt { Some(x) => x, None => 0 }`, or `let [first, ..] = arr;`.
    Match guards add an `if` condition after a pattern that can use the bindings, and if false the match continues to later arms: `match n { Some(x) if x > 10 => "big", Some(_) => "small", None => "none" }`.
    `@` bindings bind a name to a value (or sub-pattern) while still testing it against a pattern: `match n { x @ 1..=5 => println!("small: {}", x), _ => {} }` or `msg @ Some(_) => ...`, letting you use both the whole value and its structure.
