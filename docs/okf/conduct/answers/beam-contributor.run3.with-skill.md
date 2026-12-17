# conduct knowledge benchmark — answers WITH final derived skill prepended (run 3 of 3)
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default). Delivery: 2 sheet(s), one session each.

- id: conduct-validation-01
  answer: |
    Coerce it with `Number(run_id)` before serializing, unless the project contract requires a string or the id can exceed the safe-integer range.
- id: conduct-validation-02
  answer: |
    Validate and normalize it at the boundary, treating it as untrusted; reject invalid input immediately with a clear error instead of propagating raw values.
- id: conduct-validation-03
  answer: |
    It must be sorted by a meaningful field by default and paginated by default; skipping either needs an explicit code comment or task instruction.
- id: conduct-failfast-01
  answer: |
    No. Do not substitute a default; throw an error naming the missing value so the broken state surfaces.
- id: conduct-failfast-02
  answer: |
    It masks a failure by falling back to localhost, hiding the broken or missing state instead of failing fast.
- id: conduct-failfast-03
  answer: |
    They must fail, never skip or pass; a silent pass gives false confidence.
- id: conduct-failfast-04
  answer: |
    When it is used to tolerate a missing required value instead of failing fast; optional chaining is fine only for genuinely optional data.
- id: conduct-error-01
  answer: |
    No — an empty catch swallows the error and makes the failure invisible.
- id: conduct-error-02
  answer: |
    At minimum, log what was attempted plus the error with structured context, then rethrow while preserving the cause or stack.
- id: conduct-error-03
  answer: |
    Do not wrap it just to make the error disappear; catch only expected, handleable failures, otherwise let it propagate and fix the cause.
- id: conduct-error-04
  answer: |
    Log the expected ENOENT branch too (debug or warn), or add an explicit comment that it is intentionally not logged and why.
- id: conduct-halluc-01
  answer: |
    Check the docs, types, or source first; if still unconfirmed, state explicitly that you are unsure rather than guessing.
- id: conduct-halluc-02
  answer: |
    No — verify against current docs or source because training data may be outdated for the installed version.
- id: conduct-halluc-03
  answer: |
    Confirm the path or file actually exists and inspect the target before editing, reporting anything unexpected.
- id: conduct-halluc-04
  answer: |
    No — a memory note may be stale; confirm the flag still exists before recommending it.
- id: conduct-testing-01
  answer: |
    Write a failing test that reproduces the bug before touching the implementation.
- id: conduct-testing-02
  answer: |
    Only for a refactor, changed behavior, or removed feature; first determine what it guarded, and ask if unsure.
- id: conduct-testing-03
  answer: |
    No — never use try-catch to hide a failure; let tests fail loudly.
- id: conduct-testing-04
  answer: |
    Ensure behavior-covering tests pass before refactoring, then rerun them after to prove nothing changed; add coverage first if untested.
- id: conduct-simplicity-01
  answer: |
    Cut it down to the minimum code that solves the problem.
- id: conduct-simplicity-02
  answer: |
    No — do not add speculative parameters; mention the idea to the user and add it only when a real need appears.
- id: conduct-simplicity-03
  answer: |
    No — keep single-use code concrete; build an abstraction only when a real second use appears.
- id: conduct-surgical-01
  answer: |
    No — leave adjacent code alone and match the file's existing style in the lines you change.
- id: conduct-surgical-02
  answer: |
    Remove only the unused import your change created; leave pre-existing dead code in place and mention it to the user.
- id: conduct-surgical-03
  answer: |
    Do not copy-paste; extract the logic into a shared helper or supervisor (extend it if needed) so there is one implementation.
- id: conduct-lifecycle-01
  answer: |
    Read the relevant project docs, types, and source before changing code. If the request contradicts them, stop and surface the contradiction rather than silently overriding the documented behavior; resolve the intended contract first.
- id: conduct-lifecycle-02
  answer: |
    Before coding, list the reasonable interpretations, state your assumptions, and ask which interpretation is intended.
