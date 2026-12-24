---
type: Concept
title: Generative UI ask (ui_ask / ui_render) and answer hooks
description: How the model composes a json-render UI in the web/desktop chat. ui_render shows a card without pausing the turn. ui_ask pauses the turn on a form and resumes it with the submitted state, after an optional answer hook from the user's own config runs. Covers the sentinel encoding, the interim row and hook placement, the terminal turn events, the ui.hooks config and its stdin/stdout contract, answer validation against $bindState pointers, the result vetting (redaction, guard, budget) on both the hook and no-hook paths, load-time recovery of stranded rows, the exclusions, the catalog drift guard, and the known limits.
resource: internal/tool/misc.go
tags:
  - genui
  - ui-ask
  - ui-render
  - hooks
  - questions
  - web
timestamp: 2026-12-24T05:46:43Z
---
# Generative UI ask (ui_ask / ui_render) and answer hooks

The model can compose a small interactive UI for the user. Two tools expose it:

- `ui_render` shows a card in the chat. It returns at once and never waits.
- `ui_ask` shows a form and blocks the turn until the user submits it, the same
  way the `question` tool does. The submitted state is the tool result. An
  optional **answer hook**, a shell command the user defined in their own
  config, can run on the answer before the model sees it.

The spec is a json-render flat spec. The model writes it in the tool call's
arguments, and the web renders it from there. No new message field carries it.
The renderer is web/desktop only. The TUI, headless `run`, scheduled runs,
`/btw`, ACP, `orchestrate`, Telegram and the judges never see these tools or
answer them (see Exclusions).

## Flow end to end

1. The model calls `ui_ask` with `spec`, and optionally `title`, `hook` and
   `submit_label`. `UIAskTool.Execute` validates the spec and the non-spec
   fields. It returns a `QUESTION_PROMPT:` sentinel row, so the turn pauses the
   same way a question does (`internal/tool/misc.go:516`-`551`).
2. The pending-ask scan reads the row through `parseAskEvent`, which yields a
   `QuestionEvent` whose single element has `kind: "ui"`
   (`internal/server/handler_questions.go:109`-`118`). The web mounts
   `GenUIAskDialog` only for that kind (`web/src/App.tsx:2887`,
   `web/src/components/Pulse/PulseAssistantWindow.tsx:814`).
3. The user submits. The client posts to `POST /api/questions` with
   `request_id` and the answers keyed by `$bindState` JSON pointer
   (`internal/server/server.go:822`).
4. `HandleAnswerQuestion` reads the kind from the transcript tail, never from
   the body (`internal/server/handler_questions.go:569`). A ui ask goes to
   `validateUIAnswers` (`internal/server/handler_ui_ask.go:253`), then either:
   - **no hook**: the answers are recorded through `recordUIAskResult` (with a
     nil hook, so no guard call), then the turn resumes through
     `resumeWithAnswer` (`handler_questions.go:340`); or
   - **hook named**: `startUIAskHook` runs the interim-row stage described
     below (`internal/server/handler_questions.go:578`-`582`).
5. The turn resumes through `publishAndContinue` (`handler_questions.go:356`),
   which hands the work to the continuation. The model's next step sees the
   answered tool result.

The handler returns `202` in both branches. Output comes over SSE, the same as
any question answer.

## Sentinel encoding

Both tools reuse the question sentinel, so every consumer that keys on the
prefix (`tool.UnansweredAsk`, the pending-ask scan, the transcript filters,
the advisor and goal gates) sees one ask family.

- **Pending row.** `QUESTION_PROMPT:\n` + a JSON array + `\n\nWAITING_FOR_USER_RESPONSE`.
  For `ui_ask` the array has exactly one element: `kind: "ui"`,
  `header` (the title), `options: []`, `spec`, and the optional `hook` and
  `submit_label` (`internal/tool/misc.go:532`-`537`). `ask_sentinel.go:21`-`27`
  is the predicate that makes it pending.
