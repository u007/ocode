---
type: Decision
title: Embedded browser — every tab renders in Chrome (CDP), local and remote projects
description: 'Decision (2026-12-24): all embedded browser tabs render in Chrome over CDP. Remote SSH/WSL tabs use the host''s headless Chrome. No tab uses the reverse-proxy iframe any more.'
resource: web/src/components/Browser/BrowserPanel.tsx
tags:
  - browser
  - chrome
  - iframe
  - htr
  - egress
  - remote
  - decision
timestamp: 2026-12-24T15:49:34Z
status: active
---

# Embedded browser — every tab renders in Chrome

## Decision

Every embedded browser tab renders in Chrome (CDP), for **local and remote**
projects, `localhost` included. Users do not choose. The reverse-proxy iframe is
no longer used by any tab. This supersedes the earlier decision that kept the
iframe for remote projects.

The page is served by whichever Chrome matches the tab's project host:

- **Local project:** this machine's Chrome.
- **Remote SSH/WSL project:** the host's own headless Chrome. The screencast
  socket is `/api/browse/cdp/{key}?host=<remote>` on the main origin.
  `handleRemoteBrowseConfig` (`internal/server/handler_remote_browse.go`)
  returns `stream_via_main: true`, so the SPA uses that route. While the connect
  runs it answers 503 with `Retry-After`, which the SPA retries. A failed connect
  stays 502.
- **Unknown host** (`host === null`): the panel loads nothing.

`BrowserPanel` mounts `ChromeViewport` once the current host's browse config has
loaded (`base` is null until then, so a remote tab never starts a session on the
wrong machine). A remote host that is still connecting answers 503, and the read
is retried every 2 s without giving up. After `REMOTE_STALL_AFTER_MS` (10 s) it
shows "Remote host X is still connecting." once, keeps polling, and clears that
message when a read succeeds. A real failure (502) shows a "Browse origin
unavailable" error instead. Reload or typing an address in the bar reads it
again (`BrowserPanel.tsx`).
The tab's navigation, title and new-tab events for a remote tab
come from the host's events, relayed over the global event stream.

The viewport reloads on `navSeq` (`web/src/lib/browserStore.ts`), a load-request
counter bumped by navigate, back/forward, a restore, and a shared navigation that
changes the URL or index. It does not reload on `historyIndex`, which stops moving
at `HISTORY_CAP` (200).

Removed from the tab: the iframe path in `BrowserPanel`, and the modules
`useBrowserMessages`, `useLocalInspector`, `useLocalBrowserFind` and
`browseOrigin` (all deleted). The "Render in Chrome" and "Exit Chrome mode"
banners, `userMode`/`setUserMode`, and the `user_mode` field of the server tab
store are also gone (`internal/browsertabs/browsertabs.go` accepts an old
`user_mode` key and drops it on the next save). The server reverse proxy is gone
too: `internal/browse` no longer has `capture.js`, the local-mode proxy, the
per-tab origin or the connection cap, and `POST /api/browse/tab-origin` and the
`/api/remote/{host}/browse/...` routes are removed.

