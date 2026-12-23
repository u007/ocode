import { useCallback, useEffect, useRef, useState } from "react";
import { getBrowseBase, getBrowseHTRNotice, getBrowseRemoteMode, getBrowseStreamViaMain, mintBrowseGrant, browseSrc, normalizeBrowseURL, bypassBrowseTLS, openBrowseTabOrigin } from "../../api/client";
import { useBrowserStore, useBrowserActions, isPrivateHost, type StateKey, browserStore } from "../../lib/browserStore";
import { recordURLVisit, clearURLHistory, removeURLHistoryEntry, useURLHistory } from "../../lib/browserHistory";
import { useLocalBrowserFind } from "./useLocalBrowserFind";
import { projectTerminalsKey } from "../Terminal/terminalPersistence";
import { AddressBar } from "./AddressBar";
import { DevConsole } from "./DevConsole";
import { useBrowserMessages } from "./useBrowserMessages";
import { useLocalInspector } from "./useLocalInspector";
import { browseOriginOf } from "./browseOrigin";
import { REMOTE_STALL_AFTER_MS } from "../../hooks/useRemoteHostStatus";
import { htrBadgeHost, matchHtrTab, useHtrConnection } from "../../hooks/useHtrConnection";
import { ChromeViewport, type VaultFillSender } from "./ChromeViewport";
import { LoadingSpinner } from "./LoadingSpinner";
import { openExternalURL } from "../../lib/externalLinks";
import { ContextMenu, type ContextMenuItem } from "../Layout/ContextMenu";
import { AnnotationPopover } from "./AnnotationPopover";
import { ANNOTATION_NO_CHAT_ERROR, annotationFileName, composeAnnotationText, dataUrlToBlob, dispatchBrowserAnnotation } from "./annotation";
import { selectorFor, type DomNode } from "../../lib/domInspector";
import { copyTextToClipboard } from "../../lib/clipboard";
import { ScopedDialog, ScopedDialogContent } from "../ui/scoped-dialog";
import { CredentialPicker, type PickedCredential } from "./CredentialPicker";
import { SaveLoginBanner, type PendingLogin } from "./SaveLoginBanner";
import { vaultPageOf } from "./vaultPage";
import type { CapturedCredential } from "./useCdpSocket";

/** What the iframe was last pointed at (see loadedRef). */
interface LoadRecord {
  key: StateKey;
  frame: HTMLIFrameElement;
  base: string;
  origin: string;
  idx: number;
}

/** A load that failed must not stay recorded as the iframe's page, or the load
 *  effect would skip the retry for the same index. */
function forgetFailedLoad(ref: { current: LoadRecord | null }, frame: HTMLIFrameElement) {
  if (ref.current?.frame === frame) ref.current = null;
}

// Frontend parity of Go's isLoopbackHost — handles [::1]:port via URL.hostname
function isLoopbackHost(hostname: string): boolean {
  const lower = hostname.toLowerCase().replace(/\.$/, "").trim();
  if (lower === "localhost" || lower.endsWith(".localhost")) return true;
  if (lower === "127.0.0.1" || lower === "::1") return true;
  if (/^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(lower)) return true;
  return false;
}

/** `host` is the project host the tab belongs to ("" = this machine). A remote
 *  host's pages are fetched through that host's browse origin, and its grants
 *  are minted there. `null` means the owning project is not known (its host
 *  could not be resolved): the panel then loads nothing, because treating an
 *  unknown project as local would fetch a remote project's `localhost` page
 *  from this machine. */
