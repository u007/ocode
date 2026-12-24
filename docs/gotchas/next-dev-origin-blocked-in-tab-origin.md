---
type: Gotcha
title: Next 16 dev fails to hydrate through a root-mounted browse tab (Origin rejected on HMR)
description: Root-mounted tab origins sent 127.0.0.1:<port> as Origin; Next 16 dev rejected /_next/hmr and the page never hydrated. The proxy now rewrites Origin to the binding origin.
resource: internal/browse/local.go
tags: [browse, browser, origin, hydration, nextjs, remote]
timestamp: 2026-12-24T15:49:34Z
status: deprecated
deprecated_reason: The root-mounted tab origin and rewriteTabOrigin were removed 2026-12-24; tabs now render in headless Chrome over CDP and no browse tab origin exists to send a bad Origin. Kept as history only.
---

# Next 16 dev fails to hydrate through a root-mounted browse tab (Origin rejected on HMR)

## Symptom

- A Next 16 dev app opened in ocode's embedded browser tab renders its server HTML, but nothing is interactive. Base UI/shadcn dialogs such as a header drawer do nothing when clicked.
- The same URL works in a normal browser.
- In the remote host's `serve.log`: `browse local: proxy error for http://<app>/_next/hmr: ... malformed HTTP response "Unauthorized"`.

## Root cause

- A root-mounted tab origin is `http://127.0.0.1:<tab port>` (desktop: `https://127.0.0.1:<tab port>`). The browser sends that origin in `Origin` on same-origin POSTs and WebSocket handshakes.
- The browse proxy rewrote `Host` to the upstream host but forwarded `Origin` unchanged.
- Next 16 dev rejects `/_next/*` and the HMR WebSocket with `res.end('Unauthorized')` unless the `Origin` hostname is `localhost`, `**.localhost`, the server hostname or in `allowedDevOrigins` (`node_modules/next/dist/server/lib/router-utils/block-cross-site-dev.js`).
- A direct browser at `http://demo.connect.localhost:3001` passes (`*.localhost`/`allowedDevOrigins`); the `127.0.0.1:<tab port>` tab origin fails.
- Next 16 dev does not hydrate while the HMR socket cannot connect, so every client control stays inert.

Proof of gating: blocking `_next/hmr` on the direct page reproduces the unhydrated page. React fibers were 122 direct and 0 through the proxy.

## Fix

- `rewriteTabOrigin` (`internal/browse/local.go`) rewrites `Origin` to the binding upstream origin only when `Sec-Fetch-Site: same-origin` (when that header is present), else when the `Origin` host equals the `Host` the browser addressed. WebSocket handshakes carry no `Sec-Fetch-*` headers, so the host match covers them. `Origin: null` and third-party origins are untouched. A foreign target that sent an `Origin` gets the binding origin, as a real cross-origin request would. Default `:80`/`:443` are stripped.
- Called from `handleLocal` when `t.RootMounted`, and from `forwardRemoteTab` (`internal/browse/tab_remote.go`) on the local machine. The remote host sees only the tunnel's `Host` and cannot recognize the tab origin, so the rewrite happens before the tunnel; the host's own call is harmless/idempotent.

## Limits

- Prefix-mode tabs (`RootMounted` false) are not rewritten; an upstream Origin guard that rejects non-localhost origins still blocks there.
- The live pass used a patched standalone `ocode serve` with a local target: `/_next/hmr` returned 101, React fibers 122, and the Notifications drawer opened. The remote forwarded-tab path is covered by unit and WebSocket-upgrade tests, and the WebKit ocode.app iframe has not been checked in a rebuilt binary.

## Verification

- Tests: `TestRootModeRewritesTabOrigin`, `TestRewriteTabOriginDropsDefaultPort`, `TestForwardTabRewritesOrigin`, `TestForwardTabWebSocketUpgradeRewritesOrigin` in `internal/browse/tab_remote_test.go`.
- `go test ./internal/browse/... -count=1` and `go test ./internal/server -run 'Browse|TabOrigin|ForwardTab' -count=1` pass.
