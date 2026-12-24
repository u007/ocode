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

# Scorecard — hy4-flash on pptx (sharpened skill, run 2 of 3)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

**Which file is which.** `hy4-flash.iter1.with-skill.md`, `iter2` and `iter3` are the
three runs of the FIRST version of `../derived/pptx.hy4-flash.SKILL.md`.
`hy4-flash.with-skill.md`, `iter4` and `iter5` are the three runs of the SHARPENED
version (runs 1, 2 and 3 below).

Graded from `../answers/hy4-flash.iter4.with-skill.md`, question by question, at the strictness of
`hy4-flash.md` and the earlier cards. The verdict is taken on the three-run mean in
`hy4-flash.with-skill.md`.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 |  |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 | (judgment) 4:3 default flagged, "set slide_width/height explicitly"; same call as run 1 |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | aside: `span_height`/`span_width` on a spanned cell does not locate the origin |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 1 | 0.50 | cause explained (point 1); no fix at all, neither re-apply fills nor switch to style banding (point 2) |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | absence check across parts not stated (minor) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 1 | 0.50 | (judgment) point 1 withheld: says geometry is "fixed by" `a:gridCol/@w` and `a:tr/@h`, text "can clip or overflow", growth only "if PowerPoint auto-grows the row when edited". `a:tr/@h` is a minimum and rows grow to fit. Same call as first-version run 2. Point 2 met |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | speaker notes and number format not named (minor) |
| pptx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pptx-relayout-02 | table-relayout | 3 | 3 | 2 | 0.67 | every row gets a new `a:tc`, spans and widths right; never says to copy header/body cell formatting into the new cells (point 2), as first-version run 1 |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 2 | 1.00 |  |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | wrong aside: `old_el.addprevious(new_el)` "after removing both" cannot restore the slot once `old_el` is detached; position saved first and in-place swap also offered |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | mechanism point lost as in baseline: says `drop_rel` removes "blindly"; never says it counts only `r:id`. Own check before dropping met |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 |  |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 | aside: says python-pptx "does not guarantee" garbage collection of unreferenced parts |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | this run | fraction | n | trust | role |
|-----|---------:|---------:|---------:|--:|-------|------|
| pptx-model | 0.833 | 1.000 | 12/12 | 6 | ok | target |
| table-locate | 0.500 | 1.000 | 5/5 | 2 | low-n | target |
| row-delete | 1.000 | 0.900 | 9/10 | 4 | ok | non-target |
| cell-edit | 1.000 | 0.778 | 7/9 | 4 | ok | non-target |
| table-relayout | 0.727 | 0.818 | 9/11 | 4 | ok | target |
| table-insert | 0.833 | 1.000 | 6/6 | 3 | low-n | target |
| image-replace | 0.909 | 0.909 | 10/11 | 5 | ok | non-target |
| image-insert | 1.000 | 1.000 | 5/5 | 2 | low-n | non-target |
| legacy-ppt | 1.000 | 1.000 | 5/5 | 2 | low-n | non-target |
| verify-safety | 0.923 | 0.923 | 12/13 | 6 | ok | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 61 / 65 = 93.8%
```

## Anomalies

- All 27 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 12 words (`pptx-tblins-01`; punctuation, underscores and dots split words). It is an API signature or XML element listing; no contamination signal.
