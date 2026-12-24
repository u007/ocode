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

# Scorecard — hy4-flash on pdf (with skill, independent run 3)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

VALIDATION, independent run 3 of 3 of the same frozen skill,
`../derived/pdf.hy4-flash.SKILL.md`. It is not a different skill wording.
Graded from `../answers/hy4-flash.iter3.with-skill.md`, question by question, at the
strictness of `hy4-flash.md` and run 1 (36 of 36 ids matched). The verdict is
taken on the three-run mean in `hy4-flash.with-skill.md`.

## Target tags: baseline vs this run

| tag | baseline | run 3 |
|-----|---------:|------:|
| table-locate | 0.889 | 1.000 |
| row-delete | 0.850 | 1.000 |
| cell-edit | 0.781 | 1.000 |
| table-relayout | 0.812 | 0.938 |
| image-replace | 0.857 | 1.000 |
| image-insert | 0.857 | 1.000 |
| verify-safety | 0.882 | 1.000 |

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-model-04 | pdf-model | 2 | 2 | 1 | 0.50 | y-flip met. Rotation point withheld as before: "with /Rotate already applied". Non-target |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | words-with-coordinates fallback only implied by the "text" strategy and `get_text("dict")` (minor) |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 | uniqueness check not stated (minor) |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 | (judgment) "maximum x1 ... as the alignment anchor, minus a small right padding" would subtract the padding twice if read literally; wording ambiguous, not deducted. `span["origin"].y` is a tuple (minor) |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 | step 2 muddled (clear everything, then offers `graphics=NONE` when redrawing the grid), as in the baseline; not deducted |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 2 | 1.00 |  |
| pdf-rowdel-03 | row-delete | 2 | 2 | 2 | 1.00 | unmodified copy as source, old region cleared first |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 |  |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 1 | 0.50 | (judgment) fidelity-loss point met. Point 2 lost: in-place editing preferred, regenerating from the original source never named |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | (judgment) writes `doc.replace_image`; the method is on `Page` (checked). Point 1 earned by the redact + `insert_image` route, as the baseline treated its `replace_image` slip |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 | repeats `doc.replace_image` (minor) |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 3 | 1.00 |  |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 2 | 1.00 | `doc.is_signed` does not exist on 1.27.1 (minor) |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 | relies on post-save checks rather than saying to check return values (minor) |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | fraction | n | trust | role |
|-----|---------:|---------:|--:|-------|------|
| table-locate | 1.000 | 9/9 | 4 | ok | target |
| row-delete | 1.000 | 10/10 | 4 | ok | target |
| cell-edit | 1.000 | 16/16 | 7 | ok | target |
| table-relayout | 0.938 | 15/16 | 7 | ok | target |
| image-replace | 1.000 | 7/7 | 3 | low-n | target |
| image-insert | 1.000 | 7/7 | 3 | low-n | target |
| verify-safety | 1.000 | 17/17 | 7 | ok | target |
| pdf-model | 0.875 | 14/16 | 7 | ok | non-target |
| table-insert | 1.000 | 9/9 | 4 | ok | non-target |
| fonts | 1.000 | 7/7 | 3 | low-n | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 84 / 86 = 97.7%
```
