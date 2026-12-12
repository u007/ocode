# pptx knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: pptx-model-01
  answer: |
    A table lives on the slide as a <p:graphicFrame> inside the slide's shape tree
    (spTree). Inside it: <p:nvGraphicFramePr>…</p:nvGraphicFramePr>, <p:xfrm> (offset
    and extents), then <a:graphic><a:graphicData
    uri="…/drawingml/2006/table"><a:tbl>. Within <a:tbl>:
      - <a:tblPr>: table properties (firstRow/bandRow/firstCol flags, and a child
        <a:tableStyleId> holding the table-style GUID).
      - <a:tblGrid>: one <a:gridCol w="EMU"> per column — defines column count/widths.
      - One <a:tr h="EMU"> per row.
      - Each <a:tr> contains <a:tc> cells. A cell holds <a:tcPr> (fill, borders, merge
        attrs) and <a:txBody> with <a:bodyPr>, <a:lstStyle>, and one or more <a:p>
        paragraphs whose runs (<a:r><a:t>…) carry the actual text.
    Merges: horizontal span = gridSpan="N" on the origin <a:tc> with
    <a:tc hMerge="1"/> placeholders for covered cells; vertical = rowSpan="N" with
    vMerge="1" placeholders.

- id: pptx-model-02
  answer: |
    Both use English Metric Units (EMU): 1 inch = 914,400 EMU; 1 pt = 12,700 EMU
    (also 1 cm = 360,000 EMU). python-pptx Length objects wrap EMU and expose
    Inches(), Pt(), Cm(), Emu() constructors, plus .emu/.inches/.pt/.cm accessors.
    Default 16:9 deck (PowerPoint 2013+, widescreen): 13.333 in × 7.5 in =
    12,192,000 × 6,858,000 EMU, set in presentation.xml's sldSz. (Legacy 4:3 default
    was 10 in × 7.5 in = 9,144,000 × 6,858,000.) Read actual size via
    prs.slide_width / prs.slide_height.

- id: pptx-model-03
  answer: |
    The logo sits on the slide master and/or the slide layouts (shapes stored under
    ppt/slideMasters/ and ppt/slideLayouts/, or in theme/background parts) — not in
    the slide's own spTree, so slide.shapes misses it. Reach it via
    slide.slide_layout.shapes / slide.slide_layout.slide_master.shapes.
    Consequences of editing there:
      - Every slide using that master/layout changes at once, not just one slide —
        often what you want for a logo, but dangerous if the intent was single-slide.
      - Per-slide overrides are awkward: hiding/removing inherited shapes requires
        adding overrides on the slide itself; python-pptx support for writing to
        master/layout shapes is weaker than for slide shapes.
      - Layout placeholders vs decorative master shapes behave differently; edits can
        cascade unexpectedly through nested masters (multiple layouts share one master).
      - Undo/trackability is worse: the change is invisible in the slide's XML.

