---
type: Concept
title: Web/Desktop Server Project Scoping
description: 'Project dirs are per-session not per-process: session project roots, the chat folder (active_cwd, PUT /api/sessions/{id}/cwd) where relative paths and bash start while containment stays on the project root, project-scoped endpoint params, remote project proxying rules and the server-side terminal and browser tab lists. Browse login pools per project: grants carry a server-validated project partition ("local:<canonical root>"); the cookie jar and pooled Chrome context follow it, and revoke is split between a single tab and a whole project.'
resource: CLAUDE.md
tags:
  - server
  - project
  - remote
  - terminal
  - cwd
  - browse
timestamp: 2026-12-24T12:00:00Z
---
# Web/Desktop Server Project Scoping

`h.workDir` (process cwd at startup, or what desktop boot passes to
`SetWorkDir`) is only the **default** project for a web/desktop server — never
the working directory of a session's work. The rules:

- **Active cwd vs project root.** A chat may sit in a folder inside its project
  (the Files tab's "Start chat here", or the status bar's "cwd:" button). The
  two values have different jobs and are never derived from one another:
  - **Relative paths and bash start from the active cwd** (`PermissionManager.relBase`,
    `internal/agent/permissions.go`). **Containment, trust, allowed roots,
    snapshots, session storage, skill lookup and rule keys stay on the project
    root** (`PermissionManager.workDir`). Deriving both from one value made the
    permission checks inspect a different file from the one bash wrote.
  - **`project_path` is never reinterpreted.** `POST /api/chat` takes a separate
    `active_cwd` field. It is honoured only on the request that creates the
    session, and it is validated before the session is registered
    (`validateActiveCwd`, `internal/server/handler_session_cwd.go`): it must be an
    absolute existing directory that resolves, symlinks included, inside the
    project root, else 400. A folder equal to the root means none. The caller's
    spelling is kept (cleaned, not symlink-resolved). Guessing the folder from
    `project_path` was rejected: it rebound nested clones and symlinked projects,
    dropped folders in linked worktrees, and gave 403 on remote projects (the
    proxy admits only exact saved paths).
  - **Moving a chat:** `PUT /api/sessions/{id}/cwd` with `{"path": ...}` moves it
    (`""` returns it to the root) and answers `{cwd, active_cwd}`
    (`HandleSetSessionCwd`). It is refused with 409 when the chat is bridged to a
    TUI, a turn is active, an ask is waiting for an answer, a sub-agent or
    background run is still active (sub-agents share the parent's permission
    manager), or the model is Claude Code (its CLI conversation is tied to its folder).
    On any other model, a move that changes the folder also drops a stored Claude Code
    session id and arms the rewind marker in the same metadata write
    (`applySessionActiveCwd`), so a later switch back to Claude Code starts fresh
    instead of resuming from the new folder.
  - **Storage and status.** The folder is saved as session metadata
    `active_cwd` and on `sessionEntry.ActiveCwd`. It survives a restart and
    `/reset-id`. The status snapshot's `cwd` stays the project root (the LSP
    filter and workspace lookups need it); `active_cwd` is added only when the
    chat is in a subfolder (`applySessionActiveCwdField`).
  - **A vanished folder.** If the folder is deleted or renamed, the chat returns
    to the project root (`storedActiveCwd` when the agent is built,
    `checkActiveCwdAtTurnStart` at turn start). The turn start appends a
    transcript notice after the user row, except while an ask is open. A Claude
    Code conversation is reset, so it does not resume from the wrong directory.
  - **One setter.** `Agent.SetActiveCwd` (`internal/agent/agent.go`) is the only
    setter. It updates the permission manager and the client's `ActiveCwd`, which
    the Claude Code CLI runs in. `SetWorkDir` clears the folder. In permission
    code, use `pm.relBase()` for relative bases and `pm.workDir` only for containment.
  - **Web and TUI.** `Tab.chatFolder` (web) is for drafts only. It is never a
    checkout root, and a new tab never inherits it. A command sent as a draft's first
    message (`sendCommandToSession`, `web/src/App.tsx`) takes the same create request as
    `useChat`'s first send: the draft's model, permission mode, worktree root and chat
    folder. The TUI applies the stored `active_cwd` (`session.ActiveCwdMetadataKey`,
    `internal/tui/chat_folder.go`) on restore, on every agent install or client rebuild,
    and on `/cd`. A folder that is gone, is not a directory or lies outside the project is
    dropped with one transcript line; a Claude Code conversation in it is armed to start
    fresh. `/new` and `/clear` reset the folder.
