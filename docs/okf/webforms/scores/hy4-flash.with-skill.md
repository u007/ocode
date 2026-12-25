---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: webforms
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on webforms (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

**PASS** on the target tags. One run.

Answers: `../answers/hy4-flash.with-skill.md`, produced with `../derived/webforms.hy4-flash.SKILL.md` injected.
Baseline: `hy4-flash.md`. **Only the questions carrying a target tag were graded**, so there is no
stack score and no subscore for other tags. Graded at the baseline card's strictness; the grader did
not run the answerer. Validation only: no answer, key or skill was edited.

This card replaces the earlier `hy4-flash.with-skill.md` (in git history). The `hy4-flash.iter1.with-skill.md`, `hy4-flash.iter2.with-skill.md`, `hy4-flash.iter3.with-skill.md`, `hy4-flash.iter4.with-skill.md`, `hy4-flash.iter5.with-skill.md` cards in this folder
belong to that earlier sweep and were not regraded; do not average them with this run.

Note on the skill file: its `safety` section covers a tag that is not below threshold in the baseline card. `safety` was
not graded here. `hard-dom` would be 0.846 (FAIL) if `hard-04` were docked as well as `hard-03`.

## Target tags

Threshold 0.9.

| tag | n | baseline | with skill | result |
|-----|--:|---------:|-----------:|--------|
| hard-dom | 5 | 0.885 | 0.923 | PASS |

## Per-question results (target-tag questions only)

| id | tags | weight | full | awarded | baseline norm. | with-skill norm. | notes |
|----|------|-------:|-----:|--------:|---------------:|-----------------:|-------|
| webforms-discover-02 | discover, hard-dom | 3 | 2 | 2 | 1.00 | 1.00 |  |
| webforms-hard-01 | hard-dom | 3 | 2 | 2 | 0.50 | 1.00 |  |
| webforms-hard-02 | hard-dom, safety | 3 | 2 | 2 | 1.00 | 1.00 |  |
| webforms-hard-03 | hard-dom | 2 | 2 | 1 | 1.00 | 0.50 | point 1 lost: names `htrcli fill <input[type=file]>` as the upload command (wrong; the command is `htrcli upload`, and a browser forbids setting a file input's value), only alluding to an 'upload/set-files equivalent'. Same strictness as the baseline's hard-01. Close call: awarding it gives hard-dom 1.00 |
| webforms-hard-04 | hard-dom, discover | 2 | 2 | 2 | 1.00 | 1.00 | wrong aside: `::part()`/`::slotted()` offered as ways to reach nodes |
