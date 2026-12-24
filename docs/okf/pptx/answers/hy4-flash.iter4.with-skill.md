- id: pptx-model-01
  answer: 'A table is a `p:graphicFrame` in the slide''s `p:spTree`, with its box in `p:xfrm/a:off` and `a:ext`.

    Inside `p:graphicFrame/a:graphic/a:graphicData` (URI `.../drawingml/2006/table`) sits `a:tbl`.

    `a:tbl` holds `a:tblPr` (table style id, firstRow/bandRow flags), `a:tblGrid` with one

    `a:gridCol w="..."` per column, then `a:tr h="..."` rows, each containing exactly one `a:tc`

    per `a:gridCol` (covered cells included). Each `a:tc` has `a:tcPr` (fill, borders, margins)

    and `a:txBody` with `a:p` > `a:r` > `a:rPr` + `a:t` for the text. python-pptx exposes

    `shape.has_table`, `shape.table`, `table.rows`, `table.columns`, `cell.text`.'
- id: pptx-model-02
  answer: 'DrawingML/python-pptx uses EMUs (English Metric Units): 914400 EMU = 1 inch,

    12700 EMU = 1 point, 360000 EMU = 1 cm; use `Inches()`, `Pt()`, `Cm()`.

    A standard 16:9 widescreen slide is 13.333 x 7.5 in = 12192000 x 6858000 EMU.

    Caveat: a fresh `Presentation()` from python-pptx''s own default template is

    10 x 7.5 in = 9144000 x 6858000 EMU (4:3), so set `slide_width`/`slide_height`

    explicitly when targeting 16:9.'
- id: pptx-model-03
  answer: 'It lives on the slide master or a slide layout, not on individual slides; slides inherit

    master and layout shapes during rendering, so `slide.shapes` never lists them.

    Consequences: editing or deleting it there changes every slide using that master/layout,

    not one slide; to change a single slide you must add a picture on that slide (drawn above

    the inherited logo, which still remains in the file). Identify which master/layout owns it

    via `slide.slide_layout.shapes` and `slide.slide_layout.slide_master.shapes`.'
- id: pptx-locate-01
  answer: 'Iterate shapes on `prs.slides[2]`, checking `shape.has_table` (recurse into

    `MSO_SHAPE_TYPE.GROUP` groups if needed), and identify the right table by its header

    row text rather than assuming the first table is correct. Then scan `table.rows` with an

    index and collect rows where `table.cell(r, key_col).text.strip() == "Gadget D"`;

    assert exactly one hit, then write to that row''s cells. If a target cell is spanned/merged,

    write to its merge origin (`cell.is_spanned` → `cell.span_height`/`span_width` origin)

    because `table.cell(r, c)` on a covered grid position returns the hidden cell.'
- id: pptx-locate-02
  answer: 'A horizontal merge is encoded on the `a:tc` elements (never on `a:tcPr`): the origin cell

    has `gridSpan="2"`, and the covered cell in the next grid column has `hMerge="1"` and no

    text. Both `a:tc` elements still exist, so every `a:tr` still has one `a:tc` per

    `a:gridCol`. Vertical merges use `rowSpan` on the origin and `vMerge="1"` on covered cells.

    Editing: `table.cell(r, c)` returns the covered cell at that grid position, so text written

    there stays hidden — write to the origin (`cell.is_merge_origin`, `cell.split()` to unmerge).

    Inserting or deleting columns/rows must preserve the one-`a:tc`-per-`gridCol` invariant and

    keep spans and hMerge/vMerge marks consistent (e.g. inserting inside a merge requires both

    raising the origin''s `gridSpan` and marking the new cell `hMerge="1"`).'
- id: pptx-rowdel-01
  answer: 'python-pptx has no `table.rows.remove()` or any row-delete API. Drop the `a:tr` directly:

    `tbl = shape.table._tbl`, locate the target `a:tr` in `tbl.tr_lst`, then

    `tr.getparent().remove(tr)`. Handle vertical merges crossing that row first (split or

    adjust `rowSpan`/`vMerge`), then recompute `p:xfrm/a:ext/@cy` as the sum of remaining

    `a:tr/@h` values and check for overlaps. Do not simply remove a covered `a:tc`.'
- id: pptx-rowdel-02
  answer: 'Yes. The graphicFrame''s `p:xfrm/a:ext/@cy` defines the table''s frame height; leaving it

    stale makes the box taller than its rows (blank gap, shapes below positioned for the old

    height) or makes PowerPoint rescale/stretch rows to fit the frame on open/edit.

    Fix: set `graphic_frame.height` (equivalently `cy`) to the sum of the remaining `a:tr/@h`

    values, then verify `top + height <= prs.slide_height` and no overlap with shapes below;

    move shapes or ask the user if there is a conflict.'
