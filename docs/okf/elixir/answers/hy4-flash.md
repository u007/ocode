- id: elixir-pm-01
  answer: |-
    `=` is the match operator: Elixir evaluates the right side and tries to match it against the pattern on the left. `{:ok, value} = fetch()` requires the result to be a 2-tuple whose first element is the atom `:ok`; if `value` is unbound it binds to the second element, and if `value` is already bound as a bare variable it is rebound. The whole expression returns the matched term. If `fetch()` returns `{:error, :notfound}`, the pattern does not match and Elixir raises `MatchError` (crashing the process unless handled). Use `case` or `with` when both outcomes are expected.
- id: elixir-pm-02
  answer: |-
    You define several clauses of the same function, each with its own pattern and optional `when` guard. At call time Elixir tries clauses top-to-bottom and runs the first clause whose pattern matches all arguments AND whose guard evaluates truthy. Guards permit only a restricted set of pure expressions (comparisons, arithmetic, `is_*` predicates, `in`, boolean operators) — not arbitrary function calls. If no clause matches, `FunctionClauseError` is raised. Example:
    ```
    def describe(:ok, value) when is_binary(value), do: value
    def describe(:error, reason), do: {:failed, reason}
    def describe(_, _), do: :unknown
    ```
    This replaces `if`/`cond`/nested `case` with declarative dispatch by shape and type.
- id: elixir-pm-03
  answer: |-
    `^x` (pin operator) matches the value `x` already holds instead of rebinding it. A bare `x` on the left of `=` binds (or rebinds) `x` to whatever is on the right, so `x = 1; {x, 2} = {3, 2}` succeeds and leaves `x == 3`. With `x = 1`, `{^x, 2} = {3, 2}` raises `MatchError` because it insists the first element equal the existing `1`. Pinning an unbound variable is a compile error; use `^` when you want to test a variable's current value inside a pattern (common in `case` and function heads).
- id: elixir-pm-04
  answer: |-
    Map patterns match a subset of keys, not the whole map. `%{name: n} = user` succeeds for any map containing the atom key `:name`, binds `n` to its value, and ignores all other keys; it fails only if `:name` is absent. Tuple and list patterns are structural and exact: `{a, b}` matches only a 2-tuple, `[a, b]` only a 2-element list, though `[head | tail]` splits a nonempty list of any length. You can also pin dynamic keys in maps: `%{^key => val} = map`.
- id: elixir-otp-01
  answer: |-
    `spawn(fn -> ... end)` creates a new, isolated BEAM process (returns its pid) with its own heap, stack, and mailbox. `send(pid, msg)` asynchronously places `msg` into that process's mailbox and returns `msg` immediately. `receive do pattern -> ... end` suspends the process until a message in its mailbox matches one of the clauses (in order), then consumes and processes the first match; non-matching messages stay in the mailbox (selective receive). If no message ever matches, `receive` blocks forever unless an `after timeout_ms, do: ...` clause is present, in which case it runs the timeout branch after that many milliseconds (`after 0` means "check now, then give up").
- id: elixir-otp-02
  answer: |-
    `handle_call(request, from, state)` serves a synchronous `GenServer.call`: `from` is `{pid, tag}` for replying via `GenServer.reply` or in the return value, and the caller blocks until the reply. It returns `{:reply, reply, new_state}` (or `{:reply, reply, new_state, timeout}` / `{:stop, reason, reply, new_state}`). `handle_cast(request, state)` serves a fire-and-forget `GenServer.cast`: there is no `from`, the caller does not wait, and it returns `{:noreply, new_state}` (or `{:noreply, new_state, timeout}` / `{:stop, reason, new_state}`). Both callbacks execute sequentially inside the GenServer process, so casts are still processed in mailbox order behind other messages.
