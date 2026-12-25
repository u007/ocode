- id: pdf-model-01
  answer: |-
    A PDF has no table object, no rows and no cells. It contains a stream of low-level
    drawing and text operators: lines and filled rectangles for rules and shading,
    and positioned text-showing operators (Tf, Tm, Tj/TJ) that place glyphs at
    coordinates. The "table" only exists as a visual/geometric pattern that a viewer
    or a program infers from those strokes and glyph positions.

    Implication: you cannot delete a row as a structured element. You must treat it
    as a geometric edit: find the row's bounding box (from table detection and/or
    rule lines), remove the old characters and any row-specific rules/fills with
    redaction, then redraw the affected region — rules, shading, all text below the
    deleted row shifted up by one row height, and the updated Total — so the
    resulting stream of drawing operators represents the new table.
- id: pdf-model-02
  answer: |-
    A white box plus retyped text is only a visual overlay. The original characters
    remain in the page content stream, so they are still extractable with
    page.get_text(), searchable, copyable, exposed to screen readers, and recoverable
    by anyone who removes or inspects the overlay. The white rectangle also covers
    vector rules, shading, or images underneath, and scales/rotates as a separate
    object. It fails both correctness and confidentiality.

    Use real removal instead: add redaction annotations covering the exact text
    bbox (page.add_redact_annot(rect, fill=...)) and call
    page.apply_redactions(...), which physically deletes the characters from the
    content stream. Where finer control is needed, edit the decoded content stream
    with pikepdf or PyMuPDF's xref_stream tools. Then redraw rules/fills and insert
    the replacement text. Save non-incrementally (garbage=4) so no old revision
    remains.
- id: pdf-model-03
  answer: |-
    Several reasons:
    - Content streams are usually FlateDecode compressed, so the literal bytes
      "22.50" do not appear in the raw stream at all.
    - Text is often hex-encoded (<...>), broken across several Tj/TJ operators with
      kerning adjustments between chunks ("22" then ".50"), or encoded through a
      CID/subset font where the bytes are glyph IDs governed by a ToUnicode CMap,
      not ASCII characters.
    - Even if you match bytes, changing string length or glyph widths breaks TJ
      offsets, Td/Tm positioning and right-alignment, causing shifted or overlapping
      text. Invalid byte counts, broken /Length, or corrupted stream syntax can
      render the whole page blank or make the PDF malformed.

    Use geometric redaction plus insert_text for a surgical edit, or decode and
    modify the stream with a real PDF library (pikepdf/PyMuPDF), updating /Length
    and respecting the font encoding.
- id: pdf-model-04
  answer: |-
    PyMuPDF uses "page coordinates": origin at the top-left of the page, y increasing
    downward, measured in points (1/72 inch). page.get_text("words") bboxes,
    search_for(), draw_rect(), add_redact_annot() and insert_text() all use this same
    system, so a word bbox can be passed directly to drawing/redaction calls — no
    conversion needed.

    Raw PDF user-space coordinates have origin at the bottom-left and y increasing
    upward, and are relative to the page's CropBox origin (which may be offset from
    the MediaBox). A /Rotate entry further rotates the visible page. PyMuPDF
    normalises all of this: page.rect is the visible (rotated, cropped) page in
    top-left coordinates; page.mediabox and page.cropbox give the underlying boxes,
    and page.derotation_matrix / page.rotation_matrix handle rotation. If you edit
    raw content streams yourself, you must apply CropBox offsets and rotation, and
    flip y (y_pdf = page_height - y_mupdf, adjusted for cropbox origin).
- id: pdf-locate-01
  answer: |-
    Use PyMuPDF's table finder: finder = page.find_tables(); then
    for table in finder.tables: table.bbox, table.rows, table.extract().
    Each row object has row.bbox (full row rectangle including its cells) and
    row.cells (list of per-cell Rect or None). Do not index the flat table.cells
    as row-major — it is ordered column by column; use table.rows[i].cells and
    table.rows[i].bbox instead.

    If find_tables() cannot detect the table (unruled or unusual layouts), fall
    back to page.get_drawings() to find horizontal/vertical rule segments and
    page.get_text("words") / page.get_text("dict") to cluster words into rows and
    columns by x/y overlap, deriving cell rectangles from the rules and word
    bboxes.
