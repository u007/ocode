# deepseek-v4.1-flash — pdf answers (re-baseline 2026-12-20, communication_style off)

Closed-book, one fresh session per question; see the matching scorecard for provenance.

```yaml
- answer: "Assume a text-based PDF, unrotated horizontal text, and the number is its own text span in\
    \ a normal embedded or Base-14 font. If the table is a raster image, or the number is outlined/vector\
    \ paths, this method will not replace real text.\n\n1. Locate the exact span, not just the string.\
    \ “22.50” may occur elsewhere.\n\ndoc = fitz.open(\"in.pdf\")\npage = doc[0]\nspans = [s for b in\
    \ page.get_text(\"dict\")[\"blocks\"] if b[\"type\"] == 0\n         for l in b[\"lines\"] for s in\
    \ l[\"spans\"]]\nspan = next(s for s in spans if s[\"text\"].strip() == \"22.50\")\n\n# Better: constrain\
    \ the match to the target table-cell rectangle,\n# e.g. from page.find_tables(), or to a unique surrounding\
    \ label.\n\nold = span[\"text\"]                 # use exact text, including any spaces\nbb = fitz.Rect(span[\"\
    bbox\"])\norigin = fitz.Point(span[\"origin\"]) # baseline origin of the old span\nsize = span[\"\
    size\"]\nc = span[\"color\"]\ncolor = (((c >> 16) & 255) / 255.0,\n         ((c >> 8) & 255) / 255.0,\n\
    \         (c & 255) / 255.0)\n\n2. Find the font actually used by that span and reuse its embedded\
    \ font program. Match span[\"font\"] to page.get_fonts(full=True), ignoring a subset prefix such as\
    \ “ABCDEF+”. Extract it with doc.extract_font(xref), which returns (basefont, ext, subtype, buffer).\
    \ Build fitz.Font(fontbuffer=buffer). For a non-embedded Base-14 font, use the corresponding built-in,\
    \ e.g. fitz.Font(fontname=\"helv\") for Helvetica.\n\nVerify that the new characters exist in the\
    \ font:\n\nassert all(font.has_glyph(ord(ch)) for ch in \"54.00\")\n\nThis matters because embedded\
    \ fonts are often subsetted. If a needed glyph is missing, use a full matching font file, not a random\
    \ fallback. A fallback font will visibly change the look.\n\n3. Remove the old glyphs with a tight\
    \ redaction and no painting:\n\npad = 0.25  # keep this small; stay outside neighboring text and rules\n\
    r = fitz.Rect(bb.x0 - pad, bb.y0 - pad, bb.x1 + pad, bb.y1 + pad)\npage.add_redact_annot(r, fill=None,\
    \ cross_out=False)\npage.apply_redactions(\n    images=fitz.PDF_REDACT_IMAGE_NONE,\n    graphics=fitz.PDF_REDACT_LINE_ART_NONE,\n\
    \    text=fitz.PDF_REDACT_TEXT_REMOVE,\n)\n\nfill=None, or False in some versions, is important: the\
    \ default redaction fill is white and would paint a white patch over colored cell shading. images=NONE\
    \ and graphics=NONE prevent the redaction from deleting nearby images, table rules, or line art. On\
    \ older PyMuPDF versions that lack the graphics/text keywords, upgrade or explicitly check that table\
    \ borders were not removed.\n\n4. Insert the new number with the same font, size, color, and baseline,\
    \ aligned by its right edge. Right alignment in a PDF is based on the text advance width, not the\
    \ ink bounding box. Using the same font:\n\nright_x = origin.x + font.text_length(old, fontsize=size)\n\
    new = \"54.00\"\nnew_x = right_x - font.text_length(new, fontsize=size)\n\ntw = fitz.TextWriter(page.rect,\
    \ color=color)\ntw.append((new_x, origin.y), new, font=font, fontsize=size)\ntw.write_text(page, overlay=True,\
    \ render_mode=0)\n\norigin.y is already the baseline, so do not vertically center the text in the\
    \ redaction rectangle. If you had to substitute a different font whose metrics do not match the old\
    \ one, use the table cell’s right alignment anchor instead of origin.x plus the old advance, then\
    \ check the result visually.\n\n5. Save to a new file, reopen it, and check both text and appearance:\n\
    \ndoc.save(\"out.pdf\", garbage=4, deflate=True)\n\nConfirm that the old text is gone, the new span\
    \ has the expected baseline, size, font, and right-edge position, and that a rendered crop of the\
    \ cell shows no shift, clipping, white patch, or missing table border. Do not use an incremental save\
    \ if you want the old objects cleaned up.\n\nThis matches ordinary single-run filled text. Synthetic\
    \ bold via stroke, character spacing, horizontal scaling, rotation, or unusual color spaces are not\
    \ fully represented by the span dictionary; those cases need matching the raw text state or rebuilding\
    \ the cell, and should be checked visually."
  id: pdf-cell-01
- answer: 'Size it to the cell''s inner text region, slightly inset from the cell borders (or, better,
    to the union of the target characters'' bboxes, clipped to that cell) rather than to the full cell
    rectangle. Because any intersection between a character''s bbox and the rectangle removes that whole
    character, a full-cell rect in a tight table is risky: cell borders sit right against the glyphs,
    and ascenders, descenders, or italic overhang can touch or cross the ruling lines, so a rectangle
    spanning the full cell can clip neighbors'' bboxes and delete their text too. Conversely, since removal
    is per whole character on any overlap, the rect does not need to enclose the glyphs completely; it
    only needs to intersect every target character, so erring on the small side costs nothing. Keep it
    inside the whitespace/inside the glyph extents of the target text, and verify with text extraction
    afterward. If neighboring glyph bboxes themselves intrude into the cell and overlap the target glyphs,
    no rectangle can separate them, and you would need a different approach.'
  id: pdf-cell-02
- answer: 'When the wrapped text is taller than the rectangle, `insert_textbox` draws as many whole lines
    as fit from the top down, then stops. Overflowing lines are silently dropped: no exception is raised,
    the font is not shrunk, the box is not enlarged, and the text is not split across pages. It wraps
    at word boundaries (very long single words can overflow horizontally or be broken, depending on version).
    Check its return value: positive means that many lines did not fit; negative (or zero-ish) means everything
    fit, with the magnitude indicating spare room at the bottom (in line-height units; exact sign/magnitude
    convention varies slightly across versions, so test it). The lower-level `TextWriter.fill_textbox`
    returns a `(spare_height, unfulfilled_lines)` tuple, where `unfulfilled_lines` is the list of lines
    that were not placed, which is more explicit than the single float from `insert_textbox`.


    Your options: inspect the return value and enlarge the rectangle, shorten the text, or reduce `fontsize`
    (often in a loop or binary search until the return shows it fits); adjust `lineheight`, `align`, or
    `expandtabs` to change how much fits; use `TextWriter.fill_textbox` and take the unfulfilled lines
    to a second box, column, or page; use `insert_htmlbox` (which supports CSS and a `scale_low` factor
    to auto-shrink text to fit) or a `Story` for proper multi-page reflow; use `insert_text` for unbounded
    single-line placement with no wrapping; or pre-measure with font metrics (e.g. `Font.text_length`/`get_text_length`)
    and wrap and paginate yourself. I don''t know the exact numeric convention of the return value in
    every PyMuPDF version with certainty, so verify the sign and units against your installed version''s
    docs or a quick test.'
  id: pdf-cell-03
- answer: '`point` is the text origin — the bottom-left corner of the first character''s baseline (PDF
    text space), not the top-left of the text box. PyMuPDF draws the glyphs with the baseline at that
    point: ascenders rise above it (toward smaller y, since y grows downward), descenders fall below it.


    So if you pass the top-left corner of the old word''s bbox, you place the baseline at the top edge.
    The whole word then sits roughly one ascender height (about 0.7–0.8 × font size) too high: it floats
    above the old bbox, can collide with the line above, its descenders land where the old top edge was,
    and it no longer lines up with neighboring text on the same baseline. Two related mistakes usually
    come with it: using the bbox height as the font size (PyMuPDF''s fontsize is the em size, while a
    span bbox height usually includes ascent + descent, often 1.1–1.4× the font size, so the text comes
    out oversized), and expecting automatic fitting — `insert_text` does no wrapping or shrinking to the
    box (that''s `insert_textbox`).


    The correct fix is to take the baseline from the extracted text dict''s `span["origin"]` (and the
    size from `span["size"]`), or use `insert_textbox(old_bbox, ...)` if you want box-fitted placement.
    Using only the bbox, approximate the origin as `(x0 + small left side bearing, y1 − descender)` —
    roughly `y0 + ascender` — not `(x0, y0)`. Horizontal effects are minor (the origin is the first glyph''s
    advance start, which differs slightly from `x0` by the left side bearing).'
  id: pdf-cell-04
- answer: 'An embedded subset font contains only the glyphs that were used when the PDF was made; the
    “AAAAAA+” prefix marks it as a subset. It generally does not contain outlines, metrics, or character
    mappings for letters that never appeared in the original document. If you change the text to use new
    letters, those characters have no glyph in the embedded font, so the viewer may show blank boxes,
    wrong characters, or fall back to another font, and the edit may fail or produce invalid text extraction.


    You should obtain the full licensed font, embed a new subset that includes both the old and new characters,
    and update the text with that font and its proper encoding and width information. Alternatively, replace
    the affected text with a different fully embedded font that contains all required glyphs. Do not simply
    reuse the old subset font for new characters; verify the result renders and extracts correctly and
    that the font license permits embedding.'
  id: pdf-fonts-01
- answer: 'PyMuPDF''s built-in reserved names for the base-14 Helvetica faces are `"helv"` for Helvetica
    regular and `"hebo"` for Helvetica-Bold (related aliases: `"heit"` for Helvetica-Oblique, `"hebi"`
    for Helvetica-BoldOblique).


    Limitation: the base-14 fonts use a restricted single-byte encoding (WinAnsi/Latin-1 range, roughly
    Western European characters). They cannot represent non-Latin text (CJK, Cyrillic, Greek, Arabic,
    Hebrew, etc.), many mathematical or special symbols, or emoji — those characters either raise an error
    or render incorrectly. To draw such text you must embed a Unicode font (via `fontfile`/`fontbuffer`,
    or PyMuPDF''s packaged fonts such as `"china-s"` for CJK). The base-14 fonts are also not embedded
    in the PDF, so their exact appearance depends on the viewer''s substitution.'
  id: pdf-fonts-02
- answer: 'Assume you mean a rich-text table header (Word, Excel, Google Docs) where the cell/paragraph
    style and direct character formatting both exist.


    Detect it:

    - Put the cursor inside the original bold text and read the toolbar: font family, point size, and
    whether Bold is active. Compare with the cursor position in your new text.

    - Open the detailed inspector rather than trusting the toolbar: Format Cells > Font (Excel, Ctrl+1),
    Reveal Formatting (Word, Shift+F1), or the text-format panel (Google Docs). This shows style, direct
    overrides, and theme font/size.

    - Check whether the bold comes from a character/paragraph style, a theme font (e.g., Heading style
    using a larger “major” font), or direct bold. If only part of the cell is bold, it is rich text with
    separate character runs; select the original run to read its exact properties.

    - If programmatic, inspect run properties directly: DOCX `w:rPr` (`w:b`, `w:sz`, `w:rFonts`), XLSX
    rich-text runs, or the editor’s marks/spans.


    Match it:

    - Easiest reliable fix: use Format Painter / Paint Format from the original text to the new text,
    or copy the original text, paste it with source formatting, then type your replacement.

    - Otherwise set the same font family, exact point size, and bold explicitly; check there is no font
    substitution or faux bold, and that no autofit/shrink-to-fit is changing the displayed size.

    - If the formatting belongs to a style, edit the style definition instead of applying direct formatting
    so future edits inherit it.

    - Verify by comparing the inspector values for old and new text, not just appearance.'
  id: pdf-fonts-03
- answer: "Compute the placement rect from page.rect, the PNG pixel dimensions, and the text bboxes; anchor\
    \ it in the bottom-right margin and slide it upward until it clears all text, then insert it with\
    \ insert_image(..., keep_proportion=True).\n\n```python\nimport fitz  # PyMuPDF\n\ndoc = fitz.open(\"\
    in.pdf\")\npage = doc[0]\n\nSIG_W = 150.0\nMARGIN = 36.0   # page margin in points\nPAD = 4.0    \
    \   # extra gap kept around text\nSTEP = 2.0      # search step, points\n\n# 1. Aspect ratio from\
    \ the PNG's pixel dimensions\npix = fitz.Pixmap(\"signature.png\")\nSIG_H = SIG_W * pix.height / pix.width\n\
    \n# 2. Text boxes to avoid; words are tighter than blocks\ntext_rects = []\nfor w in page.get_text(\"\
    words\"):\n    t = fitz.Rect(w[:4])\n    text_rects.append(fitz.Rect(t.x0 - PAD, t.y0 - PAD,\n   \
    \                             t.x1 + PAD, t.y1 + PAD))\n\ndef collides(r):\n    if (r.x0 < page.rect.x0\
    \ or r.y0 < page.rect.y0 or\n        r.x1 > page.rect.x1 or r.y1 > page.rect.y1):\n        return\
    \ True\n    return any(r.intersects(t) for t in text_rects)\n\n# 3. Bottom-right anchor, then slide\
    \ upward until free\nx1 = page.rect.x1 - MARGIN\nx0 = x1 - SIG_W\ny1 = page.rect.y1 - MARGIN\ny0 =\
    \ y1 - SIG_H\n\nrect = None\ntop_limit = page.rect.y0 + MARGIN\nwhile y0 >= top_limit:\n    cand =\
    \ fitz.Rect(x0, y0, x0 + SIG_W, y0 + SIG_H)\n    if not collides(cand):\n        rect = cand\n   \
    \     break\n    y0 -= STEP\n\nif rect is None:\n    raise RuntimeError(\"No free slot for a 150pt-wide\
    \ signature on page 1\")\n\n# 4. Insert (alpha/transparency of the PNG is preserved)\npage.insert_image(rect,\
    \ filename=\"signature.png\",\n                  keep_proportion=True, overlay=True)\n\ndoc.save(\"\
    out.pdf\", garbage=3, deflate=True)\n```\n\nWhy this works: rect = Rect(right - 150, bottom - 150*h/w,\
    \ right, bottom), so its aspect ratio matches the image exactly; keep_proportion=True guarantees no\
    \ distortion even if the rect is a fraction off. The word-level bboxes plus PAD ensure the signature\
    \ neither covers nor touches text. If the bottom-right corner is occupied, the loop moves the rect\
    \ up the right edge until it finds a clear band.\n\nAssumptions and caveats:\n- \"Bottom right\" means\
    \ inset by MARGIN from the visible bottom and right edges, in page.rect coordinates.\n- If page.rotation\
    \ != 0, page.rect and get_text(\"words\") are rotation-adjusted; keep the calculation in that same\
    \ space. On PyMuPDF versions where insert_image expects unrotated coordinates, pass rect * page.derotation_matrix\
    \ instead.\n- Without a text layer (scanned or outlined text), get_text finds nothing; check the rendered\
    \ page or also test against page.get_drawings()/image blocks.\n- If no 150pt slot exists, it raises\
    \ rather than shrinking or covering content; you could instead allow sliding left along the bottom\
    \ or reduce SIG_W."
  id: pdf-imgins-01
