- id: pdf-model-01
  answer: |
    A PDF page does not normally contain a semantic table, rows, or cells. It contains a content stream with operations that position individual text strings, draw lines and rectangles, and fill shaded areas. Its visual layout is the result of those coordinates, not stored table structure. Therefore deleting a row is not a native operation: the relevant text and graphics must be removed or covered, lower content must be moved, rules and shading must be redrawn, and dependent values such as totals must be recalculated manually.
- id: pdf-model-02
  answer: |
    Drawing a white rectangle only paints over the text visually. The original characters remain in the content stream and can still be extracted, searched, copied, or recovered from the file, while the new text is unrelated additional content. This is not a reliable edit, especially for confidential material. Use a redaction annotation and `apply_redactions()` to remove the underlying characters, then insert the replacement text in the correct position and style.
- id: pdf-model-03
  answer: |
    The bytes "22.50" may not appear literally in the stream. Text may be hex-encoded, split across several `Tj` or `TJ` operations, kerned with numeric adjustments, escaped, or encoded through a subset font's custom encoding in which byte values are glyph IDs rather than ASCII characters. A different string may also have different glyph widths, disturbing alignment. A naïve replacement can therefore fail to match, select the wrong glyphs, or produce missing/incorrect characters. The stream must first be decoded, the string and encoding understood, and the replacement encoded appropriately—often it is safer to redact the old text and insert new text with a suitable font.
- id: pdf-model-04
  answer: |
    PyMuPDF uses a top-left origin with x increasing rightward and y increasing downward, measured in points. Raw PDF user space normally uses a bottom-left origin with y increasing upward. PyMuPDF coordinates are expressed relative to the displayed, cropped page. A `/Rotate` value rotates the display coordinate system, while an offset `/CropBox` shifts the visible region within the `/MediaBox`. PyMuPDF's `Rect` and drawing/insertion APIs generally accept these display coordinates directly, but code manipulating raw content streams must account for the crop offset and rotation transformation.
- id: pdf-locate-01
  answer: |
    In PyMuPDF, use `page.find_tables()` and inspect the returned table objects. Each table provides its overall `bbox`, a list of cell rectangles, and row rectangles; cell text can be obtained with the table extraction methods. For PDFs whose ruled lines are not recognised as a table structure, examine vector paths with `page.get_drawings()`, identify horizontal and vertical rules, and reconstruct rows and cells from their intersections. Shaded rectangles can also reveal row boundaries.
- id: pdf-locate-02
  answer: |
    `page.search_for("Widget C")` returns only the rectangles occupied by that literal string. It does not include the rest of the row, other cells, padding, shading, or ruling lines, and the phrase may occur more than once. Find the containing table with `find_tables()`, select the cell or row whose rectangle contains the search result, and use that row's full cell/row bounding box—expanded to the table rules as appropriate—as the removal region.
- id: pdf-locate-03
  answer: |
    Use `page.get_text("dict")` or `"rawdict"`. Each span reports its font name, size, colour as an sRGB integer, text flags indicating characteristics such as bold or italic, bounding box, and origin. The span origin gives the baseline position; in `rawdict`, individual characters also provide origins and bounding boxes. These values allow replacement text to be inserted with the same baseline and styling.
- id: pdf-locate-04
  answer: |
    Get column boundaries from the detected table's cell rectangles or from the vertical ruling lines returned by `page.get_drawings()`. For right-aligned numbers, inspect the bounding boxes of the relevant words or spans: their common maximum x-coordinate is the alignment edge. Subtract the cell's right-hand padding to obtain the x-coordinate at which replacement text should end.
- id: pdf-rowdel-01
  answer: |
    Locate the table and deleted row and record its height and cell rectangles. Save or capture everything below the row that must move. Redact the deleted row's text and relevant graphics. Shift the content below upward by the row height, preserving its appearance where possible with `show_pdf_page()` and a clipping rectangle, or by redrawing extracted text and graphics. Redraw the table's side rules, horizontal rules, and alternating shading for the shortened table. Recalculate the Total, redact its old value, and insert the new value right-aligned in its cell. Finally inspect the area below the table for leftover fragments, gaps, or overlaps and re-open the saved file to verify it.
- id: pdf-rowdel-02
  answer: |
    By default, PyMuPDF redaction can remove images intersecting the annotation and remove vector graphics touched by it, subject to version-specific constants and options. In a table this may delete not only the unwanted cell content but also ruling lines, borders, shading rectangles, charts, or portions of images. When only text should be removed, explicitly pass options such as `images=fitz.PDF_REDACT_IMAGE_NONE` and `graphics=fitz.PDF_REDACT_LINEART_NONE`, or the least destructive covered-only graphics mode, and redraw any graphics that genuinely must be removed.
- id: pdf-rowdel-03
  answer: |
    Yes. Copy the page or region to a temporary document if necessary, then use `page.show_pdf_page(target_rect, source_doc, source_page_number, clip=source_rect)`. This inserts the clipped source page region as a Form XObject at a new position, preserving text, vector graphics, shading, and images exactly. After redacting the original area, the region below a deleted row can be shown again shifted upward by the deleted row's height.
