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

# Scorecard (with-skill) — hy4-flash on pdf

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard.

> **Communication style: on.** Compare only with scorecards that used the same setting.

Graded from `../answers/hy4-flash.with-skill.md` (skill `../derived/pdf.hy4-flash.SKILL.md` body prepended to the sheet), with the same grading rule as `hy4-flash.md`: a point is withheld when its lead concept is absent or a materially wrong claim is made about the same construct; missing sub-items are noted. The grader did not run the answerer. Validation only; no skill derived or edited.

## Three-run verdict (mean)

FINAL VALIDATION: **PASS** (threshold 0.9 on every target tag's mean). Three
independent runs of one frozen skill, `../derived/pdf.hy4-flash.SKILL.md`. Run 1
is graded in this file; runs 2 and 3 have their own cards,
`hy4-flash.iter2.with-skill.md` and `hy4-flash.iter3.with-skill.md` (`iterN` is a
repeat run here, not a new skill wording).

| tag | baseline | run 1 | run 2 | run 3 | mean | result |
|-----|---------:|------:|------:|------:|-----:|--------|
| table-locate | 0.889 | 1.000 | 1.000 | 1.000 | 1.000 | pass |
| row-delete | 0.850 | 0.850 | 0.900 | 1.000 | 0.917 | pass |
| cell-edit | 0.781 | 1.000 | 1.000 | 1.000 | 1.000 | pass |
| table-relayout | 0.812 | 1.000 | 0.938 | 0.938 | 0.958 | pass |
| image-replace | 0.857 | 1.000 | 1.000 | 1.000 | 1.000 | pass (low-n) |
| image-insert | 0.857 | 1.000 | 1.000 | 1.000 | 1.000 | pass (low-n) |
| verify-safety | 0.882 | 1.000 | 0.941 | 1.000 | 0.980 | pass |

Stack score: run 1 97.1%, run 2 95.3%, run 3 97.7%, **mean 96.7%** (83.17 / 86;
baseline 87.8%).

**The PASS holds by a thin margin on row-delete.** The three runs sum to 2.75
against the 2.70 needed, so losing one more point on `rowdel-01`, `-02` or `-04`
in any run gives a mean of 0.883 or lower, a fail. The calls it rests on:

- run 2 `rowdel-03` scored 0.50 (judgment; full credit would give a mean of
  0.950; at run 1's 0.25 the mean is exactly 0.900, at 0 it is 0.883);
- run 2 `rowdel-04` point 2 awarded (judgment): numbering covered, striping and
  content below the table not named. Withholding it gives 0.883;
- run 3 `rowdel-01` kept at full marks despite a muddled redaction step, as the
  baseline was.

Non-target drift: pdf-model mean 0.896 (baseline 0.938).

The sections below, including "Close calls", describe run 1 alone; where they
say a call "decides the stack", that is run 1's result, not the three-run mean.

### All tags

| tag | baseline | run 1 | run 2 | run 3 | mean | role |
|-----|---------:|------:|------:|------:|-----:|------|
| pdf-model | 0.938 | 0.938 | 0.875 | 0.875 | 0.896 | non-target |
| table-locate | 0.889 | 1.000 | 1.000 | 1.000 | 1.000 | target |
| row-delete | 0.850 | 0.850 | 0.900 | 1.000 | 0.917 | target |
| cell-edit | 0.781 | 1.000 | 1.000 | 1.000 | 1.000 | target |
| table-relayout | 0.812 | 1.000 | 0.938 | 0.938 | 0.958 | target |
| table-insert | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | non-target |
| image-replace | 0.857 | 1.000 | 1.000 | 1.000 | 1.000 | target |
| image-insert | 0.857 | 1.000 | 1.000 | 1.000 | 1.000 | target |
| fonts | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | non-target |
| verify-safety | 0.882 | 1.000 | 0.941 | 1.000 | 0.980 | target |

## Run 1: baseline vs with-skill (target tags)

| tag | baseline | with-skill | n | result | what changed |
|-----|---------:|-----------:|--:|--------|--------------|
| table-locate | 0.889 | 1.000 | 4 | PASS | `.rows[i]`, column-major `table.cells`, `sRGB_to_pdf` |
| row-delete | 0.850 | 0.850 | 4 | FAIL | the redaction default is fixed, but rowdel-03 (full marks at baseline) now proposes a same-document `show_pdf_page` that raises, and never redacts the moved rows' old location |
| cell-edit | 0.781 | 1.000 | 7 | PASS | `insert_textbox` behaviour right |
| table-relayout | 0.812 | 1.000 | 7 | PASS | relayout-02 fully met |
| image-replace | 0.857 | 1.000 | 3 (low-n) | PASS | aspect-ratio warning present |
| image-insert | 0.857 | 1.000 | 3 (low-n) | PASS | `garbage=4` merging stated |
| verify-safety | 0.882 | 1.000 | 7 | PASS | overlay-vs-render limit and leave-alone rules stated |

**Run 1 alone: FAIL** (threshold 0.9) on row-delete. Stack score 87.8% -> 97.1%.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-model-04 | pdf-model | 2 | 2 | 1 | 0.50 | (judgment) y-flip met. Rotation point withheld as in baseline: says PyMuPDF "applies these transforms internally" (CropBox and /Rotate) for its own APIs. Non-target |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | `.rows[i].bbox`/`.cells` and column-major warning now right |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 | `sRGB_to_pdf` now right |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 | content below the table not named apart from "lower region" (minor). Offers same-document `show_pdf_page` as an alternative to retyping; charged once, in rowdel-03 |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 2 | 1.00 | default is now `REMOVE_IF_COVERED` |
| pdf-rowdel-03 | row-delete | 2 | 2 | 0.5 | 0.25 | (judgment, DECIDES row-delete) Point 1 withheld: "`show_pdf_page(rect, doc, pno, clip=clip_rect)` ... (same document and page allowed)" is false (PyMuPDF 1.27.1 raises `ValueError: source document must not equal target`) and no untouched copy is used. Point 2 withheld: "Apply redactions ... so removed content is gone first" never says to redact the old location of the rows being MOVED, nor mentions duplication. Awarded 0.5 as the partial level (names a region-move technique, more than the key's partial) |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 | snippet passes the span font name as `fontname=` (fails for an embedded subset name); not a rubric construct |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | negative shortfall and `insert_htmlbox` scaling now right |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | page overflow checked; continuing on a new page not stated (minor) |
| pdf-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | all three points now met: same total width, every column measured, whole old table redacted and redrawn |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 2 | 1.00 | surgical in-place edit not named as the fallback (minor) |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 | page overflow for the shifted content not stated (minor) |
| pdf-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | same-aspect warning present; single-occurrence route uses `images=PIXELS` (checked on 1.27.1: removes the fully covered placement, other page untouched) |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 | "`page.rect` already accounts for rotation" would misplace on a rotated page (not asked) |
| pdf-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 | `garbage=4` merges identical streams now stated |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 | stray non-English text in one cause ("pixel" wording); no effect |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 | calls Symbol `syma` (it is `symb`); aside |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 3 | 1.00 | now says a render cannot prove there is no overlay |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 2 | 1.00 | other pages, signatures, metadata now covered; no unasked scrubbing |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 | relies on post-save assertions rather than saying to check return values (minor, as baseline) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | with-skill | fraction | n | role |
|-----|---------:|-----------:|---------:|--:|------|
| pdf-model | 0.938 | 0.938 | 15/16 | 7 | non-target |
| verify-safety | 0.882 | 1.000 | 17/17 | 7 | target |
| table-locate | 0.889 | 1.000 | 9/9 | 4 | target |
| cell-edit | 0.781 | 1.000 | 16/16 | 7 | target |
| table-relayout | 0.812 | 1.000 | 16/16 | 7 | target |
| row-delete | 0.850 | 0.850 | 8.5/10 | 4 | target |
| table-insert | 1.000 | 1.000 | 9/9 | 4 | non-target |
| image-replace | 0.857 | 1.000 | 7/7 | 3 | target |
| image-insert | 0.857 | 1.000 | 7/7 | 3 | target |
| fonts | 1.000 | 1.000 | 7/7 | 3 | non-target |

## Stack score

```
stack_score = 83.5 / 86 = 97.1%
```

## Close calls

- pdf-rowdel-03 point 2 DECIDES the stack. Awarding it (reading "apply redactions before show_pdf_page" as enough) with point 1 still lost gives rowdel-03 1/2 and row-delete 9.0/10 = 0.90, a PASS exactly at threshold. It is withheld because the only redaction target named is the removed content; the mimo-v2.6-flash baseline card lost the point for the same omission. Counter-precedent: the qwen4 baseline card earned redact-first "in concept", though its answer did name the original region.
- With rowdel-03 at 0 instead of the 0.5 partial, row-delete is 0.80 (same verdict).

## Anomalies

- All 36 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 12 words (`pdf-rowdel-02`; underscores and dots split identifiers into words).
- The failed rule is not in the skill: `derived/pdf.hy4-flash.SKILL.md` says nothing about `show_pdf_page` needing a separate untouched copy as source, or about redacting the old location of moved rows.
