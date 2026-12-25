- id: pptx-model-01
  answer: |-
    A table is a graphicFrame shape (p:graphicFrame) in the slide's p:spTree. Its p:graphic/p:graphicData has uri "http://schemas.openxmlformats.org/drawingml/2006/table" and contains one a:tbl.
    Inside a:tbl: a:tblPr holds style and flags (a:tableStyleId, firstRow, bandRow); a:tblGrid holds one a:gridCol/@w per column; each a:tr/@h is a row (h is a minimum height); each row contains a:tc cells.
    Each a:tc has a:tcPr (fill, borders, margins, anchor) and a:txBody (a:bodyPr, a:lstStyle, a:p paragraphs with a:r runs holding a:rPr and a:t text). Merge attributes gridSpan/rowSpan (origin) and hMerge/vMerge (covered cells) sit on a:tc itself, never a:tcPr.
    The frame's position and overall size come from p:graphicFrame/p:xfrm (a:off, a:ext). python-pptx exposes shape.has_table, shape.table, table.columns, table.rows, table.cell(r, c).
- id: pptx-model-02
  answer: |-
    DrawingML and python-pptx use EMUs (English Metric Units, integer Length values): 1 inch = 914400 EMU, 1 point = 12700 EMU, 1 cm = 360000 EMU. python-pptx helpers are Inches(), Pt(), Cm(), Emu().
    A default 16:9 (widescreen) deck is 13.333 x 7.5 inches = 12192000 x 6858000 EMU. (4:3 is 10 x 7.5 in = 9144000 x 6858000 EMU; python-pptx's own default Presentation() template is 4:3, so set prs.slide_width = Inches(13.333), prs.slide_height = Inches(7.5) for 16:9.)
- id: pptx-model-03
  answer: |-
    It is inherited from the slide master (prs.slide_masters[0].shapes) or a slide layout (prs.slide_layouts[...].shapes), not stored on each slide. slide.shapes lists only slide-local shapes.
    Consequences: editing it there changes every slide using that master/layout at once. That is efficient for a global brand change but destructive if you intended a one-slide change; deleting or moving it shifts all slides, and its position may be overridden on some slides. To change it on a single slide, add a slide-local picture covering the inherited one (or swap that picture's blip/rId on the master only if the change is meant to be global).
- id: pptx-locate-01
  answer: |-
    Iterate prs.slides[2].shapes and pick shapes where shape.has_table; if more than one table exists (including tables inside groups), recurse into groups and identify the right table by its header row text rather than relying on shape order or has_table alone.
    Then scan the table rows and collect rows whose key column cell text equals "Gadget D" after .strip() (e.g. the Item column, not any cell): hits = [r for r in range(len(table.rows)) if table.cell(r, item_col).text.strip() == "Gadget D"]. Assert exactly one hit; zero or multiple hits means stop and ask.
    Before writing the target value, check table.cell(r, c).is_spanned; if spanned, write to the merge origin instead, since a covered cell's text stays hidden.
- id: pptx-locate-02
  answer: |-
    A merge is expressed on the a:tc elements, never on a:tcPr: the origin cell carries gridSpan="2" (and/or rowSpan="N"), while each covered cell still exists as an a:tc with hMerge="1" (or vMerge="1") and no visible text. Every a:tr still has exactly one a:tc per a:gridCol.
    python-pptx exposes cell.is_merge_origin, cell.is_spanned, cell.span_width, cell.span_height, cell.split(), cell.merge(). table.cell(r, c) returns the grid-position cell, so on a covered position it returns the hidden cell: text written there is invisible, so locate and write to the origin.
    When deleting or inserting rows/columns around the merge, keep one a:tc per gridCol in every row and keep spans consistent: adjusting gridSpan/rowSpan on the origin without adding/marking hMerge/vMerge covered cells (or dropping covered cells) corrupts the table. If inserting a column inside the merge, raise the origin's gridSpan and mark the new cell hMerge="1"; if the new column is part of a vertical merge, set rowSpan on its origin and vMerge="1" on covered cells.
- id: pptx-rowdel-01
  answer: |-
    python-pptx has no delete API: no table.rows.remove(), no table.rows.delete(), and no del table.rows[i]. table.rows is a read-only _RowCollection supporting len(), indexing and iteration.
    Drop the row's XML element directly with lxml:
    tbl = shape.table._tbl
    tr = tbl.tr_lst[row_idx]
    tbl.remove(tr)   # or tr.getparent().remove(tr)
    Then update each a:tr so no merge attributes dangle into the removed row, recompute totals, set shape.height = sum(row.height for row in shape.table.rows), and check the table bottom against slide height and shapes below.
- id: pptx-rowdel-02
  answer: |-
    Yes. a:tr/@h values define the rows, but p:graphicFrame/p:xfrm/a:ext/@cy still records the old total height, so the frame is taller than its content. That leaves a phantom empty area at the bottom (wrong hit area/overlap checks, possible extra blank space in rendering, misleading layout verification).
    Fix: set frame.height = sum(row.height for row in table.rows), which updates a:ext/@cy, and leave top unchanged. Then verify top + height <= prs.slide_height and no overlap with shapes below. Remember a:tr/@h is only a minimum: if text wraps and PowerPoint grows rows at render time, re-widen columns or shrink fonts and check the effective bottom too.
- id: pptx-rowdel-03
  answer: |-
    The striping is either style-driven or baked in. If a:tblPr has a:tableStyleId with bandRow="1", PowerPoint computes band colors from the current row index each time, so deleting a row automatically re-stripes and no two adjacent rows share a color.
    If the deck instead has explicit per-cell a:tcPr/a:solidFill colors written into each cell (common after scripts or manual formatting, or when bandRow="0"), those fills are static: removing a row leaves its former neighbors with the same explicit fill, producing two identical adjacent rows. Another variant is one deck using a table style and the other having no style/overridden fills. Fix by re-applying alternating fills to the remaining rows after deletion, or by switching to style-based banding.
- id: pptx-rowdel-04
  answer: |-
    That hides the row instead of removing it. The row's XML and data stay in the file: searchable, extractable (a confidentiality/leak risk), still counted in row indexes, total calculations, exports and accessibility tools, and can reappear in other themes, print/PDF, or when edited.
    A near-zero a:tr/@h is only a minimum height; wrapped text makes PowerPoint grow the row back and reveal white text or push the table down. A white overlay rectangle is an extra shape that can be selected, moved, or cover other content, and it does not fix the row count or totals.
    Correct approach: remove the a:tr, repair merges, recompute frame height and derived values.
- id: pptx-cell-01
  answer: |-
    cell.text = "SKU" replaces the cell's text frame content: it clears the existing paragraphs/runs and creates a fresh default paragraph and run, losing the bold, 14 pt, white run formatting (a:rPr). Cell-level a:tcPr (fill, margins) and a:bodyPr survive.
    To keep it, edit the existing run in place: cell.text_frame.paragraphs[0].runs[0].text = "SKU". Alternatively deepcopy the old a:rPr/a:pPr before setting .text and reapply them, or explicitly restore run.font.bold = True, run.font.size = Pt(14), run.font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF).
- id: pptx-cell-02
  answer: |-
    The column width stays the same, so the longer text wraps onto more lines. Table cell text frames have no autofit (normAutofit, spAutoFit, auto_size do not apply), and a:tr/@h is a minimum, so PowerPoint grows the row to fit the wrapped lines, pushing down all rows below and the table bottom. The saved a:tr/@h and p:xfrm/a:ext/@cy do not reflect that growth, so the file can overlap shapes below or run off the slide.
    Control it by widening the column (taking width from another column so the grid sum still matches the frame width), reducing the font size, or shortening the text (or inserting explicit line breaks with a suitable row height). Then recompute the frame height and check the effective table bottom against prs.slide_height and shapes below.
- id: pptx-cell-03
  answer: |-
    Recompute every dependent value: the line's Total (Qty x unit price), the subtotal/sum of all line totals, any discount, tax, shipping, and the grand Total row.
    Also check the rest of the deck for stale references: summary KPIs, callouts, narrative text on this or other slides, and charts sourced from the table. If totals are fields or formulas, verify their cached values too. Keep number formatting consistent with the surrounding cells.
- id: pptx-relayout-01
  answer: |-
    python-pptx has no add_row(). Clone an existing body row element to preserve formatting:
    tbl = shape.table._tbl
    total_tr = tbl.tr_lst[-1]
    new_tr = copy.deepcopy(tbl.tr_lst[body_row_idx])
    total_tr.addprevious(new_tr)
    Fill each cell by setting the text of its existing first run (new_tr.tc_lst[c].txBody.p_lst[0].r_lst[0].text = value), removing extra runs/paragraphs if the template row had them, so font/fill/alignment survive. Ensure exactly one a:tc per a:gridCol and adjust gridSpan/rowSpan + hMerge/vMerge if the cloned row was part of a merge.
    Recompute the Total row and any derived values, reset shape.height = sum(row.height for row in shape.table.rows), then check top + height against prs.slide_height and every shape below; move shapes or shrink fonts/row heights if they overlap.
- id: pptx-relayout-02
  answer: |-
    Add one a:gridCol with the new width to a:tblGrid, and reduce existing a:gridCol/@w values (or widen the frame if there is margin) so the column widths still sum to the frame width and the right edge stays inside the slide.
    Insert exactly one new a:tc at the Item+1 grid position in EVERY a:tr, including rows with merges, copying a neighboring a:tc for styling and filling the SKU text. For any merge spanning the insertion point, increase the origin's gridSpan by 1 and mark the new cell hMerge="1" — do both, never only one. Where the new column participates in a vertical merge, give its origin rowSpan and mark covered new cells vMerge="1". Never drop covered cells: every row must have one a:tc per a:gridCol.
    Update p:xfrm/a:ext/@cx if the frame width changed, check top/width against slide bounds and shapes to the right, and ensure wrapped SKU text does not grow rows past the slide bottom.
- id: pptx-tblins-01
  answer: |-
    First look for an empty content/table placeholder on the slide or its layout; if present, use its box. Otherwise compute the occupied bounding boxes of all existing shapes (left, top, width, height) and find a free rectangle inside the slide with margins — e.g. place below existing content with top = max(s.top + s.height for s in slide.shapes) + gap, and verify top + table_height <= prs.slide_height and no intersection with any shape.
    Create with slide.shapes.add_table(rows, cols, left, top, width, height), then set column widths (summing to width) and row heights (summing to height). Match the deck's table style/formatting and re-check the final bottom edge; if there is no free space, move existing content or ask rather than overlaying it.
- id: pptx-tblins-02
  answer: |-
    add_table creates a table with python-pptx's default blue table style (a:tblPr/a:tableStyleId) and default fonts, ignoring the deck's look. Copy formatting from an existing table: deepcopy its a:tblPr (style id and firstRow/bandRow flags) onto the new a:tbl, and copy per-cell a:tcPr (fill, borders, margins, anchor) plus paragraph/run formatting (a:pPr, a:rPr — font name, size, bold, color) from corresponding header/body cells of the reference table.
    Simplest robust alternative: deep-copy an existing table's p:graphicFrame shape and adjust its rows/columns, then overwrite the text through existing runs so all formatting carries over.
- id: pptx-tblins-03
  answer: |-
    Only a TablePlaceholder has insert_table(rows, cols); a body/content/object SlidePlaceholder does not. Identify the empty placeholder (e.g. via slide.placeholders and placeholder_format.type/idx), check its type, then:
    If it is a TablePlaceholder, call placeholder.insert_table(rows, cols) — python-pptx replaces the placeholder with a table at its exact box.
    Otherwise use the fallback: shapes.add_table(rows, cols, ph.left, ph.top, ph.width, ph.height), then remove the empty placeholder element with ph._element.getparent().remove(ph._element) so no "Click to add..." prompt box remains. Format the new table to match the deck.
- id: pptx-imgrep-01
  answer: |-
    Two clean ways:
    1) Swap the image relationship on the existing p:pic: image_part, rId = slide.part.get_or_add_image_part(new_path), then set pic._element.blipFill.blip.set(qn("r:embed"), rId). This keeps shape id, position, size, crop, rotation, name and stacking order; drop the old rId only if nothing else references it.
    2) If you must delete and re-add, save left, top, width, height, rotation, name and the picture's index in p:spTree, remove pic._element, call slide.shapes.add_picture(new_path, left, top, width, height), then move the new p:pic element back to the saved index (spTree.remove(el); spTree.insert(idx, el)) because add_picture appends on top of the z-order.
    (Overwriting the existing image part's _blob also works, but only if you intend every shape sharing that part to change.)
- id: pptx-imgrep-02
  answer: |-
    python-pptx deduplicates identical image bytes by SHA-1 hash into one image part, and multiple pictures reference the same part/relationship. Overwriting that ImagePart's blob mutates the shared part, so every slide whose picture resolves to it — slide 1 and slide 7 — shows the new logo.
    To change one occurrence only, give that picture its own image part and relationship (slide.part.get_or_add_image_part(new_path) -> new rId, then set its a:blip/@r:embed to the new rId), or remove just that p:pic and add a new picture at the same box and z-order index. Leave the original part intact for slide 7.
- id: pptx-imgrep-03
  answer: |-
    drop_rel(rId) simply deletes the relationship entry from that part's .rels; python-pptx does not reference-count or scan the slide XML for remaining uses of the rId. If two pictures on the slide shared the same rId (same deduplicated image part), the surviving picture's a:blip/@r:embed becomes a dangling reference and PowerPoint reports a repair/broken image.
    Only call drop_rel after confirming no XML element in that part still references the rId (search all a:blip/@r:embed and other r:id/r:embed attributes, including in groups). Relationships are per-part, so other slides' rels to the same image part remain valid; once all referencing rels are gone, the package save omits the unreferenced media part.
- id: pptx-imgins-01
  answer: |-
    Read the image's pixel size (Pillow Image.open or pptx.parts.image.Image.from_file), set width = Inches(2) and height = width * px_h / px_w to keep aspect ratio — or just pass width=Inches(2) to add_picture with height omitted, which preserves aspect ratio automatically.
    Place at bottom-right with a margin, e.g. left = prs.slide_width - width - Inches(0.5), top = prs.slide_height - height - Inches(0.5). Check that this box does not intersect any existing shape and stays inside the slide; if it overlaps, adjust width/margin/position or ask. Then call slide.shapes.add_picture("signature.png", left, top, width=width, height=height) on the target slide, and move the p:pic in spTree if a specific z-order is needed.
- id: pptx-imgins-02
  answer: |-
    placeholder.insert_picture() replaces the placeholder with a picture constrained to the placeholder's box and crops the image (via a:srcRect) to fill that box without stretching it. A portrait photo inserted into a landscape-shaped placeholder therefore loses its top and bottom (or is otherwise cropped) to match the placeholder aspect ratio.
    Fix: compute the photo's native aspect ratio, set the resulting picture's width/height to match it (fitting inside the slide and not covering content, clearing any crop attributes such as crop_top/crop_bottom), or bypass the placeholder and use slide.shapes.add_picture(path, left, top, width=..., height=...) with aspect-preserving dimensions. Alternatively resize the placeholder to the photo's aspect ratio before inserting.
- id: pptx-legacy-01
  answer: |-
    No. .ppt is the binary OLE2/compound-file format (PowerPoint 97-2003); python-pptx only reads OOXML .pptx zip packages and will fail (not a zip / PackageNotFoundError).
    Workflow: convert first with LibreOffice in headless mode, e.g. soffice --headless --convert-to pptx deck.ppt (or have the user save as .pptx in PowerPoint), then open the converted .pptx with python-pptx, make the table edit, and save as .pptx. Conversion is not lossless — fonts, layouts, animations, macros, OLE objects and fine formatting can shift — so capture a visual baseline before editing and verify after. python-pptx cannot write .ppt; if a .ppt copy is required, convert back with LibreOffice and warn about further losses.
- id: pptx-legacy-02
  answer: |-
    Before editing: render the original .ppt to PDF/images via LibreOffice as a visual baseline; check slide count, dimensions, text, table structure, images, fonts ( substitutions can occur), animations and embedded objects in the converted .pptx; confirm it opens without repair in PowerPoint/LibreOffice.
    After editing: re-open the saved .pptx with python-pptx and verify structural invariants (table cells, merges, relationship targets, XML validity), then render to PDF/images and compare against the baseline for unintended shifts or overlap, and confirm PowerPoint opens it without a repair prompt.
    Tell the user clearly that a .ppt -> .pptx conversion was performed, that it is lossy and may change fonts/layout/animations/macros, that the deliverable is .pptx (not .ppt), that they should review it in PowerPoint, and that the original .ppt is preserved.
- id: pptx-verify-01
  answer: |-
    Save to a fresh temporary .pptx rather than overwriting the original, keep a backup, then verify:
    1) Open with Presentation(out_path) and assert the expected slide count, shape/table count, row/column counts, cell texts, merges, frame height = sum of row heights, top + height <= slide_height, and no overlaps with shapes below.
    2) Check the zip integrity (zipfile.testzip), parse all XML parts with lxml, and confirm every r:id/r:embed reference resolves to an existing relationship and target part; check merge consistency (one a:tc per a:gridCol in every row).
    3) Render to PDF/images with LibreOffice and visually inspect for clipping, overlap or stray content; open in PowerPoint to confirm no "needs to be repaired" prompt.
    Only after all checks pass, atomically replace the original file.
