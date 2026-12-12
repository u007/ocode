# elixir — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: elixir-pm-01
  answer: |
    `=` matches the left-hand pattern against the right-hand value; it does not
    assign. If the left side contains unbound variables they become bound to the
    matching parts, otherwise every part must be equal. So
    `{:ok, value} = fetch()` only succeeds when `fetch()` returns a 2-tuple whose
    first element is `:ok`, and `value` is bound to the second element.
    If the right side is `{:error, :notfound}`, the pattern does not match and
    Elixir raises `MatchError` (an exception), which normally kills the calling
    process unless it is wrapped in `try/rescue MatchError` or handled with
    `case`/`with` instead of `=`.

- id: elixir-pm-02
  answer: |
    You define several clauses with the same function name/arity, each with a
    different pattern in the head, and optionally a `when` guard:

        def len([]), do: 0
        def len([h | t]), do: 1 + len(t)
        def len(x) when is_binary(x), do: byte_size(x)

    At call time Elixir walks the clauses top to bottom and picks the FIRST one
    whose argument pattern matches AND whose guard (if any) evaluates to `true`.
    This replaces `if`/`cond` chains: pattern matching handles shape, guards
    restrict which values are allowed (only comparison/arithmetic/`is_*` style
    expressions — no arbitrary calls). If no clause matches, the call raises
    `FunctionClauseError`. Order matters, and guard failures just skip to the
    next clause rather than raising.

- id: elixir-pm-03
  answer: |
    `^x` is the pin operator. It does NOT bind a variable; it requires the value
    being matched to be equal to the already-bound `x`, failing with `MatchError`
    otherwise. A bare `x` on the left of a match is a binding: it always succeeds
    and (re)binds `x` to the matched value. Pins work in `=`, function heads,
    `case`/`cond` clauses, `receive`, `for`, and `with`:

        x = 5
        ^x = y      # fails unless y == 5, y is bound to that value
        x = y       # always succeeds, rebinds x

- id: elixir-pm-04
  answer: |
    Maps (and keyword lists) match partially: `%{name: n} = user` only requires
    that `user` contain key `:name` — extra keys are allowed and ignored. You can
    also match nested structures with `%{user: %{id: id}}`. Tuples and lists are
    exact: the arity/length must match and every element must match in order, so
    `{1, 2, 3}` does not match `{1, 2}`. There is no direct "exact map" pattern;
    if you need to force exactness you compare sizes or keys explicitly.

- id: elixir-otp-01
  answer: |
    `spawn(fun)` (or `spawn(Mod, :fun, args)`) starts a new lightweight process
    that runs the function and returns its pid; the parent does not wait.
    `send(pid, msg)` asynchronously puts a message into the target's mailbox and
    returns `:ok` immediately; it never blocks and there is no reply. `receive`
    inspects the calling process's mailbox: it scans messages in arrival order
    and runs the first matching clause, binding variables, then discards that
    message. Messages that did not match stay in the mailbox for later `receive`
    calls. If no message matches, `receive` BLOCKS (the process is suspended) and
    waits forever; with `receive do ... after 1000 -> ... end` it instead returns
    after the timeout. A clause-less `receive do ... end` matches any message.
    This is the raw OTP-style message passing underneath GenServer/Task.

- id: elixir-otp-02
  answer: |
    `handle_call/3` is for synchronous requests: the caller used `GenServer.call`
    and blocks until a reply arrives (default timeout 5000 ms, else `:exit`ed).
    It receives `(request, from_pid, state)` and must return
    `{:reply, term, new_state}` or `{:noreply, new_state}`, optionally with a
    timeout: `{:reply, term, new_state, timeout}`. It can reply later with
    `GenServer.reply(from, term)` if it stored the `from` tuple.
    `handle_cast/2` is for asynchronous "fire and forget" messages sent with
    `GenServer.cast`, which returns `:ok` immediately. It receives
    `(request, state)` and must return `{:noreply, new_state}` (or with a
    timeout). It never replies, and a cast can be silently lost if the server
    crashes — so use casts for notifications and calls when you need a result.

- id: elixir-otp-03
  answer: |
    `handle_info/2` handles ANY message that is not a `GenServer.call` or
    `GenServer.cast` request: messages sent directly with `send/2`,
    `Process.send_after`/timer `:timeout` messages, `:EXIT` signals from linked
    processes, port/IO messages, and `:gen_call`-like system messages. The
    signature is `handle_info(msg, state)` returning `{:noreply, new_state}` (or
    with a timeout). Unlike casts, these messages arrive "raw" with no request
    wrapper, and the server controls whether to link/monitor/trap exits.
    `handle_continue/2` is a special variant that runs right after
    `init/1` returns, for expensive startup work without blocking the caller.

