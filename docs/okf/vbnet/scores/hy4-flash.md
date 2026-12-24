---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: vbnet
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on vbnet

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
| vbnet-syntax-01 | syntax-basics | 2 | 3 | 3 | 1.00 |  |
| vbnet-syntax-02 | syntax-basics, conversions-arrays | 3 | 3 | 3 | 1.00 |  |
| vbnet-syntax-03 | syntax-basics, oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-syntax-04 | syntax-basics | 2 | 2 | 1 | 0.50 | `Sub` vs `Function` correct; return-forms point withheld: says assigning the function name exits the function (execution continues; verified) |
| vbnet-props-01 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-02 | properties | 2 | 2 | 1 | 0.50 | `_Name` and initializer given; naming point withheld: says the field cannot be referenced in source (it can inside the class; verified) |
| vbnet-props-03 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-04 | properties | 1 | 2 | 2 | 1.00 |  |
| vbnet-null-01 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-02 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-null-03 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-04 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-01 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-03 | error-handling | 3 | 2 | 2 | 1.00 |  |
| vbnet-errors-04 | error-handling | 2 | 2 | 1 | 0.50 | legacy vs structured contrast present; second point withheld: never says `On Error` and `Try` cannot be mixed in one method (earlier scorecards awarded this omission) |
| vbnet-linq-01 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-02 | linq-query | 2 | 2 | 2 | 1.00 | side claim that `Into Group` can yield `IGrouping` is wrong (not the tested `Into` form) |
| vbnet-linq-03 | linq-query | 1 | 2 | 1 | 0.50 | scalar result correct; contrast point withheld: says `Aggregate` must be the final clause (false: it can sit mid-query, and a query that starts with it can filter before `Into`; `Where` after `Into` fails with BC30205) |
| vbnet-linq-04 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-01 | events | 3 | 2 | 2 | 1.00 |  |
| vbnet-events-02 | events | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-03 | events | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-04 | events | 1 | 2 | 2 | 1.00 |  |
| vbnet-oop-01 | oop | 3 | 2 | 1 | 0.50 | one `Inherits` / many `Implements` correct; says members may implement "implicitly by matching names" (BC30149, verified) |
| vbnet-oop-02 | oop | 3 | 3 | 3 | 1.00 | does not say members are non-virtual by default in so many words (parenthetical) |
| vbnet-oop-03 | oop | 2 | 2 | 2 | 1.00 | uses `MyClass.SharedMethod()` as a type-name example although `MyClass` is a keyword |
| vbnet-oop-04 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-01 | conversions-arrays | 3 | 3 | 2 | 0.67 | `CType` and `DirectCast` points awarded ("only reference/interface inheritance conversions" is narrow, since it also unboxes, but does not deny unboxing); `TryCast` point withheld: allows a nullable target (BC30792, verified) |
| vbnet-convarr-02 | conversions-arrays | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-03 | conversions-arrays | 2 | 2 | 1 | 0.50 | `ReDim Preserve` correct; bounds point withheld: claims `Dim a(1 To 10)` is legal (BC32059, verified) |
| vbnet-convarr-04 | conversions-arrays, syntax-basics | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| syntax-basics | 0.91 | 5 | ok | omit (strong) |
| properties | 0.86 | 4 | ok | omit (strong) |
| nullability | 1.00 | 4 | ok | omit (strong) |
| error-handling | 0.89 | 4 | ok | omit (strong) |
| linq-query | 0.93 | 4 | ok | omit (strong) |
| events | 1.00 | 4 | ok | omit (strong) |
| oop | 0.88 | 5 | ok | omit (strong) |
| conversions-arrays | 0.83 | 5 | ok | **derive** |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 62.00 / 69 = 89.9%
```

## Derivation targets

Tags below threshold (`< 0.85`): **conversions-arrays** -> `derived/vbnet.hy4-flash.SKILL.md`.

## Grader notes

Judgment calls behind the derivation: `vbnet-convarr-01` and `vbnet-convarr-03`. Both are compiler-verified, and restoring either one alone would give 0.92, above threshold. `vbnet-errors-04` follows the same rider rule and does not change an action.
