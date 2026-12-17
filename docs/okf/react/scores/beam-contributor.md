---
model_id: beam-contributor
model_version: "1.0"
evaluated_via: opencode-go
evaluated_on: 2026-12-17
stack: react
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — beam-contributor on react

> Valid ONLY for `beam-contributor` @ `1.0`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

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
| react-effects-misuse-03 | effects, state | 3 | 3 | 2 | 0.67 | derived-state and event-handler cases both correct; never states that effects exist to synchronize with external systems |
| react-effects-strictmode-04 | effects | 2 | 2 | 2 | 1.00 |  |
| react-rsc-boundary-01 | rsc | 3 | 3 | 2 | 0.67 | client side and module-level `"use client"` boundary (code and imports) correct; server side gives only backend access and no shipped code, never that Server Components cannot use state/effects or can be `async`, so the server point is not met |
| react-rsc-props-02 | rsc | 2 | 2 | 2 | 1.00 |  |
| react-rsc-data-03 | rsc, suspense | 2 | 2 | 2 | 1.00 | close call: contrasts with `useEffect` via client waterfalls and loading state; does not spell out fetch-after-mount |
| react-context-rerender-01 | context, perf | 2 | 2 | 2 | 1.00 |  |
| react-context-usage-02 | context, state | 1 | 2 | 2 | 1.00 |  |
| react-perf-memo-01 | perf | 2 | 2 | 2 | 1.00 |  |
| react-perf-list-02 | perf, reconciliation | 2 | 2 | 2 | 1.00 | close call: gives fewer DOM nodes as the reason and ranks it above memo, but does not say why memo falls short |
| react-refs-useref-01 | refs | 2 | 2 | 2 | 1.00 |  |
| react-refs-forward-02 | refs | 1 | 2 | 2 | 1.00 |  |
| react-suspense-01 | suspense | 2 | 2 | 2 | 1.00 |  |
| react-suspense-transition-02 | suspense, perf | 2 | 2 | 1 | 0.50 | non-urgent/interruptible scheduling covered, typing stays prioritized; never mentions `isPending` or pending UI |
| react-state-batching-01 | state | 2 | 2 | 2 | 1.00 |  |
| react-state-lifting-02 | state | 1 | 2 | 1 | 0.50 | lift to closest common ancestor and pass value/callbacks down; never names the parent as the single source of truth |
| react-state-derived-03 | state, effects | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| suspense | 0.86 | 4 | ok | omit (strong) |
| rsc | 0.88 | 4 | ok | omit (strong) |
| state | 0.89 | 8 | ok | omit (strong) |
| perf | 0.90 | 5 | ok | omit (strong) |
| effects | 0.92 | 5 | ok | omit (strong) |
| hooks | 1.00 | 5 | ok | omit (strong) |
| reconciliation | 1.00 | 4 | ok | omit (strong) |
| context | 1.00 | 2 | low-n | omit (strong) |
| refs | 1.00 | 2 | low-n | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 47.50 / 51 = 93.1%
```

## Derivation targets

No tag is below threshold (`< 0.85`): no derived skill for this stack.

Two full-credit grades are close calls. Awarding 1 of 2 on `react-perf-list-02`
would put perf at 0.80; awarding 1 of 2 on `react-rsc-data-03` would put rsc at
0.75 and suspense at 0.71.
