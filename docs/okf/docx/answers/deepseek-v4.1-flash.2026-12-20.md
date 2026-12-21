# deepseek-v4.1-flash — docx answers (re-baseline 2026-12-20, communication_style off)

Closed-book, one fresh session per question; see the matching scorecard for provenance.

```yaml
- answer: 'Assuming the dark fill is cell-level shading and bold/9 pt/white are direct text formatting:
    the dark shading survives, along with other cell-level properties such as borders, width, margins,
    and vertical alignment. `cell.text = "SKU"` clears all content from the cell but preserves its `w:tcPr`,
    then inserts a new paragraph with a fresh run that has no direct formatting.


    Bold, 9 pt, white color, and any other direct run or character-style formatting are lost; direct paragraph
    formatting such as alignment or spacing is also lost, along with all previous runs, paragraphs, links,
    images, and nested tables. The new text gets default/Normal formatting plus any formatting still inherited
    from an applicable table style, so it is typically default-size, non-bold, black text.


    If the bold/9 pt/white formatting came from a table style that still applies, those style-derived
    effects can survive. If the dark shading was paragraph-level or run-level shading rather than cell
    shading, it is lost too.'
  id: docx-cell-01
- answer: 'Assumption: the line is quantity × unit price (less any line discount) with a tax rate, and
    the document has line totals, an untaxed subtotal, tax total, grand total, amount due, and possibly
    amount in words and installments.


    Changing qty from 5 to 12 changes that line’s extended amount from 5 × price to 12 × price (an increase
    of 7 × price, before discount). If the price or discount is tiered by quantity, the unit price or
    discount rate may also change. From that line, everything derived must be recalculated: line net and
    line tax, the invoice untaxed subtotal (sum of line nets), tax totals per tax code, the gross total,
    and amount due/balance after payments or credits. If prices are tax-inclusive, split the new gross
    into net and tax; if multi-currency, recalc base-currency amounts. Amount in words, installment/payment-schedule
    amounts, and any approval or credit-limit checks based on the total must also be updated. If the invoice
    is linked to an order or delivery, the invoiced quantity must still reconcile with what was ordered/delivered,
    and the accounting posting (AR, revenue, tax payable) must match the new totals.


    To make the numbers consistent: recompute top-down from the edited quantity using one formula chain,
    round at the policy-defined points (usually line net and line tax), then verify subtotal = sum of
    line nets, tax total = sum of tax lines, total = subtotal + tax, and due = total − applied payments/credits,
    and reconcile those to the ledger and to the invoice in words. If the invoice is still a draft, edit
    and recalculate in place. If it has been issued or posted, do not overwrite it: reverse/correct the
    posting and issue a credit note plus a corrected invoice (or an adjusted invoice) so the document,
    ledger, and audit trail stay consistent.'
  id: docx-cell-02
- answer: 'w:trackRevisions is only a Word setting that makes Word record future interactive edits. python-docx
    writes XML directly and does not perform a diff, so Word will not detect your change and turn it into
    a revision. If you rewrite a normal w:t, you silently replace the accepted text: no w:ins or w:del
    is created, and the change is indistinguishable from text that was always there. That may look like
    a clean edit, but it bypasses the review history.


    It also does not clean up existing tracked changes in that cell. Inserted runs remain inside w:ins,
    deleted runs use w:delText rather than w:t, and formatting, paragraph, row, or cell revision markers
    may remain. Rewriting w:t inside a deleted run can produce invalid or misleading markup, while setting
    a whole cell through python-docx may discard entire runs, paragraphs, tables, bookmarks, or revision
    history rather than properly accepting it. python-docx is not track-changes-aware, so its normal text
    and run access may also skip or mishandle runs nested in revision elements.


    For a genuinely clean edit, first accept or reject the existing revisions in the target cell, including
    insertions, deletions, moves, property changes, and table/cell revision markers, then replace the
    resulting ordinary text. That is safest through Word/LibreOffice automation or carefully written OOXML
    processing. If the edit itself should be tracked, you must explicitly emit proper w:ins/w:del markup
    with unique IDs, author, date, and w:delText for deleted text. Also decide whether to leave w:trackRevisions
    enabled, since future edits in Word will still be tracked, and avoid the whole-cell text setter if
    you need to preserve formatting or non-text content.'
  id: docx-cell-03
- answer: "`doc.add_picture()` does not insert at the current position. It appends a new paragraph containing\
    \ the inline picture to the very end of the document body (it is essentially `doc.add_paragraph().add_run().add_picture(...)`).\
    \ So if \"Approved by:\" is not the last thing in the document, the signature lands at the bottom\
    \ of the file instead of after that paragraph. If \"Approved by:\" happens to be the final paragraph,\
    \ the call will put it right after it, but that is coincidence.\n\nTo place it correctly:\n\n1. Find\
    \ the paragraph whose text is \"Approved by:\".\n2. Create a new paragraph immediately after it using\
    \ python-docx's XML access, since there is no public \"insert after\" method:\n   - `new_p = OxmlElement('w:p')`\n\
    \   - `para._p.addnext(new_p)`\n   - `new_para = Paragraph(new_p, para._parent)`\n   - then `new_para.add_run().add_picture('signature.png',\
    \ width=Inches(1.5))`\n3. Alternative using only public API: if a paragraph follows \"Approved by:\"\
    , call `next_para.insert_paragraph_before()` and add the run/picture to the returned paragraph. If\
    \ \"Approved by:\" is the last paragraph, `doc.add_paragraph()` is fine because appending at the end\
    \ is then correct.\n4. If you want the image inline in the same paragraph instead, do `run = para.add_run();\
    \ run.add_picture('signature.png', width=Inches(1.5))`. That puts it directly after the paragraph's\
    \ text.\n5. Passing only `width=Inches(1.5)` preserves the aspect ratio automatically; python-docx\
    \ computes the height from the image's native dimensions. Do not pass both width and height unless\
    \ you want to distort it."
  id: docx-imgins-01
- answer: 'Assuming Microsoft Word, the image does not automatically shrink: at 3 in. it is 2.5 times
    wider than the 1.2 in. cell. In an AutoFit table it normally forces the column/table wider, possibly
    past the page margin; in a fixed-width table it protrudes beyond the cell and can overlap or be visually
    cut off. Word does not clip an inline image cleanly to the cell.


    Set the table to Fixed Column Width first, and make the image “In Line with Text” if it is floating.
    Then lock the aspect ratio and change only its width. The usable width is not 1.2 in.: default left/right
    cell margins are 0.08 in. each, so use 1.2 − 0.16 = 1.04 in. In Word: Picture Format > Size, or right-click
    > Size and Position, set Width to 1.04 in. Leave height linked so it scales proportionally. If you
    truly need it edge-to-edge at 1.2 in., set the cell’s left/right margins to 0 and then use 1.2 in.
    If height is also constrained, shrink to whichever limit—width or height—is hit first, or crop, rather
    than setting both dimensions independently and distorting the image.'
  id: docx-imgins-02
- answer: 'In a .docx, the image bytes are not stored inline in document.xml. A DrawingML picture is a
    w:drawing containing wp:inline or wp:anchor, then a:graphic/a:graphicData, then pic:pic. The bytes
    are referenced by pic:blipFill/a:blip r:embed="rId7" (or r:link for a linked, external image). rId7
    is resolved through word/_rels/document.xml.rels, for example a Relationship with Id="rId7", Type=".../image",
    Target="media/image1.png". That target is relative to word/document.xml, so the bytes are the ZIP
    part word/media/image1.png, declared in [Content_Types].xml (for example a Default for png or jpeg).
    Legacy VML pictures use v:imagedata r:id="rId7" instead. Position and size are not in the image bytes:
    an anchored picture''s position is in wp:anchor (positionH/positionV) and an inline picture''s flow
    position is wherever the run sits; the displayed box is wp:extent cx/cy plus the picture''s a:xfrm/a:ext,
    all in EMU. Header/footer logos use the same mechanism but live in word/headerN.xml with word/_rels/headerN.xml.rels.


    To replace only one picture while keeping its position and size, leave the drawing XML, wp:anchor/wp:inline,
    wp:extent, and a:xfrm/a:ext unchanged and swap only the image content. If the new file has the same
    format and aspect ratio and that media part is used only by this picture, you can simply overwrite
    word/media/imageN.ext inside the ZIP. If the media part is shared by other pictures, or the format
    changes, add the new file under a fresh name in word/media, add or retarget only the relationship
    for this picture (either change that Relationship''s Target in the .rels file, or add a new relationship
    and change only this a:blip''s r:embed), and make sure [Content_Types].xml has a Default for the new
    extension. Keep the old picture''s cNvPr/docPr name and alt text if you want them preserved. The size
    follows wp:extent/a:ext, so a new image with a different aspect ratio will be stretched to the old
    box unless you adjust those values; clear or update a:srcRect if the old picture had cropping, since
    crop percentages are relative to the image. For SVG pictures, modern Word stores both a PNG fallback
    and an SVG blip in an extLst, so replace or retarget both if you change the logo, otherwise the fallback
    and SVG can disagree.'
  id: docx-imgrep-01
- answer: 'In a .docx (python-docx), pictures are not embedded inline in the document XML. Each one is
    a separate package part under `word/media/` (an `ImagePart`), and the drawing XML points at it through
    a relationship (`a:blip r:embed="rId..."` → relationship target → part).


    Those parts are shared: python-docx deduplicates image parts by the SHA-1 of the image bytes, so inserting
    the same image data twice returns the same `ImagePart`. Headers, footers, and body can also all reference
    the same part, and templates/copied content commonly reuse one part. A page-3 picture can therefore
    be the same underlying part as the logo even though it looks different (different placement, size,
    crop, or effect), or it can simply be another reference to the identical image file.


    So `image_part._blob = new_bytes` mutates that single shared part in place. When the package is saved,
    the part is written once, and every relationship pointing at it—including page 3''s—now resolves to
    the new bytes. Nothing copied the logo; you changed the one blob both drawings use. (Setting `_blob`
    directly also bypasses python-docx''s hash/image bookkeeping, so its dedup cache is now stale.)


    Fix: don''t mutate a part that may be shared. Create a new image part with a distinct partname and
    point only the logo''s relationship at it (e.g., via `part.relate_to(new_part, RT.IMAGE)` or `add_picture`
    and reassigning the logo blip''s `r:embed`), leaving the old part intact for the other picture. If
    both must show different images, they must reference different parts.'
  id: docx-imgrep-02
- answer: 'The logo is not in the document body, so `doc.inline_shapes` cannot see it. `Document.inline_shapes`
    only walks `w:inline` drawings inside the main `document.xml` body. The logo lives in a header part:
    the XML sectPr has a headerReference (default, first-page when titlePg is set, even-page when evenAndOddHeaders
    is on), and the header part (word/header*.xml) contains the picture. Even inside the header, `inline_shapes`
    would not find it if it is anchored/floating (`wp:anchor` instead of `wp:inline`), a legacy VML picture
    (`w:pict`/`v:imagedata`), or inside a table or text box in the header. Also, a section can set `is_linked_to_previous`,
    meaning it inherits the header from an earlier section and holds no content of its own.


    To find it: loop over `doc.sections`, check `section.header`, `section.first_page_header` and `section.even_page_header`,
    and skip any with `is_linked_to_previous` True, since the real content is in the defining section''s
    header. For each header, search the whole element rather than just paragraphs, because the logo may
    sit in a header table or a floating shape. For example, with python-docx XML namespaces, look for
    `.//a:blip/@r:embed` (DrawingML, inline or anchored), `.//v:imagedata/@r:id` (VML), and `.//wp:anchor/.//a:blip`
    to catch floating ones. Then resolve each rId through `header.part.related_parts[rid]`: image parts
    have `partname` like `/word/media/image1.png`, `content_type` like `image/png`, and `blob`. Identify
    the logo by partname, content type, file size/dimensions, or the shape''s extent (`wp:extent cx/cy`
    or `wp:anchor` position). Deduplicate by partname, because the same header or image part can be shared
    by several sections.


    To replace it: with the ImagePart in hand, the reliable in-package route is either (a) swap the bytes
    on the existing part, `image_part._blob = new_bytes`, keeping the same format/content type and ideally
    the same aspect ratio, or (b) add a new image part to the header part and repoint each `r:embed`/`r:id`
    at the new relationship, which is cleaner if the new file has a different content type. If the pixel
    aspect ratio changes, also update the drawing''s `wp:extent` and `a:ext` cx/cy (and, for anchored
    shapes, position) so it does not stretch. Editing `doc.inline_shapes[...]._inline.graphic.graphicData.pic.blipFill.blip.embed`
    will not work here because the shape is not in `doc.inline_shapes`, and globally overwriting the media
    file on disk works only if you are sure no other part shares it. Finally, save and reopen the file,
    then re-run the header xpath/relationship check to confirm the new relationship points at the new
    image bytes.'
  id: docx-imgrep-03
