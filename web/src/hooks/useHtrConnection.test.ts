import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import {
  __resetHtrSharedForTests,
  htrBadgeHost,
  matchHtrTab,
  useHtrConnection,
} from "./useHtrConnection";
import { __resetRemoteReadGatesForTests } from "../lib/remoteHostGate";
import type { HtrTab } from "../api/client";

function tab(id: number, url: string, active = false, origin?: string): HtrTab {
  return { id, url, title: "", active, browser: "chrome", ...(origin ? { origin } : {}) };
}

describe("matchHtrTab", () => {
  it("returns null for an empty URL or an empty daemon list", () => {
    expect(matchHtrTab("", [tab(1, "https://example.com/")])).toBeNull();
    expect(matchHtrTab("https://example.com/", [])).toBeNull();
  });

  it("returns null when no daemon tab carries the URL", () => {
    expect(matchHtrTab("https://example.com/", [tab(1, "https://other.example/")])).toBeNull();
  });

  it("returns the unique exact-URL match", () => {
    const tabs = [tab(7, "https://example.com/"), tab(8, "https://other.example/")];
    expect(matchHtrTab("https://example.com/", tabs)?.id).toBe(7);
  });

  it("prefers the daemon's active tab among exact-URL duplicates", () => {
    const tabs = [
      tab(7, "https://example.com/"),
      tab(9, "https://example.com/", true),
    ];
    expect(matchHtrTab("https://example.com/", tabs)?.id).toBe(9);
  });

  it("falls back to the first duplicate when none is active", () => {
    const tabs = [tab(7, "https://example.com/"), tab(9, "https://example.com/")];
    expect(matchHtrTab("https://example.com/", tabs)?.id).toBe(7);
  });

  it("prefers an ocode-origin tab over a same-URL standalone tab", () => {
    const tabs = [
      tab(7, "https://example.com/", true),
      tab(9, "https://example.com/", false, "ocode"),
    ];
    expect(matchHtrTab("https://example.com/", tabs)?.id).toBe(9);
  });

  it("falls back to any tab when no ocode-origin tab matches", () => {
    const tabs = [
      tab(7, "https://example.com/", true),
      tab(9, "https://other.example/", false, "ocode"),
    ];
    expect(matchHtrTab("https://example.com/", tabs)?.id).toBe(7);
  });
});

const hoisted = vi.hoisted(() => ({
  getHtrStatus: vi.fn(async (_host?: string) => ({ enabled: true, running: true })),
  listHtrTabs: vi.fn(async (_host?: string): Promise<{ tabs: HtrTab[]; error?: string }> => ({ tabs: [] })),
}));

vi.mock("../api/client", () => ({
  api: {
    getHtrStatus: (host?: string) => hoisted.getHtrStatus(host),
    listHtrTabs: (host?: string) => hoisted.listHtrTabs(host),
  },
}));

describe("htrBadgeHost", () => {
  it("keeps null as no-poll and maps every known project to this machine", () => {
    expect(htrBadgeHost(null)).toBeNull();
    expect(htrBadgeHost("")).toBeUndefined();
    expect(htrBadgeHost("devbox")).toBeUndefined();
  });
});

