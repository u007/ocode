- id: pptx-model-01
  answer: |
    A table is a shape in the slide's shape tree (`p:cSld/p:spTree`). It is stored as a `p:graphicFrame` containing `a:graphic/a:graphicData` whose URI identifies a table, wrapping an `a:tbl` element. Inside `a:tbl`: `a:tblPr` holds table-style ID and banding/first-row flags; `a:tblGrid` holds one `a:gridCol` per grid column with its width attribute `w`; each `a:tr` is a row with height `h`; each `a:tc` is a grid cell, containing `a:tcPr` for fill/borders/margins and `a:txBody/a:p/a:r/a:t` for paragraph/run text. python-pptx exposes this as `shape.has_table`, `shape.table`, `table.rows`, `table.columns`, and `table.cell(r, c)`.
- id: pptx-model-02
  answer: |
    DrawingML uses EMU (English Metric Units) for position and size:
    914400 EMU = 1 inch, 12700 EMU = 1 pt, 360000 EMU = 1 cm, 36000 EMU = 1 mm.
    python-pptx Length values are EMU-backed but can be constructed as
    Inches(), Pt(), Cm(), Mm(), or Emu(). Read prs.slide_width and
    prs.slide_height rather than assuming. The python-pptx default template
    is 4:3, 10 x 7.5 in (9144000 x 6858000 EMU), not 16:9. A modern
    PowerPoint 16:9 deck is commonly 13.333 x 7.5 in
    (12192000 x 6858000 EMU); some 16:9 templates use 10 x 5.625 in.
- id: pptx-model-03
  answer: |
    The logo is almost certainly inherited from the slide master (`p:sldMaster`) or the slide layout (`p:sldLayout`), not stored on the slide itself. `slide.shapes` enumerates only shapes physically on that slide, so master/layout shapes do not appear. Editing it on the master/layout changes every slide/layout inheriting that shape, subject to per-slide placeholder overrides. That is correct for a global branding change but dangerous for a one-slide fix: edit the master only for a global change, edit the layout only for slides using that layout, or add a slide-local copy/override if only one slide should change.
- id: pptx-locate-01
  answer: |
    Use prs.slides[2] for slide 3, then walk its shapes recursively
    (groups contain nested shapes) looking for shape.has_table. Identify a
    table by its header row text, not by has_table alone or by position.
    For each row, compare the key cell's exact stripped text,
    e.g. row.cells[i].text.strip() == "Gadget D", with no substring match.
    Collect all hits and assert exactly one; stop if zero or several match.
- id: pptx-locate-02
  answer: |
    The merge origin cell (top-left) carries `gridSpan="2"` (and `rowSpan` for vertical merges); the covered cell to its right still exists in the row but carries `hMerge="1"` on the `a:tc` element itself (not `tcPr`), typically with empty text. The row is never shortened: cell index always equals grid column, so `table.cell(r, c)` is a grid position, not a visible-cell index among unmerged cells. When editing, inserting, or deleting around the Total label, adjust the origin's `gridSpan` and all covered `hMerge`/`vMerge` cells together, do not delete covered cells as if they were real columns, do not read meaningful text from covered cells, and recompute totals/frame size after any structural change.
- id: pptx-rowdel-01
  answer: |
    There is no table.rows.remove() or supported row-delete API in
    python-pptx. Remove the underlying DrawingML row element directly:
    tr = table.rows[i]._tr; tbl._tbl.remove(tr) (tbl is the a:tbl element).
    Then fix dependent state: set graphic_frame.height to the sum of the
    remaining row heights, fix any merge spans crossing the deleted row,
    re-apply explicit cell banding if used, and recompute any total row.
- id: pptx-rowdel-02
  answer: |
    Yes, it matters. Deleting the `a:tr` removes the row, but `p:graphicFrame/p:xfrm/a:ext/@cy` still describes the old, taller frame, so renderers can leave blank space below the table, misjudge overlap/z-order bounds, or clip/overflow inconsistently (PowerPoint may partly normalize it, other renderers may not). Fix it explicitly: after `tbl.remove(tr)`, set `graphic_frame.height` to the sum of the remaining row heights, `sum(r.height for r in table.rows)` in EMU, and similarly ensure width equals the sum of column widths if columns changed. Then reopen/render to verify.
