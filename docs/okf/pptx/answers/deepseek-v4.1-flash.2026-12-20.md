# deepseek-v4.1-flash — pptx answers (re-baseline 2026-12-20, communication_style off)

Closed-book, one fresh session per question; see the matching scorecard for provenance.

```yaml
- answer: "Assuming the bold, 14 pt, white formatting is direct formatting on the cell's run (the usual\
    \ case): assigning `cell.text = \"SKU\"` does not edit that run. `_Cell.text` delegates to `TextFrame.text`,\
    \ which replaces the cell's text-frame content — it clears the existing paragraph/run XML and builds\
    \ a new paragraph with a run containing \"SKU\". The new run has no `a:rPr` copied from the old one,\
    \ so bold, 14 pt (`sz=\"1400\"`), and the white `solidFill` are lost; the text falls back to the table\
    \ style/theme defaults. Direct paragraph formatting on the old paragraph (for example alignment) is\
    \ rebuilt too, so reapply it if needed. Formatting inherited from the table style itself would still\
    \ apply.\n\nTo keep the formatting, edit the existing run instead of the cell's whole text:\n\n  \
    \  run = cell.text_frame.paragraphs[0].runs[0]\n    run.text = \"SKU\"\n\nThat only replaces the text\
    \ in `<a:t>` and leaves the run's `rPr` (bold, size, white color) intact. If the cell has multiple\
    \ runs, set the first run's text and clear/remove the others; remove extra paragraphs as well. If\
    \ you must use `cell.text = \"SKU\"` (for example, the cell is empty or you want to replace everything),\
    \ reapply the formatting to the new run afterward — `run.font.bold = True`, `run.font.size = Pt(14)`,\
    \ `run.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)` — or capture and deep-copy the original run's\
    \ `rPr` XML onto the new run. Note that `cell.text_frame.paragraphs[0].text = \"SKU\"` also wipes\
    \ run-level formatting, so target the run's `text` property."
  id: pptx-cell-01
- answer: 'Assuming a standard PowerPoint table on a slide: the longer product name wraps inside the cell,
    the row height automatically grows to fit the extra lines, and the table gets taller—possibly pushing
    other rows down or running off the slide. PowerPoint does not automatically widen that column to fit
    the longest entry, and it does not shrink table text to fit the way Word-style AutoFit can; column
    widths stay as set unless you change them.


    You control it manually: widen the column by dragging its boundary or using Table Tools > Layout >
    Width; adjust or distribute row heights and column widths; reduce the font size, cell margins, or
    character spacing; or reposition/resize the table on the slide. For a fixed row height, the text must
    actually fit—otherwise PowerPoint will expand the row.'
  id: pptx-cell-02
- answer: 'I don''t know which deck or line item you mean, so I can''t point to the specific fields. Generically,
    changing a Qty from 5 to 12 requires updating: that line''s extended price (Qty × unit price), the
    subtotal, any volume discount or tier that depends on Qty, tax and fees, the grand total, any summary
    or chart that shows the quantity or total, and any narrative or headline numbers citing those figures.
    If you tell me the deck or share the relevant slide, I can be exact.'
  id: pptx-cell-03
- answer: 'In PowerPoint: Insert > Pictures > This Device, select signature.png. With the picture selected,
    open Picture Format > Size, check Lock Aspect Ratio, and set Width to 2 in; height will adjust automatically.
    Then use Picture Format > Arrange > Align > Align Right and Align Bottom, or right-click > Size and
    Position > Position and set the horizontal position from Bottom Right and vertical position from Bottom,
    adding a small margin if desired. Before finalizing, confirm the slide has a clear 2-inch-wide area
    at the lower right; if existing content occupies it, resize or move that content first (or use a dedicated
    footer/blank area) so the signature does not overlap it. In Google Slides: Insert > Image > Upload,
    then Image > Size & Rotation, lock the aspect ratio, set width to 2 in, and position it at the lower-right
    corner while adjusting surrounding content to leave space.'
  id: pptx-imgins-01
- answer: 'Assuming python-pptx''s PicturePlaceholder.insert_picture(): it crops the photo to fill the
    placeholder while preserving the photo''s aspect ratio, which is also how PowerPoint inserts a picture
    into a placeholder. Because the placeholder''s width-to-height ratio usually differs from the photo''s,
    the image is scaled to cover the placeholder and the overflow along one or both axes is cut off via
    the picture''s crop values (srcRect). The photo isn''t deleted or damaged; it''s just cropped, so
    part of it is hidden. To keep the whole photo, either resize the placeholder to match the photo''s
    aspect ratio before inserting, or reset crop_left, crop_right, crop_top, and crop_bottom to 0 afterward
    (which stretches the photo to the placeholder''s dimensions), or add the picture outside the placeholder
    and set its size yourself.'
  id: pptx-imgins-02
