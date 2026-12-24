---
name: conduct-tuning-hy4-flash
description: Corrective engineering-conduct guidance for the exact behaviors hy4-flash is weak on — validation (bigint DB ids become Number(), never strings; an invalid or missing env value throws, never falls back to a default) and safety (confirm AND inspect the target before destructive actions; never a bare git reset or a whole-tree unstage). Directive rules the model must follow.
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
