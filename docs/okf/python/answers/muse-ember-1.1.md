- id: python-types-union-01
  answer: |
    `Optional[int]` is `typing.Union[int, None]`: a value that is an `int` or `None`. The PEP 604 syntax (Python 3.10+) writes the same union with `|` at runtime: `int | None` (also `None | int`).
- id: python-types-generics-02
  answer: |
    Before 3.12 you created a type variable explicitly and used it in both places: `T = TypeVar("T")`, then `def f(x: T) -> T: ...`, so the return type is the same `T` as the argument. Python 3.12 (PEP 695) added inline type-parameter syntax: `def f[T](x: T) -> T: ...` (likewise `class C[T]: ...` and `type Alias[T] = ...`). This removes the separate `TypeVar` declaration, is scoped to the generic definition, and does not create a runtime `TypeVar` object in the same way.
- id: python-types-protocol-03
  answer: |
    A `typing.Protocol` defines a structural interface: a type conforms if it has the required attributes/methods with compatible signatures, without inheriting from the protocol. Type checkers verify this structurally, which is how duck-typed code is typed, and a class may explicitly inherit a protocol without changing runtime behaviour. An abstract base class is nominal: a class must actually subclass (or be registered with) the ABC to be considered that type, and the ABC can enforce this at runtime using `abc.ABCMeta` and `@abstractmethod`, preventing instantiation of incomplete subclasses. Protocols are primarily for static checking; ABCs are for runtime inheritance hierarchies and enforcement.
- id: python-types-self-04
  answer: |
    Annotate the return type as `Self` from `typing` (3.11+, or `typing_extensions` earlier): `def chain(self) -> Self: ...`. `Self` refers to the type of the instance on which the method is called, so a subclass instance gets the subclass type back and chained calls still know subclass attributes/methods. The older workaround was a class-bound `TypeVar` like `S = TypeVar("S", bound="MyClass")` with `-> S`, which is less accurate and more boilerplate.
- id: python-dataclasses-basics-01
  answer: |
    `@dataclass` generates boilerplate from the annotated fields: primarily `__init__` (taking the fields as parameters), `__repr__`, and `__eq__` (comparing fields of objects of the same class); options can also add `__hash__`, ordering methods, and frozen/slots behaviour. A plain `= []` default would be one list object created once when the class body executes and shared by every instance, so mutating one instance's list mutates all of them — and `@dataclass` in fact raises `ValueError` for mutable defaults like `list`/`dict`/`set`. `field(default_factory=list)` stores a factory that is called fresh for each instance, giving each its own empty list.
- id: python-dataclasses-frozen-02
  answer: |
    `@dataclass(frozen=True)` makes instances immutable after construction: assigning to an attribute raises `dataclasses.FrozenInstanceError`. With `eq=True` (the default) it also generates a `__hash__`, so frozen dataclass instances can be dict keys / set members. `__post_init__` is a hook the generated `__init__` calls at the end, for validation, computing derived fields, or normalising values — things that cannot be expressed as a simple field default. In a frozen dataclass you must set attributes there via `object.__setattr__(self, ...)`.
- id: python-dataclasses-slots-03
  answer: |
    `@dataclass(slots=True)` (3.10+) rebuilds the class with `__slots__` matching the fields. Instances no longer have a per-instance `__dict__`: memory use drops substantially for many instances, and attribute access is slightly faster. Trade-offs: you cannot set arbitrary new attributes on instances, `__weakref__` support disappears unless added, pickling and some tooling/introspection that expects `__dict__` behave differently, and subclasses without `slots=True` regain a `__dict__`. Incorrect or conflicting slot definitions in inheritance hierarchies can also cause errors.
- id: python-dataclasses-vs-04
  answer: |
    Choose a `@dataclass` for an internal, possibly mutable object with behaviour, defaults, and validation — the general-purpose "structured data with methods" choice. Choose a `NamedTuple` for a lightweight, immutable tuple-like record: it is a real tuple (indexing, unpacking, iteration) with named fields, suited to fixed public-API return values. Choose a `TypedDict` when the data is really a dict at runtime (e.g. JSON payloads, `**kwargs` shapes) and you only want static typing of keys — it has zero runtime overhead or validation and remains a plain `dict`.
