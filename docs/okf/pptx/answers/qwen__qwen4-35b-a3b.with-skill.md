# pptx — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: pptx-model-01
  answer: |
    A table lives inside a graphic frame on the slide: a `p:graphicFrame` element
    (python-pptx `GraphicFrame`, `shape.has_table == True`) containing `p:xfrm`
    (position/size) and `a:graphic`/`a:graphicData uri=".../2006/table"` wrapping an
    `a:tbl` element. Inside `a:tbl`: `a:tblPr` holds table properties including the
    `a:tableStyleId` GUID; `a:tblGrid` holds one `a:gridCol w="..."` per column (width
    in EMU); each `a:tr h="..."` is a row; each row holds `a:tc` cells, where `a:tcPr`
    holds cell formatting (fill, margins, anchors) and `a:txBody` holds the text as
    `a:p` paragraphs with `a:r` runs and `a:t` text. Horizontal/vertical merges are
    `gridSpan`/`rowSpan` attributes on `a:tc` (with `hMerge`/`vMerge` continuation
    cells).

- id: pptx-model-02
  answer: |
    DrawingML stores all positions and sizes in EMU (English Metric Units):
    914400 EMU per inch, 12700 EMU per point, 360000 EMU per cm. python-pptx works in
    EMU internally and exposes `Inches()`, `Pt()`, `Cm()`, `Emu()` helpers;
    `shape.left/top/width/height` return Length objects. The stock python-pptx template
    is 4:3 — 10 x 7.5 in = 9144000 x 6858000 EMU. A 16:9 deck is 13.333 x 7.5 in =
    12192000 x 6858000 EMU.

- id: pptx-model-03
  answer: |
    It is on the slide master (or a slide layout), not the slide — the logo is stored in
    `ppt/slideMasters/slideMaster1.xml` or a layout part, so it never appears in
    `slide.shapes`. Reach it with `slide.slide_layout` and `slide_layout.slide_master`
    and iterate their `.shapes`. Consequences: editing it changes every slide that uses
    that master/layout (shared, not per-slide); master shapes render behind slide
    content; removing or altering it cannot be undone per-slide without first copying
    the shape onto the slide. Check all masters/layouts before editing.

- id: pptx-locate-01
  answer: |
    Slide 3 is `prs.slides[2]` (0-based). Do not assume one table per slide or use a
    shape index: walk the shape tree recursively (descend into group shapes), pick the
    shape with `shape.has_table == True`, and identify the right table by its header
    text (e.g. a cell containing "Item"/"Qty"). Then scan `table.rows`: for each row
    compare `row.cells[0].text.strip()` (or the first non-empty cell) against "Gadget
    D", and assert exactly one row matches before touching anything.

- id: pptx-locate-02
  answer: |
    A merge is stored on the origin cell as `gridSpan="n"` (horizontal) or
    `rowSpan="n"` (vertical) attributes on the `a:tc` element; the covered positions are
    `hMerge`/`vMerge` continuation cells with empty text bodies. In python-pptx,
    `table.cell(r, c)` returns the origin cell for any merged region. Watch out when
    editing or deleting: the sum of gridSpans across a row must equal the number of
    `a:gridCol` columns, and rowSpans must stay consistent with the row count — adding
    or removing cells/rows inside a merged region without recomputing spans produces a
    corrupt table that PowerPoint flags for repair. Merge/unmerge with
    `cell.merge(other)` / `cell.split()` rather than hand-editing spans.

- id: pptx-rowdel-01
  answer: |
    There is no `table.rows.remove()` or delete API in python-pptx. Remove the row's
    XML element directly with lxml:

    ```python
    tbl = table._tbl
    tbl.remove(tbl.tr_lst[row_index])
    ```

    Then finish the job: set the graphic frame height to the sum of the remaining row
    heights, update any totals in the table or elsewhere, and re-apply explicit
    per-cell fills to the rows after the deleted one (banding shifts otherwise). Confirm
    the old row's text is gone from every slide XML part afterwards.

