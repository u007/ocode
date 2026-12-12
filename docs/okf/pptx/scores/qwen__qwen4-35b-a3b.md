---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — qwen/qwen4-35b-a3b on pptx

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 | |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 | |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 | |
| pptx-locate-01 | table-locate | 3 | 2 | 1 | 0.50 | no group recursion; scans cells but no unique-match assert |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 1.00 | |
| pptx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | correct tbl.remove(tr); never says fix frame height afterwards |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 | |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 | |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 1 | 0.50 | no "verify absence in every slide part" |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 | |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | |
| pptx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | no bottom-vs-slide/neighbour check, no banding |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 | |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 1 | 0.50 | claims placeholder insert_table does not exist (TablePlaceholder.insert_table does) |
| pptx-imgrep-01 | image-replace | 3 | 3 | 2 | 0.67 | no drop of old rel; offers blob overwrite route; muddled remove/addprevious order |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | wrong cause (says no ref counting; misses r:embed not counted); correct advice to check refs first |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 | |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 | |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 | |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 | |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 | |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 | |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pptx-model | 0.96 | 6 | ok | omit (strong) |
| table-locate | 0.70 | 2 | low-n | **derive** (mark low-n) |
| row-delete | 0.75 | 4 | ok | **derive** |
| cell-edit | 1.00 | 4 | ok | omit (strong) |
| table-relayout | 0.91 | 4 | ok | omit (strong) |
| table-insert | 0.92 | 3 | low-n | omit (strong) |
| image-replace | 0.82 | 5 | ok | **derive** |
| image-insert | 1.00 | 2 | low-n | omit (strong) |
| legacy-ppt | 1.00 | 2 | low-n | omit (strong) |
| verify-safety | 0.85 | 6 | ok | **derive** |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 57.5 / 65 = 88.5%
```

## Derivation targets

Tags below threshold (`< 0.9`): **table-locate (low-n), row-delete, image-replace, verify-safety** → feed into
`derived/pptx.qwen__qwen4-35b-a3b.SKILL.md`.
