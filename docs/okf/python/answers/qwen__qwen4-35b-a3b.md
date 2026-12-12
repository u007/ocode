# python knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: python-types-union-01
  answer: |
    `Optional[int]` is an alias for `Union[int, None]`: a value may be an `int`
    or `None`. It is a static-typing hint only; at runtime nothing enforces it.
    PEP 604 (Python 3.10+) writes the same thing as `int | None`, which is also
    valid at runtime because `type.__or__` builds a `types.UnionType`. The two
    forms are interchangeable for type checkers; prefer `X | None` in 3.10+.

- id: python-types-generics-02
  answer: |
    Use a `TypeVar` so the return type tracks the argument type:

        from typing import TypeVar
        T = TypeVar("T")
        def identity(x: T) -> T: ...

    Python 3.12 (PEP 695) added inline type-parameter syntax, removing the
    explicit `TypeVar` declaration:

        def identity[T](x: T) -> T: ...
        def first[T: Sequence[Any]](xs: Iterable[T]) -> T: ...   # bound
        class Box[T]: ...
        type Vector[T] = list[T]                                  # alias

    Bounds use `T: Bound`, constraints use `T: (A, B)`. These parameters are
    lazily evaluated and scoped to the declaration, so they need no forward
    references and cannot clash with outer names. `Generic[T]` bases still work.