- **Question tool refuses ui fields.** A `question` call that sets `kind`,
  `spec`, `hook` or `submit_label` is an error (`internal/tool/misc.go:235`-`236`).
  A ui element can come only from `ui_ask`.
- **Question payload is unchanged.** The four ui fields are `omitempty`, so a
  question's bytes stay the same (`misc.go:125`-`132`).
- **Answered row.** `{"answers": {...}, "hook": {...}}`, or just
  `{"answers": {...}}` when no hook was named. The `hook` key is omitted in that
  case. Built by `finalizeUIAskResult` (`internal/server/handler_ui_ask.go:145`)
  and `uiAnswerResult` (`handler_ui_ask.go:105`), then vetted and budgeted by
  `recordUIAskResult` (`handler_ui_ask.go:128`; see Result recorded for the model).
- **`ui_render` leaves no sentinel.** It returns the constant
  `UI rendered in the chat.` (`misc.go:488`). It stays `Parallel()` and never
  pauses. The web draws the inline card only when the output equals that exact
  string (`web/src/components/Chat/TurnParts.tsx:700`), and reads the spec from
  the call's arguments (`TurnParts.tsx:701`).

Limits the model sees (`misc.go:259`-`266`): 200 elements, 64 KiB of spec, 200
bytes of title, 64 bytes of `submit_label`, and a hook name of 1-64 characters
from `a-z 0-9 - _`. `ValidateUISpec` (`misc.go:314`) checks shape and
vocabulary, and each failure is a plain error naming the element and the reason,
so the model can correct it:

- the element's `type` must be in `UICatalogComponents`;
- every action named under an element's `on` must be in `UICatalogActions`
  (an event value is one `{"action": ...}` object or a list of them);
- `ValidateUISpec` takes an optional `requireBinding` (`misc.go:314`):
  `ui_render` passes `false` (`misc.go:482`) and accepts literal values and
  unbound inputs; `ui_ask` passes `true` (`misc.go:526`) and requires every
  bindable input to carry a `$bindState`, since an unbound input's answer would
  be lost;
- a `$bindState` on a bindable prop must point at an initial state value of the
  right JSON kind: `Checkbox.checked` a boolean; `Select`, `TextArea` and
  `TextField` `value` a string. A pointer with no initial value, or a null one,
  is allowed.

It still does not check other props against the renderer's zod schemas; that is
the web's job (`validateGenUISpec`). The bindable-prop table is `uiBindableProps`
(`internal/tool/ui_state.go:92`). The pointer resolver is
`tool.ResolveUIStatePointer` (`internal/tool/ui_state.go:16`), and the server's
answer validation uses the same function, so the two cannot disagree on `~0`,
`~1` or array indexes.

## Spec binding rule ($bindState)

A `$bindState` never sits at the top level of `props`. It is nested inside the
component's bindable prop:

- `props.value.$bindState` — TextField, TextArea, Select (bound state is a
  string)
- `props.checked.$bindState` — Checkbox (bound state is a boolean)

A top-level `props.$bindState` is rejected on every component, bindable or not,
and the error tells the model which prop to move it into
(`checkUIElementBindings`, `internal/tool/ui_state.go:103`).

`ui_ask` calls `ValidateUISpec(spec, true)` (`misc.go:526`): a bindable input
with a missing prop or a literal value is rejected, because the user's answer
would otherwise be lost. `ui_render` calls `ValidateUISpec(spec, false)`
(`misc.go:482`), so literal values and unbound inputs are still accepted there
— nothing is submitted. The rule is also documented in the spec parameter's
description (`misc.go:441`).

The pointer must name an initial value of the right JSON kind in `state`; a
missing or `null` initial is allowed (`checkUIElementBindings`,
`internal/tool/ui_state.go:103`).

## Interim row, hook placement and turn events

The hook stage is a separate background stage. It does not run under `as.mu`,
and the answer's row is rewritten before the hook starts so the ask does not
look pending while the hook runs.

