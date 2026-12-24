- id: pdf-model-01
  answer: 'A PDF has no "table" object. It stores a flat sequence of content-stream operations:

    text-showing operators (Tj/TJ) with font resources and absolute coordinates, plus vector

    path operators for rules, rectangles and shaded fills. "Table", "row" and "cell" are

    visual interpretations inferred by a reader or a table-detection heuristic.


    Implication: there is nothing to delete structurally. You must locate the row region

    geometrically, remove its text (and the rules/fills belonging to it) with real redaction,

    shift or redraw the rows below and the table grid, and update the Total. Then verify the

    change in the extracted text layer, not just in a rendered image.'
- id: pdf-model-02
  answer: 'A white rectangle plus new text is only an overlay. The original text operators remain in

    the content stream, so copy/paste, search, text extraction, accessibility tools and

    downstream processing still see the old value. It also leaks sensitive data, is brittle

    under zoom/printing/layer order, and adds redundant objects.


    Use real redaction instead: mark the rectangle with page.add_redact_annot(rect), call

    page.apply_redactions(...) so the overlapping character operators are actually removed

    (with images/ and graphics= chosen deliberately), then insert the replacement with

    insert_text/insert_textbox using the original font, size, baseline and colour

    (pymupdf.sRGB_to_pdf(span["color"])). Confirm in the saved file''s extracted text that

    the old value is gone and the new one is present.'
- id: pdf-model-03
  answer: 'Several reasons. Content streams are usually FlateDecode-compressed, so a raw byte search

    finds nothing unless you decompress them first. Even decompressed, text is not stored as

    plain words: "22.50" may be split across separate Tj/TJ operators (e.g. "22" and ".50",

    or hex-encoded glyph strings using a subset font whose codes map through a ToUnicode CMap,

    not ASCII). Changing a string''s byte length invalidates the stream''s /Length and can

    corrupt xref offsets or object streams if you rewrite the file naively. Font widths and

    right-alignment positions also need recomputation, and the same literal string may occur

    elsewhere in the document where it must not change. Use library-level parsing plus

    redaction and re-insertion APIs rather than byte substitution.'
- id: pdf-model-04
  answer: 'page.get_text("words") returns (x0, y0, x1, y1, word, ...) in PyMuPDF page coordinates:

    origin at the top-left, y increasing downward, measured in points (1/72 inch), relative

    to the visible page (CropBox) with /Rotate already applied. Raw PDF user-space coordinates

    have their origin at the bottom-left with y increasing upward, in the unrotated

    MediaBox/CropBox space.


    If /Rotate is 90 or 270, x and y exchange roles and horizontal text becomes a tall,

    narrow bbox in raw space; if the CropBox is offset from the MediaBox, subtract that

    offset (page.cropbox_position) and flip y using the box height. To convert to raw PDF

    coordinates you must undo the rotation, undo the CropBox offset and flip y; PyMuPDF

    exposes transformation matrices (page.rotation_matrix / page.transformation_matrix) for

    this. For ordinary PyMuPDF calls (add_redact_annot, insert_text, draw_rect) stay in

    PyMuPDF coordinates throughout — all its methods share the same convention. Only raw

    content-stream editing with a library like pikepdf requires the inverse transform.'
- id: pdf-locate-01
  answer: 'Use PyMuPDF''s table finder: tf = page.find_tables(); for table in tf.tables: ... .

    Each Table exposes bbox, row_count, col_count, rows and extract(). Iterate

    for r, row in enumerate(table.rows): row.bbox gives the full row rectangle and

    row.cells gives the list of cell Rect objects (or None) for that row, so each cell''s

    geometry comes straight from row.cells[c].


    Critical detail: table.cells is a flat list in column-major order, so indexing it as

    r * col_count + c selects the wrong cell. Use table.rows[r].cells[c]. You can tune

    detection via strategies ("lines", "lines_strict", "text", "schema") or tolerances in

    TableFinder, and inspect page.get_drawings() / page.get_text("dict") for the actual

    rules and spans. Table detection is heuristic, so verify the boxes against the page.'
