---
name: csharp-tuning-hy4-flash
description: Corrective C# guidance for value/reference defaults, nullable reference types and generics. Loaded only in C# repos when this exact model is active.
when_to_use: The active model's canonical id is exactly hy4-flash AND the repo uses C# (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-C# repos.
tuned_for: hy4-flash
tuned_version: "4"
stack: csharp
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes
---
# C# tuning — hy4-flash

<!-- kaizen:digest -->
## Types and nullability

- When contrasting value and reference types, state the defaults as well as copy semantics: a value type defaults to a zeroed, non-null instance (`0`, `false`, an all-zero struct); a reference type defaults to `null`.
- When explaining nullable reference types, `?`, `!` or `#nullable`, add that the `!!` parameter null-check operator was proposed for C# 11 and removed before release. No shipped C# version has it.

## Generics

- Type arguments are inferred **only from the method's arguments** (values, lambdas, method groups). The return type and the variable you assign to are never used: `List<int> x = Make();` is error CS0411, so write `Make<List<int>>()`.
- When explaining `default(T)`, also give the way to compare an unconstrained `T` with its default: `EqualityComparer<T>.Default.Equals(value, default)`. `value == default` does not compile for an unconstrained `T`.
- Every value type satisfies `where T : new()`.
<!-- /kaizen:digest -->
