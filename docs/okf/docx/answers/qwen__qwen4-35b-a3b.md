# docx knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: docx-model-01
  answer: |
    A .docx file is physically a ZIP archive (an OPC package) containing XML parts plus
    media. The document body lives in word/document.xml. A table's data lives inside that
    XML, in a w:tbl element. The hierarchy is:
    w:tbl
      -> w:tblPr (table properties, e.g. width/style)
      -> w:tblGrid containing one w:gridCol per column (column widths)
      -> w:tr (one per table row)
         -> w:tc (one per cell)
            -> w:tcPr (cell properties, e.g. width, gridSpan, vMerge, shading)
            -> w:p (paragraph)
               -> w:r (run)
                  -> w:t (the actual text)

- id: docx-model-02
  answer: |
    Word splits text into multiple runs. "Widget C" can be split across runs (e.g.
    "Widget " + "C") because of spell-check markers, formatting changes, or revision
    tracking, so run.text == "Widget C" never matches even though the visible text does.
    Reliable approach: operate at the paragraph level. Concatenate the paragraph's run
    texts (paragraph.text), search that full string, and when found rebuild the text
    across runs (or replace the whole paragraph text while preserving the first run's
    formatting). For tables, iterate document.tables -> rows -> cells -> paragraphs.
    Also handle text that may live in fields (w:instrText) and be careful with smart
    quotes / non-breaking spaces. Never rely on per-run equality for multi-run strings.

- id: docx-model-03
  answer: |
    WordprocessingML uses twentieths of a point (also called dxa or twips) for table and
    cell widths: 1 point = 20 twips, 1 inch = 1440 twips. So a width of 2880 twips =
    2 inches = 144 points. Image sizes in the drawing markup use EMU (English Metric
    Units): 1 inch = 914400 EMU, 1 point = 12700 EMU. (Font sizes, for reference, are
    stored in half-points in w:sz.)

- id: docx-locate-01
  answer: |
    python-docx tables are not named, so identify the invoice table by content: iterate
    doc.tables and check header-row cell text or a caption paragraph for "Invoice". To
    get document order (paragraph vs table), walk doc.element.body children. For the
    "Gadget D" row, iterate table.rows and match on row.cells text. Before editing:
    confirm the match is unique (exactly one table/row), check for merged cells
    (gridSpan/vMerge) that can duplicate cell text or shift indices, verify the target
    column index, confirm the cell text is not split across runs, and back up the file
    first.

- id: docx-locate-02
  answer: |
    row.cells returns one entry per grid column, so a cell spanning two columns
    (w:gridSpan="2") appears TWICE in the list (two references to the same w:tc).
    Problems: deleting "the second cell" by index can hit the same physical cell twice
    or the wrong cell, and len(row.cells) overcounts the real number of w:tc elements,
    so column counting via row.cells is wrong. Use the actual w:tr element's w:tc
    children (or tc.grid_span) to reason about physical cells, and delete by element
    rather than by inflated index.

- id: docx-rowdel-01
  answer: |
    There is no public table.delete_row() or row.delete() method in python-docx. You
    delete the row by removing its underlying XML element, e.g.:
        row._tr.getparent().remove(row._tr)
    (equivalently table._tbl.remove(row._tr)). This is the standard workaround.

- id: docx-rowdel-02
  answer: |
    If you remove only the restart row, the following rows still carry w:vMerge (continue)
    with no merge start, leaving a broken/orphaned vertical merge; Word may render it
    oddly or the merged content may be lost. Correct approach: treat the whole vertical
    merge group as one unit. Identify the restart row plus all subsequent rows whose
    first cell has w:vMerge, and either (a) delete all of them together, or (b) first
    remove the vMerge attributes (unmerge) and then delete the target row.

- id: docx-rowdel-03
  answer: |
    The field { =SUM(ABOVE) } keeps a cached result in the XML, so right after saving the
    file still contains the OLD total. When Word opens it, formula fields are usually
    recalculated (on open/print or via F9), so the user often sees the corrected total —
    but the stored cached value is stale and any tool reading cached text sees the wrong
    number. Handle it by recomputing the total yourself and updating the cached result
    text, or mark the field dirty (w:fldChar with w:dirty="true") so Word refreshes it,
    or instruct the user to update fields.

- id: docx-rowdel-04
  answer: |
    Setting height to 0, white text, or hidden runs does not delete the row: the w:tr
    element and its data remain in the XML. The row still exists (extractable by text
    mining, counted by scripts, may still consume layout space, and hidden/white text is
    still in the file). To prove deletion: reopen the saved file and assert the table's
    row count decreased, search the XML (or unzipped document.xml) for the row's unique
    text such as "Gadget D" and confirm it is absent, and check that no orphaned vMerge
    remains.

