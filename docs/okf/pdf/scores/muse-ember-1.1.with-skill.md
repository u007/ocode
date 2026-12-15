---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
validation: with-skill
---

# Scorecard (with skill) — muse-ember-1.1 on pdf

> Valid ONLY for `muse-ember-1.1` @ `1.1`. Validation run of
> `derived/pdf.muse-ember-1.1.SKILL.md`. No new skill derived.

## Provenance

Answers: `pdf/answers/muse-ember-1.1.with-skill.md`, graded as-is; the grader did not run the answerer and did not
inspect its session. Graded against `pdf/questions.yaml` corpus_rev 1 with the same rule as the baseline
`scores/muse-ember-1.1.md`: a core concept earns the point (minor gaps noted); a point stated with a materially
wrong claim about the same construct earns 0, "(judgment)". Blank notes mean the point set was met.

Target tags (baseline < 0.9): **pdf-model, table-locate, row-delete, cell-edit, table-relayout, image-replace, image-insert, verify-safety**.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 | compression, glyph codes, TJ split, encodings all present |
| pdf-model-04 | pdf-model | 2 | 2 | 1 | 0.50 | (judgment) rotation point met: word boxes do not move on `/Rotate`, matrices named (baseline error gone). y-flip point withheld: never states that raw PDF space is bottom-left y-up, and treats raw content-stream coordinates as needing only a box offset (the baseline answer stated the flip). The offset-CropBox claim was checked on 1.27.1 and holds |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | says to use drawn lines for tables "without detectable ruling" (muddled aside); words fallback present |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 | uniqueness check not stated (minor) |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 | x1 used as is; padding not subtracted again (baseline error gone) |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 | redacts deleted row plus every region restamped (baseline loss recovered); content below the table only implied (minor) |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 2 | 1.00 | three defaults and `PDF_REDACT_LINE_ART_NONE` now correct |
| pdf-rowdel-03 | row-delete | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | content below the table not mentioned (minor) |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 | x = old x1 - width, no second padding subtraction |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 | "cover complete cell interior" rather than inset; neighbours verified (minor) |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | all-or-nothing and negative return correct |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 | "use span origin" not restated (minor) |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | Total recompute and striping not mentioned (minor) |
| pdf-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | measures at new widths, redacts whole old table |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 2 | 1.00 | asks for the original source first |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 | aside: `insert_pdf` cannot place a clip into a rect; `show_pdf_page` is the primary and correct call |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | aside: "redact the whole old table region" when drawing a new table |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | `page.replace_image`, shared xref, aspect ratio |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 | annotation appearance not named (minor) |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 | xref reuse and `garbage=4` |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 | flag bit value not given (minor) |
| pdf-verify-01 | verify-safety | 3 | 3 | 3 | 1.00 | states a render cannot catch an overlay; other pages checked |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 | checking return values not explicit (minor, as baseline) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | baseline | target |
|-----|---------:|--:|-------|---------:|--------|
| pdf-model | 0.94 | 7 | ok | 0.88 | yes |
| table-locate | 1.00 | 4 | ok | 0.89 | yes |
| row-delete | 1.00 | 4 | ok | 0.75 | yes |
| cell-edit | 1.00 | 7 | ok | 0.78 | yes |
| table-relayout | 1.00 | 7 | ok | 0.69 | yes |
| table-insert | 1.00 | 4 | ok | 1.00 | no |
| image-replace | 1.00 | 3 | low-n | 0.71 | yes |
| image-insert | 1.00 | 3 | low-n | 0.86 | yes |
| fonts | 1.00 | 3 | low-n | 1.00 | no |
| verify-safety | 1.00 | 7 | ok | 0.88 | yes |

- pdf-model: (3 + 3 + 2 + 1 + 2 + 2 + 2) / 16 = 15 / 16 = 0.938
- table-locate: (3 + 2 + 2 + 2) / 9 = 9 / 9 = 1.000
- row-delete: (3 + 3 + 2 + 2) / 10 = 10 / 10 = 1.000
- cell-edit: (2 + 3 + 3 + 2 + 2 + 2 + 2) / 16 = 16 / 16 = 1.000
- table-relayout: (2 + 2 + 3 + 3 + 2 + 2 + 2) / 16 = 16 / 16 = 1.000
- table-insert: (2 + 3 + 2 + 2) / 9 = 9 / 9 = 1.000
- image-replace: (3 + 2 + 2) / 7 = 7 / 7 = 1.000
- image-insert: (3 + 2 + 2) / 7 = 7 / 7 = 1.000
- fonts: (3 + 2 + 2) / 7 = 7 / 7 = 1.000
- verify-safety: (3 + 2 + 2 + 3 + 3 + 2 + 2) / 17 = 17 / 17 = 1.000

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 85.00 / 86 = 98.8%
```

Baseline 83.1%. Lost weight: model-04 1.

## Baseline vs with-skill (target tags, threshold 0.90)

| tag | baseline | with-skill | delta | result |
|-----|---------:|-----------:|------:|--------|
| pdf-model | 0.88 | 0.94 | +0.06 | PASS |
| table-locate | 0.89 | 1.00 | +0.11 | PASS |
| row-delete | 0.75 | 1.00 | +0.25 | PASS |
| cell-edit | 0.78 | 1.00 | +0.22 | PASS |
| table-relayout | 0.69 | 1.00 | +0.31 | PASS |
| image-replace | 0.71 | 1.00 | +0.29 | PASS |
| image-insert | 0.86 | 1.00 | +0.14 | PASS |
| verify-safety | 0.88 | 1.00 | +0.12 | PASS |

## What moved, by digest item

| baseline loss | digest item / section | with-skill |
|---|---|---|
| model-04 rotation frame | 1 | rotation point recovered; y-flip point newly lost. Neither item 1 nor the pdf-model section says raw PDF space is bottom-left y-up |
| locate-04, cell-01 right edge | 2 | recovered |
| rowdel-01 moving region not redacted | 4 | recovered |
| rowdel-02 defaults and constant name | 3 | recovered |
| cell-03 `insert_textbox` | 5 | recovered |
| relayout-02 measure and redraw | 7 | recovered |
| relayout-03 regenerate from source | pdf-model section | recovered |
| imgrep-01 `update_image`, aspect | 6 | recovered |
| imgins-02 dedup save | image-insert section | recovered |
| verify-01, verify-03 | 8 / verify-safety | recovered |

No target tag fails and no directive needed for a lost point went unabsorbed; the one lost point is something the
skill does not say. A possible sharpening, not applied: add "raw PDF user space is bottom-left, y-up" to item 1.

## Verdict

PASS: every target tag >= 0.90.

## Anomalies

- No truncation seen; ids match `questions.yaml` one to one, in order.
- Longest word run shared with a reference answer: 9 words (`pdf-imgrep-02`). No contamination signal. Echoes of skill
  wording are expected absorption.
- Skill procedure bleeds into unrelated answers (the row-move steps in `pdf-model-01`, "redact the old table" in
  `pdf-tblins-02`). Not penalised by the rubric.
