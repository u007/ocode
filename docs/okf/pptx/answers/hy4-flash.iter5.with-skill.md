- id: pptx-model-01
  answer: 'A .pptx is a ZIP package of OOXML parts. Slide N lives in ppt/slides/slideN.xml

    with root p:sld > p:cSld > p:spTree. A table is a p:graphicFrame (not a p:sp)

    containing p:xfrm (a:off/a:ext for position and size), then a:graphic >

    a:graphicData uri=".../drawingml/2006/table" > a:tbl. Inside a:tbl:

    a:tblPr (style flags such as firstRow/bandRow and styleId), a:tblGrid holding

    one a:gridCol w="..." per column, then one a:tr h="..." per row, each holding

    one a:tc per grid column (covered cells of merges are still present). Each a:tc

    has a:txBody (a:bodyPr, a:lstStyle, a:p > a:r > a:rPr + a:t) and optional

    a:tcPr (fill, borders, margins, anchor). Merge attributes gridSpan/rowSpan and

    hMerge/vMerge sit on a:tc itself, never on a:tcPr.'
- id: pptx-model-02
  answer: 'DrawingML and python-pptx use EMUs (English Metric Units): 914400 EMU per inch,

    360000 EMU per centimetre, 12700 EMU per point. Helpers: Inches(), Pt(), Cm(),

    Emu(). A default widescreen 16:9 PowerPoint slide is 13 1/3 x 7.5 inches =

    12192000 x 6858000 EMU (prs.slide_width, prs.slide_height). Caveat: the default

    template bundled with python-pptx is 4:3, 10 x 7.5 inches (9144000 x 6858000 EMU),

    so always read prs.slide_width/prs.slide_height rather than assuming.'
- id: pptx-model-03
  answer: 'It is inherited from the slide master (prs.slide_masters[i].shapes) or the slide

    layout (slide.slide_layout.shapes); slide.shapes only lists shapes in that slide''s

    own p:spTree, so inherited artwork is invisible to that iteration. Consequences:

    you cannot edit or delete it via the slide, and editing the master/layout copy

    changes every slide using that master/layout (possibly multiple masters/layouts,

    so check all of them). Inherited shapes render behind slide-level shapes with a

    lower z-order and do not count toward len(slide.shapes). To change it on one slide

    only, add a replacement picture on that slide positioned over the inherited logo

    (which then remains underneath in the XML and reappears if the overlay moves).

    To change it everywhere, edit the master/layout shape or its image relationship.'
- id: pptx-locate-01
  answer: 'Index prs.slides[2], walk shapes recursively (group shapes have .shapes), and

    select shapes where shape.has_table is True. Do not trust has_table alone: also

    compare the first row''s stripped cell texts to the expected header. Then collect

    rows where the key cell (e.g. Item column) .text.strip() == "Gadget D", and

    assert exactly one hit; stop and ask on zero or multiple hits. If the target cell

    may be covered by a merge, resolve it first: if cell.is_spanned, find the merge

    origin (cell.is_merge_origin with span_width/span_height covering that grid

    position) and read/write there, because table.cell(r, c) addresses a grid position

    and writes to a hidden covered a:tc otherwise. Sketch:

    for sh in slide.shapes: recurse groups; if sh.has_table and [c.text.strip() for c

    in sh.table.rows[0].cells] == expected_header: hits = [r for r in

    sh.table.rows if r.cells[key_col].text.strip() == "Gadget D"]; assert len(hits)==1.'
- id: pptx-locate-02
  answer: 'The origin a:tc (first column) carries gridSpan="2"; the covered a:tc in the

    second column is still present in that a:tr and carries hMerge="1". Both

    attributes live on a:tc, not a:tcPr, and the row still has exactly one a:tc per

    a:gridCol. Vertical merges use rowSpan on the origin and vMerge="1" on covered

    cells of lower rows. Watch: table.cell(r, c) returns the cell at that grid

    position, so writing text to the covered position writes into the hidden a:tc

    and stays invisible; check cell.is_spanned and write to the merge origin

    (cell.is_merge_origin, cell.span_width/span_height). To unmerge, call

    cell.split() on the origin. Never delete the covered a:tc to make spans add up.

    When inserting or deleting a column inside the span, update both the origin''s

    gridSpan and the covered cells'' hMerge; deleting a row through a vertical merge

    likewise requires adjusting rowSpan/vMerge or splitting first.'
