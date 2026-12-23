import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import {
  __resetProjectTabCountsForTests,
  useProjectBrowserTabCounts,
  useProjectTerminalTabCounts,
} from "./projectTabCounts";

// ── Mocks ───────────────────────────────────────────────────────────────────
// The store's only client calls are getTerminalTabs / getBrowserTabs; eventBus
// is stubbed so no real SSE stream starts from a test.

const apiFake = vi.hoisted(() => ({
  terminalCalls: 0,
  browserCalls: 0,
  terminals: {} as Record<string, { terminals: { id: string }[] }>,
  browsers: {} as Record<string, { tabs: { id: string }[] }>,
  failNextBrowser: false,
  // When holdNextBrowser is set, the next browser read stays pending until
  // release() — a stand-in for a slow read a change event can land behind.
  holdNextBrowser: false,
  held: [] as Array<() => void>,
}));

vi.mock("../api/client", () => ({
  api: {
    getTerminalTabs: () => {
      apiFake.terminalCalls++;
      return Promise.resolve({ projects: apiFake.terminals });
    },
    getBrowserTabs: () => {
      apiFake.browserCalls++;
      if (apiFake.failNextBrowser) {
        apiFake.failNextBrowser = false;
        return Promise.reject(new Error("browser tabs unavailable"));
      }
      if (apiFake.holdNextBrowser) {
        apiFake.holdNextBrowser = false;
        // Snapshot at call time, like a real read of the server state then.
        const projects = apiFake.browsers;
        return new Promise((resolve) => apiFake.held.push(() => resolve({ projects })));
      }
      return Promise.resolve({ projects: apiFake.browsers });
    },
  },
}));

const busFake = vi.hoisted(() => ({
  handlers: new Map<string, Set<(env: unknown) => void>>(),
  reconnects: new Set<() => void>(),
}));

vi.mock("./eventBus", () => ({
  eventBus: {
    on: (event: string, handler: (env: unknown) => void) => {
      let set = busFake.handlers.get(event);
      if (!set) {
        set = new Set();
        busFake.handlers.set(event, set);
      }
      set.add(handler);
      return () => busFake.handlers.get(event)?.delete(handler);
    },
    onReconnect: (handler: () => void) => {
      busFake.reconnects.add(handler);
      return () => busFake.reconnects.delete(handler);
    },
  },
}));

function emit(event: string): void {
  for (const handler of busFake.handlers.get(event) ?? []) {
    handler({ event, seq: 1, data: null });
  }
}

let errorSpy: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  apiFake.terminalCalls = 0;
  apiFake.browserCalls = 0;
  apiFake.terminals = {};
  apiFake.browsers = {};
  apiFake.failNextBrowser = false;
  apiFake.holdNextBrowser = false;
  apiFake.held.length = 0;
  busFake.handlers.clear();
  busFake.reconnects.clear();
  __resetProjectTabCountsForTests();
  errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  __resetProjectTabCountsForTests();
  errorSpy.mockRestore();
});

// ── Tests ───────────────────────────────────────────────────────────────────