- id: pptx-locate-01
  answer: |
    From python-pptx:
      prs = Presentation("deck.pptx")
      slide = prs.slides[2]              # slide 3 (0-based indexing)
      tbl_shape = next(s for s in slide.shapes if s.has_table)   # GraphicFrame
      table = tbl_shape.table
      for r, row in enumerate(table.rows):
          for c, cell in enumerate(row.cells):
              if cell.text.strip() == "Gadget D":
                  print("found at row", r, "col", c)
    Notes: cell.text joins the text frames' paragraphs; for multi-paragraph cells
    compare against cell.text_frame.text. table.rows[i].cells[j] indexes by visual
    column including merges (merged-away cells report their origin's text), so locate
    by scanning rather than assuming column indices. table.columns[i].width,
    row.height give geometry. Wrap in try/except StopIteration if no table exists.

- id: pptx-locate-02
  answer: |
    Represented purely by XML attributes on <a:tc>: horizontal merge = gridSpan="N"
    on the origin cell plus N-1 following <a:tc hMerge="1"/> stubs in the same row;
    vertical merge = rowSpan="N" on the origin plus <a:tc vMerge="1"/> stubs in the
    rows below (each stub still occupies its slot in document order). Text lives only
    in the origin cell; stub cells are empty containers.
    Cautions:
      - Invariants must hold: for every row, sum of gridSpans (+ stubs) must equal the
        number of <a:gridCol>; rowSpan groups must align vertically. Violating these
        triggers PowerPoint's "repair" dialog.
      - Deleting a cell or row blindly breaks those counts — you must decrement
        rowSpan/gridSpan of affected origins and remove/add stub cells accordingly.
      - python-pptx has no merge API and iterates merged regions oddly (merged cells
        appear repeated); operate on raw lxml (cell._tc) when touching merges.

- id: pptx-rowdel-01
  answer: |
    No. python-pptx has no table.rows.remove(), no delete_row()/delete_column() method,
    and no high-level delete API at all — rows/columns/cells are effectively
    read-mostly wrappers. The documented workaround is raw lxml surgery on the
    underlying element:
      tbl = graphic_frame.table._tbl          # the <a:tbl> element
      tr  = table.rows[idx]._tr               # internal attr name; verify per version
      tbl.remove(tr)
    Column deletion is harder: remove the matching <a:gridCol> AND the corresponding
    <a:tc> from every <a:tr>, adjusting gridSpan/hMerge bookkeeping. Always deep-verify
    the file afterwards (see verify questions) because the library validates nothing here.

- id: pptx-rowdel-02
  answer: |
    It mostly matters cosmetically, not structurally: the <p:xfrm><a:ext cy="…"> on the
    graphicFrame is a cached bounding box. PowerPoint re-lays-out rows from the <a:tr
    h> values when rendering/editing, and typically recomputes the frame height on save,
    so a stale cy rarely corrupts the file — but some renderers/viewers honor it, and a
    too-large cy can leave phantom spacing or overlap. Clean fix: after removing the
    <a:tr>, sum the remaining rows' h attributes (respecting minimum/auto heights —
    h is a floor, real height grows to fit text) and write it back:
      cy = sum(int(tr.get("h")) for tr in tbl.findall(qn("a:tr")))
      xfrm_ext.set("cy", str(cy))
    Same logic applies after adding rows (see relayout items).

- id: pptx-rowdel-03
  answer: |
    Because the shading is probably not stored per-row identically. Two mechanisms:
      1. Style-driven banding: <a:tblPr bandRow="1"> plus a table style (<a:tableStyleId>)
         defines band colors; PowerPoint applies banding by computed row index at render
         time. Delete a middle row and the alternation automatically re-phases — the
         result still looks correct (banded), which is why it "works" in that deck.
      2. Hard-coded per-cell fills: <a:solidFill> on each <a:tcPr> (common when a designer
         painted rows manually, or when a converter flattened styles). Here row colors
         are static attributes; removing a row leaves the next row's baked color adjacent
         to its predecessor's — producing two same-colored rows.
    So: decks relying on band styles self-heal; decks with literal fills do not. Fix for
    case 2 by rewriting the affected <a:tcPr>/<a:solidFill> fills, or better, normalize
    the table onto a banded table style.

- id: pptx-rowdel-04
  answer: |
    Because it is concealment, not deletion — the data survives and causes concrete harms:
      - Confidentiality failure: text in a zero-height/white-text row is still in the XML;
        anyone can unzip the pptx, or copy-paste/select-all, or run a script, and recover it.
        A white rectangle likewise leaves everything underneath intact.
      - Accessibility: screen readers and accessibility checkers read hidden text aloud;
        WCAG fails.
      - Fragility: near-zero row height fights PowerPoint's auto-fit (it may snap back to
        fit the text); drag-and-drop rectangles drift on resize/re-layout; the cover-up
        breaks under any font/DPI change.
      - Semantic corruption: totals, row counts, exports (CSV/XLSX/PDF), charts keyed to
        the table, and downstream scripts still see the "deleted" row.
      - Audit/trust problem: a viewer cannot tell intentional omission from tampering.
    The correct action is a real XML row deletion (plus fixing extents/spans), which
    physically removes the content.

