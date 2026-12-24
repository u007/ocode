---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: xlsx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
---

# Scorecard — hy4-flash on xlsx

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Answers: `../answers/hy4-flash.md`, produced closed-book by `ocode run -effort med` (`opencode-go/hy4-flash`) in an isolated
`HOME` with every tool denied, audited to zero tool calls. The system prompt still held
ocode's communication style, the bundled skill catalogue and the ocode-memory reference.
The grader did not run the answerer. Graded against `questions.yaml` corpus_rev 1.
The sheet was split in two. The first half's first reply was only a fake tool-call envelope, so
it was re-asked with a one-line no-tools note; those 19 records carry `delivery: no-tools-line`.
The live probe tasks (`../probe/`) were NOT run, so this is a closed-book score only.

Grading rule: a `point` whose core concept is present earns full credit (minor missing
sub-items are noted); a `point` accompanied by a materially wrong claim about the same
construct earns 0 and is marked "(judgment)"; other wrong asides are noted, not deducted.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| xlsx-model-01 | xlsx-model, formulas | 3 | 2 | 2 | 1.00 |  |
| xlsx-model-02 | xlsx-model, verify-safety | 3 | 2.5 | 2.5 | 1.00 |  |
| xlsx-model-03 | xlsx-model | 2 | 2.5 | 2.5 | 1.00 |  |
| xlsx-model-04 | xlsx-model, formulas, lookup | 3 | 2.5 | 2 | 0.80 | `_xlfn.` prefix met. Version limits met without naming XLOOKUP (older Excel / recalc engine, dynamic arrays, legacy equivalents) (judgment). English names and comma separators missing |
| xlsx-formulas-01 | formulas, summary | 3 | 2 | 2 | 1.00 | argument order right; SUMIFS uses bare `Ledger!D:D` ... `B1`, no `$` (minor, see close calls) |
| xlsx-formulas-02 | formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-formulas-03 | formulas | 3 | 2 | 2 | 1.00 |  |
| xlsx-formulas-04 | formulas, dates-times | 3 | 2.5 | 2.5 | 1.00 | order Absent > Late > No check-out > OK with strict `>`; `Settings!B1` left relative, would drift on fill-down (minor) |
| xlsx-formulas-05 | formulas, verify-safety | 2 | 2 | 2 | 1.00 | "in a copy" not stated (minor) |
| xlsx-formulas-06 | formulas, preserve | 2 | 2 | 1 | 0.50 | point 1 lost: says Excel normally expands the SUM to D10 when a row is inserted at row 10 (it does not). Table / separate-total designs met. Aside: a `D4:D1000` range would be circular with the total inside it |
| xlsx-lookup-01 | lookup | 3 | 2 | 2 | 1.00 | whole-column `Roster!A:C` without `$` (minor; same text scored full in the deepseek-v4.1-flash card) |
| xlsx-lookup-02 | lookup, formulas | 2 | 2 | 2 | 1.00 | `_xlfn.` not repeated here (stated in model-04) |
| xlsx-lookup-03 | lookup, dates-times | 2 | 2 | 2 | 1.00 |  |
| xlsx-dates-01 | dates-times, xlsx-model | 3 | 2 | 2 | 1.00 |  |
| xlsx-dates-02 | dates-times, formulas | 2 | 2 | 2 | 1.00 | "format as number, not time" missing (minor) |
| xlsx-dates-03 | dates-times, formulas | 2 | 2 | 2 | 1.00 | money rounding not mentioned (minor) |
| xlsx-dates-04 | dates-times, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-01 | charts | 2 | 2 | 2 | 1.00 |  |
| xlsx-charts-02 | charts, summary | 3 | 1.5 | 1.5 | 1.00 | negative values not mentioned (minor) |
| xlsx-charts-03 | charts | 3 | 2.5 | 1.5 | 0.60 | no `x_axis.delete = False` / `y_axis.delete = False` (openpyxl 3.1 axes may not render) |
| xlsx-summary-01 | summary | 3 | 2 | 2 | 1.00 | (judgment) calls the SUMIFS grid both "values recalculate" and a "static grid"/"fixed summary"; live-vs-static and not-a-real-pivot are present |
| xlsx-summary-02 | summary, formulas | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-summary-03 | summary, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-01 | cleanup, dates-times | 3 | 2 | 2 | 1.00 |  |
| xlsx-cleanup-02 | cleanup | 3 | 2.5 | 2.5 | 1.00 | blank-row removal not mentioned (minor) |
| xlsx-cleanup-03 | cleanup | 2 | 2 | 2 | 1.00 | muddled title() examples; acronym, whitespace and canonical-map concepts present |
| xlsx-cleanup-04 | cleanup, xlsx-model | 2 | 1.5 | 1.5 | 1.00 |  |
| xlsx-formatting-01 | formatting | 2 | 2 | 2 | 1.00 |  |
| xlsx-formatting-02 | formatting, formulas | 2 | 2 | 2 | 1.00 |  |
| xlsx-preserve-01 | preserve, verify-safety | 3 | 2.5 | 2.5 | 1.00 | overclaims that validations, names and comments can be lost (hedged "can lose or alter"); fallback offered is Excel rather than XML/LibreOffice |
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
| xlsx-model | 0.97 | 7 | ok | omit |
| formulas | 0.96 | 17 | ok | omit |
| lookup | 0.94 | 4 | ok | omit |
| dates-times | 1.00 | 7 | ok | omit (strong) |
| charts | 0.91 | 5 | ok | omit |
| summary | 1.00 | 5 | ok | omit (strong) |
| cleanup | 1.00 | 5 | ok | omit (strong) |
| formatting | 1.00 | 4 | ok | omit (strong) |
| preserve | 0.93 | 6 | ok | omit |
| verify-safety | 1.00 | 6 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

- xlsx-model: 17.40 / 18 = 0.967
- formulas: 39.40 / 41 = 0.961
- lookup: 9.40 / 10 = 0.940
- dates-times: 17.00 / 17 = 1.000
- charts: 11.80 / 13 = 0.908
- summary: 13.00 / 13 = 1.000
- cleanup: 12.00 / 12 = 1.000
- formatting: 7.00 / 7 = 1.000
- preserve: 14.00 / 15 = 0.933
- verify-safety: 15.00 / 15 = 1.000

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 89.20 / 92 = 97.0%
```

## Close calls

- formulas-01 / lookup-01: both rubrics say "absolute ranges" and the answer writes whole-column
  refs without `$`. Both are single-cell questions and are awarded. Withholding both points would
  put summary at 0.88 and lookup at 0.79 (both below threshold).
- model-04: the older-Excel point is awarded without the name XLOOKUP. Withholding it would put
  lookup at 0.82 (below threshold).
- preserve-01: the fallback point is awarded for Excel automation plus reporting what cannot be
  guaranteed. Withholding it would put preserve at 0.89 (below threshold).
- summary-01: withholding point 2 would put summary at 0.88 (below threshold).
- charts sits just above threshold (0.91); one more lost half point on a charts question would
  put it below.

## Derivation targets

No tag is below threshold (`< 0.9`); no derived skill.
