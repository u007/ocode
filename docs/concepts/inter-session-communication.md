---
type: Concept
title: Inter-session communication — shared tools and HTTP surface for agents to inspect and drive other sessions
description: 'How a normal (non-Pulse) ocode session inspects and acts on other sessions: the five-tool sessionCommToolNames allowlist (every call asks), session_send queue semantics, GET /api/sessions/{id}/comm-status, POST /api/sessions/{id}/queue, the caller-context, remote-host and cross-process limits, and the peer control socket (ocode session info reports the project browser tabs; ocode session browser runs one allowlisted browser action; ocode mcp serve drives the same socket for outside MCP clients, see mcp-serve-peer-control.md). Terminal, memory, activation and the ask-resolver tools stay Pulse-only.'
tags:
  - sessions
  - tools
  - server
  - api
  - permissions
timestamp: 2026-12-26T12:00:00Z
---
# Inter-session communication — shared tools and HTTP surface for agents to inspect and drive other sessions

## Purpose

Any non-Pulse session can see what other sessions are doing and, with the operator's
approval on each call, read their transcripts and pending asks, message them, and run an
allowlisted slash command. The capability is a five-tool subset of the
Pulse assistant tool set ([pulse-assistant.md](pulse-assistant.md)), exposed to every
non-Pulse agent, plus two general HTTP endpoints and a queue path. It lets one agent hand
work to another, check whether a session is blocked on an ask, or resume a session that
stopped.

Starting or closing sessions, the cross-project lists, host connects and resolving another
session's asks are **not** available to a normal session. They are Pulse-only.

## Exposure: `sessionCommToolNames`

`internal/server/pulse_tools.go` defines `sessionCommToolNames` as a fixed allowlist of
five tool names. It is an allowlist on purpose: a new Pulse tool must not reach ordinary
sessions by default. `sessionCommTools(callerID)` looks each name up in `h.pulseTools()`,
wraps its run in `sessionCommScope` and returns the copies. `buildAgentSession`
(`internal/server/agent_session.go`) appends that slice to the builtin tool list for every
non-Pulse session.

No name in the allowlist gets an `agent.PermissionAllow` rule. With no rule the permission
default is ask, so **every call** raises the normal permission dialog for that session,
read tools included.

Pulse itself is unchanged: `configurePulseAgent` + `RestrictToTools` installs the full
set. Terminal, memory and activation tools are deliberately Pulse-only: they expose
terminal contents, the assistant's private notes, or the activation gate, none of which
belong to a general coding session. The cross-project and lifecycle tools and the ask
resolvers are Pulse-only too, because a session that could resolve its own or a sibling's
permission ask would be permission self-escalation.

The exact shared set:

`session_ask`, `session_command`, `session_read`, `session_recap`, `session_send`.

## Tools

Full argument and return shapes are in [pulse-assistant.md](pulse-assistant.md)
("Tools"); this table records the communication contract. Every row asks.

| Tool | What it does |
|---|---|
| `session_read` | Reads another session transcript, optionally `search`-filtered. Also returns `goal` and `todo` when the target has them. |
| `session_recap` | Produces the target session recap under a 90 s deadline (a model call). |
| `session_ask` | Returns the pending permission/question asks a session is paused on, so a caller can see the request ids. |
| `session_send` | Sends a message, starting a turn; `queue: true` handles a busy target. |
| `session_command` | Runs one allowlisted slash command (`/btw`, `/cancel`, `/compact`, `/recap`, `/title`). |

The Pulse-only tools (`pulse_board`, `project_list`, `agent_runs`, `host_connect`,
`session_new`, `session_close`, `permission_resolve`, `question_answer`,
`question_dismiss`) are not in the set above, and a normal session cannot call them.

## Queue semantics

`session_send` with `queue: true` is the safe way to hand work to a target that is
mid-turn, compacting or paused on an ask. The tool:

1. persists the message as a normal user message (`persistUserMessage`),
2. appends it to the target pending queue (`SessionManager.PushPending`), and
3. starts `scheduleQueueDrain`, which waits up to ~60 s (300 × 200 ms) for the target to
   go idle.

