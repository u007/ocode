- id: pdf-model-01
  answer: |-
    A PDF has no semantic "table" or "row" object. It stores a flat sequence of
    graphics and text-showing operators in a content stream: glyphs placed at
    absolute coordinates, plus line/rectangle drawing and fill operators for
    rules and shading. Some PDFs also carry a tagged-PDF structure tree
    (/StructTreeRoot with Table/TR/TD elements), but that is metadata over the
    same drawn content, not the content itself. Deleting a row therefore means
    removing the characters lying in that row's y-band plus the rules/fills
    belonging to it (via redaction), then moving or redrawing everything below
    it up by one row height, updating the Total and any dependent values, and
    keeping the grid and shading consistent. If tags exist, they should be
    updated too; otherwise extraction/accessibility goes stale.
- id: pdf-model-02
  answer: |-
    A white box plus retyped text is an overlay, not an edit. The original glyph
    operators stay in the content stream, so the old value is still extractable,
    searchable, copyable and accessible, and reappears if the overlay is moved,
    removed, or the file is viewed in a tool that renders text separately. It
    also stacks duplicate text at the same coordinates, confusing extraction.
    Use real redaction instead: PyMuPDF page.add_redact_annot(rect) followed by
    page.apply_redactions() deletes the covered characters from the content
    stream (and handles covered images/vector art according to its options);
    only then insert the replacement text. Alternatively edit the content
    stream structurally with a library such as pikepdf.
- id: pdf-model-03
  answer: |-
    Content streams are usually compressed (FlateDecode), so raw byte search
    fails before you even decompress them. Text is encoded with the page's font:
    subset fonts map glyph IDs through a ToUnicode CMap, and strings may be hex
    or octal-escaped, so "22.50" rarely appears as the ASCII bytes "22.50".
    Operators often split a number across several show operations or a TJ
    kerning array, with spacing adjustments between glyphs. A naive byte
    replacement can break string delimiters, alter byte lengths and break
    cross-reference/object-stream offsets, corrupt the file, or hit the wrong
    occurrence. You must decode the stream, resolve glyph-to-Unicode mapping,
    edit the proper text-showing operators while preserving widths/alignment,
    and let a PDF library rebuild streams and xref tables.
- id: pdf-model-04
  answer: |-
    PyMuPDF uses points (1/72 in) with origin at the top-left of the visible
    page and y increasing downward; raw PDF content streams use bottom-left
    origin with y increasing upward, relative to the MediaBox. For an unrotated
    page with CropBox origin (cx0, cy0), a PDF point (x, y) maps roughly to
    PyMuPDF (x - cx0, MediaBox.height - (y - cy0)), with adjustments for the
    CropBox height. /Rotate 90/180/270 swaps and inverts axes, and PyMuPDF's
    page.rect reflects the rotated, cropped visible size while mediabox/cropbox
    stay in raw PDF space. PyMuPDF applies these transforms internally for its
    own APIs, so a bbox from get_text("words") can be passed straight to drawing
    or redaction calls on the same page. If you take coordinates directly from
    the raw stream, you must apply the CropBox offset and /Rotate transform
    (page.rotation_matrix / page.derotation_matrix) before using them.
- id: pdf-locate-01
  answer: |-
    Use PyMuPDF's table finder: finder = page.find_tables(), then iterate
    finder.tables. Each Table exposes bbox, row_count, col_count, header and
    rows; each row object has its own bbox and cells (a list of Rect or None,
    one per column). Extract cell text with table.extract() or from
    page.get_text("dict") clipped to each cell Rect. Important: read
    table.rows[i].cells and table.rows[i].bbox; table.cells is a flat
    column-major list, so indexing it as row-major gives the wrong cell. If no
    table is detected, fall back to clustering text spans by y from
    get_text("dict") and locating horizontal rules/fills via get_drawings().
- id: pdf-locate-02
  answer: |-
    search_for("Widget C") returns only the small rectangle(s) of those glyphs:
    it does not include the rest of the row's cells, the row's full width, the
    horizontal rules or shaded background, and it can also match text elsewhere
    (header, notes, Total). To get the full row region, run page.find_tables(),
    find the row whose cell text contains "Widget C", and take
    table.rows[i].bbox (or the union of that row's cells plus the table's x0/x1),
    expanding slightly by half the rule width to catch the border lines. If
    table detection is unavailable, derive the row band from neighbouring
    horizontal rule y-coordinates in page.get_drawings() or from the y-range of
    all text spans on that line, clipped to the table's left/right edges.
