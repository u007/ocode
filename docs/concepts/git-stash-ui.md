---
type: Concept
title: 'Git stash UI: stash list, per-file restore, whole-stash row restore, delete'
description: The Git tab's stash surface: per-file/multi-file stash, multi-select, row-level whole-stash restore, delete, and the server endpoints behind them.
tags: [git, stash, ui, git-panel, filetree]
timestamp: 2026-12-09T12:57:31Z
---
# Git stash UI: stash list, per-file restore, whole-stash row restore, delete, stash-from-context-menu

**Type:** Concept  
**Description:** The Git tab's stash surface: per-file/multi-file stash, multi-select, row-level whole-stash restore, delete, and the server endpoints behind them.  
**Tags:** git, stash, ui, git-panel, filetree  

---

# Git stash UI: stash list, per-file restore, whole-stash row restore, delete, stash-from-context-menu

## Overview

The Git tab (`web/src/components/Git/GitPanel.tsx`, shared by web + Wails desktop) has:

- A collapsible "Stashes" section (persisted in the `ocode.ui.git-panel.v1` localStorage key alongside staged/unstaged/commits) with a "Stash all" button, a stash list, a per-file detail pane with checkboxes + "Restore selected (N)", and a per-entry delete button behind a confirmation dialog.
- **Per-file / multi-file stash from the row context menus** in both the staged and unstaged panes ("Stash file" / "Stash N files"), in addition to the whole-working-tree "Stash all".
- **Pane-qualified multi-select** on the working-tree lists (Cmd/Ctrl toggle, Shift range select/deselect).

## Per-file / multi-file stash

`POST /api/git/stash` already accepted `{paths, message, include_untracked}` → `git stash push [-m msg] [-u] -- <paths>` (`stashPushArgs` in `internal/server/handler_git_actions.go`). Partial-path stash was already implemented and is what the Files tab used; the Git tab now uses it too.

- **"Stash all"** keeps `paths=[]` and stashes the whole working tree — unchanged semantics.
- **"Stash file" / "Stash N files"** passes the selected row paths as `paths` so only those files are stashed; the others keep their changes.
- The stash dialog adapts its title, body, and copy: "Stash all changes" vs "Stash N file(s)", and renders the targeted path list when `paths` is non-empty. The handler that previously handled "stash all" only (`doStashAll`) is now the general `doStash`, opened with no target (`stashTargets = null`) or pre-targeted via `openStashDialog(paths)` from the row menus.
- Both the **staged** and **unstaged** pane context menus expose the stash item. A partially-staged file appears in both panes; the context menu for it stashes that same path from whichever pane opened it.

## Working-tree list multi-select (shared with Files tab)

The staged and unstaged working-tree lists in GitPanel and the file tree in the Files tab (`web/src/components/Files/FileTree.tsx`) share the same modifier semantics:

| Modifier | Behavior |
|---|---|
| Plain click | Select one row; show its diff |
| Cmd/Ctrl-click | Toggle that row in/out of the selection |
| Shift-click | Range-select between the last anchor and the clicked row; if both anchor and clicked row are already selected, **deselect** the block (repeat-safe) |

Right-click context menus (Stash… in FileTree, Stage/Unstage/Discard in GitPanel) and per-row checkboxes already existed; multi-select made them operate on a set rather than a single row.

### Pane-qualified keys in GitPanel

A partially-staged file appears in **both** the staged and unstaged panes. Selection therefore uses pane-qualified keys (`"staged:<path>"` / `"unstaged:<path>"`) in a `pickedPaths: Set<string>`, with `lastPickedKey` as the Shift anchor. Without pane qualification, a partially-staged file would toggle out of one pane but remain selected in the other, breaking bulk Stage/Unstage/Stash.

Stale picks are pruned by a `useEffect` keyed on `workspace` (the lists are re-fetched on git status changes). Bulk menu items ("Stage N files" / "Unstage N files" / "Stash N files") operate on the whole pane selection; Discard stays single-file because mixed tracked/untracked semantics don't generalize to a batch.

In the Files tab, the same modifier pattern gained `deselectRange(paths)` so Shift-click now selects the block normally but clears it when both the anchor and the clicked node are already selected.

## Server endpoints (local + remote `?host=`)

Registered in `internal/server/server.go`:

- `GET /api/git/stash/list` → `[]GitStash` (index, ref, hash, short, message, author, date). Implementation: `git stash list --format=%gd%x00%H%x00%h%x00%gs%x00%aI%x00%an`; entries are newest-first.
- `GET /api/git/stash/show?index=N` → `[]GitDiffFile`. Implementation: resolve `stash@{N}` via rev-parse --verify, then `git stash show -p --no-color --include-untracked`, parsed by the shared `parseUnifiedDiff`.
- `POST /api/git/stash/apply {index, paths}` → restores the SELECTED files into the working tree, UNSTAGED (`git restore --source=<hash> --worktree`), returns the refreshed `GitWorkspace`. The stash entry is kept.
- `POST /api/git/stash/drop {index}` → `git stash drop`, returns the refreshed list.
- `POST /api/git/stash` → `git stash push [-m msg] [-u] -- <paths>`. `paths=[]` means the whole working tree ("Stash all"). Non-empty `paths` restricts the stash to those files. `include_untracked` bool → `-u`.

## Restore semantics (the non-obvious part)

