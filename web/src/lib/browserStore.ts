import { Store, useSelector } from "@tanstack/react-store";
import { normalizeBrowseURL } from "./browseURL";
import type { DomNode } from "./domInspector";
// Same function the client's browseSrc uses, so stored URLs and proxied URLs
// never diverge. Re-exported for existing importers of browserStore.
export { normalizeBrowseURL };

/** Routing predicate shared with the Go `hostIsLiteralPrivate`: the host of a
 *  URL is local (reverse-proxy iframe) when it is a loopback/RFC1918/CGNAT
 *  literal or a `*.localhost` name. Single-label names like "mybox" are
 *  hostnames — they route to Chrome and are blocked at egress if they resolve
 *  private (same as the Go router). Expects the host WITH its `:port` suffix
 *  and IPv6 brackets intact, exactly as `new URL(u).host` yields. */
export function isPrivateHost(host: string): boolean {
  const h = host.toLowerCase();
  if (h === "localhost" || h.endsWith(".localhost")) return true;
  if (h === "[::1]") return true;
  // Strip a port suffix: "127.0.0.1:80" → "127.0.0.1". IPv6 with port keeps
  // its brackets ("[::1]:5173" → "[::1]"); bare "::1" handled above and by
  // the bracket forms in PRIVATE_HOST_RE.
  const bare = h.replace(/:\d+$/, "");
  return privateHostRe.test(bare);
}

// Mirrors browseURL's PRIVATE_HOST_RE but accepts the port-stripped bare host.
const privateHostRe =
  /^(localhost|[^/]*\.localhost|127(?:\.\d{1,3}){3}|0\.0\.0\.0|10(?:\.\d{1,3}){3}|192\.168(?:\.\d{1,3}){2}|172\.(?:1[6-9]|2\d|3[01])(?:\.\d{1,3}){2}|\[::1\]|\[[^\]]*\])$/;

/** Composite key identifying one browser surface's state. Side panels are
 *  keyed by their host chat/terminal tab; standalone browser tabs by their
 *  own id. Mirrors the Go `stateKey` in internal/browse. */
export type StateKey = `side:${"chat" | "term"}:${string}` | `tab:${string}`;

/** A project's host for browse routing. `Project.host` is omitted for local
 *  projects, and "" is the browse layer's spelling of "this machine". */
export function projectBrowseHost(project: { host?: string }): string {
  return project.host ?? "";
}

/** Browse host of the project at `path`, or `null` when no listed project has
 *  that path (list not loaded yet, project removed). A browser surface given
 *  `null` refuses to load: an unknown project must never be treated as local,
 *  or a remote project's `localhost` page would be fetched from this machine. */
export function hostForProject(
  projects: ReadonlyArray<{ path: string; host?: string }>,
  path: string | undefined,
): string | null {
  if (path === undefined) return null;
  const project = projects.find((p) => p.path === path);
  return project ? projectBrowseHost(project) : null;
}

export interface ConsoleEvent {
  level: string; // log | info | warn | error | debug
  text: string;
  ts: number;
}

export interface ResponseBody {
  body: string;
  base64Encoded: boolean;
  truncated: boolean;
  error?: string;
}

export interface NetworkEvent {
  requestId: string;
  method: string;
  url: string;
  status: number;
  durationMs: number;
  ts: number;
  blocked?: string;
  contentType?: string;
  size?: number;
  requestHeaders?: Record<string, string>;
  responseHeaders?: Record<string, string>;
  postData?: string;
}

/** Server-authoritative navigation update (from the `browse_nav` bus event).
 *  The address bar renders ONLY this — never a page-reported URL (spoofing
 *  defense, see spec § Security model). */
export interface NavEvent {
  state_key: string;
  url: string;
  status: number;
  mode: BrowseMode;
  error?: string;
  /** Same-document navigation marker (Chrome pushState/replaceState/hashchange).
   *  Empty = full page load. Chrome-mode URLs are server-trusted by `mode`,
   *  not by this flag; same-document chrome nav updates the URL but preserves
   *  title/scroll/history so the back/forward stack is never corrupted by a
   *  guessed push/replace/traverse. */
  kind?: string;
}