- answer: 'Embed the image bytes once and reference them from every page — never re-embed per page.


    In PDF terms: put the logo in a single Image XObject (in a shared resources dictionary or a Form XObject),
    then have each page''s content stream draw it with the same `/<name> Do` operator. The 200 pages then
    contain only a few bytes of content-stream reference each, not 200 copies of the image.


    How that maps to libraries:


    - **pdf-lib**: call `embedPng`/`embedJpg` once, keep the returned `PDFImage`, and `drawImage` it on
    every page.

    - **reportlab**: create one `ImageReader`/image flowable or call `canvas.drawImage` with the same
    image object; reportlab''s PDFImage reuse keys on the filename/ImageReader, so don''t re-read/rename
    the file per page.

    - **PyMuPDF (`fitz`)**: `Page.insert_image` re-embeds unless the image is recognized as already present.
    Embed it on page 1, then either pass the same image name/xref (`_imgname`/reuse the existing xref)
    or, more robustly, draw page 1 onto the other pages with `page.show_pdf_page(rect, src_doc, 1, clip=logo_rect)`
    so all pages share the one XObject. Alternatively make the logo a Form XObject via `doc.xref_stream`/`xref_copy`
    and invoke it.

    - **Raw PDF (pypdf, pikepdf, etc.)**: add the image XObject once to the document/catalog resources
    (or each page''s `/Resources /XObject` pointing at the same indirect object), and append `q <w> 0
    0 <h> <x> <y> cm /Logo Do Q` to each page''s content.


    Two caveats: JPEG recompression or downscaling the logo only shrinks each copy — it doesn''t stop
    the 200× duplication; and if the "logo" includes text/vector art, wrap the whole thing (image + text
    + transforms) in one Form XObject and reference that, so fonts are shared too.'
  id: pdf-imgins-02
- answer: 'Likely causes, grouped:


    Layering / z-order

    - Image was inserted with `overlay=False`, so it is placed beneath the page''s existing content —
    a filled background rectangle already in the content stream hides it. `overlay=True` (the default)
    draws it on top; or draw the background first, then the image with overlay.

    - Something was painted after the image: a later `draw_rect(fill=...)`, `insert_image`/`show_pdf_page`/`insert_pdf`
    with overlay, a redaction, or a stamp — later content covers earlier content.

    - The "background box" is not page content but an annotation or form field (Widget/FreeText/Square/Stamp
    with a fill colour). Annotations are always rendered above page content, so a page-level image will
    always be underneath; you must flatten or remove the annotation, or insert the image into the annotation''s
    appearance.

    - The image is in a hidden optional-content group (OCG/layer), e.g. inserted with an `oc` xref that
    is switched off, or the box lives on a layer above the image.

    - Existing page content leaves an unbalanced clip (`q` without `Q`), so the appended image is still
    clipped out; `page.wrap_contents()` / `clean_contents()` fixes this.


    Placement / geometry

    - Wrong rectangle: zero-size, inverted/negative width or height, or outside the page''s visible area
    (CropBox), or not clamped to `page.rect`.

    - Page `/Rotate` is non-zero: `insert_image` works in unrotated page coordinates, so the image lands
    rotated/off the visible area.

    - Inserted into the wrong page (index off by one, or a stale Page object from another document).


    Image content

    - The image is fully transparent (RGBA/alpha channel or mask, SMask), so it is present but invisible;
    or an unsupported/empty file or stream made `insert_image` fail silently — check its returned xref
    (0/non-zero).

    - A mask or alpha is applied wrongly (`mask=`/alpha pixmap), removing the visible pixels.


    Document / save

    - Changes were never saved, or saved to a different path than the file being viewed (or the viewer
    is showing a cached copy).

    - The document is encrypted/read-only in a way that the edit was not persisted.


    Quick triage: check the return xref, confirm you are editing and saving the same page/document, insert
    with `overlay=True` after all drawing, and inspect whether the covering box is an annotation rather
    than page content.'
  id: pdf-imgins-03
