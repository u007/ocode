---
type: Concept
title: Claude Code as a main LLM model and agent backend
description: Claude Code CLI as ocode's main model over stream-json: session ids, permission-mode mapping, the approval bridge, background-task waits with queued messages, kept-prefix replay after a deferred rewind or /reset-id, PTY comparison.
tags:
  - claude-code
  - provider
  - streaming
  - pty
  - permissions
  - approval-bridge
  - background-tasks
  - rewind
timestamp: 2026-12-08T14:43:05Z
---

# Claude Code as a main LLM model and agent backend

## Two integration shapes

### A. Structured stream-json (implemented)

Run `claude -p --verbose --output-format stream-json --input-format stream-json` per
run, with `--resume <sid>` when a session id is stored. The prompt is written to stdin
as a stream-json `user` message, not as a positional argument, and stdin stays a pipe.
Parse JSONL events: `system/init` (capture session_id), `assistant` (text blocks →
OnDelta), `result` (final text + usage), and the background-task events described in
"Background tasks and queued messages". Only the latest user message is forwarded;
Claude Code keeps its own history under the captured session id. One process spans
several calls only while it is parked on a background task. Otherwise stdin closes
after the result and the CLI exits.

Pros: typed deltas, token usage, clean cancellation (a cancelled call kills the process group),
no PTY/websocket terminal plumbing, works in TUI and web identically.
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
a new chat's first turn is not mistaken for a resumed one.

## Side queries (`/btw` and peer ask)

A side query is built by `newSideQueryAgent` (`internal/agent/ask.go`), behind
`AskLoopAsync` for web and TUI `/btw` and behind `AskPeer`. Its client has
`claudeSideQuery` set. `NewAgent` binds the claude-code hooks before the project root
is set, so `newSideQueryAgent` binds them again afterwards. Without that rebind the
side client had an empty WorkDir, its stored id was never hydrated, and a chat with
prior turns failed with the missing-session-id error.

- **Fork, read-only.** The side client resumes the main chat's stored id with
  `--resume <sid> --fork-session`, plus `--no-session-persistence` and the tool allowlist
  (`internal/agent/claude_code_client.go:287-297`). It reads the main CLI history and
  writes nothing back into it. The fork itself is not kept on disk either, so a live
  fork left the parent's jsonl size and the project's jsonl file count unchanged.
- **Plan mode plus a tool allowlist.** In `chatClaudeCode`, a side query always runs CLI
  mode `plan`, whatever the main chat's mode (`internal/agent/claude_code_client.go:122-124`).
  It also passes `--permission-prompts none` (`internal/agent/claude_code_client.go:264-266`), because the CLI default in print
  mode is `host`, which can wait on a prompt tool. `plan` alone is not read-only: a live
  write request got a plan and wrote a plan file under `~/.claude/plans/`, which contradicts
  "the aside is not kept". The side query therefore also passes `--tools Read,Glob,Grep`
  (`internal/agent/claude_code_client.go:296`), a built-in allowlist rather than a denylist. On a throwaway session a read
  question got a normal answer, and a write request got "Write disabled" with no file or
  plan file created. In `yolo`, `bypassPermissions` therefore does not reach an aside.
- **Never saved.** `persistClaudeSessionID` returns for a side client before it sets the
  in-memory id (`internal/agent/claude_code_client.go:1204-1209`), so the fork's id is not
  kept in memory either. A second aside re-forks the main session rather than resuming a
  fork that was never written to disk. The fork's id is never written to session metadata,
  so an aside cannot repoint the main chat or clear `claude_code_rewind_pending`. The fork's
  CLI session is not kept on disk either (`--no-session-persistence`).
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
  (`internal/agent/agent.go:4029`): it kills any parked CLI run (which would
  otherwise keep the abandoned conversation alive and take the next message in
  place of a fresh session), clears the in-memory CLI session id, and arms the
  `ClaudeCodeRewindMetadataKey` = `claude_code_rewind_pending` marker
  (`internal/agent/claude_code_client.go:30`). It returns false for non-Claude
  clients, so the commit paths are safe to call unconditionally. The marker is
  a durable session-metadata flag under the constant above: armed means the
  next Claude Code turn must start a fresh CLI conversation and replay the
  kept transcript instead of resuming a stored id.