- id: docx-cell-01
  answer: |
    cell.text = "SKU" replaces the cell's content: it clears existing runs and writes a
    single new run with default formatting. The character formatting of the old text
    (bold, 9 pt, white color) is LOST. The cell shading (dark background) survives,
    because shading is a cell property (w:tcPr), not run formatting. To preserve
    formatting, edit the existing run's text instead of assigning cell.text, e.g.
    cell.paragraphs[0].runs[0].text = "SKU".

- id: docx-cell-02
  answer: |
    Changing Qty from 5 to 12 also changes that line's extended amount (Qty x unit price)
    and the invoice Total (the sum of line amounts), and possibly any subtotal/tax cells.
    If the amounts are plain text, you must recompute each affected cell manually: update
    the line amount to 12 x unit price, then recompute the Total row. If the Total is a
    SUM field, update its cached result or mark it dirty so Word recalculates. Keep number
    formatting/alignment consistent.

- id: docx-cell-03
  answer: |
    python-docx edits the XML directly and does NOT record tracked revisions. Rewriting
    the w:t text applies the change silently with no w:ins/w:del markup, so when opened in
    Word with track changes on, the edit will NOT appear as a tracked change. Consider
    this: if the user wants a tracked edit, you should either disable track changes or
    wrap the change in w:ins/w:del revision elements. Also note existing revisions complicate
    text extraction (deleted text may be in w:delText, and python-docx may miss runs inside
    w:ins), so verify what paragraph.text actually returns before editing.

- id: docx-relayout-01
  answer: |
    table.add_row() APPENDS the new row at the END of the table (after the Total row), with
    default formatting. To insert it after "Service G" and before Total: create the row,
    then reposition its XML element using lxml, e.g.
        new_row = table.add_row()
        total_row._tr.addprevious(new_row._tr)
    Then format the moved row to match the data rows (copy cell/paragraph/run properties
    from a sibling row, set widths and text).

- id: docx-relayout-02
  answer: |
    table.add_column(width) ADDS the column at the END of the table (appends a w:gridCol
    and a cell to each row); it cannot insert in the middle. To put "SKU" after the Item
    column: add the column, then move the w:gridCol and each row's w:tc elements into the
    correct position with lxml (addprevious/addnext). You must also keep the table within
    the page margins: update w:tblGrid widths, possibly the overall table width (w:tblW),
    and set each new cell's width (w:tcW) and formatting (borders, shading, font) to match
    the other columns, reducing other column widths if the total would exceed the margins.

- id: docx-relayout-03
  answer: |
    Word's displayed widths come from the cells' own widths (w:tcW) and the table layout
    algorithm, not just w:gridCol. If you change only the gridCol widths but leave each
    cell's w:tcW at the old values, Word still shows the old widths. Update BOTH the
    w:gridCol widths AND every cell's w:tcW in that column (and the table width if fixed
    layout is used; ensure w:tblLayout is "fixed" if you want exact widths).

- id: docx-tblins-01
  answer: |
    doc.add_table() APPENDS the table at the END of the document body. To place it right
    after the "Notes:" paragraph, create the table and then move its w:tbl element to
    follow that paragraph, e.g.
        notes_paragraph._p.addnext(table._tbl)
    Note: a table should be followed by a paragraph (Word requires a paragraph after a
    table, especially at the end of the body), and two adjacent tables would merge, so
    insert an empty paragraph between if needed.

- id: docx-tblins-02
  answer: |
    KeyError because python-docx resolves style names against the document's styles.xml,
    and "Grid Table 4 Accent 1" is not defined in that template (built-in latent styles
    are not present). python-docx can only use styles that exist in the file. To get a
    ruled table: use a style that IS defined in the template (list doc.styles to see
    available table styles), or apply borders directly via XML (tblBorders/tcBorders), or
    add the style definition to styles.xml, or copy a ruled table from a document that has it.

- id: docx-tblins-03
  answer: |
    python-docx does not impose a fixed width on a newly added table; it defaults to
    auto/autofit, so the rendered width depends on content and the page. To match the
    existing invoice table, set explicit widths: copy the invoice table's w:tblW (overall
    width) and its w:gridCol widths into the new table's w:tblGrid and each cell's w:tcW,
    and set the table layout to fixed if the original uses fixed layout.

- id: docx-imgrep-01
  answer: |
    In document.xml a picture is a w:drawing element containing wp:inline (or wp:anchor)
    with wp:extent (size in EMU), wp:docPr (id/name), and a:graphic -> pic:pic ->
    blipFill -> a:blip whose r:embed attribute is a relationship id. That rId maps through
    word/_rels/document.xml.rels to the actual image part (e.g. media/imageN.png). To
    replace ONE logo while keeping position and size: keep the same w:drawing (position
    and wp:extent unchanged) and replace the bytes of the image part referenced by that
    rId (or point the relationship at a new image part). Do not add a new drawing. If the
    new image has a different aspect ratio, the unchanged extent will stretch it, so adjust
    wp:extent if you want to preserve proportions.

