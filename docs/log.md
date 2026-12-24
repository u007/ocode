# ocode knowledge bundle log

Durable changes to the bundle, newest first. This file is not a bundle doc
(it is skipped by the OKF scanner) and is maintained by hand.

## 2026-12-24

**Browser read and navigation corrections** — the browse-config read in `docs/concepts/browser-local-projects-render-in-chrome.md` is no longer described as giving up. A 503 (remote host still connecting) is retried without limit; after `REMOTE_STALL_AFTER_MS` a "still connecting" message shows once and clears on a successful read, and a 502 still shows an error. Also documented that the viewport reloads on `navSeq`, not `historyIndex`, which stops at `HISTORY_CAP`.

**Remote-tab upload routing** — corrected the "not verified" note in `docs/concepts/browser-local-projects-render-in-chrome.md`. A Chrome-mode file chooser on a remote-project tab uploads through the host (`uploadBrowseFiles`, `POST /api/remote/{host}/api/browse/upload`). Unit-tested in `ChromeViewport.test.tsx`; not tried against a real remote machine. Also documented that a failed browse-config read is retried by Reload or an address-bar navigation.

**Velo initialization status** — `velowatch.Status.Initializing` (true while `starting` or before the running watcher's first `] snapshot ` line when no `.velo/LAST` or `.veloconf.conf` existed at launch) is exposed as `initializing` on `GET /api/velo/status`. The web/desktop chat StatusBar shows a `velo initializing` spinner while the active session's project watcher initializes, polling only then and re-reading on the `ocode:velo-changed` toggle event; VeloForm shows and polls the same phase. Documented that ocode never runs `velo init` because `velo watch --root` creates the store and takes the first snapshot itself.

Doc: `docs/concepts/velo-project-snapshots.md`.

**Compaction config change** — added `compact.max_input_tokens` (Go `CompactConfig.MaxInputTokens`, JSON `max_input_tokens`, default 400000; non-positive resolves to the default so the absolute ceiling only tightens the trigger when positive), changed `compact.token_threshold` default 0.85 → 0.80 (runtime fallback in `resolveCompactRuntime` too), and the auto-compaction trigger now fires at the smaller of `max_input_tokens` and `token_threshold × ModelWindow` (100k fallback when the window is unknown), implemented as `compactTriggerLimit` in `internal/agent/compact.go` and used by `shouldCompact`, `warnIfNearWindow`, and the COMPACT debug/trigger logs in `internal/agent/agent.go`. `max_summary_input_tokens` is unchanged (per-batch summary input budget) and summary output `max_tokens` stays registry-derived via `ModelMaxOutputTokens` with an 8192 fallback. Verified: `go build ./...` exit 0, `go vet` clean, targeted Compact tests in `internal/config`, `internal/agent`, `internal/server` pass, `bun check` clean, targeted web tests pass. Code anchors in `docs/concepts/compaction-config.md` re-derived by symbol against current source (`agent.go`/`compact.go` shifted).

Doc: `docs/concepts/compaction-config.md`.

## 2026-12-22

**HTR shared daemon: stable extension identity + profile manifest sync** (commit d15a21e9, HEAD)

- Pinned a fixed RSA-2048 public key (`embeddedExtensionKey`, `internal/browse/cdp/htr_assets.go:41`) into every embedded extension extract via `pinExtensionKey` (`htr_assets.go:51`), so Chrome derives one extension ID (`fmjeacjaeipecnodpgglipcacolphkag`) for all ocode versions instead of a random per-version key. Random keys broke native-messaging `connectNative` ("forbidden") whenever two versions shared one persistent Chrome profile.
- `syncProfileNativeHostManifest` (`internal/browse/cdp/profile.go:70`, called from `launch.go:268`) copies the system native-host manifest into the persistent profile at launch, so a stale profile-local copy can't shadow it.
- `refreshNativeHostManifest` (`internal/browse/cdp/htr.go:1533`) re-runs the manifest write on both adopt paths (`htr.go:1559`, `htr.go:1568`).
- Root `package.json` pins `pnpm@10.27.0` (corepack 12.18.0's pnpm is broken on Node 26); `pnpm-lock.yaml` regenerated.
- Verified: `go build ./...` exit 0, `go vet ./internal/browse/cdp/` clean, `go test ./internal/browse/cdp/` pass; extension ID re-derived from the pinned key matches Chrome's derivation (`TestEmbeddedExtensionKeyIsRealPKIX`).
- Limitation: managed tab registration into the daemon tab list was not observed live; badge matching is unit-tested.

Doc: `docs/concepts/htr-shared-daemon.md` — new section "Stable extension identity across ocode versions"; every `file.go:NNN` anchor on the page was re-derived by symbol against the committed tree (there were none previously pointing at the changed files).