/** Server-authoritative page-title update (from the `browse_title` bus
 *  event, fed by Chrome targetInfo titles). The tab strip renders this —
 *  never the address bar. `url` is the page URL from the same payload; the
 *  title applies only when it matches the surface's current URL. */
export interface TitleEvent {
  state_key: string;
  title: string;
  url?: string;
}

/** A page opened via Cmd/Ctrl+click, target="_blank", or window.open (the
 *  `browse_newtab` bus event) — a stateKey the SPA has never seen before.
 *  `project` is the owning project root when the backend knows it (opener
 *  attribution); absent/empty means unknown — the SPA files the strip entry
 *  under the active project (documented active-project-scoped fallback). */
export interface NewTabEvent {
  state_key: string;
  url: string;
  project?: string;
}

/** Rendering mode for one browser surface: local = reverse-proxy iframe
 *  (private hosts), chrome = headless-Chrome screencast (public hosts). */
export type BrowseMode = "local" | "chrome";

/** DOM inspector state for one browser surface. Display-only and per-tab: never
 *  persisted (a node id/path does not survive a reload) and cleared whenever
 *  the surface loads a different document. */
export type DomInspectStatus = "idle" | "loading" | "ready" | "error";

export interface DomInspectState {
  mode: BrowseMode;
  status: DomInspectStatus;
  error: string | null;
  root: DomNode | null;
  truncated: boolean;
  /** Selected node: the tree highlight, the annotation anchor, the copy target. */
  selectedId: string | null;
  /** Row the pointer is over in the DOM tab; the page surface outlines it. */
  hoverId: string | null;
  /** Element picker armed; the page surface owns the interaction. */
  pick: boolean;
  /** Bumped per fetch so a reply for an older page/tree is dropped. */
  gen: number;
}

export interface BrowserTabState {
  url: string; // authoritative current URL (server-driven once loaded)
  status: number; // last HTTP status (0 = loading)
  loading: boolean;
  mode: BrowseMode | null;
  error: string | null;
  history: string[];
  historyIndex: number;
  /** Load-request counter: bumped by navigate, back/forward (when they move),
   *  a shared navigation that changes url or index, and a restore. The viewport
   *  reloads on this, not on historyIndex, which stops moving at HISTORY_CAP.
   *  Page- and server-reported URL changes never bump it. In-memory only. */
  navSeq: number;
  panelOpen: boolean;
  collapsed: boolean;
  /** Reader mode: the preview fills the session area and the chat becomes a
   *  narrow right-hand column (App's readerActive gate). In-memory only. */
  reader: boolean;
  consoleEvents: ConsoleEvent[];
  networkEvents: NetworkEvent[];
  responseBodies: Record<string, ResponseBody>;
  pageTitle: string | null;
  /** Last reported vertical scroll offset (CSS px) for the current URL. */
  scrollY: number;
  /** Persisted scroll offsets keyed by normalized page URL (restore on
   *  reload, back/forward, and app restart). */
  scrollByUrl: Record<string, number>;
  perfMetrics: Record<string, number>;
  /** Live-metrics collection state (CDP Performance domain). Authoritative
   *  value arrives from the server (`perfState` on attach + toggle acks);
   *  defaults true to match the backend's enable-on-attach. Stop only pauses
   *  collection — the last snapshot is kept, never erased. */
  perfRecording: boolean;
  /** Chrome-mode page zoom (1 = 100%). Persisted per surface so a viewport
   *  remount (e.g. switching tabs, which remounts ChromeViewport by key)
   *  reapplies it instead of silently dropping back to 100%. */
  zoom: number;
  /** Chrome-mode device preset id (devicePresets.ts) or null for responsive
   *  mode, where the panel size is the viewport. Persisted per surface with
   *  the zoom, so a remount re-applies the same emulated device. */
  deviceId: string | null;
  /** Device orientation: true = landscape (width/height swapped). */
  landscape: boolean;
  /** Chrome-mode network throttling preset id (networkPresets.ts) or null for
   *  no throttling. Kept in the surface state (not written to disk), so a
   *  viewport remount reapplies the same conditions. */
  networkId: string | null;
  /** DOM inspector state (Chrome/CDP or local iframe). Never persisted. */
  dom?: DomInspectState | null;
}

