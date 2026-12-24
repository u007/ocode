# Mobile screen mirroring — proposal

Status: draft for review. Worktree: `.worktrees/mobile-mirror` (branch `mobile-mirror`), branched from `d3fcaf9c`. Main has since landed `9a2ceef6` (every browser tab rendered in Chrome) and later commits — rebase before coding, and reuse that CDP socket / canvas input / backpressure code first.
Scope: Android first. iOS is a separate problem (see Risks).

## TL;DR

- **Use the scrcpy protocol** (`scrcpy-server` jar pushed to the phone, driven over `adb`), with a small **Go client** in ocode that proxies the H.264 stream to the web/desktop SPA and forwards input messages back.
- **USB and Wi-Fi both work** through `adb`: USB via `adb devices`; Wi-Fi via Android 11+ wireless-debugging pairing (`adb pair`, then `adb connect`) or legacy `adb tcpip 5555` after a USB connection. USB is the default; Wi-Fi is a lower-bitrate option.
- **Touch, swipe/drag, scroll, keys, text, clipboard and true multi-touch** are all supported by scrcpy's control protocol. Multi-touch is limited only by the viewer's input device: real touchscreens send true multi-finger gestures; desktop mouse/trackpad needs a pinch/tilt modifier or synthesized two-finger gesture.
- **Decode in the browser** with WebCodecs `VideoDecoder` (the SPA already ships Chromium/WebKit UIs). This avoids FFmpeg/cgo and reuses the existing web/desktop shell. Safari's video-only WebCodecs (16.4+) is enough; TinyH264 WASM is a fallback only if the minimum supported macOS WKWebView lacks it. WebCodecs needs a secure context (HTTPS or localhost).
- **Libraries:** no Go library is mature enough to adopt as-is. `screen-flow/scrcpy-go` (MIT, pure Go, scrcpy 3.3.1) and `Jlan45/GoScrcpy` (**no license**, do not ship) are references only — the Go libraries target scrcpy 3.3.x, so protocol framing comes from the pinned **v5.2** tag. `Genymobile/scrcpy` server jar (Apache-2.0) is the engine; Tango ADB (`@yume-chan/scrcpy`, TypeScript) is the most complete reference for the protocol and browser decoders.
- **Keep this human-initiated and separate from the agent/peer/companion surfaces.** A mirror session is effectively shell-level control of a phone (adb runs the server as the `shell` user). Phase 1 adds no agent tools. That is a product rule, not a security boundary: agent bash can still run `adb` or reach loopback. Mirror routes must reuse the `terminalAccessAllowed()` rule (configured auth or loopback *bind* — not a loopback client, since Tailscale and other proxies connect from loopback), reject `requestViaProxy(r)` when auth is off, and require a non-empty Origin from a fixed allowlist on the WS and pair/connect/start POSTs. Windows is out of scope for v1 (`terminalAccessAllowed()` is always false there); if Windows is wanted, extract a shared predicate with the same rule.

## Can it be done?

### Connection

| Transport | How | Trade-offs |
|---|---|---|
| USB cable | `adb devices -l` lists the device (`serial`); push server and run over `adb forward`/`adb reverse` | Lowest latency; needs USB debugging enabled once; works offline |
| Wi-Fi (Android 11+) | Developer options → Wireless debugging → Pair device with pairing code; `adb pair <ip>:<pair-port> <code>`, then `adb connect <ip>:<port>` | Ports are dynamic (change on restart); mDNS discovery via `adb mdns services`; needs same L2 network, no AP isolation |
| Wi-Fi (legacy) | Connect USB once, `adb tcpip 5555`, then `adb connect <ip>:5555` | Stays on 5555 until reboot; scrcpy's `--tcpip` automates this flow |

Wi-Fi adds latency and jitter; recommend lowering `max_size`, `max_fps` and video bitrate on Wi-Fi, keep USB as the default.

### Control

The scrcpy control socket is bidirectional and supports:

- touch down/move/up with **pointer IDs** (multi-finger), positions, screen size, pressure and buttons
- scroll (horizontal/vertical), key events, text input, keycode injection
- device messages back to the client (clipboard)
- panel/rotation/power/clipboard commands, and UHID (virtual HID, Android 12+) for hardware-like keyboard/mouse

The scrcpy server (`com.genymobile.scrcpy.Server`) runs under `app_process` with `shell` privileges and injects events through Android's hidden `InputManager.injectInputEvent`. Its `Controller` rewrites multi-pointer sequences into `ACTION_POINTER_DOWN` / `ACTION_POINTER_UP`, so Android apps see real pinch/zoom gestures. The official desktop client only maps mouse + Ctrl/Shift to a virtual second finger, but the protocol itself carries arbitrary pointer IDs.

