---
type: Concept
title: Remote file range reads and editor tab restore
description: Remote (SSH/WSL) file reads stream as resumable ranges; a tail that fails with stderr is a 500, not an empty 200. Editor tab restore loads saved tabs with at most 3 remote requests in flight.
resource: internal/server/handler_remote_file_range.go
tags:
  - remote
  - files
  - editor
  - restore
timestamp: 2026-12-17T15:35:06Z
status: active
---
# Remote file range reads and editor tab restore

## Server: the range read

`internal/server/handler_remote_file_range.go`. A GET with an `offset` parameter selects the streamed, resumable mode (`wantsRemoteFileRange`). The host runs `tail -c +N FILE | head -c LEN`.

- **`tail | head` exits 0 even when `tail` fails.** The pipeline reports head's status, so an unreadable file can finish with nothing written. `serveRemoteFileRange` treats a run that wrote no bytes and printed to stderr as an error. It is a plain error, so `writeRemoteDownloadError` answers HTTP 500 (`download failed: …`). It is not a 502 transport error, and the client does not retry it.
- **Client retries are narrow.** `web/src/lib/remoteFileLoad.ts` retries HTTP 502, 503 and 504, plus network errors and short bodies. A 500 fails the load.
- **A short transfer is logged, not failed.** If the file shrinks under the read, the server logs it and the client resumes from the bytes it already holds (sending the `version` it saw).

## Client: loads and abort

- `loadRemoteFile(kind, path, projectRoot, host, signal?, gate?)` and `fetchFileRaw(path, projectRoot, host, signal)` (`web/src/api/client.ts`) take an `AbortSignal`. An abort ends the load in every state (in flight, backing off, parked) and removes its card.
- Preview viewers pass their effect's controller and abort it on unmount or file switch, so the download stops instead of holding a connection.
- After three retries a load parks in `failed` until the user picks Resume, Restart or Cancel.

## Editor tab restore

`web/src/hooks/useEditorTabs.ts`.

- Restore starts every saved tab at once. Remote loads share one gate of three (`RESTORE_LOAD_LIMIT`). A slot is held only while a request is in flight, so a parked or backing-off tab holds no slot and blocks nothing.
- Restored tabs are inserted in their saved order (restore rank).
- A tab still loading or parked stays in the saved list, so a reload does not lose it.
- A tab that is cancelled, or fails, while holding unsaved edits keeps its entry while the draft exists, so the draft is neither pruned nor lost. Without a draft the entry is dropped.
