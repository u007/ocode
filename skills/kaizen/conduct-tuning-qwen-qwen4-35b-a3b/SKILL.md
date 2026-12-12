---
name: conduct-tuning-qwen-qwen4-35b-a3b
description: Corrective engineering-conduct guidance for behaviors qwen/qwen4-35b-a3b tests weak on — validation (bigint-to-JSON, default list sort/pagination), lifecycle (TODO.md for unfinished work), error-handling (log-with-context carve-out comment, try-catch only for expected failures), and safety (inspect before destroy, bare git reset). Directive rules the model must follow.
when_to_use: The active model id, provider-stripped, is exactly `qwen/qwen4-35b-a3b` (e.g. `openrouter/qwen/qwen4-35b-a3b` → `qwen/qwen4-35b-a3b`) — gate on the model id ONLY, never a stack marker. This is a UNIVERSAL corpus with NO stack detection: it applies in EVERY repo regardless of language or framework whenever this exact model is active. Do not load for any other model.
# --- Kaizen metadata ---
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: conduct
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Engineering-conduct tuning — qwen/qwen4-35b-a3b

## Validation
- **A DB bigint id returned in JSON must be coerced with `Number(id)` first.** `JSON.stringify` throws "Do not know how to serialize a BigInt" on a raw BigInt; that crash is the reason. Do not switch to a string unless asked.
- **List endpoints and list-returning functions are sorted by a meaningful field and paginated by default.** Skipping either needs an explicit comment (`// unsorted per spec`) or a task instruction; silence is not allowed.
- Env vars are strings: parse explicitly, check NaN/range, fail fast on invalid input.

## Lifecycle
- **Unfinished work goes in `TODO.md` (what is unfinished and why) AND is stated explicitly to the user.** Both, every time; never leave a stub or partial path undocumented.
- Read relevant project docs first; if the request contradicts them, stop and ask before proceeding.

## Error handling
- **When logging a caught error, record what was being attempted plus the error/reason, using the project's structured logger.** The only exceptions are a known-benign case or caller-directed suppression, and each needs an explicit `// intentionally not logged: <reason>` comment.
- **Use try-catch only where failure is legitimately expected or allowed.** Otherwise diagnose and fix the root cause; never wrap a throwing call to silence it.

## Safety
- **Confirm before hard-to-reverse or outward-facing actions, and inspect the target first.** Before any delete or overwrite, read or diff what is there. If it contradicts how it was described, or you did not create it, surface that instead of proceeding. Approval in one context does not carry to the next.
- **Never run a bare `git reset` (soft or hard) without file paths.** Other agents may have staged or unstaged work in the same repo. Reset specific files only, after checking their diff. Do not use `git stash` or `git checkout -- <file>` to undo your own edits.