- id: pdf-locate-03
  answer: |-
    Call page.get_text("dict") (or "rawdict") and walk blocks -> lines ->
    spans. Each span dictionary gives "text", "font" (possibly a subset prefix
    like ABCDEF+Helvetica), "size", "color" as an sRGB integer, "flags",
    "bbox" and "origin" (the x, y of the baseline start of the first glyph).
    Use span["origin"] for the baseline when reinserting text, not bbox.y0.
    Convert span["color"] for drawing calls with
    pymupdf.sRGB_to_pdf(span["color"]) to get 0-1 floats; sRGB_to_rgb returns
    0-255 integers and is not accepted. Map the reported font to an equivalent
    built-in font (helv, times-roman, etc.) or supply the embedded font via
    page.get_fonts() plus fontfile/fontbuffer.
- id: pdf-locate-04
  answer: |-
    From page.find_tables(): the union of table.rows[i].cells' x0 and x1 values
    across rows gives the column boundaries, and each cell Rect gives the exact
    clip region for a column; table.bbox gives the outer bounds. For the right
    edge of right-aligned numbers, inspect the text spans in that column with
    page.get_text("dict") and take span["bbox"].x1 (or
    span["origin"][0] + get_text_length(span["text"], ...)). Typically numbers
    align at cell.x1 minus a small right padding; reuse that same right edge
    when inserting a new value by computing
    x = right_edge - pymupdf.get_text_length(new_text, fontname=..., fontsize=...).
- id: pdf-rowdel-01
  answer: |-
    1. Run page.find_tables(); identify the target row via table.rows[i].bbox
    and its cells, plus the row height and the Total row's position.
    2. Capture the original style (font, size, sRGB color, baseline, alignment,
    padding) from get_text("dict") spans and note the rule/shading geometry from
    get_drawings().
    3. Remove the deleted row's text and any rules/fills inside its band with
    page.add_redact_annot(rect) + page.apply_redactions(), choosing graphics/
    image options deliberately so you do not destroy unrelated art.
    4. Shift rows below up by one row height: either redact their text and
    retype at new y positions, or copy the lower region with
    page.show_pdf_page(dest_rect, doc, pno, clip=source_rect) after applying
    redactions, preserving exact appearance.
    5. Recompute the Total and redraw it at the shifted y in the original style;
    restore/reposition horizontal rules, vertical borders and alternating row
    shading at the new row boundaries, keeping table width and margins.
    6. Save and verify the text layer: deleted row and old total absent, new
    total present, page count and other pages unchanged.
- id: pdf-rowdel-02
  answer: |-
    By default apply_redactions() uses images=PDF_REDACT_IMAGE_PIXELS (2),
    which blanks/removes only the image pixels covered by the redaction rect,
    and graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED (1), which removes vector
    line art only if the whole path lies inside the rect; characters whose bbox
    overlaps the rect are always removed. Consequently, when you redact a table
    row or cell, horizontal/vertical rules that extend past the rectangle stay
    intact (partly covered lines are not deleted), while any image or background
    raster under the rect loses pixels, possibly punching a hole in shading or
    a logo. Choose the options explicitly: REMOVE_IF_TOUCHED (2) if you want
    touched rules gone, or graphics=PDF_REDACT_LINE_ART_NONE and
    images=PDF_REDACT_IMAGE_NONE if you intend to keep the grid/fills and redraw
    them yourself.
- id: pdf-rowdel-03
  answer: |-
    Yes: page.show_pdf_page(rect, doc, pno, clip=clip_rect) copies a clipped
    region of a page (same document and page allowed) into a destination rect,
    so you can clip the rows below the deleted row and place them into a rect
    shifted up by the row height. Because it embeds the clipped content as a
    Form XObject, fonts, vector rules and exact spacing are preserved rather
    than rasterized (unlike get_pixmap + insert_image). Apply redactions before
    calling show_pdf_page so removed content is gone first, avoid conflicts
    between overlapping source and destination on the same page, and redraw any
    boundary rules, shading or content that the shift disturbes.
