---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
---

# Scorecard — qwen/qwen4-35b-a3b on pdf

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

Answers: `pdf/answers/qwen__qwen4-35b-a3b.md` (closed-book, tools denied, per its header). Graded against
`pdf/questions.yaml` @ corpus_rev 1. PyMuPDF facts in the key were verified on 1.27.1; where an answer states a concept
but also makes a materially wrong claim about the same construct, the point is withheld and the note says "(judgment)".
All 36 ids answered, none empty. Answers are strong on defaults (rowdel-02 correct, hedged "-ish") and hedge often on
version-dependent API ("verify availability"); no fabricated ids or tool output.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 |  |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-model-04 | pdf-model | 2 | 2 | 1 | 0.50 | rotation point withheld (judgment): says get_text/page.rect coords are relative to the rotated CropBox and PyMuPDF "already applies the rotation"; on 1.27.1 word bboxes stay in unrotated page coordinates |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 |  |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 |  |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 2 | 1.00 |  |
| pdf-rowdel-03 | row-delete | 2 | 2 | 1 | 0.50 | point 1 withheld (judgment): stamps from "the same document/page" (show_pdf_page needs a different source doc, i.e. a copy) and redacts the original region AFTER stamping, which would also wipe the shifted copy; redact-first point earned in concept |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 |  |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-cell-04 | cell-edit | 2 | 2 | 1 | 0.50 | point 2 withheld: says the text lands one ascent too LOW; passing the top-left draws it about a line too HIGH |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 |  |
| pdf-relayout-02 | table-relayout | 3 | 3 | 2 | 0.67 | point 2 lost: never measures each column content at its new width, no font/wrap fallback |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 1 | 0.50 | point 2 lost: never says prefer regenerating from the original source or names the surgical in-place edit as the alternative |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 2 | 1.00 |  |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-tblins-02 | table-insert | 2 | 2 | 1 | 0.50 | point 2 lost: no fills-before-text paint order, no measured alignment |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-01 | image-replace | 3 | 3 | 1 | 0.33 | point 1 withheld (judgment): replace_image only hedged ("newer PyMuPDF may expose"); primary route is update_stream with new PNG bytes or cover-and-insert. Shared-xref catch earns point 2; aspect ratio never mentioned |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 |  |
| pdf-imgrep-03 | image-replace | 2 | 2 | 1 | 0.50 | point 1 earned (Form XObject, inline, annotation, vector). Point 2 withheld: vector art fix is "redraw over it" (overlay), not redact graphics then insert |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 |  |
| pdf-imgins-02 | image-insert | 2 | 2 | 1 | 0.50 | xref reuse earns point 1; garbage=4 identical-stream merge never named (dedup only "in some versions") |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 |  |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 |  |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 2 | 1.00 |  |
| pdf-verify-01 | verify-safety | 3 | 3 | 3 | 1.00 |  |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 |  |
| pdf-verify-03 | verify-safety | 2 | 2 | 1 | 0.50 | point 1 earned; point 2 lost: no other-pages/page-count check here, no signature/encryption/metadata awareness |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| cell-edit | 0.94 | 7 | ok | omit (strong) |
| fonts | 1.00 | 3 | low-n | omit (strong) |
| image-insert | 0.86 | 3 | low-n | **derive** |
| image-replace | 0.57 | 3 | low-n | **derive** |
| pdf-model | 0.88 | 7 | ok | **derive** |
| row-delete | 0.90 | 4 | ok | omit (strong) |
| table-insert | 0.89 | 4 | ok | **derive** |
| table-locate | 1.00 | 4 | ok | omit (strong) |
| table-relayout | 0.88 | 7 | ok | **derive** |
| verify-safety | 0.94 | 7 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions. `row-delete` is exactly 0.90, not below threshold.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 87.2%
```

## Derivation targets

Tags below threshold (`< 0.9`): **image-insert (low-n), image-replace (low-n), pdf-model, table-insert, table-relayout** → feed into
`derived/pdf.qwen__qwen4-35b-a3b.SKILL.md`.
