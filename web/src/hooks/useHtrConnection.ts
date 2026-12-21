import { useEffect, useRef, useState } from "react";
import { api, type HtrTab } from "../api/client";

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

/** Poll the htrcli daemon status + tab list for the active project.
 *
 *  `host` selects a registered remote host (the project's own server);
 *  undefined or "" polls this machine's server; `null` (the owning project
 *  is not known) polls nothing and stays idle. A disconnected daemon (HTR off,
 *  no bearer) yields an empty connection — never an error render: the tab
 *  strip must stay quiet about a feature the user never turned on.
 *
 *  Changing `host` (a project switch) clears the previous host's snapshot
 *  immediately and re-polls at once — otherwise the old machine's tab list
 *  could badge a same-URL tab with the wrong daemon's id for up to one poll
 *  interval. Polls pause while the document is hidden (WKWebView caps
 *  concurrent requests per origin, so a background tab must not hold a slot)
 *  and refresh once when the document becomes visible again, so the badge
 *  does not lag a full interval after a hidden spell. The tab list is only
 *  fetched while the daemon reports running. Errors log at debug level and
 *  de-escalate the badge to disconnected until the next poll. */
export function useHtrConnection(host?: string | null): HtrConnection {
  // Poll key. `null` = the owning project is not known yet: nothing is read
  // and the connection stays idle, never falling back to this machine. "" and
  // undefined both mean this machine.
  const key = host === null ? null : host || undefined;
  const [conn, setConn] = useState<HtrConnection>(idle);
  // Guards the "log only on transition" rule against a poll storm: first
  // failure logs once, recovery logs once, steady-state polls stay silent.
  const failureLoggedRef = useRef(false);
  const prevHostRef = useRef(key);

  // Project switch: drop the previous host's snapshot synchronously during
  // render so no frame ever badges a tab with the wrong daemon's id.
  if (prevHostRef.current !== key) {
    prevHostRef.current = key;
    if (conn !== idle) setConn(idle);
  }

  useEffect(() => {
    // Unknown project: no reads, no interval, no visibility listener.
    if (key === null) return;
    let cancelled = false;
    const refresh = async () => {
      if (document.hidden) return;
      try {
        const status = await api.getHtrStatus(key);
        if (cancelled) return;
        let tabs: HtrTab[] = [];
        if (status.running) {
          const listed = await api.listHtrTabs(key);
          if (cancelled) return;
          tabs = [...(listed.tabs ?? [])].sort((a, b) => a.id - b.id);
        }
        if (failureLoggedRef.current) {
          failureLoggedRef.current = false;
          console.debug("htr: daemon re-reads succeeded");
        }
        const next: HtrConnection = { connected: status.running, tabs };
        setConn((prev) => (sameConnection(prev, next) ? prev : next));
      } catch (err) {
        if (!failureLoggedRef.current) {
          failureLoggedRef.current = true;
          console.debug(
            "htr: daemon read failed (badge stays dark until the next poll):",
            err instanceof Error ? err.message : String(err),
          );
        }
        if (!cancelled) setConn(idle);
      }
    };
    void refresh();
    const id = setInterval(() => void refresh(), HTR_TAB_POLL_MS);
    const onVisible = () => {
      if (!document.hidden) void refresh();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      cancelled = true;
      clearInterval(id);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [key]);

  return conn;
}
