---
type: Concept
title: Cloud connector files in the Files tab (kakiit hub and local rows)
description: Where cloud-connector browsing lives (Files tab, not Settings), the ?project= rule that separates kakiit hub rows from local connectors, server-side hub-token refresh in the cloud file routes, the not-logged-in 409, the save refusal for binary and preview-only cloud files, and the rule that cloud tabs are never re-read from disk. Includes the Google Drive provider id fix and offline access.
resource: web/src/components/Files/CloudFileTree.tsx
tags:
  - files-tab
  - cloud-connectors
  - kakiit
  - web
timestamp: 2026-12-14T23:49:39Z
status: active
---

# Cloud connector files in the Files tab

## Where it lives

- Browsing, opening, saving, uploading and downloading cloud files happens in the Files tab through `CloudFileTree` (`web/src/components/Files/CloudFileTree.tsx`, mounted from `web/src/App.tsx`).
- Settings → Cloud connectors has no Browse or Download action. Its test (`web/src/components/Settings/CloudConnectorsForm.test.tsx`) asserts there is no browse control.
- The Settings header button is labelled **Connect Dropbox**. `handleConnect` in `CloudConnectorsForm.tsx` hard-codes `provider: "dropbox"`, so the button starts only Dropbox.

## Two kinds of rows

- **Hub rows** are kakiit connections (`hub: true`). Their token is registered in the manager of the active project, so every file call for them names that project.
- **Local rows** are connectors that live in the default manager. They never carry a project.
- A hub connection and a local connector that share an id are listed once, as the hub row, because the hub token is the one that works for the project.
- Listing a project's hub connections (`GET /api/cloud/connections`) writes the v2 settings file only when kakiit returns at least one connection. An empty listing creates no file (`TestKakiitConnectionsEmptyHubWritesNoFile`).
- A machine not logged in to kakiit gets `409 not logged in to kakiit` from that listing. The web client treats that answer as an empty hub list, so the tree shows no hub rows. Local connectors still list.

## The project rule (invariant)

- A file call for a hub row sends `?project=<root>`. A call for a local row must not send it. `cloudRoute` in `web/src/api/client.ts` adds `project` only when one is passed, and `CloudFileTree` passes it only for hub rows (`hubProject`).
- Server side, `cloudLegacyProjectRoot` in `internal/server/handler_cloudconnect.go` accepts only an allowed root. A missing or unknown `project` falls back to the default manager, which does not hold the hub token. The call then fails with `unknown connector "<id>"`. A hub call that drops `project` produces exactly that error.
- The file routes that follow the rule are browse, read, metadata, write, upload and delete (`/api/cloud/browse`, `/read`, `/metadata`, `/write`, `/upload`, `/delete`). Remote projects also thread `host`, as every other call does. The web wrapper `cloudConnectorMetadata` takes no project and nothing in the web calls it, so it is not used for hub rows.
- A hub token enters a project's manager in memory only (`RegisterTransient`); the v2 settings file stays the authoritative copy. Three paths do it: the kakiit OAuth return (`handleKakiitReturn`), the connections listing (`registerHubToken`, `handleKakiitConnections`), and every refresh (`refreshHubConnection`), all in `internal/server/handler_cloudconnect_kakiit.go`.

## Hub token refresh (server-side)

- The cloud file routes refresh a hub connection themselves, before the provider call. `ensureHubConnection` runs first in browse, read, metadata, write, upload and delete. It refreshes when the connection is not registered in this process, or when its stored `expires_at` has passed. A registered, unexpired connection is not refreshed.
- A connector the project does not hold (a local one, or a stale id) is left alone, and the route reports it as before.
- `refreshHubConnection` makes one token request to kakiit, writes the new token and expiry to the project's v2 file, and re-registers the token in memory. The route bounds it with `hubRouteRefreshTimeout` (15 s; `TestCloudRouteRefreshIsBoundedByDeadline`).
- A refresh that fails answers the route with its status (see "Not logged in to kakiit"). The provider call is not retried.
- A hub 404 or 410 means the connection was revoked. `clearHubConnection` then removes that connection from the project's v2 file, and the route answers `502 hub token refresh failed`.
- The client does no refresh. `CloudFileTree` and `useEditorTabs` do not check expiry, and `ensureFreshToken` is gone from `web/src/api/client.ts`.
- The Settings **Refresh** row action still calls `POST /api/cloud/token/refresh` (`refreshHubCloudToken`). It runs the same `refreshHubConnection`.