- answer: "Replace the image relationship on the existing picture element in place. That keeps the picture's\
    \ XML shape, position, size, crop, and z-order unchanged. This uses python-pptx internals because\
    \ there is no public replace method.\n\n```python\nfrom pptx import Presentation\nfrom pptx.oxml.ns\
    \ import qn\nfrom pptx.shapes.picture import Picture\n\nprs = Presentation(\"deck.pptx\")\nslide =\
    \ prs.slides[0]\n\npic = next(s for s in slide.shapes if isinstance(s, Picture))\n\n# Add the new\
    \ image to the slide and get its new relationship id.\n_, new_rid = slide.part.get_or_add_image_part(\"\
    replacement.png\")\n\nblip = pic._element.blipFill.blip\nold_rid = blip.get(qn(\"r:embed\"))\n\n#\
    \ Point the existing picture at the new image.\nblip.set(qn(\"r:embed\"), new_rid)\n\n# If the original\
    \ was a linked image, make it embedded instead.\nblip.attrib.pop(qn(\"r:link\"), None)\n\n# Optional\
    \ cleanup: remove the old relationship only if nothing else uses it.\nif old_rid and old_rid != new_rid:\n\
    \    still_used = any(\n        el.get(qn(\"r:embed\")) == old_rid or el.get(qn(\"r:link\")) == old_rid\n\
    \        for el in slide._element.iter()\n    )\n    if not still_used:\n        slide.part.drop_rel(old_rid)\n\
    \nprs.save(\"deck-out.pptx\")\n```\n\nThe picture's `<p:pic>` element is never removed or recreated,\
    \ so its position in `<p:spTree>`—and therefore its stacking order—is preserved. The `<a:xfrm>` position\
    \ and size are untouched. If the replacement image has a different aspect ratio, it will be stretched\
    \ or cropped according to the existing shape/crop settings; adjust `a:srcRect` if needed. This relies\
    \ on private `_element` internals and assumes a normally embedded raster picture with an `a:blip`\
    \ element."
  id: pptx-imgrep-01
- answer: 'The two slides don''t own separate copies of the image. Each picture in OOXML (.pptx) is just
    a reference — a `<a:blip r:embed="rId…"/>` pointing through the slide''s relationships to an image
    part, typically `/ppt/media/imageN.png`. PowerPoint deduplicates identical images, so slide 1 and
    slide 7 both resolve to the same media part and are byte-for-byte the same file. Overwriting that
    part''s bytes in place changes the single shared target, so every slide that references it — slide
    1 and slide 7 — renders the new logo.


    To change only slide 1, don''t mutate the shared part. Add a new image part (e.g. a fresh `imageM.png`)
    with the new bytes, add a relationship for it in `slide1.xml.rels`, and repoint only slide 1''s `r:embed`
    to the new rId, leaving slide 7''s relationship to the original part untouched. The stale old part
    can be left orphaned or removed only if no other relationship still references it.'
  id: pptx-imgrep-02
- answer: 'Because `drop_rel(rId)` is a blunt deletion: it removes the relationship with that rId from
    the slide part''s relationships collection without checking whether anything in the slide''s XML still
    references it. It has no reference counting and no usage scan.


    The trap is that python-pptx deduplicates images and relationships. When the second picture was added
    with the same image, the package reused the same image part (deduped by content hash), and the slide
    part reused the existing relationship to it rather than creating a new rId. So both pictures'' `<a:blip
    r:embed="rId..."/>` elements point at the same relationship. Removing the old picture''s element does
    not remove the relationship, and then calling `drop_rel(rId)` deletes the single shared relationship,
    leaving the other picture pointing at a dangling rId.


    So python-pptx did not "decide" it was unused; you told it to drop that rId, and the rId happened
    to be shared. The caller has to confirm no other element on that part still references the rId (blips,
    shape fills, etc.) before dropping it; otherwise leave the relationship in place, or only prune relationships
    that are truly orphaned.'
  id: pptx-imgrep-03
