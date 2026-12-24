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

# Scorecard — hy4-flash on pptx (with skill, independent run 3)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

VALIDATION, independent run 3 of 3 of the same frozen skill,
`../derived/pptx.hy4-flash.SKILL.md`. It is not a different skill wording.
Graded from `../answers/hy4-flash.iter3.with-skill.md`, question by question, at the
strictness of `hy4-flash.md` and run 1 (27 of 27 ids matched). The verdict is
taken on the three-run mean in `hy4-flash.iter1.with-skill.md`.

## Target tags: baseline vs this run

| tag | baseline | run 3 |
|-----|---------:|------:|
| pptx-model | 0.833 | 0.917 |
| table-locate | 0.500 | 0.800 |
| table-relayout | 0.727 | 1.000 |
| table-insert | 0.833 | 1.000 |

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 | lists the merge attributes on `a:tcPr`; same aside as run 1, not deducted |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 | says to set slide size explicitly for a 4:3 template rather than read it (as run 1, not deducted) |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | wrong aside: says `table.cell()` returns the merge origin for covered positions; charged in locate-02 |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 1 | 0.50 | (judgment, DECIDES table-locate) representation point met (`gridSpan` on the origin `a:tc`, covered cells present). Point 2 withheld: never says to write to the origin and says `table.cell(r, c)` "returns the same origin cell" for spanned positions. It returns the covered cell and text written there is hidden (checked on 1.0.2). Run 1 only left this implied |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | absence check across parts not stated (minor) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | speaker notes and number format not named (minor) |
| pptx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 2 | 1.00 |  |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | aside as in baseline: `blip.embed` is not the python-pptx attribute (`rEmbed`); add-and-reorder route also given |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | mechanism point lost as in baseline and run 1: says `drop_rel` removes "unconditionally". Own check before dropping met |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 |  |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 | wrong aside: gives `a:tcPr` after `a:txBody` as bad order (that is the correct order); causes otherwise right |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 | wrong aside: says python-pptx does not garbage-collect unused parts on save (only parts reachable through rels are written). Rel drop and zip inspection both given |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | fraction | n | trust | role |
|-----|---------:|---------:|--:|-------|------|
| pptx-model | 0.917 | 11/12 | 6 | ok | target |
| table-locate | 0.800 | 4/5 | 2 | low-n | target |
| table-relayout | 1.000 | 11/11 | 4 | ok | target |
| table-insert | 1.000 | 6/6 | 3 | low-n | target |
| image-replace | 0.909 | 10/11 | 5 | ok | non-target |
| row-delete | 1.000 | 10/10 | 4 | ok | non-target |
| cell-edit | 1.000 | 9/9 | 4 | ok | non-target |
| verify-safety | 0.923 | 12/13 | 6 | ok | non-target |
| image-insert | 1.000 | 5/5 | 2 | low-n | non-target |
| legacy-ppt | 1.000 | 5/5 | 2 | low-n | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 63 / 65 = 96.9%
```
