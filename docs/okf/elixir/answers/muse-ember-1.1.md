- id: elixir-pm-01
  answer: |
    `=` pattern-matches the right-hand value against the left-hand pattern. On
    success it binds the variables in the pattern: `value` would be bound to
    whatever accompanies `:ok`. If the value is `{:error, :notfound}`, the shape
    does not match, so it raises a `MatchError` and no binding is made — it does
    not return the error tuple or fall through.
- id: elixir-pm-02
  answer: |
    Clauses of the same function name and arity are tried top to bottom. The
    first clause whose pattern matches the arguments and whose `when` guard
    returns true runs; later clauses are skipped. This replaces `if`/`case` on
    argument shape and value conditions — dispatch is by pattern and guard,
    with a `FunctionClauseError` if no clause matches.
- id: elixir-pm-03
  answer: |
    A bare `x` on the left of a match always matches and (re)binds `x` to the
    new value, shadowing any previous binding. `^x` instead matches against the
    value `x` was previously bound to: it succeeds only if the incoming value
    equals that existing value (binding nothing new), and fails with a
    `MatchError`/`FunctionClauseError` otherwise.
- id: elixir-pm-04
  answer: |
    No — map patterns are subset patterns. `%{name: n} = user` only requires
    that the `name` key exist; all other keys are ignored and the whole map
    remains available via `user`. This differs from list/tuple patterns, which
    must match the exact size and structure.
- id: elixir-otp-01
  answer: |
    `spawn(fun)` starts a new lightweight process running `fun` and returns its
    pid. `send(dest, msg)` delivers a message copy to a pid's mailbox and
    returns the message. `receive` selectively scans the mailbox in arrival
    order for a message matching one of its patterns/guards; if none matches,
    the process blocks (consuming no CPU) until one arrives or an optional
    `after` timeout fires. Non-matching messages stay queued.
- id: elixir-otp-02
  answer: |
    `handle_call/3` handles synchronous `GenServer.call`s: the caller blocks
    until the callback returns `{:reply, reply, new_state}` (or it defers with
    `{:noreply, state}` and replies later). `handle_cast/2` handles asynchronous
    fire-and-forget `GenServer.cast`s: no reply is expected, so it returns e.g.
    `{:noreply, new_state}` only.
- id: elixir-otp-03
  answer: |
    `handle_info/2` handles every other message reaching the process: plain
    `send/2` messages, monitor `:DOWN` messages, timeouts, ticks, and messages
    from linked processes. Unlike `handle_call`/`handle_cast`, these have no
    caller waiting for a reply and are not part of the `call`/`cast` protocols
    (returning `{:noreply, state}` etc.).
- id: elixir-otp-04
  answer: |
    `:one_for_one` restarts only the crashed child; `:one_for_all` restarts all
    children; `:rest_for_one` restarts the crashed child and every child started
    after it (earlier ones keep running). A child spec is a map describing how
    to start and manage a child: its `:id`, `:start` `{module, fun, args}`, type
    (worker/supervisor), restart behaviour, and shutdown timeout.
- id: elixir-data-01
  answer: |
    Nothing happens to `list`; data is immutable, so `List.delete/2` returns a
    new list `[1, 3]` (sharing structure with the original where possible) and
    the original binding still holds `[1, 2, 3]`. Rebinding via `list = [...]`
    does not mutate the old value — it creates a new binding in scope that
    shadows the old one; the old value becomes unreachable via that name.
- id: elixir-data-02
  answer: |
    Maps: unordered, any term as key, pattern-matchable by subset — the general
    purpose key/value structure. Keyword lists: ordered lists of
    `{atom, value}` pairs allowing duplicate keys — conventional for options
    and DSL-like arguments where order matters. Structs: maps with a fixed,
    compile-time-defined set of fields plus a `__struct__` key — used for
    domain records with known shape, enforced keys, and default values.
- id: elixir-data-03
  answer: |
    `%{map | key: val}` is update syntax: it requires `key` to already exist in
    `map` and raises `KeyError` otherwise. `Map.put(map, key, val)`
    inserts-or-updates: it succeeds whether or not `key` is present.
