---
type: Gotcha
title: Sidebar Extra Dirs must use the single-root endpoints, not the whole-list PUT
description: The Extra Dirs sidebar edits extra_allowed_paths one root at a time through POST and DELETE /api/config/ocode/paths/extra; the whole-list PUT /api/config/ocode/paths writes the client's full list back and can erase a root another writer saved.
resource: internal/server/handler_config.go, internal/config/ocodeconfig.go, web/src/api/client.ts
tags:
  - config
  - extra_allowed_paths
  - sidebar
  - concurrency
  - settings
timestamp: 2026-12-04T12:37:17Z
status: active
---
# Sidebar Extra Dirs must use the single-root endpoints, not the whole-list PUT

## Rule

A client that adds or removes one extra allowed root must call the single-root
routes: `api.addExtraAllowedPath` (POST `/api/config/ocode/paths/extra`) and
`api.removeExtraAllowedPath` (DELETE `/api/config/ocode/paths/extra?path=`) in
`web/src/api/client.ts` (`:2275`, `:2281`). Do not build a new list in the client
and send it with `api.setPathsConfig` (PUT `/api/config/ocode/paths`, `:2264`).

## Why

`HandleSetPathsConfig` (`internal/server/handler_config.go:2084`) calls
`config.SaveOcodePathsConfig` (`internal/config/ocodeconfig.go:5255`). That
function sets `c.ExtraAllowedPaths` and `c.UploadDir` from the request body inside
`withOcodeConfigLock`. The lock serialises the write but not its content: the body
is the client's whole list. A client that loaded the list before another writer
saved a root, then PUTs, writes back its older list, and the root is gone. The PUT
also overwrites `upload_dir` with whatever the request carries, so a stale client
does the same to that key.

The single-root writes are load-modify-write under the same lock.
`AddExtraAllowedPathGlobal` (`ocodeconfig.go:5220`) appends one root and
`RemoveExtraAllowedPath` (`ocodeconfig.go:5235`) deletes one root's entries from the
project file, then the global list. Neither touches the others, and neither touches
`upload_dir`. Both match roots by normalized path, passed in from the server as
`sameExtraRoot` (`handler_config.go:2184`), because `config` cannot import `tool`.

## Known remaining risk

The Settings → Paths form (`web/src/components/Settings/PathsForm.tsx`) still uses
the whole-list PUT. From the handler code, a root added from the sidebar while that
form is open would be erased when the form saves its older list. This is inferred
from the code and has not been reproduced. The fix is to move the form to the
single-root routes or to a merge-on-save.

## Related

- Endpoint behaviour and the remove rule (global config and project
  `.ocode/settings.json`): [File editor grants](../concepts/file-editor-grants.md),
  section "The sidebar edits `extra_allowed_paths`".
- A remote host on an older binary has no single-root routes and returns 404:
  [Remote config sync clobbers `extra_allowed_paths`](remote-config-sync-clobbers-extra-allowed-paths.md),
  "Rollout caveat".
