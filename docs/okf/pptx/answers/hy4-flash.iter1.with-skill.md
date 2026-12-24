- id: pptx-model-01
  answer: |-
    A table is a p:graphicFrame shape in the slide's p:spTree (ppt/slides/slideN.xml); no separate data part exists.
    The graphicFrame holds p:xfrm (position and size) and a:graphic/a:graphicData with uri="http://schemas.openxmlformats.org/drawingml/2006/table", containing a:tbl.
    a:tbl holds a:tblPr (style id, firstRow/bandRow flags), a:tblGrid with one a:gridCol w="..." per column, then a:tr h="..." rows.
    Each a:tr holds one a:tc per a:gridCol, including covered cells of merges.
    Each a:tc holds a:txBody (a:bodyPr, a:lstStyle, a:p, a:r, a:t for text) and a:tcPr (fill, borders, margins, anchor, gridSpan, rowSpan, hMerge, vMerge).
    python-pptx exposes it as shape.has_table / shape.table / table.rows / table.columns / table.cell(r, c).
- id: pptx-model-02
  answer: |-
    DrawingML and python-pptx use EMUs (English Metric Units), integer 1/914400 inch.
    914400 EMU = 1 inch; 12700 EMU = 1 point; 360000 EMU = 1 centimetre.
    A standard 16:9 deck is 13.333 x 7.5 inches = 12192000 x 6858000 EMU (prs.slide_width, prs.slide_height).
    Note python-pptx's bare Presentation() default template is 4:3, 10 x 7.5 inches (9144000 x 6858000 EMU), so set 16:9 explicitly if needed.
- id: pptx-model-03
  answer: |-
    The logo lives on the slide master (prs.slide_masters[0].shapes) or on the slide layout (slide.slide_layout.shapes), not on each slide's spTree.
    Slides inherit master and layout shapes, so iterating slide.shapes never sees them.
    Consequences: editing the master/layout shape changes every slide using that master or layout; you cannot select, move, resize, or delete it via slide.shapes;
    removing or repointing its image relationship can break many slides at once; a per-slide change requires a separate p:pic on the slide (possibly with showMasterSp="0" to hide the inherited one).
- id: pptx-locate-01
  answer: |-
    Iterate prs.slides[2].shapes (recurse into group shapes), select shapes where shape.has_table, and verify the first row's cell texts match the expected header; assert exactly one table.
    In that table, collect rows where row.cells[key_col].text.strip() == "Gadget D" (or table.cell(r, key_col).text.strip()).
    Assert exactly one hit; if zero or several hits, stop and ask instead of guessing.
    Use returned row's cells or its index r to edit; remember table.cell(r, c) uses grid coordinates, including merged cells.
- id: pptx-locate-02
  answer: |-
    The merge is an origin a:tc with gridSpan="2" plus a covered a:tc with hMerge="1"; both stay in the a:tr, so one a:tc still exists per a:gridCol.
    Never delete the covered cell to make the spans add up to the column count; that corrupts the grid and triggers a PowerPoint repair prompt.
    Unmerge via table.cell(r, 0).split() on the origin, never on the covered cell.
    When adding or removing columns, update the origin's gridSpan and add/remove the matching hMerge covered cell together.
    For row merges use rowSpan and vMerge analogously; check spans before writing text into a cell so you do not clobber a merge.
- id: pptx-rowdel-01
  answer: |-
    python-pptx has no table.rows.remove() and no public row-delete API.
    Drop the row's XML element directly: tr = table.rows[i]._tr; tr.getparent().remove(tr) (or table._tbl.remove(tr)).
    Then recompute the Total row, restore alternating shading if fills are explicit, and reset the graphicFrame height to the sum of remaining row heights.
- id: pptx-rowdel-02
  answer: |-
    Yes. The graphicFrame's p:xfrm/a:ext cy is independent of the a:tr h values, so the frame keeps its old height: blank space remains, shapes below may be overlapped, and layout checks using top + height are wrong.
    Fix with graphic_frame.height = sum(row.height for row in table.rows) (also check top and width against gridCol widths).
    Then verify graphic_frame.top + graphic_frame.height <= prs.slide_height and no overlap with shapes below; move them or ask.
- id: pptx-rowdel-03
  answer: |-
    Banding either comes from explicit per-cell fills (a:tcPr/a:solidFill written by the generator) or dynamically from the table style (a:tblPr bandRow="1" plus a:tableStyleId).
    With explicit fills, deleting an a:tr leaves each surviving cell's fill untouched, so two adjacent rows can now have the same colour; you must re-stripe fills manually.
    With style-driven banding, PowerPoint recomputes bands from row order, so the shading re-alternates automatically.
    A converted deck may lose or gain the style flags, which also changes this behaviour.
- id: pptx-rowdel-04
  answer: |-
    It is a visual cover-up, not a deletion. The row stays in the XML: its text remains searchable, extractable, accessible, and exported to PDF, so confidential data leaks.
    White text is still real text that can be selected, copied, or found; a near-zero height still leaves a row in the grid and can be clamped or shift subsequent rows.
    A white rectangle depends on z-order and background colour, covers unrelated shapes, breaks if anything moves, and leaves row counts and totals wrong.
    Remove the a:tr element, then fix frame height, totals, and shading.
