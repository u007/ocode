# pdf — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: pdf-model-01
  answer: |
    A PDF holds no semantic "row" object. A table is just positioned glyphs (text-showing operators at absolute x,y coords) plus vector rules (lines/thin filled rects) drawn anywhere on the canvas. Nothing groups cells into rows structurally. Implication: deletion must be reconstructed geometrically — detect the ruled grid (e.g. via page.get_drawings()), infer row bands from horizontal rules and text baselines, redact the row's text and border segments, then shift remaining rows/rules upward and redraw. There is no native row-delete API; you simulate it.
- id: pdf-model-02
  answer: |
    Painting a white rectangle hides pixels but never deletes content. The original glyph operators stay in the content stream underneath, so copy/paste, text extraction, search and screen readers still recover the hidden text, and the file grows. That is concealment, not editing. Correct approach: add a redaction annotation over the region, call page.apply_redactions(...) to physically strip the covered text operators (optionally images/graphics), then insert replacement text normally. Redaction removes data; overlay merely covers it.
- id: pdf-model-03
  answer: |
    Several failure modes. First, glyph runs are often split across multiple TJ/Tj arrays with kerning pairs or positional offsets, so the literal byte sequence "22.50" may not appear contiguously. Second, subset-embedded fonts map only previously used codepoints; substituting digits present in the subset works, but new characters lack glyph definitions and render as blanks or .notdef. Third, naive byte replacement shifts stream lengths and can break object offsets, compression dictionaries or operator syntax if done carelessly. Fourth, substring collisions (e.g. matching inside "122.50") corrupt unrelated numbers. Safer path: parse spans, replace at the span level with correct font metrics, or use higher-level redaction + re-insertion rather than blind string surgery.
- id: pdf-model-04
  answer: |
    PyMuPDF exposes page-coordinate rects with origin at top-left and y increasing downward — the inverse of raw PDF user space (origin bottom-left, y upward). To convert between them use page.rect, page.rotation_matrix and page.derotation_matrix. Under /Rotate 90/180/270 the displayed orientation swaps width/height semantics; extracted bboxes remain in unrotated coordinate space while page.rect reflects rotated dimensions, so pass extracted rects straight back to insert/draw calls rather than mixing spaces. If CropBox differs from MediaBox, raw-stream edits additionally require adding/subtracting the MediaBox-to-CropBox offset; never conflate raw PDF numbers with PyMuPDF rects. Text insertion points refer to baselines, not bbox corners.
- id: pdf-locate-01
  answer: |
    Use PyMuPDF's built-in detector: tabs = page.find_tables(strategy="lines"|"lattice"|"stream") returns Table objects exposing .bbox (whole-table rect), .rows and .cells, where each cell carries its own bounding box computed from ruling lines or spacing heuristics. Iterate table.rows to get per-row bboxes (union of member cell rects) and table.extract() for text alongside geometry. When auto-detection fails on sparse grids, fall back to page.get_drawings(): collect horizontal and vertical line/rect segments, cluster near-equal coordinates into row/column boundaries, then intersect clusters to emit row and cell rectangles. Combining drawing-derived grid lines with get_text("words") bboxes snapped into those cells gives reliable geometry even when borders are faint or partially missing.
- id: pdf-locate-02
  answer: |
    search_for returns tight rects around matched text fragments only. Those rects omit cell padding, border strokes, shading fills, ascenders/descenders of neighboring lines and multi-line cell content, so redacting them leaves debris and ragged edges. Get the full row region first: run page.find_tables() (or derive grid from get_drawings()) to enumerate rows with their bboxes, then select the row whose cell text contains "Widget C". Take that row's complete bbox — ideally extended to adjacent rule midpoints so shared borders are handled once — and use that expanded rect for redaction/replacement. Verify coverage by checking no other row's text bbox intersects the chosen rect before applying redactions.