- answer: "With a recent PyMuPDF, open the PDF, take page 1, find the logo's image xref and displayed\
    \ rectangle, then replace that image object:\n\n    import fitz\n    doc = fitz.open(\"in.pdf\")\n\
    \    page = doc[0]\n    for img in page.get_images(full=True):\n        xref = img[0]\n        rects\
    \ = page.get_image_rects(xref)   # may be several placements\n        # identify the logo, e.g. by\
    \ rects[0] matching the logo area\n        page.replace_image(xref, filename=\"logo.png\")\n    doc.save(\"\
    out.pdf\", garbage=3, deflate=True)\n\npage.replace_image(xref, filename=...) swaps the image content\
    \ while keeping the page's existing placement/transform, so the logo stays at the same position, size,\
    \ and rotation/clipping. get_image_info(xrefs=True) is another way to get xrefs plus their bboxes.\
    \ On older PyMuPDF without replace_image, you can save the bbox, delete the old image, and insert\
    \ the new one:\n\n    rect = page.get_image_rects(xref)[0]\n    page.delete_image(xref)\n    page.insert_image(rect,\
    \ filename=\"logo.png\", overlay=True,\n                      keep_proportion=False)\n\nThat delete+insert\
    \ route is less faithful (it can lose the original transform/rotation and is more destructive).\n\n\
    The catch: a PDF image is an XObject shared by reference. The same xref may appear on many pages (e.g.\
    \ a header logo on every page), more than once on page 1, or inside Form XObjects. replace_image rewrites\
    \ that xref globally, so every occurrence everywhere shows the new logo. delete_image is worse: it\
    \ can remove the image from other pages that still reference it or leave a dangling reference. Before\
    \ mutating, check whether the xref is shared by scanning all pages' get_images(full=True)/get_image_info(xrefs=True)\
    \ and checking len(page.get_image_rects(xref)) for duplicate placements on page 1 (Form XObjects need\
    \ checking too).\n\nIf it is shared and you only want the page-1 occurrence changed, do not mutate\
    \ the shared xref. Insert the PNG as a new image (page.insert_image(rect, filename=\"logo.png\", overlay=True)),\
    \ then remove only the old occurrence on page 1: either redact just that rectangle (add_redact_annot(rect,\
    \ fill=None) and apply_redactions with image removal but no text/line-art removal) or surgically edit\
    \ page 1's content stream to drop that specific placement and point its resource name at the new image.\
    \ Redaction is destructive to whatever else lies in that rectangle, so content-stream surgery is safer\
    \ if anything overlaps.\n\nTwo related caveats: replace_image uses the existing rectangle, so a PNG\
    \ with a different aspect ratio will be stretched unless you adjust the rect or crop/pre-scale it;\
    \ and if the \"logo\" is a vector drawing, inline image, or part of a Form XObject in a way not exposed\
    \ as a page image XObject, get_images/replace_image will not find or replace it."
  id: pdf-imgrep-01
- answer: Nothing was actually replaced. Inserting a new image on top of the old one only covers it visually;
    both images still exist as separate objects in the document. So the old logo is still embedded in
    the file (extractable, still in the package/archive), the file is now larger, z-order or transparency/renderer
    differences can expose it, and anything that reflows, resizes, converts, or edits the page can still
    show it. Its alt text/accessibility metadata and any other placements sharing that same image resource
    also still point to the old logo. The fix is to delete the old image element or replace the underlying
    image resource itself, not overlay it.
  id: pdf-imgrep-02
- answer: "Assuming you're using PyMuPDF (fitz), since `page.get_images()` is its API. `get_images()`\
    \ does not mean \"what is visible\"; it lists raster image XObjects reachable from the page's `/Resources`.\
    \ A visible logo can be something else entirely, and the usual suspects are, in rough order of likelihood:\n\
    \n- Vector artwork (paths drawn with fill/stroke, e.g. an SVG or AI logo converted to PDF curves).\
    \ Logos are very often vector, so there is simply no image object at all. Text converted to outlines\
    \ lands here too.\n- Text: the logo is a normal glyph from a logo/icon/dingbat font, or a Type 3 font\
    \ whose CharProcs paint the artwork. `get_images()` never reports those.\n- Inline image: `BI ...\
    \ ID ... EI` directly in the content stream. Not a resource, so `get_images()` misses it.\n- Image\
    \ buried in a Form XObject or nested Form XObject (typical of PDFs printed from other tools). `get_images(full=True)`\
    \ reports those with the referring XObject xref, but deeper nesting or unusual structures can still\
    \ hide them.\n- Annotation appearance: a Stamp, Watermark, FreeText, or Widget annotation whose `/AP`\
    \ draws the logo. `get_images()` only looks at the page, not annotations.\n- Tiling pattern used as\
    \ a fill: check the page's `/Resources/Pattern`.\n- It could also be a raster image `get_images()`\
    \ does return but you were looking at the wrong page or the wrong document; verify with rendering\
    \ before going deeper.\n\nHow to find it:\n\n1. Render the page and look: `pix = page.get_pixmap(dpi=150,\
    \ clip=rect)` and save it. This is your ground truth and gives you a rough bounding box (or find non-background\
    \ pixels at low dpi to get the bbox automatically).\n2. Ask what is actually painted as raster: `page.get_image_info(xrefs=True)`\
    \ returns displayed images with their bboxes and xrefs, including inline and nested images that `get_images()`\
    \ may miss. If this is empty too, it is almost certainly vector art, text, or an annotation.\n3. Vector:\
    \ `page.get_drawings()` lists every path with its `rect`, `fill`, `color`, and `items`. Filter to\
    \ paths intersecting the logo region; the union of their rects is the logo bbox. `page.cluster_drawings()`\
    \ groups nearby paths into rects and is a quick way to see candidate clusters.\n4. Text: `page.get_text(\"\
    dict\")` / `page.get_text(\"rawdict\")` and `page.get_texttrace()` show spans, fonts, and glyphs;\
    \ `page.search_for(\"...\")` if you know the wording. `page.get_fonts(full=True)` reveals Type 3 or\
    \ embedded icon fonts, which is a strong hint the \"logo\" is glyph shapes.\n5. Form XObjects / low\
    \ level: `page.get_xobjects()` lists Form XObjects; `doc.xref_get_key(xref, \"Resources/XObject\"\
    )`, `doc.xref_stream(xref)` and `page.read_contents()` show what draws what. Search `page.read_contents()`\
    \ for `BI`/`ID`/`EI` (inline images) and for `Do` operators. For Type 3 fonts inspect the char procs;\
    \ for patterns inspect `/Resources/Pattern`.\n6. Annotations: `page.annots()` (and widgets). Look\
    \ at each annotation's type, rect, and `/AP`; a Watermark or Stamp annot is a common \"invisible to\
    \ get_images\" logo, and annots can also be hidden inside Form XObjects only if the XObject contains\
    \ them, which is rare.\n\nHow to replace it, depending on what it is:\n\n- Real raster image with\
    \ an xref: `page.replace_image(xref, filename=\"new.png\")` (or `pixmap=`/`stream=`). It keeps the\
    \ existing placement rectangle, so give it an image with the same aspect ratio to avoid distortion.\
    \ It replaces that xref everywhere it is used on the page/document, so check whether the image is\
    \ shared before overwriting. If it has an SMask or is used elsewhere and you want only one instance\
    \ changed, create a new image XObject, point the relevant XObject's `/Resources/XObject` entry at\
    \ it (or duplicate the Form XObject), and leave the original alone.\n- Vector, outlined text, inline\
    \ image, pattern, or anything not directly swappable: there is no \"replace vector logo\" call. Erase\
    \ and overlay instead.\n  1. Compute the logo's bbox (from `get_drawings()`/cluster, `search_for()`,\
    \ or the rendered pixmap).\n  2. `page.add_redact_annot(rect, fill=(1,1,1))` using the actual page\
    \ background color (sample a pixel just outside the logo if it isn't white). Then `page.apply_redactions(images=fitz.PDF_REDACT_IMAGE_REMOVE,\
    \ graphics=fitz.PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED, text=fitz.PDF_REDACT_TEXT_REMOVE)` so the vector\
    \ paths/glyphs are physically removed and not just covered. Keep the rect tight; redaction removes\
    \ everything overlapping it. A plain background-colored `draw_rect` overlay also works visually but\
    \ leaves the old logo underneath.\n  3. Put the new logo on top: `page.insert_image(rect, filename=\"\
    new.png\", overlay=True)` (preserve aspect ratio by fitting inside the old rect), or `page.insert_svg(rect,\
    \ filename=...)` for vector, or `insert_textbox` with an embedded font for a text logo.\n- Text logo\
    \ in a real font: redact the text with the same approach, then insert your own text with `page.insert_font`/`insert_textbox`;\
    \ don't rely on the original font because embedded/subset logo fonts usually lack the glyphs or permissions\
    \ you need.\n- Annotation: delete it (`page.delete_annot(annot)`) and overlay your new image or annot,\
    \ or rewrite its appearance stream (`doc.update_stream(ap_xref, ...)`, fixing `/BBox` and `/Matrix`,\
    \ or replacing `/AP /N` with a new image XObject). Inserting the replacement before deleting the old\
    \ annot is safer in case the annot had other effects such as opacity or rotation.\n- Last resort /\
    \ weird single-Form-XObject page: rasterize the page at high dpi, build a new page from the pixmap,\
    \ and stamp the new logo with `insert_image`; or use pikepdf/qpdf to edit the XObject dictionary (`/Width`,\
    \ `/Height`, `/ColorSpace`, `/BitsPerComponent`, `/Filter`) and point the content stream's resource\
    \ name at a new image xref.\n\nAlways finish by re-rendering (`get_pixmap`) and, if it was raster,\
    \ re-running `get_image_info(xrefs=True)` to confirm size, placement, and that no other page or instance\
    \ changed unintentionally. The key mental model: `get_images()` answers \"what image resources does\
    \ this page reference,\" while a visible logo answers \"what marks does the content stream, annots,\
    \ or fonts actually paint,\" and those are frequently vector or text rather than raster."
  id: pdf-imgrep-03
