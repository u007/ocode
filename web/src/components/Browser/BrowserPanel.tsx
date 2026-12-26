import { useCallback, useEffect, useRef, useState } from "react";
import { getBrowseBase, getBrowseHTRNotice, bypassBrowseTLS, normalizeBrowseURL } from "../../api/client";
import { useBrowserStore, useBrowserActions, isPrivateHost, type StateKey } from "../../lib/browserStore";
import { recordURLVisit, clearURLHistory, removeURLHistoryEntry, useURLHistory } from "../../lib/browserHistory";
import { projectTerminalsKey } from "../Terminal/terminalPersistence";
import { AddressBar } from "./AddressBar";
import { RemoteVersionBanner } from "../Chat/RemoteVersionBanner";
import { DevConsole } from "./DevConsole";
import { REMOTE_STALL_AFTER_MS } from "../../hooks/useRemoteHostStatus";
import { htrBadgeHost, matchHtrTab, useHtrConnection } from "../../hooks/useHtrConnection";
import { ChromeViewport, type VaultFillSender } from "./ChromeViewport";
import { openExternalURL } from "../../lib/externalLinks";
import { ScopedDialog, ScopedDialogContent } from "../ui/scoped-dialog";
import { CredentialPicker, type PickedCredential } from "./CredentialPicker";
import { SaveLoginBanner, type PendingLogin } from "./SaveLoginBanner";
import { vaultPageOf } from "./vaultPage";
import type { CapturedCredential } from "./useCdpSocket";

/** How often a remote host still connecting is asked again. Matches the server's
 *  `Retry-After: 2` on the connecting 503. */
const CONNECT_RETRY_MS = 2000;

// Frontend parity of Go's isLoopbackHost — handles [::1]:port via URL.hostname
function isLoopbackHost(hostname: string): boolean {
  const lower = hostname.toLowerCase().replace(/\.$/, "").trim();
  if (lower === "localhost" || lower.endsWith(".localhost")) return true;
  if (lower === "127.0.0.1" || lower === "::1") return true;
  if (/^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(lower)) return true;
  return false;
}

/** Whether a failed browse-config read means "the remote host is still connecting".
 *  getBrowseBase (client.ts) throws a plain Error carrying the HTTP status, not a
 *  structured error. The server answers 503 only while a remote connect runs (never
 *  for a failed connect, which is 502), so the exact message is the signal. */
function isConnectingError(e: unknown): boolean {
  return e instanceof Error && e.message === "browse config: 503";
}

/** `host` is the project host the tab belongs to ("" = this machine). Every tab
 *  renders in Chrome (CDP) through ChromeViewport, remote projects included: the
 *  page is served by the host's Chrome and streamed over the main origin.
 *  `null` means the owning project is not known (its host could not be resolved):
 *  the panel then loads nothing, because treating an unknown project as local would
 *  fetch a remote project's `localhost` page from this machine. */