- id: elixir-otp-03
  answer: |-
    `handle_info(message, state)` handles all messages that did not arrive through `GenServer.call` or `GenServer.cast`: raw `send(pid, msg)` messages, `Process.send_after` timer ticks, `:DOWN` monitor messages, `:EXIT` messages when `Process.flag(:trap_exit, true)`, and other OTP/runtime messages. It returns `{:noreply, new_state}` or `{:stop, reason, new_state}` (with optional timeout). `call` and `cast` wrap requests in a special internal envelope carrying the `from` reference, so they always reach `handle_call`/`handle_cast` — `handle_info` is the escape hatch for everything else.
- id: elixir-otp-04
  answer: |-
    The three main supervisor restart strategies:
    - `:one_for_one` — restart only the child that crashed.
    - `:one_for_all` — terminate and restart every child when any child crashes.
    - `:rest_for_one` — terminate and restart the crashed child plus all children started after it, in child-spec order.
    (Elixir also had `:simple_one_for_one` for dynamically started identical children; it is deprecated in favor of `DynamicSupervisor`.)
    A child spec is the map (or the spec returned by a module's `child_spec/1`, e.g. from `use GenServer`) that tells the supervisor how to manage a child: `:id`, `:start` (module, function, args MFA), `:restart` (`:permanent`, `:transient`, `:temporary`), `:shutdown`, `:type` (`:worker` or `:supervisor`), and `:modules`. Supervisors also enforce restart intensity (`max_restarts` within `max_seconds`); exceeding it makes the supervisor itself terminate.
- id: elixir-data-01
  answer: |-
    `list` stays `[1, 2, 3]`. `List.delete(list, 2)` returns a new list `[1, 3]` (sharing the unchanged parts internally) and does not mutate the original; if you discard the return value, nothing changes. Rebinding (`list = List.delete(list, 2)`) does not alter the data in memory — the name `list` now points at the new term, while the old term remains until no references to it exist and the garbage collector reclaims it.
- id: elixir-data-02
  answer: |-
    - Maps: associative key-value data with arbitrary term keys (`%{a: 1}` for atom keys, `%{key => val}` otherwise), key lookup by pattern matching, good for dynamic or unknown key sets.
    - Keyword lists: a plain list of `{atom, value}` pairs (`[a: 1, b: 2]`), ordered, allows duplicate keys, linear lookup; conventional for function options (`opts`) and small ordered config lists.
    - Structs: maps with a fixed, compile-time-known set of atom keys plus a `__struct__` field defined by `defstruct`; map syntax works, but unknown keys are rejected (compile warnings for literal syntax, `KeyError` at runtime), making them the right choice for well-defined domain records and data contracts.
    Use maps for flexible/dynamic data, keyword lists for options and small ordered pairs, structs for typed domain models.
- id: elixir-data-03
  answer: |-
    `%{map | key: val}` requires `key` to already be present in `map`; if it is missing it raises `KeyError`. It is an update of existing keys, also used to update structs (where the key set is fixed). `Map.put(map, key, val)` both updates an existing key and adds the key if absent. Use `Map.put_new/3` when you only want to add a key if it does not exist.
- id: elixir-data-04
  answer: |-
    They work through the `Access` behaviour to navigate nested structures with a path (a list of keys, indices such as `Enum.at(2)`, or functions):
    - `get_in(data, [:user, :address, :city])` reads a nested value, returning `nil` if a key is missing (`fetch_in` returns `{:ok, v}` / `{:error, path}`).
    - `put_in(data, [:user, :address, :city], "Paris")` writes a nested value, creating missing map keys along the way.
    - `update_in(data, [:user, :count], &(&1 + 1))` applies a function to the nested value and stores the result.
    They replace hand-written nested `Map.get`/`Map.put` or `%{m | a: %{ m.a | b: ... }}` chains, which are verbose, hard to read, and break when an intermediate key is missing. They also compose with keyword lists, tuples, and structs.
- id: elixir-pipe-01
  answer: |-
    `x |> f(a, b)` is a compile-time rewrite to `f(x, a, b)`: it inserts the left-hand value as the first argument of the call on the right (`x |> f` becomes `f(x)`). The one rule: the piped value is always passed as the FIRST argument, never the last, so functions designed for pipelines put their main data argument first. For anonymous functions you must call `x |> fun.()` (or capture) because `fun()` would be a named call.
- id: elixir-pipe-02
  answer: |-
    `with` solves nested `case`/error-handling pyramids on the "happy path" by chaining pattern matches in one flat expression. Each `<-` evaluates its right side and matches it against its left pattern; on a match it binds variables and continues to the next step, and when all steps succeed it runs the `do:` block. A typical chain of `{:ok, _}` results:
    ```
    with {:ok, user} <- fetch_user(id),
         {:ok, org} <- fetch_org(user.org_id),
         :ok <- authorize(user, org) do
      {:ok, org}
    else
      {:error, reason} -> {:error, reason}
    end
    ```
    Plain `=` matches inside `with` also work but do not short-circuit; they raise `MatchError` on mismatch.
- id: elixir-pipe-03
  answer: |-
    If a `<-` clause's pattern fails to match, `with` short-circuits immediately: remaining clauses and the `do:` body are skipped, and the unmatched right-hand value becomes the return value of `with`. The optional `else` block receives that failed value so you can translate or handle specific failure shapes (for example turning `{:error, :notfound}` into `:missing`, or passing through other errors). If there is no `else`, the failed value is returned as-is; if there is an `else` but no clause in it matches, `WithClauseError` is raised. `else` requires at least one `<-` in the `with`.
- id: elixir-pipe-04
  answer: |-
    Piping reads badly when the value must become a non-first argument or when control flow/error handling is needed. Example: `result |> Logger.info("done")` is wrong because `Logger.info/1` expects the message first, and `foo(prefix, value)` cannot be written as `value |> foo(prefix)` without changing `foo`'s argument order. Fix by calling the function directly (`Logger.info("result: #{inspect(result)}")`), by using `then/2` (`result |> then(&foo(prefix, &1))`), or by introducing a named intermediate variable. Likewise, do not force a pipeline through `case`, `if`, or multi-step `{:ok, _}` error handling — use a `case` or `with` expression instead. Very long pipelines that mutate the "shape" of data invisibly are clearer split into a few named steps.
- id: elixir-error-01
  answer: |-
    Use tagged tuples such as `{:ok, value}` / `{:error, reason}` for expected, recoverable failures that are part of normal control flow — invalid user input, missing record, network or file error — so callers can pattern-match, inspect the reason, and handle or propagate it explicitly via `case`/`with`. Raise exceptions for unexpected or exceptional conditions: violated invariants, programmer bugs, impossible states, or bad arguments that break a function's contract, where failing fast and letting the supervisor restart the process is the right response. Tagged tuples are ordinary values (explicit in typespecs, cheap, composable); exceptions carry a stacktrace and unwind to the nearest `try/rescue` or kill the process.
- id: elixir-error-02
  answer: |-
    A trailing `!` signals a "bang" variant that raises an exception on failure instead of returning an error tuple. For example, `File.read/1` returns `{:ok, contents}` or `{:error, reason}`, while `File.read!/1` returns `contents` directly and raises `File.Error` on failure; similarly `Map.fetch!/2` raises `KeyError`. The convention lets callers choose: use the non-bang version when you need to handle failure, and the bang version in scripts, pipelines, tests, or when a failure should abort and crash the process.
- id: elixir-error-03
  answer: |-
    `try do ... rescue ErrorType => e ... else value ... after ... end` isolates exception handling. `rescue` catches raised exceptions (including Erlang errors turned into exceptions) and matches by exception type, e.g. `rescue e in RuntimeError`. `catch` is lower-level: it catches `throw` values (`catch :throw, value`), raw exits (`catch :exit, reason`, from `exit/1`), and raw errors (`catch :error, reason`); `throw/1` is typically used for non-local control flow and often paired with `try ... else` to handle the successful value. `after` runs cleanup unconditionally — whether the body succeeded, raised, threw, or called `exit/1` — as long as the process itself is not killed abruptly (e.g. `Process.kill(pid, :kill)`) or the VM terminates; its return value is discarded.
- id: elixir-error-04
  answer: |-
    "Let it crash" means do not defensively rescue every possible failure; let a process die with a clear reason and let its supervisor restart it into a known-good initial state. BEAM processes are cheap and isolated with no shared mutable memory, so a crash cannot corrupt other processes, and supervision trees encode recovery policy (restart strategies and intensity limits) in one place. Defensive rescues multiply error paths, hide bugs, duplicate recovery logic, and leave corrupted state in place. Failing fast also surfaces defects early in development. This applies to unexpected faults, not to ignoring expected domain failures such as invalid input or a missing resource — those should still be handled explicitly with tagged tuples.
- id: elixir-enum-01
  answer: |-
    `Enum` is eager: each function traverses the enumerable immediately and returns a concrete result (a list, map, number, etc.), allocating intermediate collections when functions are chained. `Stream` is lazy: functions build a composable `Stream` data structure describing the transformations without executing them; work happens only when the stream is consumed by an `Enum` function (or `Stream.run/1`), processing elements on demand with no intermediate lists.
- id: elixir-enum-02
  answer: |-
    1. Infinite or huge sources: `Stream.iterate`, `Stream.cycle`, `Stream.repeatedly`, or `File.stream!` on a large file — e.g. `File.stream!("log.txt") |> Stream.filter(&...) |> Enum.take(10)` reads only as far as needed instead of loading everything into memory.
    2. Multi-step transformations over large enumerables where you want to avoid allocating intermediate collections and/or stop early: `1..10_000_000 |> Stream.map(&...) |> Stream.filter(&...) |> Enum.sum()` fuses the steps lazily, and `Enum.take(stream, 5)` short-circuits after five elements rather than computing the entire input.
- id: elixir-enum-03
  answer: |-
    `Enum.reduce/3` folds over an enumerable with an accumulator: starting from `acc`, it calls `fun.(element, acc)` for each element and uses the return value as the new accumulator, returning the final accumulator (`Enum.reduce/2` takes the first element as the initial accumulator). It is the fundamental traversal because `map`, `filter`, `sum`, `count`, `into`, `any?`, `group_by`, etc. are all reductions with different accumulators and combining functions — reduce expresses the pattern that every other traversal specializes.
- id: elixir-enum-04
  answer: |-
    `for x <- list, rem(x, 2) == 0, into: %{}, do: {x, x * x}` is a comprehension with:
    - `x <- list`: a generator that iterates `list`, binding `x` to each element.
    - `rem(x, 2) == 0`: a filter keeping only even values (filters can be any boolean expression; multiple generators and filters are allowed).
    - `into: %{}`: the collector, using the `Collectable` protocol to accumulate results into a map instead of the default list, so each `do:` tuple `{x, x * x}` becomes a key/value pair (duplicate keys overwrite).
    - `do: {x, x * x}`: the expression producing the value emitted for each matching element.
    For `[1, 2, 3, 4]` the result is `%{2 => 4, 4 => 16}`.
- id: elixir-proto-01
  answer: |-
    A protocol is a construct for polymorphism dispatched on the data type of an argument. `defprotocol` declares the function signatures (e.g. `defprotocol String.Chars do def to_string(term) end`), and `defimpl Protocol, for: SomeType` supplies the concrete implementation for that type (`Integer`, `List`, a struct, or `Any` with `@fallback_to_any true`). Calling `Protocol.fun(value)` dynamically picks the implementation for the first argument's type. This gives open extensibility: new types implement existing protocols without editing the protocol or its callers (as with `Enumerable`, `Collectable`, `Inspect`, `Access`).
- id: elixir-proto-02
  answer: |-
    A behaviour is a compile-time contract defining a set of callback functions that a module must provide, used for pluggable implementations and dependency inversion. `@callback name(args) :: return_type` declares a callback in the behaviour module (with `@optional_callbacks` for optional ones). `@behaviour MyBehaviour` in an implementing module makes the compiler verify that all required callbacks exist with matching arities, warning otherwise. `@impl true` (or `@impl MyBehaviour`) marks a function as a callback implementation so the compiler can verify it actually corresponds to a callback of the behaviour/protocol.
- id: elixir-proto-03
  answer: |-
    Protocols dispatch on the DATA TYPE of the argument; behaviours dispatch on the MODULE chosen by the caller. With a protocol the set of functions is fixed and the set of types is open — you add a `defimpl` for each new type, and dispatch happens automatically based on the value's type. With a behaviour the set of callbacks is fixed and the set of modules is open — each module declares `@behaviour` and implements the callbacks, and the caller picks which module to invoke (e.g. passing a module name as config, enabling dependency injection). In short: protocol = type-driven polymorphism over values; behaviour = module-driven polymorphism over implementations.
- id: elixir-proto-04
  answer: |-
    `@impl true` (or `@impl MyBehaviour` when a module implements several behaviours) states that the following function implements a callback. The compiler then checks that the name and arity actually match a callback declared by the behaviour or protocol, catching typos, stale functions left after a callback was renamed, and accidental extra functions; it also flags missing annotations on callback implementations. It is documentation and a compile-time guard against drift — it has no runtime effect.
- id: elixir-conc-01
  answer: |-
    BEAM runs lightweight, preemptively scheduled processes (each with its own heap, stack, mailbox, and GC), not OS threads sharing memory. Processes communicate exclusively by asynchronous message passing (`send`/`receive`), so there is no shared mutable memory: no data races, no locks or mutexes, isolated failures (a crash affects only that process and is handled by a supervisor), and per-process garbage collection with short pauses. Immutable terms can be copied safely between processes (and the VM can share unchanged immutable structures internally). That design makes hundreds of thousands of concurrent, fault-isolated processes practical; shared data for many processes is handled via ETS or processes that own the state.
- id: elixir-conc-02
  answer: |-
    `Task.async(fn -> work() end)` spawns a task process linked to the caller and returns a `%Task{}` handle while the caller continues concurrently. `Task.await(task, timeout \\ 5000)` blocks until the task finishes and returns its result. If the task raises or exits, `await` exits with that reason (and the link propagates the crash to the caller unless it traps exits); `Task.Supervisor.async_nolink` avoids the link. On timeout `Task.await` exits with `:timeout` — the task is not automatically killed, so use `Task.yield`/`Task.shutdown` (or a supervised task) to avoid stray results and orphaned processes.
- id: elixir-conc-03
  answer: |-
    An `Agent` is a minimal GenServer dedicated to holding simple state: start it with `Agent.start_link(fn -> initial end)` and interact via `Agent.get(pid, &fun)`, `Agent.update(pid, &fun)`, and `Agent.get_and_update/2`. The function runs inside the agent process with the state passed in. Unlike a full GenServer, there are no custom `init`/`handle_call`/`handle_cast`/`handle_info` callbacks or defined message protocol — just arbitrary state-access functions, suitable for a shared counter, cache, or config value. A GenServer is needed when you want an explicit message API, sync/async separation, timeouts, lifecycle callbacks, or more complex behaviour. Agents are GenServers under the hood, so all access is still serialized through one process.
- id: elixir-conc-04
  answer: |-
    ETS (Erlang Term Storage) is an in-memory table facility in the BEAM that many processes can read and write concurrently, with table types (`:set`, `:ordered_set`, `:bag`, `:duplicate_bag`), visibility (`:public`, `:protected`, `:private`), and `:read_concurrency`/`:write_concurrency` options. Use ETS instead of a GenServer/Agent when the data is large or accessed frequently by many processes: a single GenServer serializes every access through one mailbox and copies the whole state in and out on every call, becoming a bottleneck, whereas ETS supports fast concurrent key lookups and updates. Typical cases: shared caches, lookup/registries, routing tables, and state accessed by a pool of workers. Trade-offs: terms are still copied between process heaps and the table, there are no multi-operation transactions, the table is tied to its owner process (dies with it unless `:heir` is set), and cleanup is manual — so for small state with simple serialized updates, an Agent/GenServer is simpler.
