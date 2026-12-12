# pdf knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: pdf-model-01
  answer: |
    A PDF has no "table" object. What's actually stored is a sequence of content-stream
    operators: positioned text-showing ops (Tj/TJ/'/") for the cell glyphs, plus vector
    graphics ops (re/m/l/c ... S/f) for the ruled lines and any cell fills/shading. A
    "table" is only an emergent arrangement of that text and those drawings at fixed
    coordinates. Implication: there is no row object to delete. To "delete the third row"
    you must (a) identify which text spans and which drawing ops belong to that row,
    (b) remove them (redaction or content-stream surgery), and (c) manually re-lay-out the
    remaining content, because PDF has no reflow. It's a reconstruction, not a structural edit.

- id: pdf-model-02
  answer: |
    Drawing a white rectangle over text only hides it visually. The original glyphs remain
    in the content stream underneath, so the text is still selectable, still extractable by
    text tools, still searchable, and still recoverable by anyone who strips the overlay.
    It's also fragile (the cover can be moved/removed) and a real privacy/security problem
    for "confidential" data. The correct approach is true removal: a redaction annotation +
    apply_redactions() (or direct content-stream editing) so the glyphs are actually deleted
    from the file, not merely painted over.

- id: pdf-model-03
  answer: |
    Several reasons: (1) Content streams are usually compressed (FlateDecode), so a plain
    byte search of the raw file won't find "22.50" at all. (2) Even after decompressing, the
    literal ASCII may not appear: subset fonts encode characters as glyph IDs, so the bytes
    aren't "22.50"; the number may be split across multiple show-text ops with kerning
    (TJ arrays interleaving digits with positioning numbers); and string escaping differs.
    (3) A naive replace changes the byte length, which breaks the xref/object offsets unless
    the whole file is rebuilt, and you can corrupt unrelated streams or hit the wrong match.
    So byte-level search-replace is unsafe; use proper text extraction/editing (or at least
    decompress, locate within the correct stream, and rebuild offsets).

- id: pdf-model-04
  answer: |
    PyMuPDF uses a top-left origin with y increasing downward; raw PDF user space uses a
    bottom-left origin with y increasing upward. So to convert PyMuPDF -> raw PDF you flip
    y (y_pdf ≈ page_height - y_pymupdf), with x otherwise unchanged. /Rotate: PyMuPDF already
    applies the rotation, so its coordinates match what you see on screen, whereas raw PDF
    user space is unrotated — you must account for the rotation when translating to raw
    content-stream coordinates. CropBox offset from MediaBox: PyMuPDF's page.rect / get_text
    coordinates are expressed relative to the (rotated) CropBox top-left, while raw PDF
    coordinates are absolute in MediaBox space, so there's an origin offset by the CropBox's
    position. Exact handling depends on rotation + crop origin; when writing raw content
    streams you must compose the page's CTM/CropBox transform rather than assume a simple flip.

- id: pdf-locate-01
  answer: |
    Use PyMuPDF's table finder: tabs = page.find_tables(); then for each tab you get tab.bbox
    (whole table) and tab.cells (a list of per-cell bounding boxes), plus row_count/col_count
    and extract(). Row bounding boxes aren't always a first-class attribute depending on
    version, so derive them by grouping tab.cells by vertical position (cluster cells whose
    y-ranges overlap into rows). If the table has no drawn rules (find_tables relies on
    lines/whitespace), fall back to page.get_drawings() to read the vector line/rect ops and
    cluster them into row/column boundaries yourself.

- id: pdf-locate-02
  answer: |
    search_for("Widget C") returns only the bounding box(es) of the matched glyph runs — i.e.
    where those specific characters are. That is not the row: a row spans the full table
    width, includes padding, cell borders, and possibly other cells/empty cells, and the text
    bbox excludes the ruled lines and shading that define the row region. So the text bbox
    under-describes what to remove. To get the full row region, use page.find_tables() and take
    the row's bbox (or the union of that row's cells / the horizontal band between the row's
    top and bottom rules), then redact that band — not just the text hit.

