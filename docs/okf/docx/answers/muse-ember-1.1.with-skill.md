- id: docx-model-01
  answer: |
    A .docx is a ZIP package (Open Packaging Conventions / OOXML) containing XML parts, relationships, content-type declarations and binary parts. The main part is word/document.xml; word/_rels/document.xml.rels maps relationship IDs to targets such as styles, headers and media/image1.png; [Content_Types].xml declares each part's type; unzipping it exposes all of them.

    A table's data lives inline in document.xml (headers/footers have their own header*.xml/footer*.xml parts). Table structure, outermost to innermost: w:tbl (with w:tblPr table properties and w:tblGrid/w:gridCol column widths), then w:tr row (w:trPr), then w:tc cell (w:tcPr: width, gridSpan, vMerge, shading), then w:p paragraph inside each cell, then w:r run, then w:t text. A cell must contain at least one w:p.
- id: docx-model-02
  answer: |
    `run.text == "Widget C"` fails because Word/python-docx splits one visible
    phrase across several runs (`w:r/w:t`) for spelling, formatting, revision,
    or editing boundaries. A run may contain only "Wid", "get ", or "C".
    Text may also be inside `w:hyperlink`, `w:ins`, or another run container,
    which a simple paragraph/run iteration can miss. `paragraph.text` also
    skips runs inside `w:ins` and `w:del`.

    Search the joined paragraph or cell text first, then inspect the underlying
    runs/XML. For a straightforward replacement, put the full replacement in
    the first relevant run, preserving that run's formatting, and clear the
    remaining runs in the matched span. For split, linked, or tracked text,
    replace across the relevant `w:t` nodes at XML level and remove any stale
    `w:delText`.
- id: docx-model-03
  answer: |
    Table/cell widths in WordprocessingML (w:tblW, w:tcW, w:gridCol) are in twentieths of a point, called twips or DXA: 20 DXA = 1 point, 1440 DXA = 1 inch. So inches = DXA/1440, points = DXA/20.

    Image sizes in DrawingML (wp:extent, a:ext cx/cy) are in EMUs (English Metric Units): 12700 EMU = 1 point, 914400 EMU = 1 inch, 9525 EMU = 1 pixel at 96 dpi. Inches = EMU/914400, points = EMU/12700. python-docx Inches()/Pt()/Emu() objects handle this conversion.
- id: docx-locate-01
  answer: |
    Iterate `doc.tables` and identify the invoice table by its header row,
    not merely by being the first or largest table. Normalize each header
    cell's text, for example with `strip()` and case-insensitive comparison,
    and look for the expected invoice headings such as SKU, Item, Qty, Price,
    and Total. Within that table, find the Item (or SKU) column index from the
    matching header cell, then find the body row whose corresponding cell contains
    "Gadget D".

    Before editing, inspect the row and cell XML/structure: check for merged
    cells (`gridSpan`, `vMerge`), multiple paragraphs or runs, hyperlinks,
    tracked insertions/deletions (`w:ins`, `w:del`, `w:delText`), fields,
    images, nested tables, and whether the row is a subtotal/total row.
    Also confirm the table's header, column widths, totals, and any figures
    elsewhere in the document that depend on the edited cell.
- id: docx-locate-02
  answer: |
    row.cells returns one entry per grid column, not per logical cell. A cell spanning two columns (w:gridSpan=2, ...) appears as the same cell object repeated at both indices, i.e. row.cells[0] is row.cells[1] (same _tc element). So len(row.cells) gives the column count of the grid, not the number of distinct cells.

    Deleting "the second cell" by index therefore targets the same underlying tc as the first cell — you would remove or alter the merged pair, not a separate cell. Iterating row.cells to count/act on cells double-counts the spanned cell: writes may be applied twice to one cell and the other columns missed. To count logical cells, de-duplicate by identity/_tc element; to fill a merged region, write to the first (restart) cell only.
- id: docx-rowdel-01
  answer: |
    python-docx has no supported `table.delete_row()` or `row.delete()` method.
    Remove the row element from its parent table element:

    ```python
    tr = row._tr
    tr.getparent().remove(tr)
    ```

    Word reflows the remaining rows automatically. The deletion is not the
    whole task: recompute and update the Total, any subtotals or tax, and
    figures repeated in body text.
- id: docx-rowdel-02
  answer: |
    Removing the row with <w:vMerge w:val="restart"/> just via tr.getparent().remove(tr) destroys the merge start. The following two rows' first cells contain bare <w:vMerge/> (continuation) with no preceding restart, so Word treats the merge as broken/invalid — those cells may become separate empty cells, the merged text is lost, and layout corrupts.

    Correct procedure: before deleting, move the restart cell's content (its paragraphs/runs) into the next row's corresponding cell, and promote that next cell to restart by setting its <w:vMerge w:val="restart"/>. Leave any further continuation cells untouched (do not un-merge them). Only then remove the w:tr. If the deleted row were the last remaining row of the merge, drop vMerge entirely. Then recompute totals.
