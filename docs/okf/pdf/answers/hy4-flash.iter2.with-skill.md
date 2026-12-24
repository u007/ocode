- id: pdf-model-01
  answer: 'A PDF has no semantic "table" or "row" object. It holds a stream of low-level

    graphics/text operators: positioned glyph-showing operators (Tj/TJ) using font

    resources, path construction and painting operators (re, m/l, S, f) for rules

    and shading, plus images. Rows and columns are an emergent visual pattern from

    aligned text and lines (or, in a tagged PDF, structure-tree Table/TR/TD tags

    that still only point to positioned content). Implication: you cannot delete a

    "row" as an object. You must locate the band of text and vector art belonging

    to it, remove those operators (e.g. via redaction), then shift/redraw the rules,

    shading and text of the rows below and recompute dependent values such as Total.

    Recognition needs geometric analysis (find_tables / drawings / word bboxes),

    and the edit must be done in the content stream, not on a rendered image.'
- id: pdf-model-02
  answer: 'A white rectangle plus new text is only an overlay. The original glyphs, rules

    and fills remain in the content stream, so text extraction, search, copy/paste,

    screen readers and accessibility tools still see the old value, and extracted

    reading order can expose both old and new strings. Detect that by inspecting

    the saved file''s text layer, not by rendering it. Use real redaction instead:

    page.add_redact_annot(rect) followed by page.apply_redactions(...), which

    physically removes character objects whose bbox overlaps the rect (and, per

    options, covered line art or image pixels). Then re-stamp the replacement text

    using the original span''s font, size, colour (converted with sRGB_to_pdf) and

    baseline.'
- id: pdf-model-03
  answer: 'Content streams are usually FlateDecode-compressed binary objects, so a raw

    byte search for "22.50" fails until the stream is decompressed. Even then, PDF

    text is not plain ASCII: strings may be hex-encoded, use a subset/custom font

    encoding or CID glyph IDs, be split across several Tj/TJ operators or streams,

    and have kerning numbers interleaved in TJ arrays (e.g. [(22) -30 (.50)] TJ).

    Naive byte substitution also changes stream length and breaks /Length and xref

    offsets, needs escaping of literal-string delimiters, changes glyph advance

    widths so following text misaligns, and can reference glyphs missing from the

    embedded font. Edit via a PDF object/content-stream parser (pikepdf''s

    parse_content_stream, rewriting operands and re-compressing) or use PyMuPDF

    redaction plus re-stamping, so the file is re-serialized consistently.'
- id: pdf-model-04
  answer: 'PyMuPDF coordinates are top-left origin, y increasing downward, in points

    (1/72 in), matching page.get_text("words"). Raw PDF user space has bottom-left

    origin, y increasing upward: for an unrotated page with MediaBox (0,0,w,h),

    x_pdf = x_pymu, y_pdf = h - y_pymu. With /Rotate (90/180/270), PyMuPDF reports

    coordinates in the rotated visual space; page.rect is the rotated display rect,

    and page.rotation_matrix / page.derotation_matrix convert between unrotated and

    rotated spaces. A non-zero-origin CropBox defines the visible page: PyMuPDF''s

    origin corresponds to the CropBox lower-left, so subtract the CropBox offset

    (and MediaBox origin) before converting to raw PDF coordinates. Draw using

    PyMuPDF coordinates throughout, and transform explicitly only when editing raw

    content streams.'
- id: pdf-locate-01
  answer: 'Use PyMuPDF''s table finder: finder = page.find_tables(); tables = finder.tables.

    Each Table has .bbox, .row_count, .col_count, .rows, .cols, .extract(). For

    geometry, iterate table.rows[i].bbox for the row box and table.rows[i].cells

    for that row''s cell rectangles; table.cols[j].bbox gives column boundaries.

    Important: the flat table.cells list is ordered column by column (all cells of

    column 0 top-to-bottom, then column 1, ...), so indexing it as r*ncols + c

    selects the wrong cell. For simple ruled tables, page.get_drawings() plus word

    bboxes from get_text("words") can also reconstruct row/cell boundaries from

    horizontal and vertical line segments.'