### Existing libraries and frameworks

| Project | What it is | License / freshness | Verdict |
|---|---|---|---|
| `Genymobile/scrcpy` | Reference C client + Java server jar; latest **v5.2** (2026-12-22) | Apache-2.0; active | Use the **server jar** as the engine; take framing and option keys from the **v5.2 tag** (Go references target 3.3.x) |
| `screen-flow/scrcpy-go` | Pure Go client for scrcpy 3.3.1: touch (incl. multitouch), scroll, keys, text, clipboard, UHID, H.264 decode via FFmpeg | MIT; last push Aug 2025 | Go protocol reference only; version lags 5.2, and requires FFmpeg for native decode |
| `Jlan45/GoScrcpy` / `Jlan45/go-scrcpy` | Pure Go scrcpy 3.3.4 implementation with web UI + REST/WS, WebCodecs | **No license**; 5 stars | Reference only — do not vendor or copy |
| `Tango ADB` (`@yume-chan/scrcpy`) | TypeScript protocol implementation, ADB over WebUSB/TCP, WebCodecs + TinyH264 decoders | Active; docs cover v5.x options | Best reference for protocol framing, browser decode and tiny-h264 fallback; TypeScript, not adoptable in Go backend |
| `ws-scrcpy` | Older Node web client for scrcpy | Prototype | Historical reference |
| `pgaskin/go-adb` | Pure-Go ADB protocol library (MIT, active) | Experimental API | Not needed for v1; optional later to drop the external `adb` binary |
| `taigrr/adb`, `prata/goadb` forks | Shell out to / wrap the `adb` binary | MIT | No advantage over calling `adb` directly |

Other approaches considered:

- `adb exec-out screencap` polling or `screenrecord`: easy, but far too slow for interaction and `screenrecord` is capped (~3 minutes) with no control channel. Good only for an occasional agent screenshot fallback.
- A companion Android app (MediaProjection + AccessibilityService): avoids USB debugging, works over plain LAN/relay, but requires app installation, permissions and maintenance; AccessibilityService gestures are slower and less faithful than `InputManager`. Out of scope.
- Miracast/Cast/AirPlay: one-way video, black screens for DRM content, no touch injection. Not suitable.
- iOS: no `adb`; mirroring is QuickTime (USB, video only) or AirPlay; control needs a signed WebDriverAgent/Appium runner. Separate effort.

## Recommended design in ocode

```
Phone ──adb tunnel──► Go `internal/mobile` ──WebSocket──► web/desktop SPA
  scrcpy server (H.264 + control socket)   relay raw H.264 packets     WebCodecs canvas + Pointer Events
```

### Backend (Go)

New package `internal/mobile` (kept free of `internal/server` imports, like `internal/browse/cdp`):

- **`adb` wrapper**: locate `adb` on PATH, then `ANDROID_HOME` / default SDK path (Finder-launched apps have a minimal PATH), and show an install hint if missing. List devices (`adb devices -l`), pair/connect over Wi-Fi, push server jar, create/remove tunnels, start/stop the scrcpy server via `adb -s <serial> shell CLASSPATH=... app_process / ... Server <version> key=value...`. Use `exec.CommandContext` with deadlines; capture stdout/stderr; never inherit the terminal. Never run `adb kill-server` (Android Studio shares it); for legacy `adb tcpip 5555`, offer an `adb usb` revert so port 5555 is not left open.
- **scrcpy client**: pinned, in-repo protocol code against the **same pinned `scrcpy-server` version** (server rejects mismatched versions). For v1, **commit the pinned jar** (≈734 KB) with checksum, Apache-2.0 licence and notice so plain `go build ./...` keeps working; if it must be generated instead, gate it behind a build tag plus stub like `htr` (`htr_assets_embed.go` / `htr_assets_stub.go`). Framing and option keys come from the **v5.2 tag**, not the 3.3.x Go libraries. Reads the handshake, video codec metadata and packet stream; encodes the control messages we need (touch, scroll, key, text, clipboard, panel, rotate, screen power).
- **Session manager** (`MobileManager`): one session per serial; owns sockets, cleanup (send touch cancel/up when a viewer drops, close sockets, remove tunnel, kill shell), viewer fan-out (v1: one controller), quality presets (USB vs Wi-Fi). Independent mutex; never `h.mu`.
- **Hub routes** in `Server.registerRoutes()`: list devices, pair/connect, start/stop session, WS stream/control, and a WS binary channel for H.264 packets + JSON control frames. Default to the local server's machine (the phone is usually plugged into the laptop/desktop, not the remote project host); omit `?host=` remote sessions from v1 (Phase 3). Auth gate: reuse the `terminalAccessAllowed()` rule (configured auth or a loopback **bind**; Windows is out of scope v1, where it is always false); when auth is off, also reject `requestViaProxy(r)` — a loopback client alone is unsafe because `tailscale serve` and local proxies connect from loopback. Do **not** reuse `terminalSameOrigin` as-is: it accepts an empty Origin and only compares with Host, so DNS rebinding passes when auth is off. Require a non-empty Origin from a fixed allowlist (loopback hostnames `localhost`/`127.0.0.1`/`[::1]`, plus explicitly configured origins) — never derived from the request's `Host` header — on the WS **and** the pair/connect/start POSTs.
- **Process lifetime**: long-lived adb/shell commands run in goroutines via `crashguard.Go`; disconnect cleans up even on client drop; device unplug and adb daemon loss surface as explicit session errors.

