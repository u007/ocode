---
model_id: qwen/qwen4-35b-a3b
model_version: "4"
evaluated_via: openrouter
evaluated_on: 2026-12-11
stack: rust
stack_corpus_rev: 1
threshold: 0.85
variant: with-skill
skill: ../derived/rust.qwen__qwen4-35b-a3b.SKILL.md
---

# Scorecard (with skill) — qwen/qwen4-35b-a3b on rust

> Valid ONLY for `qwen/qwen4-35b-a3b` @ `4`. Answers produced closed-book with the derived skill prepended. All 31 ids appear once.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| rust-ownership-01 | ownership | 3 | 2 | 2 | 1.00 | move + heap buffer transfers to b; double-free not named, single-owner credited |
| rust-ownership-02 | ownership | 2 | 3 | 3 | 1.00 |  |
| rust-ownership-03 | ownership, borrowing | 2 | 2 | 2 | 1.00 |  |
| rust-borrowing-01 | borrowing | 3 | 2 | 2 | 1.00 |  |
| rust-lifetimes-01 | lifetimes | 2 | 2 | 2 | 1.00 |  |
| rust-lifetimes-02 | lifetimes | 2 | 3 | 3 | 1.00 |  |
| rust-lifetimes-03 | lifetimes, borrowing | 2 | 2 | 2 | 1.00 |  |
| rust-lifetimes-04 | lifetimes, traits | 1 | 2 | 2 | 1.00 |  |
| rust-traits-01 | traits | 3 | 3 | 3 | 1.00 |  |
| rust-traits-02 | traits | 2 | 3 | 2 | 0.67 | missed: all return paths must be one type / avoids boxing closures-iterators |
| rust-traits-03 | traits | 2 | 2 | 2 | 1.00 |  |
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
| rust-concurrency-01 | concurrency | 3 | 3 | 3 | 1.00 | side detail wrong (Cell/RefCell not !Send) but all three points present |
| rust-async-01 | async | 3 | 3 | 3 | 1.00 | now names lazy state machine + no std executor (was 2/3) |
| rust-async-02 | async, concurrency | 2 | 2 | 2 | 1.00 | now states held-across-.await state machine; MutexGuard thread-affinity (was 1/2) |
| rust-async-03 | async | 2 | 2 | 2 | 1.00 |  |
| rust-match-01 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| rust-match-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| rust-match-03 | pattern-matching, borrowing | 2 | 2 | 2 | 1.00 |  |
| rust-match-04 | pattern-matching | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| async | 1.00 | 3 | low-n | omit (strong) |
| borrowing | 1.00 | 5 | ok | omit (strong) |
| concurrency | 1.00 | 4 | ok | omit (strong) |
| error-handling | 1.00 | 4 | ok | omit (strong) |
| iterators | 1.00 | 4 | ok | omit (strong) |
| lifetimes | 1.00 | 4 | ok | omit (strong) |
| ownership | 1.00 | 4 | ok | omit (strong) |
| pattern-matching | 1.00 | 4 | ok | omit (strong) |
| smart-pointers | 1.00 | 4 | ok | omit (strong) |
| traits | 0.93 | 5 | ok | omit (strong) |

## Stack score

```
stack_score = 99.0%   (baseline 96.1%)
```

## Baseline vs with-skill (target tags)

| tag | baseline | with-skill |
|-----|---------:|-----------:|
| async | 0.71 | 1.00 |
| stack score | 96.1% | 99.0% |

Target tag `async` reaches threshold 0.85 (n=3, low-n): **PASS**. Non-target tags unchanged within wobble (traits 0.93 same miss as baseline).
