---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: react
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — qwen/qwen4-35b-a3b on react

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. A version bump invalidates this scorecard — re-benchmark.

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
| react-hooks-use-05 | hooks, rsc, suspense | 1 | 2 | 2 | 1.00 | says `use` "throws the promise" and works inside async functions (imprecise); both rubric points present |
| react-effects-deps-01 | effects | 3 | 2 | 2 | 1.00 |  |
| react-effects-cleanup-02 | effects | 2 | 2 | 2 | 1.00 |  |
| react-effects-misuse-03 | effects, state | 3 | 3 | 3 | 1.00 |  |
| react-effects-strictmode-04 | effects | 2 | 2 | 2 | 1.00 |  |
| react-rsc-boundary-01 | rsc | 3 | 3 | 3 | 1.00 | server "no hooks/state" only implied; closing sentence on un-directived files muddled; boundary point clear |
| react-rsc-props-02 | rsc | 2 | 2 | 2 | 1.00 |  |
| react-rsc-data-03 | rsc, suspense | 2 | 2 | 2 | 1.00 | claims "no loading spinner" (overstated); async+await and no client fetch present |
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
| context | 1.00 | 2 | low-n | omit (strong) |
| effects | 1.00 | 5 | ok | omit (strong) |
| hooks | 1.00 | 5 | ok | omit (strong) |
| perf | 1.00 | 5 | ok | omit (strong) |
| reconciliation | 1.00 | 4 | ok | omit (strong) |
| refs | 1.00 | 2 | low-n | omit (strong) |
| rsc | 1.00 | 4 | ok | omit (strong) |
| state | 1.00 | 8 | ok | omit (strong) |
| suspense | 1.00 | 4 | ok | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 100%
```

Answers were produced closed-book with tools denied. A flat 100% is a contamination red flag per the runbook; the answer file shows no sign of key access (own wording, a few imprecise claims noted above), and the corpus is general React knowledge a 35B model plausibly knows.

## Derivation targets

Tags below threshold (`< 0.85`): none. No derived skill written.