- id: pdf-locate-02
  answer: |-
    search_for("Widget C") returns only the rectangle(s) around those glyphs — not
    the row's height, the cell boundaries, the horizontal/vertical rules, the row
    shading, or the text in the other cells of that row. It can also hit the same
    phrase elsewhere in the document or fail on line-wrapped/spaced text.

    To get the whole row: locate the table with page.find_tables(), find the row
    whose row.bbox or row.cells contains the matched word bbox, and use
    table.rows[i].bbox as the row region (or the union of that row's cells plus
    a small padding to catch border strokes). If you plan to delete the row, also
    account for the horizontal rules at its top and bottom.
- id: pdf-locate-03
  answer: |-
    Use page.get_text("dict") (or "rawdict"): its hierarchy is blocks → lines →
    spans. Each span dict gives "font" (font name), "size", "color" (sRGB integer),
    "flags" (bit 16 = 16 means bold, bit 1 italic, etc.), "bbox", "origin" (the
    baseline point of the first character), and "text". page.get_texttrace() is
    another option; it returns fontname, fontsize, colour as float RGB and line
    direction per span, including Type 3 info.

    When restamping, pass colour as pymupdf.sRGB_to_pdf(span["color"]) — NOT
    sRGB_to_rgb — and use span["origin"] as the insertion baseline. Check
    page.get_fonts() / doc.get_page_fonts(pno) to see whether the font is embedded
    or a subset.
- id: pdf-locate-04
  answer: |-
    Column boundaries come from the table geometry: table.rows[i].cells gives each
    cell's (x0, y0, x1, y1), so the union of cells across rows gives x boundaries;
    find_tables() also exposes header/column information, and page.get_drawings()
    gives exact x coordinates of the vertical rule segments.

    For right-aligned numbers, read the numeric spans/words in that column from
    page.get_text("words") or "dict" and take their bbox x1 (the right edge where
    the text ends). To restamp, measure the new string with
    fitz.get_text_length(text, fontname=..., fontsize=...) and insert at
    (x1 - width - right_padding, baseline_y), or use insert_textbox with
    fitz.TEXT_ALIGN_RIGHT on the cell rect with matching padding.
- id: pdf-rowdel-01
  answer: |-
    1. Inspect with page.find_tables(); record table.bbox, every table.rows[i].bbox
       and .cells, and the text/style of all rows and the Total row.
    2. Compute the deleted row's height and the new y positions for all rows below.
    3. Remove the old table content cleanly: add_redact_annot over the deleted row
       (and over the region whose rows will be restamped, or the whole table), then
       apply_redactions with appropriate graphics/images flags so text, rules and
       shading are truly removed from the content stream. Check that
       apply_redactions() returns True and the old row's text is gone from
       page.get_text().
    4. Redraw the table at the new positions: header fill, row shading, horizontal
       and vertical rules, and all remaining rows' text shifted up by one row
       height, using the original fonts, sizes and colours
       (sRGB_to_pdf for colour).
    5. Recompute and restamp the Total (sum of remaining rows).
    6. Handle anything below the table (footnotes, paragraphs, signature blocks)
       that must move up, e.g. by redacting and re-overlaying that region with
       page.show_pdf_page(rect, doc, pno, clip=...) shifted up.
    7. Verify on the reopened saved file: old row gone, new Total present, grid
       intact, untouched pages and page count unchanged.
