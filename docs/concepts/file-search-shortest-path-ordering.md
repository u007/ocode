---
type: Concept
title: 'File search result ordering: shortest path first'
description: 'How file-name search results are ordered: relevance first, then shortest path as tiebreak, with shared Go/TS helpers and explicit carve-outs for content search. Amended 2026-10-20: added what the index contains and why a filter can return fewer matches than expected (walk truncation + virtualizer tail clipping), cross-linked to file-tree-walk-budget.md. Amended 2026-11-03: web Ctrl+P pins an exact typed path (file or folder) above the ranking.'
tags:
  - file search
  - ordering
  - shortest path
  - TUI
  - web
  - file picker
  - truncation
  - index
timestamp: 2026-12-03T03:09:08Z
---
# File search result ordering: shortest path first

## Rule

File-name search result lists are ordered by:

1. **Relevance** (fuzzy/keyword score) descending — the primary key **when a query is present**.
2. **Fewest path segments first** (shortest path) — the tiebreak.
3. **Lexicographic** — final deterministic tiebreak.

An unfiltered/empty-query list is ordered shortest-path first (segments asc, then lexicographic).

**Exception (web/desktop Ctrl+P only):** an exact existing path typed into the picker is pinned above this order, folder or file. It is a presence override, not a score, so the ranking below it is unchanged. See the "Web/Desktop Ctrl+P" surface below.

## Shared helpers (single source of truth — keep Go and TS in sync)

- Go: `internal/tui/path_order.go` → `pathSegmentCount(p string) int`, `lessPathShortest(a, b string) bool`. Also `fuzzyFilterPaths(items []string, query string)` in `internal/tui/fuzzy.go`.
- TS: `web/src/lib/filePathOrder.ts` → `pathSegmentCount(filePath: string)`, `compareByShortestPath(a, b)`. Imported via `@/lib/filePathOrder`.

## Surfaces

### TUI Ctrl+P
`filterFileSearchResults` (`internal/tui/model.go`) — score desc, then `lessPathShortest`; empty query sorted shortest-first (was raw walk order).

### TUI Files tab `/` fuzzy finder
`fuzzyFilterPaths` (new; score desc then shortest path). The generic `fuzzyFilter` used by the session/project picker (`internal/tui/picker.go`) is **deliberately UNCHANGED** (original-index tiebreak).

### Web/Desktop Ctrl+P
`web/src/components/Files/FilePicker.tsx` — filtered results ranked with `scoreMatch` (relevance) then `compareByShortestPath`; empty query `[...files].sort(compareByShortestPath)`.

An exact typed path that exists is pinned first (`directHit` → `filteredFiles`). It comes from `GET /api/files/stat` (`HandleFileStat`), not from the tree index, so it appears even while the index is loading or truncated. Full flow: [web-keyboard-shortcuts.md](web-keyboard-shortcuts.md) (⌘P section).

The picker's **"Outside this project"** row is a SEPARATE `CommandGroup`, outside both `rankedFiles` and the `directHit` pin, and it is decided lexically (not by a score). So the shortest-path and direct-hit ordering rules on this page are unchanged by it; the grant flow is [file-editor-grants.md](file-editor-grants.md).

### Web/Desktop Files tab path filter
`filterTreeNodes` (`web/src/components/Files/FileTree.tsx`) — keeps `scoreMatch` desc and adds a `pathSegmentCount` tiebreak. Siblings share a depth, so this is normally a no-op and preserves the dirs-first order.

## Deliberately NOT changed

Content-search results keep filesystem walk order on both surfaces. Sorting a streamed batch list would reorder rows mid-search, so the order is not changed while results arrive.

- **TUI Ctrl+F** (`startContentSearchCmd`): rows are appended in walk order as batches arrive.
- **Web/Desktop Content mode** (`contentResults` SSE stream, `web/src/components/Files/FileTree.tsx`): rows are appended in walk order. The list has no auto-follow-tail. Each new search resets the results viewport to the top once (`FileTree.tsx:1755`), and later batches never move the scroll position, so a user who scrolls down while results stream keeps their place.

