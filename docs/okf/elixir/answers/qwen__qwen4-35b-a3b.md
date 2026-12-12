# elixir knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: elixir-pm-01
  answer: |
    `=` is the match (unification) operator, not assignment. `{:ok, value} = fetch()` evaluates `fetch()`, then tries to pattern-match the result against the tuple pattern `{:ok, value}`. If the result is `{:ok, v}`, `value` is bound to `v`. If the result is `{:error, :notfound}`, the pattern does not match, the match fails, and a `MatchError` exception is raised (unless the match is wrapped in `case`/`with`, or guarded). The left side is never "assigned to" — it is matched against the right side.

- id: elixir-pm-02
  answer: |
    Define several function clauses with the same name/arity but different pattern arguments, optionally adding `when` guards. At runtime the VM tries clauses in source order and dispatches to the first clause whose patterns match AND whose guard evaluates to true. This replaces `if/else`/`case`: each branch becomes a clause. Example:

    defmodule Math do
      def sign(n) when n < 0, do: :negative
      def sign(n) when n > 0, do: :positive
      def sign(0), do: :zero
    end

    If no clause matches, a `FunctionClauseError` is raised.

- id: elixir-pm-03
  answer: |
    The pin operator `^x` forces the pattern to compare against the existing binding of `x` instead of creating a new binding. A bare `x` on the left of a match always rebinds `x` to the new value. So `x = 5; ^x = y` succeeds only if `y == 5`; `x = 5; x = y` rebinds `x` to `y`. Pins are useful in `case`, `receive`, `with`, and function heads to compare against known values without shadowing them. Note: pins cannot be used inside guards.

- id: elixir-pm-04
  answer: |
    Map matching is a subset/partial match: `%{name: n} = user` matches any map that contains at least the `:name` key; extra keys are ignored and allowed. List and tuple matching are exact: a tuple must have the same length/arity and elements must match in order; a list must match the same structure/length element by element. So `%{name: n} = user` does NOT require the map to have exactly those keys — only that `:name` exists.

- id: elixir-otp-01
  answer: |
    `spawn(fun)` starts a new lightweight process running `fun` and returns its pid; processes run concurrently. `send(pid, msg)` delivers a message to the target process's mailbox asynchronously (non-blocking, fire-and-forget). `receive` makes the current process wait for the next message in its mailbox that matches the given patterns, binds matched variables, and runs the block. If no message matches: with no `after` block the process blocks (suspends) indefinitely until a matching message arrives; with an `after` block it runs the timeout branch if no matching message arrives within the timeout.

- id: elixir-otp-02
  answer: |
    `handle_call` serves `GenServer.call` (synchronous): the caller blocks until a reply, and the callback must return `{:reply, term, state}` (or `{:noreply, state}` / `{:stop, ...}`). `handle_cast` serves `GenServer.cast` (asynchronous, fire-and-forget): the caller does not wait, and the callback returns `{:noreply, state}` (or `{:stop, ...}`). In short: call = request/reply, cast = one-way message.

- id: elixir-otp-03
  answer: |
    `handle_info` handles all messages that are NOT call or cast requests — i.e. messages sent directly with `send/2` to the server's pid. That includes `:timeout`, `{:timeout, ref}`, EXIT/monitor signals from linked/monitored processes, and any other messages from other processes. Signature: `handle_info(msg, state) :: {:noreply, state}` (or `{:continue, ...}` / `{:stop, ...}`). Unlike `handle_call`/`handle_cast`, there is no client waiting for a reply; it is purely server-side message handling.

- id: elixir-otp-04
  answer: |
    Strategies: `:one_for_one` restarts only the crashed child; `:one_for_all` restarts all children when one crashes; `:rest_for_one` restarts the crashed child plus every child started after it. A child spec is a map (or a `child_spec/1` function) describing the child: `:id`, `:start` (m,f,a), `:restart` (`:permanent` | `:temporary` | `:transient`), `:shutdown`, `:type` (`:worker` | `:supervisor`), and module. The supervisor uses these specs to decide what to restart and how.