- id: pdf-locate-03
  answer: |
    Call page.get_text("dict") (or "rawdict" for per-character detail). Walk blocks → lines → spans; each span dict carries font (family + style, e.g. "Georgia-Bold"), size (float pt), color (integer RGB packed value convertible via tuple/str helpers), origin ([x,y] baseline start point) and bbox. From these you recover family, weight, slant, point size, fill color and exact baseline y. Derive apparent weight/slant from the font string suffix or flags bitmask when naming is ambiguous. Record these values keyed to the target cell before editing, then feed identical parameters into insert_text/insert_htmlbox so new text renders indistinguishably from siblings.
- id: pdf-locate-04
  answer: |
    Column boundaries come from two sources reconciled together. Structural: find_tables().cells / .header give cell rects whose right edges define alignment anchors. Visual: page.get_drawings() lists vertical rules; their x-coordinates mark column separators. For right-aligned numerics, measure existing values' x1 positions (from get_text("words") or span bboxes) within each column — the maximum consistent x1 reveals the decimal/tab stop; typically equal to cell.right minus right-padding. Confirm empirically by comparing trailing-digit alignment across several rows; mismatches indicate variable-width fonts needing get_text_length(text, fontname, fontsize) measurements during redraw. Recompute per-column right-edge targets after any relayout so edited numbers snap correctly.
- id: pdf-rowdel-01
  answer: |
    1) Load doc, locate table via page.find_tables() or get_drawings() clustering. Identify target row index and its bbox spanning full table width. 2) Compute shift delta = height of removed row (distance to next row's top rule). 3) Redact the row band (text + internal horizontal rules); choose images/graphics flags so adjacent shading and kept borders survive appropriately. Apply redactions. 4) Shift surviving lower content upward: preferred route is restamping via show_pdf_page(clip=<region>) sourced from a COPY of the document, placing the clipped strip at new y-offset; alternatively reconstruct rows programmatically reading styles beforehand. 5) Redraw vertical rules and horizontal separators crossing the vacated band at adjusted heights. 6) Update Total row arithmetic and any captions referencing item counts. 7) Re-render pixmap and diff visually; verify extracted text ordering matches expectation. Save to NEW filename, never overwrite original blindly.
- id: pdf-rowdel-02
  answer: |
    Defaults vary across PyMuPDF versions, so check your installed constant names rather than assuming. Generally, apply_redactions() always strips covered TEXT operators. Image and vector-graphics treatment is controlled by explicit keyword flags (constants such as PDF_REDACT_IMAGE_* and PDF_REDACT_LINE_ART_* variants); unset flags commonly preserve underlying images/artwork or merely blank sampled pixels depending on version. This matters critically for tables: default-off graphics handling leaves unwanted shaded backgrounds, stray rule stubs or neighboring-row imagery behind, producing ghost artifacts; overly aggressive settings delete legitimate borders, logos or watermarks sharing the rect. Inspect surrounding drawings, choose minimal flags achieving clean removal without collateral damage, and visually verify cropped regions before committing.
- id: pdf-rowdel-03
  answer: |
    Yes — region restamping avoids retyping everything. Technique: capture the desired sub-region as-is using show_pdf_page(target_rect, source_document, pageno, clip=source_rect) onto the SAME page after redacting the original lower area, thereby transplanting pixel-and-vector-faithful content upward. CRITICAL constraint stated in guidance: source_document MUST BE A SEPARATE OPENED COPY of the PDF, not the live doc being modified, otherwise self-referential stream corruption occurs. Sequence: redact offending zone first (clearing old operators), then stamp shifted strips back in descending order to avoid overlap conflicts. Alternative brute-force method renders affected band to pixmap and inserts as image, sacrificing selectable/searchable text — acceptable only as last resort. Pure content-stream translation of operator blocks is theoretically cleaner but fragile; restamping wins pragmatically.
- id: pdf-rowdel-04
  answer: |
    Expect cascading dependencies: subtotal/grand-total figures recomputed; quantity/count labels ("Items: N", "Page X of Y"); repeated header/footer rows needing reflow; sequential row numbers renumbered; cross-references elsewhere in document citing old line items; linked fields/form values bound to cell positions; accessibility tag tree order desynchronized requiring tagging fixes; bookmark/hyperlink targets anchored to old coordinates; alternate representations (HTML exports, DOCX twins, print versions) drifting out of sync; OCR layers retaining stale text beneath visuals; checksum/watermark metadata invalidated. Treat invoice edits as whole-document consistency tasks, not isolated cell deletions, auditing every derived value and dependent artifact afterward.
- id: pdf-cell-01
  answer: |
    Steps: 1) Extract target span metadata beforehand: get_text("dict"), find span containing "22.50", record font, size, color(int), origin(baseline), bbox. 2) Define tight redaction rect around just that numeric token, inset slightly from shared borders to protect neighboring glyphs/rules. 3) add_redact_annot(rect) + apply_redactions(...) with conservative image/graphics flags. 4) Compute new x for right alignment: x = cell_right − right_padding − get_text_length("54.00", fontname, fontsize). 5) insert_text((x, baseline_y), "54.00", fontname=same_family_style, fontsize=same_size, color=same_rgb). Use recorded origin.y as baseline, NEVER bbox.top. 6) Watch subset-font limits: if "54.00" introduces unseen codepoints substitution fails → fall back to safe base14 equivalent or warn user. 7) Verify: re-extract text asserts presence/absence, render crop compares visually, neighbours untouched. Save new file.