- id: elixir-data-04
  answer: |
    They navigate nested structures using an access path (a list of keys,
    `Access` functions, etc.): `get_in(data, path)` reads, `put_in(data, path,
    val)` writes, and `update_in(data, path, fun)` transforms the value at a
    path. This avoids hand-nesting calls like `Map.put(m, :a, Map.put(m.a, :b,
    ...))`, which is brittle when intermediate levels are missing and hard to
    read as nesting deepens.
- id: elixir-pipe-01
  answer: |
    `|>` pipes the left-hand value as the first argument of the call on the
    right: `x |> f(a)` is `f(x, a)`, and `x |> f()` is `f(x)`. That is the one
    rule — the piped value always becomes the first argument.
- id: elixir-pipe-02
  answer: |
    `with` flattens sequences of fallible steps that would otherwise nest into
    a pyramid of `case`s. Each step uses `<-` to pattern-match (typically
    `{:ok, value}`); on success it binds and continues, so a chain of
    `{:ok, _}` steps reads as straight-line code without nested indentation.
- id: elixir-pipe-03
  answer: |
    If a value fails to match a `<-` clause, the whole `with` stops immediately
    and that unmatched value becomes the return value of the expression. The
    optional `else` block receives that value via its own pattern clauses, letting
    you transform specific failures (e.g. `{:error, :notfound}`) into a chosen
    result; a value matching no `else` clause raises `WithClauseError`.
- id: elixir-pipe-04
  answer: |
    Piping misleads when the value being threaded is not naturally the first
    argument, when logic needs branching or intermediate conditions between
    steps (comparisons, side effects, conditionals read badly forced into a
    linear chain), or when a step really asserts about its input rather than
    transforming it. Fix by breaking the chain: assign intermediates to named
    variables, use `with`/`if` for the conditional logic, or pass an explicit
    capture like `&fun(arg, &1)`.
- id: elixir-error-01
  answer: |
    Use `{:ok, value}` / `{:error, reason}` tuples for expected, recoverable
    failures that the caller is meant to handle — not-found, invalid input,
    refused operations. Raise exceptions for unexpected programmer errors and
    violated invariants where there is no sane value to return and the caller
    cannot meaningfully recover at that point (see also: let it crash).
- id: elixir-error-02
  answer: |
    Functions ending in `!` raise an exception on failure instead of returning
    an error tuple. `File.read(path)` returns `{:ok, contents}` or
    `{:error, reason}`; `File.read!(path)` returns just the contents and raises
    `File.Error` on failure. The `!` signals "asserting" semantics: use it when
    failure is unacceptable at that point.
- id: elixir-error-03
  answer: |
    `try ... rescue ... catch ... after ... end`: `do` holds the risky code,
    `rescue` catches raised exceptions (Elixir errors become structs such as
    `RuntimeError`), while `catch` catches `throw` and `exit` signals — distinct
    mechanisms from exceptions. `after` runs after the block completes in all
    cases — normal return, rescue, catch, or raise/throw/exit propagating —
    so it is used for cleanup like closing files. It is guaranteed barring the
    process being untrappably killed.
- id: elixir-error-04
  answer: |
    Elixir processes are cheap and isolated, and a Supervisor can restart a
    crashed one to a known-clean state. If an error leaves state inconsistent,
    defensively rescuing it masks bugs and risks continuing in a corrupt state;
    crashing fails fast, contains the failure to that process, and lets the
    supervision tree restore a consistent system.
- id: elixir-enum-01
  answer: |
    `Enum` is eager: it traverses the enumerable immediately and returns a
    concrete collection, doing all the work now. `Stream` is lazy: it builds a
    description of transformations that does no work until a terminal operation
    (enumeration) pulls values through it one at a time.
- id: elixir-enum-02
  answer: |
    1. Early termination from a large or infinite source: Stream is lazy, so e.g. Stream.iterate(...), a huge range, or File.stream!() piped through map/filter and Stream.take(n) only pulls as many source elements as needed to produce n results, and stops. The Enum equivalent would realize the whole enumerable (and intermediate collections) before taking.
    2. Constant-memory processing of sequentially produced data: when data arrives on demand (large file lines, IO streams, chunked/time-based events) or a long chain of transformations would otherwise build many intermediate lists, Stream composes map/filter/etc. lazily so each element flows through the pipeline one at a time without materializing the full collection.
