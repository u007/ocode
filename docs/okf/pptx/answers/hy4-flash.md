- id: pptx-model-01
  answer: |-
    A table is a `p:graphicFrame` shape in the slide's `p:spTree`. It contains
    `p:nvGraphicFramePr` (name/id), `p:xfrm` (`a:off`, `a:ext` for position and
    size), and `a:graphic` > `a:graphicData` with
    `uri="http://schemas.openxmlformats.org/drawingml/2006/table"` > `a:tbl`.
    Inside `a:tbl`: `a:tblPr` (style flags and `a:tableStyleId` GUID),
    `a:tblGrid` with one `a:gridCol[@w]` per column, and `a:tr[@h]` rows, each
    holding `a:tc` cells. Each `a:tc` has `a:tcPr` (fill, borders, margins,
    anchor, merge attributes `gridSpan`, `rowSpan`, `hMerge`, `vMerge`) and
    `a:txBody` containing `a:bodyPr`, `a:lstStyle`, `a:p` paragraphs, `a:r`
    runs with `a:rPr` formatting and `a:t` text. python-pptx exposes this as
    `shape.table`, `table.columns`, `table.rows`, and `cell.text_frame`.
- id: pptx-model-02
  answer: |-
    DrawingML uses EMU (English Metric Units): 1 inch = 914400 EMU,
    1 point = 12700 EMU, 1 cm = 360000 EMU. python-pptx stores lengths as
    integer EMU (`Length` subclass of `int`) and offers `Inches()`, `Pt()`,
    `Cm()`, `Emu()` helpers; `prs.slide_width` and `prs.slide_height` return EMU.
    A standard PowerPoint 16:9 widescreen slide is 13.333 in × 7.5 in =
    12192000 × 6858000 EMU. Note the default python-pptx template is older
    4:3 (10 × 7.5 in = 9144000 × 6858000 EMU), so set slide dimensions
    explicitly if you need 16:9.
- id: pptx-model-03
  answer: |-
    The logo lives on the slide master (`prs.slide_masters[i].shapes`) or on a
    slide layout (`slide.slide_layout.shapes`), not on the individual slide;
    slides inherit master/layout shapes, so `slide.shapes` only lists
    slide-specific shapes. Consequences: you cannot move or delete it through
    `slide.shapes`; editing it on the master/layout changes every slide using
    that master/layout (check all masters and layouts, since a deck can carry
    several); to change it on one slide only, add a covering/new picture on
    that slide (and set `showMasterSp="0"` on the slide if you must suppress
    inherited master shapes), or modify the specific layout instead.
- id: pptx-locate-01
  answer: |-
    Iterate slide index 2 (`prs.slides[2]`), select the shape with
    `shape.has_table`, then scan rows for the item name:
    `tbl = next(s.table for s in prs.slides[2].shapes if s.has_table)`;
    `row_idx = next(i for i, row in enumerate(tbl.rows) if row.cells[0].text.strip() == "Gadget D")`
    (adjust the column index to the Item column). Access cells with
    `tbl.cell(row_idx, col_idx)` or `tbl.rows[row_idx].cells[col_idx]`.
    Handle merged cells: `table.cell(r, c)` returns the merge-origin cell for
    spanned coordinates, and trailing empty rows may exist, so strip and
    compare carefully; guard with a not-found check.
- id: pptx-locate-02
  answer: |-
    A horizontal merge is stored on the cells themselves: the origin `a:tc`
    has `gridSpan="2"`, and the covered `a:tc` has `hMerge="1"` (usually with
    empty `a:txBody`). Vertical merges use `rowSpan` on the origin and
    `vMerge="1"` on covered cells. python-pptx sets these via
    `cell.merge(other_cell)` and reports `is_merge_origin`, `is_spanned`,
    `span_width`, `span_height`. Watch when editing: every `a:tr` still has
    one `a:tc` per grid column (merged-away cells remain as placeholders), so
    deleting or inserting a column/row without updating `gridSpan`, `hMerge`,
    `rowSpan`, `vMerge` and `a:gridCol` breaks the grid-to-cell count invariant
    and triggers PowerPoint's repair dialog. Writing to a spanned cell writes
    to its merge origin; unmerge before deleting cells adjacent to the merge,
    and after any structural edit verify each row's spans sum to the number of
    `a:gridCol` elements.