- id: pptx-rowdel-02
  answer: |
    Yes, it matters. PowerPoint lays out and renders the table using the graphicFrame's
    `p:xfrm ext cy`; if the frame height still reflects the old row count, the table is
    drawn with the wrong height (rows clipped, overlapping, or excess empty space), and
    the mismatch can confuse re-layout. Fix it after removing the `a:tr`:

    ```python
    graphic_frame.height = sum(row.height for row in table.rows)
    ```

    Also verify row heights themselves are sane (a removed row's height should not be
    double-counted) and that the frame stays within the slide bounds.

- id: pptx-rowdel-03
  answer: |
    It depends on where the shading comes from. If the deck uses table-style banding
    (`a:tblPr` bandRow flag / a banded table style), PowerPoint recomputes the band
    pattern by row position, so after a delete the alternation simply shifts and stays
    correct. If the deck applies explicit per-cell fills (`a:tcPr` solidFill on each
    cell), deleting a row leaves the following rows' explicit colours untouched, so two
    adjacent rows keep the same fill. In that case you must re-apply the alternating
    fills to the rows after the deleted one yourself.

- id: pptx-rowdel-04
  answer: |
    That is hiding, not deleting. The row's text, cells and XML remain in the file —
    searchable, extractable, and visible to anyone who unzips the deck or runs a text
    scan, which fails any confidentiality requirement. A near-zero-height row still
    occupies layout space and can render as a sliver or artefact; a covering white
    rectangle is a z-order hack that can be moved, selected, or removed, and the
    underlying content is still there. A real delete removes the `a:tr` element, then
    you must confirm the old text is absent from every slide XML part.

- id: pptx-cell-01
  answer: |
    `cell.text = "SKU"` replaces the cell's whole text body: python-pptx clears the
    existing paragraphs/runs and writes a single run with default formatting, so the
    bold, 14 pt and white colour are lost (the cell fill in `tcPr` survives). To keep
    the formatting, either edit the existing run in place —
    `cell.text_frame.paragraphs[0].runs[0].text = "SKU"` — which preserves the run's
    rPr — or re-apply it afterwards on the new run: `font.bold = True`,
    `font.size = Pt(14)`, `font.color.rgb = RGBColor(0xFF, 0xFF, 0xFF)`.

- id: pptx-cell-02
  answer: |
    PowerPoint auto-fits row height to the text, so the row (and therefore the whole
    table) grows taller, which can push the table past the slide bottom or overlap
    other content; column widths stay fixed unless you change them, and the longer text
    may wrap awkwardly. Control it by: setting explicit column widths
    (`table.columns[i].width`), reducing the cell font size, tightening cell margins
    (`cell.margin_left/right/top/bottom`), setting row heights, or shortening/wrapping
    the text deliberately. After editing, re-check the graphic frame's height and that
    the table still fits on the slide.

- id: pptx-cell-03
  answer: |
    Everything derived from that quantity: the line's amount (Qty x unit price), the
    row/section subtotals, the grand Total row, any percentage or average columns, and
    any summary text, charts or other slides that quote the old figure. Recompute the
    totals in the table and update any dependent cells or narrative text so the deck
    stays internally consistent.

- id: pptx-relayout-01
  answer: |
    python-pptx has no add-row API, so duplicate an existing row's XML and insert it.
    Deep-copy a well-formatted row (e.g. the "Service G" `a:tr`, or a body row above the
    Total), edit the copied element's cell texts to the new values, and insert it before
    the Total row with lxml: `total_tr.addprevious(new_tr)` (or
    `tbl.insert(index, new_tr)`). Copying the row keeps cell formatting, fills and
    borders. Then set the graphic frame height to the sum of all row heights and check
    the Total row's merged cells still line up. Avoid inserting into the middle of a
    merged region.

