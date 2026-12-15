---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — muse-ember-1.1 on pptx

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates
> this scorecard — re-benchmark.

## Provenance

Answers: `pptx/answers/muse-ember-1.1.md`, supplied as closed-book output and
graded as-is; the grader did not run the answerer and did not inspect its
session. Graded against `pptx/questions.yaml` corpus_rev 1. Library claims marked "verified on" were checked with python-pptx 1.0.2 during grading.

A `point` whose core concept is present earns full credit (minor missing
sub-items are noted). A `point` accompanied by a materially wrong claim about
the same construct earns 0 and is marked "(judgment)".

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 |  |
| pptx-model-02 | pptx-model | 2 | 2 | 1 | 0.50 | EMU point met. Point 2 lost: calls python-pptx's default template 16:9 (13.333 x 7.5 in); it is 4:3 (9144000 x 6858000, verified on 1.0.2). Never says to read `prs.slide_width/height` |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 1 | 0.50 | `has_table` met. Point 2 lost: does not pick the table by header, allows a substring match, no unique-match assert; no group recursion |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 1 | 0.50 | (judgment) representation point withheld: says cell index within a row no longer equals grid column index after a merge (every `a:tr` keeps one `a:tc` per `a:gridCol`) and puts `hMerge` in `tcPr`. Fix-spans point met |
| pptx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | remove `a:tr` met; no frame-height or totals follow-up |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 |  |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 1 | 0.50 | cause met; never says to re-apply fills to the following rows or switch to style banding |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | no "verify old text absent from every slide part" step; row grow-to-fit not stated (minor, as in earlier pptx scorecards) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | aside: `MSO_AUTO_SIZE` shrink-on-overflow has no effect on table cells (tangential, as in earlier scorecards) |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | notes and number format not named (minor) |
| pptx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | deepcopy + insert, existing runs, frame height met; Total value not updated (minor); no check of the new bottom against slide height or shapes below, no banding |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | merged/spanned rows not mentioned (minor) |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 1 | 0.50 | (judgment) point 1 withheld: offers `insert_table` on the content placeholder, treating its absence as a version matter; only `TablePlaceholder` has it (verified on 1.0.2: the content placeholder is a `SlidePlaceholder` without it). Fallback met |
| pptx-imgrep-01 | image-replace | 3 | 3 | 2 | 0.67 | add + z-order + remove old, or repoint: met. Old image rel never dropped |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | point 1 lost: says `drop_rel` removes unconditionally with no reference counting (it counts `r:id` only, so `r:embed` users are invisible). Own check before dropping met |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 | convert-back to .ppt not mentioned (minor) |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 | (judgment) tells the user and keeps the original; says the output is a .pptx rather than returning .ppt if asked (minor) |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | untouched slides checked by counts only (minor) |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 | aside: cell count "after accounting for gridSpan" (spans never reduce it); not deducted, as in earlier scorecards |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pptx-model | 0.79 | 6 | ok | **derive** |
| table-locate | 0.50 | 2 | low-n | **derive** (low-n) |
| row-delete | 0.75 | 4 | ok | **derive** |
| cell-edit | 0.89 | 4 | ok | **derive** |
| table-relayout | 0.91 | 4 | ok | omit |
| table-insert | 0.92 | 3 | low-n | omit |
| image-replace | 0.82 | 5 | ok | **derive** |
| image-insert | 1.00 | 2 | low-n | omit (strong) |
| legacy-ppt | 1.00 | 2 | low-n | omit (strong) |
| verify-safety | 0.92 | 6 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

- pptx-model: (3 + 1 + 2 + 1 + 0.5 + 2) / 12 = 9.5 / 12 = 0.792
- table-locate: (1.5 + 1) / 5 = 2.5 / 5 = 0.500
- row-delete: (1.5 + 3 + 1 + 2) / 10 = 7.5 / 10 = 0.750
- cell-edit: (1 + 3 + 2 + 2) / 9 = 8 / 9 = 0.889
- table-relayout: (3 + 2 + 2 + 3) / 11 = 10 / 11 = 0.909
- table-insert: (3 + 2 + 0.5) / 6 = 5.5 / 6 = 0.917
- image-replace: (2 + 2 + 2 + 1 + 2) / 11 = 9 / 11 = 0.818
- image-insert: (3 + 2) / 5 = 5 / 5 = 1.000
- legacy-ppt: (3 + 2) / 5 = 5 / 5 = 1.000
- verify-safety: (2 + 1 + 2 + 3 + 2 + 2) / 13 = 12 / 13 = 0.923

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 55.50 / 65 = 85.4%
```

Lost weight: model-02 1, locate-01 1.5, locate-02 1, rowdel-01 1.5, rowdel-03 1, relayout-01 1, tblins-03 0.5, imgrep-01 1, imgrep-03 1.

## Derivation targets

Tags below threshold (`< 0.9`): **pptx-model** (0.79), **table-locate** (0.50, low-n), **row-delete** (0.75), **cell-edit** (0.89), **image-replace** (0.82) →
`derived/pptx.muse-ember-1.1.SKILL.md`.

- **pptx-model:** wrong default slide size, wrong grid-index model for merges, `insert_table` on a content placeholder.
- **table-locate:** no header-based table choice, substring row match, no uniqueness assert.
- **row-delete / cell-edit:** stops after removing the `a:tr`; names the banding cause without the fix.
- **image-replace:** old image rel not dropped; wrong account of `drop_rel`.

## Anomalies

- No truncation: every id has a complete answer, and ids match `questions.yaml` one to one.
- Longest word run shared with a reference answer: 9 words (`pptx-rowdel-02`,
  "height sum row height for row in table rows"). No contamination signal.
