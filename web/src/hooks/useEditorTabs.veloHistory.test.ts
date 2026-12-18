import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api/client";
import { useEditorTabs } from "./useEditorTabs";
import { __resetDraftGuardForTests } from "../lib/editorDraftGuard";

vi.mock("../api/client", () => ({
  api: {
    saveFileContent: vi.fn(),
    checkFileAccess: vi.fn(),
    downloadCloudConnector: vi.fn(),
    writeCloudConnector: vi.fn(async () => undefined),
  },
  apiPath: (p: string) => p,
  authHeaders: () => ({}),
}));

beforeEach(() => {
  window.localStorage.clear();
  __resetDraftGuardForTests();
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ content: "hello" }),
    }),
  );
  vi.clearAllMocks();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("useEditorTabs velo history tabs", () => {
  it("opens a read-only history tab with its own id and no fetch", async () => {
    const { result } = renderHook(() => useEditorTabs());
    act(() => {
      result.current.openVeloHistory("/a/b.txt");
    });

    expect(result.current.activeEditorTabId).toBe("velo-history-/a/b.txt");
    const tab = result.current.editorTabs[0];
    expect(tab.kind).toBe("velo-history");
    expect(tab.path).toBe("/a/b.txt");
    expect(tab.content).toBe("");
    expect(tab.includeInContext).toBe(false);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("coexists with the file's editor tab, never saves, and never attaches to context", async () => {
    const { result } = renderHook(() => useEditorTabs());
    act(() => {
      result.current.openVeloHistory("/a/b.txt");
    });
    await act(async () => {
      await result.current.handleOpenFile("/a/b.txt");
    });

    expect(result.current.editorTabs).toHaveLength(2);
    const history = result.current.editorTabs.find((t) => t.kind === "velo-history");
    const file = result.current.editorTabs.find((t) => !t.kind);
    expect(history).toBeDefined();
    expect(file).toBeDefined();
    expect(history!.id).not.toBe(file!.id);

    await act(async () => {
      await result.current.saveEditorTab(history!.id);
    });
    expect(api.saveFileContent).not.toHaveBeenCalled();

    act(() => {
      result.current.toggleIncludeInContext(history!.id);
    });
    expect(result.current.editorTabs.find((t) => t.id === history!.id)!.includeInContext).toBe(false);
  });

  it("focuses the existing history tab instead of opening a duplicate", () => {
    const { result } = renderHook(() => useEditorTabs());
    act(() => {
      result.current.openVeloHistory("/a/b.txt");
    });
    act(() => {
      result.current.openVeloHistory("/a/b.txt");
    });
    expect(result.current.editorTabs).toHaveLength(1);
  });

  it("persists and restores the history tab kind without reloading it as a file", async () => {
    const first = renderHook(() => useEditorTabs());
    act(() => {
      first.result.current.openVeloHistory("/a/b.txt");
    });
    await waitFor(() =>
      expect(window.localStorage.getItem("ocode.ui.editorTabs.v1") ?? "").toContain("velo-history"),
    );
    first.unmount();

    vi.clearAllMocks();
    const second = renderHook(() => useEditorTabs());
    await waitFor(() => expect(second.result.current.editorTabs).toHaveLength(1));
    const tab = second.result.current.editorTabs[0];
    expect(tab.kind).toBe("velo-history");
    expect(tab.id).toBe("velo-history-/a/b.txt");
    expect(tab.path).toBe("/a/b.txt");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("keeps the history tab open when its file is deleted, while closing the file tab", async () => {
    const { result } = renderHook(() => useEditorTabs());
    act(() => {
      result.current.openVeloHistory("/a/b.txt");
    });
    await act(async () => {
      await result.current.handleOpenFile("/a/b.txt");
    });
    expect(result.current.editorTabs).toHaveLength(2);

    act(() => {
      result.current.closeTabsForPaths(["/a/b.txt"]);
    });
    await waitFor(() => expect(result.current.editorTabs).toHaveLength(1));
    expect(result.current.editorTabs[0].kind).toBe("velo-history");
    expect(result.current.editorTabs[0].path).toBe("/a/b.txt");
  });

  it("renames a history tab with a kind-aware id", () => {
    const { result } = renderHook(() => useEditorTabs());
    act(() => {
      result.current.openVeloHistory("/proj/a.txt", "/proj");
    });
    act(() => {
      result.current.renameTabPath("/proj/a.txt", "/proj/b.txt", "/proj");
    });
    const tab = result.current.editorTabs[0];
    expect(tab.path).toBe("/proj/b.txt");
    expect(tab.id).toBe("velo-history-/proj::/proj/b.txt");
    expect(tab.kind).toBe("velo-history");
  });

  it("clears the active editor context and ignores selection changes on a history tab", async () => {
    const { result } = renderHook(() => useEditorTabs());
    await act(async () => {
      await result.current.handleOpenFile("/a/b.txt");
    });
    act(() => {
      result.current.handleSelectionChange({ startLine: 1, endLine: 2 });
    });
    await waitFor(() => expect(result.current.activeEditorContext?.path).toBe("/a/b.txt"));

    act(() => {
      result.current.openVeloHistory("/a/b.txt");
    });
    await waitFor(() => expect(result.current.activeEditorContext).toBeNull());

    act(() => {
      result.current.handleSelectionChange({ startLine: 3, endLine: 4 });
    });
    expect(result.current.activeEditorContext).toBeNull();
  });
});
