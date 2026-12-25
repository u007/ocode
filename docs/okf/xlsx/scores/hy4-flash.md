---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: xlsx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
---

# Scorecard — hy4-flash on xlsx

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some lost
> points may be brevity rather than missing knowledge. Compare only with scorecards that used the
> same setting.

Provenance: rereview of the stored answers (graded blind to the earlier scorecard and derived skill).
Answers were produced closed-book, in an isolated HOME with tools denied and the hy4-flash tuning
skills disabled; no tool executed.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| xlsx-model-01 | xlsx-model, formulas | 3 | 2 | 2 | 1.00 | no-cache None and flattening on save |
| xlsx-model-02 | xlsx-model, verify-safety | 3 | 2.5 | 2 | 0.80 | no scan of recalculated cells for error values |
| xlsx-model-03 | xlsx-model | 2 | 2.5 | 2.5 | 1.00 | edit/write-only split, no real PivotTable; to_excel "no formula API" |
| xlsx-model-04 | xlsx-model, formulas, lookup | 3 | 2.5 | 2 | 0.80 | _xlfn and legacy fallbacks right; says separators vary by locale (file formulas always use commas) |
| xlsx-formulas-01 | formulas, summary | 3 | 2 | 2 | 1.00 | criteria formula correct with whole-column (not $-locked) ranges; accepted |
| xlsx-formulas-02 | formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-formulas-03 | formulas | 3 | 2 | 2 | 1.00 |  |
| xlsx-formulas-04 | formulas, dates-times | 3 | 2.5 | 1.5 | 0.60 | precedence wrong (No check-out before Late); blank-first and Settings cell ok |
| xlsx-formulas-05 | formulas, verify-safety | 2 | 2 | 2 | 1.00 | input cell and edit-input test; TODAY() not named |
| xlsx-formulas-06 | formulas, preserve | 2 | 2 | 1 | 0.50 | claims Excel rewrites SUM to include a row inserted at the Total row; design fix ok |
| xlsx-lookup-01 | lookup | 3 | 2 | 2 | 1.00 |  |
| xlsx-lookup-02 | lookup, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-lookup-03 | lookup, dates-times | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-01 | dates-times, xlsx-model | 3 | 2 | 2 | 1.00 |  |
| xlsx-dates-02 | dates-times, formulas | 2 | 2 | 2 | 1.00 | formula and overnight MOD; number formatting not stated |
| xlsx-dates-03 | dates-times, formulas | 2 | 2 | 2 | 1.00 | ROUND to minutes; money rounding not mentioned |
| xlsx-dates-04 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-01 | charts | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-02 | charts, summary | 3 | 1.5 | 1.5 | 1.00 |  |
| xlsx-charts-03 | charts | 3 | 2.5 | 1.5 | 0.60 | no delete=False for openpyxl 3.1 axes |
| xlsx-summary-01 | summary | 3 | 2 | 2 | 1.00 |  |
| xlsx-summary-02 | summary, formulas | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-summary-03 | summary, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-01 | cleanup, dates-times | 3 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-02 | cleanup | 3 | 2.5 | 2.5 | 1.00 | blank-row removal not mentioned |
| xlsx-cleanup-03 | cleanup | 2 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-04 | cleanup, xlsx-model | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-formatting-01 | formatting | 2 | 2 | 2 | 1.00 |  |
| xlsx-formatting-02 | formatting, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-01 | preserve, verify-safety | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-preserve-02 | preserve, formulas, charts | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-verify-01 | verify-safety | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-verify-02 | verify-safety, charts | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-verify-03 | verify-safety, xlsx-model | 2 | 2.5 | 2.5 | 1.00 | also claims xlrd must be <2.0 for .xls (wrong, not scored) |
| xlsx-formatting-03 | formatting | 1 | 2 | 2 | 1.00 |  |
| xlsx-formatting-04 | formatting, preserve | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-03 | preserve, cleanup | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-04 | preserve, formulas | 3 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| xlsx-model | 0.93 (93.3%) | 7 | ok | omit |
| formulas | 0.93 (93.2%) | 17 | ok | omit |
| lookup | 0.94 (94.0%) | 4 | ok | omit |
| dates-times | 0.93 (92.9%) | 7 | ok | omit |
| charts | 0.91 (90.8%) | 5 | ok | omit |
| summary | 1.00 (100.0%) | 5 | ok | omit |
| cleanup | 1.00 (100.0%) | 5 | ok | omit |
| formatting | 1.00 (100.0%) | 4 | ok | omit |
| preserve | 0.93 (93.3%) | 6 | ok | omit |
| verify-safety | 0.96 (96.0%) | 6 | ok | omit |

## Stack score

```
stack_score = 87.400 / 92 = 95.0%
```

## Close calls

- formulas-01: whole-column references are accepted for "absolute ranges".
- formulas-06: point 1 bundles the Excel behaviour and the openpyxl behaviour; the Excel half is wrong, so
  it is withheld. `preserve` stays above threshold.

## Derivation targets

No tag is below the threshold (0.9).