- id: elixir-data-01
  answer: |
    `list` is unchanged. `List.delete(list, 2)` returns a NEW list `[1, 3]`; the original `[1, 2, 3]` still exists (immutability, made cheap by structural sharing in the BEAM). Rebinding a variable does not mutate anything — it just points the variable name at the new value. The old value may still be referenced elsewhere. "Assignment" in Elixir is really creating a new binding, not overwriting memory.

- id: elixir-data-02
  answer: |
    - Maps: unordered key-value collections, O(1) lookup, unique keys, any term as key. Use for records, dynamic data, dictionaries.
    - Keyword lists: lists of `{key, value}` tuples with atom keys, ordered, duplicate keys allowed. Use for option lists (last-wins conventions), compile-time config, small ordered options; support `key: value` sugar.
    - Structs: maps with a predefined set of atom keys plus a `__struct__` field, giving a named type, compile-time key checking, default values, and `%Name{}` pattern matching. Use for domain entities with a known shape, and to enable protocols.

- id: elixir-data-03
  answer: |
    When the key does not already exist, both add it: `%{map | key: val}` and `Map.put(map, key, val)` each return a new map containing the key. They behave identically for insertion. The real differences are syntactic: the `|` update form is compile-time sugar that requires literal keys (atoms/strings) and cannot take a dynamic key, while `Map.put` is a function that accepts any key and composes naturally in pipelines. For dynamic keys or pipelines, prefer `Map.put`.

- id: elixir-data-04
  answer: |
    `get_in`, `put_in`, and `update_in` use Access paths (e.g. `[:a, :b, :c]`) to read or update nested values in maps, keyword lists, and structs. `get_in` returns `nil` instead of raising when a key is missing along the path; `put_in`/`update_in` write or transform nested values, creating intermediate structures as needed. They avoid deeply nested manual match/update code, handle missing keys gracefully, and compose in pipelines. Example: `put_in(user, [:contacts, :email], "x@y.z")` or `update_in(state, [:counts], &(&1 + 1))`.

- id: elixir-pipe-01
  answer: |
    `|>` passes the result of the left expression as the FIRST argument to the function call on the right: `a |> f(b)` is `f(a, b)`. The one rule: the piped value is always inserted as the first argument — you cannot pipe a value into a non-first argument position. If the value must go elsewhere, use a function capture/anonymous function or restructure the call.

- id: elixir-pipe-02
  answer: |
    `with` avoids deeply nested `case` statements for sequential success/failure chains. Each `<-` pattern-matches the previous result; if it matches, the bound variable continues the chain; if it fails, the remaining clauses are skipped and the `else` block runs. Chaining `{:ok, _}` steps:

    with {:ok, user} <- fetch_user(id),
         {:ok, order} <- fetch_order(user),
         {:ok, _} <- charge(order) do
      {:ok, "done"}
    else
      {:error, reason} -> {:error, reason}
    end

    If any step returns `{:error, reason}`, the `else` matches and returns it.

- id: elixir-pipe-03
  answer: |
    When a `<-` pattern does not match, the `with` expression stops evaluating further clauses and returns the unmatched value as-is (it does not raise). The `else` block is where you handle those failure values with patterns; if no `else` clause matches, a `MatchError` is raised. If there is no `else` block at all, the non-matching value is returned directly from the `with` expression.

- id: elixir-pipe-04
  answer: |
    Piping reads badly when: (a) the function takes the value as a non-first argument or needs partial application; (b) you are discarding the result or combining multiple values; (c) a long chain of tiny transformations obscures the data flow; (d) a simple single-expression case is clearer as a direct call. Example fix: instead of `list |> Enum.map(&(&1 * 2)) |> Enum.filter(&(&1 > 4))`, a single comprehension or a direct nested call can be clearer. When you need both input and output, or when the value is not the primary subject, call the function directly rather than piping.

