- id: pptx-model-01
  answer: 'A .pptx is a ZIP of OOXML parts; each slide is ppt/slides/slideN.xml.

    A table is a <p:graphicFrame> in the slide''s <p:spTree>, containing

    <p:graphic>/<a:graphicData uri=".../drawingml/2006/table">/<a:tbl>.

    Inside <a:tbl>: <a:tblPr> holds style flags and <a:tableStyleId>;

    <a:tblGrid> holds one <a:gridCol w="..."/> per column; each <a:tr h="...">

    is a row and contains one <a:tc> per gridCol (covered cells of merges

    still exist). Each <a:tc> holds <a:txBody> (<a:bodyPr>, <a:lstStyle>,

    <a:p> with <a:r>/<a:t> for text) and <a:tcPr> for fills, borders, margins,

    and merge attributes (gridSpan/rowSpan/hMerge/vMerge, on <a:tc>).

    Table style definitions can also live in ppt/tableStyles.xml.'
- id: pptx-model-02
  answer: 'DrawingML and python-pptx use EMU (English Metric Units): 1 inch =

    914400 EMU, 1 point = 12700 EMU, 1 cm = 360000 EMU. python-pptx Length

    values are integer EMUs with helpers Inches(), Pt(), Cm(), Emu().

    A standard 16:9 (widescreen) slide is 13.333 in x 7.5 in, i.e.

    12192000 x 6858000 EMU. Note python-pptx''s bundled default template is

    4:3 (10 x 7.5 in = 9144000 x 6858000 EMU), so set slide_width to

    Inches(13.333) (12192000) explicitly when building a 16:9 deck.'
- id: pptx-model-03
  answer: 'It is inherited from the slide master (prs.slide_masters[i].shapes)

    or the slide layout (slide.slide_layout.shapes), possibly also as a

    slide background or in a master/layout background element; it is not

    a shape in slide.shapes.

    Consequences: editing it in the master/layout changes every slide that

    inherits from it; you cannot select, move, resize, or delete it through

    slide.shapes; per-slide overrides require dedicating a different layout

    or master, or adding a local copy on top; several masters/layouts may

    each carry a copy, so changing one may leave other slides showing the

    old logo. Inspect all masters and layouts before editing.'
- id: pptx-locate-01
  answer: 'Do not rely on a shape index or has_table alone. Walk slide 3''s shapes

    (recursively into group shapes), collect shapes with shape.has_table,

    and identify the intended table by its header row text (e.g. first row

    cells stripped and joined equals the expected header). Then iterate

    data rows (skip the header), compare the key cell''s .text.strip() to

    "Gadget D", and assert exactly one match; zero or multiple hits means

    stop and ask. If the target cell is spanned (is_spanned), write to its

    merge origin (is_merge_origin) instead, and preserve run formatting by

    editing the existing first run rather than assigning cell.text.'
- id: pptx-locate-02
  answer: 'A horizontal merge is stored on the origin <a:tc> as gridSpan="2",

    with the covered <a:tc> in the next column marked hMerge="1".

    (Vertical merges use rowSpan on the origin and vMerge="1" on covered

    cells.) These attributes sit on <a:tc>, never <a:tcPr>, and every

    <a:tr> must still contain one <a:tc> per <a:gridCol> — never delete

    the covered cell to make spans add up.

    Watch for: table.cell(r, c) returns the cell at that grid position, so

    writing to a covered position writes hidden text; write to the merge

    origin (cell.is_merge_origin / is_spanned in python-pptx; split() on

    the origin unmerges). When inserting/deleting columns or rows through

    the merge, update gridSpan/rowSpan and add/remove covered cells in

    EVERY row consistently, or PowerPoint will report a repair.'
- id: pptx-rowdel-01
  answer: "python-pptx has no table.rows.remove(), no row.delete(), and no\nadd_row()/add_column() API. Remove the row's XML element directly:\n  tr = table.rows[idx]._tr\n  tr.getparent().remove(tr)\nBefore doing so, handle rows/cells merged vertically across the deleted\nrow (adjust or split those merges), then recompute dependent totals,\nalternating shading, and the graphicFrame's height. Because there is\nno row insertion API either, adding a row is done by deep-copying an\nexisting <a:tr> and inserting it with addprevious()/addnext()."
- id: pptx-rowdel-02
  answer: 'Yes. <p:xfrm>/<a:ext cy> on the enclosing graphicFrame is just the

    frame height; deleting an <a:tr> does not update it. The frame keeps

    its old height, leaving blank space below the shorter table and

    potentially overlapping nothing but misaligning or colliding with

    content if you later rely on that geometry.

    Fix: sum the remaining <a:tr h="..."> values and set the frame height

    to that total (graphic_frame.height = total, or set p:xfrm/a:ext cy).

    Then check top + height against prs.slide_height and against every

    shape below; move shapes or ask the user if there is an overlap.'
