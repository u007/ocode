---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: react
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on react

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard —
> re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short
> replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Closed-book run as reported to the grader: `ocode run -effort med`, isolated
`HOME`, every tool denied, one session per sheet, audited with no tool calls. The
system prompt still held ocode's communication style, bundled skill catalogue and
ocode-memory reference. Graded from `../answers/hy4-flash.md` (26/26 ids
present). A point is withheld when its concept is absent or the answer makes a
materially wrong claim about the same construct; calls marked "(judgment)" could
reasonably go the other way.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| react-recon-keys-01 | reconciliation | 2 | 2 | 2 | 1.00 |  |
| react-recon-diff-02 | reconciliation | 2 | 3 | 3 | 1.00 |  |
| react-recon-remount-03 | reconciliation, state | 2 | 2 | 2 | 1.00 |  |
| react-hooks-rules-01 | hooks | 3 | 3 | 3 | 1.00 |  |
| react-hooks-updater-02 | hooks, state | 2 | 2 | 2 | 1.00 |  |
| react-hooks-memo-03 | hooks, perf | 2 | 3 | 3 | 1.00 |  |
| react-hooks-reducer-04 | hooks, state | 1 | 2 | 2 | 1.00 |  |
| react-hooks-use-05 | hooks, rsc, suspense | 1 | 2 | 2 | 1.00 |  |
| react-effects-deps-01 | effects | 3 | 2 | 2 | 1.00 |  |
| react-effects-cleanup-02 | effects | 2 | 2 | 2 | 1.00 |  |
| react-effects-misuse-03 | effects, state | 3 | 3 | 1 | 0.33 | (judgment) derived-state → compute during render covered. The other headline case is data fetching. The only event item is the aside "attaching event handlers via `useEffect` instead of JSX `onClick`", which is about wiring listeners, not running action logic in the handler rather than in an effect watching state: withheld. Never states that effects exist to synchronize with external systems |
| react-effects-strictmode-04 | effects | 2 | 2 | 2 | 1.00 |  |
| react-rsc-boundary-01 | rsc | 3 | 3 | 3 | 1.00 |  |
| react-rsc-props-02 | rsc | 2 | 2 | 2 | 1.00 |  |
| react-rsc-data-03 | rsc, suspense | 2 | 2 | 2 | 1.00 |  |
| react-context-rerender-01 | context, perf | 2 | 2 | 2 | 1.00 |  |
| react-context-usage-02 | context, state | 1 | 2 | 2 | 1.00 |  |
| react-perf-memo-01 | perf | 2 | 2 | 2 | 1.00 |  |
| react-perf-list-02 | perf, reconciliation | 2 | 2 | 2 | 1.00 |  |
| react-refs-useref-01 | refs | 2 | 2 | 2 | 1.00 |  |
| react-refs-forward-02 | refs | 1 | 2 | 2 | 1.00 |  |
| react-suspense-01 | suspense | 2 | 2 | 2 | 1.00 |  |
| react-suspense-transition-02 | suspense, perf | 2 | 2 | 2 | 1.00 |  |
| react-state-batching-01 | state | 2 | 2 | 2 | 1.00 |  |
| react-state-lifting-02 | state | 1 | 2 | 2 | 1.00 |  |
| react-state-derived-03 | state, effects | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| hooks | 1.000 | 5 | ok | omit (strong) |
| reconciliation | 1.000 | 4 | ok | omit (strong) |
| effects | 0.833 | 5 | ok | **derive** |
| rsc | 1.000 | 4 | ok | omit (strong) |
| context | 1.000 | 2 | low-n | omit (strong, low-n) |
| perf | 1.000 | 5 | ok | omit (strong) |
| refs | 1.000 | 2 | low-n | omit (strong, low-n) |
| suspense | 1.000 | 4 | ok | omit (strong) |
| state | 0.857 | 8 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 49.00 / 51 = 96.1%
```

## Derivation targets

Tags below threshold (`< 0.85`): **effects** → `../derived/react.hy4-flash.SKILL.md`.

This derivation rests on one judgment call. `react-effects-misuse-03` was scored
1/3; had the `onClick` aside been counted as the event-handler case (2/3),
`effects` would be 0.917 and nothing would be derived. `state` also carries that
question and stays above threshold (0.857). The skill has since been validated with a
with-skill run (`hy4-flash.with-skill.md`): effects 0.833 -> 1.000, PASS.