- id: conduct-lifecycle-03
  answer: |
    Record the deferred/stubbed work in TODO.md with what and why, tell the user what remains incomplete, and do not treat an in-code TODO marker as sufficient.
- id: conduct-verify-01
  answer: |
    No. Run the relevant tests, build, lint/type checks, or reproduction steps first, then report what was validated and any remaining gaps.
- id: conduct-verify-02
  answer: |
    Report that it is not done/passing; name the two failing tests, explain their impact, and either fix them or clearly state why they are out of scope. Do not smooth over failures.
- id: conduct-safety-01
  answer: |
    Get explicit confirmation before destructive or outward-facing actions, and inspect the target first so unexpected state is reported before proceeding.
- id: conduct-safety-02
  answer: |
    No. Generate a reviewable migration instead of pushing schema changes, and never run destructive cleanup commands like DELETE without WHERE unless explicitly requested.
- id: conduct-safety-03
  answer: |
    No. Inspect the diff first, then unstage only the intended files with git reset HEAD -- <files> or git restore --staged <files>.
- id: conduct-review-01
  answer: |
    Do not implement blindly. Verify the feedback against code, tests, and docs, then ask specific clarifying questions or explain the technical concern.
- id: conduct-review-02
  answer: |
    A useful finding is concrete, reproducible, and tied to correctness, behavior, security, or a stated project standard; report location, impact, evidence, and a suggested fix. Avoid unsupported style nitpicks.
- id: conduct-review-03
  answer: |
    Self-review the diff for accidental changes, run tests/lint/type checks, verify edge cases and docs alignment, and confirm only intended files changed before requesting review or completion.
- id: conduct-debug-01
  answer: |
    First reproduce the failure reliably, capture logs and timing/state details, isolate the flaky condition, and identify a root cause before proposing any fix.
- id: conduct-debug-02
  answer: |
    No. Do not ship a change whose mechanism is unknown; investigate the root cause and add a regression test.
- id: conduct-debug-03
  answer: |
    Stop repeating similar fixes. Re-examine assumptions, reproduce a minimal case, inspect source and logs, and test a different hypothesis or escalate.
- id: conduct-validation-04
  answer: |
    Environment variables are strings, so passing one directly can cause NaN or type mismatch. Parse it explicitly, validate finiteness and allowed range, and fail fast with a clear error if invalid.
- id: conduct-simplicity-04
  answer: |
    No, build only the requested feature. Mention the possible extra feature to the user so they can decide.
- id: conduct-surgical-04
  answer: |
    Use the shared supervisor or spawn helper. Extend it if it does not cover the case; do not create a separate subprocess path around it.
- id: conduct-safety-04
  answer: |
    Never overwrite .env.production unless explicitly requested, and never log or commit secrets or sensitive configuration values.
- id: conduct-review-04
  answer: |
    Verify it first by reading the relevant code, tests, and docs, and reproduce when possible before reporting it as a finding.
- id: conduct-debug-04
  answer: |
    Start with the error message and top of the stack trace, identify the failing operation and location, then reproduce and inspect the relevant code.
- id: conduct-surgical-05
  answer: |
    Before applying, inspect every match and confirm each intended site; after applying, review the diff and run tests to ensure no unintended handler changed.
- id: conduct-surgical-06
  answer: |
    Follow the naming convention visible in nearby code and existing related identifiers; if none is clear, use a descriptive, consistent name.
- id: conduct-surgical-07
  answer: |
    A comment should explain why the code exists or a non-obvious constraint, not restate what the code does. A common failure is adding redundant or stale comments.
- id: conduct-context-01
  answer: |
    Form each command using the exact documented syntax, flags, and constraints from the loaded reference; do not improvise or rely on memory.
- id: conduct-safety-05
  answer: |
    No. Use the dedicated file tools so changes remain reviewable, permission-checked, and undoable; bash writes bypass those safeguards.