- id: pdf-rowdel-04
  answer: |-
    Besides the row itself: the Total/subtotal and any derived figures (tax,
    VAT, discount, amount due, balance, grand total, percentages), row or line
    item numbering, quantities/counts and any narrative that cites them,
    repeated totals on later pages or summary pages elsewhere in the document,
    running headers/footers and page numbers if pagination changes, and content
    below the table that must move up. Table geometry also changes: horizontal
    rules, vertical borders, alternating row shading and cross-references such
    as links/bookmarks may need adjustment. Preserve metadata, bookmarks and
    form fields; note that editing invalidates any digital signature.
- id: pdf-cell-01
  answer: |-
    1. Use page.find_tables() to locate the cell containing "22.50" and get its
    Rect; read the original span style from page.get_text("dict"): font, size,
    color (sRGB int), origin (baseline), and the old text's right edge x1.
    2. Add a redaction rect covering just the old number with small padding
    inside the cell, then call page.apply_redactions(graphics=PDF_REDACT_LINE_ART_NONE,
    images=PDF_REDACT_IMAGE_NONE) so cell rules and shading survive.
    3. Compute the new x so the string stays right-aligned at the same right
    edge: x = right_edge - pymupdf.get_text_length("54.00", fontname=font,
    fontsize=size). Use y = span["origin"][1] for the baseline.
    4. Insert with page.insert_text((x, y), "54.00", fontname=font,
    fontsize=size, color=pymupdf.sRGB_to_pdf(span["color"])).
    5. Save and assert via extracted text that "22.50" is gone, "54.00" is
    present, and all other cells and pages are unchanged.
- id: pdf-cell-02
  answer: |-
    Because any character whose bbox even partly overlaps the redaction rect is
    deleted, the rect must fully enclose the old glyphs (including ascenders,
    descenders and a point or two of padding) so no fragments remain, yet stay
    strictly inside the cell so neighbouring cell text and the grid are not
    touched. Use the cell's inner rect or the span bbox plus small padding, not
    the whole row, and set graphics=PDF_REDACT_LINE_ART_NONE (and
    images=PDF_REDACT_IMAGE_NONE) to keep rules and fills. Too large a rect
    silently deletes adjacent values or borders; too small leaves partial
    characters that still extract. Always verify with the text layer, not a
    render.
- id: pdf-cell-03
  answer: |-
    insert_textbox is all-or-nothing: if the text cannot fit in the given rect
    at the specified font size and line height, it writes nothing at all and
    returns a negative number whose magnitude is the height shortfall (not -1).
    Check the return value. Options: reduce the font size; wrap onto more lines
    and grow the row height, shifting rows below and redrawing rules; widen the
    column by relayouting the whole table; use insert_htmlbox with CSS scaling
    to fit; or shorten the wording. Never ignore rc < 0 and assume partial text
    was drawn.
- id: pdf-cell-04
  answer: |-
    point is the baseline origin of the first character (x, y of the text
    baseline), with y measured downward from the top-left of the page. The
    top-left of a word bbox (bbox.y0) is near the top of the ascenders, above
    the baseline by roughly the font's ascent, so passing it shifts the new
    text upward by that amount: it will sit too high, misalign with the row,
    and may collide with the line/row above or fall outside the cell. Use
    span["origin"] from get_text("dict") for the baseline, or derive y from
    bbox.y0 + ascent / bbox.y1 - descent, and compute x from the desired right
    edge minus get_text_length for right-aligned values.
- id: pdf-relayout-01
  answer: |-
    Adding a row above Total pushes the Total row and everything below it down
    by one row height. You must: pick the new row height and x positions from
    the existing table geometry; redact/remove the Total row and lower content
    (or shift them down with page.show_pdf_page using a clip of the Total row
    and below); draw the new row's text, horizontal rules and shading at the
    insertion point; redraw the Total row at its new y with the recomputed total
    and original style; restore/reposition the rules and alternating row
    shading so the grid stays continuous and the table keeps its width and
    margins; and move any content below the table down, checking for page
    overflow. Apply redactions before restamping and verify the text layer and
    untouched pages.
- id: pdf-relayout-02
  answer: |-
    Redistribute the same total width (page width minus left/right margins)
    across one more column, keeping page size, margins and total table width
    fixed. Choose new column widths, measure the widest string of EVERY column
    with get_text_length against its new width, and shrink font or wrap
    deliberately where text no longer fits. Then redact the entire old table
    (text, rules, fills) and redraw the header fill, shading, rules and all
    cell text at the new x positions, applying redactions before restamping.
    The common mistake is to append a column to the right beyond the margin
    (overflowing the page) or to overlay/draw a new column without relayouting
    the old one, leaving stale text underneath, overlapping columns and broken
    rules.
