---
type: Gotcha
title: Shared tabs.json is written by every ocode server process — whole-map replace dropped projects
description: Multiple ocode server processes share one tabs.json. A whole-map PUT on a debounced write clobbered another process's projects; the fix is merge + explicit empty-list deletion under a cross-process file lock.
tags:
  - tabs
  - persistence
  - concurrency
  - multi-process
  - clobber
timestamp: 2026-11-28T06:31:59Z
---
## Symptom

A user shared their desktop session (Share → LAN/Tailscale URL) and opened it in a browser; project `mail-archive` showed 0 open tabs, while the desktop app still had its chat + terminal open. `~/.local/share/opencode/tabs.json` had lost the mail-archive entry entirely; both the desktop server (`:59658`) and a dev server (`:4096`) returned `GET /api/tabs` without it and `GET /api/tabs?path=/Users/james/www/mail-archive` → `{"tabs":null}`.

## Root Cause

- `tabs.json` lives in `paths.GlobalDataDir()` and is shared by **every** ocode server process on the machine (desktop `.app`, `make dev`/`go run` server, extra `ocode serve` instances, worktree servers). Each process had its own `Store` with an in-memory cache loaded once at boot (`internal/tabs/tabs.go`).
- `PUT /api/tabs` with `{projects:{...}}` was a whole-map **REPLACE** (`Store.ReplaceAll`) with documented/tested "projects absent are dropped" semantics.
- The web store (`web/src/stores/projectStore.tsx`) PUTs its whole `tabsByProject` map on a 400ms debounce. A window/process that never knew about another's project overwrote the file and dropped it.
- The `tabs_changed` event is per-process (in-process bus), so other processes never learned; their caches stayed divergent. File writes were non-atomic `os.WriteFile`, and there was no cross-process lock.

## Fix (shipped)

- **`internal/tabs/tabs.go`**: the bulk operation is now `ApplyBulk(patch)` = **MERGE**. Each provided project replaces its entry; an empty `tabs` list **DELETES** that project (explicit deletion signal) unless it still holds an unseen server-added tab; projects absent from the payload are **PRESERVED**. The read-modify-write runs under `filelock.WithFileLock` (cross-process), reloads the latest on-disk state first (`reloadIfChangedLocked` via an mtime+size stamp), and saves atomically (temp file + `os.Rename`). `Get`/`All` also reload when another process changed the file. `Set(path, empty)` clears a project unless it holds an unseen server-added tab (see below); `ReplaceAll` was removed.
- **`internal/server/handler_tabs.go`**: `PUT /api/tabs` bulk path calls `ApplyBulk`; per-path path calls `Set`. Comments now document the merge + explicit-delete contract.
- **`web/src/stores/projectStore.tsx`**: `toServerTabs` emits an explicit empty entry for a known project whose last real tab closed (so deletion persists), and `REKEY_TABS` keeps the old path as `[]` instead of deleting the key (so the server gets the deletion).

## Follow-up: tabs the server adds (`unseen`)

The first fix still lost a tab the **server** added. `Store.AddTab` (used by Pulse
`session_new`) appends a tab that no client list contains yet. A window with a pending
debounced PUT replaces the project with its older copy, and the new tab disappeared.

`tabs.Store` therefore keeps an in-memory `unseen` set of tab ids per project
(`internal/tabs/tabs.go`). `ApplyBulk` and `Set` re-attach an unseen tab that the
incoming list omits (`keepUnseenLocked`). Once a client write includes the id, the set
forgets it, so a later omission is a real close. An empty list does not delete a project
that still holds an unseen tab. `Remove` clears the set.

Known limit (a code comment in `internal/tabs/tabs.go`): the set is per process and in
memory. A second stale window can still drop the tab after the first window adopted it,
and a second server process sharing `tabs.json` is not covered. The upgrade path is a
versioned PUT.

## Rule to Capture

**Never make tab state a whole-map replacement across clients/processes.** A client can only vouch for the projects it knows; absence must mean "no change", and deletion must be explicit (empty list). Any new bulk/multi-writer JSON store in ocode must use `internal/filelock` + atomic temp→rename, and reload-on-change for reads.

## Related

- General lesson (may already exist elsewhere): multiple ocode server processes share the global data dir; per-process caches + whole-file writes are a recurring clobber class — see `docs/gotchas/session-writers-conflict-recovery.md` and `docs/concepts/cross-process-session-sync.md`.
