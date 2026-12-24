- id: python-types-union-01
  answer: |-
    `Optional[int]` means the value is either an `int` or `None` (equivalent to `Union[int, None]`).
    With PEP 604 (Python 3.10+) you write `int | None`. The `|` operator works in annotations
    and at runtime, e.g. `isinstance(x, int | None)`.
- id: python-types-generics-02
  answer: |-
    Before 3.12: `T = TypeVar("T")` then `def identity(x: T) -> T: return x`.
    Python 3.12 (PEP 695) lets you declare type parameters inline in square brackets on the
    function itself: `def identity[T](x: T) -> T: return x`. The same syntax covers generic
    classes (`class Box[T]: ...`) and generic type aliases (`type Pair[T] = tuple[T, T]`).
    Type parameters are scoped to the declaration, inferred at the call site, and no longer
    need separate module-level `TypeVar` declarations.
- id: python-types-protocol-03
  answer: |-
    `typing.Protocol` defines a structural interface: a class satisfies it by having the
    required methods and attributes, without inheriting from it. An ABC is nominal — classes
    must explicitly inherit from it (or be virtually registered with `.register()`) — and can
    provide concrete default implementations plus enforce abstract methods at instantiation.
    Protocols cannot be instantiated, let unrelated third-party types conform without
    coupling, and are checked statically by type checkers; `@runtime_checkable` enables limited
    runtime `isinstance` checks of member presence only.
- id: python-types-self-04
  answer: |-
    Use `typing.Self` (PEP 673, Python 3.11; `typing_extensions.Self` earlier) as the return
    annotation: `def chain(self) -> Self: return self`. For older code, use a `TypeVar` bound
    to the class: `T = TypeVar("T", bound="Base")` and `def chain(self: T) -> T: return self`.
    For classmethods returning a new instance, `def make(cls: type[Self]) -> Self: ...`.
    Modern type checkers (mypy, pyright) understand `Self` and verify that subclass overrides
    return the subclass type, without repeating the bound TypeVar on every subclass.
- id: python-dataclasses-basics-01
  answer: |-
    `@dataclass` auto-generates `__init__` from field declarations, `__repr__`, `__eq__`,
    optionally `__hash__` (when safe), and ordering methods with `order=True`. A mutable
    default such as `items: list = []` is rejected by dataclasses because default values are
    evaluated once at class definition time and would be shared by every instance (and in
    plain Python that sharing is a classic bug). `field(default_factory=list)` calls the
    factory once per instance, giving each object its own list.
- id: python-dataclasses-frozen-02
  answer: |-
    `frozen=True` makes attribute assignment and deletion raise `FrozenInstanceError` by
    generating `__setattr__`/`__delattr__`, and causes `__hash__` to be generated (for `eq=True`),
    so instances can be dict keys or set members. It freezes attribute bindings, not the
    contents of mutable fields. `__post_init__` runs immediately after the generated
    `__init__` sets the fields; use it for validation, normalization, or computing derived
    fields. In a frozen dataclass, assign derived values via `object.__setattr__(self, ...)`.
- id: python-dataclasses-slots-03
  answer: |-
    `slots=True` (Python 3.10+) adds `__slots__` to the generated class, so instances have no
    per-instance `__dict__`: lower memory use, faster attribute access, and prevention of
    accidental attribute typos. Trade-offs: you cannot add arbitrary attributes at runtime,
    `__weakref__` is absent unless declared in `__slots__`, code or libraries that inject
    attributes or expect `__dict__` (some serializers, mocks, decorators) can break, and
    multiple inheritance mixing slotted and non-slotted bases needs care.
- id: python-dataclasses-vs-04
  answer: |-
    Choose `@dataclass` for general mutable record-like objects with named fields, defaults,
    inheritance, and custom methods. Choose `NamedTuple` for small immutable fixed-length
    records that benefit from tuple behavior: indexing, unpacking, iteration, and interop with
    tuple APIs. Choose `TypedDict` to type-check plain dictionaries with known keys and value
    types (e.g. JSON payloads); it has no distinct runtime class — instances are ordinary
    dicts — and supports `total=False`, `Required`, and `NotRequired`.
