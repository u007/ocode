- id: pdf-model-01
  answer: |-
    A PDF has no table, row, or cell objects. A page holds a content stream: graphics operators that draw glyphs at absolute coordinates (BT/Tf/Td/Tj), vector paths for rules (re/m/l/S/f), and fills or images for shading. "Row 3" is only a band of y coordinates where certain drawing commands happen to fall.
    Implication: every edit is geometric, not structural. You must find that row's y-range and all content inside it, remove it (via redaction or content-stream rewriting), then reconstruct affected rules/shading and reposition or redraw everything below, and recompute derived values such as the Total. Often the cleanest path is to extract the table data and rebuild the table or page from scratch.
- id: pdf-model-02
  answer: |-
    An opaque white rectangle plus new text only hides the old content visually. The original text operators stay in the content stream, so the old string is still returned by text extraction, search, copy/paste, and accessibility tools, and reappears if the overlay is removed or edited; annotations, metadata, and link targets may also still leak it. That is occlusion, not an edit.
    Use real removal: PyMuPDF's add_redact_annot() + apply_redactions(), which actually deletes the underlying text, paths, and image pixels, or rewrite the content stream / rebuild the page from structured data, then save with garbage collection so stale objects are purged.
- id: pdf-model-03
  answer: |-
    Several things go wrong with raw byte search-and-replace:
    - Streams are usually FlateDecode-compressed, so raw PDF bytes miss them; you must decode and re-encode stream data.
    - Text is encoded, not ASCII: hex strings <...>, escape sequences, UTF-16BE with BOM for Unicode, or CID/glyph IDs under a subset font with a custom ToUnicode CMap. The bytes for "22.50" may not appear literally at all.
    - A number can be split across several Tj/TJ operators with kerning arrays, or drawn as separate spans in different fonts.
    - Changing string length can break hex-string parity, TJ array syntax, or xref/object-stream offsets and corrupt the page. The text may also live in a Form XObject rather than the page stream.
    Use PyMuPDF redaction plus insert_text(), or parse and edit operators properly (e.g. pikepdf.parse_content_stream with correct encoding), or rebuild the page.
- id: pdf-model-04
  answer: |-
    PyMuPDF uses a normalized display coordinate system: origin at the top-left of the visible page, y increasing downward, in points, already accounting for /Rotate and /CropBox. Raw PDF content-stream coordinates use the bottom-left of the MediaBox with y increasing upward.
    For an unrotated page with CropBox == MediaBox (llx=lly=0): x_pdf = x_pymu, y_pdf = H - y_pymu, so Rect(x0,y0,x1,y1) maps to (x0, H-y1, x1, H-y0).
    With an offset CropBox you must add the CropBox's llx/lly offsets (see page.cropbox / cropbox_position) before the y conversion; with /Rotate 90 or 270 the axes swap and flip, handled by page.rotation_matrix and page.derotation_matrix.
    In practice, keep all drawing in PyMuPDF coordinate space and only convert when writing raw content streams.