- id: pdf-rowdel-04
  answer: |
    The Total normally changes and may need to be recalculated from the remaining rows. The now-empty space at the bottom of the table must be redrawn or cleared, table rules and shading adjusted, and any content below the table may need to move up or be reflowed. Pagination, page count, references to row numbers, and totals in summaries or other pages may also be affected.
- id: pdf-cell-01
  answer: |
    Find the old value with `search_for` or the containing table cell. Read the original span's font, size, colour, baseline, and bounding box from `get_text("dict")`. Redact only the old cell text using a rectangle covering its glyphs but staying within the cell where possible, with non-destructive image/graphics options. Measure the replacement with the chosen font, calculate its starting x so that it ends at the original right-alignment edge minus padding, and insert it at the original baseline using `insert_text` or a correctly sized `insert_textbox`. Save to a new file and verify by re-extracting the cell text and rendering the page.
- id: pdf-cell-02
  answer: |
    The rectangle must cover the complete bounding boxes of all characters intended for removal and remain inside the target cell as far as possible. Too small a rectangle can miss ascenders, descenders, or parts of glyphs. Too large a rectangle can remove neighbouring-cell text, rules, or shading. Use the measured word/span bbox, expanded only within the cell's interior padding, and explicitly avoid destructive redaction of graphics and images.
- id: pdf-cell-03
  answer: |
    `insert_textbox` lays text out within the supplied rectangle and returns the unused height; a negative return value indicates that the text did not fit, so it may be omitted or incompletely placed. Options include reducing the font size until the measured text fits, using the available cell padding, allowing wrapping where appropriate, shortening the text, widening the column and reflowing the table, or redrawing a wider table. Check the return value rather than assuming insertion succeeded.
- id: pdf-cell-04
  answer: |
    The point is the baseline origin—the starting point at the bottom of the first glyph, not its top-left corner. Passing the bounding box's top-left corner places the baseline there, so the glyphs rise above the intended position, often overlapping the line above and leaving the text too high. Use the original span's `origin` from `get_text("dict")`, or calculate the baseline from the bbox and font descent.
- id: pdf-relayout-01
  answer: |
    The Total row and everything below the insertion point must move down by the new row's height. The table's vertical rules must be extended, a new horizontal rule and any row shading must be drawn, and the Total values must remain correct and be repositioned. Content below the table must also shift to avoid overlap. If the page lacks sufficient remaining space, lower content must flow to the next page or the table must be split, potentially repeating its header.
- id: pdf-relayout-02
  answer: |
    The table must be relaid out within the existing margins: redistribute the available width among all columns, preserve minimum readable widths, possibly reduce font size or padding, and redraw the table rather than merely appending a column. The common mistake is to draw the extra column beyond the right margin or overlay it on existing content. If the columns cannot fit legibly, use a wider page orientation, smaller type, abbreviated headings, or a redesigned table.
- id: pdf-relayout-03
  answer: |
    Conversion through DOCX or HTML is acceptable when the PDF is a disposable source, exact visual fidelity is not required, and the document can legitimately be rebuilt—for example, a simple born-digital report being re-authored. The risks are loss of precise positions, fonts, tables, vector graphics, headers and footers, forms, annotations, scanned-page structure, print fidelity, and accessibility semantics. Round-tripping often changes pagination and spacing, so it is unsuitable when the existing PDF's appearance must be preserved.
- id: pdf-relayout-04
  answer: |
    Determine the page's usable rectangle from its crop box and required margins. Collect occupied rectangles from text blocks, drawings, images, and annotations, then search for a sufficiently large unoccupied rectangle below the table or elsewhere on the page. At minimum compare the required growth height with the distance from the table's bottom to the bottom margin and check whether any text or graphics occupy that intervening space. A grid or rectangle-union scan can find the largest free area.
- id: pdf-tblins-01
  answer: |
    One method is to draw directly with PyMuPDF: calculate the table origin and column widths, draw cell rectangles and rules with a `Shape`, and insert each header and cell value with `insert_text` or `insert_textbox`. A second method is to generate the table on a temporary PDF page with ReportLab or PyMuPDF's `Story` HTML layout, then place that clipped page onto the existing page with `show_pdf_page()` at the desired rectangle. The generated-page method is convenient for wrapping and consistent cell layout.
- id: pdf-tblins-02
  answer: |
    Match the document's margins, column positions, fonts, sizes, colours, weights, padding, alignments, line widths, and shading by inspecting existing text spans and drawings. Draw background fills first, then rules, then text, so later elements do not obscure earlier ones. Use the same baseline conventions, avoid text touching rules, embed fonts, and confirm that the new table lies entirely within verified free space.
- id: pdf-tblins-03
  answer: |
    Create space by moving following content downward and reflowing it to the next page if necessary; move a clipped region of the page with `show_pdf_page()`; or place the table at the bottom of the current page, the top of the next page, or on a new page. If paragraph text must split around it, rebuild the affected text blocks with their original styles. Do not simply overlay the table on the paragraph.
