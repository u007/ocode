---
name: csharp-tuning-muse-ember-1.1
description: Corrective C# guidance for record mutability and nullable-context facts. Loaded only in C# repos when this exact model is active.
when_to_use: The active model's canonical id is exactly muse-ember-1.1 AND the repo uses C# (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-C# repos.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: csharp
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.85
revalidate_when: model_version changes
---
# C# tuning — muse-ember-1.1

<!-- kaizen:digest -->
## Types and nullability

- Positional members of a `record` / `record class` are **`init`-only by default**: `record Person(string Name)` gives `public string Name { get; init; }`, never `{ get; set; }`.
- Positional members of a plain `record struct` are **mutable** (`{ get; set; }`); only `readonly record struct` makes them `init`-only. State this difference whenever comparing `record`, `record struct` and `class`.
- The `!!` parameter null-check (`void M(string s!!)`) **never shipped**: it was previewed and removed before C# 11. Do not use or suggest it; write `ArgumentNullException.ThrowIfNull(s);`. When explaining what `?`, `!` and `#nullable` do at runtime, say that none adds a parameter check and that `!!` does not exist.
<!-- /kaizen:digest -->