The drain gives up if the target is still active, and it only dispatches when a resident
agent exists; otherwise the persisted message stays durable and is picked up by the next
real turn. The dispatch is `dispatchTurn(..., turnOptions{retryLast: true})`, so the
queued message runs in a resumed turn rather than being appended to a fresh one.

The queue is capped at 10 messages. `session_send` returns an error past the cap;
`POST /api/sessions/{id}/queue` returns `429`. On an idle target `queue: true` is ignored
and the send starts immediately.

## HTTP surface

Both routes sit behind `authMiddleware` and are registered in `Server.registerRoutes`;
handlers are in `internal/server/handler_session_comm.go`.

| Route | Response |
|---|---|
| `GET /api/sessions/{id}/comm-status` | `{session_id, project_path, title, turn_active, goal?, todo?, last_message, message_count}`. `404` for an unknown session. Uses the live transcript when `as.mu.TryLock()` succeeds, else the persisted copy; `last_message` is the last non-empty assistant message; `goal`/`todo` are omitted when unset. |
| `POST /api/sessions/{id}/queue` | Body `{"content": "..."}`. `202 {session_id, queued: true}` after persisting and queueing; `400` when content is empty; `404` for an unknown session; `429` when the queue already holds 10 messages. |

`comm-status` is the cheap poll a supervising agent or external tool uses before sending:
it answers whether the target is running, what it is waiting on, and what it last said,
without loading the whole transcript.

## Safety and limits

- **Self-target is refused.** `sessionCommScope` runs `sessionCommTargetAllowed` with the
  caller's id, so a session cannot name its own id (canonical compare, so a `claude:` alias
  is refused too). It also refuses a `pulse_` id and any project that is not in
  `allowedProjectRoots()`, and an unknown id.
- **Writes and reads both ask.** Every tool in the set keeps the normal permission dialog,
  read tools included. There is no separate comm permission mode.
- **Remote hosts are refused.** `sessionCommScope` refuses any call that names a `host`,
  for all five tools, with an error that says remote-host sessions are not reachable from a
  normal session. This rule is unchanged. The peer socket's remote operations (below) are a
  separate path and do not widen this tool set. The Pulse assistant's own `session_send` does reach a remote session
  through the host's message/queue handler ([pulse-assistant.md](pulse-assistant.md),
  "Remote hosts").
- **Cross-process blindness.** A session held by another `ocode` process is invisible
  until it persists, the same limitation as the Pulse assistant.
- **`session_read` prefers live state.** It takes `as.mu.TryLock()` and falls back to
  disk rather than blocking behind a running turn.

## Peer control socket: `ocode session`

Other local agent processes (for example Claude Code through the ocode-peers plugin) use a
separate control socket, not the HTTP surface above. It is one Unix socket per ocode
process, owned by the same user. It has no HTTP route.

- **`info` reports browser tabs.** The session info carries `browser` (tab `id`, `title`,
  `url`, `active`) and, when the strip cannot be read or has no tabs, a `browser_note`
  (`no_tabs` or `browser_unavailable`). The `ls` listing does not fill these fields. Tabs come from the shared browser-tab
  strip keyed by project root, so every session in one project reports the same strip. A
  remote project's strip lives on its host, and the note says so.
- **`ocode session browser --as <name> --yes [--timeout <s>] <session_id> <tab_id> <action> [key=value ...]`**
  runs one allowlisted browser action in the target session's browser. The allowlist, the
  argument rules, the gates, the 32 KB result cap and the permission path are in
  [browser-agent-tools.md](browser-agent-tools.md) (section "Peer sessions").
- **A browser action is judged, not answered.** A browser action goes through the target's
  normal permission path, auto-permission judge included, and the judge may approve it. This
  is a user decision ("just allow for now"), not an invariant. When the judge does not allow
  it, the target's human is asked. An unanswered ask returns `needs_approval`.
- **Resolver tools reach the socket, by an accepted risk.** The socket serves the Pulse
  resolver tools `permission_resolve`, `question_answer` and `question_dismiss` (`OpTool`,
  `peerPulseToolNames` in `internal/server/peer_tools.go`). They run without the target
  session's permission prompt, so a caller that reaches the socket can approve its own or a
  sibling's permission ask. The user accepted this on 2026-12-14 ("Keep as is"). Elevation,
  box start, browser escape hatch and login-state asks are still refused. The full rule set is
  in [mcp-serve-peer-control.md](mcp-serve-peer-control.md), "Accepted risk".