- id: python-async-await-01
  answer: |
    Calling an `async def` function only creates and returns a coroutine object; the function body does not execute at all. Nothing runs until the coroutine is awaited from another coroutine, or scheduled on the event loop with `asyncio.create_task` / `asyncio.TaskGroup` (or driven by `asyncio.run` at the top level), at which point the loop runs it until it awaits something or completes.
- id: python-async-taskgroup-02
  answer: |
    `asyncio.gather(*coros)` awaits several coroutines and returns a list of results in argument order. If one raises, that exception propagates immediately to the awaiter, but the other coroutines are not cancelled — they keep running orphaned in the background (unless you use `return_exceptions=True`, which instead collects each result or exception into the list). `asyncio.TaskGroup` (3.11+) provides structured concurrency: if a task fails, the group cancels all remaining tasks, waits for them to finish cleaning up, and raises an `ExceptionGroup` containing the failures. So `gather` is fire-and-collect with no cleanup guarantee, while `TaskGroup` guarantees no task outlives the block and failures are aggregated.
- id: python-async-blocking-03
  answer: |
    Coroutines run cooperatively on a single event-loop thread: a coroutine only yields control when it awaits. `time.sleep(5)` or a synchronous `requests.get(...)` blocks that thread for its whole duration, freezing every other coroutine — timers, other requests, and cancellation all stall. Use `asyncio.sleep` instead of `time.sleep`, use an async HTTP client such as `aiohttp` or `httpx.AsyncClient`, and for unavoidable blocking work offload it with `await asyncio.to_thread(sync_func, ...)` (or `run_in_executor`).
- id: python-async-cancel-04
  answer: |
    `task.cancel()` arranges for `asyncio.CancelledError` to be raised inside the coroutine at its next await point; the coroutine may run cleanup in `finally` blocks, then the `CancelledError` propagates and the task ends as cancelled. Swallowing it — e.g. a broad `except Exception` or catching and continuing/returning normally — breaks cancellation: the task ignores `cancel()`, `asyncio.timeout`/`wait_for` cannot stop it, and shutdown hangs. Catch it only to clean up, then re-raise. (Since 3.8 `CancelledError` derives from `BaseException`, not `Exception`, so a plain `except Exception` will not accidentally swallow it.)
- id: python-itergen-yield-01
  answer: |
    A function containing `yield` (anywhere in its body) is a generator function: calling it returns a generator iterator without running the body. Each `next()` resumes execution until the next `yield`, which suspends the function — local variables and instruction pointer preserved — and sends one value out; `return` ends iteration (`StopIteration`). This is lazy and streaming: values are produced one at a time, on demand, using O(1) extra memory for the sequence. A list-building function runs eagerly to completion, materialising every value in memory before returning.
- id: python-itergen-genexpr-02
  answer: |
    `[x*x for x in data]` is a list comprehension: it evaluates eagerly, computing every item immediately and storing them in a list. `(x*x for x in data)` is a generator expression: it produces a lazy, single-pass iterator that computes each item only when consumed and stores nothing. The second matters for large or unbounded/infinite data (constant memory, can stop early), and when the result is consumed once by something like `sum()`, `any()`, or `min()` that does not need a materialised sequence.
- id: python-itergen-itertools-03
  answer: |
    `itertools.islice(it, n)` lazily takes the first `n` items of an iterator — wrapping an infinite or expensive stream so you can stop early without ever building the whole thing. `itertools.chain(*iters)` lazily concatenates iterables one after another, avoiding intermediate lists. Both are implemented in C and lazy, so they compose into pipelines with constant memory; a manual loop that appends to a list materialises everything eagerly, uses memory proportional to the data, and cannot handle unbounded iterators. (Other examples: `zip_longest`, `accumulate` for running totals, `groupby`, `pairwise`.)
- id: python-itergen-protocol-04
  answer: |
    An iterable defines `__iter__()`, which returns an iterator. An iterator defines both `__next__()` and `__iter__()` (returning itself). The distinction matters because an iterable can usually be iterated repeatedly — each `iter(obj)` call can produce a fresh, independent iterator (a list is iterable but not an iterator) — whereas an iterator is single-pass and stateful: consuming it exhausts it, so a second iteration silently yields nothing. Generators are iterators, hence one-shot.
