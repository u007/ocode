---
type: Concept
title: Config & Auth Sync: Sync now and the status widget
description: Config and credential sync: Sync now (POST /api/sync/sync: 409/502/200, single-flight, 30 s per blob), the watcher lifecycle, and the web SyncStatusWidget timers and auto-retry.
resource: internal/server/handler_sync.go
tags: [sync, config, auth, credentials, api, widget, web]
timestamp: 2026-12-17T15:38:29Z
status: active
---

# Config & Auth Sync

ocode syncs account config and credentials between machines. Changes are pushed automatically, and a user can trigger "Sync now" on demand regardless of the automatic setting.

## Synced blobs

Three blobs are synced, each to its own local file:

| Blob type | Local file | Conflict policy |
|-----------|------------|-----------------|
| `ocodeconfig` | `ocodeconfig.json` | local wins |
| `authsecrets` | `auth.json` | remote wins |
| `authprofiles` | `auth.profiles.json` | remote wins |

`authprofiles` carries the per-profile credential sidecar. It merges per profile and per
provider: providers edited on one side survive edits to other providers in the same profile,
a missing profile counts as an empty provider map, conflicts on the same provider are
remote-wins, a local deletion is honored when the remote entry is unchanged, a remote
deletion always wins, and a profile left empty is omitted. A malformed profile fails the
merge. Its sync writes take the same cross-process file lock as the profile credential
mutators (`auth.WithProfileStoreFileLock`) and refresh the profile cache
(`auth.ReloadProfileStore`) after a direct disk write. Saving either credential store fires
`auth.OnCredentialsSaved`, so the watcher pushes both `authsecrets` and `authprofiles`. The
hub's `/api/ocode/sync/:blobType` route must accept `authprofiles`; an older hub rejects it,
which makes Sync now return 502 until the hub is updated.

## Automatic sync: fixed 2-minute debounce window

Automatic sync now batches config and credential changes within a fixed 2-minute window. This replaces the previous 5-second idle debounce, which reset on every save.

The debounce loop in `internal/sync/watcher.go` starts a fixed window on the first change; later changes within the window are batched into a single push.

## Per-machine "Sync automatically" toggle

A per-machine "Sync automatically" toggle (default on) persists the auto-sync intent in `syncDir/enabled.json`. It is deliberately **not** stored in `ocodeconfig.json`, because `ocodeconfig.json` itself syncs across machines — the toggle is a per-machine preference.

New functions:
- `internal/sync.LoadSyncEnabled()` — reads the persisted intent
- `internal/sync.SaveSyncEnabled(bool)` — writes the persisted intent

"Sync now" still works when auto-sync is off: the toggle only gates automatic background syncing, not manual sync.

## API

### GET /api/sync/status

Returns the sync status. The response now includes a `syncEnabled` boolean field reflecting the per-machine auto-sync intent.

### PUT /api/sync/enabled

Persists the auto-sync intent and starts or stops the background watcher accordingly.

Request body: `{"enabled": bool}`.
Returns: the full `SyncStatusResponse`.

Implemented by `HandleSyncEnabledSetter` in `internal/server/handler_sync.go`, routed in `internal/server/server.go`.

## Sync now: `POST /api/sync/sync`

Registered in `Server.registerRoutes` behind `authMiddleware`. The wrapper `handleSyncSync`
calls `Handler.HandleSyncNow` (`internal/server/handler_sync.go`).

| Case | Answer | Contacts the hub |
|------|--------|------------------|
| No sync token | `409`, body `{"error": "not logged in to sync"}` | no |
| The sync token cannot be read | `500`, `load sync token: <error>` | no |
| A pull or push fails for any blob | `502`, body `{"error": "sync failed: <error>"}` | yes |
| All blobs pulled and pushed | `200` with the sync status body (`loggedIn`, `syncEnabled`, `config`, `auth`, `authProfiles`) | yes |
| A sync is already in flight | `200` with the current status; no second sync starts | no |

- **All blobs are always tried**, config, then auth, then auth profiles. A failure on one
  does not skip the others; the 502 reports the first error.
- **Each blob has its own 30 s deadline.** `syncBlobBoth` makes one context per blob that
  covers that blob's pull and then its push, so a slow pull of one blob cannot starve the
  other. The context is derived from the request, so a client disconnect cancels it.
- **Single-flight.** `syncNowInFlight` is set under `syncMu`; the lock is held only for the
  flag flip, and the pulls run outside it. A deferred reset in `HandleSyncNow` clears the
  flag, so it also clears after a failed pull. A call that finds a sync in flight returns the
  current status and starts nothing.
- **Push cancellation.** The conflict-retry backoff in `Push` (`internal/sync/push.go`) is a
  `select` on `ctx.Done()`. On cancel it returns `push <blob>: <context error>` instead of
  sleeping on. After `maxPushRetries` conflicts it logs and returns nil, so the next cycle
  retries.

## Watcher lifecycle

### startSyncWatcher

`Handler.startSyncWatcher` is in `internal/server/handler_sync.go`. The watcher itself
(`StartWatcher` and its debounce loop) is in `internal/sync/watcher.go`. Each pull and push
has its own 30 s deadline, and it runs in order:
1. pulls every sync blob; a pull error is logged and the run continues,
2. returns unless this client is still current, auto-sync is on, and no watcher is installed
   (checked under `syncMu`),
3. pushes local differences with `PushLocal` for every blob; errors are logged,
4. re-checks the same conditions under `syncMu`, then installs `ocodesync.StartWatcher(client)`.