- id: pptx-rowdel-01
  answer: 'python-pptx has no row deletion API: table.rows is a read-only _RowCollection

    supporting len/index/iteration only, with no remove(), pop(), or delete().

    Delete at the XML level with lxml: tr = table.rows[i]._tr (or

    table._tbl.tr_lst[i]); tr.getparent().remove(tr). Before removing, handle any

    merge crossing that row (decrement the origin''s rowSpan or split the merge), and

    afterwards recompute totals, reapply banded shading if explicit, and reset the

    graphic frame height (sum of remaining a:tr/@h). A table must keep at least one

    row. Save to a new path and reopen to verify.'
- id: pptx-rowdel-02
  answer: 'Yes. p:graphicFrame/p:xfrm/a:ext/@cy is the table''s bounding-box height in EMU,

    independent of the sum of a:tr/@h. Leaving it unchanged makes the frame taller

    than its content: blank space remains under the table, the shape''s bounds still

    overlap shapes below it, and PowerPoint may render or select the oversized frame

    inconsistently. Fix by setting graphic_frame.height (which updates a:ext/@cy)

    to sum(int(tr.get(''h'')) for tr in table._tbl.tr_lst), then check

    frame.top + frame.height <= prs.slide_height and against every shape below;

    move those shapes or ask if they would be overlapped.'
- id: pptx-rowdel-03
  answer: 'It depends on how the banding is implemented. If the deck applies explicit fill

    colours per row/cell (a:tcPr/a:solidFill or a:trPr fills), removing an a:tr

    leaves the remaining explicit fills untouched, so two rows that were two apart

    and had the same colour become adjacent and the alternation breaks unless you

    reapply fills. If the deck uses a table style with bandRow enabled

    (a:tblPr/@styleId plus the theme''s tableStyles.xml), PowerPoint computes the

    band colour from the current row index at render time, so deleting a row

    automatically re-bands and colours still alternate. Differences such as

    bandRow="0", firstRow/lastRow special formatting, or fills on only some cells

    also explain why one deck behaves differently from another.'
- id: pptx-rowdel-04
  answer: 'Both are cosmetic hacks that leave the row and its data in the file. A white

    rectangle adds a stray overlapping shape that can shift, break z-order or

    selection, and print differently; white text plus near-zero row height still

    leaves the text searchable, selectable, extractable by scripts, included in

    accessibility/outline and totals, and PowerPoint may re-expand the row when

    editing or reflowing text. For confidential or stale content this fails to

    remove it at all. Correct procedure: remove the a:tr element from a:tbl, fix

    any merges crossing it, recompute totals and banding, and reset the frame''s

    height; only then save and verify.'
- id: pptx-cell-01
  answer: 'cell.text = "SKU" replaces the whole a:txBody text content: python-pptx clears

    all existing paragraphs/runs and creates a fresh paragraph and run with no

    a:rPr, so the bold, 14 pt, white run formatting is lost (the cell falls back to

    default/theme or table-style formatting). Cell-level properties such as fill,

    borders, margins and vertical anchor on a:tcPr/a:bodyPr survive. To keep the

    formatting, edit the existing first run in place:

    cell.text_frame.paragraphs[0].runs[0].text = "SKU"

    (removing any extra runs/paragraphs carefully), or deepcopy the old a:rPr and

    reapply it to the new run, or copy a:rPr from a sibling header run.'