- id: pptx-cell-01
  answer: |-
    Assigning cell.text replaces the cell's a:txBody paragraphs and runs, so run-level formatting (bold, 14 pt, white, font) is lost; paragraph properties such as alignment can also reset.
    The cell's a:tcPr (fill, borders, margins, vertical anchor) survives.
    Keep the formatting by editing the existing first run: cell.text_frame.paragraphs[0].runs[0].text = "SKU".
    Alternatively save and reapply the a:rPr and a:pPr XML, or copy formatting from a sibling header cell before/after setting text.
- id: pptx-cell-02
  answer: |-
    PowerPoint table columns have fixed widths; longer text wraps inside that width, so the row grows taller and the graphicFrame's visual bottom can extend past its p:xfrm height, overlapping shapes below or the slide edge.
    If wrapping is off or the row cannot grow, text clips or overflows.
    Control it by adjusting table.columns[i].width (and taking width from other columns), table.rows[j].height, cell margins, word_wrap, font size, or shortening the text.
    Then set graphic_frame.height = sum(row.height for row in table.rows) and check top + height against prs.slide_height and shapes below; move shapes or ask if it cannot fit.
- id: pptx-cell-03
  answer: |-
    PowerPoint table totals are static text, not formulas, so every derived number must be recalculated and updated manually.
    Update the line subtotal or extended price (qty x unit price), the Qty column total, the grand total, and any percentages, charts, KPI callouts, or narrative text elsewhere in the deck that cites those numbers.
    Also check row height and graphicFrame height if the edited text wraps, and verify consistency across all slides.
- id: pptx-relayout-01
  answer: |-
    Copy an existing body a:tr with the desired formatting: new_tr = copy.deepcopy(body_row._tr).
    Insert it before the Total row with total_tr.addprevious(new_tr), where total_tr = total_row._tr.
    Fill each new cell through its existing first run (cell.text_frame.paragraphs[0].runs[0].text = ...) so run formatting survives; keep one a:tc per a:gridCol and check gridSpan/hMerge.
    Recompute the Total row values, then set graphic_frame.height = sum(row.height for row in table.rows).
    Finally check graphic_frame.top + graphic_frame.height against prs.slide_height and every shape below; move shapes or ask on overlap.
- id: pptx-relayout-02
  answer: |-
    Add one a:gridCol w="..." to a:tblGrid at the Item+1 position, and insert one new a:tc at the same index in EVERY a:tr, including rows containing merges.
    Where a merge spans the insertion point, increase the origin's gridSpan by 1 and mark the new a:tc hMerge="1"; do both, never one alone (use rowSpan/vMerge for vertical merges).
    To keep the table on the slide, steal width from existing a:gridCol widths instead of growing total width: sum(gridCol widths) must equal the graphicFrame cx, and left + width <= prs.slide_width.
    Update graphic_frame.width, check right edge and shapes beside/below, and verify no repair warning on open.
- id: pptx-tblins-01
  answer: |-
    Measure all existing shapes on the slide (including inherited master/layout graphics) as bounding boxes, then pick the largest free rectangle with margins, checking left + width <= prs.slide_width and top + height <= prs.slide_height.
    If no adequate free area exists, ask the user rather than overlapping content.
    Create with slide.shapes.add_table(rows, cols, left, top, width, height) using Inches(...) or EMU integers, then set column widths, row heights, and cell formatting.
    Re-check the final frame bounds against slide dimensions and neighbouring shapes after styling.
- id: pptx-tblins-02
  answer: |-
    add_table applies the default table style GUID {5C22544A-7EE6-4342-B048-85BDC9FD1C3A} (blue Medium Style 2 - Accent 1), independent of the deck's own style.
    Match an existing table by copying its a:tblPr (especially a:tableStyleId and flags like firstRow, lastRow, bandRow, firstCol) onto the new table._tbl.tblPr.
    Also copy cell a:tcPr fills/borders/margins and run font properties (font name, size, bold, colour) from a reference table, since explicit formatting overrides style.
    Alternatively deep-copy a reference p:graphicFrame and resize its a:tblGrid and a:tr rows, which preserves style and formatting automatically.
- id: pptx-tblins-03
  answer: |-
    Work on the slide, not the layout: the layout supplies the placeholder, but the table must be inserted into the slide's corresponding placeholder shape.
    Check the placeholder type first; only TablePlaceholder has insert_table(rows, cols), which is the idiomatic call when available.
    A body/content/object SlidePlaceholder has no insert_table (AttributeError), so use shapes.add_table(rows, cols, ph.left, ph.top, ph.width, ph.height) and remove the empty placeholder with ph._element.getparent().remove(ph._element).
    Removing the placeholder prevents a leftover "Click to add text" prompt box.
- id: pptx-imgrep-01
  answer: |-
    Keep the p:pic element and swap its image part: image_part, rId = slide.part.get_or_add_image_part(new_path), then set pic._element.blipFill.blip.set(qn("r:embed"), rId).
    This preserves left, top, width, height, crop, effects, and stacking order; drop the old rId only if no other element uses it.
    Alternative: pic._element.addprevious(new_pic._element) after adding the picture at the same left/top/width/height, then remove the old p:pic element and drop its unused relationship.
