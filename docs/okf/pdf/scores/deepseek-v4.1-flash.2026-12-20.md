---
model_id: deepseek-v4.1-flash
model_version: "4.1-2026-12-20"
evaluated_via: opencode-go
evaluated_on: 2026-12-20
stack: pdf
stack_corpus_rev: 1
threshold: 0.9
communication_style: off
---

# Scorecard — deepseek-v4.1-flash on pdf (re-baseline 2026-12-20)

> Valid ONLY for `deepseek-v4.1-flash` @ `4.1-2026-12-20`. This is a **no-skill re-baseline** run to decide whether the existing
> `*-tuning-deepseek-v4.1-flash` skill is still needed. It does NOT replace `deepseek-v4.1-flash.md` (2026-10-21); both are kept.

> **Communication style: off.** Off, to match the 2026-10-21 baseline, which predates the style feature (2026-10-30).

## Provenance

- One fresh headless `ocode run -m opencode-go/deepseek-v4.1-flash -effort med` session per question (binary built from HEAD on 2026-12-20), closed-book instruction + the one question, plain-text reply.
- Fake HOME: only opencode-go auth, no CLAUDE.md/AGENTS.md/memory, advisor off, every builtin tool denied, all `*-tuning-deepseek-v4*-flash` skills disabled. Probe confirmed no Model-Specific Directives and no tuning skill in the prompt.
- Random cwd named `work`; stdin `/dev/null`. Audit: every session sqlite has 1 user + 1 assistant message and zero tool calls.
- Grader: a separate subagent session, open-book against `questions.yaml`, never shown the earlier scorecards. Different grader from 2026-10-21, so expect about ±0.05 noise on small tags.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| pdf-model-01 | pdf-model | 3 | 2 | 2 | 1.00 | no structure, positioned ops; remove and shift content, no reflow |
| pdf-model-02 | pdf-model, verify-safety | 3 | 2 | 2 | 1.00 | text remains extractable; true redaction or content removal |
| pdf-model-03 | pdf-model | 2 | 2 | 2 | 1.00 | split/encoded text, compression, width shift all covered |
| pdf-model-04 | pdf-model | 2 | 2 | 2 | 1.00 | origin flip, CropBox and rotation matrices covered |
| pdf-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | find_tables geometry, strategies, words fallback |
| pdf-locate-02 | table-locate | 2 | 2 | 2 | 1.00 | phrase-only rect; row bbox via find_tables; uniqueness |
| pdf-locate-03 | table-locate, cell-edit | 2 | 2 | 2 | 1.00 | dict spans font/size/color/flags; origin baseline |
| pdf-locate-04 | table-locate, table-relayout | 2 | 2 | 2 | 1.00 | edges from rules/cells; right edge minus width |
| pdf-rowdel-01 | row-delete | 3 | 3 | 3 | 1.00 | redact, shift rows via clip/redraw, recompute total |
| pdf-rowdel-02 | row-delete, cell-edit | 3 | 2 | 0.5 | 0.25 | states wrong graphics default (NONE); only image pixels right |
| pdf-rowdel-03 | row-delete | 2 | 2 | 2 | 1.00 | snapshot, redact, show_pdf_page clip shifted |
| pdf-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | recompute totals; renumbering and layout consequences |
| pdf-cell-01 | cell-edit | 3 | 3 | 3 | 1.00 | tight redact preserving graphics, right-align, match style |
| pdf-cell-02 | cell-edit | 2 | 2 | 2 | 1.00 | overlap rule, inset rect, verify neighbours |
| pdf-cell-03 | cell-edit, table-relayout | 2 | 2 | 1 | 0.50 | options good; wrong return sign, claims partial lines written |
| pdf-cell-04 | cell-edit | 2 | 2 | 2 | 1.00 | baseline origin; top-left draws too high |
| pdf-relayout-01 | table-relayout | 3 | 3 | 3 | 1.00 | shift total/below, extend rules, page overflow |
| pdf-relayout-02 | table-relayout | 3 | 3 | 1 | 0.33 | redistribute widths in same total; generic, no PDF redraw |
| pdf-relayout-03 | table-relayout, pdf-model | 2 | 2 | 2 | 1.00 | fidelity loss; prefer regenerating from source |
| pdf-relayout-04 | table-relayout, table-insert | 2 | 2 | 1 | 0.50 | intersection and margins; generic, no drawings/images bboxes |
| pdf-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 | draw directly and reportlab/stamp, text real |
| pdf-tblins-02 | table-insert | 2 | 2 | 1 | 0.50 | reuse fonts/colours/margins; no paint order |
| pdf-tblins-03 | table-insert, table-relayout | 2 | 2 | 0 | 0.00 | word-processor answer, not PDF no-reflow handling |
| pdf-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | replace_image, shared xref catch, aspect stretch |
| pdf-imgrep-02 | image-replace, verify-safety | 2 | 2 | 2 | 1.00 | old image remains; replace/remove; no explicit verify |
| pdf-imgrep-03 | image-replace | 2 | 2 | 2 | 1.00 | form/inline/annot/vector causes; redact then insert |
| pdf-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 | aspect ratio rect, insert_image, collision check |
| pdf-imgins-02 | image-insert | 2 | 2 | 1 | 0.50 | xref reuse vaguely; no garbage dedup |
| pdf-imgins-03 | image-insert, pdf-model | 2 | 2 | 2 | 1.00 | overlay flag and coordinate/rect causes |
| pdf-fonts-01 | fonts | 3 | 2 | 2 | 1.00 | subset glyph lack; full font and verify |
| pdf-fonts-02 | fonts | 2 | 2 | 2 | 1.00 | helv/hebo; Latin-only, embed TTF |
| pdf-fonts-03 | fonts, cell-edit | 2 | 2 | 0 | 0.00 | answers for Word/Excel, not PDF span flags |
| pdf-verify-01 | verify-safety | 3 | 3 | 2 | 0.67 | re-extract and render covered; no overlay-limit statement |
| pdf-verify-02 | verify-safety | 3 | 2 | 2 | 1.00 | incremental keeps old revision; full save with garbage |
| pdf-verify-03 | verify-safety | 2 | 2 | 2 | 1.00 | new file, original kept, signature/pages checks |
| pdf-verify-04 | verify-safety, pdf-model | 2 | 2 | 2 | 1.00 | silent failures generic; read back and fail loudly |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | old (2026-10-21) | action |
|-----|---------:|--:|-------|-----------------:|--------|
| table-insert | 0.56 | 4 | ok | 0.89 | **derive** (< 0.9) |
| table-relayout | 0.62 | 7 | ok | 0.94 | **derive** (< 0.9) |
| cell-edit | 0.67 | 7 | ok | 0.86 | **derive** (< 0.9) |
| fonts | 0.71 | 3 | low-n | 1.00 | **derive** (< 0.9) |
| row-delete | 0.78 | 4 | ok | 0.58 | **derive** (< 0.9) |
| image-insert | 0.86 | 3 | low-n | 0.79 | **derive** (< 0.9) |
| verify-safety | 0.94 | 7 | ok | 0.94 | omit |
| pdf-model | 1.00 | 7 | ok | 0.94 | omit |
| table-locate | 1.00 | 4 | ok | 1.00 | omit |
| image-replace | 1.00 | 3 | low-n | 1.00 | omit |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 84.6%
```

## Verdict

Tags below threshold (`< 0.9`): **table-insert, table-relayout, cell-edit, fonts, row-delete, image-insert**. The existing skill `pdf-tuning-deepseek-v4.1-flash` is **still needed**; no tag set is fully above threshold. Not yet re-validated with a with-skill run on this build.
