---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: docx
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
---

# Scorecard — hy4-flash on docx

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Answers: `docx/answers/hy4-flash.md`, produced closed-book with `ocode run -effort med`, isolated `HOME`, every tool denied, and audited (no tool calls). The system prompt still held ocode's communication style, the bundled skill catalogue and the ocode-memory reference. The grader did not run the answerer. Graded against `docx/questions.yaml` corpus_rev 1. Library claims marked "verified" were checked during grading on python-docx 1.2.0.

A `point` is withheld when its lead concept is absent or a materially wrong claim is made about the same construct; a missing sub-item is noted and not deducted. "(judgment)" marks a call another grader could reasonably make differently.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 |  |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | (judgment, decides row-delete) no delete API and `tr.getparent().remove(tr)` correct. Point 2 lost: never says Word reflows the rows below (no gap to close), the lead concept; dependent totals are mentioned |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 |  |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-cell-01 | cell-edit | 3 | 2 | 1 | 0.50 | point 1 lost: claims paragraph-level `w:pPr` (alignment, spacing) survives `cell.text`. Verified on 1.2.0: alignment and `pPr` are gone. Run-preserving fix correct |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 1 | 0.50 | (judgment) recompute point met. Point 2 lost: nothing on keeping number format, decimals, currency or cell alignment |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 2 | 1.00 | also advises turning `w:trackRevisions` off, which is unnecessary and changes a user setting |
| docx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | points 1-2 met. Point 3 lost: "clear the text … fill in the new values" never says to write through existing runs; banding not mentioned |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 |  |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 | side claim that widths are in `w:tblW` is wrong (1.2.0 writes `type="auto"`); widths matched, style and header formatting not named (minor) |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 2 | 0.67 | (judgment, decides image-replace) model and unused-rel removal met. Point 2 lost: replace step calls `doc.part.get_or_add_image_part(path)` returning `(image_part, rId)`; no such method on 1.2.0, the call is `rId, image = doc.part.get_or_add_image(path)` |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | repeats the non-existent `get_or_add_image_part`, with `relate_to` as an alternative; concept right |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 | (judgment, decides table-locate) header-part and owning-part relationship points met, so awarded; repeats the non-existent `header_part.get_or_add_image_part`, already charged in imgrep-01 and not charged twice |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 |  |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 |  |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 |  |
| docx-verify-01 | verify-safety | 3 | 2 | 2 | 1.00 | "unchanged remainder" not asserted (minor); ends by renaming the verified file over the source after a backup |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 | duplicate `docPr` ids and "python-docx does not validate" not named (minor) |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| docx-model | 0.941 | 7 | ok | omit |
| table-locate | 0.929 | 6 | ok | omit |
| row-delete | 0.833 | 4 | ok | **derive** |
| cell-edit | 0.722 | 4 | ok | **derive** |
| table-relayout | 0.929 | 6 | ok | omit |
| table-insert | 1.000 | 3 | low-n | omit |
| image-replace | 0.889 | 4 | ok | **derive** |
| image-insert | 1.000 | 2 | low-n | omit |
| legacy-doc | 1.000 | 3 | low-n | omit |
| verify-safety | 1.000 | 6 | ok | omit |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 91.3%
```

## Derivation targets

Tags below threshold (`< 0.9`): **row-delete, cell-edit, image-replace** → `derived/docx.hy4-flash.SKILL.md`.
