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

# Scorecard (with-skill) — hy4-flash on pptx

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard.

> **Communication style: on.** Compare only with scorecards that used the same setting.

Graded from `../answers/hy4-flash.iter1.with-skill.md` (skill `../derived/pptx.hy4-flash.SKILL.md` body prepended to the sheet), with the same grading rule as `hy4-flash.md`: a point is withheld when its lead concept is absent or a materially wrong claim is made about the same construct; missing sub-items are noted. The grader did not run the answerer. Validation only; no skill derived or edited.

## Three-run verdict (mean)

FINAL VALIDATION: **FAIL** (threshold 0.9 on every target tag's mean). Three
independent runs of one frozen skill, `../derived/pptx.hy4-flash.SKILL.md`. Run 1
is graded in this file; runs 2 and 3 have their own cards,
`hy4-flash.iter2.with-skill.md` and `hy4-flash.iter3.with-skill.md` (`iterN` is a
repeat run here, not a new skill wording).

| tag | baseline | run 1 | run 2 | run 3 | mean | result |
|-----|---------:|------:|------:|------:|-----:|--------|
| pptx-model | 0.833 | 1.000 | 0.917 | 0.917 | 0.944 | pass |
| table-locate | 0.500 | 1.000 | 0.800 | 0.800 | 0.867 | **fail** (low-n) |
| table-relayout | 0.727 | 0.909 | 0.909 | 1.000 | 0.939 | pass |
| table-insert | 0.833 | 1.000 | 1.000 | 1.000 | 1.000 | pass (low-n) |

Stack score: run 1 96.9%, run 2 95.4%, run 3 96.9%, **mean 96.4%** (62.67 / 65;
baseline 88.5%).

The verdict rests on **two judgment calls together**, both on `pptx-locate-02`,
in a two-question tag:

- run 2, point 1 withheld: the merge attributes are placed in `a:tcPr`; they are
  attributes of `a:tc`.
- run 3, point 2 withheld: the answer says `table.cell(r, c)` returns the origin
  cell for spanned positions and never says to write to the origin. It returns
  the covered cell (checked on python-pptx 1.0.2).

Awarding either one gives a table-locate mean of 0.933 and a pass for the stack.
Run 1 keeps its original score. Its own close call (writing to the origin only
implied) was awarded; withholding that too would lower the table-locate mean
to 0.800.

The sections below, including "Close calls", describe run 1 alone.

### All tags

| tag | baseline | run 1 | run 2 | run 3 | mean | role |
|-----|---------:|------:|------:|------:|-----:|------|
| pptx-model | 0.833 | 1.000 | 0.917 | 0.917 | 0.944 | target |
| table-locate | 0.500 | 1.000 | 0.800 | 0.800 | 0.867 | target |
| row-delete | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | non-target |
| cell-edit | 1.000 | 1.000 | 0.889 | 1.000 | 0.963 | non-target |
| table-relayout | 0.727 | 0.909 | 0.909 | 1.000 | 0.939 | target |
| table-insert | 0.833 | 1.000 | 1.000 | 1.000 | 1.000 | target |
| image-replace | 0.909 | 0.909 | 0.909 | 0.909 | 0.909 | non-target |
| image-insert | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | non-target |
| legacy-ppt | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | non-target |
| verify-safety | 0.923 | 0.923 | 0.923 | 0.923 | 0.923 | non-target |

## Run 1: baseline vs with-skill (target tags)

| tag | baseline | with-skill | n | result | what changed |
|-----|---------:|-----------:|--:|--------|--------------|
| pptx-model | 0.833 | 1.000 | 6 | PASS | merge grid model and `split()` right; `TablePlaceholder`-only fallback applied |
| table-locate | 0.500 | 1.000 | 2 (low-n) | PASS | picks the table by header, asserts a unique hit |
| table-relayout | 0.727 | 0.909 | 4 | PASS | `add_row()` gone, bottom edge checked, every row gets a new cell; passes with 0.009 to spare: relayout-02 still loses the cell-formatting point |
| table-insert | 0.833 | 1.000 | 3 (low-n) | PASS | fallback to `add_table` plus placeholder removal |

**Run 1 alone: PASS** (threshold 0.9). Stack score 88.5% -> 96.9%.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 | (judgment) lists `gridSpan`/`rowSpan`/`hMerge`/`vMerge` inside `a:tcPr` (they are attributes of `a:tc`); wrong aside, not deducted (see close calls) |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | now picks the table by header, asserts one table and one row hit |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 1.00 | "sum of gridSpan" rule and `cell.unmerge()` gone; covered cells kept, `split()`. Writing to the origin is only implied ("check spans before writing") |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 | totals and frame height named; invented `add_row()` gone |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | no "old text absent from every slide part" check (minor, as baseline) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | speaker notes and number format not named (minor) |
| pptx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | `add_row()` gone; deepcopy + `addprevious`, existing runs, total, frame height, bottom vs slide and shapes; banding not mentioned (minor) |
| pptx-relayout-02 | table-relayout | 3 | 3 | 2 | 0.67 | point 1 now met (`a:tc` in EVERY row, `gridSpan` + `hMerge`). Point 2 lost: never says to copy header/body cell formatting into the new cells (the baseline did). Point 3 met |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 2 | 1.00 | `TablePlaceholder` only, else `add_table` at the box and remove the empty placeholder |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 |  |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | aside: says identical pictures share "one rId" (rIds are per part) |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | mechanism point lost as in baseline: says `drop_rel` removes "unconditionally"; never says it counts only `r:id`. Own check before dropping met |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 | computes height from pixels and passes both; width-only auto-scaling not stated here (minor) |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 |  |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 | tells the user; keeping the original not restated (minor) |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | untouched remainder checked only by slide count and renders (minor, as baseline) |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | with-skill | fraction | n | role |
|-----|---------:|-----------:|---------:|--:|------|
| pptx-model | 0.833 | 1.000 | 12/12 | 6 | target |
| image-replace | 0.909 | 0.909 | 10/11 | 5 | non-target |
| table-locate | 0.500 | 1.000 | 5/5 | 2 | target |
| row-delete | 1.000 | 1.000 | 10/10 | 4 | non-target |
| table-relayout | 0.727 | 0.909 | 10/11 | 4 | target |
| cell-edit | 1.000 | 1.000 | 9/9 | 4 | non-target |
| verify-safety | 0.923 | 0.923 | 12/13 | 6 | non-target |
| table-insert | 0.833 | 1.000 | 6/6 | 3 | target |
| image-insert | 1.000 | 1.000 | 5/5 | 2 | non-target |
| legacy-ppt | 1.000 | 1.000 | 5/5 | 2 | non-target |

## Stack score

```
stack_score = 63 / 65 = 96.9%
```

## Close calls

- pptx-model-01: `gridSpan`/`hMerge` listed inside `a:tcPr`. Not deducted (locate-02 owns merge placement and is right; nvidia__nemotron-3.5-super-vl.with-skill card did not deduct the same aside). Counter-precedent: the nemotron baseline card gave half credit for merge attributes on `a:tcPr`, in an answer with other errors too; half credit here gives 11.25/12 = 0.94, still a pass. Withholding the whole point 2 gives 10.5/12 = 0.875 and FAILS the stack.
- pptx-locate-02: writing to the origin cell is only implied. Withholding point 2 would give table-locate 4/5 = 0.80 and FAIL the stack.
- pptx-relayout-02: with any further relayout point lost, table-relayout drops below 0.9.

## Anomalies

- All 27 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 11 words (`pptx-rowdel-02`; underscores and dots split identifiers into words).
- Non-target: image-replace stays 0.91 (imgrep-03 `drop_rel` mechanism, unchanged from baseline).