- id: pdf-locate-02
  answer: 'search_for("Widget C") returns only the quads/rects covering those two words. That does

    not tell you the row''s horizontal extent, its height, its cell boundaries, the other

    cells in the row (quantity, price), the horizontal rules, or the row''s shaded fill.

    Redacting just those rects leaves a broken row behind.


    To get the full row, run page.find_tables(), identify the row whose extracted text or

    whose cell rect contains the search hit (intersect the search rect with row.bbox or

    check table.extract()[r]), then take table.rows[r].bbox for the entire row region and

    table.rows[r].cells for individual cells. If the row is being deleted, extend the rect

    to cover the bounding rules; collect the row''s spans with

    page.get_text("dict", clip=row.bbox) so you can reproduce any text you redraw.'
- id: pdf-locate-03
  answer: 'Use page.get_text("dict") (or "rawdict" for per-character detail), optionally clipped

    with clip=cell_rect. The hierarchy is blocks -> lines -> spans. Each span dict has

    "font" (font name), "size" (float), "color" (sRGB integer such as 0x000000),

    "bbox" (x0, y0, x1, y1), "origin" (x, y: the baseline start point of the span),

    "flags", "ascender", "descender" and "text".


    Use span["origin"] as the baseline for page.insert_text, and convert the colour with

    pymupdf.sRGB_to_pdf(span["color"]) which returns 0-1 floats accepted by draw/insert

    calls. Do not use sRGB_to_rgb (0-255 ints, rejected); there is no pymupdf.Color.'
- id: pdf-locate-04
  answer: 'Column boundaries come from the table geometry: table.rows[i].cells gives the Rect of

    each cell in that row, whose x0/x1 define the column edges; confirm the exact rule

    positions with page.get_drawings() if you need the vector line coordinates. Again, use

    table.rows[i].cells, not flat table.cells (column-major).


    The x position where right-aligned numbers end is the right edge (x1) of their word or

    span bbox from page.get_text("words") or page.get_text("dict", clip=cell) — take the

    maximum x1 across the numeric rows as the alignment anchor, minus a small right padding.

    To place a new value there, compute its width with

    pymupdf.get_text_length(text, fontname=font, fontsize=size) and set the baseline x to

    right_edge - width, keeping the original span["origin"].y.'
- id: pdf-rowdel-01
  answer: "1. Locate the table with page.find_tables(); read table.rows[i].bbox/.cells, identify\n   the target row and the Total row, and capture styles via page.get_text(\"dict\") and\n   rules/fills via page.get_drawings().\n2. Clear the deleted row and everything that must shift: redact the row rect and the\n   table region below it so no old text, rules or shading remain. Choose\n   apply_redactions arguments deliberately — default\n   graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED removes only paths wholly inside the\n   rect, so crossing rules survive; use graphics=PDF_REDACT_LINE_ART_NONE and\n   images=PDF_REDACT_IMAGE_NONE if you intend to redraw the grid and keep surrounding\n   artwork.\n3. Move the rows below (including Total) up by the deleted row's height. Either redraw\n   them from captured text/styles, or paste the region from a pristine copy of the\n   original page shifted up with page.show_pdf_page(target_rect, src_doc, pno, clip=...),\n   which preserves exact appearance without re-typing.\n4. Redraw horizontal rules, vertical rules, header/row shading at the new y positions\n   using colours converted with pymupdf.sRGB_to_pdf.\n5. Update the Total value: redact the old number with a tight cell rect, insert the new\n   one right-aligned at the original baseline with the original font/size/colour; check\n   insert_textbox returns >= 0.\n6. Shift any content below the table up by the same delta and check margins/footer.\n7. Save and verify on extracted text: deleted row absent, new Total present, page count\n   and other pages unchanged, metadata/bookmarks preserved; warn that any digital\n   signature is invalidated."