### Pull: remote blob saved as snapshot (data-loss fix)

`internal/sync/pull.go`. `Pull` now saves the REMOTE blob (`out.Blob`) as the snapshot, not the merged result. Previously saving the merged result meant local edits could be misread as remote changes on repeated pulls, causing data loss.

### Boot resume and shutdown

At server boot (`Server.Serve`), `startSyncWatcherIfEnabled()` resumes the watcher if the machine is logged in and auto-sync is on. At shutdown, `stopSyncWatcher()` stops it.

## Web UI

`web/src/components/Layout/SyncStatusWidget.tsx` gained an accessible `Switch` ("Sync automatically") gating auto-sync. `maybeAutoSync` reads `syncEnabled` fresh from each status poll.

`web/src/api/client.ts` and `web/src/api/types.ts` were updated for the new `syncEnabled` field and the `PUT /api/sync/enabled` endpoint.

## Status widget

`web/src/components/Layout/SyncStatusWidget.tsx` shows the sync state in a dialog, with the auto-sync switch and the Sync now button. A missing persisted intent reads as on (`syncEnabled ?? true`).

- **Two independent timers.** The status poll (`statusTimer`, a 30 s interval created in the mount effect) and the device-login poll (`pollTimer`, every `POLL_INTERVAL_MS`, 2 s) are separate. The status timer is cleared by its own effect's cleanup. The login poll is cleared by `stopPolling`, which runs on approval, expiry, closing the dialog and logout, and by an unmount effect.
- **Status is read through a ref.** The status interval is created in an effect with an empty dependency list, so its callback closes over the first render. It reads the latest status through `statusRef`, which `applyStatus` writes.
- **Automatic retry.** Each status tick also calls `maybeAutoSync`. It starts a sync only when logged in, `syncEnabled` is on, and any blob is not synced. A sync started less than `AUTO_SYNC_RETRY_MS` (30 s) earlier blocks another. That gate equals the 30 s tick, so an unsynced machine retries on each tick. An earlier version of this page said every second tick (about 60 s); the code does not gate that way. This is a code reading, not a browser measurement. `maybeAutoSync` does not check `syncing`. An overlapping call is answered by the server's single-flight with the current status.
- **Initial catch-up.** When a blob is not synced, an effect starts one sync 800 ms after mount or after the synced flags change. Its timer is cleared on cleanup.
- **Failure shown, status re-read.** A failed Sync now (`syncNow`) stores the error message, shows it in the dialog above the switch and button, logs it with `console.error`, and re-reads status, because one blob may have synced before the failure. The message is the server's `error` text, for example `sync failed: …`. The button reads "Syncing…" and is disabled while a sync runs.

## TUI

`internal/tui/model.go` checks `LoadSyncEnabled()` before starting the watcher after login. At boot, `Init()` returns `syncBootResumeCmd()`, which runs `runSyncBoot` off the update loop: it pulls and pushes every blob and starts the watcher even when a step fails, with a 30 s timeout per step (`syncBootTimeout`). The result returns as `syncBootDoneMsg`. `Update` installs that watcher only if `syncGen` still matches the generation the boot captured and no watcher is installed; otherwise it stops the new one. Login and logout bump `syncGen`, and quitting stops the watcher (`cleanupCurrentSession`). At login a failed `authprofiles` pull is reported but does not abort the watcher start or config/auth sync, so an older hub still lets config/auth sync login; a config or auth pull failure still aborts login bootstrap.

Lesson: `Init` has a value receiver, so the boot command reads the model fields before it starts and never assigns them.

## Files changed

- `internal/sync/watcher.go` — fixed 2-minute debounce window; credential saves push both auth blobs
- `internal/sync/merge.go` — `authprofiles` is remote-wins like `authsecrets`
- `internal/auth/store.go` — `WithProfileStoreFileLock`
- `internal/server/handler_sync.go` — `HandleSyncNow` (single-flight, 30 s per blob); `startSyncWatcher` pulls every blob → `PushLocal` → installs watcher under `syncMu`; `authProfiles` in the status body
- `internal/sync/push.go` — `Push` conflict-retry backoff stops on context cancel
- `internal/sync/sync.go` — `LoadSyncEnabled()` and `SaveSyncEnabled(bool)`
- `internal/sync/pull.go` — `Pull` saves the remote blob (`out.Blob`) as the snapshot
- `internal/server/handler_sync.go` — `HandleSyncEnabledSetter`
- `internal/server/server.go` — `PUT /api/sync/enabled` route; `startSyncWatcherIfEnabled()` at boot, `stopSyncWatcher()` at shutdown
- `internal/tui/model.go` — `LoadSyncEnabled()` check after login; push local diffs after startup pull; `syncBootResumeCmd()` / `runSyncBoot` / `syncBootDoneMsg` (boot resume)
- `web/src/api/client.ts`, `web/src/api/types.ts` — `syncEnabled` field and `PUT /api/sync/enabled`
- `web/src/components/Layout/SyncStatusWidget.tsx` — accessible "Sync automatically" `Switch`
- `CHANGES.md` — changelog entry

## Line anchors

This page cites symbols and file paths rather than `file.go:NNN` line numbers, since line-anchor citations drift whenever lines are added above them. If a cited source file changes, re-derive each anchor by symbol (`\w+\.\w+:\d+`) and print the real source line; never trust a stale line number.

## Related

- [backend-sync-url-split.md](backend-sync-url-split.md): the sync URL, and the sign-out
  when it changes.
- [artifact-publishing.md](artifact-publishing.md): hub publishing needs a sync login.