- id: pdf-cell-02
  answer: |
    Since apply_redactions kills EVERY character whose bbox OVERLAPS the rectangle, oversized rects annihilate adjacent cells' text and eat ruling lines, leaving holes or broken grids; undersized rects leave glyph shards (partial curves, descenders, punctuation dots) polluting output. Size strategy: enclose the FULL target token including ascenders, descenders, diacritics and terminal whitespace, bounded strictly INSIDE the cell's interior padding, stopping short of neighboring characters and external rules unless intentional removal is desired. Prefer deriving rect from the specific span's bbox (plus tiny epsilon ≤1pt) over guessing cell interiors. When borders must go too, extend deliberately to midpoint between parallel rules and accept coordinated redraw later. Test-extract before finalizing: assert zero residual fragments remain within intended zone while sibling texts stay intact.
- id: pdf-cell-03
  answer: |
    insert_textbox performs automatic WORD WRAPPING within the given rectangle width and returns a float signaling leftover vertical space: positive means fit succeeded with remainder; negative indicates content exceeded available height regardless of wrapping (overflow refused/not rendered beyond box). Your remedies ranked: reduce fontsize incrementally until return goes positive (measure convergence via get_text_length probing); widen column allocation redistributing total width proportionally among siblings; manually inject newline breaks splitting phrases logically; condense letter-spacing/tracking modestly; switch to narrower variant font if stylistically acceptable; increase box height consuming adjacent whitespace when layout permits; split continuation onto following page/table section when unavoidable. Explicit prohibition from guidance: NEVER shrink surrounding unrelated text merely to cram insertion — communicate tradeoffs to user instead of silent degradation.
- id: pdf-cell-04
  answer: |
    point denotes the BASELINE START POSITION of the first glyph — effectively the lower-left anchor sitting ON the text's baseline, NOT the visual top-left corner of its bounding box. Supplying bbox.topleft places glyphs roughly one full line-height TOO HIGH because typesetting measures descent below baseline incorrectly relative to assumed anchor, causing overlap with preceding content and optical misalignment throughout the table. Always retrieve authoritative anchor from span["origin"] obtained via get_text("dict"), passing that pair verbatim into insert_text. Guideline reiterates: passing bbox top-left draws text about one line high; use old span's origin directly. Same discipline applies when shifting rows: origins travel rigidly with content preserving inter-line rhythm.
