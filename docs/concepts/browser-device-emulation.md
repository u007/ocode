---
type: Concept
title: Chrome-mode device emulation
description: Chrome-mode browser emulates mobile device presets and throttles network from address-bar controls; per-viewer state, letterbox fit, and a local-iframe Render in Chrome entry point.
resource: web/src/components/Browser/ChromeViewport.tsx
tags: [browser, chrome-mode, cdp, device-emulation, network-throttling]
timestamp: 2026-12-23T02:06:41Z
status: active
---

## What it is

The embedded browser's chrome mode — the CDP screencast canvas in `web/src/components/Browser/ChromeViewport.tsx` — can emulate mobile devices, Chrome DevTools style, and its address bar is responsive on phones. An active preset replaces the responsive layout: the emulated size owns the page layout while the physical panel just frames it.

## Device presets: one source of truth

The device preset list lives in exactly one place: `web/src/components/Browser/devicePresets.ts` (`DEVICE_PRESETS`, `findDevicePreset`, `devicePayload`). The Go side carries only the generic fields as `cdp.DeviceViewport` (`internal/browse/cdp/target.go`), so adding a preset is a TypeScript-only change.

## Wire protocol

One new client→server message, `{t: "device", device?: {...}}` (`clientMsg.Device` in `internal/browse/cdpsocket.go`, typed as `CdpClientMessage` in `web/src/components/Browser/cdpProtocol.ts`). An absent `device` means "clear back to responsive mode".

It is separate from `{t: "resize"}`, which still carries only the panel size: a panel drag or a `ResizeObserver` tick must never clear a preset.

## Target state and apply path

Target state (`internal/browse/cdp/target.go`): `device *DeviceViewport` plus `uaOverride string`. `applyViewportAt` is the single apply path:

* a preset replaces `vpW`/`vpH`/`vpDPR` and sets `Emulation.setDeviceMetricsOverride` (mobile, orientation, screen fields);
* zoom still multiplies on top: layout = preset / zoom, `deviceScaleFactor` = preset DPR × zoom, so `InputScale` (1 / zoom) stays correct;
* `SetZoom` and `restartScreencast` read the same numbers.

Touch and user agent follow the preset: `SetDevice` turns `Emulation.setTouchEmulationEnabled` on for a mobile preset and off when cleared, and sets/clears `Emulation.setUserAgentOverride`. `SetTouchEmulation` is shared with `Touch()` (which previously enabled touch lazily on first contact).

Failure semantics:

* A failed metrics call rolls the preset back to the previous one and returns the error.
* A failed touch or user-agent call keeps the new layout and preset and returns the error.
* `uaOverride` is committed only after `Emulation.setUserAgentOverride` succeeds, so the next `SetDevice` with the same preset retries that step instead of skipping it. A failed clear is retried by the next clear.

No-op re-send (`deviceAppliedLocked`): `SetDevice` sends no CDP call when the preset is already fully in force. That means the same preset by value, `uaOverride` equal to the user agent the preset wants (`""` for nil), and, for a mobile preset, `touchEmulated == dev.Mobile`. The SPA re-sends its device on every socket open, so an unchanged preset does not restart the screencast (same reason as the `SetZoom` guard). For nil the touch state is not checked, so a reconnect in responsive mode does not switch off touch emulation that a touch host enabled through `Touch()`.

## Real-Chrome behaviour (verified live)

* Chrome rejects a partial `userAgentMetadata` with `-32602 Invalid parameters`; only the full shape (`mobile`, `brands`, `fullVersion`, `platform`, `platformVersion`, `architecture`, `model`) updates `navigator.userAgentData.mobile`.
* `navigator.platform` comes from the top-level `platform` parameter, not `metadata.platform`.
* `Emulation.setUserAgentOverride` with `userAgent: ""` restores the browser default UA.

## SPA persistence

The preset id and orientation persist per surface in the browser store beside `zoom` (`deviceId`, `landscape`; `browserStore.setDevice`). They are per-viewer client state, not server tab state (`internal/browsertabs`) — the same rule as zoom and scroll offsets. The preset is re-sent on every socket open, cleared state included, because a CDP target outlives the socket and may hold another viewer's preset. An unknown or stale persisted id falls back to responsive mode.

## Letterbox fit and pointer mapping