- id: pdf-locate-03
  answer: |
    Read span-level detail with page.get_text("dict"). Each span dict carries: "font" (font
    name), "size" (font size in points), "color" (an integer — convert to RGB), "origin" (the
    baseline start point), "flags" (bit flags incl. bold/italic/serif/monospace), and "bbox".
    So you can read font, size, colour and the baseline (origin) of the existing text and
    reproduce it. Use "rawdict" if you need per-character glyph info. Match the new text to the
    original span's font/size/color/baseline.

- id: pdf-locate-04
  answer: |
    Get column boundaries from the table structure: page.find_tables() gives tab.cells /
    column positions (and the table bbox), from which you read each column's left/right x.
    For where a right-aligned number actually ends, read the text geometry: page.get_text
    ("words") or ("dict") gives each word/span bbox; the number's right edge is the bbox x1
    (and "origin" gives the baseline). For right alignment the original number's x1 is the
    alignment target — align the new value's right edge to that same x (or to the column's
    right boundary), so edited values line up with the existing ones.

- id: pdf-rowdel-01
  answer: |
    1) Open the doc; locate the table with page.find_tables() and identify the target row's
    bbox (and its cells). 2) Remove the row's content with a redaction annotation over the row
    band + page.apply_redactions() (tune graphics/images flags so you don't destroy adjacent
    rules/shading — see pdf-rowdel-02). 3) Rows below must move up by the deleted row's height:
    PyMuPDF has no reflow, so capture the region below (e.g. render it, or use
    page.show_pdf_page(..., clip=...) to copy it) and re-place it shifted up by the row height,
    after redacting its original location. 4) Redraw/extend the table's vertical rules and the
    row separators to the new geometry. 5) Recompute and update the Total (and any subtotal/
    tax) that the deleted row contributed to. 6) Re-verify by re-extracting text and rendering.
    Note: the shift-and-redraw step is the fiddly part and is an approximation of true reflow.

- id: pdf-rowdel-02
  answer: |
    apply_redactions() by default doesn't only remove text — it also acts on images and vector
    graphics. The default arguments remove covered image pixels and remove line-art/graphics
    that are (fully) covered by the redaction rectangle (exact constant names/defaults vary by
    version: images=PDF_REDACT_IMAGE_PIXELS-ish, graphics=remove-if-covered). Why it matters
    for a table: the redaction rect over a row/cell can overlap the table's ruled lines and any
    cell shading/background image, so the defaults may erase borders or fill that you wanted to
    keep, or damage an adjacent image. If you only want the text gone, pass graphics=0 /
    images=0 (PDF_REDACT_LINE_ART_NONE / PDF_REDACT_IMAGE_NONE) to preserve the rules and
    shading, and size the rect tightly.

- id: pdf-rowdel-03
  answer: |
    There's no native "move region up" reflow op, but you can relocate an existing region while
    preserving its exact appearance using page.show_pdf_page(): it stamps a (clipped) region of
    a source PDF page into a target rect. Practical trick: use the same document/page as the
    source, clip= the region below the deleted row, and a target rect shifted up by the row
    height; then redact the original region. Because show_pdf_page copies the actual content
    (it re-renders/embeds that region), the appearance is preserved rather than re-typed. It's
    still a copy-and-redact operation, not a true in-place transform, but it avoids re-typesetting.

