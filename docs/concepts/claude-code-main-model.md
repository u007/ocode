---
type: Concept
title: Claude Code as a main LLM model and agent backend
description: Claude Code CLI as a main model over stream-json: session ids, permission modes, approval bridge, background waits, idle process reuse, Stop interrupt, live tool rows, rewind replay, PTY comparison.
tags:
  - claude-code
  - provider
  - streaming
  - pty
  - permissions
  - approval-bridge
  - background-tasks
  - process-reuse
  - rewind
timestamp: 2026-12-17T15:35:06Z
---

# Claude Code as a main LLM model and agent backend

## Two integration shapes

### A. Structured stream-json (implemented)

Run `claude -p --verbose --output-format stream-json --input-format stream-json --include-partial-messages --include-hook-events --thinking-display summarized` per run, with `--model`, `--permission-mode` and the mode's permission flags, `--effort` when a budget is set, and `--resume <sid>` when a session id is stored. The prompt is written to stdin as a stream-json `user` message, not as a positional argument, and stdin stays a pipe while the process is alive.

`--include-partial-messages` and `--thinking-display summarized` are what make thinking stream. `--thinking-display` is not listed in `claude --help` (verified on CLI 2.1.351), and without it the thinking text is empty. There is no fallback: a CLI that rejects these flags fails the chat.

Parse JSONL events: `system/init` (capture session_id), `stream_event` (top-level text and thinking deltas, streamed to OnDelta as they arrive), `assistant` (a completed block; only the part its deltas did not already stream is emitted), `user` (tool results), `result` (final text + usage), `system/hook_response`, and the background-task events described in "Background tasks and queued messages". Only the latest user message is forwarded; Claude Code keeps its own history under the captured session id. Thinking blocks go to `Message.ReasoningContent`. Images on the user message (set by the TUI) go to stdin as base64 `image` blocks ahead of the text; the web sends `@path` references, which the CLI expands itself.

A process outlives one chat call in two cases: it is parked on a background task (a queued message waits for it), or, on a server chat, it is idle after a finished turn so the next turn can reuse it (see "Process reuse between turns"). Otherwise stdin closes after the result and the CLI exits.

Pros: typed deltas (text and thinking), token usage, a Stop that interrupts the turn and keeps the process or, when it cannot, kills the process group (see "Stop: interrupt or kill"), no PTY/websocket terminal plumbing, works in TUI and web.
Cons: Claude Code runs its own tool loop, so ocode executes none of the tool calls.
In `normal` mode ocode still decides each tool call and each AskUserQuestion, through
the approval bridge (see "Permission mode" and "Approval bridge" below). `locked` and
`sandbox` refuse; a nil permission callback also refuses. In `yolo` the CLI runs
unprompted and `/ban` does not apply. Session id is persisted in session metadata under
`agent.ClaudeCodeSessionMetadataKey` = `claude_code_session_id`, via
`internal/session/claude_code_bridge.go` and the TUI/server save paths. The
field is unexported `claudeSessionID`, guarded by `sessionMu`; it is restored on
the next turn; `/new` and `/reset-id` clear it; a missing id with prior conversation
is refused rather than silently dropping history. `--append-system-prompt` is not used. ocode system messages are NOT forwarded;
Claude Code loads CLAUDE.md from `cmd.Dir`; ocode tool definitions are not sent.
Missing `claude` CLI and auth failures produce explicit errors. Remote (SSH/WSL)
projects are refused because WorkDir is a remote path. Process handling is
platform-split (`claude_code_process_unix.go` / `_windows.go`); the stdout
reader goroutine uses crashguard. Tool events and token usage are reported (below).
A successful top-level Edit, Write or NotebookEdit is an undoable snapshot only when the disk verifies against its result; every other write is a non-undoable external change (below).

### B. Embedded PTY (tmux/rmux-style)

Spawn `claude` in a pseudo-terminal and stream raw bytes over the existing
terminal websocket. ocode already does this for `!shell` via creack/pty +
gorilla/websocket (`internal/server/terminal_session.go`).

Pros: full interactive Claude Code (its own permission dialogs, slash commands,
skills) with zero semantic parsing.
Cons: output is terminal bytes, not chat messages; cannot be rendered as a
transcript or compacted; session state lives only in the PTY.

## Go + web stack comparison

- **creack/pty (already used)**: cross-platform enough for macOS/Linux; Windows
  needs ConPTY. Integrates directly with the existing terminal websocket and
  replay buffer. Best fit for ocode's web stack because the frontend already
  renders a terminal emulator (ghostty-web).
- **tmux**: external binary dependency; driving it programmatically from Go means
  shelling out to `tmux` commands or using a Go client (libtmux-style). Adds a
  runtime dependency and a second source of truth for session state. Heavier
  than creack/pty for our use case.
- **rmux**: Rust implementation; no mature Go binding. Would require a sidecar
  process or cgo/FFI, increasing build complexity. Not recommended.

Recommendation: keep creack/pty for terminal-style embedding (shape B) and use
stream-json (shape A) for chat-transcript integration. The two can coexist:
shape A for the main model, shape B for an optional "Claude Code terminal" tab.

## Alternatives considered: ACP and A2A

Decided 2026-12-17; the recommendation was accepted by the user. ocode does not drive Claude Code through ACP or A2A.

- The Claude ACP adapter is a Node package over Anthropic's Agent SDK. Using it adds a layer over the same channel shape A already speaks, not a different one.
- A2A has only third-party wrappers and targets agent-to-agent delegation, not a model backend for a chat turn.
- ocode speaks ACP only as an agent (`ocode acp`, `internal/acp`), so an ACP client can drive ocode; ocode does not act as an ACP client of Claude Code.

