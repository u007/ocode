---
type: Decision
title: Embedded browser — local-project tabs render in Chrome; the iframe is for remote projects only
description: 'Decision (2026-12-24): local-project browser tabs always render in Chrome, localhost included. The iframe is only for remote projects and unknown hosts, since the htrcli extension cannot run in it.'
resource: web/src/components/Browser/BrowserPanel.tsx
tags:
  - browser
  - chrome
  - iframe
  - htr
  - egress
  - decision
timestamp: 2026-12-24T12:00:00Z
status: active
---

# Embedded browser — local-project tabs render in Chrome

## Decision

A browser tab of a **local** project always renders in Chrome (CDP), including
`localhost` and private-address pages. The reverse-proxy iframe is used only
for a **remote** project (its host serves the browse origin; no Chrome runs on
this machine) and for an unknown host (`host === null`, which loads nothing).
Users do not choose. Reason, as recorded at the decision: the htrcli extension
cannot run inside the iframe, and on macOS the Wails webview is WKWebView
(Safari's engine), which is where the iframe would run.

## Surface selection

- `effectiveMode` in `web/src/components/Browser/BrowserPanel.tsx` (line 67) is
  `"local"` only when the tab has no state, the host is `null`, or the host is in
  remote-workspace mode (`getBrowseRemoteMode`). Otherwise it is `"chrome"`. It does
  not read the stored `userMode`, `stream_via_main`, the private-host check, or the
  server's navigation `mode`. The server still emits navigation `mode`, but the SPA
  no longer uses it to choose the surface.
- `ChromeViewport` mounts only after the current host's browse config has loaded
  (`base !== null`, BrowserPanel.tsx line 851). A remote project therefore never
  starts a Chrome session on the wrong machine while its config is pending.
- The address-bar mode label is `null` until that config has loaded
  (BrowserPanel.tsx line 730), so a remote tab never shows a "chrome" label it does
  not use.
- Removed: the "Render in Chrome" and "Exit Chrome mode" banners, `userMode` and
  `setUserMode` in `web/src/lib/browserStore.ts`, and the `user_mode` field of the
  server tab store (`internal/browsertabs/browsertabs.go` line 71 comment; the
  `Surface` struct no longer has it). Older files that still carry `user_mode` are
  accepted, and the key is dropped on the next save.

## Why Chrome, and which browser

- The htrcli extension runs only in a real Chromium-type browser. Branded Google
  Chrome restricts unpacked-extension loading, so the HTR preload
  (`Extensions.loadUnpacked`) cannot run there. Launch discovery prefers
  Chromium, Chrome Canary, Edge and Brave over branded Chrome
  (`internal/browse/cdp/launch.go` lines 51-55), and `HTRBrowserCompatibilityNotice`
  (launch.go line 181) reports the case where only branded Chrome is configured.
  Set `chrome_path` or `OCODE_CHROME_PATH` to a non-branded binary.

## Egress consequence (accepted trade-off)

The egress proxy (`internal/browse/cdp/egress.go`) scopes its top-level allow rules
per browser context. The scope is the project partition when there is one, else the
state key (`tabScope`, line 176). A context proves its scope with a scoped proxy
username (`ScopedUser`, line 191; `authScope`, line 202). Within one scope, `allowFor`
(line 280) decides from the literal host text, never a resolved address:

- a loopback top-level admits any port on any loopback name (`allowLoopback`,
  dialed by `dialLoopback`, which keeps only loopback addresses);
- a literal private-IP top-level admits any port on that same IP (`allowPrivate`);
- any other top-level admits only its own host:port (`allowExact`).

Link-local and metadata destinations stay denied even when admitted (`upstreamDenied`,
line 99). Before this change, allow rules were exact host:port and global across
projects.

**Accepted trade-off:** while a localhost tab is open, a public page in the **same**
scope can reach local services through the loopback name. Different projects do not
share a scope.

## Verification status

- Verified by tests: the `browse`, `browsertabs` and server browser Go tests; the
  gated real-Chrome test `TestEgressScopeChromeLoopbackFetch`; the Browser vitest
  suite (498 tests) and the web typecheck.
- **Not verified in the running app.**
- **Known gap, code reading only (not run):** localhost → external login → localhost
  callback is likely refused in Chrome mode. The redirect to `localhost` would be
  fetched while the external login page is still the top-level host, so no loopback
  allow rule admits it (rules follow the top-level host, `setTopLevelHost` in
  `internal/browse/cdp/target.go` line 479).

## Related

- [Browser agent tool](browser-agent-tools.md) — the agent's tool and the egress rules it relies on.
- [Chrome-mode device emulation](browser-device-emulation.md) — device and network controls, which exist only in Chrome.
- [Shared HTR daemon](htr-shared-daemon.md) — how the htrcli extension is preloaded.
- [Chrome Mode Streams Over the Main Origin](browse-stream-via-main-origin.md) — the screencast transport for non-local clients.