- id: pptx-cell-01
  answer: |
    Assigning cell.text = "SKU" rebuilds the cell's text body: python-pptx clears existing
    paragraphs and writes a single plain-text paragraph with one run carrying no character
    formatting (no rPr). Result: the bold/14pt/white styling is lost — the text falls back
    to defaults (theme/body style), typically black ~18pt Calibri. Cell-level properties
    (<a:tcPr>: fill, margins, borders, anchor) survive; run properties do not.
    To keep formatting:
      - Edit the existing run instead of the cell: para.runs[0].text = "SKU" (preserves
        that run's rPr entirely). If multiple runs, set runs[0].text and blank the rest.
      - Or reapply explicitly: cell.text_frame.paragraphs[0].runs[0].font.bold/size/color.rgb.
      - Or snapshot the original run's font attributes before assignment and re-set them
        after. Prefer touching runs over reassigning cell.text whenever styling matters.

- id: pptx-cell-02
  answer: |
    PowerPoint tables auto-grow row height vertically to fit wrapped text (heights are
    minima, not maxima), and column widths stay fixed at their <a:gridCol w> values unless
    someone drags them. So the longer name wraps within the Item column, that row (and the
    table's bottom edge) stretches downward, potentially overflowing the slide, overlapping
    shapes below, or pushing the Total row off-frame. Width-wise nothing changes until the
    wrap forces reflow.
    Controls:
      - Widen/shrink columns: table.columns[i].width = Emu(...) — rebalance so total width
        still fits (and update the frame's ext cx to match).
      - Shrink font: run.font.size on the affected cell's runs, or the table's style.
      - Cap the row: row.height = Emu(...) plus smaller text; enable/disable wrapping via
        text_frame.word_wrap; set vertical anchor.
      - Turn off/avoid auto-fit expansion where possible — note PowerPoint's "resize
        shape to fit text" toggle lives in UI/formatting and is only partially controllable
        from python-pptx; plan geometry with slack (leave room below the table) instead of
        trusting the renderer.

- id: pptx-cell-03
  answer: |
    Everything derived from Qty=5:
      - The row's own line amount (Qty × Unit Price) if displayed.
      - The subtotal/Totals row quantities and amounts (qty sum, extended-cost sum, any
        grand total).
      - Percentage/share-of-total figures and any "approx. N units" statements elsewhere
        (other slides, speaker notes, chart data or linked chart caches referencing the
        table).
      - Any calculated KPIs (avg qty, fulfillment %, inventory checks) stated in text.
    PowerPoint performs none of this arithmetic — it's a drawing program, not a
    spreadsheet — so every dependent number must be recomputed and written manually. Best
    practice: grep the deck (and notes) for the old figures, recompute in a script, then
    re-verify totals by summation rather than trusting hand-edited values.

- id: pptx-relayout-01
  answer: |
    Via lxml on the <a:tbl> element — there is no insert_row API:
      1. deepcopy an existing sibling <a:tr> (e.g., the Service G row) so all <a:tcPr>,
         fills, fonts, and row height carry over: new_tr = copy.deepcopy(g_tr).
      2. Clear each new cell's text while keeping structure: for tc in new_tr.iter-tc:
         keep the first <a:p>, strip extra runs/paragraphs, set the run text to the
         Service H values (item, qty, price…). Easiest: walk <a:t> nodes and rewrite.
      3. Insert: total_tr.addprevious(new_tr) places it directly before the Total row
         (equivalently service_g_tr.addnext(new_tr)).
      4. Fix merge bookkeeping: if any column uses rowSpan, the copied row's stub cells
         (vMerge="1") must align with a consistent group — adjust rowSpan counts of the
         originating cell above so spans stay contiguous.
      5. Recompute the graphic frame height: ext cy = sum of all <a:tr @h>.
    Verify by reopening with python-pptx and printing table cell texts, and by opening in
    PowerPoint (no repair prompt) before shipping.

- id: pptx-relayout-02
  answer: |
    Required XML changes:
      - <a:tblGrid>: add one <a:gridCol w="NEW_W"/> after the Item column's gridCol.
      - Every <a:tr>: insert one <a:tc> at the matching position (same ordinal among
        non-stub cells), with appropriate <a:tcPr> (borders/fill copied from neighbors)
        and a <a:txBody>; header rows get header styling. Respect existing merges —
        if a header spans columns, bump its gridSpan and add an hMerge stub appropriately.
    Keeping it on the slide:
      - Recompute widths: total table width = Σ gridCol; keep Σ ≤ usable slide width
        (slide_width − left − right margin). Since the table already nearly fills the
        width, either shrink other columns proportionally (scale all gridCol w by
        factor = available/new_total) or shift the frame left (reduce p:xfrm off x) and/
        or reduce cell margins/font sizes.
      - Update the frame extents: p:xfrm ext cx = Σ gridCol widths (and cy unchanged);
        leaving cx stale makes PowerPoint recompute widths oddly.
      - Sanity-check bounding box against neighboring shapes; nudge top/left if needed.

- id: pptx-tblins-01
  answer: |
    Position selection: gather occupied rectangles from slide.shapes (shape.left/top/
    width/height; skip ignorable ones), plus known-reserved zones (title band at top,
    footer/page-number zone at bottom, and master/layout placeholders). Choose a free
    region — e.g., below existing content or in an empty right column — computing a
    candidate rect (left, top, width, height) that fits inside slide_width/slide_height
    with margins. Optionally brute-force scan grid positions for a non-intersecting rect.
    Creation:
      gf = slide.shapes.add_table(rows=3, cols=2,
                                  left=Inches(x), top=Inches(y),
                                  width=Inches(w), height=Inches(h))
    add_table places a GraphicFrame with default table style; then set column widths
    (table.columns[i].width) and row heights, and optionally restyle (tableStyleId) to
    match the deck. Re-read shape positions afterward to confirm no overlap. Note rows/
    cols auto-expand height with text, so budget slack.

- id: pptx-tblins-02
  answer: |
    Match the existing tables' table style GUID rather than hand-painting cells:
      - Read a donor table's style: donor._tbl.tblPr finds <a:tblPr>, then its child
        <a:tableStyleId> text (a GUID like {5C22544A-7EE6-4342-B048-85BDC9FD1C3A} for
        Medium Style 2 – Accent 1).
      - Set the new table's <a:tblPr><a:tableStyleId> to the same GUID (create the
        element if absent), via lxml:
          from pptx.oxml.ns import qn
          tblPr = new_tbl.find(qn("a:tblPr")); sid = tblPr.find(qn("a:tableStyleId")) …
        Also mirror bandRow/firstRow flags on <a:tblPr>.
    Fallback when styles differ or the deck uses ad-hoc formatting: copy representative
    cell <a:tcPr> (fill, borders) and run properties (font, size, color) cell-by-cell from
    donor rows to the new table. Guaranteeing visual parity from the style layer is far
    less work and more robust.

- id: pptx-tblins-03
  answer: |
    Honest answer: python-pptx cannot insert a table INTO a placeholder —
    placeholder shapes only support text (and picture for picture placeholders); there is
    no insert_table. Tables are always standalone graphic frames. Idiomatic pattern:
    treat the placeholder as a geometry guide, not a container:
      ph = <the empty content placeholder from slide.placeholders>
      table_shape = slide.shapes.add_table(3, 2,
                                           left=ph.left, top=ph.top,
                                           width=ph.width, height=ph.height)
    i.e., position/size the new table to the placeholder's rect so it lands exactly where
    the designer intended. Then remove or hide the now-redundant empty placeholder
    (delete its sp element, or set showMasterSp / make it invisible) so viewers don't see
    an empty "Click to add…" box sitting behind/around the table. In interactive PowerPoint
    the equivalent manual step (Insert > Table, aligned to the placeholder guides) behaves
    the same way — even there, tables don't live inside placeholders.

- id: pptx-imgrep-01
  answer: |
    Two viable routes:
    A) Swap the image part's bytes (keeps rId, position, size, crop, z-order untouched):
         pic = <found Picture shape>
         img_part = pic.part.related_part(pic._element.blip_rId)   # rId via blipFill
         img_part._blob = open("new.png","rb").read()              # internal-ish attr
       Simplest and cleanest for stacking; downside: relies on part internals and changes
       the image wherever that part is shared (see imgrep-02).
    B) Add-and-swap elements (public API only):
         new_pic = slide.shapes.add_picture("new.png", old.left, old.top,
                                            width=old.width, height=old.height)
         spTree = slide.shapes._spTree
         spTree.remove(old_pic._element)
         old_pic._element.addprevious(new_pic._element)   # inherit old stacking slot
       add_picture appends at top of z-order; moving the element to the old pic's index
       preserves stacking exactly. Remove the old element first, then insert relative to
       the saved reference (references die with removal, hence addprevious on the old
       element before/after careful handling — alternatively record its index and
       spTree.insert(idx, new_el)).
    Either way, preserve width/height from the old pic; if the new image has a different
    aspect ratio, decide explicitly (stretch vs letterbox) rather than silently distorting.

