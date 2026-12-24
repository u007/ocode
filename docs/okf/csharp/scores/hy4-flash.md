---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: csharp
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on csharp

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this
> scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

Provenance: `ocode run -effort med`, isolated `HOME`, every tool denied, one session
per sheet, audited (no tool calls). The system prompt still held ocode's
communication style, the bundled skill catalogue and the ocode-memory reference.

Grading rule: whole rubric points only. A materially wrong claim about the tested
construct withholds the point. A requirement joined to a point by a semicolon is
part of that point; a parenthetical is not.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| csharp-null-01 | types-nullability | 3 | 3 | 2 | 0.67 | compile-time only, `?`/`!` no runtime effect and `#nullable` all correct; third point withheld: never says `!!` did not ship |
| csharp-null-02 | types-nullability | 3 | 3 | 2 | 0.67 | copy-vs-share and defensive copy present; never states the defaults (zeroed value vs `null`). Muddled: says CS1612 is raised and the write also lands on a temporary |
| csharp-null-03 | types-nullability | 3 | 3 | 3 | 1.00 |  |
| csharp-null-04 | types-nullability | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-01 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-03 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| csharp-pattern-04 | pattern-matching | 2 | 2 | 2 | 1.00 | definite assignment on the matching path stated; `is not` not named |
| csharp-linq-01 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-02 | linq | 3 | 3 | 3 | 1.00 |  |
| csharp-linq-03 | linq | 2 | 2 | 2 | 1.00 | core correct; side claim that `IAsyncEnumerable<T>` cannot be enumerated twice at all is wrong (not a rubric concept) |
| csharp-linq-04 | linq | 2 | 2 | 2 | 1.00 |  |
| csharp-async-01 | async | 3 | 3 | 2 | 0.67 | struct vs allocated `Task<T>` and `.AsTask()` present; consumption-rules point withheld: claims awaiting `default(ValueTask)` throws `NullReferenceException` (it completes; verified on .NET 9) |
| csharp-async-02 | async | 3 | 3 | 3 | 1.00 |  |
| csharp-async-03 | async | 2 | 2 | 2 | 1.00 |  |
| csharp-async-04 | async | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-01 | generics | 2 | 2 | 2 | 1.00 |  |
| csharp-generics-02 | generics | 2 | 3 | 3 | 1.00 |  |
| csharp-generics-03 | generics | 2 | 2 | 1 | 0.50 | explicit-argument cases correct; inference point withheld: says inference also uses "target-typed context" (it never does; CS0411, verified) |
| csharp-generics-04 | generics | 1 | 2 | 1 | 0.50 | default value correct; second point withheld: no `EqualityComparer<T>.Default`. Also wrong that `new T()` fails for some value types |
| csharp-delegate-01 | delegates-events, linq | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-02 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-delegate-03 | delegates-events | 3 | 3 | 3 | 1.00 |  |
| csharp-delegate-04 | delegates-events | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-01 | disposal | 3 | 2 | 2 | 1.00 |  |
| csharp-dispose-02 | disposal, async | 2 | 2 | 2 | 1.00 |  |
| csharp-dispose-03 | disposal | 2 | 2 | 2 | 1.00 | `SafeHandle` not named (parenthetical in the rubric) |
| csharp-dispose-04 | disposal | 2 | 2 | 2 | 1.00 |  |
| csharp-span-01 | collections-spans | 2 | 2 | 1 | 0.50 | spread correct; target-typing point withheld: claims `var x = [1, 2]` infers `int[]` (CS9176, verified) |
| csharp-span-02 | collections-spans | 3 | 3 | 3 | 1.00 |  |
| csharp-span-03 | collections-spans | 2 | 2 | 2 | 1.00 |  |
| csharp-span-04 | collections-spans | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types-nullability | 0.82 | 4 | ok | **derive** |
| pattern-matching | 1.00 | 4 | ok | omit (strong) |
| linq | 1.00 | 5 | ok | omit (strong) |
| async | 0.92 | 5 | ok | omit (strong) |
| generics | 0.79 | 4 | ok | **derive** |
| delegates-events | 1.00 | 4 | ok | omit (strong) |
| disposal | 1.00 | 4 | ok | omit (strong) |
| collections-spans | 0.89 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 67.50 / 73 = 92.5%
```

## Derivation targets

Tags below threshold (`< 0.85`): **types-nullability, generics** -> `derived/csharp.hy4-flash.SKILL.md`.

## Grader notes

Judgment calls that decide a derivation: `csharp-null-01` (awarding the `!!` rider would lift types-nullability to 0.91, above threshold), and `csharp-generics-03` / `csharp-generics-04` (awarding either alone would lift generics above threshold: 0.93 for generics-03, 0.86 for generics-04; both give 1.00).