export function BrowserPanel({ stateKey, mode, active = true, host, projectPath }: { stateKey: StateKey; mode: "side" | "full"; active?: boolean; host: string | null; projectPath?: string }) {
  const s = useBrowserStore(stateKey);
  const actions = useBrowserActions();
  // The owning project's shared URL history key. Empty (no project) disables
  // the address bar's history and the visit recording below.
  const projectKey = projectPath ? projectTerminalsKey(projectPath, host ?? "") : "";
  const urlHistory = useURLHistory(projectKey);
  const rootRef = useRef<HTMLDivElement | null>(null);
  // The browse origin read for one host. Tagged with the host it was read for,
  // so a host switch can never pair the new host with the old origin: `base`
  // below is null until the config for the CURRENT host has loaded. ChromeViewport
  // mounts only once `base` is set.
  const [loaded, setLoaded] = useState<{ host: string; base: string } | null>(null);
  const base = loaded !== null && loaded.host === host ? loaded.base : null;
  // Bumped by Reload and address-bar navigation while no origin is loaded, so a
  // failed read starts again (the read effect depends on it). Never bumped once
  // `base` is set: a loaded origin is not re-read.
  const [readAttempt, setReadAttempt] = useState(0);
  // True while the still-connecting message this panel set is on screen. Cleared
  // wherever another path replaces the error, so the read never clears one it did not set.
  const stallShownRef = useRef(false);
  const [bypassing, setBypassing] = useState(false);
  const [dismissedLoopbackWarning, setDismissedLoopbackWarning] = useState(false);
  const [htrNotice, setHtrNotice] = useState("");
  // htrcli connection badge: reads the shared per-key snapshot (one poll
  // across the tab bar and every panel). htrBadgeHost keeps `null` (unknown
  // project) as no-poll and maps a remote project to this machine's daemon.
  // Silent while disconnected — see useHtrConnection.
  const htrConnection = useHtrConnection(htrBadgeHost(host));
  const htrTab = htrConnection.connected ? matchHtrTab(s?.url ?? "", htrConnection.tabs) : null;

  // Browse origin read, per host. A remote host that is still connecting answers
  // 503 (see isConnectingError) and is retried every CONNECT_RETRY_MS for as long as
  // it answers 503: the server ends the wait itself with a success or a 502. Once
  // REMOTE_STALL_AFTER_MS has passed since the first attempt (the bound the host
  // status uses), a "still connecting" error is shown once and polling goes on; the
  // read that succeeds clears it, but only while stallShownRef says this read set
  // it: any other error (a navigation, a 502) replaces it and clears the ref. The
  // cleanup marks the read stale, cancels the pending retry and clears that error,
  // so a host switch or unmount never installs another host's origin.
  useEffect(() => {
    if (host === null) {
      actions.setError(stateKey, "This tab's project is not in the project list, so its host is unknown; the page was not loaded.");
      return;
    }
    let stale = false;
    let retryTimer: ReturnType<typeof setTimeout> | null = null;
    const startedAt = Date.now();
    const attempt = () => {
      getBrowseBase(host).then((nextBase) => {
        if (stale) return;
        if (stallShownRef.current) {
          stallShownRef.current = false;
          actions.setError(stateKey, null);
        }
        setLoaded({ host, base: nextBase });
        setHtrNotice(getBrowseHTRNotice(host));
      }).catch((e) => {
        if (stale) return;
        if (isConnectingError(e)) {
          // Never gives up on a 503: the server ends the wait itself with a success or a 502.
          if (!stallShownRef.current && Date.now() - startedAt >= REMOTE_STALL_AFTER_MS) {
            stallShownRef.current = true;
            actions.setError(stateKey, `Remote host ${host} is still connecting.`);
          }
          retryTimer = setTimeout(attempt, CONNECT_RETRY_MS);
          return;
        }
        stallShownRef.current = false;
        console.error("browse: base fetch failed for host", host || "local", e);
        actions.setError(stateKey, `Browse origin unavailable: ${e instanceof Error ? e.message : String(e)}`);
      });
    };
    attempt();
    return () => {
      stale = true;
      if (retryTimer !== null) clearTimeout(retryTimer);
      // A superseded read takes its own still-connecting message with it.
      if (stallShownRef.current) {
        stallShownRef.current = false;
        actions.setError(stateKey, null);
      }
    };
  }, [actions, host, stateKey, readAttempt]);

  // Login autofill. Both pieces of state are React state, never the persisted
  // browser store. The password vault is this machine only (host ""): a remote host's
  // browser must never be sent a password from here. The picker records the page
  // URL it was opened for and its origin; the banner records the URL the login was
  // submitted from. Only http(s) pages have a login to match or save.
  const vaultOnThisMachine = host === "";
  const [picker, setPicker] = useState<{ url: string; origin: string } | null>(null);
  const [pendingLogin, setPendingLogin] = useState<PendingLogin | null>(null);
  const currentURL = s?.url ?? "";
  // A picker's reveal resolves after the render that created its click handler, so
  // the fill reads these refs (the URL and the open picker as rendered now), never
  // the values its closure captured.
  const currentURLRef = useRef(currentURL);
  currentURLRef.current = currentURL;
  const pickerRef = useRef(picker);
  pickerRef.current = picker;
  // Fills the chrome viewport's page. ChromeViewport registers its sender while mounted.
  const chromeVaultFillRef = useRef<VaultFillSender | null>(null);

  // Drop any pending login or open picker when this panel switches to another tab.
  useEffect(() => {
    setPendingLogin(null);
    setPicker(null);
  }, [stateKey]);

  // Opens the picker for the page on screen. Only this machine has a vault.
  const openPicker = useCallback(() => {
    const page = vaultPageOf(currentURL);
    if (!page || !vaultOnThisMachine) return;
    setPicker({ url: currentURL, origin: page.origin });
  }, [currentURL, vaultOnThisMachine]);

  // Fills the chosen login into the page over the viewport's socket, with the
  // origin the picker was opened for, so the server can refuse a page that moved
  // on. Nothing is filled if the picker was closed, or the page moved on while the
  // reveal was in flight.
  const fillFromPicker = useCallback((cred: PickedCredential) => {
    const target = picker;
    const stillOpen = pickerRef.current === target;
    setPicker(null);
    if (!target) return;
    if (!stillOpen) {
      console.warn("browse: the picker was closed before the saved login was filled; nothing was filled");
      return;
    }
    if (!vaultOnThisMachine) {
      console.warn("browse: saved logins are only filled into this machine's browser; nothing was filled");
      return;
    }
    const send = chromeVaultFillRef.current;
    if (!send || currentURLRef.current !== target.url) {
      console.warn("browse: the page changed before the saved login was filled; nothing was filled");
      return;
    }
    if (!send(cred.username, cred.password, target.origin)) console.warn("browse: the browser is not connected; nothing was filled");
  }, [picker, vaultOnThisMachine]);

  // Records a login the page submitted, snapshotting the URL the panel shows now.
  // A repeat of the pending login keeps the first snapshot (its URL), so a second
  // post for the same submit cannot move the save to another page. A page that is
  // not http(s) (about:blank, chrome-error://) has no host to save against: ignored.
  // Reads the URL through the ref, so a long-lived handler never snapshots a stale page.
  const rememberLogin = useCallback((cred: CapturedCredential) => {
    const pageUrl = currentURLRef.current;
    if (!vaultPageOf(pageUrl)) return;
    setPendingLogin((cur) =>
      cur && cur.username === cred.username && cur.password === cred.password
        ? cur
        : { username: cred.username, password: cred.password, pageUrl },
    );
  }, []);

  // Chrome mode: the viewport's socket reports a login submit and the key-icon click.
  // Passed to ChromeViewport only on this machine, so a remote viewport never hears them.
  const onChromeVaultCaptured = useCallback((cred: CapturedCredential) => rememberLogin(cred), [rememberLogin]);
  const onChromeVaultRequestFill = useCallback(() => openPicker(), [openPicker]);

  const showSurface = !!s && s.panelOpen && !s.collapsed;

  // A URL the surface lands on is recorded in its project's URL history (the
  // address bar's autocomplete and history menu): typed navigation,
  // back/forward, links, redirects and full loads all end here.
  useEffect(() => {
    if (!projectKey || !s?.url) return;
    recordURLVisit(projectKey, s.url);
  }, [projectKey, s?.url]);

  // A hidden Chrome viewport can retain focus in its IME textarea. Blur it as
  // soon as another project/tab or a non-browser surface becomes active so
  // keyboard input cannot continue reaching a stale browser target.
  useEffect(() => {
    if (active || !rootRef.current) return;
    const focused = document.activeElement;
    if (focused && rootRef.current.contains(focused)) {
      (focused as HTMLElement).blur();
    }
  }, [active]);

  // Reset the dismiss flag on navigation.
  useEffect(() => {
    setDismissedLoopbackWarning(false);
  }, [s?.url]);

  const bypassHost = (() => {
    if (!s?.url) return "";
    try {
      return new URL(normalizeBrowseURL(s.url)).host;
    } catch {
      return "";
    }
  })();
  // The bypass is offered only for a private host, and the server re-validates the
  // host regardless: a public host's certificate is never offered for bypass.
  const isTLSBypassable =
    !!s?.error &&
    s.error.includes("TLS certificate") &&
    !!bypassHost &&
    isPrivateHost(bypassHost);

  // Chrome ignores certificate errors on loopback too, so this warning applies.
  const isLoopbackHttps = (() => {
    if (!s?.url || s.error || s.status === 0) return false;
    try {
      const u = new URL(normalizeBrowseURL(s.url));
      if (u.protocol !== "https:") return false;
      return isLoopbackHost(u.hostname);
    } catch {
      return false;
    }
  })();

  const handleBypass = useCallback(async () => {
    if (!bypassHost || host === null) return;
    const urlAtBypass = s?.url;
    setBypassing(true);
    try {
      await bypassBrowseTLS(stateKey, bypassHost, host);
      // The user may have navigated elsewhere while the bypass POST was in flight:
      // do not reload the URL that is no longer on screen.
      if (currentURLRef.current !== urlAtBypass) return;
      // Chrome now ignores this host's certificate: clear the error and reload
      // through the viewport's socket.
      if (s?.url) actions.navigate(stateKey, s.url);
      window.dispatchEvent(new CustomEvent("cdp:send", { detail: { t: "reload", stateKey } }));
    } catch (e) {
      actions.setError(stateKey, e instanceof Error ? e.message : String(e));
    } finally {
      setBypassing(false);
    }
  }, [bypassHost, host, stateKey, s?.url, actions, s]);

  if (!s) return null;

  return (
    <div ref={rootRef} className="relative flex flex-col h-full min-h-0 min-w-0" data-testid={`browser-${mode}`} aria-hidden={!active}>
      <AddressBar
        url={s.url}
        status={s.status}
        // Null until the host's config has loaded, so a tab never shows a "chrome"
        // label before its surface is mounted.
        mode={base !== null ? "chrome" : null}
        error={s.error ?? ""}
        canBack={s.historyIndex > 0}
        canForward={s.historyIndex < s.history.length - 1}
        zoom={s.zoom}
        onResetZoom={() => actions.setZoom(stateKey, 1)}
        deviceId={s.deviceId}
        landscape={s.landscape}
        onDeviceChange={(id, land) => actions.setDevice(stateKey, id, land)}
        networkId={s.networkId}
        onNetworkChange={(id) => actions.setNetwork(stateKey, id)}
        onNavigate={(url) => {
          setPendingLogin(null);
          if (base === null) {
            // The navigation below replaces any still-connecting message; the read must not clear it again.
            stallShownRef.current = false;
            setReadAttempt((n) => n + 1);
          }
          try {
            actions.navigate(stateKey, normalizeBrowseURL(url));
          } catch (e) {
            actions.setError(stateKey, e instanceof Error ? e.message : String(e));
          }
        }}
        onBack={() => {
          setPendingLogin(null);
          actions.back(stateKey);
        }}
        onForward={() => {
          setPendingLogin(null);
          actions.forward(stateKey);
        }}
        onReload={() => {
          setPendingLogin(null);
          if (base === null) {
            stallShownRef.current = false;
            setReadAttempt((n) => n + 1);
          }
          actions.navigate(stateKey, s.url);
        }}
        onVaultClick={host !== null && vaultOnThisMachine && vaultPageOf(currentURL) !== null ? openPicker : undefined}
        onOpenExternal={() => openExternalURL(s.url)}
        urlHistory={urlHistory}
        onRemoveHistory={(u) => removeURLHistoryEntry(projectKey, u)}
        onClearHistory={() => clearURLHistory(projectKey)}
      />
      {active && host ? <RemoteVersionBanner host={host} /> : null}
      {isTLSBypassable && (
        <div className="px-3 py-2 bg-amber-50 dark:bg-amber-950 border-b border-amber-200 dark:border-amber-800 text-sm flex items-center gap-3" role="alert" data-testid="tls-bypass-banner">
          <span className="flex-1">
            <span className="font-medium">Certificate isn’t trusted</span>
            <span className="text-neutral-600 dark:text-neutral-400"> — {s.error}</span>
            <span className="text-neutral-600 dark:text-neutral-400">. This is expected for self-signed dev certs. Continue only if you trust {bypassHost || "this host"}.</span>
          </span>
          <button
            onClick={handleBypass}
            disabled={bypassing}
            className="shrink-0 rounded bg-amber-600 hover:bg-amber-700 disabled:opacity-50 text-white px-3 py-1 text-xs font-medium"
          >
            {bypassing ? "Continuing…" : "Continue anyway"}
          </button>
        </div>
      )}
      {isLoopbackHttps && !isTLSBypassable && !dismissedLoopbackWarning && (
        <div className="px-3 py-1.5 bg-amber-50/70 dark:bg-amber-950/50 border-b border-amber-200/50 dark:border-amber-800/50 text-xs flex items-center gap-2" role="status" data-testid="loopback-insecure-banner">
          <span className="text-amber-700 dark:text-amber-300">⚠︎ Not secure</span>
          <span className="text-neutral-600 dark:text-neutral-400">— self-signed certificate, auto-allowed for localhost.</span>
          <button
            aria-label="Dismiss"
            onClick={() => setDismissedLoopbackWarning(true)}
            className="ml-auto text-neutral-500 hover:text-neutral-700 dark:text-neutral-400 dark:hover:text-neutral-200 px-1"
          >
            ×
          </button>
        </div>
      )}
      {htrNotice && (
        <div className="px-3 py-2 bg-amber-50 dark:bg-amber-950 border-b border-amber-200 dark:border-amber-800 text-sm" role="alert" data-testid="htr-fallback-banner">
          <span className="font-medium">HTR automation unavailable</span>
          <span className="text-neutral-600 dark:text-neutral-400"> — {htrNotice}</span>
        </div>
      )}
      {htrTab && (
        <div className="px-3 py-1.5 bg-emerald-50/70 dark:bg-emerald-950/50 border-b border-emerald-200/50 dark:border-emerald-800/50 text-xs flex items-center gap-2" role="status" data-testid="htr-connected-banner">
          <span className="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0" />
          <span className="text-emerald-800 dark:text-emerald-200 font-medium">Connected to htrcli</span>
          <span className="text-neutral-600 dark:text-neutral-400">—</span>
          <span className="font-mono text-emerald-800 dark:text-emerald-200">tab {htrTab.id}</span>
          {htrTab.browser && <span className="text-neutral-600 dark:text-neutral-400">({htrTab.browser})</span>}
        </div>
      )}
      {pendingLogin && vaultOnThisMachine && (
        // Keyed by page and username: a different login gets a fresh banner, so a
        // slow match for the previous login can never reach this one's state.
        <SaveLoginBanner key={pendingLogin.pageUrl + "\u0000" + pendingLogin.username} stateKey={stateKey} login={pendingLogin} onDone={() => setPendingLogin(null)} />
      )}
      {/* WKWebView mitigation: give the viewport its own compositing layer so a
          scrolled page cannot stay in a stale tiled layer that swallows clicks
          outside the panel. */}
      <div className="relative flex-1 min-h-0 isolate [transform:translateZ(0)]">
        {/* Gated on the loaded base, never on the host alone: a remote project
            mounts the viewport only after its browse config resolves, so no Chrome
            session starts on the wrong machine. */}
        {showSurface && host !== null && base !== null && (
          <ChromeViewport
            stateKey={stateKey}
            browseBase={base}
            host={host}
            projectPath={projectPath}
            url={s.url}
            navSeq={s.navSeq}
            active={active}
            onVaultCaptured={vaultOnThisMachine ? onChromeVaultCaptured : undefined}
            onVaultRequestFill={vaultOnThisMachine ? onChromeVaultRequestFill : undefined}
            vaultFillRef={vaultOnThisMachine ? chromeVaultFillRef : undefined}
          />
        )}
        {showSurface && s.loading && (
          <div
            role="progressbar"
            aria-label="Loading page"
            data-testid="browser-loading-bar"
            className="pointer-events-none absolute inset-x-0 top-0 h-0.5 overflow-hidden"
          >
            {/* Safari-style indeterminate sweep; freezes under reduced motion. */}
            <div className="h-full w-1/3 bg-blue-500 animate-browser-load motion-reduce:animate-none" />
          </div>
        )}
      </div>
      <ScopedDialog
        open={picker !== null}
        onOpenChange={(open) => {
          if (!open) setPicker(null);
        }}
        container={rootRef}
      >
        <ScopedDialogContent>
          {picker && (
            <CredentialPicker
              stateKey={stateKey}
              pageUrl={picker.url}
              onPick={fillFromPicker}
              onClose={() => setPicker(null)}
            />
          )}
        </ScopedDialogContent>
      </ScopedDialog>
      <DevConsole
        consoleEvents={s.consoleEvents}
        networkEvents={s.networkEvents}
        responseBodies={s.responseBodies}
        perfMetrics={s.perfMetrics}
        perfRecording={s.perfRecording}
        onClearConsole={() => actions.clearConsole(stateKey)}
        onEvaluate={(expression) => {
          actions.pushConsole(stateKey, { level: "log", text: `> ${expression}`, ts: Date.now() });
          if (!(showSurface && host !== null && base !== null)) {
            actions.pushConsole(stateKey, {
              level: "error",
              text: "No browser page is connected — script not run",
              ts: Date.now(),
            });
            return;
          }
          window.dispatchEvent(new CustomEvent("cdp:send", { detail: { t: "eval", expression, stateKey } }));
        }}
        onClearNetwork={() => actions.clearNetwork(stateKey)}
        onClearPerformance={() => actions.clearPerformance(stateKey)}
        dom={s.dom}
        onSelectNode={(id) => actions.selectDomNode(stateKey, id)}
        onHoverNode={(id) => actions.hoverDomNode(stateKey, id)}
        onSetPick={(on) => actions.setDomPick(stateKey, on)}
        onRefreshDom={() => actions.beginDomInspect(stateKey, "chrome")}
        onTogglePerfRecording={() => {
          // State-key scoped: ChromeViewport only forwards events addressed
          // to its own surface, so one tab's toggle never leaks into another.
          // No optimistic update — the server's `perfState` ack is the
          // authoritative state (also re-sent on every socket attach).
          window.dispatchEvent(new CustomEvent("cdp:send", {
            detail: { t: s.perfRecording ? "perfStop" : "perfStart", stateKey },
          }));
        }}
        onRequestBody={(requestId) => {
          // Send getResponseBody request via CDP socket.
          // The socket is accessed through the ChromeViewport's parent context.
          window.dispatchEvent(new CustomEvent("cdp:send", { detail: { t: "getResponseBody", requestId, stateKey } }));
        }}
      />
    </div>
  );
}