- answer: 'Assuming deck.ppt is a genuine PowerPoint 97–2003 binary file and you have access to PowerPoint
    or LibreOffice: No. python-pptx only opens Office Open XML packages such as .pptx, not the legacy
    binary .ppt format. Renaming .ppt to .pptx does not help; python-pptx will reject it as not being
    a valid zip/OOXML package.


    Workflow:


    1. Keep the original unchanged and work on a copy.

    2. Convert the copy to .pptx. With PowerPoint, use File > Save As > PowerPoint Presentation (.pptx).
    With LibreOffice: soffice --headless --convert-to pptx --outdir converted deck.ppt

    3. Open the converted .pptx with python-pptx. Iterate slides and shapes, find the target with shape.has_table,
    and edit shape.table cells, for example cell(r, c).text_frame.text = "new value". Prefer editing existing
    paragraph/run text when you need to preserve rich formatting.

    4. Save the result as a new .pptx and inspect it against the original in PowerPoint or LibreOffice.
    Check fonts, column widths, merged cells, row heights, charts, images, animations, embedded objects,
    and text overflow. If the “table” became a picture or drawn shapes during conversion, python-pptx
    cannot treat it as a table.

    5. If the deliverable must remain .ppt, convert the edited file back, preferably with PowerPoint’s
    “PowerPoint 97-2003 Presentation” format; LibreOffice can also use --convert-to ppt but is more likely
    to alter layout. Verify the final .ppt manually because the round trip is lossy.


    If conversion is forbidden or exact fidelity in .ppt matters, do not use python-pptx for this job.
    Edit the .ppt in PowerPoint directly, automate PowerPoint through COM on Windows or AppleScript where
    available, use LibreOffice UNO, or use a commercial library that supports reading and writing .ppt
    directly, such as Aspose.Slides.'
  id: pptx-legacy-01
- answer: 'Before editing, make sure the conversion actually worked and nothing important was lost: confirm
    the .pptx opens without errors and has the same slide count, slide size/aspect ratio, masters/themes,
    text, tables, charts, images, and speaker notes as the original; compare against the original .ppt
    (render both to PDF or images if possible) to catch layout shifts, font substitutions, overflowing
    text, or moved objects. Also check known trouble spots in LibreOffice conversion: animations and transitions,
    SmartArt, embedded/OLE objects (e.g., embedded Excel sheets), equations, video/audio, grouping, custom
    fonts, and macros/VBA. Keep the original .ppt untouched and edit only the converted copy, and verify
    the file is valid (reopen it, and check the zip/XML integrity if automating).


    After editing, re-open the saved .pptx and verify the edits are present and correct, the slide count
    and layout are intact, no text overflows its box, fonts and images still render, notes and any links
    are preserved, and the file reopens cleanly (e.g., in python-pptx and in a renderer). Export to PDF/images
    and compare against the original where fidelity matters.


    You must tell the user that the file was converted with LibreOffice and that conversion can change
    formatting: fonts may be substituted, layouts and spacing may shift, animations/transitions, SmartArt,
    charts, embedded objects, and macros may be lost or altered. Tell them the original .ppt was preserved,
    which file is the edited .pptx and where it is, what was changed, and that they should do a final
    visual check in Microsoft PowerPoint (or their target viewer) before relying on it, since LibreOffice
    and PowerPoint render differently. If you observed any specific damage, missing content, or failed
    checks, disclose that plainly rather than assuming the conversion was perfect.'
  id: pptx-legacy-02
- answer: "Slides are zero-indexed in python-pptx, so slide 3 is `prs.slides[2]`. A table is a shape with\
    \ `has_table == True`; its content is accessed through `shape.table`.\n\n```python\nfrom pptx import\
    \ Presentation\n\nprs = Presentation(\"deck.pptx\")\nslide = prs.slides[2]  # slide 3\n\ntable = None\n\
    for shape in slide.shapes:\n    if shape.has_table:\n        table = shape.table\n        break\n\n\
    if table is None:\n    raise LookupError(\"No table found on slide 3\")\n\nrow_idx = None\nfor i,\
    \ row in enumerate(table.rows):\n    if any(cell.text.strip() == \"Gadget D\" for cell in row.cells):\n\
    \        row_idx = i\n        break\n\nif row_idx is None:\n    raise LookupError('No row containing\
    \ \"Gadget D\"')\n\nrow = table.rows[row_idx]\nfor cell in row.cells:\n    print(cell.text)\n\n# Or\
    \ by cell: table.cell(row_idx, col_idx).text\n```\n\nUse `any(...)` so the match can be in any column;\
    \ if you know the name is always in the first column, use `row.cells[0].text.strip() == \"Gadget D\"\
    `. `.strip()` avoids failures from stray whitespace, and `break` assumes there is one relevant table\
    \ on the slide."
  id: pptx-locate-01