- id: pptx-rowdel-01
  answer: |-
    python-pptx has no public row-deletion API: `table.rows` (`_RowCollection`)
    supports `len`, indexing, and iteration, with no `.remove()` or `.delete()`
    method (there is only a `row.height` setter). Delete at the XML level:
    `tr = table.rows[idx]._tr; tr.getparent().remove(tr)` (equivalently
    `table._tbl.remove(tr)`). Then fix the containing `p:graphicFrame`'s
    `p:xfrm/a:ext/@cy`, adjust any merged cells crossing the deleted row
    (`rowSpan`/`vMerge`), and update explicit banded fills and any computed
    totals. Work on a copy of the original file.
- id: pptx-rowdel-02
  answer: |-
    Yes. `p:graphicFrame/p:xfrm/a:ext/@cy` should equal the sum of the
    `a:tr/@h` heights. After removing an `a:tr`, the frame still declares the
    old height, so PowerPoint/LibreOffice can show extra blank space or stretch
    rows to fill the frame, and subsequent layout calculations or repair checks
    can be affected. Fix by updating the frame height in EMU, e.g.
    `frame.height = sum(row.height for row in table.rows)` (or
    `frame.height -= deleted_row_height`), which writes `p:xfrm/a:ext/@cy`.
    Leave `p:xfrm/a:off` unchanged; also check `ext/@cx` against the sum of
    `a:gridCol/@w`.
- id: pptx-rowdel-03
  answer: |-
    Alternating shading has two possible sources. If the deck relies on a
    built-in table style (`a:tblPr/a:tableStyleId` with `bandRow="1"`),
    PowerPoint computes band colours from row position at render time, so
    deleting a row automatically re-alternates the visible colours. If the
    shading was baked into the file as explicit `a:tcPr/a:solidFill` on each
    cell (common in generated decks, or after applying explicit fills), those
    colours are static; removing a row puts two identical explicit fills
    next to each other. Other decks differ because one uses style-based banding
    (possibly with `firstRow`/`lastRow` flags or a theme style present in
    `ppt/tableStyles.xml`) while the other uses frozen per-cell fills. Fix by
    reassigning explicit alternating fills or re-applying the table style.
- id: pptx-rowdel-04
  answer: |-
    It hides content visually without removing it. The row's text stays in
    `a:txBody`, so text extraction, search, screen readers, accessibility
    tools, version diffs, and anyone unzipping the `.pptx` still see it — a
    real problem for confidential data. White-on-white text or a near-zero row
    height also leaves borders, cell margins, or stray text when the theme,
    font size, or zoom changes; an overlay rectangle shifts out of alignment
    if the slide or table is resized and adds a shape that breaks layout and
    editing. Delete the `a:tr` element instead, adjust frame height, merged
    cells, shading, and dependent totals.
- id: pptx-cell-01
  answer: |-
    `cell.text = "SKU"` replaces the cell's `a:txBody` paragraphs/runs with a
    single new paragraph and run, so the original run-level `a:rPr` (bold,
    14 pt, white colour, typeface) is lost; the text falls back to table
    style/theme defaults. Cell-level `a:tcPr` (fill, borders, margins, anchor)
    is preserved. To keep formatting, set the existing run's text in place:
    `cell.text_frame.paragraphs[0].runs[0].text = "SKU"`, or copy the old
    `a:rPr`/`a:pPr` XML onto the new run, or reapply formatting explicitly
    (`run.font.bold = True`, `run.font.size = Pt(14)`,
    `run.font.color.rgb = RGBColor(255, 255, 255)`). If the cell has multiple
    runs/paragraphs, remove extras deliberately.
- id: pptx-cell-02
  answer: |-
    PowerPoint tables do not auto-widen columns. Column widths stay fixed by
    `a:tblGrid/a:gridCol/@w`, and the longer name wraps inside the cell
    (`a:bodyPr wrap="square"`). Whether rows grow, clip, or overflow depends
    on `a:tr/@h` and the text autofit setting (`a:noAutofit`,
    `a:normAutofit`, `a:spAutoFit`); with fixed row heights text can be
    clipped, or extra wrapped lines push the table downward and overlap
    content below. Control it by widening the Item column ( stealing width
    from other columns, and updating `p:xfrm/a:ext/@cx`), setting row height
    (`a:tr/@h` and `frame.height`), reducing font size or cell margins
    (`cell.margin_left/right`), setting `text_frame.word_wrap` /
    `auto_size`, or shortening the name. Always check the rendered slide.
