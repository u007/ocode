---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
variant: with-skill
---

# Scorecard (with-skill) — hy4-flash on pdf

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard.

> **Communication style: on.** Compare only with scorecards that used the same setting.

Graded from `../answers/hy4-flash.with-skill.md` against `questions.yaml`, same
rule as `hy4-flash.md`: a point is withheld when its lead concept is absent or a
materially wrong claim is made about the same construct. Only the target tags
(`row-delete`, `cell-edit`, `verify-safety`) were graded, so there is no stack
score. The grader did not run the answerer. It had read the previous with-skill
card (2026-12-24, earlier skill) before grading, so grading is not blind.
`hy4-flash.iter2.with-skill.md` and `.iter3.` belong to that earlier run and are
not part of this verdict.

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | n | result |
|-----|---------:|-----------:|--:|--------|
| row-delete | 0.850 | 0.900 | 4 | PASS (exactly at threshold) |
| cell-edit | 0.844 | 1.000 | 7 | PASS |
| verify-safety | 0.882 | 1.000 | 7 | PASS |

**Overall: PASS** (threshold 0.9 on every target tag). One run.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 | (judgment) step 6 suggests same-document `show_pdf_page` of a region it has just redacted; charged once, in rowdel-03 |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 2 | 1.00 |  |
| pdf-rowdel-03 | row-delete | 2 | 2 | 1 | 0.50 | point 1 withheld: `show_pdf_page(..., doc, pno, clip=...)` with the page's own document raises `ValueError: source document must not equal target` (checked, 1.27.1); no untouched copy is taken before redacting. Point 2 met (redact first or get duplicates) |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | (judgment) striping not named |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 | (judgment) right-aligns to `cell_x1 - pad`, not the old value's right edge |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 | (judgment) wrong aside: a too-tight rect leaves "stray strokes"; any overlap removes the whole character (checked, 1.27.1) |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 | verifying one image at the rect not stated (minor) |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 3 | 1.00 |  |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 |  |

Fractions: row-delete 9/10, cell-edit 16/16, verify-safety 17/17.

## Close calls

- row-delete has no margin. Charging the `show_pdf_page` error in rowdel-01 as
  well, or withholding rowdel-04 point 2, gives 0.800 (FAIL).
- cell-edit holds if either cell-01 or cell-02 loses a point (0.938), but fails
  if both do (0.875).
- The skill says nothing about `show_pdf_page` needing a separate untouched copy
  of the document as its source.