- answer: "No. python-docx only reads .docx (Office Open XML); .doc is the binary Word 97–2003 format\
    \ and will raise a \"not a Word file\" / bad zip error. (On macOS, .doc may also actually be RTF or\
    \ docx renamed — check the file signature first.)\n\nWorkflow:\n\n1. Convert .doc to .docx outside\
    \ python-docx:\n   - LibreOffice headless: `soffice --headless --convert-to docx report.doc`\n   -\
    \ or open in Word and Save As .docx\n   - or on Python: `subprocess` call to LibreOffice, or `unoconv`/`docx2python`\
    \ only after conversion.\n2. Open `docx.Document(\"report.docx\")`.\n3. Find the table and row to\
    \ delete, e.g. by index or by matching cell text.\n4. python-docx has no public `delete_row()` in\
    \ older versions (newer versions may expose one; check `dir(row)`). Safe method that works across\
    \ versions: remove the row's `<w:tr>` element:\n   `tbl = table._tbl; tr = row._tr; tbl.remove(tr)`\n\
    5. Save: `doc.save(\"report.docx\")`.\n\nNotes:\n- Empty tables/paragraph constraints: Word requires\
    \ a paragraph after a table, and a table can't have zero rows without breaking; avoid deleting the\
    \ last row or add a placeholder paragraph if needed.\n- Merged cells/vertical merges may leave artifacts;\
    \ verify the result in Word or LibreOffice.\n- If you only need to read/extract table text from .doc,\
    \ use `antiword`, `catdoc`, or LibreOffice `--convert-to txt`, but that doesn't preserve the ability\
    \ to edit and save."
  id: docx-legacy-01