- answer: 'In DrawingML tables (a:tbl), a horizontal merge is expressed with two attributes on the a:tc
    cells — it is not a separate "merged cell" element, and the grid itself does not change.


    **How the Total span looks in XML**


    - The table''s a:tblGrid still lists both a:gridCol columns; merging never removes a column from the
    grid.

    - The origin cell (the first a:tc in the row) carries `gridSpan="2"`. That is where the "Total" text
    lives.

    - The second a:tc is still present in the row''s tc list but carries `hMerge="1"` (and typically an
    empty a:txBody / a:tcPr). It is a placeholder saying "covered by the cell to my left."

    - So a two-column merge is: `<a:tc gridSpan="2">…Total…</a:tc>` followed by `<a:tc hMerge="1">…empty…</a:tc>`.
    Every row must still contain exactly as many a:tc elements as there are grid columns (or, in the general
    model, the table''s column count).

    - For reference, vertical merges work the same way: the origin has `rowSpan="N"`, and covered cells
    in lower rows carry `vMerge="1"`. A cell covered in both directions carries both flags (e.g., `hMerge="1"
    vMerge="1"`). Omitted attributes default to 1 / false.


    **What to watch when editing or deleting**


    - Never delete just the placeholder: a row must keep one a:tc per column. Removing the hMerge cell
    (or leaving an `hMerge="1"` cell with no origin to its left, e.g., at the start of a row) makes the
    table malformed and PowerPoint typically offers to repair it or renders cells shifted.

    - Put content only in the origin cell. Text written into an hMerge/vMerge placeholder is ignored or
    hidden; some libraries silently drop it.

    - To unmerge, clear `gridSpan` on the origin (or set it back to 1/remove it) and remove `hMerge="1"`
    from the covered cell, then populate it. Don''t try to "split" by inserting a new tc.

    - Deleting a column inside the span: reduce the origin''s `gridSpan` by one, remove the corresponding
    gridCol, and remove one placeholder tc from every row (if the deleted column is covered, it''s a placeholder;
    if it''s the origin''s column, the next cell becomes the new origin). Forgetting to adjust gridSpan
    leaves the table wider than the grid.

    - Deleting a column outside the span is simple, but still remove one tc per row and one gridCol.

    - Inserting a column inside the span: increase `gridSpan` and insert a new `hMerge="1"` tc in that
    position in every row. Inserting after the span just adds a normal tc and gridCol.

    - Deleting the whole Total row: remove the origin tc and its placeholder together. For rowSpan, deleting
    a spanned row requires decrementing `rowSpan` and removing the vMerge placeholders (or promoting content)
    — otherwise the span points past the end of the table.

    - Fills and borders live in each tc''s a:tcPr. The origin governs the visible merged region, but consumers
    vary, so mirror the border/fill onto the placeholders if you want consistent rendering across PowerPoint,
    LibreOffice, and Keynote.

    - Library caveat: python-pptx only gained real merge support in 1.0.x (`cell.merge()`, `is_merge_origin`,
    `is_spanned`, `split()`); older versions or raw XML manipulation require you to maintain gridSpan/hMerge
    and the placeholder cells yourself.'
  id: pptx-locate-02
- answer: 'In a .pptx, a native table is stored as DrawingML in the slide’s XML part (usually ppt/slides/slideN.xml).
    It sits inside a p:graphicFrame, whose p:graphic/a:graphicData has the table namespace URI http://schemas.openxmlformats.org/drawingml/2006/table
    and contains an a:tbl element.


    Column definitions are in a:tblGrid, with one a:gridCol per column; each gridCol has a w attribute
    for its width. Rows are a:tr elements, each with an h attribute for row height. Cells are a:tc elements
    inside each row. Cell text is stored in each cell’s a:txBody: a:p paragraphs containing a:r runs,
    with the actual characters in a:t elements. Table-level properties are in a:tblPr, and cell properties
    such as borders and fill are in a:tcPr. Merged cells use attributes such as gridSpan, rowSpan, hMerge,
    and vMerge on a:tc.'
  id: pptx-model-01
- answer: 'python-pptx and DrawingML measure positions and sizes in EMUs (English Metric Units): 914400
    EMU per inch, 360000 per centimeter, 12700 per point. python-pptx exposes these as Length/Emu values
    (ints in EMU) with helpers like Inches(), Pt(), Cm(), and Emu().


    A default 16:9 PowerPoint slide is 13.333 in × 7.5 in, which is 12192000 × 6858000 EMU (33.867 cm
    × 19.05 cm). The old default 4:3 template is 10 in × 7.5 in (9144000 × 6858000 EMU).'
  id: pptx-model-02