- id: pdf-locate-02
  answer: 'search_for("Widget C") returns only the bbox of the matched characters, not the

    whole row: it excludes the other cells'' values, the row''s full width, its

    horizontal rules and background shading. Redacting that small rect would leave

    orphaned numbers, rules and fills behind. Instead, locate the table with

    find_tables(), find the row index whose cells contain "Widget C" (check text

    with page.get_textbox(cell_rect) or words intersecting each of

    table.rows[i].cells), then use table.rows[i].bbox as the row region — expanded

    slightly to cover full rule widths/shading if needed — and

    table.rows[i].cells for individual cell rectangles.'
- id: pdf-locate-03
  answer: 'Use page.get_text("dict") (or "rawdict" for per-character detail). It yields

    blocks -> lines -> spans; each span dict provides "font", "size", "color" (an

    sRGB int such as 0x000000), "text", "bbox", "flags", and "origin" — the

    baseline start point of the span''s first character in PyMuPDF top-left

    coordinates. The enclosing line also has "dir"/"wmode" for text direction.

    When re-stamping, pass color=pymupdf.sRGB_to_pdf(span["color"]) (0-1 floats),

    never sRGB_to_rgb (0-255 ints, rejected by insert_text/insert_textbox).'
- id: pdf-locate-04
  answer: 'From page.find_tables(): table.cols[j].bbox gives each column''s x0/x1

    boundaries, and table.rows[i].cells gives the exact per-cell rectangles. For

    the current right-aligned endpoints, inspect the existing spans in

    get_text("dict") for that column and take their bbox x1 (or origin plus

    get_text_length). To place a new right-aligned value, compute

    x = cell.x1 - right_padding - pymupdf.get_text_length(text, fontname=font,

    fontsize=size), or call insert_textbox(cell_rect, ...,

    align=pymupdf.TEXT_ALIGN_RIGHT) with a small interior inset. Always measure

    the widest string of every column against the available width.'
- id: pdf-rowdel-01
  answer: '1. page.find_tables(), find the row by its cell text, and record row.bbox,

    row.cells, row height, and span styles (font, size, sRGB colour, origin) of

    the rows below. 2. Redact the whole row band with page.add_redact_annot(rect)

    and page.apply_redactions(), using the default

    graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED so text and wholly covered

    shading/rules are removed; if partly covered rules remain, erase/redraw them

    deliberately. 3. Shift the rows below up by the deleted row''s height: redact

    their old band and re-stamp their text at the shifted baselines with original

    styles, or copy the lower region shifted up as vector content via

    show_pdf_page(clip=..., keep_proportion=False) after clearing the original.

    4. Redraw the table grid (horizontal rules at new y positions, vertical column

    rules, row shading/header fill). 5. Recompute and re-stamp Total and any other

    derived values. 6. Verify on the extracted text that the old row is gone, new

    values present, other pages unchanged; save with garbage collection.'
- id: pdf-rowdel-02
  answer: 'Defaults of page.apply_redactions(): images=PDF_REDACT_IMAGE_PIXELS (only the

    covered pixels of images are blanked out; the image object stays),

    graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED (only vector paths lying wholly

    inside the redaction rect are removed; paths partly intersecting it survive),

    and text overlapping the rect is removed. This matters for tables: redacting a

    row/cell deletes its characters and any fill or rule segment fully inside the

    rect, but horizontal rules shared with neighbouring rows and vertical column

    rules that extend beyond the rect remain intact, and images are not wholly

    removed. So you must often redraw or separately clear the surviving rules and

    shading. Conversely, for a pure text edit inside a cell, pass

    graphics=PDF_REDACT_LINE_ART_NONE and images=PDF_REDACT_IMAGE_NONE to keep the

    grid and fills; REMOVE_IF_TOUCHED (2) is opt-in if you want to delete any

    touched line art.'