1. `startUIAskHook` (`internal/server/handler_ui_ask.go:305`) runs under `as.mu`,
   which it releases on every path. It reads `as.agent` under the lock and hands
   it to the stage. It rewrites the tail row to
   `tool.UIAnswerHookRunningResult` (`internal/tool/ask_sentinel.go:45`, set at
   `handler_ui_ask.go:322`), mirrors that to disk, broadcasts `question_resolved`,
   and records the hook in `h.askHooks` (`internal/server/handler.go:414`,
   registered at `handler_ui_ask.go:317`). A second hook in the same session is
   refused (`handler_ui_ask.go:311`-`315`).
2. The handler returns `202` (`handler_questions.go:582`). The hook runs in
   `spawnAskWork` with `held == nil` (`handler_ui_ask.go:335`,
   `internal/server/handler_ask_continuation.go:41`). Because `held` is nil,
   `spawnAskWork` does not unlock for this stage: the stage releases its own
   lock (see step 3). `runUIAskHookStage` (`handler_ui_ask.go:343`) sets
   `turnActive` and starts the heartbeat before the hook runs, so a user send
   is refused busy until the result is recorded.
3. `runUIAskHookStage` runs `runUIAskHook` with no lock held, then re-locks.
   `claimUIAskTail` retries `findPendingSession`
   (`internal/server/agent_session.go:1385`) every 250 ms for at most
   `uiAskRecordWait` (30 s, `handler_ui_ask.go:48`). It finds a session only
   while the ask is still in the trailing round. If that finds nothing but the
   session is in memory, `claimUIAskSession` (`handler_ui_ask.go:514`) looks it
   up by id and polls with `TryLock`, so the superseded case can still rewrite
   its row. A session that is in neither place is gone.
4. From the claim on, the stage owns `as.mu` (`handler_ui_ask.go:384`-`391`).
   A deferred `release` unlocks it on every path, including a panic. Each
   `release` is guarded by a flag, so the explicit calls and the defer never
   unlock twice. `uiAskClaimedHook` (`handler_ui_ask.go:392`) is a test seam
   that lets a test inject a panic right after the claim.
5. **Every return publishes a terminal turn event.** The stage announces
   `turn_started` at its top, and the web clears its running state only on a
   terminal event (`publishTurnError`, `web/src/lib/sessionEvents.ts:566`). The
   stage therefore ends each path with one of:
   - busy after `uiAskRecordWait` (`handler_ui_ask.go:403`-`407`): `turn_error`
     saying the result could not be recorded;
   - session gone (`handler_ui_ask.go:408`-`412`): `turn_error`;
   - superseded (`handler_ui_ask.go:415`-`423`): `loseSupersededUIAnswer`
     rewrites the interim row to the lost-result text (see below), the lock is
     released, then `turn_error`;
   - Stop arrived during the hook (`handler_ui_ask.go:424`-`437`): the row
     becomes `tool.ToolCancelledResult`, the model is **not** resumed, and the
     turn ends with `ErrTurnCancelled`, which carries `cancelled: true`.
6. If Stop did not arrive, the row becomes the recorded answered result (see the
   next section). `held` is cleared at `handler_ui_ask.go:451` immediately
   before `publishAndContinue` (`handler_ui_ask.go:452`), because the
   continuation owns the lock after that call.

**Superseded rows.** `loseSupersededUIAnswer` (`handler_ui_ask.go:459`) rewrites
the interim row to `tool.UIAnswerHookLostResult`
(`internal/tool/ask_sentinel.go:59`). The answers follow, redacted and budgeted
the same way as a recorded result, with no hook and so no guard call. The
rewrite goes through `rewriteAskResult`, so the disk mirror matches the
transcript. If the row is already gone, nothing changes.

**Busy rows.** When the lock stays busy for the whole wait, the stage cannot
rewrite the row: it has no lock. The row stays on the interim text in memory and
on disk, and the turn ends with `turn_error`. The next load recovers it (see
Load-time recovery). Nothing re-drives the model.