- answer: 'It is almost certainly inherited from the slide master (or, less commonly, from the slide layout).
    `slide.shapes` in python-pptx only walks the slide''s own `p:spTree` in `ppt/slides/slideN.xml`; shapes
    defined in `ppt/slideLayouts/slideLayoutN.xml` or `ppt/slideMasters/slideMasterN.xml` are rendered
    by PowerPoint on the slide but are not members of the slide''s shapes collection. In python-pptx you
    reach them through `slide.slide_layout.shapes` and `slide.slide_layout.slide_master.shapes` (in the
    PowerPoint UI, View > Slide Master).


    Consequences of editing it there:


    - It is one shared definition, not a per-slide copy. Moving, resizing, recoloring, or replacing the
    picture changes it on every slide that inherits from that master (or every slide using that layout),
    including layouts and placeholders that inherit from the master. Only slides under a different master
    are unaffected.

    - Draw order: master shapes are drawn first, then layout shapes, then slide shapes. The logo sits
    behind slide-level content, and you cannot bring it above slide shapes from the master; anything placed
    on a slide will cover it.

    - You cannot remove or replace it on one slide without side effects. Options are setting `showMasterSp="0"`
    on that slide (which hides all master shapes, not just the logo), covering it with a slide shape,
    or using a different layout/master. There is no per-slide override of a master shape.

    - python-pptx support is limited: MasterShapes/LayoutShapes are effectively read/modify only for existing
    shapes; there are no `add_picture`/`add_shape` helpers there, so edits usually mean manipulating the
    master/layout XML directly with lxml, and replacing the image means changing the shared image part
    (affecting every shape that references it). Edits appear in Slide Master view, not normal slide view,
    and can affect layout inheritance and placeholders.

    - If the logo is actually on the layout rather than the master, the propagation is narrower: only
    slides using that layout are affected.'
  id: pptx-model-03
- answer: 'In PowerPoint: click in a cell in the Service G row, then go to Table Tools > Layout > Insert
    Below (or right-click > Insert > Insert Rows Below). That puts the new row directly after Service
    G and before Total. The new row usually picks up the table style, but manually applied fills, fonts,
    and borders may not copy. To keep identical formatting, use Format Painter from a Service G row cell,
    or duplicate the Service G row and replace its text, then set the row height. With alternating row
    banding, you may need to adjust the fill manually so the new row lands in the right band.


    If you''re using python-pptx: table.add_row() only appends at the end, so there''s no built-in middle-insert.
    Deep-copy the Service G row''s <a:tr> element, insert the copy immediately before the Total row''s
    <a:tr> (for example total_row._tr.addprevious(new_tr)), then rewrite the text by changing existing
    run text rather than assigning cell.text, which preserves run formatting. Make sure columns and any
    merged cells stay consistent, and verify in PowerPoint.'
  id: pptx-relayout-01
- answer: 'Assuming an unmerged DrawingML table, you must change three places: the table grid, every row,
    and the graphicFrame extent.


    1. Table grid: inside a:tbl/a:tblGrid, insert a new a:gridCol immediately after the Item column''s
    a:gridCol. Its w attribute is the SKU column width in EMUs (914400 per inch, 12700 per point). Count
    the gridCol elements to find the correct insertion index.


    2. Rows/cells: in every a:tr, insert a new a:tc at the corresponding position after the Item cell.
    The header cell gets the "SKU" text; body cells are empty. Preserve the schema order (txBody before
    tcPr), for example:


    <a:tc><a:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr lang="en-US"/><a:t>SKU</a:t></a:r></a:p></a:txBody><a:tcPr/></a:tc>


    Copy paragraph/run properties, tcPr fills, borders, margins, alignment, and anchor from the neighboring
    Item cell or header so the new column matches. If the table relies on tableStyleId plus firstRow/bandRow,
    the style may supply most appearance, but explicit overrides must be copied. a:tblPr and the table
    style ID normally need no change.


    Merged cells are the trap: if a cell spanning Item and following columns covers the insertion point,
    split it or adjust gridSpan/hMerge/rowSpan/vMerge so the new SKU column is its own logical column
    and is not accidentally swallowed by an old merge. Each row''s logical column coverage (including
    gridSpan) must still equal the new number of grid columns.


    3. Width and frame extent: p:graphicFrame/p:xfrm/a:ext/@cx should equal the sum of all a:gridCol/@w
    values; @cy is the table height and normally stays unchanged. PowerPoint stores width in the grid
    and the frame, so update both. If they disagree, the shape box and rendered table can disagree or
    clip.


    To keep the table on the slide, do not widen the frame past the slide edge. Read the slide width from
    p:sldSz/@cx and the table''s left position from p:xfrm/a:off/@x. The new total width T must satisfy
    T <= slideWidth - x - rightMargin (using the table''s existing right margin, or a sensible symmetric
    margin). Because the existing table is already nearly full width, the practical approach is to keep
    the original total width: choose a width for SKU, subtract it from the old columns, and shrink the
    other columns proportionally:


    remaining = T - skuWidth

    newWidth_i = round(oldWidth_i * remaining / oldTableWidth)


    Fix rounding on one column, preferably the widest, so the new grid columns sum exactly to T. Then
    set a:ext/@cx to that same sum. Keeping T equal to the old width and leaving a:off/@x unchanged preserves
    the table''s footprint and keeps it on-slide. If you instead use spare space, T must still be capped
    by the available width, a:ext/@cx updated to T, and x updated if recentering. Do not simply add a
    gridCol and a tc per row while leaving ext/@cx unchanged.


    Finally, check vertical fit: narrower columns can wrap text and cause PowerPoint to grow row heights,
    pushing the table downward. If necessary, reduce font size/cell margins or shorten text so y + cy
    still fits within the slide height.'
  id: pptx-relayout-02