- id: elixir-enum-03
  answer: |
    `Enum.reduce(enumerable, acc, fun)` folds left: it calls `fun.(element,
    acc)` for each element, threading an accumulator through, and returns the
    final accumulator. It is fundamental because most other operations are
    folds in disguise — `map` accumulates a transformed list, `filter`
    accumulates kept elements, `sum` accumulates a total — so they can all be
    expressed in terms of `reduce`.
- id: elixir-enum-04
  answer: |
    `for x <- list` is the generator: iterate `list`, binding each element to
    `x`. `rem(x, 2) == 0` is a filter: only elements passing it are kept.
    `into: %{}` collects results into a map instead of a list. The `do` block
    produces each item as a `{x, x * x}` tuple, which becomes a key/value pair
    in the resulting map — so it builds `%{even_number => its_square}`.
- id: elixir-proto-01
  answer: |
    A protocol defines operations dispatched polymorphically on the type of
    the data passed in. `defprotocol` declares the protocol and its functions;
    `defimpl` provides the implementation of those functions for one specific
    type (e.g. `String.Chars` for `Integer`). Calling the protocol function
    selects the impl matching the argument's type — this is Elixir's answer to
    polymorphism without classes.
- id: elixir-proto-02
  answer: |
    A behaviour is a compile-time contract a module promises to fulfil.
    `@callback` declares a required function with its spec (like a mini
    interface declaration). `@behaviour MyBehaviour` in a module opts into that
    contract, enabling checking. `@impl` annotates a function definition as
    implementing one of those callbacks.
- id: elixir-proto-03
  answer: |
    Protocols dispatch at runtime on the type of a value: the same function
    call behaves differently depending on what data it receives. Behaviours
    impose no dispatch — they are a compile-time contract between modules,
    stating which callbacks an implementing module must provide (typically so
    OTP or a library can invoke them uniformly). Protocols are about data;
    behaviours are about module shape.
- id: elixir-proto-04
  answer: |
    `@impl true` (valid when exactly one `@behaviour` is declared) or
    `@impl MyBehaviour` tells the compiler "this function implements that
    callback," so typos in the name/arity, callbacks that don't exist, and
    missing callbacks produce compile warnings instead of silent failures at
    runtime. It also documents intent for readers.
- id: elixir-conc-01
  answer: |
    The BEAM runs many lightweight, preemptively scheduled processes, each with
    its own heap and mailbox, communicating only by message passing. Processes
    share no mutable memory — passing data copies it — so there are no data
    races or locks to reason about, and one process crashing cannot corrupt
    another's state. Scale comes from cheap process creation/scheduling rather
    than threads over shared memory.
- id: elixir-conc-02
  answer: |
    `Task.async(fun)` spawns the function in a linked task process and returns
    a `%Task{}` handle; `Task.await(task)` blocks (up to a `:timeout`, default
    5000ms) and returns the function's result. Because the task is linked to
    the caller, if the task raises, the caller exits too unless trapping exits
    — so `async` is typically used inside a supervisor or with `async_stream`;
    an await timeout exits the caller as well.
- id: elixir-conc-03
  answer: |
    An `Agent` is a thin wrapper around a single process holding mutable-by-
    rebinding state, accessed via function callbacks: `Agent.get`,
    `Agent.update`, `Agent.cast` with an anonymous function. It differs from a
    `GenServer` in that there are no named callbacks or call/cast/info
    protocol to implement — ideal for simple shared state, but less suitable
    when you need custom message handling, supervision-aware hooks, or logic
    beyond applying an anonymous function to state.
- id: elixir-conc-04
  answer: |
    ETS (Erlang Term Storage) is an in-memory table owned by one process but
    directly readable/writable by others by name/tid, bypassing the owner.
    Use it instead of a GenServer/Agent when many processes need shared,
    read-heavy data (caches, counters, registries) without funnelling every
    access through a single process's mailbox, which would serialise and
    bottleneck. Trade-off: the table vanishes if its owner dies.
