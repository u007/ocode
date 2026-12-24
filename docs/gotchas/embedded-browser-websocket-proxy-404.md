---
type: Gotcha
title: Embedded Browser — CDP WebSocket 404 on the browse listener
description: 'Gotcha: the Chrome screencast WebSocket (GET /b/{stateKey}/__cdp, or the main-origin /api/browse/cdp/{key}) fails with 404 on handshake when the request misses the route. The reverse-proxy causes are gone with the proxy.'
tags:
  - gotcha
  - browse
  - websocket
  - cdp
  - embedded-browser
timestamp: 2026-12-24T15:49:34Z
---
## Problem

The Chrome screencast WebSocket of an embedded browser tab fails with HTTP 404 during
the handshake. The tab shows "connecting" and no frames arrive. Since 2026-12-24 every
tab renders in Chrome over CDP, and the iframe reverse proxy (and its `ws://` URL
rewriting) is removed, so the only WebSocket on the browse listener is the CDP socket.

## Symptoms

- Browser DevTools console shows `WebSocket connection to '...' failed (404)` for a
  `/b/<stateKey>/__cdp` URL (direct socket) or an `/api/browse/cdp/<key>` URL
  (main-origin socket, used for off-machine clients and remote tabs).
- HTTP requests to the same origin succeed; only the upgrade fails.
- The panel shows the tab's chrome but no live page frames.

## Root Cause

The direct socket route is registered on the browse server mux as
`GET /b/{stateKey}/__cdp` (`internal/browse/server.go`), handled by `handleCDP`
(`internal/browse/cdpsocket.go`). A request that does not match that pattern gets the
404 from the mux before the handler runs. Check the path first: the `stateKey` segment
must be present and the request must be a `GET`. A 401 is different: the browse
listener's `browseProxyGate` returns it when the `__grant` query parameter is missing
or forged.

Remote tabs never use the browse listener. Their socket is `/api/browse/cdp/{key}?host=`
on the main origin, which reaches the host's own `ServeCDP` through the remote proxy.

The earlier causes (the `Upgrade` header stripped by security middleware, `rewriteHTML`
corrupting `ws://` URLs, and the `/__ocode_browse/ws/` path) belonged to the removed
proxy and no longer apply.

## Fix Checklist

- Compare the URL the SPA opens with the route: `browseCdpWsConnection` in
  `web/src/api/client.ts` builds the main-origin form; the direct form comes from
  `useCdpSocket.ts`.
- Confirm the `stateKey` in the path is the tab's key, URL-encoded.
- Confirm the request carries a fresh `__grant`; a missing or stale one is a 401, and
  the proxy gate counts repeated failures toward a lockout.
- Test with a minimal WebSocket connection to the same URL to separate routing from
  the CDP socket handler.

## Affected Code Paths

- `internal/browse/server.go`: mux registration of `GET /b/{stateKey}/__cdp`.
- `internal/browse/cdpsocket.go`: `handleCDP` and `ServeCDP`.
- `internal/server/server.go`: `browseProxyGate` on the browse listener and the
  main-origin `handleBrowseCDP`.
- `web/src/components/Browser/useCdpSocket.ts` and `web/src/api/client.ts`: the socket URL.