- id: python-context-with-01
  answer: |
    `with expr as x:` calls `expr.__enter__()` and binds its result to `x`; it guarantees `expr.__exit__(exc_type, exc, tb)` is called when the block exits for any reason — normal completion, exception, `return`, or `break` — so resources are reliably released. `__exit__` receives the exception information (all `None` on clean exit) and can suppress the exception by returning a truthy value; otherwise the exception propagates.
- id: python-context-contextmanager-02
  answer: |
    Decorate a generator function with `@contextlib.contextmanager`. Code before the single `yield` is the setup, run by `__enter__`; the yielded value becomes the `as` target. Code after the `yield` is the teardown, run when `__exit__` resumes the generator — exceptions from the block are thrown into the generator at the `yield` point, so teardown belongs in a `try/finally` around the `yield`. The generator must yield exactly once.
- id: python-context-exitstack-03
  answer: |
    `ExitStack` lets you enter an arbitrary, runtime-determined number of context managers: `stack.enter_context(cm)` in a loop (e.g. opening files listed in data), plus `stack.callback(...)` for plain cleanup functions, all unwound in LIFO order on `close()`/`__exit__`. A plain nested `with` is static — you must write one clause per manager in source code, so a dynamic count forces awkward recursion or code generation. `ExitStack` also supports suppressing exceptions and pushing exit callbacks; the equivalent that does not scale is nested `with` statements.
- id: python-context-async-04
  answer: |
    `async with` is for asynchronous context managers: awaiting `expr.__aenter__()` on entry and `await expr.__aexit__(...)` on exit. A regular `with` calls the synchronous `__enter__`/`__exit__`, which cannot await — so it cannot perform async setup or teardown such as opening an async database connection, acquiring an async lock, or doing async I/O cleanup. Async resources therefore require `async with` and the `__aenter__`/`__aexit__` dunder methods.
- id: python-decorators-basics-01
  answer: |
    Fundamentally, a decorator is a callable that accepts a function and returns a (usually new) callable wrapping it; `@deco` above `def f` is syntactic sugar for `f = deco(f)`. The wrapper should use `@functools.wraps(original)`, which copies `__name__`, `__doc__`, `__module__`, `__qualname__`, and `__wrapped__` (and updates `__dict__`) from the wrapped function, so the wrapper still introspects as the original for help, logging, `inspect.signature`, and dispatch; without it every decorated function masquerades as `wrapper`.
- id: python-decorators-args-02
  answer: |
    Because `@retry(times=3)` first calls `retry(times=3)` — with the decorator's own arguments, before any function is involved — that call must return the actual decorator. So there are three layers: outer `retry(times=3)` captures configuration and returns `decorator(func)`, which captures `func` and returns `wrapper(*args, **kwargs)`. A plain decorator has one fewer layer because `@deco` calls `deco(func)` directly.
- id: python-decorators-stacking-03
  answer: |
    Decoration is applied bottom-up: with `@a` over `@b` over `def f`, `b` is applied first (`f = b(f)`), then `a` (`f = a(f)`) — equivalent to `f = a(b(f))`. When `f` is called, the outermost wrapper `a` runs first, then calls into `b`'s wrapper, then the original function: execution order top-down, application order bottom-up.
- id: python-decorators-class-04
  answer: |
    A class decorator is a callable taking a class and returning a class (the same class modified, or a replacement), invoked by placing `@deco` above the `class` statement. It can add or wrap methods and attributes, register the class, or alter its behaviour. Standard-library examples: `@dataclass` (generates methods from fields) and `functools.total_ordering` (fills in missing comparison methods from `__eq__` and one ordering method).
- id: python-datamodel-eqhash-01
  answer: |
    Defining `__eq__` in a class body without also defining `__hash__` causes Python to set `__hash__ = None` in that class, making its instances unhashable — the default identity-based hash is discarded, because value-based equality and identity-based hashing would violate the invariant. The invariant is: objects that compare equal must have equal hashes (`a == b` implies `hash(a) == hash(b)`), though unequal objects may collide. Dicts and sets rely on this to look up an equal key in the same bucket; inconsistent `__eq__`/`__hash__` pairs cause objects that are "equal" to not be found in containers.
