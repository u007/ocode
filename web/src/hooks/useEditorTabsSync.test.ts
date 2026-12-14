import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api/client";
import type { EditorTab } from "./useEditorTabs";
import { editorTabsPayload, useEditorTabsSync } from "./useEditorTabsSync";

vi.mock("../api/client", () => ({
  api: {
    putEditorTabs: vi.fn(() => Promise.resolve()),
  },
}));

const put = vi.mocked(api.putEditorTabs);

function tab(over: Partial<EditorTab>): EditorTab {
  return {
    id: "editor-/p::a.go",
    path: "a.go",
    projectRoot: "/p",
    content: "SECRET BODY",
    originalContent: "SECRET ORIGINAL",
    isBinary: false,
    isDirty: false,
    diffVersion: 0,
    externalChange: false,
    includeInContext: false,
    baseHash: "h",
    ...over,
  };
}

describe("editorTabsPayload", () => {
  it("carries project, path, active and dirty, and never content", () => {
    const body = editorTabsPayload(
      [tab({ id: "t1", path: "a.go", isDirty: true }), tab({ id: "t2", path: "b.go", projectRoot: undefined })],
      "t1",
      "w1",
    );
    expect(body).toEqual({
      viewer_id: "w1",
      tabs: [
        { project: "/p", path: "a.go", active: true, dirty: true },
        { project: "", path: "b.go", active: false, dirty: false },
      ],
    });
    expect(JSON.stringify(body)).not.toContain("SECRET");
  });

  it("leaves out a remote tab, which belongs to its host", () => {
    const body = editorTabsPayload([tab({ id: "r1", path: "x.go", projectHost: "box" })], null, "w1");
    expect(body.tabs).toEqual([]);
  });
});

describe("useEditorTabsSync", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    put.mockClear();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("pushes on mount and again when the tab list changes", () => {
    const { rerender, unmount } = renderHook(
      ({ tabs, active }: { tabs: EditorTab[]; active: string | null }) => useEditorTabsSync(tabs, active),
      { initialProps: { tabs: [tab({ id: "t1", path: "a.go" })], active: "t1" } },
    );
    expect(put).toHaveBeenCalledTimes(1);
    expect(put.mock.calls[0][0].tabs).toEqual([{ project: "/p", path: "a.go", active: true, dirty: false }]);

    rerender({ tabs: [tab({ id: "t1", path: "a.go", isDirty: true })], active: "t1" });
    expect(put).toHaveBeenCalledTimes(2);
    expect(put.mock.calls[1][0].tabs[0].dirty).toBe(true);

    // An unchanged list does not push again.
    rerender({ tabs: [tab({ id: "t1", path: "a.go", isDirty: true })], active: "t1" });
    expect(put).toHaveBeenCalledTimes(2);
    unmount();
  });

  it("re-sends the list every 30 seconds", () => {
    const { unmount } = renderHook(() => useEditorTabsSync([tab({ id: "t1" })], "t1"));
    expect(put).toHaveBeenCalledTimes(1);
    act(() => {
      vi.advanceTimersByTime(30_000);
    });
    expect(put).toHaveBeenCalledTimes(2);
    expect(put.mock.calls[1][0]).toEqual(put.mock.calls[0][0]);
    unmount();
  });

  it("pushes an empty list when the last tab closes", () => {
    const { rerender, unmount } = renderHook(
      ({ tabs }: { tabs: EditorTab[] }) => useEditorTabsSync(tabs, null),
      { initialProps: { tabs: [tab({ id: "t1" })] } },
    );
    rerender({ tabs: [] });
    expect(put).toHaveBeenLastCalledWith(expect.objectContaining({ tabs: [] }));
    unmount();
  });

  it("clears the window on unmount", () => {
    const { unmount } = renderHook(() => useEditorTabsSync([tab({ id: "t1" })], "t1"));
    const viewer = put.mock.calls[0][0].viewer_id;
    unmount();
    expect(put).toHaveBeenLastCalledWith({ viewer_id: viewer, tabs: [] });
  });

  it("uses one stable viewer id, shaped for the server", () => {
    const { rerender, unmount } = renderHook(() => useEditorTabsSync([tab({ id: "t1" })], "t1"));
    rerender();
    const ids = new Set(put.mock.calls.map((c) => c[0].viewer_id));
    expect(ids.size).toBe(1);
    const [id] = [...ids];
    expect(id).toMatch(/^[A-Za-z0-9_-]{1,64}$/);
    unmount();
  });

  it("logs a failed push instead of throwing", async () => {
    put.mockImplementationOnce(() => Promise.reject(new Error("offline")));
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { unmount } = renderHook(() => useEditorTabsSync([tab({ id: "t1" })], "t1"));
    await act(async () => {
      await Promise.resolve();
    });
    expect(warn).toHaveBeenCalledWith("editor tabs sync: PUT failed", { error: "offline" });
    unmount();
  });
});
