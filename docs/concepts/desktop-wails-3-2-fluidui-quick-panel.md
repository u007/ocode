---
type: Concept
title: Desktop Wails v3.2 upgrade and the FluidUI Quick Panel pilot
description: Desktop moved from Wails v3.1.0 to v3.2.0 (launched once as a separate bundle, Quick Panel actions unverified) and adopts FluidUI window by window, starting with a tray Quick Panel for local sessions.
resource: cmd/ocode-desktop/quickpanel.go; cmd/ocode-desktop/quickpanel_client.go; cmd/ocode-desktop/main.go; go.mod
tags: [desktop, wails, fluidui, quick-panel]
timestamp: 2026-12-26T12:47:10Z
status: active
---

# Desktop Wails v3.2 upgrade and the FluidUI Quick Panel pilot

## Status

Decided 2026-12-26 on branch `wails-fluid`, uncommitted. The desktop app has been launched once on this change, as a separate bundle `bin/ocode2.app` beside the installed app (own single-instance id via `go build -overlay`, not committed). The user reported that it works. They did not say which Quick Panel actions they tried, so Allow once, Deny, sending a message and quitting are not verified. Verified so far: the build and unit tests, and a Windows cross-compile. Linux has not been built. The bare macOS binary grew by about 24 MB (58 MB to 82 MB, as recorded in `TODO.md`). Nothing on this page is a runtime claim.

## Decision

- `go.mod` moves `github.com/wailsapp/wails/v3` from v3.1.0 to v3.2.0.
- FluidUI (Wails' experimental GPU-drawn toolkit, with no webview) is adopted one window at a time, never inside the main webview UI. Chat, files and the terminal stay in the web UI, because the browser and remote hosts need them.

## Quick Panel pilot

- **Entry:** the tray menu item "Quick Panel" (`cmd/ocode-desktop/main.go`). The window is created on that click, after `app.Run`, and is not attached to the tray icon. The code's design note says it is never created before `app.Run`.
- **Lifecycle:** a second click focuses the open panel (`openQuickPanel`). Closing the panel closes only that window; the main window's close handler is not reused.
- **Data:** a plain HTTP client of the already running local server (`quickpanel_client.go`). It sends the launch token as a Bearer header to the desktop handle's plain-HTTP address. Endpoints:
  - `GET /api/pulse`, paged by cursor, polled every 2 s for the session list.
  - `GET /api/sessions/{id}/state`, for pending asks.
  - `POST /api/permissions/resolve`, for Allow once and Deny.
  - `POST /api/sessions/{id}/message` with `async: true`, to send text to the selected session.
- **Scope:** local sessions only. Remote hosts are not shown.

## Approval rules

Allow once and Deny appear only when all of these hold (`quickPermissionDetail`, `quickAskAllow`):

- the session has exactly one pending permission, and the list is complete;
- the ask's scope is `tool` or `bash_prefix`;
- the ask is not an elevation, password, sub-agent, untrusted-content, browser box start, browser escape hatch or login-state ask.

The detail is the full tool arguments. For bash, the `command` comes first, verbatim.

**Wrapped-line cost bound.** `quickDetailCost` counts one row per logical line plus one row per 18 columns, where a non-ASCII rune counts as 2 columns and a tab as 8. A detail costing more than `quickDetailCostLimit` (7) gets no buttons. The bound exists because FluidUI's `ApprovalRequest` caps its detail at 160 px (`approvalDetailHeight`) and scrolls the rest. An Allow button must never sit under text the user cannot see.

Every other row gets only "Open in ocode", which opens the session in the main app. That covers questions, long or special permission asks, and sessions with several pending asks.

## Layout

FluidUI gives every row in a list the same height: the height of the tallest row shown (`pkg/fluidui/list.go` in the Wails v3.2.0 module). A row with an approval card makes every row that tall.

## WAILS_EXP_FLUIDUI

`WAILS_EXP_FLUIDUI` is read in two places in the Wails v3.2.0 module:

- The `wails3` CLI (`internal/features/fluidui.go`) uses it to decide whether FluidUI templates, Constructor and the MCP tools are offered. This is build-time tooling only.
- At runtime, `hosted.NewWindow` in `pkg/fluidui/window/run.go` returns `ErrDisabled` when `features.FluidUIDisabled()` is true, that is, when the variable is `0` or `false`. `pkg/fluidui/view/window.go` has the same gate. Those are the only runtime checks.

So with `WAILS_EXP_FLUIDUI=0` in the desktop process, a Quick Panel window cannot be created. The tray item stays visible. When it is clicked, `NewFluidUIWindow` passes the error to `gpuWindowFailed`, and Wails keeps the error. `openQuickPanel`'s `GetByName` check then fails and it logs "window did not open". With the variable unset, this gate does not stop the window. This is from reading the source. The `WAILS_EXP_FLUIDUI=0` path has not been run.

## Launch finding: bundled cwd (2026-12-26)

The first bundled launch started with the process working directory inside the bundle (`X.app/Contents/Resources`). That is not a project, and the desktop would have walked it. `IsUnsafeDesktopRoot` (`internal/desktop/boot.go`) now rejects any path inside an `*.app/Contents` directory, so the app falls back to the most recently used saved project. The log shows the fallback: "unsafe cwd ... using fallback workDir" (`cmd/ocode-desktop/main.go`), then "using last project ... (cwd was unsafe)" (`ResolveFallbackWorkDir`).

The cause is not confirmed. A likely candidate is FluidUI's graphics dependency changing the working directory, but that has not been investigated.

## Webview certificate pin (checked in source only)

Wails v3.2.0 does not implement `webView:didReceiveAuthenticationChallenge:completionHandler:` on macOS. A grep of the module's `pkg` and `internal` trees finds the method name nowhere. The only challenge handling is WebView2's basic-auth event on Windows. So the `class_addMethod` certificate pin in `cmd/ocode-desktop/localcert_darwin.m` (the trap is described in `gotchas/desktop-webview-http2.md`) should still be needed at v3.2.0. This was checked in source. It has not been checked at runtime.

## Not yet verified

The app has been launched once on v3.2, and the user reported that it works. Not verified: each Quick Panel action (Allow once, Deny, sending a message, open, close, reopen), the quit paths, the pinned-certificate boot path beyond that one launch, the `WAILS_EXP_FLUIDUI=0` path, and a Linux build. `TODO.md` still lists the launch and Quick Panel checks as open.
