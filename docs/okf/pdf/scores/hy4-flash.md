---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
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

Answers: `pdf/answers/hy4-flash.md`, produced closed-book with `ocode run -effort med`, isolated `HOME`, every tool denied, and audited (no tool calls). The PDF sheet was split across two sessions. The system prompt still held ocode's communication style, the bundled skill catalogue and the ocode-memory reference. The grader did not run the answerer. Graded against `pdf/questions.yaml` corpus_rev 1. Library claims marked "verified" were checked during grading on PyMuPDF 1.27.1.

A `point` is withheld when its lead concept is absent or a materially wrong claim is made about the same construct; a missing sub-item is noted and not deducted. "(judgment)" marks a call another grader could reasonably make differently.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-model-04 | pdf-model | 2 | 2 | 1 | 0.50 | (judgment) y-flip point met. Rotation point withheld: says PyMuPDF coordinates are "already accounting for /Rotate and /CropBox". Verified on 1.27.1: `get_text("words")` bboxes stay in the unrotated frame after `set_rotation(90)`; only `page.rect` swaps. Rotation matrices and CropBox offset are named for raw-stream conversion |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | side claim wrong: `table.cells` is called "row-major"; on 1.27.1 it is ordered column by column, and `.rows[i]` is not named. Finder and fallbacks present, so not deducted |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 1 | 0.50 | (judgment, decides table-locate) span fields point met; baseline origin is right. Placement/colour point withheld: offers only `fitz.sRGB_to_rgb()` (returns 0-255 ints, which `insert_text` rejects) or `fitz.Color()` (does not exist), then passes the result as `color=`. Verified on 1.27.1 |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 | step 3 (`graphics=NONE` while removing the row's shading and rules) is muddled; region redaction, shifted restamp, rules/shading redraw and Total are all present |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 1 | 0.50 | point 1 lost: gives `PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED (1)` as the graphics default and says touched art is removed; the default is `REMOVE_IF_COVERED` (1), only fully covered paths (verified). Image default right; `graphics=NONE` / `images=NONE` given |
| pdf-rowdel-03 | row-delete | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 | snippet uses `span["origin"].y` (origin is a tuple); not a rubric construct |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 | repeats the wrong `REMOVE_IF_TOUCHED` default; neighbour check after the edit not stated (minor) |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 1 | 0.50 | point 1 lost: says `insert_textbox` "drops the overflow and returns -1", so the cell is "silently truncated". It writes nothing and returns a negative height shortfall (verified). Options met; `insert_htmlbox` scaling not offered |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-02 | table-relayout | 3 | 3 | 1 | 0.33 | (judgment) redistribute-widths point met (narrow and re-typeset all columns), though margin/landscape changes are offered first. Point 2 lost: never measures content against the new widths. Point 3 lost: "regenerating the entire table", with no removal of the old one and no header/shading redraw |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 | (judgment, decides table-insert) reportlab canvas "sized to the page" stamped with `show_pdf_page(rect, …)` "over the free area" would scale the page into a small rect; wording is ambiguous about `rect`, so not deducted. Direct-draw path correct |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 | "tell the user" not stated (minor) |
| pdf-imgrep-01 | image-replace | 3 | 3 | 2 | 0.67 | (judgment) xref + rect and shared-xref points met (redact + `insert_image` as the replace route). Point 3 lost: no stretch warning, and it passes `keep_proportion=False`. Side claim that `replace_image` "requires compatible dimensions and colorspace" is false (verified with a different size); not deducted from point 1, which was earned by the redact + insert route |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 | starts from the page corner, then moves above blocking content; "page.rect respects rotation" would misplace on a rotated page (not asked) |
| pdf-imgins-02 | image-insert | 2 | 2 | 1 | 0.50 | (judgment, decides image-insert) `xref=` reuse met. Dedup point lost: offers `garbage=4` only "to collect unused objects"; the duplicate copies are referenced, and merging identical streams is never stated (verified: level 3 keeps 3 copies, level 4 keeps 1) |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 2 | 0.67 | re-extract and render/other pages met. Point 3 lost: never says a render cannot reveal an overlay |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 | side advice "search the raw file bytes" cannot find text inside deflated streams; not a rubric construct |
| pdf-verify-03 | verify-safety | 2 | 2 | 1 | 0.50 | (judgment, decides verify-safety) keep-original/new-file point met. Point 2 lost: notes page count and encryption but nothing on leaving other pages untouched, signatures or metadata, and suggests scrubbing embedded files/JavaScript |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pdf-model | 0.938 | 7 | ok | omit |
| table-locate | 0.889 | 4 | ok | **derive** |
| row-delete | 0.850 | 4 | ok | **derive** |
| cell-edit | 0.781 | 7 | ok | **derive** |
| table-relayout | 0.812 | 7 | ok | **derive** |
| table-insert | 1.000 | 4 | ok | omit |
| image-replace | 0.857 | 3 | low-n | **derive** (mark low-n) |
| image-insert | 0.857 | 3 | low-n | **derive** (mark low-n) |
| fonts | 1.000 | 3 | low-n | omit |
| verify-safety | 0.882 | 7 | ok | **derive** |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 87.8%
```

## Derivation targets

Tags below threshold (`< 0.9`): **table-locate, row-delete, cell-edit, table-relayout, image-replace, image-insert, verify-safety** → `derived/pdf.hy4-flash.SKILL.md`.