- id: docx-rowdel-03
  answer: |
    The Total will normally display the old cached field result when the file
    is first opened. python-docx removes the row but does not execute Word
    fields such as `{ =SUM(ABOVE) }`; the cached result text after the field
    separator remains stale until Word updates fields.

    Handle it explicitly: recompute the sum from the remaining rows and either
    update the field's cached result, mark the field dirty so Word recalculates
    it on open/update, set the document to update fields on open, or replace
    the field with the correctly computed static total if a fixed value is
    wanted. Do not assume the saved python-docx result has been recalculated.
- id: docx-rowdel-04
  answer: |
    Setting exact height 0, white text or hidden (w:vanish) runs is cosmetic only. The w:tr, w:tc and all w:t text remain in document.xml: searchable, selectable/copyable, exposed to screen readers and extraction, still counted by scripts iterating table.rows, and potentially still affecting page/section flow. Word also enforces minimum row height from cell margins/font, so it may not even collapse fully.

    A real deletion removes the w:tr element (tr.getparent().remove(tr)). Proof: reopen the saved file and confirm len(table.rows) decreased and the row's text is absent from document.xml (unzip and grep word/document.xml), following rows have reflowed up, and any Total/subtotal/tax figures and figures quoted in body text have been recomputed.
- id: docx-cell-01
  answer: |
    `cell.text = "SKU"` replaces the cell content with a new unformatted
    paragraph/run. The existing run formatting is lost: bold, 9 pt size, and
    white font colour do not survive, so the new text uses the document/table
    default formatting and may become default-coloured text on the dark cell.

    Cell-level properties stored separately, such as shading in `tcPr`, cell
    borders, width, and vertical alignment, generally survive because they are
    not paragraph/run text. To preserve the heading appearance, edit the
    existing first run's `text` instead of assigning `cell.text`, or copy the
    original run and paragraph formatting onto the replacement run.
- id: docx-cell-02
  answer: |
    Changing Qty 5 to 12 for one line changes that line's amount (12 x unit price) and therefore every derived figure: subtotal, tax/VAT (rate x new subtotal), grand total, and any discount/shipping derived from them — plus any repetition of those figures elsewhere in the document (summary box, cover letter text, "amount due" sentences).

    Make them consistent by recomputing from source numbers, not editing figures in isolation: read qty/unit price for all lines, recompute each line total, subtotal, tax and total, then write each new value into every cell/paragraph that carries it, preserving number format, currency symbol and decimal places. Finally verify arithmetic by re-reading the saved document and checking line totals sum to subtotal and subtotal+tax = total. If tracked changes are on, the old values must not linger in w:delText.
- id: docx-cell-03
  answer: |
    Directly rewriting `w:t` with python-docx produces a clean, untracked
    change even though `w:trackRevisions` is set in settings. Word's Track
    Changes setting governs edits made in Word; it does not retrospectively
    turn a python-docx text rewrite into proper `w:del`/`w:ins` markup. The
    result can therefore misrepresent the audit history: the new value appears
    to have always been there, and any prior tracked content may be mishandled.

    Decide whether the deliverable should be tracked or clean. For a tracked
    edit, write proper `w:del`/`w:delText` for the old text and `w:ins` for the
    new text with author, date, and ids. For a clean edit, first accept or
    reject the existing `w:ins`/`w:del` revisions in that cell, unwrap accepted
    insertions, remove deletions, then edit, and verify that `w:delText` no
    longer contains the old value. Turning `w:trackRevisions` off by itself
    does none of that.
- id: docx-relayout-01
  answer: |
    table.add_row() always appends a new empty row at the very end of the table — after the Total row — copying cell count from the table but not the formatting/content of a data row in the middle. It cannot insert in the middle.

    To insert before Total: either call add_row() and then move its tr element to before the Total row's tr (total_tr.addprevious(new_tr)), or deepen-copy an existing data row's tr, clear its text runs, and insert that element before the Total tr. Copying/deep-copying a data row is preferable because it inherits tcPr (widths, shading, borders, vertical merge) and paragraph/run formatting. Then populate the new row's cells by text, recompute the Total, and save.
