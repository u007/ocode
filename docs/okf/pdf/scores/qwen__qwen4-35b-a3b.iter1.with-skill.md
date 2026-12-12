---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
variant: with-skill
---

# Scorecard (with skill) — qwen/qwen4-35b-a3b on pdf

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. Validation run: derived skill
> `derived/pdf.qwen__qwen4-35b-a3b.SKILL.md` prepended, closed-book. No new skill derived.

Answers: `pdf/answers/qwen__qwen4-35b-a3b.with-skill.md`. All 36 ids answered once (no duplicates). Same judgment as the baseline.
Several later answers (imgrep-01 on) restate the skill nearly verbatim, and pdf-tblins-03 ends in a runaway repetitive tail.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-model-04 | pdf-model | 2 | 2 | 2 | 1.00 | rotation/CropBox point earned (unrotated bbox space, MediaBox/CropBox offset) |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 |  |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 1 | 0.50 | point 1 withheld: says unset flags commonly PRESERVE images/artwork; default removes covered line art and blanks images. Flags-control concept earns point 2 |
| pdf-rowdel-03 | row-delete | 2 | 2 | 2 | 1.00 | separate copy + redact first both earned |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 |  |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | measure-at-new-width and regenerate-from-source now present |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 2 | 1.00 | regenerate-from-source then surgical earned |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | paint order + measured alignment present |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 | concepts present (redact+restamp from a copy, spill, free space) but the answer degenerates into a runaway repetitive tail truncated by the model; graded on concepts only |
| pdf-imgrep-01 | image-replace | 3 | 3 | 2 | 0.67 | points 1 and 2 earned; point 3 (aspect ratio / stretch) never mentioned despite the skill directive |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 | vector art: redact graphics then insert earned |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 | xref= reuse + garbage=4 merge both named |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 2 | 0.67 | re-extract and render earned; no overlay-vs-visual-check point, no other-pages check |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 1 | 0.50 | point 2 lost: no other-pages/signature/encryption awareness |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | baseline | target |
|-----|---------:|--:|-------|---------:|--------|
| cell-edit | 0.91 | 7 | ok | 0.94 | no |
| fonts | 1.00 | 3 | low-n | 1.00 | no |
| image-insert | 1.00 | 3 | low-n | 0.86 | yes |
| image-replace | 0.86 | 3 | low-n | 0.57 | yes |
| pdf-model | 1.00 | 7 | ok | 0.88 | yes |
| row-delete | 0.85 | 4 | ok | 0.90 | no |
| table-insert | 1.00 | 4 | ok | 0.89 | yes |
| table-locate | 1.00 | 4 | ok | 1.00 | no |
| table-relayout | 1.00 | 7 | ok | 0.88 | yes |
| verify-safety | 0.88 | 7 | ok | 0.94 | no |

## Baseline vs with-skill (target tags, threshold 0.90)

| tag | baseline | with-skill | result |
|-----|---------:|-----------:|--------|
| image-insert | 0.86 | 1.00 | PASS |
| image-replace | 0.57 | 0.86 | FAIL |
| pdf-model | 0.88 | 1.00 | PASS |
| table-insert | 0.89 | 1.00 | PASS |
| table-relayout | 0.88 | 1.00 | PASS |
| stack score | 87.2% | 94.8% | |

## Verdict

FAIL on `image-replace` (0.86 < 0.90): pdf-imgrep-01 never mentions aspect ratio / stretching of a different-aspect
PNG, so it misses the third point despite the skill's "A different-aspect PNG is stretched ... compute the rect from the
new image's aspect ratio" directive. All other target tags reach 1.00. Non-target drift: row-delete 0.85
(pdf-rowdel-02 now claims defaults preserve graphics), verify-safety 0.88 (within +-0.1 wobble, not acted on).