- id: pptx-rowdel-03
  answer: 'It depends on where the banding comes from. If shading is style-driven via `a:tblPr`

    (`bandRow="1"` and a `a:tableStyleId`), PowerPoint re-applies banding to the remaining

    rows automatically, so alternation stays correct. If shading was baked in as explicit

    `a:tcPr/a:solidFill` on each cell, deleting a row leaves the other rows'' hardcoded fills

    unchanged and two adjacent rows can end up identical. Also check `firstRow`/`lastRow` flags

    and per-cell overrides: special first/last row styling now applies to different rows.'
- id: pptx-rowdel-04
  answer: 'It hides content instead of removing it, leaving real data in the file: the old text stays

    in the XML (`a:t`), searchable, copy-pasteable, exported to PDF/accessibility tools, and

    recoverable by selecting the white text or changing the theme. A near-zero-height row is

    still a row in `a:tbl` (affecting row counts, banding, totals scripts, and possibly repair

    warnings), and a white overlay rectangle adds a shape that can misalign, cover other

    content, or expose the old row when moved. Delete the `a:tr`, shrink the frame height,

    and recompute dependent totals.'
- id: pptx-cell-01
  answer: '`cell.text = "SKU"` replaces the cell''s `a:txBody` content with a fresh paragraph/run

    carrying no `a:rPr`, so the bold, 14 pt, white formatting (and possibly paragraph

    alignment) is lost and the text inherits default/table-style formatting.

    Keep it by editing the existing run in place:

    `cell.text_frame.paragraphs[0].runs[0].text = "SKU"`. If no run exists, save the old

    `a:rPr`/`a:pPr` (or font properties: bold, size, color, name) and apply them to the new

    run/paragraph.'
- id: pptx-cell-02
  answer: 'Table geometry is fixed by `a:gridCol/@w` and `a:tr/@h`; setting `cell.text` does not

    reflow the table. The longer name wraps within the existing column width and can clip or

    overflow the row (or, if PowerPoint auto-grows the row when edited, push the table''s bottom

    into shapes below). Control it via `cell.text_frame.word_wrap`, cell margins, font size,

    and `text_frame.auto_size` / `a:bodyPr` autofit; widen the column (`table.columns[i].width`)

    and/or increase `row.height`, keeping total column widths = frame `cx`, then update the

    graphicFrame''s `cy` to the sum of row heights and check slide bounds and shapes below.'
- id: pptx-cell-03
  answer: 'Recompute every derived value: that row''s extended amount (Qty x unit price), the Qty

    column total if present, line-item subtotal, tax/discount and grand total, plus any

    narrative, KPI, chart or summary text elsewhere in the deck quoting the old quantity or

    totals. Also check that the new text does not wrap and change row/frame height or cause

    overlaps. Derive the numbers from cell values rather than hardcoding them.'
- id: pptx-relayout-01
  answer: 'No `add_row()` exists. Find the table by header text, get the index of the "Service G"

    row and the Total row, and `copy.deepcopy()` a formatted body `a:tr` from the same table.

    Insert it with `total_tr.addprevious(new_tr)` (i.e. after "Service G", before Total).

    Fill each cell through its existing first run so `a:rPr`/`a:tcPr` formatting survives;

    clear stale text from other runs. Keep one `a:tc` per `a:gridCol` and fix any

    `gridSpan`/`rowSpan`/`hMerge`/`vMerge` interactions. Recompute the Total row, set the

    graphicFrame''s `cy` to the sum of `a:tr/@h`, then check `top + height` against

    `prs.slide_height` and shapes below (move shapes or ask on overlap).'
- id: pptx-relayout-02
  answer: 'XML: insert one `a:gridCol w="..."` into `a:tblGrid` after the Item column, and insert one

    `a:tc` at the same index in EVERY `a:tr` (header, body, Total, merged rows included —

    never drop covered cells). Inside a horizontal merge spanning the insertion point, both

    increment the origin''s `gridSpan` by 1 and mark the new `a:tc` with `hMerge="1"`;

    for a vertical merge, mark the new cell `vMerge="1"` accordingly.

    Fit: since the table nearly fills the slide, do not simply widen the frame. Reduce widths

    of existing `a:gridCol` entries (proportionally or from the widest columns) so the sum of

    column widths stays <= the available width and `left + width <= prs.slide_width` with

    margins; update `p:xfrm/a:ext/@cx` if needed, check text wrapping/row heights and shapes

    beside or below the table.'
