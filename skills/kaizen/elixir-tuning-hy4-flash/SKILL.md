---
name: elixir-tuning-hy4-flash
description: Corrective Elixir guidance for nested updates, immutability, pipes and with. Loaded only in Elixir repos when this exact model is active.
when_to_use: The active model's canonical id is exactly hy4-flash AND the repo uses Elixir (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-Elixir repos.
tuned_for: hy4-flash
tuned_version: "4"
stack: elixir
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes
---
# Elixir tuning — hy4-flash

<!-- kaizen:digest -->
## Immutable updates

- `%{map | k: v}` and `Map.put/3` both return a NEW map; the original is unchanged. Say so when comparing them.
- `put_in` / `update_in` return a NEW whole structure with only the path changed. Say so.
- `put_in` / `update_in` do NOT create missing intermediate maps: `put_in(%{}, [:a, :b], 1)` raises `ArgumentError`. To default a missing level use `Access.key(:a, %{})`.
- In an access path, index a list with `Access.at(i)`, not `Enum.at`.

## Pipe and `with`

- Explaining `|>`: give both the first-argument rule (`x |> f(a)` is `f(x, a)`) and the purpose: it turns nested calls `h(g(f(x)))` into a top-to-bottom pipeline.
- Explaining `with`: state outright that the first `<-` that does not match stops the chain and that non-matching value is what `with` returns (or what `else` receives).
<!-- /kaizen:digest -->
