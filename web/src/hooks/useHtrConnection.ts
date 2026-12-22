import { useCallback, useSyncExternalStore } from "react";
import { api, type HtrTab } from "../api/client";
import { periodicRemoteRead } from "../lib/remoteHostGate";

/** How often the tab bar re-reads the htrcli daemon. The daemon's tab list
 *  changes on navigation and on external browser opens/closes; 5s keeps the
 *  pill badge fresh without a standing query per render. */
export const HTR_TAB_POLL_MS = 5_000;

export interface HtrConnection {
  /** The daemon answered and is running (or its tab list answered). */
  connected: boolean;
  /** Daemon tabs, sorted by id for stable rendering. Empty when disconnected. */
  tabs: HtrTab[];
}

/** Match an embedded browser tab's URL to the daemon tab it is connected as.
 *  Embedded tabs carry ocode's own state keys; daemon tabs carry numeric ids.
 *  Tabs the daemon stamped with origin "ocode" (ocode's managed Chrome) are
 *  searched first; only when none of them matches does the search fall back
 *  to every tab. Within the chosen pool an exact-URL match wins, and among
 *  exact-URL duplicates the daemon's active tab wins. Returns the daemon
 *  tab, or null when this page is not in the daemon list.
 *
 *  shortcut: URL is still a heuristic identity within the pool, not a proof.
 *  The origin gate removes the cross-browser false match (the same page open
 *  in the user's own Chrome), but two ocode-owned tabs on one URL still share
 *  the match, and a proxied iframe URL will never match — the badge then
 *  simply stays dark. Upgrade path: have the server stamp the daemon tab id
 *  onto the NavEvent (CDP target id → daemon id) instead of matching here. */
export function matchHtrTab(url: string, tabs: HtrTab[]): HtrTab | null {
  if (!url || tabs.length === 0) return null;
  const pick = (pool: HtrTab[]): HtrTab | null => {
    const matches = pool.filter((t) => t.url === url);
    if (matches.length === 0) return null;
    if (matches.length === 1) return matches[0];
    return matches.find((t) => t.active) ?? matches[0];
  };
  return pick(tabs.filter((t) => t.origin === "ocode")) ?? pick(tabs);
}

const idle: HtrConnection = { connected: false, tabs: [] };

function sameConnection(a: HtrConnection, b: HtrConnection): boolean {
  if (a.connected !== b.connected) return false;
  if (a.tabs.length !== b.tabs.length) return false;
  for (let i = 0; i < a.tabs.length; i++) {
    const x = a.tabs[i];
    const y = b.tabs[i];
    if (x.id !== y.id || x.url !== y.url || x.active !== y.active || x.origin !== y.origin) return false;
  }
  return true;
}

/** The poll argument for a surface owned by `host`.
 *
 *  A remote project (SSH/WSL) is driven by THIS machine's daemon: the remote
 *  host's browser tool reaches the client's browser through the `ssh -R`
 *  forward (`wireRemoteHTRSurfaces`), with a token resolved at remote boot —
 *  the remote server's own status handler resolves that host's shared-daemon
 *  config instead and would report its own (host-local) daemon, which is a
 *  different daemon from the one driving the tabs. So a remote project's
 *  badge polls this machine's daemon (no host), exactly like a local one.
 *  The remote server's own `HandleListHTRTabs` stays correct for Settings,
 *  which is server-scoped.
 *
 *  `null` (owning project unknown) must stay `null`: the hook then polls
 *  nothing instead of falling back to this machine — treating an unknown
 *  project as local would badge it with this machine's daemon tabs. */
export function htrBadgeHost(host: string | null): string | null | undefined {
  return host === null ? null : undefined;
}

// ─── Shared per-host snapshot ──────────────────────────────────────────────
//
// Every mounted surface (tab bar, each BrowserPanel) used to run its own 5s
// poll, so N activated browser tabs meant N concurrent daemon reads against
// WKWebView's ~6-connection budget. Instead there is ONE snapshot per poll
// key, reference-counted: the first subscriber starts the single interval,
// the last unsubscribe stops it. Subscribers read it through
// useSyncExternalStore, so an unchanged snapshot (field-wise compare) never
// re-renders anyone.

type Snapshot = HtrConnection;

interface SharedEntry {
  snapshot: Snapshot;
  listeners: Set<() => void>;
  timer: ReturnType<typeof setInterval> | null;
  inFlight: boolean;
  failureLogged: boolean;
}

const shared = new Map<string, SharedEntry>();

function entryFor(key: string): SharedEntry {
  let e = shared.get(key);
  if (!e) {
    e = {
      snapshot: idle,
      listeners: new Set(),
      timer: null,
      inFlight: false,
      failureLogged: false,
    };
    shared.set(key, e);
  }
  return e;
}

function publish(key: string, next: Snapshot): void {
  const e = shared.get(key);
  if (!e || sameConnection(e.snapshot, next)) return;
  e.snapshot = next;
  for (const fn of [...e.listeners]) fn();
}