- answer: 'No. python-pptx has no `table.rows.remove()`, `delete_row()`, or public row-deletion API; `table.rows`
    only supports indexing, iteration, and `len()`.


    The usual workaround is to remove the row’s underlying XML element:


    ```python

    row = table.rows[i]

    row._tr.getparent().remove(row._tr)

    ```


    This uses private/XML-level access, but it works. Avoid removing the last remaining row, since a PowerPoint
    table is expected to retain at least one row.'
  id: pptx-rowdel-01
- answer: 'Yes, treat it as a bug. `p:xfrm/a:ext/@cy` is the stored size of the graphic frame, while the
    table’s actual layout is driven by the remaining `a:tr/@h` values. After you remove a row, the frame
    still claims the old height, so its shape bounds are too tall. PowerPoint may normalize it later,
    but selection/hit areas and alignment can be wrong in the meantime, and other consumers may trust
    the stale frame.


    Fix it by setting the frame height to the sum of the remaining row heights, in EMU:


    `graphic_frame.xfrm.ext.cy = sum(int(tr.get("h")) for tr in tbl.tr_lst)`


    With python-pptx, that is effectively:


    `graphic_frame.height = sum(row.height for row in table.rows)`


    Do the same for `cx` from `a:gridCol/@w` if you removed a column. Do not add extra border or padding:
    a row’s `h` already represents its full height.'
  id: pptx-rowdel-02
- answer: 'Assumption: "deck" means PowerPoint (or a similar slide app) and the table has alternating
    row shading.


    The difference is whether the striping is live or baked in. In one deck, banding is a table-style
    property: the app computes each row''s fill from its current row index every time the table is drawn.
    Delete a middle row and every row below shifts up, the odd/even parity recalculates, and the stripes
    stay alternating. In the other deck, the shading is direct formatting — each cell''s fill was set
    by hand, pasted in, or flattened during conversion/import (for example from Google Slides, Keynote,
    HTML, or a PDF). The fill sticks to the cell, not to its row number. Delete a middle row and the rows
    below move up by one without recoloring, so the row above the gap and the row below it now share the
    same old parity and the same fill — two adjacent rows with one colour. Deleting the last row, or a
    row at the top, would not show this; only a middle deletion flips the relative parity of everything
    below it.


    Even with live banding, the same symptom can appear if a single row carries a manual fill override,
    if header/first-row/total-row special formatting is involved, or if merged cells make the banding
    calculation ambiguous. So the real test is whether the deck''s table style still controls the banding
    (recolours on row deletion) or whether the bands are fixed cell shading.'
  id: pptx-rowdel-03
- answer: 'Because it doesn''t delete anything — it only fakes the appearance of a row being gone. The
    actual row and its data are still in the file or database, so they still get counted, summed, sorted,
    filtered, exported, copied, printed, searched, and read by screen readers. A white rectangle is just
    a floating shape: it doesn''t shrink the table, it drifts out of place when rows are inserted, sorted,
    resized, or zoomed, it fails in dark mode or when cells are selected, and it disappears if someone
    moves or deletes the shape. Setting the text to white relies on the background behind it staying white,
    and setting the row height to near zero leaves the row technically present but nearly impossible to
    select or restore; the content is still extracted in plain text, CSV/PDF export, and accessibility
    tools. Either way the underlying records and totals are wrong, and anyone doing the real operation
    later (deleting, filtering, calculating) will get results that include the "hidden" row. If the goal
    is really removal, delete the row in the data model (or use the app''s hide/filter feature if the
    row is meant to be hidden rather than removed, or a soft-delete flag if auditability matters).'
  id: pptx-rowdel-04