- id: pdf-rowdel-02
  answer: |-
    PyMuPDF's apply_redactions() defaults are
    images=PDF_REDACT_IMAGE_PIXELS and
    graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED (text overlapping the rect is
    always removed). PIXELS blanks only the image pixels inside the redaction rect
    rather than deleting the whole image; REMOVE_IF_COVERED (value 1) removes only
    vector paths lying wholly inside the rect, leaving partly covered paths intact
    (REMOVE_IF_TOUCHED = 2 is opt-in).

    This matters because a table is mostly vector line art and shading. Redacting a
    cell or row will erase its interior rules and filled bands (or erase only some
    of them inconsistently, since border lines that cross the rect boundary stay
    whole) and can blank parts of a nearby image. So you must either redraw the
    grid and fills afterwards, or protect them with
    graphics=PDF_REDACT_LINE_ART_NONE, images=PDF_REDACT_IMAGE_NONE when editing
    only text in a cell.
- id: pdf-rowdel-03
  answer: |-
    Yes. PyMuPDF can copy an existing region of a page as a Form XObject via
    page.show_pdf_page(target_rect, doc, pno, clip=source_rect). This preserves the
    exact original appearance — fonts, subset glyphs, vector rules, images —
    without re-typing anything.

    Typical procedure: redact the old lower region (and the deleted row), then
    show_pdf_page the source region (e.g. the area below the deleted row) into a
    target_rect shifted up by the deleted row's height. For more control, create a
    temporary one-page PDF containing just the clipped region and overlay it.
    Caveats: the original content must be removed first or you get duplicates;
    overlapping annotations/links are not automatically moved; check that text
    extraction still sees the moved region and verify by rendering.
- id: pdf-rowdel-04
  answer: |-
    Often much more than the row:
    - Subtotals, Total, tax/VAT, shipping, discounts, amount due and balance
      carried forward, plus any percentage or summary computations.
    - Line item numbering, quantities and any "N items" narrative text.
    - Content below the table that must move up (notes, payment terms, signature
      or approval blocks) and any following tables.
    - Headers/footers, "Page X of Y" and page numbers if reflow changes page count,
      plus bookmarks/TOC if pages are added or removed.
    - Cross-references elsewhere in the same document (e.g. a cover letter or
      summary repeating the invoice total), and AcroForm/XFA field values.
    - If the PDF has a digital signature, editing invalidates it; warn the user.
- id: pdf-cell-01
  answer: |-
    1. Find the table/cell with page.find_tables(); get the cell rect and the exact
       bbox of "22.50" from page.get_text("words") or spans.
    2. Read the span's font, size, colour, flags and baseline (origin) via
       page.get_text("dict"); convert colour with pymupdf.sRGB_to_pdf(...).
    3. Redact just the old number: page.add_redact_annot(bbox_padded,
       fill=cell_background) and
       page.apply_redactions(images=PDF_REDACT_IMAGE_NONE,
       graphics=PDF_REDACT_LINE_ART_NONE) so grid and fills survive. Confirm
       apply_redactions() returned True and "22.50" is gone from extracted text.
    4. Compute width = fitz.get_text_length("54.00", fontname=..., fontsize=...)
       and place with page.insert_text((cell_x1 - width - pad, baseline_y),
       "54.00", fontname=..., fontsize=..., color=srgb_pdf_color), or use
       insert_textbox on the cell rect with TEXT_ALIGN_RIGHT and check its return
       value is >= 0.
    5. If the font is a subset without the needed glyphs, use a full embedded font
       or a base-14 font for the whole cell/line.
    6. Reopen the saved PDF and assert old value absent, new value present with
       matching style, grid intact, other pages unchanged.
- id: pdf-cell-02
  answer: |-
    Redaction deletes every character whose bbox overlaps the redaction rectangle,
    so the rect must be tight. A rect that is too generous can clip neighbouring
    cells' characters (and, depending on flags, their rules), destroying adjacent
    values; a rect that is too tight can miss parts of glyph bboxes (ascenders,
    descenders, italic overhang), leaving stray strokes of the old number behind.

    Size it to the union of the target word/span bboxes from page.get_text("words")
    or "dict", with only ~1–2 pt padding for glyph overhang, staying strictly
    inside the cell borders and not intersecting any other text bbox. Verify with
    search_for / word bbox intersection tests before applying, and check the
    extracted text afterwards for leftovers. Pass
    graphics=PDF_REDACT_LINE_ART_NONE, images=PDF_REDACT_IMAGE_NONE to protect
    the grid when you only intend to remove text.
