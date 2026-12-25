---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
---

# Scorecard — hy4-flash on pdf

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Rereview; closed-book; isolated HOME, tools denied, hy4-flash tuning skills
disabled; no tool executed. Graded blind to the previous scorecard and skill, except as noted below.
A compound rubric point was withheld when its leading concept was absent or a
materially wrong claim was made about the same construct.

pdf-rowdel-02 and pdf-cell-03 were first scored as full marks and were lowered
after the previous scorecard had been read, once the redaction-default claim was checked (the `insert_textbox` claim was not) on
PyMuPDF 1.27.1. Those two points are therefore not blind.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-model-04 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 |  |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 1 | 0.50 | wrong default: says apply_redactions removes line art that merely touches the rect; the 1.27.1 default is graphics=1 REMOVE_IF_COVERED (verified) |
| pdf-rowdel-03 | row-delete | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 |  |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 1 | 0.50 | negative return and options met for point 2; point 1 lost: says it "draws only what fits" (nothing is written) |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 |  |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 2 | 0.67 | never says a render alone cannot catch an overlay |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 1 | 0.50 | does not mention checking return values; verification of saved output only |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pdf-model | 0.938 | 7 | ok | omit (strong) |
| table-locate | 1.000 | 4 | ok | omit (strong) |
| row-delete | 0.850 | 4 | ok | **derive** |
| cell-edit | 0.844 | 7 | ok | **derive** |
| table-relayout | 0.938 | 7 | ok | omit (strong) |
| table-insert | 1.000 | 4 | ok | omit (strong) |
| image-replace | 1.000 | 3 | low-n | omit (strong) |
| image-insert | 1.000 | 3 | low-n | omit (strong) |
| fonts | 1.000 | 3 | low-n | omit (strong) |
| verify-safety | 0.882 | 7 | ok | **derive** |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 81.50 / 86 = 94.8%
```

## Derivation targets

Tags below threshold (`< 0.9`): **row-delete, cell-edit, verify-safety** → `derived/pdf.hy4-flash.SKILL.md`.
