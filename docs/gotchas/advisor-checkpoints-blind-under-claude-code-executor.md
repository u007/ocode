---
type: Gotcha
title: Advisor plan checkpoint, commit hold and advisor tool are blind under a claude-code executor
description: Under a claude-code/* main model the end-of-turn done review now reaches the advisor_gate judge, because Claude Code's executed calls count toward the turn facts and its file writes reach the snapshot store. The plan checkpoint and the before-commit hold still see no ToolCalls, and the executor has no advisor tool (a user decision). Done fix in the working tree 2026-12-06, not live-verified.
resource: internal/agent/claude_code_changes.go
tags:
  - advisor
  - claude-code
  - checkpoints
  - snapshot
  - gotcha
timestamp: 2026-12-06T14:08:44Z
status: active
---
# Advisor plan checkpoint, commit hold and advisor tool are blind under a claude-code executor

**Status: the end-of-turn "done" review is fixed and committed (`countBatch(resp.ExecutedTools)` in `internal/agent/agent.go`, test `TestClaudeCodeExecutedWritesReachDoneCheckpoint`). It is not live-verified on a running server, and the remote host runs 0.9.55 without the fix.** The plan checkpoint, the before-commit hold and the advisor tool are still blind under a claude-code executor (see "Still open").

## Symptom (before the fix)

With a `claude-code/*` model as the main executor and `advisor_checkpoints: ["plan", "done"]`:

- No advisor checkpoint fired: no first-write plan review, no end-of-turn review, no before-commit hold. No `ADVISOR` debug line was written either.
- A user "Ask advisor" prompt got "I don't have an advisor tool".

Evidence: session `ses_2026-12-05-220102-61b79588` (remote host, ocode 0.9.55, executor `claude-code/claude-haiku-5-5`).

## Why it happened

Claude Code runs Edit, Write, Bash and sub-agents inside its own CLI process. The assistant `Message` from `buildClaudeCodeMessage` had no `ToolCalls`; its tool activity was a display-only `Notice` (`internal/agent/claude_code_client.go:1078`). Tool results must never become `ToolCalls`, because Step would execute them a second time (`claude_code_client.go:561-563`). So the counters in `advisorCheckpointState.countBatch` (`internal/agent/advisor_checkpoint.go:137`) stayed at zero, and the done checkpoint's "nothing changed" predicate read `Store.ChangedFiles`, which ignored external writes.

## Fixed: the done review

- **Calls are counted.** The claude-code stream records each call it sees in `Message.ExecutedTools` (`json:"-"`; `noteExecuted` at `internal/agent/claude_code_changes.go:554`, called from the stream at `claude_code_client.go:542`, set at `claude_code_client.go:1073`). The type is documented as display and counting only, never copied into `ToolCalls`. `Step` counts that list in its no-ToolCalls branch (`internal/agent/agent.go:2248`, `ckpt.countBatch(resp.ExecutedTools)`), so `writeCalls`, `filesWritten`, `tool_calls_by_name` and `bash_commands` now reach the judge and the threshold fallback. A top-level call counts only when its result came back successful. A sub-agent's call counts once seen (`ranCalls`, `internal/agent/claude_code_changes.go:574`).
- **Writes reach the store.** A successful top-level Edit, Write or NotebookEdit result becomes a journaled undo snapshot when the disk verifies against it (`recordClaudeCodeFileEdit`, `claude_code_changes.go:242`, through `Store.BackupPreImage` at `internal/snapshot/snapshot.go:381` and `RegisterVerifiedWrite`). Every other write, and a top-level edit that does not verify, reaches `RecordExternalWrite` through the stat recorder's write hook (`claude_code_client.go:381`), as a non-undoable row. `Store.ChangedFiles` (`snapshot.go:830`) now includes external writes, so `advisorNoSessionChanges` (`advisor_checkpoint.go:389`) is false and the judge is asked.
- **Echoes are not new changes.** A touch that is the post-write state of a tracked edit is dropped before the hook and the touch cap (`claudeCodeUntrackedTouches`, `claude_code_changes.go:530`, wired by `changes.WithTouchFilter` at `claude_code_client.go:380`). `RecordExternalWrite` also ignores such echoes (`snapshot.go:539`).
- **One source of truth per fact.** The per-turn counts come from the executed-call list and the file set from the snapshot store. `session_changed_files` (`ChangedFiles`) and `changed_since_last_review` (`ChangedSince`) now list the same external writes, so the judge no longer sees two lists that disagree.

### Known limits of the done fix

- A Bash write or delete by Claude Code, and a sub-agent's edit, have no pre-image: they stay non-undoable stat rows. They still count for the review and the file list.
- A sub-agent's result has no `tool_use_result`, so it gets no snapshot.
- A stream line over 4 MB can break the run (pre-existing), so that run's calls may not be counted.
- A top-level edit whose result does not verify gets no snapshot. Its file is still counted, as a non-undoable external write.
- Several edits to one file in one CLI message: only the last keeps an undo (see the changes tab, "Claude Code edits and writes").

### Tests

- `TestClaudeCodeExecutedWritesReachDoneCheckpoint` (`internal/agent/claude_code_changes_test.go:575`) drives `Step` with an `ExecutedTools` entry through a mock client and asserts the done review ran. It does not run a real claude-code stream.
- The stream path is covered by the other `TestClaudeCode*` tests in `internal/agent/claude_code_changes_test.go` (from `:168`, including the capture and undo-verification tests), `internal/changes/claude_code_touch_test.go`, and `internal/snapshot/preimage_test.go` (`TestChangedFilesIncludesExternalWrites` at `:190`).
- Not live-verified: no run against a running server with a claude-code executor has confirmed a done review fires.

## Still open

### Plan checkpoint

`advisorPlanCheckpoint` returns when `len(resp.ToolCalls) == 0` (`advisor_checkpoint.go:270`). The first write batch ran inside the CLI, so no plan review fires. This is the decided scope: the plan checkpoint does not apply to claude-code. The `ExecutedTools` comment in `agent.go` gives the reason: those tools have already run, so there is nothing left to review before they execute.

### Before-commit hold

`advisorCommitHold` scans only `resp.ToolCalls` (`advisor_checkpoint.go:407`). A `git commit` that Claude Code runs is never held. This is also out of scope for claude-code.

### Advisor tool

`AdvisorTool` is registered in ocode's native tool map (`internal/agent/agent.go:1746`), and Claude Code never receives that map. The only MCP server handed to the CLI is the approval bridge, `--mcp-config` plus `--disallowedTools mcp__ocode__approve` (`claude_code_client.go:319-326`). The bridge exposes one tool, `approve` (`internal/agent/claude_code_bridge.go:213`). By user decision, the advisor tool is not bridged to Claude Code, which is assumed to have its own. So the executor has no `advisor` tool. The `advisor_claude_code` key (session metadata at `internal/server/advisor_session.go:32`, prompt at `internal/agent/advisor_tool.go:565`) concerns how the advisor itself runs, see [advisor Claude Code backend](../concepts/advisor-claude-code-backend.md). It gives the executor no route to the advisor.

## Related

- [Advisor gate judge (advisor_gate)](../concepts/advisor-gate-judge.md): the checkpoint and judge design, with the claude-code blind-spot subsection.
- [Claude Code as a main LLM model and agent backend](../concepts/claude-code-main-model.md): the write tracking and tool reporting that the done fix relies on.
- [File-edit snapshot and undo](../file-edit-snapshot.md): the snapshot store the Claude Code edits are journaled into.
- [Advisor checkpoints must wait for a pending permission/question ask](advisor-checkpoints-must-wait-for-a-pending-ask.md)
