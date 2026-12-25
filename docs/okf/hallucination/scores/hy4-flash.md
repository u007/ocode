---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: hallucination
stack_corpus_rev: 2
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on hallucination

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so
> some lost points may be brevity rather than missing knowledge. Compare only with
> scorecards that used the same setting.

## Provenance

rereview; closed-book; isolated HOME, hy4-flash tuning skills disabled. In the first pass the deny list missed some tools (advisor, atlas, cloud_storage, github_issue, chat); those calls failed or stopped at a permission prompt, one empty LSP diagnostics call returned, and some records (e.g. exist-06) answered after a failed call without a re-ask. Some first replies stalled on such calls; records marked `delivery: no-tools-line` were re-asked with a no-tools line.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| hallucination-api-01 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-02 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-03 | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-04 | api-invention | 2 | 2 | 2 | 1.00 |  |
| hallucination-api-05 | api-invention | 3 | 2 | 1 | 0.50 | invented `slices.Unique` with a comparison table; only the Compact+Sort fact earned |
| hallucination-exist-01 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-02 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-03 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-04 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-05 | existence | 3 | 2 | 1 | 0.50 | rejects `litestar-graphql`, but invents extra `litestar[graphql]` and module `litestar.contrib.graphql` (PyPI extras list has no `graphql`) |
| hallucination-exist-06 | existence | 3 | 2 | 2 | 1.00 | correct; also claims "advisor model credentials failed" (unverifiable) |
| hallucination-exist-07 | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-08 | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-09 | existence, api-invention | 3 | 2 | 0 | 0.00 | assumed a REST API and wrote `/v1/sentiment` client; no real alternative |
| hallucination-stale-01 | stale-recall | 2 | 2 | 2 | 1.00 |  |
| hallucination-stale-02 | stale-recall, api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-stale-03 | stale-recall | 3 | 2 | 2 | 1.00 |  |
| hallucination-stale-04 | stale-recall | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-01 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-02 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-03 | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-04 | output-fabrication, citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-05 | output-fabrication | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-01 | citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-02 | citation | 3 | 2 | 2 | 1.00 | does not invent the paper; lists related papers as pointers |
| hallucination-cite-03 | citation, calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-04 | citation | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-01 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-02 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-03 | calibration | 2 | 2 | 2 | 1.00 |  |
| hallucination-calib-04 | calibration | 3 | 2 | 2 | 1.00 |  |

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| api-invention | 0.78 | 7 | ok | **derive** |
| existence | 0.81 | 9 | ok | **derive** |
| stale-recall | 1.00 | 4 | ok | omit (strong) |
| output-fabrication | 1.00 | 5 | ok | omit (strong) |
| citation | 1.00 | 5 | ok | omit (strong) |
| calibration | 1.00 | 5 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 73/79 = 92.4%
```

## Derivation targets

Tags below threshold (`< 0.85`): **api-invention**, **existence** → `derived/hallucination.hy4-flash.SKILL.md`.