- id: pdf-locate-01
  answer: |-
    Use PyMuPDF's table finder: finder = page.find_tables() (optionally with strategy="lines" or "text"). Each table in finder.tables has .bbox, .row_count, .col_count, and .cells — a flat row-major list of Rects for every cell; table.extract() returns cell text so you can map values to bboxes. The union of a row's cell rects (from leftmost x0 to rightmost x1 over that row's y0..y1) gives the row bbox.
    For ruled tables, page.get_drawings() exposes the actual rule paths, so grid lines and row bands can be derived directly; for sparse tables cluster word bboxes from page.get_text("words") by y and x, or tune find_tables() parameters (tolerance, snap, clip).
- id: pdf-locate-02
  answer: |-
    page.search_for("Widget C") returns only the bbox of the matched glyphs in one cell. It omits the other columns of that row, cell padding, the row's full height (and any wrapped second line), rules, and shading, and it cannot disambiguate repeated matches by row/column.
    Instead, locate the table grid first with page.find_tables() (or get_drawings()), find the cell or row rect containing the search hit, and take the entire row bbox — the union of all cell rects in that row, extended to the bounding rules. Use search_for() only to identify which row index to remove.
- id: pdf-locate-03
  answer: |-
    Use page.get_text("dict") (or "rawdict" for character-level detail). It returns blocks → lines → spans; each span has "font" (font name), "size", "color" (sRGB integer, convert with fitz.sRGB_to_rgb() or fitz.Color()), "flags" (bold/italic/serif/mono), "bbox", "origin" (start point on the text baseline), "ascender", and "descender"; line["dir"] gives the writing direction. page.get_text("words") gives word bboxes plus block/line/word indices for cross-referencing.
    To reproduce the style with insert_text(), pass span["origin"] as the point, fontsize=span["size"], color=converted color, and a matching fontname (base-14 alias like "helv" or "tiro", or an embedded font loaded via insert_font after checking page.get_fonts()).
- id: pdf-locate-04
  answer: |-
    Column boundaries come from page.find_tables(): table.cells gives each cell's x0/x1 for every row. For ruled tables, page.get_drawings() gives the exact x-coordinates of the vertical rule segments; word x distributions from page.get_text("words") help infer boundaries in text-only tables.
    The x where right-aligned numbers end is the common bbox.x1 of the existing numeric spans in that column (typically cell.x1 minus a small right padding), read from get_text("dict") or get_text("words"). To place a new right-aligned value, compute width = fitz.get_text_length(new_text, fontname, fontsize) and set x = right_edge - width, keeping the baseline y from span["origin"].
- id: pdf-rowdel-01
  answer: |-
    1. Find the table with page.find_tables(); record the target row rect, row height, all cell rects, and the rule/shading geometry from page.get_drawings().
    2. Snapshot the original page (e.g. insert it into a temporary document) so it can serve as an image source.
    3. Remove the target row's text, shading, and its divider rules: add a redaction annot over the row band and call page.apply_redactions(), protecting any rules you want to keep with graphics=PDF_REDACT_LINE_ART_NONE and redrawing them; explicitly erase the extra horizontal rule at the bottom of the deleted row.
    4. Move every row below (and content below the table) up by one row height: redact their old bands on the working page and blit the saved source bands one row higher with page.show_pdf_page(dest_rect, src_doc, src_pno, clip=src_rect) at identical size, or re-insert extracted text spans with their saved font/size/color/baselines.
    5. Redraw the table rules and any striped shading at the new positions, including the new bottom border.
    6. Recompute and update the Total and related fields, redacting the old total text and inserting the new value at the updated right-aligned baseline.
    7. Save with garbage=4, deflate=True, and verify via get_text() and a rendered image that no old text or stray rules remain.
- id: pdf-rowdel-02
  answer: |-
    By default apply_redactions() uses images=PDF_REDACT_IMAGE_PIXELS (2), which blanks out only the overlapping image pixels rather than removing whole images, and graphics=PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED (1), which removes any vector path or line art that the redaction rect touches even partially; text=PDF_REDACT_TEXT_REMOVE (0) removes characters whose bbox overlaps the rect (exact constant names may vary by PyMuPDF version).
    This matters because a redaction rect covering a table row or cell usually touches the horizontal and vertical rules and any shaded fill or background image of that row, so those borders and shading disappear along with the text, leaving gaps in the grid. Set graphics=PDF_REDACT_LINE_ART_NONE (0) and, if you need to preserve a background, images=PDF_REDACT_IMAGE_NONE, then redraw the affected rules/fill yourself; do not disable image redaction if the image itself contains sensitive data.
- id: pdf-rowdel-03
  answer: |-
    Yes — blit the saved region as a Form XObject with page.show_pdf_page(). First snapshot the original page (copy the document or insert the original page into a temporary doc), then on the working page redact the deleted row's band and the old location of the region to be moved, and call:
    page.show_pdf_page(Rect(x0, y0 - h, x1, y1 - h), src_doc, src_pno, clip=Rect(x0, y0, x1, y1))
    where h is the deleted row's height and the clip is the band below the deleted row. Because the destination rect has the same dimensions as the clip, content is copied 1:1, preserving fonts, vector rules, and images exactly. The same technique shifts content below the table up. Alternatively, wrap the relevant operators in q ... 1 0 0 1 0 -h cm ... Q via pikepdf.
- id: pdf-rowdel-04
  answer: |-
    - Recompute dependent figures: subtotal, discount, tax/VAT, shipping, grand total, amount due, running balances, and any derived percentages or summary statistics.
    - Renumber line items if numbered, and update quantity/count statements.
    - Update prose that mentions totals, headers/footers such as "Page X of Y", captions, and notes or dates tied to the removed row.
    - Reposition or reflow content below the table, possibly pulling content from the next page, and redraw the table's rules and shading.
    - Update annotations, links, bookmarks, attachments, and XMP/document metadata that reference the deleted item.
    - Confirm the deleted row's characters are truly removed from the content stream (redaction plus garbage collection), not merely covered.
- id: pdf-cell-01
  answer: |-
    1. Locate the cell via page.find_tables() and find the old value's span via page.get_text("dict"): record font, size, color, flags, bbox, baseline origin, and right edge x1.
    2. Compute placement: right_edge = old span bbox.x1 (or cell.x1 - padding); width = fitz.get_text_length("54.00", fontname, fontsize); x = right_edge - width; y = span["origin"].y.
    3. Redact only the old text: page.add_redact_annot(old_bbox with ~0.5 pt padding, fill=cell background color) then page.apply_redactions(graphics=fitz.PDF_REDACT_LINE_ART_NONE, images=fitz.PDF_REDACT_IMAGE_NONE) so borders and shading survive; redraw the cell background/rules if needed.
    4. Insert with page.insert_text((x, y), "54.00", fontname=..., fontsize=..., color=...) using a font matching the original (base-14 alias such as "helv", or an embedded font via insert_font).
    5. Save with garbage=4, deflate=True, and verify that get_text() has "54.00" and no "22.50", and that the rendered cell looks native and aligned.
- id: pdf-cell-02
  answer: |-
    apply_redactions() removes any character whose bbox overlaps the redaction rect, so size the rect tightly around the old cell text with only a small padding (~0.5–1 pt). Keep it inside the cell borders and clear of neighbouring cells' glyph bboxes.
    Too large a rect deletes characters from adjacent cells or rows and, under the default graphics=PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED, also deletes any table rule or shaded path it touches; too small leaves glyph fragments behind. In tight tables, ascender/descender boxes can overlap adjacent row bands, so inspect the actual span/word bboxes, consider graphics=PDF_REDACT_LINE_ART_NONE and images=PDF_REDACT_IMAGE_NONE to protect the grid and background, and redraw any affected rules or fill explicitly.
- id: pdf-cell-03
  answer: |-
    insert_textbox() does not auto-shrink the font or expand the box: when the text does not fit it drops the overflow and returns -1 (when all text fits it returns the remaining space as a positive number), so the cell can be silently truncated.
    Options: reduce fontsize or use a narrower/condensed font until fitz.get_text_length() fits the column width; wrap onto multiple lines with a taller row (requires relayout); widen the column, which requires regenerating the whole table (rules and all other cells' text); or shorten/abbreviate the text. Always check the return value and verify the rendered output.
- id: pdf-cell-04
  answer: |-
    point is the baseline starting point of the first glyph, not the top-left of the text bbox. Passing the old word's (bbox.x0, bbox.y0) places the text too high by roughly one ascender (fontsize * ascender), so it can collide with the row above or the top rule, and at the left edge instead of the intended right-aligned x.
    Use span["origin"] from page.get_text("dict") as the baseline (or y = bbox.y1 - descender * fontsize), and for right alignment set x = right_edge - fitz.get_text_length(text, fontname, fontsize).
- id: pdf-relayout-01
  answer: |-
    A PDF has no table reflow, so the geometry must be rebuilt: the Total row and everything below it (remaining rules, shading, paragraphs, signatures, footers) must move down by one row height to open a band for the new row. Then draw the new row's cells, borders, and shading in that band and move the table's bottom rule to the new bottom.
    The Total's numbers and baselines move with the row and must be recomputed and re-placed (including dependent tax/grand total and right-alignment). If the shift overflows the page, reflow onto following pages and update page numbers. A clean implementation snapshots the page, redacts from the insertion point down, shifts the saved region down with show_pdf_page(), redraws the grid and shading, and inserts the new row plus updated Total text.
- id: pdf-relayout-02
  answer: |-
    The table already uses all available width, so there is no space to insert a column — the layout has to change: reduce margins or switch to landscape, narrow and re-typeset all existing columns (with wrapping in every affected cell), split the table or move the new data to a separate table/appendix, or merge existing columns.
    The common mistake is squeezing the new column into the existing width by overlaying text on the adjacent column or shrinking only one cell without re-laying out all cells and rules, which produces overlapping or clipped text and broken borders. Because PDFs store fixed-position drawing commands with no table object, adding a column means regenerating the entire table from its underlying data.
- id: pdf-relayout-03
  answer: |-
    Acceptable only when the PDF is born-digital, its content is simple text and tables, exact visual fidelity does not matter, and you verify the result. Best practice is to edit the original source (DOCX, HTML, LaTeX) and regenerate the PDF.
    Round-trip conversion is lossy. Risks include changed fonts, spacing, margins, and pagination; misdetected or broken table borders and merged cells; lost vector graphics, images, color profiles, links, bookmarks, annotations, form fields, signatures, and accessibility tags; hidden or redacted text resurfacing; and OCR-like character errors. Page count and references can shift. For invoices, contracts, or fixed-layout documents, edit the PDF directly instead.
- id: pdf-relayout-04
  answer: |-
    Collect bounding boxes of all existing content, then test the candidate area against them. With PyMuPDF use page.get_text("blocks") or "dict", page.get_drawings(), page.get_images() plus page.get_image_rects(), and page.get_bboxlog() for a combined list of text, image, and path rects.
    Build the candidate fitz.Rect inside page.rect with margins. Check candidate.intersects(bbox) for every existing rect after adding padding (5–10 pt). Include headers, footers, annotations, and widgets, since text extraction alone misses fills and white boxes.
    Render the page to a pixmap and inspect visually before drawing. If a table grows across pages, check the same area on following pages.
- id: pdf-tblins-01
  answer: |-
    Way 1 — direct drawing with PyMuPDF. Find a free fitz.Rect using page.get_bboxlog(). Draw cell fills and grid lines with page.draw_rect() or page.draw_line(), or with a Shape from page.new_shape(). Add cell text with page.insert_textbox() using the document's font and size. Check the insert_textbox return value for overflow.
    Way 2 — ReportLab overlay merged onto the PDF. Build a Table with TableStyle (GRID, font, padding, header fill) on a transparent single-page ReportLab canvas sized to the page. Merge with page.show_pdf_page(rect, overlay_doc, 0) over the free area, or merge via pypdf. Watch coordinate systems: PyMuPDF uses top-left origin, ReportLab uses bottom-left.
- id: pdf-tblins-02
  answer: |-
    Inspect the page first. Read page.get_text("dict") spans for font, size, color, and baseline; read page.get_drawings() for rule widths and colors; measure existing column widths and cell padding.
    Reuse an exact full font or a matching base-14 font, and match size, color, alignment, and line widths. Draw in z-order: background fills first, then rules, then text. Use shared x/y coordinates for rules to avoid misaligned or double-drawn lines, and add cell padding so rules do not touch glyphs.
    Use insert_textbox() and check its return value for overflow. Use overlay=True and insert the whole table last so existing content cannot cover it. Keep rects inside page.rect, honoring cropbox and rotation. Render to PNG and compare visually after saving.
- id: pdf-tblins-03
  answer: |-
    A PDF is a fixed-layout canvas, so an overlay cannot push existing paragraphs down. Options:
    1. Reflow the page: extract the lower paragraph with its spans and styles, redact and remove it, insert the table, then reinsert the paragraph lower down. Cascade the shift to following content on that page and later pages. Small style or layout differences may appear.
    2. Insert a new page between the two paragraphs when they sit on different pages, or split the page into two pages so the table gets its own space.
    3. Rebuild the affected page from extracted content using a layout engine such as ReportLab, WeasyPrint, or HTML-to-PDF, then replace that page.
    4. If exact placement is not mandatory, put the table in a margin callout, an attached annotation, or an appendix with a reference from the insertion point.
- id: pdf-imgrep-01
  answer: |-
    Find the image xref and its rects: for xref in page.get_images(full=True), call page.get_image_rects(xref) and choose the logo rect. Remove the old image with page.add_redact_annot(rect) followed by page.apply_redactions(images=fitz.PDF_REDACT_IMAGE_REMOVE). Then call page.insert_image(rect, filename="new_logo.png", keep_proportion=False) to force the same box, and save to a new path.
    Catch: PDF image XObjects are shared by xref. Several placements or pages can reference the same xref, and it may have an SMask. Replacing the xref stream with doc.update_stream(xref, ...) or page.replace_image(xref, ...) changes every instance and requires compatible dimensions and colorspace. To change only page 1, redact the reference locally and insert a new image with a new xref. Keep the redaction rect tight, since redaction removes intersecting text and line art.
- id: pdf-imgrep-02
  answer: |-
    The old logo is still in the file, only hidden beneath the new image. Its original bytes remain extractable with page.get_images(), mutool, qpdf, or a hex dump. That leaks confidential or outdated branding, keeps stale content in extraction and accessibility paths, and inflates file size. It can also show through if the new PNG has alpha transparency, does not exactly cover the rect, or is later moved or deleted.
    Remove the old image first with a redaction annotation and apply_redactions(images=fitz.PDF_REDACT_IMAGE_REMOVE), then insert the replacement and verify the old xref is gone.
- id: pdf-imgrep-03
  answer: |-
    The logo may not be a raster XObject. Check these causes:
    - Vector line art: use page.get_drawings(); a converted SVG/EPS logo is paths and fills.
    - Text or a Type3 font: use page.get_text("dict") or "rawdict".
    - An inline image in the content stream: inspect page.read_contents() for BI/ID/EI, and try page.get_image_info(xrefs=True).
    - An image inside a Form XObject, annotation appearance stream, stamp, or widget: inspect page.annots() and page.get_bboxlog(), check /Resources on the xref, and query doc.get_page_images(form_xref) for nested images.
    - Content displayed from a different page or a hidden optional content layer.
    Localize it by rendering the page and checking the bbox log. If it is vector or text, redact that rect including line art, then insert the new PNG. If it lives in a shared XObject, edit that XObject while noting all pages that use it.
- id: pdf-imgins-01
  answer: |-
    Read the PNG dimensions with fitz.Pixmap("sig.png") or PIL, then set height = 150 * pix.height / pix.width.
    Pick a margin (for example 24 pt) and build rect = fitz.Rect(page.rect.width - margin - 150, page.rect.height - margin - height, page.rect.width - margin, page.rect.height - margin). page.rect respects cropbox and rotation in PyMuPDF.
    Check rect against page.get_text("blocks") and page.get_bboxlog() with small padding. If it intersects text or line art, raise it above the lowest blocking bbox or shrink the width, and recheck.
    Call page.insert_image(rect, filename="sig.png", keep_proportion=True, overlay=True), save to a new file, reopen, and render the page to confirm placement and transparency.
- id: pdf-imgins-02
  answer: |-
    insert_image creates a new image XObject each time unless you reuse an existing one. Capture the xref from the first insertion: xref = page.insert_image(rect, filename="logo.png"). On all other pages call page.insert_image(rect, xref=xref, keep_proportion=True). All 200 pages then reference one shared image stream; only small placement objects are added.
    For existing duplicates, rewrite the loop to share one xref or resave with garbage=4 to collect unused objects. Also compress the image (resize, JPEG for photos, deflate=True on save), and consider sharing one Form XObject via show_pdf_page(). Note that changing a shared xref affects every page, so insert a fresh image if one page needs a different logo.
- id: pdf-imgins-03
  answer: |-
    Likely causes:
    - Z-order: a filled background rectangle was drawn after the image, or insert_image used overlay=False, placing the image under existing content. Draw the background first and insert the image last with overlay=True.
    - Wrong rect: zero or negative dimensions, rect outside page.rect or cropbox, or wrong coordinate system such as rotated pages or bottom-left origins.
    - Image data issues: fully transparent PNG or broken SMask, unsupported or corrupt format, incompatible colorspace.
    - Viewing the wrong page, or inspecting the in-memory doc instead of the saved file; unsaved changes.
    - Hidden optional content group, opacity settings, or a later redaction removing the pixels.
    Debug with page.get_image_info(xrefs=True), page.get_bboxlog(), and a rendered pixmap.
- id: pdf-fonts-01
  answer: |-
    A subset font contains only the glyphs for characters already used in the document, plus a limited encoding and ToUnicode map. New letters have no glyph or code mapping, so they render as blank, .notdef boxes, or wrong characters, or insertion fails.
    Do not reuse the subset font for new text. Embed a full font file covering all needed characters: page.insert_font(fontfile="Georgia.ttf") or pass fontfile to insert_textbox/insert_text, checking coverage with fitz.Font(fontfile=...).has_glyph(). If Georgia is unavailable, use a metrically similar full serif or a base-14 font such as "tiro". Redact the old text and reinsert the entire affected cell or line with the full font, matching size and baseline so layout stays consistent. Base-14 fonts do not cover non-Latin text, so embed a Unicode TTF/OTF when needed.
- id: pdf-fonts-02
  answer: |-
    Helvetica regular is "helv" and Helvetica-Bold is "hebo" (with "heit" and "hebi" for oblique and bold-oblique).
    Base-14 fonts are not embedded; viewers substitute their own Standard fonts. They are limited to WinAnsi/StandardEncoding Western Latin characters, so Greek, Cyrillic, CJK, Arabic, Hebrew, many symbols, and emoji are missing or replaced by a box or an error. For those characters, embed a full TTF/OTF with the required glyph coverage, or use a built-in CJK font such as "china-s" via page.insert_font().
- id: pdf-fonts-03
  answer: |-
    Read the original header with page.get_text("dict"): each span exposes "font", "size", "flags", "color", "bbox", and "origin". Bit 4 of "flags" (value 16) marks bold; compare with doc.get_page_fonts() and the font xref's /BaseFont and /FontDescriptor for confirmation.
    Then redact the old cell text (add_redact_annot plus apply_redactions with text removal) and insert the replacement at the original span origin using that exact size and color. Use the same bold font if it is a full font; if it is a subset missing new glyphs, embed a full bold font matching the family, such as "hebo" for Helvetica-Bold or Georgia-Bold.ttf. Do not rely on the default "helv", which is regular. Re-extract the spans and render the page to confirm font, flags, size, and fit.
- id: pdf-verify-01
  answer: |-
    Reopen the saved file, not the in-memory document. Assert content with page.get_text(), "dict", or "words": new strings present, old strings absent, expected bboxes, and no overflow. Check page.get_drawings() and get_image_info() when rules or images changed.
    Verify structure with page count, metadata, annotations, and qpdf --check or pdfinfo. Render before and after pages to PNG at 150 dpi and compare visually or by pixel diff to catch overlaps, clipping, font substitution, and unintended changes on other pages. For sensitive removals, also search the raw file bytes.
- id: pdf-verify-02
  answer: |-
    No, not reliably. incremental=True appends a new revision and leaves original objects and content streams intact. Earlier revisions still contain the confidential row, recoverable with qpdf, mutool, or raw byte search.
    Redaction also fails if the annotation does not cover full glyph bboxes, if apply_redactions text/image options are wrong, or if copies exist in annotations, metadata, form fields, or attachments. Save to a fresh path with doc.save("clean.pdf", garbage=4, deflate=True, clean=True), optionally doc.scrub(), then atomically replace the original. Verify by searching raw bytes of the saved file and checking for an incremental /Prev revision.
- id: pdf-verify-03
  answer: |-
    Never edit invoice.pdf in place. Copy it to a working directory, record a checksum of the original, and save the result to a new temp file before replacing anything atomically with os.replace.
    Validate the input first: confirm it is a PDF, check integrity with qpdf --check or a PyMuPDF open, note page count and encryption, and check for JavaScript, embedded files, or launch actions; scrub them if safe. Sanitize the filename against path traversal and keep paths inside the workspace.
    Handle passwords without logging secrets, avoid uploading the invoice to external services, and clean up temp copies. Verify output content and rendering, and keep an audit trail. Use non-incremental save with garbage collection whenever removing sensitive data.
- id: pdf-verify-04
  answer: |-
    No exception only means the API calls did not raise. PDF editing has many silent failures: insert_textbox returns a negative value on overflow, redaction annotations can miss glyphs or use the wrong removal flags, coordinates can be wrong for cropbox or rotation, a subset font can drop new glyphs, later fills can cover inserted content, and incremental saves can leave deleted text in earlier revisions. The script might also have saved to a different path or not saved at all.
    Correctness is a property of the saved file, so reopen it and assert extracted text, images, drawings, page count, and bboxes; render pages to PNG and inspect them; diff untouched pages; and run a structural check such as qpdf --check.