- id: pdf-rowdel-03
  answer: 'Yes. page.show_pdf_page(target_rect, doc, pno, clip=source_rect,

    keep_proportion=False) places a clipped region of a PDF page as vector content

    (Form XObject) into another rect, so you can copy the band below the deleted

    row and place it higher by exactly the row height, preserving appearance and

    extractable text without rasterizing. First remove/redact the original lower

    content to avoid duplicating it, and use a separate document instance (e.g.

    reopen from bytes) as the source if self-referencing the same document causes

    problems. Avoid get_pixmap + insert_image, which rasterizes and destroys the

    text layer. Alternatively, copy and transform the relevant content-stream

    operators with a cm matrix using pikepdf.'
- id: pdf-rowdel-04
  answer: 'Beyond the row itself: recompute subtotal, discount, tax/VAT, shipping and

    grand total / amount due; update running or carried-forward/brought-forward

    subtotals on multi-page invoices; update line-item numbering, item counts and

    any quantity/amount summaries elsewhere in the document; update "Page X of Y",

    continuation headers/footers, and "continued" notes if reflow changes page

    count; remove or revise cross-references to the deleted item in notes, PO or

    contract references; check form fields or embedded/attached data carrying the

    same values; and warn that editing invalidates any digital signature or

    certified PDF status.'
- id: pdf-cell-01
  answer: '1. Locate the cell via find_tables() (table.rows[r].cells[c]) and read the

    original span''s font, size, colour and baseline origin from get_text("dict").

    2. Redact only the old text''s area (span bbox plus a small margin, inset from

    cell borders) with page.add_redact_annot and page.apply_redactions(

    graphics=PDF_REDACT_LINE_ART_NONE, images=PDF_REDACT_IMAGE_NONE) so grid lines

    and shading survive; confirm the old string is absent from extracted text.

    3. Compute the right-aligned x = cell.x1 - padding -

    fitz.get_text_length("54.00", fontname=font, fontsize=size), and use the

    original baseline y (span "origin"[1]). 4. Re-stamp with page.insert_text(

    (x, y), "54.00", fontname=font, fontsize=size,

    color=pymupdf.sRGB_to_pdf(span["color"])), or use insert_textbox with

    align=TEXT_ALIGN_RIGHT and check its return is non-negative. 5. Save with

    garbage collection and verify the text layer shows only the new value, with

    other pages and metadata unchanged.'
- id: pdf-cell-02
  answer: 'Because redaction deletes every character whose bbox overlaps the rectangle,

    the rect must fully cover the old text''s bounding box (plus ~1-2 pt margin for

    antialiasing/descenders) or fragments and stray characters survive. But in a

    tight table, an oversized rect reaches neighbouring cells'' text and, with the

    default graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED (or especially

    REMOVE_IF_TOUCHED), can also remove rules and shading. Size the rect to the

    target text or the cell interior inset from borders, check it does not

    intersect adjacent spans/drawings, and pass

    graphics=PDF_REDACT_LINE_ART_NONE, images=PDF_REDACT_IMAGE_NONE when the grid

    and fills must be kept.'
- id: pdf-cell-03
  answer: 'insert_textbox is all-or-nothing: if the text will not fit in the given rect at

    that font/size, it writes nothing at all and returns a negative number equal to

    the height shortfall (not simply -1), so always check rc < 0. Options: reduce

    the font size; allow wrapping and grow the row height (then move subsequent

    content/rules down); widen the column and relayout/redraw the whole table; use

    insert_htmlbox with scaling; or shorten the text. Re-measure with

    get_text_length and re-insert until the return value is non-negative, then

    verify the text actually appears in the saved file.'