## Session id retention

`GenericClient.claudeSessionID` (unexported, guarded by `sessionMu`) stores the
Claude session id captured from the `system/init` event and reuses it on later
turns via `--resume`. It is persisted in session metadata under
`agent.ClaudeCodeSessionMetadataKey` (`claude_code_session_id`) through
`internal/session/claude_code_bridge.go` and the TUI/server save paths, then
restored on the next turn. `/new` clears it. `/reset-id` clears the CLI id and arms
`claude_code_rewind_pending`, so a kept-history session starts a fresh CLI
conversation and replays the kept prefix (see "Deferred session rewind"
below). A missing id WITHOUT the marker and with prior conversation is
refused rather than silently dropping history. Only human
prompts count as prior conversation (`hasPriorClaudeConversation` checks
`isHumanPromptMessage`); synthetic user-role `[ocode:…]` tail blocks do not, so
a new chat's first turn is not mistaken for a resumed one. An idle process is reused only when its CLI session id equals this stored id (see "Process reuse between turns").

## Side queries (`/btw` and peer ask)

A side query is built by `newSideQueryAgent` (`internal/agent/ask.go`), behind
`AskLoopAsync` for web and TUI `/btw` and behind `AskPeer`. Its client has
`claudeSideQuery` set. `NewAgent` binds the claude-code hooks before the project root
is set, so `newSideQueryAgent` binds them again afterwards. Without that rebind the
side client had an empty WorkDir, its stored id was never hydrated, and a chat with
prior turns failed with the missing-session-id error.

- **Fork, read-only.** The side client resumes the main chat's stored id with
  `--resume <sid> --fork-session`, plus `--no-session-persistence` and the tool allowlist
  (`internal/agent/claude_code_client.go:366-374`). It reads the main CLI history and
  writes nothing back into it. The fork itself is not kept on disk either, so a live
  fork left the parent's jsonl size and the project's jsonl file count unchanged.
- **Plan mode plus a tool allowlist.** In `chatClaudeCode`, a side query always runs CLI
  mode `plan`, whatever the main chat's mode (`internal/agent/claude_code_client.go:155-158`).
  Plan mode passes `--permission-prompts none` (`internal/agent/claude_code_client.go:337-339`),
  because the CLI default in print
  mode is `host`, which can wait on a prompt tool. `plan` alone is not read-only: a live
  write request got a plan and wrote a plan file under `~/.claude/plans/`, which contradicts
  "the aside is not kept". The side query therefore also passes `--tools Read,Glob,Grep`
  (`internal/agent/claude_code_client.go:366`), a built-in allowlist rather than a denylist. On a throwaway session a read
  question got a normal answer, and a write request got "Write disabled" with no file or
  plan file created. In `yolo`, `bypassPermissions` therefore does not reach an aside.
- **Never saved.** `persistClaudeSessionID` returns for a side client before it sets the
  in-memory id (`internal/agent/claude_code_client.go:1546-1548`), so the fork's id is not
  kept in memory either. A second aside re-forks the main session rather than resuming a
  fork that was never written to disk. The fork's id is never written to session metadata,
  so an aside cannot repoint the main chat or clear `claude_code_rewind_pending`. The fork's
  CLI session is not kept on disk either (`--no-session-persistence`).
- **Never reused.** `claudeReuseOn` is false for a side client (`internal/agent/claude_code_reuse.go:62-63`), so its process closes when its one call ends.
- **Main chat unchanged.** The main client still refuses a missing id with prior turns,
  and a side query with no id gets the same refusal.

The allowlist has a cost. On the same throwaway session an aside cost about $0.17-0.23 on
the default toolset and about $1.05 with `--tools Read,Glob,Grep`. A changed tool list busts
the prompt cache, and cost scales with the transcript size. Usage is per invocation, not
cumulative, so each aside is booked on its own.

Tests: `internal/agent/ask_claude_code_test.go`
(`TestSideQueryClaudeCodeForksMainSessionWithoutSavingIt`).

## Deferred session rewind (Restore older input message)

This section is the authoritative description of the Claude Code rewind flow.
The deferred-rewind design record
([2026-09-25-deferred-session-rewind-design.md](../superpowers/specs/2026-09-25-deferred-session-rewind-design.md))
describes the pending-rewind resource and its commit-before-202 turn path; its
item 9 links here instead of repeating this flow.

Rewind is transcript-only: it truncates ocode's stored transcript to a kept
prefix and re-sends the restored message. File/worktree changes are retained and
never touched. For ordinary models the transcript is the conversation, so
truncating it is enough. Claude Code is different: it owns its own history
under a persisted CLI session id and resumes it with `--resume <sid>`, so
truncating only ocode's transcript left the abandoned turns in the LLM
context and the rewind had no effect on the model.

The fix makes a committed rewind also reset the Claude Code conversation:

- Commit paths call `Agent.ResetClaudeCodeConversation()`
  (`internal/agent/agent.go:4221`): it kills any parked CLI run and any idle one
  (either would otherwise keep the abandoned conversation alive and take the next
  message in place of a fresh session), clears the in-memory CLI session id, and arms
  the `ClaudeCodeRewindMetadataKey` = `claude_code_rewind_pending` marker
  (`internal/agent/claude_code_client.go:36`). It returns false for non-Claude
  clients, so the commit paths are safe to call unconditionally. The marker is
  a durable session-metadata flag under the constant above: armed means the
  next Claude Code turn must start a fresh CLI conversation and replay the
  kept transcript instead of resuming a stored id.