- **Session work follows the session's project root.** `SessionManager` binds
  session id → project root; `buildAgentSession` calls `ag.SetWorkDir` with it
  and takes its LSP manager from `h.lspManagerFor(projectRoot)` — one manager
  per project root, shared across tabs on the same repo. Never route a
  session-scoped operation through `h.workDir`.
- **Project-scoped endpoints take an explicit project param**, validated
  against `allowedProjectRoots()` (workdir + saved **local** projects — the
  shared local trust boundary; saved remote/SSH/WSL entries are excluded
  because their path is interpreted on the other machine, see
  `docs/gotchas/remote-project-path-trust-boundary.md`): git uses
  `?project=`, terminal uses `?project_path=` (plus
  `&host=` for a registered remote project, which spawns ssh/wsl.exe instead
  of a local shell), file tree
  confines `?path=`, command-context and uploads use `?project=` (uploads
  must land in `<project>/.ocode/uploads` — chat and terminal reference them
  by the relative path `.ocode/uploads/<name>`, which resolves against the
  session's project dir). A new endpoint that binds work to a directory must
  follow the same pattern, not read `h.workDir`.
- **The TUI RC bridge passes its own workdir** to `RegisterExternalSession`
  explicitly; `h.workDir` is only the empty-root fallback.
- **Never call `os.Getwd()` directly inside an `internal/server` handler.** A
  Finder/Dock-launched desktop `.app` starts with process cwd `/`, so a raw
  `os.Getwd()` silently resolves to the filesystem root instead of the actual
  project — this has both broken file reads/writes (`HandleInit` writing
  `AGENTS.md` to `/`) and defeated a path-containment security check
  (`resolveWithinWorkdir`'s "must stay inside the working dir" guard passes
  trivially when the working dir is `/`). Always resolve against `h.workDir`
  (falling back to `os.Getwd()` only if `h.workDir` is itself empty, which in
  practice it never is once `NewHandler`/`SetWorkDir` have run).
  The same applies to a local terminal's relative `cwd` query parameter: it is joined onto the
  project root (`internal/server/handler_terminal.go:283-293`), never passed to
  `filepath.Abs`, which would resolve it through `os.Getwd`.
- The TUI itself is unaffected by any of this: it drives `internal/agent`
  directly with `m.workDir` and only touches `internal/server` for RC bridge
  types.

### Remote projects: chat, terminals and the browser run on the host; files/git/forwards stay per-request

A sidebar remote (SSH/WSL) project's **chat/agent/session traffic, its
terminal websocket + terminal HTTP calls, and its embedded browser** are
served by an
`ocode serve --remote` process **on that host**, reached through
`/api/remote/{host}/api/{rest...}` (`internal/server/handler_remote_proxy.go`,
route registered in `server.registerRoutes`). `Handler.remoteHosts`
(`internal/server/remote_hosts.go`) owns one lazily-connected
`remote.RemoteWorkspace` per host, shared by every remote project on that host
and closed at shutdown; the proxy builder is
`remote.NewAPIProxy`/`remote.InjectAuth` (`internal/remote/proxy.go`), which
`internal/desktop/proxy.go` also uses. Terminal pty's are therefore children of
the **host's** server, not the local one: a remote project's shell survives a
laptop sleep or a desktop restart (24 h detach TTL in `--remote` mode; 2 h
in plain web mode; none in the desktop app). Git worktree calls are the one git exception: `/api/git/worktrees`,
`/api/git/worktree` and `/api/git/worktree/remove` are proxied with `?project=`
(never `?host=`), and the host's own handlers answer them, so owner sessions and
derived state stay on the host. See `docs/concepts/git-worktrees.md`, "Remote
projects". The Files tab, the other git endpoints, `!` commands, and port forwards
keep their existing per-request ssh/wsl.exe paths — they are not proxied.

**Embedded browser.** A remote project's browser tab fetches its origin from the
host, not from this machine. `GET /api/browse/config?host=<remote>`
(`handleRemoteBrowseConfig`, `internal/server/handler_remote_browse.go`) returns
an **absolute URL on the browse proxy's second listener**
(`http://<host>:<proxyPort>/api/remote/<host>/browse`) rather than the tunneled
loopback origin, because the workspace tunnel's local end is loopback-only and a
remote client (a phone, another browser) cannot dial it. Browse content is served
on a second listener bound to the main server's host: local projects at `/b/`
and `/__ocode_capture.js` (reverse proxy to the loopback browse origin), remote
projects at `/api/remote/{host}/browse/{rest...}` (`handleRemoteBrowseProxy`,
prefix stripped, `Set-Cookie Path=/b/` rewritten). The second listener is a
**different port** from the SPA, so browsed pages are cross-origin with the SPA
(origin-scoped storage, no CORS headers). Grants, revoke and TLS bypass go
through `/api/remote/{host}/api/browse/*`, so the host's own browse server mints
and records them, and records the browser's `Origin` for the capture script's
postMessage target. A `localhost` page in a remote project is therefore a
`localhost` on the host. Local projects still use this machine's browse origin
(no `host` param). Since 2026-11-02, a desktop or web client on this machine loads local and
remote tabs on a per-tab root-mounted origin (`POST /api/browse/tab-origin`, see
[browse-per-tab-origin.md](browse-per-tab-origin.md)). The prefix URLs above are the fallback,
used when that endpoint answers 409 (a non-local client or a remote-mode server). Rules that keep this honest:

- **The unauthenticated browse proxy never dials.** `handleRemoteBrowseProxy` sits
  outside `authMiddleware`, so it only reuses a workspace the authenticated
  `/api/browse/config` call already connected (`remoteHostRegistry.connectedWorkspace`);
  an unconnected host is a 409, never an SSH connect. `browseProxyGate` also counts a
  downstream 401/403 (forged `__grant`, stale cookie) against the per-IP lockout.
- **The tunnel proves the browse forward.** `allocateTunnelLocalPorts` picks a
  fresh local API port and a distinct local browse port — excluding the remote
  browse number and the API port — and `remote.tunnelArgs`/`StartTunnel` carry
  separate local and remote browse ports. `remote.tunnelArgs` binds the browse
  `-L` BEFORE the api `-L` under `ExitOnForwardFailure=yes`, so browse forward
  uses a fresh local port mapped to the remote browse port, and two local ocode
  instances tunneling to the same remote server through `RemoteWorkspace.Connect`
  (the desktop/web-server path) no longer collide on one local browse port.
  `RemoteWorkspace.Connect` waits on the api port (a fresh `FreeLocalPort`),
  not the browse port, and a successful dial of the api port still proves the
  browse bind because the browse forward came first. The workspace stores
  `localBrowsePort` and `BrowseURL()` returns the local tunnel end
  (`http://127.0.0.1:<localBrowsePort>`); `reclaimStaleTunnelPort` is still
  called on the chosen local browse port. The handler reads `ws.BrowseURL()` (on
  the `remoteHostWorkspace` interface) and never re-derives the port itself.
- **The CLI `--web` path keeps the remote browse number.** `ConnectWeb` →
  `startTunnelWithRetry` (`internal/remote/connect.go`) forwards the remote
  browse port on the same local number (`StartTunnel(..., browsePort,
  browsePort)`): it opens the remote server's page directly through the API
  tunnel, whose `/api/browse/config` answer names the remote browse port, so
  the browser reaches it only on that same local number.
- **Unknown project ⇒ no load.** `hostForProject(projects, path)`
  (`web/src/lib/browserStore.ts`) returns `null` when the path is not in the
  project list (list not loaded, project removed); `BrowserPanel` then sets the
  tab error and fetches nothing. `PreviewHost` receives the ACTIVE project's own
  host, never a lookup, so an absent host there is a local project.
- **Browse content is served on a second listener (origin isolation).** The
  proxy routes skip the main server's auth middleware (iframes and WebSockets
  cannot send an `Authorization` header), but the listener is a **separate
  port** from the SPA, so browsed pages are cross-origin: a proxied page
  cannot read the SPA's `localStorage`/`sessionStorage` or read `/api/*`
  responses (no CORS headers). The security boundary is the browse origin's
  own grant/cookie auth — grants minted only by the authenticated
  `POST /api/browse/grant`, and `handleBrowse`/`handleCDP` reject a request
  without a valid grant or cookie (401). `browseProxyGate` adds a cheap
  pre-filter (reject a request carrying neither a `__grant` nor the
  `ocode_browse` cookie before the upstream hop) and shares the API's per-IP
  rate limiter (5 failures to 1 min lockout). Over Tailscale the phone reaches
  the second listener via `tailscale serve --https=<proxy_port>`; on the LAN it
  is reached directly on the same host as the main server.
