# pdf — with-skill answers (iter2)
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: pdf-model-01
  answer: |
    A PDF has no table object, no rows, and no cells. What it actually contains is a
    flat content stream of positioned text-show operators (Tj/TJ with Td/Tm/Tf) plus
    drawing operators for the borders and shading (re/l/f/S lines and rects), possibly
    wrapped in Form XObjects. There is nothing semantic to "delete."

    Implication: you must do this geometrically. Locate the row's rectangle (from the
    table finder or ruling lines), remove its text and any overlapping graphics with a
    real redaction, then re-lay-out everything below it: shift the lower rows up by the
    row height, redraw the horizontal/vertical rules and shading at the new y positions,
    and recompute/update the Total. It is a re-layout job, not a single delete call.

- id: pdf-model-02
  answer: |
    Drawing a white rectangle is an overlay, not an edit. The original text operators
    are still in the content stream, so the text remains selectable, searchable, and
    extractable by copy/paste (a real data-leak problem for confidential content), and
    the file does not shrink. If anything re-flows or the rect is slightly off, the old
    text shows through.

    Use a true removal instead: page.add_redact_annot(rect) followed by
    page.apply_redactions(), which deletes the overlapping characters from the content
    stream. For structural changes, rebuild/redraw the affected region. Never rely on
    painting over content.

- id: pdf-model-03
  answer: |
    Several things can break a naive byte search-and-replace:
    - The stream is usually compressed (FlateDecode); the literal bytes "22.50" are not
      present until you decompress, and you must recompress afterward.
    - Text is encoded per font. A subset font maps glyphs to glyph IDs, not ASCII, so
      "22.50" may not appear as those characters at all.
    - The number may be split across multiple show operators or TJ kerning arrays, so the
      contiguous string is absent even when uncompressed.
    - Changing the byte length shifts object lengths and xref offsets; unless the tool
      rewrites them, the file is corrupted.
    - "22.50" can match unintended substrings (e.g. 122.50, 22.501), and you must preserve
      the surrounding Tf/Td/Tm operators.
    Safer: locate the text via PyMuPDF spans, redact the exact glyph rect, and re-insert
    with insert_text rather than hand-editing stream bytes.

- id: pdf-model-04
  answer: |
    PyMuPDF uses a top-left origin with y increasing downward, in points (1/72 inch),
    relative to the page rect (CropBox). Raw PDF user space uses a bottom-left origin with
    y increasing upward, in MediaBox space. So the y axis is flipped: roughly
    pdf_y = mediabox_top - pymupdf_y, plus any MediaBox/CropBox x/y offset.

    /Rotate: per the active guidance, get_text bboxes and all insert/draw rects stay in the
    UNROTATED page coordinates; only page.rect swaps width and height. Displayed coords are
    rect * page.rotation_matrix, and the reverse is page.derotation_matrix.

    CropBox offset from MediaBox: raw content-stream edits must add the MediaBox/CropBox
    offset. Never mix raw PDF numbers with PyMuPDF rects — convert explicitly.

- id: pdf-locate-01
  answer: |
    Use PyMuPDF's table finder: tables = page.find_tables(). Each Table exposes .bbox
    (the whole table), .rows (each with a .bbox spanning the table width), and .cells
    (each cell with its own .bbox), plus .header and extracted .extract(). This gives row
    and cell bounding boxes, not just text.

    The finder infers structure from ruling lines and whitespace alignment. If ruling lines
    are unreliable, supplement with page.get_drawings() to read the actual horizontal and
    vertical line coordinates, or page.get_text("dict") for span/line geometry, and union
    those to derive cell boundaries.

- id: pdf-locate-02
  answer: |
    search_for("Widget C") returns only the rectangles of the matched text glyphs — it knows
    nothing about the table. A row is wider than the text: it spans the full table width and
    includes the cell borders, background shading, and possibly other cells' content on the
    same line.

    To get the full row region, use page.find_tables() and take the target row's .bbox (which
    already spans the table's left and right edges). If the finder is unavailable, compute it
    from the vertical ruling lines via page.get_drawings(): take the table's leftmost and
    rightmost vertical rules as x bounds and the row's top/bottom horizontal rules as y bounds.