- id: pdf-rowdel-04
  answer: |
    Besides the row itself: the Total/subtotal and any computed values (tax, discount, grand
    total) that included the deleted row; any "N items"/row-count labels; the table's bottom
    border and vertical rule lengths if the table height changed; and anything below the table
    that shifts. If removing the row (and shifting content) pushes material across a page
    boundary, page breaks and possibly page numbering/footers change. Also any cross-references
    or narrative text elsewhere that mention the deleted item, and the document's extracted-text
    consistency (so the removed value isn't still searchable).

- id: pdf-cell-01
  answer: |
    1) Locate the old number: page.search_for("22.50") or get_text("words")/find_tables to get
    its bbox. 2) Read its style from get_text("dict"): the span's font, size, color and origin
    (baseline). 3) Remove the old value with a tight redaction rect + apply_redactions()
    (graphics/images flags tuned to keep borders). 4) Insert the new value right-aligned: use
    the baseline origin point and insert_text at the same y-baseline, choosing an x so the new
    text's right edge matches the old bbox x1 (or the column's right edge); or use
    insert_textbox over the cell rect with align=right. Match font (a bold/regular variant of
    the same family, or base-14 Helvetica if the subset font can't take new glyphs), size and
    color from the original span. 5) Re-open, re-extract text and render to verify alignment
    and that the old value is gone.

- id: pdf-cell-02
  answer: |
    apply_redactions removes every character whose bbox overlaps the redaction rectangle. So in
    a tight table you must size the rect to cover the target cell's text but stay within that
    cell's boundaries — not bleed into the neighbouring cell or the row above/below. Too large
    and you delete adjacent cells' text (and possibly hit their rules); too small and you miss
    part of the number, leaving stray glyphs. Best practice: derive the rect from the target
    text's actual bbox (from get_text) with a small margin, clipped to the cell box, and set
    graphics/images flags to 0 so you don't erase the table rules/shading around it.

- id: pdf-cell-03
  answer: |
    insert_textbox wraps text to the rect's width and tries to fit it vertically; if it doesn't
    fit it does not silently overflow happily — it returns a value indicating the overflow
    (a negative number meaning the text did not fit / how much space is missing; the exact sign
    convention has varied across versions, so check the returned float). It may also clip what
    doesn't fit. Options when the new text is longer than the column: reduce the font size
    (fit-to-width), widen the rectangle/column, allow it to wrap onto multiple lines (taller
    rect), use a more condensed font, or truncate/abbreviate. Always inspect the return value
    and render to confirm the text actually fits.

- id: pdf-cell-04
  answer: |
    In insert_text(point, text), point is the baseline origin — the lower-left anchor where the
    first character's baseline sits (in PyMuPDF's top-left-origin coords), not the top of the
    text. If you pass the top-left corner of the old word's bbox, the text is drawn with its
    baseline at that top point, so the glyphs hang below it and land roughly one ascent too low
    — overlapping the row below and misaligned with the rest of the table. Use the baseline
    "origin" from the original span (get_text("dict")) as the point, not the bbox top-left.

- id: pdf-relayout-01
  answer: |
    Adding a row above the Total row pushes everything from the insertion point downward by the
    new row's height: the Total row (and any rows/content below the table) must move down; the
    table's vertical rules must be extended down to the new bottom, and a new horizontal rule
    drawn to separate the new row from the Total; the table's bottom border moves down. If the
    new row contributes to the total, the Total value must be recomputed. If the page runs out
    of vertical space, the overflow (Total row and/or content below) may be pushed to the next
    page, changing pagination. So: shift Total-and-below down, draw the new row + its rules,
    extend the verticals, update the total, and re-check page fit.

- id: pdf-relayout-02
  answer: |
    Correct approach: there's no spare horizontal space (the table already spans margin to
    margin), so you must re-layout the table — recompute all column widths (narrow existing
    columns, or reduce margins) so the new column fits within the same outer width, then redraw
    the rules and re-position/re-align every column's text (especially right-aligned numbers)
    to the new boundaries. Common mistake: just drawing the new column and its text on top,
    which overflows the page margin or overlaps existing columns; or adding the column without
    moving the right border and without re-aligning the other columns, leaving the table
    visually broken. The fix is a full re-width/re-layout, not an overlay.