- id: python-datamodel-slots-02
  answer: |
    Declaring `__slots__ = ("x", "y")` tells the type machinery to store those attributes in fixed slots (member descriptors on the class) instead of a per-instance `__dict__`: instances have no dict, attribute access goes through slot descriptors, and memory shrinks. What you give up: no arbitrary new attributes can be set, no weak references unless `"__weakref__"` is included in `__slots__`, and subclasses that do not declare `__slots__` regain a `__dict__`, losing the benefit (and complicating pickling of older slot layouts).
- id: python-datamodel-mutable-03
  answer: |
    Default argument values are evaluated once, when the `def` statement executes, and the same object is reused on every call. With `target=[]`, a mutation (`target.append(...)`) persists across calls, so state leaks between invocations that should be independent — a classic bug. The correct pattern is an immutable sentinel: `def add(item, target=None):` followed by `if target is None: target = []` inside the body (or `field(default_factory=...)` in a dataclass).
- id: python-datamodel-is-04
  answer: |
    `is` compares object identity (`id(a) == id(b)`, same object in memory); `==` compares value equality via `__eq__`. `a is b` can be surprisingly True for equal values when CPython happens to reuse the same object: small integers (−5 to 256) are cached singletons, and identical short identifier-like strings and literals may be interned or folded by the compiler — so `1 is 1` and `"a" is "a"` are True. It is False for equal-but-distinct objects created at runtime (e.g. computed ints or dynamically built strings), which is implementation-dependent. Never use `is` for value comparison; reserve it for singletons like `None` and `True`.
- id: python-datamodel-descriptor-05
  answer: |
    A descriptor is an object whose class defines `__get__` and/or `__set__`/`__delete__`, typically stored as a class attribute; when the attribute is accessed through an instance, the descriptor protocol intercepts it — `__get__(obj, type)` produces the value, `__set__`/`__delete__` handle assignment/deletion (data descriptors define `__set__` or `__delete__` and take precedence over the instance `__dict__`; descriptors with only `__get__` are non-data and are shadowed by instance attributes). This explains `property`: a `property` object is a data descriptor whose `__get__` calls the getter. It also explains methods: a plain function is a non-data descriptor whose `__get__` returns a bound method. `classmethod` and `staticmethod` are descriptors too.
- id: python-errors-elsefinally-01
  answer: |
    In `try/except/else/finally`: `else` runs only if the `try` block completes with no exception; `finally` always runs if `try` was entered — after `else`/`except`, and before any `return`/`break`/propagating exception takes effect. Prefer `else` for code that should run only on success but must not itself be caught by the `except` clauses: keeping the `try` block containing only the fallible operation means exceptions raised by the success-path code are not misinterpreted as the failure being handled and masked.
- id: python-errors-custom-02
  answer: |
    Define a custom exception by subclassing an appropriate built-in — normally `Exception`, or a specific one like `ValueError`/`RuntimeError` to fit the hierarchy — optionally overriding `__init__` to store structured attributes (e.g. the offending value or error code) alongside the message. Catch specific exception types rather than a bare `except:` because bare `except` catches even `BaseException` subclasses like `KeyboardInterrupt` and `SystemExit`, silently swallowing signals and fatally masking real bugs (programming errors, `NameError`, `TypeError`) behind your handler. Specific clauses keep handling scoped to anticipated failures and let unexpected errors propagate loudly.
- id: python-errors-raisefrom-03
  answer: |
    `raise NewError(...) from err` explicitly sets the new exception's `__cause__` to `err`, so the traceback presents the original error as the direct cause ("The above exception was the direct cause of the following exception") — exception translation with the root cause deliberately preserved. A plain `raise NewError(...)` inside an `except` block only has implicit chaining: Python sets `__context__` to the handled exception ("During handling of the above exception, another exception occurred"), which is noisier and semantically weaker. Using `from None` goes further and suppresses the chaining display entirely.
- id: python-errors-group-04
  answer: |
    `ExceptionGroup` (and `BaseExceptionGroup`) — added in Python 3.11 (PEP 654) — bundles several exceptions that occurred concurrently (e.g. multiple `asyncio.TaskGroup` tasks failing at once) into a single exception object, grouped structurally rather than losing all but one failure. `except* SomeError:` matches individual exceptions of that type inside a group, splits the group, and hands `SomeError` handlers a subgroup containing just the matching exceptions, re-raising the remainder. A normal `except` treats the whole group as one exception (and only matches if you name `ExceptionGroup` itself); `except*` unpacks it by type, allowing independent handling of different failure kinds from the same concurrent operation.