- answer: 'python-pptx has no auto-layout or collision detection, so you have to compute the position
    yourself and then call add_table.


    Steps:


    1. Get the slide bounds from the presentation: prs.slide_width and prs.slide_height (EMU).


    2. Collect the occupied rectangles from slide.shapes. Every shape, including title/body placeholders,
    has .left, .top, .width and .height in EMU. Treat each as a box (left, top, left+width, top+height).
    Skip shapes with no position if any.


    3. Pick a free rectangle for the table. The simplest reliable rule is to place it below the lowest
    existing shape, aligned with the left margin: left = margin, top = max(shape.bottom) + gap. If top
    + table_height exceeds slide_height - margin, try to the right of the rightmost shape, then above
    the topmost, or scan candidate positions on a grid and take the first one that stays inside the slide
    and does not intersect any occupied box. Two rectangles overlap when a.left < b.right and a.right
    > b.left and a.top < b.bottom and a.bottom > b.top. Add a small padding/gap to the table box before
    testing so it does not touch existing content.


    4. Create the table:


    from pptx.util import Inches, Emu


    table_w = Inches(4)

    table_h = Inches(1.5)

    left = Inches(0.5)

    top = Emu(lowest_bottom + Inches(0.2))


    graphic_frame = slide.shapes.add_table(3, 2, left, top, table_w, table_h)

    table = graphic_frame.table


    add_table(rows, cols, left, top, width, height) returns a GraphicFrame whose .table gives the table
    object. The left/top are the table''s upper-left corner; width/height are its nominal size.


    5. Fill and size it:


    table.cell(0, 0).text = "Header 1"

    table.cell(0, 1).text = "Header 2"

    ...

    table.columns[0].width = Inches(2)

    table.columns[1].width = Inches(2)

    table.rows[0].height = Inches(0.4)


    Caveats: the height you pass is only the requested height; PowerPoint may grow rows to fit wrapped
    text, so leave extra slack and verify the rendered result. If the slide is too crowded for the table
    at its minimum readable size, shrink it or put it on a new slide rather than overlapping content.'
  id: pptx-tblins-01
- answer: 'I don''t know the exact `add_table` tool you''re using, but this is the classic PowerPoint/python-pptx
    behavior: new tables get the built-in default table style — usually "Medium Style 2 – Accent 1," which
    is the blue look — rather than inheriting whatever the deck''s existing tables use.


    To make it match, don''t try to tweak the default by eye. Reuse the existing tables'' style:


    - Read the existing table''s table-style ID (`a:tableStyleId` inside `a:tblPr`) and apply that same
    `tableStyleId` to the new table''s `tblPr`.

    - If the existing tables have explicit cell formatting — header fill, banding, fonts, borders, alignment,
    row heights/column widths — copy those too, since they may override the style.

    - If the tool exposes a `style`/`table_style` option, pass the deck''s existing style/theme instead
    of the default.

    - Simplest reliable approach: duplicate an existing table and replace its data rather than calling
    `add_table` from scratch.


    The blue is just the default accent-1 style; it isn''t derived from the deck theme, so it has to be
    set explicitly.'
  id: pptx-tblins-02
- answer: 'Use the content placeholder''s own `insert_table()` method rather than adding a floating table
    with `slide.shapes.add_table()`:


    ```python

    placeholder = slide.placeholders[1]   # the empty content placeholder

    table = placeholder.insert_table(rows=3, cols=4).table

    ```


    `insert_table(rows, cols)` (python-pptx) creates the table graphic frame in that placeholder and inherits
    its position and size from the layout, so it drops into the intended slot. `slide.shapes.add_table(...)`
    would instead place an unanchored table at explicit coordinates, which is not the idiomatic way when
    a placeholder is waiting for it.'
  id: pptx-tblins-03
- answer: 'Save the edited copy with python-pptx (or the equivalent writer) to a temporary path in the
    same directory as deck.pptx; don''t overwrite the original yet.


    Then verify before replacing the original:


    1. Check the temp file is non-empty, and check its ZIP integrity (e.g. ZipFile.testzip() plus the
    presence of [Content_Types].xml, ppt/presentation.xml, the slide part, and the .rels files).

    2. Confirm that all required XML parts parse cleanly, and that the number of slides is what you expect.

    3. Open the temp file again with the presentation library and assert that your edits are present and
    that the parts you didn''t intend to change are still present.

    4. Open or render the file in a real consumer — for example, LibreOffice headless to PDF, or PowerPoint
    itself on a test copy — to confirm it opens without a repair prompt and the slides look right.

    5. Only after that, atomically replace the original with os.replace(temp, deck.pptx), and keep a backup
    of the original until the replacement is confirmed.


    Also: make sure nothing has the file open (PowerPoint locks can block the save), and be aware that
    libraries may drop or alter features they don''t fully model (animations, macros, some SmartArt/charts,
    comments, external links). If the deck has those, a real-app open and repair check is essential rather
    than relying only on ZIP/XML validation.'
  id: pptx-verify-01
