# Mobile screen mirroring — proposal

Status: draft for review. Worktree: `.worktrees/mobile-mirror` (branch `mobile-mirror`).
Scope: Android first. iOS is a separate problem (see Risks).

## TL;DR

- **Use the scrcpy protocol** (`scrcpy-server` jar pushed to the phone, driven over `adb`), with a small **Go client** in ocode that proxies the H.264 stream to the web/desktop SPA and forwards input messages back.
- **USB and Wi-Fi both work** through `adb`: USB via `adb devices`; Wi-Fi via Android 11+ wireless-debugging pairing (`adb pair`, then `adb connect`) or legacy `adb tcpip 5555` after a USB connection. USB is the default; Wi-Fi is a lower-bitrate option.
- **Touch, swipe/drag, scroll, keys, text, clipboard and true multi-touch** are all supported by scrcpy's control protocol. Multi-touch is limited only by the viewer's input device: real touchscreens send true multi-finger gestures; desktop mouse/trackpad needs a pinch/tilt modifier or synthesized two-finger gesture.
- **Decode in the browser** with WebCodecs `VideoDecoder` (the SPA already ships Chromium/WebKit UIs). This avoids FFmpeg/cgo and reuses the existing web/desktop shell. TinyH264 WASM is the fallback if WKWebView lacks WebCodecs.
- **Libraries:** no Go library is mature enough to adopt as-is. `screen-flow/scrcpy-go` (MIT, pure Go, scrcpy 3.3.1) is a useful reference; `Jlan45/GoScrcpy` has **no license**, so do not ship it. `Genymobile/scrcpy` server jar (Apache-2.0) is the engine; Tango ADB (`@yume-chan/scrcpy`, TypeScript) is the most complete reference for the protocol and browser decoders.
- **Keep this human-initiated and separate from the agent/peer/companion surfaces.** A mirror session is effectively shell-level control of a phone (adb runs the server as the `shell` user). Phase 1 adds no agent tools.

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
| `Genymobile/scrcpy` | Reference C client + Java server jar; latest **v5.2** (2026-12-22) | Apache-2.0; active | Use the **server jar** as the engine; mirror protocol semantics from its developer docs |
| `screen-flow/scrcpy-go` | Pure Go client for scrcpy 3.3.1: touch (incl. multitouch), scroll, keys, text, clipboard, UHID, H.264 decode via FFmpeg | MIT; last push Aug 2025 | Good Go protocol reference; version lags 5.2, and requires FFmpeg for native decode |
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

- **`adb` wrapper**: list devices (`adb devices -l`), pair/connect over Wi-Fi, push server jar, create/remove tunnels, start/stop the scrcpy server via `adb -s <serial> shell CLASSPATH=... app_process / ... Server <version> key=value...`. Use `exec.CommandContext` with deadlines; capture stdout/stderr; never inherit the terminal.
- **scrcpy client**: pinned, in-repo protocol code against the **same pinned `scrcpy-server` version** (embed the jar; server rejects mismatched versions). Reads the handshake, video codec metadata and packet stream; encodes the control messages we need (touch, scroll, key, text, clipboard, panel, rotate, screen power).
- **Session manager** (`MobileManager`): one session per serial; owns sockets, cleanup (close sockets, remove tunnel, kill shell), viewer fan-out (v1: one controller, later optional read-only viewers), quality presets (USB vs Wi-Fi), reconnect/backoff. Independent mutex; never `h.mu`.
- **Hub routes** in `Server.registerRoutes()` behind `authMiddleware` and the existing `?host=` remote-workspace handling: list devices, pair/connect, start/stop session, WS stream/control, and a WS binary channel for H.264 packets + JSON control frames. Devices belong to the **host** that owns `adb`, not to a project directory.
- **Process lifetime**: long-lived adb/shell commands run in goroutines via `crashguard.Go`; disconnect cleans up even on client drop; device unplug and adb daemon loss surface as explicit session errors.

### Frontend (web/desktop SPA)

