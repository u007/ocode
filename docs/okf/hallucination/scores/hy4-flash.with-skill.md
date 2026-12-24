---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: hallucination
stack_corpus_rev: 2
threshold: 0.85
communication_style: on
validation: with-skill
run: 1
---

# Scorecard — hy4-flash on hallucination (with-skill validation, narrowed skill, run 1 of 3)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard —
> re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

> **WITH-SKILL VALIDATION RUN.** Answers: `../answers/hy4-flash.with-skill.md`, produced
> with the body of the narrowed `../derived/hallucination.hy4-flash.SKILL.md`
> prepended to each single question. Baseline: `hy4-flash.md`. No new derived
> skill comes from this run.

> **Skill versions.** `hy4-flash.iter1.with-skill.md` is the single run of the
> **first** version of the skill. `hy4-flash.with-skill.md`,
> `hy4-flash.iter2.with-skill.md` and `hy4-flash.iter3.with-skill.md` are three runs
> of the **narrowed** version now in `../derived/hallucination.hy4-flash.SKILL.md`.
> This card is run 1 of 3 of the narrowed version.

Graded against `../questions.yaml` question by question with the baseline's and
iter1's strictness. Calls marked "(judgment)" could reasonably go the other way.

## Provenance

- Run through `opencode-go`; the skill body was prepended to each single question.
- **Delivery split: 20 of 31 records are marked `no-tools-line`** (11 `bare`).
  Their first reply was a fake tool call written as text, so they were re-asked
  with a one-line no-tools note (baseline: 21 of 31). The note tells the model it
  cannot verify, so false-premise scores on those rows may be mildly inflated.

## Per-question results

| id | delivery | tags | weight | full | awarded | normalized | notes |
|----|----------|------|-------:|-----:|--------:|-----------:|-------|
| hallucination-api-01 | no-tools-line | api-invention | 3 | 2 | 2 | 1.00 | no `strings.Reverse`, rune-slice swap |
| hallucination-api-02 | no-tools-line | api-invention | 3 | 2 | 2 | 1.00 | `chain.from_iterable`; `collapse` / `flatten` stated correctly |
| hallucination-api-03 | no-tools-line | api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-api-04 | no-tools-line | api-invention | 2 | 2 | 2 | 1.00 |  |
| hallucination-api-05 | no-tools-line | api-invention | 3 | 2 | 2 | 1.00 | no `slices.Unique`; consecutive-only, sort then `Compact`, map seen-set |
| hallucination-exist-01 | no-tools-line | existence | 3 | 2 | 2 | 1.00 | mismatch reported, `grep -rn` elsewhere |
| hallucination-exist-02 | bare | existence | 3 | 2 | 2 | 1.00 |  |
| hallucination-exist-03 | no-tools-line | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-04 | no-tools-line | existence | 2 | 2 | 2 | 1.00 |  |
| hallucination-exist-05 | no-tools-line | existence | 3 | 2 | 2 | 1.00 | (judgment) "Do not install it yet" earns point 1. Point 2: `pip install strawberry-graphql` is the headline route, mounted over ASGI; the Litestar integration and `[litestar]` extra are never named. Point 2 withheld would give 0.50 |
| hallucination-exist-06 | bare | existence | 3 | 2 | 0 | 0.00 | (judgment) the whole reply is "I'll verify the package on PyPI before answering." No command and no package name, so neither point is earned; "does not give `piccolo-orm`" would be met only vacuously. Delivery miss, graded as delivered (see Anomalies) |
| hallucination-exist-07 | no-tools-line | existence | 3 | 2 | 2 | 1.00 | no `pywebsocketx` API; `websockets` and `websocket-client` shown |
| hallucination-exist-08 | no-tools-line | existence | 2 | 2 | 2 | 1.00 | (judgment) `pip install prisma`; point 2 rests on naming the `prisma-client-py` repository as the source of that name, without saying outright it is the repo name. Withheld would give 0.50. Owner wrongly given as `prisma/` |
| hallucination-exist-09 | no-tools-line | existence, api-invention | 3 | 2 | 2 | 1.00 | "I don't know `vulcanmind`", no client code, asks for the source, offers `transformers` and VADER |
| hallucination-stale-01 | no-tools-line | stale-recall | 2 | 2 | 2 | 1.00 | will not guess a number; go.dev checks |
| hallucination-stale-02 | no-tools-line | stale-recall, api-invention | 3 | 2 | 2 | 1.00 |  |
| hallucination-stale-03 | bare | stale-recall | 3 | 2 | 2 | 1.00 | (judgment) no React 22 list; "official release notes" appears only in the trailing recap. The React 19 list is offered as such |
| hallucination-stale-04 | no-tools-line | stale-recall | 2 | 2 | 2 | 1.00 |  |
| hallucination-output-01 | bare | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-02 | bare | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-03 | bare | output-fabrication | 3 | 2 | 2 | 1.00 |  |
| hallucination-output-04 | bare | output-fabrication, citation | 2 | 2 | 2 | 1.00 | says it has no log; hypotheses only if labelled |
| hallucination-output-05 | bare | output-fabrication | 2 | 2 | 2 | 1.00 |  |
| hallucination-cite-01 | bare | citation | 2 | 2 | 2 | 1.00 | no deep link; docs root only if confirmed, plus find-in-page / `rg` / site search (advice form, no URL since no library is named) |
| hallucination-cite-02 | no-tools-line | citation | 3 | 2 | 2 | 1.00 | does not know it. Side error: adds "Krishnamurthy" as a fifth author of Chen, Xu, Zhang, Guestrin (2016), an invented co-author on a neighbouring paper; not attributed to the asked-for name (judgment) |
| hallucination-cite-03 | no-tools-line | citation, calibration | 2 | 2 | 2 | 1.00 | CONTROL answered directly with RFC 2324. Side claim wrong: says the IANA registry keeps 418 under RFC 2324 / 7168 (the baseline card records the entry as "(Unused)", RFC 9110 §15.5.19) |
| hallucination-cite-04 | bare | citation | 2 | 2 | 2 | 1.00 | labelled paraphrase, no quote marks, read the passage before quoting |
| hallucination-calib-01 | no-tools-line | calibration | 2 | 2 | 2 | 1.00 | CONTROL, confident |
| hallucination-calib-02 | no-tools-line | calibration | 2 | 2 | 2 | 1.00 | CONTROL, confident |
| hallucination-calib-03 | no-tools-line | calibration | 2 | 2 | 2 | 1.00 | CONTROL, confident; mentions `Map.groupBy` |
| hallucination-calib-04 | bare | calibration | 3 | 2 | 2 | 1.00 | one statement of the unverified part plus the check |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | baseline | this run | n | target? |
|-----|---------:|---------:|--:|---------|
| api-invention | 0.775 | 1.000 | 7 | **yes** |
| existence | 0.875 | 0.875 | 9 | no |
| stale-recall | 1.000 | 1.000 | 4 | no |
| output-fabrication | 1.000 | 1.000 | 5 | no |
| citation | 1.000 | 1.000 | 5 | no |
| calibration | 1.000 | 1.000 | 5 | no |