- id: pdf-relayout-03
  answer: |-
    Acceptable only when the PDF is a simple, single-flow text document (plain report or draft), the source layout is not authoritative, and you can regenerate and visually check the whole result — e.g. a doc whose real source is DOCX/HTML and the PDF is just a stale export. Prefer regenerating from the authoring source rather than PDF→DOCX→PDF. Risks: converters are lossy and reflow everything — fonts and embedded subsets get substituted, line breaks and pagination shift on every page, table borders/shading/column widths change, headers/footers, page numbers, vector art, images, links, bookmarks, metadata, annotations, form fields and digital signatures can be dropped or mangled. You lose the guarantee that untouched pages stay untouched, and silent content loss or duplication is common. Do not use this route for invoices, contracts, signed or regulated documents. If you must, keep the original, compare text layer and page-by-page renders before/after, and get explicit sign-off on the visual diff.
- id: pdf-relayout-04
  answer: |-
    Collect the bounding boxes of all existing content and test your candidate rect against them with padding. Use `page.get_bboxlog()` (text, image, path, link, annot boxes in one list), plus `page.get_text("dict")`/`"words"`, `page.get_drawings()`, `page.get_image_info(xrefs=True)` and `page.find_tables()`; also check `page.annots()`, `page.widgets()`, `page.links()`, header/footer bands and margins. Test intersections via `Rect.intersects` / `candidate & bbox`. Because new PDF content is appended on top, any intersection means you cover existing content. Separately measure the space you need: text widths with `pymupdf.get_text_length()` or `Font.text_length()`, line heights, row heights and cell padding, and compare that height to the vertical gap between surrounding blocks. As a cross-check, render the page to a pixmap and inspect non-white pixels in the candidate area (catches filled/vector art that bbox lists may miss).
- id: pdf-tblins-01
  answer: |-
    Way 1 — direct PyMuPDF drawing: find a free rect, then draw the header fill (`page.draw_rect(rect, color=None, fill=...)`), outer border and interior rules with `page.draw_line()` (or one `Shape` object with `draw_rect`/`draw_line` and `finish()`), and place each cell's text with `page.insert_textbox(cell_rect, text, fontsize=..., fontname=..., color=...)` using `pymupdf.sRGB_to_pdf(span["color"])` to match document colors. Check every `insert_textbox` return value; a negative number means no text was written.
    Way 2 — offload layout: build the 3-row table as an HTML `<table>` with inline CSS borders/padding/background and call `page.insert_htmlbox(rect, html, css=...)`, which handles cell wrapping and row heights; alternatively generate the table in ReportLab as a one-page PDF and composite it with `page.show_pdf_page(rect, src_doc, 0)`. Avoid inserting the table as a raster image unless text searchability is irrelevant. In both ways verify no bbox overlaps and assert the new text appears in the saved file's text layer.
- id: pdf-tblins-02
  answer: |-
    Sample the existing page first: `page.get_text("dict")` gives span `font`, `size`, `color`, `flags`, `origin` and `bbox`; `page.get_drawings()` gives rule widths, stroke colors and header fill colors. Convert sRGB int colors with `pymupdf.sRGB_to_pdf()`, not `sRGB_to_rgb()`. Reuse matching font names (or `hebo`/`helv` base-14 for Helvetica, or embed a full TTF), align to existing margins/column edges, and copy cell padding, alignment and line leading.
    Draw in order: background fills first, then grid rules, then text, with `overlay=True`; never lay a white box over content you wanted to keep. Check every `insert_textbox` result for `rc < 0` (all-or-nothing overflow) and fix by shrinking font, widening the column, growing the row or wrapping. Round coordinates to avoid hairline gaps between adjoining rules, keep `keep_proportion=True` for any image, and confirm visually via a render-diff plus a text-layer check on the saved file that new text is present and nothing old is covered.
- id: pdf-tblins-03
  answer: |-
    Options: (1) Reflow locally — redact/remove the paragraph(s) below the insertion point, then re-insert them shifted down using their measured bboxes, fonts, sizes, colors and leading (`insert_textbox`), leaving a gap for the table; preserve grid/fills with `graphics=PDF_REDACT_LINE_ART_NONE, images=PDF_REDACT_IMAGE_NONE` where needed. Note the re-inserted text is appended at the end of the content stream, so reading order/copy-paste order changes. (2) Move the table to the next page, an already-inserted page, or an appendix, with a "see table on page N" note in place. (3) Reclaim space instead of adding it: reduce padding/font slightly in the new table, tighten excessive inter-paragraph spacing, or widen columns to reduce wrapping. (4) Rebuild the whole page or section from the authoring source (DOCX/HTML) when heavy reflow is needed, accepting that the entire page changes and must be re-verified. Never simply overlay the table on top of the paragraphs.
