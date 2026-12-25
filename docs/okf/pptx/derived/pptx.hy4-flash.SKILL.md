---
name: pptx-tuning-hy4-flash
description: >
  Corrective PowerPoint-editing guidance for hy4-flash: the grid model of merged
  cells, table placeholders, locating a table by header, and adding rows or
  columns without invented APIs.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `hy4-flash`
  and the repository contains a PowerPoint deck (`*.pptx` or `*.ppt` at the root
  or up to two directories deep, per meta.yaml detection). Otherwise do not load.
tuned_for: hy4-flash
tuned_version: "4"
stack: pptx
source_scorecard: ../scores/hy4-flash.md
threshold: 0.9
revalidate_when: model_version changes
---
# PowerPoint-editing corrections for hy4-flash

<!-- kaizen:digest -->
**PowerPoint edits (python-pptx):**
1. Every `a:tr` has exactly one `a:tc` per `a:gridCol`, merges included. Never drop a covered cell to make `gridSpan` values add up to the column count.
2. There is no `add_row()`, `add_column()` or `cell.unmerge()`. Deep-copy the `a:tr` / `a:tc`; split a merge with `origin.split()`.
3. Only `TablePlaceholder` has `insert_table`. A content/object placeholder does not: `add_table()` at its box, then remove the empty placeholder.
4. Choose the table by HEADER text (recurse into groups), match the row on exact stripped cell text, assert exactly one hit.
   `table.cell(r, c)` on a covered position returns the hidden cell, not the origin: write to the `is_merge_origin` cell.
5. Adding a row: update totals, set frame height to the sum of row heights, then check `top + height` against the slide height and the shapes below.
6. Longer cell text never clips or autofits: the row GROWS (`a:tr/@h` is a minimum). Widen the column or shrink the font, then check the table bottom.
<!-- /kaizen:digest -->

## pptx-model

- Merge origin: `gridSpan`/`rowSpan`. Covered cells: still present, marked
  `hMerge`/`vMerge`. These attributes sit on `a:tc`, never on `a:tcPr`.
  `table.cell(r, c)` is always the grid position, so on a covered position text
  you write there stays hidden.
- Unmerge with `cell.split()` on the origin.
- `SlidePlaceholder` (body/content/object) has no `insert_table`. Fallback:
  `shapes.add_table(rows, cols, ph.left, ph.top, ph.width, ph.height)`, then
  `ph._element.getparent().remove(ph._element)`.

## table-locate

- `has_table` alone picks any table. Compare the first row to the expected
  header, then collect every row whose key cell `.text.strip()` equals the item.
  Zero or several hits: stop and ask.
- Before writing, if the target cell `is_spanned`, write to its merge origin.

## cell-edit: longer text in a cell

- State it flatly: the column keeps its width, the text wraps and PowerPoint
  grows the row. `a:tr/@h` is a minimum height, not a fixed one.
- Table cells have no autofit (`normAutofit`, `spAutoFit`, `auto_size` do not
  apply), so nothing shrinks the text for you.
- The saved `h` and frame height do not show the growth. Estimate the wrapped
  lines, then widen the column (taking width from another), reduce the font, or
  shorten the text. Check the new bottom against the slide and the shapes below.

## table-relayout

- Add a row: `new = copy.deepcopy(body_tr)`, `total_tr.addprevious(new)`, fill
  through each cell's existing first run, recompute the Total, reset the frame
  height, then check the new bottom against `prs.slide_height` and every shape
  below. Overlap: move shapes or ask.
- Add a column: one new `a:gridCol` and one new `a:tc` in EVERY row, merged rows
  included. Inside a merge, also raise the origin's `gridSpan` and mark the new
  cell `hMerge="1"`: do both, never one instead of the other.

## table-insert

- Before `insert_table`, check the placeholder type; otherwise use `add_table` at
  its box and delete the empty placeholder so no prompt box remains.