export function BrowserPanel({ stateKey, mode, active = true, host, projectPath, onNewTab }: { stateKey: StateKey; mode: "side" | "full"; active?: boolean; host: string | null; projectPath?: string; onNewTab?: (id: string, project?: string) => void }) {
  const s = useBrowserStore(stateKey);
  const actions = useBrowserActions();
  // The owning project's shared URL history key. Empty (no project) disables
  // the address bar's history and the visit recording below.
  const projectKey = projectPath ? projectTerminalsKey(projectPath, host ?? "") : "";
  const urlHistory = useURLHistory(projectKey);
  const rootRef = useRef<HTMLDivElement | null>(null);
  const iframeRef = useRef<HTMLIFrameElement | null>(null);
  // The last URL applied from a page-reported same-document hint, skipped by
  // the URL-history recorder below.
  const pageHintURL = useRef<string | null>(null);
  const [base, setBase] = useState<string | null>(null);
  const [bypassing, setBypassing] = useState(false);
  const [dismissedLoopbackWarning, setDismissedLoopbackWarning] = useState(false);
  // True once any navigation has completed without error. The full-page
  // "Connecting to <host>" overlay only shows before that point — later
  // navigations keep the page visible and use just the top progress bar.
  const [everLoaded, setEverLoaded] = useState(false);
  const [htrNotice, setHtrNotice] = useState("");
  // htrcli connection badge: reads the shared per-key snapshot (one poll
  // across the tab bar and every panel). htrBadgeHost keeps `null` (unknown
  // project) as no-poll and maps a remote project to this machine's daemon.
  // Silent while disconnected — see useHtrConnection.
  const htrConnection = useHtrConnection(htrBadgeHost(host));
  const htrTab = htrConnection.connected ? matchHtrTab(s?.url ?? "", htrConnection.tabs) : null;
  const loadGeneration = useRef(0);
  // Origin of the document the iframe was last pointed at: the postMessage gate
  // and the restore-scroll target. Set just before iframe.src is assigned.
  const pageOriginRef = useRef<string | null>(null);
  // What the iframe was last pointed at. The iframe follows its own links,
  // redirects and SPA routes, so a store url change with the same
  // historyIndex, surface, iframe element, base and upstream origin is the page
  // reporting where it already is: re-assigning iframe.src would reload it.
  // User navigation bumps historyIndex; a foreign hand-off changes the origin.
  // Recorded before the load's awaits (a re-run during them must not double-load)
  // and cleared when that load fails. A page nav hint that lands during those awaits
  // supersedes the load (onNav) and overwrites the record with the URL it reported.
  const loadedRef = useRef<LoadRecord | null>(null);
  // Timestamps of background tabs this pane opened from forged-able page
  // messages (capture.js newtab); the handler rate-limits against it.
  const newTabTimesRef = useRef<number[]>([]);
  // A scheduled retry while a remote host is still connecting (503 Retry-After),
  // and the navigation that started connecting, for the remote stall guard.
  const connectRetryTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const connecting = useRef<{ url: string; since: number } | null>(null);

  // Local-mode inspector: the right-click menu, the note composer, and the RPC
  // to capture.js (tree, in-page highlight, picker, screenshot). All of it is
  // scoped to this iframe's own page by the hook's origin + frame gate.
  const { fetchTree: fetchLocalTree, capture: captureLocal, highlight: highlightLocal, setPick: setLocalPick } = useLocalInspector(stateKey, iframeRef, pageOriginRef);
  const [localMenu, setLocalMenu] = useState<{ x: number; y: number; path: string; label: string } | null>(null);
  const [localAnnotation, setLocalAnnotation] = useState<{
    x: number;
    y: number;
    path: string;
    label: string;
    selector: string | null;
    busy: boolean;
    error: string | null;
  } | null>(null);

  const loadLocalTree = useCallback(async (): Promise<DomNode | null> => {
    const gen = actions.beginDomInspect(stateKey, "local");
    try {
      const tree = await fetchLocalTree();
      actions.setDomTree(stateKey, gen, { root: tree.root, truncated: tree.truncated });
      return tree.root;
    } catch (err) {
      actions.setDomError(stateKey, gen, err instanceof Error ? err.message : String(err));
      return null;
    }
  }, [actions, fetchLocalTree, stateKey]);

  const inspectLocal = useCallback((path: string) => {
    void loadLocalTree().then((root) => {
      if (root) actions.selectDomNode(stateKey, path);
    });
  }, [actions, loadLocalTree, stateKey]);

  // Request token for the annotation popover. Bumped when a popover opens,
  // when it is cancelled and when a submit starts; every await checks it, so a
  // capture that finishes after the user cancelled (or after a newer annotation
  // opened) neither injects its note nor touches the popover.
  const annotationSeq = useRef(0);

  const openLocalAnnotation = useCallback((path: string, label: string, x: number, y: number) => {
    const seq = ++annotationSeq.current;
    void loadLocalTree().then((root) => {
      if (seq !== annotationSeq.current) return;
      const selector = root ? selectorFor(root, path) : null;
      if (root) actions.selectDomNode(stateKey, path);
      setLocalAnnotation({ x, y, path, label, selector, busy: false, error: null });
    });
  }, [actions, loadLocalTree, stateKey]);

  const submitLocalAnnotation = useCallback(async (note: string, includeShot: boolean) => {
    if (!localAnnotation) return;
    const seq = ++annotationSeq.current;
    const { path, selector, label } = localAnnotation;
    setLocalAnnotation((cur) => (cur ? { ...cur, busy: true, error: null } : cur));
    let image: Blob | null = null;
    if (includeShot) {
      try {
        image = dataUrlToBlob(await captureLocal(path));
      } catch (err) {
        // The note is still useful without a picture; say so and carry on.
        console.warn("browser annotation: local screenshot failed", err);
      }
      if (seq !== annotationSeq.current) return;
    }
    const text = composeAnnotationText({ title: s?.pageTitle ?? "", url: s?.url ?? "", selector, label, note });
    const accepted = dispatchBrowserAnnotation({ stateKey, text, image, imageName: annotationFileName() });
    if (accepted) {
      setLocalAnnotation(null);
      return;
    }
    // Nothing received the note: keep the popover (and the typed text) open.
    setLocalAnnotation((cur) => (cur && seq === annotationSeq.current ? { ...cur, busy: false, error: ANNOTATION_NO_CHAT_ERROR } : cur));
  }, [captureLocal, localAnnotation, s?.pageTitle, s?.url, stateKey]);

  const refreshDom = useCallback(() => {
    // Chrome mode's socket lives in ChromeViewport: bumping the generation is
    // what tells that component to refetch. Local mode is a direct request.
    const mode = browserStore.state.byKey[stateKey]?.dom?.mode;
    if (mode === "chrome") {
      actions.beginDomInspect(stateKey, "chrome");
      return;
    }
    void loadLocalTree();
  }, [actions, loadLocalTree, stateKey]);

  // Local-mode tree-row hover → in-page outline (drawn by capture.js, so it
  // follows nested scroll containers without coordinate maths here).
  const localHoverId = s?.dom?.mode === "local" ? s.dom.hoverId : null;
  useEffect(() => {
    if (s?.dom?.mode !== "local") return;
    highlightLocal(localHoverId);
  }, [highlightLocal, localHoverId, s?.dom?.mode]);

  // Local-mode picker: capture.js owns the pointer interaction in the page.
  const localPick = s?.dom?.mode === "local" ? s.dom.pick : false;
  useEffect(() => {
    if (s?.dom?.mode !== "local") return;
    setLocalPick(localPick);
    return () => setLocalPick(false);
  }, [localPick, setLocalPick, s?.dom?.mode]);



  // Ends the load in flight. Its awaits compare the generation after each step and
  // stop without committing src, pageOriginRef or the record once it moved on; a
  // scheduled connect retry for it is cancelled.
  const supersedeLoad = useCallback(() => {
    loadGeneration.current += 1;
    if (connectRetryTimer.current !== null) {
      clearTimeout(connectRetryTimer.current);
      connectRetryTimer.current = null;
    }
  }, []);

  useEffect(() => {
    // Drop the previous origin first: a base from another host must never load.
    setBase(null);
    setPageOrigin(null);
    pageOriginRef.current = null;
    if (host === null) {
      actions.setError(stateKey, "This tab's project is not in the project list, so its host is unknown; the page was not loaded.");
      return;
    }
    // A read for a previous host can resolve after the host changed; the
    // cleanup marks it stale so it cannot install the other host's origin.
    let stale = false;
    getBrowseBase(host).then((nextBase) => {
      if (stale) return;
      setBase(nextBase);
      setHtrNotice(getBrowseHTRNotice(host));
    }).catch((e) => {
      if (stale) return;
      console.error("browse: base fetch failed for host", host || "local", e);
      actions.setError(stateKey, `Browse origin unavailable: ${e instanceof Error ? e.message : String(e)}`);
    });
    return () => {
      stale = true;
    };
  }, [actions, host, stateKey]);

  // Login autofill. Both pieces of state are React state, never the persisted
  // browser store. Local mode fills through the iframe; chrome mode fills through
  // the viewport's socket. Chrome mode is this machine only (host ""): a remote
  // host's browser must never be sent a password from here. The picker records
  // the page URL it was opened for and its origin; the banner records the URL the
  // login was submitted from. Only http(s) pages have a login to match or save.
  const vaultOnThisMachine = host === "";
  const [picker, setPicker] = useState<{ mode: "local"; url: string; origin: string } | { mode: "chrome"; url: string; origin: string } | null>(null);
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

  // Opens the picker for the page on screen. Local mode needs the iframe and its
  // page origin; chrome mode needs this machine.
  const openPicker = useCallback((surface: "local" | "chrome") => {
    const page = vaultPageOf(currentURL);
    if (!page) return;
    if (surface === "chrome") {
      if (!vaultOnThisMachine) return;
      setPicker({ mode: "chrome", url: currentURL, origin: page.origin });
      return;
    }
    const origin = pageOriginRef.current;
    if (!origin || !iframeRef.current) return;
    setPicker({ mode: "local", url: currentURL, origin });
  }, [currentURL, vaultOnThisMachine]);

  // Fills the chosen login into the page. Local mode posts to the iframe with the
  // origin the picker was opened for, never "*". Chrome mode sends it over this
  // panel's socket with that origin, so the server can refuse a page that moved on.
  // Nothing is filled if the picker was closed, or the page moved on (navigated,
  // or a different origin), while the reveal was in flight.
  const fillFromPicker = useCallback((cred: PickedCredential) => {
    const target = picker;
    const stillOpen = pickerRef.current === target;
    setPicker(null);
    if (!target) return;
    if (!stillOpen) {
      console.warn("browse: the picker was closed before the saved login was filled; nothing was filled");
      return;
    }
    if (target.mode === "chrome") {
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
      return;
    }
    const frame = iframeRef.current ? iframeRef.current.contentWindow : null;
    if (!frame || pageOriginRef.current !== target.origin || currentURLRef.current !== target.url) {
      console.warn("browse: the page changed before the saved login was filled; nothing was filled");
      return;
    }
    // The site the login belongs to. The frame refuses the fill unless its own page is this site.
    const site = vaultPageOf(target.url);
    if (!site) {
      console.warn("browse: the picked page has no site to verify; nothing was filled");
      return;
    }
    frame.postMessage({ type: "ocode:browse:fill-credentials", stateKey, username: cred.username, password: cred.password, origin: site.origin }, target.origin);
  }, [picker, stateKey, vaultOnThisMachine]);

  // Records a login the page submitted, snapshotting the URL the panel shows now.
  // A repeat of the pending login keeps the first snapshot (its URL), so a second
  // post for the same submit cannot move the save to another page. A page that is
  // not http(s) (about:blank, chrome-error://) has no host to save against: ignored.
  // Reads the URL through the ref, so a port's long-lived handler never snapshots a stale page.
  // `site` is the origin the submitting document was served for (capture.js bootSite). A
  // local-mode capture passes it: a page that pushState'd to another site since then is not
  // offered for saving against that site. Chrome mode passes none: its page origin is the
  // browser's own and cannot change under the page.
  const rememberLogin = useCallback((cred: CapturedCredential, site?: string) => {
    const pageUrl = currentURLRef.current;
    const page = vaultPageOf(pageUrl);
    if (!page) return;
    if (site !== undefined && page.origin !== site) {
      console.warn("browse: the page's address no longer matches the site that submitted the login; not offered for saving");
      return;
    }
    setPendingLogin((cur) =>
      cur && cur.username === cred.username && cur.password === cred.password
        ? cur
        : { username: cred.username, password: cred.password, pageUrl },
    );
  }, []);

  // Local mode's login captures arrive over a private channel, never a window message:
  // page script can forge a window message, but it cannot reach a port it was never
  // given. Each load of the iframe gets a fresh MessageChannel; port2 goes to the page
  // (posted to the page origin only) and port1 stays here. The previous port is closed.
  const vaultPortRef = useRef<MessagePort | null>(null);
  const closeVaultPort = useCallback(() => {
    vaultPortRef.current?.close();
    vaultPortRef.current = null;
  }, []);
  const openVaultPort = useCallback(() => {
    closeVaultPort();
    const frame = iframeRef.current ? iframeRef.current.contentWindow : null;
    const origin = pageOriginRef.current;
    if (!frame || !origin) return;
    const channel = new MessageChannel();
    channel.port1.onmessage = (e: MessageEvent) => {
      const d = e.data;
      if (!d || typeof d !== "object" || d.type !== "ocode:browse:credentials-captured" || d.stateKey !== stateKey) return;
      // Never routed to the console/network stores and never logged: the vault UI owns the password.
      const password = d.password == null ? "" : String(d.password);
      if (!password) return;
      if (typeof d.site !== "string") return;
      rememberLogin({ username: d.username == null ? "" : String(d.username), password }, d.site);
    };
    vaultPortRef.current = channel.port1;
    frame.postMessage({ type: "ocode:browse:vault-port", stateKey }, origin, [channel.port2]);
  }, [closeVaultPort, rememberLogin, stateKey]);
  // The port belongs to one tab and one panel: closed on a tab switch and on unmount.
  useEffect(() => closeVaultPort, [closeVaultPort, stateKey]);

  // Chrome mode: the viewport's socket reports a login submit and the key-icon click.
  // Passed to ChromeViewport only on this machine, so a remote viewport never hears them.
  const onChromeVaultCaptured = useCallback((cred: CapturedCredential) => rememberLogin(cred), [rememberLogin]);
  const onChromeVaultRequestFill = useCallback(() => openPicker("chrome"), [openPicker]);

  useBrowserMessages(stateKey, base, { originRef: pageOriginRef, frameRef: iframeRef }, {
    pushConsole: actions.pushConsole,
    pushNetwork: actions.pushNetwork,
    pushResponseBody: actions.setResponseBody,
    fillNetworkStatus: actions.fillNetworkStatus,
    // Local-mode page title (capture.js observer): tab strip only, applied
    // with the stale-URL guard in setPageTitle.
    onTitle: (key, title, url) => actions.setPageTitle(key, title, url || undefined),
    onScroll: (key, y, url) => actions.setScrollY(key, y, url || undefined),
    onNav: (key, url, kind) => {
      const applied = actions.syncPageURL(key, url, kind);
      if (!applied) {
        // Nothing applied: no marked URL may linger and swallow a later
        // real visit of the same URL.
        pageHintURL.current = null;
        return;
      }
      // The URL history records navigation, not the page's own history
      // rewrites: mark this URL so the recording effect skips it.
      pageHintURL.current = applied.url;
      // A load still awaiting its grant would assign the iframe the URL it was started
      // for, which the store no longer holds. Supersede it before it can commit.
      supersedeLoad();
      // The hint came from this iframe's own page (useBrowserMessages gates on its
      // window), so the iframe already shows applied.url. Record that, whatever was
      // recorded before, so the load effect does not reissue src for the new index.
      const frame = iframeRef.current;
      if (frame && base) {
        loadedRef.current = { key, frame, base, origin: new URL(applied.url).origin, idx: applied.idx };
      }
    },
    onContextMenu: (_key, ev) => {
      const frame = iframeRef.current;
      if (!frame) return;
      // capture.js reports viewer-relative coordinates; the menu is portalled
      // at viewport coordinates.
      const rect = frame.getBoundingClientRect();
      setLocalMenu({ x: rect.left + ev.x, y: rect.top + ev.y, path: ev.path, label: ev.label });
    },
    onPicked: (key, ev) => {
      if (ev.cancelled || !ev.path) {
        actions.setDomPick(key, false);
        return;
      }
      // selectDomNode clears the armed picker.
      actions.selectDomNode(key, ev.path);
    },
    onReset: (key) => {
      // A new document invalidated every path in the tree.
      actions.clearDom(key);
    },
    onRequestFill: () => openPicker("local"),
    // Middle-click inside the embedded page (capture.js auxclick): open a
    // background standalone tab under THIS panel's project. The page can
    // forge these messages, so accept http/https only (useBrowserMessages
    // already filters) and rate-limit to a handful per pane.
    onNewTab: (_key, url) => {
      if (!onNewTab) return;
      const now = Date.now();
      const recent = (newTabTimesRef.current = newTabTimesRef.current.filter((t) => now - t < 5000));
      if (recent.length >= 5) return;
      recent.push(now);
      const id = `nt-${now.toString(36)}-${recent.length}`;
      onNewTab(id, projectPath);
      actions.open(`tab:${id}` as StateKey, url);
    },
  });

  const showIframe = !!s && s.panelOpen && !s.collapsed;

  // Surface selection: for private hosts the local proxy is ALWAYS the right
  // surface unless the user explicitly overrode it via userMode — the CDP
  // target's nav events otherwise pin mode to "chrome" after the user exits
  // the override and the panel would stay stuck on the Chrome canvas. For
  // public hosts the server nav event's mode is authoritative once one has
  // arrived; before that (mode null) the host predicate decides (the same
  // rule the Go router uses). In remote-workspace mode there is no CDP/chrome
  // at all — every host routes through the reverse proxy server-side (see
  // internal/browse handleBrowse), so the panel always renders "local".
  const effectiveMode: "local" | "chrome" = (() => {
    if (!s) return "local";
    if (host === null || getBrowseRemoteMode(host)) return "local";
    // An explicit choice wins over the transport heuristic below: a user who
    // picked "local iframe" on a phone keeps it, even when this device cannot
    // reach the browse listener.
    if (s.userMode) return s.userMode;
    // The SPA is on another device (phone over Tailscale) with no shared origin
    // it can reach: it cannot load a page, localhost ones included, through the
    // separate browse listener, so the server's Chrome renders it and streams
    // frames over the main origin. A reachable Tailscale mount keeps iframe mode.
    if (getBrowseStreamViaMain(host)) return "chrome";
    let privateHost = false;
    try {
      privateHost = isPrivateHost(new URL(normalizeBrowseURL(s.url)).host);
    } catch {
      // Unparseable URL: trust the server navigation mode.
      return s.mode ?? "chrome";
    }
    if (privateHost) return "local";
    return s.mode ?? "chrome";
  })();

  // Origin of the document the local iframe was last pointed at, as state: the
  // find bar needs it for its postMessage target and reply gate.
  const [pageOrigin, setPageOrigin] = useState<string | null>(null);
  const localFind = useLocalBrowserFind({ iframeRef, frameOrigin: pageOrigin, stateKey, active: active && effectiveMode === "local", rootRef });

  // Every top-level iframe load goes through the tab's own root-mounted origin
  // (openBrowseTabOrigin), so the page sees its upstream path as location.pathname.
  // The server's answer carries a grant in the URL. A client that cannot use a
  // root-mounted origin (the server answers 409) loads in prefix mode instead,
  // with a fresh grant per load: the one-use proof that a local/private document
  // was initiated by the SPA rather than by an external page link.
  const loadInto = useCallback(async (iframe: HTMLIFrameElement, url: string) => {
    if (!base || !url || host === null) return;
    supersedeLoad();
    const generation = loadGeneration.current;
    try {
      const tab = await openBrowseTabOrigin(stateKey, url, host, projectPath);
      if (generation !== loadGeneration.current) return;
      if (tab.kind === "connecting") {
        // The remote host is still connecting. Retry once after the server's
        // Retry-After; past the remote stall guard (the bound the host status
        // uses) stop with a visible error the user can reload from.
        const since = connecting.current && connecting.current.url === url ? connecting.current.since : Date.now();
        connecting.current = { url, since };
        if (Date.now() - since >= REMOTE_STALL_AFTER_MS) {
          connecting.current = null;
          forgetFailedLoad(loadedRef, iframe);
          actions.setError(stateKey, `Remote host ${host} is still connecting. Reload to try again.`);
          return;
        }
        connectRetryTimer.current = setTimeout(() => {
          connectRetryTimer.current = null;
          if (iframeRef.current === iframe) void loadInto(iframe, url);
        }, tab.retryAfterMs);
        return;
      }
      connecting.current = null;
      if (tab.kind === "tab") {
        pageOriginRef.current = tab.origin;
        setPageOrigin(tab.origin);
        iframe.src = tab.url;
        return;
      }
      // Prefix mode. A remote host's browse listener moves when `ocode serve
      // --remote` restarts there, so its origin is re-read for every load
      // (getBrowseBase caches only this machine's). A changed origin also
      // re-keys the `base` the chrome viewport and the mount read use.
      const origin = host ? await getBrowseBase(host) : base;
      if (generation !== loadGeneration.current) return;
      if (origin !== base) {
        setBase(origin);
        // This load points the iframe at the new base: record it so the re-render
        // the base change causes does not load the same page a second time.
        if (loadedRef.current?.frame === iframe) loadedRef.current.base = origin;
      }
      const grant = await mintBrowseGrant(stateKey, host, projectPath);
      if (generation !== loadGeneration.current) return;
      pageOriginRef.current = browseOriginOf(origin);
      setPageOrigin(pageOriginRef.current);
      iframe.src = browseSrc(origin, grant, stateKey, url);
    } catch (e) {
      if (generation !== loadGeneration.current) return;
      connecting.current = null;
      forgetFailedLoad(loadedRef, iframe);
      console.error("browse: load failed:", e);
      actions.setError(stateKey, e instanceof Error ? e.message : String(e));
    }
  }, [actions, base, host, stateKey, supersedeLoad]);

  // A scheduled connect retry must not outlive the panel.
  useEffect(() => () => {
    if (connectRetryTimer.current !== null) clearTimeout(connectRetryTimer.current);
  }, []);

  // Local-mode scroll restore: after each (re)load, send the persisted
  // offset for this URL into the page (capture.js applies it). Retried a few
  // times — SPA content renders late and early scrollTo calls land on a
  // short document. Only fires when there is actually an offset to restore.
  const restoredScrollFor = useRef("");
  useEffect(() => {
    if (!s || effectiveMode !== "local" || !base) return;
    const y = s.scrollByUrl?.[s.url] ?? 0;
    if (!(y > 0)) {
      restoredScrollFor.current = "";
      return;
    }
    const stamp = `${s.url}@${y}`;
    restoredScrollFor.current = stamp;
    let attempts = 0;
    const timer = setInterval(() => {
      if (restoredScrollFor.current !== stamp) {
        clearInterval(timer);
        return;
      }
      attempts += 1;
      if (attempts > 6) {
        clearInterval(timer);
        return;
      }
      // Target origin is the current page's (never the SPA's or another tab's).
      const origin = pageOriginRef.current;
      const frame = iframeRef.current ? iframeRef.current.contentWindow : null;
      if (origin && frame) frame.postMessage({ type: "ocode:browse:restore-scroll", stateKey, y }, origin);
    }, 500);
    return () => clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [base, effectiveMode, s?.url, s?.historyIndex, stateKey]);

  useEffect(() => {
    if (!s) return;
    const iframe = iframeRef.current;
    if (!showIframe || !iframe || !base) return;
    let origin = "";
    try {
      origin = new URL(normalizeBrowseURL(s.url)).origin;
    } catch {
      // intentionally not logged: unparseable url just means no dedupe; loadInto surfaces the error
    }
    const prev = loadedRef.current;
    if (origin && prev && prev.key === stateKey && prev.frame === iframe && prev.idx === s.historyIndex && prev.origin === origin && prev.base === base) return;
    loadedRef.current = { key: stateKey, frame: iframe, base, origin, idx: s.historyIndex };
    void loadInto(iframe, s.url);
    // Re-run on url change (navigate/back/forward/reload set a new s.url or
    // bump a nonce) and on surface flips: an iframe remounted after a
    // chrome→local switch needs its src (re)issued, or it mounts blank.
  }, [showIframe, base, s?.url, s?.historyIndex, effectiveMode, loadInto, stateKey]);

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

  // A URL the surface lands on is recorded in its project's URL history (the
  // address bar's autocomplete and history menu): typed navigation,
  // back/forward, links, redirects and full loads all end here. The ONE
  // exclusion is a same-document hint the page reported (syncPageURL from
  // onNav): a site's own pushState/replaceState appends to the store history
  // too, so without this a single page could push a hundred entries and evict
  // the user's real history. pageHintURL carries the last applied hint.
  useEffect(() => {
    if (!projectKey || !s?.url) return;
    if (pageHintURL.current === s.url) {
      pageHintURL.current = null;
      return;
    }
    recordURLVisit(projectKey, s.url);
  }, [projectKey, s?.url]);

  // A mode flip replaces the DOM source (Chrome nodeIds vs capture.js paths),
  // so the tree and any armed picker from the other mode are invalid.
  const modeRef = useRef(effectiveMode);
  useEffect(() => {
    if (modeRef.current === effectiveMode) return;
    modeRef.current = effectiveMode;
    actions.clearDom(stateKey);
  }, [actions, effectiveMode, stateKey]);

  // A different surface (stateKey) starts its own first-load lifecycle.
  useEffect(() => {
    setEverLoaded(false);
  }, [stateKey]);

  // First successful nav flips the "connecting" overlay off for good; the
  // indeterminate top bar alone keeps signaling later navigations.
  useEffect(() => {
    if (s && s.status > 0 && !s.loading && !s.error) setEverLoaded(true);
  }, [s?.status, s?.loading, s?.error, s]);

  const bypassHost = (() => {
    if (!s?.url) return "";
    try {
      return new URL(normalizeBrowseURL(s.url)).host;
    } catch {
      return "";
    }
  })();
  // Only private hosts can show the bypass interstitial — local mode is
  // private by construction; Chrome mode reaches private hosts only via the
  // dev-server escape hatch and must never offer to bypass a public host
  // (the server re-validates the host regardless).
  const isTLSBypassable =
    !!s?.error &&
    s.error.includes("TLS certificate") &&
    (s.mode === "local" || (s.mode === "chrome" && !!bypassHost && isPrivateHost(bypassHost)));

  const isLoopbackHttps = (() => {
    if (!s?.url || s.error || s.status === 0) return false;
    if (s.mode !== "local") return false;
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
    const genAtBypass = loadGeneration.current;
    setBypassing(true);
    try {
      await bypassBrowseTLS(stateKey, bypassHost, host);
      // Guard the race: if the user navigated elsewhere while the bypass
      // POST was in flight, don't reload the stale URL.
      if (s?.url !== urlAtBypass || genAtBypass !== loadGeneration.current) return;
      if (s?.mode === "chrome") {
        // Chrome now ignores this host's certificate: clear the error and
        // reload through the viewport's socket.
        if (s.url) actions.navigate(stateKey, s.url);
        window.dispatchEvent(new CustomEvent("cdp:send", { detail: { t: "reload", stateKey } }));
        return;
      }
      const iframe = iframeRef.current;
      if (iframe && s?.url && base) await loadInto(iframe, s.url);
    } catch (e) {
      actions.setError(stateKey, e instanceof Error ? e.message : String(e));
    } finally {
      setBypassing(false);
    }
  }, [bypassHost, host, stateKey, s?.url, base, loadInto, actions, s]);

  if (!s) return null;

  // Local-mode page menu. Chrome mode builds its own inside ChromeViewport
  // (the canvas receives the right-click there); a cross-origin iframe cannot,
  // so capture.js reports the event and this menu answers it.
  const localMenuItems: ContextMenuItem[] = localMenu
    ? [
        { label: "Back", disabled: s.historyIndex <= 0, onClick: () => actions.back(stateKey) },
        { label: "Forward", disabled: s.historyIndex >= s.history.length - 1, onClick: () => actions.forward(stateKey) },
        { label: "Reload", onClick: () => actions.navigate(stateKey, s.url) },
        { label: "", separator: true, onClick: () => undefined },
        { label: "Copy URL", disabled: !s.url, onClick: () => void copyTextToClipboard(s.url) },
        { label: "Inspect element", disabled: !localMenu.path, onClick: () => inspectLocal(localMenu.path) },
        {
          label: "Add annotation…",
          disabled: !localMenu.path,
          onClick: () => openLocalAnnotation(localMenu.path, localMenu.label, localMenu.x, localMenu.y),
        },
        { label: "", separator: true, onClick: () => undefined },
        { label: "Open External", disabled: !s.url, onClick: () => openExternalURL(s.url) },
      ]
    : [];

  return (
    <div ref={rootRef} className="relative flex flex-col h-full min-h-0 min-w-0" data-testid={`browser-${mode}`} aria-hidden={!active}>
      <AddressBar
        url={s.url}
        status={s.status}
        mode={s.mode}
        error={s.error ?? ""}
        canBack={s.historyIndex > 0}
        canForward={s.historyIndex < s.history.length - 1}
        zoom={effectiveMode === "chrome" ? s.zoom : undefined}
        onResetZoom={() => actions.setZoom(stateKey, 1)}
        deviceId={effectiveMode === "chrome" ? s.deviceId : undefined}
        landscape={effectiveMode === "chrome" ? s.landscape : undefined}
        onDeviceChange={effectiveMode === "chrome" ? (id, land) => actions.setDevice(stateKey, id, land) : undefined}
        networkId={effectiveMode === "chrome" ? s.networkId : undefined}
        onNetworkChange={effectiveMode === "chrome" ? (id) => actions.setNetwork(stateKey, id) : undefined}
        onNavigate={(url) => {
          setPendingLogin(null);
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
          actions.navigate(stateKey, s.url);
        }}
        onVaultClick={host !== null && (effectiveMode === "local" || vaultOnThisMachine) && vaultPageOf(currentURL) !== null ? () => openPicker(effectiveMode) : undefined}
        onOpenExternal={() => openExternalURL(s.url)}
        urlHistory={urlHistory}
        onRemoveHistory={(u) => removeURLHistoryEntry(projectKey, u)}
        onClearHistory={() => clearURLHistory(projectKey)}
        find={effectiveMode === "local" ? localFind : undefined}
      />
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
      {s.userMode !== "chrome" && effectiveMode === "local" && host !== null && !getBrowseRemoteMode(host) && (
        // The server routes a private-host URL to the local iframe proxy by
        // default. This lets the user opt into the Chrome CDP viewport instead,
        // which is the only mode that offers device emulation and network
        // throttling. Outside remote-workspace mode, where there is no Chrome.
        <div className="px-3 py-1.5 bg-neutral-50/70 dark:bg-neutral-900/50 border-b border-neutral-200/50 dark:border-neutral-800/50 text-xs flex items-center gap-2" role="status" data-testid="local-mode-banner">
          <span className="text-neutral-600 dark:text-neutral-400">Rendering in the local iframe.</span>
          <button
            onClick={() => actions.setUserMode(stateKey, "chrome")}
            className="ml-auto rounded bg-neutral-600 hover:bg-neutral-700 text-white px-2 py-0.5 text-xs font-medium"
          >
            Render in Chrome
          </button>
        </div>
      )}
      {s.userMode === "chrome" && (
        <div className="px-3 py-1.5 bg-sky-50/70 dark:bg-sky-950/50 border-b border-sky-200/50 dark:border-sky-800/50 text-xs flex items-center gap-2" role="status" data-testid="chrome-mode-banner">
          <span className="text-sky-700 dark:text-sky-300 font-medium">Rendering in real Chrome (CDP)</span>
          <span className="text-neutral-600 dark:text-neutral-400">— this page loads natively via headless Chrome (remote-host egress in remote workspace mode).</span>
          <button
            onClick={() => actions.setUserMode(stateKey, null)}
            className="ml-auto rounded bg-sky-600 hover:bg-sky-700 text-white px-2 py-0.5 text-xs font-medium"
          >
            Exit Chrome mode
          </button>
        </div>
      )}
      {pendingLogin && (effectiveMode === "local" || (effectiveMode === "chrome" && vaultOnThisMachine)) && (
        // Keyed by page and username: a different login gets a fresh banner, so a
        // slow match for the previous login can never reach this one's state.
        <SaveLoginBanner key={pendingLogin.pageUrl + "\u0000" + pendingLogin.username} stateKey={stateKey} login={pendingLogin} onDone={() => setPendingLogin(null)} />
      )}
      {/* WKWebView mitigation (unverified in a live desktop repro): a scrolled
          iframe can stay in a stale tiled layer that swallows clicks outside
          the panel. Give the viewport its own compositing layer. */}
      <div className="relative flex-1 min-h-0 isolate [transform:translateZ(0)]">
        {showIframe && effectiveMode === "local" && (
          <iframe
            ref={iframeRef}
            title="Embedded browser"
            className="w-full h-full border-0 bg-white"
            sandbox="allow-scripts allow-forms allow-same-origin"
            allow=""
            onLoad={() => {
              openVaultPort();
              localFind.onFrameLoad();
            }}
            onError={() => {
              let shown = s.url;
              try {
                shown = new URL(normalizeBrowseURL(s.url)).hostname;
              } catch (e) {
                console.error("browse: iframe error for unparseable url", s.url, e);
              }
              actions.setError(
                stateKey,
                host
                  ? `Unable to load page — on remote SSH projects, “${shown}” is dialed on the remote host, not this machine. Run the server on the remote host’s port instead.`
                  : "Unable to load page — the iframe failed to load.",
              );
            }}
          />
        )}
        {showIframe && effectiveMode === "chrome" && host !== null && (
          <ChromeViewport
            stateKey={stateKey}
            browseBase={base}
            host={host}
            projectPath={projectPath}
            url={s.url}
            navSeq={s.historyIndex}
            active={active}
            onVaultCaptured={vaultOnThisMachine ? onChromeVaultCaptured : undefined}
            onVaultRequestFill={vaultOnThisMachine ? onChromeVaultRequestFill : undefined}
            vaultFillRef={vaultOnThisMachine ? chromeVaultFillRef : undefined}
          />
        )}
        {showIframe && s.loading && (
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
        {/* Local mode: the blank iframe gets the full connecting treatment.
            Chrome mode instead relies on ChromeViewport's own first-frame
            spinner — rendering both would stack two centered indicators. */}
        {showIframe && s.loading && !everLoaded && effectiveMode === "local" && (
          <div
            data-testid="browser-loading-overlay"
            className="pointer-events-none absolute inset-0 z-10 flex flex-col items-center justify-center gap-3"
          >
            <LoadingSpinner className="w-6 h-6" />
            <span className="text-xs text-muted-foreground">
              Connecting to {(() => {
                if (!s.url) return "";
                try {
                  return new URL(normalizeBrowseURL(s.url)).host;
                } catch {
                  return s.url;
                }
              })()}…
            </span>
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
      <ContextMenu
        items={localMenuItems}
        open={localMenu !== null}
        position={localMenu ?? { x: 0, y: 0 }}
        onClose={() => setLocalMenu(null)}
      />
      {localAnnotation && (
        <AnnotationPopover
          x={localAnnotation.x}
          y={localAnnotation.y}
          label={localAnnotation.selector ?? localAnnotation.label}
          canScreenshot
          busy={localAnnotation.busy}
          error={localAnnotation.error}
          onSubmit={(note, includeShot) => void submitLocalAnnotation(note, includeShot)}
          onCancel={() => {
            annotationSeq.current++;
            setLocalAnnotation(null);
          }}
        />
      )}
      <DevConsole
        consoleEvents={s.consoleEvents}
        networkEvents={s.networkEvents}
        responseBodies={s.responseBodies}
        perfMetrics={s.perfMetrics}
        perfRecording={s.perfRecording}
        perfAvailable={effectiveMode === "chrome"}
        onClearConsole={() => actions.clearConsole(stateKey)}
        onClearNetwork={() => actions.clearNetwork(stateKey)}
        onClearPerformance={() => actions.clearPerformance(stateKey)}
        dom={s.dom}
        onSelectNode={(id) => actions.selectDomNode(stateKey, id)}
        onHoverNode={(id) => actions.hoverDomNode(stateKey, id)}
        onSetPick={(on) => actions.setDomPick(stateKey, on)}
        onRefreshDom={refreshDom}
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