- id: pptx-relayout-02
  answer: |
    Three XML changes: (1) add an `a:gridCol w="..."` element to `a:tblGrid` for the new
    column; (2) add a matching `a:tc` cell to every `a:tr` at the correct position
    (header row, body rows, and the Total row — bumping the Total row's spanning cell's
    `gridSpan` by one if it spans the Item column); (3) keep the table on the slide by
    shrinking existing column widths so the new total width still fits the slide, and
    update the graphic frame width/height accordingly. Verify `sum(gridCol widths) ==
    frame width` and that every row's cells plus spans equal the column count, or
    PowerPoint will report corruption.

- id: pptx-tblins-01
  answer: |
    First inspect the existing shapes' bounding boxes (`shape.left/top/width/height`) to
    find a region with no overlap — e.g. below the last content row or in a clear
    column — and choose left/top/width/height in EMU that fit there. Then create the
    table with:

    ```python
    table = slide.shapes.add_table(rows=3, cols=2, left=left, top=top,
                                   width=width, height=height)
    ```

    python-pptx will not warn about overlap, so compute the free space yourself and, if
    nothing fits, move or shrink existing content rather than covering it.

- id: pptx-tblins-02
  answer: |
    `add_table` applies the default "Medium Style 2 - Accent 1" GUID
    (`{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}`), which renders blue. python-pptx exposes
    only `table.first_row` / `table.horz_banding` flags, not the style GUID directly, so
    to match the deck: copy the existing table's `a:tblPr` element (including its
    `a:tableStyleId` GUID) into the new table's `a:tbl`, or set the new table's
    tableStyleId to the deck's style GUID. Failing that, apply explicit per-cell fills
    and font formatting to mimic the existing tables. Verify by comparing the rendered
    appearance, not just the GUID.

- id: pptx-tblins-03
  answer: |
    A table cannot live inside a placeholder — placeholders only accept text or pictures.
    The idiomatic move is to place the table at the placeholder's geometry: read
    `placeholder.left/top/width/height` and call
    `slide.shapes.add_table(3, 2, ph.left, ph.top, ph.width, ph.height)`, then delete the
    now-empty placeholder (or leave it) so no "Click to add text" prompt shows over the
    table. The table overlays the placeholder area exactly where the layout intended it.

- id: pptx-imgrep-01
  answer: |
    Never overwrite the old image part's bytes — parts are SHA1-shared across pictures
    and slides, so overwriting changes every picture using that part. Instead give the
    target picture a new part at the same geometry and keep the z-order:

    1. `new_pic = slide.shapes.add_picture(new_path, old.left, old.top, old.width, old.height)`
       — this lands on top of the z-order.
    2. Move it into the old element's position: `old._element.addnext(new_pic._element)`.
    3. Remove the old picture: `old._element.getparent().remove(old._element)`.
    4. Only then consider dropping the old relationship: `slide.part.drop_rel(rId)`
       counts only `r:id` attributes, so first check `//@r:embed` and `//@r:link` for
       that rId in the part yourself; drop it only if no blip references it.

- id: pptx-imgrep-02
  answer: |
    python-pptx dedupes images by SHA1 hash: identical image files share one image part
    in the package, and every picture referencing that file points at the same part.
    Overwriting the part's bytes therefore changes the logo on every slide that shares
    it — slide 1 and slide 7 use the same part, so both changed. The fix is to never
    mutate a shared part: add a new image part for the target picture (add_picture at
    the old geometry, or repoint its `a:blip r:embed` to a new part) and leave the
    original part untouched for the other slides.

- id: pptx-imgrep-03
  answer: |
    Because `drop_rel` only inspects `r:id` attributes, and pictures reference their
    images through `a:blip r:embed` / `r:link` attributes, which are not `r:id`. The
    method never sees the surviving blip reference, so it drops the relationship even
    though another picture still needs it, breaking that picture. Before calling
    `drop_rel(rId)`, search the part's XML for `//@r:embed` and `//@r:link` with the
    same rId; only drop the relationship when no reference remains.

