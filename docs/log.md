# ocode knowledge bundle log

Durable changes to the bundle, newest first. This file is not a bundle doc
(it is skipped by the OKF scanner) and is maintained by hand.

## 2026-12-24

**DevConsole console prompt — review fixes landed** — medium code-review fixes to the human-facing script prompt (`docs/concepts/browser-dev-console-prompt.md`): evals are sent only while the CDP socket is open and never queued (closed socket → "Console is not connected — script not run"; unmounted viewport → "No browser page is connected — script not run"), `ConsoleEval` evaluates by reference with `replMode: true`/`returnByValue: false` on the main session with explicit `Runtime.awaitPromise` awaiting and `Runtime.releaseObject` handle release, object/array serialization through `Runtime.callFunctionOn` with cycle marking, truncation now appends `…`, and the 30s `consoleEvalTimeout` bounds the wait (a sync script keeps running; a never-settling promise is abandoned at the deadline). Tests updated; a gated real-Chrome test added.

**DevConsole console prompt** — documented the new human-facing script prompt in the embedded browser's DevConsole Console tab (`docs/concepts/browser-dev-console-prompt.md`): a multiline textarea (`onEvaluate`) fixed below the output, Enter/Ctrl+Enter to run, Shift+Enter newline, auto-grow to 6 rows, ArrowUp/Down history capped at 200 entries with draft restore, and the `eval` CDP message wired from `BrowserPanel` through `ChromeViewport` to `*cdp.Target.ConsoleEval`. Results share the existing console ring via ordinary `{t:"console"}` messages — no new server→client message type and no permission ask (a human types directly in the tab). Distinct from the agent `browser` tool's `eval` action and the human-only `cdp`/`command` escape hatches.

**Browser read and navigation corrections** — the browse-config read in `docs/concepts/browser-local-projects-render-in-chrome.md` is no longer described as giving up. A 503 (remote host still connecting) is retried without limit; after `REMOTE_STALL_AFTER_MS` a "still connecting" message shows once and clears on a successful read, and a 502 still shows an error. Also documented that the viewport reloads on `navSeq`, not `historyIndex`, which stops at `HISTORY_CAP`.

**Remote-tab upload routing** — corrected the "not verified" note in `docs/concepts/browser-local-projects-render-in-chrome.md`. A Chrome-mode file chooser on a remote-project tab uploads through the host (`uploadBrowseFiles`, `POST /api/remote/{host}/api/browse/upload`). Unit-tested in `ChromeViewport.test.tsx`; not tried against a real remote machine. Also documented that a failed browse-config read is retried by Reload or an address-bar navigation.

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
