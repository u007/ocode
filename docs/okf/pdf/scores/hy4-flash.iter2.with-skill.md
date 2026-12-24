---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on pdf (with skill, independent run 2)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

VALIDATION, independent run 2 of 3 of the same frozen skill,
`../derived/pdf.hy4-flash.SKILL.md`. It is not a different skill wording.
Graded from `../answers/hy4-flash.iter2.with-skill.md`, question by question, at the
strictness of `hy4-flash.md` and run 1 (36 of 36 ids matched). The verdict is
taken on the three-run mean in `hy4-flash.with-skill.md`.

## Target tags: baseline vs this run

| tag | baseline | run 2 |
|-----|---------:|------:|
| table-locate | 0.889 | 1.000 |
| row-delete | 0.850 | 0.900 |
| cell-edit | 0.781 | 1.000 |
| table-relayout | 0.812 | 0.938 |
| image-replace | 0.857 | 1.000 |
| image-insert | 0.857 | 1.000 |
| verify-safety | 0.882 | 0.941 |

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-model-04 | pdf-model | 2 | 2 | 1 | 0.50 | y-flip met. Rotation point withheld as in baseline and run 1: says that with /Rotate PyMuPDF "reports coordinates in the rotated visual space"; extracted bboxes stay in the unrotated frame. Non-target |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | (judgment) `.rows[i].bbox`/`.cells` and column-major warning right. Also offers `table.cols`, which does not exist on 1.27.1 (checked); not deducted, the row and cell route stands |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 | uniqueness check not stated (minor) |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 | (judgment) leads with `table.cols[j].bbox`, which does not exist on 1.27.1; point 1 earned by the `rows[i].cells` rectangles offered beside it |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 | moved rows' old band is redacted; content below the table not named apart from "lower region" (minor) |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 2 | 1.00 |  |
| pdf-rowdel-03 | row-delete | 2 | 2 | 1 | 0.50 | (judgment) redact-the-old-region point met. Point 1 withheld: signature is `show_pdf_page(..., doc, ...)` from the same document, with a separate instance only "if self-referencing ... causes problems" (it always raises `ValueError`, checked) and never required to be the untouched original. Awarding it gives row-delete 1.000 for this run |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | (judgment, DECIDES row-delete) numbering covered; striping and content below the table not named (minor, as earlier pdf cards treated it). Withholding point 2 would give row-delete 0.800 for this run and a three-run mean of 0.883, a fail |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 | (judgment) right-aligns to `cell.x1 - padding`, not the measured old right edge |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 | neighbour check after the edit not stated (minor) |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 1 | 0.50 | (judgment) fidelity-loss point met. Point 2 lost: prefers in-place editing but never says to regenerate from the original source when one exists (baseline and run 1 did) |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 |  |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 | garbled `page.get_bboxlog().get_image_info(...)` call; vector and locate routes otherwise right |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 | wrong aside: `insert_image` does not return a negative error code, it raises (checked) |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 2 | 0.67 | re-extract and render/other pages met. Point 3 lost, as in the baseline: never says a render cannot reveal an overlay |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 | relies on post-save assertions rather than saying to check return values (minor) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | fraction | n | trust | role |
|-----|---------:|---------:|--:|-------|------|
| table-locate | 1.000 | 9/9 | 4 | ok | target |
| row-delete | 0.900 | 9/10 | 4 | ok | target |
| cell-edit | 1.000 | 16/16 | 7 | ok | target |
| table-relayout | 0.938 | 15/16 | 7 | ok | target |
| image-replace | 1.000 | 7/7 | 3 | low-n | target |
| image-insert | 1.000 | 7/7 | 3 | low-n | target |
| verify-safety | 0.941 | 16/17 | 7 | ok | target |
| pdf-model | 0.875 | 14/16 | 7 | ok | non-target |
| table-insert | 1.000 | 9/9 | 4 | ok | non-target |
| fonts | 1.000 | 7/7 | 3 | low-n | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 82 / 86 = 95.3%
```
