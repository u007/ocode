---
name: elixir-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective Elixir knowledge for qwen/qwen4-35b-a3b: map update syntax vs
  Map.put, nested put_in/update_in semantics, and pipe/with edge cases.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly
  `qwen/qwen4-35b-a3b` AND the repository is an Elixir project (mix.exs
  present, or *.ex files containing `defmodule `). For any other model or
  non-Elixir repo, do not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: elixir
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---
# Elixir corrections for qwen/qwen4-35b-a3b

## Immutability and data: update syntax, nested updates

- `%{map | key: val}` updates ONLY an existing key. If `key` is missing it raises `KeyError` (on a struct an unknown field is a compile error). It is not equivalent to `Map.put/3`. Do not claim the update syntax is interchangeable with `Map.put` or limited to literal keys.
- `Map.put(map, key, val)` inserts or overwrites, so it adds a missing key. Pick `|` when you want the safety of "this key must already exist".
- Both return a NEW map; neither mutates the original.
- `put_in/2,3`, `update_in/2,3` and `get_in/2` work along an access path and return a NEW whole structure with only that path changed (the rest is shared). `put_in`/`update_in` do NOT create missing intermediate maps; a missing path key raises. `get_in` returns `nil` for a missing key.
- `update_in` takes a function from old value to new value. These helpers replace hand-rebuilding every layer such as `%{user | address: %{user.address | city: c}}`.

## Pipe and `with`: placement, short-circuit, and the fix when pipe reads badly

- `with`: clauses run while each `<-` pattern matches. The first non-matching value stops the `with` and is RETURNED AS-IS as the result. With no `else`, an `{:error, r}` from any step flows straight out; `else` exists only to transform or handle those non-matching values. No `else` is needed just to pass an error through. If an `else` is present and no clause matches the value, it raises `WithClauseError` (not `MatchError`).
- Do not pipe a single call (`x |> f()` is just `f(x)`) or when the value is not the first argument.
- To put a piped value in a non-first position, use `then/2`: `x |> then(fn v -> g(a, v) end)`, or bind it to a named variable and call directly. Naming `then/2` is the standard fix; a comprehension or nested call is not the answer to this problem.