The web shows the interim text as its own line ("hook running") and the final
result read-only (`web/src/components/Chat/TurnParts.tsx:494`-`498`,
`GenUIAskResult.tsx`).

## Result recorded for the model

`recordUIAskResult` (`internal/server/handler_ui_ask.go:128`) runs the same
chain on both paths. The hook path passes the hook result; the no-hook path
passes nil. The order matches the Step dispatch site
(`internal/agent/agent.go:2630`-`2642`):

1. **Redact.** `finalizeUIAskResult` calls `Agent.ScanUIAskResult`
   (`internal/agent/ui_ask_result.go:32`). The answers and the hook result both go
   through `scanToolResult`, because secrets are masked on every path to a model.
   The masked text is then checked as JSON. If a secret span crossed a quote or
   brace and the result no longer parses, `maskUIJSON` decodes the original JSON
   and masks each string and key on its own (`maskJSONStrings`,
   `ui_ask_result.go:91`), then re-encodes it. The row therefore stays valid
   JSON. A redaction error is fatal: the row becomes `Error: ...`, the same as a
   tool error, and nothing is delivered unmasked.
2. **Guard the hook output.** This step runs only when a hook is named. The hook
   result is untrusted output. It is judged by the content-guard judge through
   `scanContentGuardSource` (`internal/agent/content_guard_typesafe.go:814`), with
   an explicit source labelled "ui form hook output". `ui_ask` is **not** a
   content-guard source in `contentGuardSourceFor`: that would mark every
   `ui_ask` dispatch and vet the `QUESTION_PROMPT` sentinel. When the judge flags
   the output, the hook block is replaced by `hook.error`
   (`uiHookWithheldError`, `handler_ui_ask.go:122`), the answers are kept, and the
   turn resumes. An answered form cannot pause on a content ask, because its
   continuation always steps. Withholding is therefore the fail-closed outcome,
   not the approve-or-deny dialog a tool result gets. The guard is absent when no
   judge is connected, as on every path.
3. **Budget.** `agent.TruncateToolResult` (`internal/agent/truncate.go:57`) applies
   the normal tool-output budget: 100 lines and 12000 characters. The full text
   stays in the tool-results cache. The model reads the truncated `Content`, and
   the web reads `DisplayContent`, which holds the whole row when a cut was made.

A hook output of 60 KB is therefore cut for the model, not delivered whole. A
no-hook answer is redacted and budgeted the same way, so a secret typed into a
plain form never reaches the model unmasked. Test coverage is listed under Tests.

## Load-time recovery

A row can be left as the interim text with no hook still running: the busy path
and a process that stopped mid-stage both do this. `session.recoverStrandedUIAnswers`
(`internal/session/session.go`) runs on every load, after
`removeIncompleteToolRequests`, at all three `loadFromDir` sites. It rewrites an
interim row that is not pending to `tool.UIAnswerHookLostResult`. It copies the
message slice only when a row actually changes.

The stored row is not rewritten on disk by the load. Two rows are one logical
row: `sameUnresolvedUIAnswer` (`internal/session/session.go`) treats the interim
and lost texts for one tool call as equal. `sameMessage` and the sqlite overlap
check (`internal/session/sqlitestore.go`, the `sameStoredMessage` call in the
overlap loop) both use it. A save from a session that loaded the recovered row
therefore does not conflict with the interim row on disk. `List()` does not
recover, because it does not build a transcript.

## Answer validation

`validateUIAnswers` (`handler_ui_ask.go:253`) runs before anything is recorded
or any hook runs.

- The body is at most 16 KiB and must be a JSON object (`handler_ui_ask.go:253`-`262`).
  An array body, which is what `question_answer` sends, fails here.
- Each key must be a bound path. The set is every `$bindState` pointer found
  anywhere inside any element's props, plus `/<key>` for each top-level state
  key (`uiBindingPaths`, `handler_ui_ask.go:203`).
