---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: rust
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on rust

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates this scorecard —
> re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for short
> replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Closed-book run as reported to the grader: `ocode run -effort med`, isolated
`HOME`, every tool denied, one session per sheet, audited with no tool calls. The
system prompt still held ocode's communication style, bundled skill catalogue and
ocode-memory reference. Graded from `../answers/hy4-flash.md` (31/31 ids
present). A point is withheld when its concept is absent or the answer makes a
materially wrong claim about the same construct; calls marked "(judgment)" could
reasonably go the other way.

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| rust-ownership-01 | ownership | 3 | 2 | 2 | 1.00 |  |
| rust-ownership-02 | ownership | 2 | 3 | 2 | 0.67 | both originals stay valid (no move) but never states that `Copy` requires `Clone`: compound point withheld |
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
| rust-error-02 | error-handling | 3 | 2 | 2 | 1.00 |  |
| rust-error-03 | error-handling | 2 | 2 | 2 | 1.00 |  |
| rust-error-04 | error-handling, traits | 2 | 3 | 3 | 1.00 | aside: says the error type must be `'static` (the `Error` trait does not require it) |
| rust-iterators-01 | iterators | 3 | 2 | 2 | 1.00 |  |
| rust-iterators-02 | iterators, ownership | 2 | 2 | 2 | 1.00 |  |
| rust-iterators-03 | iterators | 2 | 2 | 2 | 1.00 |  |
| rust-iterators-04 | iterators | 2 | 2 | 2 | 1.00 |  |
| rust-smartptr-01 | smart-pointers | 2 | 2 | 2 | 1.00 | aside: "pointer-sized regardless of `T`" is false for `Box<dyn Trait>`/`Box<[T]>` |
| rust-smartptr-02 | smart-pointers, concurrency | 2 | 3 | 3 | 1.00 |  |
| rust-smartptr-03 | smart-pointers, borrowing | 3 | 3 | 3 | 1.00 |  |
| rust-smartptr-04 | smart-pointers, concurrency | 3 | 3 | 3 | 1.00 |  |
| rust-concurrency-01 | concurrency | 3 | 3 | 2 | 0.67 | (judgment) Send and Sync definitions and bounds enforcement present, but lists `RefCell`/`Cell` with `Rc` as `!Send`/`!Sync` (they are `Send` when `T: Send`) and says `Arc` is `Send + Sync` when its contents are `Send` (it needs `T: Send + Sync`): Send point withheld |
| rust-async-01 | async | 3 | 3 | 2 | 0.67 | lazy future and need for an executor present; never states that the standard library ships none |
| rust-async-02 | async, concurrency | 2 | 2 | 2 | 1.00 |  |
| rust-async-03 | async | 2 | 2 | 2 | 1.00 |  |
| rust-match-01 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| rust-match-02 | pattern-matching | 2 | 2 | 2 | 1.00 |  |
| rust-match-03 | pattern-matching, borrowing | 2 | 2 | 2 | 1.00 |  |
| rust-match-04 | pattern-matching | 1 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| ownership | 0.926 | 4 | ok | omit (strong) |
| borrowing | 1.000 | 5 | ok | omit (strong) |
| lifetimes | 1.000 | 4 | ok | omit (strong) |
| traits | 1.000 | 5 | ok | omit (strong) |
| error-handling | 1.000 | 4 | ok | omit (strong) |
| iterators | 1.000 | 4 | ok | omit (strong) |
| smart-pointers | 1.000 | 4 | ok | omit (strong) |
| concurrency | 0.900 | 4 | ok | omit (strong) |
| async | 0.857 | 3 | low-n | omit (strong, low-n) |
| pattern-matching | 1.000 | 4 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 66.33 / 69 = 96.1%
```

## Derivation targets

Tags below threshold (`< 0.85`): **none**. No
`derived/rust.hy4-flash.SKILL.md` is created for this evaluation. `async` is the
closest (0.857, 3 questions, low-n).