- id: pdf-relayout-03
  answer: |
    Acceptable when: the PDF is simple, the round-trip is a one-off, exact fidelity/pagination
    isn't critical, and you can visually verify the result — e.g. heavy re-layout that would be
    painful via direct PDF surgery. Risks: conversion is lossy — fonts get substituted, precise
    positions/spacing change, tables re-flow, images/vector art and colors shift, page breaks
    and pagination change, and annotations/form fields/bookmarks/metadata may be lost or altered.
    The regenerated PDF may not match the original design or page count, which is unacceptable
    for legal/signed/form documents or anything where exact appearance, pagination, or embedded
    structure matters. Always compare before/after visually and check pagination if you use it.

- id: pdf-relayout-04
  answer: |
    Measure what's already occupied, then look for gaps. Collect the bounding boxes of all
    content on the page: page.get_text("blocks") or ("dict") for text, page.get_drawings() for
    vector graphics, and page.get_image_info()/get_images() for images. Take the union/each rect
    and compare against page.rect (the usable page/CropBox area) and your margins. Empty bands
    are the vertical/horizontal ranges not intersected by any occupied rect. Before placing new
    content, assert its rect doesn't intersect any existing occupied rect (and respects margins).
    This tells you whether there's room to grow the table or place new content without overlap.

- id: pdf-tblins-01
  answer: |
    Way 1 — draw it manually: compute a free rect, then use page.draw_line()/draw_rect() for the
    rules and borders and page.insert_text()/insert_textbox() for the header and the two rows'
    cell text, computing each cell's coordinates. Full control over position and style.
    Way 2 — render it from markup or copy it in: use page.insert_htmlbox(rect, "<table>...")
    (available in newer PyMuPDF) to render an HTML table directly into the free rect; or build
    the table in a separate/temp PDF and stamp it in with page.show_pdf_page(rect, src, pno,
    clip=...). Both avoid hand-computing every rule. (insert_htmlbox/show_pdf_page are
    version-dependent — verify availability.)

- id: pdf-tblins-02
  answer: |
    Read the existing table's style and match it: get the font, size, color and baseline from
    get_text("dict") spans, and the line/rect stroke width and color from page.get_drawings().
    Then draw the new table with the same font/size/color, the same rule thickness and color,
    the same cell padding and row heights, and align it to the existing column boundaries and
    page margins so it lines up with the rest. Avoid glitches by: first confirming free space so
    you don't overlap existing content; drawing rules with matching graphics state (so
    anti-aliasing/weight look consistent); and keeping coordinate precision consistent. Match
    header shading/fill if the original has it.

- id: pdf-tblins-03
  answer: |
    With no gap there, you have to create space or move the table. Options: (1) Shift the lower
    paragraph (and everything below) down by the table's height to open a gap — in PDF this
    means redacting/re-inserting the shifted content, which PyMuPDF can only approximate (no
    true reflow). (2) Relocate the table to where there IS space — e.g. after the paragraph, in
    a margin/side area, or as a footnote. (3) Put the table on a new page / force a page break.
    (4) Slightly reduce surrounding spacing or font size to free a line (least desirable). If the
    layout truly can't accommodate it without reflow, the honest answer is that you must re-flow
    the page or place the table elsewhere.

- id: pdf-imgrep-01
  answer: |
    Find the image: page.get_images() / page.get_image_info(xrefs=True) to get its xref and the
    rect it's drawn in. The catch: an image is an XObject referenced by xref, and the SAME xref
    can be shared by multiple pages and multiple placements on a page. So replacing the image
    object's stream changes EVERY place that xref is used — not just this logo instance.
    Approach: if the image is used only once, replace its stream (Document.update_stream(xref,
    new_png); newer PyMuPDF may expose Page.replace_image) — but that's global to the xref. To
    replace only this one placement without affecting others, you must give that placement a
    different image object (insert the new image to get a fresh xref and redirect just this
    placement's reference), or cover-and-insert (which leaves the old data in the file). Decide
    based on whether the xref is shared.

- id: pdf-imgrep-02
  answer: |
    Visually it looks replaced, but the old logo is still underneath and still in the file. The
    old image object was never removed, so it's still extractable/recoverable (a privacy problem
    if the old logo/data matters), the file didn't shrink (it grew), and if the new image has any
    transparency the old one shows through. It's an overlay, not a replacement. A true replace
    must remove or overwrite the underlying image object (replace its stream / drop the old
    reference), not just paint a new image on top.

