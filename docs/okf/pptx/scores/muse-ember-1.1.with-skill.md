---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
validation: with-skill
---

# Scorecard (with skill) — muse-ember-1.1 on pptx

> Valid ONLY for `muse-ember-1.1` @ `1.1`. Validation run of
> `derived/pptx.muse-ember-1.1.SKILL.md`. No new skill derived.

## Provenance

Answers: `pptx/answers/muse-ember-1.1.with-skill.md`, graded as-is; the grader did not run the answerer and did not
inspect its session. Graded against `pptx/questions.yaml` corpus_rev 1 with the same rule as the baseline
`scores/muse-ember-1.1.md`: a core concept earns the point (minor gaps noted); a point stated with a materially
wrong claim about the same construct earns 0, "(judgment)". Blank notes mean the point set was met.

Target tags (baseline < 0.9): **pptx-model, table-locate, row-delete, cell-edit, image-replace**.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 |  |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 | default 4:3 and reading `prs.slide_width/height` correct |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | header choice, exact match, assert one, group recursion |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 1.00 | one `a:tc` per `a:gridCol`, `hMerge` on `a:tc` (baseline error gone) |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 | frame height and totals now stated; snippet `tbl._tbl.remove(tr)` with "tbl is the a:tbl element" is wrong (should be `table._tbl.remove(tr)`); not deducted, the concept is right (a garbled snippet with the right concept still earns the point) |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 | re-assign fills or use style banding |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | no "verify old text absent" step, grow-to-fit not stated (minor, as baseline) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | aside: text auto-size has no effect on table cells (as baseline) |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | notes and number format not named (minor) |
| pptx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | banding now present; no check of the new bottom against slide height or shapes below (point 3 lost, as baseline). "Via existing runs" not said (minor) |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | body-cell formatting not mentioned (minor) |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 2 | 1.00 | only `TablePlaceholder` has `insert_table` (baseline error gone) |
| pptx-imgrep-01 | image-replace | 3 | 3 | 2 | 0.67 | add + z-order + remove old `p:pic` met; the old image relationship is never dropped (point 3 lost, same as baseline) |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 | `drop_rel` r:id-only counting now correct |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 |  |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 | returning `.ppt` if asked not mentioned (minor) |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 | aside: gridCol sum vs frame cx listed as a repair cause (not deducted) |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | baseline | target |
|-----|---------:|--:|-------|---------:|--------|
| pptx-model | 1.00 | 6 | ok | 0.79 | yes |
| table-locate | 1.00 | 2 | low-n | 0.50 | yes |
| row-delete | 1.00 | 4 | ok | 0.75 | yes |
| cell-edit | 1.00 | 4 | ok | 0.89 | yes |
| table-relayout | 0.91 | 4 | ok | 0.91 | no |
| table-insert | 1.00 | 3 | low-n | 0.92 | no |
| image-replace | 0.91 | 5 | ok | 0.82 | yes |
| image-insert | 1.00 | 2 | low-n | 1.00 | no |
| legacy-ppt | 1.00 | 2 | low-n | 1.00 | no |
| verify-safety | 1.00 | 6 | ok | 0.92 | no |

- pptx-model: (3 + 2 + 2 + 2 + 1 + 2) / 12 = 12 / 12 = 1.000
- table-locate: (3 + 2) / 5 = 5 / 5 = 1.000
- row-delete: (3 + 3 + 2 + 2) / 10 = 10 / 10 = 1.000
- cell-edit: (2 + 3 + 2 + 2) / 9 = 9 / 9 = 1.000
- table-relayout: (3 + 2 + 2 + 3) / 11 = 10 / 11 = 0.909
- table-insert: (3 + 2 + 1) / 6 = 6 / 6 = 1.000
- image-replace: (2 + 2 + 2 + 2 + 2) / 11 = 10 / 11 = 0.909
- image-insert: (3 + 2) / 5 = 5 / 5 = 1.000
- legacy-ppt: (3 + 2) / 5 = 5 / 5 = 1.000
- verify-safety: (2 + 2 + 2 + 3 + 2 + 2) / 13 = 13 / 13 = 1.000

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 63.00 / 65 = 96.9%
```

Baseline 85.4%. Lost weight: relayout-01 1, imgrep-01 1.

## Baseline vs with-skill (target tags, threshold 0.90)

| tag | baseline | with-skill | delta | result |
|-----|---------:|-----------:|------:|--------|
| pptx-model | 0.79 | 1.00 | +0.21 | PASS |
| table-locate | 0.50 | 1.00 | +0.50 | PASS |
| row-delete | 0.75 | 1.00 | +0.25 | PASS |
| cell-edit | 0.89 | 1.00 | +0.11 | PASS |
| image-replace | 0.82 | 0.91 | +0.09 | PASS |

## What moved, by digest item

| baseline loss | digest item | with-skill |
|---|---|---|
| model-02 slide size | 2 | recovered |
| locate-02 merge model | 1 | recovered |
| tblins-03 placeholder | 3 | recovered |
| locate-01 header, exact match, unique | 4 | recovered |
| rowdel-01 frame height and totals | 5 | recovered |
| rowdel-03 re-apply fills | 5 / cell-edit section | recovered |
| imgrep-03 `drop_rel` | 6 | recovered |
| imgrep-01 old rel not dropped | 6 | **not absorbed** |

**image-replace passes narrowly (10/11 = 0.909).** The missed directive is item 6, "After replacing a picture, drop
the old image rel if nothing else uses it" (section `image-replace`: "remove the old `p:pic`, then check the old rId
with xpath and `slide.part.drop_rel(rId)` only when unused"). The model applied it when asked about `drop_rel`
(imgrep-03), shared parts (imgrep-02) and purging (verify-03), but not in the replacement procedure itself (imgrep-01).
Non-target `table-relayout` 0.91 is unchanged; `relayout-01` still lacks the slide-bottom check, which the skill does not cover.

## Verdict

PASS: every target tag >= 0.90.

## Anomalies

- No truncation seen; ids match `questions.yaml` one to one, in order.
- Longest word run shared with a reference answer: 8 words (`pptx-model-01`, an XML element path). No contamination signal. Echoes of skill
  wording are expected absorption.