- id: elixir-otp-04
  answer: |
    Strategies:
    - `:one_for_one` — if one child terminates, only that child is restarted.
    - `:rest_for_one` — restart the crashed child AND all children started after
      it (those may depend on it).
    - `:one_for_all` — if any child terminates, all children are terminated and
      restarted.
    (There is also the `:simple_one_for_one` module for dynamic child sets, and
    intensity/max_restarts/max_seconds throttling.)
    A child spec is the map describing how to start and restart one child:
    `%{id: :name, start: {Mod, :start_link, [args]}, restart: :permanent |
    :temporary | :transient, shutdown: 5000 | :brutal_kill | {:shutdown, term},
    type: :worker | :supervisor, modules: [Mod]}`. `id` identifies the child,
    `start` must return `{ :ok, pid }` (hence `start_link`), `restart` decides
    whether a crash triggers a restart, `shutdown` sets the graceful shutdown
    window.

- id: elixir-data-01
  answer: |
    Nothing happens to `list`: data is immutable, so `List.delete/2` returns a
    NEW list `[1, 3]` and leaves `list` bound to `[1, 2, 3]`. Elixir uses
    structural sharing (copy-on-write in the BEAM), so the new list shares most
    of its cells with the old one and the operation is cheap. Rebinding a
    variable (`list = List.delete(list, 2)`) does not mutate anything; it just
    associates the name with the new value in the current environment. Variables
    are single-assignment bindings, not mutable slots, which is why you must
    capture the return value.

- id: elixir-data-02
  answer: |
    - Maps (`%{key: value}`): unordered (term-ordered), arbitrary keys, fast hash
      lookup, no duplicate keys. Use for records/attributes and generic
      key-value data.
    - Keyword lists (`[key: value]`): ordered, duplicate keys allowed, atom keys,
      written without quotes, accessed with `Keyword`/`get_in`. Use for options
      lists where order and duplicates matter.
    - Structs (`%MyStruct{}`): maps with a `__struct__` field naming the module,
      compile-time-known fields, default values, `@enforce_keys`, and pattern
      matching with `MyStruct`. Use for typed records/domain objects so the
      compiler can catch unknown fields and missing required keys.
    Rule of thumb: structs for domain types, maps for loose records, keyword
    lists for options.

- id: elixir-data-03
  answer: |
    `%{map | key: val}` updates ONLY an existing key: if `key` is missing it
    raises `KeyError` (on a struct, an unknown field is a compile error). It is
    therefore a "this key must already exist" operation. `Map.put(map, key, val)`
    inserts the key if missing or overwrites it if present, so it is the safe
    choice when the key may not exist. Both return a NEW map; neither mutates the
    original. Pick `|` for the safety of requiring the key, `Map.put/3` when you
    want upsert semantics.

- id: elixir-data-04
  answer: |
    They work along an access path (list of keys) instead of you hand-rebuilding
    each layer: `get_in(data, [:user, :address, :city])` returns the value or
    `nil` if any key in the path is missing; `put_in(data, [:user, :city], c)`
    and `update_in(data, [:user, :count], &(&1 + 1))` return a NEW whole
    structure with only that path changed while the untouched parts are shared.
    This replaces nested expressions like `%{user | address: %{user.address |
    city: c}}`, keeps updates readable and DRY, and makes "path missing" an
    explicit case (get_in -> nil; put_in/update_in raise on a missing path key —
    they do NOT create intermediate maps).

- id: elixir-pipe-01
  answer: |
    `|>` passes the value on its left as the FIRST argument of the call on its
    right: `x |> f(y)` is exactly `f(x, y)`. The rule is that the piped value
    always goes into the first argument position; if the function needs the value
    in a later position, piping does not work and you should bind it to a named
    variable or use `then/2` (`x |> then(fn v -> g(a, v) end)`). Also do not pipe
    a single-argument call (`x |> f()` is just `f(x)`) or where the value is not
    the first argument — those reads are noise, not clarity.

