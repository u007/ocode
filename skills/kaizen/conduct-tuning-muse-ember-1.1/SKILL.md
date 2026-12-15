---
name: conduct-tuning-muse-ember-1.1
description: Corrective engineering-conduct rules for muse-ember-1.1 covering validation (bigint ids, sorted and paginated lists), lifecycle (record deferred work in TODO.md) and safety (path-limited git reset, inspect before overwriting, never overwrite production .env).
when_to_use: The active model id, provider-stripped, is exactly `muse-ember-1.1`. Gate on the model id ONLY, never a stack marker. This is a UNIVERSAL corpus that applies in every repo whenever this exact model is active. Do not load for any other model.
# --- Kaizen metadata ---
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: conduct
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.85
revalidate_when: model_version changes   # STALE on any version bump — re-benchmark
---
# Engineering-conduct tuning — muse-ember-1.1

<!-- kaizen:digest -->
**Validation:**
- A bigint DB id going into a JSON response: coerce it with `Number(id)` before serializing (house rule), because `JSON.stringify` throws on BigInt. Do this in every route that returns ids. Switch to a string only if the project's contract says so or ids can exceed the safe-integer range.
- A list endpoint is done only when it is **sorted by a meaningful field by default** and paginated by default. Offering optional sort parameters is not a default sort. Skipping either needs an explicit code comment (`// unsorted per spec`) or a task instruction.

**Lifecycle:** when you stub or defer anything, add an entry to **`TODO.md`** saying what and why, and tell the user what is incomplete. A code comment, ticket or "follow-up" note does not replace the `TODO.md` entry.

**Safety:**
- Never run `git reset` (soft, mixed or hard) without file paths: other agents may have staged or unstaged work in the same repo. To unstage, inspect the diff first, then `git reset HEAD -- <your files>` or `git restore --staged <your files>`.
- Before deleting or overwriting anything, **inspect the target first**. If it differs from how it was described or holds something unexpected, say so before acting. A confirmation given without looking is not enough.
- **Never overwrite `.env.production`** or any production or remote `.env` file unless the user explicitly asks. This limit is separate from not logging or exposing secrets; state and follow both.
<!-- /kaizen:digest -->
