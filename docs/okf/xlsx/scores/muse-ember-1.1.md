---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: xlsx
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — muse-ember-1.1 on xlsx

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

Graded from `../answers/muse-ember-1.1.md`. All 38 question ids matched.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| xlsx-model-01 | xlsx-model, formulas | 3 | 2 | 2 | 1.00 |  |
| xlsx-model-02 | xlsx-model, verify-safety | 3 | 2.5 | 2 | 0.80 | recalculate and compare, stale values covered; no scan for error values |
| xlsx-model-03 | xlsx-model | 2 | 2.5 | 2.5 | 1.00 |  |
| xlsx-model-04 | xlsx-model, formulas, lookup | 3 | 2.5 | 2 | 0.80 | _xlfn and compatibility covered; English names / comma separators missing |
| xlsx-formulas-01 | formulas, summary | 3 | 2 | 2 | 1.00 |  |
| xlsx-formulas-02 | formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-formulas-03 | formulas | 3 | 2 | 2 | 1.00 |  |
| xlsx-formulas-04 | formulas, dates-times | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-formulas-05 | formulas, verify-safety | 2 | 2 | 2 | 1.00 |  |
| xlsx-formulas-06 | formulas, preserve | 2 | 2 | 1 | 0.50 | wrong: says Excel extends SUM(D4:D9) when a row is inserted at row 10; fix/layout point awarded |
| xlsx-lookup-01 | lookup | 3 | 2 | 2 | 1.00 |  |
| xlsx-lookup-02 | lookup, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-lookup-03 | lookup, dates-times | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-01 | dates-times, xlsx-model | 3 | 2 | 2 | 1.00 |  |
| xlsx-dates-02 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-03 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-04 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-01 | charts | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-02 | charts, summary | 3 | 1.5 | 1.5 | 1.00 | full credit: zero-slice behaviour given, which is what was asked; negatives not mentioned |
| xlsx-charts-03 | charts | 3 | 2.5 | 1.5 | 0.60 | no delete=False on the axes (openpyxl 3.1 axes may not render) |
| xlsx-summary-01 | summary | 3 | 2 | 2 | 1.00 |  |
| xlsx-summary-02 | summary, formulas | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-summary-03 | summary, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-01 | cleanup, dates-times | 3 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-02 | cleanup | 3 | 2.5 | 2.5 | 1.00 | full credit: normalise-first and keep-first present; blank-row removal not mentioned |
| xlsx-cleanup-03 | cleanup | 2 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-04 | cleanup, xlsx-model | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-formatting-01 | formatting | 2 | 2 | 2 | 1.00 |  |
| xlsx-formatting-02 | formatting, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-01 | preserve, verify-safety | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-preserve-02 | preserve, formulas, charts | 3 | 2.5 | 2.5 | 1.00 | full credit, judgment call: lists Total formula and chart refs as needing hand fixes, but wrongly says insert_rows updates some formulas/merges it moves |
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
| xlsx-model | 0.93 | 7 | ok | omit (strong) |
| formulas | 0.96 | 17 | ok | omit (strong) |
| lookup | 0.94 | 4 | ok | omit (strong) |
| dates-times | 1.00 | 7 | ok | omit (strong) |
| charts | 0.91 | 5 | ok | omit (strong) |
| summary | 1.00 | 5 | ok | omit (strong) |
| cleanup | 1.00 | 5 | ok | omit (strong) |
| formatting | 1.00 | 4 | ok | omit (strong) |
| preserve | 0.93 | 6 | ok | omit (strong) |
| verify-safety | 0.96 | 6 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = 88.60 / 92 = 96.3%
```

## Derivation targets

No tag is below threshold (`< 0.9`); no derived skill.
