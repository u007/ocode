---
type: Concept
title: Antigravity ACP connector (Gemini CLI as a main model)
description: The antigravity provider drives a long-lived gemini --experimental-acp process as an ACP client. Covers process lifetime, the no-session/load restart rule, transcript resend, permissions and cancel.
resource: internal/agent/antigravity_acp.go
tags:
  - antigravity
  - gemini
  - acp
  - provider
  - claude-code
  - subprocess
timestamp: 2026-11-29T06:35:36Z
---
# Antigravity ACP connector (Gemini CLI as a main model)

The `antigravity` provider runs its models through the Gemini CLI acting as an
Agent Client Protocol (ACP) agent. ocode is the ACP **client**: it starts
`gemini --experimental-acp` and sends prompts over JSON-RPC on stdio. The Gemini
process runs its own tool loop, the same shape as the `claude-code` provider
(`docs/concepts/claude-code-main-model.md`). ocode's tools and permission prompts
do not run inside those turns. This is not the ocode-as-ACP-server work for Zed
(`docs/acp-zed-spec.md`); the direction is the opposite.

## Shape

- Model ids are `antigravity/<model>`. The seven ids are exactly
  `AntigravityModelAliases` (`internal/agent/antigravity_client.go:18`):
  `auto-gemini-2.5`, `auto-gemini-3`, `gemini-2.5-flash`, `gemini-2.5-flash-lite`,
  `gemini-2.5-pro`, `gemini-3-flash-preview`, `gemini-3-pro-preview`. They are
  taken from the Gemini CLI model constants, not yet checked against the installed
  CLI (TODO.md).
- Launch: `gemini --experimental-acp --approval-mode default --model <id>`
  (`internal/agent/antigravity_launch.go:86`), started in its own process group
  through `configureClaudeCodeCommand` (`antigravity_launch.go:89`). The Unix
  helpers are `claude_code_process_unix.go:12` (configure) and `:16` (kill); the
  Windows configure is a no-op (`claude_code_process_windows.go:10`).
- The handshake is `initialize` (protocol version `antigravityProtocolVersion = 1`,
  `antigravity_acp.go:19`) then `session/new`
  (`antigravity_acp.go:335`).

## Process lifetime

- **One process per (conversation id, model).** The registry is keyed by the
  conversation id and pinned to one model; a model change replaces the process
  (`internal/agent/antigravity_registry.go:10-13`, `acquireAntigravitySession` at
  `:32`).
- **Why not spawn per turn.** A cold start takes 14 to 21 s because the handshake
  is slow. A turn on the reused process takes about 2 s. These timings are from the
  live two-turn test, not re-measured for this page.
- **Kill sites.** Killing goes through `closeAntigravitySession`
  (`antigravity_registry.go:50`), which calls the process-group kill
  (`antigravity_registry.go:81`). Callers:
  - `Agent.SetSessionID` (`internal/agent/agent.go:119`), which calls
    `closeAntigravityOnRekey` at `:132`.
  - `Agent.RekeySession` (`agent.go:155`, hook at `:171`), the `/reset-id` path.
  - `Agent.RekeyOpenCodeSession` (`agent.go:185`, hook at `:197`).
  - `Agent.SetOpenCodeSessionID` (`agent.go:292`, hook at `:305`).
  - Client replacement in `applySpecModel` (`agent.go:6842` calls
    `closeAntigravityOnSwap`, defined at `antigravity_client.go:376`). A swap
    keeps the process only when the new client is the same antigravity model and
    conversation.
  - `Agent.Shutdown` (`agent.go:7101`, call at `:7111`). Its comment covers
    `/new`, `/clear`, idle eviction and the reset-id release.
  - `closeAntigravityOnRekey` (`antigravity_client.go:367`) kills only when the
    conversation key actually moved.
- Consequence: `/reset-id` keeps the ocode transcript and kills the old process.
  The next turn starts a fresh process and resends (see below). No Gemini session
  id is stored anywhere; the earlier design that persisted one was removed.

## Never call `session/load`

**Invariant:** ocode never sends `session/load`, even though the agent advertises
`loadSession: true` at initialize.

Reason: in the captured frames (`internal/agent/testdata/antigravity/permission_and_load.ndjson`)
the agent replays the previous turn's thought and message chunks both before the
load response and after the next `session/prompt` is sent, before the real answer.
There is no end marker, so no drop rule separates replay from the new turn, and
turn 2 would start with turn 1's reply. The handshake comment states the rule
(`antigravity_acp.go:331-334`). A restart uses `session/new` and the caller resends
the transcript. Guarded by `TestAntigravityRestartNeverLoadsSession`
(`antigravity_acp_test.go:443`).

## Restart resend

- Only a freshly started process gets the transcript. The condition is
  `resent := fresh && transcript != ""` (`antigravity_client.go:318`). A same-process
  turn sends only the new request (`TestAntigravitySameProcessDoesNotResend`,
  `antigravity_acp_test.go:903`).
- The earlier conversation is `antigravityTranscript` (`antigravity_client.go:216`):
  user and assistant text only, tool messages and empty turns skipped. The request
  is split off by `antigravitySplitTurn` (`antigravity_client.go:199`).
- The resent text is wrapped by `antigravityRestartPrompt` (`antigravity_client.go:239`)
  in an `<earlier_conversation>` block with a "do not repeat it" instruction.
