- id: pptx-model-01
  answer: |
    A table is a DrawingML graphic frame in the slide's shape tree: p:spTree/p:graphicFrame. Inside it, p:graphic/a:graphicData (uri for drawingml/2006/table) contains a:tbl. a:tblPr holds table properties and a:tableStyleId, a:tblGrid/a:gridCol holds column widths, repeated a:tr elements hold rows with their heights, and each a:tr holds a:tc cells. Each cell has a:tcPr for cell properties and a:txBody/a:p/a:r/a:t for its text runs.
- id: pptx-model-02
  answer: |
    python-pptx and DrawingML use EMUs (English Metric Units) for lengths: 914400 EMU = 1 inch, 12700 EMU = 1 point. The default python-pptx 16:9 template deck is 13.333 x 7.5 inches, i.e. 12192000 x 6858000 EMU. Use Inches(), Pt(), Emu() helpers rather than raw numbers.
- id: pptx-model-03
  answer: |
    It is almost certainly on the slide master (ppt/slideMasters/slideMasterN.xml, and possibly inherited via slide layouts), not on the slide itself, so slide.shapes does not contain it. Editing it there changes every slide using that master/layout at once, which is good for a consistent logo but bad if you need a one-slide exception; slides can override master shapes with their own copies. Remember editing tfhe master affects all current and future slides based on it.
- id: pptx-locate-01
  answer: |
    Use the zero-based slide index: slide = prs.slides[2] for slide 3. Iterate slide.shapes, select shapes where shape.has_table is true, then iterate table.rows and row.cells; compare cell.text (stripped/normalised) to "Gadget D" or use "Gadget D" in cell.text if the cell text may include extra whitespace/paragraphs. Record row and cell indexes from that loop.
- id: pptx-locate-02
  answer: |
    A horizontal merge is shown by gridSpan="2" on the originating a:tc, plus a following covered a:tc with hMerge="1" in tcPr for each extra column (vertical merges use rowSpan and vMerge). The visible text lives only in the origin cell. Watch out that cell index within a row no longer equals grid column index after a merge; editing/deleting the origin cell outside/inside a merge or deleting a row/column without fixing gridSpan/rowSpan/hMerge/vMerge corrupts the grid.
- id: pptx-rowdel-01
  answer: |
    There is no public delete/remove API in python-pptx for table rows (no table.rows.remove()). You manipulate the underlying XML: get the row element, e.g. tr = table.rows[i]._tr, then remove it from its parent a:tbl element via tr.getparent().remove(tr) (equivalently table._tbl.remove(tr)), then save.
- id: pptx-rowdel-02
  answer: |
    The p:xfrm/a:ext cy of the graphicFrame is the frame height, authoritative for the shape box, while each a:tr has its own h. Leaving cy unchanged leaves the frame too tall with empty space below the table and can confuse layout/selection/autofit. Fix it by setting the frame height to the sum of the remaining row heights (shape.height = sum(row.height for row in table.rows), which updates the extents), after removing the a:tr.
- id: pptx-rowdel-03
  answer: |
    If shading is explicit per-cell fills (a:solidFill in each a:tcPr), rows carry fixed colours and deleting a middle row shifts the alternation so two neighbours end up the same. If banding is done by the table style instead (a:tblPr bandRow="1" with a table style ID defining banded rows), PowerPoint recomputes parity dynamically from row position, so deletion usually alternates correctly. Explicit fills are the common cause in decks flattened from other tools.
- id: pptx-rowdel-04
  answer: |
    Hiding is not deleting: the text and row remain fully extractable by scripts, search, screen readers and copy/paste, so the "deleted" data still leaks and still counts in any totals computed from the table. A covering white rectangle intercepts clicks and prints differently, and white text at near-zero height is fragile (accessibility tools, editing, and reflow can reveal it). Remove the actual a:tr and fix the frame height instead.
- id: pptx-cell-01
  answer: |
    cell.text = "SKU" replaces the cell's whole text frame with a single new paragraph/run lacking the original run properties, so bold, 14 pt, white colour, alignment and font are lost (falling back to inherited defaults). Preserve formatting by editing the existing run in place instead: cell.text_frame.paragraphs[0].runs[0].text = "SKU" (handling extra paragraphs/runs explicitly if present), or copy rPr/defRPr from the old run to the new one.
- id: pptx-cell-02
  answer: |
    PowerPoint does not shrink the table to fit; longer text wraps within the (possibly widened) column and the row auto-grows taller, which can push the table past the frame and off the slide, especially if rows are set to auto height. Control it by widening the column at the expense of others, reducing font size or cell margins, enabling MSO_AUTO_SIZE shrink-text-on-overflow on the text frame, disabling word wrap where sensible, or explicitly setting/increasing row height and frame height so the result stays on-slide.
- id: pptx-cell-03
  answer: |
    Everything derived from that quantity: the line extension (Qty x unit price), the line's row total if shown, subtotal, tax/VAT if computed from it, the grand Total cell, and any totals, KPIs, charts, or summary text on other slides that quote the old quantity or amount. python-pptx tables have no formulas, so all dependent numbers must be recomputed and rewritten manually.
- id: pptx-relayout-01
  answer: |
    Deep-copy an existing data row's a:tr element (e.g. from Service G or the preceding data row) with copy.deepcopy, insert it into a:tbl immediately before the Total row's a:tr, preserving its a:tcPr fills and run formatting, then set each new cell's text via its existing runs. Finally increase the graphicFrame height by the new row's height so the frame matches the sum of row heights.
