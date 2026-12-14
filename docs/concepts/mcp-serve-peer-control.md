---
type: Concept
title: ocode mcp serve — stdio MCP server that drives the running ocode app over the peer control socket
description: How `ocode mcp serve` lets an outside AI tool list, read, message, wait for, stop and (for a non-agent caller) answer the asks of live ocode sessions through the existing peer control Unix socket; the 14 tools, the Settings access toggle (`mcp_access_enabled`) and its fail-closed read, the read_logs tool (browser console, debug log and log files, secrets redacted), the agent-started guard, the peer-socket tools it reuses, the editor-tabs push behind open_tabs, the bash ask, the accepted approval risk, and what is verified.
resource: internal/mcpcli/serve.go
tags:
  - mcp
  - peer-control
  - sessions
  - permissions
  - editor-tabs
timestamp: 2026-12-14T09:25:16Z
status: active
---
# ocode mcp serve — stdio MCP server that drives the running ocode app over the peer control socket

## Purpose

`ocode mcp serve` is a stdio MCP server (newline-delimited JSON-RPC 2.0, default protocol
version `2025-06-18`). An outside AI tool that speaks MCP can start it as a child process
and then drive the live ocode sessions on this machine: list them, read them, send a
message, wait for one to finish, stop a turn, and resolve its pending asks.