interface BrowserState {
  byKey: Record<string, BrowserTabState>;
}

/** Ring-buffer caps for the in-memory telemetry lists (never persisted).
 *  Newest-relevant order: the arrays are append-ordered and the oldest
 *  entries are dropped past the cap, so consumers render the tail. */
export const CONSOLE_CAP = 1000;
export const NETWORK_CAP = 1000;
/** How many LOCAL-mode network rows keep their response body in memory. Local
 *  bodies arrive EAGERLY (a page cannot re-fetch a consumed response), so an
 *  unbounded map would retain every byte a page ever downloaded; local bodies
 *  for rows past this count are dropped and the row falls back to "Body not
 *  available". CDP bodies are fetched on demand and are not capped by this:
 *  they live as long as their row is in the ring buffer. */
export const NETWORK_BODY_CAP = 20;
/** Cap on one surface's history list. navigate() and a page's pushState both
 *  append, so a page that pushes on every route would otherwise grow it without
 *  bound. The oldest entries are dropped past the cap. */
export const HISTORY_CAP = 200;

export const browserStore = new Store<BrowserState>({ byKey: {} });

function defaultTab(persistedUrl = ""): BrowserTabState {
  persistedUrl = normalizeBrowseURL(persistedUrl);
  return {
    url: persistedUrl,
    status: 0,
    loading: false,
    mode: null,
    error: null,
    history: persistedUrl ? [persistedUrl] : [],
    historyIndex: persistedUrl ? 0 : -1,
    navSeq: 0,
    panelOpen: true,
    collapsed: false,
    reader: false,
    consoleEvents: [],
    networkEvents: [],
    responseBodies: {},
    pageTitle: null,
    scrollY: 0,
    scrollByUrl: {},
    perfMetrics: {},
    perfRecording: true,
    zoom: 1,
    deviceId: null,
    landscape: false,
    networkId: null,
    dom: null,
  };
}

function mutate(key: string, fn: (t: BrowserTabState) => BrowserTabState) {
  browserStore.setState((s) => {
    const cur = s.byKey[key];
    if (!cur) return s;
    return { byKey: { ...s.byKey, [key]: fn(cur) } };
  });
}

function cap<T>(arr: T[], limit: number): T[] {
  return arr.length > limit ? arr.slice(arr.length - limit) : arr;
}

/** Local-mode rows carry a `local-` request id (capture.js `localId`). The id is
 *  the only record of which delivery path a body took: local and CDP bodies both
 *  reach the store through `setResponseBody`. */
export function isLocalRequestId(requestId: string): boolean {
  return requestId.startsWith("local-");
}

/** Keeps a body while its row is still shown. A local body is kept only for the
 *  newest `NETWORK_BODY_CAP` local rows. A CDP body was fetched on demand for a
 *  row the user opened, and the row has no way to ask again, so it is kept
 *  until the ring buffer drops the row. Rows are the authoritative order: a body
 *  whose row is gone can never render, so it is dropped.
 *  The rows are walked newest first and only until every body is decided, so a
 *  push costs about the number of bodies, not the whole ring buffer. */