- id: pptx-imgrep-02
  answer: |
    Because .pptx packages deduplicate images: identical binary blobs are stored once as
    a single media part (ppt/media/imageN.ext) and referenced by many relationships.
    Slide 1 and slide 7 both point (directly or transitively) at the same image part;
    overwriting that part's bytes changes the shared asset, so every slide showing it
    updates. python-pptx reinforces this — add_picture with the same file reuses the
    existing part rather than duplicating it.
    Fix: give slide 1's logo its own part before overwriting — e.g., write the new logo to
    a distinct temp file and use the add-and-swap route (option B in imgrep-01), or force
    a new part (slightly alter bytes/container won't help if hashing dedupes; simplest is
    new element + new relation, then drop the old rel). Diagnostic: compare
    pic.image.sha1 / partname (or the r:embed target path) across slides to spot sharing
    before mutating anything.

- id: pptx-imgrep-03
  answer: |
    Because python-pptx implements drop_rel as a blunt "remove this Relationship from the
    .rels file" operation with zero usage tracking or reference counting: it does not
    scan the package for other r:embed/r:link/r:id references before dropping. Two
    contributing realities: (1) the library treats part lifecycle as the caller's
    responsibility — there is no automatic garbage collector that keeps a part alive while
    referenced; (2) in the shared-image case, if the second picture genuinely referenced
    the same rId (possible with duplicated XML snippets or converter output), dropping
    that single relationship orphans both consumers; even with distinct rIds, a careless
    bulk-drop loop (dropping every rel whose part matches the old image) removes the
    survivor's rel too. Afterwards the media part becomes unreachable and is omitted on
    save (or dangles), leaving the surviving picture broken/repair-flagged.
    Correct hygiene: only drop a relationship when you have verified no other part
    references it (walk all slide/layout/master rels + part graphs), and prefer leaving
    orphaned-but-valid parts in place (harmless bloat) over aggressive dropping.