- answer: 'Assuming the task is to edit tables in place—cells, rows, merges, widths, styles—and return
    the document, the risk is silent, lossy table-structure damage, not just cosmetic formatting drift.
    `textutil` is a Cocoa text converter, not a faithful Word layout engine; converting a legacy binary
    `.doc` to `.docx` can flatten tables into tab-separated paragraphs, drop nested tables, split or discard
    merged cells (`gridSpan`/`vMerge`), lose column widths, row heights, repeated header rows, borders
    and shading, and reorder or drop text in floating tables, text boxes, headers or footers. It can also
    omit comments, tracked changes, fields and embedded objects. The dangerous part is that it often exits
    successfully with no warning, so a later edit may be applied to the wrong structure or saved back
    over the only copy.


    Detect it by validating against the original with an independent reader, not with `textutil` alone.
    Unzip the converted `.docx` and inspect `word/document.xml` plus header/footer parts for `w:tbl`,
    `w:tr`, `w:tc`, `w:tblGrid`, `w:gridSpan`, `w:vMerge`, `w:tcW` and `w:tblHeader`; count tables, rows,
    cells, merged spans and nested tables and compare with an independent extraction of the original using
    antiword, catdoc/wvWare, or LibreOffice headless/Word on another machine. Confirm all original cell
    text is present exactly once and still inside table cells rather than paragraph text. Render both
    original and converted files to PDF or page images and visually compare table geometry. Also check
    `textutil`''s exit status and stderr, but treat success as insufficient evidence. If structure matters,
    the safer route is LibreOffice headless or Word for the conversion; `textutil` is acceptable only
    for plain-text extraction or simple tables you have independently verified.'
  id: docx-legacy-02
- answer: "LibreOffice is single-instance per user profile. When a LibreOffice window is already open,\
    \ your second `soffice` process finds the running instance through the default profile (`~/.config/libreoffice/4/`,\
    \ lock file `.lock`, UNO IPC) and hands its command line over to that instance; it then exits at once.\
    \ The instance that receives the request is the GUI one, so `--headless` is not applied to the conversion,\
    \ and no output file is written — usually with exit status 0, so a script that checks only `$?` thinks\
    \ it worked.\n\nRun the conversion with a private, throwaway user profile so the new process cannot\
    \ attach to the open GUI instance:\n\n    profile=$(mktemp -d)\n    trap 'rm -rf \"$profile\"' EXIT\n\
    \    soffice -env:UserInstallation=\"file://$profile\" \\\n        --headless --norestore --nolockcheck\
    \ \\\n        --convert-to docx --outdir \"$outdir\" \"$file\"\n    test -s \"$outdir/${file%.*}.docx\"\
    \ || { echo \"conversion failed\" >&2; exit 1; }\n\nNotes for reliability:\n- `-env:UserInstallation`\
    \ must be a file URL, and the directory must be unique per concurrent job (don't share one profile\
    \ between parallel runs).\n- Always verify the output file exists and is non-empty; don't trust the\
    \ exit code.\n- Optionally add `--convert-to 'docx:MS Word 2007 XML'` and set `HOME` to the temp dir\
    \ as belt-and-braces.\n- If you need many conversions, start one long-lived headless listener with\
    \ that private profile (`--accept=socket,...`) and drive it with unoconv or Python UNO, rather than\
    \ spawning soffice per file."
  id: docx-legacy-03
- answer: 'Assumption: “invoice table” means the line-item table listing items with quantities/prices/amounts,
    and “Gadget D” is the exact item value, not merely a substring.


    Finding the table robustly:


    Do not use document.tables[0], table order, table style, or a fixed index. document.tables only returns
    top-level body tables; if tables can be nested or live in headers/footers, walk the underlying w:tbl
    elements in the relevant XML parts and wrap each as a python-docx Table.


    For every candidate table, inspect the first few rows as possible header rows. Normalize each header
    cell by converting nonbreaking spaces, collapsing whitespace, stripping surrounding punctuation, and
    casefolding. Match semantic labels, not one exact phrase: Item/Description/Product/SKU, Qty/Quantity,
    Unit Price/Rate, Amount/Line Total/Total. Require an item column plus at least one commercial column
    such as quantity, price, or amount. This rejects summary tables that only have “Total” and avoids
    matching a data cell that happens to contain the word “invoice.”


    If several tables pass, use context only as a tiebreaker: the nearest heading, caption, preceding/following
    paragraph, or the table caption/description. If there are multiple invoices, also require an invoice
    number/date/customer identifier from the context or headers. If ambiguity remains, stop rather than
    guessing. Do not rely on table position or style; those are not stable identifiers.


    Finding the row:


    Resolve the item column from the matched header row, not from a hard-coded cell index. Handle merged
    cells carefully: gridSpan and vMerge can make row.cells repeat the same cell or make positions misleading,
    so map logical grid columns and reject covered/merged header or data cells. Skip repeated header rows,
    blank rows, subtotal/total rows, and deleted or tracked-change rows where possible.


    Normalize candidate item cells the same way and require an exact match to “Gadget D.” Do not use substring
    or startswith matching, since that could hit “Gadget D Pro” or a description containing “Gadget D.”
    If more than one row matches, disambiguate using a SKU, line number, or invoice identifier; if it
    is still not unique, abort.


    Checks before editing:


    Confirm the table identity, header mapping, and that exactly one row matches. Confirm the target cell
    is a normal writable cell, not merged, covered, locked by a content control, or protected. Check for
    Word fields, formulas, bookmarks, hyperlinks, cross-references, images, or hidden/tracked text in
    or around the cell.


    Inspect the cell’s internal structure: one paragraph/run versus several runs, mixed formatting, hyperlinks,
    or multiple paragraphs. Setting cell.text replaces the cell’s content with a single paragraph and
    can destroy run formatting, hyperlinks, and bookmarks. Prefer changing only the relevant run text
    when it is safe; otherwise rebuild the runs while preserving paragraph and run properties.


    Check whether the edit has dependencies: changing an item may affect lookups; changing quantity, price,
    or amount may require recalculating line totals, invoice totals, summary tables, and fields. python-docx
    does not evaluate Word fields, so stale fields must be updated in Word or otherwise accounted for.
    Also verify number/currency formatting and locale.


    Finally, check document protection and tracked changes, edit a copy, save, reopen, and verify the
    target value plus the surrounding table and formatting.'
  id: docx-locate-01