function retainBodies(
  bodies: Record<string, ResponseBody>,
  networkEvents: NetworkEvent[],
): Record<string, ResponseBody> {
  const ids = Object.keys(bodies);
  if (ids.length === 0) return bodies;
  const pendingLocal = new Set<string>();
  const pendingCdp = new Set<string>();
  for (const id of ids) {
    if (isLocalRequestId(id)) pendingLocal.add(id);
    else pendingCdp.add(id);
  }
  // A body leaves `pending` when its row is found: a CDP row at any age, a local
  // row only while the local window has room. Whatever is still pending after the
  // walk has no such row, so it is dropped. The local window is the distinct local
  // row ids among the newest NETWORK_BODY_CAP local rows; once it is full, a local
  // body not yet seen can never join it.
  const recentLocal = new Set<string>();
  for (let i = networkEvents.length - 1; i >= 0; i--) {
    if (pendingCdp.size === 0 && (pendingLocal.size === 0 || recentLocal.size >= NETWORK_BODY_CAP)) break;
    const id = networkEvents[i].requestId;
    if (!id) continue;
    if (isLocalRequestId(id)) {
      if (recentLocal.size < NETWORK_BODY_CAP) {
        recentLocal.add(id);
        pendingLocal.delete(id);
      }
    } else {
      pendingCdp.delete(id);
    }
  }
  if (pendingLocal.size === 0 && pendingCdp.size === 0) return bodies;
  const next: Record<string, ResponseBody> = {};
  for (const id of ids) {
    if (!pendingLocal.has(id) && !pendingCdp.has(id)) next[id] = bodies[id];
  }
  return next;
}

/** How a same-document page hint changed the history: "push" = pushState (adds
 *  an entry), "replace" = replaceState (overwrites the current entry),
 *  "traverse" = popstate/hashchange (the page moved to an entry it already has). */
export type PageURLKind = "push" | "replace" | "traverse";

/** Appends `url` after the current entry (dropping forward entries), keeps at
 *  most HISTORY_CAP entries, and returns the list with the new index. */
function pushHistory(history: string[], idx: number, url: string): { history: string[]; idx: number } {
  const kept = cap([...history.slice(0, idx + 1), url], HISTORY_CAP);
  return { history: kept, idx: kept.length - 1 };
}

/** Index of the entry for `url` nearest to `from` (the earlier one on a tie), or -1. */
function nearestIndex(history: string[], from: number, url: string): number {
  for (let d = 0; d < history.length; d++) {
    if (history[from - d] === url) return from - d;
    if (history[from + d] === url) return from + d;
  }
  return -1;
}

interface PageURLStep {
  tab: BrowserTabState;
  applied: { url: string; idx: number };
}

function pageURLStep(t: BrowserTabState, url: string, history: string[], idx: number): PageURLStep {
  return {
    tab: { ...t, url, history, historyIndex: idx, scrollY: t.scrollByUrl[url] ?? 0 },
    applied: { url, idx },
  };
}

/** The tab after a same-document page hint, or null when the hint is rejected or
 *  changes nothing. Pure: syncPageURL commits the returned tab. */
function applyPageURL(t: BrowserTabState, reported: string, kind: PageURLKind): PageURLStep | null {
  let next: string;
  try {
    next = normalizeBrowseURL(reported);
    if (new URL(next).origin !== new URL(t.url).origin) return null;
  } catch {
    // intentionally not logged: a hint that does not parse or has no origin is page noise, same as a cross-origin one
    return null;
  }
  if (next === t.url) return null;
  if (kind === "push") {
    const pushed = pushHistory(t.history, t.historyIndex, next);
    return pageURLStep(t, next, pushed.history, pushed.idx);
  }
  // popstate/hashchange: when the URL is an entry already recorded, select that
  // entry. Only a URL with no entry overwrites the current one.
  const known = kind === "traverse" ? nearestIndex(t.history, t.historyIndex, next) : -1;
  if (known >= 0) return pageURLStep(t, next, t.history, known);
  const history = t.history.slice();
  history[t.historyIndex] = next;
  return pageURLStep(t, next, history, t.historyIndex);
}

function dropTabState(key: StateKey): void {
  browserStore.setState((s) => {
    const next = { ...s.byKey };
    delete next[key];
    return { byKey: next };
  });
}