- **`ocode mcp serve` drives this socket for outside MCP clients.** It is a stdio MCP server
  over the same socket, with no HTTP route, and it hides its `agentHidden` tools (the three
  resolver tools and the six write tools `new_session`, `session_setting`, `extra_dir_add`,
  `extra_dir_remove`, `skill_set_enabled`, `run_git`) from an agent started by ocode (best effort).
  Its project read tools (`session_todo`, `session_changes`, `lsp_status`, `lsp_diagnostics`,
  `list_files`, `read_file`, `git_status`, `git_diff`, `git_log`, `git_show`, `session_state`)
  stay visible. The
  socket serves them through `peerReadTools` and `peerWriteTools` in `internal/server/`. See
  [mcp-serve-peer-control.md](mcp-serve-peer-control.md).
- **Remote sessions: list, queue, stop, pause and resume.** Five socket operations in
  `internal/peerctl/protocol.go` act on the sessions of connected SSH/WSL hosts: `remote_list`
  (`OpRemoteList`) lists them, `remote_queue` (`OpRemoteQueue`) queues a message on one, and
  `remote_stop`, `remote_pause` and `remote_resume` (`OpRemoteStop`, `OpRemotePause`,
  `OpRemoteResume`) stop, pause or resume one. The CLI forms are `ocode session ls --remote` (it
  takes no `--json`, `--all` or `--dir`), `ocode session tell --host <host> --as <name> --yes
  <session_id> <message...>`, and `ocode session stop|pause|resume --host <host> --as <name> --yes
  <session_id>`. `tell`, `stop`, `pause` and `resume` need the exact session id, not a prefix. The server side is `RemoteSessions`
  and `RemoteQueue` (`internal/server/peer_remote.go`), and `RemoteStop`, `RemotePause` and
  `RemoteResume` (`internal/server/peer_remote_control.go`). Stop posts to the host's cancel route,
  pause posts to its `peer-pause` route, and resume posts to its `peer-resume` route; a host
  running an older ocode has no `peer-pause` route, so pause fails with "restart its serve to pause
  sessions". Only already-connected remote workspaces are used, nothing is dialled, and the host
  must be a saved project's host. A send posts to the remote session's message endpoint when it is
  idle and to its queue when it is busy.
- **Local operations are unchanged.** Without `--host`, `ls`, `info`, `ask`, `wait`, `stop`, `pause`,
  `resume` and `tell` act only on local sessions, as before. Remote sessions are not merged into their
  owner path.
- **Remote writes are not asked for.** `ocode session tell --host` and the `--host` forms of `stop`,
  `pause` and `resume` are classified the same as their local forms: no peer-control escalation ask,
  and the normal bash rules apply. Whether a remote write should ask is still an open decision
  (TODO.md). Ask, info, wait and browser have no remote form.
- **The peer `ask` allowlist is unchanged.** `PeerAskToolNames` (`read`, `glob`, `grep`,
  `rgrep`, `list`) does not include `browser`; the browser op is a separate path.

## Relation to the Pulse assistant

The Pulse assistant keeps the full tool set and its board/memory/activation features.
This feature is only the five-tool shared subset. A normal session gets no `[ocode:pulse]`
board, no memory injection, no activation condition, and no terminal tools. See
[pulse-assistant.md](pulse-assistant.md) for the full set and its permission design.

## References

- `internal/server/pulse_tools.go` (`sessionCommToolNames`, `sessionCommTools`, `sessionCommScope`, `sessionCommTargetAllowed`, `pulseTools`)
- `internal/server/pulse_tools_write.go` (`session_send`, `scheduleQueueDrain`)
- `internal/server/agent_session.go` (`buildAgentSession` non-Pulse wiring)
- `internal/server/handler_session_comm.go` (`comm-status`, queue)
- `internal/server/peer_tools.go` (`peerHost.CallTool`, `peerPulseToolNames`), see [mcp-serve-peer-control.md](mcp-serve-peer-control.md)
- Tests: `internal/server/session_comm_test.go` (includes `TestSessionCommRefusesSelfTarget`), `pulse_tools_test.go`, `pulse_tools_write_test.go`