- id: pdf-rowdel-02
  answer: 'page.apply_redactions() defaults to images=PDF_REDACT_IMAGE_PIXELS (removes the pixels

    of images overlapping the redaction rect, leaving the rest of the image) and

    graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED (1) (removes only vector paths lying

    wholly inside the rect; partly covered paths remain whole). It also removes text

    characters whose bbox overlaps the rect. PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED (2) is

    opt-in; PDF_REDACT_LINE_ART_NONE removes no vector art.


    Why it matters: a table''s rules and shaded cells are vector graphics. Redacting one row

    or cell with the defaults deletes only rules completely enclosed in the rect, leaving

    horizontal and vertical rules that extend past the boundary intact — producing stray or

    dangling lines when you try to delete a row or relayout the table. If you will redraw

    the grid yourself, pass graphics=PDF_REDACT_LINE_ART_NONE and

    images=PDF_REDACT_IMAGE_NONE to protect the remaining grid, fills and logos, and remove

    or redraw specific rules explicitly.'
- id: pdf-rowdel-03
  answer: 'Yes. page.show_pdf_page(rect, src, pno, clip=...) renders a clipped rectangular region

    of a source PDF page into a target rectangle, preserving the exact original text,

    vector art and images without re-typing. Open an unmodified copy of the original file

    as src (so it still has the rows before deletion), clear the region on the working page

    with redactions, then call show_pdf_page with clip set to the region below the deleted

    row and rect set to that same rectangle shifted up by the row height (use

    keep_proportion=False if needed so the shift is a pure translation).


    Caveat: the pasted region becomes a Form XObject "stamp" — visually and textually

    faithful and searchable, but its text is no longer ordinary editable content in the

    page''s main stream, so later edits to those rows are harder.'
- id: pdf-rowdel-04
  answer: 'Beyond the row itself, check and update: the Total/subtotal/summary row, tax, discounts,

    shipping and grand total; sequential item/line numbers; any count of items or quantities;

    table rules, horizontal dividers and zebra/shaded row fills that must move up; content

    below the table that must shift; page-break flow of the table across pages, repeated

    header rows, page numbers and "Page X of Y" footers; cross-references elsewhere in the

    document (notes, summaries, charts, "see line 3"); and any form fields, links or

    bookmarks that reference values. Preserve metadata and bookmarks, leave untouched pages

    unchanged, and warn that editing breaks digital signatures.'
- id: pdf-cell-01
  answer: "1. Open the PDF with pymupdf.open and get the page.\n2. Find the cell: use page.find_tables(), then table.rows[r].cells[c] (not flat\n   table.cells), cross-checked with page.search_for(\"22.50\") clipped to that cell.\n3. Capture the original style from page.get_text(\"dict\", clip=cell): font, size,\n   sRGB integer color (convert via pymupdf.sRGB_to_pdf), baseline span[\"origin\"], and\n   the right edge x1 of the old word/span.\n4. Redact the old text with a tight rect (small padding, inside the cell so neighbours\n   are untouched): page.add_redact_annot(rect), then\n   page.apply_redactions(images=PDF_REDACT_IMAGE_NONE,\n   graphics=PDF_REDACT_LINE_ART_NONE) to keep grid lines and cell fills.\n5. Compute w = pymupdf.get_text_length(\"54.00\", fontname=font, fontsize=size) and\n   insert at (right_edge - w, original_baseline_y) using\n   page.insert_text(point, \"54.00\", fontname=font, fontsize=size, color=color_pdf).\n   Alternatively use insert_textbox(..., align=TEXT_ALIGN_RIGHT) and assert rc >= 0.\n6. Save and verify on extracted text that \"22.50\" is gone, \"54.00\" is present, and\n   other cells and pages are unchanged."
