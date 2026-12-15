- id: pdf-model-01
  answer: |
    A PDF page does not contain a semantic table, row, or cell object. It contains painted content: text-showing operators with glyphs positioned absolutely, vector paths for rules and shading, images, and graphics state.
    Therefore “delete the third row” is not deleting an object. You must remove/redact the text and graphics in that row’s region, shift or restamp the rows below one row higher from a pristine copy, redraw affected rules/fills, and fix dependent values such as totals. Redacting only the deleted row leaves the old lower rows in place underneath redrawn rows.
- id: pdf-model-02
  answer: |
    Drawing a white rectangle and typing on top only covers the old text visually.
    The underlying characters remain in the content stream, so they are still
    extractable, searchable, selectable, and may still affect copy/paste and disclosure.
    It is an overlay, not a removal. Use a redaction annotation covering the old
    content and `page.apply_redactions()`, which removes the affected text and,
    depending on options, images/vector material, then insert the replacement text.
- id: pdf-model-03
  answer: |
    A raw byte search often fails because the comma-stream text is usually Flate-compressed, and even after decompression the bytes are font glyph codes, not necessarily ASCII. Subset and custom-encoded fonts may map "2" to a different byte, use hex strings, split the number across TJ arrays with kerning adjustments, or use ligatures and ToUnicode/CMap mappings for extraction. Replacing bytes without understanding the encoding, string syntax, font mapping, and operator structure can produce .notdef/wrong glyphs or corrupt the stream. Same-length replacement avoids length changes but does not solve encoding.
- id: pdf-model-04
  answer: |
    PyMuPDF extraction and insertion share a top-left-origin, y-down coordinate frame in points. A word bbox from `page.get_text("words")` is in that unrotated page frame, and `insert_text`/drawings using the same frame match it.
    `/Rotate` changes the displayed/rotated page size, e.g. `page.rect`, but does not move PyMuPDF word boxes; convert between rotated display and unrotated coordinates with `page.rotation_matrix` or `page.derotation_matrix` when needed.
    An offset `/CropBox` is already accounted for by PyMuPDF’s API-level coordinates. Raw content-stream coordinates, however, are referenced to the MediaBox/CropBox origin, so hand-written operators need that CropBox/MediaBox offset applied.
- id: pdf-locate-01
  answer: |
    Use PyMuPDF structure/geometry APIs rather than raw text alone. `page.find_tables()`
    returns table objects with the table bbox, `table.rows` row bounding boxes, and
    `table.cells` cell/indexed-cell bounding boxes, which can then be joined with
    `get_text("words")`, `get_text("dict")`, or span/char data inside each cell.
    For tables without detectable ruling, derive geometry from `page.get_drawings()`
    horizontal/vertical lines and rectangles, sorted into x/y edges.
- id: pdf-locate-02
  answer: |
    `page.search_for("Widget C")` returns only the bounding box of that matching text, not the full table row. It excludes other cells in the row, cell padding, shading, and ruling lines. To define the row to remove/redraw, use the match's y-range and intersect it with the table's full x-range: obtain cell/word/line bboxes via `get_text("words"/"dict")` or drawing/line data, find vertical rules or the table bounds, and expand from the table's left edge to its right edge for that row band.
- id: pdf-locate-03
  answer: |
    Use `page.get_text("dict")` and inspect the span containing the text. The span gives `font`, `size`, `color` as an sRGB integer, `bbox`, and importantly `origin`, the baseline start point. `flags` also expose attributes such as italics/bold encoding where available.
    Use `rawdict` if per-character bboxes/origins are needed. Match the original font name/size/color, and insert text at the span origin rather than at the bbox top-left.
- id: pdf-locate-04
  answer: |
    Take column edges from cell bounding boxes returned by `find_tables()` or from
    vertical ruling lines in `get_drawings()`. For right alignment, use the existing
    values' right edge `x1` directly: place new text at
    `x = old_word_or_cell_x1 - pymupdf.get_text_length(new_text, fontname=..., fontsize=...)`.
    The old `x1` already includes the cell's right padding, so do not subtract padding again.
    Coordinates are in PyMuPDF's unrotated, top-left, y-down frame regardless of `/Rotate`.
- id: pdf-rowdel-01
  answer: |
    1. Keep a pristine copy/reference of the original page or file. 2. Locate the target row and the full table region, including all rows below and the Total row. 3. Redact the deleted row AND every row/region below it that will be restamped (with appropriate `apply_redactions` image/graphics settings), so no old text/art remains underneath. 4. Restamp the untouched rows from the pristine copy one row-height higher using `show_pdf_page(clip=...)` into the shifted rect. 5. Redraw cell shading and horizontal/vertical rules for the shifted table. 6. Insert the recalculated Total, right-aligned using `x = old_x1 - get_text_length(new_text)`. 7. Save and verify the saved file's text layer and a render.