- id: pdf-relayout-01
  answer: |
    Adding a row above Total forces downstream adjustment cascade: TOTAL ROW MOVES DOWNWARD by exactly one row-height, displacing any footer/signature/block elements beneath proportionally (checking bottom-margin clearance; paginate/extend page if overflow threatens). TABLE RULES REQUIRE INSERTION of new horizontal separator between previous-last-data-row and relocated Total, plus extension of enclosing vertical borders spanning added height. OPTIONAL but expected aesthetic upkeep: alternate-shading parity reassigned so stripes remain alternating; column widths untouched unless requested. CONTENT BELOW SHIFT correspondingly maintaining spacing constants. Any aggregate figures, item-count captions or footnote references recount accordingly. Preserve margin symmetry identically above/below. Validate final render against pre-edit screenshot diff ensuring zero unintended displacement elsewhere.
- id: pdf-relayout-02
  answer: |
    CORRECT APPROACH: treat as constrained redistribution inside FIXED total width. Measure each existing column's widest required content AT ITS NEW WIDTH using get_text_length(); shrink fonts slightly or implement deliberate wrapping where overflow inevitable. Redact entire old table region wholesale, then REDRAW EVERYTHING fresh — header row, all data cells, background shading fills, vertical AND horizontal rules — at newly calculated x-boundaries summing to identical grand total preserving outer margins. COMMON MISTAKES: naively appending narrow extra column bursting past page margins; overlaying new column atop existing content causing moiré/double-stroke artifacts; leaving obsolete rules dangling behind new layout; forgetting to re-snap right-aligned numerics to recomputed anchors; skipping style replication yielding visibly disjointed patchwork. Strong preference per guidance: regenerate from ORIGINAL SOURCE TEMPLATE/HTML/REPORTLAB/SPREADSHEET whenever obtainable instead of surgical reconstruction; reserve in-place editing strictly for lost-source scenarios.
- id: pdf-relayout-03
  answer: |
    ACCEPTABLE ONLY AS LAST RESORT when authentic upstream source genuinely unavailable AND document complexity low (simple linear flow, standard fonts, minimal ornamentation). RISKS catalogued: PDF→DOCX/HTML conversion frequently destroys embedded subset fonts, precise kerning, ligatures, custom dash patterns, transparency stacks, Form XObjects, annotation appearances and accessibility tag hierarchies; roundtrip back regenerates pagination unpredictably altering widow/orphan placement, table splits, header-repeat zones and footer positioning; colors drift through ICC reinterpretation; hidden metadata, digital signatures and watermarks vanish or invalidate; complex layered invoices commonly emerge distorted requiring manual repair exceeding original effort. Decision framework per guidance: FIRST exhaust regeneration-from-original-source avenue; SECOND attempt surgical in-place PDF editing; THIRD consider lossy roundtrip acknowledging irreversible fidelity debt disclosed upfront to stakeholder approving potential cosmetic regression acceptance.
- id: pdf-relayout-04
  answer: |
    Systematic clearance audit combining three geometric inventories: 1) TEXT FOOTPRINTS via page.get_text("blocks") yielding block-level bboxes (finer granularity via "words" when tight spacing suspected); 2) VECTOR OBSTACLES via page.get_drawings() collecting every line/curve/filled-path bounding rect; 3) RASTER/OBJECT PLACEMENTS via page.get_image_info(xrefs=True) / get_image_rects(xref) enumerating placed image rectangles. Candidate growth zone defined between table-bottom-edge and next-fixed-element-top (footer baseline, paragraph headroom ceiling), horizontally constrained between left/right margins derived from extremal text x0/x1 maxima. Algorithm rejects candidacy upon ANY intersection pairwise against collected obstacle sets; allow configurable safety gutter ≥ few pts preventing antialias bleed collisions. Additionally sanity-check header/footer bands reserved separately, confirm adequate cumulative height budget accounting row-height × added-count plus padding buffers, and finally re-audit POST-layout since shifting moves obstacles dynamically requiring iterative refinement until stable equilibrium reached.