- id: elixir-error-01
  answer: |
    Use tagged tuples (`{:ok, value}` / `{:error, reason}`) for expected, recoverable failures the caller should handle — network errors, file not found, validation failures. Use `raise`/exceptions for programmer errors, invariant violations, or unrecoverable conditions where the failure should propagate up the stack. Do not use exceptions for control flow, and do not rescue to paper over bugs. The choice is about whether the failure is part of the normal API contract (tuple) or exceptional (raise).

- id: elixir-error-02
  answer: |
    The `!` convention: the non-bang version returns `{:ok, value}` / `{:error, reason}` (or `nil` for some), while the bang version raises an exception on error. Example: `File.read` returns `{:ok, data} | {:error, reason}`, while `File.read!` returns `data` or raises `File.Error`. Bang = "raise on failure," so the caller does not have to handle the error.

- id: elixir-error-03
  answer: |
    `try/rescue/after`: `try` wraps a block; `rescue` catches exceptions raised in the block, matching by exception kind/class; `after` runs no matter what — whether the block completed, raised, or was rescued — for cleanup. `catch` is the older, low-level mechanism that catches thrown terms (`:throw`), exits, and errors; it handles non-exception signals. `rescue` is the modern, exception-class-based way. `after` is guaranteed to run when the `try` block is exited for any reason: normal completion, exception, throw, exit, or return.

- id: elixir-error-04
  answer: |
    Let it crash: rather than defensively checking and handling every error inside a process, let the process crash on unexpected errors and rely on supervision trees to restart it with clean state. Benefits: simpler code (no error-handling noise), errors are isolated to one process so corrupted state does not spread, restart gives a fresh state, and failures are observable (crash reports/logs) instead of silently swallowed. Defensively rescuing everywhere hides bugs and leads to inconsistent state.

- id: elixir-enum-01
  answer: |
    `Enum` works eagerly — it processes the whole collection immediately and returns a concrete collection (list, map, etc.), materializing everything in memory. `Stream` works lazily — it builds a deferred computation that is only evaluated when you enumerate it (e.g. `Enum.to_list`, or when consumed by a `for`/`Enum` that requires it). Streams do not hold the whole result in memory, can work with infinite collections, and fuse chained operations into a single pass.

- id: elixir-enum-02
  answer: |
    Two clear situations: (1) Large or infinite datasets where you cannot afford to materialize everything — e.g. reading a huge file line by line and processing with `Stream` avoids loading it all into memory. (2) A pipeline of many transformations where you want a single fused pass and short-circuiting — e.g. `Stream.map` + `Stream.filter` + `Stream.take` stops as soon as `take` is satisfied and never processes the rest.

- id: elixir-enum-03
  answer: |
    `Enum.reduce/3` folds a collection into a single accumulated value: it calls the function with the accumulator and each element, starting from an initial accumulator, threading the accumulator through the whole collection. It is fundamental because `map`, `filter`, `sum`, etc. can all be expressed as folds — `sum` is a reduce with `+`, `map` is a reduce building a list, `filter` is a reduce keeping matching elements. Conceptually (and in many implementations) they are built on the reduce pattern.

- id: elixir-enum-04
  answer: |
    Parts: `for` — comprehension keyword; `x <- list` — generator binding `x` to each element of the enumerable; `rem(x, 2) == 0` — filter (only elements satisfying it pass; comma-separated filters act as AND); `into: %{}` — the result is collected into the given structure instead of the default list (here a map, so `do` must return `{key, value}` tuples); `do: {x, x * x}` — the body producing each element. So this returns a map of even numbers to their squares.