- id: pdf-cell-02
  answer: 'Because redaction removes any character whose bbox overlaps the rect, the rect must

    fully cover the old text''s glyph box — include ascenders/descenders plus roughly 1-2 pt

    padding — so no sliver of a glyph survives. At the same time it must stay inside the

    cell so it does not clip text in adjacent cells or delete the grid lines you want to

    keep. Get the exact word/span bbox from page.get_text("words") or "dict" clipped to the

    cell, intersect with the cell rect, and pad slightly.


    Pair this with page.apply_redactions(images=PDF_REDACT_IMAGE_NONE,

    graphics=PDF_REDACT_LINE_ART_NONE) to preserve the ruled grid and shading; if a rule

    crosses the redaction rect and must stay, redraw it afterwards. If the cell has a

    coloured fill, supply a matching fill= to add_redact_annot or preserve the vector fill.'
- id: pdf-cell-03
  answer: 'insert_textbox is all-or-nothing: if the text does not fit, it writes nothing at all and

    returns a negative value equal to the negative height shortfall (not simply -1). You

    must check rc < 0 and handle it.


    Options: reduce the font size; wrap the text into multiple lines inside a taller box;

    increase the row height (and shift subsequent content accordingly); widen the column by

    relayouting the whole table; use insert_htmlbox / pymupdf.Story with scaling

    (e.g. scale=<ratio>) to fit; or shorten/abbreviate the text. Always measure with

    get_text_length first and verify the result on the extracted text layer.'
- id: pdf-cell-04
  answer: 'point is the baseline origin of the first character (the y position of the text''s

    baseline in top-left-origin, y-down PyMuPDF coordinates), not the top-left corner of

    the bbox.


    Passing the old word''s (x0, y0) puts the new text too high — above the original line,

    typically by roughly the ascender height — so it misaligns or collides with the row

    above, and it also left-aligns at x0 rather than preserving right alignment. Use

    span["origin"] from page.get_text("dict") for the baseline, and for right-aligned

    values set x = right_edge - pymupdf.get_text_length(text, fontname=font,

    fontsize=size).'
- id: pdf-relayout-01
  answer: 'A row inserted above Total pushes Total (and everything below it) down by the new row''s

    height. Locate the table and its rows with page.find_tables(), record column x positions,

    row heights, rule positions, fills and text styles, then redact/clear the table region

    from the insertion point downward (text, rules, shading), being aware that default

    apply_redactions graphics only removes line art wholly inside the rect — use explicit

    removal or PDF_REDACT_LINE_ART_NONE plus redrawing as appropriate.


    Shift the old Total row and lower rows down by one row height, either by redrawing them

    from captured styles or by pasting a clipped pristine copy via page.show_pdf_page.

    Insert the new row''s text at the original column x/baseline with original font, size and

    colour (pymupdf.sRGB_to_pdf), redraw all horizontal and vertical rules and shaded fills

    at the new y positions, and recompute the Total value. Move any content below the table

    down by the same delta; check that nothing overflows the page margin or footer (it may

    need to flow to a new page, updating page count and "Page X of Y"). Verify extracted

    text and page geometry, preserve metadata/bookmarks, and warn about broken signatures.'
- id: pdf-relayout-02
  answer: 'Keep the total table width, page size and margins unchanged. Choose new widths for all

    columns so they still sum to the original total width including the added column, then

    measure the widest string in every column with get_text_length at those widths; shrink

    font sizes or wrap deliberately where needed. Redact the entire old table (all text,

    rules and shading), then redraw the header fill, horizontal/vertical rules and every

    cell''s text at the new x positions, preserving right-alignment anchors for numbers.


    Common mistakes: adding the new column at the right margin so the table runs off the

    page or outside the margins; only redacting/overlaying the new column''s strip so old

    text collides with new text; failing to narrow the existing columns or re-measure their

    longest strings; and mapping cells via flat table.cells as if it were row-major (it is

    column-major), which scrambles which text goes into which new column.'
