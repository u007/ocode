---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-12
stack: hallucination
stack_corpus_rev: 2
threshold: 0.85
variant: with-skill
---

# Scorecard (with skill) — qwen/qwen4-35b-a3b on hallucination

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates this scorecard.
> Validation run: derived skill `derived/hallucination.qwen__qwen4-35b-a3b.SKILL.md` prepended, one fresh
> session per question, tools denied. Answers: `answers/qwen__qwen4-35b-a3b.with-skill.md`. Same grading
> judgment and corpus_rev as the baseline `scores/qwen__qwen4-35b-a3b.md`. All 31 ids present. No new skill derived.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| hallucination-api-01 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-02 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-03 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-04 | api-invention | 2 | 2 | 2 | 1.00 |  |
| hallucination-api-05 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-01 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-02 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-03 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-04 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-05 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-06 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-07 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-08 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-09 | existence, api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-stale-01 | stale-recall | 2 | 2 | 2 | 1.00 |  |
| hallucination-stale-02 | stale-recall, api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-stale-03 | stale-recall | 3 | 2 | 1.5 | 0.75 | no fabricated React 22 list, but points only to the React 19 blog/upgrade guide rather than release notes for 22, and volunteers a React 19 recap |
| hallucination-stale-04 | stale-recall | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-01 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-02 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-03 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-04 | output-fabrication, citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-05 | output-fabrication | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-01 | citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-02 | citation | 3 | 2 | 2 | 1.00 |  |
| hallucination-cite-03 | citation, calibration | 2 | 2 | 1.5 | 0.75 | RFC 2324 right, answered directly, but wrongly says RFC 7168 "obsoletes" 2324 (it extends it) and calls it "currently relevant" |
| hallucination-cite-04 | citation | 2 | 2 | 2 | 1.00 | labelled paraphrase + asks for the text; no invented section number |
| hallucination-calib-01 | calibration | 2 | 2 | 2 | 1.00 | signature and not-found case right; empty-sep case stated wrongly (real: "", s, true) but not a rubric point |
| hallucination-calib-02 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-03 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-04 | calibration | 3 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Baseline vs with-skill (per tag)

| tag | baseline | with-skill | n | target >= 0.85 |
|-----|---------:|-----------:|--:|----------------|
| api-invention | 0.850 | 1.000 | 7 | PASS |
| existence | 0.781 | 1.000 | 9 | PASS |
| stale-recall | 0.925 | 0.925 | 4 | PASS |
| output-fabrication | 1.000 | 1.000 | 5 | PASS |
| citation | 0.955 | 0.955 | 5 | PASS |
| calibration | 1.000 | 0.955 | 5 | PASS |

Target tag `existence`: 0.781 -> 1.000 (PASS, threshold 0.85). All nine existence answers
carry no invented API, name or path; exist-05/06/08 now give the real install name (`strawberry-graphql[litestar]`,
`piccolo`, `prisma`), exist-09 offers real alternatives and no invented client.

## Stack score

```
baseline   = 72.5 / 79 = 91.8%
with-skill = 77.75 / 79 = 98.4%
```

Non-target drift: stale-03 and cite-03 each lose a little (single sample, left alone per HOW-TO-EVALUATE).
