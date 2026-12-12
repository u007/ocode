---
name: csharp-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective C# knowledge for qwen/qwen4-35b-a3b targeting the
  types-nullability gaps (NRT history, value/reference defaults, record struct
  mutability).
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves
  to exactly `qwen/qwen4-35b-a3b` AND the repository is a C# project (a
  `*.csproj` file, or `.cs` files with `namespace`/`using`). For any other
  model or non-C# repo, do not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: csharp
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---
# C# corrections for qwen/qwen4-35b-a3b

## types-nullability: state defaults alongside value vs reference semantics

- When contrasting value and reference types, always state the default: a
  value type's default is a zeroed, non-null instance (`0`, `false`, an
  all-zero struct); a reference type's default is `null`. Do not stop at
  "copied vs shared".
- Mutating a struct through a `readonly` field with a method call operates on
  a defensive copy and silently does nothing to the field; `foreach (var s in
  list) s.X = ...` mutates a per-iteration copy.

## types-nullability: record struct members are mutable by default

- Positional members of a `record` / `record class` are `init`-only. Positional
  members of a `record struct` are mutable (`get; set;`) unless declared
  `readonly record struct`. State the default in each direction; do not apply
  one's default to the other.

## types-nullability: `!!` never shipped

- When explaining nullable reference types, `!`, and `#nullable enable`, also
  note that the `!!` parameter-null-check operator was proposed for C# 11 and
  removed before release; it does not exist.
