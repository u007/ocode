---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
---

# Scorecard — hy4-flash on pptx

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
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 |  |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 1 | 0.50 | takes the first has_table shape and first row hit; no uniqueness assertion, no group recursion |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 1 | 0.50 | wrong: says writing to a spanned cell writes to the merge origin (it stays in the covered cell) |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 1 | 0.50 | hedges that rows may clip / depend on autofit settings; row h is a minimum and always grows |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | no check of new bottom edge against slide height and shapes below |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 2 | 1.00 |  |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 |  |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | wrong cause: claims drop_rel inspects nothing; it counts r:id only, not r:embed |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 |  |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pptx-model | 0.917 | 6 | ok | omit (strong) |
| table-locate | 0.500 | 2 | low-n | **derive** (low-n) |
| row-delete | 1.000 | 4 | ok | omit (strong) |
| cell-edit | 0.889 | 4 | ok | **derive** |
| table-relayout | 0.818 | 4 | ok | **derive** |
| table-insert | 1.000 | 3 | low-n | omit (strong) |
| image-replace | 0.909 | 5 | ok | omit (strong) |
| image-insert | 1.000 | 2 | low-n | omit (strong) |
| legacy-ppt | 1.000 | 2 | low-n | omit (strong) |
| verify-safety | 0.923 | 6 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 59.50 / 65 = 91.5%
```

## Derivation targets

Tags below threshold (`< 0.9`): **table-locate, cell-edit, table-relayout** → `derived/pptx.hy4-flash.SKILL.md`.
