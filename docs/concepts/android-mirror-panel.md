---
type: Concept
title: Android mirror panel (web scrcpy mirror, audio, snapshot, recording)
description: How the web Mobile panel mirrors an Android phone through a scrcpy 5.2 server in ocode: socket order, audio failure as a status message, the 63-bit audio flag, snapshot and recording from a native-size canvas, trackpad vs touch pinch, and the one-viewer side pane.
resource: internal/mobile/session.go
tags: [mobile, android, web, scrcpy, mirror, audio]
timestamp: 2026-12-26T09:00:00Z
status: active
---

# Android mirror panel

The web Mobile panel shows a USB-attached Android phone's screen in the browser. ocode starts a scrcpy 5.2 server on the device through adb, relays its sockets over a WebSocket, and draws the video in the page. Verified by reading the code and its tests. Not yet run against a real phone or the desktop app.

## Pieces

- `internal/mobile`: adb argv (`BuildServerArgs`, `StartServer`), scrcpy wire framing (`protocol.go`), touch/key/scroll control (`control.go`), and the session (`session.go`).
- `internal/server/handler_mobile.go`: HTTP and WebSocket handlers. Routes are registered in `server.go` under `/api/mobile/...`: devices, sessions (start, stop, state) and `sessions/{id}/stream`.
- `web/src/components/Mobile/`: `MobilePanel.tsx` (full view), `MobileSidePane.tsx` (docked beside chat), decoders (`streamDecoder.ts`, `decode.ts`), `phoneAudio.ts`, `pointer.ts`, `mirrorRecorder.ts`, `nativeFrameCanvas.ts`.

## Server start

- The server is started with `video=true audio=true audio_codec=raw control=true video_codec=h264`.
- Device sockets connect in this order: video, audio, control.

## Audio

- Audio is best effort. If audio fails, the mirror keeps running. The client receives a JSON text frame `{"type":"audio_status","available":false,"message":...}` (built by `mobileAudioStatusMessage`).
- Audio WebSocket binary frames set bit 63 (`AudioFrameFlag`) in the 12-byte header. Video frames never set it.
- Audio payload is PCM s16le, 48 kHz, stereo. The browser plays it.
- scrcpy's default capture is expected to silence the phone speaker while mirroring. Not verified on a device.
- The per-subscriber audio queue drops the oldest packet when full. The channel is never closed.

## Snapshot and recording

- Snapshot and recording draw from an offscreen canvas at the phone's native resolution. They never read the visible canvas, so zoom and black bars do not appear in the output.
- Recording mixes phone audio and an optional microphone into one track. If the microphone is denied, the recording aborts.
- Files are saved through `web/src/lib/saveBlob.ts`.

## Zoom and input

- Trackpad pinch (ctrl+wheel; gesture events on WebKit) zooms the view only. It is never sent to the phone.
- Touch-screen pinch goes to the phone as touch input.

## Viewer rules

- `MobileSidePane` docks the mirror beside chat at desktop widths.
- The side pane and the full Mobile view are never mounted together. One viewer per device.
- Closing the socket ends the session.

## Out of scope

- There is no agent tool for the phone. The model cannot see or drive it.

## Not verified

- A real phone, the desktop app, and audio routing on device were not tested.
