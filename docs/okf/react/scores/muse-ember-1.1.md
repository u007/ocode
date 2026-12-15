---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: react
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on react

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates
> this scorecard — re-benchmark.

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
| react-effects-misuse-03 | effects, state | 3 | 3 | 3 | 1.00 |  |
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

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| reconciliation | 1.00 | 4 | ok | omit (strong) |
| state | 1.00 | 8 | ok | omit (strong) |
| hooks | 1.00 | 5 | ok | omit (strong) |
| perf | 1.00 | 5 | ok | omit (strong) |
| rsc | 1.00 | 4 | ok | omit (strong) |
| suspense | 1.00 | 4 | ok | omit (strong) |
| effects | 1.00 | 5 | ok | omit (strong) |
| context | 1.00 | 2 | low-n | omit (strong) |
| refs | 1.00 | 2 | low-n | omit (strong) |

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 51.00 / 51 = 100.0%
```

## Derivation targets

No tag is below threshold (`< 0.85`): no derived skill for this stack.