- id: python-types-protocol-03
  answer: |
    `typing.Protocol` expresses structural subtyping ("duck typing, checked
    statically"): any class whose members match the protocol's signatures
    satisfies it, with no inheritance or registration.

        class Closer(Protocol):
            def close(self) -> None: ...
        def use(c: Closer) -> None: ...
        use(MyDbConnection())   # valid without inheriting Closer

    An ABC (`abc.ABC` + `@abstractmethod`) is nominal: a class must explicitly
    inherit (or be registered via `ABCMeta.register`) and concrete subclasses
    must implement the abstract methods, enforced at instantiation time.
    Differences: protocols need no base class and enable third-party/ad-hoc
    compatibility and variance annotations; ABCs give runtime enforcement and a
    shared identity/base for dispatch. Marking a protocol `@runtime_checkable`
    allows `isinstance`, but that check only tests attribute presence, not
    signatures or types.

- id: python-types-self-04
  answer: |
    Annotate the return as `Self`, imported from `typing` on 3.11+ (PEP 673) or
    from `typing_extensions` earlier:

        from typing import Self
        class Builder:
            def add(self, x: int) -> Self:
                ...
                return self

    On 3.10 and earlier the workaround is a `TypeVar` bound to the class
    (`_B = TypeVar("_B", bound="Builder")` and `def add(self: _B, ...) -> _B`),
    which is uglier and leaks into the public signature. `Self` says "whatever
    the enclosing class is, or a subclass of it", so chained calls on subclasses
    keep the subclass type instead of degrading to the base.
    Tooling: Pyright and mypy both support `Self` (Pyright additionally infers
    precise `self` types), and 3.12's `@typing.override` (PEP 698) helps verify
    subclass overrides of such methods.

- id: python-dataclasses-basics-01
  answer: |
    `@dataclass` inspects the annotated class attributes and generates the
    boilerplate: `__init__` (with defaults, `InitVar` handling, keyword-only via
    `kw_only`), `__repr__`, `__eq__`/`__ne__`, ordering comparisons
    (`<`, `<=`, etc.) when `order=True`, and `__hash__` when `eq=True` and
    `frozen=True`. It also generates `__match_args__` for positional pattern
    matching. Options per field come from `field(default=..., default_factory=...,
    init=..., repr=..., compare=..., metadata=...)`.
    Mutable defaults need `default_factory` because a default expression is
    evaluated once, when the class body executes, and the resulting object would
    be shared by every instance. A list default would therefore accumulate state
    across instances. `dataclasses` refuses `list`/`dict`/`set` literals outright
    and raises `ValueError: use default_factory`; factories are called per
    instantiation, giving each instance a fresh object.

- id: python-dataclasses-frozen-02
  answer: |
    `frozen=True` makes instances immutable at the attribute level: the
    generated `__setattr__`/`__delattr__` raise `dataclasses.FrozenInstanceError`
    (an `AttributeError` subclass), and because `eq=True` plus `frozen=True`
    implies hashability, the dataclass gets a generated `__hash__` and can be
    used as a dict key or set member. It is shallow, though: a frozen dataclass
    holding a list still lets you mutate that list.
    `__post_init__` is a hook called by the generated `__init__` after all init
    fields have been assigned. It receives the init-only arguments (including
    `InitVar`s) and is the place for validation, normalization, computing derived
    values, or wiring cross-field invariants. Use it with `frozen=True` by
    assigning through `object.__setattr__(self, ...)`.

- id: python-dataclasses-slots-03
  answer: |
    `slots=True` (3.10+) tells `dataclass` to build the class with `__slots__`
    instead of a per-instance `__dict__`. Benefits: less memory per instance
    (big win for millions of records), slightly faster attribute access, typo
    protection (assigning an unknown attribute raises `AttributeError`), and no
    accidental attribute injection.
    Trade-offs: you lose `__dict__` and `__weakref__` unless you add them, so
    dynamic attributes, weak references, and some ORM/serializer/library magic
    break; the decorator constructs an entirely new class object, which can
    confuse code holding references to the original class and interact oddly
    with decorator ordering and inheritance; subclasses and multiple inheritance
    need care with slot layout. Generally worth it for large, closed value
    objects; avoid it when instances participate in `__dict__`-dependent tooling.

- id: python-dataclasses-vs-04
  answer: |
    `@dataclass`: rich records that may be mutable and carry behaviour —
    validation, computed properties, defaults, methods, optional hashing.
    Right when you want a typed object with real API surface.
    `NamedTuple`: immutable, tuple-like records. Instances are actual tuples, so
    they unpack, index, slice, iterate, compare against tuples, and are
    lightweight/hashable. Choose it for struct-like values passed through
    sequence-oriented code, or when immutability plus cheapness matters.
    `TypedDict`: purely a static description of a dict's keys and value types.
    Zero runtime overhead, no methods, keys are strings, and there is no runtime
    key validation. Choose it at boundaries where data already is a dict — JSON
    payloads, config, API responses, `**kwargs` shapes.
    Rule of thumb: object with behaviour -> dataclass; tuple-shaped value ->
    NamedTuple; dict-shaped data you must not convert -> TypedDict.

- id: python-async-await-01
  answer: |
    Calling an `async def` function does not run its body; it returns a
    coroutine object (`types.CoroutineType`). Coroutines are lazy: the frame is
    created suspended and executes only when something drives it — either
    another coroutine `await`s it (transferring control into it) or it is wrapped
    with `asyncio.ensure_future`/`create_task`/`gather` and scheduled by the
    event loop, which resumes it whenever its awaited future completes.
    `await` is the suspension point: it yields control back to the event loop so
    other ready tasks can run, then resumes when the awaited object finishes.
    If you never await or schedule the coroutine you get a
    "coroutine was never awaited" `RuntimeWarning` and the code never executes.

- id: python-async-taskgroup-02
  answer: |
    `asyncio.gather(*aws)` schedules all coroutines, returns an aggregate future
    whose result is the list of results in argument order, and by default
    (`return_exceptions=False`) raises the first exception it sees. Crucially it
    does not cancel the remaining tasks and offers no structured guarantee that
    everything finished — abandoned tasks keep running or leak warnings.
    `asyncio.TaskGroup` (3.11+) is structured concurrency: you use it as an
    async context manager, spawn tasks with `tg.create_task(coro)`, and on exit
    it waits for all of them. If any task raises, the group cancels all sibling
    tasks, waits for them, and re-raises a single `ExceptionGroup` containing
    every failure, so nothing is silently dropped and cleanup is deterministic.
    Nested groups nest naturally, and cancellation propagates correctly. Use
    `TaskGroup` by default; `gather` remains useful when you want fire-and-collect
    semantics or `return_exceptions=True` aggregation. Throttling needs a manual
    `Semaphore` with either API.

- id: python-async-blocking-03
  answer: |
    The event loop is a single-threaded cooperative scheduler. A blocking call
    such as `time.sleep(5)` or `requests.get(...)` holds the OS thread for its
    whole duration, so the loop cannot run timers, callbacks, or any other
    coroutine: concurrency collapses to sequential execution and latency for all
    tasks grows. It also defeats timeouts and cancellation, since the loop is not
    polling while blocked.
    Fixes: replace `time.sleep` with `await asyncio.sleep`; replace synchronous
    HTTP clients with async ones (`aiohttp`, `httpx.AsyncClient`); wrap
    unavoidable blocking libraries in a worker thread with
    `await asyncio.to_thread(fn, ...)` (3.9+) or
    `await loop.run_in_executor(executor, fn, ...)`; and move CPU-bound work to
    `ProcessPoolExecutor` because threads are limited by the GIL for pure
    Python compute. Detect offenders with `loop.set_debug(True)` / slow-callback
    warnings.

- id: python-async-cancel-04
  answer: |
    `task.cancel()` requests cancellation: at the task's current await point an
    `asyncio.CancelledError` is raised inside the coroutine (since 3.8 it derives
    from `BaseException`, not `Exception`, so ordinary `except Exception` does not
    catch it). Cleanup code can run in `finally`/`try` blocks, and
    `asyncio.shield` protects an inner awaitable from being cancelled. The caller
    awaiting the task then sees `CancelledError`; `asyncio.timeout` and
    `wait_for` implement timeouts through this mechanism, and cancelling a parent
    task cascades to children started via `TaskGroup`.
    Do not swallow it. Suppressing `CancelledError` and returning normally makes
    the task look successfully completed, so shutdowns hang or silently skip
    work, structured-concurrency guarantees break, and timeout logic misbehaves.
    The correct pattern is: perform necessary cleanup, then re-raise
    `CancelledError`. Catching it to log is fine only if you re-raise afterwards.

- id: python-itergen-yield-01
  answer: |
    A function whose body contains a `yield` (including `yield from`) is a
    generator function. Calling it executes no body code; it returns a generator
    object that is its own iterator (`__iter__` returns self, plus `__next__`,
    `send`, `throw`, `close`).
    Execution is lazy and resumable: `next()` runs the body until the next
    `yield`, suspending there with all locals preserved; the following `next()`
    resumes right after that `yield`. When the body falls off the end,
    `StopIteration` ends iteration. Memory stays roughly constant because only
    one item exists at a time, and consumers can stop early without paying for
    the rest.
    A function that builds and returns a list runs completely at call time,
    materialising every element eagerly (O(n) memory) and offering no
    short-circuiting. Generators are also single-pass: exhausting them leaves
    nothing to iterate again.

- id: python-itergen-genexpr-02
  answer: |
    `[x*x for x in data]` is a list comprehension: it iterates `data` immediately
    and returns a fully built list — O(n) memory, random access, reusable.
    `(x*x for x in data)` is a generator expression: it returns a lazy iterator
    that computes each square on demand — about O(1) memory, single-pass, no
    random access. (Parentheses are optional when it is the sole argument, e.g.
    `sum(x*x for x in data)`.)
    The second matters when the dataset is huge or effectively infinite, when you
    consume only part of it (`next(it)`, `itertools.islice`), when you pipe
    several stages together so elements flow through without intermediate lists,
    or when passing straight into consuming builtins like `sum`, `any`, `all`,
    `max`. Remember a generator is exhausted after one pass — wrap it in `list()`
    or a tuple if you need to reuse it, and beware that a genexpr captures
    variables late in loops.

- id: python-itergen-itertools-03
  answer: |
    Two good examples:
    - `itertools.islice(it, start, stop)`: takes a slice of any iterator lazily,
      so `islice(count(), 5)` works on an infinite generator and never builds the
      whole sequence, unlike `list(range(...))[:5]` or manual index bookkeeping.
    - `itertools.chain(a, b, c)`: concatenates iterables one at a time, so you can
      stream over many sources without allocating a merged list first.
    Prefer them because they are lazy (constant memory, short-circuit on early
    exit), implemented in C (faster than an equivalent Python loop), free of
    intermediate list allocations, and declarative — the intent reads directly
    instead of hiding in loop indices and appends. Other staples: `takewhile`,
    `dropwhile`, `groupby`, `accumulate`, `product`, `compress`, `filterfalse`,
    `zip_longest`, `starmap`, and `batching` recipes via `islice` in 3.12+.

- id: python-itergen-protocol-04
  answer: |
    Iterable: implements `__iter__(self)` returning an iterator. It may be
    traversed repeatedly, because each `__iter__` call hands out a fresh
    iterator. Lists, tuples, dicts, strings, files, and sets are iterables.
    Iterator: implements both `__iter__` (returning `self`) and
    `__next__`, which returns the next item or raises `StopIteration`. It holds
    traversal state, so it is single-use: once exhausted, further iteration
    yields nothing. Every iterator is iterable, but not every iterable is an
    iterator.
    Why it matters: iterating the same list twice works, while iterating the same
    file object or generator twice gives an empty second pass. `for` and most
    builtins accept either, so the distinction rarely bites until you store an
    iterator and reuse it — hence `iter(obj)` to normalise, and `list(it)` to
    snapshot. Custom classes should implement `__iter__` (returning an iterator)
    unless they genuinely are iterators.

- id: python-context-with-01
  answer: |
    `with` guarantees deterministic acquisition and release of a resource: the
    context manager's exit hook runs exactly once when the block leaves, whether
    that is normal fall-through, `return`, `break`, or an exception. This replaces
    error-prone `try/finally` boilerplate and ensures locks, files, and sessions
    are not leaked.
    The protocol is `__enter__(self)` and `__exit__(self, exc_type, exc_value,
    traceback)`. `__enter__`'s return value is bound by `as name`; `__exit__`
    receives `(None, None, None)` on clean exit and the exception triple otherwise
    — returning a truthy value suppresses the exception, returning falsey (the
    norm) lets it propagate. Context managers are usually instances of a class
    with those dunders, generator-based managers from `contextlib.contextmanager`,
    or stacks from `ExitStack`.

- id: python-context-contextmanager-02
  answer: |
    `@contextlib.contextmanager` wraps a generator function so that using it as a
    context manager drives the generator: everything before `yield` is the setup,
    the yielded value becomes what `as` binds, and everything after `yield` is the
    teardown. The decorator returns a `_GeneratorContextManager` implementing
    `__enter__`/`__exit__`.

        @contextmanager
        def txn(conn):
            tx = conn.begin()          # setup
            try:
                yield tx               # body runs here; tx bound by `as`
            except Exception:
                tx.rollback()
                raise
            else:
                tx.commit()
            finally:
                conn.close()           # teardown, always runs

    Put teardown in `try/finally` after the `yield` so it also runs on exceptions:
    when the block raises, the exception is re-raised at the `yield` point inside
    the generator, letting you clean up or translate it. Rules: yield exactly once
    (zero or multiple yields raise `RuntimeError`), and remember generators lack
    some class-based conveniences but support the same protocol.

- id: python-context-exitstack-03
  answer: |
    A nested `with` fixes its structure at compile time: the number of managers
    and their nesting are written literally, so you cannot easily open a dynamic
    or conditional set of resources, or release resources acquired before a later
    failure point.
    `contextlib.ExitStack` solves dynamic scoping. You push managers imperatively
    with `stack.enter_context(cm)` (often inside a loop or `if`), or register
    plain cleanup with `stack.callback(fn, *args)`, and the stack unwinds everything
    in reverse (LIFO) order on block exit, including when an exception occurs
    partway through setup. Multiple stacks can be merged with `enter_context` and
    `stack.pop_all()`, and `CallbackProxy` lets callbacks be moved between stacks.
    Typical uses: acquiring N connections/plugins/handles where count is decided
    at runtime, partial-setup rollback, and fixture lifetimes in tests. The async
    counterpart is `AsyncExitStack` with `async with`.

- id: python-context-async-04
  answer: |
    `async with` is the asynchronous context-manager statement: it awaits the
    manager's `__aenter__` to bind the `as` target and awaits `__aexit__` on exit
    (exception triple, truthy return suppresses). It pairs with `async for` for
    async resources such as database sessions, HTTP clients, and locks.
    A regular `with` cannot do the job because acquiring or releasing an async
    resource usually involves I/O that must suspend the coroutine — awaiting a
    connection handshake or a graceful close. `with` calls `__enter__`
    synchronously, so a class exposing only `__aenter__`/`__aexit__` raises
    `TypeError` ("does not support the context manager protocol"), and even a
    class implementing both would force you to block the event loop on the sync
    path. Hence the separate `__a*` hooks, and `contextlib.asynccontextmanager`
    for generator-based async managers plus `AsyncExitStack` for dynamic ones.

- id: python-decorators-basics-01
  answer: |
    Fundamentally a decorator is a callable that takes a function (or class) and
    returns a replacement callable; `@deco` above `def f` is sugar for
    `f = deco(f)`, executed once at class/module definition time, not per call.
    The replacement is usually a wrapper closure that adds cross-cutting
    behaviour — logging, retries, caching, permission checks, metric collection —
    then forwards to the original.
    Wrap with `functools.wraps(wrapped)` (which copies `__module__`, `__name__`,
    `__qualname__`, `__doc__`, `__dict__`, and sets `__wrapped__`) so the wrapper
    stays transparent: documentation, tracebacks, pickling, `inspect.signature`
    (which follows `__wrapped__` by default), Sphinx, and test/mock tooling all
    still see the original function's identity. Without it every decorated
    function reports itself as `wrapper`, which breaks introspection and
    debugging. Pass through `*args, **kwargs` faithfully, and use
    `functools.update_wrapper` variants when you need customisation.

- id: python-decorators-args-02
  answer: |
    A plain decorator is one callable layer: `deco(func) -> new_func`. A
    parameterised decorator must separate "configure" from "decorate", because
    `@retry(times=3)` first evaluates `retry(times=3)`, and the result of that
    expression is what gets applied to the function. So you need three levels:

        def retry(times=3, delay=0.1):        # 1. factory: consumes config args
            def decorate(func):               # 2. decorator: consumes the function
                @functools.wraps(func)
                def wrapper(*args, **kwargs): # 3. wrapper: consumes call args
                    for attempt in range(times):
                        try:
                            return func(*args, **kwargs)
                        except Exception:
                            if attempt == times - 1:
                                raise
                            time.sleep(delay)
                return wrapper
            return decorate

    The factory closes over `times`/`delay`; the returned decorator closes over
    `func`. Alternatives that flatten the nesting: `functools.partial(retry_impl,
    times=3)` as the decorator, or accepting a bare function when called without
    parentheses (detecting `callable(func)`), which is why both `@retry` and
    `@retry(times=3)` can work.

- id: python-decorators-stacking-03
  answer: |
    With

        @a
        @b
        def f(): ...

    the decorators are applied bottom-up at definition time: `b` wraps `f` first,
    then `a` wraps that result, i.e. `f = a(b(f))`. So `a` is the outermost
    wrapper.
    At call time execution enters in the opposite, top-down visual order: `a`'s
    wrapper runs first, may do pre-work, then calls `b`'s wrapper, which does its
    pre-work and finally calls the real `f`; post-work then unwinds in reverse
    (`f` -> `b` -> `a`). Traceback frames appear accordingly.
    Consequence: ordering changes semantics — e.g. `@login_required` above
    `@cache` means auth runs before the cache lookup, while the reverse caches
    unauthenticated responses. Decorators that mutate the object (like
    `@property`-adjacent helpers) can also conflict when stacked.

- id: python-decorators-class-04
  answer: |
    A class decorator receives the class object and returns a class (usually the
    same one, mutated, or a subclass/wrapper). It runs once at class-creation
    time and can add, replace, or wrap methods and attributes, inject a registry
    or metadata, enforce invariants such as singleton-ness or immutability,
    synthesise boilerplate from annotations, or rewrite the public API surface.

        def serialise(cls):
            cls.to_json = lambda self: json.dumps(
                {k: v for k, v in vars(self).items()}, default=str)
            return cls

    Real standard-library examples: `@dataclasses.dataclass`, which generates
    `__init__`, `__repr__`, and comparison dunders from field annotations;
    `@functools.total_ordering`, which fills in the missing rich-comparison
    methods from a provided pair; and `@typing.runtime_checkable`, which marks a
    `Protocol` as usable with `isinstance`. `@abc.abstractmethod` and
    `@property` operate inside a class body on functions rather than transforming
    the class itself.

- id: python-datamodel-eqhash-01
  answer: |
    Defining `__eq__` in a class body sets `__hash__ = None` for that class, so
    instances become unhashable: using them as dict keys or set members raises
    `TypeError: unhashable type`. Inheritance keeps the parent's hash unless you
    redefine equality; passing `eq=False` to `@dataclass` preserves the inherited
    hash, while `frozen=True` with `eq=True` regenerates `__hash__` from fields.
    The contract: objects that compare equal must have identical hashes, because
    hash-based containers locate a bucket by hash and then confirm with `==`. If
    equal objects hash differently, lookups miss nondeterministically; a stable
    but wrong hash merely costs performance. Mutability is the practical hazard —
    if a field participates in the hash and later changes, the object moves
    buckets and disappears from the container. So either keep hashed objects
    immutable (`frozen`, tuples, `frozenset`) or exclude volatile fields from both
    `__eq__` and `__hash__`. Default `object.__hash__` is identity-based, which is
    why value types must define both together.

- id: python-datamodel-slots-02
  answer: |
    `__slots__ = ("x", "y")` declares a fixed set of attribute names. CPython
    turns each name into a slot descriptor and stores values in a fixed-size
    per-instance array instead of creating a per-instance `__dict__`. Effects at
    the data-model level: `vars(instance)`/`__dict__` disappear, attribute access
    avoids dict hashing (faster), memory per instance drops substantially, and
    assigning an undeclared attribute raises `AttributeError`, catching typos
    early.
    What you give up: dynamic attributes and `**kwargs`-style extension; weak
    reference support unless `"__weakref__"` is listed; instance `__dict__`
    tricks used by serializers, ORMs, and debuggers; and flexibility with
    inheritance — each subclass adds its own slots (layout still grows), a class
    cannot declare a slot name that collides with a base's slot or a class
    attribute, and multiple inheritance from several bases with non-empty slots
    raises `TypeError`. Names must be strings, not expressions; `__slots__ = ()`
    on a subclass still forbids new attributes. Pick it for memory-sensitive,
    closed value objects; avoid it when the ecosystem expects `__dict__`.

- id: python-datamodel-mutable-03
  answer: |
    Default argument values are evaluated once, when the `def` statement executes,
    not per call. The single list object therefore lives for the lifetime of the
    function and every call that omits the argument shares and mutates it, so
    items accumulate across unrelated calls:

        def add(item, target=[]):
            target.append(item)
            return target
        add(1)  # [1]
        add(2)  # [1, 2]  <- surprise

    The same trap applies to mutable class attributes and to default dicts/sets.
    Correct pattern is an immutable sentinel plus creation inside the function:

        def add(item, target=None):
            if target is None:
                target = []
            target.append(item)
            return target

    Equivalents: `default_factory=list` in dataclasses, `Field(default_factory=...)`
    in Pydantic, or a module-level factory function. Use `None` rather than a
    falsy check so empty-but-explicit arguments are respected.

- id: python-datamodel-is-04
  answer: |
    `is` tests object identity — both names refer to the same object, i.e. equal
    `id()` values. `==` tests value equality by invoking the left operand's
    `__eq__` (with reflected-operand and subclass-coercion rules), so distinct
    objects can compare equal.
    CPython caches small integers (roughly -5 to 256) and interns many strings —
    identifiers, compile-time constants, and short literal-looking names — so
    `a = 100; b = 100` and `s = "hello"; t = "hello"` commonly bind the same
    object, making `is` unexpectedly True. Outside those ranges, or for strings
    built at runtime (`"".join(...)`, input, slices, f-strings), separate objects
    are created, so `is` is False while `==` is True. That makes `is` on numbers
    and strings an implementation detail, not a language guarantee.
    Also note `float('nan') is float('nan')` can be True while `nan == nan` is
    False, and `is` never calls user code, so it is cheap and side-effect free.
    Practical rule: use `is` only for `None`, `True`/`False`, and unique sentinels
    (`_MISSING = object()`); use `==` for values.

- id: python-datamodel-descriptor-05
  answer: |
    A descriptor is any object implementing the descriptor protocol:
    `__get__(self, obj, objtype=None)`, and optionally `__set__` and `__delete__`.
    Attribute lookup on a class or instance consults the type's MRO for a
    descriptor; if found, its `__get__` (or `__set__`/`__delete__`) runs instead
    of returning a stored value. Two flavours matter: non-data descriptors define
    only `__get__` and are overridden by an instance `__dict__` entry, while data
    descriptors define `__set__` or `__delete__` and win over instance attributes.
    This explains two core behaviours. Methods are functions, which are
    non-data descriptors, so accessing `obj.method` builds a bound method object
    carrying `obj` — that is why `obj.f` differs between instances and why
    `Class.f` is a plain function. `property` is a data descriptor wrapping
    getter/setter/deleter functions, so `obj.x` routes through code: it enables
    computed attributes, lazy computation, and validation on assignment, and it
    shadows instance-dict storage. `classmethod`, `staticmethod`, and the slot
    descriptors behind `__slots__` are descriptors too; frameworks build
    validated fields, ORM columns, and unit-aware quantities on the same hook.

- id: python-errors-elsefinally-01
  answer: |
    `else` runs only when the `try` suite completes without raising — it is
    skipped if any exception propagates out of `try`, and also skipped if `try`
    returns or breaks out (control never reaches it). `finally` always runs on the
    way out of the statement: after normal completion, after an exception is
    handled, and even when `try`/`except` executes `return`, `break`, or
    `continue`. Its block runs after the `return` value/expression is evaluated
    but before the function actually returns, which is why `finally` can observe
    or (with its own `return`) override the pending result, and why it is the
    right place for releases, unlocks, and closings.
    Prefer `else` for the code that depends on the guarded operation succeeding:
    it narrows the `try` scope so a broad `except` cannot accidentally swallow
    errors from your follow-up logic, keeps tracebacks pointing at the real
    failure, and states intent ("do this only if no exception"). Putting it in
    `try` couples unrelated statements to the handler.

- id: python-errors-custom-02
  answer: |
    Define a subclass of `Exception` (or, better, of a project-specific base so
    callers can catch the family with one clause), give it a clear message, and
    store structured context as attributes:

        class AppError(Exception):
            """Base for all application errors."""

        class NotFound(AppError):
            def __init__(self, resource: str, key):
                super().__init__(f"{resource} {key!r} not found")
                self.resource = resource
                self.key = key

    Keep the hierarchy shallow, avoid inventing new exception types where an
    existing builtin fits, and consider `__reduce__`/picklability if exceptions
    cross processes.
    Catch specific types rather than a bare `except:` because a bare clause also
    catches `BaseException` subclasses such as `KeyboardInterrupt` and
    `SystemExit` — Ctrl-C and interpreter shutdown get eaten, the process becomes
    hard to kill, and genuine programming errors (`TypeError`, `NameError`,
    `AttributeError`) are hidden behind misleading recovery paths, producing
    silent corruption and miserable debugging. Bare handlers also defeat
    `raise ... from` diagnostics. Use precise types, or `except Exception` as an
    absolute fallback that logs and re-raises; never use a bare `except:`.

- id: python-errors-raisefrom-03
  answer: |
    `raise NewError(...) from err` performs explicit exception chaining: it sets
    the new exception's `__cause__` to `err` and sets `__suppress_context__` to
    True. The printed traceback therefore shows the original failure followed by
    "The above exception was the direct cause of the following exception:", making
    the causal link an intentional part of the API.
    A plain `raise NewError(...)` inside an `except` block chains implicitly:
    `__context__` is set to the exception being handled and the traceback reads
    "During handling of the above exception, another exception occurred:". That
    says "this happened while handling that", not "that caused this", and the
    original context can be lost if the handler is entered indirectly.
    Related idioms: `raise NewError(...) from None` clears both cause and context
    (`__suppress_context__ = True`) to hide internal details from users, and
    `from` also works with `None` explicitly to silence chaining. Preserve the
    original object rather than re-raising a string so `__cause__`/`__context__`
    and the original traceback survive for logs and bug reports.

- id: python-errors-group-04
  answer: |
    `ExceptionGroup` (Python 3.11, PEP 654-era addition alongside `except*`) is an
    exception that carries a list of sub-exceptions plus a message, modelling
    several failures that happened concurrently. `TaskGroup` raises one when its
    member tasks fail, so structured concurrency never loses errors; anything that
    contains `BaseException` instances must be a `BaseExceptionGroup` instead.
    `except*` is the matching "soft keyword" capture. Instead of matching the
    group as a single object, it partitions the group: each `except*` clause
    catches the sub-exceptions compatible with its type tuple, runs its handler
    for that subset, and any unmatched remainder is re-raised as a new group after
    the handlers finish. Handlers execute top to bottom, and clauses can match
    unions of types.

        try:
            async with asyncio.TaskGroup() as tg:
                ...
        except* TypeError as eg:
            handle_type_errors(eg.exceptions)
        except* (KeyError, ValueError) as eg:
            handle_lookup_errors(eg.exceptions)

    A normal `except` cannot express this: it either matches the whole group or
    nothing, so heterogeneous concurrent failures would force coarse handling or
    loss of detail. Groups also nest, mirror `TaskGroup` nesting, and expose
    `.subgroups`/`.exceptions` for recursive triage; `derive`/`split` helpers exist
    for building and partitioning them.
```