- id: pdf-rowdel-02
  answer: |
    `page.apply_redactions()` defaults remove the text intersecting the redaction rectangle, set `images=PDF_REDACT_IMAGE_PIXELS` so overlapped image pixels are blanked, and set `graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED` so only vector paths fully covered by the rectangle are removed.
    This matters because a partially covered table rule or graphic survives, an image crossing a cell/row is partially blanked, and a row deletion can leave stray rules or damaged art. Explicitly choose `graphics` and `images` constants, e.g. `PDF_REDACT_LINE_ART_NONE` and `PDF_REDACT_IMAGE_NONE` to preserve surrounding art, or remove/redraw the whole affected region deliberately.
- id: pdf-rowdel-03
  answer: |
    Yes. Keep an untouched/pristine copy of the page or document, redact the deleted row
    and the whole source region to be moved in the working copy, then restamp that exact
    appearance with `page.show_pdf_page(target_rect, src_doc, src_pno, clip=source_rect)`.
    This preserves text, graphics, and images as a Form XObject rather than retyping rows.
    Redraw any rules that were redacted and handle the Total row separately.
- id: pdf-rowdel-04
  answer: |
    Besides removing the row, check the subtotal, tax, grand/balance total, any total-in-words, quantity/line sums, and carry-forward/page totals elsewhere. Also renumber line/item numbers if present, fix alternate-row shading and rules after rows move up, and check textual references to the deleted item. Any copied header/footer totals must remain consistent.
- id: pdf-cell-01
  answer: |
    1. Keep a pristine copy of the PDF. Locate the old number with `page.get_text("words")` or `"dict"` and record its `x1`, span `origin` baseline, font, size, and color.
    2. Redact only the old word region, expanded enough to cover the glyphs, with graphics/images settings that preserve table rules: `page.apply_redactions(graphics=pymupdf.PDF_REDACT_LINE_ART_NONE, images=pymupdf.PDF_REDACT_IMAGE_NONE)`.
    3. Measure the new text with `pymupdf.get_text_length("54.00", fontname=..., fontsize=...)`. For right alignment, `x = old_word_x1 - new_text_width`; do not subtract padding again because `old_word_x1` already includes it. Use the old span origin’s y as the baseline y.
    4. Insert with the matched font, size, and color at `(x, baseline_y)`, save to a new/full file, then verify in extracted text that the old value is absent and the new value present, and finally render the page.
- id: pdf-cell-02
  answer: |
    Size the redaction rectangle to cover the complete target cell interior, or at least
    extend slightly beyond every glyph bbox of the text to be removed, while stopping
    before glyphs in neighbouring cells. `apply_redactions` removes characters whose
    bboxes overlap the rectangle, so too small a rectangle can leave fragments behind,
    while too large a rectangle can delete adjacent cell content. Verify afterwards
    that the old value is absent from extracted text and neighbours remain.
- id: pdf-cell-03
  answer: |
    `insert_textbox` is all-or-nothing: if the text does not fit, it writes nothing and returns a negative value (negative unused height); it does not write a partial string or overflow automatically. Options: reduce font size, allow wrapping by growing the row height and shifting/redrawing rows below, widen the column by relayouting the table, shorten/abbreviate the text, or use `insert_htmlbox` with scaling—then check the return value and verify.
- id: pdf-cell-04
  answer: |
    In `page.insert_text(point, text)`, `point` is the baseline origin: the start of the first glyph’s baseline, not its top-left corner.
    Passing the old word bbox top-left `(x0, y0)` puts the baseline at the top of the old text box, so the new glyphs rise above that point by their ascender height. The text appears shifted up, misaligned with neighbouring cells, and may touch or cross the cell’s top rule.
- id: pdf-relayout-01
  answer: |
    Make vertical space by moving the Total row down, extend the table's vertical rules
    to cover the new row, and add/redraw the horizontal rule for the new row and for the
    relocated Total row. Shift any content below the table down by the same amount, or
    move it to a following page if it no longer fits. Redact/redraw the affected table
    region rather than drawing over it, so old rules and text do not remain underneath.