- id: pptx-tblins-01
  answer: 'First map occupied bounding boxes: all shapes on the slide plus inherited master/layout

    shapes and placeholders, expressed in EMUs. Find an empty rectangle inside

    `0..prs.slide_width` / `0..prs.slide_height` with sensible margins that fits the intended

    table size (if a content placeholder is meant for the table, use its box). Then call

    `slide.shapes.add_table(rows, cols, left, top, width, height)` and populate

    `shape.table` cells. Set column widths and row heights so their sums match `width` and

    `height`, and verify no overlap with existing shapes and no overflow off-slide.'
- id: pptx-tblins-02
  answer: '`add_table` writes a default `a:tblPr/a:tableStyleId` (Medium Style 2 - Accent 1, the blue

    style `{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}`) plus default widths/heights. Copy the

    `a:tblPr` element (style id and flags such as `firstRow`, `bandRow`, `lastRow`) from an

    existing table in the deck, and where needed copy or set explicit cell formatting:

    `a:tcPr` fills and borders, `a:rPr` font name/size/bold/color, margins and alignment.

    Because styles resolve against the deck theme, the same style id in the same deck then

    renders identically; adjust column widths/row heights to match the deck''s proportions.'
- id: pptx-tblins-03
  answer: 'Only `TablePlaceholder` has `insert_table()`; a body/content/object placeholder does not.

    Check `hasattr(ph, "insert_table")` (or its placeholder type). If absent, take the

    placeholder''s geometry and call

    `shape = slide.shapes.add_table(rows, cols, ph.left, ph.top, ph.width, ph.height)`,

    fill `shape.table`, then delete the empty placeholder with

    `ph._element.getparent().remove(ph._element)` so no "Click to add..." prompt box remains.'
- id: pptx-imgrep-01
  answer: 'python-pptx has no `picture.replace()`. Save the old `p:pic` element''s position in

    `p:spTree`, its geometry (`left`, `top`, `width`, `height`), crop and rotation. Add the

    new image with `slide.shapes.add_picture(path, left, top, width, height)`, remove the old

    `p:pic` element, and move the new `p:pic` element into the old element''s slot

    (`old_el.addprevious(new_el)` after removing both) to preserve z-order. Copy over any

    crop/rotation/alt-text/effects if needed. Finally drop the old `r:embed` relationship only

    if no other element on the slide references that rId (shared image parts break otherwise).

    Alternatively, swap the image part/rel target on the existing `p:pic` to keep the exact

    shape and z-order.'
- id: pptx-imgrep-02
  answer: 'Both pictures point at the same image part (`/ppt/media/imageN.png`) via relationships to

    that single part — python-pptx deduplicates identical image blobs by hash. Writing new

    bytes into `picture.image._blob`/the image part mutates the shared part, so every picture

    using it (slide 1 and slide 7) shows the new logo. Fix by giving the target picture its

    own image part: add the new picture via `slide.shapes.add_picture` and swap its `p:pic`

    into the old slot, or create a new image part/relationship and repoint only that

    `p:pic/a:blip/@r:embed`, leaving the original part untouched for slide 7.'
- id: pptx-imgrep-03
  answer: 'python-pptx shares one relationship (`rId`) between all `p:pic` elements on a slide that

    use the same image blob/part. `slide.part.drop_rel(rId)` blindly removes that relationship

    without checking whether other XML elements still reference the rId, so the surviving

    picture''s `a:blip @r:embed` becomes dangling and the image breaks (or triggers a repair

    prompt). Before calling `drop_rel`, scan the slide''s XML for every use of that rId and only

    drop it when unreferenced; note that other slides have their own rels to the same media

    part, so those are unaffected.'
- id: pptx-imgins-01
  answer: 'Get the image''s aspect ratio with PIL (`Image.open("signature.png").size`), set `width=Inches(2)`

    and omit `height` so python-pptx computes the proportional height

    (`slide.shapes.add_picture("signature.png", left, top, width=Inches(2))`). Place it with a

    margin from the bottom-right corner: `left = prs.slide_width - Inches(2) - margin`,

    `top = prs.slide_height - pic.height - margin`. Before inserting, check existing slide,

    layout and master shapes'' bounding boxes for overlap; if the bottom-right is occupied,

    reduce the width, choose another free spot, or ask the user. Verify

    `left + width <= prs.slide_width` and `top + height <= prs.slide_height`.'
