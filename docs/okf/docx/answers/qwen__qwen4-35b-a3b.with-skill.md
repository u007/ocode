# docx — with-skill answers
# Model: openrouter/qwen/qwen4-35b-a3b, derived skill prepended, closed-book, tools denied.

```yaml
- id: docx-model-01
  answer: |
    A .docx is physically a ZIP archive (an Open Packaging Convention package,
    ECMA-376 / Office Open XML) holding XML parts plus media, e.g.
    [Content_Types].xml, _rels/.rels, word/document.xml, word/styles.xml,
    word/_rels/document.xml.rels, word/media/*. A table's data lives in
    word/document.xml inside the w:tbl element.
    Element hierarchy, table down to text:
      w:tbl                      table
        w:tblPr                  table properties (style, width, borders, layout)
        w:tblGrid                column grid definition
          w:gridCol              one column width
        w:tr                     table row
          w:trPr                 row properties (height, vMerge participation)
          w:tc                   table cell
            w:tcPr               cell properties (width, shading, vMerge, gridSpan)
            w:p                  paragraph(s) in the cell
              w:pPr              paragraph properties
              w:r                run (same formatting span)
                w:rPr            run properties (bold, size, color)
                w:t              the actual text
    So "Widget C" ultimately sits in w:t elements inside w:r inside w:p inside
    w:tc inside w:tr inside w:tbl.

- id: docx-model-02
  answer: |
    Why it fails: Word splits a visually contiguous string across many w:r runs.
    Run boundaries appear at formatting changes, spell-check/grammar markers,
    rsid tracking, proofErr elements, and sometimes mid-word. "Widget C" may be
    stored as "Widget " + "C", or "Wi"+"dget C", so run.text == "Widget C" never
    matches any single run.
    Reliable approach:
      1. Search at the cell/paragraph level, not the run level. cell.text joins
         all runs of a paragraph (paragraphs joined with \n), so search
         cell.text / paragraph.text for the substring.
      2. Normalize before matching: non-breaking spaces, smart quotes, soft
         hyphens, and field results can make literals differ.
      3. To replace, either rebuild the paragraph text (set text on the first
         run and clear/remove the others, keeping the first run's rPr so
         formatting survives), or do surgical mapping: accumulate run lengths,
         find which runs the match span covers, split/rewrite those runs' text.
      4. Never assume one run == one visible word; verify after replacing by
         re-reading cell.text.

- id: docx-model-03
  answer: |
    Two unit systems:
      - Table/cell geometry (w:tcW, w:gridCol, cell margins, row heights in many
        cases, indents) uses twips (dxa): twentieths of a point.
          1 twip  = 1/20 pt = 1/1440 inch.
          points = twips / 20;  inches = twips / 1440.
          914400 twips = 1 inch = 72 pt; 1 pt = 20 twips; 1 inch = 1440 twips.
      - Image/DrawingML sizes (wp:extent cx/cy, a:ext) use EMU (English Metric
        Units): 1 inch = 914400 EMU; 1 pt = 12700 EMU; 1 cm = 360000 EMU.
          points = EMU / 12700;  inches = EMU / 914400.
    Note the coincidence: 1 inch is 1440 twips but 914400 EMUs, so EMU numbers
    are 635x larger for the same inch. python-docx wraps these: Twips/Emu and
    helpers like Inches(), Pt(), Cm().

- id: docx-locate-01
  answer: |
    Finding the invoice table robustly:
      - Iterate doc.tables (including nested tables via cell.tables recursion).
      - Identify by content, not position: collect each table's header-row text
        (first row's cells) and/or the preceding caption paragraph ("Invoice",
        "Notes:", etc.) and match against expected headers such as Item / Qty /
        Unit Price / Total.
      - Locate the "Gadget D" row by scanning rows and testing cell.text
        (whitespace-stripped, case-insensitive substring), not by hard-coded row
        index.
    Checks before editing:
      - Exactly one table and one matching row matched (fail loudly on 0 or >1).
      - Row/cell has no vMerge/gridSpan complications you have not handled.
      - Document revision state: any pending Track Changes in the cells.
      - Dependencies: totals, SUM(ABOVE) field cached results, tax figures.
      - Work on a backup copy; record the original row/cell counts so you can
        prove the edit afterward.

- id: docx-locate-02
  answer: |
    For a horizontally merged cell (gridSpan), row.cells returns the same
    underlying w:tc object repeated once per grid column it spans — e.g. a cell
    spanning 2 of 4 columns yields a 4-length list where cells[0] and cells[1]
    are the identical cell.
    Consequences:
      - "Delete the second cell by index" is a trap: cells[1] is not a distinct
        cell. Removing it actually removes the merged cell (same as cells[0]),
        and any code that thinks it deleted two different cells ends up deleting
        the wrong thing twice or corrupting the row.
      - Iterating row.cells to "count columns" over-counts: len(row.cells) is the
        number of grid columns, not the number of physical cells; it disagrees
        with other rows and misleads width/logic calculations.
    Correct handling: inspect the raw w:tr XML — count w:tc elements directly and
    read each one's w:gridSpan (in tcPr) to know how many columns it occupies;
    operate on distinct w:tc elements, never on duplicated row.cells entries.

- id: docx-rowdel-01
  answer: |
    There is no public table.delete_row() or row.delete() method in python-docx
    (as of current releases). You delete the row's XML element directly with
    lxml:
        tr = row._tr
        tr.getparent().remove(tr)
    Word reflows the table automatically, so there is no visual gap left to
    close — unlike spreadsheet-style UIs. After deleting:
      - Recompute/update every total or SUM(ABOVE) field that depended on the
        row, writing the new value into the field's cached result run (keep the
        field itself; Word does not recompute on open).
      - Handle vertical merges specially if the deleted row participates in one.
      - Verify by reopening the saved file and asserting the row count dropped
        and the row's text no longer appears in document.xml.

- id: docx-rowdel-02
  answer: |
    If you just remove the restart row, the following rows still carry
    <w:vMerge/> (continuation) with no restart cell above them — an orphaned
    vertical merge. Word renders it inconsistently (cell may collapse or display
    oddly) and may flag the file for repair.
    Correct procedure:
      1. Take the merged cell's content (its paragraphs) from the restart row's
         first cell.
      2. Move that content into the next row's first cell, and put
         w:vMerge w:val="restart" on it (it becomes the new merge head). The
         third row keeps its plain <w:vMerge/> continuation.
      3. If, after moving, only one row would remain in the merge, drop the
         vMerge element entirely from that cell instead.
      4. Only then delete the original restart row:
             tr = row._tr; tr.getparent().remove(tr)
    Do NOT delete the continuation rows to "clean up", and do not simply
    unmerge — that discards the merged content structure and changes the
    document's intent.

- id: docx-rowdel-03
  answer: |
    The Total will show its stale CACHED result — the old sum including the
    deleted line's amount. Word field results are stored in the document
    (between the separate and end fldChars); neither python-docx nor
    Word-on-open recomputes { =SUM(ABOVE) } automatically. At worst the user
    sees a wrong total until something triggers recalculation.
    Handling:
      1. After deleting the row, compute the correct sum from the remaining row
         amounts yourself.
      2. Write that value into the field's result run (the runs between the
         fldChar type="separate" and fldChar type="end"), preserving the field
         and its surrounding formatting — do not overwrite with cell.text.
      3. Keep the cell's number format (currency symbol, decimals) and alignment.
      4. Optionally add <w:updateFields w:val="true"/> in settings.xml so Word
         refreshes/prompts on open, but never rely on it as the mechanism.

- id: docx-rowdel-04
  answer: |
    Height-0 + white text + hidden runs is cosmetic concealment, not deletion:
      - The w:tr element still exists in the XML, so any code counting rows,
        indexing rows, or summing amounts still sees it (and SUM(ABOVE)-style
        logic or manual totals can still include it).
      - The data is recoverable: select-all/copy, text extraction, or removing
        the hiding exposes everything — a confidentiality problem if the point
        was to remove sensitive data.
      - Screen readers/accessibility tools and search may still surface it;
        hidden text is not the same as absent text.
    Proof of real deletion:
      - Reopen the saved .docx, parse word/document.xml, and assert the count of
        w:tr elements dropped by one and no w:tr contains the item's text.
      - Confirm len(table.rows) reflects the removal via python-docx.
      - Check the file's raw bytes/zip for leftovers (e.g., in a legacy .doc or
        if edits were only visual).

- id: docx-cell-01
  answer: |
    cell.text = "SKU" wipes the cell's existing paragraphs/runs and writes a
    single new paragraph with one plain run.
    Survives: cell-level and paragraph-level properties stored outside runs —
    the dark shading (w:shd in w:tcPr), cell width/margins, and paragraph
    alignment (w:jc in w:pPr), plus any table style applied.
    Lost: all direct run formatting on the old runs — bold, 9 pt size, and white
    text color (w:b, w:sz, w:color in w:rPr). The new run falls back to the
    style defaults, so "SKU" typically renders in the default font/color
    (often black), ruining the white-on-dark header unless the white color also
    comes from a table style.
    Correct approach: edit the existing run(s) — e.g. set run.text on the first
    run and delete the surplus runs while keeping the first run's rPr — or copy
    the old run's rPr onto the new run. Then re-read the cell to confirm both
    the text and the effective formatting.

- id: docx-cell-02
  answer: |
    Everything derived from that quantity must change:
      - The line amount (Unit Price x Qty) in that row.
      - The row's subtotal/total if shown.
      - The invoice grand total / subtotal, and any tax, discount, shipping, or
        rounding lines computed from it.
      - Any SUM(ABOVE)-type field cached results (Word does not recompute on
        open), and any prose elsewhere stating totals or item counts.
      - Possible pagination shifts if row heights change.
    Making it consistent:
      1. Read Unit Price from the row; compute new amount with the document's
         existing rounding rules.
      2. Update each dependent figure in place, preserving each cell's number
         format ($ symbols, decimal places) and paragraph alignment — write into
         existing runs rather than cell.text.
      3. Update field cached results rather than replacing fields.
      4. Recompute totals from the table data as a final pass so every figure
         reconciles, then verify by re-reading the table.

- id: docx-cell-03
  answer: |
    A direct w:t rewrite makes NO revision markup: python-docx does not consult
    w:trackRevisions, so the edit lands as clean, accepted text with no
    w:ins/w:del elements. The change silently bypasses Track Changes — reviewers
    see no trace of who changed what, which defeats the audit purpose.
    Considerations:
      - Decide first whether this edit must be tracked. If yes, write proper
        revision markup: wrap old text in w:del (converting w:t to w:delText)
        and add w:ins with the new run, each with w:id, w:author, and w:date.
      - If the cell already contains pending revisions, accept or reject them
        first so the edit composes cleanly, then confirm w:delText no longer
        holds the old value.
      - Be aware downstream totals/fields in the cell may also need updating,
        and whether to keep or clear the track-changes session state afterward.

- id: docx-relayout-01
  answer: |
    table.add_row() appends the new row AFTER the last row — i.e., below the
    Total row — and copies only the column widths; it does not reproduce the
    styled-data-row formatting or continue the alternating shading pattern.
    Correct mid-table insertion:
      1. Pick a styled data row as the template — choose one whose shading fits
         the alternating pattern at the insertion point.
      2. Deep-copy its XML: new_tr = copy.deepcopy(ref_row._tr)
      3. Insert before the Total row: total_tr.addprevious(new_tr)
         (or ref_tr.addnext(new_tr) relative to the row after "Service G").
      4. Set the cell text through each cell's EXISTING first run
         (run.text = ...) so all run formatting, shading, and widths survive —
         do not assign cell.text.
      5. Clear any copied field results or cached values in the new row, then
         recompute affected totals.

- id: docx-relayout-02
  answer: |
    table.add_column(width) appends the new column at the RIGHT-HAND END of the
    table, not after the Item column; it sets the column width and adds cells,
    but does not copy neighbor styling (shading, borders, header formatting) or
    guarantee the table still fits the page.
    To add "SKU" after Item correctly:
      1. Either relocate/insert the column XML at the right position (insert a
         w:tc into each w:tr at the Item column's grid index and add the
         matching w:gridCol to w:tblGrid), copying tcPr/borders/shading from
         adjacent cells and the header run formatting from the header row; or
         use add_column and then move elements into place.
      2. Keep the table inside the margins: total of all gridCol widths must
         equal the intended table width and stay <= section text width
         (page width minus left+right margins). Add the SKU width by taking
         width from existing columns, and set tblW/tblLayout (fixed) plus every
         row's tcW to match the new grid.
      3. Reuse the existing table's style, gridCol values, tcW values,
         alignment, and header run formatting so it looks uniform.

- id: docx-relayout-03
  answer: |
    Because w:gridCol is only the nominal grid: actual rendered widths come
    mainly from each cell's w:tcW (in w:tcPr), and with w:tblLayout
    w:type="fixed" Word honors the tcW values (falling back to the grid only
    where cells lack widths). Editing only w:gridCol therefore changes nothing
    visible; Word keeps showing the old widths carried by the cells. Also, a
    cached/derived layout or autofit algorithm can mask grid changes.
    Fix: update BOTH everywhere, consistently:
      - every w:gridCol in w:tblGrid,
      - every w:tcW in every w:tc of every row (accounting for gridSpan),
      - the table's w:tblW and w:tblLayout as appropriate,
    ensuring grid sums, tcW sums, and the available section width all agree.
    Then re-render (LibreOffice/Word) to confirm the new widths take effect.

- id: docx-tblins-01
  answer: |
    doc.add_table() always appends the table at the END of the document body
    (after all existing content, before the final sectPr) — never next to
    "Notes:".
    Correct placement:
      1. Create the table wherever convenient (end of document is fine).
      2. Locate the "Notes:" paragraph element in the body.
      3. Move the table's XML element there with lxml:
             notes_p._p.addnext(table._tbl)
         (addprevious if it must go before the paragraph).
      4. Ensure a paragraph follows the table if the document convention needs
         one (Word requires a paragraph after a table before sectPr/another
         table in some positions), and keep the body's final sectPr intact.
    Verify by reopening and checking document order: paragraph "Notes:", then
    the new table, then subsequent content.

- id: docx-tblins-02
  answer: |
    KeyError because that style is not actually defined in the template's
    styles.xml. Built-in latent styles are not automatically materialized, and
    company templates often rename or localize table styles (different wording,
    numbering, or locale-specific names), so "Grid Table 4 Accent 1" simply
    does not exist as an instantiable style there.
    Options for a ruled table:
      1. Inspect doc.styles (filter to WD_STYLE_TYPE.TABLE) and use a ruled
         table style that the template really defines.
      2. Add explicit bordering via raw XML: set w:tblPr/w:tblBorders with
         single-line borders (top/left/bottom/right/insideH/insideV), plus
         optional header-row shading — this guarantees ruled appearance
         regardless of template styles.
      3. Or inject the missing style definition into styles.xml first, then
         reference it.
    Prefer 1 or 2; verify by opening the result and confirming borders render.

- id: docx-tblins-03
  answer: |
    By default doc.add_table(rows, cols) is NOT autofit-by-content: python-docx
    splits the section's text width (page width minus left and right margins)
    evenly across the columns, and writes that evenly divided width into the
    gridCols and cell tcW values. So a fresh table's columns are equal-width
    slices of the full text width.
    To match the existing invoice table, do not trust the default. Instead
    reuse, from the existing table:
      - its table style,
      - its w:tblGrid gridCol widths and the overall w:tblW,
      - every w:tcW on its cells (per-column widths),
      - its alignment (jc) and its header row's run formatting.
    Copy those width values into the new table's gridCol/tcW so both tables
    present identical column geometry, then confirm the total stays within the
    section text width.

- id: docx-imgrep-01
  answer: |
    A picture is a w:drawing in document.xml containing wp:inline (or
    wp:anchor) -> a:graphic/a:graphicData -> pic:pic -> a:blip with an
    r:embed="rIdN" attribute. That rId resolves through word/_rels/
    document.xml.rels to an image part under word/media/ (e.g. image1.png).
    The drawing also carries wp:extent (cx/cy in EMU) controlling displayed
    size.
    To replace ONE logo while keeping position and size:
      1. Add the new image as its OWN part and get its relationship id:
             rId, _ = doc.part.get_or_add_image(new_path)
      2. Point only the target a:blip's r:embed at that rId.
      3. Leave wp:extent untouched so the picture keeps its exact on-page size
         and anchor position.
      4. Never overwrite the shared image part's blob — other drawings may use
         it.
      5. Afterwards, delete the old relationship (del part.rels[old_rId], never
         drop_rel) only if no other a:blip/@r:embed still uses it, so the old
         media leaves the package; confirm by listing/hashing word/media/* in
         the saved zip.

- id: docx-imgrep-02
  answer: |
    Because image parts are SHARED. Multiple drawings — including the logo and
    the page-3 picture — can reference the same image part (same rId, or
    different rIds resolving to one part, especially when the same logo/file is
    reused). Mutating that part's bytes (_blob = new_bytes) changes the stored
    media for every drawing that resolves to it, so the unrelated picture on
    page 3 changed too.
    Correct fix:
      1. Create a NEW image part for the replacement
         (rId, _ = doc.part.get_or_add_image(new_path)).
      2. Repoint only the target drawing's a:blip r:embed to the new rId;
         keep wp:extent.
      3. Delete the old relationship (del part.rels[old_rId]) only when no
         other a:blip/@r:embed in that part uses it, so the old media is
         garbage-collected out of the package.
      4. Verify: list word/media/* in the saved zip and hash entries — the old
         logo bytes should be gone and the page-3 image part untouched.

- id: docx-imgrep-03
  answer: |
    It lives in a HEADER (or footer) part — word/header1.xml, header2.xml, etc.
    — because page-top repetition is implemented as a header with
    "different first page"/title-page settings or per-section headers.
    doc.inline_shapes only scans the document BODY (document.xml), which is why
    it is absent there.
    Finding and replacing it:
      1. Enumerate sections and their header/footer variants:
         section.header, section.first_page_header, section.even_page_header
         (and footers), watching for is_linked_to_previous.
      2. Within the relevant HeaderFooter, inspect its XML for a:blip elements
         (or its inline_shapes) to find the logo drawing.
      3. Add the new image to THAT part (the header part) to get its rId, set
         the logo's a:blip r:embed to it, and keep wp:extent so size/position
         are preserved.
      4. Remove the old relationship only if no other blip in that part uses
         it; verify by listing/hashing word/media/* afterwards. Check every
         header variant (first/even/default) so the logo is replaced everywhere
         it appears.

- id: docx-imgins-01
  answer: |
    doc.add_picture() appends the picture in a new paragraph at the very END of
    the document body — it cannot target an arbitrary paragraph. Passing only
    width=Inches(1.5) makes python-docx compute the height from the image's
    native pixel dimensions and DPI, so the aspect ratio is preserved
    automatically (both wp:extent cx/cy are scaled proportionally in EMU).
    To place it right after "Approved by:":
      1. Append the picture somewhere (end of doc is fine):
             run = doc.add_paragraph().add_run()
             run.add_picture("signature.png", width=Inches(1.5))
      2. Move that run's XML element to sit after the target paragraph:
             approved_p._p.addnext(run._r)
         (or build the paragraph around it and move the paragraph element).
    Alternatively, insert an empty paragraph after "Approved by:" first and add
    the picture run into it. Verify the picture sits between "Approved by:" and
    the following content, at 1.5 in wide with unchanged proportions.

- id: docx-imgins-02
  answer: |
    A 3-inch inline image cannot fit a 1.2-inch cell. With autofit layout Word
    widens the column (and effectively the table) to accommodate the image,
    pushing the table toward or past the right margin and distorting the layout;
    with fixed layout the image overflows/clips against the cell boundary or
    spills over the adjacent content. Either way it looks broken.
    Sizing it properly:
      1. Compute usable cell width = cell width minus left+right cell margins
         (default w:tcMar is ~0.08 in each side, so a 1.2 in cell gives roughly
         1.04 in usable).
      2. Set the picture width to that usable width (e.g. Inches(1.0)), passing
         only width so python-docx scales height proportionally and preserves
         the aspect ratio.
      3. If more visual size is truly needed, widen the column/table instead —
         keeping the total within the section text width — rather than letting
         the image overflow the cell.

- id: docx-legacy-01
  answer: |
    No. python-docx only reads/writes .docx (ZIP-based OOXML). A Word 97-2003
    .doc is a binary OLE compound-file format, so opening it raises an error
    (bad/missing ZIP package) — it cannot be parsed or edited at all.
    Workflow:
      1. Keep a backup of the original .doc.
      2. Convert to .docx first — preferably LibreOffice headless
         (soffice --headless --convert-to docx report.doc), or Word/automation
         on a machine that has it. On macOS textutil works but is lossy.
      3. Sanity-check the converted .docx before editing: table count/shape,
         merges, fields (SUM formulas), images, headers — conversions can drop
         or flatten these.
      4. Perform the row deletion on the .docx with python-docx
         (tr.getparent().remove(tr)), update dependent totals/field caches,
         then verify. Deliver both the edited .docx and note that the original
         format was legacy.

- id: docx-legacy-02
  answer: |
    Risk: textutil is a crude converter. It can mangle or lose table structure
    (merges, borders, widths), flatten or destroy Word fields (a { =SUM(ABOVE) }
    may become static text or vanish), drop header/footer content, alter styles,
    fonts, and images. The result may still parse fine in python-docx while
    being semantically wrong — dangerous for a row-deletion task where totals
    and merges matter.
    Detection:
      - Compare structure against expectations: number of tables, rows, cells,
        gridSpan/vMerge presence.
      - Search the converted XML for field markup (w:fldSimple, fldChar) — if
        totals were formulas and none remain, fields were flattened; totals must
        then be recomputed manually.
      - Render/export to PDF (or screenshot) and visually compare against the
        source .doc where possible.
      - Diff extracted text for missing content; test edits on a copy first and
        re-verify after saving.

- id: docx-legacy-03
  answer: |
    Cause: LibreOffice runs as a single-instance application per user profile.
    When a LibreOffice window is already open on the desktop, the headless
    invocation hands off to the running instance (or fails on the profile lock)
    and exits immediately without producing output.
    Run it reliably from a script:
      - Use a dedicated, isolated user profile so a second instance can start:
            soffice --headless "-env:UserInstallation=file:///tmp/lo_convert" \
                    --convert-to docx --outdir out_dir file.doc
      - Or close/kill the desktop instance first.
      - Call the full binary path, pass --outdir explicitly, and invoke
        synchronously (subprocess.run) checking the return code AND that the
        output file exists with nonzero size before proceeding.
      - Retry with a fresh profile dir if a stale lock remains; never assume
        success from exit code alone.

- id: docx-verify-01
  answer: |
    Procedure:
      1. Back up the original invoice.docx; do all edits on a working copy.
      2. Edit in memory, then save to a NEW/temporary path first — do not
         overwrite the original until verified.
      3. Structural verification: reopen the saved file with python-docx and
         assert expectations — table/row/cell counts, target text present or
         absent, totals/quantities correct, merges intact.
      4. Raw checks: parse word/document.xml (well-formed XML), inspect the zip
         for leftover media/relationships, confirm field results were updated,
         and confirm no orphaned vMerge or unbalanced fldChar sequences.
      5. Visual verification: open in Word or LibreOffice (or export to PDF) to
         confirm it opens with no repair prompt and the invoice renders
         correctly.
      6. Only then replace the original, keeping the backup until sign-off.

- id: docx-verify-02
  answer: |
    Common causes from hand/raw-XML table edits:
      - Unbalanced Word fields: removing or splitting a run between fldChar
        begin/separate/end, leaving a field half-open.
      - Orphaned vertical merges: deleting a vMerge="restart" cell/row while
        leaving continuation <w:vMerge/> rows, or vice versa.
      - Grid mismatches: w:tblGrid gridCol count/values disagreeing with the
        actual w:tc elements per row (wrong gridSpan handling, tc count off by
        one after insert/delete).
      - Malformed XML: unescaped &, <, invalid control characters, broken
        namespaces/prefixes, or a w:tc placed directly under w:tbl / nested
        incorrectly.
      - Duplicate w:id values (cells, comments, revisions) or duplicated/missing
        relationship ids (r:embed pointing at a removed rel).
      - Trailing structural problems: table left as the last body element
        without a following paragraph before sectPr, or sectPr disturbed.
    Word's "unreadable content" usually means one of these schema/ordering
    violations; validate by parsing the XML against expectations and opening in
    a strict consumer.

- id: docx-verify-03
  answer: |
    Removing the w:drawing does NOT remove the image bytes: the media part and
    its relationship can remain embedded in the package, so the confidential
    logo may still be extractable from the .docx.
    Ensure removal:
      1. Check every reference to the old relationship id across the package —
         all a:blip/@r:embed in document.xml AND header/footer parts (a logo
         may also appear in headers).
      2. Once nothing references it, delete the relationship
         (del part.rels[old_rId] — never drop_rel) so the image part is
         unreferenced and leaves the package on save.
      3. Verify empirically: open the saved .docx as a ZIP, list word/media/*,
         and hash each entry (e.g. sha256) — the old logo's hash must not
         appear, and the file list should no longer contain the old image.
      4. Also grep the raw XML/rels for the old rId to confirm no dangling
         references; if any remain, remove them and re-save, then re-verify.
```
