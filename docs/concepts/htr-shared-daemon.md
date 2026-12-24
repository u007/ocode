---
type: Concept
title: Shared HTR daemon (htrcli serve)
description: 'Why one shared htrcli daemon serves both ocode and the user''s extension: coordinates from ~/.htrcli/config.json, browser.htr_shared/htr_token (precedence over htrcli''s config), AdoptOnly, the StartedByPID stop rule, Settings endpoints at the resolved port, lifecycle limits, stale ssh -R relay reaping, plus a pinned extension key (one Chrome ID per ocode version), a profile native-host manifest sync at launch, and post-handshake Extensions.loadUnpacked(enableInIncognito=true) registration so tabs register in CDP-created contexts.'
tags:
  - browser
  - htr
  - htrcli
  - daemon
  - extension
  - native-host
  - settings
  - lifecycle
timestamp: 2026-12-24T12:00:00Z
---
## Why this exists

ocode used to run a **private** `htrcli serve` on port 3846 with its own socket, a random per-launch bearer token, and a namespaced native-messaging host (`com.ocode.htrcontrol`). The user's own HTR NControl extension talks to a *different* daemon — port 3845, `com.htrcontrol.host`, `~/.htrcli/daemon.sock`. The two could never meet: different port, different bearer, different native host. Whenever ocode was running, the user's extension showed "not connected".

The fix is not to make the two daemons talk to each other; it is to stop having two. One `htrcli serve` now serves both ocode's embedded browser and the user's personal extension, and ocode learns that daemon's coordinates from htrcli's own config instead of inventing its own identity.

## The shared daemon — htrcli's coordinates, not ours

`cdp.ResolveSharedDaemon` (`internal/browse/cdp/htr_shared.go`) maps config to the one daemon ocode will ensure. In shared mode every coordinate comes from `~/.htrcli/config.json`, read as **JSON only** (`loadHTRcliConfig`):