- id: pptx-cell-02
  answer: 'Column widths stay at their a:gridCol/@w values; python-pptx does not reflow

    the table. The longer string wraps inside the fixed cell width (or clips if

    word_wrap is off), creating more lines; the row''s a:tr/@h acts as a minimum

    height, so PowerPoint may expand that row and push the table''s bottom down,

    possibly overlapping shapes below or exceeding slide height. Control it by

    setting cell.text_frame.word_wrap = True, adjusting margins

    (cell.margin_left/right/top/bottom), choosing row heights and column widths

    (redistribute other a:gridCol/@w so total width is unchanged), adjusting

    run.font.size, and configuring a:bodyPr autofit (normAutofit/spAutoFit).

    Recheck frame height = sum of row heights and verify against slide_height and

    shapes below.'
- id: pptx-cell-03
  answer: 'Recompute every dependent value rather than patching one number: the line''s

    extended total (12 x unit price), the subtotal, any discount/tax/shipping,

    the Total row, and any totals, KPIs, charts, or narrative elsewhere in the

    deck that quote the old quantity or amounts. Keep number/currency formatting

    consistent with the other cells, and check that any longer numbers still fit

    the column widths and that the table''s bottom and shapes below remain clear.'
- id: pptx-relayout-01
  answer: 'There is no add_row() in python-pptx. Deep-copy a formatted data a:tr with

    copy.deepcopy(source_tr), insert it immediately before the Total row using

    total_tr.addprevious(new_tr) (lxml), then fill each cell by assigning to its

    existing first run (cell.text_frame.paragraphs[0].runs[0].text = ...) so a:rPr

    formatting is preserved; fix any merges in the copied row. Recompute the Total

    row, then set the graphic frame''s height to the sum of all a:tr/@h

    (graphic_frame.height = sum(...)), and check frame.top + frame.height against

    prs.slide_height and every shape below; move shapes or ask on overlap. Reapply

    explicit banded fills if the deck does not use a table style, then save to a

    new file, reopen and verify.'
- id: pptx-relayout-02
  answer: 'Two coordinated XML changes are required: insert one new a:gridCol into

    a:tblGrid after the Item column''s a:gridCol, and insert exactly one new a:tc at

    the same index in EVERY a:tr (header, data, Total, and rows covered by merges).

    For any horizontal merge spanning the insertion point, increase the origin''s

    gridSpan by 1 AND mark the newly inserted a:tc with hMerge="1" (do both); for

    vertical merges, preserve rowSpan/vMerge on origin and covered cells. Copy

    formatting from an adjacent column''s a:tc/a:rPr and set the header and SKU

    values via existing runs. To keep the table on the slide, keep the sum of

    a:gridCol/@w equal to the frame''s a:ext/@cx by shrinking the existing columns

    proportionally to make room for the new column (or slightly widening the frame

    only if free space exists), so left + width <= prs.slide_width; also check

    wrapped text, frame height, and shapes below.'
- id: pptx-tblins-01
  answer: 'First inspect the slide''s existing shapes (and any inherited layout/master

    placeholders/logo) and compute their bounding boxes in EMU. Choose a free

    rectangle that stays within 0..prs.slide_width and 0..prs.slide_height with a

    clean margin and does not intersect any existing box; if an empty content

    placeholder is reserved for the table, prefer its left/top/width/height.

    Create it with

    gf = slide.shapes.add_table(rows, cols, left, top, width, height)

    and populate gf.table cells via existing runs. If you used a content/object

    placeholder''s box, remove that empty placeholder element

    (ph._element.getparent().remove(ph._element)) so no prompt box remains.

    Set column widths/row heights, then verify the resulting bottom against

    slide_height and neighbouring shapes.'
- id: pptx-tblins-02
  answer: 'add_table assigns the built-in default table style

    ({5C22544A-7EE6-4342-B048-85BDC9FD1C3A}, Medium Style 2 - Accent 1, blue)

    with default font/margins, so it ignores the deck''s custom look. Match an

    existing table by reading its a:tblPr (styleId, firstRow, bandRow, etc.),

    a:tcPr fills/borders/margins/anchors, a:bodyPr settings and a:rPr

    (font, size, bold, colour), then deep-copy those properties onto the new

    table''s a:tblPr, cells and runs; or deep-copy a whole similar graphicFrame and

    adjust its rows/columns. Also ensure the table uses the same theme as the rest

    of the deck, since style colours resolve through theme accents, and match row

    heights and column widths.'