- id: docx-relayout-02
  answer: |
    `table.add_column(width)` appends a new column at the right-hand end of
    the table; it does not insert a column after Item. The supplied width sets
    the new column's grid/cell widths, but it does not shrink the existing
    columns, so the total table width can exceed the page text width.

    Move the new `w:gridCol` and each row's new `w:tc` element to the position
    after Item. Set `w:tblLayout` to fixed if needed, set both `w:gridCol` and
    every `w:tcW`, and reduce the other column widths so their sum equals the
    available text width (page width minus left and right margins), matching
    the style of the existing columns.
- id: docx-relayout-03
  answer: |
    Word does not use w:gridCol alone. If w:tblLayout is fixed, each cell's w:tcW (in w:tcPr) governs its width, and w:tblW governs total table width; Word honours the cell widths (and may reconcile them against its cached grid), so changing only gridCol has no visible effect. With autofit layout Word recalculates widths and may ignore your grid.

    Update all three consistently: the sum of w:gridCol widths, w:tblW in w:tblPr, and w:tcW on every cell in each column, and set <w:tblLayout w:type="fixed"/> so Word respects them. When matching another table, copy its gridCol and tcW widths (note doc.add_table() defaults to evenly splitting (page_width - margins)/columns across both).
- id: docx-tblins-01
  answer: |
    `doc.add_table()` appends the table at the end of the document body, not
    after the paragraph named in code. Create the table, keep its `w:tbl`
    element, remove it from the end of the body, and insert it immediately
    after the target paragraph element, for example with
    `paragraph._p.addnext(new_table._tbl)` after detaching it from its current
    parent. Copy the neighbouring table's style, `w:gridCol` widths, `tcW`
    widths, and header formatting so it matches the document.
- id: docx-tblins-02
  answer: |
    python-docx looks the style up by name in the document part's styles part (word/styles.xml). The target template does not define "Grid Table 4 Accent 1" — templates often prune unused built-in/latent styles — so the lookup raises KeyError. The style existing in Word/the default template does not mean it exists in this file.

    Options: (a) copy the w:style definition for that style from the default template's styles.xml into the template's styles part, then set it; (b) define your own table style; or (c) skip table styles and apply rulings directly via w:tblBorders/w:tcBorders (and shading) in tblPr/tcPr so the table is ruled regardless of available styles.
- id: docx-tblins-03
  answer: |
    By default `doc.add_table(rows, cols)` uses the full available text width
    and splits it evenly across its columns; each column receives
    `(page_width - left_margin - right_margin) / cols` in both `w:gridCol`
    and each cell's `w:tcW`.

    To match the existing invoice table, copy its table style, total width,
    `w:gridCol` widths, per-cell `w:tcW` widths, header-row formatting, borders,
    and shading, and set fixed layout rather than relying on autofit.