- id: pdf-relayout-02
  answer: |
    Keep the total table width within the margins and redistribute width: choose narrower existing columns and allocate width to the new column so the sum stays the same, measuring the widest cell text at the new widths and shrinking fonts or wrapping deliberately where needed. Then redact the whole old table and redraw header, fills, rules, and text. The common mistake is drawing the new column/table over the old one or extending past the margin, leaving duplicated/overlapping old content underneath.
- id: pdf-relayout-03
  answer: |
    Treat PDF→DOCX/HTML→edit→PDF as a last resort. First ask whether the original source—template, HTML, script, spreadsheet, or word-processor file—exists; regenerate from that source instead. Edit in place with PyMuPDF when the PDF is the only artifact.
    A round trip is acceptable only when layout fidelity is not critical, the document is simple, and the user accepts a regenerated document. Risks include lost pagination, fonts, exact table geometry, cell semantics, merged cells, images, forms, bookmarks, annotations, signatures, and reading order; the result is a new document, not a faithful edit of the original.
- id: pdf-relayout-04
  answer: |
    Inspect bounding boxes of all existing page objects: text blocks/words from
    `get_text()`, drawings/rules from `get_drawings()`, images from `get_images()` /
    image rects, and table bboxes from `find_tables()`. Compare the proposed expanded
    rectangle against `page.rect` and against the nearest existing object below/right,
    and confirm there is a gap at least as large as the growth needed. Treat absence of
    a text block alone as insufficient, since graphics or images may occupy the space.
- id: pdf-tblins-01
  answer: |
    Way 1, draw natively with PyMuPDF: find a free rect, then draw cell rects/fills/rules with `draw_rect`/`draw_line` and insert each cell with `insert_text` or `insert_textbox`, checking return values. Way 2, build a small table elsewhere and stamp it in: create a temporary one-page PDF with PyMuPDF Story/Table or ReportLab, then use `show_pdf_page(rect, src, pno, clip=...)` / `insert_pdf` to place that clip into the chosen free space on page 1. `insert_htmlbox` is a related HTML/CSS option, but it must be checked for fit.
- id: pdf-tblins-02
  answer: |
    Measure the destination page and any existing table: column edges from cell bboxes or vertical rules, row heights, fonts, sizes, colors, baselines, line weights, fills, and padding. Redact the whole old table region before redrawing; drawing over it duplicates text and rules.
    Draw in order: background fills, rules/borders, then text. Align text baselines and right/left edges to the measured column geometry, check `insert_textbox` return values because it is all-or-nothing on overflow, save, and verify both extracted text and a rendered page.
- id: pdf-tblins-03
  answer: |
    PDF pages do not reflow like a word processor, so create space explicitly: move the
    following paragraph and everything below it down by the table height, redrawing/
    restamping with redactions as needed; split content across pages or insert a new
    page if the following material no longer fits; reduce spacing or table size only
    if acceptable. Prefer regenerating from the original source/template if available.
    Do not draw the table over the second paragraph.
- id: pdf-imgrep-01
  answer: |
    Find the image on page 1 with `get_images()`/`get_image_bbox()`/`get_image_info()`, then call `page.replace_image(xref, filename="new.png")`. This keeps the placement but replaces every use of that xref throughout the document, so a shared logo also changes on other pages; for a single occurrence, redact that image rect (`PDF_REDACT_IMAGE_REMOVE`) and `insert_image` the new file into the rect instead. Also compare aspect ratios—forcing a different-aspect PNG into the same rect can stretch it.
- id: pdf-imgrep-02
  answer: |
    The old logo is still present underneath the new image. The page only looks correct because the new image is painted later and covers it.
    The old image data remains in the file, can be recovered or extracted, shows through if the new image has transparency or is removed/moved, and inflates the file. Replace properly with `page.replace_image(xref, filename=...)`, or redact the old rect with `PDF_REDACT_IMAGE_REMOVE` and then insert the new image, checking aspect ratio so it fits rather than stretches.
- id: pdf-imgrep-03
  answer: |
    The visible logo may not be a page-level raster image XObject. It could be vector
    drawings, a Form XObject containing an image, an inline image, a pattern/shading,
    or text/glyphs rendered as a logo. Search recursively: `page.get_images(full=True)`,
    image rects/info, `get_drawings()` for vector paths, referenced Form XObjects and
    nested xrefs, and the raw page contents/resources. If it is vector/form content,
    redact its rect in a copy and insert/draw the replacement, checking aspect ratio;
    use `page.replace_image(xref, filename=...)` only for a true image xref.
