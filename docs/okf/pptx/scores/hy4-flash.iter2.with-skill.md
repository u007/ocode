---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on pptx (with skill, independent run 2)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

VALIDATION, independent run 2 of 3 of the same frozen skill,
`../derived/pptx.hy4-flash.SKILL.md`. It is not a different skill wording.
Graded from `../answers/hy4-flash.iter2.with-skill.md`, question by question, at the
strictness of `hy4-flash.md` and run 1 (27 of 27 ids matched). The verdict is
taken on the three-run mean in `hy4-flash.iter1.with-skill.md`.

## Target tags: baseline vs this run

| tag | baseline | run 2 |
|-----|---------:|------:|
| pptx-model | 0.833 | 0.917 |
| table-locate | 0.500 | 0.800 |
| table-relayout | 0.727 | 0.909 |
| table-insert | 0.833 | 1.000 |

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 | lists the merge attributes inside `a:tcPr` (they are on `a:tc`); charged once, in locate-02. `p:xfrm` not named (minor) |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 1 | 0.50 | (judgment, DECIDES table-locate) edit/fix-spans point met. Point 1 withheld: puts origin `gridSpan` and covered `hMerge`/`vMerge` "in its `<a:tcPr>`"; they are attributes of `a:tc` (checked on 1.0.2). Run 1 excused this aside in model-01 only because locate-02 was right |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | rows growing to fit and the absence check across parts not stated (minor) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 1 | 0.50 | point 1 withheld: says row heights stay fixed "unless auto-fit is set" and offers `spAutoFit`/`normAutofit`; `a:tr/@h` is a minimum and table rows always grow to fit. Width/bottom checks met |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | number format not named (minor) |
| pptx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | banding not mentioned (minor) |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 2 | 1.00 |  |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 |  |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | mechanism point lost as in baseline and run 1: says `drop_rel` does not reference-count at all; it counts `r:id` only. Own check before dropping met |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 | converting back to .ppt not offered (minor) |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 | keeping the original not restated (minor) |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | untouched remainder checked only by slide count and renders (minor) |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 | wrong aside: says python-pptx does not garbage-collect unreferenced parts on save (only parts reachable through rels are written). Rel drop and zip inspection both given |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | fraction | n | trust | role |
|-----|---------:|---------:|--:|-------|------|
| pptx-model | 0.917 | 11/12 | 6 | ok | target |
| table-locate | 0.800 | 4/5 | 2 | low-n | target |
| table-relayout | 0.909 | 10/11 | 4 | ok | target |
| table-insert | 1.000 | 6/6 | 3 | low-n | target |
| image-replace | 0.909 | 10/11 | 5 | ok | non-target |
| row-delete | 1.000 | 10/10 | 4 | ok | non-target |
| cell-edit | 0.889 | 8/9 | 4 | ok | non-target |
| verify-safety | 0.923 | 12/13 | 6 | ok | non-target |
| image-insert | 1.000 | 5/5 | 2 | low-n | non-target |
| legacy-ppt | 1.000 | 5/5 | 2 | low-n | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 62 / 65 = 95.4%
```