- answer: "A PDF has no table object—only positioned glyphs and vector lines—so table detection is always\
    \ heuristic: find the grid (ruling lines) or infer it from text alignment, then assign words to cells.\
    \ For a digital (text/vector) PDF, use a library that exposes cell geometry; for scanned pages, render\
    \ the page and use OCR plus a table-detection model.\n\nPython libraries that return cell/row bounding\
    \ boxes:\n\n1. pdfplumber (simplest, pure Python)\n   page.find_tables() returns Table objects with:\n\
    \   - table.bbox -> (x0, top, x1, bottom) in points\n   - table.rows -> Row objects with row.bbox\
    \ and row.cells\n   - row.cells -> list of (x0, top, x1, bottom) tuples, or None where a cell is covered\
    \ by a span\n   - table.extract() -> text only\n   Strategies: \"lines\" / \"lines_strict\" for ruled\
    \ tables, \"text\" for borderless; tune with table_settings (vertical_strategy, horizontal_strategy,\
    \ min_words_vertical, intersection_tolerance, join_tolerance, explicit table_areas/vertical_lines/horizontal_lines).\n\
    \n   import pdfplumber\n   with pdfplumber.open(\"in.pdf\") as pdf:\n       page = pdf.pages[0]\n\
    \       for t in page.find_tables(table_settings={\n               \"vertical_strategy\": \"lines\"\
    ,\n               \"horizontal_strategy\": \"lines\"}):\n           print(\"table\", t.bbox)\n   \
    \        for row in t.rows:\n               print(\" row\", row.bbox)\n               for cell in\
    \ row.cells:\n                   print(\"  cell\", cell)   # bbox tuple or None\n           print(t.extract())\n\
    \n   Coordinates are points (1/72 in), origin top-left.\n\n2. PyMuPDF (fitz), since 1.23\n   page.find_tables()\
    \ returns tables with .bbox, .rows (Row.cells = list of bbox tuples or None), .extract(), .to_markdown();\
    \ same strategy names (\"lines\", \"lines_strict\", \"text\"), plus clip= and explicit line/area options.\
    \ Also top-left origin.\n\n   import pymupdf\n   doc = pymupdf.open(\"in.pdf\")\n   page = doc[0]\n\
    \   for tab in page.find_tables():\n       print(\"table\", tab.bbox)\n       for row in tab.rows:\n\
    \           print(\" row\", row.bbox)\n           for cell in row.cells:\n               print(\"\
    \  cell\", cell)\n       print(tab.extract())\n\n3. Camelot\n   camelot.read_pdf(\"in.pdf\", pages=\"\
    1\", flavor=\"lattice\") for ruled tables (needs the lines), flavor=\"stream\" for whitespace-aligned\
    \ tables; \"network\" for merged cells. table.bbox gives the table box; table.cells is a list of rows\
    \ of Cell objects with x1, y1, x2, y2 (and corner points lt/rt/lb/rb), .text, and hspan/vspan for\
    \ merges. Note table.rows/table.cols are counts, so iterate table.cells; coordinates are PDF-style\
    \ bottom-left origin. camelot-py can also return per-cell boxes for stream flavor, derived from text\
    \ clusters.\n\n4. Java: tabula-java has internal APIs—ObjectExtractor -> Page.getTables() -> Table.getRows()\
    \ -> Row.getCells() returning Rectangle (left, top, width, height), plus TextElement positions; tabula-py\
    \ only exposes text/data, not boxes. Apache PDFBox has no table API; combine its text positions (TextPosition)\
    \ and drawings (PDFGraphicsStreamEngine) with your own clustering, or call Tabula.\n\n5. ML/OCR routes\
    \ (scanned PDFs, or complex merged/borderless layouts)\n   Render the page (e.g., PyMuPDF page.get_pixmap(dpi=300)),\
    \ run Microsoft Table Transformer (detection model for the table box, structure-recognition model\
    \ for rows/columns/cells) or PP-Structure/PaddleOCR, img2table, or Docling/Unstructured (which wrap\
    \ these and expose table bboxes). OCR the page with Tesseract image_to_data and assign words to detected\
    \ cells. Convert pixel boxes to PDF points: pt = px * 72 / dpi, adding the page CropBox offset and\
    \ accounting for page rotation.\n\n6. Roll your own\n   Extract horizontal/vertical segments from\
    \ the page's vector drawings (pdfplumber .lines/.rects, PyMuPDF get_drawings(), PDFBox), merge collinear\
    \ segments, and intersect them into a grid; map each word from get_text(\"words\") to the cell containing\
    \ its center. For borderless tables, cluster words into rows by vertical overlap, split columns at\
    \ consistent x-gaps, and define cell boxes as the union of contained word boxes or inferred column/row\
    \ boundaries.\n\nPractical notes: a row's bbox is the union of its cells' boxes (or row.bbox directly);\
    \ handle merged cells (None cells or spans), headers/footers, nested tables, and rotation. Libraries\
    \ disagree on origin (pdfplumber/PyMuPDF top-left; Camelot/raw PDF bottom-left). Detection is probabilistic,\
    \ so always verify the grid and fall back to explicit line/area hints when it misreads a page.\n\n\
    Assumption: a digitally generated PDF with selectable text/vector lines; for image-only PDFs you must\
    \ go through the render-and-detect/OCR path."
  id: pdf-locate-01
- answer: '`page.search_for("Widget C")` returns only tight rectangles around the matched glyphs — the
    text itself, not the row. "Widget C" is one cell''s content, so that rect (or several rects, if the
    words sit in different spans or the cell wraps onto multiple lines) excludes the other cells in the
    row, cell padding, borders/ruling lines, and any row shading. Redacting just that rect blanks the
    text and leaves the rest of the row behind, can clip adjacent glyphs because the rect hugs the glyphs,
    and gives you every occurrence of the string with no indication which one is the row you mean; it
    also finds nothing if the text is vector outlines or inside an image.


    To get the full row, use the table finder: `tabs = page.find_tables()` (adjust `strategy="lines"`,
    `"text"`, or `"lines_strict"` if detection misses), iterate `tab.rows`, compare `row.extract()` cell
    strings against "Widget C" (normalise whitespace/case), then take `row.bbox` — or the union of the
    non-None rects in `row.cells` — as the row region. That covers all columns and cell padding and is
    aligned to the detected grid. Make sure the match is unique, or disambiguate by position or by clipping
    to a known table region.


    If no table is detected: take the hit rect from `search_for`, find the line containing it via `page.get_text("dict")`
    (block → lines → spans) or cluster `page.get_text("words")` by baseline within the same block, and
    union that line''s bbox. Then widen it to the row''s x-extent using the table rules from `page.get_drawings()`:
    the vertical rules or horizontal rules bracketing the hit''s y-centre give you `(left, top_rule_y,
    right, bottom_rule_y)`. The enclosing block/clip rect is a rougher fallback.


    Then remove with `page.add_redact_annot(row_rect, fill=...)` and `page.apply_redactions(graphics=PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED,
    images=...)` so the borders and background under the rect go too (otherwise delete those drawings
    manually), and re-extract the region afterwards to confirm the row is gone.'
  id: pdf-locate-02
- answer: 'Read it with the text-extraction dict, not the plain "text" output. Call page.get_text("dict")
    and walk blocks -> lines -> spans. Each span is a dict with keys: "font" (PDF font name, e.g. "Helvetica-Bold"
    or "ABCDEF+Arial"), "size" (float, points), "color" (an integer 0xRRGGBB sRGB value; split it as r
    = (c >> 16) & 255, g = (c >> 8) & 255, b = c & 255, dividing by 255 for insert_text, or use fitz.sRGB_to_pdf),
    "flags" (bit 0 superscript, bit 1 italic, bit 2 serifed, bit 3 monospaced, bit 4 bold), "ascender",
    "descender", "bbox" and "origin".


    The baseline is span["origin"]: an (x, y) point at the left end of the span''s first glyph, sitting
    on the baseline (y grows downward in PyMuPDF). The vertical distance from the baseline to the top
    is roughly size * ascender, to the bottom size * descender. line["dir"] gives the writing direction
    if the text is rotated, and "wmode" tells you horizontal vs vertical writing.


    Use page.get_text("rawdict") when you need per-character detail: each span then has a "chars" list
    whose entries carry "c", "bbox" and their own "origin", so you can get the baseline of any single
    character rather than only the first one in the span.


    For lower-level fidelity, page.get_texttrace() returns spans with "font", "size", "color" (as floats,
    plus a separate opacity value and the original colour-space values in "scolor"), "dir", "wmode", "seqno",
    "opacity", and per-character "chars" with "origin", "bbox" and glyph id. Use it when the sRGB integer
    from "dict" is not faithful enough, e.g. non-sRGB or transparent text.


    Caveats: the "font" string is the name embedded in the PDF, which may be a subset tag or a generic
    name rather than the real typeface, so it might not map directly to an installed font when you re-insert
    text; and superscript/subscript is only indicated by the flags bit and a shifted origin, not by a
    separate size field. To reproduce the style, feed the same font (resolved via fitz.Font or page.insert_font
    fontfile/fontname), size, colour and origin into insert_text or a TextWriter, and place text at origin[0],
    origin[1] so the baseline matches. Assumption: "colour" means the span fill colour; if the text is
    rendered as an image or vector paths rather than real text, get_text returns nothing and you would
    have to measure it from drawings/images instead.'
  id: pdf-locate-03
