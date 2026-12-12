---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
variant: with-skill (derived/pptx.qwen__qwen4-35b-a3b.SKILL.md prepended, closed-book)
---

# Scorecard (with-skill) — qwen/qwen4-35b-a3b on pptx

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. Validation run: no new derived skill written. Every id appeared once in the answers file.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 | |
| pptx-model-02 | pptx-model | 2 | 2 | 1 | 0.50 | EMU ok; gives 16:9 dims but never says read prs.slide_width/height instead of assuming |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 | |
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | group recursion + header identification + assert exactly one match |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 1.00 | |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 | tbl.remove(tr), then frame height + totals |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 | |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 | |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | now says confirm absence in every slide XML part |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 | |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | |
| pptx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | no bottom-vs-slide/neighbour check, no banding |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 | |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 1 | 0.50 | says placeholders cannot hold a table; misses TablePlaceholder.insert_table |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | new part at old geometry, addnext z-order, remove old, drop rel after //@r:embed check |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 | correct cause: drop_rel counts r:id only, not blip r:embed |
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
| pptx-model | 0.88 | 6 | ok | non-target (wobble: model-02, tblins-03) |
| table-locate | 1.00 | 2 | low-n | target |
| row-delete | 1.00 | 4 | ok | target |
| cell-edit | 1.00 | 4 | ok | |
| table-relayout | 0.91 | 4 | ok | |
| table-insert | 0.92 | 3 | low-n | |
| image-replace | 1.00 | 5 | ok | target |
| image-insert | 1.00 | 2 | low-n | |
| legacy-ppt | 1.00 | 2 | low-n | |
| verify-safety | 1.00 | 6 | ok | target |

## Baseline vs with-skill (target tags, threshold 0.9)

| tag | baseline | with-skill | result |
|-----|---------:|-----------:|--------|
| table-locate (low-n) | 0.70 | 1.00 | PASS |
| row-delete | 0.75 | 1.00 | PASS |
| image-replace | 0.82 | 1.00 | PASS |
| verify-safety | 0.85 | 1.00 | PASS |
| **stack score** | 88.5% | 96.2% | |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 62.5 / 65 = 96.2%
```

## Verdict

All four target tags reach the 0.9 threshold: **PASS**. pptx-model 0.96→0.88 is a non-target wobble (model-02 dropped "read the size from prs"; tblins-03 unchanged); not a reason to tweak the skill.