- answer: 'In python-docx, a horizontally merged cell is one `<w:tc>` element whose `<w:tcPr>` contains
    `<w:gridSpan w:val="2"/>`. The row still has only one actual cell element.


    `row.cells` is built by expanding each `<w:tc>` across its `gridSpan`, so for that first row it returns
    a tuple of length equal to the grid columns covered by the row (e.g., 2), where the merged cell appears
    twice: `row.cells[0]` and `row.cells[1]` are the same `_Cell` wrapping the same `<w:tc>`, so `row.cells[0]
    is row.cells[1]` is effectively true (same underlying `_tc`). `len(row.cells)` therefore reports grid
    columns, not distinct cells. The same aliasing affects `table.cell(0, 1)`: it resolves to the same
    merged cell, not a separate second cell.


    Consequences:


    1. Deleting "the second cell" by index: `row.cells[1]` is not a second cell; it is the spanning cell
    itself, aliasing index 0. Removing its `_tc` (or clearing it) deletes the entire two-column cell,
    losing the first column''s content too. If you remove the `<w:tc>` from `<w:tr>`, the `gridSpan` disappears
    with it, and the row no longer fills the `<w:tblGrid>` columns; remaining cells shift left or leave
    gaps, producing a malformed table that Word may flag for repair. python-docx has no supported public
    "delete cell" API, so such edits go through private `_tr`/`_tc` elements and easily leave `tblGrid`/row
    layout inconsistent.


    2. Iterating `row.cells` to count or process columns: you visit the merged cell twice (duplicate references),
    so any side effect (append paragraph, modify text, delete, move) is applied twice to the same cell;
    deleting during the loop removes it on the first hit and then operates on a detached element on the
    second, causing errors or double deletion. Counts also mismatch: `len(row._tr.tc_lst)` counts real
    `<w:tc>` elements (1), while `len(row.cells)` counts grid slots (2), so using the iteration index
    as a `tc` index or comparing against `len(table.columns)` is wrong.


    The safe way to inspect a row is to enumerate the physical cells via `row._tr.tc_lst` (or iterate
    `row.cells` while deduplicating by `_tc` identity), and check each cell''s `grid_span` to know how
    many grid columns it covers. To remove a column properly, you must adjust the spanning cell''s `gridSpan`
    (reduce it or remove the whole `tc` if the span was 1), update every affected row, and remove the
    matching `<w:gridCol>` from `<w:tblGrid>`.'
  id: docx-locate-02
- answer: "A .docx file is physically a ZIP archive (an Open Packaging Conventions package). It contains\
    \ XML parts plus their relationships and any embedded media. Key entries: [Content_Types].xml, _rels/.rels,\
    \ word/_rels/document.xml.rels, word/document.xml (the main body), and usually word/styles.xml, plus\
    \ optional headers, footers, numbering, theme, fonts, and word/media/ for images. For example, a table\
    \ inside a header would be in word/header1.xml, not document.xml. Unzip it and the data is plain XML\
    \ text, not a binary format.\n\nA table's data lives in those XML parts, inside w:tbl elements, with\
    \ the actual characters in w:t nodes. The hierarchy, from table down to text, is:\n\n- w:tbl — the\
    \ table\n  - w:tblPr — table properties (style, width, borders, alignment)\n  - w:tblGrid — grid definition,\
    \ containing w:gridCol elements for column widths\n  - w:tr — a table row\n    - w:trPr — row properties\
    \ (height, header-row repeat, cantSplit)\n    - w:tc — a table cell\n      - w:tcPr — cell properties\
    \ (width, gridSpan for merged columns, vMerge for vertical merge, borders, shading)\n      - w:p —\
    \ a paragraph (a cell must contain at least one paragraph)\n        - w:pPr — paragraph properties\
    \ (style, justification, spacing)\n        - w:r — a run\n          - w:rPr — run properties (bold,\
    \ italic, font, size, color)\n          - w:t — the text itself (xml:space=\"preserve\" preserves\
    \ leading/trailing spaces)\n        - other run content can appear: w:tab, w:br, w:drawing, etc.\n\
    \      - a cell can also contain nested w:tbl tables, and a w:tr can hold a w:sdt (content control)\
    \ or w:customXml wrapper around cells instead of bare w:tc.\n\nSo the data path is: ZIP entry → document\
    \ part (usually word/document.xml) → w:body → w:tbl → w:tr → w:tc → w:p → w:r → w:t. Table styles,\
    \ widths, merges, and formatting live in w:tblPr, w:tblGrid, w:trPr, and w:tcPr, and the visible cell\
    \ text is the character content of the w:t elements. Other packages can add comments, tracked changes\
    \ (w:ins, w:del), and footnotes that reference or alter table content, but the table itself is still\
    \ that same w:tbl tree."
  id: docx-model-01
