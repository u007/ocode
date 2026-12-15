---
name: vbnet-tuning-muse-ember-1.1
description: Corrective VB.NET guidance for event wiring and the OOP member keywords. Loaded only in VB.NET repos when this exact model is active.
when_to_use: The active model's canonical id is exactly muse-ember-1.1 AND the repo uses VB.NET (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-VB.NET repos.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: vbnet
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.85
revalidate_when: model_version changes
---
# VB.NET tuning — muse-ember-1.1

<!-- kaizen:digest -->
## OOP: interface binding and NotOverridable

- VB binds each interface member explicitly. The class needs `Implements IFoo` **and** each implementing member needs its own clause: `Public Sub Dispose() Implements IDisposable.Dispose`. Matching names alone do not implement the interface. State this whenever contrasting `Inherits` and `Implements`.
- `NotOverridable` is legal **only together with `Overrides`** (`Public NotOverridable Overrides Sub F()`), where it seals that override against further overriding. It is not a general default or modifier for ordinary members: on a non-override member it is compile error BC31088. A member is non-overridable unless marked `Overridable`, while an `Overrides` member stays overridable unless marked `NotOverridable`.

## Events: WithEvents/Handles and AddHandler/RemoveHandler

- A `Handles` clause wires the handler with no `AddHandler` call, and **one method can handle several events**, comma-separated: `Handles btnSave.Click, btnApply.Click`. State this whenever explaining `Handles`, and use it instead of duplicate handlers or repeated `AddHandler` calls for fixed sources.
- `Handles` needs a `WithEvents` variable (or `Me`/`MyBase`/`MyClass`). When asked when `AddHandler`/`RemoveHandler` is required, name these structural cases, not only "dynamic wiring":
  - **`Shared` events with no instance:** `Handles SomeType.SharedEvent` does not compile (BC30506). Use `AddHandler SomeType.SharedEvent, AddressOf OnIt`.
  - **Events raised by a `Structure`:** `WithEvents` variables cannot be typed as a structure (BC30413), so use `AddHandler`.
<!-- /kaizen:digest -->
