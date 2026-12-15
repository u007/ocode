---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — muse-ember-1.1 on pdf

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates
> this scorecard — re-benchmark.

## Provenance

Answers: `pdf/answers/muse-ember-1.1.md`, supplied as closed-book output and
graded as-is; the grader did not run the answerer and did not inspect its
session. Graded against `pdf/questions.yaml` corpus_rev 1. Library claims marked "verified on" were checked with PyMuPDF 1.27.1 during grading.

A `point` whose core concept is present earns full credit (minor missing
sub-items are noted). A `point` accompanied by a materially wrong claim about
the same construct earns 0 and is marked "(judgment)".

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 | compression only implied ("must first be decoded") |
| pdf-model-04 | pdf-model | 2 | 2 | 1 | 0.50 | (judgment) y-flip point met. Rotation point withheld: says PyMuPDF coordinates are relative to the displayed page and that insert/draw APIs take display coordinates directly on a `/Rotate` page. Verified on 1.27.1: `get_text("words")` bboxes are identical before and after `set_rotation(90)` (unrotated frame) |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | drawings/shading fallback given; text-alignment detection and words-with-coordinates fallback not named (minor) |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 1 | 0.50 | (judgment) column edges met. Right-align point withheld: takes the values' common max x1 as the alignment edge and then says to subtract the cell padding from it, which shifts new numbers left by the padding |
| pdf-rowdel-01 | row-delete | 3 | 3 | 2 | 0.67 | shifted redraw and Total met. Point 1 lost: redacts only the deleted row, never the region below it that is then restamped one row higher, so that content stays underneath (duplicated) |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 1 | 0.50 | (judgment) point 1 withheld: says intersecting images are removed and that vector graphics *touched* by the rect are removed; defaults are `IMAGE_PIXELS` (blanks pixels) and `LINE_ART_REMOVE_IF_COVERED`. Point 2 met, but writes `PDF_REDACT_LINEART_NONE`, which does not exist on 1.27.1 (`PDF_REDACT_LINE_ART_NONE`) |
| pdf-rowdel-03 | row-delete | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-01 | cell-edit | 3 | 3 | 2 | 0.67 | (judgment) removal and style points met. Right-align point withheld: "ends at the original right-alignment edge minus padding" applies the padding a second time (same error as locate-04) |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 | post-edit neighbour check not stated (minor) |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 1 | 0.50 | point 1 lost: says text that does not fit "may be omitted or incompletely placed"; `insert_textbox` is all-or-nothing, writes nothing and returns a negative number. Options met |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | no explicit redact step; content is moved rather than drawn over |
| pdf-relayout-02 | table-relayout | 3 | 3 | 1 | 0.33 | (judgment) redistribute-widths point met. Point 2 lost: font/padding reduction mentioned, but never measures the widest text at the new widths. Point 3 lost: "redraw the table" with no removal of the old one |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 1 | 0.50 | fidelity risks met; never says to regenerate from the original source, ask whether one exists, or prefer a surgical in-place edit |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-01 | image-replace | 3 | 3 | 1 | 0.33 | shared-xref point met. Point 1 lost: names `doc.update_image(xref, pixmap=…)`, which does not exist on 1.27.1 (`Page.replace_image`). Point 3 lost: no aspect-ratio/stretch caveat |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-imgins-02 | image-insert | 2 | 2 | 1 | 0.50 | xref reuse met; no `garbage=4` / dedup save |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 | no glyph-coverage check (minor) |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 | no "embed a TTF" remedy (minor) |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 2 | 0.67 | re-extract and render met. Point 3 lost: never says a render alone cannot catch an overlay; other pages unchanged not checked |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 1 | 0.50 | keep original / new file met. Point 2 lost: nothing on untouched pages, signatures, encryption or metadata |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 | (judgment) silent failures and verifying the saved output met; checking return values not stated here (minor) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pdf-model | 0.88 | 7 | ok | **derive** |
| table-locate | 0.89 | 4 | ok | **derive** |
| row-delete | 0.75 | 4 | ok | **derive** |
| cell-edit | 0.78 | 7 | ok | **derive** |
| table-relayout | 0.69 | 7 | ok | **derive** |
| table-insert | 1.00 | 4 | ok | omit (strong) |
| image-replace | 0.71 | 3 | low-n | **derive** (low-n) |
| image-insert | 0.86 | 3 | low-n | **derive** (low-n) |
| fonts | 1.00 | 3 | low-n | omit (strong) |
| verify-safety | 0.88 | 7 | ok | **derive** |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

- pdf-model: (3 + 3 + 2 + 1 + 1 + 2 + 2) / 16 = 14 / 16 = 0.875
- table-locate: (3 + 2 + 2 + 1) / 9 = 8 / 9 = 0.889
- row-delete: (2 + 1.5 + 2 + 2) / 10 = 7.5 / 10 = 0.750
- cell-edit: (2 + 1.5 + 2 + 2 + 1 + 2 + 2) / 16 = 12.5 / 16 = 0.781
- table-relayout: (1 + 1 + 3 + 1 + 1 + 2 + 2) / 16 = 11 / 16 = 0.688
- table-insert: (2 + 3 + 2 + 2) / 9 = 9 / 9 = 1.000
- image-replace: (1 + 2 + 2) / 7 = 5 / 7 = 0.714
- image-insert: (3 + 1 + 2) / 7 = 6 / 7 = 0.857
- fonts: (3 + 2 + 2) / 7 = 7 / 7 = 1.000
- verify-safety: (3 + 2 + 2 + 2 + 3 + 1 + 2) / 17 = 15 / 17 = 0.882

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 71.50 / 86 = 83.1%
```

Lost weight: model-04 1, locate-04 1, rowdel-01 1, rowdel-02 1.5, cell-01 1, cell-03 1, relayout-02 2, relayout-03 1, imgrep-01 2, imgins-02 1, verify-01 1, verify-03 1.

## Derivation targets

Tags below threshold (`< 0.9`): **pdf-model** (0.88), **table-locate** (0.89), **row-delete** (0.75), **cell-edit** (0.78), **table-relayout** (0.69), **image-replace** (0.71, low-n), **image-insert** (0.86, low-n), **verify-safety** (0.88) →
`derived/pdf.muse-ember-1.1.SKILL.md`.

- **pdf-model:** treats PyMuPDF coordinates as the rotated, displayed frame; never proposes regenerating from the original source.
- **table-locate:** subtracts cell padding from the existing values' right edge.
- **row-delete / cell-edit:** leaves the to-be-moved region in place under the restamp, misstates the redaction defaults and constant name, thinks `insert_textbox` can write partially.
- **table-relayout:** no width measurement and no removal of the old table on a column add; never proposes regenerating from source.
- **image-replace:** invents `doc.update_image`; no aspect check. **image-insert:** no dedup save.
- **verify-safety:** does not say a render cannot expose overlays; no check of untouched pages, signatures, encryption or metadata.

## Anomalies

- No truncation: every id has a complete answer, and ids match `questions.yaml` one to one.
- Longest word run shared with a reference answer: 8 words (`pdf-locate-02`,
  "and the phrase may occur more than once"). No contamination signal.