describe("useHtrConnection", () => {
  beforeEach(() => {
    __resetHtrSharedForTests();
    __resetRemoteReadGatesForTests();
    hoisted.getHtrStatus.mockReset();
    hoisted.listHtrTabs.mockReset();
    // Local daemon: tab 42 on example.com. Remote daemon: tab 7 on the same URL.
    hoisted.getHtrStatus.mockImplementation(async (_host?: string) => ({ enabled: true, running: true }));
    hoisted.listHtrTabs.mockImplementation(async (host?: string) =>
      host === "devbox"
        ? { tabs: [tab(7, "https://example.com/")] }
        : { tabs: [tab(42, "https://example.com/")] },
    );
  });

  it("polls the local daemon by default", async () => {
    const { result } = renderHook(() => useHtrConnection());
    await waitFor(() => expect(result.current.connected).toBe(true));
    expect(result.current.tabs.map((t) => t.id)).toEqual([42]);
    expect(hoisted.getHtrStatus).toHaveBeenCalledWith(undefined);
  });

  it("shares one fetch across two mounted hooks for the same host", async () => {
    const a = renderHook(() => useHtrConnection());
    const b = renderHook(() => useHtrConnection());
    await waitFor(() => expect(a.result.current.connected).toBe(true));
    await waitFor(() => expect(b.result.current.connected).toBe(true));
    expect(b.result.current.tabs.map((t) => t.id)).toEqual([42]);
    // One shared poll, not one per hook: a second mount must not re-read.
    expect(hoisted.getHtrStatus).toHaveBeenCalledTimes(1);
    expect(hoisted.listHtrTabs).toHaveBeenCalledTimes(1);
    a.unmount();
    b.unmount();
  });

  it("stays dark and skips the tab list when HTR is disabled but a daemon answers", async () => {
    hoisted.getHtrStatus.mockResolvedValue({ enabled: false, running: true });
    const { result } = renderHook(() => useHtrConnection());
    await waitFor(() => expect(hoisted.getHtrStatus).toHaveBeenCalled());
    expect(result.current.connected).toBe(false);
    expect(result.current.tabs).toEqual([]);
    expect(hoisted.listHtrTabs).not.toHaveBeenCalled();
  });

  it("de-escalates to disconnected and logs when the tab list errors", async () => {
    const debug = vi.spyOn(console, "debug").mockImplementation(() => {});
    hoisted.listHtrTabs.mockResolvedValue({ tabs: [], error: "daemon unreachable" });
    const { result } = renderHook(() => useHtrConnection());
    await waitFor(() => expect(hoisted.listHtrTabs).toHaveBeenCalled());
    expect(result.current.connected).toBe(false);
    expect(result.current.tabs).toEqual([]);
    expect(debug.mock.calls.some((c) => String(c[1] ?? "").includes("daemon unreachable"))).toBe(true);
    debug.mockRestore();
  });

  it("clears the previous host's snapshot on a project switch and re-polls at once", async () => {
    let host: string | undefined;
    const { result, rerender } = renderHook(() => useHtrConnection(host));
    await waitFor(() => expect(result.current.tabs.map((t) => t.id)).toEqual([42]));

    // Switch to a remote project: the stale local snapshot (tab 42) must not
    // survive even one render, let alone until the next 5s poll.
    host = "devbox";
    rerender();
    expect(result.current.connected).toBe(false);
    expect(result.current.tabs).toEqual([]);

    await waitFor(() => expect(result.current.tabs.map((t) => t.id)).toEqual([7]));
    expect(hoisted.getHtrStatus).toHaveBeenLastCalledWith("devbox");
    expect(hoisted.listHtrTabs).toHaveBeenCalledWith("devbox");
  });

  it("never requests the tab list while the daemon is off", async () => {
    hoisted.getHtrStatus.mockResolvedValue({ enabled: true, running: false });
    const { result } = renderHook(() => useHtrConnection());
    await waitFor(() => expect(hoisted.getHtrStatus).toHaveBeenCalled());
    expect(result.current.connected).toBe(false);
    expect(result.current.tabs).toEqual([]);
    expect(hoisted.listHtrTabs).not.toHaveBeenCalled();
  });

  it("refreshes once when the document becomes visible again", async () => {
    hoisted.listHtrTabs.mockResolvedValue({ tabs: [tab(42, "https://example.com/")] });
    const { result } = renderHook(() => useHtrConnection());
    await waitFor(() => expect(result.current.connected).toBe(true));
    const callsBefore = hoisted.getHtrStatus.mock.calls.length;

    // Daemon tab closed while hidden: polls were paused, so the snapshot is
    // stale until visibility returns.
    hoisted.listHtrTabs.mockResolvedValue({ tabs: [] });
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await waitFor(() => expect(hoisted.getHtrStatus.mock.calls.length).toBeGreaterThan(callsBefore));
    await waitFor(() => expect(result.current.tabs).toEqual([]));
  });

  it("makes no API calls and stays disconnected when the host is unknown (null)", async () => {
    const { result } = renderHook(() => useHtrConnection(null));
    // Let any scheduled poll run its course before asserting none happened.
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(hoisted.getHtrStatus).not.toHaveBeenCalled();
    expect(hoisted.listHtrTabs).not.toHaveBeenCalled();
    expect(result.current.connected).toBe(false);
    expect(result.current.tabs).toEqual([]);
  });

  it("treats an empty host as this machine", async () => {
    const { result } = renderHook(() => useHtrConnection(""));
    await waitFor(() => expect(result.current.tabs.map((t) => t.id)).toEqual([42]));
    expect(hoisted.getHtrStatus).toHaveBeenLastCalledWith(undefined);
  });

  it("clears a remote snapshot when the project becomes unknown (null)", async () => {
    let host: string | null = "devbox";
    const { result, rerender } = renderHook(() => useHtrConnection(host));
    await waitFor(() => expect(result.current.tabs.map((t) => t.id)).toEqual([7]));

    host = null;
    rerender();
    expect(result.current.connected).toBe(false);
    expect(result.current.tabs).toEqual([]);
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(hoisted.getHtrStatus).toHaveBeenCalledTimes(1);
  });
});
