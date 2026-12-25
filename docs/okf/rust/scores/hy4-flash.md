---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-25
stack: rust
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on rust

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** When on, ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

> **Provenance:** rereview. Closed-book answers, isolated `HOME`, tools denied,
> hy4-flash tuning skills disabled, no tool executed. Graded blind.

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
| rust-traits-03 | traits | 2 | 2 | 2 | 1.00 |  |
| rust-error-01 | error-handling | 2 | 2 | 2 | 1.00 |  |
| rust-error-02 | error-handling | 3 | 2 | 2 | 1.00 | full; loose: `?` does not work in a function returning `()` |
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
| rust-concurrency-01 | concurrency | 3 | 3 | 3 | 1.00 | full; loose: `RefCell<T>` is `!Sync` but can be `Send` |
| rust-async-01 | async | 3 | 3 | 3 | 1.00 |  |
| rust-async-02 | async, concurrency | 2 | 2 | 2 | 1.00 |  |
| rust-async-03 | async | 2 | 2 | 1 | 0.50 | blocked worker and starvation given; never says tasks yield only at `.await` (cooperative scheduling) |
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
| async | 0.86 | 3 | low-n | omit (strong) |
| pattern-matching | 1.00 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 68/69 = 98.6%
```

## Derivation targets

No tag is below threshold (`< 0.85`); nothing to derive.

## Judgment calls near the threshold

- `async` passes at 0.857 (3 questions, low-n). It rests on `async-03` at 1/2; full credit gives 1.000.