- id: elixir-pipe-02
  answer: |
    `with` solves "nested case / pyramidal" code: it chains several steps that
    each may fail, short-circuiting on the first failure while keeping the happy
    path flat. Each clause is `pattern <- expr`, e.g.

        with {:ok, user} <- fetch_user(id),
             {:ok, order} <- fetch_order(user.id) do
          {:ok, summarize(order)}
        end

    A `{:ok, v}` result matches `{:ok, v}` and binds `v`; a `{:error, r}` (or
    anything that fails the pattern) stops the `with` and that value is returned
    AS-IS as the result of the whole expression — no `else` is needed just to
    pass an error through. The block only runs if every clause matched.

- id: elixir-pipe-03
  answer: |
    The first value that fails to match a `<-` pattern ends the `with`
    immediately and that exact value becomes the result of the expression (so
    with no `else`, an `{:error, r}` from any step flows straight out).
    The optional `else` block exists only to transform or handle those
    non-matching values: its clauses are tried against the failing value (which
    can be a tuple, an atom, `nil`/`false`, etc.) and the matched clause's value
    becomes the result. If an `else` is present and NO clause matches the
    failing value, Elixir raises `WithClauseError` — notably NOT a `MatchError`.

- id: elixir-pipe-04
  answer: |
    Two common bad cases. (1) Single-argument call: `result |> String.trim()`
    adds nothing over `String.trim(result)` — drop the pipe. (2) Value not in
    first position, e.g. `:crypto.hash(:sha256, data)` — piping `data` cannot
    reach the second argument, so `data |> :crypto.hash(:sha256)` would be wrong
    (it would hash the atom). The standard fix is `then/2` to place the piped
    value anywhere:

        data |> then(&:crypto.hash(:sha256, &1))

    or bind to a named variable and call the function directly. A comprehension
    or deeply nested call is not the right answer to this problem.

- id: elixir-error-01
  answer: |
    Use tagged tuples for EXPECTED, recoverable failures that the caller should
    be able to handle in normal flow — invalid input, "not found", a bad
    credential, a parse error. They compose with `with`/`case` and let the
    caller decide. Reserve raising for UNEXPECTED conditions that indicate a bug
    or an unrecoverable state: programmer error (bad argument type, unknown
    struct field), or a situation where continuing would be worse than stopping
    and letting a supervisor restart the process ("let it crash"). Rule of thumb:
    if a caller could reasonably do something about it, return `{:error, reason}`;
    if it should never happen, raise.

- id: elixir-error-02
  answer: |
    The `!` suffix marks a function that RAISES on error instead of returning an
    error tuple, and returns the "success" value directly on success. So
    `File.read(path)` returns `{:ok, data}` or `{:error, reason}`, while
    `File.read!(path)` returns the binary or raises (e.g.
    `File.Error`/`ArgumentError`). Use the bang version when you deliberately
    want the failure to propagate and crash (top-level scripts, startup, tests,
    or code paths where an error is truly unexpected); use the non-bang version
    when the caller must handle failure. The convention also applies to
    `String.to_integer/1` vs `Integer.parse/1`-style naming across Elixir/Erlang
    libraries.

- id: elixir-error-03
  answer: |
    `try` wraps a block; `rescue` catches exceptions raised inside it, matching
    the exception MODULE (and optionally binding the struct):

        try do
          risky()
        rescue
          ArgumentError -> :bad_arg
          e in File.Error -> {:file, e.reason}
        catch
          :throw, val -> {:thrown, val}
          :exit, reason -> {:exited, reason}
        after
          cleanup()
        end

    `rescue` only handles exceptions (structs); `catch` handles `throw/1`
    values, `exit/1` reasons, and `error` — the older/other control channels.
    `after` runs after the try block finishes, whether it completed normally or
    unwound via an exception/throw/exit — it is the place for cleanup like
    closing files or ports. Caveat: if the process is killed abruptly (an exit
    signal) or the VM halts, `after` is not guaranteed to run.

- id: elixir-error-04
  answer: |
    "Let it crash" means: don't sprinkle defensive `try/rescue` around every
    operation; when something goes wrong in a way you cannot handle locally,
    crash the process immediately and let a SUPERVISOR restart it. Rationale:
    processes are cheap and isolated, so a crash is a clean, observable event
    with a stacktrace, not silent corruption. Defensive code tends to hide bugs,
    continue in an inconsistent state, and produce weird downstream behavior.
    With supervision trees, restart strategies (:one_for_one etc.) and transient
    workers, an erroneous process is killed and replaced quickly, the rest of the
    system keeps running, and failures are localized and measurable. Crashing
    early also makes the error visible in logs instead of swallowed.