- The same commit paths persist `delete(claude_code_session_id)` plus
  `claude_code_rewind_pending = true` through `session.UpdateMetadataForDir`
  BEFORE the durable transcript truncation, so a metadata failure aborts
  with the transcript intact. The server writes it through the shared helper
  `Handler.persistClaudeCodeRewind` (`internal/server/handler_session_cwd.go:167`),
  called by `Handler.commitPendingRewindTurn`
  (`internal/server/agent_session.go:2512`, helper call at `internal/server/agent_session.go:2518`,
  reset at `internal/server/agent_session.go:2557`). The moved-folder reset
  (`resetClaudeCodeForMovedChat`, `internal/server/handler_session_cwd.go:144`) arms the
  marker through `agent.ArmClaudeCodeRewind` in one write, as a folder move does (see
  "Moving the chat's folder" below). The TUI does its own write in `model.commitRCRequestRewind`
  (`internal/tui/model.go:17380`, marker write at `internal/tui/model.go:17384-17386`,
  reset at `internal/tui/model.go:17422`). The TUI message-picker restore
  (`internal/tui/picker.go:969`) resets the conversation, and arms the marker at
  `internal/tui/picker.go:974` even on a non-Claude model, so switching to Claude Code
  later starts fresh. A restart between commit and the next send therefore cannot resume
  the old CLI session.
- On the next turn `chatClaudeCode` (`internal/agent/claude_code_client.go:206-211`)
  resolves the rewind marker before hydrating the stored id (a stale persisted id must
  not win), then clears the in-memory id, so `--resume` is not passed and a fresh CLI
  session starts. An idle process is never taken across a rewind: `takeIdleClaudeCodeRun`
  kills it when the marker is set (`internal/agent/claude_code_reuse.go:234`). The
  `hasPriorClaudeConversation` guard is bypassed only when the
  marker is set (`takeClaudeRewindPending` or `hydrateClaudeRewindPending`);
  a missing id without the marker still errors, so history is never lost
  silently. When `lastUserStart > 0`, the kept prefix is replayed into the
  first prompt as `[ocode:rewind-context] … [/ocode:rewind-context]` via
  `claudeCodeRewindContext` (`internal/agent/claude_code_client.go:1331-1373`).
  A fork at the kept prefix is impossible: `claude --help` exposes `--fork-session`
  (side queries use it, see "Side queries") but no resume-at-message/uuid cut. Shortcut: tool calls and non-text blocks are not
  replayed (the replay carries message text only).
- The marker is cleared when a new CLI session id is captured:
  `Handler.persistClaudeCodeSessionID`
  (`internal/server/agent_session.go:3322`, marker delete via `agent.ClearClaudeCodeRewind` at
  `internal/server/agent_session.go:3337`), the bridge `Save`
  (`internal/session/claude_code_bridge.go:29`, marker delete at
  `internal/session/claude_code_bridge.go:36`), and the client capture path
  (`persistClaudeSessionID`,
  `internal/agent/claude_code_client.go:1554`) all delete
  `claude_code_rewind_pending`. `/reset-id` (`session.RekeyForDir`,
  `internal/session/session.go:1781`, marker arm at
  `internal/session/session.go:1823-1824`) deletes the CLI session id and arms
  `claude_code_rewind_pending` instead of dropping it: the rekeyed session
  keeps its transcript, so the next Claude Code turn starts a fresh CLI
  conversation and replays the kept prefix.
- Restart safety: the TUI carries the marker across saves in
  `sessionSidebarMetadata`/`restoreSessionMetadata`
  (`internal/tui/model.go:22732`/`internal/tui/model.go:22771`), and
  `hydrateClaudeRewindPending` reads the persisted marker
  (`internal/agent/claude_code_client.go:1490`), so a restart between
  commit and send still starts fresh. `Agent.SetClaudeCodeRewindPending`
  (`internal/agent/agent.go:4239`) and `Agent.ClaudeCodeRewindPending`
  (`internal/agent/agent.go:4249`) are the load-facing hooks, fed by
  `ClaudeCodeSessionStore.RewindPending`
  (`internal/session/claude_code_bridge.go:65`).
- **Moving the chat's folder.** A CLI conversation belongs to the folder it was created
  in. When `applySessionActiveCwd` (`internal/server/handler_session_cwd.go:329`) actually
  changes the folder, it drops a stored `claude_code_session_id` and arms the marker in the
  same metadata write, on whatever model the chat is on (the shared helper is
  `agent.ArmClaudeCodeRewind`, `internal/agent/claude_code_client.go:55`). Without this,
  switching back to Claude Code would `--resume` the old id from the new folder and fail
  every turn. An unchanged folder, or no stored id, arms nothing.

Tests: `internal/agent/claude_code_rewind_test.go`,
`internal/server/handler_rewind_claude_test.go`,
`internal/tui/claude_rewind_test.go`.

## Background tasks and queued messages

When the model starts a background Bash task, the CLI emits a `result`, keeps running,
later emits `system/task_notification`, wakes the model, and emits more assistant events
and another `result`. ocode keeps reading the stream, so the follow-up reply streams live
in the same chat turn, which shows as running for the whole wait.

The close rule runs after each `result` in `readClaudeCodeSegment` (the `switch` at
`internal/agent/claude_code_client.go:641-651`):

1. A user message is queued on the agent's injection queue, the segment has content,
   and the result is not an error: **park** the run and return.
2. Otherwise, if the result is not an error and the latest `background_tasks_changed`
   list is non-empty (`run.bgTasks`, set at `internal/agent/claude_code_client.go:486`):
   keep waiting and add a `… waiting for N background task(s)` row.