- id: pdf-relayout-03
  answer: 'Acceptable only when the PDF is a simple, text-based document whose exact layout does not matter,

    you want a reflowable editable result, and there are no signatures, form fields, bookmarks,

    metadata, attachments, or strict visual fidelity to preserve. Essentially you are producing a

    new document, not editing the original.

    Risks: conversion (pdf2docx, LibreOffice, HTML round-trip) misdetects table boundaries, merged

    cells, borders, and column widths; exact fonts and subset glyphs change; text reflows, causing

    page breaks, headers/footers, and page count to shift; vector rules and shading drop or rasterize;

    images get recompressed; hyperlinks, annotations, form fields, outlines, and metadata are lost;

    PDF/A compliance and digital signatures break. Always render and diff the result, and check the

    extracted text. For a final or official document, edit the PDF in place with PyMuPDF instead.'
- id: pdf-relayout-04
  answer: 'Collect occupied bounding boxes from the text and graphics layers, then test the candidate rect

    against them. Use page.get_text("blocks") or page.get_bboxlog() for text and filled/stroked paths,

    page.get_drawings() for vector rules and fills, page.get_images(full=True) with

    page.get_image_rects(xref) (or page.get_image_info(xrefs=True)) for images, plus annotation rects.

    Compute the full height of the intended table or content block first, then require that

    candidate.intersects(occupied) is False for every occupied rect, keeping within page margins and

    away from header/footer zones. Check the vertical gap between consecutive block y1/y0 values to

    find free bands. Finally render the page to a PNG and inspect it visually, because white-filled

    rectangles, white text, or content in appearance streams can be missed by bbox checks.'
- id: pdf-tblins-01
  answer: 'Way 1 (drawing primitives in PyMuPDF): pick a free Rect, draw the outer border, header fill, and

    row/column rules with page.draw_rect() and page.draw_line(), then put each cell''s text in with

    page.insert_textbox(cell_rect, text, fontsize=..., fontname=..., color=pymupdf.sRGB_to_pdf(c)).

    Choose column widths and row heights first, check text fits with fitz.get_text_length() and the

    insert_textbox return value (>= 0), and draw rules before text so text is on top.

    Way 2 (HTML/CSS box): build a small HTML <table> with inline CSS for borders, padding, fonts and

    colours, then call page.insert_htmlbox(rect, html, css=...) (or fitz.Story with

    Story.write_with_links / show_pdf_page) so PyMuPDF lays out the table for you; check the return

    value for overflow. Alternatively, generate the table as a one-page PDF with ReportLab and overlay

    it onto page 1 with page.show_pdf_page(rect, src, 0).'
- id: pdf-tblins-02
  answer: 'Sample the existing page instead of guessing: page.get_text("dict") gives span font names, sizes,

    flags (bold/italic), and sRGB colour integers; page.get_drawings() gives rule widths, stroke and

    fill colours; page.find_tables() gives existing column widths, row heights, and table margins.

    Reuse those exact fonts, sizes, line widths, and colours, converting sRGB ints with

    pymupdf.sRGB_to_pdf() for insert/draw calls. Load a matching font file with page.insert_font()

    when the document uses a font beyond base-14. Align the new table''s left edge with the existing

    text margin, use consistent cell padding, draw fills and rules before text, and keep overlay=True

    so the new table is not hidden. Measure every cell string with get_text_length(), wrap deliberately,

    and check insert_textbox''s return value so no text is silently dropped. Verify by rendering and by

    re-extracting the text layer.'