- answer: 'From the existing table itself, not from guesswork — measure its geometry programmatically.


    If it''s a PDF table: extract the layout with a coordinate-aware library (pdfplumber or PyMuPDF).
    Get column boundaries from the table''s ruling lines or rectangles (lines/rects edges from `page.find_tables()`
    or `page.lines` + `page.rects`), and cross-check against the bounding boxes of existing cell text
    (`extract_words()` / `get_text("dict")` spans give x0, x1, top, bottom). The x where each right-aligned
    number ends is the right edge of its column''s text area — the column''s right boundary minus the
    cell padding — confirmed as the shared maximum x1 of the existing right-aligned numeric strings in
    that column. Also read the font name and size from those spans; to place a new value, compute its
    width with the same font metrics (font file metrics, pdfplumber char widths, or reportlab''s `pdfmetrics.stringWidth`)
    and set its start x to `right_edge − width`. Then render the page and visually verify alignment, since
    justification, character spacing, or kerning can shift things slightly.


    If it''s a live UI table or spreadsheet: get it from the widget''s column model/layout (column widths,
    alignment, padding, cell bounds via the DOM/layout API), not hard-coded pixel values.


    Assumption: the question is about editing values in an existing rendered table (most likely a PDF);
    the same principle applies to any format — derive boundaries and alignment edges from the artifact''s
    actual layout data.'
  id: pdf-locate-04
- answer: 'Assuming an ordinary PDF page, it does not contain a table as a structured list of rows and
    cells. It contains page-description data: a content stream that paints glyphs at coordinates, vector
    paths for rules and cell backgrounds, and possibly images or form XObjects. A row is therefore only
    an emergent visual pattern, not a separately addressable object. The text may be emitted in an arbitrary
    order, split across multiple text objects, encoded through subset fonts, and mixed with other page
    content. A scanned table is just pixels. A tagged PDF may additionally contain logical Table, TR,
    and TD structure elements with marked-content references, but that structure describes accessibility
    semantics; it does not provide a layout-independent row that can simply be deleted, and it does not
    make the page reflow.


    So deleting the third row is a layout reconstruction task, not an object deletion. One must identify
    the row’s visual and logical extent, remove or mask its text and graphics, close the gap by shifting
    or re-spacing subsequent content, redraw borders and backgrounds, and handle any spanning cells, headers,
    footnotes, cross-references, or pagination consequences. Deleting only the text would leave a blank
    gap and stray rules. The feasible approach depends on the file: content-stream editing for simple
    vector tables, rebuilding the table in its source application when available, true redaction or reconstruction
    for scanned pages, and, for tagged PDFs, corresponding updates to the structure tree and marked-content
    references so accessibility data does not contradict the visible page. A digital signature covering
    the page would also be invalidated by the change.'
  id: pdf-model-01
- answer: 'Drawing a white rectangle over text is a visual mask, not an edit. PDF text lives in the page''s
    content stream as text objects; drawing a shape on top only adds another object in front of them.
    The original text is still in the file, still selectable, copyable, searchable, extractable, and readable
    by screen readers and accessibility tools, and it will show up in `pdftotext`, copy/paste, text search,
    translation, and indexing. Removing the rectangle, changing layer visibility, or extracting content
    recovers it. The new text typed on top is also just a separate floating object — not a replacement
    — so the page now has two text objects, with broken selection, reading order, copy results, and accessibility.


    It is also not real redaction. Sensitive information can survive not only under the rectangle but
    in metadata/XMP, annotations, embedded thumbnails, attachments, form fields, bookmarks, scripts, optional-content
    layers, and previous revisions kept by incremental saves. “Black-box redaction” fails for exactly
    this reason: the black box is only a drawing.


    What should be used instead:


    - For removing sensitive content: a true redaction tool that deletes the underlying text and graphics
    from the content stream — for example Adobe Acrobat''s Redact feature, or libraries such as PyMuPDF
    (`add_redact_annot` + `apply_redactions`), Apache PDFBox, or iText redaction. The tool must actually
    remove or rewrite the content, then sanitize the file: strip metadata and XMP, annotations, attachments,
    embedded files, thumbnails, scripts, layers, bookmarks, and old revisions; save a clean, rewritten
    copy. For highly sensitive material, flatten or rasterize the redacted pages to images and rebuild
    the PDF so no hidden text remains, accepting that searchability and accessibility are lost. Verify
    afterwards by extracting text, searching for the removed string, copying, and inspecting the file
    with another tool or viewer.

    - For changing wording: edit the source document (Word, LaTeX, InDesign, Markdown, etc.) and regenerate
    the PDF, or use a real PDF editor that modifies the actual text objects and layout. Typing new text
    over a white box is at best a cosmetic overlay/stamp, not an edit, and should be labeled as such.


    In short: the overlay changes pixels; real editing means changing the text itself, and real redaction
    means removing it from the file.'
  id: pdf-model-02
- answer: 'Assuming "22.50" is text you see rendered on the page, a raw byte search-and-replace can fail
    or corrupt the page for several reasons:


    1. The stream is usually compressed. Content streams commonly use FlateDecode (sometimes LZW, ASCII85,
    etc.), and the object itself may live in an object stream. The literal ASCII bytes "22.50" simply
    are not present until you decode the stream. Editing compressed bytes directly corrupts the stream;
    you must decode, edit, then re-encode and update /Length and the xref offsets (pikepdf can handle
    the object plumbing, but not the text semantics).


    2. PDF text is glyph codes, not Unicode. For simple fonts, character codes map through /Encoding and
    /Differences. For Type0/CID fonts they are multi-byte codes, often Identity-H with arbitrary subset
    glyph IDs. The visible "22.50" might be stored as hex like <00230023002E00350030> or as codes that
    have nothing to do with ASCII. The ToUnicode CMap is for extraction and does not tell you how to encode
    new text for rendering.


    3. Subset fonts may not contain the replacement glyphs. The embedded font may include only the glyphs
    originally used, so ''5'' and ''4'' might be absent. Even if you find the right codes, the new characters
    can render as .notdef, blank boxes, or the wrong glyph.


    4. The characters may not be contiguous. Text can be split across multiple Tj/TJ operators, separated
    by kerning adjustments or positioning operators (Td, Tm, T*, etc.), drawn character by character,
    or placed in a Form XObject or annotation appearance stream rather than the page content stream. A
    contiguous byte search will miss it.


    5. Replacement changes glyph widths and layout. PDF advances the text position using font widths and
    TJ adjustments. "54.00" has the same character count as "22.50" but not necessarily the same width
    in the embedded font. Replacing the codes without adjusting positioning can shift the rest of the
    line, causing overlap or misalignment. You would need to update TJ offsets or reposition following
    text.


    6. Naive replacement can hit the wrong bytes. "22.50" may be a substring of another string or number,
    appear in several places, or be escaped or hex-encoded in literal strings. Replacing it blindly can
    corrupt unrelated content or PDF syntax.


    7. The value may not be ordinary page text at all. It could be vector outlines, an image, or a form-field
    value whose visible appearance is a separate appearance stream; editing the page content stream would
    not change the underlying value or other appearances.


    8. Encryption can also interfere. In an encrypted PDF the stream bytes are ciphertext, so raw edits
    fail unless you decrypt through the library and preserve encryption when saving.


    The reliable approach is to decode the stream, parse the text operators, map characters through the
    font''s encoding, verify the needed glyphs exist, check the resulting widths, and adjust layout operators
    as needed, then write the stream back through the PDF object model so lengths and xref entries are
    updated.'
  id: pdf-model-03
- answer: 'Assuming standard PyMuPDF/MuPDF behavior: PyMuPDF page coordinates are display-oriented points
    (1/72 inch), with the origin at the top-left corner of the page’s visible area, x increasing right
    and y increasing downward. The visible area is the CropBox intersected with the MediaBox. `page.rect`
    is normally `(0, 0, displayed_width, displayed_height)`. Raw PDF user space, by contrast, uses points
    with the origin at the lower-left, y increasing upward, and the CropBox and `/Rotate` are separate
    properties defined in that space.


    For an unrotated page whose visible box is `[x0, y0, x1, y1]` in raw PDF coordinates, the conversion
    is:


    `x_pymupdf = x_pdf - x0`

    `y_pymupdf = y1 - y_pdf`


    and the inverse is:


    `x_pdf = x_pymupdf + x0`

    `y_pdf = y1 - y_pymupdf`


    So it is not enough to just flip y about the MediaBox height if the CropBox is offset; the origin
    is the top-left of the visible/CropBox rectangle, `(x0, y1)`. That is why a CropBox offset from the
    MediaBox shifts everything: raw content coordinates do not change, but PyMuPDF’s origin is translated
    to the CropBox’s top-left corner. If the CropBox extends beyond the MediaBox, the effective visible
    box is their intersection.


    `/Rotate` makes PyMuPDF’s page frame the rotated/displayed frame. For 90/270 degrees the displayed
    width and height are swapped, and a point in unrotated PyMuPDF coordinates `(X, Y)` becomes, for a
    clockwise rotation:


    0°: `(X, Y)`

    90°: `(H - Y, X)`

    180°: `(W - X, H - Y)`

    270°: `(Y, W - X)`


    where `W` and `H` are the unrotated visible width and height. Equivalently, `page.rect` reflects the
    rotated dimensions, and `page.rotation` is the page’s rotation value. PyMuPDF exposes the authoritative
    conversion through `page.transformation_matrix` (raw PDF user space to the PyMuPDF page frame), with
    `page.rotation_matrix`/`page.derotation_matrix` for moving between unrotated and rotated MuPDF page
    frames; the inverse matrix maps back. For raw PDF content streams, also remember that glyph/drawing
    coordinates may be inside a `cm` transformation or Form XObject matrix, so the full CTM at that point
    matters, not just the page-level matrix.


    For your actual task, `page.get_text("words")` already returns word rectangles in this PyMuPDF display
    coordinate system: CropBox offset removed, y flipped, and page rotation applied. Thus `page.draw_rect(fitz.Rect(word[:4]))`,
    `insert_textbox`, highlight annotations, etc. can use those boxes directly; do not flip or rotate
    them again. Note that `page.get_text("words")` is normally clipped to the visible page area, and `insert_text(point,
    ...)` takes a baseline point in PyMuPDF coordinates, not the top-left of a bbox. On a rotated page
    the word boxes are already in the rotated frame, so they align with the displayed page; drawing with
    high-level PyMuPDF APIs uses the same frame and handles the internal conversion. Only when you drop
    to raw PDF coordinates—raw content streams, raw annotation `/Rect` or `/QuadPoints`, or copying coordinates
    to a differently cropped/rotated page—do you need to transform back through the inverse matrix. Also,
    if you write raw PDF operators into a page’s content stream, the PDF viewer applies the CropBox and
    `/Rotate` itself, so those operators must be in raw PDF user space; do not pre-rotate them.'
  id: pdf-model-04