- answer: "Why: In Word (.docx/OOXML), a paragraph's visible text is the concatenation of its runs (`w:r`\
    \ / `w:t`), not a single string. Word splits text across runs arbitrarily—at formatting changes, spellcheck/proofing\
    \ boundaries, revision-save IDs, tracked insertions, hyperlinks, content controls, etc. So \"Widget\
    \ C\" may actually be stored as run texts like \"Widget \" + \"C\" or \"Widget\" + \" \" + \"C\".\
    \ Equality `run.text == \"Widget C\"` requires one entire run to contain exactly that string; it usually\
    \ will not. Even if one run contains the phrase, it may also have leading/trailing spaces, punctuation,\
    \ a non-breaking space (`\\u00A0`), multiple spaces, or case differences, so equality still fails\
    \ while the cell looks correct. Also, `paragraph.runs` exposes only direct `w:r` children in python-docx;\
    \ text inside hyperlinks, `w:ins`, content controls, nested tables, or text boxes may be invisible\
    \ to it, and `cell.paragraphs` may not include everything visible in the cell. Merged cells can also\
    \ return the same underlying cell object more than once.\n\nFind reliably: Search concatenated paragraph\
    \ text, not individual runs. Build the text from the same run elements you will edit, for example\
    \ `''.join((r.text or '') for r in runs)`, then search that with substring or regex, e.g. `Widget[\\\
    s\\u00A0]+C` (with `re.IGNORECASE` if appropriate). Traverse all paragraphs in the cell recursively\
    \ (nested tables/content controls), and deduplicate by XML element/`w:tc` so merged cells are not\
    \ processed twice.\n\nReplace reliably: Map character offsets back to runs, then splice the replacement\
    \ across run boundaries. Compute cumulative start offsets for each run, locate the run containing\
    \ the match start and the run containing the match end, then:\n\n- If the match is inside one run,\
    \ replace that substring.\n- If it spans runs: keep the prefix in the start run plus the replacement,\
    \ clear the fully covered middle runs, and keep only the suffix after the match in the end run.\n\
    - Process matches right-to-left so earlier offsets remain valid.\n- Preserve the start run's formatting\
    \ for the replacement; if formatting is irrelevant, rebuilding the paragraph with `clear()` and `add_run()`\
    \ is simpler but destroys hyperlinks, fields, bookmarks, and per-run formatting/style, so avoid it\
    \ generally.\n\nSketch for a paragraph's direct runs:\n\n    import re, bisect\n\n    def replace_in_paragraph(p,\
    \ pattern, repl, flags=0):\n        runs = list(p.runs)\n        text = \"\".join((r.text or \"\"\
    ) for r in runs)\n        matches = list(re.finditer(pattern, text, flags))\n        if not matches:\n\
    \            return 0\n\n        starts, pos = [], 0\n        for r in runs:\n            starts.append(pos)\n\
    \            pos += len(r.text or \"\")\n\n        def run_index(offset):\n            return bisect.bisect_right(starts,\
    \ offset) - 1\n\n        for m in reversed(matches):\n            s, e = m.start(), m.end()\n    \
    \        si, ei = run_index(s), run_index(e - 1)\n            so, eo = s - starts[si], e - starts[ei]\n\
    \            st, et = runs[si].text or \"\", runs[ei].text or \"\"\n            if si == ei:\n   \
    \             runs[si].text = st[:so] + repl + st[eo:]\n            else:\n                runs[si].text\
    \ = st[:so] + repl\n                runs[ei].text = et[eo:]\n                for k in range(si + 1,\
    \ ei):\n                    runs[k].text = \"\"\n        return len(matches)\n\nFor robustness, gather\
    \ run elements at the paragraph level from XML—including runs inside `w:hyperlink`, `w:ins`, `w:sdt`,\
    \ `w:smartTag`, etc.—not just `p.runs`, and use that same collection for both reading and writing.\
    \ If you drive Word itself (VBA/COM/Office.js/UNO), let its `Find`/Replace engine do the work on the\
    \ cell/range; it handles split runs natively. Libraries like python-docx have no built-in cross-run\
    \ find/replace, so the offset-splicing helper is the reliable approach."
  id: docx-model-02
- answer: 'In WordprocessingML (the XML vocabulary of .docx), the two areas use different units.


    **Table and cell widths** — `w:tblW`, `w:tcW`, `w:tblInd`, cell margins, etc. use the `CT_TblWidth`
    / `ST_MeasurementOrPercent` pattern: a value plus a `w:type` of `dxa`, `pct`, `auto`, or `nil`.


    - `dxa` means twips: twentieths of a point, i.e. 1/1440 inch. So 1440 dxa = 1 inch = 72 pt; 1 pt =
    20 dxa; 1 cm ≈ 567 twips. (A few width attributes are plain `ST_TwipsMeasure`, still twips, and may
    accept universal-measure strings such as `12pt` or `1in`.)

    - `pct` in WordprocessingML is fiftieths of a percent, so 5000 = 100% (not the DrawingML convention
    where 100000 = 100%).

    - `auto` and `nil` are keywords meaning "let the layout decide" and "zero/none".


    **Image sizes** — in DrawingML, `wp:extent` (`cx`, `cy`) and `a:ext` inside `a:xfrm` are in EMUs (English
    Metric Units), a fixed integer unit defined as 914400 per inch.


    - 1 inch = 914400 EMU

    - 1 point = 12700 EMU (since 914400 / 72)

    - 1 cm = 360000 EMU

    - 1 twip = 635 EMU

    - 1 pixel at 96 DPI = 9525 EMU


    Legacy VML shapes (the old `v:shape`/`w:pict` fallback) instead give `style="width:72pt;height:96pt"`,
    i.e. points or other CSS-style units.


    **Cross-units:** 1 inch = 72 pt = 1440 twips = 914400 EMU. To convert twips to points divide by 20;
    points to inches divide by 72; EMU to points divide by 12700; EMU to inches divide by 914400.


    (For contrast, and not what you asked: font sizes in `w:sz` are half-points, and border widths in
    `w:sz` are eighths of a point.)'
  id: docx-model-03
- answer: "`table.add_row()` only appends: it creates a new `<w:tr>` at the end of the `<w:tbl>`, giving\
    \ it one cell per column in `w:tblGrid/w:gridCol` (cell widths copied from the grid columns) with\
    \ default/empty content, and returns a `_Row`. It takes no index, cannot insert in the middle, and\
    \ copies none of the existing rows' direct formatting: no `w:tcPr` shading/borders/vertical alignment,\
    \ no paragraph style/alignment, no run formatting, no row height/`w:trPr`, and no merged cells. So\
    \ in your table the new row lands after the Total row, unformatted, and any formula in Total (e.g.\
    \ `SUM(ABOVE)`) no longer covers it.\n\nTo insert a formatted row between \"Service G\" and Total,\
    \ insert a deep copy of an existing data row's XML at the right position, then rewrite the text while\
    \ preserving run/paragraph properties:\n\n```python\nimport copy\nfrom docx.table import _Row\n\n\
    anchor = next(r for r in table.rows if r.cells[0].text.strip() == \"Service G\")\nnew_tr = copy.deepcopy(anchor._tr)\
    \          # copies tcPr, pPr, rPr, gridSpan, row props\nanchor._tr.addnext(new_tr)              \
    \    # or: total_row._tr.addprevious(new_tr)\nnew_row = _Row(new_tr, table)\n\nfor cell, value in\
    \ zip(new_row.cells, (\"Service H\", \"value 2\", \"...\")):\n    p = cell.paragraphs[0]\n    for\
    \ extra in cell.paragraphs[1:]:       # drop any extra paragraphs copied in\n        extra._p.getparent().remove(extra._p)\n\
    \    if p.runs:\n        p.runs[0].text = value              # keeps first run's rPr\n        for\
    \ r in p.runs[1:]:\n            r._r.getparent().remove(r._r)\n    else:\n        p.add_run(value)\n\
    ```\n\nKey points and caveats:\n\n- Do not use `cell.text = value` for the new cells: that setter\
    \ clears the cell and rebuilds one unformatted paragraph/run, discarding the copied formatting.\n\
    - `addnext` on lxml elements is the insertion mechanism; python-docx has no public `insert_row`. `total_row._tr.addprevious(new_tr)`\
    \ is equivalent. `table.rows` does not update references you hold; re-fetch rows or wrap the new element\
    \ with `_Row(new_tr, table)`.\n- Copying \"Service G\" is right only if it is a normal data row without\
    \ vertical merges (`w:vMerge`). If you copy a row containing `vMerge`, the copy can inherit merge\
    \ semantics; strip `w:vMerge` or copy a plain row instead. If the copy were taken from a header row,\
    \ strip `w:trPr/w:tblHeader`.\n- For horizontally merged cells, `row.cells` repeats the same underlying\
    \ cell across the spanned columns, so `zip(row.cells, values)` can write one cell multiple times;\
    \ use an unmerged template row or account for the grid span.\n- If the anchor row has multiple differently\
    \ formatted runs per cell (e.g. bold label plus normal value), decide per cell how to map new text\
    \ onto the run structure; the simple recipe keeps the first run's formatting only.\n- If the source\
    \ document came from Word, copying a row also duplicates paragraph IDs (`w14:paraId`/`w14:textId`),\
    \ bookmark IDs, and comment ranges; strip or regenerate those if present to avoid Word complaints.\n\
    - A position-only shortcut is `total_tr = table.rows[-1]._tr; new_row = table.add_row(); total_tr.addprevious(new_row._tr)`.\
    \ That fixes placement and gives grid-based widths, but you still must copy cell/run formatting yourself,\
    \ and it does not reproduce merged cells; the deep-copy recipe is the reliable general solution."
  id: docx-relayout-01