- A `null` answer is accepted. Otherwise the answer's JSON kind must match the
  kind of the state value at that pointer. If the state is undefined or `null`,
  a string, number or bool is accepted (`handler_ui_ask.go:279`).
- Keys absent from the answer keep their state. Error messages name the pointer,
  never the value, because a form's values can be sensitive.

## Hook config: `ui.hooks.<name>`

Hooks are read from the **user's global** `ocodeconfig.json` only. The loader
`config.LoadUIHooks` reads that file on every answer, so an edit takes effect on
the next answer. JSONC comments are allowed (`internal/config/ui_hooks.go:76`-`100`).
Project files never contribute hooks: the loader does not read a `ui` section
from them.

```json
{
  "ui": {
    "hooks": {
      "save-prefs": {
        "command": "/usr/local/bin/save-prefs.sh",
        "timeout_seconds": 20,
        "cwd": "/Users/me/prefs"
      }
    }
  }
}
```

| Field | Rule (`internal/config/ui_hooks.go`) |
|---|---|
| name (key) | `ValidUIHookName`, lines 32-43: 1-64 characters of `a-z 0-9 - _`. The model's `hook` argument uses the same rule (`ValidUIHookName` in `internal/tool/misc.go:421`). |
| `command` | Required, non-blank (line 58). Run as `bash -c` on Unix (`internal/plugins/command_hook_unix.go:13`-`20`). |
| `timeout_seconds` | Default **30**, cap **60** (lines 15-18). Omitted or `0` means the default. Negative, or above 60, fails validation (line 61). |
| `cwd` | Optional. Must be absolute (line 64). Empty runs in the session's **project root** (`in.ProjectRoot`, `handler_ui_ask.go:563`), never the server's process directory. |

`ValidateUIHooks` runs over the whole map on every load, and it returns the first
problem in name order (lines 47-69). **One invalid entry makes every ui hook fail
until the file is fixed**: `runUIAskHook` returns the load error as `hook.error`
for any name.

### Process contract

The runner is `plugins.RunCommandHook` (`internal/plugins/command_hook.go:40`-`55`),
called from `runUIAskHook` (`handler_ui_ask.go:542`, the call at `:565`). Its
child is `execHookCommand` (`internal/plugins/sessionstart.go:291`-`315`).

- **stdin**: one JSON object, written once. Fields come from `uiHookStdin`
  (`internal/server/handler_ui_ask.go:86`-`93`):

  ```json
  {
    "hook": "save-prefs",
    "session_id": "ses_…",
    "project_root": "/abs/project",
    "tool_call_id": "call_…",
    "answers": { "/name": "Ada" },
    "spec_title": "Profile"
  }
  ```

  `answers` is keyed by the same `$bindState` pointers the form posted. The values
  are passed verbatim. Redaction does not apply here, because the hook is a local
  command the user configured. Its output is redacted and guarded before a model
  sees it.

- **stdout**: captured up to **64 KiB** (`uiHookOutputMaxBytes` is
  `tool.UISpecMaxBytes`, `handler_ui_ask.go:69`). Output past the cap is an error
  (`Truncated`, `handler_ui_ask.go:572`). After trimming, two forms are accepted
  (`handler_ui_ask.go:579`):
  - A JSON object whose text starts with `{` and parses. It may carry
    `output` (string), `result_spec` (a flat spec) and `error` (string). Unknown
    keys are ignored, so an object with none of them is an OK hook with empty output.
  - Anything else is taken as plain `output` text. A `{` that fails to parse
    also falls into this case.

- **stderr** is discarded. The child gets the parent environment plus `OCODE=1`
  (`command_hook.go:50`).
- **Exit code**: a non-zero exit records `hook "<name>" exited with code N`, and
  stdout is dropped. A timeout or cancel records `did not complete`.
- **Process group**: on Unix, cancel and timeout send `SIGKILL` to the whole
  group (`command_hook_unix.go:16`-`18`). `WaitDelay` is 2 s
  (`command_hook.go:51`, `sessionstart.go:215`).