- id: pptx-cell-03
  answer: |-
    PowerPoint tables store static text, not formulas, so no total updates
    automatically. Recompute and update the line's extended price (if shown),
    subtotal, Total row, any tax/discount/grand total, percentages or shares,
    and any narrative text, callouts, or charts elsewhere in the deck that
    cite the old quantity or total. Keep numeric formatting consistent
    (decimal places, currency symbol, alignment), and check whether the table
    was pasted as an embedded spreadsheet/OLE object that also needs updating.
- id: pptx-relayout-01
  answer: |-
    python-pptx has no `table.rows.insert()`. Work on the XML:
    (1) find the table and the row indices of "Service G" and the Total row;
    (2) pick a representative data row, `new_tr = deepcopy(table.rows[src]._tr)`;
    (3) insert it immediately before the Total row with
    `total_tr.addprevious(new_tr)` (or `table._tbl.insert(position, new_tr)`);
    (4) overwrite each cell's text in its existing first run to preserve
    `a:rPr`/`a:tcPr`, removing extra runs/paragraphs if the template row had
    more; (5) set `a:tr/@h` as needed; (6) update the parent
    `p:graphicFrame`'s `p:xfrm/a:ext/@cy` by adding the new row height
    (`frame.height = sum(row.height for row in table.rows)`);
    (7) fix any `rowSpan`/`vMerge` crossing the insert point, reapply explicit
    alternating fills if used, and recompute the Total. Verify that every row
    still has the right number of `a:tc` entries.
- id: pptx-relayout-02
  answer: |-
    Insert a new `a:gridCol[@w]` into `a:tblGrid` immediately after the Item
    column's `a:gridCol`, and insert a matching `a:tc` (with `a:tcPr` and
    `a:txBody`, copied from neighbouring cells to inherit formatting) at the
    same index in every `a:tr`. Adjust `gridSpan`/`hMerge` on any merged cells
    in affected rows. Because the table nearly fills the slide, keep the frame
    width the same: reduce widths of existing `a:gridCol` entries so that
    `sum(gridCol/@w) == p:xfrm/a:ext/@cx <= prs.slide_width - off/@x`, rather
    than only increasing `ext/@cx` (which would push the table off-slide); if
    you do widen the frame, also shift `p:xfrm/a:off/@x` left or widen only
    within available margin. Update `a:ext/@cy` if row heights change, add
    the SKU text to each row, and validate the grid/cell count invariant.
- id: pptx-tblins-01
  answer: |-
    Collect every existing shape's bounding box (`shape.left`, `.top`,
    `.width`, `.height` in EMU) plus placeholder boxes and slide margins;
    search for a free rectangle inside `prs.slide_width × prs.slide_height`
    that does not intersect any of them (with a small padding). Then call
    `gf = slide.shapes.add_table(rows, cols, left, top, width, height)` using
    `Inches()`/`Emu()` values; `add_table` creates a `p:graphicFrame` with the
    given extents and distributes width/height evenly across
    `a:gridCol/@w` and `a:tr/@h`. Set explicit column widths and row heights
    to fit the content, keeping `sum(col widths) == gf.width` and
    `sum(row heights) == gf.height`. If no free box exists, reduce size,
    reflow existing content, or use another slide.
- id: pptx-tblins-02
  answer: |-
    `add_table` assigns a fixed built-in blue style GUID in
    `a:tblPr/a:tableStyleId` (Medium Style 2 – Accent 1) with default flags,
    so it ignores the deck's own look. Match existing tables by copying their
    table properties and cell formatting: set `new_tbl._tbl.tblPr` attributes
    and `a:tableStyleId` from an existing `a:tblPr`, and copy `a:tcPr`
    (fills, borders, margins, anchor) and paragraph/run `a:pPr`/`a:rPr`
    (font, size, colour, bold) from corresponding header/data cells; ensure
    `firstRow`/`bandRow` flags and theme/master match. Simplest robust option:
    deepcopy an existing table's entire `p:graphicFrame` (unique `p:cNvPr/@id`
    and `@name`), then adjust its rows, columns, dimensions, and text. Add
    explicit fills/fonts if `ppt/tableStyles.xml` does not define the style.