- id: pptx-rowdel-03
  answer: |
    If shading comes from the table style with bandRow enabled, PowerPoint
    alternates colours by current row position, so deleting a row
    re-alternates automatically and no duplicate neighbours appear. If each
    cell has explicit a:tcPr/a:solidFill fills baked in, those fills stay
    attached to their (now adjacent) rows after deletion, so two neighbours
    can end up the same colour. Re-assign the fills for following rows, or
    clear them and rely on style banding.
- id: pptx-rowdel-04
  answer: |
    Covering the row with a white rectangle or making its text white and height near zero only hides it visually; it does not delete data. The text remains in the XML, is found by search/extraction/accessibility tools, can be uncovered by moving the rectangle or changing theme/selection, still participates in merges, banding, sorting and any totals, and leaves a confusing near-empty row that editors can accidentally revive. A rectangle also remains an extra shape that can intercept clicks and shift with edits. The correct fix is structural: remove the `a:tr`, fix any spans crossing it, re-band following rows if fills are explicit, update the frame height to the sum of remaining row heights, and recompute totals.
- id: pptx-cell-01
  answer: |
    cell.text = "SKU" replaces the cell content with a new paragraph/run,
    discarding the existing run properties — bold, 14 pt, white colour and
    paragraph formatting are typically lost and fall back to style/theme
    defaults. To keep formatting, edit the existing run in place instead:
    cell.text_frame.paragraphs[0].runs[0].text = "SKU" (adding a run only if
    none exists). Alternatively, copy the run's rPr and the paragraph's pPr
    before assignment and restore them afterwards.
- id: pptx-cell-02
  answer: |
    In PowerPoint the row height in `a:tr/@h` is effectively a minimum: a much longer product name wraps within the cell (if word wrap is on) and the row grows taller, pushing the table's effective bottom down, potentially overflowing the slide or overlapping shapes below; font autofit may instead shrink the text if set. python-pptx does not lay out text, so PowerPoint recalculates on render. To control it: shorten the text, reduce the run font size, set text autofit to shrink text on overflow (`text_frame.auto_size = MSO_AUTO_SIZE.TEXT_TO_FIT_SHAPE`), widen the column, reduce cell margins, or deliberately set a larger row height and verify in a renderer that the frame still fits the slide.
- id: pptx-cell-03
  answer: |
    Changing Qty 5 to 12 invalidates every dependent figure: that line's
    amount/total, the subtotal, tax if computed on it, the grand total, and
    any Total row elsewhere in the same table. Also check summary/KPI text
    boxes, chart data, and any other slide quoting the total, and recompute
    them from unit price x quantity rather than editing only the visible cell.
- id: pptx-relayout-01
  answer: |
    `table.add_row()` only appends at the end, which would put the new row after Total, so do not rely on it. Instead locate the table by header text, find the row whose key cell text stripped equals "Service G" and the Total row by exact stripped text, clone the Service G `a:tr` element (deep copy) to preserve formatting, insert the clone immediately before the Total row's `a:tr` (e.g. `total_tr.addprevious(new_tr)`), replace the clone's cell texts, and fix every merged cell in the clone: origin `gridSpan`/`rowSpan` plus covered `hMerge`/`vMerge` cells, keeping one `a:tc` per `a:gridCol`. Then set `graphic_frame.height` to the sum of all row heights, re-apply explicit banding fills to following rows if the table uses per-cell fills (table-style banding re-alternates by itself), recompute the Total, and verify exactly one new row exists between Service G and Total.