- **result_spec**: a JSON `null` is the same as no `result_spec`
  (`handler_ui_ask.go:588`). Any other value is checked with `ValidateUISpec`
  (`handler_ui_ask.go:592`). A bad spec is dropped, and the error is appended as
  `result_spec rejected: …` (`handler_ui_ask.go:594`).
- `ok` is `error == ""` (`handler_ui_ask.go:597`). A hook that exits 0 but prints
  `{"error":"…"}` is therefore a failed hook.

### Hook failures

A hook failure is still a result. `hook.error` is set, and the turn resumes so
the model sees the failure. `runUIAskHook` (`handler_ui_ask.go:542`) returns every
failure as `hook.error`: a missing name, bad config, a non-zero exit, a timeout,
oversize output or a rejected `result_spec`. An unknown name is
`no hook named "x" is configured under ui.hooks`. A missing config means no hooks.

## Exclusions

Each row is a place these tools must not reach, or must not be answered from.

| Surface | Where | Mechanism |
|---|---|---|
| TUI | `internal/tui/model.go:2573` (in `getInitialTools`, `:2534`) | The TUI toolset calls `tool.DropUITools`. There is no renderer. |
| Headless `run` | `internal/runcli/run.go:249`-`259` | Drops `question`, then `tool.DropUITools`. |
| Scheduled (cron) runs | `internal/server/scheduler_runner.go:33` | `cronAgentTools` returns `tool.DropUITools(...)`. A cron run has no session to render a form. |
| `orchestrate` | `internal/cli/orchestrate.go:128` | `tool.DropUITools` on the parent agent's toolset. |
| ACP bridge | `internal/acp/bridge.go:57` | `tool.DropUITools`. ACP has no form renderer. |
| Telegram | `internal/telegram/bot.go:645`-`657` | `sendQuestionPrompt` sends one plain message pointing at the web app for a `kind: "ui"` event and registers no pending answer, so no list answer can follow. |
| `/btw` side query | `internal/agent/ask.go:30`-`34` | `BtwExcludedTools` lists both tools. It also feeds `AskLoopOptions.ExcludedTools`. |
| Sub-agents | `internal/agent/subagent.go:1275`-`1282` | `mainAgentOnlyTools`. |
| Auto-continue question judge | `internal/agent/autocontinue_question_typesafe.go:555` | Returns "ui forms are never answered by the question judge". |
| Server auto-continue | `internal/server/agent_session.go:2029`-`2032` | A ui tail returns no fire. |
| Parked child-question bridge | `internal/server/child_question_asks.go:342` | Refuses a parked entry whose event is `kind ui`. |
| Pulse `question_answer`, peer `question_answer`, `/rc` answer | `internal/server/pulse_tools_write.go:546` (`pulseQuestionAnswerTool`), `internal/server/handler_questions.go:503` | Refused by kind. `pendingAskIsUI` reads the ask's transcript row under the session lock. The kind check runs before the answer's shape check. A held lock is a retry, never a pass. |
| Advisor pending-ask scan | `internal/agent/advisor_pending_ask.go:36`-`46` | `messagesHavePendingAsk` uses `tool.UnansweredAsk`, which is kind-agnostic. A ui ask counts as pending. |

The headless list is one helper, `tool.DropUITools` (`internal/tool/misc.go:283`-`294`),
so a new builder that has no form renderer calls it rather than copying the filter.
It returns a new slice and never writes into its input, so a caller that keeps
the full toolset is unaffected.

Permission defaults are `allow` for both tools (`internal/config/ocodeconfig.go:1966`-`1967`).
The form is the gate, not a permission prompt. Both tools are also in the
read-only default list (`internal/agent/permissions.go:2069`, `:7904`) and in
the mode gate `gateToolCall` (`internal/agent/mode.go:181`).

## Catalog drift guard