## What the index contains — and why a filter can return fewer matches than you expect

The web/desktop picker filters a **server-built index**, not the filesystem
directly. `FilePicker` fetches `GET /api/files/tree?path=<project>&depth=0` once
on open and flattens the returned tree into `tree.files` / `tree.folders`
(`FilePicker.tsx:170`, flattened at `:179`); `rankedFiles` then filters that in-memory list
(`FilePicker.tsx:258-270`), and `filteredFiles` pins the direct hit (`:273-276`). So the "N matches" heading counts matches *against the
index*, and the index can legitimately be smaller than the project on disk for
two independent reasons:

1. **The server walk is bounded and stops dead.** The walk is capped by
   `maxTreeNodes = 20000` (`internal/server/handler_files.go:2006`) and symlinked
   subtrees by a collective `maxSymlinkTreeNodes = 2000`
   (`handler_files.go:2026`). Once the cap is hit the walk stops, everything
   not-yet-visited is dropped, and the server sets `Truncated: true`. The picker
   then appends " — results may be incomplete (truncated)" to the heading
   (`FilePicker.tsx:338`), and `filteredFiles` only ever sees the truncated
   subset. This is **not pagination** — there is no "next page" to scroll into;
   the missing files are simply absent from the index.

2. **A row-height/virtualizer mismatch clips the rendered tail.** The virtualizer's
   `estimateSize` was `42` while the real row is `44` (`FILE_ROW_HEIGHT`,
   `FilePicker.tsx:96`), and `virtualizer.measureElement` is *not* wired here, so
   `getTotalSize()` was shorter than the real content: the last matches existed
   in the DOM but could never be scrolled into view. Fixed by making
   `estimateSize` equal the exact row height and giving the path span
   `min-w-0 truncate` so a long path can't wrap the row to 64px
   (`FilePicker.tsx:373`).

So a heading that says "18 matches" while scrolling reveals fewer is usually
**reason 2** (the tail is clipped), and "18 matches" while the user believes 30
files exist is usually **reason 1** (the index is truncated and the heading's
suffix says so). Neither is a pagination bug.

Full semantics of the walk, its budgets, symlink handling, and the truncation
flag: see [File tree walk: node budget, symlink budget, and truncation](./file-tree-walk-budget.md).

## Gotchas

- **"Relevance first, shortest tiebreak"** is the agreed semantic; do NOT make shortest-path the primary key when a query is present — it would surface weak subsequence matches in shallow files above exact matches in deep ones, regressing the documented relevance ranking (CHANGES.md "Web file search relevance ranking (2026-09-02)").
- **The heading count is honest about the *index*, not the filesystem.** "18 matches" means "18 of what the server indexed"; the files that really exist may simply be absent because the walk was truncated (see above). Don't conclude "server pagination" — the tree endpoint has no pagination.
- **Tests**: `internal/tui/file_search_order_test.go`, `web/src/lib/filePathOrder.test.ts`, and the "FilePicker shortest-path ordering" describe in `web/src/components/Files/FilePicker.test.tsx`. All mutation-verified.
- Desktop uses the embedded web UI, so the web changes cover it; there is no desktop-native file search.

## Cross-links

- [File tree walk: node budget, symlink budget, and truncation](./file-tree-walk-budget.md) — what the picker's index contains, why it can be truncated, and how the truncation is surfaced.
- [Web file search relevance ranking](../CHANGES.md) — the 2026-09-02 entry that established relevance-first semantics.
- [File search UX](../concepts/file-search.md) — broader file search design context (if present).
- [Remote (SSH/WSL) Files-tab content search: one grep invocation](./remote-files-content-search.md) — content search is a deliberate ordering carve-out, and this describes the remote grep path that produces that batch.
