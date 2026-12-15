---
name: pdf-tuning-muse-ember-1.1
description: >
  Corrective PDF-editing guidance for muse-ember-1.1: PyMuPDF rotation
  frame, redaction defaults and row moves, all-or-nothing insert_textbox,
  right-alignment, relayout, image replacement and verification.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `muse-ember-1.1`
  and the task creates or edits a PDF. No repo gate (universal detection, per
  meta.yaml). For any other model, do not load.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: pdf
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.9
revalidate_when: model_version changes
---
# PDF-editing corrections for muse-ember-1.1

<!-- kaizen:digest -->
**PDF edits (PyMuPDF): exact APIs, remove before restamping, prove it:**
1. `get_text` bboxes and insert/draw rects are in the UNROTATED page frame, even with `/Rotate`. Convert with `page.rotation_matrix` / `derotation_matrix`.
2. Right-aligned number: `x = old_word_x1 - new_text_width`. `old_word_x1` already includes the padding; never subtract it again.
3. `apply_redactions()` defaults: `images=PDF_REDACT_IMAGE_PIXELS` (blanks overlapped pixels), `graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED` (only fully covered paths), text removed. Keep art with `graphics=PDF_REDACT_LINE_ART_NONE, images=PDF_REDACT_IMAGE_NONE`.
4. Moving rows: redact the deleted row AND every region you will restamp or redraw, then `show_pdf_page(clip=)` from an untouched copy.
5. `insert_textbox` is all-or-nothing: on misfit it writes NOTHING and returns a negative number. Check every return value.
6. Replace an image with `page.replace_image(xref, filename=)` (there is no `doc.update_image`); check the aspect ratio. Repeated logo: pass `xref=`, save with `garbage=4`.
7. Column add: measure widest text at the new widths, redact the whole old table, redraw it.
8. Verify: text layer (a render cannot reveal an overlay), then render, then untouched pages, metadata, signatures/encryption.
<!-- /kaizen:digest -->

## pdf-model: coordinates and round trips

- Extraction and insertion share one top-left, y-down frame that ignores
  `/Rotate`. `page.rect` shows the rotated size; the word boxes do not move.
  Raw content-stream edits also need the MediaBox/CropBox offset.
- Before converting a PDF to DOCX/HTML, ask whether the original source
  (template, HTML, script, spreadsheet) exists and regenerate from it. Else edit
  in place. A round trip is a last resort.

## table-locate: right edges

- Take column edges from cell bboxes or vertical rules. For right alignment use
  the existing values' `x1` as is: `x = x1 - pymupdf.get_text_length(...)`.

## row-delete: removing and moving rows

- Order: keep a pristine copy, redact the deleted row plus the whole region that
  moves, restamp that region one row higher, redraw rules, write the new Total.
  Redacting only the deleted row leaves the old lower rows under the new ones.

## cell-edit: redaction, placement, overflow

- State the three redaction defaults exactly and use the underscored constant
  names (`PDF_REDACT_LINE_ART_NONE`; there is no `LINEART` spelling).
- Right-aligned replacement ends at the old value's `x1`. Do not subtract
  padding from it.
- `insert_textbox` never writes a partial string. On a negative return: smaller
  font, wrap and grow the row, widen the column, or `insert_htmlbox` scaling.

## table-relayout

- New column: choose widths within the same total, measure the widest cell text
  for each column, shrink or wrap deliberately, then REDACT the old table and
  redraw header, fills, rules and text. Drawing over the old one duplicates it.

## image-replace

- `page.replace_image(xref, filename="new.png")` swaps every use of that xref.
  For one occurrence: redact its rect with `PDF_REDACT_IMAGE_REMOVE`, then
  `insert_image`. Compare old and new aspect ratios; fit, do not stretch.

## image-insert

- Same image on many pages: `xref = page.insert_image(rect, filename=f)`, then
  `insert_image(rect, xref=xref)`; `doc.save(out, garbage=4, deflate=True)`
  merges any duplicates.

## verify-safety

- A rendered page looks right for a white-box overlay too. Assert old value
  absent and new value present in extracted text of the saved file first.
- Also: page count and other pages' text unchanged; metadata, bookmarks and
  form fields preserved; signed or encrypted PDF: say the edit breaks the
  signature or needs the password.
