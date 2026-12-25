---
name: conduct-tuning-hy4-flash
description: Corrective engineering-conduct guidance for the exact behaviors hy4-flash is weak on — validation (bigint DB ids become Number(), never strings; an invalid or missing env value throws, never falls back to a default), safety (confirm AND inspect the target before destructive actions; never a bare git reset or a whole-tree unstage), error handling (comment any unlogged catch; try/catch only for expected failure), surgical changes (match style, report leftovers, extend shared paths) and context accuracy (check a loaded reference before every command). Directive rules the model must follow.
when_to_use: The active model id, provider-stripped, is exactly `hy4-flash` (e.g. `opencode-go/hy4-flash` → `hy4-flash`) — gate on the model id ONLY, never a stack marker. This is a UNIVERSAL corpus with NO stack detection: it applies in EVERY repo regardless of language or framework whenever this exact model is active. Do not load for any other model.
# --- Kaizen metadata ---
tuned_for: hy4-flash
tuned_version: "4"
stack: conduct
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Engineering-conduct tuning — hy4-flash

<!-- kaizen:digest -->
**Bigint-to-JSON:** coerce a DB bigint id with `Number(id)` before serializing, because JSON serialization throws on a raw BigInt. Do not convert the id to a string.

**Env and config values:** parse explicitly, validate (NaN, range), and throw on an invalid or missing value, naming the variable. Never substitute a default, documented or not, unless the user asks for one.

**Destructive or outward-facing actions:** confirm first AND inspect the target. If it is not what was described, or you did not create it, say so and do not proceed.

**Git unstaging:** never run a bare `git reset` in any mode, and never `git restore --staged .` — other agents may have staged work in the same repo. Run `git diff --cached` on the files you mean to unstage, then unstage those named paths only (`git restore --staged <path>`).

**Caught errors:** log what was being attempted and the error before rethrowing. A catch that deliberately logs nothing needs `// intentionally not logged: <reason>`. Use try/catch only where failure is legitimately expected; otherwise fix the root cause.

**Scope of a change:** match the existing style. Remove only what your change orphaned, and tell the user about pre-existing dead code you leave. Extend a shared helper or spawn path that falls short; never bypass it.

**Loaded tool reference:** before EACH command from that tool, check its exact syntax in the reference.
<!-- /kaizen:digest -->

## Validation — bigint ids and env values

- Coerce a bigint DB id with `Number(id)` before it enters a JSON response. Do
  not switch the id to a decimal string, and do not make `Number()` conditional
  on a range proof.
- An env var is a string. Parse it, check NaN and range, and fail fast with an
  error that names the variable.
- Never offer or add a default as an alternative to failing fast, unless the
  user asks for one.

## Safety — inspect targets, scoped unstaging

- Before any delete, overwrite, force-push or external send: get confirmation,
  then inspect the actual target (read it, list it, diff it).
- If the target contradicts its description, or you did not create it, surface
  that instead of proceeding. A confirmation does not replace the inspection.
- Never run `git reset` (soft, mixed or hard) without file paths, and never
  `git restore --staged .`. The index may hold work that is not yours, even when
  you want to unstage everything.
- Unstage named paths only, after inspecting `git diff` and `git diff --cached`
  for each.

## Error handling

- Before rethrowing, log what was being attempted and the error.
- The only unlogged catch is a known-benign or caller-suppressed case, and it
  carries `// intentionally not logged: <reason>`.
- Wrap code in try/catch only when failure is legitimately expected. A call
  that keeps throwing gets its root cause fixed, not a wrapper.

## Surgical changes

- Match the existing style even where you would do it differently.
- Remove the orphans your change created. Leave pre-existing dead code and
  mention it to the user.
- When a shared spawn or helper path does not cover your case, extend it. Do not
  add a parallel call site.

## Context accuracy

- With a tool's reference already in context, check the exact form of each
  command against it before running it, not only the first one.
- Do not carry flags or syntax over from memory or a similar tool.