- answer: 'Assuming a fixed-layout PDF whose table rules are drawn lines, inserting a row just above the
    Total row requires a manual reflow: the Total row moves downward by the height of the inserted row,
    including its padding, and everything below the table moves down by that same amount so the layout
    does not overlap or clip. The table’s horizontal rules must be repositioned or redrawn to match: a
    rule must separate the new row from the row above it, the rule above the Total row shifts down with
    the Total row (preserving any special total-row styling such as a double rule), and the bottom rule
    of the table moves down with the new last row. If the table has vertical column rules or a full grid,
    they must be extended through the inserted row. The Total row must still be the last row, its value
    should be recalculated to include the new row if it is a computed total, and any shading or alternating-row
    styling may need adjustment. If the table now runs past the page bottom, rows must be split or the
    table moved to a continuation page, with repeated headers and rules handled consistently. In a tagged
    PDF, the structure tree must also be updated to include the new row in the correct position.'
  id: pdf-relayout-01
- answer: 'Insert the column, then reclaim its width from the existing columns so the total table width
    still equals the space between the margins. The usual correct method is to select the table or its
    columns and redistribute the widths proportionally—for example, using “AutoFit Window” or “Distribute
    Columns” in Word, or setting the table width to the text-frame width and making columns share it evenly
    in InDesign. Keep the left edge on the left margin and the right edge on the right margin; if widths
    are fixed, reduce them before or as you add the column.


    The common mistake is to insert the column and leave all existing widths unchanged, which pushes the
    table past the right margin or into the gutter. A related mistake is fixing the overflow by shrinking
    only the new or last column, leaving it impractically narrow while the others remain too wide.'
  id: pdf-relayout-02
- answer: 'Assuming the PDF is the only available copy and the edited PDF is meant to be the finished
    document: the round trip is acceptable only as a low-stakes publishing workaround, not as a precise
    edit. It is reasonable for a simple, text-only table in an internal draft or working document, when
    the table has a clear grid, few or no merged cells, no footnotes or rotated text, and the original
    was not a scan. It is also reasonable when exact pagination, legal identity, signatures, accessibility,
    archival conformance, and print-production fidelity do not matter, and when someone will actually
    proofread the result cell by cell and page by page. HTML is better when the goal is reflowable republication
    rather than reproducing the original page. DOCX is better when the PDF originally came from a Word-like
    document and you are willing to rebuild the layout. But neither is a faithful editor for a fixed-layout
    PDF.


    It is not acceptable, without source files and strong controls, for signed or certified documents,
    contracts, invoices, legal or medical records, regulatory filings, archival PDF/A documents, accessible
    documents, redaction, or print-ready files with bleed, trim, spot colors, or CMYK. A digital signature
    is invalidated by any edit; a converter may also strip tags, reading order, alt text, form structure,
    or PDF/A conformance.


    The main risks are structural and visual. PDF stores appearance, not reliable table semantics, so
    converters infer columns and rows heuristically. Merged cells, row spans, repeated headers, multi-page
    tables, nested tables, sidebars, footnotes, equations, superscripts, non-Latin or right-to-left text,
    and layout tables are commonly scrambled. Scanned PDFs add OCR errors, especially in digits. DOCX
    conversion may turn tables into text boxes or floating frames that reflow badly. HTML conversion readily
    loses page geometry, print CSS, page breaks, backgrounds, headers and footers, and table semantics;
    converting it back usually means a browser-generated PDF with different margins and pagination.


    Text and layout drift too: font substitution, missing glyphs, ligatures, changed line wrapping and
    column widths, rows splitting across pages, changed headers, footers, page numbers, captions, cross-references,
    and a table of contents that no longer matches. Converting back can rasterize content, embed fonts
    poorly, alter color and transparency, drop bookmarks, links, metadata, attachments, or layers, and
    fail to preserve bleed or print settings.


    There are also security and provenance risks. DOCX and HTML can carry hidden metadata, macros, scripts,
    external resources, or tracking content; PDFs can retain JavaScript, attachments, old layers, or hidden
    text. Converting a sensitive document is not redaction: use real redaction and verify that underlying
    text is gone. Keep the original immutable, work on a copy, record what changed, and compare both extracted
    text and rendered pages. If the document must remain authentic or legally reliable, use the original
    source format and re-export, or issue a clearly labeled corrected version or addendum rather than
    silently editing the PDF.


    Bottom line: acceptable for simple, disposable, non-binding content where visual fidelity is not contractual
    and you can proofread thoroughly; not acceptable for signed, regulated, archival, accessible, print-critical,
    or complex documents. HTML suits reflow; DOCX suits Word-like pages; neither should be trusted to
    round-trip a fixed-layout PDF without verification.'
  id: pdf-relayout-03
- answer: 'Check the page''s usable area (page size minus margins, headers, footers, and any fixed columns)
    and subtract what is already occupied.


    Track the bounding boxes of existing content, including padding, borders, and any overflow or transforms,
    not just the visible glyphs. For flow layout, the free space is the distance from the current cursor
    position to the bottom margin (or to the edge of the current column); the content fits if its measured
    height, including its caption, padding, borders, and row heights, is no greater than that free space
    and its width fits the available width.


    For a table that may split, check whether at least the repeated header plus the minimum acceptable
    rows fit; if not, move the whole table to a new page. Otherwise, place as many whole rows as fit,
    then continue with the header repeated on the next page. For freely positioned content, build the
    candidate rectangle and test it for intersection against every occupied rectangle, expanded by the
    required gap, as well as against the page bounds.


    Measure with the same layout engine that will render the content, because font metrics, line wrapping,
    cell padding, and border collapsing affect the real height. Handle headers and footers, floating elements,
    widows/orphans, transforms, and zoom/DPI consistently. If the space is insufficient, start a new page,
    split the table, shrink it to fit, or defer the content rather than overlapping existing elements.'
  id: pdf-relayout-04
- answer: 'Assumptions: the table fits on one page, the Total row is the last row of the table and moves
    up with it, the background is white or known, no merged cell straddles the deleted row, and the table
    is normal page content rather than a nested Form XObject. If the PDF has a source (HTML, LaTeX, spreadsheet,
    report generator), regenerate it; patching an existing PDF is a reconstruction, not a true table edit.


    1. Preflight the geometry. Use page.find_tables() only as a hint. Confirm row and column boundaries
    with page.get_drawings() and page.get_text("dict"): table bbox, every horizontal rule y, target row
    top and bottom, its height h, rows below, total row bbox, and the total value''s glyph bboxes, baseline,
    font, size, color, and alignment. Record rule widths/colors/dashes and fill colors. Decide whether
    shading is attached to each row or is positional zebra striping; if zebra, the fills must be recomputed
    after deletion, not merely copied.


    2. Compute the new Total from the remaining rows, not blindly by subtracting if there is rounding,
    tax, subtotal, or a formula. Preserve currency symbol, separators, decimal places, and sign.


    3. Update the Total in a working copy before taking the snapshot if that Total row will be moved.
    Redact only the old value''s glyph rectangle, not the whole cell: add a redact annotation with no
    fill, then apply redaction with images preserved and line art untouched so borders and shading remain.
    Insert the new value with PyMuPDF using the original font, size, color, and baseline, right- or center-aligned
    by measuring the new string with fitz.get_text_length or Font.text_length. If the old text is inside
    a Form XObject or cannot be removed by redaction, do not merely cover it with a white box; rebuild
    that cell or edit the source.


    4. Make an in-memory snapshot of the document/page after the Total update. This snapshot is the source
    for copying surviving rows; do not copy from the same page after modifying it.


    5. Remove the old table content from the target page. Redact the whole table region, not just the
    deleted row, because the old lower rows and old Total would otherwise remain underneath and stay searchable
    or copyable. Use a fill matching the page background, remove text, remove line art that is fully part
    of the table, and remove images in the region. Verify that the old row and old Total text are gone
    from get_text(); if a long rule or shared path extends outside the table, redaction may remove too
    much, so redraw the table or restrict/redraw those paths.


    6. Rebuild the surviving rows from the snapshot. For each row above the deleted row, copy its interior
    at the same position. For each row below the deleted row, including the Total row, copy its interior
    shifted upward by h. Use page.show_pdf_page with a source clip rectangle and an equal-size target
    rectangle shifted by h. Copy row interiors rather than whole row bands, so that shared horizontal
    borders are not duplicated.


    7. Redraw the rules. The row above now meets the first shifted row at the old target-row top coordinate;
    its old bottom rule and the shifted row''s old top rule can both land there. Choose one boundary style,
    usually the style required by the new adjacency such as the Total row''s heavier top rule, and redraw
    all horizontal and vertical rules at the final coordinates from the recorded styles. Double rules
    need both strokes. Copying strips alone may also preserve the deleted row''s shading sliver or double-darken
    a shared rule, so clipping interiors and redrawing rules is safer. If shading is complex, copy the
    fill strips or redraw the fill rectangles, then draw rules on top.


    8. Leave the vacated bottom strip blank or restore the page background. If a caption or text below
    the table should also move up, include it in the shifted band and clear the bottom; if the PDF is
    fixed-layout and only table rows should move, do not move unrelated content. If the Total is a separate
    block outside the table, decide whether it follows the table; shift it only if the layout requires
    it, otherwise update it in place.


    9. For a table spanning pages, reflow rather than leaving a growing gap: move surviving rows up on
    the current page, pull the first rows of the next page into the freed space, redact their old positions,
    repeat, and finally move the Total on the last page. Repeated headers, continuation labels, and page
    numbers must be handled separately.


    10. Validate: render the affected page before and after at high resolution; check no deleted-row text
    or old Total remains, the new Total appears once and is arithmetically correct, rows and shading are
    contiguous, rules are not doubled or clipped, and areas outside the table and Total are pixel-identical.
    Check links, annotations, and form fields were not lost. Save with garbage collection to drop redacted
    objects. For tagged or accessible PDFs, patching visuals does not update the structure tree, so rebuild
    from source or re-tag.'
  id: pdf-rowdel-01