- id: docx-imgrep-01
  answer: |
    In document.xml the picture is a DrawingML drawing: w:drawing > wp:inline (or wp:anchor) > a:graphic > a:graphicData (pic) > pic:blipFill > a:blip with r:embed="rIdN". That rId is defined in word/_rels/document.xml.rels pointing at the binary part, e.g. Target="media/image1.png", whose bytes live in word/media/. Size/position come from wp:extent and a:ext (EMUs) and the offset/anchor attributes, not from the image file.

    To replace one picture preserving position/size: add the new file with rId, _ = doc.part.get_or_add_image(path) (or the relevant part's method), set a:blip's r:embed to the new rId, and leave wp:extent/a:ext and anchor/inline attributes untouched (change extent only if the new aspect/size requires it). Then, if no other blip uses the old rId, drop the old relationship so the stale image is not left in word/media.
- id: docx-imgrep-02
  answer: |
    The two pictures share the same image part. Several `a:blip` elements can
    reference one relationship id and therefore one image part; replacing the
    bytes of that part (`image_part._blob = new_bytes`) changes every picture
    that uses it, including the apparently different picture on page 3.

    Add the new image as a new part with
    `rId, _ = doc.part.get_or_add_image(path)`, point only the intended blip's
    `r:embed` at the new rId, and drop the old relationship only if no other
    blip in that part still uses it.
- id: docx-imgrep-03
  answer: |
    A logo on every page is in a header part, not the body: word/header1.xml (one per section, possibly linked), referenced from section properties. doc.inline_shapes only enumerates shapes in the main document story, so it misses headers/footers.

    Find it via doc.sections[i].header (handling is_linked_to_previous), iterate its paragraphs/tables' runs for w:drawing/a:blip, getting their r:embed rIds from the header part's relationships. Replace using the header part: rId, _ = header_part.get_or_add_image(new_path), set that rId on the header's a:blip, leaving extent/position unchanged, and drop the old rel if unused. Repeat per distinct header part/section.
- id: docx-imgins-01
  answer: |
    `doc.add_picture()` appends the picture at the end of the document body.
    Specify only the width, `width=Inches(1.5)`, and let python-docx derive the
    height from the image's native aspect ratio; specify both dimensions only
    if deliberate distortion is wanted.

    To place it after "Approved by:", use the paragraph's run-level insertion
    (`paragraph.add_run().add_picture("signature.png", width=Inches(1.5))`) so
    it is anchored in that paragraph, or create the picture in a new paragraph
    element inserted immediately after the target paragraph's `w:p`.
- id: docx-imgins-02
  answer: |
    An image inserted at native size does not shrink to fit its container in WordprocessingML. A 3-inch-wide image in a 1.2-inch cell will overflow the cell, forcing the column/row wider (or extending past the page margin) and distorting the table layout.

    Size it explicitly to fit: usable width = cell width minus cell margins/padding (and paragraph indents) — e.g. for a 1.2-inch cell, target about 1.0 inch or less. In python-docx pass width when inserting: run.add_picture(path, width=Inches(1.0)) (height auto-preserves aspect ratio), or set wp:extent/a:ext proportionally to the same width.
- id: docx-legacy-01
  answer: |
    No. python-docx opens OOXML `.docx` files (ZIP packages), not the binary
    Word 97-2003 `.doc` format. It will fail to open `report.doc` as a package.

    Convert first, for example with LibreOffice:
    `soffice --headless --convert-to docx report.doc`. Then edit the resulting
    `.docx` with python-docx. If a `.doc` must be returned, convert back
    afterwards, but expect possible layout and feature fidelity loss.
- id: docx-legacy-02
  answer: |
    textutil uses macOS's legacy importer/exporter, which is lossy for Word binary (.doc) documents: complex tables may be flattened or rebuilt inaccurately — merged/nested cells, column widths, borders/shading, floating images and page layout commonly degrade. The resulting .docx can silently lose the very table structure you need to edit.

    Detect it before editing: compare structure in the original and converted files (table count, row/cell counts, merged spans) by opening each (original in Word/LibreOffice, converted by unzipping and inspecting document.xml for w:tbl/w:tr/w:tc and gridSpan/vMerge), and visually compare rendered pages. If structure was lost, convert with LibreOffice headless (soffice --headless --convert-to docx), which preserves Word table structure far better, and re-verify.
- id: docx-legacy-03
  answer: |
    A running LibreOffice desktop instance owns the default user profile and
    single-instance IPC channel. A second `soffice` invocation is forwarded to
    that GUI instance and its headless conversion request fails or is dropped,
    so it exits without producing output.

    Run the conversion with an isolated profile, for example:
    `soffice --headless --norestore -env:UserInstallation=file:///tmp/lo-profile --convert-to docx --outdir OUT file.doc`.
    Use a unique temporary profile per script run and allow enough time for
    conversion to finish.
- id: docx-verify-01
  answer: |
    1. Back up invoice.docx (keep the original untouched / work on a copy or write to a temp file). 2. Save the edit to a new/temp file. 3. Verify the package: confirm it unzips cleanly, reopen it with python-docx (and ideally Word, checking for repair prompts), and render to PDF/images for visual layout check. 4. Verify content programmatically: row/cell counts changed as intended, old values absent from document.xml (check w:t and, under Track Changes, w:delText), no orphaned media/rels, and arithmetic consistent (lines sum to subtotal, subtotal+tax = total; repeated figures updated). 5. Only then replace the original with the verified file.
- id: docx-verify-02
  answer: |
    Common causes include: a `w:tblGrid` whose `w:gridCol` count or widths do
    not match the cells and `w:tcW` widths in each row; rows whose total
    `gridSpan` does not equal the grid column count; a vertical merge whose
    restart cell was deleted, leaving continuation cells (`w:vMerge` without
    `val="restart"`) with no restart, or vice versa; elements inserted in the
    wrong schema order inside `w:tblPr`, `w:trPr`, `w:tcPr`, or `w:pPr`;
    text placed directly under `w:p` or `w:tc` instead of inside `w:r/w:t`;
    unbalanced field characters (`begin`/`separate`/`end`); duplicate
    paragraph ids; references to relationships that no longer exist; and a
    table inserted inside a paragraph or after the final section properties
    (`w:sectPr`) instead of as a body-level sibling.
- id: docx-verify-03
  answer: |
    Removing w:drawing alone does not remove the image part or its relationship — the old bytes stay in word/media/ as an orphaned part, still extractable from the .docx (a confidentiality leak).

    After replacing/repointing the blip, check whether the old rId is still referenced by any a:blip (in that part, headers/footers included); if not, call part.drop_rel(old_rId) and save. Then prove removal: unzip the saved .docx and list word/media/* — the old image file must be gone — and grep document.xml.rels for the old target. Confirm the new image is present and displayed.