### Frontend (web/desktop SPA)

- New panel/tab component (`web/src/components/Mobile/`): device picker, "Connect over Wi-Fi" dialog (IP:port + pairing code; USB list refresh), mirror canvas, toolbar (phase 1: Back, Home, Recents, rotate, quality, fullscreen; phase 2: Power, volume, clipboard).
- **Decoder**: `WebCodecs VideoDecoder` fed H.264 access units from the WS; render via canvas/`requestAnimationFrame`. Handle codec metadata, rotation/resolution changes (new decoder config), dropped frames, and cache SPS/PPS to re-init the decoder on reconnect. Safari 16.4+ video-only WebCodecs is enough; test the desktop WKWebView in the spike and drop TinyH264 unless the minimum macOS fails. WebCodecs requires HTTPS or localhost — plain-HTTP LAN serving cannot decode.
- **Input mapping**: Pointer Events with `touch-action: none` and pointer capture; map canvas CSS coordinates to **the current video frame size** (scrcpy expects positions in the frame dimensions sent with the event and ignores events whose size is stale; account for letterboxing, rotation, `devicePixelRatio`) — confirm against the v5.2 tag in the spike. Pointer ID → scrcpy pointer ID; pointer down/move/up → touch action transitions. Wheel/trackpad two-finger scroll → scroll message. Desktop pinch: Ctrl+drag or two-pointer synthesis. Basic text input (login screens are painful without it) and on-screen navigation buttons. Reuse the coordinate-mapping, input and backpressure patterns from the Chrome-rendered tab CDP/canvas code (`9a2ceef6`).
- **Latency control**: never drop arbitrary H.264 frames. If the viewer falls behind, skip to the next keyframe, request a video reset, and re-init from cached SPS/PPS. Quality selector and pause when the tab is hidden.
- **TUI/CLI**: out of scope for v1 (no video surface). If needed later: `ocode mobile` opens the web panel, or a native Gio + FFmpeg window.

### Security and permissions

- `adb` access is shell-level device control; connecting a phone is a human action. No agent tools in Phase 1. That is not a security boundary (agent bash can reach loopback or call `adb`). Reuse the `terminalAccessAllowed()` rule (configured auth, or a loopback **bind** — never a loopback client; local proxies such as `tailscale serve` connect from loopback); when auth is off, reject `requestViaProxy(r)`. Windows is out of scope v1 (the terminal predicate is always false there); extract a shared predicate if Windows is needed. If agent mobile automation is added later, every control action must pass the permission layer (or an auto-judge loop modeled on `browser_run`).
- **Origin**: `terminalSameOrigin` allows a missing Origin and only compares Origin with Host, so it is not enough here. Mirror WS and pair/connect/start POSTs require a non-empty Origin from a fixed allowlist (loopback hostnames + explicitly configured origins), never the request's `Host` header.
- Do **not** add mirroring to the mobile-companion API (that surface is deny-by-default, phone→ocode only), MCP/cloud relay, or peer socket ops. A new peer/MCP operation would expand what a remote party can do to a phone.
- No generic "adb shell" endpoint; only fixed scrcpy control messages. Do not persist or log frames; keep device list/state in memory (optional persisted last device only).
- Teardown/revert: viewer drop sends touch cancel/up; never `adb kill-server`; legacy `tcpip` leaves port 5555 open, so offer `adb usb`.
- Ship-blocking UX states to surface: adb `unauthorized` (accept the debugging prompt on the phone), missing `adb`, missing server/port, and OEM limits — some devices (notably Xiaomi) need an extra "USB debugging (Security settings)" toggle before input injection works; `FLAG_SECURE` apps show a black screen (video only, control still works).
- Reuse existing auth and the strict Origin check above. The remote-host tunnel is Phase 3, not v1. Wi-Fi debugging should stay on trusted LANs; Android's pairing key lives in the user's `~/.android/adbkey`.