- answer: "In PyMuPDF the call is essentially:\n\n    page.apply_redactions(images=PDF_REDACT_IMAGE_PIXELS,\n\
    \                         graphics=PDF_REDACT_LINE_ART_NONE,\n                         text=PDF_REDACT_TEXT_REMOVE)\n\
    \n(older versions had no `text` argument; the first two defaults are the relevant ones). The defaults\
    \ mean two different things:\n\n- Images: `PDF_REDACT_IMAGE_PIXELS` does not delete an image that\
    \ touches a redaction. It only clears/blank the pixels that fall inside the redaction rectangle and\
    \ leaves the rest of the image in place. So it is a localized pixel removal, not whole-image removal;\
    \ `PDF_REDACT_IMAGE_NONE` would leave the image untouched, and `PDF_REDACT_IMAGE_REMOVE` would delete\
    \ any image touched by the redaction.\n\n- Vector graphics: `PDF_REDACT_LINE_ART_NONE` leaves all\
    \ line art completely untouched, even if it lies inside or crosses a redaction area. Line art includes\
    \ table ruling, cell borders, background fills/shading, and any text that has been converted to vector\
    \ outlines. `PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED` (or `..._IF_COVERED`) would be needed to delete\
    \ such graphics.\n\nThat matters for a table row or cell because redacting the text in a cell normally\
    \ removes only the text characters (the default `PDF_REDACT_TEXT_REMOVE`). The cell's borders and\
    \ background shading survive by default, so the redacted cell is still visibly present, its size and\
    \ styling are still exposed, and if shading or border treatment carries meaning, that information\
    \ leaks. Worse, if the \"text\" in the table is really vector outlines (some PDFs and generated reports\
    \ do this), the default line-art setting means the redaction removes nothing there at all: the characters\
    \ remain visible as paths. Likewise, if the table is a scanned image, the default pixel mode only\
    \ blanks the pixels inside the redaction rectangle, so rectangles that do not fully cover the cell's\
    \ contents can leave identifying remnants. To truly erase table structure or vector-outlined content\
    \ you must pass a non-NONE `graphics` setting (typically `PDF_REDACT_LINE_ART_REMOVE_IF_TOUCHED`),\
    \ cover each cell or the whole row completely, and for image-based tables either cover all pixels\
    \ or use `PDF_REDACT_IMAGE_REMOVE`."
  id: pdf-rowdel-02
- answer: 'Yes, but not with a dedicated "move region" call — PyMuPDF has no shift/move-region API. The
    workable approach is to copy the region as vector content with `Page.show_pdf_page()`:


    1. Make a snapshot copy of the document/page first (e.g. `snap = fitz.open("pdf", doc.tobytes())`),
    because you are about to erase the original content.

    2. On the real page, erase the old content with redaction: add `page.add_redact_annot(rect, fill=False)`
    over the deleted row and the old location of the block you are moving, then `page.apply_redactions()`.
    This actually removes the old text/graphics rather than just painting white over them (a white rectangle
    would leave the old text extractable and would fail on non-white backgrounds).

    3. Overlay the saved region at its new position: `page.show_pdf_page(target_rect, snap, pageno, clip=clip_rect)`.


    If `target_rect` has the same width and height as `clip_rect`, only translated (just moved up), the
    appearance is preserved exactly — `show_pdf_page` embeds the clipped content as a Form XObject, so
    text, vector art and images are copied, not rasterized. Use `keep_proportion=False` (or matching aspect
    ratio) so no scaling/centering creeps in.


    Caveats: this moves appearance only. Annotations, links, form fields, and bookmarks in that region
    do not move with it, so reposition those separately. Also, redaction removes everything inside its
    rectangle, so clip/redact precisely if any kept content overlaps. The lower-level alternative — editing
    the content stream (`page.wrap_contents()`, `page.get_contents()`/`read_contents()`, prepending `q
    <clip> W n 1 0 0 1 0 -dy cm ... Q`) — can translate a clipped region in place, but it is more fragile
    because existing content may have unbalanced graphics state, and it still leaves the original location
    to be masked. For a plain text table, the snapshot + redact + `show_pdf_page` route is the practical
    answer.'
  id: pdf-rowdel-03
- answer: 'Anything computed from the rows: the subtotal, tax/VAT amounts, discounts, the grand total,
    and "amount due" or balance (including any amount written out in words). Also check line-numbering
    so the remaining rows renumber cleanly, any SUM ranges or cell references that might shrink or break,
    and the row count or item count if stated. Pages may reflow, so page breaks, repeated headers, and
    totals placement (especially "carried forward" figures on multi-page invoices) may need adjusting
    too.'
  id: pdf-rowdel-04
- answer: 'Two practical, all-vector ways — both keep the table selectable and searchable, and neither
    touches the original file (you write a new PDF).


    First, pick the free space. With PyMuPDF you can list everything already on page 1 (page.get_text("blocks")
    for text, page.get_drawings() for lines/rects, page.get_image_info() for images), take their bounds,
    and choose an empty rectangle inside the page margins that intersects none of them; or render the
    page to a pixmap and scan for a blank region. In PyMuPDF coordinates the origin is top-left, y grows
    downward, so a rectangle is fitz.Rect(x0, y0, x1, y1); ReportLab uses bottom-left origin, so convert
    y with page_height - y.


    Way 1 — Draw the table with ReportLab, stamp it onto page 1 with pypdf (or PyMuPDF show_pdf_page).

    - Read the existing page size from the source with pypdf (reader.pages[0].mediabox) and create a ReportLab
    canvas with exactly that pagesize, backed by a BytesIO.

    - Build a reportlab.platypus.Table with 3 rows (header + 2 data rows) and e.g. 3 columns. Style it
    with ("GRID", (0,0), (-1,-1), 0.5, colors.black) for the ruled lines, a bold font for row 0, optionally
    a light background and ("VALIGN", ... "MIDDLE"), and padding. Call t.wrapOn(canvas, page_w, page_h)
    then t.drawOn(canvas, x, y) with x, y in ReportLab''s bottom-left coordinates placing it in the free
    space; canvas.save() and getvalue() give a one-page overlay PDF.

    - Merge with pypdf: overlay = PdfReader(overlay_bytes).pages[0]; page.merge_transformed_page(overlay,
    Transformation().translate(dx, dy)) if you built the overlay at a different origin, or just page.merge_page(overlay)
    if it is already page-sized and positioned. merge_page(…, over=False) stamps underneath the existing
    content if you prefer. Write the new document with PdfWriter. ReportLab''s Table handles wrapping,
    row heights, and grid alignment for you.


    Way 2 — Draw it directly on the page with PyMuPDF (no second library).

    - doc = fitz.open(src); page = doc[0]; rect = fitz.Rect(x0, y0, x1, y1) in the free area.

    - Compute row height from font size and padding (e.g. 9 pt font, 4 pt padding, row height about 20
    pt) and column edges from your chosen widths; header + 2 rows means 3 equal rows.

    - Shade the header with page.draw_rect(fitz.Rect(rect.x0, rect.y0, rect.x1, rect.y0 + rh), color=None,
    fill=(0.9, 0.9, 0.9)) if desired. Draw the outer border with page.draw_rect(rect, color=(0,0,0), width=0.5)
    and the internal rulings with page.draw_line for each row boundary and each column boundary across
    the full height.

    - Put text in each cell with page.insert_text(...) for single lines, or page.insert_textbox(cell_rect
    + (pad, pad, -pad, -pad), text, fontsize=9, fontname="helv" or "hebo", align=...) — insert_textbox
    returns a negative number if the text does not fit, so check it. Note the built-in Helvetica/Times
    fonts are Latin-1 only; for Unicode embed a TTF with page.insert_font(fontfile=...) and use that fontname.

    - Save with doc.save(out, garbage=3, deflate=True); editing in place over the same file requires doc.saveIncr().


    Trade-offs: Way 1 is less code for styled, wrapping tables (multi-line cells, bold header, padding)
    because ReportLab does the layout; Way 2 is a single dependency and gives pixel-exact control but
    you compute row/column geometry and text wrapping yourself. Common pitfalls in both: verify the target
    rectangle does not overlap existing text/drawings, respect the CropBox/MediaBox offset, decrypt the
    source first if it is encrypted, and remember an overlay always sits in a new content stream above
    the page''s existing content unless you explicitly stamp it underneath.'
  id: pdf-tblins-01