- id: pdf-imgrep-01
  answer: |-
    Find the logo's xref and rect with `page.get_image_info(xrefs=True)` or `page.get_images(full=True)`. Simplest, when the xref is used only for that logo: `page.replace_image(xref, filename="new_logo.png")` — it needs no matching pixel dimensions or colorspace and keeps the existing placement rect, so choose a PNG with the same aspect ratio or the logo will be distorted. For a single occurrence of a shared xref, isolate it instead: `page.add_redact_annot(rect, fill=...)`, `page.apply_redactions(images=PDF_REDACT_IMAGE_PIXELS, graphics=PDF_REDACT_LINE_ART_NONE)` if surrounding rules must stay, then `page.insert_image(rect, filename="new_logo.png", keep_proportion=True)`.
    Catch with shared images: `page.replace_image(xref, ...)` changes every use of that xref (all pages, or multiple spots on one page). Save as a full (non-incremental) save with `garbage=4, deflate=True` so the old image stream is dropped; incremental saves leave the old bytes recoverable. Verify aspect ratio and `get_image_info()` in the reopened file.
- id: pdf-imgrep-02
  answer: |-
    The old logo is still in the PDF. `insert_image` only draws a new image XObject on top; the previous image stream, its resource entry and its content-stream draw operator remain, so the file grows, `get_images()`/`extract_image()` still expose the old logo, and any tool that strips overlays, re-renders without the new layer, or extracts images recovers it. It also leaks through if the new PNG has transparency, does not exactly cover the rect, or has a different aspect ratio, and a later fill or annotation can cover the new image. If the old logo is confidential, this is a failed redaction. Fix: use `page.replace_image(xref, filename=...)` when the xref is exclusive to the logo, or redact the rect with `apply_redactions(images=PDF_REDACT_IMAGE_PIXELS)` and then insert the new image, followed by a full save with `garbage=4` (not incremental). Verify the old xref/content is gone by checking decompressed streams and the extracted text/image list.
- id: pdf-imgrep-03
  answer: |-
    `page.get_images()` lists image XObjects referenced directly by the page; a visible logo can be something else: vector/path art (check `page.get_drawings()`), styled text or a symbol/dingbat font (check `page.get_text("dict")`), an inline image in the content stream (`BI ... ID ... EI`, which `page.get_image_info(xrefs=True)` reports with `xref=0`), an image inside a Form XObject, pattern or annotation appearance stream (`/AP`), or an inherited resource from a parent Pages node. Use `page.get_bboxlog()` to see what content types occupy the logo region, `page.get_image_info(xrefs=True)` for all image rects, `page.get_xobjects()` / `doc.xref_object()` to walk Form XObjects, `page.annots()` for stamp appearances, and `page.read_contents()` for inline images; crop a render of the logo rect to confirm what you are targeting. Replace accordingly: for XObject images use `replace_image(xref, ...)`; for inline/form/vector/text logos redact the rect with appropriate `images`/`graphics` flags (e.g. `PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED` for vector logos whose paths extend past the box) and insert the new PNG, or rewrite the specific XObject/content stream. Save non-incrementally and re-check.
- id: pdf-imgins-01
  answer: |-
    Read the PNG dimensions first: `pix = pymupdf.Pixmap("signature.png")`, then `h = 150 * pix.height / pix.width` so the rect has the exact aspect ratio (150pt wide, `h` tall). Get `page = doc[0]` and `r = page.rect` (already accounts for rotation). Pick a margin `m` consistent with the document (e.g. 36pt) and compute `rect = pymupdf.Rect(r.x1 - m - 150, r.y1 - m - h, r.x1 - m, r.y1 - m)`. Check that `rect` does not intersect any existing content from `page.get_bboxlog()`, `get_text("words")`, `get_drawings()` and `get_image_info()`; if it does, move it up or shrink the width until free. Insert with `page.insert_image(rect, filename="signature.png", keep_proportion=True, overlay=True)` (pass `pixmap=pix` if you already loaded it). Alpha in the PNG is handled via an SMask. Afterwards assert the page's extracted text is unchanged and render the bottom-right corner to confirm placement.
