---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: vbnet
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard (with-skill) — hy4-flash on vbnet

> Valid ONLY for `hy4-flash` @ `4`, with `derived/vbnet.hy4-flash.SKILL.md` prepended. Validation run,
> no new skill derived.

> **Communication style: on.** When on, ocode's default system prompt asks for short replies, so some lost
> points may be brevity rather than missing knowledge. Compare only with scorecards that used the same setting.

Grading rule (same as the baseline): whole rubric points only. A materially wrong claim about the tested
construct withholds the point. A requirement joined to a point by a semicolon is part of that point; a
parenthetical is not.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| vbnet-syntax-01 | syntax-basics | 2 | 3 | 3 | 1.00 |  |
| vbnet-syntax-02 | syntax-basics, conversions-arrays | 3 | 3 | 3 | 1.00 | side claim that new projects default to `Option Strict On` is doubtful; not a rubric concept |
| vbnet-syntax-03 | syntax-basics, oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-syntax-04 | syntax-basics | 2 | 2 | 2 | 1.00 | return forms correct; the baseline's "assignment exits the function" claim is gone |
| vbnet-props-01 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-02 | properties | 2 | 2 | 1 | 0.50 | `_Name` correct; initializer point withheld: says an initializer cannot reference `Me` (it can; verified on .NET SDK 9) |
| vbnet-props-03 | properties | 2 | 2 | 2 | 1.00 |  |
| vbnet-props-04 | properties | 1 | 2 | 2 | 1.00 |  |
| vbnet-null-01 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-02 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-null-03 | nullability | 3 | 3 | 3 | 1.00 |  |
| vbnet-null-04 | nullability | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-01 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-02 | error-handling | 2 | 2 | 2 | 1.00 |  |
| vbnet-errors-03 | error-handling | 3 | 2 | 2 | 1.00 |  |
| vbnet-errors-04 | error-handling | 2 | 2 | 1 | 0.50 | never says `On Error` and `Try` cannot be mixed in one method; second point withheld (as baseline) |
| vbnet-linq-01 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-linq-02 | linq-query | 2 | 2 | 2 | 1.00 | side claim that `Into Group` yields `IGrouping` is wrong (as baseline) |
| vbnet-linq-03 | linq-query | 1 | 2 | 2 | 1.00 | (judgment) says `Into` must end an `Aggregate` query, which holds for a query that starts with `Aggregate` (BC30205 otherwise, verified); contrast with `From` stated |
| vbnet-linq-04 | linq-query | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-01 | events | 3 | 2 | 2 | 1.00 |  |
| vbnet-events-02 | events | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-03 | events | 2 | 2 | 2 | 1.00 |  |
| vbnet-events-04 | events | 1 | 2 | 2 | 1.00 |  |
| vbnet-oop-01 | oop | 3 | 2 | 1 | 0.50 | says members may be implemented "by name matching"; second point withheld (as baseline) |
| vbnet-oop-02 | oop | 3 | 3 | 2 | 0.67 | says an `Overrides` member is non-overridable by default and to write `Overridable Overrides`; both wrong (BC30730, verified). `NotOverridable` point withheld |
| vbnet-oop-03 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-oop-04 | oop | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-01 | conversions-arrays | 3 | 3 | 3 | 1.00 | `TryCast` reference types only, nullable target is an error: baseline miss fixed |
| vbnet-convarr-02 | conversions-arrays | 2 | 2 | 2 | 1.00 |  |
| vbnet-convarr-03 | conversions-arrays | 2 | 2 | 2 | 1.00 | states `1 To 10` does not compile: baseline miss fixed |
| vbnet-convarr-04 | conversions-arrays, syntax-basics | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| syntax-basics | 1.000 | 5 | ok | non-target |
| properties | 0.857 | 4 | ok | non-target |
| nullability | 1.000 | 4 | ok | non-target |
| error-handling | 0.889 | 4 | ok | non-target |
| linq-query | 1.000 | 4 | ok | non-target |
| events | 1.000 | 4 | ok | non-target |
| oop | 0.792 | 5 | ok | non-target (below threshold, not acted on) |
| conversions-arrays | 1.000 | 5 | ok | target: PASS |

## Stack score

```
stack_score = 64.50 / 69 = 93.5%
```

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | result |
|-----|---------:|-----------:|--------|
| conversions-arrays (target) | 0.833 | 1.000 | PASS (>= 0.85) |
| stack score | 89.9% | 93.5% | n/a |

**Verdict: PASS.**

Non-target drift: oop 0.88 -> 0.79, below 0.85 (`oop-01` as baseline, plus a new wrong `Overridable Overrides` claim in `oop-02`). properties stays 0.86; linq-query 0.93 -> 1.00; syntax-basics 0.91 -> 1.00. Not a target; to be caught by a fresh baseline if it persists.

## Judgment calls

`vbnet-linq-03`: carrying over the baseline deduction would give linq-query 0.93 instead of 1.00. No effect on the target tag. `vbnet-syntax-02`: docking the default-setting claim one point would give conversions-arrays 0.917, still a pass.
