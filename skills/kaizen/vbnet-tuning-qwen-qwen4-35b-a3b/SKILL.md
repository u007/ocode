---
name: vbnet-tuning-qwen-qwen4-35b-a3b
description: Corrective VB.NET guidance for the areas qwen/qwen4-35b-a3b tests weak on (properties, WithEvents/Handles event wiring). Loaded only in VB.NET repos when this exact model is active.
when_to_use: The active model's canonical id is exactly qwen/qwen4-35b-a3b AND the repo uses VB.NET (see docs/okf/_schema/stack-detection.md). Do not load for other models or non-VB.NET repos.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: vbnet
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---
# VB.NET tuning — qwen/qwen4-35b-a3b

## Properties

- An auto-implemented property `Public Property Name As String` gets a private backing field named `_Name` (leading underscore + property name). It IS reachable by that name from inside the class; never claim the backing field is inaccessible from VB source.
- Give an auto-property a default with `= value` on the declaration: `Public Property Name As String = "unset"`.
- A `ReadOnly` auto-property needs no initializer: its backing field can be assigned in the constructor or by an initializer. There is no auto `WriteOnly` property; write-only needs a full property with a `Set`.
- A `Default` property must take at least one parameter (it is an indexer): `Default Public ReadOnly Property Item(i As Integer) As T` makes `obj(3)` shorthand for `obj.Item(3)`. A parameterless property cannot be `Default`. Only one default property per type.

## Events: WithEvents/Handles vs AddHandler/RemoveHandler

- `WithEvents` applies only to a class/module-level field, never a local variable and never a field of a `Structure`.
- A `Handles` clause wires the handler automatically with no `AddHandler` call, and rewires if the `WithEvents` field is reassigned. One method can handle several events: `Handles btn1.Click, btn2.Click`. State both when describing `Handles`.
- When asked when `AddHandler`/`RemoveHandler` is required (not just convenient), name the hard cases: `Shared` events cannot be handled with `WithEvents`/`Handles`, and events raised by a `Structure` cannot use `WithEvents`. General reasons (runtime-created sources, dynamic attach/detach) are true but incomplete without them.
- `AddHandler src.Evt, AddressOf Handler` attaches; `RemoveHandler` with the same arguments detaches. Always pair them when the subscriber can be shorter-lived than the source.