- id: pdf-cell-04
  answer: 'point is the origin of the first character''s baseline (left end of the

    baseline), in PyMuPDF''s top-left coordinate system — not the top-left corner of

    the text bbox. Passing the bbox top-left raises the text by roughly the font

    ascent (cap height), so it sits too high in the cell or collides with the row

    above. Use the span''s "origin" from get_text("dict") for an exact match, or

    derive y ≈ bbox.y0 + ascent (from font metrics, about 0.8-0.9 * fontsize),

    and set x separately for horizontal alignment (e.g. right-align using

    get_text_length).'
- id: pdf-relayout-01
  answer: 'Adding a row above Total pushes Total and everything below it down by the new

    row''s height. You must: insert the new horizontal rule(s) and extend/shift the

    vertical rules and shaded fills; move the Total row down, redraw its background

    and rules, and recompute and re-stamp its values; re-stamp all rows below the

    insertion point at shifted baselines with original fonts, sizes and colours

    (sRGB_to_pdf); shift any following content (notes, totals box, signature block,

    footer) down to avoid overlap, possibly moving it to a new page with a repeated

    table header; and update page numbering/carried-forward totals. Achieve the

    shift by redacting the affected band and re-stamping, or by copying the lower

    region with show_pdf_page(clip=..., keep_proportion=False) after clearing the

    original, then verifying no stale text remains.'
- id: pdf-relayout-02
  answer: 'Keep the total table width, page size and margins unchanged. Choose new widths

    for all columns (taking width from existing ones), then measure the widest

    string in EVERY column with get_text_length at the chosen font/size against

    its new width, shrinking font or wrapping deliberately where needed. Redact the

    entire old table (text plus rules and fills), then redraw header fill, row

    shading, horizontal and vertical rules and all text at the new x positions,

    with right-aligned values anchored to the new cell right edges. The common

    mistake is to append the new column outside the existing table — extending past

    the right margin or off the page — or to stamp only the new column and its lines

    over the old table, leaving overlapping text, broken rules and clipped values.

    Assuming equal column widths without checking content is another pitfall.'
- id: pdf-relayout-03
  answer: 'Acceptable only when the PDF is simple, reflowable text-and-tables content, exact visual fidelity is not required, and the source was itself generated from a word processor. Example: a plain internal report you can regenerate and then re-verify page by page.

    Risks: round-trip converters misdetect tables (merged cells, borders, column widths, row heights), reflow text and page breaks, change page count, substitute or lose embedded fonts, drop vector rules, fills, headers, footers, links, bookmarks, annotations, form fields, metadata, attachments and signatures. Text extraction can garble ligatures, hyphens, Unicode or reading order. Images may be downsampled or dropped, and untouched pages often change. For invoices, forms, signed or fixed-layout documents, prefer direct in-place PDF editing so only the target table changes. Always compare extracted text and renders of every page after a round trip.'
- id: pdf-relayout-04
  answer: 'Build an occupancy map of the page: union the bboxes from page.get_bboxlog() (text, drawings, images), page.get_text("blocks"), page.get_drawings(), page.get_images(full=True) with page.get_image_rects(xref), page.find_tables(), plus annotations and widgets. Respect page.rect (MediaBox/CropBox and rotation) and margins, excluding headers or footers as needed.

    Compute the candidate rect, or the required table height from fitz.get_text_length at the chosen font size and wrapping. Test candidate.intersects(bbox) against every occupied rect, inflating occupied rects by a small gutter. Any intersection means conflict. To find free bands, subtract occupied rects from the page rect and pick the largest empty area. Confirm with a render, but remember a render cannot reveal hidden overlays; rely on geometric and text-layer assertions.'
- id: pdf-tblins-01
  answer: 'Way 1, draw primitives with PyMuPDF: pick a free rect, divide it into columns and rows (header + 2), fill the header with page.draw_rect(..., color=..., fill=...), draw horizontal and vertical rules with page.draw_line() or a Shape, then write each cell with page.insert_textbox(cell_rect, text, fontname="helv", fontsize=9, color=pymupdf.sRGB_to_pdf(span_color)), checking the return is >= 0.

    Way 2, typeset HTML/CSS: build a <table> with border and padding CSS and call page.insert_htmlbox(rect, html), or use pymupdf.Story. Alternatively generate the small table as a one-page PDF with ReportLab and stamp it via page.show_pdf_page(rect, table_doc, 0). In both cases check the target rect against existing content first and verify the saved file''s text layer.'