The component and action vocabulary lives in two places. The Go source of truth
is `UICatalogComponents` and `UICatalogActions` (`internal/tool/misc.go:273`-`274`).
The model's description is built from them (`misc.go:441`-`449`), so it is
deterministic and cacheable. `ValidateUISpec` enforces the same two lists on
every spec, so a name the web would reject is refused before it is recorded.

The web catalog is `web/src/components/Chat/genui/catalog.ts`. The vitest file
`web/src/components/Chat/genui/catalog.drift.test.ts` reads `misc.go` by regex and
fails when the two lists differ in either direction. It checks components and
actions separately. This is a web test, not a Go test.

Actions are a closed set per view. `submit` runs only in ask mode. `open_link`
goes to the shared URL chooser (`web/src/components/Chat/genui/GenUIView.tsx:76`-`84`).
Read-only views disable inputs (`registry.tsx:4`-`7`).

## Tests

| File | Covers |
|---|---|
| `internal/tool/ui_tools_test.go` | Spec validation accepts and rejects; static, byte-stable `Definition()`; `ui_ask` emits one kind-ui element; bad hook name; `question` refuses ui fields. |
| `internal/tool/ui_validate_catalog_test.go` | `ValidateUISpec` rejects an unknown component type, an unknown action (alone or in a list), a top-level `$bindState`, and — when binding is required (ui_ask) — a bindable input with no `$bindState`; wrong-kind initials for Checkbox, TextField and Select bindings are rejected. With binding not required (ui_render) it accepts literal values and unbound inputs; it accepts null initials and the catalog's actions. `ResolveUIStatePointer` escapes and indexes; `TestUIAskExecuteAcceptsValidExample` runs `ui_ask` on the catalog example with `props.value.$bindState` and rating defaulting to `5`. |
| `internal/tool/drop_ui_tools_test.go` | `DropUITools` removes only the two ui tools, and `TestDropUIToolsLeavesInputUnchanged` checks that the input slice is not written into (the original code filtered in place). |
| `internal/agent/ui_tools_test.go` | A ui ask counts as pending in the advisor pending-ask scan; ui tools are main-agent-only and in `BtwExcludedTools`. |
| `internal/agent/ui_ask_result_test.go` | A flagged hook output is withheld and the answers kept; a clean one is delivered; no hook skips the judge; `ui_ask` is not a content-guard source; `TestScanUIAskResultKeepsValidJSONWhenMaskCutsFraming` (a URL with credentials at the end of a string, whose redaction span crosses `"}}`) keeps both answers and hook valid JSON and drops the secret. |
| `internal/config/ui_hooks_test.go` | Hook validation; the loader reads the global config only. |
| `internal/server/handler_ui_ask_test.go` | Sentinel carries spec, hook and kind; question payload unchanged; answer validation and kind match; no-hook resume; the hook runs off the lock and hides the pending ask; Stop kills the child and does not resume; runner outcomes; unknown hook name; a bad answer never reaches the hook; parked bridge refuses ui; judge never answers a form; a session lock held past the wait keeps the hook result and the turn (`TestUIHookResultSurvivesLongSessionLock`); the claim gives up within its bound; Stop leaves no `pendingCancel`; Pulse, peer and `/rc` refuse a ui ask by kind. |
| `internal/server/handler_ui_ask_vetting_test.go` | `TestUIAnswerWithoutHookIsRedacted` (a secret-looking answer on the no-hook path is masked in the recorded row); `TestUIAnswerWithoutHookIsBudgeted` (the no-hook model-facing content is cut to the tool budget); `TestUIHookPanicReleasesSessionLock` (a panic right after the claim releases `as.mu`); `TestUIHookBusyEndsTurn`, `TestUIHookSessionGoneEndsTurn`, `TestUIHookStopEndsTurnAsCancelled` (each ends with a terminal turn event); `TestUIHookSupersededRecordsLostResult` (the superseded row is rewritten to the lost text and a terminal event is published); `TestUIHookResultSpecNullIsAbsent` (a `null` `result_spec` is not a rejected spec). |
| `internal/server/handler_ui_ask_result_test.go` | A hook with no `cwd` runs in the project root (it prints `pwd -P`), an explicit `cwd` still wins; a 60 KB hook output is cut to the tool budget for the model and kept whole for display; a small answered result is recorded unchanged. |
| `internal/server/scheduler_ui_tools_test.go` | The cron agent's toolset has no ui tool and keeps the normal ones. |
| `internal/server/handler_pulse_ui_summary_test.go` | A pending form's board summary is `form` when untitled and `form: <title>` otherwise. |
| `internal/session/ask_resolve_ui_test.go` | The interim hook result round-trips the sqlite store, loads as a completed row (the lost-result text) and never as a pending ask, and the final result replaces it. |
| `internal/session/ui_stranded_test.go` | `TestLoadRecoversStrandedUIAnswer` (a stranded interim row loads as the lost text); `TestStrandedUIAnswerSavesWithoutConflict` (a save after recovery does not conflict with the stored interim row); `TestRecoverStrandedUIAnswersCopiesOnlyWhenChanged`; `TestSameMessageTreatsInterimAndLostAsOneRow`. |
| `internal/tui/question_prompt_marker_test.go` | A question whose header quotes the waiting marker still parses: the cut is at the last marker. |
| `internal/telegram/bot_ui_question_test.go` | A `kind: "ui"` event gets one plain message, no keyboard and no pending entry; an ordinary question still gets its keyboard. |
| `web/src/components/Chat/genui/*.test.ts(x)` | Spec validation, the drift guard, `toolArgs`, the ask dialog, the view, pending-ask reload. |