- id: pdf-imgins-01
  answer: |
    Read the PNG dimensions (e.g. via `fitz.Pixmap(filename)` width/height or PIL). For width W=150pt, height H=150*h/w. Place the rect at the bottom-right inside the margins/no-text area: x1 = page width - right margin, x0 = x1-150, y1 = page height - bottom margin, y0 = y1-H, and confirm that area contains no text (check text blocks/search). Then call `page.insert_image(rect, filename="signature.png")` with that aspect-correct rect so it is not stretched.
- id: pdf-imgins-02
  answer: |
    Insert the image bytes once and reuse its xref: `xref = page.insert_image(rect, filename=f)` on the first page, then `page.insert_image(rect, xref=xref)` on every other page.
    Save with `doc.save(out, garbage=4, deflate=True)` so duplicate image objects are merged/collected. Without reusing `xref`, each `filename=` insertion embeds a separate copy.
- id: pdf-imgins-03
  answer: |
    Likely causes are z-order and geometry. PDF painting follows content-stream order, so
    an opaque filled rectangle drawn after the image, or a background drawn later, covers it;
    use `overlay=True` when inserting, or draw visible background boxes before the image.
    Also check that the target rect is inside the page's visible MediaBox/CropBox in the
    unrotated coordinate frame, accounting for `/Rotate` with rotation/derotation matrices,
    that the rect has positive/non-degenerate size, and that clipping does not hide it.
- id: pdf-fonts-01
  answer: |
    An embedded subset font (e.g. "AAAAAA+Georgia") contains only the glyphs used in the original document. New letters may be missing, so reusing that font can render .notdef boxes or wrong glyphs and cannot add glyphs to the subset. Instead embed a full font file for insertion (`insert_font(fontfile=...)` / `insert_text(..., fontname=...)` with an embedded font) or use a standard Base-14 font closely matching the style, or regenerate from the original source.
- id: pdf-fonts-02
  answer: |
    PyMuPDF base-14 aliases are `helv` for Helvetica regular and `hebo` for Helvetica-Bold; the underlying base-14 font names are Helvetica and Helvetica-Bold.
    Base-14 fonts have a limited Latin character set/encoding and no embedded font program. They lack glyphs for many Unicode characters, including CJK, many symbols, and characters outside their encoding, causing missing glyphs, wrong encoding, or failure. For such text embed a suitable font file, e.g. via `insert_font(fontname=..., fontfile=...)`, and use `insert_text(..., fontname=...)`.
- id: pdf-fonts-03
  answer: |
    Inspect the original spans with `page.get_text("dict")` or rawdict: read each span's
    `font`, `size`, flags, and bbox/ascender/descender. Names such as `Bold`, `Black`,
    or font flags indicating bold reveal weight; the span `size` gives the nominal size.
    Then insert with a matching bold fontfile/fontname and the same fontsize, verifying
    width with `get_text_length`. If the exact font is unavailable, embed the closest
    bold face rather than using the regular default or synthetic thickening.
- id: pdf-verify-01
  answer: |
    Reopen the saved file and assert from extracted text that old values are absent and new values/totals are present exactly once. Render the edited page(s) to images and visually inspect alignment, overflow, rules, shading, and overlaps. Also check page count and that untouched pages' text is unchanged, plus metadata/bookmarks/form fields if relevant. A render alone is insufficient because a white-box overlay can hide old text that still exists in the text layer.
- id: pdf-verify-02
  answer: |
    No. An incremental save appends updated objects and a new xref section; it does not physically remove the old row’s content from the file. The previous version remains recoverable from the file history.
    Save to a new file with a full rewrite, e.g. `doc.save(new_path, garbage=4, deflate=True, clean=True)` as appropriate, and verify the old text is absent from the saved file’s extracted content. Never use incremental save for confidential removal.
- id: pdf-verify-03
  answer: |
    Work on a copy and keep the original pristine; never overwrite `invoice.pdf` until
    the edited copy is verified. Check whether the file is encrypted, password-protected,
    digitally signed, or has permissions/forms/metadata that editing could break, and warn
    that redaction/saving normally invalidates a signature. Save to a new file, then verify
    the text layer first (old values absent, new values present), render pages, and check
    page count, untouched pages, metadata, bookmarks, and form fields are preserved.
- id: pdf-verify-04
  answer: |
    "Done" only proves no exception was raised. PyMuPDF operations can fail silently or misleadingly: `insert_textbox` writes nothing on misfit and only returns a negative number, redactions have image/graphics defaults, drawing over text can leave the old text extractable under a white box, coordinates can be wrong under rotation, and `replace_image` can alter shared images elsewhere. Correctness requires reopening the output and checking extracted text absence/presence, rendering for visual layout, and comparing untouched pages/metadata.