- **Remote origins are re-read per load.** The host's browse listener binds an
  ephemeral port that changes when `ocode serve --remote` restarts, so
  `getBrowseBase(host)` caches only the local origin; a remote one is read on
  every call (concurrent callers share one request) and `BrowserPanel.loadInto`
  re-reads it before each navigation. The server-side workspace registry is the
  cache. A failed read is surfaced through `actions.setError`, and a read that
  resolves after the panel's host changed is dropped.
- **Revoke is addressed by the tab's project host** (`browserActions.close(key,
  host)` → `revokeBrowseSession(key, host)`), never by an in-memory record of
  where the grant was minted: after an SPA reload no such record exists, and a
  revoke sent to this machine would leave the host's session live.
- **Browse login pools per project.** A tab's grant is minted with
  `project_path` (`POST /api/browse/grant`, `internal/server/server.go:1873`);
  the server derives the partition `local:<canonical root>` only for an exact
  `allowedProjectRoots()` match after `ExpandHome`+`Clean`
  (`browsePartitionForProject`, `internal/server/browse_tab_origin.go:405`,
  `mintBrowseGrantForProject`, `:426`). A forged or unknown path gets the
  legacy per-surface grant (`""`). The session cookie name stays per-surface
  (`tabCookieName`) — browsers match by host, so a per-project name would
  clobber sibling tabs — but the server-side cookie jar
  (`partitionForRequest`, `internal/browse/server.go:614`,
  `ClearJar`, `internal/browse/cookiejar.go:77`) and the pooled Chrome
  context (`RevokePartition`, `internal/browse/cdp/manager.go:1184`) are
  keyed by the partition: every tab of one project shares its login.
  `Server.Revoke` (`:640`, tab close) ends only that surface;
  `Server.RevokePartition` (`:675`) wipes the pool — sessions, jar, pooled
  context — on local project removal
  (`handleRemoveProject`, `internal/server/server.go:3761`, host empty).
  Remote projects pool on their host; this machine never pools a remote
  login.

Terminal routes (`/api/remote/{host}/api/terminal/{ws,…}`), the `ocode.bearer.*`
websocket auth flow, detach TTLs, lifecycle endpoints and the sidebar inventory
are specified in `docs/concepts/remote-persistent-sessions-terminals.md`.

Rules:

- **Only saved project hosts may be proxied, and a project path must be saved on
  that host.** `{host}` must be the `Host` of at least one saved project. When
  the request carries a project path, the `(host, path)` pair must match a saved
  project exactly (`remoteProjectEntry`, `handler_remote_proxy.go:76-79`). A
  non-matching request is refused before any connect, and the route never
  consults the local `allowedProjectRoots` path allowlist.
- **Remote file tree admits any path inside a saved project root.** Expanding a
  folder requests `?path=<projectRoot>/<dir>`, so `remoteFileTree` admits the
  longest registered root containing the path (`remoteTreeRoot`, exact or
  `root + "/"` prefix, `..` rejected) and returns Paths anchored to that root.
  Every other remote endpoint still goes through `remoteWorkFor`, which
  requires the exact registered path.
- **The remote token never reaches the browser.** The proxy strips the local
  `token` query param and `Authorization` header and injects the remote bearer
  server-side. On a 101 it must restore the browser's offered websocket
  subprotocol (`remote.InjectAuth` + `ModifyResponse`); any new Upgrade-capable
  proxy path must preserve this or it breaks the handshake and leaks the token.
- **`~` is expanded only by the server owning that `$HOME`**
  (`projects.ExpandHome`, called from `Store.Add`, `HandleAddProject`,
  `HandleChat`, the git mutation gate `mutationProjectDir` at
  `handler_git.go:171`, and the workspace resolver, among others). A remote
  project's saved path stays verbatim locally and is expanded by its host; a
  local `~/…` project is expanded locally.
- **A remote failure blocks the turn** (502 `{error, stage:
  "remote-connect"}`); never fall back to running a remote project's agent
  locally.
- **The SPA resolves the host per session, not per active project**
  (`resolveSessionHost` in `web/src/hooks/useSessionHost.ts`, from the tab's
  project binding). New session-scoped calls must pass that host — plus an
  `X-Ocode-Project` header when they carry a path — or they hit the wrong
  machine. Local calls pass no host and keep byte-identical URLs.
- **An older remote server is kept on connect, flagged outdated.** `EnsureRemoteServer`
  reuses an alive, healthy server whose version is older than the local build (dev or
  non-`X.Y.Z` versions count as older on any difference) and sets `Outdated`; a newer one
  is reused as-is. Nothing kills it implicitly, because a kill ends its running turns and
  terminals. The upgrade happens only on an explicit restart, `POST /api/remote/{host}/restart`
  (the banner confirm), which kills the discovered PID first and aborts if that kill fails.
  A fresh start (no live server in the state file) still reaps other-version `ocode serve`
  on the host (`killOtherVersionServers`).
- **Terminal reattach keys are host-qualified** (`projectTerminalsKey(path,
  host)` = `<host>::<path>` for remote, bare path for local), so a local and a
  remote project at the same path cannot share terminal tabs.

### The open-terminal TAB LIST is server state, like session tabs

`GET/PUT /api/terminal-tabs` → `internal/termtabs` (`terminals.json` under the
global data dir, cross-process lock + mtime reload + atomic rename) mirrors
`internal/tabs`, because localStorage is per-origin. The store design
(`terminalPersistence.ts` is only a MIRROR, `state.revision`, `activeId` not
shared, one attachment slot / `superseded` / **Take over**) lives in
`skills/ocode-web/SKILL.md` (terminalStore). Rules recorded only here:

- **Keys are opaque.** A key is the client's `<host::path>` composite and is
  stored verbatim — never `filepath.Clean`, which would mangle `wsl:Ubuntu::/home/x`
  and `C:\Users\dev\app`.
- **The PUT is a MERGE.** A provided key replaces that project, an empty
  `terminals` list deletes it, and keys ABSENT from the body are preserved. A
  client must therefore emit an explicit empty entry for a project whose last tab
  it just closed (same trap as `toServerTabs`).
- **Closing a tab is a PERMANENT discard, not a detach.** `DELETE
  /api/terminal/{id}` kills the shell AND removes its append-only disk history
  (`sess.history.remove()`, `handler_terminal.go`); unmounting the panel alone
  only detaches and keeps both (2 h local / 24 h remote TTL). With the list
  shared, a close ends the session for EVERY client, including one attached to
  that shell. `TestTerminalKillDropsDiskHistory` pins the history removal.

### The embedded browser's TAB STRIP and navigation are server state too

`GET/PUT /api/browser-tabs` → `internal/browsertabs` (`browser-tabs.json` under
the global data dir, same cross-process lock, mtime reload and atomic rename as
`internal/termtabs`). A client that opens the same server (a phone beside the
desktop app) sees the same browser tabs and URLs. A local project's tab renders
as a Chrome viewport in each client, streamed from the server's Chrome; only a remote
project's tab uses the iframe.
What is shared, per project key:

- the strip: each tab's id, title and manual rename, in array order;
- `active_id`;
- per tab, the surface: `url`, `history`, `history_index` and `page_title`. A
  `user_mode` key from an older build is ignored on read and dropped on the next save.

Scroll offsets per URL are NOT shared. They live in localStorage
(`ocode.ui.browser.scroll.v1`, keyed by tab id), so one window scrolling never
moves another window's page. Rules recorded only here:

- **Keys match the terminal list.** The key is `projectTerminalsKey(path, host)`,
  so a remote project's tabs never share a list with a local project at the same
  path. The endpoint takes no `?host=` parameter.
- **The PUT is a MERGE, and every entry is validated first.** A provided key
  replaces that project, an empty `tabs` list deletes it, and absent keys are kept.
  An entry that fails `Validate` (a non-http(s) URL, a dangling `active_id`, a
  history index out of range, more than 25 tabs, or a URL over 2048 UTF-8 bytes)
  fails the WHOLE request with 400. The client drops such surfaces before it
  sends, so a valid strip still syncs.
  Silently repairing it would give the server a value the sender does not hold.
- **Nothing is written before the server state is read.** The write gate in
  `useBrowserPersistence` stays closed until the initial read has been applied. A
  client that wrote first would replace the server's list with an empty one.
- **Echoes are compared by content, not by event.** The state the server is known
  to hold is kept as JSON. Applying server state records it BEFORE the save effect
  runs, so the echo of a client's own write, or the write that produced a remote
  change, is never sent back. The test "applies another client's navigation
  without growing history or sending it back" in `browserPersistenceSync.test.tsx`
  pins this: a remote navigation applies without growing history or sending a PUT.
- **A read never overwrites unsent local edits.** A read is dropped when a write
  started during it, or when local changes have not been sent. The write's own
  `browser_tabs_changed` echo then triggers a fresh read.
- **A local tab the server lacks is closed only if the server once held it.**
  Each client keeps the ids it has seen on the server, per project. A tab that was
  never synced, such as one opened in the background for a project that is not
  shown, is kept by the next read and sent by the save. A tab in that set that is
  missing from a read was closed by another client, so it is closed here.
- **Remote navigation uses `applySharedNavigation`, never `restoreSurface`.**
  `restoreSurface` resets console, network, zoom and status, and it would stop the
  iframe's live state. Only the shared fields change; a URL change reloads the
  surface and scrolls to this client's saved offset.
- **Switching project flushes the previous project's unsent write** before the new
  project's read, so a tab opened just before a switch survives the switch.
- **Closing the last tab sends an explicit empty `tabs` list**, which deletes the
  project for every client (the same trap as the terminal list).
- **Migration.** The pre-server `ocode.ui.browser.project.v1` localStorage entry is
  moved to the server once per project, on the first read that finds no server
  entry. It is removed from localStorage as it moves. Remote projects are not
  migrated: that old key was bare-path only.

### Editor file-access grants (see `docs/concepts/file-editor-grants.md`)
The editor/preview opens files outside the active project via an in-memory grant (internal/server/handler_file_grants.go), kept separate from extra_allowed_paths; a grant never widens the agent's allowed roots or gives the agent write access. A checked granted text file reaches the chat only as an `@path` reference that the LLM reads through the normal permission prompt, and granted images are excluded ([file-editor-grants.md](../concepts/file-editor-grants.md)). resolveEditorFilePath (scopeEditorRoots, handler_files.go:1082) uses it; the DB browser (`dbRoots`, handler_db.go:60) excludes grants. See file-editor-grants.md for the LFI-shaped hole (handler_files.go:1078) and verified anchors.

## Skill directory reveal (web/desktop)

`POST /api/files/open` with `mode:"reveal"` is additionally allowed for paths that
fall under ocode's skill-discovery directories (global skill roots, project-local
skill dirs, and plugin skill roots), even when they lie outside the project root.
This is a user-initiated, read-only "open in file manager" affordance for the
web/desktop Skills list; it does not widen the agent's file roots or normal
file read/write containment. The allowance is restricted to reveal mode and uses
lexical containment so symlinked skill directories (common under
`~/.claude/skills`) still open; reveal only selects the path in the OS file
manager and does not read file contents.
