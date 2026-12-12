---
name: docx-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective Word-editing guidance for qwen/qwen4-35b-a3b: row deletion and
  vertical merges, cached field results, tracked-change edits, mid-table row
  insertion, default table width, and removing a replaced image's old part.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves
  to exactly `qwen/qwen4-35b-a3b` AND the repository contains a Word document
  (`*.docx` or `*.doc` at the root or up to two directories deep, per
  meta.yaml detection). For any other model or a repo without Word files, do
  not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: docx
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.9
revalidate_when: model_version changes
---
# Word-editing corrections for qwen/qwen4-35b-a3b

## Row deletion and fields (row-delete)
- Delete a row with `tr = row._tr; tr.getparent().remove(tr)`. Word reflows, so there is no gap to close; then update every total that depended on the row.
- A field such as `{ =SUM(ABOVE) }` shows its CACHED result (the runs between the separate and end fldChars). Neither python-docx nor Word-on-open recomputes it. Compute the new value and write it into the result run, keeping the field. `<w:updateFields w:val="true"/>` only makes Word prompt the user.
- Deleting the row that holds `<w:vMerge w:val="restart"/>`: first move the merged cell's content into the next row's first cell and set `w:vMerge w:val="restart"` on it (drop vMerge if only one row remains in the merge), then delete the row. Do not delete the continuation rows or unmerge instead.

## Cell edits and tracked changes (cell-edit)
- A direct `w:t` rewrite creates no `w:ins`/`w:del`, so it bypasses Track Changes. Decide whether the edit must be tracked; if so write `w:del`/`w:ins` markup, otherwise accept or reject existing revisions in that cell first and confirm `w:delText` no longer holds the old value.
- After changing an input value, recompute the row amount and every total/tax figure from the table data, keep each cell's number format and paragraph alignment, and update field results instead of overwriting them with `cell.text`.

## Table layout and insertion (table-relayout, table-insert)
- `table.add_row()` appends after the Total row and copies only widths. For a mid-table row, `copy.deepcopy(ref_row._tr)` of a styled data row, `total_tr.addprevious(new_tr)` (or `ref_tr.addnext`), then set text through each cell's existing first run. Pick the copied row so alternating shading still alternates.
- `doc.add_table(rows, cols)` is NOT autofit by content: it splits the section text width (page width minus margins) evenly across the columns. To match an existing table reuse its style, its `gridCol` and every `tcW`, its alignment, and its header run formatting.

## Replacing a picture (image-replace)
- Replace one picture with `rId, _ = doc.part.get_or_add_image(path)`, set that `a:blip`'s `r:embed` to `rId`, keep `wp:extent`. Never overwrite the shared part's blob.
- Then delete the old relationship (`del part.rels[old_rId]`, never `drop_rel`) only when no other `a:blip/@r:embed` in that part uses it, so the old media leaves the package; confirm by listing/hashing `word/media/*` in the saved zip.
