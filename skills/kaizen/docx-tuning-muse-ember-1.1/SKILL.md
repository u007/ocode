---
name: docx-tuning-muse-ember-1.1
description: >
  Corrective Word-editing guidance for muse-ember-1.1: row deletion with
  totals and vertical merges, tracked revisions, add_table default width, and
  dropping a replaced picture's relationship.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `muse-ember-1.1`
  and the repository contains a Word document (`*.docx` or `*.doc` at the root or
  up to two directories deep, per meta.yaml detection). Otherwise do not load.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: docx
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.9
revalidate_when: model_version changes
---
# Word-editing corrections for muse-ember-1.1

<!-- kaizen:digest -->
**Word edits (python-docx): finish the edit:**
1. Delete a row with `tr.getparent().remove(tr)`; Word reflows, then recompute the Total and any repeated figures.
2. Row starting a vertical merge: move its content to the NEXT row's cell and set that cell `w:vMerge w:val="restart"` (drop vMerge only if it is the last one), then delete. Do not un-merge the remaining rows.
3. Tracked document: a clean edit must first accept/reject the `w:ins`/`w:del` already in the cell, then check `w:delText` no longer holds the old value. Turning `w:trackRevisions` off does not do that.
4. `doc.add_table()` splits the full text width EVENLY across its columns (not about 1 inch each). To match another table copy its style, gridCol AND tcW widths, and header run formatting.
5. After repointing `a:blip r:embed`, remove the old rel if no other blip uses it, or the old image stays in `word/media`.
<!-- /kaizen:digest -->

## row-delete

- The removal is half the task: state that following rows move up by
  themselves, then update Total, subtotal, tax and figures quoted in text.
- Vertical merge starting on the doomed row: the merge must survive on the
  remaining rows. Promote the next continuation cell to `restart` and move the
  text into it before removing the `w:tr`.

## cell-edit with Track Changes

- Ask: tracked or clean? Tracked: write `w:del`/`w:delText` and `w:ins` with
  author, date and ids. Clean: unwrap existing `w:ins`, delete existing `w:del`
  in that region, then edit. Either way search `w:delText` for the old value.
  `paragraph.text` and `.runs` skip runs inside `w:ins` and `w:del`.

## table-insert

- Default widths are `(page_width - left_margin - right_margin) / cols` in both
  `w:gridCol` and each `w:tcW`. Set both when matching an existing table.

## image-replace

- `rId, _ = doc.part.get_or_add_image(path)` and set it on the one `a:blip`
  (use the header part for a header logo). Then, if `//@r:embed` and
  `//@r:link` in that part no longer contain the old rId, `drop_rel(old_rId)`
  and confirm by listing the saved zip.