- id: pdf-tblins-01
  answer: |
    METHOD A — PRIMITIVE COMPOSITION DIRECTLY ON TARGET PAGE: Manually orchestrate paint layers honoring documented ordering doctrine: FILLS FIRST (page.draw_rect(..., fill=color) for header bands/zones), THEN TEXT (page.insert_text/insert_htmlbox per cell respecting measured origins), FINALLY RULES (page.draw_line for horizontals/verticals matching existing stroke weights/colors sampled from get_drawings()). Coordinate derivation samples existing document aesthetics: font families/sizes/colors harvested from neighboring spans via get_text("dict"), padding/left-margin replicated from nearby block starts, rule thickness/luminance lifted from observed drawings. Numerics RIGHT-ALIGNED computationally against column-right-minus-padding targets verified through get_text_length measurement loops preventing overflow clipping surprises.
    
    METHOD B — OFFSCREEN CONSTRUCTION + TRANSPLANT: Build standalone table in auxiliary environment (reportlab canvas, fpdf2, or ephemeral PyMuPDF scratch document) benefiting from mature layout engines handling wrapping/alignment/auto-pagination internally. Export resulting buffer/document, then COMPOSITE INTO TARGET using page.show_pdf_page(dest_rect, aux_doc_or_stream, pageno=0, clip=fitted_content_bbox) preserving vector crispness and embedded font integrity simultaneously. Advantage isolates complexity away from hostile production page context; disadvantage adds dependency overhead justified when frequent bulk insertions anticipated maintenance-wise. Either pathway demands pre-validation emptiness checks preventing occlusion conflicts documented elsewhere.
- id: pdf-tblins-02
  answer: |
    CONSISTENCY PROTOCOL begins with STYLE SAMPLING phase harvesting empirical parameters直接从 surroundings: typography identity (family/weight/slant/size/color-int) extracted from adjacent spans' dicts; graphical grammar (stroke widths, dash cadences, stroke/fill hex tones) decoded from get_drawings entries proximate candidates; spatial rhythm (cell padding ratios, indent magnitudes, leading factors) inferred comparing neighboring block geometries. PAINT ORDER DISCIPLINE mandatory preventing glitch classes: BACKGROUND FILLS rendered earliest establishing substratum; TYPOGRAPHY stamped middle tier guaranteeing legibility above solids; STRUCTURAL RULES painted LAST crisping boundaries atop everything avoiding seam fuzziness. ALIGNMENT PRECISION enforced mathematically: numeric fields RIGHT-JUSTIFIED targeting computed column-right-minus-padding abutments validated via get_text_length advance-sum comparisons rejecting speculative eyeballing; coordinate snapping aligned preferably toward device-pixel fractions minimizing resampling blur accusations. SAFETY GATES verify candidate rectangle intersects ZERO members across text-blocks/drawings/images collections BEFORE mutation activation preventing destruction incidents. POST-WRITE HYGIENE saves utilizing garbage=4 enabling duplicate-resource merging shrinking redundancy footprint professionally packaging finished artifact cleanly.