export const browserActions = {
  open(key: StateKey, persistedUrl = "") {
    browserStore.setState((s) => {
      if (s.byKey[key]) {
        return { byKey: { ...s.byKey, [key]: { ...s.byKey[key], panelOpen: true, collapsed: false } } };
      }
      return { byKey: { ...s.byKey, [key]: defaultTab(persistedUrl) } };
    });
  },

  /** Drops a tab's state from this client only. Used when another client closed
   *  the tab: that client already revoked the grant, so no revoke is sent here. */
  closeLocal(key: StateKey) {
    dropTabState(key);
  },

  /** `host` is the owning project's host ("" = this machine): the revoke must
   *  reach the server that minted the grant, which the SPA cannot recall after
   *  a reload. */
  close(key: StateKey, host: string) {
    dropTabState(key);
    // Best-effort server revoke; failure is non-fatal (session expires anyway).
    void revokeBrowseSession(key, host).catch((err) =>
      console.error("browse: revoke failed for", key, "on host", host || "local", err),
    );
  },

  /** Move a surface's state from one key to another when the owning tab is
   *  rekeyed (a `new-*` chat tab becoming its real session id, or `/reset-id`).
   *  Without this the side pane would detach from the session it belongs to —
   *  the old key is dropped by the store and the new key has no state, so the
   *  pane closes and its live page/scroll is lost. No-op when the source has no
   *  state, or when the destination already has some (the live target wins). */
  rekey(oldKey: StateKey, newKey: StateKey) {
    if (oldKey === newKey) return;
    browserStore.setState((s) => {
      const moved = s.byKey[oldKey];
      if (!moved || s.byKey[newKey]) return s;
      const next = { ...s.byKey, [newKey]: moved };
      delete next[oldKey];
      return { byKey: next };
    });
  },

  setCollapsed(key: StateKey, collapsed: boolean) {
    mutate(key, (t) => ({ ...t, collapsed }));
  },

  setReader(key: StateKey, reader: boolean) {
    mutate(key, (t) => ({ ...t, reader }));
  },

  navigate(key: StateKey, url: string) {
    url = normalizeBrowseURL(url);
    mutate(key, (t) => {
      const pushed = pushHistory(t.history, t.historyIndex, url);
      return { ...t, url, history: pushed.history, historyIndex: pushed.idx, navSeq: t.navSeq + 1, loading: true, error: null, pageTitle: null, scrollY: t.scrollByUrl[url] ?? 0, dom: null };
    });
  },

  /** Same-document navigation reported by the page (pushState/replaceState/
   *  popstate/hashchange). Display-untrusted: accepted only for the same
   *  origin as the surface's current URL, so a page can only choose which
   *  path of its own site the address bar shows. "push" appends a history entry,
   *  "replace" overwrites the current one, "traverse" selects the nearest
   *  existing entry for the URL (overwriting only when there is none). Never
   *  starts a load. Returns the applied {url, idx}, or null when nothing changed. */
  syncPageURL(key: StateKey, reported: string, kind: PageURLKind = "replace"): { url: string; idx: number } | null {
    const cur = browserStore.state.byKey[key];
    if (!cur) return null;
    const step = applyPageURL(cur, reported, kind);
    if (!step) return null;
    mutate(key, () => step.tab);
    return step.applied;
  },

  back(key: StateKey) {
    mutate(key, (t) => {
      if (t.historyIndex <= 0) return t;
      const url = t.history[t.historyIndex - 1];
      return { ...t, historyIndex: t.historyIndex - 1, url, navSeq: t.navSeq + 1, loading: true, pageTitle: null, scrollY: t.scrollByUrl[url] ?? 0, dom: null };
    });
  },

  forward(key: StateKey) {
    mutate(key, (t) => {
      if (t.historyIndex >= t.history.length - 1) return t;
      const url = t.history[t.historyIndex + 1];
      return { ...t, historyIndex: t.historyIndex + 1, url, navSeq: t.navSeq + 1, loading: true, pageTitle: null, scrollY: t.scrollByUrl[url] ?? 0, dom: null };
    });
  },

  /** Apply a page title (tab strip only). An empty title is an explicit
   *  clear (page removed its `<title>`): the strip falls back to the manual
   *  rename or "New tab" instead of sticking on a stale title. When the
   *  event carries a URL it must match the surface's current URL or the
   *  update is stale (closed-tab echo, pre-navigation title) and dropped —
   *  clears included. */
  setPageTitle(key: string, title: string, url?: string) {
    const clean = (title ?? "").trim() || null;
    mutate(key, (t) => {
      if (url) {
        try {
          if (normalizeBrowseURL(url) !== t.url) return t;
        } catch {
          return t;
        }
      }
      if (t.pageTitle === clean) return t;
      return { ...t, pageTitle: clean };
    });
  },

  /** Record a scroll offset for the surface's current URL (or an explicit
   *  one). The per-URL map is what survives reloads and restarts. */
  setScrollY(key: string, y: number, url?: string) {
    if (!Number.isFinite(y) || y < 0) return;
    mutate(key, (t) => {
      const at = url ?? t.url;
      if (!at) return t;
      if (t.scrollByUrl[at] === y && t.scrollY === y) return t;
      return { ...t, scrollY: y, scrollByUrl: { ...t.scrollByUrl, [at]: y } };
    });
  },

  /** Restore a persisted surface wholesale (app-restart path). */
  restoreSurface(key: string, snap: {
    url: string;
    history: string[];
    historyIndex: number;
    pageTitle: string | null;
    scrollByUrl: Record<string, number>;
  }) {
    browserStore.setState((s) => ({
      byKey: {
        ...s.byKey,
        [key]: {
          ...defaultTab(snap.url),
          // Past the previous tab's value, so a viewport already mounted for this key reloads.
          navSeq: (s.byKey[key]?.navSeq ?? 0) + 1,
          history: snap.history,
          historyIndex: snap.historyIndex,
          pageTitle: snap.pageTitle,
          scrollY: snap.scrollByUrl[snap.url] ?? 0,
          scrollByUrl: snap.scrollByUrl,
        },
      },
    }));
  },

  pushConsole(key: StateKey, ev: ConsoleEvent) {
    mutate(key, (t) => ({ ...t, consoleEvents: cap([...t.consoleEvents, ev], CONSOLE_CAP) }));
  },

  pushNetwork(key: StateKey, ev: NetworkEvent) {
    mutate(key, (t) => {
      const networkEvents = cap([...t.networkEvents, ev], NETWORK_CAP);
      return { ...t, networkEvents, responseBodies: retainBodies(t.responseBodies, networkEvents) };
    });
  },

  /** Fills the status of an existing row whose status is unknown (0, the
   *  value a withheld timing status maps to). A row that already has a status
   *  is never changed, and nothing else on the tab is touched, so a body
   *  stored under the same requestId survives. */
  fillNetworkStatus(key: StateKey, requestId: string, status: number) {
    if (!Number.isFinite(status)) return;
    mutate(key, (t) => {
      let idx = -1;
      for (let i = t.networkEvents.length - 1; i >= 0; i--) {
        if (t.networkEvents[i].requestId === requestId) {
          idx = i;
          break;
        }
      }
      if (idx < 0 || t.networkEvents[idx].status) return t;
      const networkEvents = t.networkEvents.slice();
      networkEvents[idx] = { ...networkEvents[idx], status };
      return { ...t, networkEvents };
    });
  },

  clearConsole(key: StateKey) {
    mutate(key, (t) => ({ ...t, consoleEvents: [] }));
  },

  clearNetwork(key: StateKey) {
    mutate(key, (t) => ({ ...t, networkEvents: [], responseBodies: {} }));
  },

  setResponseBody(key: StateKey, requestId: string, body: ResponseBody) {
    mutate(key, (t) => ({
      ...t,
      responseBodies: { ...t.responseBodies, [requestId]: body },
    }));
  },

  setPerformanceMetrics(key: StateKey, metrics: Record<string, number>) {
    mutate(key, (t) => ({ ...t, perfMetrics: metrics }));
  },

  setPerfRecording(key: StateKey, recording: boolean) {
    mutate(key, (t) => ({ ...t, perfRecording: recording }));
  },

  /** Apply a navigation state another client shared through the server
   *  (`browser_tabs_changed`). Only the shared fields change; console, network,
   *  zoom, status and error stay this client's own. A URL change mirrors
   *  navigate(): the surface reloads, drops the previous page title, and scrolls
   *  to this client's saved offset. Returns the same tab when nothing differs,
   *  so applying the echo of this client's own save is a no-op. */
  applySharedNavigation(
    key: StateKey,
    snap: { url: string; history: string[]; historyIndex: number; pageTitle: string | null },
  ) {
    mutate(key, (t) => {
      const sameHistory = t.history.length === snap.history.length && t.history.every((u, i) => u === snap.history[i]);
      if (
        t.url === snap.url &&
        sameHistory &&
        t.historyIndex === snap.historyIndex &&
        t.pageTitle === snap.pageTitle
      ) {
        return t;
      }
      const next: BrowserTabState = {
        ...t,
        url: snap.url,
        history: snap.history,
        historyIndex: snap.historyIndex,
        pageTitle: snap.pageTitle,
        // A url or index move is a load request; a title-only change is not.
        navSeq: t.url !== snap.url || t.historyIndex !== snap.historyIndex ? t.navSeq + 1 : t.navSeq,
      };
      if (t.url !== snap.url) {
        next.loading = true;
        next.error = null;
        next.scrollY = t.scrollByUrl[snap.url] ?? 0;
        next.dom = null;
      }
      return next;
    });
  },

  /** Persist the Chrome-mode page zoom for a surface. ChromeViewport applies
   *  this back to the live CDP target on mount and whenever it changes
   *  elsewhere (e.g. the address bar's reset button). */
  setZoom(key: StateKey, factor: number) {
    if (!Number.isFinite(factor) || factor <= 0) return;
    mutate(key, (t) => (t.zoom === factor ? t : { ...t, zoom: factor }));
  },

  /** Persist the Chrome-mode device preset (null = responsive mode) and its
   *  orientation for a surface. ChromeViewport applies it to the live CDP
   *  target on mount and whenever it changes elsewhere. */
  setDevice(key: StateKey, deviceId: string | null, landscape = false) {
    mutate(key, (t) => (t.deviceId === deviceId && t.landscape === landscape ? t : { ...t, deviceId, landscape }));
  },

  /** Set the Chrome-mode network throttling preset (null = no throttling) for
   *  a surface. ChromeViewport applies it to the live CDP target on mount and
   *  whenever it changes elsewhere. */
  setNetwork(key: StateKey, networkId: string | null) {
    mutate(key, (t) => (t.networkId === networkId ? t : { ...t, networkId }));
  },

  clearPerformance(key: StateKey) {
    mutate(key, (t) => ({ ...t, perfMetrics: {} }));
  },

  /** Start a DOM-tree fetch for this surface. Returns the generation to pass
   *  back with the reply so a slow response for an older page cannot overwrite
   *  a newer tree. */
  beginDomInspect(key: StateKey, mode: BrowseMode): number {
    const gen = (browserStore.state.byKey[key]?.dom?.gen ?? 0) + 1;
    mutate(key, (t) => ({
      ...t,
      dom: { mode, status: "loading", error: null, root: null, truncated: false, selectedId: null, hoverId: null, pick: false, gen },
    }));
    return gen;
  },

  setDomTree(key: StateKey, gen: number, tree: { root: DomNode; truncated: boolean }) {
    mutate(key, (t) => {
      if (!t.dom || t.dom.gen !== gen) return t;
      return { ...t, dom: { ...t.dom, status: "ready", error: null, root: tree.root, truncated: tree.truncated } };
    });
  },

  setDomError(key: StateKey, gen: number, error: string) {
    mutate(key, (t) => {
      if (!t.dom || t.dom.gen !== gen) return t;
      return { ...t, dom: { ...t.dom, status: "error", error, root: null, selectedId: null, hoverId: null } };
    });
  },

  selectDomNode(key: StateKey, id: string | null) {
    mutate(key, (t) => {
      if (!t.dom || t.dom.selectedId === id) return t;
      // Selecting ends the pick: the page surface must stop drawing its own
      // hover outline as soon as a node is committed.
      return { ...t, dom: { ...t.dom, selectedId: id, pick: id ? false : t.dom.pick } };
    });
  },

  hoverDomNode(key: StateKey, id: string | null) {
    mutate(key, (t) => {
      if (!t.dom || t.dom.hoverId === id) return t;
      return { ...t, dom: { ...t.dom, hoverId: id } };
    });
  },

  setDomPick(key: StateKey, on: boolean) {
    mutate(key, (t) => {
      if (!t.dom || t.dom.pick === on) return t;
      return { ...t, dom: { ...t.dom, pick: on } };
    });
  },

  /** Drop the tree and pick state (navigation, panel close, picker cancel). */
  clearDom(key: StateKey) {
    mutate(key, (t) => (t.dom === null ? t : { ...t, dom: null }));
  },

  setError(key: StateKey, error: string | null) {
    mutate(key, (t) => ({ ...t, loading: false, error }));
  },

  applyNavEvent(key: string, ev: NavEvent) {
    mutate(key, (t) => {
      const url = ev.url || t.url;
      // Chrome same-document navigation (pushState/replaceState/hashchange):
      // the page is the same document, so the URL follows the page but the
      // title, scroll and history are preserved — never treated as a full load,
      // which would blank the title and leave history stale. Trust comes from
      // ev.mode === "chrome" (server-stamped), not from ev.kind presence.
      const sameDoc = ev.mode === "chrome" && !!ev.kind;
      // Overwrite the current history entry so Back/Forward and reload land on
      // the new address. This is not a push (no extra back step) and not a
      // replace (kept at the same index) guess — just the current entry, which
      // is the only thing Chrome can't tell us and the only thing we can set
      // safely without corrupting the stack.
      let history = t.history;
      if (sameDoc) {
        const next = t.history.slice();
        next[t.historyIndex] = url;
        history = next;
      }
      return {
        ...t,
        url,
        history,
        historyIndex: t.historyIndex,
        status: ev.status,
        loading: ev.status === 0,
        mode: ev.mode,
        error: ev.error ?? null,
        pageTitle: sameDoc ? t.pageTitle : url !== t.url ? null : t.pageTitle,
        scrollY: sameDoc ? t.scrollY : url !== t.url ? (t.scrollByUrl[url] ?? 0) : t.scrollY,
        dom: sameDoc ? t.dom : url !== t.url ? null : t.dom,
      };
    });
  },
};

// revokeBrowseSession lives in client.ts; declared here to avoid a cycle at
// import time. Wired via __setRevoker from App.tsx at startup.
let revokeBrowseSession: (key: string, host: string) => Promise<void> = async () => {
  // intentionally not wired yet (startup race window only): the real revoker
  // is installed by App.tsx before any panel can close; until then the server
  // grant/cookie expires on its own.
};
export function __setRevoker(fn: (key: string, host: string) => Promise<void>) {
  revokeBrowseSession = fn;
}

/** React hook: subscribe to one surface's state. Returns undefined when the
 *  panel is closed. */
export function useBrowserTab(key: StateKey): BrowserTabState | undefined {
  return useSelector(browserStore, (s) => s.byKey[key]);
}

/** INDEX/Part 09 naming: the same selector hook under the contract name. */
export const useBrowserStore = useBrowserTab;

/** INDEX/Part 09 naming: hook-returning accessor for the action object (the
 *  actions are a stable module singleton; the hook is API-shape sugar). */
export function useBrowserActions(): typeof browserActions {
  return browserActions;
}