- id: pdf-locate-03
  answer: |
    Use page.get_text("dict") (or "rawdict"). It returns blocks -> lines -> spans, and each
    span carries:
    - "font": the font name (e.g. "Georgia-Bold")
    - "size": the font size in points
    - "color": an integer sRGB value (convert to hex/RGB for reuse)
    - "origin": the baseline start point (x, y) — exactly what insert_text needs
    - "bbox": the glyph bounding box
    Read the span for the cell you are replacing and copy font/size/color/origin into the
    re-insert call so the new text matches the original style.

- id: pdf-locate-04
  answer: |
    Column boundaries come from the table finder's cell bboxes (table.rows[i].cells /
    table.header) or from the vertical ruling lines read via page.get_drawings() (filter for
    vertical segments).

    For the right-alignment edge, look at the text spans inside each numeric cell via
    get_text("dict") and note the x1 (right edge) of the number's bbox — right-aligned values
    share a common x1 at the column's right padding edge. When inserting edited numbers,
    measure the new string with page.get_text_length(text, fontname=..., fontsize=...) and set
    its x so that x + width equals that original x1, keeping the numbers flush right.

- id: pdf-rowdel-01
  answer: |
    1. Locate the table: page.find_tables(); identify the target row index and its bbox, and
       record the table's left/right x and the row height.
    2. Remove the row: page.add_redact_annot(row_bbox) then page.apply_redactions() with
       graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED so overlapping rules/shading go too, and
       choose the images option carefully.
    3. Shift what is below: open a COPY of the pre-edit document as source, then use
       page.show_pdf_page(target_rect, src_copy, pno, clip=region_below) to restamp the
       content below the table up by the row height (vector-preserving). Redact the now-empty
       strip at the bottom.
    4. Redraw/adjust the table furniture: extend or trim the vertical rules and reapply the
       bottom border and any shading at the new y positions.
    5. Update the Total: redact the old total text and insert the recomputed total at the same
       baseline, right-aligned to the column's right edge.
    6. Save to a new file (not incremental) and verify with get_text/get_drawings and a render.

- id: pdf-rowdel-02
  answer: |
    Defaults: images=PDF_REDACT_IMAGE_PIXELS (the pixels of any image intersecting the rect are
    removed/blanked) and graphics=PDF_REDACT_LINE_ART_NONE (vector line art is left untouched),
    with text=True.

    Why it matters: redacting a table row with the default graphics setting will NOT remove the
    ruling lines or shading that overlap the rect, so stray borders/fills are left behind and
    you must redraw them. Conversely, the default image behavior can blank out a logo or figure
    that happens to intersect the redaction rect. Pick graphics=...REMOVE_IF_COVERED (or
    REMOVE_IF_TOUCHED) for the lines you want gone, and guard images accordingly.

- id: pdf-rowdel-03
  answer: |
    Yes. Use page.show_pdf_page() to copy an existing region elsewhere on the page while
    preserving its exact vector appearance. Open a COPY of the document (before redaction) as
    the source, redact the original region in the working page, then call show_pdf_page with
    clip=the region you want to move, placing it at the new (shifted-up) rect.

    Note the source must be a separate copy of the document, not the same doc object. This keeps
    text and graphics vector-crisp instead of rasterizing via get_pixmap. Handle the vacated
    strip at the bottom by redacting it or leaving whitespace.

- id: pdf-rowdel-04
  answer: |
    Besides the row itself, expect to update:
    - The Total row (sum, and any subtotals per category).
    - Any item/line count ("3 items", "Qty total").
    - Grand totals or "amount due" repeated in prose, headers, or footers.
    - The table's bottom border position and shading after the table shrinks.
    - Row numbers if the table is numbered, and any cross-references to the deleted line.
    - Pagination/footers if content shifts across pages.
    Always re-scan the surrounding text for amounts that depended on the removed row.

