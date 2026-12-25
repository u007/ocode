import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api/client";
import { useEditorTabs } from "./useEditorTabs";

// checkFileAccess is the real client method, so its request goes through the
// global fetch mock below and the tests can answer /api/files/access directly.
vi.mock("../api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/client")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      saveFileContent: vi.fn(),
      grantFilePath: vi.fn(),
    },
    apiPath: (p: string) => p,
    authHeaders: () => ({}),
  };
});

const grantFilePath = api.grantFilePath as unknown as ReturnType<typeof vi.fn>;

// stubFetch answers /api/files/access with the given verdict and every other
// URL with file content.
function stubFetch(access: { ok: true } | { ok: false; error: string }) {
  const fetchMock = vi.fn(async (url: string) => {
    if (url.includes("/api/files/access")) {
      if (access.ok) {
        return { ok: true, status: 200, json: async () => ({ ok: true }) };
      }
      return { ok: false, status: 400, statusText: "Bad Request", json: async () => ({ error: access.error }) };
    }
    return { ok: true, status: 200, json: async () => ({ content: "hello" }) };
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

beforeEach(() => {
  window.localStorage.clear();
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ content: "hello" }),
    }),
  );
  grantFilePath.mockReset();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

// failingContent answers every request with a refusal, the way the server
// answers a folder (or a missing path) on the content endpoint.
function failingContent(error: string) {
  const fetchMock = vi.fn(async () => ({
    ok: false,
    status: 400,
    statusText: "Bad Request",
    json: async () => ({ error }),
  }));
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

describe("useEditorTabs — out-of-project files", () => {
  it("opens an absolute file outside the project in place, with no grant", async () => {
    stubFetch({ ok: true });
    const { result } = renderHook(() => useEditorTabs());

    let ok = false;
    await act(async () => {
      ok = await result.current.openOutsideProject("/Users/x/Downloads/notes.md", undefined, "/Users/x/proj");
    });

    expect(ok).toBe(true);
    expect(grantFilePath).not.toHaveBeenCalled();
    expect(result.current.editorTabs).toHaveLength(1);
    expect(result.current.editorTabs[0].path).toBe("/Users/x/Downloads/notes.md");
    expect(result.current.editorTabs[0].projectRoot).toBe("/Users/x/proj");
  });

  it("re-roots the tree on a folder: the direct open fails and the grant names the folder", async () => {
    failingContent("is a directory");
    grantFilePath.mockResolvedValue({ root: "/Users/x/Downloads", path: "/Users/x/Downloads", granted: true, roots: ["/Users/x/Downloads"] });
    const openFolder = vi.fn();
    window.addEventListener("ocode:open-folder", openFolder);
    const { result } = renderHook(() => useEditorTabs());

    let ok = false;
    try {
      await act(async () => {
        ok = await result.current.openOutsideProject("/Users/x/Downloads", "ssh-box", "/Users/x/proj");
      });
    } finally {
      window.removeEventListener("ocode:open-folder", openFolder);
    }

    expect(ok).toBe(true);
    expect(grantFilePath).toHaveBeenCalledWith("/Users/x/Downloads", "ssh-box");
    expect(openFolder).toHaveBeenCalledTimes(1);
    expect((openFolder.mock.calls[0][0] as CustomEvent).detail).toMatchObject({
      root: "/Users/x/Downloads",
      host: "ssh-box",
      projectPath: "/Users/x/proj",
    });
    expect(result.current.editorTabs).toHaveLength(0);
  });

  it("returns false and opens no tab when the path is neither a readable file nor a folder", async () => {
    failingContent("no such file");
    grantFilePath.mockRejectedValue(new Error("no such file"));
    const { result } = renderHook(() => useEditorTabs());

    let ok = true;
    await act(async () => {
      ok = await result.current.openOutsideProject("/Users/x/missing.md", undefined, "/Users/x/proj");
    });

    expect(ok).toBe(false);
    expect(result.current.editorTabs).toHaveLength(0);
  });

  it("returns false when the folder grant response carries no root", async () => {
    failingContent("is a directory");
    grantFilePath.mockResolvedValue({ root: "", path: "", granted: false, roots: [] });
    const { result } = renderHook(() => useEditorTabs());

    let ok = true;
    await act(async () => {
      ok = await result.current.openOutsideProject("/Users/x/Downloads", undefined, "/Users/x/proj");
    });

    expect(ok).toBe(false);
  });

  it("throws a clear error when a folder grant does not contain the path the server returned", async () => {
    failingContent("is a directory");
    grantFilePath.mockResolvedValue({ root: "/Users/x/Downloads", path: "/Users/x/Downloadsbad/x", granted: true, roots: [] });
    const { result } = renderHook(() => useEditorTabs());

    await expect(
      act(async () => {
        await result.current.openOutsideProject("/Users/x/Downloads", undefined, "/Users/x/proj");
      }),
    ).rejects.toThrow(/not inside the granted folder/);
  });
});

describe("useEditorTabs — preview-only files outside the project", () => {
  it("opens an absolute preview-only path outside the project root with no grant", async () => {
    const fetchMock = stubFetch({ ok: true });
    const { result } = renderHook(() => useEditorTabs());
    let ok = false;
    await act(async () => {
      ok = await result.current.handleOpenFile("/Users/x/Downloads/pic.png", "/Users/x/proj");
    });

    expect(ok).toBe(true);
    expect(grantFilePath).not.toHaveBeenCalled();
    expect(result.current.editorTabs[0].path).toBe("/Users/x/Downloads/pic.png");
    const urls = fetchMock.mock.calls.map((c) => String(c[0]));
    expect(urls.some((u) => u.includes("/api/files/access") && u.includes("pic.png"))).toBe(true);
  });

  it("opens no tab for a preview-only path the server cannot find, and releases its claim", async () => {
    stubFetch({ ok: false, error: "no such file" });
    const { result } = renderHook(() => useEditorTabs());
    let first = true;
    let second = true;
    await act(async () => {
      first = await result.current.handleOpenFile("/Users/x/Downloads/pic.png", "/Users/x/proj");
      second = await result.current.handleOpenFile("/Users/x/Downloads/pic.png", "/Users/x/proj");
    });

    expect(first).toBe(false);
    // A released claim reports false again; a leaked claim would report true ("already open").
    expect(second).toBe(false);
    expect(result.current.editorTabs).toHaveLength(0);
  });

  it("opens an absolute preview-only path inside the project root", async () => {
    stubFetch({ ok: true });
    const { result } = renderHook(() => useEditorTabs());
    let ok = false;
    await act(async () => {
      ok = await result.current.handleOpenFile("/Users/x/proj/img/pic.png", "/Users/x/proj");
    });

    expect(ok).toBe(true);
    expect(result.current.editorTabs).toHaveLength(1);
    expect(result.current.editorTabs[0].path).toBe("/Users/x/proj/img/pic.png");
  });

  it("opens a relative preview-only path under a granted root", async () => {
    stubFetch({ ok: true });
    const { result } = renderHook(() => useEditorTabs());
    let ok = false;
    await act(async () => {
      ok = await result.current.handleOpenFile("pic.png", "/Users/x/Downloads");
    });

    expect(ok).toBe(true);
    expect(result.current.editorTabs).toHaveLength(1);
    expect(result.current.editorTabs[0].path).toBe("pic.png");
  });
});

describe("useEditorTabs — a grant that resolves a file opens that file", () => {
  it("opens the canonical file when the typed home-relative path could not be read in place", async () => {
    // The first open sends the raw "~/" spelling; the server refuses it. The
    // grant resolves the canonical absolute path, which then opens in place.
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (decodeURIComponent(String(url)).includes("~/")) {
          return { ok: false, status: 400, statusText: "Bad Request", json: async () => ({ error: "no such file" }) };
        }
        return { ok: true, status: 200, json: async () => ({ content: "hello" }) };
      }),
    );
    grantFilePath.mockResolvedValue({
      root: "/Users/x",
      path: "/Users/x/notes.md",
      granted: true,
      roots: ["/Users/x"],
    });
    const { result } = renderHook(() => useEditorTabs());

    let ok = false;
    await act(async () => {
      ok = await result.current.openOutsideProject("~/notes.md", undefined, "/Users/x/proj");
    });

    expect(ok).toBe(true);
    expect(result.current.editorTabs).toHaveLength(1);
    expect(result.current.editorTabs[0].path).toBe("/Users/x/notes.md");
    expect(result.current.editorTabs[0].projectRoot).toBe("/Users/x/proj");
  });
});