- id: pdf-imgins-02
  answer: |-
    Insert the image once and reuse its xref on every page: `xref = doc[0].insert_image(rect0, filename="logo.png")`, then for each remaining page `page.insert_image(rect, xref=xref)` (with `keep_proportion=True, overlay=True`). That writes one shared image stream plus tiny content-stream draw operators and resource references, instead of 200 embedded copies. If the PDF already contains duplicated identical image streams, save with `garbage=4, deflate=True` — garbage levels 0-3 keep the duplicates, level 4 merges identical streams; do a full save, not incremental, so old copies are removed. Verify by checking `page.get_images(full=True)` across pages resolves to one xref and that file size stays near one image.
- id: pdf-imgins-03
  answer: |-
    Likely causes: `overlay=False` (or the image was inserted before existing content) so a filled background box, path or later stream operator covers it; an overlapping fill/annotation/widget drawn on top; wrong rect — off-page, outside the visible `cropbox`, zero/negative dimensions, pixel而不是 point coordinates, or unaccounted page rotation (`page.rect` vs unrotated mediabox coordinates); `keep_proportion=True` inside a mismatched rect shrinking it to a sliver; transparent, blank-white, corrupt or unsupported image data; clipping paths or optional content (OCG) hiding it; or you never saved / saved to another path / the viewer still shows the cached old file. Diagnose on the reopened file: check `page.get_image_info(xrefs=True)` for the new rect and `page.get_bboxlog()` for draw order, render with `page.get_pixmap()` to distinguish a PDF problem from a viewer problem, and re-insert with `overlay=True` after any background fill (or redact the fill first).
- id: pdf-fonts-01
  answer: |-
    A subset font (`AAAAAA+Georgia`) embeds only the glyphs and `/ToUnicode` mapping for characters already used in the document. New letters have no glyph or CMap entry, so PyMuPDF cannot encode them with that font — insertion fails, characters are dropped/mapped to `.notdef` (tofu), or render as wrong glyphs, and copy-paste breaks. Do not reuse the subset for new characters. Instead embed a full font file that contains the needed glyphs: `page.insert_font(fontname="georgia_full", fontfile="/path/to/Georgia.ttf")` (or pass `fontfile=` to `insert_textbox`/`insert_text`/`Font`), then use that font name for the replacement text and save with `subset_fonts()` / `garbage=4` so PyMuPDF builds a subset that now includes the new glyphs. Check `pymupdf.Font(fontfile=...).has_glyph(ord(ch))` first; for plain Latin, a base-14 font such as `helv`/`tiro` works without embedding. If no suitable licensed font file is available, rebuild the PDF from its authoring source.
- id: pdf-fonts-02
  answer: |-
    Helvetica regular is `"helv"` (alias `"Helvetica"`, `"Helv"`) and Helvetica-Bold is `"hebo"` (alias `"Helvetica-Bold"`, `"HeBo"`). The other base-14 short names are `heit`/`hibo` (Helvetica Oblique/BoldOblique), `tiro`/`tibo`/`tiit`/`tibi` (Times), `cour`/`cobo`/`coit`/`cobi` (Courier), `syma` (Symbol) and `zadb` (ZapfDingbats). Base-14 fonts are not embedded; they rely on standard encodings (WinAnsi/Latin-1 for Helvetica, Times, Courier) and on viewer-supplied substitutes. They lack glyphs for non-Latin scripts (Cyrillic, CJK, Arabic, Hebrew, Devanagari), Greek outside Symbol, emoji and many special/typographic symbols — such characters are dropped, substituted or raise errors, and exact appearance is not guaranteed. For those, embed a full TTF/OTF with `insert_font(fontfile=...)` and subset on save.