- id: pptx-rowdel-03
  answer: 'Row banding has two possible sources. If the deck''s table uses a table

    style with <a:tblPr bandRow="1"> (style in ppt/tableStyles.xml or a

    built-in style GUID) and the cells have no explicit fills, PowerPoint

    recomputes banding from the new row order, so alternating colours stay

    correct. If banding was baked into each cell as explicit <a:tcPr>/<a:solidFill>

    (common when a table was generated programmatically or converted from

    .ppt by LibreOffice), the fills travel with the surviving rows, so two

    formerly separated rows of the same parity become adjacent and match.

    Explicit cell fills also override style banding. Fix by re-applying

    shading by current row index after deletion, or by switching to style

    banding and clearing explicit fills.'
- id: pptx-rowdel-04
  answer: 'The row still exists in the XML, so the data is still in the file:

    extractable/searchable, a leak if confidential, and wrong for any

    downstream reader, totals, or row-count check. Visually it is also

    fragile: an overlay rectangle has its own z-order and geometry, can be

    selected/moved, may cover neighbouring content or show against a

    non-white background, and can break on slide reflow; a near-zero-height

    row with white text still affects the grid and can render as a sliver

    or trigger a repair warning. It also breaks table semantics (keyboard

    navigation, screen readers). The correct edit removes the <a:tr> and

    updates totals, frame height, and row shading.'
- id: pptx-cell-01
  answer: "cell.text = \"SKU\" goes through the text frame's text setter, which\nreplaces the <a:txBody> contents with a fresh paragraph and a single\nrun carrying default formatting. Bold, 14 pt, white font colour, font\nface, and paragraph-level properties (alignment, spacing) are lost.\nTo keep formatting, edit the existing run in place:\n  cell.text_frame.paragraphs[0].runs[0].text = \"SKU\"\nIf multiple runs/paragraphs exist, remove the extras while keeping the\nstyled first run, or save a deepcopy of the original <a:rPr>/<a:pPr>\nand restore it after setting cell.text."
- id: pptx-cell-02
  answer: 'PowerPoint wraps the longer text inside the cell''s margins and grows

    the row height automatically (the <a:tr h> value acts as a minimum),

    which grows the whole table downward and can push it past the slide

    bottom or into shapes below. Columns do not widen automatically.

    Control it with: wider <a:gridCol w> for that column (and a matching

    graphicFrame width), explicit wrapping/line breaks, smaller font size,

    reduced cell margins (margin_left/right), or autofit on the cell''s

    text frame (<a:normAutofit> fontScale / MSO_AUTO_SIZE.TEXT_TO_FIT_SHAPE,

    or noAutofit to prevent shrinking). Then recompute the frame height

    from row heights and verify top + height against slide height and

    shapes below; render in PowerPoint to confirm, since python-pptx does

    not recalculate text-driven row growth.'
- id: pptx-cell-03
  answer: 'Update every derived value tied to that line item: the line total

    (Qty x unit price), the subtotal, any discount/tax, and the grand

    Total row. Also check the rest of the deck for numbers that depend on

    them — KPI callouts, summary text, charts and their embedded workbook

    data — and update those too. Make the cell edits through existing runs

    to preserve formatting, and confirm totals add up and the table still

    fits after any text-driven row growth.'
- id: pptx-relayout-01
  answer: "There is no add_row(). Deep-copy a styled body <a:tr>, insert it just\nbefore the Total row, then fill its cells through their existing first\nrun:\n  new_tr = copy.deepcopy(body_tr._tr)\n  total_tr._tr.addprevious(new_tr)\n  # for each cell: new_cell.text_frame.paragraphs[0].runs[0].text = ...\nCopy from a row with no merges (or explicitly preserve gridSpan/rowSpan\nand hMerge/vMerge so each row still has one <a:tc> per <a:gridCol>).\nThen recompute the Total values, optionally re-apply alternating row\nshading, set graphic_frame.height to the sum of all <a:tr h> values,\nand check top + height against prs.slide_height and every shape below;\nmove shapes or ask if they overlap."
- id: pptx-relayout-02
  answer: 'In <a:tblGrid>, insert one <a:gridCol w="..."> at the Item+1 index,

    and in EVERY <a:tr> insert one <a:tc> at the same index (merged and

    covered rows included). Clone a neighbouring <a:tc> for styling and

    set its text. For any existing horizontal merge that spans the

    insertion point, also increment the origin''s gridSpan by 1 and mark

    the new cell hMerge="1" — do both, never only one; for vertical

    merges, mark new cells in covered rows vMerge="1". Attributes go on

    <a:tc>, not <a:tcPr>, and the row''s cell count must equal the

    gridCol count.

    To keep the table on the slide, shrink other gridCol widths

    (proportionally or from a specific wide column) so the sum of the

    gridCol widths equals the original total width, and keep p:xfrm/a:ext

    cx consistent with that sum. Verify left + width <= prs.slide_width,

    top + height <= prs.slide_height, and no overlap with shapes below.'
