---
name: rust-tuning-muse-ember-1.1
description: >
  Corrective Rust async knowledge for muse-ember-1.1: state why a runtime is mandatory and why blocking a task stalls others, not only the observable effect.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves to
  exactly `muse-ember-1.1` AND the repository is a Rust project (a `Cargo.toml` file). For any other model
  or repository, do not load.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: rust
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.85
revalidate_when: model_version changes
---
# Rust corrections for muse-ember-1.1

<!-- kaizen:digest -->
**Rust async — state the mechanism, not only the effect:**
1. **`std` ships no executor.** It defines `Future`, `Poll`, `Context` and `Waker`, but nothing that drives a future to completion. Say so explicitly; that is why a runtime (Tokio, async-std, smol, `futures::executor::block_on`) is required.
2. **Async tasks are cooperatively scheduled: a task yields only at an `.await` that returns `Pending`.** Blocking calls and CPU loops never yield, so the worker thread cannot poll other tasks. Name this cause, then the fix.
<!-- /kaizen:digest -->

## async: the standard library has no executor

- An `async fn` call returns an inert `Future`. `.await` only composes it into
  an outer future; the top-level future needs an executor to poll it.
- State that `std` provides no executor. Naming Tokio as "an option" is not
  enough: a third-party or hand-written executor is mandatory.

## async: blocking breaks cooperative scheduling

- The runtime cannot preempt a task. It regains the worker thread only when the
  task's `poll` returns, which happens at an `.await` that is not ready.
- `std::thread::sleep`, synchronous I/O and long CPU loops never reach that
  point, so every task queued on that worker stalls.
- Fix: async equivalents (`tokio::time::sleep(..).await`) for waiting,
  `spawn_blocking` or a dedicated pool for blocking or CPU-bound work.
