---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: docx
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — qwen/qwen4-35b-a3b on docx

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 |  |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | missed reflow/update totals |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 1 | 0.50 | deletes whole group or unmerges; no promote-next-row-to-restart |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 1 | 0.50 | claims Word usually recalcs fields on open (wrong); did say write cached result |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 1 | 0.50 | did not resolve revisions / check w:delText |
| docx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | no banding / existing-run fill |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 1 | 0.50 | claims default is autofit, not even text-width split |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 2 | 0.67 | no removal of old rel/media |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 |  |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 |  |
| docx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| docx-model | 0.94 | 7 | ok | omit (strong) |
| table-locate | 0.93 | 6 | ok | omit (strong) |
| table-relayout | 0.86 | 6 | ok | **derive** |
| row-delete | 0.61 | 4 | ok | **derive** |
| cell-edit | 0.78 | 4 | ok | **derive** |
| verify-safety | 0.92 | 6 | ok | omit (strong) |
| table-insert | 0.86 | 3 | low-n | derive (mark low-n) |
| image-replace | 0.89 | 4 | ok | **derive** |
| image-insert | 1.00 | 2 | low-n | omit (strong) |
| legacy-doc | 1.00 | 3 | low-n | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 89.1%
```

## Derivation targets

Tags below threshold (`< 0.9`): **row-delete, cell-edit, table-relayout, table-insert (low-n), image-replace** → feed into
`derived/docx.qwen__qwen4-35b-a3b.SKILL.md`.