- id: pdf-tblins-02
  answer: 'Sample the existing page instead of guessing: page.get_text("dict") gives span font names, sizes, flags and sRGB colors (convert with pymupdf.sRGB_to_pdf); page.get_drawings() gives rule widths, stroke colors and header fills; page.find_tables() gives existing column widths, padding and row heights. Match those fonts, sizes, alignment, padding, rule thickness and shading.

    Draw in z-order: background fills first, then rules, then text, so a later filled rect never covers earlier text. Keep coordinates inside page margins and consistent with the existing grid. Measure every string with fitz.get_text_length() and require insert_textbox to return >= 0; otherwise shrink the font, wrap, or widen the cell. Check intersections with get_bboxlog() and verify the reopened file by text extraction and a render.'
- id: pdf-tblins-03
  answer: 'You cannot place a table in zero space without moving or replacing something. Options:

    1. Reflow the region: redact the following paragraph(s) and re-insert them lower down with their original span styles, making room for the table between the two paragraphs; cascade further content or add a page if needed.

    2. Rebuild the whole page flow with insert_htmlbox/Story or by regenerating from source, accepting some fidelity loss.

    3. Split the table: put what fits at the bottom of page 1 and continue on a new page with a repeated header.

    4. Insert a new page between the paragraphs and place the table there.

    5. Shrink the table''s needs: smaller font, tighter padding, wider columns or less margin, or shorter text.

    If exact placement and untouched surrounding content are both mandatory, report the conflict rather than overlapping.'
- id: pdf-imgrep-01
  answer: 'Find the xref with page.get_images(full=True) and its placement with page.get_image_rects(xref) or page.get_image_info(xrefs=True). For a single-use image, call page.replace_image(xref, filename="new.png"): it swaps the image stream in place, needs no matching pixel size or colorspace, and keeps the existing rect and transform.

    If you must change the rect, or replace only one of several occurrences, redact the old logo rect (page.add_redact_annot(rect) then page.apply_redactions(images=PDF_REDACT_IMAGE_REMOVE)) and use page.insert_image(new_rect, filename="new.png").

    Catch: an xref is document-wide, so replace_image changes every page and every occurrence that shares it. If the logo appears in other page headers, either accept the global change or redact just this occurrence and insert a new image with a fresh xref. Also compare aspect ratios: replace_image stretches to the existing rect. Check for an SMask on the old xref, and save with garbage=4, deflate=True to purge the old stream. Verify with get_images()/get_image_info() and a reopened-file render.'
- id: pdf-imgrep-02
  answer: 'The old image stream is still embedded underneath the overlay. The PDF is larger, page.get_images() and doc.extract_image(xref) still expose the old logo, and anyone can recover it by removing the overlay, extracting images, or editing the content stream. Overlays also leave hidden text or annotations intact and can cause rendering artifacts with transparency or later layer edits.

    Remove or replace the actual object: page.replace_image(xref, ...) if the xref is exclusive, or redact the logo''s rect with images=PDF_REDACT_IMAGE_REMOVE and insert the new image, then save with garbage=4, deflate=True. Verify the old xref or pixels are gone in the reopened file.'
- id: pdf-imgrep-03
  answer: 'get_images() lists only raster image XObjects directly referenced by the page. A visible logo can instead be vector paths (page.get_drawings()), text or a Type3/symbol font (page.get_text("dict")/"rawdict"), an inline image (BI ... ID ... EI in page.read_contents()), an image or drawing inside a Form XObject (page.get_xobjects() and Do operators), a pattern or shading, an annotation appearance stream (page.annots()), or an image on another XObject layer.

    Locate it with page.get_bboxlog().get_image_info(xrefs=True) and content-stream inspection. Then replace: for a raster or inline image, redact its rect with images=PDF_REDACT_IMAGE_REMOVE and page.insert_image(rect, filename=...); for vector art, redact with graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED or _IF_TOUCHED (choose carefully so nearby rules survive) and insert the PNG; for an annotation, edit or delete its appearance; for a Form XObject, edit the form stream or cover its rect. Save with garbage=4 and verify the old drawing or image is gone.'
