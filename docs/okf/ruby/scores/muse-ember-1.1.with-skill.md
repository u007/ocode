---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: ruby
stack_corpus_rev: 1
threshold: 0.85
validation: with-skill
skill: ../derived/ruby.muse-ember-1.1.SKILL.md
baseline: muse-ember-1.1.md
---

# Validation scorecard — muse-ember-1.1 on ruby (with skill)

Only questions carrying a targeted tag are graded. Non-target tags and the stack score are not computed.

## Per-question results

| id | tags | weight | full | awarded | normalized | baseline | notes |
|----|------|-------:|-----:|--------:|-----------:|---------:|-------|
| ruby-objects-methodmissing-01 | objects-methods | 3 | 2 | 2 | 1.00 | 0.50 | `super` fallthrough and `respond_to_missing?` |
| ruby-objects-send-02 | objects-methods | 2 | 2 | 2 | 1.00 | 1.00 |  |
| ruby-objects-attr-03 | objects-methods | 2 | 2 | 2 | 1.00 | 1.00 |  |
| ruby-objects-visibility-04 | objects-methods | 1 | 2 | 2 | 1.00 | 1.00 | "public is default" not stated; credited as in baseline |

## Target tags: baseline vs with-skill

| tag | baseline | with-skill | n | result |
|-----|---------:|-----------:|--:|--------|
| objects-methods | 0.81 | 1.00 | 4 | PASS |

## Grader notes

The directive is absorbed.
