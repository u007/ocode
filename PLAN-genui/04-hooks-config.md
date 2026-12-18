# 04 — Hook config and runner

- Config key (user-level `ocodeconfig.json`): `ui.hooks.<name> = { command, timeout_seconds, cwd? }`. Name is `[a-z0-9_-]+`.
  Default deadline 30 s, hard cap 60 s (runHookProcess clamps at 60 s). Add the key to config types, validation and `.env.example` is NOT needed (no env var).
- Project-local `.ocode` hook entries are ignored unless the user config lists the project in an explicit enable list. Log a skip line.
- Runner: new small function in `internal/agent` or `internal/server` that builds on `plugins.runHookProcess`
  (stdin bytes, stdout capture, `context.WithTimeout`, `WaitDelay`, kill on cancel). Do NOT use `internal/hooks.runHook`.
  Export what is needed from `internal/plugins` instead of copying it.
- Stdin JSON: `{hook, session_id, project_root, tool_call_id, answers, spec_title}`. Stdout JSON:
  `{output?: string, result_spec?: object, error?: string}`. Non-JSON stdout → treated as `output` text, size capped.
  `result_spec` passes the same structural validator as tool specs. Non-zero exit → `hook.error`.
- Async: the runner is invoked from the continuation goroutine only. Hook code may call APIs freely; the UI shows
  "running…" via the existing turn-active state.
- Sandbox-mode and permission rules: hook commands are user-config trusted, like plugin hooks. State this in docs.
