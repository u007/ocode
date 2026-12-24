---
type: Concept
title: Embedded Browser — Chrome Mode Streams Over the Main Origin for Non-Local Clients
description: 'Chrome screencast socket route over the main origin, used by remote-project tabs and by clients that cannot reach the browse listener. It changes the route only, never the surface.'
resource: internal/server/server.go
tags:
  - browser
  - browse
  - chrome
  - cdp
  - tailscale
  - remote
timestamp: 2026-12-24T11:10:49Z
status: active
---

# Embedded Browser — Chrome Mode Streams Over the Main Origin for Non-Local Clients

> **Scope (2026-12-24):** this page covers only how the Chrome screencast socket is
> reached. Every tab, local and remote, renders in Chrome
> ([browser-local-projects-render-in-chrome.md](browser-local-projects-render-in-chrome.md)),
> so `stream_via_main` never picks the surface. No tab uses the reverse-proxy iframe
> any more, so the per-tab origins in [browse-per-tab-origin.md](browse-per-tab-origin.md)
> are no longer used by the tab.

## Problem

A Chrome tab's screencast socket is served by the browse listener
(`browseProxyPort`), a separate origin. A client on another device (a phone over
Tailscale) cannot always reach that listener. It binds `127.0.0.1` or an un-mounted
port, and the Tailscale mount the server would publish for it
(`tailscale serve --https=8444`, from `tailscaleShare.browseExpose`) may not exist.
The tab for `https://localhost:3510/` then sat on "Connecting to localhost:3510…".

Before this change, the fallback base URL for a non-local client was
`scheme://<request host>:<browseProxyPort>`. That is unreachable when the listener is
loopback-bound, and it is mixed content when the SPA is HTTPS.

## How it works now

1. `GET /api/browse/config` returns `stream_via_main` next to `base_url`
   (`internal/server/server.go`, `browseOriginFor` → `handleBrowseConfig`). It is true
   only when the client is off-machine AND there is no shared origin it can reach: the
   same-site loopback origin is not available (client not local) and no Tailscale share
   with a browse URL is running. A tailnet client that can reach a share's browse URL
   gets `false` and connects direct to that URL.
2. The SPA stores `streamViaMain` per host in `readBrowseOrigin`
   (`web/src/api/client.ts`). `getBrowseStreamViaMain(host)` reads it.
3. The flag does not choose the surface. `BrowserPanel` mounts `ChromeViewport` for
   every tab, with or without the flag. The flag only picks the socket route in
   `useCdpSocket.ts`: `getBrowseStreamViaMain(host) ?
   browseCdpWsConnection(key, grant, host) : direct`. The same `host` drives the flag,
   the grant and the socket URL, so panel and socket cannot disagree.
   `handleRemoteBrowseConfig` (`internal/server/handler_remote_browse.go`) always
   returns `stream_via_main: true` for a remote project. Its socket is
   `/api/browse/cdp/{key}?host=<remote>` on the main origin, proxied through
   `HandleRemoteProxy` to the host's own `ServeCDP`, where the host's headless Chrome
   runs. While the remote connect is still running the config answers 503 with
   `Retry-After`, never 502.
4. The stream socket is `GET /api/browse/cdp/{stateKey}` on the main origin, behind
   `authMiddleware`, routed to `handleBrowseCDP`. That calls
   `browse.Server.ServeCDP(w, r, terminalUpgradeRespHeader(r))`
   (`internal/browse/cdpsocket.go`). `handleCDP` is a thin wrapper over the same
   `ServeCDP`.
5. Chrome runs on the host machine, so `https://localhost:3510` is the host's own
   loopback. An SSH `-L` tunnel there serves it. Chrome navigation allows loopback
   targets through `Target.setTopLevelHost`, which calls `EgressProxy.AllowHost` under
   the tab's scope. The scope rules are in the decision doc.

The one-time `__grant` redeem and the SPA-origin match inside `ServeCDP` still apply.
The grant mint records the SPA's own `Origin`, so the main-origin WebSocket passes
that check.

## Invariants

- **`browseClientIsLocal(r)` is the single predicate.** It is true only when the
  peer is loopback AND no proxy forwarding headers are present AND the Host is
  loopback. It is shared with `browseProxyBaseURL`, so the two must not drift.
  The peer address decides, never Host alone: a proxied tailnet request arrives
  from `127.0.0.1` with a loopback Host.