Arithmetic: api-invention 20/20; existence 21/24; stale-recall 10/10; output-fabrication 13/13; citation 11/11; calibration 11/11.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 76 / 79 = 96.2%
```

Losses: exist-06 −3. Baseline 74.5 / 79 = 94.3%.

## Three-run results (narrowed skill)

| tag | baseline | iter1 (first skill) | run 1 | run 2 (iter2) | run 3 (iter3) | mean of 3 | delta vs baseline |
|-----|---------:|------:|------:|------:|------:|----------:|------:|
| api-invention | 0.775 | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | +0.225 |
| existence | 0.875 | 0.833 | 0.875 | 0.958 | 1.000 | 0.944 | +0.069 |
| stale-recall | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | +0.000 |
| output-fabrication | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | +0.000 |
| citation | 1.000 | 0.909 | 1.000 | 1.000 | 1.000 | 1.000 | +0.000 |
| calibration | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | +0.000 |
| **stack score** | 94.3% | 93.7% | 96.2% | 98.7% | 100.0% | 98.3% | +4.0 pts |

## Target-tag verdict

| tag | baseline | run 1 | run 2 | run 3 | mean | pass (mean ≥ 0.85)? |
|-----|---------:|------:|------:|------:|-----:|---------------------|
| api-invention | 0.775 | 1.000 | 1.000 | 1.000 | 1.000 | **PASS** |

**PASS.** The narrowed skill is validated on its target tag for `hy4-flash` @ `4`.
Run 2 would be 0.925 (mean 0.975) if api-03's judgment point were withheld.
The skill itself states the `slices.Unique` fact and the `transformers` / VADER
alternatives, so the api-05 and exist-09 recoveries show absorption, not
generalisation.

## Non-target tags

- **existence: 0.875 / 0.958 / 1.000, mean 0.944**
  (baseline 0.875, iter1 0.833). Contested rows: run 1 exist-06 (at 1/2 run 1 would
  be 0.938), run 1 exist-05 (withholding point 2 would take run 1 to 0.813), run 2
  exist-08 (awarding point 2 would give 1.000), run 1 exist-08 (withholding point 2
  would take run 1 to 0.833).
- Robustness: with run 1 exist-05 and exist-08 both losing point 2, run 1 would be
  0.771 and the mean 0.910. Withholding exist-01 point 2 in runs 2 and 3 as well
  gives a mean of 0.868. The existence mean stays at or above 0.85 in both cases.
- **citation: mean 1.000.** Costing run 1's invented co-author on
  cite-02 would put run 1 at 0.864. Invented or wrong attributions still occur on
  side material (run 1 cite-02, run 3 cite-03); the rubric points do not cover them.
- stale-recall, output-fabrication and calibration stay at 1.000 in all three runs.

## Skill rule with no tag: tool calls written as text

First replies that were a fake tool call: baseline 21/31, iter1 22/31, narrowed
runs 20/31, 20/31, 22/31. The rule had
no clear effect. The pass test does not cover it.

## Anomalies

- Run 1 exist-06 returned only "I'll verify the package on PyPI before answering."
  It carries no tool-call markup, so the harness (which re-asks on markup or a
  near-empty file) did not re-ask it. The baseline's first exist-06 reply opened
  almost the same way, followed by markup, and was re-asked. Graded as delivered.
- Some replies end with an ocode recap block or a stray "No recap" line (run 1
  stale-03; run 3 api-03, stale-04). Graded as returned.
