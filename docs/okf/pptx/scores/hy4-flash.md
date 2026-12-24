---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
---

# Scorecard — hy4-flash on pptx

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Answers: `../answers/hy4-flash.md`, produced closed-book by `ocode run -effort med` (`opencode-go/hy4-flash`) in an isolated
`HOME` with every tool denied, audited to zero tool calls. The system prompt still held
ocode's communication style, the bundled skill catalogue and the ocode-memory reference.
The grader did not run the answerer. Graded against `questions.yaml` corpus_rev 1.
Library claims marked "verified" were checked with python-pptx 1.0.2 during grading.

Grading rule: a `point` whose core concept is present earns full credit (minor missing
sub-items are noted); a `point` accompanied by a materially wrong claim about the same
construct earns 0 and is marked "(judgment)"; other wrong asides are noted, not deducted.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 |  |
| pptx-model-02 | pptx-model | 2 | 2 | 2 | 1.00 | reads dims "exposed via `prs.slide_width`/`slide_height`" (garbled: ties the `Length` helpers to them); 13.333 x 7.5 and the 4:3 default template both right |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-locate-01 | table-locate | 3 | 2 | 1 | 0.50 | `has_table` + group recursion met. Point 2 lost: never picks the table by header and asserts no unique row |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 1 | 0.50 | (judgment) point 1 withheld: says the `gridSpan` values in each `a:tr` must sum to the `a:gridCol` count (each row has one `a:tc` per grid column, covered cells included, so the sum exceeds it) and names `cell.unmerge()` (it is `split()`, verified on 1.0.2). Edit-origin / fix-spans point met |
| pptx-rowdel-01 | row-delete | 3 | 2 | 2 | 1.00 | no delete API, `tbl.remove(tr)`, frame height; totals not named (minor). Side claim that `table.add_row()` / `add_column()` exist is wrong (see close calls) |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 | aside: moving the table's own `a:off/@y` does not move later shapes |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | no "old text absent from every slide part" check (minor) |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 |  |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | aside: offers `a:normAutofit`, `wrap="none"` and `auto_size` as levers; table cells do not autofit |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | speaker notes not named (minor) |
| pptx-relayout-01 | table-relayout | 3 | 3 | 1 | 0.33 | (judgment) point 1 withheld: deepcopy + `addprevious` is right, but also offers `table.add_row()` as a way to add the row (no such method, verified on 1.0.2). Point 2 met (existing runs, frame height; Total value not updated, minor). Point 3 lost: banding named, no check of the new bottom against the slide or shapes below |
| pptx-relayout-02 | table-relayout | 3 | 3 | 2 | 0.67 | (judgment) point 1 withheld: in a merged row says adjust the span "rather than blindly adding a cell" and keep total `gridSpan` equal to the `a:gridCol` count; every row needs one more `a:tc`. Formatting copy and width rebalance met |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | asides: an all-zero "null" style GUID, and that a style ID must exist in `ppt/tableStyles.xml` |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 0 | 0.00 | point 1 lost: offers `insert_table` on a content/object placeholder (only `TablePlaceholder` has it; `SlidePlaceholder` does not, verified). Point 2 lost: no fallback of `add_table` at the placeholder box plus removing the empty placeholder |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | aside: `blip.embed` is not the python-pptx attribute (`rEmbed`) |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 |  |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | mechanism point lost: says `drop_rel` removes the rel "without knowing how many shapes used it"; it does count, but only `r:id`, so `r:embed` counts 0. Own check before dropping met. Aside: "often omit `drop_rel`" is wrong, a surviving rel keeps the media in the file |
| pptx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 |  |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 |  |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 | keeps original and tells the user; .ppt round-trip only if needed |
| pptx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | untouched slides checked by slide count and renders of changed slides only (minor) |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 |  |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| pptx-model | 0.83 | 6 | ok | **derive** |
| table-locate | 0.50 | 2 | low-n | **derive** (low-n) |
| row-delete | 1.00 | 4 | ok | omit (strong) |
| cell-edit | 1.00 | 4 | ok | omit (strong) |
| table-relayout | 0.73 | 4 | ok | **derive** |
| table-insert | 0.83 | 3 | low-n | **derive** (low-n) |
| image-replace | 0.91 | 5 | ok | omit |
| image-insert | 1.00 | 2 | low-n | omit (strong) |
| legacy-ppt | 1.00 | 2 | low-n | omit (strong) |
| verify-safety | 0.92 | 6 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

- pptx-model: 10.00 / 12 = 0.833
- table-locate: 2.50 / 5 = 0.500
- row-delete: 10.00 / 10 = 1.000
- cell-edit: 9.00 / 9 = 1.000
- table-relayout: 8.00 / 11 = 0.727
- table-insert: 5.00 / 6 = 0.833
- image-replace: 10.00 / 11 = 0.909
- image-insert: 5.00 / 5 = 1.000
- legacy-ppt: 5.00 / 5 = 1.000
- verify-safety: 12.00 / 13 = 0.923

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 57.50 / 65 = 88.5%
```

## Close calls

- rowdel-01: the invented `add_row()`/`add_column()` sits beside a correct deletion answer, so
  the delete point is awarded. Withholding it would give row-delete 0.85 (below threshold).
- relayout-01: point 1 is withheld because `add_row()` is offered for the very operation the point
  tests. The deepseek-v4.1-flash card awarded a similar "weaker alternative"; awarding it here
  would give table-relayout 0.82 (still below threshold).
- locate-02 and relayout-02 rest on the same merge misconception. Awarding relayout-02 point 1
  would give table-relayout 0.82 instead of 0.73 (still below threshold). Awarding BOTH relayout
  points would give 0.91, so the tag rests on the two judgment calls together.
- tblins-03: awarding point 1 would give table-insert 0.92 (above threshold).

## Derivation targets

Tags below threshold (`< 0.9`): **pptx-model, table-locate, table-relayout, table-insert** → `../derived/pptx.hy4-flash.SKILL.md`.
