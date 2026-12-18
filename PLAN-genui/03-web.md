# 03 — Web/desktop

Deps: add `@json-render/core` and `@json-render/react` at `^0.24` to `web/package.json` (zod: check what json-render needs
against the repo's current zod; align, do not duplicate).

- `web/src/components/Chat/genui/catalog.ts`: components Card, Stack, Text, Heading, Input, Textarea, Select, Checkbox,
  Button, Table, MetricTile, Badge, Alert. Actions: `submit`, `cancel`, `open_link`. State via `$bindState`.
- `genui/registry.tsx`: render each against `web/src/components/ui` primitives. No `@json-render/shadcn`.
- `genui/GenUIView.tsx`: `JSONUIProvider` + `Renderer`. Validate the spec with `catalog.validate`; invalid → show an error
  card with the reason, never a blank view. `open_link` goes through `requestURLOpen`. No free-form handlers.
- `genui/GenUIAskDialog.tsx`: opened for pending asks with kind `ui`. Reuse `ScopedDialog` as `QuestionDialog` does.
  Submit posts the state object through `submitQuestionAnswers`. Hide/cancel reuse the question actions.
- Types `api/types.ts`: add `kind`, `spec`, `hook` to the question prompt; answer value allows an object for `ui`.
- `stores/chatStore.tsx`, `lib/sessionEvents.ts`, `hooks/useChat.ts`: no new events or reducers; only parse `kind`/`spec`.
- `ChatPanel.tsx`: `isSentinelToolContent` stays correct; render `ui_render` specs inline under the tool block; after an
  answered `ui_ask`, render the submitted summary and `hook.result_spec` if present, read-only.
- Typecheck with `bun check .` in `web/`.