- id: pptx-verify-02
  answer: |-
    Common causes: wrong number of a:tc elements per a:gridCol (typically dropping covered cells of a merge); inconsistent merge attributes (gridSpan/rowSpan without matching hMerge/vMerge cells, spans extending past table bounds, merge attributes placed on a:tcPr instead of a:tc); missing or malformed a:tblGrid/a:gridCol widths; invalid XML (malformed tags, unescaped characters, wrong child order, bad namespaces); dangling r:embed/r:id references after deleting shapes or calling drop_rel while still referenced, or missing media parts/content-type overrides; missing [Content_Types].xml entries; duplicate cNvPr/@id shape IDs; invalid p:xfrm extents (zero/negative) or bad a:srcRect crop values; corrupted zip archive.
- id: pptx-verify-03
  answer: |-
    No. Deleting the p:pic only removes the shape from slideN.xml; the image part stays in ppt/media/ and the relationship stays in ppt/slides/_rels/slideN.xml.rels unless you also drop it, so the confidential image is still extractable from the .pptx zip (and may be referenced by other slides).
    Check by listing the zip contents (unzip -l / zipfile.namelist for ppt/media/*), inspecting all ppt/slides/_rels/*.rels for image targets, grepping all a:blip/@r:embed references, and enumerating image parts via prs.part.package.iter_parts(); compare against the expected remaining images.
    To truly remove it, delete the p:pic, call slide.part.drop_rel(rId) on every part that references that image (only when no other element in that part uses the rId), then save to a fresh file and re-inspect the zip. Also check docProps/thumbnail.jpeg and embedded objects for copies.