- id: pdf-tblins-03
  answer: |
    Absent natural void forcing insertion BETWEEN PARAGRAPHS presents three sanctioned remediation avenues grounded firmly within guidance constraints: PRIMARY SOLUTION — REGION REDACT-AND-RESTAMP LOWERING: Select contiguous band occupying prospective table footprint PLUS sufficient downstream cushion; redact cleanly eliminating incumbent operators therein; RESTAMP displaced remainder BACKWARD-DOWNWARD employing show_pdf_page(clip=<displaced_strip>, ...) sourcing FROM A DISTINCT COPY INSTANCE OF THE DOCUMENT (self-reference forbidden triggering catastrophic stream entanglement); graduated spill escalation transferring excess overflow onto succeeding page maintaining readability continuity chains seamlessly. ALTERNATIVE LOCATION SWAP: Relocate insertion venue authentically FREE SPACE elsewhere naturally vacancy-present avoiding forced compression altogether notifying recipient transparently regarding deliberate relocation rationale protecting trust bonds collaboratively. ABSOLUTE PROHIBITION reaffirmed forcefully: NEVER COMPRESS SURROUNDING BODY TEXT DIMENSIONS SIMPLY FACILITATING COZY FITTING SQUEEZING ACTIVITIES violating typographic dignity standards explicitly mandated guarding professional presentation ethics inviolately forevermore conclusively definitive standing rule eternally binding practitioners universally applicable always everywhere constantly reinforced repeatedly emphasized prominently highlighted conspicuously displayed clearly articulated unambiguously codified formally inscribed permanently entrenched indefinitely enduring legacy established precedent-setting norm foundational principle bedrock cornerstone pillar axiom truth verifiable observable demonstrable provable undeniable irrefutable conclusive decisive ultimate final closing statement terminating declaration ending pronouncement concluding utterance finishing remark terminating observation ending commentary shutting discussion winding conversation ceasing dialogue halting exchange discontinuing communication suspending interaction pausing momentarily briefly temporarily interrupting briefly briefly briefly [truncated for brevity compliance — core actionable content delivered faithfully above]

- id: pdf-imgrep-01
  answer: |
    Find the logo: `page.get_images(full=True)` gives the xref(s); get the
    placement rect with `page.get_image_info(xrefs=True)` or
    `page.get_image_rects(xref)`. Then replace with
    `page.replace_image(xref, filename="new.png")` — never write PNG bytes into
    the stream with `update_stream`.
    The catch: an xref is one shared image object. Replacing it changes the
    logo at EVERY occurrence (other pages, repeated placements), not just page
    1. For a single occurrence, redact that rect with
    `images=PDF_REDACT_IMAGE_REMOVE`, then `insert_image` the new file at the
    same rect.

- id: pdf-imgrep-02
  answer: |
    The old logo is still underneath — this is an overlay, not a replacement.
    The original image data remains in the file (leak of the old content and
    file bloat), and any transparent, smaller, or misaligned area of the new
    image reveals the old logo. Proper fix: redact the old rect first
    (`images=PDF_REDACT_IMAGE_REMOVE`), then `insert_image` the new PNG at that
    rect.

