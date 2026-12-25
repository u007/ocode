---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on pptx (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

**PASS** on the target tags. One run.

Answers: `../answers/hy4-flash.with-skill.md`, produced with `../derived/pptx.hy4-flash.SKILL.md` injected.
Baseline: `hy4-flash.md`. **Only the questions carrying a target tag were graded**, so there is no
stack score and no subscore for other tags. Graded at the baseline card's strictness; the grader did
not run the answerer. Validation only: no answer, key or skill was edited.

This card replaces the earlier `hy4-flash.with-skill.md` (in git history). The `hy4-flash.iter1.with-skill.md`, `hy4-flash.iter2.with-skill.md`, `hy4-flash.iter3.with-skill.md`, `hy4-flash.iter4.with-skill.md`, `hy4-flash.iter5.with-skill.md` cards in this folder
belong to that earlier sweep and were not regraded; do not average them with this run.

Note on the skill file: it also has `pptx-model` and `table-insert` sections, which are not below-threshold tags in
the baseline card. Those tags were not graded here.

`cell-edit` has no margin: one lost point on any weight-2 question would give 0.889, a FAIL at 0.9.

## Target tags

Threshold 0.9.

| tag | n | baseline | with skill | result |
|-----|--:|---------:|-----------:|--------|
| table-locate | 2 (low-n) | 0.500 | 1.000 | PASS |
| cell-edit | 4 | 0.889 | 1.000 | PASS |
| table-relayout | 4 | 0.818 | 1.000 | PASS |

## Per-question results (target-tag questions only)

| id | tags | weight | full | awarded | baseline norm. | with-skill norm. | notes |
|----|------|-------:|-----:|--------:|---------------:|-----------------:|-------|
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 0.50 | 1.00 |  |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 0.50 | 1.00 |  |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 | 1.00 |  |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 0.50 | 1.00 |  |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | 1.00 |  |
| pptx-relayout-01 | table-relayout | 3 | 3 | 3 | 0.67 | 1.00 | uses `addprevious` on the Total row, equivalent position |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | 1.00 |  |