`TestPulseAndPeerQuestionAnswerRefuseUIAskByKind` calls the real Pulse tool and
the peer socket, and `TestRCBridgeRefusesUIAskAnswer` the `/rc` branch, each with
a pending form. `TestPendingAskIsUIReportsKind` covers the kind check's three
outcomes: a ui ask, a question, and a held lock.

## Known limits

- **No TUI renderer.** The TUI drops both tools (`model.go:2573`), so a TUI
  session cannot ask a form. A renderer is a TODO.md item.
- **Project-local hooks are never read.** `LoadUIHooks` reads only the global
  file. There is no Settings UI to enable a hook yet.
- **Windows is untested.** `command_hook_other.go` runs `cmd /C` and kills only
  the shell process, with no process group. The hook tests skip on Windows. The
  `internal/server` test build also fails there at HEAD, independent of this
  feature: `handler_uml_test.go` uses helpers defined in the `!windows` file
  `handler_pulse_remote_test.go`, and `handler_remote_search_test.go` calls
  `syscall.Kill`.
- **A withheld hook output is not reviewable.** A flagged hook result is replaced
  by `hook.error`, and the user cannot approve it. A reviewable ask for it needs a
  resume path that does not always step, which is not built.
- **A busy or gone session drops the hook result.** If the session lock stays
  busy for the whole `uiAskRecordWait` (30 s), or the session is closed, the
  answers and hook output are not recorded. The turn ends with a terminal
  `turn_error`, so the web unblocks. The row stays on the interim text in memory
  and on disk. The next load shows the lost-result text (see Load-time
  recovery), but nothing re-drives the turn. A recoverable resume is not built.
- **A panic between the hand-off and dispatch leaks the session lock.** The
  stage clears its guard just before `publishAndContinue` (`handler_ui_ask.go:451`).
  A panic inside `publishAndContinue` before the continuation is dispatched is
  not covered by the release guard, so the session stays locked. The guard covers
  every path before the hand-off, which is what the panic test exercises.
- **One bad config entry fails all hooks** (see Hook config).
- **`/rc` answers with no `session_id` scan every session.** The kind check still
  refuses a ui ask it finds. It does not wait on a busy session, because a busy
  unrelated session must not block a bridged answer. A named session that stays
  busy is a 503 retry.
- **Hook stdin is not redacted.** The answers reach a local command as they are.
  The hook's output reaches the model only after redaction and the content guard.