The reason the iframe was dropped for local tabs: the htrcli extension cannot run
inside it, and on macOS the Wails webview is WKWebView (Safari's engine), where
the iframe would run.

## Why Chrome, and which browser

- The htrcli extension runs only in a real Chromium-type browser. Branded Google
  Chrome restricts unpacked-extension loading, so the HTR preload
  (`Extensions.loadUnpacked`) cannot run there. Launch discovery in
  `internal/browse/cdp/launch.go` prefers Chromium, Chrome Canary, Edge and Brave
  over branded Chrome, and `HTRBrowserCompatibilityNotice` reports the case where
  only branded Chrome is configured.
  Set `chrome_path` or `OCODE_CHROME_PATH` to a non-branded binary.

## Remote-project limits (accepted, 2026-12-24)

- The htrcli extension does **not** load on remote hosts: htr is disabled in
  remote mode. Remote tabs have no htr integration.
- Remote tabs have no password vault.
- The remote browse config's `base_url` no longer carries an `/api/remote/{host}/browse`
  suffix. An older app connected to an updated remote server loses its browser tab
  until the app is updated.
- Chrome-mode file uploads on remote tabs go through the host. A file chooser
  answer calls `uploadBrowseFiles(stateKey, host, files)` (`web/src/api/client.ts`),
  which posts to `POST /api/remote/{host}/api/browse/upload`. Unit-tested in
  `web/src/components/Browser/ChromeViewport.test.tsx`; not tried against a real
  remote machine.
- The remote host needs Chrome installed.

## Egress consequence (accepted trade-off)

The egress proxy (`internal/browse/cdp/egress.go`) runs with the process that
launches Chrome: this machine for a local tab, the remote host for a remote tab.
It scopes its top-level allow rules per browser context. The scope is the project
partition when there is one, else the state key (`tabScope`, in
`internal/browse/cdp/egress.go`). A context proves its scope with a scoped
proxy username (`ScopedUser`, `authScope`). Within one scope,
`allowFor` decides from the literal host text, never a resolved address:

- a loopback top-level admits any port on any loopback name (`allowLoopback`,
  dialed by `dialLoopback`, which keeps only loopback addresses);
- a literal private-IP top-level admits any port on that same IP (`allowPrivate`);
- any other top-level admits only its own host:port (`allowExact`).

Link-local and metadata destinations stay denied even when admitted (`upstreamDenied`).

**Accepted trade-off:** while a localhost tab is open, a public page in the **same**
scope can reach local services through the loopback name. Different projects do not
share a scope.

### Login return to a localhost app

A plain-http top-level navigation to any loopback port is admitted when its scope
released a loopback top-level page less than 10 minutes earlier. The request must
carry `Sec-Fetch-Mode: navigate`, `Sec-Fetch-Dest: document` and no `Sec-Purpose`
(`navigationToLoopback`, called from `handlePlain`). The window is
`navigationReleaseWindow`, stamped by `ReleaseHost` when a loopback host leaves a
tab. The rule
registers nothing: each request is admitted on its own, so a cancelled navigation
opens nothing. It serves an OAuth or sign-in page that sends the tab back to the
localhost app. Any port qualifies, since a callback often lives on a different port
from the app page.

### Page-started commits

Chrome commits a URL even when the proxy refused its request, so the registration
of a commit depends on who started it:

- **Explicit navigation** (`setTopLevelHost`, from a user or agent Navigate) always
  registers its host under the tab's scope.
- **Page-started commit** (`commitTopLevelHost`, from `frameNavigated`: a redirect,
  a link, a history move) registers only when `commitAdmitted` says the scope
  already admits the host (an exact, private-literal or loopback registration that
  covers it), or when the host is a loopback name inside the return window above.
  A refused commit registers nothing, but still updates the tab's page host and
  cert policy. A public or LAN host the scope never admitted gets no registration.
- A commit the proxy does not admit still releases the tab's **previous**
  registration (`registerTopLevel`). That release is what starts the loopback
  return window for a login round trip.
- An abandoned, closed, crashed or destroyed tab releases its registration
  (`releaseTopLevelHost`, called from `abandonTarget`, `closeTarget`,
  `handleTargetCrashed` and `handleTargetDestroyed`), so it admits no later
  registration.

Not covered:

- `https://localhost` callbacks. They go through CONNECT (`handleConnect`),
  which never reaches this rule.
- A scope that never showed a localhost page, such as a sign-in link pasted into a
  public tab.
- A return more than 10 minutes after the localhost page left.

The rule checks the request and its scope, not which page started the navigation. So
for 10 minutes after a localhost page leaves a tab, a top-level navigation to any
loopback port from a public page in the same scope is admitted too. This follows
from reading the rule, which has no referrer or initiator check.

### Page-opened tabs

A tab a page opens itself (`window.open`, `target="_blank"`, middle-click) is a new
target in its opener's browser context. `maybeRegisterNewTab`
(`internal/browse/cdp/manager.go`) first waits on `attachMu`, so
an attach still in flight is not adopted twice. The popup then takes its egress scope
and proxy credentials from that context through `popupAuthFor`, before its first
navigation can register a host. A popup whose context has
no owner gets no scope and a log line. Scope adoption is not in release 0.9.66.

### Cross-site form posts

`isCrossSiteFormPost` (`internal/server/server.go`) refuses a cross-site
form submission to `/api/`. It matches a state-changing method (not GET, HEAD or
OPTIONS) with `Sec-Fetch-Mode: navigate` and `Sec-Fetch-Site: cross-site`, and
`corsMiddleware` calls it. It does not stop cross-site script POSTs:
a `fetch()` sends `Sec-Fetch-Mode: cors`, so this check does not match it.

## Verification status

- Verified by Go tests: the `browse`, `browsertabs` and server browser tests,
  including the remote browse-config tests in `internal/server/handler_remote_browse_test.go`
  and `TestRemoteCDPSocketKeepsSPAOriginThroughProxy`.
- Verified by web tests: the Browser vitest suite and the web typecheck, including
  the file-chooser upload tests in `ChromeViewport.test.tsx` (a remote tab's files go
  through its host).
- Page-started commit rule: `egress_commit_admission_test.go`
  (`TestPageCommitRegistersNoLANOrPrivateHost`, `TestExplicitNavigateRegistersRefusedHost`,
  `TestPrivateLiteralMoveStaysAdmitted`, `TestReleaseOfRefusedLoopbackCommitStartsNoWindow`,
  `TestAbandonAndCrashReleaseRegistration`) and `TestPopupRefusedCommitRegistersNoLoopback`.
- Verified by the gated real-Chrome test `TestEgressScopeChromeLoopbackFetch`, and
  by the gated real-Chromium tests `TestEgressRedirectChrome`
  (`internal/browse/cdp/egress_redirect_chrome_test.go`) and
  `TestEgressPopupScopeChrome` (`internal/browse/cdp/egress_popup_chrome_test.go`).
  They run against a fake login site, not the running app.
- `TestProxyBothSurfaces` (`internal/browse/cdp/egress_proxy_verification_test.go`)
  and `TestFillFormRefRealChrome` (`internal/browse/cdp/interact_integration_test.go`)
  fail on unchanged code.
- **Not verified in the running app.** Remote-tab upload has not been tried
  against a real remote machine.

## Related

- [Browser agent tool](browser-agent-tools.md) — the agent's tool and the egress rules it relies on.
- [Chrome-mode device emulation](browser-device-emulation.md) — device and network controls, present on every tab.
- [Shared HTR daemon](htr-shared-daemon.md) — how the htrcli extension is preloaded.
- [Chrome Mode Streams Over the Main Origin](browse-stream-via-main-origin.md) — the screencast transport, including the remote route.