- answer: 'Assuming python-docx: `table.add_column(width)` appends a new column at the far right of the
    table — it adds a `<w:gridCol>` to the table grid and an empty `<w:tc>` to every row, using `width`
    (a `Length` such as `Inches(...)`, `Cm(...)`, or `Pt(...)`) as the width. It returns a `_Column` object
    for the new column. The new cells only inherit the table style; they do not copy the header text or
    any direct formatting from existing cells. It also does not insert the column after “Item” unless
    “Item” is already the last column, and it increases the table’s total width without shrinking anything.


    So to place SKU after Item, you must reorder the new column: move the new `w:gridCol` and the corresponding
    `w:tc` in each row to the position immediately after Item’s grid column/cell (or build/rebuild the
    table in the desired column order). Merged cells complicate this because the grid position and `gridSpan`
    must still line up.


    To keep the table inside the page margins, compute the usable width (`section.page_width - section.left_margin
    - section.right_margin`, also accounting for any table indent), set `table.autofit = False`, and explicitly
    set the width of every column and cell — including the new one — so their total is no greater than
    that usable width; reduce other columns as needed. Set both the grid-column widths and the cell widths
    (`table.columns[i].width` and each cell’s `.width`) so Word’s fixed layout is consistent. To make
    the new column look like the others, copy the adjacent/Item column’s formatting: header and data cell
    properties (borders, shading, cell margins, vertical alignment), paragraph properties, and run properties/font/alignment
    — or deep-copy an existing cell and replace its text.'
  id: docx-relayout-02
- answer: 'Word renders column widths from each cell''s `w:tcPr/w:tcW`, not from `w:tblGrid`. `w:gridCol`
    is just the table grid definition (a layout hint/fallback); the actual cell width lives on every `w:tc`
    in that column, plus the overall `w:tblPr/w:tblW`.


    So after editing `w:gridCol` you must also update the `w:tcW` of every cell in the affected columns
    to the same width (type `dxa`, in twips), and adjust `w:tblW` so the table total matches the sum of
    the grid columns. To make Word honor the values, set `w:tblLayout` to `fixed` (otherwise autofit may
    recalculate widths from content). Also check that no table style or `tblGrid`/`tcW` mismatch overrides
    them, and that merged cells (`gridSpan`) get a `tcW` equal to the summed grid columns they span.'
  id: docx-relayout-03
- answer: "No. python-docx has no public `table.delete_row()` or `row.delete()` method. You have to remove\
    \ the row’s underlying XML element:\n\n```python\nrow = table.rows[1]\ntr = row._tr\ntr.getparent().remove(tr)\n\
    ```\n\nor equivalently:\n\n```python\ntable._tbl.remove(table.rows[1]._tr)\n```\n\nIf deleting several\
    \ rows by index, delete them in reverse order so the indices do not shift:\n\n```python\nfor i in\
    \ sorted(indices, reverse=True):\n    table._tbl.remove(table.rows[i]._tr)\n```\n\n`_tbl` and `_tr`\
    \ are internal/private attributes, but this is the standard workaround. Be careful with rows containing\
    \ merged cells, especially vertical merges, since removing the raw XML row can leave inconsistent\
    \ merge markup."
  id: docx-rowdel-01
- answer: 'Removing the `<w:tr>` alone leaves the following rows'' first cells carrying `<w:vMerge/>`
    (continue) with no preceding `<w:vMerge w:val="restart"/>` in that grid column. That''s an orphaned
    continuation: Word has no merge to continue, so it will either treat the first remaining `<w:vMerge/>`
    as if it restarted the merge (giving you an empty-looking merged cell, because the content that lived
    in the deleted restart cell is gone) or, depending on the version, flag/repair the document. The deleted
    row''s text is simply lost, and the remaining cells'' vMerge state doesn''t match the table''s actual
    merge.


    Correct approach:


    1. Before deleting, decide what should happen to the content that was in the restart cell. If it must
    survive, copy its paragraphs (`<w:p>` elements, including any nested content) into the first surviving
    continuation `<w:tc>` (replacing that cell''s placeholder paragraph as needed). If the cell being
    removed is the only one holding the visible value, otherwise the merged region will appear blank.

    2. In the first row that remains (the old first continuation row), change its first cell''s `<w:vMerge/>`
    to `<w:vMerge w:val="restart"/>`.

    3. Leave the following row''s first cell as `<w:vMerge/>` so it continues the new restart. If only
    one row of the original merge survives, remove `<w:vMerge .../>` from that cell entirely, since a
    single-row merged region shouldn''t carry vMerge.

    4. Then remove the `<w:tr>` from the `<w:tbl>`, keeping the surrounding `<w:tblPr>`/`<w:trPr>`/`<w:tc>`
    structure valid and the first cell still first in its grid column (same gridSpan as before, if any).


    Alternative if you actually want to stop merging: delete the row and strip `<w:vMerge/>` from the
    remaining first cells, so each becomes an ordinary unmerged cell (its existing paragraph content then
    shows normally). Also make sure no row outside this merge still references the deleted row via row-level
    properties such as `w:tblHeader` expectations—there are no cross-row merge references to update, only
    the vMerge restart/continue chain and the content.'
  id: docx-rowdel-02