- id: pdf-cell-01
  answer: |
    1. Find the cell and the exact span: use page.find_tables() or search_for("22.50"), then
       get_text("dict") to read the span's bbox, origin, font, size, and color.
    2. Redact only the old number: page.add_redact_annot(tight_bbox_around_the_digits) then
       page.apply_redactions() — keep the rect tight so neighboring cells and rules survive.
    3. Insert the new value at the same baseline and right edge:
       width = page.get_text_length("54.00", fontname=..., fontsize=...)
       x = original_number_x1 - width   (right-align to the column's right padding edge)
       page.insert_text((x, origin_y), "54.00", fontname=..., fontsize=..., color=...)
    4. Save to a new file (non-incremental).
    5. Verify with get_text and a clipped get_pixmap render.

- id: pdf-cell-02
  answer: |
    Size the rectangle tightly around the target glyphs only — not the whole cell. Because
    apply_redactions removes any character whose bbox overlaps the rect, an over-large rect in a
    tight table will clip or delete adjacent cells' text and can catch the vertical rules.

    Get the exact span bbox from get_text("dict") and use that (with at most a point or two of
    padding), staying clear of the cell's vertical borders and the neighboring cell's text. If
    you must cover more, control graphics removal explicitly so you do not leave or destroy
    unintended lines.

- id: pdf-cell-03
  answer: |
    insert_textbox wraps text to the rectangle's width and lays lines top-down; when the content
    exceeds the box height, the overflow lines are not drawn and the method returns the number of
    lines that did not fit (0 means everything fit). A nonzero return means text was dropped.

    Options when it does not fit: reduce the fontsize, widen the box (only if the column allows),
    increase the box height, use a more compact/narrower font, or split the text manually. Do not
    let it silently truncate — check the return value and adjust.

- id: pdf-cell-04
  answer: |
    point is the baseline start — the bottom-left of the first glyph's baseline — NOT the
    top-left of the word's bounding box.

    If you pass the bbox top-left, the text is drawn about one line too high: the glyphs sit
    above where you expect because the baseline lies below the top of the glyph box, so the new
    text overlaps the line above. Use the span's "origin" from get_text("dict") as the point (or
    derive the baseline from the bbox), which is the correct anchor for insert_text.

- id: pdf-relayout-01
  answer: |
    Adding a row above Total means the table grows by one row height, so:
    - The Total row must move down by the row height (and its value may need updating if the new
      row contributes to it).
    - The table rules change: add a new horizontal rule under the new row, extend every vertical
      rule by the row height, and move the table's bottom border down; reapply shading/zebra
      striping for the new row count.
    - Any content below the table (paragraphs, footers, other tables) must shift down by the row
      height, or the table spills onto a new page if there is no room.
    Practical approach: redact the Total row and everything below, restamp the lower content down
    with show_pdf_page(clip=...) from a copy of the doc, draw the new row and rules, then update
    the Total.

- id: pdf-relayout-02
  answer: |
    Correct approach: keep the table's total width fixed between the page margins and redistribute
    the column widths to make room for the new column. Measure each column's widest content at its
    new width with get_text_length; shrink the font slightly or wrap deliberately when something no
    longer fits. Then redact the old table and redraw every column — header, cells, shading, and
    both vertical and horizontal rules — at the new x positions.

    Common mistake: adding the column by extending the table past the right margin (off-page or
    into the margin), or inserting it without adjusting existing column widths so text overflows
    and collides. Also avoid PDF->DOCX->PDF round-trips as a first resort.

- id: pdf-relayout-03
  answer: |
    Acceptable when the PDF is simple and text/layout-light, the round-trip fidelity is acceptable,
    no original source exists to regenerate from, and the file is not security-sensitive. First ask
    whether the original source (template, HTML, reportlab code, spreadsheet) exists and regenerate
    from it.

    Risks: font loss/subsetting problems and missing glyphs, layout and column-width drift, loss of
    vector graphics, form fields, annotations and links, re-encoded images, changed pagination,
    dropped metadata, and broken cross-references. The result may not match the original look, and
    sensitive content may persist in intermediate files. Prefer a surgical in-place edit otherwise.

- id: pdf-relayout-04
  answer: |
    Collect the bounding boxes of everything already on the page and test the candidate region for
    intersection:
    - Text: page.get_text("blocks") (or "dict") for block/span bboxes.
    - Vector graphics: page.get_drawings() for path/line/rect bboxes.
    - Images: page.get_image_info() / get_image_rects() for placement rects.
    Compute whether the new content's rect overlaps any of these, and whether growing the table
    would exceed page.rect.height minus the bottom margin. You can also render a pixmap of the
    target band and inspect it, but bbox intersection is the programmatic check. Only place content
    in a rect that intersects none of them.