- id: pptx-tblins-03
  answer: 'Check the placeholder type first. Only TablePlaceholder

    (placeholder_format.type == PP_PLACEHOLDER.TABLE) exposes insert_table(rows,

    cols), which returns a GraphicFrame placed at the placeholder''s box and wired

    into the layout''s styling. A body/content/object placeholder has no

    insert_table; the idiomatic fallback is

    gf = slide.shapes.add_table(rows, cols, ph.left, ph.top, ph.width, ph.height)

    followed by removing the now-empty placeholder element

    (ph._element.getparent().remove(ph._element)) so the "Click to add text/table"

    prompt box does not remain, then applying the deck''s table style/formatting.'
- id: pptx-imgrep-01
  answer: 'Two approaches. Preferred, preserving position, size, crop and z-order in

    place: get a new image part and relationship with

    image_part, rId = slide.part.get_or_add_image_part(new_path), then repoint only

    that picture''s blip: pic._element.blipFill.blip.embed = rId (i.e. a:blip/@r:embed).

    Drop the old rId with slide.part.drop_rel(old_rId) only if no other blip on the

    slide still uses it. Alternatively delete the p:pic element and call

    slide.shapes.add_picture(new_path, pic.left, pic.top, pic.width, pic.height),

    then move the new p:pic into the old element''s position in p:spTree

    (e.g. old_el.addnext(new_el) before removing old_el) to keep stacking order,

    copying any crop/effects/alt-text. Check aspect ratio so the image is not

    distorted.'
- id: pptx-imgrep-02
  answer: 'python-pptx deduplicates image parts by content hash at package level, so both

    pictures point to the same ppt/media/imageN.png part (via the same or different

    relationships). Overwriting that image part''s blob changes the single shared

    binary referenced by every p:pic that uses it, including slide 7. Fix by

    creating a distinct image part for the new bytes with

    slide.part.get_or_add_image_part(new_path) and repointing only the target

    picture''s a:blip/@r:embed to the new rId, leaving the shared part untouched

    (or adding a new picture and dropping the old rel only for that shape).'
- id: pptx-imgrep-03
  answer: 'drop_rel(rId) removes the relationship from slide.part.rels unconditionally;

    python-pptx does not reference-count a:blip/@r:embed uses before dropping. If

    two pictures on the slide shared that rId, the remaining p:pic still carries

    the deleted rId, so its image part cannot be resolved and PowerPoint shows a

    broken image or repair prompt. Before calling drop_rel, scan all a:blip/@r:embed

    (and other rel references) on the slide/package and only drop the rel when

    nothing else uses it; otherwise just remove the p:pic element.'
- id: pptx-imgins-01
  answer: 'Determine the image aspect ratio (from the file, e.g. PIL or pptx image

    helper) and compute height = Inches(2) * img_height_px / img_width_px. Pick a

    margin (say 0.3-0.5 in), then left = prs.slide_width - Inches(2) - margin and

    top = prs.slide_height - height - margin. Check that the box stays inside the

    slide and does not intersect any shape on the slide or inherited from its

    layout/master; if it overlaps, shrink or reposition it or ask. Insert with

    slide.shapes.add_picture("signature.png", left, top, width=Inches(2)) —

    omitting height preserves aspect ratio — or pass the computed height, then

    re-verify bounds and overlaps.'
- id: pptx-imgins-02
  answer: 'insert_picture() fits the photo into the placeholder by cropping it to the

    placeholder''s aspect ratio (it sets a:srcRect on a:blipFill), so a portrait

    photo in a wider/landscape placeholder loses its top and bottom (or vice

    versa). To keep the whole photo, insert it with slide.shapes.add_picture at

    aspect-preserving dimensions inside the placeholder box (letterboxing), or

    clear the crop (pic.crop_top/bottom/left/right = 0, removing a:srcRect), or

    resize the placeholder to the photo''s aspect ratio first.'