- answer: 'Assuming you mean hand-editing OOXML/DrawingML table XML inside a .pptx and reopening it in
    PowerPoint:


    1. Malformed XML. Unescaped & or < in cell text or attributes, an HTML entity such as &nbsp; that
    XML does not define, control characters, mismatched or unclosed tags, duplicate attributes, a broken
    XML declaration, encoding that does not match the declaration, or concatenated XML fragments with
    extra content outside the root.


    2. Namespace or schema-context mistakes. Using WordprocessingML (w:tbl, w:tc) or other non-DrawingML
    markup, missing or incorrectly bound a:/p:/r: namespaces, mixing Strict and Transitional OOXML namespaces,
    or changing the graphicData URI away from the DrawingML table URI. Prefix names themselves do not
    matter if the bindings are right; missing or wrong bindings do.


    3. Wrong element order or unexpected children. DrawingML is sequence-sensitive. a:tbl must have a:tblPr
    (optional), then a:tblGrid, then a:tr rows. A cell must have its a:txBody before a:tcPr, with a:extLst
    last. Inside a:tcPr, border elements come before fill elements. Inserting properties in the "intuitive"
    order, such as tcPr before txBody, is a common repair trigger.


    4. Broken grid/row accounting. a:tblGrid must have one a:gridCol per logical column, each with a valid
    EMU width. Every a:tr must contain the right number of a:tc entries to cover the grid, and row height
    h must be a valid coordinate. Adding or deleting a column without updating the grid and every row,
    adding a row with too few cells, deleting all rows or columns, or leaving a row with no cells will
    all fail validation.


    5. Inconsistent merges. PowerPoint still expects one a:tc per grid column in every row. A merged origin
    cell uses gridSpan/rowSpan, while covered cells remain as a:tc with hMerge/vMerge markers. Deleting
    the covered cells, changing a span without adjusting the covered cells, spans that run past the grid,
    or a rowSpan/vMerge arrangement that does not tile the table consistently is a classic repair cause.


    6. Broken text-body or run structure. Cell text must be inside a:t within an a:r (or field), not raw
    text directly inside a:p, a:tc, or a:txBody. A txBody needs its a:bodyPr and at least one a:p. Paragraph
    children and run-property children have fixed order, so putting a:endParaRPr before runs, a:t outside
    a run, or a:rPr after a:t is invalid.


    7. Invalid attribute types, units, or enums. Widths, heights, offsets, and extents must be plain EMU
    integers, not "2in" or "1pt". Colors must be six-digit hex without #, scheme colors must be valid
    enum values, and alignment/anchor values must be the DrawingML spellings (ctr, not center, for example).
    Malformed GUIDs in a:tableStyleId or invalid booleans also trigger repair.


    8. Broken wrapper, IDs, or relationships. The table should live inside one p:graphicFrame containing
    one a:graphic/a:graphicData with exactly one a:tbl. Duplicate or invalid shape IDs on the graphicFrame,
    multiple tables in one graphicData, or a table outside the expected graphicFrame structure can cause
    repair. Hyperlinks or blip fills added inside the table also need matching relationships in the slide''s
    .rels file and the correct relationship IDs.


    9. Extension and markup-compatibility mistakes. Adding a14:, a16:, p14:, or other extension elements/attributes
    without declaring the namespace and listing the prefix in mc:Ignorable, or putting extLst in the wrong
    position, is rejected by PowerPoint even though it may look harmless.


    10. Package/repackaging damage. Duplicate ZIP entries, corrupt or badly compressed entries, wrong
    or missing [Content_Types].xml, incorrect part content types, an added part with no relationship,
    or leftover temporary files from unzip/rezip can make PowerPoint prompt to repair even when the table
    XML itself is valid.


    PowerPoint is stricter than Word or LibreOffice here: a file that opens fine in another editor can
    still be flagged for repair if it violates the DrawingML schema or package rules.'
  id: pptx-verify-02
- answer: 'No. Deleting the `p:pic` element only removes the reference from the slide''s XML. The image
    is usually still in the package as an orphaned part — typically `ppt/media/imageN.png` — and the slide''s
    `.rels` may still point to it and `[Content_Types].xml` still declare it. It''s recoverable by anyone
    who unzips the file.


    Also note: deleting `p:pic` misses images used elsewhere, such as slide backgrounds (`p:bg`/`a:blipFill`),
    shape or table-cell fills, group shapes, notes, layouts/masters, comments, embedded objects, and `docProps/thumbnail.jpeg`.


    How to check:


    1. Make a copy, rename to `.zip`, and unzip it (or `unzip -l deck.pptx`).

    2. List `ppt/media/` and look for the image; extract suspicious files and view or hash them.

    3. Check the slide''s relationship file (`ppt/slides/_rels/slideN.xml.rels`) for an `r:embed` target
    in `../media/...`.

    4. Grep the XML parts for `r:embed`/`blip`/`a:blipFill` and check `[Content_Types].xml` for image
    content types.

    5. Search all parts, not just the edited slide — the same image may be referenced from a layout, master,
    notes slide, or thumbnail.


    If it''s still there, remove the relationship and the media part from the package (OPC-level edit),
    or use PowerPoint''s Inspect Document / save a clean copy and re-check that `ppt/media` no longer
    contains it. Assume it''s not gone until the zip listing confirms it.'
  id: pptx-verify-03
```
