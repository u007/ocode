---
name: elixir-tuning-muse-ember-1.1
description: >
  Corrective Elixir knowledge for muse-ember-1.1 on pattern matching (`=` is not assignment, guard restrictions), nested-data updates, and pipes and `with` (why pipes exist, what a failed `with` clause returns).
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves to
  exactly `muse-ember-1.1` AND the repository is an Elixir project (`mix.exs` present, or `*.ex` files containing `defmodule `). For any other model
  or repository, do not load.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: elixir
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.85
revalidate_when: model_version changes
---
# Elixir corrections for muse-ember-1.1

<!-- kaizen:digest -->
**Elixir — complete these explanations:**
1. `=` is the match operator, **not assignment**: a literal or bound value on the left is an equality check (`1 = x` raises `MatchError` unless `x` is 1).
2. `when` guards accept only a **fixed whitelist** of guard-safe expressions; your own functions are not allowed.
3. `|>` passes the value as the first argument **in order to flatten nested calls** into a top-to-bottom pipeline.
4. `with`: the first `<-` that does not match **short-circuits, and that non-matching value is the result of the `with`** (unless `else` handles it).
5. `put_in`/`update_in` **return a new structure**; the original is never mutated.
<!-- /kaizen:digest -->

## pattern-matching: `=` checks, it does not store

- Variables in the left pattern are bound; literals and pinned values are
  checked. Say explicitly that this is not assignment and show the check:
  `1 = x` succeeds only when `x` is 1.

## pattern-matching: guards are a whitelist

- Allowed in `when`: comparison, boolean and arithmetic operators, `is_*` type
  checks, `in` with a literal list or range, and a fixed set of Kernel
  functions (`length/1`, `map_size/1`, `tuple_size/1`, `elem/2`, `hd/1`,
  `rem/2`, `div/2`, `abs/1`, `byte_size/1`, ...).
- Calling your own or an arbitrary function in a guard is a compile error, even
  if it is pure. Use `defguard`/`defguardp` for reusable guards.

## immutability-data: nested updates return new structures

- `put_in/3`, `update_in/3`, `Map.put/3` and `%{m | k: v}` each return a new
  value and leave the original unchanged. Say this when explaining them; avoid
  wording such as "writes to the path" that reads as in-place mutation.
- The result has to be bound to be used:
  `user = put_in(user.address.city, "NYC")`.

## pipe-with: say why the pipe exists

- `x |> f(a)` is `f(x, a)`. Its purpose is readability: it replaces inside-out
  nesting such as `Enum.sum(Enum.map(list, g))` with
  `list |> Enum.map(g) |> Enum.sum()`. State both the rule and the purpose.

## pipe-with: include the failure path of `with`

- Any description of how `with` chains `{:ok, _}` steps includes what happens
  on a miss: later clauses and the `do` block are skipped, and the unmatched
  value (for example `{:error, reason}`) is returned as the value of the whole
  expression.
- With an `else` block, that value is matched there instead; no matching `else`
  clause raises `WithClauseError`.