3. Otherwise a server chat with reuse on goes **idle** (see "Process reuse between
   turns"). Anything else closes stdin. The CLI exits once it is idle with no background
   task left.

Parking hands the reply so far back to Step as that call's assistant message
(`parkClaudeCodeSegment`, `internal/agent/claude_code_client.go:1014`) and keeps the process on
`GenericClient.claudeRunParked` (`parkClaudeCodeRun`, `internal/agent/claude_code_client.go:1093`). A
second parked run would orphan the first, so the stale one is killed. Step's
no-tool-call branch then continues the loop (`if a.claudeCodeRunParked() { continue }`,
`internal/agent/agent.go:2252-2253`) before the advisor done checkpoint. The loop drains the
injection queue before the next LLM call like any mid-turn injection (`internal/agent/agent.go:2061`). The next `chatClaudeCode` call takes
the parked run (`takeParkedClaudeCodeRun`, `internal/agent/claude_code_client.go:1105`) and writes the
message to the same process's stdin (`send`). The background task keeps running. The
transcript reads: assistant reply, user message, next assistant reply.

While waiting, `readClaudeCodeSegment` also selects on `ClaudeCodeInjectionSignal`
(`internal/agent/claude_code_client.go:436-446`). That channel is `injectionQueue.signalChan()`, a
buffered-1 channel pinged on every push (`internal/agent/agent.go:69`). `bindClaudeCodeClientHooks`
(`internal/agent/agent.go:4160`) sets it, next to `ClaudeCodeInjectionPending` (`internal/agent/agent.go:4191`), on
construction and on every client swap. A queued message is never sent while the CLI is
generating. It goes out only after a `result`, when the CLI is idle.

A parked run whose permission mode differs from the current mode is killed, and a fresh
`--resume` run starts (`chatClaudeCode`, `internal/agent/claude_code_client.go:189-194`). The CLI keeps
the mode it started with.

A parked run is ended by Stop, by a cancelled wait, and by any `Step` exit: `Step` defers
`closeParkedClaudeCodeRun` (`internal/agent/agent.go:1958`), and a cancelled wait calls
`stopClaudeCodeSegment` (`internal/agent/claude_code_client.go:450`). A Stop that reaches a
background task kills the process group, background tasks included (see "Stop: interrupt or
kill"). This matches the "Cancelling a turn" rule: a stopped turn leaves no background work
running. An idle process is not a parked run. `Step` leaves it alone and the next turn may
reuse it.

Usage, rows and writes:

- Each `result` reports only its own segment's usage. The results read by one chat call
  are summed into the returned message (`addClaudeCodeUsage`, `internal/agent/claude_code_client.go:1144`).
- Background rows are display-only Notice lines: `⋯ background: <description>` on
  `task_started`, `← background <summary>` on `task_notification`, and the waiting row.
  They are attached when the call returns, not live. Only the tool rows are live (see "Tool and usage reporting").
- The change recorder re-baselines on park (`rebaseline`, `internal/agent/claude_code_client.go:968`), so
  each segment's writes are recorded.

Known limits:

- A parked run on a client that is swapped mid-Step is not killed by the Step defer.
- If the CLI never wakes after its last background task, the call waits until Stop.

## Process reuse between turns (server chats)

Reuse keeps one CLI process between the turns of a server chat, so the CLI's own
conversation and prompt cache carry over. Code: `internal/agent/claude_code_reuse.go`.

- **Opt-in.** `Agent.SetClaudeCodeReuse(true)` is called only by `buildAgentSession`
  (`internal/server/agent_session.go:731`). The TUI, sub-agents and side queries never opt
  in, and a client with no `ClaudeCodeReuseFn` binding is off too
  (`claudeReuseOn`, `internal/agent/claude_code_reuse.go:62`). Those callers close the
  process after each turn, as before.
- **Going idle.** A turn whose result is not an error, whose content is non-empty and whose
  context is still live ends with `goIdleClaudeCodeSegment` (`claude_code_reuse.go:93`)
  instead of closing stdin. It builds the message, records the turn's file changes
  (`finishChanges(0)`), and `parkClaudeCodeIdle` (`claude_code_reuse.go:102`) holds the run
  in `GenericClient.claudeRunIdle`. That field is separate from `claudeRunParked`, which
  Step waits on. Only one idle run can exist: a second one kills the first.
- **Watching.** While idle, `watchIdleClaudeCodeRun` (`claude_code_reuse.go:128`) is the only
  reader of stdout. The run ends on an unprompted line that is not ignorable, when stdout
  closes, or when `claudeIdleTimeout` (10 minutes) passes. `claudeIdleIgnorable`
  (`claude_code_reuse.go:190`) ignores control responses, rate-limit notices and system
  events, except a `background_tasks_changed` that lists tasks.
- **Taking over.** `chatClaudeCode` calls `takeIdleClaudeCodeRun`
  (`claude_code_reuse.go:219`) when no parked run is waiting. The idle run continues the turn
  only if it is not marked stale, the turn carries no rewind marker, reuse is still on, the
  permission mode matches, its CLI session id is non-empty and equal to the stored one, and
  its launch key matches. The launch key (`claudeLaunchKey`, `claude_code_reuse.go:80`) covers
  the permission mode, model, effort, working directory and the full environment. Any other
  idle run is killed, and a fresh `--resume` start follows.
- A reused process that refuses the prompt (for example, it died while idle) is killed, and
  the prompt is sent once more to a fresh process. Only a reused run gets this retry
  (`chatClaudeCode`, `internal/agent/claude_code_client.go:238-248`).
- `resumeIdleClaudeCodeRun` (`claude_code_reuse.go:250`) starts the turn. Per-turn state is
  reset, the file baseline is taken now so edits made while the process was idle are not
  recorded as Claude's, and the turn becomes active in one step.
- **Approvals.** The approval wrapper refuses every bridge request unless the turn is active
  (`claudeCodeApproveForTurn`, `internal/agent/claude_code_approve.go:423-428`; `beginApproval`,
  `claude_code_reuse.go:401`). A request that reaches an idle or interrupted process is
  refused with `ocode has no active turn for this Claude Code session, so the request was
  refused`. The same gate covers AskUserQuestion.
- **Ending.** An idle run is closed by `Shutdown` (`internal/agent/agent.go:7443`, after reuse
  is switched off at `internal/agent/agent.go:7442`), by `ResetClaudeCodeConversation`
  (`internal/agent/agent.go:4232`), when the agent swaps its client
  (`internal/agent/agent.go:7164`), by the idle timeout, or by EOF. `parkClaudeCodeIdle`
  checks reuse again after it parks (`claude_code_reuse.go:120`), so a turn still stopping when
  Shutdown ran cannot leave a process behind. An idle run keeps its approval bridge and MCP
  config until it is killed.
- **Limits.** One CLI process per recently used server chat, and only for the idle timeout.
  A change to CLAUDE.md, settings or plugins reaches an idle process only after that process
  is replaced, because the CLI read them at start.

## Stop: interrupt or kill

Stop (TUI `Esc`, web/desktop Stop) cancels the chat call's context. `readClaudeCodeSegment`
(`internal/agent/claude_code_client.go:450`) hands the run to `stopClaudeCodeSegment`
(`internal/agent/claude_code_reuse.go:286`), which either interrupts the turn and keeps the
process, or kills the process group.

- **Interrupt is tried only when** reuse is on, the call is not waiting on a background task,
  the run has no background tasks (`run.bgTasks == 0`), the context did not reach its
  deadline, and `beginInterrupt` succeeds. That step moves the turn to interrupted in one
  step, and it refuses while an approval is in flight, so no approval can start after it.
- Every announced tool call that has no result yet gets a `cancelled` Done event first
  (`cancelOpenExternalTools`, `claude_code_reuse.go:382`), so no live row stays "running".
- `interruptClaudeCodeRun` (`claude_code_reuse.go:302`) writes a `control_request` with the
  `interrupt` subtype to stdin, then reads stdout until the `result` arrives, for up to
  `claudeInterruptTimeout` (3 seconds). On a result the process is parked idle and the turn's
  changes are recorded with exit code 1.
- **Kill instead** when a background task is running (including one that starts during the
  drain), an approval is in flight, the context deadline fired, the write to stdin fails,
  no result arrives in time, or stdout closes.

## Tool and usage reporting

Claude Code owns its internal tool loop, so its `tool_use` / `tool_result` events are
**display-only**. They reach the user in two ways, and neither ever becomes
`Message.ToolCalls`: creating real calls would make ocode execute the tools a second time
and trip the orphan/cancellation rules.

**Live rows (server only).** Each `tool_use` calls `sendExternalTool` with an
`ExternalToolEvent` (`internal/agent/claude_code_bridge.go:47`): the call id, the tool name and
the redacted arguments. The matching `tool_result` sends its output with `Done` set. Both are
passed through `redactClaudeNotice` and capped at 4000 bytes (`externalToolCap`,
`internal/agent/claude_code_client.go:803`). Arguments over the cap fall back to the readable
input summary (`externalToolArgs`, `internal/agent/claude_code_client.go:807`). The hook is bound
by `bindClaudeCodeClientHooks` (`internal/agent/agent.go:4181`) and read at call time, so an
`OnExternalTool` assigned after binding still receives events. The server sets it in
`internal/server/handler.go:1269` (sent as `tool_start` / `tool_result`) and
`internal/server/handler_sse.go:273` (the direct SSE path). Nothing else sets it: the TUI,
RC, ACP and `/btw` see only the persisted notice. Live rows are not kept. When the turn ends,
the messages snapshot replaces them with the persisted notice.

**Persisted notice.** Every row also goes into `Message.Notice`, the transcript's UI-only
record, which opens with the header line `Claude Code tools:` (`ClaudeToolNoticeHeader` in
Go; the web mirrors that literal, and a Go test pins the two together). It is never sent to a
model and never a `ToolCall`. The web and TUI render that notice above the answer.

Row format, one row per tool call:

- `tool_use` adds `→ <Name> <summary>`, for example
  `→ Bash description="List files" command="ls -la"`. The `→` stays while the call
  is running.
- The `tool_result` with the same id marks that row **in place**: `✓` on success,
  `✗` on error. A result whose call row sits in an earlier segment (a parked run)
  appends its own `✓ <Name>` or `✗ <Name>` row instead.
- The summary lists `description` first, then `command`, `file_path`, `path`,
  `pattern`, `query`, `url`. Each value is cut at 120 characters. A multi-line value
  (a heredoc) shows only its first line, followed by ` …`.

Hook failures add one row. A `system/hook_response` whose outcome is not success becomes
`✗ hook <name> (exit n): <first non-empty line of stderr, else of output>`
(`claudeHookFailureNotice`, `internal/agent/claude_code_client.go:847`). A successful hook adds
nothing. The CLI sends these events because `--include-hook-events` is set.

Caps: at most 40 rows per notice and 400 characters per row, applied when a row is
added. Marking a row in place adds nothing. Judge answer lines share the same list
and the same 40-row cap.

Redaction: call rows and judge lines pass through `redactClaudeNotice` (the
secrets-only registry) before they are stored. The in-place mark only replaces the
leading `→` of an already-redacted row. Transcripts saved before this change keep their old
`← <Name> ok|error` rows, which render as plain lines; there is no migration.

On the web, the header's rows follow the activity-notices display policy: an inline
  `NoticeBlock` per row when expanded, otherwise one collapsed `N activity notices` group
  (`MessageNoticeBlock`/`ToolNoticeRun`, `web/src/components/Chat/TurnParts.tsx`). A header
  with no rows renders nothing; any other notice stays a single line. The TUI keeps the `⚠` prefix for ordinary notices and omits it
for the header (`noticePrefix`, `internal/tui/model.go`), one line per row.

Lines recording an auto-continue judge answer to an AskUserQuestion (see "Approval
bridge") are added to the same notice; they are display-only too.

The `result` event's `usage` is parsed with the same Anthropic-shape parser as
the API providers (`input_tokens`, `output_tokens`, `cache_read_input_tokens`,
`cache_creation_input_tokens`), and the model is `claude-code/<alias>`. The
normal usage ledger and context gauge therefore see a provider-reported
"actual" token reading, not an estimate. Each `result` reports only its own stretch of the
CLI's work, so one chat call sums the results it read (`addClaudeCodeUsage`). `total_cost_usd` is deliberately NOT
booked as `Message.Spend`: it is an API-price estimate, not what a Pro/Max
subscription is billed.

### Context occupancy and context window

Claude Code's `result` event `usage` sums every internal API call, re-counting
the cached prefix once per tool-loop iteration, so it **inflates** the context
gauge. Occupancy is therefore taken from the **last top-level** `assistant` stream-json
event's `message.usage` (events with a `parent_tool_use_id` are sub-agent detail and are skipped), via
`anthropicContextOccupancy` (`input_tokens` + `cache_read_input_tokens` +
`cache_creation_input_tokens`), recorded as `TokenUsage.ContextOccupancy` and consumed by
`Agent.Step` for `LastInputTokens`/`warnIfNearWindow`. The summed `result` usage still fills
the normal ledger fields (prompt/completion/cache tokens).

The context-window size comes from `result.modelUsage[<requested model>].
contextWindow` (matched to the requested bare alias exactly, since
`modelUsage` can also carry side models such as Haiku). It is recorded as
`TokenUsage.ContextWindow`, preferred by `Handler.applySessionContext`,
`Handler.HandleSessionContext` (`/context`) and `buildTUIStatusSnapshot` over
`ModelWindow`; the two server entry points share `Handler.contextWindowMaxTokens`.
Before the first turn, `ModelWindow
("claude-code/*")` defaults to 200000 (the CLI observed 200k for sonnet-4-6
while models.dev's fallback for the bare name can claim 1M); it is upgraded to
the CLI-reported value after turn one. `Agent.ContextWindow()` exposes the
reported value (0 = unreported; callers fall back to `ModelWindow`), and is
nil-safe. Anchors: assistant-event usage `internal/agent/claude_code_client.go:507-512`; `anthropicContextOccupancy` `internal/agent/telemetry.go:115`; `TokenUsage.ContextOccupancy` `internal/agent/telemetry.go:28`; `Agent.Step` occupancy `internal/agent/agent.go:2171-2173`; `LastInputTokens` `internal/agent/agent.go:4007`; `result` usage `internal/agent/claude_code_client.go:627` and the `modelUsage` window read `internal/agent/claude_code_client.go:631`; `claudeCodeContextWindow` `internal/agent/claude_code_client.go:1263`; `TokenUsage.ContextWindow` `internal/agent/telemetry.go:32`; `ModelWindow` `internal/agent/models_registry.go:922`; `Agent.ContextWindow` `internal/agent/agent.go:4017`; `Handler.contextWindowMaxTokens` `internal/server/handler_session_state.go:403-413`; called by `Handler.applySessionContext` `internal/server/handler_session_state.go:365` (call at `internal/server/handler_session_state.go:393`) and `Handler.HandleSessionContext` `internal/server/handler.go:2764` (call at `internal/server/handler.go:2817`); `buildTUIStatusSnapshot` `internal/tui/model.go:17444`, context values at `internal/tui/model.go:17482-17489`.

### Reasoning effort (--effort)

`claudeCodeEffort` (`internal/agent/claude_code_client.go:1282`) maps ocode's
reasoning budget to the CLI's `--effort` flag, appended only when non-empty:
off (0) → flag omitted; low (1024) → `low`; med (8000) → `medium`; high
(16000) → `high`; xhigh (32000) → `xhigh`; max (65536) → `max`. The CLI
accepts `low|medium|high|xhigh|max`. Args: `internal/agent/claude_code_client.go:361-362` (the `--effort` append).

### Temperature

Temperature is not supported by the Claude Code CLI (verified `claude --help`
2.1.332: has `--effort`, no temperature flag). It is hidden in the TUI sidebar
and omitted from `TUIStatus` when the main model is `claude-code/*`, via the
shared predicate `agent.IsClaudeCodeModel`. Other model slots
(permission/small/recap/advisor/OCR/image/video/audio) remain enabled; the
advisor runs via its own Claude Code CLI call. Anchors: `IsClaudeCodeModel` `internal/agent/claude_code_client.go:86`; TUI sidebar `internal/tui/model.go:23117`; TUIStatus omission `internal/tui/model.go:17478`.

## Write tracking

Two paths record what Claude Code writes.

- **Edits from the stream.** A successful top-level `Edit`, `Write` or `NotebookEdit`
  result carries the file's original content in `tool_use_result`. ocode journals it
  as an undo snapshot only when the disk verifies against that result
  (`recordClaudeCodeFileEdit`, `internal/agent/claude_code_changes.go:242`), so the
  Changes tab can undo it. The exact bytes come from a capture of the file taken when
  the tool_use streams, when one verifies. A file the edit created has no backup and is
  not undoable from the tab. An edit that does not verify records no snapshot, and the
  stat diff below lists its file as a non-undoable write. When several edits to one file
  are batched in one CLI message, only the last keeps an undo. Sub-agent edits carry no
  `tool_use_result` and take the second path. Details:
  [Claude Code edits and writes](../changes-tab.md#claude-code-edits-and-writes).
- **Everything else, from a stat diff.** Each run (one CLI process) is wrapped in the
  same pre/post `StatBashRecorder` used for bash. The baseline is re-taken when a run
  parks or goes idle, so each segment's writes are recorded at the park, at the idle
  hand-off, or at the run's end. When an idle run takes its next turn the baseline is taken
  again, so edits made between turns are not recorded as Claude's. A Stop that interrupts
  the turn records the changes so far. Those
  touches enter the Changes tab as **non-undoable** external writes, and
  `snapshot.Store.RecordExternalWrite` advances `LastWriteSeq` / `ChangedSince` for the
  advisor write watermark. `Store.ChangedFiles` includes them too. A touch that is the
  echo of a tracked edit is dropped before it is recorded.

Because ocode's tools are not sent to the CLI, a Claude Code edit is undone from the
Changes tab, not through `undo_file_change`. An undo is refused when an external write
newer than its snapshot touched the same file, so an older edit cannot be undone past a
Claude Code Bash write or a concurrent process's write.
**Limit:** the stat diff scans the whole `WorkDir` and cannot distinguish Claude Code's
writes from a concurrent user, formatter or other-session write; those also advance the
watermark and block undo. Stat-diff writes outside `WorkDir` are not tracked.

## Model picker

When the `claude` CLI resolves, `GET /api/models` appends the
`claude-code/<alias>` rows and both pickers show a `Claude Code (external
harness)` section: the TUI `/models` picker and the web main-model picker. The
web advisor picker keeps its own synthetic read-only section and filters the
duplicate rows out. Other pickers (permission/small/recap/etc.) never offer
the external harness.

## Skills and slash commands

Claude Code discovers skills from `~/.claude/skills` and `.claude/skills`, the
same roots ocode scans, so installed skills are shared. Project `CLAUDE.md` is
read by Claude Code automatically because the CLI runs with `cmd.Dir = workDir`.
ocode's TUI slash commands are not forwarded; Claude Code's own slash commands
work in terminal mode (shape B).

## Permission mode

`claudeCodePermissionMode` (`internal/agent/claude_code_client.go`) maps ocode's
mode to CLI flags. `chatClaudeCode` refuses `locked` and `sandbox`, and refuses
when the permission-mode callback is nil.

| ocode mode | CLI flags | Who decides a tool call |
|---|---|---|
| `yolo` | `--permission-mode bypassPermissions --permission-prompts none` | Nobody: no bridge is started, Claude Code runs its tools itself. `/ban` and ocode's guards do not apply. |
| `normal` (auto-permission on or off) | `--permission-mode manual --permission-prompts host --mcp-config <0600 temp file> --permission-prompt-tool mcp__ocode__approve --disallowedTools mcp__ocode__approve` | ocode, through the approval bridge. |
| `locked`, `sandbox` | refused | Nothing runs. |

A side query always runs `plan`, whichever row applies (see "Side queries").

The auto-permission setting does not change the CLI flags. In `normal`, ocode's
own pipeline (static rules, `/ban`, the auto-permission judge, then the human)
decides each mapped tool call, and Claude's own `auto` classifier is never used.
`acceptEdits` is not used either.

In `yolo` (`bypassPermissions`) Claude Code also skips its own protections: it
does not prompt for writes to protected paths such as `.git` and `.claude`
(settings and tool config). Use `yolo` only in trusted projects.

A parked run or an idle run does not survive a permission-mode change: it is killed and a
fresh run starts, because the CLI keeps the mode it started with (`chatClaudeCode`,
`internal/agent/claude_code_client.go:189-194` for a parked run; `takeIdleClaudeCodeRun`,
`internal/agent/claude_code_reuse.go:234`, for an idle one).

## Approval bridge

`startClaudeCodeBridge` (`internal/agent/claude_code_bridge.go`) starts one
in-process MCP streamable-HTTP server per `normal`-mode run, and the run
closes it in its cleanup when the run ends. A run parked on a background task, or
idle between turns, keeps its bridge open until then.

- It listens on `127.0.0.1:0` and serves `/mcp` with one tool, `approve`. The
  CLI calls it as `mcp__ocode__approve`.
- Every request must carry `Authorization: Bearer <token>`. The token is 32 random
  bytes, compared in constant time.
- The MCP config is written to an `os.CreateTemp` file with mode `0600` and
  removed when the run ends.
- Each approval runs on its request context. Closing the bridge shuts the server
  down, which cancels any approval still waiting on a human, so a stopped run
  leaves no dialog behind.
- An approval is answered only while the turn is active. A request that reaches an idle or
  interrupted process is refused (see "Process reuse between turns").
- The config sets `"timeout": 1200000` (`claudeCodeBridgeToolTimeoutMS`, 20
  minutes). Without it the CLI aborts an HTTP tool call after 60 seconds, which is
  shorter than a human answer. Verified 2026-11-27 with CLI 2.1.332: 660-second
  waits succeeded with the key set.
- `startClaudeCodeRun` returns an error and does not fall back when no approval
  callback is bound (`ClaudeCodeApproveFn`). `bindClaudeCodeClientHooks` binds it
  on construction and on every client swap.

`ClaudeCodeApproveFn` sends `AskUserQuestion` to `answerClaudeCodeQuestion` and
every other tool to `decideClaudeCodeToolUse`.

### Tool decisions

`decideClaudeCodeToolUse` (`internal/agent/claude_code_approve.go`) maps the CLI
tool to an ocode tool (`mapClaudeCodeTool`):

| Claude Code | ocode |
|---|---|
| `Bash` | `bash` |
| `Write` | `write` |
| `Edit` | `edit` |
| `MultiEdit` | `multiedit` |
| `NotebookEdit` | `write` (on the notebook path) |
| `WebFetch` | `webfetch` |

- A mapped call runs `runToolCallWithContext` with a decide-only flag.
  `executeToolCallWithContext` checks the flag after `isToolAllowed`, records that
  the pipeline would allow the call, and returns without running it. Claude Code
  runs the tool itself, so ocode records no `ToolCall`.
- The blocking human asker is the attributed `subAgentPermAsker`, labelled
  `claude-code`. With no such asker, the call is denied with "approval required,
  but no approval surface is available in this session".
- An unmapped tool (`WebSearch`, `mcp__*`, `Agent`, ...) skips the judge and the
  pipeline. `askClaudeCodeUnmapped` checks a tool-level rule named
  `claude-code:<tool>` first (allow runs the call with no ask, deny refuses it),
  then asks the human under that name. An always-allow answer persists that rule.
- A read-only `Bash` or `Read` call never reaches the bridge: the CLI allows
  those itself in `manual` mode, so ocode's rules and `/ban` do not see them.

### Questions (AskUserQuestion)

`answerClaudeCodeQuestion` (`internal/agent/claude_code_approve.go`) converts the
CLI's `questions` into `tool.QuestionPrompt`s and then:

1. If auto-continue or an evaluable goal is on, the auto-continue question judge
   is offered the prompts first (`judgeClaudeCodeQuestion`). It answers only when
   the transcript already determines the answer. A run takes at most
   `AutoContinueChainCap` judge answers, and a deferral does not count against
   that cap. Each judge answer adds a line to the message's display-only `Notice`:
   "AskUserQuestion answered by the auto-continue judge: ...".
2. Otherwise, or when the judge defers, the blocking `Agent.SetQuestionAsker`
   callback shows the host's question dialog.

The reply is `allow` with `updatedInput` set to the original input plus an
`answers` object keyed by question text (`claudeCodeQuestionUpdatedInput`). Each
value is the typed text if one was given, otherwise the chosen label. Multi-select
labels are joined with `", "`. A dismissed question is denied with "the user
dismissed the question without answering".

Hosts:

- **Server:** the parked-question registry `childQuestionAsks`
  (`internal/server/child_question_asks.go`), one per session. Parked questions
  are listed in `pending_asks` (`handler_session_state.go`) and emitted as
  `question` SSE frames. `HandleAnswerQuestion` and `HandleDismissQuestion`
  (`handler_questions.go`) resolve them through `parkedQuestionFor` without taking
  `as.mu`. A question nobody answers times out after 10 minutes
  (`childPermAskTimeout`) and is dismissed.
- **TUI:** `newParkedQuestionAsker` (`internal/tui/question_parked.go`) is
  installed on the model and reuses the normal question dialog.

### Errors and authentication

The CLI reports most failures, such as `Not logged in`, as an `is_error` result
on stdout with an empty stderr. `finishClaudeCodeRun` surfaces that result text, and the last `result`'s `is_error` decides.
Text that looks like an auth failure (`claudeCodeAuthError`) becomes an error
that says `claude-code: not authenticated`, tells the user to run `claude` and sign
in again, and includes the CLI's text.

The CLI runs on the user's own subscription login. `cleanEnvForTerminal`
(`internal/agent/advisor_tool.go`) drops `ANTHROPIC_API_KEY` and
`ANTHROPIC_AUTH_TOKEN` from the environment, because a key would switch billing to
the API. `chatClaudeCode` and the advisor's CLI call both use it.

### Testing

`OCODE_LIVE_CLAUDE=1 go test ./internal/agent -run TestClaudeCodeBridgeLive` runs
a live bridge test (`claude_code_bridge_live_test.go`). It skips unless that
variable is set and `claude` is on `PATH`. The package `TestMain` points `HOME` at
a temp tree where the CLI finds no login, so the test restores the real home with
`setHomeTree`.

`OCODE_LIVE_CLAUDE=1 go test ./internal/agent -run TestClaudeCodeReuseLive` runs the live
reuse test (`claude_code_reuse_live_test.go`) under the same gate. The reuse unit tests are in
`internal/agent/claude_code_reuse_test.go`: takeover and its refusals, the launch key, the idle
timeout, Shutdown, unsolicited output, Stop interrupt and kill cases, and approvals refused
while idle.

The stdin, usage-summing, background-wait and parked-run paths are covered by
`TestChatClaudeCodeSendsPromptOnStdin`, `TestChatClaudeCodeSumsUsageAcrossResults`,
`TestChatClaudeCodeParksForQueuedMessageDuringBackgroundWait`, `TestChatClaudeCodeKillParkedRun`
and `TestInjectionQueueSignalChan` in `internal/agent/claude_code_client_test.go`.

Verified 2026-12-17: unit and race tests, `TestClaudeCodeReuseLive`, and a real `serve` run in
normal mode (three turns plus one Stop on one PID).

### Known gaps

The open items are listed in `TODO.md` under "Open: Claude Code approval bridge
follow-ups (2026-11-27)": the web `SET_MESSAGES` reducer can close a parked
question dialog, Pulse and the permission badge do not count parked questions,
`sudo` elevation through the bridge, RC-bridged sessions and the question judge,
and read-only tools
bypassing ocode's rules.

## System prompt

ocode's system-role messages (CLAUDE.md briefing, env block, etc.) are NOT
forwarded, and `--append-system-prompt` is not used. Claude Code loads
`CLAUDE.md` from `cmd.Dir`. ocode's tool definitions are NOT sent; Claude Code
owns its own tool set and executes them internally.
