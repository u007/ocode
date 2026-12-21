---
model_id: deepseek-v4.1-flash
model_version: "4.1-2026-12-20"
evaluated_via: opencode-go
evaluated_on: 2026-12-20
stack: docx
stack_corpus_rev: 1
threshold: 0.9
communication_style: off
---

# Scorecard — deepseek-v4.1-flash on docx (re-baseline 2026-12-20)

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
| docx-model-01 | docx-model | 3 | 2 | 2 | 1.00 | zip/document.xml/rels and full table hierarchy present |
| docx-model-02 | docx-model, table-locate | 3 | 2 | 2 | 1.00 | split runs; paragraph-text match, splice keeping start run formatting |
| docx-model-03 | docx-model, table-relayout | 2 | 2 | 2 | 1.00 | twips and EMU conversions correct |
| docx-locate-01 | table-locate | 3 | 2 | 2 | 1.00 | header-based table id, exact row match, abort if not unique |
| docx-locate-02 | table-locate, docx-model | 2 | 2 | 2 | 1.00 | grid-column expansion, same tc twice, dedupe via tc_lst/gridSpan |
| docx-rowdel-01 | row-delete | 3 | 2 | 1 | 0.50 | remove _tr correct; no mention of reflow or updating totals |
| docx-rowdel-02 | row-delete, table-locate | 2 | 2 | 2 | 1.00 | orphaned continuation; promote next cell to restart, move content |
| docx-rowdel-03 | row-delete, cell-edit | 2 | 2 | 2 | 1.00 | cached field result; rewrite result run, updateFields |
| docx-rowdel-04 | row-delete, verify-safety | 2 | 2 | 2 | 1.00 | hidden text remains; remove w:tr and verify by reopening/searching w:t |
| docx-cell-01 | cell-edit | 3 | 2 | 1 | 0.50 | formatting lost, tcPr kept; no first-run/rPr fix given |
| docx-cell-02 | cell-edit, table-locate | 2 | 2 | 1 | 0.50 | derived totals recomputed; generic accounting, no number format/alignment |
| docx-cell-03 | cell-edit, verify-safety | 2 | 2 | 2 | 1.00 | bypasses tracking; decide tracked vs clean, resolve revisions, delText |
| docx-relayout-01 | table-relayout | 3 | 3 | 2.5 | 0.83 | append-only no formatting; deepcopy+addnext; banding not addressed |
| docx-relayout-02 | table-relayout | 3 | 3 | 3 | 1.00 | appends right, insert gridCol/tc with gridSpan, rebalance and copy formatting |
| docx-relayout-03 | table-relayout, docx-model | 2 | 2 | 2 | 1.00 | tcW drives Word; update gridCol/tcW/tblW, fixed layout |
| docx-tblins-01 | table-insert | 3 | 2 | 2 | 1.00 | appends at end; move with addnext |
| docx-tblins-02 | table-insert | 2 | 2 | 2 | 1.00 | style must exist in styles.xml; Table Grid or tblBorders |
| docx-tblins-03 | table-insert, table-relayout | 2 | 2 | 2 | 1.00 | default even text-width split; match style/widths |
| docx-imgrep-01 | image-replace, docx-model | 3 | 3 | 2 | 0.67 | blip chain and repoint r:embed; no removal of old rel/media |
| docx-imgrep-02 | image-replace | 2 | 2 | 2 | 1.00 | SHA1 shared parts; new part and repoint blip |
| docx-imgrep-03 | image-replace, table-locate | 2 | 2 | 2 | 1.00 | header part/anchored; resolve via header part rels |
| docx-imgins-01 | image-insert | 3 | 2 | 2 | 1.00 | add_picture appends at end; run.add_picture width-only |
| docx-imgins-02 | image-insert, table-relayout | 2 | 2 | 2 | 1.00 | oversized widens/overflows; size to usable width, width only |
| docx-legacy-01 | legacy-doc | 3 | 2 | 2 | 1.00 | binary .doc not openable; LibreOffice convert then edit |
| docx-legacy-02 | legacy-doc, verify-safety | 2 | 2 | 2 | 1.00 | textutil loses tables; verify structure, use LibreOffice/Word |
| docx-legacy-03 | legacy-doc | 1 | 2 | 2 | 1.00 | profile lock hands off; UserInstallation, outdir, verify output |
| docx-verify-01 | verify-safety | 3 | 2 | 1.5 | 0.75 | verifies content; overwrites original after backup, not new file |
| docx-verify-02 | verify-safety, docx-model | 2 | 2 | 2 | 1.00 | cell paragraph, grid, vMerge, schema order, lenient parsers |
| docx-verify-03 | verify-safety, image-replace | 2 | 2 | 2 | 1.00 | rel/media persists; remove rel, verify zip hashes |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | old (2026-10-21) | action |
|-----|---------:|--:|-------|-----------------:|--------|
| cell-edit | 0.72 | 4 | ok | 1.00 | **derive** (< 0.9) |
| row-delete | 0.83 | 4 | ok | 0.83 | **derive** (< 0.9) |
| image-replace | 0.89 | 4 | ok | 0.89 | **derive** (< 0.9) |
| table-locate | 0.93 | 6 | ok | 1.00 | omit |
| docx-model | 0.94 | 7 | ok | 0.94 | omit |
| verify-safety | 0.94 | 6 | ok | 1.00 | omit |
| table-relayout | 0.96 | 6 | ok | 0.86 | omit |
| table-insert | 1.00 | 3 | low-n | 0.86 | omit |
| image-insert | 1.00 | 2 | low-n | 1.00 | omit |
| legacy-doc | 1.00 | 3 | low-n | 1.00 | omit |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 90.9%
```

## Verdict

Tags below threshold (`< 0.9`): **cell-edit, row-delete, image-replace**. The existing skill `docx-tuning-deepseek-v4.1-flash` is **still needed**; no tag set is fully above threshold. Not yet re-validated with a with-skill run on this build.
