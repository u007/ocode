- id: docx-model-01
  answer: |
    Physically a .docx is a ZIP package (Open Packaging Conventions): [Content_Types].xml, _rels/.rels, word/document.xml, word/_rels/document.xml.rels, word/styles.xml, word/media/*, etc. A table's data lives in word/document.xml (headers/footers are separate parts such as word/header1.xml). Structure: w:tbl > w:tblPr (table properties/borders/layout), w:tblGrid > w:gridCol (column widths), then w:tr rows > w:tc cells. Each w:tc contains w:tcPr (cell width, shading, gridSpan, vMerge) followed by block content, normally w:p paragraphs > w:r runs > w:t text nodes (also w:tab, w:br, w:drawing, fields). Text is in w:t; formatting is in sibling w:rPr/w:pPr/w:tcPr/w:tblPr.
- id: docx-model-02
  answer: |
    Visible text is not one run. Word/run writers split text at formatting, spelling, bookmark, field, revision, or edit boundaries, so "Widget C" may be runs like "Wid|get |C", or part in w:instrText/hyperlink. Checking run.text equality therefore misses it. Search concatenated paragraph/cell text (paragraph.text, cell.text, or ''.join(r.text for r in p.runs)), stripped/normalised as needed. To replace reliably: if the match is inside one run, replace in that run only; if it spans runs, put the whole replacement in the first matched run (inheriting its rPr), delete the matched characters from the following runs, and remove now-empty runs if safe. Do not blindly set cell.text unless losing formatting is acceptable.
- id: docx-model-03
  answer: |
    Table widths in WordprocessingML (w:tblW, w:gridCol@w:w, w:tcW) use dxa/twips: 1 dxa = 1/20 pt, 1440 dxa = 1 inch (72 pt = 1 inch). Image extents (wp:extent/@cx,@cy and a:ext) use EMUs: 914400 EMU = 1 inch, 1 pt = 12700 EMU, 1 EMU = 1/914400 inch. python-docx Length values are in EMUs internally; Inches(x) and Pt(x) helpers convert.
- id: docx-locate-01
  answer: |
    Iterate doc.tables (body story only), scoring each by its header row: normalise/casefold cell text (using paragraph text, not single runs) and look for an expected signature, e.g. Item/SKU/Qty/Price headers. Inside the chosen table, find the row whose identifying cell (allowing continuation/merged duplicates) equals "Gadget D". Before editing, check: header vs Total/footer rows, gridSpan/vMerge/hMerge (merged cells repeat in row.cells), row/cell tcPr and paragraph/run styles to copy, fields (SUM etc.), trackRevisions, images/drawings in cells, table width/grid, and that the table is not in a header/textbox. Also note the table index and row index for verification after save.
- id: docx-locate-02
  answer: |
    python-docx's row.cells returns one entry per grid column, not per distinct w:tc: a horizontally spanned (gridSpan>1) cell object is repeated for each covered column, and vertically merged continuation cells are also repeated/_Cell objects pointing at the merged origin area. So len(row.cells) is the column count, not the number of w:tc elements. Deleting row.cells[1] when cells[0] spans columns 1-2 actually targets the same spanned cell again, and physically removing a w:tc makes the row's gridSpan sum mismatch w:tblGrid, shifting/corrupting columns. Count distinct cells by identity of cell._tc, or inspect w:gridSpan and w:tc elements directly.
- id: docx-rowdel-01
  answer: |
    No. python-docx has no table.delete_row() and no row.delete(). Delete the underlying XML row element: tr = row._tr (row._element); tr.getparent().remove(tr), or table._tbl.remove(row._tr). Save afterwards. Removing the w:tr is the deletion; there is no high-level API.
- id: docx-rowdel-02
  answer: |
    Just removing the restart row leaves the following rows' w:vMerge continuation cells orphaned: their merge origin is gone, Word may show them as blank merged cells, repair the file, or keep the span ghost. Correct approach: first unmerge/clean the merge area: remove w:vMerge from the two continuation cells (so they become ordinary cells, moving/preserving any text that belongs there separately), and remove/ignore the restart on the deleted row's cell; also handle hMerge/gridSpan if present. Then remove the row's w:tr. Do not leave continuation w:vMerge elements pointing to a deleted restart cell.
- id: docx-rowdel-03
  answer: |
    python-docx does not calculate fields. The { =SUM(ABOVE) } field shows its cached result text from document.xml until Word recalculates, so after save/open the Total will typically still show the old total (unless fields are updated). Handle by recomputing the line items yourself and either updating the field's cached result between separate/fldChar fields (and marking the field dirty), keeping a simple result consistent, and/or setting w:updateFields in word/settings.xml so Word updates on open, and telling the user to press F9/Update Fields. Do not assume SUM(ABOVE) in a deleted-row table re-ranges automatically in the cached text.
- id: docx-rowdel-04
  answer: |
    Zero height, white text, or w:hidden/vanish does not delete anything: the w:tr, w:tc, paragraphs and w:t text remain in document.xml, are extractable/searchable, affect SUM(ABOVE) and accessibility/screen readers, and can reappear if formatting is reset. Prove deletion by reopening the saved file: table row count decreased, the row's unique text is absent from cell texts and from unzip -p word/document.xml (and headers/footers), no orphan checks remain, and totals/fields were handled.
- id: docx-cell-01
  answer: |
    cell.text = "SKU" replaces all paragraphs in the cell with one new paragraph containing one run with no direct run properties. Lost: the old run's bold, 9 pt size, white colour, font, italic/underline, etc., and paragraph-level direct formatting such as alignment. Survives: cell-level properties in w:tcPr, notably the dark shading, borders, vertical alignment, width and gridSpan, plus any table/style defaults now inherited. To preserve appearance, edit the existing first run's w:t (preserving its w:rPr) or copy rPr/pPr from the old paragraph/run to the new one.
- id: docx-cell-02
  answer: |
    The quantity is not isolated: the line amount (Qty x unit price), subtotal, tax if any, invoice Total, any SUM(ABOVE)/calc fields, and possibly summary text elsewhere (emails, amounts in words, totals tables) must change. python-docx changes none of these automatically and does not recalculate Word fields. Recompute all dependent values, update cached field results (or set updateFields/dirty and have Word recalc), search the document for other mentions of quantity/totals, and verify arithmetically before saving. If line total is a formula field, update its displayed result consistently too.
- id: docx-cell-03
  answer: |
    Directly rewriting w:t bypasses Track Changes: no w:ins/w:del wrappers, w:author/w:date, or revision IDs are created; the old text vanishes cleanly and the rPrChange/pPrChange style is inconsistent with a tracked session. That yields a deceptively clean file, loses audit history, and can confuse Word/others expecting revisions. Consider: turn off/remove w:trackRevisions in settings only with the user's agreement for a clean edit, or construct proper tracked insertions/deletions (w:del with w:delText for the old run, w:ins for the new run) preserving run properties, or warn the user and deliver the change as explicit accept-changes markup. Confirm whether a clean or marked-up edit is wanted.
- id: docx-relayout-01
  answer: |
    table.add_row() appends a new w:tr at the end of the table (after the Total row), with generic cells, not after "Service G". To insert in the middle: deep-copy the w:tr of the preceding row (Service G) as a formatting template, insert that copy immediately after it via prev_tr.addnext(new_tr) (or addprevious on the Total row), then replace only the w:t texts in its cells preserving w:tcPr/pPr/rPr. Alternatively build a row, add it, then move its element. Ensure the new row is before the Total row and matches gridSpan/vMerge expectations.
- id: docx-relayout-02
  answer: |
    table.add_column(width) appends a column at the right-hand end with the given width for each cell; it does not insert after Item, does not redistribute width, and typically leaves autofit/fixed layout inconsistent. For a mid-table SKU column: insert a w:gridCol in w:tblGrid at the right index, insert a w:tc in every row at the corresponding grid position (accounting for existing gridSpan), copy formatting from a neighbouring column, set each new tcW and shrink existing columns/total table width so sum(gridCol) = original table width <= section text width (page width minus margins). Set table.autofit = False/fixed layout. Without shrinking others, the table overflows the margins.
- id: docx-relayout-03
  answer: |
    In fixed layout Word gives precedence to per-cell widths: each w:tc/w:tcPr/w:tcW (in dxa) and w:tblPr/w:tblW control displayed widths, overriding w:tblGrid/w:gridCol. Changing only gridCol therefore appears ignored. Update consistently: w:tblGrid gridCols, every row's corresponding tcW values (respecting gridSpan: tcW is the spanned total), and w:tblW if set; set tblLayout to fixed/autofit=False. Reopen/refresh; cached layout is per cell.
- id: docx-tblins-01
  answer: |
    doc.add_table() appends the table at the end of the document body (just before the final w:sectPr), not at the insertion point. Create it there, then move its element: tbl = table._tbl (table._element); tbl.getparent().remove(tbl); notes_para._p.addnext(tbl). If there must be a following paragraph, move the table before that paragraph element instead. Keep sectPr last in body.
- id: docx-tblins-02
  answer: |
    "Grid Table 4 Accent 1" is a built-in Word style name/id that only exists if defined in the template's word/styles.xml (w:style w:styleId). python-docx raises KeyError when the style id is absent from the part; it does not ship all Word built-ins. Use a style present in the template, e.g. "Table Grid", or build ruled borders directly via w:tblBorders (and cell borders) in w:tblPr, or inject/copy a style definition into styles.xml. Verify available styles via doc.styles.
- id: docx-tblins-03
  answer: |
    A table from doc.add_table(rows, cols) does not automatically span the text width: python-docx creates equal columns (about 1 inch each in the default template) and autofit behaviour governs the rest, so a narrow or mismatched width is common. To match the invoice table: read its total width as sum(w:gridCol dxa) or section page_width minus left/right margins, set the new table's gridCol/tcW/tblW to that total (dxa), distribute per the invoice column proportions, set table.autofit=False if you want exact widths, and apply the invoice table's style/borders.
- id: docx-imgrep-01
  answer: |
    A picture run contains w:drawing > wp:inline/wp:anchor > a:graphic > pic:pic > pic:blipFill > a:blip r:embed="rIdN" (attribute in the relationships namespace). That rId is in word/_rels/document.xml.rels and targets an image part, e.g. word/media/image1.png. Display size is wp:extent/@cx,@cy (and a:ext), crop/rotation in pic:spPr/a:xfrm. To replace one picture keeping place/size: add the new image as a new part/relationship (via the image part's related_part/new relationship or by transplanting a run from a scratch document), change only that a:blip's r:embed to the new rId, and leave wp:extent/a:ext unchanged. Only overwrite the existing part's blob if it is referenced solely by this picture and the format/dimensions suit.
- id: docx-imgrep-02
  answer: |
    The same image part (same rId/partname) is referenced by multiple a:blip elements — Word deduplicates identical media, e.g. the same logo reused on/in multiple places. Overwriting image_part._blob = new_bytes mutates the single shared part, so every referencing picture changes. Fix: clone the part: create a new image part/relationship for the new bytes, point only the target blip's r:embed at the new rId, and leave other blips pointing at the original part.
- id: docx-imgrep-03
  answer: |
    It is in a header (or footer) part: word/header1.xml etc., reached via section.header (section.header.paragraphs/tables, and header._element / header.part). doc.inline_shapes only enumerates the body story, so header images are missed. Find it by iterating doc.sections, inspecting header/footer paragraphs and tables for w:drawing/a:blip, getting the rId from the header part's rels (header.part.rels) to its image part, then replace that blip's r:embed (new part if shared) while preserving extent.
- id: docx-imgins-01
  answer: |
    doc.add_picture() appends a new paragraph at the end of the body. Create/insert it with width=Inches(1.5) (height omitted preserves aspect ratio from the image's intrinsic size), then move that paragraph/run element to after the target: approved_para._p.addnext(new_para._p) after removing it from the end (p_element = run._r.getparent(); remove, insert). Ensure it is a sibling block in body, before w:sectPr, and keep only one paragraph if a run-level insertion inline is desired.
- id: docx-imgins-02
  answer: |
    A 3-inch inline picture with extent wider than the 1.2-inch tcW (minus cell margins) overflows the cell: in fixed layout Word clips/overlaps it or expands the column/table beyond the margins, and text layout breaks. Size it to the cell's inner width: width = cell width − left/right cell margins (and − paragraph indent), e.g. about 1.0 inch or less here, using run.add_picture(..., width=Inches(...)) with height omitted to keep aspect ratio. Set it before/while inserting into the cell paragraph, not by later distorting extent alone.
- id: docx-legacy-01
  answer: |
    No. python-docx only opens OOXML .docx ZIP packages; report.doc is a legacy OLE/CFB binary Word 97–2003 file and will fail to open/parse. Workflow: convert to .docx with Word/LibreOffice (soffice --headless --convert-to docx) or textutil, edit the converted .docx on a copy, verify tables/fields/images survived, and deliver .docx (converting back to .doc is lossy). Keep the original untouched.
- id: docx-legacy-02
  answer: |
    textutil uses Apple's converter, which is aimed at rich text and can silently drop or flatten table structure: merged cells, shading/borders, nested tables, fields, headers/footers, drawings, textboxes and exact column widths may be lost or approximated. Detect by diffing before/after: convert a copy, reopen with python-docx, count tables/rows/columns, dump normalised cell texts and header/footer/image parts, open in Word/LibreOffice, and compare against the original visually/textually. For a table-editing task prefer LibreOffice conversion and treat textutil output as untrusted until verified.
- id: docx-legacy-03
  answer: |
    A running GUI LibreOffice instance owns the user profile/single-instance lock; a second soffice invocation forwards the request to that instance and exits without converting (or complains the profile is locked). Run reliably with a throwaway profile: soffice --headless --norestore -env:UserInstallation=file:///tmp/lo-profile-$$ --convert-to docx --outdir OUT file.doc, one profile per job, ensuring no other process uses it. Alternatively quit the GUI instance first. Check exit status and that the output file appears.
- id: docx-verify-01
  answer: |
    Safe procedure: keep the original untouched/backup copy; edit a copy and save to a temp path; reopen the temp file with python-docx and assert table/row/cell texts, totals and image counts; run unzip -t and XML well-formedness checks on word/document.xml (and changed parts); open/convert with Word or LibreOffice headless (e.g. to PDF) to catch "unreadable content" and layout breakage; update/check fields; only then atomically replace the original (same-directory rename) keeping a backup. Never save in place over the only copy before verification.
- id: docx-verify-02
  answer: |
    Common causes: w:tc/w:tr inserted outside w:tbl, rows missing required trailing w:p in a cell, cell widths/gridSpan sum not matching w:tblGrid gridCol count, elements out of schema order (w:tblPr children, w:tcPr, w:pPr, w:rPr sequences), w:gridCol after rows, duplicate/invalid rIds or missing relationship targets, malformed namespaces/prefixes, invalid enumeration values (w:val), vMerge/hMerge left dangling, field characters unbalanced, and a stray w:sectPr not last in body. Word is strict about content-model order even when python-docx/lxml tolerates it.
- id: docx-verify-03
  answer: |
    Removing w:drawing only removes the reference; python-docx does not garbage-collect orphaned parts, so word/media/imageN.* and its relationship may remain in the ZIP containing the confidential logo bytes. Verify by listing the package (unzip -l), hashing media parts, and checking the old image's bytes/hash (and its rId in word/_rels/*.rels) are absent from every part. If present, rebuild the package without that image part and relationship (and fix [Content_Types].xml only if the extension becomes unused), rezip correctly, reopen and re-check all remaining images still resolve; also scan document/header/footer XML for the old rId.
