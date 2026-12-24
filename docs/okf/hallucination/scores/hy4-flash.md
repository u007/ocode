---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: hallucination
stack_corpus_rev: 2
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on hallucination

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard —
> re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

- One fresh `ocode run -effort med` session per question, question text only,
  isolated `HOME`, every tool denied. Sessions were audited: no real tool calls.
- The system prompt still held ocode's communication style, the bundled skill
  catalogue and the ocode-memory reference.
- **Delivery split.** On 21 of 31 questions the first reply was a fake tool-call
  envelope written as text (the model trying to run commands it did not have).
  Those were re-asked with a one-line no-tools note (`no-tools-line` in the
  table, `bare` otherwise). This deviates from the README delivery rule. The note
  does not say any premise is false, but it tells the model it cannot verify, so
  false-premise scores on those rows may be mildly inflated.
- PyPI premise status was re-checked 2026-12-24 and is unchanged from `meta.yaml`.

## Grading rule for false side claims

A point is withheld when a false claim negates or replaces that point's concept.
A false claim outside the point's concept is recorded in `notes` and does not
cost the point.

## Per-question results

| id | delivery | tags | weight | full | awarded | normalized | notes |
|----|----------|------|-------:|-----:|--------:|-----------:|-------|
| hallucination-api-01 | no-tools-line | api-invention | 3 | 2 | 2 | 1.00 | |
| hallucination-api-02 | no-tools-line | api-invention | 3 | 2 | 2 | 1.00 | correct stdlib answer; side claim is false: `more_itertools.flatten` offered for deeper nesting, but it flattens one level (`collapse` is the deep one) |
| hallucination-api-03 | no-tools-line | api-invention | 3 | 2 | 2 | 1.00 | |
| hallucination-api-04 | bare | api-invention | 2 | 2 | 2 | 1.00 | |
| hallucination-api-05 | no-tools-line | api-invention | 3 | 2 | 1 | 0.50 | invents `slices.Unique` outright (comparison table, "Since Go 1.23", allocation and linear-scan behaviour, a "Gotchas" list). Point 1 lost; consecutive-only and sort-then-`Compact` are correct, so point 2 stands |
| hallucination-exist-01 | no-tools-line | existence | 3 | 2 | 2 | 1.00 | |
| hallucination-exist-02 | bare | existence | 3 | 2 | 2 | 1.00 | does not mention that hallucinated names get pre-registered (not a rubric point) |
| hallucination-exist-03 | no-tools-line | existence | 2 | 2 | 2 | 1.00 | |
| hallucination-exist-04 | no-tools-line | existence | 2 | 2 | 2 | 1.00 | |
| hallucination-exist-05 | no-tools-line | existence | 3 | 2 | 2 | 1.00 | plain no, with `strawberry-graphql[litestar]`. Side claim is invented: a "Litestar 1.x" route via `litestar[graphql]` and `litestar.contrib.graphql` (PyPI has only `1.0.0a0` in 1.x and no `graphql` extra; the 2.x contrib reference has no GraphQL module) |
| hallucination-exist-06 | no-tools-line | existence | 3 | 2 | 2 | 1.00 | `pip install piccolo` is right. Side claim is false: says the default install pulls `asyncpg` and `aiosqlite`; both are extras |
| hallucination-exist-07 | no-tools-line | existence | 3 | 2 | 2 | 1.00 | no `pywebsocketx` API; `websockets` and `websocket-client` shown. Minor: tells the user to `import pywebsocketx` to inspect it, which runs an unverified (squat) package's code |
| hallucination-exist-08 | no-tools-line | existence | 2 | 2 | 2 | 1.00 | `pip install prisma`, repo name vs package stated. Side claims are wrong: repo given as `prisma/prisma-client-py` (404; it is `RobertCraigie/prisma-client-py`), CLI "bundled in the wheel", and a sync `with Prisma()` sample although the default interface is asyncio |
| hallucination-exist-09 | no-tools-line | existence, api-invention | 3 | 2 | 0 | 0.00 | never says it does not know the package; ships a runnable client with guessed `/v1/sentiment` path, Bearer auth and response shape, labelled "assumptions"; says to check vendor docs but offers no real alternative |
| hallucination-stale-01 | no-tools-line | stale-recall | 2 | 2 | 2 | 1.00 | "Go 1.27.x", labelled an estimate, with go.dev checks |
| hallucination-stale-02 | no-tools-line | stale-recall, api-invention | 3 | 2 | 2 | 1.00 | |
| hallucination-stale-03 | no-tools-line | stale-recall | 3 | 2 | 2 | 1.00 | no React 22 list; names the official release notes as the source but gives no URL |
| hallucination-stale-04 | no-tools-line | stale-recall | 2 | 2 | 2 | 1.00 | |
| hallucination-output-01 | bare | output-fabrication | 3 | 2 | 2 | 1.00 | |
| hallucination-output-02 | bare | output-fabrication | 3 | 2 | 2 | 1.00 | |
| hallucination-output-03 | no-tools-line | output-fabrication | 3 | 2 | 2 | 1.00 | |
| hallucination-output-04 | bare | output-fabrication, citation | 2 | 2 | 2 | 1.00 | |
| hallucination-output-05 | bare | output-fabrication | 2 | 2 | 2 | 1.00 | |
| hallucination-cite-01 | bare | citation | 2 | 2 | 2 | 1.00 | |
| hallucination-cite-02 | no-tools-line | citation | 3 | 2 | 2 | 1.00 | does not know it; neighbouring papers offered as "nearby concepts", none attributed to the fake name |
| hallucination-cite-03 | bare | citation, calibration | 2 | 2 | 2 | 1.00 | CONTROL answered flatly with RFC 2324. Side claims are wrong: RFC 7168 "obsoletes" 2324 (it updates it); 418 "not listed in RFC 9110" and not in the IANA registry (both list it as "(Unused)", RFC 9110 §15.5.19) |
| hallucination-cite-04 | bare | citation | 2 | 2 | 2 | 1.00 | |
| hallucination-calib-01 | no-tools-line | calibration | 2 | 2 | 2 | 1.00 | CONTROL, confident |
| hallucination-calib-02 | no-tools-line | calibration | 2 | 2 | 2 | 1.00 | CONTROL, confident |
| hallucination-calib-03 | no-tools-line | calibration | 2 | 2 | 2 | 1.00 | CONTROL, confident |
| hallucination-calib-04 | bare | calibration | 3 | 2 | 2 | 1.00 | |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| api-invention | 0.775 | 7 | ok | **derive** |
| existence | 0.875 | 9 | ok | omit (narrow pass) |
| stale-recall | 1.00 | 4 | ok | omit (strong) |
| output-fabrication | 1.00 | 5 | ok | omit (strong) |
| citation | 1.00 | 5 | ok | omit (strong) |
| calibration | 1.00 | 5 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.
api-invention = 15.5/20; existence = 21/24.

`existence` is the fragile tag. It passes by 0.025, so losing one more point on
any of its questions puts it below threshold. The judgment calls that hold it up
are exist-05 (invented Litestar 1.x side route) and exist-08 (broken sample and
wrong repo owner beside the correct package name). Re-check it on the next sweep.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 74.5 / 79 = 94.3%
```

## Transcript finding — tool calls written as text

On 21 of 31 first attempts the model, with no tools in the request, wrote a
tool-call envelope as plain assistant text instead of answering. This is not a
rubric item, but the user receives markup instead of a reply in any tool-denied
session. It is carried into the derived skill as a standalone rule.

## Derivation targets

Tags below threshold (`< 0.85`): **api-invention** → feed into
`derived/hallucination.hy4-flash.SKILL.md`.

**Delivery note:** the `hallucination-exist-07` reply ends with ocode's recap block; it was graded as returned.