- id: elixir-enum-01
  answer: |
    `Enum` functions are EAGER: they immediately traverse the whole enumerable
    and produce a concrete collection (list/map/etc.), e.g.
    `Enum.map/2` builds the full result list in memory. `Stream` functions are
    LAZY: they build a stream that performs NO work until it is reduced or
    enumerated (by `Enum`, `for`, or `Stream.run`), and they compose —
    `Stream.map(...) |> Stream.filter(...) |> Enum.take(5)` only pulls the five
    elements it needs. Streams can wrap infinite or external sources
    (`Stream.iterate`, `Stream.repeatedly`, file/IO streams) that `Enum` cannot
    handle.

- id: elixir-enum-02
  answer: |
    1. Infinite or very large sources: `Stream.iterate(1, &(&1 + 1)) |>
       Enum.filter(&rem(&1, 3) == 0) |> Enum.take(10)` works, while `Enum` on an
       infinite list would never finish / would blow memory.
    2. Avoiding intermediate collections and doing work only until you have
       enough: `Stream.filter(big_stream, &pred/1) |> Stream.map(&transform/1) |>
       Enum.take(n)` fuses the pipeline so you never build the full intermediate
       lists; also good for external data (reading a huge file line by line,
       paging an API) where you want lazy, chunked processing.

- id: elixir-enum-03
  answer: |
    `Enum.reduce(enumerable, acc, fun)` walks the enumerable once, calling
    `fun.(acc, element)` for each item and threading the accumulator through,
    returning the final accumulator. It is the fundamental building block because
    almost every other enumeration can be expressed as a reduce: `map` reduces a
    list of mapped values, `filter` reduces a list of elements passing the
    predicate check, `sum` reduces with `+`, `all?`/`any?` reduce with a boolean
    short-circuit, and even `Enum.flat_map` or `Enum.group_by` are reduces with
    more elaborate accumulators. Because `reduce` is a single fold over the data
    with one accumulator, it captures the common "traverse and combine" pattern
    once, and the rest are specializations — which is why `Enum` modules are
    thin and why a custom structure only needs a reduce-style traversal to get
    the whole `Enumerable` API.

- id: elixir-enum-04
  answer: |
    - `for` — the comprehension keyword.
    - `x <- list` — the generator: binds `x` to each element of `list`
      (multiple generators produce the cartesian product).
    - `rem(x, 2) == 0` — a filter: only values for which this is truthy are kept.
    - `into: %{}` — the target collection: results are merged into a map instead
      of the default list (can be any `Enumerable` target such as a MapSet or a
      list).
    - `do: {x, x * x}` — the expression evaluated for each surviving value,
      producing each entry.
    So this builds a map of `{even_number => square}` for the even numbers in
    `list`. Note that with `into: %{}` duplicate keys are merged (later entries
    overwrite earlier ones), and `into:` is also what lets a comprehension
    accumulate into a struct or use `:uniq`.

- id: elixir-proto-01
  answer: |
    A protocol is a set of shared function names whose implementation is chosen
    at runtime based on the TYPE of the first argument (its module, or its
    struct). `defprotocol` declares the protocol and its functions, and collects
    the implementations registered for it. `defimpl ProtocolName, for: SomeType`
    provides the concrete clause for one type, e.g.
    `defimpl Inspect.Opts, for: Integer`. This gives polymorphism WITHOUT
    modifying the data: you can implement a protocol for a third-party struct
    you do not own (as long as the module is loaded at compile time of the impl).
    Dispatch is on the data's type rather than on a method in the object, which
    is "ad hoc"/open recursion polymorphism — different from OOP where the type
    must declare the method.

- id: elixir-proto-02
  answer: |
    A behaviour is a CONTRACT: a module declares callbacks that other modules
    agree to implement.
    - `@callback name(types)` inside a behaviour module declares a callback and
      its spec (`@spec` is optional but conventional).
    - `@behaviour MyBehaviour` in your module registers it as an implementer, so
      the compiler can check your functions against the declared callbacks.
    - `@impl true` (or `@impl MyBehaviour` when several behaviours share the
      callback name) marks a function in your module as implementing a callback:
      the compiler then warns about unknown/missing/mismatched callbacks,
      helps refactoring, and lets `@doc` be inherited.
    Typical use: `@callback gen_server_init(...)`, or library behaviours like
    `Jason.Encoder`, `Plug`, `Ecto.Changeset`-style APIs.

