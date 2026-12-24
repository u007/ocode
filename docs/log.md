# ocode knowledge bundle log

Durable changes to the bundle, newest first. This file is not a bundle doc
(it is skipped by the OKF scanner) and is maintained by hand.

## 2026-12-24

**Velo initialization status** — `velowatch.Status.Initializing` (true while `starting` or before the running watcher's first `] snapshot ` line when no `.velo/LAST` or `.veloconf.conf` existed at launch) is exposed as `initializing` on `GET /api/velo/status`. The web/desktop chat StatusBar shows a `velo initializing` spinner while the active session's project watcher initializes, polling only then and re-reading on the `ocode:velo-changed` toggle event; VeloForm shows and polls the same phase. Documented that ocode never runs `velo init` because `velo watch --root` creates the store and takes the first snapshot itself.

Doc: `docs/concepts/velo-project-snapshots.md`.

## 2026-12-22

**HTR shared daemon: stable extension identity + profile manifest sync** (commit d15a21e9, HEAD)

- Pinned a fixed RSA-2048 public key (`embeddedExtensionKey`, `internal/browse/cdp/htr_assets.go:41`) into every embedded extension extract via `pinExtensionKey` (`htr_assets.go:51`), so Chrome derives one extension ID (`fmjeacjaeipecnodpgglipcacolphkag`) for all ocode versions instead of a random per-version key. Random keys broke native-messaging `connectNative` ("forbidden") whenever two versions shared one persistent Chrome profile.
- `syncProfileNativeHostManifest` (`internal/browse/cdp/profile.go:70`, called from `launch.go:268`) copies the system native-host manifest into the persistent profile at launch, so a stale profile-local copy can't shadow it.
- `refreshNativeHostManifest` (`internal/browse/cdp/htr.go:1533`) re-runs the manifest write on both adopt paths (`htr.go:1559`, `htr.go:1568`).
- Root `package.json` pins `pnpm@10.27.0` (corepack 12.18.0's pnpm is broken on Node 26); `pnpm-lock.yaml` regenerated.
- Verified: `go build ./...` exit 0, `go vet ./internal/browse/cdp/` clean, `go test ./internal/browse/cdp/` pass; extension ID re-derived from the pinned key matches Chrome's derivation (`TestEmbeddedExtensionKeyIsRealPKIX`).
- Limitation: managed tab registration into the daemon tab list was not observed live; badge matching is unit-tested.

Doc: `docs/concepts/htr-shared-daemon.md` — new section "Stable extension identity across ocode versions"; every `file.go:NNN` anchor on the page was re-derived by symbol against the committed tree (there were none previously pointing at the changed files).