It has **no HTTP route**. Every call goes through the per-process peer control Unix socket
described in [inter-session-communication.md](inter-session-communication.md) ("Peer control
socket"), so the same-user socket is the only path in. The same-user trust model of that
socket applies here unchanged.

stdout is the protocol. Nothing on that path may print to stdout; diagnostics go to stderr.

## Tools

The server lists 14 tools, sorted by name. The MCP names below are the ones an outside client
sees. The socket-side names used by the server-owned tools are in the next section.

| Group | MCP tool | What it does |
|---|---|---|
| Discover | `list_sessions` | Live sessions on this machine (TUI, `ocode serve`, desktop app): id, title, cwd, project, kind, `turn_active`, `paused`, `pending_ask`. Paginated. |
| Discover | `search_sessions` | Stored sessions of every registered project, matched by id or title only (case-insensitive; empty query lists all). Most recent first. Paginated. |
| Discover | `open_tabs` | Editor file tabs (which is active, which has unsaved edits), terminal tabs, embedded browser tabs, and the file preview beside each session. Path, kind and location only. Registered projects only. Paginated. |
| Read | `read_session` | Last N messages of a session transcript (default 30, max 200), each clipped; `search` keeps only matches. Works on stored sessions too. |
| Read | `session_info` | State, pending ask, todo, goal, last message, touched files and browser tabs of one live session. |
| Read | `pending_asks` | Permission and question asks a session is paused on, with their request ids and options. Use before the resolver tools. |
| Read | `ask_session` | A read-only side question, answered from the session's context and the repository. Nothing is changed or saved to its transcript. |
| Logs | `read_logs` | Recent logs of the running app, newest first, with secrets redacted: `source=frontend` (browser console of open windows), `source=backend` (in-memory debug log) or `source=file` (a file in the ocode logs directory; omit `file` to list them). Filters `search`, `level`, `session_id`; paginated. See "Logs (`read_logs`)". |
| Act | `send_message` | Queues a message to a live session as an external agent. It runs as the session's next user turn and never starts a second concurrent turn. |
| Act | `wait_session` | Waits until a live session has no running turn or is parked on a pending ask. Times out with an error that says the session is still busy. |
| Act | `stop_session` | Stops the running turn. Does not end the session. |
| Resolve | `resolve_permission` | Allow or deny a permission ask (`request_id` from `pending_asks`). |
| Resolve | `answer_question` | Answers a question ask. `answers` is the same payload as `POST /api/questions`. |
| Resolve | `dismiss_question` | Dismisses (cancels) a question ask without answering it. |

The three **Resolve** tools are the resolvers. They are hidden from an agent-started server
(see "The agent-started guard"). The server marks them with `resolver: true` in `mcpToolSpecs`
(`internal/mcpcli/serve.go`).

## Socket tools the app serves

Three tools are owned by the server process (`peerHost.CallTool`, `internal/server/peer_tools.go`):

- `session_search` backs `search_sessions`. It matches id and title, leaves out `pulse_` and
  `_child_` ids, and lists each id once.
- `open_tabs` is answered from the editor tabs the windows push (below), the terminal tabs,
  the browser-tab strip and the session previews of each registered project.
- `read_logs` backs `read_logs`, served by `peerReadLogs` (`internal/server/peer_logs.go`). See
  "Logs (`read_logs`)".

Five more are existing Pulse tools, found by name in `h.pulseTools()` and run unchanged, so
their human-only guards apply exactly as they do to the assistant: `session_ask`,
`session_read`, `permission_resolve`, `question_answer`, `question_dismiss`
(`peerPulseToolNames`). Nothing is copied. The MCP tools map onto them as follows:
`read_session` to `session_read`, `pending_asks` to `session_ask` (the Pulse tool that lists a
session's pending asks), and each resolver tool to its Pulse namesake. `ask_session` is not
a Pulse tool: it sends the socket's `OpAsk` operation for the side question. The other MCP
tools (`list_sessions`, `session_info`, `send_message`, `wait_session`, `stop_session`) use the
socket's other operations, not `OpTool`.

Every socket call that names a session goes through `sessionCommTargetAllowed("", id)`: a
`pulse_` id, an id whose project is not a registered root, or an unknown id is refused. A
`host` argument is refused outright, because the socket acts only on this server's own
sessions. The resolver tools also need a live session in this process, because only a live
session has a pending ask.

The socket runs the Pulse tool's `Execute` directly. It does not go through the target
session's permission prompt. That is why approvals made over the socket need no second prompt
(see "Accepted risk").

## Routing across app processes

`callTool` (`internal/mcpcli/serve.go`) discovers every peer socket. For a call that names a
session, the socket that lists that session is tried first, then the rest. Only a socket that
answers "no tool host" moves the call on. Any other reply is final. If no socket serves tools,
the caller gets an error telling it to start `ocode serve` or the desktop app.

The TUI process serves sessions but has no tool host, so `session_search`, `open_tabs` and
`read_logs` answer from the first app process that has one. A TUI-only setup cannot serve those
three tools.

## The agent-started guard

`agentStarted()` is true when `OCODE_SESSION_ID` or `OCODE_MCP_CHILD` is set in the server's
environment. In that case `newMCPServer` does not list the three resolver tools.

- `OCODE_SESSION_ID` is set on every bash call an ocode session runs (`withSessionEnv`).
- `OCODE_MCP_CHILD=1` is set in the environment of every local MCP server ocode starts
  (`localServerEnv` and `mcp.ChildEnvVar` in `internal/mcp/client.go`), and it wins over a
  configured variable of the same name.

This is **best effort only**. An agent that talks to the socket directly, without going
through the MCP server, is not stopped by the hidden list.

### Bash ask

`peerControlReach` (`internal/agent/permissions.go`) makes a bash command that reaches the peer
control plane ask in every mode, through `isPermissionEscalation`. It matches two things:

- starting `ocode mcp serve`, including behind `env`, `sudo`, or `cd &&` wrappers, found by
  peeling each command of a compound line (`effectiveCommandWords`); a line that does not parse
  falls back to a raw token scan;
- naming a socket under a `peers/` directory with a `.sock` suffix.

`ocode session ...` and `ocode mcp list` do not match. This ask is also best effort: it is a
static check on the command text, so an interpreter body or an indirect path is not caught.

## Refused even when approved over the socket

`permission_resolve` (`pulse_tools_write.go`) refuses these asks however the socket is reached:

- **Elevation** (leading `sudo` / `su`): refused for allow and deny alike. It needs an
  interactive session.
- **Box start** (creates a paid cloud box), **browser escape hatch** (the raw `cdp` and `command`
  escapes, as `IsBrowserEscapeHatchRequest` classifies them), and **login-state access** (hands a
  saved browser identity to a box): refused for allow only. A deny passes, which stops the action.

## Editor tabs (`open_tabs`)

Editor tabs live in the SPA, one set per browser window. Each window pushes its file tabs to
`PUT /api/editor-tabs` (`HandlePutEditorTabs`, `internal/server/editor_tabs.go`, behind
`authMiddleware`). The SPA side is `useEditorTabsSync` (`web/src/hooks/useEditorTabsSync.ts`,
mounted from `App.tsx`).

- Body: `{viewer_id, tabs: [{project, path, active, dirty}]}`. The push carries only those
  fields, never file content, and drops remote (SSH/WSL) tabs. A tab carrying a `host` is also
  dropped by the server.
- `viewer_id` must match `^[A-Za-z0-9_-]{1,64}$`. The SPA mints a random id per window load.
- Limits: body at most 64 KB; at most 200 tabs per window; path at most 4096 bytes; host at
  most 256 bytes; at most 64 windows (the stalest is evicted when a new one arrives). Any
  violation refuses the whole request.
- The store is in memory only, and a window expires 150 seconds after its last push. An empty
  `tabs` list clears the window at once.
- The SPA pushes on mount and whenever the tab list changes, again every 30 seconds (background
  tabs have throttled timers), and an empty list on unmount.

The result of `open_tabs` therefore lists the tabs of windows that pushed in the last 150 seconds.
It has no content of unsaved editor buffers; it reports only that a tab is dirty.

## Access toggle (`mcp_access_enabled`)

A Settings switch, "Let other AI tools access this app (MCP)", turns the outside MCP tool
surface off. It is the `mcp_access_enabled` key in `ocodeconfig.json`, default **enabled**. An
absent key or file means enabled, and an explicit `false` disables it.

- **Enforced in two places**, each reading the file fresh on every call, so a toggle applies
  without a restart: `mcpAccessError` in `ocode mcp serve` (`internal/mcpcli/serve.go`), checked
  before any `tools/call` argument is read; and `peerMCPAccessError` in the server's
  `peerHost.CallTool` (`internal/server/peer_tools.go`), which gates every socket tool served to an
  outside agent (the MCP tools above that go through `OpTool`, `read_logs` included). A refusal
  returns `MCP access is turned off in ocode Settings`. `initialize`, `ping` and `tools/list` still
  answer while it is off.
- **Fails closed.** `config.MCPAccessEnabled()` returns an error when `ocodeconfig.json` cannot be
  read or parsed (a non-boolean value included). Both enforcement points then refuse the call and
  log the reason (to stderr in `mcp serve`, because stdout is the protocol). The config
  read-back returns a 500, never `enabled`.
- **Not applied to `ocode session` ops.** The socket operations behind `ocode session` (info, ask,
  queue, stop and the rest) do not pass through `CallTool`, so the toggle does not reach them. It is
  therefore **not a security boundary against direct socket clients**. It switches off the MCP
  surface only; it is not a way to lock out a local process that speaks the socket.
- **Settings and routes.** The web Settings form (`web/src/components/Settings/OpencodeMcpForm.tsx`)
  reads and writes the toggle through `GET` and `PUT /api/config/ocode/mcp-access`
  (`HandleGetMCPAccessConfig` and `HandleSetMCPAccessConfig`, `internal/server/handler_mcp_access.go`,
  both behind `authMiddleware`). A PUT must carry a boolean `enabled`, or it is a 400. The write
  is a targeted load-modify-write (`SaveMCPAccessEnabled`), so it does not clobber other keys.
- **Config blob.** The key is written into the config payload with the other boolean settings
  (`payload["mcp_access_enabled"]` in `internal/config/ocodeconfig.go`) and is loaded as a canonical
  key, so a stray copy in the extra keys cannot overwrite it.

## Logs (`read_logs`)

`read_logs` lets an outside agent read the app's recent logs. It is read-only and sits in the
**Logs** group. It is not a resolver, so it stays listed when the agent-started guard hides the
resolver tools. It reads three sources. The app does the reading and the redaction; `mcp serve`
checks the arguments and forwards them through `OpTool` (`internal/mcpcli/serve_logs.go`).

- **`source=frontend`: the browser console.** `web/src/lib/clientLogCapture.ts` wraps
  `console.debug`, `info`, `log`, `warn` and `error` in each window, and also listens for window
  `error` and `unhandledrejection` events. The original console method runs first, so the developer
  console is unchanged. `web/src/main.tsx` calls `installClientLogCapture()` at its top, before any
  app code runs, and the module it imports loads no app module. Sending starts from
  `startClientLogSending`, which runs after the bootstrap module loads. Entries queue (300 newest
  kept, oldest dropped), go out in batches of 50 after a 2-second coalescing delay, and use raw
  `fetch`. A failed send is dropped silently and makes no console call, so the capture cannot feed
  itself.
  - The browser posts to `POST /api/client-logs` (`handleClientLogs`, `internal/server/client_logs.go`,
    behind `authMiddleware`). Body at most 1 MiB, at most 100 entries per batch (more is a 413), and
    malformed JSON is a 400. The window id is clipped to 64 bytes. The level is kept only if it is
    `debug`, `info`, `log`, `warn` or `error`, otherwise it becomes `log`. Each message is clipped
    to 2000 runes. Empty messages are skipped. The stored time is the server's receive time, not the
    client's clock.
  - The ring is **in memory, in the server process**: 1000 entries, oldest dropped first, lost on
    restart. It is shared by every window connected to that process.
- **`source=backend`: the in-memory debug log.** The newest entries of `debuglog.Log`, newest first.
  Its `level` is the entry kind (for example `ERROR`), and `session_id` matches the entry's session.
- **`source=file`: the ocode logs directory.** Only the regular files directly in `paths.LogsDir()`
  are listed, newest modified first. Directories, symlinks and devices are not listed. `file` must
  match a listed name exactly, so a path or a traversal is refused. The file is checked again after
  it is opened. A read returns only the **newest 256 KB** of the file, newest line first. With
  `file` omitted, the call lists the files instead.

Common to all three:

- **Arguments.** `source` is required. `file` is valid only with `source=file`. `limit` is 1 to 500
  (default 100) and `offset` skips lines or files. `level` means the entry level for frontend and
  backend, and a substring of the text for file lines, which have no parsed level.
  `session_id` keeps lines that mention that id. Unknown keys are refused.
- **Redaction.** Every line passes a **secrets-only** pass (`redactLogText`, which calls
  `redact.DetectSecrets` with no PII categories) before it leaves the process. The browser entries
  are redacted when they are received and again when they are read, backend lines and file tails
  are redacted when they are read, and a file tail is redacted whole before it is split into lines,
  so a multi-line secret cannot slip through. A browser entry that fails redaction is dropped at
  ingest. On the read side a redaction failure returns an error, never the raw text. **PII is not
  redacted**: a console line that carries a name or an address reaches the caller as it was logged.
- **Limits.** A line is clipped to 2000 runes. A result is capped at 32 KB, the same cap as the
  browser peer tool, and `truncated` is set when it was cut.
- **Routing.** `read_logs` names no session, so the first app process with a tool host answers, the
  same as `open_tabs`. Each app process has its own console ring and debug log, so a browser window
  connected to another process is not visible from that one.
- **Access.** It is gated by the same Settings toggle as every other socket tool (see "Access toggle").

## Accepted risk

**Decision, 2026-12-14, by the user: "Keep as is."**

Approval tools need no second prompt. An ocode agent that talks to the peer socket directly can
approve its own or a sibling's permission request, because the socket runs the resolver without
the target's permission prompt. Hiding the resolver tools in `mcp serve` and the bash ask are
best-effort only. The refused classes above (elevation, box start, escape hatch, login-state)
are still refused.

Rejected alternatives:

- Opt-in, off by default.
- Questions only: no permission resolver on the socket.
- Refusing ocode-launched processes by PID ancestry.

## Known limits

- The TUI has no tool host. `session_search`, `open_tabs` and `read_logs` answer from the first app
  process that has one.
- `search_sessions` matches id and title only. It does not search transcript content.
- `open_tabs` reports no content of unsaved editor buffers.
- `read_logs` sees only the process that answers it: the browser console ring and the debug log are
  per process and in memory, and the console ring is lost on restart. The browser console is
  secrets-redacted, not PII-redacted.
- The access toggle does not cover `ocode session` ops, so it is not a boundary against a direct
  socket client.
- The guards are best effort: a direct socket client bypasses the hidden tool list, and the bash
  ask is a static text check.

## Verification

Verified: unit tests (`internal/mcpcli/serve_test.go`, `internal/peerctl/tool_test.go`,
`internal/server/peer_tools_test.go`, `internal/agent/peer_control_escalation_test.go`,
`internal/mcp/client_env_test.go`, and `web/src/hooks/useEditorTabsSync.test.ts`), and a live
`list_sessions` and `open_tabs` round trip.

The access toggle and `read_logs` have their own unit tests, run on 2026-12-14 and all passing:
`go test ./internal/config -run MCPAccess` (`mcp_access_test.go`), `go test ./internal/mcpcli -run
'MCPReadLogs|MCPAccess'` (`serve_logs_test.go`, `serve_mcp_access_test.go`), `go test
./internal/server -run 'PeerReadLogs|PeerClientLog|PeerMCPAccess|PeerCallTool'` (`peer_logs_test.go`,
`peer_mcp_access_test.go`), and `npx vitest run src/lib/clientLogCapture.test.ts` in `web/`
(7 tests). The toggle's fail-closed path, the session-ops exemption and the secret redaction are
covered by those tests.

Not live-tested: `send_message`, and the resolver tools (`resolve_permission`, `answer_question`,
`dismiss_question`). Their behaviour above comes from the code and the unit tests only. The access
toggle's Settings switch and a `read_logs` call against a live browser window are not live-tested.

## References

- `internal/mcpcli/serve.go` (`mcpToolSpecs`, `newMCPServer`, `agentStarted`, `callTool`, `liveSession`, `toolsCall`, `mcpAccessError`)
- `internal/mcpcli/serve_logs.go` (`readLogsToolSpec`, `runReadLogs`)
- `internal/server/peer_logs.go` (`peerReadLogs`, `readLogsFrontend`, `readLogsBackend`, `readLogFileTail`, `redactLogText`)
- `internal/server/client_logs.go` (`handleClientLogs`, `clientLogRingStore`, `clientLogs`)
- `internal/server/handler_mcp_access.go` (`HandleGetMCPAccessConfig`, `HandleSetMCPAccessConfig`), `internal/config/ocodeconfig.go` (`MCPAccessEnabled`, `SaveMCPAccessEnabled`, `MCPAccessOffMessage`)
- `web/src/lib/clientLogCapture.ts` (`installClientLogCapture`, `startClientLogSending`), `web/src/main.tsx`
- `web/src/components/Settings/OpencodeMcpForm.tsx` (the access toggle)
- `internal/peerctl/protocol.go` (`OpTool`, `NoToolHostError`), `internal/peerctl/server.go` (`ToolHost`, `dispatchTool`)
- `internal/server/peer_tools.go` (`peerHost.CallTool`, `peerPulseToolNames`, `peerSessionSearch`, `peerOpenTabs`)
- `internal/server/editor_tabs.go` (`editorTabsStore`, `HandlePutEditorTabs`), route in `internal/server/server.go`
- `web/src/hooks/useEditorTabsSync.ts`, `web/src/api/client.ts` (`putEditorTabs`)
- `internal/mcp/client.go` (`ChildEnvVar`, `localServerEnv`), `internal/agent/permissions.go` (`peerControlReach`)
- `internal/server/pulse_tools_write.go` (`permission_resolve` refusals)
- Related: [inter-session-communication.md](inter-session-communication.md), [pulse-assistant.md](pulse-assistant.md)