- id: pptx-legacy-01
  answer: 'No. python-pptx only reads OOXML .pptx/.potx/.ppsx ZIP packages; the legacy

    .ppt (PowerPoint 97-2003) is a binary OLE compound file and

    Presentation("deck.ppt") raises an error. Workflow: keep the original .ppt,

    convert to .pptx with LibreOffice (soffice --headless --convert-to pptx

    deck.ppt) or PowerPoint Save As .pptx, inspect the converted deck (slide

    count, dimensions, tables, text, images, layout) before editing, edit with

    python-pptx and save as a new .pptx, then verify by reopening and rendering.

    Tell the user that conversion is not lossless and the deliverable is .pptx;

    if a .ppt is required back, re-convert (with further fidelity loss) or use

    PowerPoint/COM automation.'
- id: pptx-legacy-02
  answer: 'Before editing: verify the converted .pptx opens in python-pptx, compare slide

    count, slide size, shape/table counts, text, images and fonts against the .ppt,

    and render both decks (e.g. LibreOffice to PDF/PNG) to spot conversion damage

    such as shifted shapes, reflowed text, changed fonts, altered table geometry,

    lost animations or embedded objects, and master/layout differences. After

    editing: reopen the saved .pptx, assert the intended changes and XML/rels

    integrity, render and visually diff against the pre-edit baseline, and confirm

    PowerPoint/LibreOffice opens it without a repair prompt. Tell the user the

    source was .ppt, conversion to .pptx is required and can change appearance,

    the output is .pptx rather than .ppt, and they should keep the original and

    visually review the result.'
- id: pptx-verify-01
  answer: 'Save to a new path (never overwrite the original in place) and keep a backup.

    Then: reopen with Presentation(new_path) and assert slide count, table cell

    texts, merge attributes, frame geometry and shape positions; validate the ZIP

    (zipfile.testzip()) and that every .xml/.rels part parses as well-formed XML;

    check that no relationship target or media part is missing and no dangling

    r:id/r:embed remains; verify all shapes lie within slide bounds and intended

    non-overlap; render via LibreOffice to PDF/PNG and visually inspect or diff

    against the original; if possible, open in PowerPoint to confirm no "needs to

    be repaired" dialog. Only replace the original file after all checks pass.'
- id: pptx-verify-02
  answer: 'Common causes: malformed XML (bad namespaces, unclosed tags, invalid attribute

    values); a:tr containing fewer or more a:tc than a:tblGrid has a:gridCol

    (dropping merge-covered cells is a classic mistake); inconsistent merges

    (gridSpan/rowSpan without matching hMerge/vMerge covered cells, wrong span

    counts, overlapping origins); putting gridSpan/rowSpan/hMerge/vMerge on

    a:tcPr instead of a:tc; wrong child order or missing required a:txBody in

    a:tc; zero/negative/non-integer a:gridCol/@w or a:tr/@h; graphic frame

    a:ext inconsistent with the table (e.g. height smaller than sum of row

    heights); dangling r:id/r:embed pointing to dropped relationships or missing

    media; duplicate cNvPr/@id shape IDs; invalid styleId or broken

    [Content_Types].xml/relationship entries.'
- id: pptx-verify-03
  answer: 'Not necessarily. Removing p:pic only removes the shape; the image binary can

    remain in ppt/media/ if any relationship still points to that image part (for

    example another shape or slide sharing the part, or the same rId reused), and

    orphaned parts or docProps/thumbnail.jpeg, notes, masters/layouts or comments

    can also retain sensitive imagery. python-pptx does not garbage-collect

    relationships on element removal, and only unreferenced parts are omitted on

    save. Check by unzipping (unzip -l deck.pptx), listing all slide*.xml.rels

    targets to ppt/media, hashing/comparing media bytes to the confidential image,

    and checking thumbnails. To purge: repoint or remove every referencing blip,

    call slide.part.drop_rel(rId) when no other reference remains, save to a new

    file, and re-inspect the ZIP to confirm the media part is gone.'