- id: pptx-relayout-02
  answer: |
    Keep one a:tc per a:gridCol in every row, merges included — cell index
    must always equal grid column index. Insert a new a:gridCol at the right
    index in a:tblGrid and a new a:tc at that same index in every a:tr,
    applying the header style to the header cell; if a merge covers that
    position, adjust the origin's gridSpan and the covered cells' hMerge
    attributes together. To keep the table on the slide, the gridCol widths
    must sum to the graphic frame width (cx in spPr/xfrm), which must fit
    within prs.slide_width minus the left offset — so take the new column's
    width from the other columns (e.g. shrink Item), update all gridCol w
    values and the frame extents consistently, and allow header text to wrap
    or reduce font size if needed.
- id: pptx-tblins-01
  answer: |
    Read `prs.slide_width`/`prs.slide_height` (the python-pptx default 10 x 7.5 in deck is 4:3, not 16:9). Inspect every existing shape's `left/top/width/height` bounding box and choose a free rectangle inside the slide margins that overlaps none of them; if the slide is full, use an empty area found from those boxes rather than guessing coordinates. Create the table with `shapes.add_table(3, 2, left, top, width, height)` using EMU/Inches values for that free box (rows, cols = 3, 2), then set column widths and row heights summing to the chosen width/height, apply a table style/fills, and fill the cells. Verify no bbox intersection with existing shapes before saving.
- id: pptx-tblins-02
  answer: |
    add_table applies python-pptx/PowerPoint's default medium table style
    (blue), identified by a GUID in a:tableStyleId inside a:tbl.tblPr. To
    match the deck, copy the a:tableStyleId GUID from an existing table in
    the deck into the new table, and copy its tblPr flags (firstRow,
    horzBanding/bandRow etc.). If the existing look is from explicit cell
    fills/fonts rather than a style, reproduce those properties per cell
    instead of relying on the style.
- id: pptx-tblins-03
  answer: |
    Check the placeholder type first: only a `TablePlaceholder` (placeholder format type TABLE) has `insert_table(rows, cols)`. A body/content placeholder is a `SlidePlaceholder` and has no `insert_table`, regardless of library version. For a content placeholder, take its bounding box (`left`, `top`, `width`, `height`), call `slide.shapes.add_table(rows, cols, ...)` at exactly that box, style/size the resulting table, then remove the now-empty placeholder shape element from the tree. If it genuinely is a TablePlaceholder, use `placeholder.insert_table(rows, cols)` instead and fill the returned table.
- id: pptx-imgrep-01
  answer: |
    Record old_pic.left/top/width/height and its index in slide.shapes._spTree.
    Add the new image with slide.shapes.add_picture(new_path, left, top,
    width, height), then move the new picture element to the old element's
    index in the spTree (insert it there, remove the old p:pic element) so
    stacking/z-order is preserved. If aspect ratios differ, add_picture with
    both width and height distorts the image; instead size to fit and set
    crop attributes to match the old picture's crop.
- id: pptx-imgrep-02
  answer: |
    Identical images are deduplicated into a single image part in the package, shared via relationship IDs by every `p:pic` that uses that exact image (the same file already on slide 1 and slide 7 points at one part). Overwriting that part's bytes in place therefore changes all referencing pictures at once. To change only one slide, do not mutate the shared blob: add the new image as a new part (e.g. insert the replacement picture or assign a new image blob to that one picture shape), repoint only slide 1's `r:embed`, restore z-order, then remove the old picture/part only if no other slide still references it (check `//@r:embed | //@r:link` and drop the rel only when unused).
- id: pptx-imgrep-03
  answer: |
    drop_rel reference-counts only r:id attributes, but pictures reference
    their image part via r:embed on a:blip (//@r:embed | //@r:link). It
    therefore cannot see the surviving picture's reference, concludes the
    relationship is unused, and drops it — leaving the other picture's
    r:embed pointing at a missing rel. Before calling drop_rel, check with
    xpath that no r:embed/r:link still references that rId, and drop only
    when nothing uses it.
- id: pptx-imgins-01
  answer: |
    Inspect existing shapes' boxes and the slide size, then pick a free bottom-right rectangle inside the margin that overlaps nothing. Insert with `slide.shapes.add_picture("signature.png", left, top, width=Inches(2))` and omit `height`: python-pptx preserves the intrinsic aspect ratio. Position it bottom-right by computing `left = slide_width - Inches(2) - margin` and `top = slide_height - computed_height - margin`, where computed height is `Inches(2) * intrinsic_height / intrinsic_width` (from the image size, or read back the inserted shape's height and adjust `top`). Confirm the resulting box does not intersect existing content before saving; a newly added picture sits on top in z-order, so overlap would cover content.
