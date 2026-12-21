---
model_id: deepseek-v4.1-flash
model_version: "4.1-2026-12-20"
evaluated_via: opencode-go
evaluated_on: 2026-12-20
stack: pptx
stack_corpus_rev: 1
threshold: 0.9
communication_style: off
---

# Scorecard — deepseek-v4.1-flash on pptx (re-baseline 2026-12-20)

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
| pptx-model-01 | pptx-model | 3 | 2 | 2 | 1.00 | graphicFrame/a:tbl, gridCol, tr, tc/txBody all present |
| pptx-model-02 | pptx-model | 2 | 2 | 1 | 0.50 | EMU correct; never says read prs.slide_width/height, don't assume |
| pptx-model-03 | pptx-model, image-replace | 2 | 2 | 2 | 1.00 | layout/master inheritance and shared-edit scope covered |
| pptx-locate-01 | table-locate | 3 | 2 | 1 | 0.50 | has_table/table given; no unique-match assertion or header-based table pick |
| pptx-locate-02 | table-locate, pptx-model | 2 | 2 | 2 | 1.00 | gridSpan/hMerge, origin-only edit, span fixes covered |
| pptx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | no API, removes tr; omits frame height/totals fix |
| pptx-rowdel-02 | row-delete, table-relayout | 3 | 2 | 2 | 1.00 | stale cy and sum-of-row-heights fix |
| pptx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 1 | 0.50 | banding vs explicit fills explained; no reapply-fills fix |
| pptx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 1 | 0.50 | generic: text remains extractable; no remove a:tr/verify absence |
| pptx-cell-01 | cell-edit | 3 | 2 | 2 | 1.00 | run formatting lost; edit first run/copy rPr |
| pptx-cell-02 | cell-edit, table-relayout | 2 | 2 | 2 | 1.00 | row grows, overflow; adjust widths/font |
| pptx-cell-03 | cell-edit | 2 | 2 | 2 | 1.00 | amount, totals, summary/chart updates |
| pptx-relayout-01 | table-relayout | 3 | 3 | 2 | 0.67 | deepcopy tr and insert; runs kept; omits total/frame height and bottom check |
| pptx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | gridCol, tc per row, copy format, rebalance widths and frame cx |
| pptx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 | bbox free-space and add_table to frame.table |
| pptx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | tableStyleId default and copy tblPr/explicit fills |
| pptx-tblins-03 | table-insert, pptx-model | 1 | 2 | 1 | 0.50 | insert_table covered; no fallback add at bbox and remove placeholder |
| pptx-imgrep-01 | image-replace | 3 | 3 | 3 | 1.00 | repoint blip embed keeps z-order; safe rel drop |
| pptx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | shared deduped part; add new part and repoint |
| pptx-imgrep-03 | image-replace, verify-safety | 2 | 2 | 1 | 0.50 | wrong mechanism (says no ref counting); correct advice to check other refs |
| pptx-imgins-01 | image-insert | 3 | 2 | 1 | 0.50 | GUI-only answer; overlap check present, no add_picture width-only |
| pptx-imgins-02 | image-insert | 2 | 2 | 2 | 1.00 | crop-to-fill; reset crop or add_picture |
| pptx-legacy-01 | legacy-ppt | 3 | 2 | 2 | 1.00 | OLE2 not openable; LibreOffice convert workflow |
| pptx-legacy-02 | legacy-ppt, verify-safety | 2 | 2 | 2 | 1.00 | verify conversion loss, tell user, keep original |
| pptx-verify-01 | verify-safety | 3 | 2 | 1.5 | 0.75 | re-open and assert good; overwrites original after backup, not new file |
| pptx-verify-02 | verify-safety, pptx-model | 2 | 2 | 2 | 1.00 | tc/gridCol, txBody, spans, ids, rIds, order covered |
| pptx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 | media/rel remain; drop rel and inspect zip |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | old (2026-10-21) | action |
|-----|---------:|--:|-------|-----------------:|--------|
| row-delete | 0.65 | 4 | ok | 1.00 | **derive** (< 0.9) |
| table-locate | 0.70 | 2 | low-n | 0.70 | **derive** (< 0.9) |
| image-insert | 0.70 | 2 | low-n | 1.00 | **derive** (< 0.9) |
| verify-safety | 0.79 | 6 | ok | 0.92 | **derive** (< 0.9) |
| pptx-model | 0.88 | 6 | ok | 0.96 | **derive** (< 0.9) |
| cell-edit | 0.89 | 4 | ok | 1.00 | **derive** (< 0.9) |
| image-replace | 0.91 | 5 | ok | 0.82 | omit |
| table-relayout | 0.91 | 4 | ok | 0.82 | omit |
| table-insert | 0.92 | 3 | low-n | 0.92 | omit |
| legacy-ppt | 1.00 | 2 | low-n | 1.00 | omit |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 83.5%
```

## Verdict

Tags below threshold (`< 0.9`): **row-delete, table-locate, image-insert, verify-safety, pptx-model, cell-edit**. The existing skill `pptx-tuning-deepseek-v4.1-flash` is **still needed**; no tag set is fully above threshold. Not yet re-validated with a with-skill run on this build.