- id: pptx-tblins-03
  answer: |-
    Use the placeholder's geometry rather than inventing coordinates. For a
    true table placeholder (`TablePlaceholder`, type `PP_PLACEHOLDER.TABLE`),
    call `placeholder.insert_table(rows, cols)`, which removes the placeholder
    and puts a table `p:graphicFrame` in its place (returning the new
    graphic frame/table shape). For a generic empty content/object placeholder
    (`SlidePlaceholder`), python-pptx has no `insert_table()`, so read
    `left, top, width, height = placeholder.left, ...`, remove the placeholder
    element (`el = placeholder._element; el.getparent().remove(el)`), and call
    `slide.shapes.add_table(rows, cols, left, top, width, height)`. Then apply
    the deck's table styling as needed. Do not leave both the empty placeholder
    and the table stacked in the same spot.
- id: pptx-imgrep-01
  answer: |-
    Two approaches. (A) Keep the `p:pic` element and swap the image: get the
    new image part/relationship with
    `image_part, rId = slide.part.get_or_add_image_part(path)`, set the picture's
    `a:blip/@r:embed` (`pic._element.blipFill.blip.rEmbed = rId`), update
    `p:cNvPr/@name` and any `a:srcRect` crop or `a:xfrm/a:ext` if needed, then
    drop the old rel only if no other element references it. This keeps
    position, size, crop, alt text, and stacking order. (B) Add a new picture:
    `new = slide.shapes.add_picture(path, pic.left, pic.top, pic.width, pic.height)`
    then move `new._element` to the old element's index in `spTree`
    (`old.addprevious(new._element)`; remove `old._element` and drop the old
    rel if unused). Never just append without fixing z-order, or the picture
    jumps to the front.
- id: pptx-imgrep-02
  answer: |-
    Image parts are shared. python-pptx deduplicates identical image bytes by
    hash, so both slides' `a:blip/@r:embed` relationships can point to the
    same `/ppt/media/imageN.png` part (or two slides can share one part).
    Overwriting that part's blob changes every picture referencing it.
    Replace only the target logo by creating a distinct image part for the new
    file (`slide.part.get_or_add_image_part(new_path)`) and re-pointing just
    that slide's `a:blip/@r:embed` to the new `rId`, leaving the shared part
    untouched for slide 7. Check all slides' rels for the original media part
    before modifying or deleting it.
- id: pptx-imgrep-03
  answer: |-
    `part.drop_rel(rId)` only removes the relationship entry from
    `slide.xml.rels`; it does not inspect `slide.xml` or other parts for
    remaining references to that `rId`. Several `a:blip` elements on one slide
    (or a blip plus a background/other shape) can legitimately share the same
    `r:embed` value. When that happens, dropping the rel leaves the other
    `a:blip` dangling, so PowerPoint shows a broken image or a repair prompt.
    Before dropping, scan the slide XML for all `//@r:embed` and `//@r:id`
    equal to that `rId` (and check other parts' rels pointing at the same
    target). Only drop when the count is zero, or re-point remaining blips to
    a valid image rel first. Also note `drop_rel` does not remove the media
    part from the package — purge orphan parts separately for true deletion.
- id: pptx-imgins-01
  answer: |-
    Read `prs.slide_width`, `prs.slide_height` and the bounding boxes of all
    existing shapes to find the free bottom-right area. Get the image's aspect
    ratio from `Image.open(path).size` (or python-pptx `Image.from_file`),
    set `width = Inches(2)` and `height = int(width * h / w)` to keep aspect.
    With a margin such as `Inches(0.4)`: `left = prs.slide_width - width -
    margin`, `top = prs.slide_height - height - margin`. Check that this box
    does not intersect any shape; adjust margin/size if it does. Call
    `slide.shapes.add_picture(path, left, top, width=width, height=height)`
    (passing only `width` also preserves aspect ratio automatically). The
    picture is appended last, so it sits on top; verify visually.
- id: pptx-imgins-02
  answer: |-
    `placeholder.insert_picture(path)` fills the placeholder's fixed frame
    while preserving its aspect ratio by cropping the image — it sets an
    `a:srcRect` crop on `a:blipFill` and sizes the `p:pic` to the placeholder's
    `a:ext`. A portrait photo inserted into a landscape/wide placeholder
    therefore loses its top and bottom (or sides) to the crop. Fix by
    pre-resizing or letterboxing the image to the placeholder's aspect ratio,
    changing the placeholder's aspect ratio/dimensions before insertion, or
    bypassing crop: remove the placeholder and use `slide.shapes.add_picture`
    with a box matching the photo's aspect ratio (or clear `a:srcRect` and
    resize the frame after insertion).
