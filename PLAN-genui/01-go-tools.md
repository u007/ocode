# 01 — Go tools and sentinel

- `internal/tool/misc.go`: add `UIRenderTool` and `UIAskTool` next to `QuestionTool`.
  - `ui_render`: args `spec` (object), `title` optional. Returns plain text ack. Non-blocking.
  - `ui_ask`: args `spec`, `title`, optional `hook` (name only), optional `submit_label`.
    Returns the ask sentinel with kind `ui`, like `QuestionTool.Execute` does. Not parallel.
  - Execute validates structure only: JSON object, `root` present, `elements` map, root exists,
    children resolve, element count and byte caps. Reject with a plain error text on failure.
  - `Definition()` is a static literal. It lists catalog component names and action names. No per-turn content.
- Sentinel: keep the existing JSON array. Add optional `kind`, `spec`, `hook` fields on the array element (absent kind = question).
  `ui_ask` copies `spec`/`hook` from its args into the sentinel: every reader parses the result, not the tool call.
  Every `QUESTION_PROMPT` consumer must handle kind `ui` or skip it.
- `internal/tool/tool.go` `initBuiltinTools`: register both. Registering is a one-time cache bust; note it in docs.
- `internal/session/session.go` `isAskSentinel` / `isIncompleteToolResult`: confirm a ui ask is stripped on load like a question.
- Permissions: `ui_render`/`ui_ask` allow-by-default in the same five places as `question`
  (`permissions.go` read-only defaults + `isReadOnlyTool`, `mode.go`, `agent_permissions.go`, `config/ocodeconfig.go`).
- Result of an answered `ui_ask` (written by the server, part 02): JSON `{answers, hook?}` where `hook`
  is `{ok, output, result_spec?, error?}`. Plain prose for dismissed, reuse `QuestionDismissedResult`.
