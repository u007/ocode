---
type: Gotcha
title: 'Files tab: a file opened from the tree must carry the active project host'
description: Tree file opens passed no host, so a path-only lookup could read the wrong project's file. openTreeFile now passes the active project host; other callers still use the lookup.
resource: web/src/App.tsx
tags:
  - web
  - files
  - file tree
  - remote
  - gotcha
timestamp: 2026-12-09T02:35:54Z
status: active
---
## Problem

Opening a file from the Files tree could read it from the wrong machine. The tree can be re-rooted to a granted folder or to a root picked from the root dropdown, so the tree's root is not always the active project's path.

`openFileAndShow` (`web/src/App.tsx`) resolves a host when the caller gives none. It uses the active project's host only when `activeProject.path === projectRoot`; otherwise it takes the host of the first project in `projectState.projects` with that path. A re-rooted or granted path matches no project, so the lookup found no host and the file was read from this machine. With a `~`-rooted remote project, the local server expands `~` to this Mac's home, so a local clone's file at the same relative path was opened instead.

## Fix

`openTreeFile` in `web/src/App.tsx` now passes `projectState.activeProject?.host ?? ""` as the `hostOverride` argument. The tree always shows the active project, so its host is the active project's host.

`""` means local. It is kept, not replaced by the lookup, because `openFileAndShow` uses `hostOverride ?? …` and `??` only replaces `null` or `undefined`. This also stops the path-only lookup from picking a remote project that shares the local path.

## Known gap (open)

Audit of every `openFileAndShow` caller as of 2026-12-09. `openFileAndShow` uses the host it is given. Only when none is given (`undefined`) does it resolve one from the path alone: the active project's host if `activeProject.path === projectRoot`, otherwise the host of the first project in `projectState.projects` with that path. If no project matches, the host is `undefined` and the file is read from this Mac. That is a wrong-machine read, not an error: the open succeeds and shows whatever file this Mac has at that path. A local and a remote project with the same path string collide, and the first listed wins.

Real problems: the caller has a known host, drops it, so the fallback runs, and the session's project may not be the active one.

1. Editor tab link clicks: `web/src/components/Files/FileTabContent.tsx:172` calls `onOpenFile?.(path, propsProjectRoot)`. The tab already has `props.projectHost` (used at lines 216 and 274) and drops it.
2. Preview "Open in editor": `web/src/components/Preview/PreviewTabPage.tsx:166` calls `onOpenInEditor(selected.path, selected.projectRoot ?? projectRoot, selected.line)` and drops the preview item's host.
3. Chat and AI open-file event: the `OPEN_FILE_EVENT` handler in `web/src/App.tsx` (lines 989-994, the `openFileAndShow` call at 993) takes `{path, projectRoot, line}` with no host.

Latent only: these are correct today because they always pass the active project, so the lookup takes the active branch. A future caller that passes another project would hit the bug.

- GitPanel: `web/src/App.tsx:2293` passes `onOpenFile={openFileAndShow}`. GitPanel calls `onOpenFile(path, projectPath)` at `web/src/components/Git/GitPanel.tsx:814`, `:1476` and `:1957`, and drops its `projectHost`.
- FilePicker: `web/src/App.tsx:2988` passes `onOpenFile={openFileAndShow}`. FilePicker calls `onOpenFile(path, projectPath)` at `web/src/components/Files/FilePicker.tsx:395` and drops its `projectHost`.

Already explicit, not gaps: the session preview at `web/src/App.tsx:2579` (`resolveSessionHost`), the permission prompt's file open at `web/src/App.tsx:1023-1033` (active project host), and outside-project opens (`openPathOutsideProject`, active host).

## Tests

No App-level test covers the `openTreeFile` host argument; there is no App harness. The tree-side behaviour is covered by `web/src/components/Files/FileTree.remountSwitch.test.tsx`: after a local-to-remote switch no tree request uses the previous folder, and the same path gaining a host starts the remote expansion collapsed. The remount is verified by `FileTree.remountSwitch.test.tsx` passing 2/2 on 2026-12-09, and by the mutation check: with the key removed from FileTree's wrapper, the first switch test fails and the file still compiles; see [Files tab: directory expansion persists across project switches](files-tab-tree-expansion-persistence.md).

## Related

- [Files tab: directory expansion persists across project switches](files-tab-tree-expansion-persistence.md): the tree remount on project or host change.
- [Remote fs actions on a "~"-rooted project](remote-fs-tilde-root-pathing.md): how `~` roots are expanded on the host that owns `$HOME`.
- [Remote Project Paths Must Not Enter the Local Filesystem Trust Boundary](remote-project-path-trust-boundary.md): why path-only lookups must not select a remote project.