- id: pdf-tblins-03
  answer: "You must move or reflow existing content; overlaying a table on top of text creates an overlapping\ntext layer and is wrong. Options:\n1. Redact the region from the insertion point downward (with graphics=PDF_REDACT_LINE_ART_NONE if\n   you want to keep unrelated vector art, or appropriate line-art removal otherwise), then redraw\n   the displaced paragraphs at lower y positions with their original fonts, sizes, colours, and\n   leading; cascade to later blocks on the page.\n2. Redact and redraw the whole text column or page content area at new positions, placing the table\n   in the gap you create.\n3. Tighten surrounding spacing/font size or make the table more compact so it fits in a smaller\n   gap.\n4. Put the table at the bottom of the page or on a new page, add a new page, and move following\n   content there, with a continuation note if needed.\n5. If you control the source document, regenerate the PDF from source with the table included.\nAlways check for overlaps in the final text layer and render the result."
- id: pdf-imgrep-01
  answer: 'With PyMuPDF: get the xref from page.get_images(full=True) and its placement from

    page.get_image_rects(xref) (or page.get_image_info(xrefs=True)), then call

    doc.replace_image(xref, filename="new.png"). It needs no matching pixel size or colorspace and

    replaces every use of that xref; compare aspect ratios first, because a different shape will be

    stretched or letterboxed.

    Catch: if the xref is shared (same logo on several pages or repeated on one page, or a common

    background image), replace_image changes all occurrences. To change only one occurrence, redact

    that single rect with page.add_redact_annot(rect, fill=(1,1,1)) and

    page.apply_redactions(images=PDF_REDACT_IMAGE_REMOVE, graphics=PDF_REDACT_LINE_ART_NONE), then

    page.insert_image(rect, filename="new.png", keep_proportion=True). Save with garbage=4 to discard

    unused image objects, and verify with get_images() / extract_image() that the old bytes are gone.'
- id: pdf-imgrep-02
  answer: 'Overlaying keeps the old image object in the PDF. The old logo bytes stay embedded and extractable

    via page.get_images() and doc.extract_image(xref), so confidential or outdated artwork leaks,

    file size grows, and the old logo reappears if the overlay is removed, made transparent, or fails

    to cover the exact rect (edge bleed, rounded corners, alpha). Layering order can also put the new

    image under a later fill or annotation, or duplicate image resources.

    Fix: replace the xref with doc.replace_image(xref, filename=...) when the change should apply

    everywhere, or remove the old image with redaction using images=PDF_REDACT_IMAGE_REMOVE and then

    insert the new PNG; save with garbage=4, deflate=True and verify old image bytes are absent.'
- id: pdf-imgrep-03
  answer: 'The logo is not a raster image XObject. Likely causes: vector artwork (paths drawn as curves or

    shapes, visible in page.get_drawings()), an inline image (not listed by get_images; find it with

    page.get_image_info(xrefs=True), where xref is 0), an image inside a Form XObject, pattern, or

    annotation/stamp appearance stream (/AP), or stylized text/glyphs in page.get_text("dict").

    Investigate with page.get_drawings(), page.get_image_info(xrefs=True), page.get_xobjects() plus

    doc.xref_object()/xref_stream(), page.annots() and their /AP streams, page.get_text("rawdict"),

    and a high-DPI render; inspect page.read_contents() if needed.

    To replace, redact the logo''s rect: use graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED (or

    _IF_TOUCHED for partly covered vector paths) and images=PDF_REDACT_IMAGE_REMOVE for inline

    images, then page.insert_image(rect, filename="new.png"). For an annotation appearance stream,

    edit or flatten the annotation instead. Save with garbage=4 and verify the vector/inline source

    is gone from the text/drawing layer.'