- id: pdf-tblins-01
  answer: |
    Way 1 — draw it directly with PyMuPDF primitives. Compute the table's x/y grid, then use
    page.draw_rect for header/cell fills and borders, page.draw_line for the rules, and
    page.insert_text / insert_textbox for the cell text. Measure font/size/color from an existing
    span and rule width/color from get_drawings so it matches. Paint fills, then text, then rules.

    Way 2 — build it elsewhere and composite. Create the table on a separate temporary PDF page (or
    render it to a pixmap), then bring it into the target page with page.show_pdf_page(rect, temp_doc,
    0, clip=...) for vector fidelity, or page.insert_image(rect, pixmap=...) for a raster stamp.
    This is easier for complex tables but the pixmap route rasterizes the output.

- id: pdf-tblins-02
  answer: |
    Match the document's existing style by sampling it: font family and size from get_text("dict")
    spans, rule width and color from get_drawings(), header fill color, cell padding, and the left
    margin/indent. Reproduce those values for the new table.

    To avoid glitches, paint in the correct order — fills first, then text, then rules on top so
    borders stay crisp — align the new table's x positions to the existing grid and margins, use the
    same rule width/color to avoid seams, and measure text with get_text_length so numbers right-align
    at the column's right padding edge and nothing overflows its cell.

- id: pdf-tblins-03
  answer: |
    There is no gap, so you must create space or relocate. Options:
    - Redact the region below and restamp it lower with show_pdf_page(clip=...) to open a gap for the
      table. The source must be a COPY of the document, not the same doc object.
    - Let the overflow spill to a new page.
    - Place the table in existing free space elsewhere and tell the user it could not sit between those
      paragraphs.
    Never shrink the surrounding text to squeeze the table in.

- id: pdf-imgrep-01
  answer: |
    Aspect-ratio rule first: a new PNG with a different aspect ratio is stretched/distorted into the
    old box. State this, then compute the new rect from the new image's aspect ratio
    (height = width * h / w; keep_proportion=True is the default) if you want it undistorted.

    How: find the xref with page.get_images(full=True) and the placement with
    page.get_image_info(xrefs=True) or page.get_image_rects(xref). Then
    page.replace_image(xref, filename="new.png"). Do not write PNG bytes into the stream with
    update_stream.

    Catch with shared images: a shared xref is used at every occurrence, so replace_image changes all
    of them. To replace only one occurrence, redact that rect with images=PDF_REDACT_IMAGE_REMOVE,
    then insert_image the new file at that rect.

- id: pdf-imgrep-02
  answer: |
    You stacked a new image on top instead of removing the old one. The old logo is still in the file:
    it remains in the content stream, is still extractable/copyable, keeps the file larger, and shows
    through wherever the new image is smaller or has transparency. It looks right only because it is
    covering the old art — it is an overlay, not a replacement.

    Remove the old image properly: use replace_image on its xref, or redact its rect with
    images=PDF_REDACT_IMAGE_REMOVE and then insert_image the new file at that rect. Never just draw
    over an image you intend to replace.

- id: pdf-imgrep-03
  answer: |
    If get_images() shows nothing but a logo is visible, it is not a raster image. It could be vector
    paths (fill/stroke operators), a Form XObject, an inline image (BI/ID/EI in the content stream),
    or an annotation appearance stream.

    To find it: inspect page.get_drawings() for vector paths, or examine the content stream for inline
    images and XObjects. To replace: for vector art, redact the rect with graphics removal
    (graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED, or level 2) and then insert the new image. Never
    just draw over it. For a Form XObject or inline image you would edit the stream or redact and
    re-insert.

- id: pdf-imgins-01
  answer: |
    Read the PNG's real pixel dimensions (w, h). Keep aspect ratio: height = 150 * h / w.

    Compute the rect for bottom-right placement with margins:
      x1 = page.rect.x1 - right_margin;  x0 = x1 - 150
      y1 = page.rect.y1 - bottom_margin; y0 = y1 - height
    Check that this rect intersects no text, drawing, or image bbox (gather from get_text("blocks"),
    get_drawings(), get_image_info()); if it does, move it. Then
    xref = page.insert_image(rect, filename="sig.png")  (keep_proportion=True by default). insert_image
    returns the xref for reuse.

- id: pdf-imgins-02
  answer: |
    Do not re-embed the bytes 200 times. Insert the image once to get its xref, then reference that
    same xref on the later pages instead of re-encoding, and always save with garbage=4, which merges
    identical image streams into a single copy (garbage levels 0-3 keep the duplicates). That is what
    prevents 200 copies and the resulting file bloat.

