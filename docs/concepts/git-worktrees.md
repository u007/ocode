---
type: Concept
title: 'Git worktrees: list, open, create, remove (web Git tab)'
description: The Git tab's Worktrees section, the three /api/git/worktree endpoints behind it, and the safety rules that keep create and remove from touching the wrong checkout.
tags:
  - git
  - worktree
  - web
  - git-panel
timestamp: 2026-12-07T15:50:41Z
---
# Git worktrees: list, open, create, remove (web Git tab)

**Type:** Concept
**Scope:** local projects only (remote SSH/WSL projects get 501 and a notice)

## Overview

The Git tab (`web/src/components/Git/GitPanel.tsx`, shared by the web app and the desktop shell) has a collapsible **Worktrees** section, rendered by `web/src/components/Git/WorktreesSection.tsx`. It lists the checkouts of the project's repository and offers four actions:

- **Open**: register the checkout as a project and make it the active one. Its sessions, terminals and Git state then belong to that checkout.
- **New**: check out a branch into `.worktrees/<branch>` under the main checkout.
- **Remove**: delete a linked checkout after a confirmation dialog. The branch is kept. If git refuses with 409, the dialog offers **Force delete**, which discards uncommitted and untracked changes and cannot be undone.
- Rows show a `main` badge for the main checkout, `open` for the checkout the project is on, `locked` for locked checkouts and `missing` for checkouts whose directory is gone.

## Endpoints

Registered in `internal/server/server.go:472-474` behind `s.authMiddleware`. Handlers live in `internal/server/handler_git_worktrees.go`.

| Method and path | Handler | Body | Returns |
|---|---|---|---|
| `GET /api/git/worktrees?project=` | `HandleGitWorktreeList` (`:180`) | — | `[]GitWorktree` |
| `POST /api/git/worktree?project=` | `HandleGitWorktreeCreate` (`:218`) | `{"branch": "..."}` | refreshed `[]GitWorktree` |
| `POST /api/git/worktree/remove?project=` | `HandleGitWorktreeRemove` (`:299`) | `{"path": "...", "force": false}`; `force` is optional and defaults to false | refreshed `[]GitWorktree` |

`GitWorktree` is declared at `internal/server/handler_git_worktrees.go:19`. The TypeScript mirror is `web/src/api/types.ts:1019`. Client methods are `gitWorktrees`, `gitWorktreeCreate` and `gitWorktreeRemove(path, force, project?)` in `web/src/api/client.ts:2811-2838`.

Listing parses `git worktree list --porcelain` in `parseGitWorktreeList` (`handler_git_worktrees.go:84`) and then `gitWorktreesForDir` (`:130`). Bare entries are skipped. Git always prints the main checkout first, so `IsMain` marks the first record even when a later record is skipped. The result is sorted with the main checkout first, then by path. `IsCurrent` compares each path to `git rev-parse --show-toplevel` through `samePath` (`:156`).

## Create rules

- The branch name goes through `git check-ref-format --branch`. The command echoes a valid name unchanged, so comparing the echo rejects a leading `-` and `@{-N}`, which would otherwise expand to another branch.
- The checkout path is built on the server as `<main checkout>/.worktrees/<branch>`. The caller never supplies a filesystem path.
- An existing **empty** directory at the target is accepted, since git accepts it too. Anything else there is a 409.
- An existing local branch is checked out. A new branch is forked from the **open project's** `HEAD`, not the main checkout's, because the command runs in the main checkout (`handler_git_worktrees.go:270-280`).
- Before creating, `ensureWorktreesDirExcluded` (`:406`) appends `.worktrees/` to the repository's `info/exclude` if it is not already there. That file is local and never committed, so `git status` stays clean without touching the project's `.gitignore`. The path comes from `git rev-parse --git-path info/exclude`, so it resolves for linked checkouts too.
- A repository with no main checkout (bare, with a linked checkout) is refused with 400 rather than nesting `.worktrees/` inside a linked checkout.

## Remove rules

- The path must match a listed checkout (`samePath`, so `/var` and `/private/var` spellings match). Unknown paths are 400.
- The main checkout is refused with 400.
- The checkout the project is open on is refused with 409 (`IsCurrent`). Switch to another project first.
- A missing directory (`Prunable`) runs `git worktree prune`, which drops the stale administrative entry. `force` does not apply to prune.
- Any other checkout runs `git worktree remove <path>`. By default (`force` false) git refuses a dirty checkout, and the refusal comes back as 409 with git's message. With `"force": true` the handler passes one `--force`, which removes a dirty checkout and deletes its uncommitted and untracked files. It never passes `--force --force`, so a locked checkout is still refused.
- Any git refusal, with or without force, is a 409 with git's message.
- The web dialog offers **Force delete** only after a plain remove came back 409 (`removeForce` in `WorktreesSection.tsx`, set when the error is an `ApiError` with status 409). Confirming it sends `force: true`. Network failures and 5xx responses do not offer it. Cancel and a successful remove reset the choice.
- After a successful remove, `removeEmptyWorktreeParents` (`:361`) deletes now-empty parent directories left by nested branch names such as `feature/x`. It stops at `.worktrees/` and uses `os.Remove`, so it can never delete a non-empty directory.

