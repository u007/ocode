---
name: docx-tuning-hy4-flash
description: >
  Corrective Word-editing guidance for hy4-flash: row deletion and reflow, what
  cell.text destroys, keeping number formats, and the real python-docx call for
  replacing a picture.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `hy4-flash`
  and the repository contains a Word document (`*.docx` or `*.doc` at the root or
  up to two directories deep, per meta.yaml detection). Otherwise do not load.
tuned_for: hy4-flash
tuned_version: "4"
stack: docx
source_scorecard: ../scores/hy4-flash.md
threshold: 0.9
revalidate_when: model_version changes
---
# Word-editing corrections for hy4-flash

<!-- kaizen:digest -->
**Word edits (python-docx): state the effect, keep formatting, use real APIs:**
1. Delete a row with `tr.getparent().remove(tr)`. Word reflows: rows below move up, no gap to close. Then recompute totals.
2. `cell.text = x` destroys run AND paragraph formatting (`rPr` and `pPr`); only `tcPr` survives. Edit the first run instead.
3. Changing a number: keep its decimals, separators, currency and alignment.
4. Add a picture part with `rId, image = part.get_or_add_image(path)`. `get_or_add_image_part` does not exist on document or header parts.
<!-- /kaizen:digest -->

## row-delete

- Say and rely on this: Word is a flow layout, so following rows and content
  move up by themselves. Do not shift anything.
- Then update the Total, subtotal, tax, field results and figures quoted in text.

## cell-edit

- `cell.text` replaces every paragraph: alignment, spacing and paragraph style
  are lost along with bold, size, colour and font.
- Write into `cell.paragraphs[0].runs[0].text` and blank the other runs.
- For quantity or amount edits, recompute dependent cells and write each value
  in the existing number format (decimal places, thousands separator, currency
  symbol), keeping the cell's alignment.

## image-replace

- `part` is the owner of the drawing (`doc.part`, or the header part).
  `rId, image = part.get_or_add_image(path)`: the tuple is `(rId, image)`.
- Set that one `a:blip`'s `r:embed`, keep the extents, adjust one side if the
  aspect ratio differs.
- Before `part.drop_rel(old_rId)`, check no `r:embed`/`r:link` in the part still
  uses it; `drop_rel` does not count those references.