- The turn carries the visible Notice `antigravityRestartNotice`
  (`antigravity_client.go:235`), set at `:341-342`: the agent's memory is gone.
- **Known limit:** the resend has no token budget (TODO.md "Transcript resend has
  no token budget"). Compaction does not reach the live process, so the two views
  diverge until the next restart.

## Permissions

The decision is made per `session/request_permission` request from the live
`PermissionModeFn` (`antigravity_acp.go:217-227`):

| Live state | Answer |
|---|---|
| nil callback, `locked`, `sandbox`, unknown | `reject_once` |
| `yolo` | `allow_once` |
| `normal`, auto-permission on, tool kind `edit` | `allow_once` |
| `normal`, anything else | `reject_once` |

If no option of the wanted kind is offered, the answer is the `cancelled` outcome.
Normal mode has no interactive ask in this transport, so edits are allowed only
with auto-permission on. Other agent-initiated methods get JSON-RPC `-32601`
(`antigravity_acp.go:186-188`; `TestAntigravityUnknownAgentRequestGetsMethodNotFound`,
`antigravity_acp_test.go:631`). ocode advertises no fs or terminal client
capabilities.

Turn refusals, all returned before any process starts (`antigravity_client.go:249`):
remote project (`:252-253`, the gemini process runs locally), nil
`PermissionModeFn` (`:257`; side clients never set it), missing project directory
(`:262`, ACP needs an absolute cwd).

## Tool events and text

`antigravityTurn.apply` (`antigravity_client.go:68`) folds each `session/update`:

- `agent_message_chunk` (`:76`) streams to `OnDelta` and is accumulated.
- `agent_thought_chunk` (`:79`) is only logged; it is not streamed or persisted.
- `tool_call` (`:83`) and `tool_call_update` (`:88`) become Message Notice rows
  through `appendClaudeToolNotice`. They never become `Message.ToolCalls`, because
  Step would execute the tool a second time (comment at `:64-67`).
- Usage is nil. The prompt result carries no token counts, and inventing them would
  corrupt the spend ledger (`antigravity_client.go:337`). The turn is not booked as
  spend.

## Cancel

`prompt` (`antigravity_client.go:143`) on context cancel sends `session/cancel`
(`:176`) and waits up to `antigravityCancelGrace` = 5 s (`antigravity_acp.go:24`,
timer at `antigravity_client.go:179`). A `cancelled` stop reason ends the turn
cleanly. If the agent never acknowledges, the process is killed
(`antigravity_client.go:190`, `errAntigravityCancelTimeout` at `:44`), and
`runAntigravityTurn` drops the session (`:325-326`). Measured cancel return was
about 2 ms in the live test. Tests: `TestAntigravityCancelSendsSessionCancelAndReturnsCleanly`
(`antigravity_acp_test.go:713`) and `TestAntigravityCancelTimeoutKillsProcess`
(`:787`).

## Wiring

- Dispatch: `c.Provider == "antigravity"` in `client.go:932-933`.
- Key-optional provider: `client.go:4598`. Providers table entry:
  `client.go:4671` (`{"", "antigravity://local"}`).
- Picker rows: `internal/tui/picker.go:62` (TUI `/models`) and
  `internal/server/handler.go:2091-2092` and `:2176` (server model list).
- Gate: `AntigravityMainModelIDs` (`antigravity_client.go:31`) returns nothing unless
  `geminiCLIPath` resolves the `gemini` binary (`antigravity_launch.go:56`, login-shell
  PATH). Empty when absent, so a picker never offers a model that cannot run.

## Tests

- Fake peer over pipes in `internal/agent/antigravity_acp_test.go`; fixture replay
  `TestAntigravityFixtureTurnHandshakeAndStreamsText` (`:377`, uses
  `testdata/antigravity/turn_ok.ndjson`) and `TestAntigravityFixturePermissionRejectedInNormalMode`
  (`:420`).
- Model aliases and kill hooks: `TestAntigravityModelAliasesAreSortedAndExact`
  (`:1071`), `TestAntigravityModelChangeRestartsProcess` (`:992`),
  `TestAntigravityCloseSessionKillsProcess` (`:1032`),
  `TestAntigravityRekeyAndSetSessionKillProcess` (`:1088`).
- One live test, `TestAntigravityLiveTwoTurns` (`internal/agent/antigravity_client_test.go:48`),
  runs only with `OCODE_ANTIGRAVITY_LIVE=1` against an installed, signed-in Gemini
  CLI. Test HOME is a temp directory, so the live test uses `useRealGeminiHome`
  (`antigravity_client_test.go:20`) to point only the child at the real home where
  `~/.gemini` holds the sign-in. The live test passed against gemini 0.28.2.

## Known gaps

Tracked in TODO.md; not restated here:

- Orphan-on-kill (stdin EOF) is not verified.
- The `tool_call` shape and the `cancelled` outcome are spec-based, not fully captured.
- No config alias.
- Normal-mode ask is not wired.
- Transcript resend has no token budget.

## Related

- `docs/concepts/claude-code-main-model.md`: the `claude` CLI provider this mirrors.
- `docs/concepts/session-rekey-reset-id.md`: the `/reset-id` rekey path that kills the process.
- `docs/acp-zed-spec.md`: ocode as an ACP server for Zed (the other direction).