- id: pdf-imgins-01
  answer: 'Read pixel dimensions with pymupdf.Pixmap("sig.png") (or PIL): w, h. For width W=150, height H=150*h/w. Take r = page.rect (rotation-aware, top-left origin); pick margin m (for example 24pt) and candidate rect = pymupdf.Rect(r.x1-m-W, r.y1-m-H, r.x1-m, r.y1-m), bottom-right, adjusted for any footer.

    Collect occupied rects from page.get_bboxlog() or get_text("blocks"), drawings, images and annotations; test rect.intersects(b) with a small gutter. If it overlaps, move the rect upward or shrink W until clear and still inside r; if no clear spot exists, ask to reflow or add space.

    Insert with page.insert_image(rect, filename="sig.png", keep_proportion=True, overlay=True), save, reopen and verify via get_image_info() and a render that no text was covered.'
- id: pdf-imgins-02
  answer: 'Create the image XObject once and reuse its xref: xref = page0.insert_image(rect0, filename="logo.png"), then for each of the other 199 pages call page.insert_image(rect, xref=xref). Each page gets its own placement command referencing the same shared image stream, so the PNG is stored once. Never pass filename= 200 times.

    If duplicates already exist, save with garbage=4, deflate=True; garbage=4 merges identical image streams even when referenced, while levels 0-3 keep the copies. Verify with the image xref count and file size.'
- id: pdf-imgins-03
  answer: 'Likely causes:

    1. Z-order: overlay=False, or drawing a filled rectangle after the insert, paints the image under an existing opaque background. Use overlay=True and insert after fills.

    2. Wrong rect: off-page, zero or negative dimensions, CropBox/MediaBox or page rotation confusion, or wrong page index.

    3. Transparency or format: PNG with zero alpha or an SMask, corrupt or unsupported file, or keep_proportion=True squeezing the image into a thin rect; insert_image may have returned a negative error code that was ignored.

    4. A later destructive step: apply_redactions() over that rect with images=PDF_REDACT_IMAGE_PIXELS or _REMOVE, a white or stamped overlay, or clipping paths in the content stream.

    5. Not saved, saved to another path, or incremental save leaving the intended revision out.

    Diagnose via page.get_image_info(xrefs=True), page.get_images(), page.get_bboxlog(), and reopen-and-render the saved file.'
- id: pdf-fonts-01
  answer: 'A subset font embeds only the glyphs used in the original PDF, plus matching /Widths, /Encoding and /ToUnicode maps. Characters absent from that subset have no glyph, so they render as .notdef boxes, blanks or wrong glyphs, and their Unicode mapping is missing. Subset names like AAAAAA+Georgia are also often not usable as a font resource for new text.

    Fix: embed a full font containing the needed letters with page.insert_font(fontname="GeorgiaFull", fontfile="Georgia.ttf") or by passing fontfile= to insert_textbox, then re-typeset the cell, row or whole table with it so weights and metrics stay uniform. Use the real full Georgia file if exact appearance matters, checking the embedding license; otherwise choose a close full font. Verify by rendering and by get_text("dict") to confirm glyphs and ToUnicode extraction.'
- id: pdf-fonts-02
  answer: '"helv" is Helvetica regular; "hebo" is Helvetica-Bold (oblique: "heit", bold-oblique: "hebi"). Base-14 fonts are not embedded and use standard Latin/WinAnsi encodings; Symbol and ZapfDingbats use their own special encodings.

    Base-14 fonts lack glyphs for Cyrillic, Greek, Arabic, Hebrew, CJK, Devanagari, emoji and many special symbols. Such characters become .notdef boxes, substitutions or wrong glyphs, and viewers may substitute the font entirely. For any non-Latin or special character, embed a full TTF/OTF via fontfile= or fontbuffer=.'
