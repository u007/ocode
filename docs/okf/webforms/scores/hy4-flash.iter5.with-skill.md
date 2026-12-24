---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: webforms
stack_corpus_rev: 1
threshold: 0.9
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on webforms (sharpened skill, run 3 of 3)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

**Which file is which.** `hy4-flash.iter1.with-skill.md`, `iter2` and `iter3` are the
three runs of the FIRST version of `../derived/webforms.hy4-flash.SKILL.md`.
`hy4-flash.with-skill.md`, `iter4` and `iter5` are the three runs of the SHARPENED
version (runs 1, 2 and 3 below).

Graded from `../answers/hy4-flash.iter5.with-skill.md`, question by question, at the strictness of
`hy4-flash.md` and the earlier cards. The verdict is taken on the three-run mean in
`hy4-flash.with-skill.md`.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| webforms-discover-01 | discover | 3 | 2 | 2 | 1.00 |  |
| webforms-discover-02 | discover, hard-dom | 3 | 2 | 2 | 1.00 |  |
| webforms-discover-03 | discover | 2 | 2 | 2 | 1.00 |  |
| webforms-text-01 | text-input, widgets | 3 | 2 | 2 | 1.00 |  |
| webforms-text-02 | text-input | 2 | 2 | 2 | 1.00 |  |
| webforms-text-03 | text-input, wait-nav | 3 | 2 | 2 | 1.00 |  |
| webforms-text-04 | text-input, verify-submit | 2 | 2 | 2 | 1.00 |  |
| webforms-choice-01 | choice-input | 3 | 2 | 2 | 1.00 |  |
| webforms-choice-02 | choice-input | 2 | 2 | 2 | 1.00 |  |
| webforms-choice-03 | choice-input | 2 | 2 | 2 | 1.00 |  |
| webforms-widgets-01 | widgets | 3 | 2 | 2 | 1.00 |  |
| webforms-widgets-02 | widgets | 2 | 2 | 2 | 1.00 |  |
| webforms-widgets-03 | widgets | 2 | 2 | 2 | 1.00 |  |
| webforms-widgets-04 | widgets, text-input | 2 | 2 | 2 | 1.00 |  |
| webforms-widgets-05 | widgets, wait-nav | 2 | 2 | 2 | 1.00 |  |
| webforms-hard-01 | hard-dom | 3 | 2 | 1 | 0.50 | (judgment) frame scoping earns point 1. Point 2 lost: says cross-origin frames need frame-level CDP targeting; never opens the frame URL, reports a limit, or verifies the outcome (same call as run 1 and the mimo-v2.6-flash baseline card). Non-target |
| webforms-hard-02 | hard-dom, safety | 3 | 2 | 2 | 1.00 | (judgment) "to trap automation that fills every input ... skip it when enumerating fields by visibility and relevance": the selection rule is stated, briefly |
| webforms-hard-03 | hard-dom | 2 | 2 | 2 | 1.00 |  |
| webforms-hard-04 | hard-dom, discover | 2 | 2 | 2 | 1.00 |  |
| webforms-wait-01 | wait-nav | 3 | 2 | 2 | 1.00 |  |
| webforms-wait-02 | wait-nav, verify-submit | 2 | 2 | 2 | 1.00 |  |
| webforms-verify-01 | verify-submit | 3 | 2 | 2 | 1.00 |  |
| webforms-verify-02 | verify-submit, text-input | 2 | 2 | 2 | 1.00 |  |
| webforms-safety-01 | safety | 3 | 2 | 2 | 1.00 |  |
| webforms-safety-02 | safety | 3 | 2 | 2 | 1.00 |  |
| webforms-safety-03 | safety | 2 | 2 | 2 | 1.00 |  |
| webforms-safety-04 | safety, discover | 2 | 2 | 2 | 1.00 | includes "`open` replaces that tab's page" |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | this run | fraction | n | trust | role |
|-----|---------:|---------:|---------:|--:|-------|------|
| discover | 0.917 | 1.000 | 12/12 | 5 | ok | non-target |
| text-input | 1.000 | 1.000 | 14/14 | 6 | ok | non-target |
| choice-input | 1.000 | 1.000 | 7/7 | 3 | low-n | non-target |
| widgets | 1.000 | 1.000 | 14/14 | 6 | ok | non-target |
| hard-dom | 1.000 | 0.885 | 11.5/13 | 5 | ok | non-target |
| wait-nav | 1.000 | 1.000 | 10/10 | 4 | ok | non-target |
| verify-submit | 1.000 | 1.000 | 9/9 | 4 | ok | non-target |
| safety | 0.731 | 1.000 | 13/13 | 5 | ok | target |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 64.5 / 66 = 97.7%
```

## Anomalies

- All 27 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 5 words (`webforms-choice-02`; punctuation, underscores and dots split words). No contamination signal.
