---
model_id: muse-ember-1.1
model_version: "1.1"
evaluated_via: meta
evaluated_on: 2026-12-15
stack: rust
stack_corpus_rev: 1
threshold: 0.85
---

# Scorecard — muse-ember-1.1 on rust

> Valid ONLY for `muse-ember-1.1` @ `1.1`. A version bump invalidates this
> scorecard — re-benchmark.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| rust-ownership-01 | ownership | 3 | 2 | 2 | 1.00 |  |
| rust-ownership-02 | ownership | 2 | 3 | 3 | 1.00 |  |
| rust-ownership-03 | ownership, borrowing | 2 | 2 | 2 | 1.00 |  |
| rust-borrowing-01 | borrowing | 3 | 2 | 2 | 1.00 |  |
| rust-lifetimes-01 | lifetimes | 2 | 2 | 2 | 1.00 |  |
| rust-lifetimes-02 | lifetimes | 2 | 3 | 3 | 1.00 |  |
| rust-lifetimes-03 | lifetimes, borrowing | 2 | 2 | 2 | 1.00 |  |
| rust-lifetimes-04 | lifetimes, traits | 1 | 2 | 2 | 1.00 |  |
| rust-traits-01 | traits | 3 | 3 | 3 | 1.00 |  |
| rust-traits-02 | traits | 2 | 3 | 3 | 1.00 |  |
| rust-traits-03 | traits | 2 | 2 | 2 | 1.00 | positive rule garbled ("foreign trait for a foreign type in neither case"); local-type/foreign-pair reasoning still present (judgment) |
| rust-error-01 | error-handling | 2 | 2 | 2 | 1.00 |  |
| rust-error-02 | error-handling | 3 | 2 | 2 | 1.00 |  |
| rust-error-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| rust-error-04 | error-handling, traits | 2 | 3 | 3 | 1.00 |  |
| rust-iterators-01 | iterators | 3 | 2 | 2 | 1.00 |  |
| rust-iterators-02 | iterators, ownership | 2 | 2 | 2 | 1.00 |  |
| rust-iterators-03 | iterators | 2 | 2 | 2 | 1.00 |  |
| rust-iterators-04 | iterators | 2 | 2 | 2 | 1.00 |  |
| rust-smartptr-01 | smart-pointers | 2 | 2 | 2 | 1.00 |  |
| rust-smartptr-02 | smart-pointers, concurrency | 2 | 3 | 3 | 1.00 |  |
| rust-smartptr-03 | smart-pointers, borrowing | 3 | 3 | 3 | 1.00 |  |
| rust-smartptr-04 | smart-pointers, concurrency | 3 | 3 | 3 | 1.00 |  |
| rust-concurrency-01 | concurrency | 3 | 3 | 3 | 1.00 |  |
| rust-async-01 | async | 3 | 3 | 2 | 0.67 | missed: std ships no executor; only "an executor or runtime, such as Tokio" (judgment, same standard as sibling scorecards) |
| rust-async-02 | async, concurrency | 2 | 2 | 2 | 1.00 | state-machine capture read from "a future holding it across an `.await`" (judgment) |
| rust-async-03 | async | 2 | 2 | 1 | 0.50 | missed: cooperative scheduling / tasks yield only at `.await`; gives only the effect (worker occupied) and the `spawn_blocking` fix |
| rust-match-01 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| rust-match-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| rust-match-03 | pattern-matching, borrowing | 2 | 2 | 2 | 1.00 |  |
| rust-match-04 | pattern-matching | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| ownership | 1.00 | 4 | ok | omit (strong) |
| borrowing | 1.00 | 5 | ok | omit (strong) |
| lifetimes | 1.00 | 4 | ok | omit (strong) |
| traits | 1.00 | 5 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| iterators | 1.00 | 4 | ok | omit (strong) |
| smart-pointers | 1.00 | 4 | ok | omit (strong) |
| concurrency | 1.00 | 4 | ok | omit (strong) |
| async | 0.71 | 3 | low-n | **derive (mark low-n)** |
| pattern-matching | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 67.0 / 69 = 97.1%
```

## Derivation targets

Tags below threshold (`< 0.85`): **async** → `derived/rust.muse-ember-1.1.SKILL.md`.
