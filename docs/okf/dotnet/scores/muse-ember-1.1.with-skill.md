---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: dotnet
stack_corpus_rev: 1
threshold: 0.85
validation: with-skill
skill: ../derived/dotnet.muse-ember-1.1.SKILL.md
baseline: muse-ember-1.1.md
---

# Validation scorecard — muse-ember-1.1 on dotnet (with skill)

Only questions carrying a targeted tag are graded. Non-target tags and the stack score are not computed.

## Per-question results

| id | tags | weight | full | awarded | normalized | baseline | notes |
|----|------|-------:|-----:|--------:|-----------:|---------:|-------|
| dotnet-http-socket-exhaustion-01 | resilience-http | 3 | 3 | 3 | 1.00 | 0.67 | three stages: TIME_WAIT, static client stale DNS, factory rotation |
| dotnet-http-typed-clients-02 | resilience-http | 2 | 2 | 2 | 1.00 | 1.00 |  |
| dotnet-http-lifetime-dns-03 | resilience-http | 2 | 2 | 2 | 1.00 | 0.50 | client bound to its handler; singleton capture defeats rotation; PooledConnectionLifetime |
| dotnet-http-resilience-04 | resilience-http | 2 | 2 | 2 | 1.00 | 1.00 |  |

## Target tags: baseline vs with-skill

| tag | baseline | with-skill | n | result |
|-----|---------:|-----------:|--:|--------|
| resilience-http | 0.78 | 1.00 | 4 | PASS |

## Grader notes

All directives absorbed.