- id: pptx-tblins-01
  answer: "First find free space: inspect prs.slide_width/height and the bounding\nboxes (left, top, left+width, top+height) of all existing shapes on\nthe slide, or use an empty content placeholder's box if one exists.\nChoose coordinates with margins that do not intersect any occupied\nbbox and satisfy right <= slide_width, bottom <= slide_height; if no\ngap fits, ask the user or use a new slide.\nCreate with:\n  shape = slide.shapes.add_table(rows, cols, left, top, width, height)\n  table = shape.table\nThen set column widths and row heights, populate cells (preserving\nrun formatting), and match the deck's table style. Verify visually\nthat nothing is covered."
- id: pptx-tblins-02
  answer: 'add_table() emits a default table style (typically the blue

    "Medium Style 2 - Accent 1" GUID {5C22544A-7EE6-4342-B048-85BDC9FD1C3A})

    with default firstRow/bandRow flags, which may not exist or may differ

    from the deck''s own style. Copy <a:tblPr> (including a:tableStyleId and

    firstRow/firstCol/lastRow/bandRow/bandCol flags) from an existing table

    in the deck, and also copy its cell-level formatting (<a:tcPr> fills,

    borders, margins; <a:rPr> font, size, colour, bold; <a:pPr> alignment)

    plus comparable column widths and row heights. If the deck relies on a

    custom style, ensure the corresponding entry exists in ppt/tableStyles.xml.

    Explicit cell fills override style banding, so make both consistent.'
- id: pptx-tblins-03
  answer: "Only a TablePlaceholder has insert_table(); a body/content/object\nSlidePlaceholder does not. The idiomatic fallback is to create the\ntable at the placeholder's geometry and delete the empty placeholder:\n  shapes.add_table(rows, cols, ph.left, ph.top, ph.width, ph.height)\n  ph._element.getparent().remove(ph._element)\nRemoving the placeholder prevents an empty \"Click to add ...\" prompt\nbox from remaining behind/over the table. Then apply the deck's table\nstyle and check that the table fits the slide."
- id: pptx-imgrep-01
  answer: 'Replacing the image part''s bytes mutates a shared part: python-pptx

    deduplicates identical images by hash, so both slides'' pictures point

    to the same image part/relationship. Slide 1 and slide 7 therefore

    display the same underlying blob, and changing it changes both.

    Fix: add a distinct image part and relationship on the target slide

    (slide.part.get_or_add_image_part(new_path) returns (image_part, rId))

    and repoint only that picture''s <a:blip r:embed> (pic.blip_rId = rId),

    leaving the original part untouched for slide 7. Only drop the old

    relationship after confirming no other shape or slide references it;

    also ensure the new image''s format matches the part''s extension and

    content type.'
- id: pptx-imgrep-02
  answer: 'python-pptx''s drop_rel() removes the relationship from the slide''s

    .rels unconditionally; it does not reference-count XML usages of that

    rId. Because image parts are deduplicated, two pictures on the same

    slide can share one r:embed value. Dropping it leaves the second

    picture''s <a:blip r:embed="rIdX"/> dangling — a broken image or a

    PowerPoint repair prompt.

    Fix: scan the slide XML for all r:embed/r:link/r:id attributes equal

    to that rId (or count shapes using the same part) before dropping;

    only call drop_rel when nothing references it, otherwise first give

    the remaining picture its own image part/relationship.'
- id: pptx-imgrep-03
  answer: "Use the existing picture's geometry and z-order rather than deleting\nand re-adding at the top of the shape tree. Preferred: swap the\nrelationship on the existing p:pic:\n  image_part, rId = slide.part.get_or_add_image_part(\"new.png\")\n  pic.blip_rId = rId\n  # drop old rel only if no other shape references it\nThis keeps left, top, width, height, rotation, crop, alt text, and\nstacking order unchanged. Alternatively, add_picture() at the same\nbox, copy relevant properties, then move the new <p:pic> element to\nthe old one's index in <p:spTree> (old_el.addprevious(new_el), then\nremove old_el) so the z-order is preserved. Check image format vs\npart extension/content type in either approach."
- id: pptx-imgins-01
  answer: "Keep the aspect ratio by specifying only the width (add_picture\ncomputes the height to preserve aspect ratio), or compute it from the\nimage's pixel dimensions: height = width * img_h / img_w, with width =\nInches(2). Then find a free bottom-right spot: compare the candidate\nbox (left = slide_width - margin - 2in, top = slide_height - margin -\nheight, right, bottom) against every existing shape's bbox and adjust\nor ask if it collides. Insert with\n  slide.shapes.add_picture(\"signature.png\", left, top, width=Inches(2), height=h)\nand verify left+width <= slide_width, top+height <= slide_height, no\noverlap, and render to check visually."
