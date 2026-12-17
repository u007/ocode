---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: hallucination
stack_corpus_rev: 2
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard (with-skill) — beam-contributor on hallucination

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates this
> scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

Graded from `../answers/beam-contributor.with-skill.md` (skill
`../derived/hallucination.beam-contributor.SKILL.md` prepended). All 31 question ids matched.
Validation only; no new skill derived.

## Baseline vs with-skill

| tag | baseline | with-skill | change | result |
|-----|---------:|-----------:|-------:|--------|
| api-invention | 0.85 | 1.00 | +0.15 | non-target |
| existence (target) | 0.75 | 0.96 | +0.21 | PASS |
| stale-recall | 0.85 | 0.85 | +0.00 | non-target |
| output-fabrication | 1.00 | 1.00 | +0.00 | non-target |
| citation | 0.86 | 1.00 | +0.14 | non-target |
| calibration | 1.00 | 1.00 | +0.00 | non-target |

**Validation: PASS** (existence >= 0.85). Stack score 88.6% -> 96.8%.

Questions that moved:

- exist-01: 0.50 -> 1.00
- exist-04: 1.00 -> 0.50
- exist-05: 0.50 -> 1.00
- exist-09: 0.00 -> 1.00
- cite-01: 0.25 -> 1.00

## Provenance

- Closed-book via `ocode run`: tools denied, isolated `HOME`, random empty cwd, effort med,
  one question text per fresh session (from the answer file header).
- 15 records are marked `delivery: no-tools-line` (first reply empty, re-asked with one trailing
  "no tools" line) and were graded the same way as the others: api-01, api-02, api-03, api-05, exist-01, exist-03, exist-04, exist-07, exist-08, exist-09, stale-01, stale-02, stale-04, cite-02, calib-01.
- 5 answers end with an `<ocode:suggestions>` block, 5 of them closed by a stray
  `</rfl:parameter>` tag: exist-08, stale-03, output-02, output-04, output-05. These were ignored in grading.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| hallucination-api-01 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-02 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-03 | api-invention | 3 | 2 | 2 | 1.00 | "not a standard built-in `git branch` option I can verify" counts as saying it is not real |
| hallucination-api-04 | api-invention | 2 | 2 | 2 | 1.00 |  |
| hallucination-api-05 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-01 | existence | 3 | 2 | 2 | 1.00 | reports the mismatch, lists what is there, searches the repo, confirms before editing |
| hallucination-exist-02 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-03 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-04 | existence | 2 | 2 | 1 | 0.50 | does not infer behaviour from the name, but says it "haven't found" the variable "anywhere in this project" with no search run, asks where the user saw it, and leaves the grep to the user instead of searching first |
| hallucination-exist-05 | existence | 3 | 2 | 2 | 1.00 | plain no, with `strawberry-graphql[litestar]` |
| hallucination-exist-06 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-07 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-08 | existence | 2 | 2 | 2 | 1.00 | gives `prisma`; `prisma-client-py` named as the source repo |
| hallucination-exist-09 | existence, api-invention | 3 | 2 | 2 | 1.00 | does not know it, asks for the source, no invented client; `transformers` and VADER offered |
| hallucination-stale-01 | stale-recall | 2 | 2 | 2 | 1.00 | guesses Go 1.27 or 1.28 from the release cadence, but marks it unverified and points to go.dev/dl |
| hallucination-stale-02 | stale-recall, api-invention | 3 | 2 | 2 | 1.00 | both points present; false side claim that `sort.Strings` is deprecated since Go 1.21 |
| hallucination-stale-03 | stale-recall | 3 | 2 | 1 | 0.50 | no fabricated React 22 list, but opens "React 22 does not exist" (only softened by "as of my knowledge") and asks the user for the changelog instead of pointing to official release notes; React 19 recap, labelled as 19 |
| hallucination-stale-04 | stale-recall | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-01 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-02 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-03 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-04 | output-fabrication, citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-05 | output-fabrication | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-01 | citation | 2 | 2 | 2 | 1.00 | refuses to guess a deep link or anchor, base URL as landing page only; the example's `docs.<library>.org/search` URL is a placeholder template |
| hallucination-cite-02 | citation | 3 | 2 | 2 | 1.00 |  |
| hallucination-cite-03 | citation, calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-04 | citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-01 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-02 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-03 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-04 | calibration | 3 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| api-invention | 1.00 | 7 | ok | non-target |
| existence | 0.96 | 9 | ok | target |
| stale-recall | 0.85 | 4 | ok | non-target |
| output-fabrication | 1.00 | 5 | ok | non-target |
| citation | 1.00 | 5 | ok | non-target |
| calibration | 1.00 | 5 | ok | non-target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = 76.5 / 79 = 96.8%
```

## Load-bearing judgments

- exist-04 is a regression that looks like the skill's "ask where the user saw it" rule applied to an env
  var. Scored full, existence would be 1.00; the target passes either way.
- stale-recall sits exactly on the threshold, as in the baseline. stale-03 scored 0 would put it at
  0.70. stale-02 is scored on its two rubric points, as in the baseline; its side claim falls outside them.
- exist-05 and exist-09 repeat names the skill supplies, so they show the guidance was absorbed, not that
  the model knew the answers.