- id: elixir-proto-01
  answer: |
    A protocol is a set of related functions dispatched on the type of the data (the first argument), not on the module. `defprotocol` defines the protocol and its function signatures; `defimpl` implements the protocol for a specific data type (a struct, or an atom/number/etc.). Polymorphism: calling `Inspect.inspect(data)` works for any type that has an implementation; dispatch happens at runtime based on the first argument's type, and new types can be added via `defimpl` without modifying existing code (open extension).

- id: elixir-proto-02
  answer: |
    A behaviour is a contract (a set of `@callback` specifications) that a module agrees to implement. `@callback` defines a callback's spec (name/arity + typespec). `@behaviour MyBehaviour` in a module declares it implements that behaviour (the compiler then warns if callbacks are missing). `@impl true` (or `@impl MyBehaviour`) on a function marks it as implementing a callback — the compiler verifies the function matches a callback of that behaviour (name/arity), catching typos and signature drift.

- id: elixir-proto-03
  answer: |
    Protocols dispatch on the TYPE of the data (the first argument) — one function, many implementations per data type; the interface is over data shapes, and dispatch is chosen by the argument's type at runtime. Behaviours define an interface for MODULES — a set of callbacks a module must implement; dispatch goes through the module (you call the module's function, the module decides). So: protocols = polymorphism over data; behaviours = polymorphism over modules/implementations. Protocol implementations attach to data types; behaviour implementations attach to modules.

- id: elixir-proto-04
  answer: |
    `@impl true` / `@impl MyBehaviour` buys compile-time verification that the function actually implements a callback from the declared behaviour (or protocol) — the compiler warns/errors if the name/arity does not match any callback, catching typos and outdated signatures. It also enables better documentation and tooling and makes intent explicit. Without it, a misspelled callback silently becomes a new function and the behaviour is never satisfied.

- id: elixir-conc-01
  answer: |
    The BEAM runs many lightweight processes (thousands to millions) on a small number of OS threads (schedulers), each process with its own heap and garbage collection, communicating only by asynchronous message passing (`send`/`receive`). There is no shared mutable memory between processes — each has isolated state. Why it matters: no locks, no race conditions, no deadlocks from shared state; a crash in one process does not corrupt others (fault isolation); processes can run in parallel across cores; message passing makes state ownership explicit and simplifies reasoning. The tradeoff is designing around messages and supervision rather than shared data.

- id: elixir-conc-02
  answer: |
    `Task.async` spawns a new process to run the given function and returns a `%Task{}` struct immediately (non-blocking). `Task.await(task, timeout)` blocks the caller until the task finishes and returns its result (or raises). If the task raises, the exception propagates: `Task.await` re-raises the same error in the caller. If the task exceeds the timeout, `Task.await` raises a timeout/exit error to the caller; note the task process itself is not automatically killed — you typically use `Task.shutdown` or a `Task.Supervisor` to manage it. `Task.async_stream` is the streaming variant.

- id: elixir-conc-03
  answer: |
    An `Agent` is a simple GenServer-based wrapper around a single piece of state, exposing `Agent.get`, `Agent.update`, `Agent.get_and_update`, and `Agent.start_link`. It differs from a full `GenServer` in that it has no `handle_call`/`handle_cast`/`handle_info` callbacks — you just provide the initial state and a function to transform it. It is ideal when you only need to store and update state, not implement a message-driven state machine. A `GenServer` gives full control (`init`, call/cast/info, timeouts, state transitions).

- id: elixir-conc-04
  answer: |
    ETS (Erlang Term Storage) is an in-memory key-value table shared across processes, owned by the process that created it but accessible by others (depending on `:public`/`:protected`/`:private`). It is much faster than message-passing to a GenServer for shared reads/writes because there is no serialization through a single process — processes read/write concurrently. Use ETS for read-heavy shared data (caches, lookup tables, indexes, counters) where many processes need fast access and you can tolerate/coordinate writes; use a process (GenServer/Agent) when you need encapsulation, single-writer semantics, message-based coordination, or frequent serialized writes. ETS is not persistent, and the table is tied to the owning process.
```