- id: python-async-await-01
  answer: |-
    Calling an `async def` function returns a coroutine object; the function body does not run
    yet. Execution only happens when the coroutine is driven by an event loop via `await`,
    `asyncio.run()`, `asyncio.create_task()`, or `ensure_future()`. At each `await` the
    coroutine suspends and yields control so the loop can run other tasks. A coroutine that is
    never awaited does nothing and produces a "coroutine was never awaited" RuntimeWarning.
- id: python-async-taskgroup-02
  answer: |-
    `asyncio.gather(*aws)` schedules awaitables concurrently and returns a list of results in
    input order. By default the first exception propagates immediately while the other tasks
    keep running (pass `return_exceptions=True` to collect exceptions as results).
    `asyncio.TaskGroup` (3.11) provides structured concurrency: children are created with
    `tg.create_task`, and exiting the group waits for all of them. If any child fails, the
    group cancels the remaining tasks, waits for cleanup, and raises an `ExceptionGroup`
    containing all failures; cancelling the group cancels its children. Nothing leaks past
    the group's scope.
- id: python-async-blocking-03
  answer: |-
    Asyncio runs on a single event-loop thread. A blocking call such as `time.sleep(5)` or
    `requests.get(...)` holds that thread, so no other coroutine can run and all concurrency
    stalls. Use `await asyncio.sleep(5)`, offload blocking I/O with `await asyncio.to_thread(requests.get, url)`
    or `loop.run_in_executor`, or use a native async client such as `aiohttp` or `httpx.AsyncClient`.
- id: python-async-cancel-04
  answer: |-
    `task.cancel()` requests cancellation: on the next suspension point `asyncio.CancelledError`
    is raised inside the coroutine, which is cooperative — the code can catch it to clean up
    and should then re-raise. Since Python 3.8 `CancelledError` inherits from `BaseException`,
    not `Exception`, so `except Exception` does not catch it. `TaskGroup` cancels sibling tasks
    on failure, and `asyncio.shield` can protect an inner awaitable. Swallowing the error means
    cancellation never propagates: the task appears cancelled to its caller while its work
    continues, breaking structured concurrency, timeouts, and clean shutdown. Catch it for
    cleanup only, then `raise`.
- id: python-itergen-yield-01
  answer: |-
    A function containing `yield` (or `yield from`) is a generator function. Calling it
    returns a generator object without executing the body; each `next()` runs until the next
    `yield`, saves local state, and returns that value, resuming later from the same point.
    A function that builds and returns a list does all the work eagerly, returns the entire
    sequence at once, and holds all items in memory (O(n)); a generator computes lazily on
    demand with constant memory (O(1)), supports streaming or infinite sequences, and defers
    side effects until consumption.
- id: python-itergen-genexpr-02
  answer: |-
    `[x*x for x in data]` is a list comprehension: it evaluates eagerly and produces a full
    list in memory. `(x*x for x in data)` is a generator expression: it produces a lazy,
    single-use iterator. The second matters for large or infinite inputs, memory-constrained
    streaming pipelines, and early termination with `next`, `any`, or `itertools.islice`, where
    you avoid computing unused items. Its outermost iterable is evaluated immediately, and it
    can be consumed only once.
- id: python-itergen-itertools-03
  answer: |-
    `itertools.chain(*iterables)` streams elements from several iterables as one sequence, and
    `itertools.groupby(iterable, key)` (or `itertools.islice`, `itertools.count`, `itertools.compress`)
    supports lazy grouping or slicing. They are preferable to a manual loop appending to a list
    because they are implemented in C, produce items lazily without materializing intermediate
    lists, compose cleanly into pipelines, handle infinite iterators, and reduce boilerplate and
    memory use.
- id: python-itergen-protocol-04
  answer: |-
    An iterable implements `__iter__()`, returning a fresh iterator. An iterator implements
    both `__iter__()` (usually returning `self`) and `__next__()` (raising `StopIteration` when
    exhausted). `for` calls `iter(obj)` then repeatedly `__next__()`. Because iterators are
    stateful and one-shot, iterating the same iterator object twice yields nothing the second
    time, whereas iterating an iterable like a list twice gives all elements each time since
    each `iter()` call creates a new iterator. Generator objects are iterators, not re-iterable
    iterables.