A stash is a merge-shaped commit: tree = working tree, parents = [HEAD-at-stash-time, index commit, optional untracked commit]. Files untracked at stash time are NOT in the stash tree — they live in the third parent `stash@{N}^3`. So restore partitions requested paths by membership in `ls-tree -r --name-only <hash>` (tracked-in-stash), `<hash>^3` (untracked-in-stash), or `<hash>^1` (present in base but absent from the stash tree = the stash DELETED it; restore removes it from the working tree). A path in none of the three is a 400 ("path not found in stash"), never a silent filesystem change.

- `git restore` requires git >= 2.23.
- The web UI shows an "Overwrite local changes?" confirmation before restoring when a selected file is also present in the current staged/unstaged lists, because `git restore --source` overwrites the working-tree copy silently.
- **Row-level whole-stash restore:** each stash list row also has a one-click "Restore stash@{N}" button (RotateCcw icon, `aria-label="Restore stash@{N}"`) beside the Delete button — always visible, not hover-only, for discoverability. It reuses the shared `loadStashFiles` loader: the open stash's already-loaded file list is reused when non-empty (an empty or errored cache refetches). It then delegates to the same `requestRestore(index, allPaths, s.hash)` as per-file restore, which now carries the stash hash, so all paths are restored UNSTAGED through `POST /api/git/stash/apply {index, paths}` — locally-modified targets still raise the "Overwrite local changes?" confirmation first, the stash entry is KEPT, and drop stays the separate confirmed action. Three guards apply: `stashHashUnchanged` re-fetches `gitStashList` after the load and aborts with "stash changed; list refreshed — try again" (refreshing the stashes state) if the hash at the index shifted; `restoreWholeStash` refetches `api.getGitWorkspace` after loading the file list and passes it to `requestRestore`, so the overwrite gate decides from post-load state and a fetch failure restores nothing and shows an error; and every async step re-checks `projectChangedSince` against the path/host snapshot taken at click, bailing silently on a project switch. Disabled while busy or a git operation is in progress; load failure surfaces via the panel error. No new endpoint, no `git stash apply/pop`.

## Security / shape

Stash indices are integers formatted server-side into `stash@{N}`; a caller never supplies a rev string. Remote (SSH/WSL) commands quote the rev and run paths through `remoteGitSpec` (quote-safe validation) plus `remote.ShellQuote` / `remoteQuoteSpecs` at the command site.

`prepareGitAction` / `remotePrepareGitAction` were split into a body decoder (`decodeGitAction`) + an already-decoded validator (`prepareGitActionFor` / `remotePrepareGitActionFor`) so the stash handler can read the extra `include_untracked` field while sharing path validation with stage/unstage/discard/commit.

## Gotchas

- `%gs` reflog subject is "WIP on <branch>: <base subject>" or "On <branch>: <message>"; the UI's `stashLabel()` strips everything through the first ": " for display.
- Dropping a stash shifts the indices of the entries below it, so `drop` returns the refreshed list and the panel re-reconciles its selection against it (a dropped/shifted entry clears the detail pane) rather than keeping a stale index.
- The periodic 10s refresh and the `git_status` eventBus refresh must not clobber a user-visible error: the stash list fetch is fail-soft (`.catch(() => [])`) so an older server can't take down the whole workspace refresh.
- Shift-click range selection is **repeat-safe**: if the anchor and the clicked row are both already selected, the block is deselected rather than re-selected. This prevents the "can't unselect a range" trap present in many codebase multi-select implementations.
- **Hash re-verification (index-shift guard):** the stash hash travels from the stash list through `requestRestore` into `restoreStashFiles`, where `stashHashUnchanged` re-fetches `gitStashList` and aborts with "stash changed; list refreshed — try again" — refreshing the stashes state — when a drop elsewhere shifted indices and a different stash now occupies `index`. Nothing is applied on a mismatch.
- **Fresh workspace recheck:** `restoreWholeStash` refetches `api.getGitWorkspace` after loading the stash's file list and passes that workspace to `requestRestore`, so the "Overwrite local changes?" gate runs on post-load state rather than click-time state. If the refresh fails, nothing is restored and the error is shown and logged.
- **Project-switch guard:** GitPanel is not remounted when the project switches, so async restore flows capture `projectRef` (path + host) at click and re-check `projectChangedSince` after the load, after the hash check, after apply, and before applying; on a switch they bail silently and never write to the previous project's tree.

## Tests

- Go: `internal/server/handler_git_stash_test.go` (list/show, bad-index 400s, per-file restore including untracked + deleted-in-stash while proving the un-selected files are untouched, empty/unknown-path 400s, drop, include_untracked push, `TestGitStashPushSelectedPaths` — two selected files revert to HEAD and land in the stash while an unselected third keeps its change, and the remote path via installFakeSSH).
- Web: the `GitPanel stash` and `GitPanel per-file stash & multi-select` describes in `web/src/components/Git/GitPanel.test.tsx` (per-path stash, staged-pane "Stash file" item, Cmd-click → "Stash 2 files" arguments, Shift-click select→deselect), plus row-level whole-stash restore: restoring stash@{1} from its row button, error with no apply and the button re-enabled when `gitStashShow` fails, "No file changes in this stash" for an empty stash, abort on hash mismatch ("stash changed; list refreshed — try again"), and the fresh-workspace recheck that forces the overwrite confirm even when the click-time workspace is clean.
- Web: `web/src/components/Files/FileTree.multiSelect.test.tsx` (Cmd-click toggle without opening the file; Shift-click range select→deselect).