- The same commit paths persist `delete(claude_code_session_id)` plus
  `claude_code_rewind_pending = true` through `session.UpdateMetadataForDir`
  BEFORE the durable transcript truncation, so a metadata failure aborts
  with the transcript intact: `Handler.commitPendingRewindTurn`
  (`internal/server/agent_session.go:2385`, marker write at
  `internal/server/agent_session.go:2391-2394`, reset at
  `internal/server/agent_session.go:2433`), `model.commitRCRequestRewind`
  (`internal/tui/model.go:17187`, marker write at
  `internal/tui/model.go:17191-17194`, reset at `internal/tui/model.go:17229`),
  and the TUI message-picker restore (`internal/tui/picker.go:969`, reset at
  `internal/tui/picker.go:969`, marker armed on a non-Claude model at
  `internal/tui/picker.go:974`). A restart between commit and the next send
  therefore cannot resume the old CLI session.
- On the next turn `chatClaudeCode`
  (`internal/agent/claude_code_client.go:161-178`) resolves the rewind marker
  before hydrating the stored id (a stale persisted id must not win), then
  clears the in-memory id, so `--resume` is not passed and a fresh CLI session
  starts. The `hasPriorClaudeConversation` guard is bypassed only when the
  marker is set (`takeClaudeRewindPending` or `hydrateClaudeRewindPending`);
  a missing id without the marker still errors, so history is never lost
  silently. When `lastUserStart > 0`, the kept prefix is replayed into the
  first prompt as `[ocode:rewind-context] … [/ocode:rewind-context]` via
  `claudeCodeRewindContext` (`internal/agent/claude_code_client.go:1044`).
  A fork at the kept prefix is impossible: `claude --help` exposes `--fork-session`
  (side queries use it, see "Side queries") but no resume-at-message/uuid cut. Shortcut: tool calls and non-text blocks are not
  replayed (`internal/agent/claude_code_client.go:1044-1071`).
- The marker is cleared when a new CLI session id is captured:
  `Handler.persistClaudeCodeSessionID`
  (`internal/server/agent_session.go:3138`, marker delete at
  `internal/server/agent_session.go:3151-3154`), the bridge `Save`
  (`internal/session/claude_code_bridge.go:29`, marker delete at
  `internal/session/claude_code_bridge.go:36`), and the client capture path
  (`persistClaudeSessionID`,
  `internal/agent/claude_code_client.go:1210-1211`) all delete
  `claude_code_rewind_pending`. `/reset-id` (`session.RekeyForDir`,
  `internal/session/session.go:1776`, marker arm at
  `internal/session/session.go:1818-1819`) deletes the CLI session id and arms
  `claude_code_rewind_pending` instead of dropping it: the rekeyed session
  keeps its transcript, so the next Claude Code turn starts a fresh CLI
  conversation and replays the kept prefix.
- Restart safety: the TUI carries the marker across saves in
  `sessionSidebarMetadata`/`restoreSessionMetadata`
  (`internal/tui/model.go:22430`/`internal/tui/model.go:22469`), and
  `hydrateClaudeRewindPending` reads the persisted marker
  (`internal/agent/claude_code_client.go:1161-1176`), so a restart between
  commit and send still starts fresh. `Agent.SetClaudeCodeRewindPending`
  (`internal/agent/agent.go:4046`) and `Agent.ClaudeCodeRewindPending`
  (`internal/agent/agent.go:4056`) are the load-facing hooks, fed by
  `ClaudeCodeSessionStore.RewindPending`
  (`internal/session/claude_code_bridge.go:39`).

Tests: `internal/agent/claude_code_rewind_test.go`,
`internal/server/handler_rewind_claude_test.go`,
`internal/tui/claude_rewind_test.go`.

## Background tasks and queued messages

When the model starts a background Bash task, the CLI emits a `result`, keeps running,
later emits `system/task_notification`, wakes the model, and emits more assistant events
and another `result`. ocode keeps reading the stream, so the follow-up reply streams live
in the same chat turn, which shows as running for the whole wait.

The close rule runs after each `result` in `readClaudeCodeSegment` (the `switch` at
`internal/agent/claude_code_client.go:529-540`):

1. A user message is queued on the agent's injection queue, the segment has content,
   and the result is not an error: **park** the run and return.
2. Otherwise, if the result is not an error and the latest `background_tasks_changed`
   list is non-empty (`run.bgTasks`, `internal/agent/claude_code_client.go:407-411`): keep waiting and
   add a `… waiting for N background task(s)` row.
3. Otherwise close stdin. The CLI exits once it is idle with no background task left.

