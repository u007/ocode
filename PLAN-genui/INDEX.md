# PLAN-genui — model-composed UI with answer hooks (web/desktop)

Goal: the LLM composes UI (json-render spec) in the web/desktop chat, can ask the
user through it (blocking ask), and an async, config-defined command hook runs on
the submitted answer before the result reaches the model / is rendered.
Source sketch: ~/Downloads/genui-start (json-render catalog/registry).

## Decisions (user, 2026-12-15)
- Spec format: json-render flat spec (`root`, `elements`, `state`), catalog-constrained.
- Answer flow: blocking ask like `question` (turn ends on a sentinel; answer resumes it).
- Hook: shell command defined in config, JSON on stdin, JSON on stdout, deadline, async.
- Scope: web/desktop vertical slice. TUI renderer goes to TODO.md.

## Design (from advisor review)
1. ONE ask pipeline, kind-tagged (`question` | `ui`). No cloned handlers.
   Reuse `POST /api/questions` (+`/cancel`), `pending_asks`, SSE `question`,
   202 + background continuation, busy-503, dismiss-on-type, advisor/goal gates.
2. Spec lives in tool-call ARGUMENTS (`ui_render`, `ui_ask`). Web reads it from the
   assistant message's tool call. No new Message field, no side channel.
3. Hook runs inside the continuation goroutine: after the 202, before the row
   rewrite and Step. Never under `as.mu` or `h.mu`.
4. The model only NAMES a hook; the command comes from config. Project-local
   hook config runs only with an explicit user-level enable.
5. Renderer registers the catalog against ocode's own `components/ui` (Radix, Tailwind 3),
   not `@json-render/shadcn`. Pin `@json-render/core` and `@json-render/react` at `^0.24`.
6. Go tool description is a static literal. A test fails if it drifts from the TS catalog.

## Parts (each self-contained)
- 01-go-tools.md        tools, sentinel, kind tag, static schema
- 02-server.md          parse/pending/answer generalisation, answer validation, hook runner
- 03-web.md             types, store, SSE, renderer, dialog, inline result view
- 04-hooks-config.md    config shape, trust rule, spawn path
- 05-exclusions.md      places the tool must NOT reach or be answered from
- 06-docs-tests.md      docs page, CLAUDE.md block, test list, TODO.md entries

## Order
01 → 02 (run `handler_questions_test.go` after generalising, before any ui code) → 04 → 03 → 05 → 06.
Pause signal: if generalising breaks the existing question tests in ways that need rewrites, stop and ask. Do not fall back to cloning.