- id: python-context-with-01
  answer: |-
    `with expr as name:` calls `expr.__enter__()` before the body and binds its return value to
    `name`, then guarantees `expr.__exit__(exc_type, exc_val, exc_tb)` runs when the block
    exits — including via exception, `return`, `break`, or `continue`. The context manager
    protocol is `__enter__` and `__exit__`; a truthy return from `__exit__` suppresses the
    exception, otherwise it propagates after cleanup.
- id: python-context-contextmanager-02
  answer: |-
    `@contextlib.contextmanager` wraps a generator function that yields exactly once into a
    context manager: code before `yield` is setup executed on `__enter__`, the yielded value
    becomes the `as` target, and code after `yield` is teardown executed on `__exit__`. Put
    teardown in a `finally` block so it runs even when the body raises; an exception from the
    body is thrown back into the generator at the `yield` point, so an `except` in the
    generator can handle or suppress it.
- id: python-context-exitstack-03
  answer: |-
    `contextlib.ExitStack` lets you enter a dynamic, runtime-determined number of context
    managers and register arbitrary cleanup callbacks (`callback`), with `pop_all()` to transfer
    ownership. A plain nested `with` requires the set of managers to be known statically in
    source code. ExitStack avoids deep nesting and conditional-entry bugs: if entering manager 3
    fails, managers 1 and 2 are still unwound in reverse order.
- id: python-context-async-04
  answer: |-
    `async with` is the asynchronous counterpart of `with`: it awaits
    `obj.__aenter__()` on entry and `await obj.__aexit__(exc_type, exc_val, exc_tb)` on exit.
    These async dunder methods can await I/O — for example acquiring an `asyncio.Lock` or
    opening an `aiohttp` session — without blocking the event loop. Regular `with` calls
    synchronous `__enter__`/`__exit__`, which cannot await; using it for async resources would
    block the loop or fail to complete the async setup/teardown. Helpers are
    `contextlib.asynccontextmanager` and `contextlib.AsyncExitStack`.
- id: python-decorators-basics-01
  answer: |-
    Fundamentally a decorator is a callable that takes a function (or class) and returns a
    replacement callable or object; `@dec` is syntax sugar for `f = dec(f)`. Wrappers should
    use `@functools.wraps(f)` because it copies `__name__`, `__doc__`, `__qualname__`,
    `__module__`, and `__annotations__` and sets `__wrapped__` to the original, preserving
    introspection, `help()`, signature inspection, and documentation tools.
- id: python-decorators-args-02
  answer: |-
    In `@retry(times=3)`, Python evaluates `retry(times=3)` first and then calls the result
    with the decorated function. So `retry` must be a decorator factory: an outer function
    taking `times` that returns the actual decorator, which takes `func` and returns the
    wrapper. That gives three levels: `def retry(times=3): def deco(func): def wrapper(*a, **kw): ... return wrapper; return deco`.
    Without the extra layer, `times=3` would be passed as the object to decorate.
- id: python-decorators-stacking-03
  answer: |-
    With `@a` above `@b` above `def f`, the result is `f = a(b(f))`: `b` is applied first
    (closest to `def`), then `a`. When the decorated name is called, `a`'s wrapper runs
    outermost, calls `b`'s wrapper, which calls the original `f`; control returns in the
    reverse order. Decorator application runs bottom-up; wrapper execution runs top-down.
- id: python-decorators-class-04
  answer: |-
    A class decorator receives the class object and returns a class (possibly a replacement),
    so it can add or rewrite methods and attributes, register subclasses, wrap `__init__`,
    or enforce invariants. Standard library examples: `@dataclasses.dataclass`, which generates
    `__init__`, `__repr__`, `__eq__` and other methods on the class, and
    `@functools.total_ordering`, which fills in missing rich-comparison methods from `__eq__`
    and one ordering method. `@enum.unique` and `@typing.runtime_checkable` are others.
- id: python-datamodel-eqhash-01
  answer: |-
    In Python 3, defining `__eq__` without `__hash__` sets `__hash__ = None` on the class, so
    instances are unhashable and cannot be dict keys or set members. Python requires that equal
    objects have equal hashes; if `__eq__` is customized, the default identity-based hash would
    violate that rule for equal but distinct objects. Hashing mutable objects is also unsafe
    because changing fields would change their hash after insertion into a dict or set. If
    instances are logically immutable, define `__hash__` consistent with `__eq__` (a == b
    implies hash(a) == hash(b)); `@dataclass(frozen=True)` does this automatically.