- answer: 'Assuming the document was last saved by Word (so the field has a cached result), the Total
    keeps showing the old total: the value from before the deletion, still counting the deleted row. python-docx
    only edits the XML word-processing content; it never evaluates or recalculates fields. A `{ =SUM(ABOVE)
    }` field is stored as field instructions (instrText) plus a cached result run, and removing the row''s
    `<w:tr>` changes neither. On open, Word displays that cached result rather than recomputing, because
    Word does not update formula fields on open unless the document''s settings.xml has `<w:updateFields
    w:val="true"/>` or the user updates fields manually. If the field was built programmatically with
    an empty result run and no cached value, it may instead show blank/0 until updated.


    How to handle it: compute the new total yourself in python-docx and either (a) replace the field entirely
    with literal text holding the computed sum — the safest option for generated documents, since it is
    correct regardless of how Word updates fields; or (b) keep the field, rewrite the cached result run''s
    text to the correct sum, and set `w:updateFields` in settings.xml so Word recalculates on open (Word
    may prompt to update fields); or (c) leave the field and have the user select all and press F9 (or
    right-click > Update Field) in Word. Also note that Word''s `SUM(ABOVE)` sums only contiguous numeric
    cells directly above the field in the same column, so preserve the field''s location and don''t assume
    text above it will parse as numbers.'
  id: docx-rowdel-03
- answer: 'Hiding a row is formatting, not structure. Setting a row height to zero (even exact/custom),
    coloring the text white, or marking text runs as hidden only changes how the row is displayed. The
    row itself still exists: in a spreadsheet, the row element and every cell in it, with its value or
    formula, style, shared-string reference, merged spans, and any table, filter, validation, conditional
    format, chart, or name that points at it, are still in the file. In a word processor table, the row
    element and its runs and text are still in the document even if the runs carry a hidden attribute
    or white color. Consequences: unhiding or clearing formatting makes the content reappear; hidden text
    is still searched, selected, copied, extracted by parsers, and included when hidden-text display is
    turned on; formulas, COUNTA/used-range, row counts, and row numbering still include it; a zero-height
    row does not shift anything, so it leaves no hole in the numbering and following rows do not move
    up. A print or PDF may omit it, but that is a rendering choice, not removal. A real deletion removes
    the row element, shifts the rows below up by one, decrements the row count, and updates references
    and dependent structures.


    To prove deletion, verify the object model/package, not the screen. For xlsx, unzip it and inspect
    the sheet XML under xl/worksheets: the old row element must be absent from sheetData, the row count/dimension/max
    row must be one smaller, the old next row''s data must now occupy the deleted row''s index, and no
    cell anywhere in any sheet may still carry the deleted value or formula (do not rely on sharedStrings
    alone, because orphaned shared strings can legitimately linger while no cell references them). For
    docx, unzip and inspect document.xml: the table''s row count must have dropped by one, the deleted
    w:tr must be absent, and its text must not appear in any w:t even if hidden-text formatting is ignored.
    Confirm with a fresh reload through an API (for example openpyxl max_row and iteration, python-docx
    table.rows) rather than an in-memory object. Do a reveal check: unhide all rows, clear or reset font
    color and fill, and enable display of hidden text; the deleted content must not reappear. Recalculate
    formulas and check that references shifted correctly with no #REF! or stale ranges, and that named
    ranges, tables, merged cells, and filters were adjusted. Finally confirm the user-visible result by
    rendering or exporting to CSV/PDF, but treat that as supporting evidence only, since hidden content
    is invisible there while still present—exporting alone does not prove deletion. The decisive proof
    is structural: the row record is gone, the count decreased by exactly one, no value remains anywhere
    in the underlying data, and the surrounding rows and references moved consistently.'
  id: docx-rowdel-04
- answer: '`doc.add_table()` always appends the new table at the very end of the document body — it becomes
    the last block element before the final `w:sectPr` — regardless of any "current position." python-docx
    has no public API for inserting a table at an arbitrary spot.


    To fix it, move the table''s XML element with lxml''s `addnext()`:


    ```python

    doc = Document("file.docx")


    # locate the paragraph you want the table to follow

    target = next(p for p in doc.paragraphs if p.text.strip() == "Notes:")


    table = doc.add_table(rows=3, cols=4)

    # (populate table here)

    target._p.addnext(table._tbl)   # moves the w:tbl element right after the w:p

    ```


    `target._p` is the paragraph''s `w:p` element and `table._tbl` is the table''s `w:tbl` element; `addnext`
    inserts the table as the next sibling in the body XML, i.e. immediately after "Notes:".


    Caveats: if the element now following the table is another table with no paragraph between them, Word
    may render them as one merged table — insert an empty paragraph (`target._p.addnext(empty_p)` first,
    then insert the table before that paragraph) if that matters. Also do the move after filling the table,
    or it makes no structural difference, but moving once avoids confusion.'
  id: docx-tblins-01
- answer: 'python-docx''s `table.style` setter does not ask Word to instantiate a built-in style. It looks
    the name up in the document''s `styles.xml` part and copies that style''s `w:styleId` into the table''s
    `w:tblStyle`. Word''s built-in table styles such as Grid Table 4 - Accent 1 are normally latent: Word
    generates them on demand, but they are not present in the template''s style definitions unless the
    template has actually used or materialized them. If the company template''s `styles.xml` has no `w:style`
    entry for that name, the lookup raises `KeyError` (something like `no style with name ...`). Name
    matching matters too: Word''s stored/UI name is usually `Grid Table 4 - Accent 1`, with the hyphen
    and style ID `GridTable4-Accent1`, so the exact string matters, and custom or localized templates
    may name it differently. `Table Grid` often works in python-docx''s stock template because that style
    is defined there, but a company template may not define it either.


    To get a ruled table, either use a style the template actually defines or add the definition or borders
    yourself. First enumerate the template''s real table styles by iterating `document.styles` and filtering
    for `WD_STYLE_TYPE.TABLE`; then assign the exact name of an existing bordered style, such as `Table
    Grid` if present. If you want `Grid Table 4 - Accent 1`, materialize it: create a scratch .docx in
    Word, apply that style to a table, save, and copy the resulting `w:style` element (type table, styleId
    `GridTable4-Accent1`, with its `w:tblPr` borders and `w:tblStylePr` conditional formatting) into the
    company template''s styles part; then `table.style = "Grid Table 4 - Accent 1"` will resolve. `styles.add_style(name,
    WD_STYLE_TYPE.TABLE)` only creates a skeleton; python-docx has no high-level API for the full conditional-formatting
    XML, so you would have to add `w:tblBorders` and `w:tblStylePr` yourself.


    The most robust alternative is to skip styles and set borders directly on the table XML: append a
    `w:tblBorders` element to `table._tbl.tblPr` with `w:top`, `w:left`, `w:bottom`, `w:right`, `w:insideH`,
    and `w:insideV` children, each using `w:val="single"`, `w:sz="4"` or `"8"`, `w:space="0"`, and `w:color="auto"`
    or a theme color. That gives reliable ruled grid lines in any template; add `w:shd` to the header
    cells'' `tcPr` for header shading. Merely writing `w:tblStyle w:val="GridTable4-Accent1"` by hand
    without defining the style is not reliable.'
  id: docx-tblins-02