- id: pdf-imgrep-01
  answer: |
    Find the image's xref and rectangle using `page.get_images(full=True)`, `page.get_image_rects(xref)`, or `page.get_image_info(xrefs=True)`. Replace its underlying image data in place with `doc.update_image(xref, pixmap=new_pixmap)` or the corresponding PyMuPDF replacement API, preserving its placement and display size. The catch is sharing: if the same xref is used elsewhere in the document, replacing it changes every occurrence. In that case, remove only the target placement and insert a new independent image XObject at the same rectangle.
- id: pdf-imgrep-02
  answer: |
    The old image remains in the file beneath the new one. It may show through transparent areas, can be extracted or exposed by moving/removing the overlay, and increases file size. The result is two competing images rather than a replacement. The old image placement must be removed or its XObject replaced.
- id: pdf-imgrep-03
  answer: |
    The visible logo may be vector artwork drawn with paths, a Form XObject, a pattern, shading, an annotation, or text converted to outlines rather than a normal page image. Therefore `get_images()` finds nothing. Inspect the logo's rectangle using `page.get_drawings()`, rendered clips, annotations, and XObject information. Replace vector content by redacting its exact region with graphics removal and redrawing it, or cover/remove the Form XObject and insert the new image at the same rectangle.
- id: pdf-imgins-01
  answer: |
    Load the PNG and obtain its pixel width and height. For a target width of 150pt, height is `150 * pixel_height / pixel_width`. Set the rectangle's right edge to the desired right margin and its bottom edge to the desired bottom margin, with `x0 = x1 - 150` and `y0 = y1 - height`. First check text and other content in that rectangle. Then call `page.insert_image(rect, filename=...)` or insert its pixmap, and save to a new file.
- id: pdf-imgins-02
  answer: |
    Decode the image once and reuse the same image XObject xref on subsequent pages. Insert it on the first page and retain the returned/stored xref, then use that xref for `insert_image` on the remaining pages instead of passing the filename again. This shares one embedded copy while allowing independent placements.
- id: pdf-imgins-03
  answer: |
    Likely causes include a zero-sized, inverted, or off-page rectangle; coordinates outside the crop box; page rotation not being accounted for; `overlay=False`, placing it beneath existing page content; a filled background or later drawing covering it; transparency or an unsuitable pixmap colour space; and clipping by an existing clip path. Check the page rectangle, rotation, insertion order, and rendered result.
- id: pdf-fonts-01
  answer: |
    An embedded subset font contains only the glyphs used when it was subset, with a custom encoding mapping those glyphs to character codes. New letters may have no glyph or encoding entry, producing blanks, replacement glyphs, or wrong characters. Use a complete matching font and embed it, or substitute a metrically similar available font and adjust size and alignment.
- id: pdf-fonts-02
  answer: |
    PyMuPDF's base-14 Helvetica names include `"helv"` for regular Helvetica and `"hebo"` for Helvetica-Bold; long aliases include `"Helvetica"` and `"Helvetica-Bold"`. Base-14 fonts are not embedded and support only a limited repertoire, principally Latin text in standard encodings. They lack glyphs for many non-Latin scripts, symbols, mathematical notation, emoji, and custom characters, and they cannot provide complex-script shaping.
- id: pdf-fonts-03
  answer: |
    Inspect the original header span with `page.get_text("dict")`: compare its `font` name, `size`, and `flags` with the body spans. A bold font name and bold flag indicate that a bold variant such as `"hebo"` or a bold font file is required. Measure and insert the replacement using that same font name, size, colour, and baseline.
- id: pdf-verify-01
  answer: |
    Save to a new file, reopen it independently, and extract its text and table with `get_text()` and `find_tables()`. Assert that the old value is absent, the new value is present in the correct cell, and any totals are arithmetically correct. Render the page to an image and visually inspect alignment, rules, shading, overflow, and overlaps. Also check that the document opens cleanly and that fonts and images are present.
- id: pdf-verify-02
  answer: |
    No. An incremental save appends a revised version while retaining earlier objects and content-stream revisions in the file, so the confidential row may remain recoverable. For actual removal from the delivered file, save as a new non-incremental file, using garbage collection/deflation and ensuring the old file is not supplied.
- id: pdf-verify-03
  answer: |
    Never overwrite the user's original during experimentation. Copy or open it read-only, write edits to a clearly named new file, and only replace the original after verification if explicitly requested. Keep a backup or versioned output, check that the result opens correctly, and avoid incremental saves when removed content must not remain in the file.
- id: pdf-verify-04
  answer: |
    A clean exit only proves that no exception stopped execution. PyMuPDF operations can silently fail to match text, insert text outside a cell, overflow a textbox, use the wrong font or baseline, leave old fragments, or draw over existing content without raising an error. Correctness requires reopening and extracting the result and visually/renderedly inspecting the edited page.