- id: pptx-imgins-02
  answer: |
    placeholder.insert_picture() fills the placeholder's frame: it scales
    the image to cover the shape and crops whatever falls outside the frame,
    ignoring the photo's own aspect ratio. A portrait photo in a landscape
    (or any mismatched-aspect) placeholder therefore loses its top/bottom
    (or sides). Fix by resizing the placeholder to the photo's aspect, or
    add the picture with add_picture() at a fitting size and set crop
    deliberately instead of accepting the placeholder crop.
- id: pptx-legacy-01
  answer: |
    No. python-pptx only opens OOXML `.pptx` (a ZIP of XML parts); legacy `.ppt` (PowerPoint 97-2003) is a binary OLE compound file and cannot be opened by it. Workflow: convert first with PowerPoint (Save As .pptx) or LibreOffice headless (`soffice --headless --convert-to pptx deck.ppt`), edit the resulting `.pptx` with python-pptx, verify it, and deliver the `.pptx`. Converting back to `.ppt`, if required, is a separate lossy step done by PowerPoint/LibreOffice, not by python-pptx; keep the original `.ppt` untouched as the source of truth.
- id: pptx-legacy-02
  answer: |
    python-pptx cannot open legacy binary .ppt at all, so convert first
    (e.g. LibreOffice headless to .pptx) and edit only the converted file.
    Before editing, check that slides, shapes, tables (including merged
    cells and shading), images, fonts and text layout survived conversion;
    after editing, re-check visually/PDF-render for text overflow, shifted
    shapes, lost SmartArt/charts/animations/OLE objects and changed colours.
    Tell the user conversion is lossy: the .pptx is a reconstruction, not a
    faithful copy, fidelity must be reviewed in PowerPoint/LibreOffice, and
    the original .ppt should be retained unedited.
- id: pptx-verify-01
  answer: |
    Save to a new temporary/output file first, never over the only original. Then verify before replacing anything: reopen the output with python-pptx and assert slide count, shape/table counts and the edited texts/values are exactly as intended; check the file is a valid ZIP/package with no broken relationships; open/render it in PowerPoint or LibreOffice (export PDF/screenshots) and visually check overflow, overlaps, merged cells, frame heights and image placement; diff extracted text against expectations. Only after all checks pass, replace the original (keeping a backup of the pre-edit file), and re-open the final path once more.
- id: pptx-verify-02
  answer: |
    Common causes: row a:tc count not equal to a:tblGrid a:gridCol count;
    gridSpan/rowSpan overlapping or inconsistent with hMerge/vMerge covered
    cells; sum of gridCol widths disagreeing with the graphic frame cx;
    broken relationships (e.g. a:blip r:embed pointing to a dropped or
    nonexistent rId); invalid element ordering in a:tc/a:tbl (schema sequence
    violations); malformed tcPr children; duplicate or invalid shape ids;
    and invalid attribute values. PowerPoint validates strictly against the
    DrawingML schema, so any of these triggers the repair prompt.
- id: pptx-verify-03
  answer: |
    Not necessarily. Deleting the `p:pic` element removes that slide's reference, but the image part may still exist orphaned under `ppt/media/` in the package, and the slide's `.rels` entry may remain; python-pptx does not guaranteed-prune it, and if another slide references the same deduplicated part the image legitimately remains in the file. Check by unzipping a copy: list `ppt/media/*`, inspect each slide's `.rels` for image targets and grep slide XML for `r:embed`/`r:link` references to that part, and confirm no remaining reference exists anywhere. To truly purge it, remove the `p:pic`, check with xpath that the old rId is unused, `drop_rel` it only if unused, save, then re-unzip the saved file and confirm the media part is gone (if another slide still uses that same part, give that slide its own replacement first).