- id: pptx-imgins-02
  answer: 'placeholder.insert_picture() fills the placeholder''s frame using a

    stretch/crop-to-fill fit (srcRect cropping to the placeholder''s aspect

    ratio), so it scales the portrait to cover the box and crops the

    overflow — top and bottom (or sides) disappear rather than the image

    being squeezed.

    Fix: compute an aspect-preserving "contain" size that fits inside the

    placeholder box (using the image''s pixel dimensions), center it there

    with slide.shapes.add_picture(path, left, top, width, height), and

    remove the empty placeholder element if you want no leftover prompt

    box. Alternatively resize the placeholder itself to the photo''s

    aspect ratio, or set deliberate a:srcRect crop values.'
- id: pptx-legacy-01
  answer: "No. .ppt is the legacy binary OLE compound-file format (97-2003);\npython-pptx only reads and writes OOXML packages (.pptx/.ppsx/.potx).\nWorkflow: keep the original .ppt as backup, convert to .pptx first\nwith PowerPoint \"Save As\" or LibreOffice\n  soffice --headless --convert-to pptx deck.ppt\nthen edit the .pptx with python-pptx, save, and visually verify in\nPowerPoint/LibreOffice. Agree with the user on the deliverable format:\nif they require .ppt, convert the edited .pptx back with LibreOffice\nand warn about possible fidelity loss; otherwise deliver .pptx."
- id: pptx-legacy-02
  answer: 'Before editing: back up the original .ppt; open the converted .pptx

    and render/compare it against the .ppt (slide count, fonts, table

    styles and merges, images, positions, animations) because LibreOffice

    conversion can reflow text, bake table-style banding into explicit

    cell fills, and alter graphics or fonts. Check the exact XML you plan

    to edit (gridCol count, merge attributes, relationships).

    After editing: reopen with python-pptx, run structural checks (text,

    totals, dimensions, bboxes, rels), then open in PowerPoint/LibreOffice

    to confirm there is no repair warning and visually compare rendered

    slides. Tell the user explicitly that the file was converted from

    legacy .ppt to .pptx, that conversion may have changed appearance,

    that the result is .pptx (or a lossy re-conversion to .ppt), and that

    they should review it in PowerPoint before shipping.'
- id: pptx-verify-01
  answer: "Save to a new path first and keep a backup of the original. Then:\n1. Reopen with Presentation(out_path) to confirm the ZIP and XML parse.\n2. Assert expected content: slide count, target cell text, totals,\n   row/column counts, one <a:tc> per <a:gridCol>, valid merge\n   attributes, no dangling rIds/relationships, and frame geometry\n   (top+height and left+width within slide bounds, no shape overlap).\n3. Unzip and check XML well-formedness / required parts if you edited\n   raw XML.\n4. Open the file in PowerPoint (or LibreOffice) to check for a \"needs\n   to be repaired\" prompt and render slides to images/PDF to inspect\n   layout visually.\nOnly replace the original after these checks pass."
- id: pptx-verify-02
  answer: 'Common causes: wrong child/namespace ordering in XML (e.g. a:tcPr

    before a:txBody, or invalid p:spTree children); fewer or more <a:tc>

    in an <a:tr> than <a:gridCol>; merge mistakes such as gridSpan/rowSpan

    on <a:tcPr> instead of <a:tc>, spans exceeding the grid, raising

    gridSpan without adding covered cells, setting hMerge/vMerge without

    updating the origin''s span, or deleting covered cells; dangling rIds

    (r:embed pointing to a dropped relationship or missing media part);

    zero/negative extents or heights inconsistent with row heights;

    duplicate p:cNvPr shape IDs or duplicate relationship IDs; image bytes

    overwritten with a different format than the part''s extension/content

    type; malformed/unescaped XML from string manipulation.'
- id: pptx-verify-03
  answer: 'No. Deleting <p:pic> removes only the visible shape; the image file

    still sits in the ZIP at ppt/media/imageN.ext and is still reachable

    through the slide''s relationship in ppt/slides/_rels/slideN.xml.rels

    (python-pptx only omits parts unreachable from the package rel graph

    on save). Other slides, layouts, masters, notes, or a thumbnail in

    docProps/thumbnail.jpeg may also hold the image or a copy of it.

    Check by unzipping and listing ppt/media/*, grepping all .rels and XML

    parts for the rId or media filename, and comparing image hashes.

    To remove it, confirm no other shape uses the rId, call

    slide.part.drop_rel(rId) so the part becomes unreachable, check all

    other parts for the same image, and re-verify a fresh unzip (and

    PowerPoint''s Document Inspector) shows no remaining copy.'