- id: pptx-imgrep-02
  answer: |-
    python-pptx deduplicates image parts by content hash, so pictures inserted from the same file share one image part and one rId relationship.
    Overwriting that part's blob mutates the shared media file, changing every picture that references it, including slide 7.
    Fix by adding a new image part through slide.part.get_or_add_image_part(path) and repointing only slide 1's a:blip/@r:embed to the new rId, or by creating a new picture and deleting only slide 1's old p:pic.
- id: pptx-imgrep-03
  answer: |-
    Part.drop_rel(rId) removes the relationship unconditionally; python-pptx does not scan slide XML or reference-count r:embed/r:link usages before dropping it.
    When two pictures share the same image rId, deleting one p:pic and calling drop_rel leaves the other p:pic pointing at a missing relationship, so that image breaks and PowerPoint may request repair.
    Check for remaining references to the rId in the slide's elements (and other parts) before calling drop_rel; drop it only when no element still uses it.
- id: pptx-imgins-01
  answer: |-
    Read the image's pixel size with PIL to preserve aspect ratio: height = round(Inches(2) * ih / iw); width = Inches(2).
    Compute bottom-right placement with a margin m (e.g. Inches(0.3)): left = prs.slide_width - m - width, top = prs.slide_height - m - height.
    Check those bounds against every existing shape's bounding box on the slide and inherited master/layout shapes; adjust the margin or position, or ask the user if the corner is occupied.
    Call slide.shapes.add_picture("signature.png", left, top, width=width, height=height).
- id: pptx-imgins-02
  answer: |-
    PlaceholderPicture.insert_picture crops the image to fill the placeholder's frame (fill/crop-to-fit behaviour), computing a:srcRect crop values when the photo's aspect ratio differs from the placeholder's.
    The missing part is cropped out, not deleted from the file.
    Fix by resizing or repositioning the placeholder to match the photo's aspect ratio, adjusting pic.crop_left/right/top/bottom, or using add_picture with only one dimension so the image fits inside without cropping.
- id: pptx-legacy-01
  answer: |-
    No. python-pptx only reads OOXML packages (.pptx and related types); .ppt is a binary OLE2/CFB file and opening it fails with PackageNotFoundError or a not-a-zip error.
    Convert first with LibreOffice (soffice --headless --convert-to pptx deck.ppt) or PowerPoint Save As .pptx.
    Then edit the .pptx with python-pptx and save .pptx.
    If the user requires .ppt output, convert back afterwards and warn that legacy conversion is lossy and can alter layout, fonts, and tables.
- id: pptx-legacy-02
  answer: |-
    Before editing: convert .ppt to .pptx, then establish a baseline by rendering both versions to PDF or PNG with LibreOffice and comparing slide count, text, tables, images, fonts, and shape positions for conversion artefacts.
    After editing: reopen the saved file with python-pptx to assert intended changes, render again and diff against the baseline, check XML validity and relationship targets, and open it in PowerPoint to confirm no repair prompt.
    Tell the user the source was a legacy .ppt, that conversion to .pptx may have changed formatting, that the deliverable is .pptx, and that converting back to .ppt would be lossy.
- id: pptx-verify-01
  answer: |-
    Save to a new path first and keep a backup of the original; do not overwrite until checks pass.
    Reopen with Presentation(out_path) and assert slide count, table row/column counts, cell texts, totals, and frame bounds.
    Validate the zip with zipfile.testzip(), parse every XML part with lxml, and confirm each r:id/r:embed attribute resolves in its part's .rels.
    Render the changed slides to PDF or PNG with LibreOffice and inspect them visually, then open in PowerPoint to confirm no repair dialog appears.
- id: pptx-verify-02
  answer: |-
    Common causes: mismatched a:gridCol count vs a:tc count in any a:tr (often from dropping covered cells), inconsistent gridSpan/rowSpan with hMerge/vMerge (or orphan hMerge/vMerge without an origin), or wrong merge attribute placement.
    Malformed XML, wrong namespace prefixes, invalid child order in a:tblPr, a:tcPr, or a:txBody, and missing a:tblGrid or a:tblPr also fail validation.
    Dangling r:id or r:embed after drop_rel, duplicate cNvPr shape ids, negative or zero EMU extents, and invalid table style ids are frequent triggers.
    Check with lxml against the OOXML schema or compare to a known-good table.
- id: pptx-verify-03
  answer: |-
    No. Removing the p:pic only removes the shape from the slide XML; the image part in ppt/media/ and often its relationship can remain in the zip, so the confidential bytes are still present.
    Check with unzip -l deck.pptx or zipinfo for ppt/media entries, inspect [Content_Types].xml and every .rels file for references, and check other slides, layouts, masters, and notes for reuse.
    If the rId is unused elsewhere, call slide.part.drop_rel(rId) and save; python-pptx writes only parts reachable from package relationships, so the orphaned media file disappears.
    Re-inspect the saved zip afterwards.
