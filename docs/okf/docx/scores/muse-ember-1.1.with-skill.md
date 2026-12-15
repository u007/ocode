---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: docx
stack_corpus_rev: 1
threshold: 0.9
validation: with-skill
---

# Scorecard (with skill) — muse-ember-1.1 on docx

> Valid ONLY for `muse-ember-1.1` @ `1.1`. Validation run of
> `derived/docx.muse-ember-1.1.SKILL.md`. No new skill derived.

## Provenance

Answers: `docx/answers/muse-ember-1.1.with-skill.md`, graded as-is; the grader did not run the answerer and did not
inspect its session. Graded against `docx/questions.yaml` corpus_rev 1 with the same rule as the baseline
`scores/muse-ember-1.1.md`: a core concept earns the point (minor gaps noted); a point stated with a materially
wrong claim about the same construct earns 0, "(judgment)". Blank notes mean the point set was met.

Target tags (baseline < 0.9): **row-delete, cell-edit, table-insert, image-replace**.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 |  |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | header-based choice; row matched by "contains", no exactly-one assert, header/footer tables not mentioned (minor, as baseline) |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 | reflow and totals now stated |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 2 | 1.00 | promotes next cell to `restart`, keeps the merge (baseline error gone) |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 2 | 1.00 | accept/reject existing revisions and check `w:delText` now stated |
| docx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | banding not mentioned (minor); "populate the cells by text" does not say via existing runs (minor) |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | gridSpan care not mentioned (minor) |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 | even split of text width correct; header formatting included |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 3 | 1.00 | repoints and drops the unused rel |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 | anchored pictures not mentioned (minor) |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 | OLE2 and renaming not mentioned (minor) |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 |  |
| docx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | "unchanged remainder" not explicit (minor, as baseline) |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 | "w:tc without w:p" not named; gridCol and vMerge cases earn point 1 |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | baseline | target |
|-----|---------:|--:|-------|---------:|--------|
| docx-model | 1.00 | 7 | ok | 0.94 | no |
| table-locate | 1.00 | 6 | ok | 0.93 | no |
| row-delete | 1.00 | 4 | ok | 0.72 | yes |
| cell-edit | 1.00 | 4 | ok | 0.89 | yes |
| table-relayout | 1.00 | 6 | ok | 0.93 | no |
| table-insert | 1.00 | 3 | low-n | 0.86 | yes |
| image-replace | 1.00 | 4 | ok | 0.89 | yes |
| image-insert | 1.00 | 2 | low-n | 1.00 | no |
| legacy-doc | 1.00 | 3 | low-n | 1.00 | no |
| verify-safety | 1.00 | 6 | ok | 0.92 | no |

- docx-model: (3 + 3 + 2 + 2 + 2 + 3 + 2) / 17 = 17 / 17 = 1.000
- table-locate: (3 + 3 + 2 + 2 + 2 + 2) / 14 = 14 / 14 = 1.000
- row-delete: (3 + 2 + 2 + 2) / 9 = 9 / 9 = 1.000
- cell-edit: (2 + 3 + 2 + 2) / 9 = 9 / 9 = 1.000
- table-relayout: (2 + 3 + 3 + 2 + 2 + 2) / 14 = 14 / 14 = 1.000
- table-insert: (3 + 2 + 2) / 7 = 7 / 7 = 1.000
- image-replace: (3 + 2 + 2 + 2) / 9 = 9 / 9 = 1.000
- image-insert: (3 + 2) / 5 = 5 / 5 = 1.000
- legacy-doc: (3 + 2 + 1) / 6 = 6 / 6 = 1.000
- verify-safety: (2 + 2 + 2 + 3 + 2 + 2) / 13 = 13 / 13 = 1.000

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 69.00 / 69 = 100.0%
```

Baseline 92.0%. Lost weight: none.

## Baseline vs with-skill (target tags, threshold 0.90)

| tag | baseline | with-skill | delta | result |
|-----|---------:|-----------:|------:|--------|
| row-delete | 0.72 | 1.00 | +0.28 | PASS |
| cell-edit | 0.89 | 1.00 | +0.11 | PASS |
| table-insert | 0.86 | 1.00 | +0.14 | PASS |
| image-replace | 0.89 | 1.00 | +0.11 | PASS |

## What moved, by digest item

| baseline loss | digest item | with-skill |
|---|---|---|
| rowdel-01 reflow and totals | 1 | recovered |
| rowdel-02 un-merge | 2 | recovered |
| cell-03 existing revisions | 3 | recovered |
| tblins-03 default width | 4 | recovered |
| imgrep-01 old rel not dropped | 5 | recovered |

All five directives absorbed. No target tag fails.

## Verdict

PASS: every target tag >= 0.90.

## Anomalies

- No truncation seen; ids match `questions.yaml` one to one, in order.
- Longest word run shared with a reference answer: 10 words (`docx-tblins-01`). No contamination signal. Echoes of skill
  wording are expected absorption.