Parking hands the reply so far back to Step as that call's assistant message
(`parkClaudeCodeSegment`, `internal/agent/claude_code_client.go:738`) and keeps the process on
`GenericClient.claudeRunParked` (`parkClaudeCodeRun`, `internal/agent/claude_code_client.go:814`). A
second parked run would orphan the first, so the stale one is killed. Step's
no-tool-call branch then continues the loop (`if a.claudeCodeRunParked() { continue }`,
`internal/agent/agent.go:2146-2148`) before the advisor done checkpoint. The loop top drains the injection
queue like any mid-turn injection (`internal/agent/agent.go:1955`). The next `chatClaudeCode` call takes
the parked run (`takeParkedClaudeCodeRun`, `internal/agent/claude_code_client.go:826`) and writes the
message to the same process's stdin (`send`). The background task keeps running. The
transcript reads: assistant reply, user message, next assistant reply.

While waiting, `readClaudeCodeSegment` also selects on `ClaudeCodeInjectionSignal`
(`internal/agent/claude_code_client.go:369-377`). That channel is `injectionQueue.signalChan()`, a
buffered-1 channel pinged on every push (`internal/agent/agent.go:69`). `bindClaudeCodeClientHooks`
(`internal/agent/agent.go:3975`) sets it, next to `ClaudeCodeInjectionPending` (`internal/agent/agent.go:3999`), on
construction and on every client swap. A queued message is never sent while the CLI is
generating. It goes out only after a `result`, when the CLI is idle.

A parked run whose permission mode differs from the current mode is killed, and a fresh
`--resume` run starts (`chatClaudeCode`, `internal/agent/claude_code_client.go:145-153`). The CLI keeps
the mode it started with.

Stop, cancel and any `Step` exit kill the CLI process group, background tasks included.
`Step` defers `closeParkedClaudeCodeRun` (`internal/agent/agent.go:1859`), and a cancelled wait kills the
run directly (`internal/agent/claude_code_client.go:374-375`). This is intended and matches the "Cancelling
a turn" rule: a stopped turn leaves no background work running.

Usage, rows and writes:

- Each `result` reports only its own segment's usage. The results read by one chat call
  are summed into the returned message (`addClaudeCodeUsage`, `internal/agent/claude_code_client.go:865`).
- Background rows are display-only Notice lines: `⋯ background: <description>` on
  `task_started`, `← background <summary>` on `task_notification`, and the waiting row.
  They are attached when the call returns, not live.
- The change recorder re-baselines on park (`rebaseline`, `internal/agent/claude_code_client.go:695`), so
  each segment's writes are recorded.

Known limits:

- A parked run on a client that is swapped mid-Step is not killed by the Step defer.
- If the CLI never wakes after its last background task, the call waits until Stop.

## Tool and usage reporting

Claude Code owns its internal tool loop, so its `tool_use` / `tool_result`
events are **display-only**. They are joined into `Message.Notice`, which opens with
the header line `Claude Code tools:` (`ClaudeToolNoticeHeader` in Go; the web mirrors that
  literal, and a Go test pins the two together), and they never become `Message.ToolCalls`: creating real calls would make ocode
execute the tools a second time and trip the orphan/cancellation rules. The web and
TUI render that notice above the answer.

The calls ocode needs for counting go in `Message.ExecutedTools` (`json:"-"`, never sent
to a model). `Step` counts them in its no-ToolCalls branch, so the advisor's done review
sees the turn's writes and commands; nothing executes them. A top-level call counts only
when its result succeeded. Advisor scope: [advisor gate judge, blind spot](advisor-gate-judge.md#blind-spot-a-claude-code-executor).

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

Caps: at most 40 rows per notice and 400 characters per row, applied when a row is
added. Marking a row in place adds nothing. Judge answer lines share the same list
and the same 40-row cap.

Redaction: call rows and judge lines pass through `redactClaudeNotice` (the
secrets-only registry) before they are stored. The in-place mark only replaces the
leading `→` of an already-redacted row. The notice is never sent to a model and is
never a `ToolCall`. Transcripts saved before this change keep their old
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
event's `message.usage` (events with a `parent_tool_use_id` are sub-agent detail and are skipped) (`input_tokens` + `cache_read_input_tokens` +
`cache_creation_input_tokens` via `anthropicContextOccupancy`), recorded as
`TokenUsage.ContextOccupancy` and consumed by `Agent.Step` for
`LastInputTokens`/`warnIfNearWindow`. The summed `result` usage still fills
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
nil-safe. Anchors: assistant-event usage `internal/agent/claude_code_client.go:423-433`; `anthropicContextOccupancy` `internal/agent/telemetry.go:115`; `TokenUsage.ContextOccupancy` `internal/agent/telemetry.go:28`; `Agent.Step` occupancy `internal/agent/agent.go:2066-2067`; `LastInputTokens` `internal/agent/agent.go:3901`; `result` usage `internal/agent/claude_code_client.go:518` and `internal/agent/claude_code_client.go:522`; `claudeCodeContextWindow` `internal/agent/claude_code_client.go:984`; `TokenUsage.ContextWindow` `internal/agent/telemetry.go:32`; `ModelWindow` `internal/agent/models_registry.go:922`; `Agent.ContextWindow` `internal/agent/agent.go:3911`; `Handler.contextWindowMaxTokens` `internal/server/handler_session_state.go:386` (`internal/server/handler_session_state.go:387-395`); called by `Handler.applySessionContext` `internal/server/handler_session_state.go:348` (call at `internal/server/handler_session_state.go:376`) and `Handler.HandleSessionContext` `internal/server/handler.go:2684` (call at `internal/server/handler.go:2737`); `buildTUIStatusSnapshot` `internal/tui/model.go:17251`, context values at `internal/tui/model.go:17373-17386`.