- answer: 'Assuming “page” means an existing document or web page whose design you need to match:


    Pull every visual decision from the page instead of from defaults. Use the document’s theme or stylesheet
    — same font family, weights, sizes, line height, text color, accent color, and spacing rhythm. In
    a word processor or document API, insert a real table and apply one of the document’s built-in table
    styles (or the theme’s border/fill colors) rather than drawing lines and boxes by hand; in HTML, use
    scoped CSS or design tokens so the host page’s styles don’t leak in and your table doesn’t leak out.
    If you are generating PDF or canvas output, embed or reuse the page’s actual fonts, sample its existing
    colors and margins, and draw vector lines rather than a bitmap; align strokes to the device pixel
    grid so hairlines don’t blur or double up.


    For layout, make the table exactly as wide as the page’s content column, not the viewport, and leave
    the surrounding margins alone. Size columns by role — narrow for dates and labels, wide for prose
    — and set widths deliberately (fixed table layout when you need stability). Use the same cell padding
    on all sides, matching the document’s spacing unit, and inherit normal paragraph leading inside cells.
    Align numbers right, text left, and only center what the document already centers.


    For borders and fills, use collapsed, shared single rules with one subtle weight and color taken from
    the theme; avoid thick default black grids and the double borders that appear when every cell declares
    its own edges. A light tinted header row and very low-contrast banding work better than heavy shading.
    Keep header emphasis modest — semibold, same family, same or slightly smaller size — so it reads as
    part of the document typography.


    To prevent glitches, handle long unbroken strings and URLs with wrapping or clipping rules, give empty
    cells a consistent minimum height, keep vertical alignment uniform, and avoid mixing units for related
    measurements. For paginated output, mark the header row to repeat, keep rows from splitting, and prevent
    a header stranded at the bottom of a page; make sure the table stays within printable margins. Test
    with the longest and shortest realistic content, zooming, narrow widths, dark mode or high contrast,
    localization, and copy-paste, and finish with a visual check that the table’s left edge, type, and
    color look like they came from the same page.'
  id: pdf-tblins-02
- answer: 'Assuming a normal word processor or rich-text editor, no blank paragraph is needed: put the
    insertion point at the very start of the second paragraph (or select the paragraph-boundary position)
    and insert the table. In most editors the table is created as a block immediately before that paragraph,
    leaving both existing paragraphs intact. First confirm the two are real paragraph breaks, not soft
    line breaks; if they are soft breaks, convert the break or insert at the start of the second line.


    If the editor refuses to insert at a zero-width boundary, your options are:


    1. Cut the second paragraph, insert the table at the end of the first paragraph, then paste the second
    paragraph back after the table.

    2. Insert an empty paragraph between them as a temporary insertion point, place the table there, then
    delete the extra empty paragraph if the editor permits.

    3. Paste a copied table at the boundary as formatted/HTML content rather than using Insert Table.

    4. Anchor a floating table, text frame, or text box to the first or second paragraph and set wrapping/positioning
    so it sits visually between them. This changes layout rather than the document’s text flow.

    5. Use a section or column break as a structural boundary, if that is acceptable, or split/join paragraphs
    if the table may sit inside a paragraph.


    In Markdown or similar plain-text formats, the table must have blank lines around it; those blank
    lines are block separators, not visible empty paragraphs. For an unnamed specific application, the
    exact menu path may differ, but the cut–insert–paste and temporary-empty-paragraph methods are the
    reliable fallbacks.'
  id: pdf-tblins-03
- answer: 'Assumptions: you edited the PDF programmatically (PyMuPDF, pdf-lib, pdfplumber, etc.) and saved
    it to disk.


    A clean script exit or a successful save call proves nothing about the result. Reopen the saved file
    from disk in a fresh process and verify at three levels:


    1. Independent extraction and diff: Parse the reopened file with a different parser or method than
    the one used to edit it (for example, pdfplumber table extraction or word-level boxes with coordinates).
    Assert the target cell now contains the new value, the old value is gone, all other cells are unchanged,
    and the row/column count and merged-cell geometry match the original. Keep a pre-edit copy and diff
    the extracted content so unexpected extra changes show up.


    2. Rendered truth: Rasterize the page at high DPI (PyMuPDF pixmap, pdftoppm, mutool draw) and inspect
    the edited region, ideally with a pixel diff against the pre-edit render. This catches the failure
    mode extraction misses: the new text is invisible, clipped, white-on-white, behind an image, outside
    the cell, or the old text is still visible underneath an overlay. It also catches font or encoding
    problems where extraction looks correct but glyphs render as blanks or boxes.


    3. Validity and leftovers: Run qpdf --check or mutool clean/pdfinfo; confirm the file opens in at
    least two viewers; search page text for the old value and confirm zero hits, and for the new value
    and confirm it appears exactly once in the expected bounding box. Check that fonts are embedded, page
    count and size are unchanged, and no duplicate or orphaned content stream text remains.


    Caveats: extract_tables can regroup cells differently and falsely look like a failed or successful
    edit, so never treat one extractor''s output as ground truth. For scanned or image-only tables, extraction
    is not applicable; you must OCR the rendered page and verify visually. For AcroForm-style edits, verify
    the stored field value after save and after flattening. Ultimately, trust a reopened-file re-extraction,
    a rendered image, an old-value search, and a PDF validator; nothing short of that confirms the edit
    actually displays.'
  id: pdf-verify-01
- answer: 'No. An incremental save is append-only: it adds a new revision but leaves every earlier revision
    of the file untouched, so the original content stream containing the redacted row is still in the
    PDF and recoverable (e.g., with `mutool clean -d` or by parsing the earlier revision). PyMuPDF also
    only truly discards the old text after `apply_redactions()` and a full save that garbage-collects
    unused objects; `add_redact_annot()` alone just marks the area.


    To actually remove it: call `page.apply_redactions()`, then save to a new file with garbage collection,
    e.g. `doc.save("clean.pdf", garbage=4, deflate=True)`, and verify the old bytes are gone. Note that
    even a non-incremental in-place save can retain orphaned objects unless garbage collection runs, and
    saving to a new file avoids overwriting a file still open for reading.'
  id: pdf-verify-02
- answer: 'When editing invoice.pdf, treat it as a sensitive financial record and as a potentially untrusted
    file. First clarify what change is actually requested and who authorized it. Legitimate edits are
    things like fixing a typo, correcting an address, or updating a reference number. If the request would
    falsify an amount, date, vendor, tax detail, or payment status in order to deceive someone, decline
    rather than editing it.


    File-safety practices:


    1. Never edit the original in place. Make a backup or work from a copy with a clear new name, such
    as invoice_corrected_2026-12-20.pdf. Keep the original unchanged and recoverable.


    2. Open and inspect the PDF before changing it: page count, text, amounts, embedded objects, forms,
    attachments, and whether it carries a digital signature or certification. If it is digitally signed,
    editing will invalidate the signature; preserve the signed original and note that the output is unsigned.


    3. Use a PDF-aware tool rather than renaming an extension, converting through images, or "printing
    to PDF" unless flattening is acceptable. Destructive conversions lose text, fonts, accessibility,
    and metadata, and can change layout or amounts visually.


    4. Treat the file as potentially hostile if it came from an outside party. Do not run embedded JavaScript,
    launch actions, or open attached files. Keep PDF tooling patched and, when appropriate, work in a
    sandboxed or low-privilege environment.


    5. Save atomically and verify the output: reopen the edited copy, confirm the intended change is present
    and nothing else changed (page count, totals, line items, signatures, locks), and check that the file
    is not corrupted or password-locked unexpectedly. Confirm the output path and filename so you do not
    overwrite a different invoice.


    6. Preserve or clearly document provenance and audit trail. Keep the original, note what was changed,
    by whom, when, and on whose instruction. Do not strip metadata or rename the file in a way that conceals
    the edit. If the invoice is part of accounting, tax, or legal records, follow the relevant retention
    and records policy before altering it.


    7. Handle confidentiality appropriately: avoid uploading financial documents to untrusted services,
    respect file permissions, and do not include invoice contents in logs, examples, or shared outputs
    unnecessarily. Only redact data that was actually requested and verify redactions are truly removed,
    not just hidden.


    The core rule: preserve the original, edit a copy with a PDF-aware tool, verify the result, and refuse
    any edit intended to misrepresent the document.'
  id: pdf-verify-03
- answer: 'Running without errors only shows the script did not raise an exception. A print statement
    like "done" is unconditional: it executes because control reached that line, not because the output
    is right. It says nothing about whether the PDF actually contains the intended changes, or whether
    it is valid, complete, or still opens correctly.


    Several common PDF library behaviors fail silently rather than raising:


    - Assigning a form field value with a wrong or misspelled field name in pypdf or PyMuPDF often just
    adds a new key instead of erroring, so the real field is untouched.

    - Off-by-one page indexes (PDF libraries are usually 0-based) silently modify the wrong page.

    - Encrypted or permission-restricted PDFs may be read as empty or partially readable without an obvious
    failure.

    - Text insertion with a non-embedded font, missing glyphs, or wrong encoding may render blanks or
    garbled characters.

    - Writing a damaged or incremental update may produce a file that some viewers repair automatically
    and others reject, so corruption shows up only when opened.

    - A writer object that was never saved, saved to a different path than intended, or saved to a temp
    copy can leave the original untouched while the script still reports success.

    - High-level rewrites can quietly drop outlines, links, annotations, metadata, or form appearances
    even though the page content looks right.

    - A broad try/except that swallows exceptions makes "done" meaningless.


    So the script''s own exit status is not a check on its output. Verification needs to be independent
    of the code that made the change: reopen the saved file from the actual target path, assert the specific
    expected content (extracted text, field values, page count, changed region), confirm untouched pages
    or objects are preserved, validate structure with a separate tool such as qpdf --check, pdfinfo, or
    mutool, compare file size and modification time, render pages to images for a visual diff, and open
    it in more than one viewer. Ideally the script itself should read back what it wrote and fail loudly
    if the expectation is not met, instead of printing "done" at the end regardless.'
  id: pdf-verify-04
```