- id: pdf-cell-03
  answer: |-
    insert_textbox is all-or-nothing: if the text does not fit in the rect, it
    writes NOTHING and returns a negative number equal to the height shortfall
    (not -1). Always check rc < 0.

    Options:
    - Reduce the font size slightly (still matching document style).
    - Wrap the text with explicit newlines and grow the row height, which requires
      relaying the table and shifting everything below.
    - Widen the column: choose new widths, measure the widest string in EVERY
      column with get_text_length, redact the whole old table and redraw it.
    - Use page.insert_htmlbox(rect, html, css=...) with CSS scaling (or
      Story/morph) to fit the text into the box.
    - Shorten/abbreviate the text, or place the overflow in a note outside the
      table.
- id: pdf-cell-04
  answer: |-
    point is the baseline (origin) of the first character, in PyMuPDF page
    coordinates (top-left origin, y down) — not the top-left corner of the bbox.
    PyMuPDF's text insertion uses the typographic baseline, matching the "origin"
    field of a text span.

    Passing the old word's bbox top-left (x0, y0) puts the new text too high by
    roughly the font's ascent, so it sits above its neighbours, may overlap the
    row above, and can clip against cell borders. Use span["origin"], or compute
    baseline ≈ bbox.y1 - descent (or bbox.y0 + ascent). Also remember x is the
    left start of the text, so right-aligned text needs x = right_edge -
    get_text_length(...).
- id: pdf-relayout-01
  answer: |-
    Inserting a row pushes everything below it down by the new row's height:
    - The Total row (and its text, shading and top/bottom rules) must move down and
      be redrawn with an updated sum; the new row takes the Total row's old slot.
    - Vertical rules must extend to the new bottom; horizontal rules must be
      redrawn at the shifted y positions; row shading/fills must be redrawn with
      the new alternation.
    - Any content below the table (notes, paragraphs, signature blocks) must shift
      down to avoid overlap, using redaction plus re-overlay (show_pdf_page with
      clip) or full-page reflow; if the page runs out of room, move content to a
      following page or adjust spacing.
    - Practically: redact the old table and lower region, then redraw the table
      with the added row and restamp shifted content, measuring text widths before
      drawing and verifying no overlaps.
- id: pdf-relayout-02
  answer: |-
    Correct approach: keep the overall table width, page size and margins fixed.
    Choose narrower widths for the existing columns so the new column fits in the
    same total span; measure the widest string of EVERY column with
    get_text_length at the new widths and deliberately wrap or shrink text where
    needed. Then redact the entire old table (text, rules, fills) and redraw the
    header fill, row shading, vertical/horizontal rules and all text at the new x
    positions.

    Common mistake: simply adding a column at the right edge, letting the table
    overflow the margin/page, or overlaying new text and rules on top of the old
    table without redrawing — leaving misaligned columns, double rules, clipped
    numbers and stale underlying text.
- id: pdf-relayout-03
  answer: |-
    Acceptable only for simple documents where exact visual fidelity is not
    required and you can inspect the whole result: e.g. a plain, text-only table
    in a single-page document with no strict layout, signatures, form fields or
    compliance requirements, when you can visually verify every page afterwards.

    Risks: PDF→DOCX/HTML→PDF is lossy. Fonts get substituted, column widths,
    borders, shading, spacing, alignment and page breaks drift, and headers,
    footers, watermarks, images, vector art, bookmarks, links, metadata and form
    fields can be lost or altered. The conversion re-generates the whole document,
    so even untouched pages change. For an existing PDF needing a surgical table
    edit, direct PDF editing (redaction + redraw) is safer.