- id: pptx-relayout-02
  answer: |
    XML changes: insert a new a:gridCol (with a w attribute) in a:tblGrid after the Item column, and insert a new a:tc (with its own tcPr/txBody) at the same position in every a:tr, copying formatting from an adjacent cell. To keep the table on-slide, keep the sum of gridCol widths equal to the graphicFrame width: shrink other columns (e.g. Item) proportionally so total width is unchanged, rather than widening the frame beyond the slide.
- id: pptx-tblins-01
  answer: |
    First scan existing shapes on the slide to find free space (e.g. below the title placeholder, within slide margins): compute a left/top/width/height that does not overlap any existing shape's bounding box. Create it with slide.shapes.add_table(rows=3, cols=2, left=..., top=..., width=..., height=...), which returns a GraphicFrame whose .table you then populate cell by cell.
- id: pptx-tblins-02
  answer: |
    add_table applies the default Medium Style 2 Accent 1 blue table style. To match the deck, copy the a:tableStyleId GUID from an existing table's a:tblPr into the new table's a:tblPr (and match tblPr flags like firstRow/bandRow), then set fonts, fills and borders on header/body cells to match the existing tables.
- id: pptx-tblins-03
  answer: |
    Use the placeholder's own insertion method, e.g. placeholder.insert_table(rows, cols), which creates the table graphic frame sized/positioned to the placeholder and replaces it. If that API is unavailable in your version, the fallback is slide.shapes.add_table() using the placeholder's left/top/width/height, then removing the placeholder element from the spTree.
- id: pptx-imgrep-01
  answer: |
    python-pptx has no picture.replace(), so: record the old picture's left/top/width/height (and rotation), note its index among the spTree children, add the new image with slide.shapes.add_picture(new_path, left, top, width, height), then move the new picture's p:pic element to the old element's position in the spTree (to restore stacking order) and remove the old p:pic element. Alternatively swap the a:blip r:embed to a newly added image part in place.
- id: pptx-imgrep-02
  answer: |
    The two p:pic elements almost certainly reference the same image part (python-pptx deduplicates identical images on a part by hash and reuses one rId). Overwriting that shared part's blob in place changes every shape pointing at it, including slide 7. Create a new image part for the replacement instead of mutating the shared bytes.
- id: pptx-imgrep-03
  answer: |
    slide.part.drop_rel(rId) removes the relationship unconditionally without reference counting. Because python-pptx deduplicates identical images on the same slide part to a single rId, the second picture still referencing that rId is left pointing at a relationship that no longer exists, so it renders broken. Only drop a rel after verifying no remaining element (blip, hyperlink, etc.) on that part uses it.
- id: pptx-imgins-01
  answer: |
    Call slide.shapes.add_picture("signature.png", left, top, width=Inches(2)) with height omitted so python-pptx preserves the aspect ratio. Position it bottom-right at left = prs.slide_width - Inches(2) - margin and top = prs.slide_height - computed_height - margin, where computed_height = Inches(2) * image_height/image_width (from the new picture's shape after insertion, or PIL beforehand). Choose a margin/clear area and check it does not overlap existing shapes' bounding boxes.
- id: pptx-imgins-02
  answer: |
    placeholder.insert_picture() crops the image to fill the placeholder's frame while preserving aspect ratio, setting srcRect/crop attributes on the blipFill. A portrait photo in a landscape placeholder must be cropped top/bottom (or left/right) to fill the box, so part of the photo is outside the visible frame — it is cropped, not distorted. Fix by choosing a matching-aspect placeholder, or accept and adjust crop values, or insert freely and size/position it manually.
- id: pptx-legacy-01
  answer: |
    No. python-pptx only opens OOXML .pptx (zip/XML) files; legacy .ppt is the binary PowerPoint 97-2003 format and cannot be parsed by it. Workflow: convert first with LibreOffice (soffice --headless --convert-to pptx deck.ppt) or PowerPoint Save-As, then edit the resulting .pptx with python-pptx, keeping the original .ppt untouched.
- id: pptx-legacy-02
  answer: |
    Before editing: confirm the conversion kept slide count, text, tables, images, fonts and layout; check for missing fonts, shifted layouts, flattened/converted charts and OLE objects, and image recompression. After editing: re-verify the same items plus your changes in the converted file. Tell the user the output is a new .pptx, that .ppt-to-.pptx conversion is lossy/imperfect (layout, fonts, animations and charts may shift and need manual fixes), and that the original .ppt is preserved for reference.
- id: pptx-verify-01
  answer: |
    Work on a copy and save to a new/temp filename, never directly over the only original. Then validate: the file is a readable zip with well-formed XML, python-pptx can reopen it and slide/shape/table counts and key cell values match expectations, and rendering it in PowerPoint or LibreOffice (e.g. PDF export) shows no overflow or repair prompt. Only then replace the deliverable with the verified file.
- id: pptx-verify-02
  answer: |
    Common causes: child elements inserted in the wrong schema order (e.g. in a:tbl: tblPr, tblGrid, then tr; in a:tc: tcPr before txBody dimensions), gridCol count not matching cells per row after accounting for gridSpan, inconsistent gridSpan/rowSpan/hMerge/vMerge, stale or missing rIds, malformed GUIDs in a:tableStyleId, duplicated element ids, negative/zero extents, and missing required attributes such as a:tr h or a:gridCol w.
- id: pptx-verify-03
  answer: |
    Not necessarily. Deleting p:pic removes only the shape reference; python-pptx does not garbage-collect the orphaned image part, so the bytes may still sit in ppt/media/ inside the zip. Check by unzipping a copy (unzip -l deck.pptx), listing media parts, and confirming whether the image part/hash is still present and whether any .rels still reference it. If present, remove the part and its relationship and repack (or use a tool that prunes orphan parts) before distributing.