- **port** — from the `server` URL, but only when `loopbackEndpoint` proves it is a loopback URL with an explicit port; a loopback URL without a port, or an unusable default, keeps `DefaultHTRCLIPort` (3845, htrcli's own default).
- **token** — `browser.htr_token` if set (source `ocode-config`), else the `token` in htrcli's config (source `htrcli-config`), else none at all. The precedence is deliberate: ocode spawns the shared daemon with `HTR_MANAGED_ID` set to that very token, so the credential our probes present must be the one we handed the daemon (see Config keys).
- **binary** — from `htrcli_path`.
- **socket** — `sharedSocketPath`: `~/.htrcli/daemon.sock` on Unix, a loopback endpoint on Windows.

JSON-only is deliberate: viper accepts TOML/YAML configs that this resolver refuses to guess at, so a non-JSON config lands in AdoptOnly with a notice rather than a half-read identity.

**ocode never passes `HTR_BEARER_TOKEN`.** `sharedServeEnv` (as opposed to `privateServeEnv`, which is private-mode-only) omits it entirely: htrcli resolves its own token from its own config, so there is exactly one source of truth for the credential the daemon actually validates against. Passing one would create a second source that can silently disagree — every authenticated probe would 401 and ocode would believe it may spawn a daemon that then never looks healthy.

`resolveManagedHTROptions` (`internal/server/htr.go`) performs this resolution for every caller (browse server, Settings API, TUI) and copies `Shared.Socket`/`Shared.Port` into the options so no caller re-derives them into ocode's private namespace. The Settings status/stop/list endpoints reach that same resolution directly through `Handler.resolveHTRShared()` (`internal/server/handler_config.go`) — see below.

## Config keys

Both live in the `BrowserConfig` block (`internal/config/ocodeconfig.go`):

- **`browser.htr_shared`** (bool, default **`true`**) — selects the shared daemon. `false` is the rollback: the old private ocode-managed 3846 daemon, byte-for-byte unchanged, and htrcli's config is deliberately *never* consulted in that mode (a leftover config must not move the private port or supply a token). On the wire it is a `*bool` (`BrowserConfigOverride`) precisely so an explicit `false` is distinguishable from an absent key — otherwise the rollback would be unreachable once the default became `true`.
- **`browser.htr_token`** (string) — the token override, with **precedence over htrcli's config**: `browser.htr_token` if set, ELSE the token in htrcli's config — the spec's own row ("token | `browser.htr_token` if set, else `token` in htrcli's config"), not a fallback for the tokenless case. It is deliberate: ocode spawns the shared daemon with `HTR_MANAGED_ID` set to that very token, so the value that must match the daemon ocode starts is this one. It overrides the token *value*, not the presence of the config file — a missing config still forces AdoptOnly, which is why no notice ever offers `htr_token` as the fix for a missing file. (The resolver's comment and `skills/ocode-web/SKILL.md` both used to claim the tokenless-only reading; both are corrected.) Known hazard, unfixed: a **stale** `browser.htr_token` against an adopted user-run daemon makes every authenticated probe 401, and a later ensure can find the port busy and unable to authenticate — clearing the key is the fix, and it is undiscoverable from the symptom (recorded in `TODO.md`).

Both keys are **config-file-only**: `config.SaveOcodeHTRConfig` has no parameter for them, so the Settings UI (`BrowserForm`) renders them as read-only provenance rather than inputs — the form says where they are set instead of pretending to save them. Editing `ocodeconfig.json` (and reloading) is the supported path; `browser.htr_shared: false` is the documented one-line rollback.

## Resolution: the four states

`cdp.EnsureHTRServe` resolves in a fixed order (the comment calls them "the four states, in resolution order"):

1. **Own-alive** — the marker's identity answers the strict health probe ⇒ adopt what this process already started.
2. **Foreign-alive** — a daemon on the port answers with the shared token but carries no ocode marker ⇒ adopt it, and **write no owner marker**, because that marker is what authorises a stop and this daemon is the user's. This check deliberately precedes the supervisor guard: a caller without a supervisor (TUI bridge, Settings API) must still attach to a daemon the user is already running.
3. **Adopt-only refusal** — see below. It comes after state 2 on purpose: adopt-only means *never spawn*, not *never adopt*. The foreign probe was once gated on `!AdoptOnly`, which made a user-run daemon unadoptable in exactly the mode that exists to adopt one (fixed 2026-10-04, `TestAdoptOnlyStillAdoptsForeignDaemon`).
4. **Spawn** — a supervisor-owned child under `withHTRStartLock`, with both probes re-checked inside the lock so two ocode processes (or the user) racing in can't double-spawn; a daemon that appears in the gap is adopted without ever being reported as started by ocode.

## AdoptOnly — probe, never spawn

When the htrcli config is **missing, unreadable, unparseable (non-JSON), tokenless, or points at a non-loopback/unparseable `server` URL**, `ResolveSharedDaemon` sets `AdoptOnly: true`. From then on ocode probes the configured coordinates and reuses a healthy daemon, but **never spawns one** — and it says exactly why, with a notice naming the config path (e.g. "No htrcli config at ~/.htrcli/config.json. Start `htrcli serve` yourself; ocode stays adopt-only until that file exists").

Why the hard refusal rather than a best-effort spawn: ocode never passes a bearer, so a daemon spawned with no readable config comes up with no token and every authenticated probe 401s forever — ocode would spawn, then never see it become healthy. Failing loudly with the file to fix beats a spawn loop that never converges. AdoptOnly also suppresses `ensureSharedSocketDir`: ocode has no business creating directories in the user's home for a daemon it will not launch.

In the Settings UI, AdoptOnly shows up as `adopt_only` + `notice` on `htrStatusResponse` (`internal/server/handler_config.go`) so the UI can explain why Start cannot succeed instead of offering a button that never works.

## Settings lifecycle endpoints address the resolved daemon, not `browser.htr_port`

`HandleGetHTRStatus`, `HandleStopHTR` and `HandleListHTRTabs` previously read the configured `bcfg.HTRPort`, while `startManagedHTR` starts the daemon through `resolveManagedHTROptions`, which overwrites the port with the resolved one (3845 by default in shared mode). Each endpoint therefore asked the wrong port about a daemon answering on the right one: Settings reported **Stopped** against a healthy shared daemon, "List tabs" always errored, and Stop returned `stopped: true` while the daemon kept running.

All three now go through `Handler.resolveHTRShared()` and address `shared.Port` / `shared.Socket` (`internal/server/handler_config.go`): `htrStatusFor` probes them, `stopManagedHTR` stops that daemon and reports from the same descriptor so the stop and the reported state cannot disagree, and `HandleListHTRTabs` queries that port. Both the status probe and the tabs query also take `shared.Token` (2026-10-04): an **adopted** daemon has no owner marker, so a marker-only `cdp.HTRDaemonStatus`/`cdp.ListHTRTabs` reported a daemon ocode was using as Stopped and refused to list its tabs. With no healthy marker daemon, status falls back to the foreign probe (`running: true`, `managed: false`) and tabs authenticates with the shared token. In private mode the token is empty, so a standalone daemon is still never reported or queried. In private mode `ResolveSharedDaemon` echoes the legacy values verbatim, so that path is unchanged — and `TestHTRSettingsEndpointsKeepConfiguredPortInPrivateMode` pins exactly that, because it is the half that would break silently if the resolver ever stopped echoing.

## The stop rule — the part users will notice

`shouldStopSharedDaemon` (`internal/browse/cdp/htr.go`) gates every termination. All conditions must hold:

1. the owner marker names a daemon;
2. **this process spawned it** — `StartedByPID`, never `OwnerPID`: adopting rewrites `OwnerPID` and must not buy stop rights — **or the recorded spawner is no longer running**, in which case its stop rights pass to whichever ocode process asks. A live spawner's daemon is never stopped by anyone else; an unknown spawner (`0`, a pre-`StartedByPID` marker) is never inherited from;
3. the daemon is still alive (a dead marker is cleanup, not a stop decision);
4. the daemon is still attributable to ocode (marker executable + start token match, or the bearer-protected health probe answers). Inherited rights demand the executable + start token match: in shared mode the probe also answers for a daemon the user started with the same token;
5. no *other* ocode instance still holds a live lease (`activeHTRLeases`).

A `(false, nil)` answer is a **refusal, not a failure**: `StopHTRServe` reports the daemon as still running and touches nothing, leaving the marker in place so the next run sees "not mine" rather than "no daemon". Daemons from another *running* ocode server or desktop instance, and an external `htrcli serve` (adopting it writes no marker), are all left alone.

**The consequence, plainly: if ocode started the daemon, closing ocode drops your browser extension's connection.** That is intended, not a bug — the daemon ocode spawned dies with the last ocode process that spawned it, and the extension's "not connected" is the honest state. If you want the extension to outlive ocode, run `htrcli serve` yourself: ocode will adopt that daemon and never stop it.

**Orphans:** the daemon outlives its spawner when ocode is SIGKILLed, or when the spawner exits while another instance still holds a lease (TUI spawns, desktop adopts, TUI exits). Stop rights then pass on: the next ocode process to release the last lease reaps it, and its Settings Stop button works (`started_by_ocode` is the same verdict). A recycled spawner pid reads as "still running" and only delays this — the failure direction is a refusal, never a wrong kill.

## Lifecycle limits (documented, not hidden)

- **A plain TUI session never starts the daemon.** Only the desktop app (`StartBrowse` at boot) and explicit settings/portmap start actions do. A TUI on an SSH host used to spawn a daemon on the remote host that squatted loopback :3845, so the desktop's `ssh -R 3845` reverse forward failed with "remote port forwarding failed". `/rc` still reaches `StartBrowse` and is the only TUI-side path.
- **Readiness never stalls boot.** Two halves: `confirmSharedSpawnAlive` is a short *blocking* check that only catches an exec that produced a process dying on the spot (its failure path costs one reap, not the whole window); `verifySharedDaemonAsync` then confirms `/api/health` in the *background* and, on timeout, logs once and publishes a notice ("browsing continues without the HTR extension"). A slow start is not a failed start — the verifier never kills the daemon; the stop rule owns termination.
- **Death mid-session is loud, terminal, and unrecovered.** `watchHTRExit` is the single death detector: it marks the supervisor record, retracts the owner marker, clears the UI's cached health, and logs `not restarting it`. There is deliberately **no auto-restart and no fallback to a private per-session daemon** — a silent fallback would recreate the two-daemon split this feature exists to end and hide the disconnect the user must notice. Recovery is the next *explicit* ensure: the next ocode start, or the Settings start button.
- **Death resets the verification dedupe.** `noteHTRVerifyOutcome` dedupes on `(port, ready)` and knows nothing about which process answered, so after a daemon died a REPLACEMENT daemon failing verification on the same port was silently swallowed as a repeat of its predecessor's. `resetHTRVerifyOutcome` now runs from the death path. Bounded by construction: there is no auto-restart, so one reset buys one extra report per ensure, and an ensure is a user action.
- **A marker written for a pid that died mid-startup is retracted.** `watchHTRExitNotify` does a SECOND marker sweep AFTER the death signal — the original sweep runs before it, so a boot path mid-ensure could write a marker for a dead pid in the gap between them — and `EnsureHTRServe` re-checks `<-died` after `htrWriteOwner` and fails instead of returning `Running: true`. Honest gap: **neither half has a regression test.** The post-signal sweep survives mutation because a test cannot land inside the window between the two sweeps (`TestDaemonDeathRetractsAMarkerWrittenForIt` writes its marker before the watcher starts, so the pre-signal sweep already removes it), and `sharedSpawnConfirmBudget` is a `const` so the boot-path check cannot be scheduled. The death path being the authoritative cleanup is the intended design; the gap is recorded in `TODO.md`.

## Reaping a stale `ssh -R` relay on the remote host

The remote listener for `ssh -R <port>:127.0.0.1:<port>` is owned by sshd's privilege-separated monitor, which runs as **root**. A non-root `ss -ltnp` / `lsof` therefore shows no pid for it: `remote.FindPortHolder` answered "no visible listener", `htrHost.holder` stayed nil, and the Ports panel's existing "Kill holder" button never rendered. The user saw only `remote port forwarding failed for listen port N`. A client that vanishes without sending a FIN (laptop sleep, network partition) leaves the forward bound forever when the host sets no `ClientAliveInterval`.

### Detection (`internal/remote/staleforward.go`)

The listening socket still carries its logind cgroup, so `ss -ltnpe` attributes it to `session-N.scope` without root. `FindStaleReverseForward` (`internal/remote/staleforward.go:54`) refuses with `ErrNoStaleForward` unless every step is proven:

1. the listener is attributable to a session, and both address families agree (`parseListenerSession`, `internal/remote/staleforward.go:144`);
2. that session runs **nothing but sshd** — a shell there means it is in use (`sessionSSHPIDs`, `internal/remote/staleforward.go:208`);
3. the session's `RemoteHost` peer has an established `:22` connection with `Send-Q > 0` on a retransmit timer (`timer:(on,…)`) **and** no healthy connection from that peer (`checkPeerDead`, `internal/remote/staleforward.go:274`). A reconnect makes the peer alive and the reap refuses; a healthy `ssh -N` forward is a legitimate mapping, not a stale one.

`ReapStaleReverseForward` (`internal/remote/staleforward.go:101`) sends `kill -TERM` to the session's **non-root** sshd process only (the `[priv]` monitor and uid 0 are never signalled), then polls `ss -ltn` until the port frees. SIGTERM only, never `-9`. The guard and the signal are a single remote command — `for p in …; do case "$(cat /proc/$p/cgroup)" in *session-N.scope*) kill -TERM "$p";; esac; done` — so a pid recycled since enumeration belongs to another session and is skipped, a missing or unreadable cgroup matches nothing and fails closed, and with no `-9` path there is no term-then-kill grace window to reopen the recycle race.

### Wiring (`internal/server/htr_reverse.go`)

In `openHTRReverse` (`internal/server/htr_reverse.go:264`), when the open fails with `remote.PortBusyError` and `recordHTRHolder` found no holder, the handler reaps once (`reapStaleHTRForward`, `internal/server/htr_reverse.go:314`, under `htrStaleReapTimeout` = 60 s, `internal/server/htr_reverse.go:248`; the reap makes ~4 sequential ssh checks plus up to 10 port polls, so 10 s timed out on a high-latency link). Every refusal is logged as `htr: no stale forward reaped` with its reason, since the refusal is the only evidence of why the port stays held and retries the open **exactly once** (`internal/server/htr_reverse.go:284-290`); a second busy answer is reported unchanged. The visible-holder path is unchanged. On the list path this runs inside `remote.RunAsync` (`internal/server/handler_portmaps.go:318-320`), so the ports list is never blocked; `POST /api/portmaps/htr/start` (the panel's Start button) runs it inline.

### Prevent it on the host (documented setup step)

The reap is the recovery, not the cure. Put

```
ClientAliveInterval 30
ClientAliveCountMax 3
```

in `/etc/ssh/sshd_config.d/`, then `sshd -t` and reload sshd. A vanished client's forward then disappears within ~90 s, and the htr auto-start re-maps on its next list poll.

### Two traps

- `loginctl show-session N -p Remote` is a **boolean** (`Remote=yes`); the peer IP is `-p RemoteHost`.
- `ss -t` omits LISTEN sockets — use `ss -ltn` / `ss -ltnpe`.

### Evidence and tests

Verified live on `james@217.216.72.49` (2026-11-23): port 3845 was bound by `session-63.scope`, which held only `sshd: james [priv]` (uid 0) and `sshd: james` (uid 1001) with no shell; its peer `161.142.139.239` had one established `:22` connection with Send-Q 460 and `timer:(on,1min37sec,10)`, and did not answer ICMP. `kill -TERM` on the non-root session pid freed the port immediately; a fresh `ssh -R` then came up and the relay answered. The cgroup→session attribution reproduced on two clean throwaway forwards.

`internal/remote/staleforward_test.go` (18 tests) drives the refusals and the reap from live-captured `ss`/`loginctl` fixtures, and pins that a non-numeric cgroup session id is refused before it is interpolated into a shell command (`TestSessionFromCgroupRejectsShellSyntax`), and that the emitted kill command carries the `/proc/$p/cgroup` guard, names the session, never includes the root monitor pid, and contains no `-9` (`TestStaleForwardKillCommandGuardsTheSession`); `internal/server/htr_stale_reap_test.go` (4 tests) pins the wiring: retry after a reap, no reap when the holder is visible, retry exactly once, and no retry when the port is not provably stale. Three branches are mutation-verified (live-peer refusal, shell-in-session refusal, retry wiring). `go build ./...` passes and both suites are green. `go vet ./internal/remote` reports one pre-existing `bufio.Scanner.Err` warning at `internal/remote/connect.go:445`, unrelated to this path.

## Never touches `com.htrcontrol.host`

ocode keeps its own `com.ocode.htrcontrol` native host (default `HTRNativeHostName`), so the user's personal extension's manifest is never rewritten. The invariant is guarded at three layers:

- config rejects `com.htrcontrol.host` outright — `validHTRNativeHostName` demands a `com.ocode.` prefix, pinned by `TestBrowserConfigRejectsStandaloneNativeHostName` (`internal/config/ocodeconfig_htr_test.go`);
- `ensureNativeHostManifest` refuses to register under that name — `TestNativeHostManifestDoesNotTouchStandaloneHost` (`internal/browse/cdp/htr_test.go`) also proves an existing standalone `com.htrcontrol.host.json` manifest is left untouched;
- the spawned daemon's env never carries it — `sharedServeEnv` test coverage (`htr_shared_lifecycle_test.go`) plus `TestEmbeddedExtensionNativeHostNameIsNamespaced`, which proves ocode's *own* embedded extension gets its `connectNative` name rewritten away from `com.htrcontrol.host` rather than shipping it.

## Stable extension identity across ocode versions

An unpacked extension's ID is derived by Chrome from its manifest `key`, so each extract used to mint a **random key per ocode version** and got a different ID. The native-host manifest's `allowed_origins` is written from that ID, so when two ocode versions shared one persistent Chrome profile, the manifest written for one version forbade the other's extension: `connectNative` returned "forbidden" and the relay died.

The fix pins one constant key:

- `pinExtensionKey` (`internal/browse/cdp/htr_assets.go:51`) writes `embeddedExtensionKey` (`internal/browse/cdp/htr_assets.go:41`) — a fixed RSA-2048 public key, SPKI DER base64, **public half only**, no private key anywhere — into every embedded extract's manifest, overwriting any random or upstream key. One key = one ID: `fmjeacjaeipecnodpgglipcacolphkag` at time of writing, derived the Chrome way (SHA-256 of the SPKI DER, first 16 bytes, each nibble mapped to `'a' + nibble`) and asserted by `TestEmbeddedExtensionKeyIsRealPKIX` (`internal/browse/cdp/htr_test.go:387`), which also pins that two extracts pinned the same way agree — that agreement is the cross-version stability the fix exists for.

The one-time ID change on upgrade is healed on the same launch:

- `ensureNativeHostManifest` (`internal/browse/cdp/native_host.go:125`) recomputes `allowed_origins` from the pinned manifest.
- `syncProfileNativeHostManifest` (`internal/browse/cdp/profile.go:70`, called from `internal/browse/cdp/launch.go:309`) copies the system manifest's exact bytes into the persistent profile's NativeMessagingHosts folder at launch, so a stale profile-local copy can never shadow the refreshed system manifest.
- `refreshNativeHostManifest` (`internal/browse/cdp/htr.go:1534`) re-runs `ensureNativeHostManifest` on both adopt paths — own-alive (`internal/browse/cdp/htr.go:1560`) and foreign-alive (`internal/browse/cdp/htr.go:1569`) — so an adopted daemon's manifest can't go stale either.

### Extension registration: loaded post-handshake, not preloaded

A pinned key gives every ocode version one Chrome ID, but it matters only if the extension actually **registers** with the shared htrcli daemon — and that is where the old mechanism broke. Every ocode tab lives in a CDP-created off-the-record browser context (`AttachPartition` / `browserContextForPartition`, `internal/browse/cdp/attach.go`). An extension preloaded with `--load-extension` installs its service worker, but its content scripts never run in those created contexts, so ocode's tabs never registered with the daemon (proven live 2026-12-23: flag-ON registered in both the default and created contexts, flag-OFF only in the default).

`chromeArgsFor` (`internal/browse/cdp/launch.go:114`) therefore no longer passes `--load-extension` — and no longer adds `--disable-extensions` when an extension dir is present — adding `--enable-unsafe-extension-debugging` instead, which is what the loader needs. `launchChromeWithOptions` calls `loadHTRExtension` (`internal/browse/cdp/launch.go:197`) right after the pipe/version handshake, before any `Target.createBrowserContext`: `Extensions.loadUnpacked` with the **absolute** extension path and `enableInIncognito: true`, so the content scripts run in every created context and the tabs register with the daemon.

- **Load failure degrades, except on a dead pipe.** `loadHTRExtension` runs under a 10s timeout. Any other error is logged ("launching without HTR automation") and the launch continues without HTR, like a missing manifest; only `ErrConnClosed` or a cancelled parent context fails the launch (`internal/browse/cdp/launch.go:457`).
- **ID mismatch is logged, not fatal.** A loaded ID differing from the one derived from the pinned manifest key is logged ("relay will be refused" — the native-host manifest would reject this extension's relay). It is not treated as fatal here.

**Security note:** `--enable-unsafe-extension-debugging` widens the loopback surface: a bare DevTools-port client can also call `Extensions.loadUnpacked` (a bad path gets a path-error reply). That is the trade-off for registration in created contexts.

**Limits (record honestly, do not overclaim):**
- The registration pill is not yet visible in the real UI — it needs a restarted server and browser.
- Attach mode (`NewAttachManager`, no launch) is not covered: an attached browser never runs `loadHTRExtension`.
- The extension-traffic proxy path versus per-context egress proxy is unverified.
- Cross-project tab visibility — one daemon sees and controls every context — is an open accept-or-scope decision tracked in `TODO.md`.

**Browser and surface.** The extension runs only in a Chromium-type browser. Branded Google Chrome restricts unpacked loads, so the preload is unavailable there; launch discovery prefers Chromium, Canary, Edge and Brave (`internal/browse/cdp/launch.go` lines 51-55, `HTRBrowserCompatibilityNotice` at line 181). Since 2026-12-24 every local-project tab renders in Chrome, so this extension reaches those tabs. The reverse-proxy iframe, used for remote-project tabs only, cannot run it. See [browser-local-projects-render-in-chrome.md](browser-local-projects-render-in-chrome.md).

**Limitation (do not overclaim):** badge matching itself is unit-tested; managed tab registration into the daemon's tab list is covered live by `TestLaunchLoadsHTRExtensionIntoCreatedContexts` (`internal/browse/cdp/launch_loadunpacked_gated_test.go`, gated on `OCODE_CHROME_PATH` + `OCODE_HTR_TEST_EXTDIR`): a created-context tab navigates and appears in the daemon tab list with origin "ocode", twice against one persistent profile — both launches passed (2026-12-23).

## The tab-strip and panel connection indicator

The web SPA surfaces the shared htrcli daemon connection in the browser UI:

- **Tab pills** (`UnifiedTabBar`) and the **mobile/tablet tab dropdown** show a green dot plus the daemon tab id (e.g. `#42`) next to the title when the daemon is running and the tab's URL matches a daemon tab. Users without HTR see no badge and no reserved space.
- **Embedded BrowserPanel** shows a "Connected to htrcli — tab <id> (<browser>)" banner row under the address bar.

**Matching rule.** `useHtrConnection` (`web/src/hooks/useHtrConnection.ts`) polls `GET /api/config/ocode/htr` (status) and, only while running, `GET /api/config/ocode/htr/tabs` every 5s; polls pause while `document.hidden`; failures log once at debug and de-escalate to disconnected; identical snapshots do not re-render (field-wise compare). One poll serves the whole tab bar — the connection is shared via props to the pills, never polled per pill — and one poll serves each `BrowserPanel`. Remote projects poll their own host's daemon: the API calls accept an optional host for remoteApiBase routing.

`matchHtrTab` matches an embedded tab to a daemon tab by **exact URL**: a unique exact match wins; among duplicates the daemon's active tab wins.

**Shortcut limitation.** There is no backend correlation between embedded browser surfaces (`tab:<spa-id>` state keys) and daemon tab ids, so the URL is a heuristic identity: the same page open in the user's own browser can false-match, and a proxied iframe URL never matches (the badge stays dark). The documented upgrade path is for the server to stamp the daemon tab id onto the `NavEvent` (CDP target id → daemon id) instead of matching here.

## Tests

- `internal/browse/cdp/htr_shared_test.go` — resolution: AdoptOnly reasons, notices, JSON-only, loopback port, token sources.
- `internal/browse/cdp/htr_shared_stop_test.go` — the stop rule, including `TestStopHTRServeLeavesAdoptedDaemonRunning`, `TestStopRuleUsesStartedByPIDNotOwnerPID`, `TestFinalLeaseReleaseDoesNotKillAnAdoptedDaemon`, `TestFinalLeaseReleaseReapsDaemonWhoseSpawnerExited`, `TestInheritedStopRightsRefusals`.
- `internal/browse/cdp/htr_shared_lifecycle_test.go` — adoption without spawn/marker, AdoptOnly-never-spawns, shared env.
- `internal/browse/cdp/htr_shared_readiness_test.go` — readiness halves, no auto-restart, no private fallback on death.
- `internal/browse/cdp/launch_ext_test.go` — `chromeArgsFor` args: `--enable-unsafe-extension-debugging` present, `--load-extension`/`--disable-extensions` absent; `TestLoadHTRExtension_SendsAbsolutePathWithIncognito` and `TestLoadHTRExtension_ErrorPropagates` over the fake peer.
- `internal/browse/cdp/launch_loadunpacked_gated_test.go` — gated real-Chrome test (`OCODE_CHROME_PATH` + `OCODE_HTR_TEST_EXTDIR`): two launches against one persistent profile with `remoteDebugging=true`, a created-context tab navigates, daemon registration with origin "ocode" asserted; both launches PASS (2026-12-23).
- `internal/config/ocodeconfig_htr_test.go` — defaults (`HTRShared` true, `HTRToken` empty), `TestBrowserConfigHTRSharedExplicitFalseBeatsDefault`, native-host rejection.
- `internal/server/htr_shared_daemon_test.go`, `internal/server/handler_htr_shared_test.go` — server-side ensure and the Settings status body (`daemon_pid`, `adopt_only`, `notice`, `started_by_ocode`).
- `internal/server/handler_config_htr_port_test.go` — the Settings lifecycle endpoints address the RESOLVED descriptor: `TestHTRSettingsEndpointsTargetResolvedPortInSharedMode`, `TestHTRSettingsEndpointsKeepConfiguredPortInPrivateMode` (private mode echoes `browser.htr_port` verbatim), `TestHTRSettingsEndpointsFollowHtrcliConfiguredPort`, `TestHTRStatusReportsResolvedPort`.
- `internal/remote/staleforward_test.go` — stale reverse-forward detection and refusals over live-captured `ss`/`loginctl` fixtures, plus the `kill -TERM`/poll path.
- `internal/server/htr_stale_reap_test.go` — `openHTRReverse` reaps an invisible stale holder and retries exactly once; no reap for a visible holder; no retry when the port is not provably stale.
- `internal/browse/cdp/htr_verify_outcome_test.go` — death resets the verification dedupe and retracts markers: `TestVerifyOutcomeIsReportedAgainAfterTheDaemonDies`, `TestVerifyOutcomeResetClearsTheRememberedPort`, `TestDaemonDeathResetsTheVerificationOutcome`, `TestDaemonDeathRetractsAMarkerWrittenForIt`, `TestDaemonDeathLeavesAnotherDaemonsMarkerAlone`.
- `web/src/components/Settings/BrowserForm.htrShared.test.tsx` — read-only config-file-only rendering.

## References

- Resolver: `cdp.ResolveSharedDaemon`, `SharedDaemon`, `HTRSharedInput`, `loadHTRcliConfig`, `loopbackEndpoint`, `sharedSocketPath` (`internal/browse/cdp/htr_shared.go`)
- Lifecycle: `EnsureHTRServe`, `adoptHTRServe`, `shouldStopSharedDaemon`, `StopHTRServe`, `htrWriteOwner`, `watchHTRExit`, `watchHTRExitNotify`, `noteHTRVerifyOutcome`, `resetHTRVerifyOutcome`, `verifySharedDaemonAsync`, `confirmSharedSpawnAlive`, `sharedServeEnv` (`internal/browse/cdp/htr.go`)
- Launch/registration: `chromeArgsFor` (`internal/browse/cdp/launch.go:114`), `loadHTRExtension` (`internal/browse/cdp/launch.go:197`); post-handshake load call, `ErrConnClosed`/cancelled-parent failure (`internal/browse/cdp/launch.go:457`)
- Server wiring: `resolveManagedHTROptions`, `EnsureSharedHTRDaemon`, `ensureSharedSocketDir` (`internal/server/htr.go`); `resolveHTRShared`, `htrStatusFor`, `stopManagedHTR`, `HandleListHTRTabs`, `htrStatusResponse` (`internal/server/handler_config.go`)
- Stale remote relay: `FindStaleReverseForward`, `ReapStaleReverseForward`, `ErrNoStaleForward`, `parseListenerSession`, `sessionSSHPIDs`, `checkPeerDead` (`internal/remote/staleforward.go`); `openHTRReverse`, `reapStaleHTRForward`, `recordHTRHolder`, `htrStaleReapTimeout` (`internal/server/htr_reverse.go`)
- Config: `BrowserConfig`, `BrowserConfigOverride` (`htr_shared` `*bool`), `SaveOcodeHTRConfig` (`internal/config/ocodeconfig.go`)
- Settings UI: `web/src/components/Settings/BrowserForm.tsx`