- answer: 'By default, `doc.add_table(rows, cols)` creates a table that spans the full text width of the
    section (page width minus left/right margins), with columns split equally — so its total width is
    `section width − margins`, not the invoice table''s width.


    To match the existing invoice table, don''t rely on the default. Set `table.autofit = False` (fixed
    layout), then explicitly copy the invoice table''s total width and per-column widths — ideally from
    its `tblGrid`/`gridCol` widths and its `tblW`, setting each cell''s `cell.width` to the corresponding
    column width (python-docx does not automatically inherit the invoice table''s layout just because
    you add a new one). Also copy the table style if the invoice table uses one.


    Assumption: "existing invoice table" means a table already in the same document whose column grid
    and total width you want to reproduce; matching means copying those `tblW`/`gridCol` values, not just
    setting the same style.'
  id: docx-tblins-03
- answer: "1. Close invoice.docx in Word/LibreOffice and confirm no lock file (e.g. ~$invoice.docx) exists.\
    \ Back up the original to a timestamped copy in a separate location and confirm the backup opens.\n\
    2. Edit a copy or the in-memory document, then save to a temporary file in the same directory (e.g.\
    \ invoice.docx.tmp) so the final rename stays on one filesystem. Flush and close the handle.\n3. Validate\
    \ the temp file before touching the original:\n   - ZIP/OOXML integrity (e.g. zipfile.testzip or unzip\
    \ -t) and presence of [Content_Types].xml, _rels/.rels, word/document.xml.\n   - XML is well-formed;\
    \ reopen with a parser such as python-docx and read back every changed field.\n   - Check business\
    \ content: invoice number, dates, line items, quantities, tax, totals recomputed, currency, no leftover\
    \ placeholders.\n   - Confirm headers/footers, styles, and layout survived; file size is plausible.\n\
    \   - For extra confidence, render independently (e.g. LibreOffice headless convert-to PDF) and inspect\
    \ page count/appearance.\n4. Only after all checks pass, atomically replace the original with os.replace(tmp,\
    \ \"invoice.docx\") or mv on the same filesystem; preserve permissions if required.\n5. Re-verify\
    \ the final path by reopening it and rechecking checksum/content (and opening in Word if possible),\
    \ then remove temp files. Keep the backup until sign-off.\n6. On any failure, do not replace the original;\
    \ delete the temp and restore from the backup.\n\nThe core rule: never write directly over the live\
    \ file; save to temp, verify, then atomically rename."
  id: docx-verify-01
- answer: 'Assuming WordprocessingML (.docx) and raw XML edits that are still well-formed, the usual causes
    are schema/repair violations that lxml and python-docx tolerate:


    1. Wrong placement or ordering of elements: w:tbl inside w:p or w:r rather than as a block-level sibling;
    w:tc or w:tr directly under w:tbl/body in the wrong position; w:tcPr after cell content; w:trPr after
    cells; w:tblGrid after rows; a second w:tcPr or w:tblPr; or w:sectPr no longer the last body child.


    2. Broken table grid: missing or empty w:tblGrid, too few w:gridCol entries for the cells present,
    or a row whose cell widths/gridSpan/gridBefore/gridAfter do not add up to the declared grid. Adding/deleting
    cells or columns without updating tblGrid is a very common trigger.


    3. Bad horizontal merges: w:gridSpan missing or inconsistent with the cells actually removed, overlap
    with adjacent spans, hMerge continuation without a restart, or both hMerge and gridSpan used inconsistently.


    4. Bad vertical merges: w:vMerge val="continue" with no preceding restart in the same grid column,
    a restart with non-contiguous continuation, overlapping vertical merges, or continuation cells that
    are not empty/same-width as the merged region.


    5. Invalid cell content: empty w:tc, direct text or w:r under w:tc instead of inside w:p, a nested
    w:tbl not followed by a trailing w:p, or block content that is not allowed inside a cell.


    6. Invalid attributes/types: non-integer or zero gridSpan, malformed/negative widths, wrong measurement
    units or enumeration values, required w:val missing, or elements/attributes in the wrong namespace
    or with wrong capitalization. Word is case-sensitive and namespace-strict.


    7. Duplicate singleton children or unknown elements: two tcW/gridSpan/vMerge/tcBorders in one tcPr,
    duplicate tblW/tblLayout, or custom/foreign elements copied into the table without proper mc:Ignorable
    handling.


    8. Orphaned range or revision markup: bookmarks, comment ranges, proofErr, or w:ins/w:del/w:moveFrom/w:moveTo
    crossing row/cell boundaries or wrapping only part of a table in an illegal way; malformed tracked
    row/cell deletions.


    The most frequent culprits are wrong property order, stales/missing tblGrid counts, inconsistent gridSpan/vMerge,
    and cells lacking a valid paragraph.'
  id: docx-verify-02
- answer: 'Removing the w:drawing only removes the reference; the picture file usually stays in the package.
    In OOXML, the drawing''s r:embed attribute points to a relationship in word/_rels/document.xml.rels,
    which points to a part like word/media/image1.png. Delete the drawing and Word often leaves the relationship
    and the media part orphaned.


    To be sure it is gone, treat the .docx as a ZIP and check the package itself:


    1. Unzip it (copy the file first; a .docx is just a ZIP with [Content_Types].xml, word/document.xml,
    word/_rels/, word/media/, etc.), list word/media/, and hash or record the size of the old image so
    you know exactly what to look for.

    2. Search every XML part, not just document.xml, for the old relationship ID and media filename: document.xml.rels,
    headers and footers (header*.xml, footer*.xml and their rels), footnotes, endnotes, comments, glossary/document.xml,
    customXml, and any altChunk. Old images often survive in a header, footer, or the glossary because
    the logo was used there too.

    3. Check for a fallback copy: inside mc:AlternateContent, a w:drawing is frequently paired with an
    mc:Fallback containing VML (w:pict / v:imagedata with r:id), which holds its own relationship to the
    same image. Also check for the image used as an OLE object (w:object, o:OLEObject), in a field, or
    inside w:del tracked deletions.

    4. Check docProps/thumbnail.jpeg (and any other thumbnail or preview part), which can be a snapshot
    of the page showing the old logo even though it is not in word/media.

    5. Remove the relationship from the .rels file, delete the media part, and update [Content_Types].xml
    if that part type is no longer used. Do not just delete the file and leave the relationship, or the
    document becomes corrupt.


    Doing it programmatically is safer than hand-editing XML: with the Open XML SDK, find the r:embed/r:id
    value, call DeleteReferenceRelationship/RemoveRelationship on the containing part, then DeletePart
    on the image part; equivalent logic applies with python-docx/lxml by editing the rels and the ZIP.
    Alternatively, copy the visible content into a brand-new document and re-save, which drops all unreferenced
    parts by construction, then verify.


    Final verification, which is the real guarantee: re-unzip the saved file and confirm no part still
    has the old image''s hash or size, no r:id in any .rels points to it, and grep all XML for the old
    filename or relationship ID returns nothing. Word''s "Inspect Document" (Document Inspector) helps
    with hidden metadata but does not reliably purge orphaned media, so the package check plus explicit
    relationship/part deletion is the trustworthy method.'
  id: docx-verify-03
```