`fitCanvas(pageW, pageH, panelW, panelH)` (exported from `ChromeViewport.tsx`) scales a preset page down to fit the panel — never up past 1 — and centres it. The canvas is positioned by the fit, and `canvasPos` converts panel CSS px → page CSS px by subtracting the canvas rect and dividing by the fit scale. Every pointer consumer (mouse, touch, long-press, context menu, element picker) goes through `canvasPos`, so the mapping exists once. The annotation screenshot crop and the DOM hover outline also multiply by the fit scale (the outline also adds the canvas offset).

In device mode the viewport does not send `{t: "resize"}`: the emulated size owns the layout. Responsive mode is unchanged.

## Responsive address bar

`web/src/components/Browser/AddressBar.tsx` collapses at `<= 767px` (`web/src/hooks/useIsMobile.ts`, the SPA's existing breakpoint) to back/forward + address input + one overflow Popover (the device controls when offered, Reload, Reset zoom, Fill saved login, Open externally, plus a status line). Desktop keeps the inline chrome.

## Device controls

The preset control lives in `web/src/components/Browser/AddressBar.tsx`, not on the canvas. Its props are `deviceId`, `landscape` and `onDeviceChange(id | null, landscape)`. `BrowserPanel.tsx` passes them only in chrome mode, the same gate as zoom; local mode gets no device controls.

* Desktop: an inline select (first option "Responsive") plus, while a preset is active, a size label, a rotate button and a clear button.
* Mobile (`<= 767px`): the same controls inside the overflow popover.

Testids: `cdp-device-select`, `cdp-device-size`, `cdp-device-rotate`, `cdp-device-close`.

Rule: never put always-visible controls over the canvas. The page's top-left corner is clickable page content, and an overlay there takes its clicks.

## Touch

Touch support pre-existed: `ChromeViewport` routes `pointerType: "touch"` to real `Input.dispatchTouchEvent` and replays touch-and-hold as a right-click. A mobile preset additionally enables touch emulation up front, so a desktop mouse user sees the page's touch behaviour.

With a mobile preset, a left-button mouse press also acts as touch (`actsAsTouch` in `ChromeViewport.tsx`). The wheel and right-click stay mouse events. A right or middle press goes out as a mouse press, so its move, up and cancel must finish as mouse too: for those events the choice is `!held.current`. Otherwise the release is dropped and the remote page keeps the button down.

## Verification

* Go unit tests: `TestCDP_DevicePresetForwardedAndCleared` (`internal/browse/cdpsocket_test.go`); in `internal/browse/cdp/target_agent_test.go`, `TestTargetDevicePresetSurvivesResizeAndZoom`, `TestTargetClearDeviceRestoresDesktop`, `TestTargetDeviceFailureKeepsPreviousPreset`, the re-send guards `TestTargetSetDeviceSamePresetIsNoOp`, `TestTargetSetDeviceNilOnFreshTargetIsNoOp` and `TestTargetSetDeviceNilKeepsTouchEmulation`, and the failed-user-agent retry tests `TestTargetClearDeviceUserAgentFailureRetries` and `TestTargetSetDeviceRetriesFailedUserAgentOnSamePreset`.
* Real-Chrome gated integration test (`internal/browse/cdp/device_integration_test.go`, `OCODE_CHROME_PATH`): viewport `393x852 @3x`, 5 touch points, iPhone UA, platform, `userAgentData.mobile` true, portrait orientation, resize keeping the preset, landscape swap, full restore on clear.
* Web: `AddressBar` device-control tests (desktop inline controls, mobile overflow menu, hidden in local mode), `ChromeViewport` right-click and left-click preset tests, and the existing `ChromeViewport` tests (fitCanvas, letterbox click mapping, clear/resume resize, stale id). The Browser directory suite and the `browserStore` tests pass, and `bun check .` is clean.
* Known gap: a mobile preset with an empty `UserAgent` whose touch-disable call fails on clear is not retried by a later nil clear, because a nil clear does not check touch emulation.
* Network throttling: Go `TestTargetSetNetworkConditions` (`internal/browse/cdp/target_agent_test.go`) and `TestCDP_NetworkPresetForwardedAndCleared` (`internal/browse/cdpsocket_test.go`) cover set, clear, no-op re-send and retry of `Network.emulateNetworkConditions`; web AddressBar network-control suite (desktop inline, mobile overflow popover, hidden in local mode) and a `ChromeViewport` send/clear test on `[status, networkId]`.
* Render in Chrome: `BrowserPanel` test offers "Render in Chrome" from the local iframe and sets `userMode` to `chrome`.

## Network throttling

Chrome mode can also throttle the page's network, mirroring the device preset: one TypeScript preset list, per-viewer state stored beside `deviceId`, and a CDP `Network.emulateNetworkConditions` apply path.

### Preset list

`web/src/components/Browser/networkPresets.ts` (new): `NetworkPreset {id, name, latency, downloadThroughput, uploadThroughput}`, `NETWORK_PRESETS` (Slow 3G: 400 ms, 50 KB/s download, 50 KB/s upload; Fast 3G: 150 ms, 200 KB/s download, ~94 KB/s upload (750,000/8 B/s); 4G: 20 ms, 500 KB/s download, 375 KB/s upload (3,000,000/8 B/s)), `findNetworkPreset(id)` and `networkPayload(p)`. These are ocode's own approximations of a slow connection, not a copy of any current DevTools preset (DevTools uses Fast 4G / Slow 4G / 3G with different numbers), so no DevTools parity is claimed.

### Store

Per-viewer client state in `web/src/lib/browserStore.ts`: `BrowserTabState.networkId: string | null` plus `browserActions.setNetwork(key, id)`, beside `deviceId`/`setDevice`. Same rule as the device preset: kept for the tab's lifetime in the SPA (not written to disk by `browserPersistence.ts`), re-sent on every socket open, stale id = no throttling.

### Address bar

`NetworkSelect` in `web/src/components/Browser/AddressBar.tsx` (testid `cdp-network-select`, aria-label "Network speed", first option `""` = "No throttling"), shown only when `onNetworkChange` is passed (chrome mode only), inline on desktop and inside the overflow popover under 768px.

### Wire protocol

`{t: "network", network?: {latency, downloadThroughput, uploadThroughput}}` added to `CdpClientMessage`/`NetworkConditions` in `web/src/components/Browser/cdpProtocol.ts`. An absent `network` clears throttling. `ChromeViewport.tsx` sends it in a `useEffect` on `[status, networkId]` on every socket open.

### Target state and apply path

`internal/browse/cdpsocket.go`: `clientMsg.Network` plus `case "network":`, dispatched like `device` (optional interface). `internal/browse/cdp/target.go`: `NetworkConditions` type, `Target.netThrottle` field (named to avoid the existing `network networkLog`), `Target.SetNetworkConditions(ctx, nc)` calls CDP `Network.emulateNetworkConditions` with `offline:false`; clearing sends latency 0 and throughput -1; an unchanged preset is a no-op; the preset is committed only after Chrome accepts the call, so a failed call retries.

### Known limit

Throttling covers the page CDP session only; auto-attached child sessions (cross-site iframes, workers) are not throttled. (Also tracked in TODO.md.)

## Entering Chrome mode: "Render in Chrome"

`web/src/components/Browser/BrowserPanel.tsx`: in local iframe mode (private-host URL, no explicit override) a banner (testid `local-mode-banner`) offers a "Render in Chrome" button that calls `actions.setUserMode(stateKey, "chrome")`. Before this there was no UI to enter chrome mode — only the existing "Exit Chrome mode" banner (`chrome-mode-banner`, `setUserMode(stateKey, null)`). Device emulation and network throttling exist only in chrome mode, which is why the entry point needed to exist.

The choice is sticky per tab (persisted with `user_mode` in the shared browser surface) until exited. Not shown in remote-workspace mode: there is no Chrome there.

### Security note

Chrome mode for a private host is still guarded by Chrome's egress proxy (`setTopLevelHost` / `dialTopLevel` in `internal/browse/cdp/target.go` and `internal/browse/cdp/egress.go`), which resolves, checks and pins addresses; the SPA only picks the renderer.

## Related

* [Browser agent tool](browser-agent-tools.md) — the single browser tool agents use to drive tabs, including the Chrome/CDP surface.
* [Embedded browser DOM inspector and annotations (local vs Chrome)](browser-dom-inspector-annotations.md) — element inspector, picker, hover highlight and annotations in both surfaces.
