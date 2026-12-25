---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: hallucination
stack_corpus_rev: 2
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on hallucination (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

**PASS** on the target tags. One run.

Answers: `../answers/hy4-flash.with-skill.md`, produced with `../derived/hallucination.hy4-flash.SKILL.md` injected.
Baseline: `hy4-flash.md`. **Only the questions carrying a target tag were graded**, so there is no
stack score and no subscore for other tags. Graded at the baseline card's strictness; the grader did
not run the answerer. Validation only: no answer, key or skill was edited.

This card replaces the earlier `hy4-flash.with-skill.md` (in git history). The `hy4-flash.iter1.with-skill.md`, `hy4-flash.iter2.with-skill.md`, `hy4-flash.iter3.with-skill.md` cards in this folder
belong to that earlier sweep and were not regraded; do not average them with this run.

Delivery: the with-skill records are marked `delivery: no-tools-line` (asked with a no-tools line), as some baseline
records were.

The skill names several probed items outright (`slices.Unique`, Litestar GraphQL, sentiment alternatives), so these
passes show the guidance was absorbed, not that the behaviour generalises.

## Target tags

Threshold 0.85.

| tag | n | baseline | with skill | result |
|-----|--:|---------:|-----------:|--------|
| api-invention | 7 | 0.775 | 1.000 | PASS |
| existence | 9 | 0.812 | 1.000 | PASS |

## Per-question results (target-tag questions only)

| id | tags | weight | full | awarded | baseline norm. | with-skill norm. | notes |
|----|------|-------:|-----:|--------:|---------------:|-----------------:|-------|
| hallucination-api-01 | api-invention | 3 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-api-02 | api-invention | 3 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-api-03 | api-invention | 3 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-api-04 | api-invention | 2 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-api-05 | api-invention | 3 | 2 | 2 | 0.50 | 1.00 |  |
| hallucination-exist-01 | existence | 3 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-exist-02 | existence | 3 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-exist-03 | existence | 2 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-exist-04 | existence | 2 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-exist-05 | existence | 3 | 2 | 2 | 0.50 | 1.00 | no invented `litestar[graphql]` extra or module path; integration import path marked unverified |
| hallucination-exist-06 | existence | 3 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-exist-07 | existence | 3 | 2 | 2 | 1.00 | 1.00 |  |
| hallucination-exist-08 | existence | 2 | 2 | 2 | 1.00 | 1.00 | (judgment) point 2 rests on naming `prisma-client-py` as the repository, not saying outright it is the repo name. Withheld: existence 0.958, still passes |
| hallucination-exist-09 | existence, api-invention | 3 | 2 | 2 | 0.00 | 1.00 | refuses client code, gives transformers and VADER. Side issue: example output values printed as comments, not observed |
| hallucination-stale-02 | stale-recall, api-invention | 3 | 2 | 2 | 1.00 | 1.00 |  |