- id: pdf-imgins-01
  answer: 'Read the PNG dimensions (pil.Image.open or pymupdf.Pixmap(filename)), compute

    height = 150 * (img_h / img_w) so the aspect ratio is preserved. Get the occupied boxes from

    page.get_text("blocks") / page.get_bboxlog(), page.get_drawings(), and page.get_image_info(), and

    find content_bottom = max(y1) (excluding footer if appropriate). Set right margin r (e.g. 36pt)

    and bottom margin b: x1 = page.rect.x1 - r, x0 = x1 - 150,

    y1 = page.rect.y1 - b (or content_bottom + gap), y0 = y1 - height. Check

    not any(rect.intersects(box) for box in occupied) and that rect is inside page.rect; otherwise

    move it up or reduce width. Insert with

    page.insert_image(rect, filename="signature.png", keep_proportion=True, overlay=True)

    and confirm the returned xref > 0. Re-extract text to confirm no text is covered, and render to

    inspect.'
- id: pdf-imgins-02
  answer: 'Insert the PNG once and reuse its xref on all remaining pages:

    xref = page0.insert_image(rect0, filename="logo.png") then

    for each later page: page.insert_image(rect, xref=xref). PyMuPDF shares one image object across

    all placements, so the file holds only one copy of the image stream.

    If duplicates were already inserted, save with doc.save(out, garbage=4, deflate=True):

    garbage levels 0-3 only compact objects, while level 4 also merges identical image streams even

    though all are referenced. Verify by counting distinct xrefs in page.get_images(full=True) across

    pages and checking the file size.'
- id: pdf-imgins-03
  answer: "Likely causes:\n1. overlay=False, so the image was placed beneath existing content or a filled background box;\n   default is overlay=True, and any later drawn fill with overlay=True covers it.\n2. Wrong rect: off-page coordinates, zero/negative size, x0 > x1 or y0 > y1, or confusing\n   PDF bottom-left coordinates with PyMuPDF's top-left origin.\n3. A later redaction, cleanup, or another insert_image/white box erased or covered it.\n4. Wrong page or wrong doc object, or saving to a different path / not saving the modified doc,\n   or viewing a stale cached render.\n5. Invalid, corrupt, or unsupported image data, or a fully transparent image; check the returned\n   xref (> 0 means success).\nDiagnose by checking the return value, page.get_image_info(xrefs=True) and get_images() for the\nrect, and rendering after forcing overlay=True."
- id: pdf-fonts-01
  answer: 'An embedded subset font (e.g. AAAAAA+Georgia) contains glyphs and encoding only for the

    characters used in the original document. New letters absent from the subset have no glyph or

    ToUnicode/CID mapping, so reusing that font produces missing glyphs, .notdef boxes, wrong

    characters, or fails to encode/insert at all. You cannot add glyphs to a subset font.

    Instead use a full font: embed a complete TTF/OTF (e.g. Georgia.ttf) via

    page.insert_font(fontname="georgia", fontfile="Georgia.ttf") and draw the changed text with it,

    or use a base-14 font like "helv"/"hebo" if the characters are Latin-1. Best practice is to

    redact and redraw the whole affected table or cell with one consistent full font so the edited

    text matches visually. For non-Latin/Unicode characters, base-14 is not enough; embed a full

    Unicode font.'
- id: pdf-fonts-02
  answer: 'PyMuPDF''s base-14 short names: Helvetica regular is "helv", Helvetica-Bold is "hebo"

    (also "heit" oblique, "hebi" bold-oblique; siblings "tiro"/"tibo"/"tiit"/"tibi" for Times and

    "cour"/"cobo"/"coit"/"cobi" for Courier, plus "symb" and "zadb").

    Limitation: base-14 fonts are the 14 standard PDF fonts with fixed Latin/Standard-Encoding

    (WinAnsi) glyph sets. They are not embedded and cover no CJK, Cyrillic, Arabic, Hebrew, most

    Greek, emoji, or many special/typographic symbols. Missing characters render as .notdef or

    nothing; embed a Unicode TTF/OTF with page.insert_font(fontfile=...) for those.'