## Phases

| Phase | Work | Estimate | Done when |
|---|---|---|---|
| 0. Spike | Risk-ordered: (1) play a recorded H.264 clip in the desktop WKWebView on the page's real origin; (2) v5.2 handshake + video over USB with a locally downloaded, checksum-verified jar; (3) tap and pinch; (4) Wi-Fi. No embedding, UI or pairing during the spike | 1–2 days | Numeric gates: USB latency <100 ms, Wi-Fi <200 ms, 10 minutes without decoder failure; two-finger pinch works in a maps/photo app |
| 1. MVP | **USB first**, then Wi-Fi pairing: device list, pair/connect, `MobilePanel`, touch/drag/scroll + multi-touch, basic text input, nav keys, rotation, quality presets, clean teardown, unauthorized/OEM states. Drop TinyH264 unless spike step 1 fails | 4–6 days (provisional; re-estimate after spike) | Real phone usable as a mirror; unit tests for protocol encoding + input mapping |
| 2. Polish | Clipboard sync, volume/power, multiple devices/tabs, keyboard shortcuts; also deferred until needed: mDNS discovery, audio (Opus), recording/screenshot, read-only second viewer, automatic reconnect | TBD | Feature parity with scrcpy desktop for common actions |
| 3. Optional | Remote-host sessions (phone on the remote host), agent tools with permission checks, native TUI window, iOS feasibility | TBD | — |

## Validation

- Go unit tests: control-message encoding (golden bytes), video packet parsing (synthetic frames), coordinate mapping, keyframe-skip/reset, session teardown (touch cancel, no `adb kill-server`), adb discovery paths, auth/Origin gate (proxied request rejected, empty/mismatched Origin rejected); fake `adb` script for lifecycle tests.
- Web tests: pointer-to-touch mapping in **video frame coordinates** (stale-size rejection, letterbox/rotation math), decoder config switching, SPS/PPS cache.
- Latency gates measured in the spike: USB <100 ms, Wi-Fi <200 ms, 10 minutes with no decoder failure.
- Manual smoke matrix on real Android devices: USB, Android 11+ wireless debugging (pair + connect), legacy tcpip + `adb usb` revert, rotation, pinch-to-zoom in a maps/photo app, scroll, text input on a login screen, `unauthorized` state, OEM input-toggle case, `FLAG_SECURE` app, disconnect/reconnect, multiple devices.
- Secure context check: localhost and HTTPS serve paths; a plain-HTTP LAN page must fail with a clear message rather than a dead canvas.
- Verify video-only WebCodecs in the desktop app's WKWebView on the minimum supported macOS during spike step 1.

## Risks and open questions

- **scrcpy version coupling**: client and server protocol must match exactly; pin both, commit the jar with checksum/licence/notice (or gate a generated jar behind a build tag + stub like `htr`), and take framing from the v5.2 tag (the Go references target 3.3.x). Expect periodic upgrades and recheck option keys during the spike.
- **WKWebView WebCodecs**: Safari 16.4+ exposes video-only WebCodecs, which is sufficient; full WebCodecs is Safari 26+. Test the desktop WKWebView in the spike; TinyH264 is a slow H.264-main/level-4 fallback and should be dropped unless the minimum macOS fails. Plain HTTP (non-localhost) cannot use WebCodecs.
- **H.264 integrity**: arbitrary frame drops corrupt the stream — skip to the next keyframe and reset the video; cache SPS/PPS for reconnects.
- **Auth exposure**: default `serve` has no auth. A loopback client is not proof of trust (`tailscale serve`/local proxies connect from loopback). Reuse the `terminalAccessAllowed()` rule (configured auth or loopback **bind**; Windows out of scope v1 where it is always false), reject `requestViaProxy(r)` when auth is off, and require a non-empty Origin from a fixed allowlist (loopback hostnames + explicitly configured origins — never the request's `Host` header) on WS and pair/connect/start POSTs — `terminalSameOrigin` allows an empty Origin and only compares with Host. "No agent tools" is not a boundary against agent bash.
- **Device variance**: OEM input permissions (Xiaomi), `FLAG_SECURE` black screens, `unauthorized` state, Wi-Fi dynamic ports/mDNS/router isolation and higher latency, legacy `tcpip` leaving 5555 open. Real-device variance makes the 4–6 day MVP estimate provisional.
- **Assumption check**: Android only, human-operated mirror panel, local host only in v1; remote hosts, iOS and unattended agent control are deferred.
