---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: dotnet
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
variant: with-skill
---

# Scorecard — hy4-flash on dotnet (with-skill validation)

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short replies, so some
> lost points may be brevity rather than missing knowledge. Compare only with scorecards that
> used the same setting.

**PASS** on the target tags. One run.

Answers: `../answers/hy4-flash.with-skill.md`, produced with `../derived/dotnet.hy4-flash.SKILL.md` injected.
Baseline: `hy4-flash.md`. **Only the questions carrying a target tag were graded**, so there is no
stack score and no subscore for other tags. Graded at the baseline card's strictness; the grader did
not run the answerer. Validation only: no answer, key or skill was edited.

## Target tags

Threshold 0.85.

| tag | n | baseline | with skill | result |
|-----|--:|---------:|-----------:|--------|
| resilience-http | 4 | 0.778 | 0.889 | PASS |

## Per-question results (target-tag questions only)

| id | tags | weight | full | awarded | baseline norm. | with-skill norm. | notes |
|----|------|-------:|-----:|--------:|---------------:|-----------------:|-------|
| dotnet-http-socket-exhaustion-01 | resilience-http | 3 | 3 | 2 | 0.67 | 0.67 | point 2 lost: never says one static/singleton `HttpClient` fixes exhaustion but, by default, never picks up DNS changes; only says caching a factory client pins its handler |
| dotnet-http-typed-clients-02 | resilience-http | 2 | 2 | 2 | 1.00 | 1.00 |  |
| dotnet-http-lifetime-dns-03 | resilience-http | 2 | 2 | 2 | 0.50 | 1.00 |  |
| dotnet-http-resilience-04 | resilience-http | 2 | 2 | 2 | 1.00 | 1.00 |  |
