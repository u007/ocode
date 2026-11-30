---
type: Concept
title: TUI @ File Autocomplete (Cursor-Aware Span and Open-Editor Defaults)
description: 'The TUI chat input @ file completion: opens when @ is typed anywhere in the input, resolves a cursor-aware token span (not LastIndex), preserves trailing text and cursor on accept, and defaults to the IDE open editors before the file cache, deduped. Includes the known cwd bug in buildFileListCache.'
resource: internal/tui/slash_popup.go; internal/tui/slash_popup_test.go; internal/tui/model.go (ideOpenEditors, relPath)
tags:
  - tui
  - autocomplete
  - files
  - ide
  - input
timestamp: 2026-11-30T10:45:00Z
status: active
---
# TUI @ File Autocomplete (Cursor-Aware Span and Open-Editor Defaults)

The chat input's `@` file completion. Typing `@` anywhere in the input opens the file popup; the popup's contents and acceptance are governed by the rules below. Implementation: `internal/tui/slash_popup.go` (`activeAtTokenSpan`, `updateSlashPopupState`, `openedFileSuggestions`, `acceptPopupSuggestion`).

## Trigger and token span

- The popup opens when `@` is typed anywhere in the input, not only at line start. `activeAtTokenSpan` (`slash_popup.go:387`) scans the current line up to `m.input.Column()` (a rune index) for the last `@` that is not separated from the cursor by whitespace.
- `@` must start the line or follow whitespace, so an email like `a@b` never opens the popup (start > 0 requires `unicode.IsSpace(lineRunes[start-1])`).
- Scanning stops at the first whitespace before the cursor, so only the token ending at the cursor is considered. There is no separate `LastIndex`/global scan: all three callers (popup state, filter header, acceptance) share this one parse.
- Multi-line inputs are handled by line: the function splits on `\n` and uses `m.input.Line()` to pick the active line; byte offsets are computed from the preceding lines.

## Acceptance

`acceptPopupSuggestion` (`slash_popup.go:491`) replaces only the span from `@` to the cursor with the selected path, preserves everything after the cursor as `tail`, and restores the cursor after the inserted path (verified on a second line too). A trailing space is appended only when `tail` is empty or does not already start with whitespace.

Because bubbles textarea v2.1.0 `CursorUp` moves one visual row (stepping within a soft-wrapped line before crossing logical lines), the restore loops `for m.input.Line() > row { m.input.CursorUp() }` on the real logical line rather than a counted logical-line index; `TestAtFilePopupEnterCursorWithWrappedLines` covers width 20 with `@scr` accepted on a wrapped first line, asserting line 0 and the column after the inserted path.

## Default listing (empty token)

When the token is empty (`@` alone), the popup lists `m.ideOpenEditors` first (via `openedFileSuggestions`, `slash_popup.go:424`), rendered project-relative through `relPath` (`model.go`), with tabs outside `workDir` dropped. Then the file cache (`filterFileCache` with an empty query) is appended, and the whole list is deduped by `name` (`dedupeSlashSuggestions`). When no IDE is connected (`ideOpenEditors` empty), the open-editor section is empty and the popup falls back to the normal file list. There is no "recent files" source; only open editors and the file cache.

Typed queries keep the fuzzy filter over all files (`filterFileCache` with the lowercased token).

## Known limitation

`buildFileListCache` (`slash_popup.go:338`) walks `"."` (the process working directory) instead of `m.workDir`. On a desktop app launched with cwd `/`, or a session whose project differs from cwd, the `@` file list is built from the wrong tree. Tracked in `TODO.md`; not fixed by this change.

## Tests

`internal/tui/slash_popup_test.go` covers: cursor-aware table (mid-text, email, non-ASCII, second line, earlier `@`), popup opening mid-text/second line, trailing text and cursor preserved on accept, open-editors-first with dedup, cache fallback when no IDE, and query search over all files.
