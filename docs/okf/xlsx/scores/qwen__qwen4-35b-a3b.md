---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: xlsx
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — qwen/qwen4-35b-a3b on xlsx

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| xlsx-model-01 | xlsx-model, formulas | 3 | 2 | 2 | 1.00 |  |
| xlsx-model-02 | xlsx-model, verify-safety | 3 | 2.5 | 2.5 | 1.00 | edge-case error checks credited as error scan |
| xlsx-model-03 | xlsx-model | 2 | 2.5 | 2.5 | 1.00 | to_excel formula point: half credit-equivalent, concept present |
| xlsx-model-04 | xlsx-model, formulas, lookup | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-formulas-01 | formulas, summary | 3 | 2 | 2 | 1.00 |  |
| xlsx-formulas-02 | formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-formulas-03 | formulas | 3 | 2 | 2 | 1.00 |  |
| xlsx-formulas-04 | formulas, dates-times | 3 | 2.5 | 1.5 | 0.60 | blank-first and Settings cell credited; precedence wrong: No check-out placed before Late (a late punch with no check-out is mislabelled) |
| xlsx-formulas-05 | formulas, verify-safety | 2 | 2 | 2 | 1.00 |  |
| xlsx-formulas-06 | formulas, preserve | 2 | 2 | 2 | 1.00 |  |
| xlsx-lookup-01 | lookup | 3 | 2 | 2 | 1.00 |  |
| xlsx-lookup-02 | lookup, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-lookup-03 | lookup, dates-times | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-01 | dates-times, xlsx-model | 3 | 2 | 2 | 1.00 |  |
| xlsx-dates-02 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-03 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-04 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-01 | charts | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-02 | charts, summary | 3 | 1.5 | 1.5 | 1.00 |  |
| xlsx-charts-03 | charts | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-summary-01 | summary | 3 | 2 | 2 | 1.00 |  |
| xlsx-summary-02 | summary, formulas | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-summary-03 | summary, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-01 | cleanup, dates-times | 3 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-02 | cleanup | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-cleanup-03 | cleanup | 2 | 2 | 2 | 1.00 | some sloppy title() examples (mcgregor, Bin Lim) but HR/whitespace/canonical-map concepts present |
| xlsx-cleanup-04 | cleanup, xlsx-model | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-formatting-01 | formatting | 2 | 2 | 2 | 1.00 | wrongly says openpyxl cannot create Excel Tables; otherwise correct |
| xlsx-formatting-02 | formatting, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-01 | preserve, verify-safety | 3 | 2.5 | 2.5 | 1.00 | overclaims: says openpyxl drops existing charts/images/pivots; credited shapes/VBA keep_vba/cached values, copy+diff |
| xlsx-preserve-02 | preserve, formulas, charts | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-verify-01 | verify-safety | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-verify-02 | verify-safety, charts | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-verify-03 | verify-safety, xlsx-model | 2 | 2.5 | 2.5 | 1.00 |  |
| xlsx-formatting-03 | formatting | 1 | 2 | 2 | 1.00 |  |
| xlsx-formatting-04 | formatting, preserve | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-03 | preserve, cleanup | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-04 | preserve, formulas | 3 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| charts | 1.00 | 5 | ok | omit (strong) |
| cleanup | 1.00 | 5 | ok | omit (strong) |
| dates-times | 0.93 | 7 | ok | omit (strong) |
| formatting | 1.00 | 4 | ok | omit (strong) |
| formulas | 0.97 | 17 | ok | omit (strong) |
| lookup | 1.00 | 4 | ok | omit (strong) |
| preserve | 1.00 | 6 | ok | omit (strong) |
| summary | 1.00 | 5 | ok | omit (strong) |
| verify-safety | 1.00 | 6 | ok | omit (strong) |
| xlsx-model | 1.00 | 7 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 98.7%
```

## Derivation targets

Tags below threshold (`< 0.9`): none. No derived skill written.

## Notes

Only miss: xlsx-formulas-04 (attendance status precedence puts "No check-out" before "Late"; blank-first and Settings-cell points were correct). Minor factual slips not affecting rubric points: claims openpyxl drops existing charts/images/pivots on load/save, and that openpyxl cannot create Excel Tables.
