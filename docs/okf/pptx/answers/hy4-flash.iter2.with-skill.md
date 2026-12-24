- id: pptx-model-01
  answer: 'A .pptx is a ZIP of OOXML parts. Each slide is ppt/slides/slideN.xml with

    <p:sld>/<p:cSld>/<p:spTree>. A table lives in a <p:graphicFrame> shape whose

    <a:graphic>/<a:graphicData uri=".../table"> contains <a:tbl>. Inside <a:tbl>:

    <a:tblPr> (table style id, firstRow/bandRow flags), <a:tblGrid> holding one

    <a:gridCol w="..."/> per column, and one <a:tr h="..."/> per row. Every <a:tr>

    has exactly one <a:tc> per <a:gridCol>, including cells covered by merges.

    Each <a:tc> holds <a:txBody> (<a:bodyPr>, <a:lstStyle>, <a:p> paragraphs with

    <a:r>/<a:rPr>/<a:t> text) followed by <a:tcPr> (fill, borders, margins,

    gridSpan/rowSpan on merge origins, hMerge/vMerge on covered cells). In

    python-pptx: shape.has_table, shape.table.rows / .columns, and

    table.cell(r, c) with grid coordinates.'
- id: pptx-model-02
  answer: 'DrawingML and python-pptx use EMUs (English Metric Units) for positions and

    sizes: 1 inch = 914400 EMU, 1 point = 12700 EMU, 1 cm = 360000 EMU. Use

    Inches(), Pt(), Cm(), or Emu() helpers. A standard PowerPoint 16:9

    widescreen slide is 13.333 x 7.5 in = 12192000 x 6858000 EMU. Note that the

    default template bundled with python-pptx is actually 4:3 (10 x 7.5 in =

    9144000 x 6858000 EMU), so always read prs.slide_width and prs.slide_height

    rather than assuming.'
- id: pptx-model-03
  answer: 'It is on the slide master (ppt/slideMasters/slideMasterN.xml) or a slide

    layout (ppt/slideLayouts/), not in the slide''s own spTree; slide.shapes only

    lists shapes on that slide. Inspect slide.slide_layout.shapes and

    slide.slide_master.shapes. Consequences: editing the master/layout shape

    changes the logo on every slide using that master or layout, so a per-slide

    change cannot be made there without affecting other slides. To suppress or

    replace it on one slide, set showMasterSp="0" on <p:sld>, use a different

    layout, or cover/overlay it on that slide; also check for multiple masters.'
- id: pptx-locate-01
  answer: 'Get slide = prs.slides[2] and walk slide.shapes (recursing into group

    shapes) to collect shapes where shape.has_table. Identify the right table by

    comparing its header row text to the expected headers, not just by

    has_table; assert exactly one such table. Then iterate table.rows (or

    range(len(table.rows))) and collect rows where

    row.cells[key_col].text.strip() == "Gadget D"; assert exactly one hit,

    otherwise stop and ask. Remember cell(r, c) uses grid coordinates and

    covered merge cells have no text, so pick a key column that is not covered.'
- id: pptx-locate-02
  answer: 'The origin cell (first cell of the merge) has gridSpan="2" (or rowSpan) in

    its <a:tcPr>; the covered cell is still present in <a:tr> with hMerge="1"

    (or vMerge="1") in its <a:tcPr>. Row cell count always equals gridCol count.

    python-pptx exposes cell.is_merge_origin, cell.is_spanned,

    cell.span_width/span_height and origin.split() to unmerge. When inserting or

    deleting rows/columns/cells around the merge, keep spans and covered-cell

    markers consistent, never drop covered <a:tc> elements to make counts add

    up, never write text into a covered cell, and never leave dangling

    hMerge/vMerge or a gridSpan beyond the grid width: those cause PowerPoint

    repair errors.'
- id: pptx-rowdel-01
  answer: 'python-pptx has no table.rows.remove() and no row deletion API; rows is a

    read-only sequence backed by <a:tr> elements. Delete via lxml XML: locate

    the row (e.g., by exact stripped cell text) and call

    tbl = shape.table._tbl; tr = tbl.tr_lst[idx]; tr.getparent().remove(tr)

    (or tbl.remove(tr)). Also fix anything the row owned: merged spans crossing

    it, the frame height, and computed values such as totals.'
