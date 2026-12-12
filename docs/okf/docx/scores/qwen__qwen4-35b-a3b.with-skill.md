---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: docx
stack_corpus_rev: 1
threshold: 0.9
variant: with-skill
---

# Scorecard (with-skill) — qwen/qwen4-35b-a3b on docx

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`, with `derived/docx.qwen__qwen4-35b-a3b.SKILL.md` prepended. Closed-book re-answer; no duplicate ids found.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 |  |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 | minor slip ("914400 twips"), concepts correct |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 |  |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 3 | 1.00 |  |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 |  |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 |  |
| docx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 | dangling rIds, grid mismatch, vMerge, ordering named |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | with-skill | n | target | result |
|-----|---------:|-----------:|--:|--------|--------|
| docx-model | 0.94 | 1.00 | 7 | no | - |
| table-locate | 0.93 | 1.00 | 6 | no | - |
| table-relayout | 0.86 | 1.00 | 6 | yes | PASS (>=0.9) |
| row-delete | 0.61 | 1.00 | 4 | yes | PASS (>=0.9) |
| cell-edit | 0.78 | 1.00 | 4 | yes | PASS (>=0.9) |
| verify-safety | 0.92 | 1.00 | 6 | no | - |
| table-insert | 0.86 | 1.00 | 3 | yes | PASS (>=0.9) |
| image-replace | 0.89 | 1.00 | 4 | yes | PASS (>=0.9) |
| image-insert | 1.00 | 1.00 | 2 | no | - |
| legacy-doc | 1.00 | 1.00 | 3 | no | - |

## Stack score

```
stack_score = 100%   (baseline 89.1%)
```

## Validation verdict

PASS: every target tag (row-delete, cell-edit, table-relayout, table-insert, image-replace) reaches >= 0.9 (all 1.00).