- id: pptx-imgins-01
  answer: |
    Use `add_picture` with only the width so python-pptx derives the height from the
    image's native aspect ratio:

    ```python
    pic = slide.shapes.add_picture("signature.png", left, top, width=Inches(2))
    ```

    For bottom-right placement compute `left = slide_width - Inches(2) - margin` and
    `top = slide_height - pic.height - margin` (pic.height is known after insertion, or
    compute from the aspect). First check existing shapes' bounding boxes so the picture
    does not cover content; if the corner is occupied, shift to the nearest free area or
    report the conflict instead of overlapping.

- id: pptx-imgins-02
  answer: |
    Picture placeholders crop: the inserted picture is scaled to fill the placeholder's
    area and the overflow is cropped away (like PowerPoint's fill behaviour), so a
    portrait photo in a placeholder with a different aspect ratio loses its top or
    bottom. Fixes: resize the placeholder to match the photo's aspect ratio, or skip the
    placeholder and use `shapes.add_picture` at an explicit size/position with no crop,
    or set the picture's `crop_top`/`crop_bottom` (and srcRect) deliberately so the
    framing is intentional rather than accidental.

- id: pptx-legacy-01
  answer: |
    No. python-pptx only reads/writes OOXML formats (.pptx, .pptm, .potx, .ppsx, .thmx,
    etc.); the binary 97–2003 .ppt format is unsupported and opening it raises an error.
    Workflow: convert first — e.g. `soffice --headless --convert-to pptx deck.ppt`
    (LibreOffice) or open in PowerPoint and Save As .pptx — then edit the resulting
    .pptx with python-pptx. Treat the conversion as lossy: verify the converted file
    (slide count, tables, images, fonts) before editing and tell the user the original
    .ppt is kept untouched as a backup.

- id: pptx-legacy-02
  answer: |
    Before editing: confirm the conversion is faithful — compare slide count, text,
    tables, images and fonts against the original (export both to PDF or images for a
    visual diff), and note that LibreOffice conversion can alter tables, SmartArt,
    charts, animations and fonts. After editing: re-open the saved .pptx and assert the
    edited content, totals and geometry are correct and other slides are unchanged.
    Tell the user: the conversion is lossy and some features may not survive; the
    original .ppt remains the source of truth and should be kept; the .pptx is a new
    file, not an in-place edit.

- id: pptx-verify-01
  answer: |
    Save to a new file and leave the original untouched. Then re-open the output and
    verify: exact cell text and totals, graphic frame geometry (height equals the sum of
    row heights and stays within the slide), and that other slides are unchanged. Search
    all slide XML parts for text that should be gone. For a removed image, list the
    saved zip and hash the `ppt/media/*` entries to prove the old bytes are gone (also
    check no `a:blip` still references the dropped rId). Finally confirm the file opens
    in PowerPoint without a repair prompt.

- id: pptx-verify-02
  answer: |
    Common causes: malformed or unbalanced XML; elements in the wrong order (schema
    sequence violations); invalid attribute values; duplicate ids (shape ids, rIds);
    dangling relationships (an `r:embed`/`r:id` pointing at a dropped part); table
    structure errors — gridSpan/rowSpan inconsistent with the `a:tblGrid` column count,
    or a row's cell count not matching the grid; invalid geometry (negative/zero EMU
    sizes); content-type or zip-structure problems; stray characters or encoding/BOM
    issues from hand-editing. Any of these makes PowerPoint treat the package as
    corrupt and offer to repair it.

- id: pptx-verify-03
  answer: |
    No. Deleting the `p:pic` element removes the shape from the slide, but the image
    bytes stay in the package under `ppt/media/` and the relationship may remain, so the
    confidential image can still be extracted by unzipping the file. Check properly:
    list the zip and inspect/hash the `ppt/media/*` entries; search every slide part and
    the rels for the old rId and for `a:blip` references; if nothing references it,
    remove the relationship and the orphaned media part (python-pptx does not garbage
    collect unused media). Prove removal by re-listing the zip and confirming the old
    bytes are absent.
```