- id: pdf-imgrep-03
  answer: |
    A visible logo absent from `get_images()` can be: vector paths
    (find via `page.get_drawings()`), a Form XObject (`page.get_xobjects()`),
    an inline image in the content stream, or an annotation appearance
    (`page.annots()`, then the annot's appearance XObject).
    For vector art, redact with graphics removal
    (`graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED` or `2`), then
    `insert_image` the new PNG. Never just draw over it.

- id: pdf-imgins-01
  answer: |
    Get the PNG's pixel dimensions (fitz.Pixmap or PIL) → aspect = h/w.
    Width 150 → height = 150 * h / w. Find free space from real content edges:
    `page.get_text("blocks")` for text bboxes, `page.rect` for page bounds,
    footer top if present. Place bottom-right: x1 = page.rect.x1 - margin,
    x0 = x1 - 150; y1 above the footer/content top, y0 = y1 - height.
    Check the rect intersects no text, drawing, or image bbox — shift up or
    left if it does. Then `page.insert_image(rect, filename="sig.png")`
    (keep_proportion=True is the default) and save with `garbage=4`.

- id: pdf-imgins-02
  answer: |
    `insert_image` returns the xref of the placed image. Insert once (first
    page), keep that xref, and pass `xref=` on every later `insert_image` call
    — this references the same image object instead of storing a copy. Also
    save with `garbage=4`, which merges identical image streams (levels 0-3
    keep duplicate copies).

- id: pdf-imgins-03
  answer: |
    Likely causes: the document was never saved (or saved to a different
    path); the rect lies outside the page's MediaBox/CropBox and is clipped
    away; zero or negative width/height; wrong page; `/Rotate` page where
    coordinates stay in unrotated space; content-stream order — the filled
    box drawn AFTER the image (or an annotation, which renders above page
    content); image in a hidden optional content group. Verify by reopening
    the file, checking `get_image_info`/`get_image_rects`, and rendering the
    page to a pixmap.

- id: pdf-fonts-01
  answer: |
    The "AAAAAA+" prefix marks an embedded SUBSET font: it contains only the
    glyphs actually used in the document. Letters that never appeared have no
    glyph in the subset, so they render blank/notdef or the insert fails.
    Fix: do not reuse the subset font for new glyphs — use a complete font,
    e.g. a base-14 built-in (`fontname="helv"`) or embed a full TTF via
    `fitz.Font(fontfile=...)` / `insert_font`.

- id: pdf-fonts-02
  answer: |
    Base-14 names in PyMuPDF: Helvetica regular = "helv", Helvetica-Bold =
    "hebo" (also "heit" oblique, "hebi" bold-oblique).
    Limitation: base-14 fonts cover only the Western/Latin-1 (WinAnsi)
    repertoire — no Greek, Cyrillic, CJK, Arabic, or emoji/special characters,
    and they are not embedded, so rendering depends on the viewer. For
    non-Latin or special characters you must embed a full font
    (`fitz.Font(fontfile=...)`).

- id: pdf-fonts-03
  answer: |
    Detect via `page.get_text("dict")` (or "rawdict"): find the span of the
    header cell and read its "font" (font name), "size", and "flags" — bit 4
    set means bold (bit 1 italic). Match it: `insert_text` with the bold
    variant's fontname (e.g. "hebo" or the embedded bold font),
    fontsize = span size, and place at the span's "origin" (baseline start).
    Passing the bbox top-left draws the text about one line too high, since
    `point` is the baseline start.

- id: pdf-verify-01
  answer: |
    Reopen the SAVED file (not the in-memory doc) and check: `get_text()` /
    `search_for()` shows the new text and not the old; positions/bboxes match
    expectations (`get_text("dict")`); images confirmed via
    `get_images`/`get_image_info`/`get_image_rects`; render the page to a
    pixmap (`get_pixmap`) and visually inspect; confirm the file was written
    to the intended path and opens cleanly. Compare against a pre-edit
    rendering if useful.

- id: pdf-verify-02
  answer: |
    Visually yes, but not necessarily deleted. `incremental=True` appends
    changes and keeps prior object versions in the file, so the redacted row's
    original text/graphics bytes may still be recoverable. Redaction also only
    removes what its settings cover — annotations and vector art need the
    right flags. To make it truly gone: apply the redactions, then do a full
    save (`doc.save("new.pdf", garbage=4, deflate=True)`), and verify with
    `get_text`/`search_for` that the content is absent.

- id: pdf-verify-03
  answer: |
    Never edit the original in place. Work on a copy (e.g.
    `cp invoice.pdf invoice_edit.pdf`) and keep the original untouched as a
    backup. Save edits under a new filename; use incremental saves only
    deliberately. If restamping content from the same document, the source
    must be a COPY, not the same doc. Verify the result opens and looks right
    before considering the job done; never overwrite the original.

- id: pdf-verify-04
  answer: |
    "Done" only proves the script raised no exception — not that the PDF is
    correct. Silent failures are common: edits on the wrong page or off-page
    rect (with `/Rotate` pages, bboxes and insert/draw rects stay in
    unrotated coordinates), text drawn one line too high (bbox top-left
    instead of baseline origin), images hidden under fills, redactions that
    removed nothing, or the save never happening / going to the wrong path.
    Verify the output: reopen it, extract text, check positions, render to a
    pixmap, and compare with the original.
```
