---
name: pptx-tuning-muse-ember-1.1
description: >
  Corrective PowerPoint-editing guidance for muse-ember-1.1: grid model of
  merges, slide size, table placeholders, locating tables by header, finishing a
  row delete, and dropping a replaced image's relationship.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `muse-ember-1.1`
  and the repository contains a PowerPoint deck (`*.pptx` or `*.ppt` at the root
  or up to two directories deep, per meta.yaml detection). Otherwise do not load.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: pptx
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.9
revalidate_when: model_version changes
---
# PowerPoint-editing corrections for muse-ember-1.1

<!-- kaizen:digest -->
**PowerPoint edits (python-pptx): find by content, finish the edit:**
1. One `a:tc` per `a:gridCol` in every row, merges included: cell index always equals grid column. Origin has `gridSpan`/`rowSpan`; covered cells carry `hMerge`/`vMerge` as attributes of `a:tc` itself (not `tcPr`).
2. Read `prs.slide_width/height`; the python-pptx default deck is 4:3 (10 x 7.5 in), not 16:9.
3. Only `TablePlaceholder` has `insert_table`. A content placeholder does not: `add_table()` at its bbox, then remove it.
4. Choose the table by HEADER text (recurse into groups), match the row on exact stripped cell text, assert exactly one hit.
5. Row delete: remove the `a:tr`, set frame height to the sum of row heights, update totals. Explicit per-cell banding: re-apply fills to every following row.
6. After replacing a picture, drop the old image rel if nothing else uses it. `drop_rel` counts only `r:id` references, so check `//@r:embed | //@r:link` yourself first.
<!-- /kaizen:digest -->

## pptx-model

- Merges never shorten a row or shift indices; `table.cell(r, c)` is grid
  position. Inserting or deleting through a merge: fix the origin's span and the
  covered cells together.
- `TablePlaceholder.insert_table(rows, cols)` is a matter of placeholder type,
  not library version; the body/content placeholder is a `SlidePlaceholder`.

## table-locate

- `has_table` alone picks any table. Compare the first row to the expected
  header, then collect every row whose key cell `.text.strip()` equals the item.
  No substring match. Zero or several hits: stop and ask.

## row-delete

- After `tbl.remove(tr)`: `graphic_frame.height = sum(r.height for r in
  table.rows)`, recompute Total.

## cell-edit: shading after a change

- Table-style banding (`bandRow="1"`) re-alternates by itself. Explicit
  `a:tcPr/a:solidFill` does not: reassign fills for the rows after the deleted
  one, or clear them and switch on style banding.

## image-replace

- Add or repoint, restore z-order, remove the old `p:pic`, then check the old
  rId with xpath and `slide.part.drop_rel(rId)` only when unused. `drop_rel`
  does reference-count, but sees no `r:embed`, so it always drops image rels.