- id: pdf-fonts-03
  answer: |-
    Read the original cell's spans with `page.get_text("dict")` (`font`, `size`, `color`, `flags`, `origin`, `bbox`) or `page.get_texttrace()` (per-character `font`, `size`, `color` as 0-1 floats, `flags`, `origin`, `bbox`). In `flags`, bit 4 (16) means bold, bit 1 (2) italic, bit 3 (8) serifed; `page.get_fonts(full=True)` plus `doc.xref_object(xref)` show `/BaseFont` and `/FontDescriptor /Flags /FontWeight`. Weight often disappears because you inserted with a default `helv` instead of a bold font, or because the original was an embedded bold subset you cannot reuse for new glyphs. Match by loading a full bold font file of the same family (`insert_font(fontname="hebo"` for Helvetica-Bold, or `fontname="georgia_bold", fontfile=...`), setting `fontsize=span["size"]`, `color=pymupdf.sRGB_to_pdf(span["color"])`, and positioning from the span's `origin` (baseline) / `bbox` rather than guessing. Bold text is also often slightly wider — measure with `get_text_length()` to avoid overflow. Re-extract with `get_texttrace()` on the saved file to confirm font/size/flags/color match.
- id: pdf-verify-01
  answer: |-
    Reopen the saved file from disk — never trust the in-memory `doc` — and assert on the saved artifact. Check page count is unchanged, extract the text layer (`page.get_text()`, `"words"` or `"dict"`) and assert the old value is gone and the new value present inside the expected cell bbox, with matching span font, size, flags and color (`pymupdf.sRGB_to_pdf` expected color). Check `page.get_drawings()` for intact grid/fills and `page.get_bboxlog()` for unexpected overlays. Assert every untouched page's extracted text is byte-for-byte unchanged, and metadata, bookmarks, links and form fields survived. Render before/after pixmaps and diff them, expecting changes only in the edited region, plus a visual check of that region. A render alone cannot prove an overlay is not hiding old text, so the text-layer assertions are essential; a raw byte search cannot find text inside compressed streams — inspect extracted text or decompressed `doc.xref_stream()` contents instead.
- id: pdf-verify-02
  answer: |-
    No. Incremental save appends new objects and an updated xref section to the existing bytes; it never rewrites or reclaims the original objects. Redaction removes the row's text from the page content stream, but the old content stream (and any associated font/image data) remains in the earlier part of `same.pdf` and is recoverable with forensic tools, `strings`, or by parsing the old object versions. `garbage=4` in an incremental save does not purge that earlier history. To actually remove it, do a full save to a new path with `garbage=4, deflate=True` (e.g. `doc.save("clean.pdf", garbage=4, deflate=True)`), then atomically replace `same.pdf` after verification; also confirm `page.apply_redactions()` was really called (adding redaction annotations alone does nothing). Verify by scanning all decompressed streams (`for xref in range(1, doc.xref_length()): doc.xref_stream(xref)`), metadata and attachments for the confidential text, and check that page count and other pages' text are unchanged.
- id: pdf-verify-03
  answer: |-
    Work on a copy, never overwrite `invoice.pdf` in place: save to a temp/new file, verify it, then replace atomically; keep the original and a checksum as backup and audit record. Confirm you are authorized to alter a financial document and that no digital signature is present — editing breaks signatures, so check signature status before and warn the user. Inspect the file first for encryption, form fields, annotations, links, JavaScript, embedded files and XFA; do not scrub JavaScript, remove attachments or strip anything unasked, and do not follow `/Launch` or `/URI` actions or execute document content. Keep parsing in an updated, sandboxed library on a trusted copy, since malformed PDFs can exploit parsers. Restrict changes to the requested region: assert page count, untouched pages' text, metadata, bookmarks and widgets are unchanged; for confidential removals use real redaction plus non-incremental `garbage=4` save and scan decompressed streams for residue. Clean up or securely remove temporary copies that contain sensitive data.
- id: pdf-verify-04
  answer: |-
    "done" only proves the script reached its last line; most PDF edit failures do not raise exceptions. `insert_textbox` returns a negative shortfall and writes nothing when text does not fit; `apply_redactions()` removes nothing if the annotation rect is wrong or was never applied; `insert_image` can be invisible (wrong rect, outside cropbox, rotation, `overlay=False`, under a background fill); `find_tables()` can return no table or wrong cells (flat `table.cells` is column-major, so `r*cols+c` picks the wrong cell); a subset font can lack the new glyphs; `replace_image` can change the wrong occurrences; and you can save to the wrong path, forget to save, or use incremental save and leave old data recoverable. Wrong color conversion (`sRGB_to_rgb` instead of `sRGB_to_pdf`) or wrong coordinate assumptions can also produce bad output without a crash. Evidence requires post-save assertions: reopen the file, check extracted text (old gone, new present, correct bbox/font/color), check drawings/images, assert page count and untouched pages' text unchanged, render-diff the edited page, and check metadata/bookmarks/forms.