- id: python-datamodel-slots-02
  answer: |-
    Declaring `__slots__ = ("x", "y")` tells CPython to create fixed slot descriptors for
    those attributes and omit the per-instance `__dict__` (and `__weakref__` unless
    `"__weakref__"` is included). This cuts memory per instance, speeds attribute access, and
    prevents setting undeclared attributes. You give up dynamic attributes, `__dict__` access,
    weak references by default, easy compatibility with decorators/mixins/serializers that
    attach new attributes, and flexible multiple inheritance when base class layouts conflict.
- id: python-datamodel-mutable-03
  answer: |-
    Default argument values are evaluated once when the `def` statement executes, not on each
    call. So `def add(item, target=[]):` creates one list shared by every call that omits
    `target`; appending in one call leaks into all later calls. The correct pattern is a
    sentinel default:
    `def add(item, target=None): if target is None: target = []; target.append(item); return target`.
    Alternatively accept a callable factory and call it inside the function.
- id: python-datamodel-is-04
  answer: |-
    `is` tests object identity (same object in memory); `==` dispatches to `__eq__` for value
    equality. CPython interns small integers (-5 through 256), `None`, `True`, `False`, and
    certain short identifier-like string literals, so two separately written `256` or `"abc"`
    values often refer to the same object and `a is b` is True. Larger integers or computed
    strings generally are distinct objects even when equal, so `is` is False. Never rely on
    `is` for value comparison; use `is` only for singletons like `None`.
- id: python-datamodel-descriptor-05
  answer: |-
    A descriptor is any object defining `__get__`, `__set__`, or `__delete__`. Attribute lookup
    `obj.attr` goes through the class MRO: a data descriptor (with `__set__` or `__delete__`)
    takes precedence over the instance `__dict__`, then a non-data descriptor or class
    attribute, then `__getattr__`. `property` is a data descriptor whose `__get__`/`__set__`
    call the registered getter/setter functions. Plain functions are non-data descriptors:
    their `__get__` binds the instance as `self` and returns a bound method when accessed on
    an instance. `__set_name__` lets a descriptor learn its attribute name at class creation.
- id: python-errors-elsefinally-01
  answer: |-
    `else` runs only when the `try` block finishes with no exception; `finally` always runs on
    exit, whether or not an exception occurred (including after `return`, `break`, or
    `continue`). Putting post-processing in `else` narrows the `try` to the operation you
    actually expect to raise, so unrelated bugs (e.g. `AttributeError` or `KeyError` in
    processing the result) are not accidentally caught and misdiagnosed by the `except` clauses.
- id: python-errors-custom-02
  answer: |-
    Define a custom exception as a subclass of `Exception` (or of a project-specific base
    exception that itself subclasses `Exception`), with a descriptive name, docstring, and
    optional attributes or `__init__` for context. Catch specific exception types rather than
    a bare `except:` because bare `except` also catches `BaseException` subclasses such as
    `KeyboardInterrupt`, `SystemExit`, and `asyncio.CancelledError`, breaking user interrupts,
    clean shutdown, and task cancellation; it also hides programming errors. Narrow handlers
    keep failure modes explicit, and `raise ... from err` preserves the underlying cause.
- id: python-errors-raisefrom-03
  answer: |-
    `raise NewError(...) from err` explicitly links `err` as `__cause__` and sets
    `__suppress_context__ = True`, so the traceback reads "The above exception was the direct
    cause of the following exception" and hides the implicit context. A plain
    `raise NewError(...)` inside an `except` block sets `__context__` to the active exception
    automatically and the traceback reads "During handling of the above exception, another
    exception occurred". Use `from None` to suppress the chained context entirely.
- id: python-errors-group-04
  answer: |-
    `ExceptionGroup` (and `BaseExceptionGroup`), added in Python 3.11 via PEP 654, carry a
    tuple of multiple exceptions raised together — needed for structured concurrency such as
    `asyncio.TaskGroup`, where several tasks can fail at once. `except*` selects and handles
    matching exception types inside a group, splitting out the handled members and re-raising
    the rest as a remaining group; multiple `except*` clauses in one statement can each run.
    A normal `except ExceptionGroup` sees only the single group object and cannot target
    individual contained exception types or partially handle them; `except*` also cannot be
    mixed with plain `except` in the same `try` statement.