### Reasoning effort (--effort)

`claudeCodeEffort` (`internal/agent/claude_code_client.go:1003`) maps ocode's
reasoning budget to the CLI's `--effort` flag, appended only when non-empty:
off (0) → flag omitted; low (1024) → `low`; med (8000) → `medium`; high
(16000) → `high`; xhigh (32000) → `xhigh`; max (65536) → `max`. The CLI
accepts `low|medium|high|xhigh|max`. Args: `internal/agent/claude_code_client.go:275-285` (the `--effort` append at `internal/agent/claude_code_client.go:283-285`).

### Temperature

Temperature is not supported by the Claude Code CLI (verified `claude --help`
2.1.332: has `--effort`, no temperature flag). It is hidden in the TUI sidebar
and omitted from `TUIStatus` when the main model is `claude-code/*`, via the
shared predicate `agent.IsClaudeCodeModel`. Other model slots
(permission/small/recap/advisor/OCR/image/video/audio) remain enabled; the
advisor runs via its own Claude Code CLI call. Anchors: `IsClaudeCodeModel` `internal/agent/claude_code_client.go:58`; TUI sidebar `internal/tui/model.go:22809-22813`; TUIStatus omission `internal/tui/model.go:17285`.

## Write tracking

Two paths record what Claude Code writes.

- **Edits from the stream.** A successful top-level `Edit`, `Write` or `NotebookEdit`
  result carries the file's original content in `tool_use_result`. ocode journals it
  as an undo snapshot only when the disk verifies against that result
  (`recordClaudeCodeFileEdit`, `internal/agent/claude_code_changes.go:231`), so the
  Changes tab can undo it. The exact bytes come from a capture of the file taken when
  the tool_use streams, when one verifies. A file the edit created has no backup and is
  not undoable from the tab. An edit that does not verify records no snapshot, and the
  stat diff below lists its file as a non-undoable write. When several edits to one file
  are batched in one CLI message, only the last keeps an undo. Sub-agent edits carry no
  `tool_use_result` and take the second path. Details:
  [Claude Code edits and writes](../changes-tab.md#claude-code-edits-and-writes).
- **Everything else, from a stat diff.** Each run (one CLI process) is wrapped in the
  same pre/post `StatBashRecorder` used for bash. The baseline is re-taken when a run
  parks, so each segment's writes are recorded at the park or at the run's end. Those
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

## Approval bridge

`startClaudeCodeBridge` (`internal/agent/claude_code_bridge.go`) starts one
in-process MCP streamable-HTTP server per `normal`-mode run, and the run
closes it in its cleanup when the run ends. A run parked on a background task keeps its
bridge open until then.

- It listens on `127.0.0.1:0` and serves `/mcp` with one tool, `approve`. The
  CLI calls it as `mcp__ocode__approve`.
- Every request must carry `Authorization: Bearer <token>`. The token is 32 random
  bytes, compared in constant time.
- The MCP config is written to an `os.CreateTemp` file with mode `0600` and
  removed when the run ends.
- Each approval runs on its request context. Closing the bridge shuts the server
  down, which cancels any approval still waiting on a human, so a stopped run
  leaves no dialog behind.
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

The stdin, usage-summing, background-wait and parked-run paths are covered by
`TestChatClaudeCodeSendsPromptOnStdin`, `TestChatClaudeCodeSumsUsageAcrossResults`,
`TestChatClaudeCodeParksForQueuedMessageDuringBackgroundWait`, `TestChatClaudeCodeKillParkedRun`
and `TestInjectionQueueSignalChan` in `internal/agent/claude_code_client_test.go`.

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