- id: docx-imgrep-02
  answer: |
    Because image parts can be shared. Word dedupes identical images, so two pictures can
    reference the SAME image part (same rId / media file). Overwriting that part's blob
    changes every picture that references it — including the other picture on page 3. Fix:
    check how many a:blip elements reference the rId first; to change only one picture,
    create a NEW image part with a new relationship and update only that drawing's
    r:embed to the new rId.

- id: docx-imgrep-03
  answer: |
    A logo shown at the top of every page is in a HEADER part (e.g. word/header1.xml),
    referenced from the section's w:headerReference in sectPr — not in document.xml, which
    is why doc.inline_shapes (which reads the document part) does not list it. Find it by
    iterating doc.sections and accessing section.header (the header part), then its
    inline_shapes or drawings. Replace it the same way as a body image (via the header
    part's image relationship / blip), being careful that the same image part may be shared
    across headers/footers and body.

- id: docx-imgins-01
  answer: |
    doc.add_picture() APPENDS the picture at the END of the document body (in a new
    paragraph). To place it right after "Approved by:", add the picture (which creates a
    paragraph at the end), then move that paragraph's w:p element to follow the target
    paragraph, e.g.
        approved_paragraph._p.addnext(picture_paragraph._p)
    For size: pass width=Inches(1.5); python-docx preserves the aspect ratio automatically
    when you supply only the width (it derives height from the image's native size).

- id: docx-imgins-02
  answer: |
    Word does not automatically shrink an inline image to fit a narrow cell; the 3-inch
    image will overflow the 1.2-inch cell (extending beyond the cell boundary and possibly
    overlapping adjacent cells or the table edge). python-docx will not constrain it for you.
    Size the image to fit: set its width to at most the usable cell width (cell width minus
    cell margins, e.g. ~1.1 inches or less), preserving aspect ratio by passing only the
    width.

- id: docx-legacy-01
  answer: |
    No. python-docx only reads/writes .docx (OOXML); it cannot open the binary Word 97-2003
    .doc format. Workflow: first convert the .doc to .docx (e.g. LibreOffice headless
    "soffice --headless --convert-to docx file.doc", or MS Word), then open the .docx with
    python-docx, delete the row, and save. If the user truly needs .doc back, convert again
    (noting that round-tripping can lose fidelity); otherwise deliver the .docx.

- id: docx-legacy-02
  answer: |
    textutil is Apple's converter and is not fully faithful: it can alter or drop table
    formatting, styles, field codes, headers/footers, and other structure, so the resulting
    .docx may differ from the original .doc in ways that break a row-deletion script (wrong
    table structure, merged cells changed, or content shifted). Detect this by inspecting
    the converted file: compare table row/cell counts and text against expectations, check
    document.xml for the expected w:tbl elements, and/or render to PDF to visually compare
    against the original; converting with LibreOffice and diffing is a good cross-check.

- id: docx-legacy-03
  answer: |
    Because a LibreOffice instance is already running with the same user profile; the
    running instance holds the profile lock, so the new headless process exits immediately
    without converting. Run it reliably from a script by giving it a separate user profile,
    e.g.
        soffice --headless -env:UserInstallation=file:///tmp/lo_profile --convert-to docx file.doc
    (or close the open instance first), and specify an output directory with --outdir that
    is writable.

- id: docx-verify-01
  answer: |
    Safe procedure: (1) back up the original file; (2) make the edits and save; (3) reopen
    the SAVED file fresh with python-docx and assert the expected result (row count changed,
    target text present/absent, cell values correct); (4) confirm the file opens without
    corruption and, because python-docx loading is lenient, do an independent check — unzip
    and inspect word/document.xml for well-formedness, or render/convert to PDF and visually
    inspect; (5) diff the text/structure before vs after to ensure no unintended data loss.
    Only replace the original once verification passes.

- id: docx-verify-02
  answer: |
    python-docx is lenient, so malformed XML can still load there but Word rejects it.
    Common structural mistakes in table edits: malformed/unclosed XML or wrong element
    nesting; w:tblGrid column count not matching the actual cells; a w:tc with no w:p
    child (a cell must contain at least one paragraph); invalid attribute values (bad width
    type/value); orphaned w:vMerge continue cells; gridSpan inconsistent with the grid;
    missing required paragraph after a table at the end of the body; broken relationship ids
    or invalid style references; duplicate wp:docPr ids.

- id: docx-verify-03
  answer: |
    Removing the w:drawing only removes the reference; the image bytes can remain in the
    package as an orphaned media part, and the relationship may still point to it. To ensure
    the old image is gone: check word/_rels/document.xml.rels for the rId and remove the
    relationship, delete the media part from word/media/ (and its [Content_Types].xml entry
    if needed), and check headers/footers and other parts for the same image. Verify by
    unzipping the .docx and listing word/media/ (and searching for the old filename/hash)
    to confirm no leftover bytes remain.
```