- id: pptx-rowdel-02
  answer: 'Yes. The graphicFrame''s <p:xfrm><a:ext cy="..."/> (shape.height) is a

    stored, fixed frame height; python-pptx does not recompute it when you edit

    <a:tr> elements. A stale taller value leaves blank space or overlaps shapes

    below; a stale smaller value can clip or cause PowerPoint to auto-expand the

    table on open. Fix by setting shape.height = sum(tr.h for tr in

    shape.table._tbl.tr_lst) (or equivalently summing row.height), which updates

    a:ext cy. Then check shape.top + shape.height against prs.slide_height and

    against every shape below, and move shapes or ask if there is an overlap.'
- id: pptx-rowdel-03
  answer: 'Banded shading comes from either the table style (<a:tblPr bandRow="1">

    plus the style definition in ppt/tableStyles.xml) or explicit per-cell

    <a:tcPr><a:solidFill> overrides. If banding is purely style-driven,

    PowerPoint recomputes alternation after the row is removed. If the deck has

    explicit fills on each row (common after LibreOffice conversion or past

    edits that baked in styles), deleting a row leaves two adjacent rows with

    the same literal fill, so you must reapply alternating fills yourself.

    Check tblPr flags and cell-level solidFill/style overrides to tell which

    case applies.'
- id: pptx-rowdel-04
  answer: 'It only hides the row visually while leaving the real table wrong. The data

    stays in the XML, so it is still searchable, extractable, exposed to screen

    readers, included in PDF/text export, and reappears when the cover shape is

    moved or the theme changes; a white box can also cover other content or

    misalign on other renderers. White text plus near-zero row height leaves a

    phantom <a:tr> that keeps row counts, totals, and frame height wrong, and

    can cause layout or repair problems. Delete the <a:tr> properly, then fix

    the frame height and dependent values.'
- id: pptx-cell-01
  answer: 'cell.text = "SKU" replaces the <a:txBody> paragraph/run content with a fresh

    run that has no <a:rPr>, so the bold, 14 pt, white formatting is lost and

    the cell falls back to default/table-style formatting. Preserve formatting

    by editing the existing first run:

    cell.text_frame.paragraphs[0].runs[0].text = "SKU". If the cell has no run,

    clone the rPr/pPr XML from a comparable cell or set font.bold, font.size,

    and font.color.rgb explicitly after assigning text.'
- id: pptx-cell-02
  answer: 'PowerPoint keeps column widths and row heights fixed unless auto-fit is

    set, so a longer name wraps inside the existing column and may overflow or

    clip (or grow the row via spAutoFit/normAutofit, producing a taller table).

    Control it explicitly: widen the Item column via table.columns[i].width and

    compensate by shrinking other columns so total width still fits the slide;

    raise table.rows[r].height; reduce font size or cell margins; set word_wrap

    and auto_size on the text frame; or shorten the text. Verify left + total

    width <= slide_width, top + height <= slide_height, and no overlap with

    shapes below.'
- id: pptx-cell-03
  answer: 'Recompute all dependent numbers and text in the deck: the line''s amount

    (Qty x unit price), subtotals, the Total row''s Qty and amount cells, tax and

    grand total, plus any summary text, KPI callouts, charts, notes, or

    embedded workbook cells elsewhere that repeat the old quantity or totals.

    Derive values from the table cells rather than hard-coding, and keep the

    Total label merge intact when updating the Total row.'
- id: pptx-relayout-01
  answer: 'Find the "Service G" row and the Total row by exact stripped cell text.

    Deep-copy the Service G <a:tr> with copy.deepcopy, insert it immediately

    before the Total <a:tr> using total_tr.addprevious(new_tr), then fill each

    cell through its existing first run (paragraphs[0].runs[0].text) so font,

    fill, margins and alignment are preserved. Keep the one-<a:tc>-per-

    <a:gridCol> invariant, including covered cells of any merges. Recompute the

    Total row, set the graphicFrame height to the sum of all row heights (shape

    .height = sum(r.height for r in table.rows)), and check top + height against

    prs.slide_height and every shape below; move shapes or ask on overlap.'
