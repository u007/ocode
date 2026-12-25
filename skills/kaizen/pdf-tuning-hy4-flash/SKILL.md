---
name: pdf-tuning-hy4-flash
description: >
  Corrective PDF-editing guidance for hy4-flash: table cell geometry and span
  colour, redaction defaults, all-or-nothing insert_textbox, table relayout,
  image replacement and reuse, verification and leaving other content alone.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `hy4-flash`
  and the task creates or edits a PDF. No repo gate (universal detection, per
  meta.yaml). For any other model, do not load.
tuned_for: hy4-flash
tuned_version: "4"
stack: pdf
source_scorecard: ../scores/hy4-flash.md
threshold: 0.9
revalidate_when: model_version changes
---
# PDF-editing corrections for hy4-flash

<!-- kaizen:digest -->
**PDF edits (PyMuPDF): exact APIs, remove before restamping, prove it:**
1. Row/cell boxes: `table.rows[i].bbox` / `.cells`. Do not index the flat `table.cells` as row-major.
2. Span colour: `color=pymupdf.sRGB_to_pdf(span["color"])`. `sRGB_to_rgb` gives 0-255 and is rejected.
3. `apply_redactions()` defaults: `images=PDF_REDACT_IMAGE_PIXELS`, `graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED` (NOT `_IF_TOUCHED`), text removed.
4. `insert_textbox` that does not fit writes NOTHING and returns a negative number. Check it.
5. New column: measure the widest text at the new widths, redact the whole old table, redraw it.
6. Image: `page.replace_image(xref, filename=)` takes any pixel size; keep the aspect ratio. Repeats: `xref=`, and `garbage=4` merges identical copies.
7. Verify on the text layer (a render cannot reveal an overlay). Check untouched pages; do not scrub or strip anything unasked.
<!-- /kaizen:digest -->

## table-locate: cell geometry and span style

- Use `table.rows[i].bbox` and `table.rows[i].cells`. `table.cells` is a flat
  list ordered column by column, so `r * col_count + c` picks the wrong cell.
- Span `color` is an sRGB int. Pass `pymupdf.sRGB_to_pdf(c)` (0-1 floats) to
  insert/draw calls. There is no `pymupdf.Color`.

## row-delete: what redaction removes

- Default `graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED` (1) removes only
  vector paths lying wholly inside the rect. Partly covered rules stay whole.
  `REMOVE_IF_TOUCHED` (2) is opt-in.
- `graphics=PDF_REDACT_LINE_ART_NONE` removes no vector art. Do not pass it when
  the row's shading and rules must go.

## cell-edit: colour, redaction, overflow

- Keep grid and fills: `graphics=PDF_REDACT_LINE_ART_NONE,
  images=PDF_REDACT_IMAGE_NONE`.
- Convert the original colour with `sRGB_to_pdf`, never `sRGB_to_rgb`.
- `insert_textbox` is all-or-nothing: no partial or clipped text, and the return
  is the negative height shortfall, not `-1`. On `rc < 0`: smaller font, wrap
  and grow the row, widen the column, or `insert_htmlbox` scaling.

## table-relayout: adding a column

- Keep total width, page size and margins. Choose new column widths, then measure
  the widest string of EVERY column with `get_text_length` against them; shrink
  or wrap deliberately.
- Redact the old table, then redraw header fill, shading, rules and all text at
  the new x positions.

## image-replace

- `page.replace_image(xref, filename=...)` needs no matching dimensions or
  colorspace; it changes every use of the xref. One occurrence: redact its rect,
  then `insert_image`.
- Compare old and new aspect ratios. The default `keep_proportion=True` fits;
  `keep_proportion=False` stretches the logo. Say so if the shapes differ.

## image-insert: repeated images

- `xref = page.insert_image(rect, filename=f)`, then
  `insert_image(rect, xref=xref)` on the other pages.
- Already duplicated: save with `garbage=4`, which merges identical image
  streams even though all are referenced. Levels 0-3 keep the copies.

## verify-safety

- A render looks right for a white-box overlay too. Assert in the saved file's
  extracted text that the old value is gone and the new one present.
- Assert page count and the other pages' text are unchanged. Preserve metadata,
  bookmarks and form fields; warn that editing breaks a signature.
- Do not scrub, strip JavaScript or remove attachments unless asked.
- A raw byte search cannot find text inside compressed streams.
- Check return values: `search_for` returning `[]` and `apply_redactions()` returning
  `False` mean nothing changed. Stop and report; never save and call it done.