- id: pdf-imgrep-03
  answer: |
    If get_images() shows nothing but a logo is visible, likely causes: (a) it's vector art, not
    a raster image — check page.get_drawings(); (b) it's an inline image (BI/ID/EI inside the
    content stream) rather than an XObject, which get_images() (XObject-based) may not list;
    (c) it lives in a nested Form XObject or an annotation appearance; (d) it's a pattern/shading
    or actually text. To find it: inspect page.get_drawings() for vector, get_image_info
    (xrefs=True) for XObjects, and scan the content stream for inline-image operators or Do
    calls. To replace: vector -> redraw over it; XObject -> replace its xref stream; inline ->
    requires content-stream editing (harder). Identify the mechanism first, then choose the
    matching replacement method.

- id: pdf-imgins-01
  answer: |
    1) Get the PNG's pixel dimensions (e.g. fitz.Pixmap or PIL) to know its aspect ratio. 2)
    Target width = 150 pt, so height = 150 * (h/w) to keep the ratio. 3) Compute a bottom-right
    rect inside the margins: x1 = page.rect.x1 - right_margin, y1 = page.rect.y1 - bottom_margin;
    x0 = x1 - 150; y0 = y1 - height. 4) Check it doesn't overlap text/graphics: get the occupied
    bboxes (get_text blocks, get_drawings, get_image_info) and ensure the rect doesn't intersect
    them; if it does, move it up/left or pick another free spot. 5) Insert with
    page.insert_image(rect, filename="sig.png", keep_proportion=True) — keep_proportion preserves
    the aspect ratio within the rect. Render to verify placement.

- id: pdf-imgins-02
  answer: |
    The growth means the image bytes are being embedded once per page instead of shared. The fix
    is to embed the image a single time and reference the same XObject (xref) from every page:
    add the image object once, then for each page put that xref into the page's
    /Resources/XObject and draw it with a "Do" operator in the page's content stream, so all 200
    pages point at one stored image. (Some PyMuPDF versions dedup identical images by content
    hash, but if you're seeing 200 copies it isn't happening here.) Alternatively, apply it as a
    single shared watermark/overlay XObject. Verify by checking that the xref count/ image
    objects didn't multiply (get_images / inspect object count) and that file size stayed small.

- id: pdf-imgins-03
  answer: |
    Likely causes: (1) Draw order / overlay flag — insert_image(overlay=False) or content drawn
    after the image puts a filled box on top of it (later PDF content paints over earlier).
    (2) The rect is off-page, zero-sized, or keep_proportion collapsed it to nothing/invisible.
    (3) The image has an alpha/soft mask or is white-on-white so it's effectively invisible.
    (4) A clipping path or an opaque annotation/Form XObject covers it. (5) The image stream is
    corrupted or the xref points to wrong/empty data. (6) It was inserted on a different page
    than expected. Check overlay=True, confirm the rect is on-page and non-zero, inspect masks,
    and look for later fills/clipping covering the region.

- id: pdf-fonts-01
  answer: |
    "AAAAAA+Georgia" is a subset: only the glyphs actually used in the document are embedded in
    the font program. If you change an item name to text containing letters that never appeared
    anywhere, those glyphs simply aren't in the embedded subset, so reusing that font can't render
    them — they come out blank/.notdef or cause an error, and PyMuPDF can't easily add new glyphs
    to an existing subset. What to do: don't reuse the subset font for new characters. Use a font
    that contains the needed glyphs — either a full (non-subset) font, a base-14 font for Latin
    text, or embed a new font that covers the required characters. Match family/weight/size as
    closely as possible while ensuring the glyphs exist.