- id: pptx-imgins-02
  answer: '`PicturePlaceholder.insert_picture()` fills the placeholder box while preserving the

    photo''s aspect ratio by cropping the overflow (setting `srcRect` crop values), much like

    PowerPoint''s "Fill" behavior. A portrait photo in a wider/shorter placeholder therefore

    loses top and bottom (or sides). To keep the whole photo, insert it with

    `slide.shapes.add_picture()` scaled to fit *inside* the placeholder (contain/letterbox),

    or resize the placeholder to the photo''s aspect ratio, or clear the crop attributes

    (`crop_left/right/top/bottom = 0`) and set explicit `width`/`height` that fit.'
- id: pptx-legacy-01
  answer: 'No. `.ppt` is the binary OLE compound-file format (PowerPoint 97-2003); python-pptx only

    reads OOXML `.pptx`/`.ppsx` packages, so `Presentation("deck.ppt")` fails.

    Workflow: ask the user to save as `.pptx`, or convert with LibreOffice

    (`soffice --headless --convert-to pptx deck.ppt`); check the converted deck''s fidelity

    before editing (tables really are `a:tbl`, images, fonts, slide count), make the edits

    with python-pptx, save as `.pptx`, and tell the user the deliverable is `.pptx`, not `.ppt`.'
- id: pptx-legacy-02
  answer: 'Before editing: compare the converted file against the original (render both to PDF/PNG

    via LibreOffice and inspect visually), verify slide count, text, real table structures

    (not images or grouped shapes), merge cells, images, fonts/theme, and notes; LibreOffice

    conversion can shift layout or alter table styles. After editing: reopen with python-pptx

    to assert the intended changes and XML/rel integrity, render again and diff against the

    converted baseline to confirm no unintended changes, check no overlap or off-slide shapes

    and no repair warnings. Tell the user explicitly that the source was converted from

    legacy `.ppt`, conversion is not lossless, the output is `.pptx`, and they should review

    the result in PowerPoint.'
- id: pptx-verify-01
  answer: 'Save to a new/temporary `.pptx` first; never overwrite the original before verification.

    Reopen the output with `Presentation(out_path)` and assert expected state: slide count,

    table headers/rows/totals, cell text and formatting, shape bounds within

    `slide_width`/`slide_height`, no overlaps, one `a:tc` per `a:gridCol` in every `a:tr`,

    and consistent merge attributes. Check zip integrity (`zipfile.testzip()`) and that no

    relationship references a missing part. Optionally render with LibreOffice to PDF/PNG and

    inspect visually / open in PowerPoint to confirm no repair prompt. Only then back up the

    original and atomically replace it with the verified file.'
- id: pptx-verify-02
  answer: 'Common causes: row `a:tr` has a different number of `a:tc` elements than `a:gridCol`

    in `a:tblGrid` (often from dropping covered merge cells); `gridSpan`/`rowSpan` without

    matching `hMerge`/`vMerge` covered cells, or vice versa; placing `gridSpan`/`hMerge`/

    `vMerge` on `a:tcPr` instead of `a:tc`; wrong child order inside `a:tc`/`a:tbl`/

    `p:spTree` or malformed XML/namespaces; dangling `r:id`/`r:embed` relationships (e.g.

    after `drop_rel` while XML still references the rId) or missing media parts; duplicate

    `p:cNvPr/@id` shape IDs; zero/negative or absurd `a:ext`/`a:gridCol/@w`/`a:tr/@h`

    values; invalid `a:tableStyleId`; corrupt zip entry or mismatched content type/image bytes.'
- id: pptx-verify-03
  answer: 'Not necessarily. Removing `p:pic` only removes the visible reference; the image binary can

    remain in the package as an orphaned `ppt/media/imageN.png` with its slide relationship

    (`ppt/slides/_rels/slideN.xml.rels`), and it may also be used by other slides, masters,

    layouts, notes, or `docProps/thumbnail.jpeg`. Check by unzipping (`zipfile`) and listing

    `ppt/media/*`, grepping all `.xml` and `.rels` parts for the media filename and the rId,

    and inspecting `[Content_Types].xml`. To remove it fully, drop the slide''s rel to that

    image only when no XML element on that slide still uses the rId (and no other slide/

    part needs that media part), remove any content-type override if unused, save, and

    re-check the resulting zip; python-pptx does not guarantee garbage-collection of

    unreferenced media parts.'