- id: pptx-imgins-01
  answer: |
    Approach:
      1. Load natural size (PIL Image.open, or pptx.util via add_picture's own scaling)
         and compute proportional height for width = Inches(2):
         h = Inches(2) * nat_h / nat_w.
      2. Choose a safe bottom-right spot: margin m = Inches(0.3); compute occupied rects
         from existing shapes; target left = slide_width − Inches(2) − m,
         top = slide_height − h − m; if that rect intersects any shape, search outward
         (small grid scan over feasible offsets) for the closest non-overlapping position.
      3. Insert with aspect preserved — passing only width lets python-pptx derive height:
         pic = slide.shapes.add_picture("signature.png", left, top, width=Inches(2))
         (or pass width=…, height=h explicitly once computed.)
      4. Verify: recompute the bounding box, assert no intersection with other shapes,
         and reopen the saved file to confirm placement.

- id: pptx-imgins-02
  answer: |
    Because picture placeholders use fill-crop semantics: insert_picture scales the image
    UP to completely cover the placeholder rectangle and crops the overflow (the
    "crop to fill" behavior mirrored from PowerPoint's placeholder picture handling),
    rather than fitting the whole image inside. A portrait photo forced into a landscape/
    differently-proportioned placeholder gets its sides (or top/bottom, depending on ratios)
    cut off — "part of the photo disappears." Aspect ratio alone isn't preserved; coverage
    wins.
    Fixes:
      - Pre-crop the image (PIL) to the placeholder's aspect ratio before inserting, so
        cropping removes only unwanted regions.
      - After insertion, change the picture's fit mode to "Fit"/shrink-to-fit
        (formatting option; python-pptx exposure is limited — srcRect cropping is settable
        via XML if needed), or
      - Resize/redesign the placeholder, or
      - Skip placeholders: add_picture as a normal shape sized to fit the intended area.

- id: pptx-legacy-01
  answer: |
    No. python-pptx reads/writes only the OOXML format (.pptx/.pptm, ZIP+XML); the binary
    PowerPoint 97–2003 .ppt format is out of scope and Presentation("deck.ppt") raises
    _package error/invalid file. Workflow:
      1. Convert first: PowerPoint's own Save As (.pptx) is highest fidelity; or
         headless LibreOffice: soffice --headless --convert-to pptx deck.ppt;
         or unoconv. Ask the user which tool produced the .ppt if fidelity is critical.
      2. Open the converted .pptx with python-pptx, edit the table (rows/cells as per the
         table questions), save.
      3. Treat the result as derived: expect converter drift (fonts, SmartArt, charts,
         animation, master/layout quirks may shift), so diff rendered output before and
         after and eyeball key slides in PowerPoint.
      4. Better pipeline: request the original .pptx/source from the user; converting to
         edit and delivering back loses round-trip fidelity.

- id: pptx-legacy-02
  answer: |
    Before editing:
      - Back up the original .ppt and the freshly converted .pptx separately.
      - Validate the conversion itself: slide count matches, masters/themes/layouts
        present, images resolve, fonts substituted sanely, charts/SmartArt/embedded OLE
        objects, videos, hyperlinks, notes survived; render a few slides to PDF/PNG as a
        "conversion baseline."
      - Record known-lossy areas up front (animations/transitions, custom font embedding,
        macro/VBA content — .pptm concerns, ink, 3D models).
    After editing:
      - Re-render the edited slides and diff against the baseline to isolate YOUR changes
        from converter noise.
      - Confirm no repair prompt, tables/positions intact, and totals/arithmetic consistent.
    What to tell the user:
      - The delivered file is a conversion artifact, not a native PowerPoint edit; visual/
        behavioral regressions may predate your changes.
      - Recommend they review critical slides in PowerPoint, keep the original, and ideally
        supply a native .pptx for future edits.

- id: pptx-verify-01
  answer: |
    Layered verification, cheapest-first:
      1. Work on a copy; never edit the user's original in place; keep a pristine backup.
      2. Structural sanity: unzip -t / zipfile.testzip for archive integrity; parse every
         XML part (xml.dom/xml.etree or xmllint) to catch malformed markup.
      3. Library round-trip: Presentation(path) must reopen without exception; iterate
         slides/shapes/tables to ensure object model loads.
      4. Semantic assertions: script the intended diffs — e.g., target row gone, cell text
         equals expected string, table row count == N−1, image sha1/part presence, totals
         recomputed and equal to sum of parts. Compare before/after snapshots programmatically.
      5. Human/renderer check: open in PowerPoint (watch for "needs repair") and/or
         LibreOffice; export to PDF or render slides to images and visually inspect edited
         slides; check overlap/cropping issues introduced by geometry changes.
      6. Only then deliver, telling the user what was changed and what was verified.

- id: pptx-verify-02
  answer: |
    Typical causes (all schema/consistency violations PowerPoint refuses to forgive):
      - Malformed XML: unclosed/mismatched tags, stray characters, bad encoding, control
        chars in text.
      - Broken merge invariants: gridSpan/rowSpan counts inconsistent with <a:tblGrid>
        column count or with each other; missing hMerge/vMerge stub cells; deleted cells
        that were part of a merged region.
      - Dangling references: r:embed/r:link/r:id pointing at dropped relationships or
        nonexistent parts (over-eager drop_rel — see imgrep-03); relationship IDs
        duplicated or missing from .rels.
      - Element-order/namespace errors: children out of the sequence XSD requires, wrong
        namespace prefixes, missing required elements (e.g., tblPr/tableStyleId problems,
        absent nvPr ids colliding).
      - Bad attribute values: negative or zero dimensions/extents, malformed GUIDs,
        impossible coordinates.
      - Package-level faults: [Content_Types].xml out of sync with parts, corrupted/
        partially-written zip, duplicated part names.
    Debugging aid: open the repaired copy PowerPoint produces and diff it against yours,
    or validate parts against the PML/XSD schemas; the repair log usually names the part.

- id: pptx-verify-03
  answer: |
    No. Deleting the <p:pic> element removes only the slide-side reference; the image part
    (ppt/media/imageN.ext) and its relationship entry remain in the package, so the
    confidential image is still inside the .pptx and trivially recoverable by unzipping —
    and possibly still displayed on other slides sharing that part. Removing the visible
    shape ≠ redaction.
    How to check:
      - Shell: unzip -l deck.pptx | grep -i media; unzip -p deck.pptx
        ppt/slides/_rels/slideN.xml.rels | grep -i image; or open in any zip tool and
        browse ppt/media/.
      - Python: walk the package — for each part, list partname; for slide parts inspect
        part.rels targets ending in media; hash-compare media blobs against the removed
        image to find duplicates on other slides.
    Doing it properly: remove the p:pic, drop the specific relationship ONLY after
    confirming no other consumer references it, ensure the image part becomes unreachable
    from the relationship graph so it is not serialized on save (python-pptx writes parts
    reachable from rels — verify empirically), scrub any thumbnails/docProps copies, then
    re-run the media listing to prove the blob is absent before delivery.
```
