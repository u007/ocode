---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: docx
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — muse-ember-1.1 on docx

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates
> this scorecard — re-benchmark.

## Provenance

Answers: `docx/answers/muse-ember-1.1.md`, supplied as closed-book output and
graded as-is; the grader did not run the answerer and did not inspect its
session. Graded against `docx/questions.yaml` corpus_rev 1. Library claims marked "verified on" were checked with python-docx 1.2.0 during grading.

A `point` whose core concept is present earns full credit (minor missing
sub-items are noted). A `point` accompanied by a materially wrong claim about
the same construct earns 0 and is marked "(judgment)".

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 |  |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | no "assert exactly one row match" (minor, as in earlier docx scorecards); header/footer tables not mentioned |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | remove `row._tr` met; never says Word reflows (no gap to close) or that a dependent Total must be updated |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 1 | 0.50 | (judgment) orphaned-continuation point met. Point 2 withheld: un-merges both continuation cells instead of promoting the next row to `restart` and moving the content, which destroys the merge the remaining rows should keep |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 2 | 1.00 | number format/alignment not mentioned (minor) |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 1 | 0.50 | untracked-edit point met. Point 2 lost: offers clean vs tracked but never handles revisions already in the cell (accept/reject) or checks `w:delText` for the old value |
| docx-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | banding not mentioned (minor) |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 1 | 0.50 | point 1 lost: says `add_table` does not span the text width and makes columns of "about 1 inch each". Verified on 1.2.0: the text width is split evenly (3 columns of 2.0 in on the default template). Matching point met; header run formatting not called out |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 2 | 0.67 | drawing → blip → rel model and repoint met (API for adding the part left vague); never removes the old rel/media, so the old image stays in the package |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 | uses `doc.add_picture` then moves the paragraph; code sketch is muddled |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 | offers textutil as an alternative converter and discourages converting back to .doc (minor) |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 |  |
| docx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | "unchanged remainder" not explicit (minor) |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| docx-model | 0.94 | 7 | ok | omit |
| table-locate | 0.93 | 6 | ok | omit |
| row-delete | 0.72 | 4 | ok | **derive** |
| cell-edit | 0.89 | 4 | ok | **derive** |
| table-relayout | 0.93 | 6 | ok | omit |
| table-insert | 0.86 | 3 | low-n | **derive** (low-n) |
| image-replace | 0.89 | 4 | ok | **derive** |
| image-insert | 1.00 | 2 | low-n | omit (strong) |
| legacy-doc | 1.00 | 3 | low-n | omit (strong) |
| verify-safety | 0.92 | 6 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

- docx-model: (3 + 3 + 2 + 2 + 2 + 2 + 2) / 17 = 16 / 17 = 0.941
- table-locate: (3 + 3 + 2 + 1 + 2 + 2) / 14 = 13 / 14 = 0.929
- row-delete: (1.5 + 1 + 2 + 2) / 9 = 6.5 / 9 = 0.722
- cell-edit: (2 + 3 + 2 + 1) / 9 = 8 / 9 = 0.889
- table-relayout: (2 + 3 + 3 + 2 + 1 + 2) / 14 = 13 / 14 = 0.929
- table-insert: (3 + 2 + 1) / 7 = 6 / 7 = 0.857
- image-replace: (2 + 2 + 2 + 2) / 9 = 8 / 9 = 0.889
- image-insert: (3 + 2) / 5 = 5 / 5 = 1.000
- legacy-doc: (3 + 2 + 1) / 6 = 6 / 6 = 1.000
- verify-safety: (2 + 1 + 2 + 3 + 2 + 2) / 13 = 12 / 13 = 0.923

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 63.50 / 69 = 92.0%
```

Lost weight: rowdel-01 1.5, rowdel-02 1, cell-03 1, tblins-03 1, imgrep-01 1.

## Derivation targets

Tags below threshold (`< 0.9`): **row-delete** (0.72), **cell-edit** (0.89), **table-insert** (0.86, low-n), **image-replace** (0.89) →
`derived/docx.muse-ember-1.1.SKILL.md`.

- **row-delete:** no totals/reflow follow-up; un-merges instead of promoting the next cell to `restart`.
- **cell-edit:** ignores revisions already present in a tracked cell.
- **table-insert:** believes `add_table` gives narrow fixed-size columns.
- **image-replace:** never drops the old image relationship.

## Anomalies

- No truncation: every id has a complete answer, and ids match `questions.yaml` one to one.
- Longest word run shared with a reference answer: 11 words (`docx-imgins-01`,
  "doc add_picture appends a new paragraph at the end of the"). No contamination signal.
