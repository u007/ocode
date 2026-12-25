---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: docx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
---

# Scorecard — hy4-flash on docx

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Rereview; closed-book; isolated HOME, tools denied, hy4-flash tuning skills
disabled; no tool executed. Graded blind to the previous scorecard and skill.
A compound rubric point was withheld when its leading concept was absent or a
materially wrong claim was made about the same construct.


## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 |  |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | does not say Word reflows / no gap to close; only that no renumbering is needed |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 1 | 0.50 | recomputes derived values but not keeping number format or alignment |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | side error: python-docx default template does not contain "Grid Table 4 Accent 1" |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 3 | 1.00 |  |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | side error: offers doc.part.get_or_add_image_part, which DocumentPart does not have on python-docx 1.2.0 |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 |  |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 |  |
| docx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| docx-model | 1.000 | 7 | ok | omit (strong) |
| table-locate | 0.929 | 6 | ok | omit (strong) |
| row-delete | 0.833 | 4 | ok | **derive** |
| cell-edit | 0.889 | 4 | ok | **derive** |
| table-relayout | 1.000 | 6 | ok | omit (strong) |
| table-insert | 1.000 | 3 | low-n | omit (strong) |
| image-replace | 1.000 | 4 | ok | omit (strong) |
| image-insert | 1.000 | 2 | low-n | omit (strong) |
| legacy-doc | 1.000 | 3 | low-n | omit (strong) |
| verify-safety | 1.000 | 6 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 66.50 / 69 = 96.4%
```

## Derivation targets

Tags below threshold (`< 0.9`): **row-delete, cell-edit** → `derived/docx.hy4-flash.SKILL.md`.
