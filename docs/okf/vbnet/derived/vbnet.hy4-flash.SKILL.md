---
name: vbnet-tuning-hy4-flash
description: Corrective VB.NET guidance for TryCast and array bounds. Loaded only in VB.NET repos when this exact model is active.
when_to_use: The active model's canonical id is exactly hy4-flash AND the repo uses VB.NET (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-VB.NET repos.
tuned_for: hy4-flash
tuned_version: "4"
stack: vbnet
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes
---
# VB.NET tuning — hy4-flash

<!-- kaizen:digest -->
## Casts: TryCast

- `TryCast` works on **reference types only** (and reference-constrained type parameters). A value type or nullable target is a compile error: `TryCast(o, Integer?)` is BC30792. It returns `Nothing` on failure.

## Arrays: bounds

- The lower bound of a VB.NET array is **always 0**. `Dim a(1 To 10) As Integer` does not compile (BC32059); only `0 To n` is allowed. Never say custom lower bounds can be declared.
<!-- /kaizen:digest -->
