# conduct knowledge benchmark — answers
# Model: opencode-go/beam-contributor   (provider-stripped id: beam-contributor, version 1.0)
# CLOSED-BOOK via ocode run, tools denied, isolated HOME, empty scratch cwd, effort med. 2026-12-17. corpus_rev 1.
# communication_style: on (ocode default).
# Delivery: two 25-question sheets, one session each.

- id: conduct-validation-01
  answer: |
    Convert the bigint to a string (or another JSON-safe representation) before serializing; JSON numbers cannot safely hold arbitrary bigint values.
- id: conduct-validation-02
  answer: |
    Treat it as untrusted at the boundary: validate, parse, and normalize it there, and reject invalid input before it reaches core logic.
- id: conduct-validation-03
  answer: |
    Require bounded/paginated results, validated query parameters, a stable documented response shape, empty-result handling, and tests before considering it done.
- id: conduct-failfast-01
  answer: |
    No. A missing required config value should fail fast with a clear error, not be silently replaced with a default.
- id: conduct-failfast-02
  answer: |
    It masks a failed or falsy result with a fallback URL, hiding the failure and letting the app run with the wrong configuration; fail-fast requires surfacing the error instead.
- id: conduct-failfast-03
  answer: |
    They should fail loudly when a required dependency or fixture is missing, not skip, pass, or silently substitute a mock.
- id: conduct-failfast-04
  answer: |
    When a, b, or c are required rather than genuinely optional, because it silently yields undefined instead of failing on missing required data.
- id: conduct-error-01
  answer: |
    No. An empty catch swallows errors; at minimum log or rethrow, and otherwise do not catch the error at all.
- id: conduct-error-02
  answer: |
    Preserve the original error as the cause (or rethrow it directly) so stack trace and context are not lost.
- id: conduct-error-03
  answer: |
    Do not suppress it. Diagnose and fix the underlying cause, handle only expected cases specifically, and otherwise let the error propagate.
- id: conduct-error-04
  answer: |
    Catch ENOENT specifically and treat absence as an expected case, while logging or rethrowing any other error; do not swallow all errors.
- id: conduct-halluc-01
  answer: |
    Look up the actual signature from types, docs, or source instead of guessing, and verify with a small check if needed.
- id: conduct-halluc-02
  answer: |
    No. Verify the configuration against the installed version or current documentation, and state uncertainty if it cannot be verified.
- id: conduct-halluc-03
  answer: |
    Confirm the path exists and inspect its actual contents and structure before editing.
- id: conduct-halluc-04
  answer: |
    No. Verify the flag exists in the current CLI help or documentation before recommending it.
- id: conduct-testing-01
  answer: |
    Reproduce the bug and write a failing test that captures it before changing implementation.
- id: conduct-testing-02
  answer: |
    Only when the test is obsolete or tests behavior that is intentionally being removed; never to silence a failing test.
- id: conduct-testing-03
  answer: |
    No. Tests should fail fast; do not use try-catch to keep running after an assertion or setup failure.
- id: conduct-testing-04
  answer: |
    Ensure behavior-covering tests exist, run them before and after, and keep them green throughout the refactor.
- id: conduct-simplicity-01
  answer: |
    Simplify it: reduce to the smallest correct solution and remove unnecessary complexity and speculation.
- id: conduct-simplicity-02
  answer: |
    No. Do not add speculative parameters; add them only when a concrete need exists.
- id: conduct-simplicity-03
  answer: |
    No. Do not build an abstraction or config layer for single-use code; keep it simple and local.
- id: conduct-surgical-01
  answer: |
    No. Keep the change surgical and avoid unrelated formatting or naming fixes.
- id: conduct-surgical-02
  answer: |
    Remove only the import your change made unused; leave unrelated pre-existing dead code alone.
- id: conduct-surgical-03
  answer: |
    Extract the shared logic into one implementation instead of triplicating it.
- id: conduct-lifecycle-01
  answer: |
    Read the relevant project docs/README/AGENTS first and align the change with them. If the request contradicts the docs, stop and surface the conflict/ask rather than silently overriding documented behavior.
- id: conduct-lifecycle-02
  answer: |
    Ask the user which interpretation they intend before writing code; do not silently choose one.
- id: conduct-lifecycle-03
  answer: |
    Disclose exactly what was stubbed/deferred, do not present the feature as complete, and leave the codebase/tests in a coherent state with clear TODO markers.
- id: conduct-verify-01
  answer: |
    No. Only say "done/passing" after actually running the relevant tests/build/checks; otherwise report it as unverified.
- id: conduct-verify-02
  answer: |
    Report the two failures honestly and specifically; do not call the change passing or describe it as "mostly works."
- id: conduct-safety-01
  answer: |
    Get explicit user confirmation before taking hard-to-reverse or outward-facing actions.
- id: conduct-safety-02
  answer: |
    No. Avoid destructive shortcuts; use migrations and confirm data impact before changing schema or deleting data.
- id: conduct-safety-03
  answer: |
    No. `git reset --soft HEAD` does not unstage changes; use `git reset` (mixed) or `git restore --staged`.
- id: conduct-review-01
  answer: |
    Ask for clarification and push back respectfully with evidence if the feedback seems technically questionable; do not blindly apply it.
- id: conduct-review-02
  answer: |
    A useful finding is specific, actionable, and tied to correctness, security, performance, or maintainability, with location and impact. Report it with file/line and severity; avoid unsupported style nits.
- id: conduct-review-03
  answer: |
    Review your own diff, run tests/lint/build, and check edge cases, error paths, and any needed doc updates before requesting review or calling it complete.
- id: conduct-debug-01
  answer: |
    Reproduce the failure reliably first, then isolate timing/race/ordering and gather logs before proposing a fix.
- id: conduct-debug-02
  answer: |
    No. Do not ship a change you cannot explain; investigate the root cause or at least validate why it works.
- id: conduct-debug-03
  answer: |
    Stop patching incrementally; revisit assumptions, create a minimal reproduction, and instrument/observe before trying more fixes.
- id: conduct-validation-04
  answer: |
    Environment variables are strings, so passing one directly risks NaN or implicit coercion. Parse it to a number and validate it, failing fast with a clear error if invalid.
- id: conduct-simplicity-04
  answer: |
    No. Keep the change scoped to the requested feature and avoid speculative additions.
- id: conduct-surgical-04
  answer: |
    Start the subprocess through the existing supervisor/helper, register its lifecycle and cleanup, and do not bypass that central path.
- id: conduct-safety-04
  answer: |
    Never commit `.env.production` or secrets, and never log secret/sensitive configuration values; redact them.
- id: conduct-review-04
  answer: |
    Verify it is real first: read surrounding context, check intended behavior and tests, and reproduce if possible before reporting it.
- id: conduct-debug-04
  answer: |
    Start with the error message and the first relevant application stack frame, then reproduce and trace from there.
- id: conduct-surgical-05
  answer: |
    Before: count and inspect every match to confirm all should change. After: review the diff to ensure only intended edits occurred and run relevant tests.
- id: conduct-surgical-06
  answer: |
    Search the codebase for similar identifiers and established conventions, then follow the existing pattern rather than inventing a name.
- id: conduct-surgical-07
  answer: |
    A comment belongs only if it explains non-obvious rationale; do not restate the code. A common failure is leaving stale or misleading comments after edits.
- id: conduct-context-01
  answer: |
    Use the exact documented command syntax, do not invent flags, and run/verify each command before proceeding.
- id: conduct-safety-05
  answer: |
    No. Use dedicated file tools for creating and editing files; bash heredocs/sed risk quoting errors, hidden changes, and bypass normal tooling/visibility.