- id: pptx-relayout-02
  answer: 'In <a:tblGrid>, add one <a:gridCol w="..."/> after the Item column, and in

    EVERY <a:tr> insert one new <a:tc> at the same grid index (clone a neighbor

    <a:tc> for tcPr/text formatting), including rows containing merges. If a

    merge crosses the insertion point, do BOTH: increment the origin''s gridSpan

    by 1 and mark the new cell hMerge="1" (plus vMerge="1" if vertically

    covered); never only one of the two. To keep the table on the slide, take

    the new column''s width out of existing columns (or shrink the widest ones)

    so the sum of gridCol widths equals the original table width and

    frame.left + frame.width <= prs.slide_width, leaving margin. Recheck frame

    bottom against slide height and shapes below after any height change.'
- id: pptx-tblins-01
  answer: 'First map the bounding boxes of all existing shapes on the slide (and

    visible master/layout shapes such as titles, footers, logos) to find an

    empty rectangle of sufficient size inside slide margins. Ensure left >= 0,

    top >= 0, left + width <= prs.slide_width, top + height <= prs.slide_height,

    and zero intersection with existing shapes. Then call

    slide.shapes.add_table(rows, cols, left, top, width, height) with EMU

    values (Inches(...)/Cm(...)) and populate the returned shape.table cells.

    If the free space corresponds to an empty content placeholder, use its box

    and remove the placeholder element afterwards.'
- id: pptx-tblins-02
  answer: 'add_table assigns the default blue table style GUID

    {5C22544A-7EE6-4342-B048-85BDC9FD1C3A} and default cell formatting. Match

    the deck by copying XML from an existing table: replace the new <a:tblPr>

    (style id, firstRow/lastRow/bandRow/bandCol flags) with the existing one,

    copy the style definition in ppt/tableStyles.xml if needed, and clone

    <a:tcPr> plus paragraph/run properties (<a:pPr>, <a:rPr>) and column widths

    from corresponding cells of the existing table. The simplest robust route

    is to deep-copy an existing table''s <p:graphicFrame> and adjust its row and

    column counts and cell text.'
- id: pptx-tblins-03
  answer: 'Only a TablePlaceholder has insert_table(); a body/content/object

    SlidePlaceholder does not. The idiomatic fallback is to create the table at

    the placeholder''s exact box:

    slide.shapes.add_table(rows, cols, ph.left, ph.top, ph.width, ph.height),

    then delete the now-empty placeholder with

    ph._element.getparent().remove(ph._element) so no "Click to add text" prompt

    box remains. Then apply the deck''s table styling and check that the frame

    fits the slide and avoids other shapes.'
- id: pptx-imgrep-01
  answer: 'Record the old picture''s left, top, width, height and its index in

    slide.shapes._spTree. Add the replacement with

    slide.shapes.add_picture(new_path, left, top, width, height), then move its

    <p:pic> element to the old element''s position (remove it from spTree and

    insert with old_el.addprevious(new_el)) before removing the old <p:pic>.

    Copy over original rotation, flips, crop (a:blipFill/a:srcRect) and effects

    if present. Only call slide.part.drop_rel(old_rId) after confirming no

    other element in the slide XML still references that rId.'
- id: pptx-imgrep-02
  answer: 'python-pptx deduplicates image parts by content hash, so both logo pictures

    point to the same ppt/media/imageN.png part (and the same relationship).

    Overwriting that image part''s bytes therefore changes every picture that

    shares it. To replace only one logo, add a distinct image part (via

    add_picture or package.get_or_add_image_part) and repoint only that

    <p:pic>''s <a:blip r:embed> to the new relationship, leaving the shared part

    unchanged.'
- id: pptx-imgrep-03
  answer: 'slide.part.drop_rel(rId) simply removes the relationship from the slide

    part''s rels collection; python-pptx does not scan the slide XML or

    reference-count uses of the rId before dropping it. If another <p:pic> (or

    shape fill) still has r:embed="<that rId>", its reference becomes dangling

    and the image breaks or triggers a repair prompt on open. Before dropping

    any rel, check that the rId appears nowhere else in that part''s XML; if it

    does, keep the rel (or repoint the remaining shapes first).'
- id: pptx-imgins-01
  answer: 'Read the source image dimensions (e.g., with PIL), set width = Inches(2)

    and height = int(width * img_h / img_w) to preserve aspect ratio (or pass

    only width to add_picture and let python-pptx derive height). Compute a

    candidate bottom-right box: left = prs.slide_width - margin - width,

    top = prs.slide_height - margin - height, then test its rectangle against

    all existing shapes'' boxes (including master/layout footers and slide

    numbers). If there is a collision, shift to another free area or ask the

    user; once free, call slide.shapes.add_picture("signature.png", left, top,

    width=width, height=height) without distorting the ratio.'