- id: elixir-proto-03
  answer: |
    They point in opposite directions. A PROTOCOL dispatches on the type of the
    DATA you receive, and is implemented per data type — you can add new
    implementations for types you did not write (open recursion / ad hoc
    polymorphism), and callers do not need to know the concrete type. A BEHAVIOUR
    is a required interface for a MODULE you write: the behaviour declares
    callbacks and your module opts in with `@behaviour`, so the compiler checks
    conformance; it cannot be retrofitted onto a module you do not control, and
    the caller must know the module. In short: protocols = polymorphism over
    types (extensible from the outside), behaviours = contracts for modules
    (enforced from the inside).

- id: elixir-proto-04
  answer: |
    `@impl true` tells the compiler "this function implements a callback from a
    behaviour". The compiler then verifies the function actually corresponds to a
    declared callback and that its arity/shape matches, emitting warnings for
    missing callbacks or functions that no longer correspond — so renames,
    signature changes, and removed callbacks in the behaviour are caught at
    compile time instead of failing at runtime. It also enables documentation
    inheritance from the behaviour's `@doc`. Use `@impl MyBehaviour` instead of
    `@impl true` when your module implements more than one behaviour and two
    behaviours define a callback with the same name, so the annotation is
    unambiguous.

- id: elixir-conc-01
  answer: |
    The BEAM runs many lightweight user-space processes (thousands to millions)
    inside one OS process, scheduled by BEAM schedulers (roughly one per core)
    with preemptive scheduling based on reduction counts. Each process has its
    OWN heap and cannot touch another's memory; they communicate only by
    asynchronous message passing (`send`/`receive`), with no shared mutable
    state. Why it matters: (1) no data races or locks on shared data — messages
    are copied/owned, so there is no torn state; (2) fault isolation — a crashing
    process cannot corrupt others, and supervision restarts it; (3) garbage
    collection is per-process, so there is no global stop-the-world pause;
    (4) cheap processes make "one process per task/connection" a natural design
    that scales across cores. The trade-off is that state must be owned by
    exactly one process (GenServer/Agent/ETS) and shared only deliberately.

- id: elixir-conc-02
  answer: |
    `Task.async(fun)` spawns a linked process running `fun` and immediately
    returns a `Task` struct holding the pid and a reference; the work runs
    concurrently while the caller continues. `Task.await(task, timeout)` then
    blocks the caller until the result `{ref, value}` arrives and returns the
    value; default timeout is 5000 ms, `:infinity` disables it. If the task
    raises, the failure propagates: because `Task.async` links to the caller, a
    crash sends an exit signal that normally brings down the caller too, and
    `Task.await` on an already-failed task exits with that reason (use
    `Task.yield/2` or `Task.Supervisor.async_nolink` + `Task.shutdown/2` for
    non-linked, controllable behavior). If the timeout elapses first, `Task.await`
    exits with reason `:timeout`. For many parallel jobs prefer
    `Task.async_stream(collection, fun, max_concurrency: n)`, which handles
    linking, ordering, and failures for you.

- id: elixir-conc-03
  answer: |
    An `Agent` is a process that wraps simple state and gives synchronous
    get/update access: `Agent.start/Agent.start_link` with an initial state
    function, then `Agent.get(agent, fn state -> ... end)`,
    `Agent.update(agent, fn state -> ... end)`, and `Agent.get_and_update/3`.
    It is a thin wrapper over `GenServer` (it implements the callbacks for you),
    but it exposes NO custom message protocol: you cannot send arbitrary messages,
    handle casts/info, or do asynchronous work inside the state transitions.
    Use an Agent when state is just data that callers read or transform
    synchronously; use a full GenServer when you need custom messages, async
    replies (`cast`), timers, linking/monitoring, or control over initialization
    and termination.

- id: elixir-conc-04
  answer: |
    ETS (Erlang Term Storage) is an in-memory key-value table shared across all
    processes in a node, accessed directly with `:ets.new/2,3`, `:ets.insert/2`,
    `:ets.lookup/2`, `:ets.match_object/2`, etc. A table is owned by the process
    that creates it (it dies with the owner unless you use a named table with
    inheritance/heirs), and can be public or private, with configurable read/write
    concurrency and type (`:set`, `:bag`, `:ordered_set`).
    Use ETS when you have large or read-heavy shared data that many processes
    access frequently and you want to avoid message-passing round trips through a
    single owner process (caches, lookups, counters, indices). Use a
    GenServer/Agent instead when the state is small, needs controlled/serialized
    access with business logic, or should have a simple owner-based lifecycle and
    safety guarantees — ETS has no built-in consistency or access control, so
    concurrent writes and cleanup are on you.
```