- id: pdf-relayout-04
  answer: |-
    Collect occupied geometry on the page first: text bboxes from
    page.get_text("blocks") or "dict", vector paths from page.get_drawings(),
    image rects from page.get_image_info() or
    page.get_image_rects(xref), and annotation rects. Compare the proposed table
    rect against all of them with Rect.intersects, and against page.rect minus
    margins. To find free vertical space, sort occupied bboxes by y and locate the
    largest gap (e.g. between the last text block and the bottom margin, or
    between two paragraphs), then check that gap height >= required rows × row
    height + padding.

    Render the page to PNG and inspect visually as a cross-check, since invisible
    or white-filled rectangles can occupy space without showing text.
- id: pdf-tblins-01
  answer: |-
    1. Draw directly with PyMuPDF: compute column widths and row heights, use
       shape.draw_rect / page.draw_rect for header fill, cell shading and rules,
       then page.insert_textbox (with alignment and padding) or insert_text for
       the header and two rows, matching nearby fonts/sizes/colours.
    2. Compose the table separately and overlay it: build a one-page PDF or HTML
       table (e.g. with ReportLab, or PyMuPDF's fitz.Story / page.insert_htmlbox),
       then place it with page.show_pdf_page(target_rect, table_doc, 0), or insert
       the HTML directly into a rect via insert_htmlbox.

    In both cases first verify the target rect does not intersect existing
    content, and check insert_textbox return values and the rendered result.
- id: pdf-tblins-02
  answer: |-
    - Sample existing style from nearby spans via page.get_text("dict"): font,
      size, colour (convert with pymupdf.sRGB_to_pdf), bold/italic flags, and from
      page.get_drawings(): line widths, line colours and fill colours.
    - Align the table to the document's left/right margins and existing column
      edges; use consistent cell padding and row heights.
    - Measure every string with get_text_length (or check insert_textbox rc >= 0)
      so no cell text overflows or wraps unexpectedly.
    - Draw in order: background fills first, then rules, then text, so nothing
      covers the strokes or glyphs; use overlay=True.
    - Check the rect against all existing text/image/drawing bboxes before
      drawing, so no underlying content is hidden. Verify by rendering and by
      extracting text from the saved file.
- id: pdf-tblins-03
  answer: |-
    There is no gap, so you must create one — a floating table over existing
    paragraphs is not acceptable:
    - Reflow the page: redact the lower paragraph (and everything below it) and
      re-overlay that region shifted down using page.show_pdf_page(..., clip=...),
      then draw the table in the freed gap.
    - Re-typeset the whole page with fitz.Story / insert_htmlbox so text flows
      around the new table.
    - Move the table to the next page, or insert a new page between the two
      paragraphs, if the page cannot fit both.
    - Tighten spacing or slightly reduce font size/margins of surrounding text to
      open a gap, if the document's style allows it.
- id: pdf-imgrep-01
  answer: |-
    Find the image xref and placement with page.get_images(full=True) and
    page.get_image_rects(xref), then call doc.replace_image(xref,
    filename="new.png"). replace_image does not require matching pixel dimensions
    or colorspace and updates every use of that xref; compare old and new aspect
    ratios so the logo is not distorted (keep_proportion=True fits;
    keep_proportion=False stretches).

    Catch: xrefs are often shared — the same logo may appear on many pages or
    several times on one page, so replacing the xref changes all of them. If only
    one occurrence should change, redact that one rect
    (apply_redactions removes the image pixels under it) and insert the new PNG
    with page.insert_image(rect, filename="new.png") there instead. Reopen and
    check get_image_rects and a render.
- id: pdf-imgrep-02
  answer: |-
    The old logo's image stream and drawing operator are still in the PDF; the new
    image merely covers it visually. Anyone can remove the overlay, extract the
    original xref, or inspect the content stream and recover the old logo — a
    serious problem for confidential or outdated branding. It also bloats the file
    and can break if layers are flattened or reordered.

    Remove the old image properly: either doc.replace_image(xref, filename=...)
    (when the xref is used only where you want the new logo) or redact the old
    logo's rect so apply_redactions deletes those image pixels, then insert the
    new image at that rect.
- id: pdf-imgrep-03
  answer: |-
    page.get_images() only lists image XObjects in the page's direct /Resources
    /XObject dictionary. The logo may be: an image nested inside a Form XObject
    (e.g. content placed via show_pdf_page or a grouped/vector object), an inline
    image (BI ... ID ... EI operators in the content stream), an annotation
    appearance stream, or actually vector paths/text rather than a raster image.

    To find it: use page.get_image_info(xrefs=True), which walks Form XObjects and
    reports inline images with their bboxes and xrefs; inspect page.get_xobjects()
    and the decoded content stream for Do and BI operators; use
    page.get_drawings() if it is vector art. Then replace the discovered xref with
    doc.replace_image(xref, filename=...), or redact its bbox and insert a new
    image. If it is vector, redact the rect and draw/insert the new logo.
- id: pdf-imgins-01
  answer: |-
    Get image dimensions from fitz.Pixmap("sig.png") (width, height), set width =
    150 and height = 150 * pix.height / pix.width. Choose margins (e.g. 36 pt):
    right = page.rect.x1 - margin; bottom = page.rect.y1 - margin;
    rect = fitz.Rect(right - 150, bottom - height, right, bottom).

    Check rect.intersects(b) against all text block bboxes, image rects and
    drawings on the page; nudge margins up if anything overlaps. Insert with
    page.insert_image(rect, filename="sig.png", keep_proportion=True,
    overlay=True). Since the rect has the image's exact aspect ratio,
    keep_proportion preserves it without letterboxing or stretching. Save and
    verify with get_image_rects and a render.
- id: pdf-imgins-02
  answer: |-
    Store one image stream and reference its xref on every page:
    xref = pages[0].insert_image(rect, filename="logo.png")
    for page in pages[1:]:
        page.insert_image(rect, xref=xref)
    Every page shares the same XObject, so the file holds one copy of the image.

    If the PDF already contains 200 duplicate copies, save with garbage=4
    (doc.save(out, garbage=4, deflate=True)) — garbage level 4 merges identical
    image streams even when all are still referenced; levels 0–3 keep the copies.
    Verify file size and image xref count.
- id: pdf-imgins-03
  answer: |-
    Likely causes:
    - overlay=False (or a filled background rectangle / opaque Form XObject
      inserted after the image) draws the image underneath existing content.
    - Coordinates: rect outside page.rect/CropBox, invalid or zero-area rect, or
      raw PDF bottom-left coordinates used instead of PyMuPDF top-left coordinates;
      also /Rotate or CropBox confusion.
    - Wrong page, or the document was not saved (or overwritten by a later
      incremental save from a stale copy).
    - A redaction applied afterwards removed the image pixels under its rect.
    - Bad/empty/fully transparent image file, or unexpected alpha handling.
    Fix: verify the rect with page.get_image_rects(xref), use overlay=True, insert
    after background fills, confirm the pixmap has content, and reopen the saved
    file to check.
- id: pdf-fonts-01
  answer: |-
    A subset font (e.g. "AAAAAA+Georgia") embeds only the glyphs for characters
    already used in the document, with a CID/glyph mapping limited to those
    characters. If your new text contains letters that never appeared, PyMuPDF
    cannot render or encode them with that font: you get missing glyphs
    (.notdef/blank), substitution, mojibake, or an insertion error.

    Do not reuse the subset font for new characters. Embed a complete font file
    (page.insert_font(fontname="...", fontfile="...") or pass fontfile= to
    insert_text/insert_htmlbox), or use a suitable base-14 font (e.g. "helv",
    "hebo", "tiro") for Latin/WinAnsi text. Restamp the whole cell or line in that
    font so weight and size stay consistent with the table.
- id: pdf-fonts-02
  answer: |-
    PyMuPDF base-14 names: "helv" is Helvetica regular and "hebo" is
    Helvetica-Bold (related variants: "heit" Helvetica-Oblique, "hobi"
    Helvetica-BoldOblique; also "tiro"/"tibo"/"tiit"/"tibi",
    "cour"/"cobo"/"coit"/"cobi", "zaDb" ZapfDingbats, "SyMB" Symbol).

    Base-14 fonts are not embedded and are limited to the standard Latin /
    WinAnsi character set (plus the special Symbol and ZapfDingbats encodings).
    Non-Latin scripts (Cyrillic, Greek, CJK, Arabic, Hebrew), characters outside
    WinAnsi, and emoji or other special glyphs will not render correctly — they
    are substituted, dropped, or error. Use an embedded full TTF/OTF for those.
- id: pdf-fonts-03
  answer: |-
    Inspect the original header span with page.get_text("dict") (or
    page.get_texttrace()): read "font", "size", "flags" (bit 16 = bold,
    2^6 = italic), "color" (sRGB int → pymupdf.sRGB_to_pdf) and "origin" for the
    baseline. Use doc.get_page_fonts(pno) to see the underlying font name and
    whether it is a subset or standard font.

    Map the font to the right PyMuPDF name: e.g. "Helvetica-Bold" → "hebo",
    "Times-Bold" → "tibo"; for an embedded subset, load the full matching font
    file with insert_font/fontfile rather than relying on the subset. Pass both
    fontname= and fontsize= explicitly to insert_text (sizes are often fractional,
    like 8.5), then re-extract the new span and compare font, size, flags and
    colour against the original.
- id: pdf-verify-01
  answer: |-
    Verify the saved file, not the in-memory page: reopen it with fitz.open(out)
    and assert on the text layer — the old value is absent and the new value
    present (page.get_text(), word/span bboxes). A render alone is not proof: a
    white-box overlay looks correct visually while leaving the old text
    extractable, and conversely a text-layer check catches that.

    Additionally: check span style (font, size, colour, origin) and table geometry
    via page.get_drawings(); assert page count and other pages' text are unchanged;
    check metadata, bookmarks and form fields are preserved; inspect decompressed
    content streams (a raw byte search of the file cannot find compressed text)
    if confidential data was removed. Render the edited page to PNG for visual
    inspection of rules, shading and alignment. Note that editing breaks digital
    signatures.
- id: pdf-verify-02
  answer: |-
    No. Incremental save appends a new revision to the same file; the earlier
    revision's objects — including the removed row's text — are still physically
    present and recoverable (e.g. by stripping the incremental update with qpdf,
    inspecting object history, or searching uncompressed streams).

    First ensure apply_redactions() actually removed the characters (return value
    True, old text absent from page.get_text()). Then save to a NEW file with a
    full non-incremental save using garbage=4 (e.g.
    doc.save("clean.pdf", garbage=4, deflate=True, clean=True)) so old revisions
    and unused objects are dropped, and verify the old string is absent from the
    new file's extracted text and decompressed streams.
- id: pdf-verify-03
  answer: |-
    - Never overwrite the original: copy it to a working file and write the result
      to a new path; keep a backup and ask before replacing the user's file.
    - Check the input is a valid, readable PDF; handle encryption/permissions and
      damaged files gracefully.
    - Check for digital signatures or certifications and warn that editing breaks
      them.
    - Preserve metadata, bookmarks/TOC, links, form fields and attachments; do not
      scrub JavaScript or remove attachments unless explicitly asked.
    - Use atomic output (temp file + rename) and validate the result before
      replacing anything; verify page count, unchanged pages and edited content.
    - Treat PDFs as untrusted input (malicious JS, embedded files, exploits) and
      resolve paths safely.
- id: pdf-verify-04
  answer: |-
    PDF editing is imperative and geometric, not declarative: nothing validates
    that the intended change happened. search_for() may return [] (target not
    found), insert_textbox returns a negative shortfall and writes nothing,
    redaction rects may miss characters or delete neighbours, coordinates or
    baselines may be off, colours/fonts may not match, an overlay may leave the
    old text in the stream, or an incremental save may retain removed content.
    Exceptions can also be swallowed.

    Check every return value (empty search_for and apply_redactions() returning
    False mean nothing changed), then verify the reopened saved file: old content
    gone from the text layer, new content present with the right style and
    position, grid/geometry intact, other pages and page count unchanged, plus a
    visual render. Only that proves correctness.