- id: pdf-fonts-03
  answer: 'Read the original span from page.get_text("dict"): span["font"], span["size"], span["flags"] (bit 4 = 16 means bold; bit 1 = 2 italic), span["color"] (convert with pymupdf.sRGB_to_pdf), span["bbox"] and span["origin"]. Also check page.get_fonts() to see the font resource/xref and whether it is a bold face.

    Use the exact bold face: if the original embedded font is a full bold font, reference that fontfile/xref; otherwise insert the full bold font (for example base-14 "hebo" for Helvetica-Bold, or a TTF with "Bold" in the name) instead of defaulting to "helv". Keep fontsize=span["size"], align with span["origin"]/bbox and cell padding, and check get_text_length and insert_textbox return >= 0. Re-extract the new span and compare font, flags and size; render to confirm.'
- id: pdf-verify-01
  answer: 'Save to a new path, close, and reopen the saved file; never judge the in-memory doc. Check the text layer and table structure with page.get_text("text")/"dict" and page.find_tables(): assert the old value is absent, the new value present, row/column counts and cell contents correct, and span font/size/color match.

    Check geometry: insert_textbox returned >= 0, new text bboxes lie inside their cells, and page.get_bboxlog() shows no unintended overlap. Check safety: page count unchanged, other pages'' extracted text identical to the original, metadata/TOC/links/form fields preserved as required, and no old confidential string left in decompressed streams or incremental revisions (a raw byte search of compressed streams proves nothing).

    Render the page and visually inspect rules, fills and alignment, ideally diffing against the original render. Note that editing breaks signatures.'
- id: pdf-verify-02
  answer: 'No. An incremental save appends a new PDF revision; the earlier revision with the original unredacted row remains in the file. Anyone can strip the appended update (truncate at the earlier %%EOF, or use qpdf/mutool to remove the revision) and recover the secret. apply_redactions() only changes the current page content stream, not past revisions.

    Save to a fresh file with incremental=False, garbage=4, deflate=True (optionally clean=True), then replace the original atomically. Verify by reopening, checking get_text(), and inspecting decompressed streams of the whole file or a qpdf-normalized copy for the old string; raw byte grep of compressed streams is not conclusive.'
- id: pdf-verify-03
  answer: 'Work on a copy; keep the original untouched and back it up, write to a new filename, and only replace on approval. Validate first: confirm a valid PDF and handle needs_pass/permissions, note page count, and check for digital signatures, form fields, annotations, links, bookmarks, metadata, attachments and JavaScript. Warn the user that editing invalidates signatures and may affect accounting or legal records; do not strip JavaScript, attachments, metadata or untouched-page content unless explicitly asked.

    Protect confidentiality: avoid printing or logging sensitive values, use secure temp files, remove intermediate unredacted copies, and for redactions do a full save with garbage=4 so old data is purged. Use safe paths, close documents properly, write atomically (temp file plus os.replace), verify the saved file (text assertions, page count, other pages unchanged, render check), and keep everything local.'
- id: pdf-verify-04
  answer: 'Because "done" only means no Python exception was raised. PyMuPDF reports many failures as return values instead of exceptions: insert_textbox returns a negative height shortfall and writes nothing, insert_image may return a negative error code, and a misplaced redaction annot can silently remove nothing. A render can look right for a white-box overlay while the old text still lives in the content stream or an earlier incremental revision. Saving can go to the wrong path, omit save, or leave old data via incremental=True. Untouched pages, page count, fonts, metadata, links, bookmarks, form fields and signatures can change unnoticed; raw byte search cannot see compressed streams.

    Require explicit assertions on the reopened file: text and table content, bbox containment and overlaps, page count and other-page text equality, decompressed-stream checks, and a visual render diff.'