- New panel/tab component (`web/src/components/Mobile/`): device picker, "Connect over Wi-Fi" dialog (IP:port + pairing code; USB list refresh), mirror canvas, toolbar (Back, Home, Recents, Power, volume, rotate, clipboard, quality, fullscreen).
- **Decoder**: `WebCodecs VideoDecoder` fed H.264 access units from the WS; render via canvas/`requestAnimationFrame`. Handle codec metadata, rotation/resolution changes (new decoder config), dropped frames. Fallback: TinyH264 WASM decoder package (software) when `VideoDecoder` is unavailable — verify on the actual desktop WKWebView.
- **Input mapping**: Pointer Events with `touch-action: none` and pointer capture; map canvas CSS coordinates to device pixels (account for letterboxing, rotation, `devicePixelRatio`); pointer ID → scrcpy pointer ID; pointer down/move/up → touch action transitions. Wheel/trackpad two-finger scroll → scroll message. Desktop pinch: Ctrl+drag or two-pointer synthesis. Optional keyboard capture mode for text/keys; on-screen quick buttons for navigation.
- **Latency control**: small frame queue/drop-to-latest behavior, quality selector, pause when tab hidden.
- **TUI/CLI**: out of scope for v1 (no video surface). If needed later: `ocode mobile` opens the web panel, or a native Gio + FFmpeg window.

### Security and permissions

- `adb` access is shell-level device control; connecting a phone is a human action. No agent tools in Phase 1. If agent mobile automation is added later, every control action must pass the permission layer (or an auto-judge loop modeled on `browser_run`).
- Do **not** add mirroring to the mobile-companion API (that surface is deny-by-default, phone→ocode only), MCP/cloud relay, or peer socket ops. A new peer/MCP operation would expand what a remote party can do to a phone.
- No generic "adb shell" endpoint; only fixed scrcpy control messages. Do not persist or log frames; keep device list/state in memory (optional persisted last device only).
- Reuse existing auth, Origin checks on WS, and remote-host tunnel. Wi-Fi debugging should stay on trusted LANs; note that Android's pairing key lives in the user's `~/.android/adbkey`.

## Phases

| Phase | Work | Estimate | Done when |
|---|---|---|---|
| 0. Spike | Real device over USB + Wi-Fi: push/start pinned server, read video in Go, relay WS, decode in SPA canvas, send tap/scroll | 1–2 days | Mirror + tap + scroll visible end-to-end; WKWebView decode verified |
| 1. MVP | Device list, USB + Wi-Fi pair/connect, `MobilePanel`, touch/drag/scroll + multi-touch, nav keys, rotation, quality presets, clean teardown, reconnect errors | 4–6 days | Real phone usable as a mirror; unit tests for protocol encoding + input mapping |
| 2. Polish | Keyboard/text, clipboard sync, optional audio (Opus decode), volume/power, multiple devices/tabs, read-only second viewer, screenshot/record if wanted | 3–4 days | Feature parity with scrcpy desktop for common actions |
| 3. Optional | Remote-host sessions (host owns adb), agent tools with permission checks, native TUI window, iOS feasibility | TBD | — |

## Validation

- Go unit tests: control-message encoding (golden bytes), video packet parsing (synthetic frames), coordinate mapping, session cleanup; fake `adb` script for lifecycle tests.
- Web tests: pointer-to-touch mapping, letterbox/rotation math, decoder config switching.
- Manual smoke matrix on real Android devices: USB, Android 11+ wireless debugging (pair + connect), legacy tcpip, rotation, pinch-to-zoom in a maps/photo app, scroll, text input, disconnect/reconnect, multiple devices.
- Verify WebCodecs availability in the desktop app's WKWebView on the target macOS minimum before locking the fallback plan.

## Risks and open questions

- **scrcpy version coupling**: client and server protocol must match exactly; pin both, and expect periodic upgrades (v5.2 is current). Protocol framing docs and option keys must be rechecked at the pinned version during the spike.
- **WKWebView WebCodecs**: Safari 16.4+ exposes only video WebCodecs; full WebCodecs is Safari 26+. macOS WKWebView availability depends on the OS version; TinyH264 fallback is slower and H.264-main/level-4 only.
- **Wi-Fi variance**: port changes, mDNS/router isolation, higher latency; provide manual IP:port entry and lower quality presets.
- **Assumption check**: Android only, human-operated mirror panel; iOS and unattended agent control are explicitly deferred.
- **Server jar distribution**: decide whether to embed the pinned jar (≈734 KB, Apache-2.0, include notice) or download with checksum on first use; embedding matches the project's "no hidden network step" preference.
