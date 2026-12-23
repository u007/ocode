import { useSyncExternalStore } from "react";
import { api } from "../api/client";
import { eventBus } from "./eventBus";

/**
 * projectTabCounts — open terminal / browser tab counts per project for the
 * project list.
 *
 * Neither count can come from the live React stores: terminalStore.byProject
 * only holds projects this window opened (adoptServerList skips the rest) and
 * the browser strip is only synced with the server for the project on screen
 * (useBrowserPersistence). Both lists are shared server state, keyed by the
 * same `host::path` composite (projectTerminalsKey), so the counts are read
 * from one server call each and kept fresh by the unscoped `*_tabs_changed`
 * event every write publishes.
 *
 * One module-level snapshot per list is shared by every mounted row: fetched
 * on the first subscription, refetched on the event and on every bus
 * reconnect, dropped when the last row unmounts. A failed read keeps the last
 * snapshot (one blip must not flash every badge to zero) and is logged; a
 * project the server has never stored is simply absent and reads as 0.
 */

export type ProjectTabCounts = Record<string, number>;

const EMPTY: ProjectTabCounts = {};

type CountStore = {
  subscribe: (listener: () => void) => () => void;
  getSnapshot: () => ProjectTabCounts;
  reset: () => void;
};

function createProjectTabCounts(read: () => Promise<ProjectTabCounts>, event: string): CountStore {
  let counts: ProjectTabCounts = EMPTY;
  let offChanged: (() => void) | null = null;
  let offReconnect: (() => void) | null = null;
  let inFlight = false;
  let rerun = false;
  // Bumped by reset() so a read still in flight cannot write into the next
  // test's snapshot.
  let generation = 0;
  const listeners = new Set<() => void>();

  const notify = (): void => {
    for (const listener of listeners) listener();
  };

  const refresh = async (): Promise<void> => {
    if (inFlight) {
      // A change landed mid-read; read once more so the badge is not stale
      // until the next event.
      rerun = true;
      return;
    }
    inFlight = true;
    const gen = generation;
    try {
      const next = await read();
      if (gen !== generation) return;
      counts = next;
      notify();
    } catch (err) {
      console.error(`Failed to read ${event} counts:`, err);
    } finally {
      inFlight = false;
      if (rerun) {
        rerun = false;
        if (listeners.size > 0) void refresh();
      }
    }
  };

  const subscribe = (listener: () => void): (() => void) => {
    listeners.add(listener);
    if (!offChanged) {
      offChanged = eventBus.on(event, () => void refresh());
      offReconnect = eventBus.onReconnect(() => void refresh());
      void refresh();
    }
    return () => {
      listeners.delete(listener);
      if (listeners.size === 0 && offChanged) {
        offChanged();
        offChanged = null;
        offReconnect?.();
        offReconnect = null;
      }
    };
  };

  const getSnapshot = (): ProjectTabCounts => counts;

  const reset = (): void => {
    generation++;
    offChanged?.();
    offReconnect?.();
    offChanged = null;
    offReconnect = null;
    listeners.clear();
    counts = EMPTY;
    inFlight = false;
    rerun = false;
  };

  return { subscribe, getSnapshot, reset };
}

// A project's entry is absent once its last tab closed (the server deletes the
// key), so a missing entry is 0, never an error.

const terminalTabCounts = createProjectTabCounts(
  () => api.getTerminalTabs().then((res) => {
    const counts: ProjectTabCounts = {};
    for (const [key, entry] of Object.entries(res.projects)) counts[key] = entry.terminals.length;
    return counts;
  }),
  "terminal_tabs_changed",
);

const browserTabCounts = createProjectTabCounts(
  () => api.getBrowserTabs().then((res) => {
    const counts: ProjectTabCounts = {};
    for (const [key, entry] of Object.entries(res.projects)) counts[key] = entry.tabs.length;
    return counts;
  }),
  "browser_tabs_changed",
);

const emptySnapshot = (): ProjectTabCounts => EMPTY;

/** Open terminal tabs per project, keyed by projectTerminalsKey(path, host). */
export function useProjectTerminalTabCounts(): ProjectTabCounts {
  return useSyncExternalStore(terminalTabCounts.subscribe, terminalTabCounts.getSnapshot, emptySnapshot);
}

/** Open browser tabs per project, keyed by projectTerminalsKey(path, host). */
export function useProjectBrowserTabCounts(): ProjectTabCounts {
  return useSyncExternalStore(browserTabCounts.subscribe, browserTabCounts.getSnapshot, emptySnapshot);
}

/** Test-only: drop both snapshots and their bus subscriptions. */
export function __resetProjectTabCountsForTests(): void {
  terminalTabCounts.reset();
  browserTabCounts.reset();
}