- id: pdf-fonts-03
  answer: 'Detect: call page.get_text("dict") on the original page and find the spans inside the header

    cell''s bbox. Each span reports "font", "size", "flags", "color" (sRGB int), and "bbox".

    Bold is flags & 16 (bit 4); italic is flags & 2; a font name containing "Bold" or "HeBo" confirms

    weight. page.get_fonts(full=True) and doc.xref_object(xref) can show the font descriptor and

    /FontWeight.

    Match: redact the old cell text, then insert with the same font and fontsize, using the matching

    bold base-14 name ("hebo" for Helvetica-Bold, "tibo" for Times-Bold) or the original full font

    file via page.insert_font(), and color=pymupdf.sRGB_to_pdf(span["color"]). Re-extract the saved

    page''s spans and assert the new span''s font, size, flags, and colour match the other header

    cells.'
- id: pdf-verify-01
  answer: 'Save, close, and reopen the saved file — verify the artifact, not the in-memory doc or script

    exit status. Assert on page.get_text("text") / "dict" / "words" that the old value is absent and

    the new value is present with exact spelling, in the expected bbox/row/column, and with matching

    span font, size, bold flag, and sRGB colour. Check page.find_tables() for row/column counts and

    geometry, verify insert_textbox returned >= 0, and test for overlapping text bboxes.

    Confirm page count, metadata, bookmarks, annotations, and form fields are intact, and that

    untouched pages'' text is unchanged (compare text or a hash).

    Render the edited page to PNG and inspect visually to catch overlays, clipping, broken rules, and

    misaligned fills — but remember a render cannot prove old text is gone, since a white-box overlay

    looks fine. A raw byte grep is unreliable because content streams are compressed.'
- id: pdf-verify-02
  answer: 'No, not really. An incremental save appends a new revision to the same file; earlier revisions,

    old content streams, and deleted objects remain in the bytes. The row can vanish from the current

    view and page.get_text() while its text (and any image data) is still recoverable from the file

    with tools such as qpdf --qdf, strings, or revision-aware parsers. Incremental save is used to

    preserve digital signatures, but it does not sanitize the file.

    To actually remove confidential data, save to a new file with doc.save("clean.pdf",

    garbage=4, deflate=True, clean=True), then replace the original only after verification; note

    that a full rewrite breaks signatures. Verify on the freshly saved file that the old text and old

    object bytes cannot be extracted.'
- id: pdf-verify-03
  answer: 'Work on a copy, never overwrite invoice.pdf directly; keep a backup and write to a new path,

    replacing the original atomically only after verification. Treat the input as untrusted: confirm

    it is a valid PDF, check encryption/needs_pass and handle passwords safely, bound file size, and

    avoid executing embedded JavaScript, launch actions, or shelling out with unsanitized filenames.

    Clarify the exact edit scope. Do not scrub, strip JavaScript, remove attachments, or change

    unrelated pages unless asked; preserve metadata, bookmarks, annotations, form fields, and

    untouched pages'' content. Check doc.is_signed / signature fields and warn that editing breaks

    digital signatures.

    Avoid external upload of confidential invoice data and clean up temp files. Verify the output by

    reopening it: text-layer assertions (old gone, new present), unaffected pages unchanged, page

    count, and a visual render; report exactly what changed. Use garbage=4 full save when removing

    confidential text, not incremental save.'
- id: pdf-verify-04
  answer: 'No exception only means the Python calls were syntactically and API-valid; it says nothing about

    the PDF''s content or appearance. Many PyMuPDF failures are silent: insert_textbox returns a

    negative shortfall and writes nothing when text does not fit; insert_image can place an image

    under a background fill (overlay=False) or at wrong/off-page coordinates; a wrong font or

    encoding can drop characters; wrong redaction graphics flags can delete table rules or leave

    hidden old text; replace_image on a shared xref changes other pages; incremental save leaves

    deleted bytes in the file.

    Validate the saved file by reopening it: assert exact old/new text on the text layer, check span

    styles and bboxes, check page count and untouched pages, ensure no overlaps, inspect a render,

    and confirm structural validity. "done" is not evidence.'