## Not logged in to kakiit

- A machine with no sync token gets `409 not logged in to kakiit` (`hubUnavailable`, `cloudhub.ErrNoSyncToken`) from the connections listing, and from a cloud file route that has to refresh a hub connection. Nothing is contacted and nothing is written.
- It is 409, not 401 or 403, because 401 and 403 sign the user out of the app.
- Other kakiit failures answer `502` (`hub unavailable`, `hub token refresh failed`). Tests: `TestKakiitConnectionsNotLoggedInAnswers409AndWritesNothing`, `TestCloudRouteNotLoggedInAnswers409WithoutHub`.

## Non-text and preview-only files

- Preview-only kinds (PDF, Office documents, images, and legacy `.doc`/`.ppt`) never load as text. `useEditorTabs.ts` skips the content fetch for them (`isPreviewOnlyPath`). PDF, Office and image kinds render in the preview surface, and legacy `.doc`/`.ppt` get the OS-open pane. Neither is loaded into Monaco.
- A cloud file whose bytes are not valid UTF-8 opens as a binary tab with empty content and `isBinary` set. Its editor still shows **Edit anyway** (`FileEditor.tsx`), which opens an empty buffer. This is a known gap.
- Saving a binary or preview-only cloud tab is refused before any request is sent. The error reads `Binary cloud files cannot be saved from the editor; download them instead`, and the file is not written. The tree's **Download** action fetches the raw bytes.

## Cloud tabs are never re-read from disk

- A `cloud://` tab has no disk copy that `/api/files/content` can serve, so a re-read would replace its bytes with whatever that endpoint returns.
- `isCloudPath` makes every refresh path in `useEditorTabs.ts` skip cloud tabs: `reloadTabFromDisk`, the 10 s external-change poll (`checkOne`), window focus (`checkAll`), and a third path that checks the active tab.

## Provider ids

- The Google Drive provider id is `google-drive`. The local OAuth tables in `internal/server/handler_cloudconnect_oauth.go` (`oauthEndpoints`, `oauthScopes`) used `gdrive` while the rest of the stack used `google-drive`. Both now use `google-drive`.
- The Google Drive start (`handleCloudConnectOAuthStart`) sends `access_type=offline` and `prompt=consent`, so Google issues a refresh token on every consent, not only the first.
- New code and tests should use `google-drive`. The display label comes from `web/src/lib/cloudProviderLabel.ts`.

## Known gaps

- **Silent fallback.** `cloudLegacyProjectRoot` answers the default manager for a `project` that is not an allowed root. A hub call that drops or mistypes `project` then fails with `unknown connector` (TODO.md, "Cloud connectors follow-ups").
- **No single-flight.** `refreshHubConnection` takes no lock, so concurrent file calls on one expired connection each ask kakiit for a token. The design (`docs/superpowers/specs/2026-11-17-cloud-connector-kakiit-design.md`, §5.4) requires a per-connection single-flight. It is not built.
- **Edit anyway on binary tabs.** A binary cloud tab still offers "Edit anyway", which opens an empty editor. Save is refused (TODO.md).
- Not verified against a live Dropbox connection (TODO.md).

## Verification status

- Go (`internal/server/handler_cloudconnect_refresh_test.go`): the not-logged-in 409 for the listing and for a route, the empty listing writing no file, refresh of an expired hub connection, the skip when registered and fresh, an unknown connection left alone, and the refresh deadline.
- Go (`internal/server/handler_cloudconnect_oauth_test.go`): the Google Drive start.
- Web (`web/src/components/Files/CloudFileTree.test.tsx`): hub routing with a project, local routing without one, the tree leaving an expired hub token to the server, and hub download with its project.
- Web (`web/src/api/client.cloud.test.ts`): `project` is sent only for hub connections, and a not-logged-in answer reads as an empty hub list.
- None of the above is verified against a live Dropbox connection or a live kakiit hub.
