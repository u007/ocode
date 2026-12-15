---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: csharp
stack_corpus_rev: 1
threshold: 0.85
validation: with-skill
skill: ../derived/csharp.muse-ember-1.1.SKILL.md
baseline: muse-ember-1.1.md
---

# Validation scorecard — muse-ember-1.1 on csharp (with skill)

Only questions carrying a targeted tag are graded. Non-target tags and the stack score are not computed.

## Per-question results

| id | tags | weight | full | awarded | normalized | baseline | notes |
|----|------|-------:|-----:|--------:|-----------:|---------:|-------|
| csharp-null-01 | types-nullability | 3 | 3 | 3 | 1.00 | 0.67 | now states `!!` never shipped (directive 3 absorbed) |
| csharp-null-02 | types-nullability | 3 | 3 | 2 | 0.67 | 1.00 | omits the default-value point (value type = zeroed instance, reference = null); baseline had it. Not a skill directive |
| csharp-null-03 | types-nullability | 3 | 3 | 3 | 1.00 | 0.67 | record class positional members init-only, record struct mutable unless readonly (directives 1 and 2 absorbed) |
| csharp-null-04 | types-nullability | 2 | 2 | 2 | 1.00 | 1.00 |  |

## Target tags: baseline vs with-skill

| tag | baseline | with-skill | n | result |
|-----|---------:|-----------:|--:|--------|
| types-nullability | 0.82 | 0.91 | 4 | PASS |

## Grader notes

All three directives of the skill are applied. The only dropped point (null-02 defaults) is a resampling omission unrelated to the skill. The crucial baseline miss (record-class mutability) is fixed independently of the marginal `!!` call.