describe("useProjectTerminalTabCounts", () => {
  it("counts every project's terminal list, including projects this window never opened", async () => {
    apiFake.terminals = {
      "/proj": { terminals: [{ id: "t1" }, { id: "t2" }] },
      "devbox::/app": { terminals: [{ id: "t3" }] },
    };
    const { result } = renderHook(() => useProjectTerminalTabCounts());

    await waitFor(() => expect(result.current["/proj"]).toBe(2));
    expect(result.current["devbox::/app"]).toBe(1);
    // A project with no entry (its last tab closed) reads as absent, never an
    // error.
    expect(result.current["/never"]).toBeUndefined();
  });

  it("shares one server read across every mounted row and refetches on terminal_tabs_changed", async () => {
    apiFake.terminals = { "/proj": { terminals: [{ id: "t1" }] } };
    const row = renderHook(() => useProjectTerminalTabCounts());
    const rail = renderHook(() => useProjectTerminalTabCounts());
    await waitFor(() => expect(rail.result.current["/proj"]).toBe(1));
    expect(row.result.current["/proj"]).toBe(1);
    expect(apiFake.terminalCalls).toBe(1);

    apiFake.terminals = { "/proj": { terminals: [{ id: "t1" }, { id: "t2" }] } };
    act(() => emit("terminal_tabs_changed"));
    await waitFor(() => expect(row.result.current["/proj"]).toBe(2));
    expect(apiFake.terminalCalls).toBe(2);
  });

  it("drops the bus subscription when the last row unmounts", async () => {
    apiFake.terminals = { "/proj": { terminals: [{ id: "t1" }] } };
    const row = renderHook(() => useProjectTerminalTabCounts());
    const rail = renderHook(() => useProjectTerminalTabCounts());
    await waitFor(() => expect(rail.result.current["/proj"]).toBe(1));

    // One row leaving keeps the shared subscription alive for the other.
    row.unmount();
    expect(busFake.handlers.get("terminal_tabs_changed")?.size).toBe(1);
    // The last one leaving must not leak a listener (or an SSE stream).
    rail.unmount();
    expect(busFake.handlers.get("terminal_tabs_changed")?.size ?? 0).toBe(0);
    expect(busFake.reconnects.size).toBe(0);
    const calls = apiFake.terminalCalls;
    act(() => emit("terminal_tabs_changed"));
    expect(apiFake.terminalCalls).toBe(calls);
  });

  it("refetches on a bus reconnect, which may have missed an event", async () => {
    apiFake.terminals = { "/proj": { terminals: [{ id: "t1" }] } };
    const { result } = renderHook(() => useProjectTerminalTabCounts());
    await waitFor(() => expect(result.current["/proj"]).toBe(1));

    apiFake.terminals = { "/proj": { terminals: [{ id: "t1" }, { id: "t2" }] } };
    act(() => {
      for (const handler of busFake.reconnects) handler();
    });
    await waitFor(() => expect(result.current["/proj"]).toBe(2));
  });
});

describe("useProjectBrowserTabCounts", () => {
  it("counts the strip length from the shared browser state", async () => {
    apiFake.browsers = {
      "/proj": { tabs: [{ id: "b1" }, { id: "b2" }, { id: "b3" }] },
      "devbox::/app": { tabs: [{ id: "b4" }] },
    };
    const { result } = renderHook(() => useProjectBrowserTabCounts());

    await waitFor(() => expect(result.current["/proj"]).toBe(3));
    expect(result.current["devbox::/app"]).toBe(1);
  });

  it("refetches on browser_tabs_changed and drops a closed project", async () => {
    apiFake.browsers = { "/proj": { tabs: [{ id: "b1" }] } };
    const { result } = renderHook(() => useProjectBrowserTabCounts());
    await waitFor(() => expect(result.current["/proj"]).toBe(1));

    // Closing the last tab deletes the project's entry server-side.
    apiFake.browsers = {};
    act(() => emit("browser_tabs_changed"));
    await waitFor(() => expect(result.current["/proj"]).toBeUndefined());
  });

  it("re-reads once when a change event lands while a read is in flight", async () => {
    apiFake.browsers = { "/proj": { tabs: [{ id: "b1" }] } };
    apiFake.holdNextBrowser = true;
    const { result } = renderHook(() => useProjectBrowserTabCounts());
    await waitFor(() => expect(apiFake.browserCalls).toBe(1));

    // The write happens while the first read is still pending: its event must
    // not be lost (the read in flight already missed it).
    apiFake.browsers = { "/proj": { tabs: [{ id: "b1" }, { id: "b2" }] } };
    act(() => emit("browser_tabs_changed"));
    expect(apiFake.browserCalls).toBe(1);

    act(() => apiFake.held.shift()!());
    await waitFor(() => expect(apiFake.browserCalls).toBe(2));
    await waitFor(() => expect(result.current["/proj"]).toBe(2));
  });

  it("keeps the last snapshot when a read fails, and recovers on the next event", async () => {
    apiFake.browsers = { "/proj": { tabs: [{ id: "b1" }] } };
    const { result } = renderHook(() => useProjectBrowserTabCounts());
    await waitFor(() => expect(result.current["/proj"]).toBe(1));

    apiFake.failNextBrowser = true;
    act(() => emit("browser_tabs_changed"));
    await waitFor(() => expect(errorSpy).toHaveBeenCalled());
    // One transient blip must not flash the badge to zero.
    expect(result.current["/proj"]).toBe(1);

    apiFake.browsers = { "/proj": { tabs: [{ id: "b1" }, { id: "b2" }] } };
    act(() => emit("browser_tabs_changed"));
    await waitFor(() => expect(result.current["/proj"]).toBe(2));
  });
});
