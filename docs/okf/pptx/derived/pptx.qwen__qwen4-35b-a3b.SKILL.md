---
name: pptx-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective pptx-editing guidance for qwen/qwen4-35b-a3b: locate the right
  table and assert one matching row, finish row deletes (frame height), replace
  pictures without leaking or breaking image rels, and verify saves.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves
  to exactly `qwen/qwen4-35b-a3b` AND the repository contains a PowerPoint deck
  (`*.pptx` or `*.ppt` at the root or up to two directories deep, per
  meta.yaml detection). For any other model or a repo without decks, do not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: pptx
source_scorecard: docs/okf/pptx/scores/qwen__qwen4-35b-a3b.md
threshold: 0.9
revalidate_when: model_version changes
---

# pptx editing — corrections for qwen/qwen4-35b-a3b

## Locating tables and rows
- Pick the table by `shape.has_table`, recursing into group shapes; identify it by its header text, never by shape index.
- Find the target row by its stripped first-cell text and assert exactly one match before changing anything.

## Deleting rows
- python-pptx has no delete API: `tbl = table._tbl; tbl.remove(tbl.tr_lst[i])`.
- Always finish the delete: set `graphic_frame.height = sum(row.height for row in table.rows)`, update totals, and re-apply explicit per-cell fills on the rows after the deleted one.
- Hiding a row (white text, tiny height, covering shape) is never a delete; after removal confirm the old text is absent from every slide XML part.

## Replacing pictures
- Never overwrite an image part's blob: parts are SHA1-shared across pictures and slides. Give the target picture a new part: `add_picture` with the old geometry, or repoint the old `a:blip r:embed` to a newly added image part.
- `add_picture` lands on top of the z-order: place the new element with `old_el.addnext(new_el)` first, then remove the old `p:pic`.
- Drop the old image relationship afterwards if unused. `slide.part.drop_rel(rId)` only counts `r:id` attributes, so it never sees `a:blip r:embed` references and always drops an image rel. Check `//@r:embed` and `//@r:link` for the same rId in the part yourself before calling it.

## Verifying saves
- Save to a new file and leave the original untouched; re-open the output and assert exact cell text, totals, frame geometry within the slide, and that other slides are unchanged.
- Search all slide parts for text that should be gone. For a removed image, list the saved zip and hash the `ppt/media/*` entries to prove the old bytes are gone.