/** One daemon read for `key`. Skipped while a read is already in flight (no
 *  pile-up behind a slow daemon) and while the document is hidden.
 *
 *  status.enabled is honoured: with HTR turned off in settings the badge
 *  stays dark even if a stray daemon is answering. A `listed.error` (daemon
 *  unreachable from the server's side) de-escalates to disconnected and logs
 *  once at debug, like a thrown read.
 *
 *  Remote reads go through periodicRemoteRead: one at a time per host, a
 *  502 opens the 2-minute retry window, and a 503 "still connecting" is a
 *  skipped read that keeps the last snapshot. In production the badge never
 *  passes a host (htrBadgeHost maps every known project to this machine's
 *  daemon — see its note), so the remote gate is defence-in-depth for a
 *  future host-scoped caller, not a live path. */
async function refresh(key: string): Promise<void> {
  const e = shared.get(key);
  if (!e || e.inFlight || document.hidden) return;
  e.inFlight = true;
  const host = key === "" ? undefined : key;
  const subject = `htr:${key || "local"}`;
  try {
    const read = await periodicRemoteRead(host, subject, async () => {
      const status = await api.getHtrStatus(host);
      if (!status.enabled || !status.running) {
        return { connected: false, tabs: [] as HtrTab[] };
      }
      const listed = await api.listHtrTabs(host);
      if (listed.error) {
        // The daemon could not be queried from the server: same visible
        // outcome as a failed read. Log it (once per failure spell) instead
        // of dropping the reason silently.
        if (!e.failureLogged) {
          e.failureLogged = true;
          console.debug(
            "htr: daemon tab list failed (badge stays dark until the next poll):",
            listed.error,
          );
        }
        return { connected: false, tabs: [] as HtrTab[] };
      }
      return {
        connected: true,
        tabs: [...(listed.tabs ?? [])].sort((a, b) => a.id - b.id),
      };
    });
    // null: the host is in its retry window or still connecting — keep the
    // last snapshot (badge unchanged) rather than flickering dark.
    if (read === null) return;
    if (e.failureLogged) {
      e.failureLogged = false;
      console.debug("htr: daemon re-reads succeeded");
    }
    publish(key, read.value);
  } catch (err) {
    if (!e.failureLogged) {
      e.failureLogged = true;
      console.debug(
        "htr: daemon read failed (badge stays dark until the next poll):",
        err instanceof Error ? err.message : String(err),
      );
    }
    publish(key, idle);
  } finally {
    e.inFlight = false;
  }
}

function subscribe(key: string, onStoreChange: () => void): () => void {
  installVisibilityRefresh();
  const e = entryFor(key);
  e.listeners.add(onStoreChange);
  if (e.listeners.size === 1) {
    void refresh(key);
    e.timer = setInterval(() => void refresh(key), HTR_TAB_POLL_MS);
  }
  return () => {
    e.listeners.delete(onStoreChange);
    if (e.listeners.size === 0) {
      if (e.timer) clearInterval(e.timer);
      e.timer = null;
      // Forget the entry so a later subscriber starts from idle, never from a
      // stale host's snapshot. An in-flight read checks `shared.get(key)`
      // before publishing and finds nothing.
      shared.delete(key);
    }
  };
}

function getSnapshot(key: string): Snapshot {
  return shared.get(key)?.snapshot ?? idle;
}

/** Poll the htrcli daemon status + tab list for the surface's project.
 *
 *  `host` is the owning project's browse host: `null` (project not known)
 *  polls nothing and stays idle; `""`/undefined is this machine. Pass the
 *  result of `htrBadgeHost(host)` — for a remote project that is this
 *  machine's daemon (see above), never the remote server's own.
 *
 *  All surfaces for one poll key share a single snapshot and a single poll
 *  (see the shared-store note above): no interval runs per panel, no read
 *  overlaps another, and polls pause while the document is hidden. A
 *  disconnected daemon (HTR off, no bearer) yields an empty connection —
 *  never an error render: the tab strip must stay quiet about a feature the
 *  user never turned on. */
export function useHtrConnection(host?: string | null): HtrConnection {
  const key = host === null ? null : host || "";
  // Stable subscribe/getSnapshot identities per key: without useCallback a
  // fresh subscribe function each render makes React tear down and rebuild
  // the subscription every render — dropping the refcount to zero deletes
  // the entry and fires an immediate read on every render.
  const subscribeKey = useCallback(
    (onStoreChange: () => void) => {
      if (key === null) return () => {};
      return subscribe(key, onStoreChange);
    },
    [key],
  );
  const getKeySnapshot = useCallback(
    () => (key === null ? idle : getSnapshot(key)),
    [key],
  );
  return useSyncExternalStore(subscribeKey, getKeySnapshot, () => idle);
}

// Visibility refresh: one listener per shared key would multiply with panels,
// so a single module-level listener refreshes every live snapshot when the
// document becomes visible again. Installed lazily on first subscription.
let visibilityInstalled = false;
function installVisibilityRefresh(): void {
  if (visibilityInstalled) return;
  visibilityInstalled = true;
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) return;
    for (const key of [...shared.keys()]) void refresh(key);
  });
}
/** Test hook: forget every shared snapshot and stop every poll, so one test
 *  can never read another test's daemon state. Pair with
 *  `__resetRemoteReadGatesForTests` in beforeEach. */
export function __resetHtrSharedForTests(): void {
  for (const e of shared.values()) {
    if (e.timer) clearInterval(e.timer);
  }
  shared.clear();
}
