---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: docx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
variant: with-skill
---

# Scorecard (with-skill) — hy4-flash on docx

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard.

> **Communication style: on.** Compare only with scorecards that used the same setting.

Graded from `../answers/hy4-flash.with-skill.md` (skill `../derived/docx.hy4-flash.SKILL.md` body prepended to the sheet), with the same grading rule as `hy4-flash.md`: a point is withheld when its lead concept is absent or a materially wrong claim is made about the same construct; missing sub-items are noted. The grader did not run the answerer. Validation only; no skill derived or edited.

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill | n | result | what changed |
|-----|---------:|-----------:|--:|--------|--------------|
| row-delete | 0.833 | 1.000 | 4 | PASS | states that Word reflows the rows below |
| cell-edit | 0.722 | 1.000 | 4 | PASS | `pPr` loss and number format now stated |
| image-replace | 0.889 | 1.000 | 4 | PASS | `part.get_or_add_image` returning `(rId, image)` |

**Validation: PASS** (threshold 0.9). Stack score 91.3% -> 100.0%.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 |  |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 | now states flow layout: following rows move up |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 2 | 1.00 | promotes the next cell to `restart`; moving the merged content not stated (minor, as in earlier cards) |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | headers/footers not named in the absence check (minor) |
| docx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 | `w:pPr` now correctly listed as lost |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 2 | 1.00 | number format, separators, currency and alignment now kept |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 2 | 1.00 | "remove w:del content" covers the old value; no explicit `w:delText` check (minor) |
| docx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | writes through existing first runs; banding not named (minor). Aside lists "widths" among what `add_row()` does not copy (it sets `tcW` from the grid) |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 3 | 1.00 | `rId, image = part.get_or_add_image(path)`; checks `r:embed`/`r:link` before `drop_rel` |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | non-existent `get_or_add_image_part` gone |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 | aside: says python-docx reads `.dotx`/`.docm` too (`Document()` rejects those content types); not a rubric construct |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 |  |
| docx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | with-skill | fraction | n | role |
|-----|---------:|-----------:|---------:|--:|------|
| docx-model | 0.941 | 1.000 | 17/17 | 7 | non-target |
| table-locate | 0.929 | 1.000 | 14/14 | 6 | non-target |
| table-relayout | 0.929 | 1.000 | 14/14 | 6 | non-target |
| row-delete | 0.833 | 1.000 | 9/9 | 4 | target |
| cell-edit | 0.722 | 1.000 | 9/9 | 4 | target |
| verify-safety | 1.000 | 1.000 | 13/13 | 6 | non-target |
| table-insert | 1.000 | 1.000 | 7/7 | 3 | non-target |
| image-replace | 0.889 | 1.000 | 9/9 | 4 | target |
| image-insert | 1.000 | 1.000 | 5/5 | 2 | non-target |
| legacy-doc | 1.000 | 1.000 | 6/6 | 3 | non-target |

## Stack score

```
stack_score = 69 / 69 = 100.0%
```

## Close calls

- docx-rowdel-02 (content of the merged cell not moved) and docx-cell-03 (no explicit `w:delText` check) are treated as minor missing sub-items, as earlier cards did. Withholding either would put its target tag at 8/9 = 0.89.

## Anomalies

- All 29 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 10 words (`docx-relayout-01`; underscores and dots split identifiers into words).