## Project scoping

Mutations resolve the project through `mutationProjectDir`, the same gate every other git write uses (a registered root or an extra allowed path). The read endpoint uses `gitProjectDir`. Using the read resolver for writes would let an unregistered repository be mutated. Both are checked by `TestGitWorktreeMutationsRejectUnregisteredProject`.

A linked checkout gets its own project identity. `paths.ProjectRoot` (`internal/paths/paths.go:67`) resolves through `git rev-parse --show-toplevel`, and `ProjectSlug` (`:85`) hashes that root. So opening a worktree gives it separate sessions rather than sharing the main repository's.

The project **list** is the one place linked worktrees are grouped. `GET /api/projects` (`HandleListProjects`) returns each local project with a derived `worktree_of` field, the main checkout's path, set by `withWorktreeParents` in `internal/server/project_worktree_parent.go`. Each project is probed with `git rev-parse --path-format=absolute --git-dir --git-common-dir` under a 3 s per-project deadline (`projectWorktreeProbeTimeout`), and results are cached for 60 s (`projectWorktreeCacheTTL`). `worktree_of` is never persisted, so it cannot go stale on disk. A probe failure, a main checkout and a remote project all yield no parent. In the web sidebar, `buildProjectSidebarOrder` (`web/src/components/Layout/ProjectSidebar.tsx`) folds a linked worktree under its main checkout when that checkout is also a saved project, and `ProjectWorktreeTree` renders the sub tree: an `original` row for the main checkout, then one row per worktree. A project with no saved worktrees gets no sub tree, and a worktree whose main checkout is not saved stays top-level. The collapsed rail flattens each parent followed by its worktrees. The grouping changes only the list: each checkout still has its own sessions.

## Web behaviour

- **Collapsed by default.** The `worktrees` key in `ocode.ui.git-panel.v1` defaults to `false` (`GitPanel.tsx`, `DEFAULT_SECTIONS`). The list is fetched only once the section is expanded, so projects that never use worktrees pay nothing.
- **Keyed by project.** `GitPanel.tsx:1789` mounts the section with `key` set to the host and project path, so switching projects discards the old list instead of briefly showing it.
- **Loaded separately.** The list is not part of the workspace refresh `Promise.all`. A failed list shows an inline error in the section and cannot break the Files or Changes panes.
- **Open is optional.** `GitPanel` takes `onOpenWorktree` as an optional prop (`GitPanel.tsx:222`). When it is omitted the list still shows and the Open action is hidden. The app wires it at `web/src/App.tsx:2190` to `openProjectPath`.
- **Open registers, then selects.** `openProjectPath` (`web/src/stores/projectStore.tsx:1454`) calls `POST /api/projects` (idempotent on the server), reloads the project list, and selects the entry for that path. It rejects on failure instead of swallowing the error the way `addProject` does, so the section can show the reason.
- Create and remove use a dialog and a `ConfirmDialog`. A rejected request keeps the dialog open with git's message.

## Tests

- Go: `internal/server/handler_git_worktrees_test.go`. Covers list parsing (including a bare main), create, remove, the dirty-checkout refusal and its forced removal (`TestGitWorktreeRemoveForceDeletesDirtyCheckout`), an existing branch, invalid branch names, the main and current-checkout refusals, the remote 501, idempotent exclude writes, the unregistered-project gate and the bare-main refusal.
- Web: `web/src/components/Git/WorktreesSection.test.tsx` (21 cases). Covers the collapsed fetch, markers, remove restrictions, open and its failure, the optional Open action, remote notice, load error, create and its refusal, and remove. Remove covers a plain removal, a refused removal that keeps the confirm open, Force delete offered after a 409 and sending `force: true` on click, and no Force delete for a refusal that is not a 409.

**Not yet covered by a test:** the prune branch for missing checkouts, `samePath` symlink matching, empty-parent cleanup, the base-`HEAD` fork, and accepting an existing empty target directory. They are tracked in `TODO.md`.

## Gotchas

- `.worktrees/` is gitignored in this repository (`.gitignore`), but most user repositories don't ignore it. The `info/exclude` write is what keeps those repositories clean. Do not replace it with a `.gitignore` edit, which would dirty the user's tracked files.
- Orchestrator pipeline checkouts (`internal/orchestrator/worktree.go`, `.worktrees/orchestrator-<runID>/`) show up in this list too. They are real checkouts and can be removed here like any other.
- Remote projects are not served here: `?host=` answers 501 before anything resolves, so a remote request never falls through to this machine's repository.
- Known gap: a prunable entry whose `git worktree prune` fails also returns 409, so the dialog offers Force delete there. Force does not apply to prune, so the forced retry fails the same way. No test covers this case.

## Open items

Tracked in `TODO.md` under "Git worktrees follow-ups (2026-10-15)": remote-project support, removing the saved project entry that outlives a removed checkout, pagination of the list, and the missing tests listed above.

## See also

- [Web Git Branches sub-view](web-git-branches.md) — the sibling Branches sub-view where a branch is checked out, created, renamed, deleted or pushed.
- [Web Git history graph](web-git-history-graph.md) — the History sub-view and the shared ref-action contract.
