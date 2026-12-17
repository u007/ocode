---
type: Concept
title: File-Edit Snapshot & Undo Mechanism
description: ocode takes a per-agent file snapshot before every write/edit/patch it runs (a Claude Code edit is journaled from its result instead) and provides an undo_file_change tool to revert by tool_call_id.
tags:
  - snapshot
  - backup
  - undo
  - file-edit
  - safety
timestamp: 2026-12-17T15:35:06Z
---
# File-Edit Snapshot & Undo Mechanism

ocode takes a **snapshot/backup of a file immediately before any modifying tool it runs writes to it** (Claude Code's own edits are the exception, see below), and exposes an `undo_file_change` tool to revert that tool call. This is the project's edit-safety mechanism — it does NOT rely on `git stash`/`git checkout --`/`git reset --hard` (those are explicitly forbidden in `CLAUDE.md` as a coping strategy).

## Where the snapshots live
- Package: `internal/snapshot`.
- `Store.Backup(path, toolCallID)` reads the file's current bytes and writes a copy to the global **`<GlobalDataDir>/project/{slug}/snapshots/`** dir (ocode's global data dir, scoped per project by the git-root SHA-256 slug) on disk. Only metadata lives in RAM, so large files are safe (`Store.Backup`, `internal/snapshot/snapshot.go:354`).
- Each `Snapshot` records `OriginalPath`, `BackupPath` (empty = file was new → undo = delete), `ToolCallID`, and `AgentStep`.

## What triggers a snapshot
Every modifying tool backs up *before* mutating:
- Write/edit/multi_edit/multi_file_edit/replace_lines/delete — `internal/tool/file.go` reads `prev` then calls `store.Backup(safe, tcID)` before `os.WriteFile`, and `store.RegisterWrite` after success (see `file.go:1003-1052`, `:1157-1167`; RegisterWrite call sites at lines 1052, 1167, 1231, 1317, 1446, 1602).
- Patch tool — `internal/tool/patch.go:464` calls `snapshot.Backup` before applying.
- Claude Code's Edit, Write and NotebookEdit are run by the CLI, which writes first, so ocode does not back them up before the write in the usual way. The raw bytes of the target are captured when the tool_use streams, and the undo is recorded after the write (`recordClaudeCodeFileEdit`, `internal/agent/claude_code_changes.go:242`, which calls `Store.BackupPreImage`, `internal/snapshot/snapshot.go:381`, then `Store.RegisterVerifiedWrite`). The undo is recorded only when the disk holds exactly the content the tool result reports; an edit that does not verify gets no snapshot. It is undone from the Changes tab, not through `undo_file_change`, because ocode's tools are not sent to the CLI. Details: [changes tab, Claude Code edits and writes](changes-tab.md#claude-code-edits-and-writes).
- Formatter — `internal/tool/formatter.go:149` backs up before formatting.
- Config write-back — `internal/config/ocodeconfig.go:3633` (the package-level `snapshot.Backup`, `internal/snapshot/snapshot.go:341`).

## Undo
- `internal/tool/undo.go` exposes **`undo_file_change`** (name `undo_file_change`). Pass the original `tool_call_id` of a write/edit/multi_edit/multi_file_edit/replace_lines/delete; it restores all affected files to their pre-edit state via `Store.UndoByToolCallID`.
- `defaultUndoMaxAgeDelta = 10`: undo is refused once the snapshot is **more than 10 agent steps old** (`internal/tool/undo.go:16`). Configurable via `ocode.undo_max_age_delta` (`Ocode.UndoMaxAgeDelta`).
- Conflict guards in `UndoByToolCallID` (`Store.UndoByToolCallID`, `internal/snapshot/snapshot.go:601`): refuses if **another agent wrote the file after this agent's write**, or if **this agent made a newer still-active write** to the same file (within the undo window).
- A package-level `globalStore` powers backward-compatible **TUI undo/redo** and config backup (`internal/snapshot/snapshot.go:331`).

## Gotchas
- Snapshots are per-agent and expire by agent-step count, not wall-clock time. After 10 steps (the default) the backup is still on disk but can no longer be undone via the tool.
- Cross-agent writes to the same path block undo for the earlier agent (prevents clobbering another agent's work).
- Backups accumulate under `<GlobalDataDir>/project/{slug>/snapshots/`; there is no documented automatic GC beyond agent unregister (`UnregisterAgent`). Because the store lives outside the project working directory, it never enters the project's git tree.

## See also
- `CLAUDE.md` — forbids `git stash`/`git reset --hard`/`git checkout -- <file>`/`git clean -fd` as a default coping strategy (the snapshot store is the supported alternative).
- `internal/tool/undo.go`, `internal/snapshot/snapshot.go`, `internal/tool/file.go`, `internal/tool/patch.go`