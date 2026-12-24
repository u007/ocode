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

# Scorecard — hy4-flash on pptx (sharpened skill, run 1 of 3)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

**Which file is which.** `hy4-flash.iter1.with-skill.md`, `iter2` and `iter3` are the
three runs of the FIRST version of `../derived/pptx.hy4-flash.SKILL.md`.
`hy4-flash.with-skill.md`, `iter4` and `iter5` are the three runs of the SHARPENED
version (runs 1, 2 and 3 below).

Graded from `../answers/hy4-flash.with-skill.md`, question by question, at the strictness
of `hy4-flash.md` and the first-version cards. The grader did not run the answerer.
Validation only; no skill derived or edited.

The first version's verdict and three-run table are in `hy4-flash.iter1.with-skill.md`
(graded from `../answers/hy4-flash.iter1.with-skill.md`). Where the first-version cards
name `hy4-flash.with-skill.md` for themselves or for the verdict, they mean the `iter1` files.

## Three-run verdict (mean)

FINAL VALIDATION: **PASS** (threshold 0.9 on every target tag's three-run mean).
pptx-model 1.000, table-locate 1.000 (low-n), table-relayout 0.939, table-insert 1.000
(low-n). The first version failed on table-locate (0.867); locate-01 and locate-02 now
score full in all three runs.

Run 2 is below threshold on `table-relayout` on its own (0.818: cell-02 point 1 and
relayout-02 point 2); runs 1 and 3 are 1.000.

Non-target drift: `image-replace` means 0.848 (first version 0.909), from run 1's rotated
imgrep answers (see Anomalies); `cell-edit` 0.926 and `row-delete` 0.967 from run 2.

| tag | baseline | run 1 | run 2 | run 3 | mean | first-version mean | role | result |
|-----|---------:|------:|------:|------:|-----:|-------------------:|------|--------|
| pptx-model | 0.833 | 1.000 | 1.000 | 1.000 | 1.000 | 0.944 | target | pass |
| table-locate | 0.500 | 1.000 | 1.000 | 1.000 | 1.000 | 0.867 | target (low-n) | pass |
| row-delete | 1.000 | 1.000 | 0.900 | 1.000 | 0.967 | 1.000 | non-target | — |
| cell-edit | 1.000 | 1.000 | 0.778 | 1.000 | 0.926 | 0.963 | non-target | — |
| table-relayout | 0.727 | 1.000 | 0.818 | 1.000 | 0.939 | 0.939 | target | pass |
| table-insert | 0.833 | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | target (low-n) | pass |
| image-replace | 0.909 | 0.727 | 0.909 | 0.909 | 0.848 | 0.909 | non-target | — |
| image-insert | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | non-target (low-n) | — |
| legacy-ppt | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | non-target (low-n) | — |
| verify-safety | 0.923 | 0.923 | 0.923 | 0.923 | 0.923 | 0.923 | non-target | — |
| **stack score** | 88.5% | 95.4% | 93.8% | 98.5% | 95.9% | 96.4% | 62.33 / 65 | |

## Close calls

The verdict is over all three runs.

- model-02 point 2, runs 1 and 2: awarded on the 4:3-default / set-`slide_width` wording, as on the first-version cards. Several other models' cards withhold it for "never says read it". Withholding both gives a pptx-model mean of 0.944, still a pass.
- cell-02 point 1, run 2: withheld. Awarding it gives run 2 table-relayout 0.909 and a mean of 0.970. The pass does not depend on it.
- model-01, run 1: `<p:graphic>` for `a:graphic` not deducted. Withholding point 1 gives a pptx-model mean of 0.958, still a pass.
- No single call changes the verdict.

The sections below describe run 1 alone.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 | writes `<p:graphic>` for `a:graphic` (prefix slip, not deducted); `p:xfrm` not named (minor) |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 | (judgment) flags python-pptx's 4:3 default and setting `slide_width`, never says "read it"; same call as first-version runs 1 and 3 |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | no "old text absent from every slide part" check (minor, as baseline) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | aside: offers `normAutofit` / text-to-fit, which table cells do not do |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 2 | 1.00 |  |
| pptx-imgrep-01 | image-replace | 3 | 3 | 2 | 0.67 | ROTATED: the text under this id answers imgrep-02 (shared image part). It gives the `r:embed` repoint (point 1) and "drop only after confirming no other reference" (point 3); no z-order / remove-old-`p:pic` step. Aside: `pic.blip_rId = rId` has no setter in python-pptx 1.0.2 |
| pptx-imgrep-02 | image-replace | 2 | 2 | 1 | 0.50 | ROTATED: the text under this id answers imgrep-03 (`drop_rel`). Shared image part stated (point 1); (judgment) point 2 withheld: says nothing about overwriting bytes; the only new-part advice is to give "the remaining picture its own image part" in a `drop_rel` context, not the logo being replaced. Awarding it: image-replace 0.818, stack 96.9% |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | ROTATED: the text under this id answers imgrep-01 (replace a picture). Own check before dropping the old rel (point 2); no `drop_rel` mechanism (point 1) |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 |  |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | this run | fraction | n | trust | role |
|-----|---------:|---------:|---------:|--:|-------|------|
| pptx-model | 0.833 | 1.000 | 12/12 | 6 | ok | target |
| table-locate | 0.500 | 1.000 | 5/5 | 2 | low-n | target |
| row-delete | 1.000 | 1.000 | 10/10 | 4 | ok | non-target |
| cell-edit | 1.000 | 1.000 | 9/9 | 4 | ok | non-target |
| table-relayout | 0.727 | 1.000 | 11/11 | 4 | ok | target |
| table-insert | 0.833 | 1.000 | 6/6 | 3 | low-n | target |
| image-replace | 0.909 | 0.727 | 8/11 | 5 | ok | non-target |
| image-insert | 1.000 | 1.000 | 5/5 | 2 | low-n | non-target |
| legacy-ppt | 1.000 | 1.000 | 5/5 | 2 | low-n | non-target |
| verify-safety | 0.923 | 0.923 | 12/13 | 6 | ok | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 62 / 65 = 95.4%
```

## Anomalies

- All 27 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 10 words (`pptx-tblins-01`; punctuation, underscores and dots split words). It is an API signature or XML element listing; no contamination signal.
- The three imgrep answers are rotated: the text under imgrep-01 answers question 02, 02 answers 03, and 03 answers 01. It is so in the raw model output (not a parsing step). Each id is graded on the text delivered under it. Realigned by content they would score 3/3, 2/2, 1/2: image-replace 0.909, verify-safety unchanged at 0.923, stack 98.5%. The image-replace drop is a labelling slip, not lost knowledge. No target tag contains these ids.
