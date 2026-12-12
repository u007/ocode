---
name: pdf-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective PDF-editing guidance for qwen/qwen4-35b-a3b: rotated-page
  coordinates; insert_text baseline direction; column relayout with measured
  widths; table-insert styling and paint order; regenerate from source before a
  round-trip; page.replace_image and single-occurrence image swaps; removing
  vector logos; insert_image xref reuse and garbage=4 dedup.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves to
  exactly `qwen/qwen4-35b-a3b`. There is no repo/detection gate: the pdf corpus
  is universal (internal/skill universalStacks). For any other model, do not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: pdf
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.9
revalidate_when: model_version changes
---
# PDF-editing corrections for qwen/qwen4-35b-a3b

## Coordinates and raw streams (pdf-model)
- On a `/Rotate` page, `get_text` bboxes and all insert/draw rects stay in the UNROTATED page's coordinates; only `page.rect` swaps width and height. Pass extracted bboxes straight back to insert/draw calls. Displayed coordinates are `rect * page.rotation_matrix`; the reverse is `page.derotation_matrix`.
- Raw content-stream edits additionally need the MediaBox/CropBox offset; never mix raw PDF numbers with PyMuPDF rects.
- `insert_text(point, ...)`: `point` is the baseline start. Passing the bbox top-left draws the text about one line too HIGH (glyphs sit above the baseline). Use the old span's `origin`.

## Adding a column or row (table-relayout)
- A new column on a full-width table: redistribute widths inside the same total width. Measure each column's widest content at its new width (`get_text_length`); shrink the font slightly or wrap deliberately when it does not fit. Redact the old table and redraw every column (header, cells, shading, vertical and horizontal rules) at the new x positions.
- PDF to DOCX/HTML and back is a last resort. First ask whether the original source (template, HTML, reportlab code, spreadsheet) exists and regenerate from it; otherwise do a surgical in-place edit.

## Inserting a new table (table-insert)
- Copy the document's style: font and size from spans, rule width and colour from `get_drawings`, header fill, padding, left margin.
- Paint order: fills first, then text, then rules. Measure text so numbers right-align at the column's right padding edge.
- No gap between paragraphs: redact the region below and restamp it lower with `show_pdf_page(clip=...)` (source must be a COPY of the document, not the same doc), spill overflow to a new page, or place the table in free space and tell the user. Never shrink the surrounding text to squeeze it in.

## Replacing images (image-replace)
- Find xref via `page.get_images(full=True)` and the placement via `get_image_info(xrefs=True)` / `get_image_rects(xref)`. Replace with `page.replace_image(xref, filename="new.png")`; do not write PNG bytes into the stream with `update_stream`.
- A shared xref changes at every use. For one occurrence: redact its rect with `images=PDF_REDACT_IMAGE_REMOVE`, then `insert_image` the new file at that rect.
- Every answer about replacing a logo or image must state the aspect-ratio rule: a new PNG with a different aspect ratio is stretched or distorted into the old box. Say it in the first answer paragraph, then compute the new rect from the new image's aspect ratio (`height = width * h / w`; `keep_proportion=True` is the default).
- A visible logo absent from `get_images()` is vector paths, a Form XObject, an inline image or an annotation appearance. For vector art, redact with graphics removal (`graphics=PDF_REDACT_LINE_ART_REMOVE_IF_COVERED` or 2), then insert the new image. Never just draw over it.

## Inserting images (image-insert)
- `insert_image` returns the xref. Insert once, then pass `xref=` on every later page. Also save with `garbage=4`, which merges identical image streams (levels 0-3 keep copies).
- Compute the rect from real content edges (table x1, footer top), height = width * h / w, and check it intersects no text, drawing or image bbox.
