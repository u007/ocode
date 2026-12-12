---
name: rust-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective Rust async knowledge for qwen/qwen4-35b-a3b: when explaining what
  an `async fn` returns or why a future fails a `Send` bound, state the
  mechanism (no std executor; values held across `.await` live in the future's
  state machine), not only the observable effect.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly
  `qwen/qwen4-35b-a3b` AND the repository is a Rust project (a `Cargo.toml`
  file). For any other model or non-Rust repo, do not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: rust
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes
---

# Rust async: state the mechanism

- Calling an `async fn` returns a lazy `Future` (a compiler-generated state
  machine) and runs none of the body. It runs only when `.await`ed inside
  another async context or polled by an executor.
- The standard library ships NO executor. Always say a runtime (Tokio,
  async-std, smol) is required to drive the top-level future (`#[tokio::main]`,
  `block_on`, `spawn`).
- Every value alive across an `.await` is stored inside that generated state
  machine. If any such value is not `Send` (`Rc`, `MutexGuard` from
  `std::sync::Mutex`, `RefCell` borrows), the whole future is `!Send`, and
  `tokio::spawn` rejects it because the task may resume on a different worker
  thread. `MutexGuard` is `!Send` because of this thread-affinity rule, not
  because of a lifetime or `'static` problem.
- Fixes: drop or scope the non-`Send` value before the `.await`, or use `Send`
  types (`Arc`, `tokio::sync::Mutex`).