- id: pptx-legacy-01
  answer: |-
    No. python-pptx reads only OOXML `.pptx` packages; a `.ppt` is a binary
    OLE2/CFB file and cannot be opened (it fails with a package/not-a-pptx
    error). Workflow: keep the original `.ppt`; convert to `.pptx` with
    LibreOffice (`soffice --headless --convert-to pptx deck.ppt --outdir .`)
    or PowerPoint "Save As .pptx"; open and edit the `.pptx` with python-pptx;
    save to a new path and verify (XML/zip validity, reopen, render to
    PDF/PNG); deliver the `.pptx` and warn the user about conversion drift.
    If they require `.ppt`, convert back as a final step and warn about a
    second lossy conversion. Check for lost macros, fonts, animations, and
    OLE objects.
- id: pptx-legacy-02
  answer: |-
    Before editing: render both the original `.ppt` and the converted `.pptx`
    to PDF/images (LibreOffice headless) and compare slide count, text, tables,
    images, fonts, and positioning; note any conversion artefacts so you do
    not mistake them for your edits. After editing: validate zip/XML integrity,
    reopen with python-pptx to assert the exact requested changes, verify
    relationships/media are intact, and re-render to PDF/PNG for a visual
    check of changed and neighbouring slides (confirm PowerPoint/LibreOffice
    opens without a repair prompt). Tell the user clearly that the source was
    a legacy binary `.ppt`, conversion to `.pptx` is not lossless, the
    original was preserved, and further edits are in `.pptx` (converting back
    to `.ppt` would lose fidelity again).
- id: pptx-verify-01
  answer: |-
    Never overwrite the source in place: save to a new path (`prs.save('deck-edited.pptx')`).
    Then verify: (1) zip integrity via `zipfile.ZipFile(path).testzip()` or
    `unzip -t`; (2) parse every `.xml`/`.rels` part with an XML parser to
    check well-formedness; (3) reopen with `Presentation(path)` and assert
    expected slide count, table cell text, dimensions, and picture presence;
    (4) check relationship targets exist and no `r:id`/`r:embed` is dangling,
    plus table invariants (`gridCol` count vs `a:tc` spans, frame `cx`/`cy` vs
    sums); (5) render with LibreOffice headless to PDF/PNG and visually inspect
    the edited slides against a before-render; (6) ideally open in PowerPoint
    to confirm no repair prompt. Keep a backup and only replace the original
    after all checks pass.
- id: pptx-verify-02
  answer: |-
    Common causes: mismatched table grid — number of `a:gridCol` entries does
    not equal the sum of `a:tc` per row after accounting for `gridSpan`/
    `hMerge`/`rowSpan`/`vMerge`, or invalid merge flags; dangling relationships
    (an `r:embed`/`r:id` whose rel was dropped, or a rel pointing to a
    missing part); duplicate or zero `p:cNvPr/@id` shape IDs; wrong child
    element order or missing required children in `a:tc`, `a:tcPr`, `a:txBody`,
    `a:blipFill` (OOXML sequence is strict); invalid attribute values
    (negative/zero or non-integer EMU dimensions, bad GUIDs); frame `a:ext`
    inconsistent with the sum of `a:tr/@h` or `a:gridCol/@w`; malformed XML
    or namespace declarations; missing or wrong `[Content_Types].xml` overrides
    or `[Content_Types]` entries for added parts; malformed
    `ppt/tableStyles.xml` or unknown `a:tableStyleId`.
- id: pptx-verify-03
  answer: |-
    No. Deleting `p:pic` removes only the reference from that slide's XML;
    the image binary remains in the zip at `/ppt/media/imageN.ext`, and the
    slide's `.rels` may still hold a relationship to it. The bytes can also be
    referenced by other slides, notes, layouts, or masters. To check: list zip
    contents (`unzip -l` / `zipfile.namelist()`), search all XML and `.rels`
    parts for the media filename and the `rId` (`a:blip/@r:embed`), and
    enumerate package parts via python-pptx to spot orphaned media. To truly
    purge it: remove remaining `a:blip` references, call
    `slide.part.drop_rel(rId)` on every rel targeting that part, then drop the
    orphan part from the package (or repackage keeping only reachable parts);
    PowerPoint's Document Inspector can also remove hidden/unused data. Also
    check thumbnails, notes, and embedded objects.
