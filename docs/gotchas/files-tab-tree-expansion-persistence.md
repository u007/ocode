---
type: Gotcha
title: 'Files tab: directory expansion persists across project switches — but only after the fix'
description: Why tree expansion was lost on project switch and is now persisted (missing folders no longer break it); FileTree.tsx remounts per project/host key and restores expansion from storage.
tags:
  - web
  - files
  - file tree
  - persistence
  - gotcha
timestamp: 2026-12-09T02:33:03Z
---
## Problem

In the web/desktop **Files** tab, expanding folders in the file tree reset whenever the user switched project — and on app restart.

## Root cause (the non-obvious part)

Each `TreeNode` (`web/src/components/Files/FileTree.tsx`) held its expansion in **local `useState`**. On a project/root switch, `loadRoot` calls `setLoading(true)`, and the tree JSX is

```jsx
loading ? "Loading…" : tree.map(...)
```

so every `TreeNode` **unmounts** and its expansion state is destroyed. Note the existing `refresh()` path deliberately does **not** toggle `loading`, which is why expansion survived delete/git refresh but not a project switch. `App.tsx` mounts `<FileTree>` without a key. The remount that clears per-project tree state now happens inside `FileTree.tsx` (see "Project or host switch: whole-tree remount" below).

## Fix: persistence layer

- **`web/src/components/Files/fileTreeExpansionPersistence.ts`** — localStorage key `ocode.ui.fileTreeExpansion.v1`, shape `{version:1, roots: Record<key, string[]>}`. Key = `host + "\u0000" + root` where root = `activeRoot ?? projectPath`. Host is in the key because two remote hosts can expose the same relative path (`~/www/app`); active root is in the key because extra allowed paths share node paths. `loadExpandedDirs` returns a `Set`; `saveExpandedDirs` caps at 2000 entries and deletes the entry when empty. Malformed/blocked storage degrades to empty.
- **`web/src/components/Files/FileTree.tsx`** — derives `treeRootKey`, seeds + reloads `expandedDirs` from it, and saves on toggle. `TreeNode` gained optional `expandedPaths`/`onToggleExpanded` props: it seeds `expanded` from the set, re-syncs when the set identity changes (`useEffect` on `expandedPaths`), and reports toggles. The force-expanded filter mode (`forceExpanded`) opts out of persistence.

## Project or host switch: whole-tree remount

A separate bug showed up after the persistence fix: switching from local project A to remote project R listed A's folder on R. `FileTree` holds the folder in `activeRoot`, initialised once from `projectPath` and reset only by an effect keyed on `[projectPath]`. The first render after a switch therefore still had A's folder with R's host, and the load effect requested A's path with `host=R`. A host-only switch (same path string, different host, e.g. a project duplicated as remote) never reset `activeRoot` at all.

The fix is in `web/src/components/Files/FileTree.tsx`. The default export is now a thin wrapper that renders the inner `FileTreeView` keyed by `projectHost + "\u0000" + projectPath`. Every project or host change is therefore a fresh mount, and `activeRoot` starts from `projectPath`. Expansion still survives the switch: the restore described above is keyed by host and root, and the fresh mount reads it back.

## Missing-folder contract

A persisted expansion can outlive a folder deleted/renamed while another project was active. Previously, expanding it hit `if (!res.ok) throw` → `console.error("File tree children error:")` and left a stuck expanded node. Now:

- **`internal/server/handler_files.go`** returns **HTTP 404** (not 500) when the requested subtree `os.Stat`s as not-exist — `buildFileTree`'s stat error used to surface as a generic 500.
- The frontend treats any non-ok child fetch as a stale entry: **collapses the node, prunes the persisted path via `onToggleExpanded(path, false)`, and logs `console.warn`** (never throws / never `console.error`). Remote hosts already returned an empty tree for a missing dir.

## Tests

`web/src/components/Files/FileTree.remountSwitch.test.tsx` (local→remote switch never requests the old folder on the remote host; same path gaining a host starts the remote expansion collapsed and its child fetch carries the host; removing the key makes the first test fail). `web/src/components/Files/fileTreeExpansionPersistence.test.ts`, `web/src/components/Files/FileTree.expansionPersistence.test.tsx` (restore-without-click across project switch A→B→A; 404'd persisted folder collapses + is pruned with no error), `internal/server/handler_files_test.go` `TestHandleFileTreeMissingDirReturns404`.