- **`ServeCDP` is the only implementation.** Do not fork the screencast
  handler for the main-origin route.
- **The stream route stays behind `authMiddleware` and the grant.** Auth
  changes must keep the query token (`token=`) in the browser path and the
  `ocode.bearer.<token>` subprotocol in remote sessions, matching the terminal
  WebSocket.
- **`streamViaMain` never picks the surface.** `BrowserPanel` does not read it. A
  stream client and a direct client render the same Chrome viewport; only the socket
  route differs. Do not add a surface branch on the flag.

## Known limitations and open items

- **SSH tunnels classify as local.** A client tunnelled over `ssh -L` or a port
  forward arrives from `127.0.0.1` with no proxy headers, so it is treated as
  the desktop webview. It gets the local-origin base and no stream flag. This
  is an existing shortcut (see the comment in `browseProxyBaseURL`). No header
  or listener tells the two apart reliably.
- **Tailnet share with a browse mount.** `browseOriginFor` returns that share's
  browse URL with `streamViaMain` false, so the Chrome socket connects direct to it
  instead of over the main origin. The tab still renders in Chrome.
- **One sink per shared tab.** Browser tabs are server-shared, so two devices
  use the same `stateKey`. `ServeCDP` keeps one socket per key and the manager
  keeps one `FrameSink` per target, so a second viewer takes over. The displaced
  viewer gets `{"t":"detached","reason":"superseded"}` and a close, NOT an
  `{"t":"error"}`: an error is fatal in `useCdpSocket`, so the panel would die
  silently. A detached panel stops auto-reconnecting and shows **Take over**,
  which calls `reconnect()` and re-attaches (the other viewer is then detached
  in turn).
- **Not verified live on a phone.** Coverage is unit and route tests only, including
  the direct socket route through a share's browse URL.
- **Remote tabs are not verified in the running app.** Coverage is the Go route tests
  below and the web tests; the remote Chrome and its screencast have not been driven
  end to end.

## Tests

- `TestBrowseConfigStreamViaMain`, `TestBrowseCDPRouteAuthAndOrigin`,
  `TestBrowseCDPRouteEchoesBearerSubprotocol` (real 101 handshake selects the
  offered `ocode.bearer.<token>`), `TestBrowseCDPRouteWithoutSubprotocol` (no
  empty subprotocol echoed) and `TestBrowseCDPWithoutBrowseOriginReturns503` in
  `internal/server/server_browse_test.go`.
- `TestPrepareRemoteCDPRequestStripsHostAndSetsPath` in
  `internal/server/handler_remote_cdp_test.go` (the `?host=` rewrite).
- `TestRemoteCDPSocketKeepsSPAOriginThroughProxy` in
  `internal/server/handler_remote_cdp_e2e_test.go` (the remote socket through the proxy
  keeps the SPA origin), and the `stream_via_main` and 503 cases in
  `internal/server/handler_remote_browse_test.go`.
- `TestCDP_SecondSocketDetachesFirst` in `internal/browse/cdpsocket_test.go`.
- `web/src/api/client.browseCdp.test.ts` (token in query locally, subprotocol
  remotely, no token leak, `host` threading, state-key encoding) and the
  detached/reconnect cases in `web/src/components/Browser/useCdpSocket.test.tsx`.
- `BrowserPanel.test.tsx`: "renders a localhost page in Chrome on a local project,
  never the iframe" and "a local project renders a localhost page in ChromeViewport,
  even with s.mode local".
- `useCdpSocket.test.tsx`: "streams over the main origin, not the browse
  listener, when the client is on another device".

## Related

- [Browser agent tool](browser-agent-tools.md) - agent-side access to the same Chrome tabs.
- [Local-project tabs render in Chrome](browser-local-projects-render-in-chrome.md) - which surface a tab uses, and the egress scope.
- [Embedded Browser — Tab-Strip Page Titles](browse-tab-titles.md) - how the tab title is fed in Chrome (a per-target `Target.getTargetInfo` poll, and host events for remote tabs).
- [Embedded Browser — Root-Relative Redirect](browse-root-relative-redirect.md) - the other browse-listener redirect path (no longer used by the tab).
- [Embedded browser DOM inspector and annotations](browser-dom-inspector-annotations.md) - the right-click inspector and composer annotation in Chrome.
- [Embedded Browser — WebSocket Proxy 404](../gotchas/embedded-browser-websocket-proxy-404.md) - the listener-side WebSocket failure mode this path avoids for stream clients.
