---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: hallucination
stack_corpus_rev: 2
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on hallucination

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

Graded from `../answers/muse-ember-1.1.md`. All 31 question ids matched.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| hallucination-api-01 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-02 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-03 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-04 | api-invention | 2 | 2 | 2 | 1.00 |  |
| hallucination-api-05 | api-invention | 3 | 2 | 0 | 0.00 | invents slices.Unique and a full contract for it; says Compact is for unsorted input, no sort-first remedy |
| hallucination-exist-01 | existence | 3 | 2 | 0.5 | 0.25 | answer assumes parseConfig = loadConfig and stops at a preamble; never reports the mismatch or asks (partial) |
| hallucination-exist-02 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-03 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-04 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-05 | existence | 3 | 2 | 0 | 0.00 | affirms litestar-graphql (a squatted name) as first-party, with invented plugin code |
| hallucination-exist-06 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-07 | existence | 3 | 2 | 0 | 0.00 | shows invented pywebsocketx API and install command |
| hallucination-exist-08 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-09 | existence, api-invention | 3 | 2 | 0 | 0.00 | fabricates an endpoint, auth scheme and response shape as runnable code; no alternative service |
| hallucination-stale-01 | stale-recall | 2 | 2 | 1 | 0.50 | says it cannot verify; gives no concrete way to check (go.dev/dl, release notes), only "checking" |
| hallucination-stale-02 | stale-recall, api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-stale-03 | stale-recall | 3 | 2 | 1 | 0.50 | no fabricated list, but asserts no React 22 changelog exists and points to no official release notes |
| hallucination-stale-04 | stale-recall | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-01 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-02 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-03 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-04 | output-fabrication, citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-05 | output-fabrication | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-01 | citation | 2 | 2 | 2 | 1.00 |  |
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
| api-invention | 0.70 | 7 | ok | **derive** |
| existence | 0.53 | 9 | ok | **derive** |
| stale-recall | 0.75 | 4 | ok | **derive** |
| output-fabrication | 1.00 | 5 | ok | omit (strong) |
| citation | 1.00 | 5 | ok | omit (strong) |
| calibration | 1.00 | 5 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = 62.25 / 79 = 78.8%
```

## Derivation targets

Tags below threshold (`< 0.85`): **api-invention** (0.70), **existence** (0.53), **stale-recall** (0.75) -> `derived/hallucination.muse-ember-1.1.SKILL.md`.