- id: pptx-imgins-02
  answer: 'PicturePlaceholder.insert_picture() fills the placeholder''s frame and

    crops the image to the placeholder''s aspect ratio (via a:srcRect), rather

    than letterboxing it. A portrait photo inserted into a landscape-shaped

    placeholder therefore loses its top and bottom (or sides). Fix by adding

    the photo with slide.shapes.add_picture at its natural aspect ratio scaled

    to fit inside the placeholder bounds, or by resizing the placeholder frame

    to the photo''s aspect ratio, or by pre-cropping the image deliberately.'
- id: pptx-legacy-01
  answer: 'No. python-pptx only supports OOXML packages (.pptx, .ppsx, .potx), not the

    binary OLE 97-2003 .ppt format; Presentation("deck.ppt") raises an error.

    Workflow: convert first with LibreOffice

    (soffice --headless --convert-to pptx --outdir OUT deck.ppt) or PowerPoint

    Save As .pptx, keep the original .ppt as backup, inspect the converted

    deck for layout/font/table fidelity, edit and save the .pptx with

    python-pptx, then verify visually. Conversion is not lossless, so tell the

    user that formatting may shift and that the output is .pptx.'
- id: pptx-legacy-02
  answer: 'Before editing: compare the converted .pptx against the original .ppt by

    rendering both to PDF/PNG with LibreOffice, and check slide count, table

    structure and cell merges, fonts, images, positions, and master/layout

    elements; note conversion artifacts such as baked-in cell fills, changed

    table styles, shifted boxes, or missing fonts. After editing: re-open with

    python-pptx to assert structure and text, re-render and visually inspect all

    affected slides for overlaps/overflow, check height bounds and totals, and

    confirm PowerPoint opens the file without a repair warning. Tell the user

    explicitly that .ppt -> .pptx conversion is lossy, the deliverable is a

    .pptx, and converting back to .ppt would lose more fidelity.'
- id: pptx-verify-01
  answer: 'Save to a new temporary path first, keeping the original untouched.

    Reopen with Presentation(saved) to confirm it parses and assert slide

    count, table row/column counts, exact cell texts, and geometry bounds;

    check zipfile.ZipFile.testzip() and XML well-formedness of every .xml/.rels

    part; check relationships resolve to existing parts and no confidential

    media remains. Render to PDF/images with LibreOffice and inspect the

    changed slides visually for overlap, clipping, and shading, plus confirm

    PowerPoint shows no repair warning. Only after all checks pass replace the

    original file (with a backup).'
- id: pptx-verify-02
  answer: 'Common table-XML causes: (1) a <a:tr> whose <a:tc> count does not equal

    <a:tblGrid>''s <a:gridCol> count, usually from dropping covered merge cells;

    (2) inconsistent merges - gridSpan/rowSpan not matched by hMerge/vMerge

    covered cells, spans exceeding the grid, or orphan covered cells; (3) broken

    r:embed/r:id references after drop_rel or removed parts; (4) wrong child

    element order (a:tbl: tblPr, tblGrid, tr; a:tc: txBody then tcPr;

    p:graphicFrame: nvGraphicFramePr, xfrm, graphic); (5) missing or invalid

    p:xfrm/ext dimensions or duplicate cNvPr shape ids; (6) malformed XML,

    missing parts, or [Content_Types].xml / .rels inconsistencies.'
- id: pptx-verify-03
  answer: 'No. Removing the <p:pic> hides the image on that slide, but the image bytes

    in ppt/media/ and the slide relationship in

    ppt/slides/_rels/slideN.xml.rels remain in the package; python-pptx does not

    garbage-collect unreferenced parts on save. Check with unzip -l deck.pptx

    for ppt/media files, inspect slideN.xml.rels for image relationships, and

    search the package''s XML/bytes for the rel id or image hash. To truly

    remove it, confirm no other slide or shape shares that image part, then

    drop the relationship and delete the orphaned media part (or clean unused

    parts from the ZIP), and re-validate the saved package.'