- id: pdf-imgins-03
  answer: |
    Likely causes:
    - z-order/overlay: the image was placed underneath existing content (overlay=False), so a filled
      background box drawn earlier covers it. Use overlay=True (the default) or fix the stacking.
    - Bad geometry: the rect is off-page, has zero/negative size, or is clipped out of view.
    - Invalid or unsupported image file/corrupt stream.
    - The image is behind an opaque object at that location.
    - It was not actually saved into the file (e.g. an incremental-save mishap).
    Verify the rect coordinates, the overlay flag, and that the file is a valid image.

- id: pdf-fonts-01
  answer: |
    An embedded subset font (e.g. "AAAAAA+Georgia") contains only the glyphs actually used in the
    document. Introducing letters that never appeared means those glyphs are missing from the subset,
    so reusing the font fails — you get blanks, wrong glyphs, or an error.

    Do not reuse the subset. Use a font that covers the needed characters: a base-14 font (Helvetica/
    Times/Courier) if the text is Latin, or embed a full (non-subset) font that includes the required
    code points. Pick the closest visual match to the original style.

- id: pdf-fonts-02
  answer: |
    In PyMuPDF the base-14 Helvetica regular is "helv" (alias for "Helvetica") and bold is "hebo"
    (alias for "Helvetica-Bold"). (Oblique/bold-oblique are "heit"/"hebi".)

    Limitation: base-14 fonts cover only Latin/Western characters (and a limited accented set). They
    have no glyphs for non-Latin scripts (Cyrillic, Greek beyond basics, CJK, etc.) or many special
    characters, so such text cannot be rendered with base-14 alone — you must embed a font that covers
    those code points.

- id: pdf-fonts-03
  answer: |
    Detect it from get_text("dict"): the span gives "font" (name, e.g. "Georgia-Bold"), "size",
    "color", and "flags". The flags bitfield encodes style — the bold bit indicates bold (also italic/
    serif/mono bits) — so you can tell whether the original was bold, and "size" gives the exact point
    size.

    To match: reuse the same family and weight (an embedded bold font, or base-14 "hebo" for
    Helvetica-Bold), set fontsize to the span's size exactly, and use the same color. If the original
    is a subset bold font you cannot reuse it for new glyphs, so choose a full bold font with similar
    metrics.

- id: pdf-verify-01
  answer: |
    Verify the saved file independently, not the script's exit status:
    - Re-open it and run get_text / search_for to confirm the new text is present and the old text is
      gone (old string returns no match).
    - Check get_drawings to confirm rules/shading are correct and no stray marks remain.
    - Render the edited region with get_pixmap(clip=...) and inspect it visually.
    - Confirm alignment (right-aligned numbers share the same x1) and that nothing overlaps.
    - If redaction was used, confirm the removed text is truly absent from extraction, not just covered.
    - Confirm the file opens without errors and the size is sane.

- id: pdf-verify-02
  answer: |
    No, not reliably. incremental=True appends the changes to the end of the file but preserves the
    previous revisions, so the original content stream containing the confidential row is still present
    in the file bytes and can be recovered. The row is marked/overwritten in the live page but not
    purged.

    To truly remove it, save to a NEW file with a full, non-incremental save (optionally garbage=4 to
    collect and drop old/unreferenced data). Then re-open and confirm the text no longer extracts.

- id: pdf-verify-03
  answer: |
    - Work on a COPY of invoice.pdf; never edit the original in place. Keep the original untouched as
      a backup.
    - Write the result to a new filename (e.g. invoice_edited.pdf) rather than overwriting the source.
    - Avoid incremental=True for edits that must remove sensitive data; use a full save to a new file.
    - Verify the output opens and renders correctly before treating it as done.
    - If a regenerable source exists (template/spreadsheet/HTML), prefer regenerating from it.
    - Record a hash of the original to confirm it is unchanged, and respect file permissions/ownership.

- id: pdf-verify-04
  answer: |
    "No errors / printed done" only means the script did not crash — it says nothing about the PDF's
    actual content or appearance. The script could have inserted text at the wrong position, failed to
    remove old content, misaligned columns, left artifacts, silently done nothing because a search
    matched nothing, or produced a file that opens but looks wrong.

    You must validate the result independently: re-open the file, extract and search the text, check
    the drawings, and render the edited region to an image to compare against what was intended.
```
