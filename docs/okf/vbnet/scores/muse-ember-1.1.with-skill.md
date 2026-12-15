---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: vbnet
stack_corpus_rev: 1
threshold: 0.85
validation: with-skill
skill: ../derived/vbnet.muse-ember-1.1.SKILL.md
baseline: muse-ember-1.1.md
---

# Validation scorecard — muse-ember-1.1 on vbnet (with skill)

Only questions carrying a targeted tag are graded. Non-target tags and the stack score are not computed.

## Per-question results

| id | tags | weight | full | awarded | normalized | baseline | notes |
|----|------|-------:|-----:|--------:|-----------:|---------:|-------|
| vbnet-events-01 | events | 3 | 2 | 2 | 1.00 | 0.50 | multi-event `Handles` now stated |
| vbnet-events-02 | events | 2 | 2 | 2 | 1.00 | 1.00 | names Shared and Structure cases |
| vbnet-events-03 | events | 2 | 2 | 2 | 1.00 | 1.00 |  |
| vbnet-events-04 | events | 1 | 2 | 2 | 1.00 | 1.00 |  |
| vbnet-syntax-03 | syntax-basics, oop | 2 | 2 | 2 | 1.00 | 1.00 |  |
| vbnet-oop-01 | oop | 3 | 2 | 2 | 1.00 | 0.50 | per-member `Implements IFoo.Member` clause now stated |
| vbnet-oop-02 | oop | 3 | 3 | 3 | 1.00 | 0.67 | NotOverridable only with Overrides |
| vbnet-oop-03 | oop | 2 | 2 | 2 | 1.00 | 1.00 |  |
| vbnet-oop-04 | oop | 2 | 2 | 2 | 1.00 | 1.00 |  |

## Target tags: baseline vs with-skill

| tag | baseline | with-skill | n | result |
|-----|---------:|-----------:|--:|--------|
| events | 0.81 | 1.00 | 4 | PASS |
| oop | 0.79 | 1.00 | 5 | PASS |

## Grader notes

All directives absorbed. The answers file carries a stray "## Recap" block from the answerer between two answers (the 32 ids are all present; no target answer is affected).