- id: pdf-fonts-02
  answer: |
    Base-14 names in PyMuPDF: Helvetica regular is "helv"; Helvetica-Bold is "hebo" (the full
    names are Helvetica / Helvetica-Bold). (Related: heit/hebi oblique/bold-oblique, plus Times,
    Courier, Symbol, ZapfDingbats families.) Limitation: base-14 fonts use the standard PDF
    encodings (essentially WinAnsi/Latin) and only cover Western/Latin characters. They have no
    glyphs for non-Latin scripts (Cyrillic, Greek, CJK, Arabic, etc.) or many special characters,
    so text containing those won't render correctly (missing/notdef). For such content you must
    embed a font that actually contains the needed glyphs.

- id: pdf-fonts-03
  answer: |
    Detect the original style from get_text("dict"): the matching span gives "font" (name often
    includes the weight, e.g. "...-Bold"), "size", "color", and "flags" (bit flags where a bold
    bit is set). Read those before editing. Then match: pick a bold variant of the same family
    (or base-14 "hebo" Helvetica-Bold if the exact font isn't available), set fontsize to the
    span's "size", set the color to the span's color, and insert at the span's baseline origin so
    weight/size/position line up. If the original was a subset font that can't take the new
    glyphs, substitute the closest available bold font at the same size rather than forcing the
    subset. Verify by rendering and comparing to the neighbouring header cells.

- id: pdf-verify-01
  answer: |
    Don't trust that the script ran — inspect the produced file. Re-open the saved PDF and:
    (1) re-extract text (page.get_text) to confirm the new value is present and, for redactions,
    that the old/removed text is no longer extractable (proves real removal, not just covering);
    (2) render the page to a pixmap (page.get_pixmap) and visually compare before/after (or a
    pixel diff) to confirm layout, alignment and that nothing overlapping/broken appeared;
    (3) search_for the new value and confirm the old one is absent; (4) check file integrity —
    it opens without errors, page count is right, and untouched pages are unchanged. Only when
    the reopened/rendered file shows the intended result is the edit verified.

- id: pdf-verify-02
  answer: |
    Not truly gone from the file. incremental=True appends an incremental update to the existing
    file and does NOT remove/overwrite the old objects — the original content stream (with the
    confidential row's text operators) is still physically present in the file bytes, just no
    longer referenced by the current page. So it won't display and won't come out of normal text
    extraction, but it's still recoverable by anyone who scans/decompresses the old streams. For
    a real redaction you must do a full, non-incremental save with garbage collection to a fresh
    file (e.g. doc.save("out.pdf", garbage=..., clean=True, deflate=True)) so the old data is
    purged/overwritten. Verify by extracting text from the saved file and by checking the raw
    bytes/old streams no longer contain it.

- id: pdf-verify-03
  answer: |
    Treat the original as read-only. Practices: (1) Work on a copy — copy invoice.pdf to a
    working file and edit that, never the original in place. (2) Keep a backup of the original
    before any edit. (3) Save results to a new, clearly-named file (e.g. invoice_edited.pdf)
    rather than overwriting, so you can compare and revert. (4) Avoid incremental saves for
    destructive/redaction edits — use a full save with garbage collection. (5) Verify the output
    (open, render, extract text) before considering it done. (6) Don't edit a file that's open/
    locked, and preserve the original for records/audit.

- id: pdf-verify-04
  answer: |
    A clean exit only proves the script didn't crash — not that the PDF is correct. "done" is just
    a print, not a validation. The script can succeed at running while producing a wrong result:
    drawing off-page or at wrong coordinates, using the wrong font/size, covering instead of
    truly redacting (old text still extractable), overlapping other content, misaligning
    right-aligned numbers, or writing to the wrong file. None of those raise exceptions. So you
    must validate the artifact itself: reopen the saved PDF, re-extract text, render it to an
    image, and compare against the expected result. Evidence of correctness comes from inspecting
    the output, not from the script's exit status.
```
