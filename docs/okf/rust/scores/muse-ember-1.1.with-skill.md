---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: rust
stack_corpus_rev: 1
threshold: 0.85
validation: with-skill
skill: ../derived/rust.muse-ember-1.1.SKILL.md
baseline: muse-ember-1.1.md
---

# Validation scorecard — muse-ember-1.1 on rust (with skill)

Only questions carrying a targeted tag are graded. Non-target tags and the stack score are not computed.

## Per-question results

| id | tags | weight | full | awarded | normalized | baseline | notes |
|----|------|-------:|-----:|--------:|-----------:|---------:|-------|
| rust-async-01 | async | 3 | 3 | 3 | 1.00 | 0.67 | states std ships no executor |
| rust-async-02 | async | 2 | 2 | 2 | 1.00 | 1.00 | held-across-`.await` reasoning, judged as in baseline |
| rust-async-03 | async | 2 | 2 | 2 | 1.00 | 0.50 | cooperative scheduling / yields only at `.await` |

## Target tags: baseline vs with-skill

| tag | baseline | with-skill | n | result |
|-----|---------:|-----------:|--:|--------|
| async | 0.71 | 1.00 | 3 (low-n) | PASS |

## Grader notes

Both directives absorbed. `async` has n=3, so it stays low-n.
