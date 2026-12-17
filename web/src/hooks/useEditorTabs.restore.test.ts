// Restoring saved editor tabs: loads run concurrently, so a parked remote tab
// blocks nothing; saved order holds whatever order loads finish in; the saved
// active tab is activated only while the user has not chosen a tab; drafts of
// tabs still loading, parked or cancelled survive a save.
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useEditorTabs } from "./useEditorTabs";
import { loadEditorTabs, loadEditorDraft, saveEditorDraft, saveEditorTabs } from "../components/Files/editorTabsPersistence";
import { cancelRemoteFileLoad, getRemoteFileLoads } from "../lib/remoteFileLoad";

vi.mock("../api/client", () => ({
  api: { saveFileContent: vi.fn(), checkFileAccess: vi.fn(async () => {}) },
  apiPath: (p: string) => p,
  authHeaders: () => ({}),
}));

const HOST = "me@box";
const ROOT = "/proj";

type Route = "ok" | "fail" | "manual";

/** Per-path behaviour of remote reads. "manual" waits until release(path). */
const routes = new Map<string, Route>();
const releases = new Map<string, () => void>();
let inFlight = 0;
let maxInFlight = 0;

function bodyResponse(bytes: Uint8Array<ArrayBuffer>): Response {
  return new Response(bytes, {
    status: 200,
    headers: { "X-File-Size": String(bytes.byteLength), "X-File-Version": "v1" },
  });
}

function installFetch() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = new URL(String(url), "http://localhost");
      const path = u.searchParams.get("path") ?? "";
      if (!u.searchParams.has("offset")) {
        // Local reads keep the JSON body.
        return { ok: true, json: async () => ({ content: `local:${path}` }) } as unknown as Response;
      }
      const route = routes.get(path) ?? "ok";
      if (route === "fail") throw new TypeError("network down");
      const bytes = new TextEncoder().encode(`remote:${path}`);
      if (route === "ok") return bodyResponse(bytes);
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      try {
        await new Promise<void>((resolve, reject) => {
          releases.set(path, resolve);
          init?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        });
      } finally {
        inFlight -= 1;
      }
      return bodyResponse(bytes);
    }),
  );
}

/**
 * Advances past every backoff wait (1s + 2s + 4s) so parks settle. Bounded:
 * the editor's poll timers recur forever, so "run all timers" never returns.
 */
async function settle() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10_000);
  });
}

async function release(path: string) {
  await act(async () => {
    releases.get(path)?.();
    await vi.advanceTimersByTimeAsync(0);
  });
}

function savedTabs(path: string, includeInContext = false) {
  return { path, projectRoot: ROOT, projectHost: HOST, includeInContext };
}

function tabId(path: string) {
  return `editor-${HOST}::${ROOT}::${path}`;
}

beforeEach(() => {
  vi.useFakeTimers();
  window.localStorage.clear();
  routes.clear();
  releases.clear();
  inFlight = 0;
  maxInFlight = 0;
  installFetch();
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  // Unmount first, then cancel what is left: remote loads are module-level, so
  // a load a test leaves parked or in flight would count against the next test.
  cleanup();
  for (const load of getRemoteFileLoads()) cancelRemoteFileLoad(load.id);
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("useEditorTabs restore", () => {
  it("a parked remote tab does not stop later saved tabs from opening", async () => {
    routes.set("src/a.ts", "fail");
    saveEditorTabs([savedTabs("src/a.ts"), savedTabs("src/b.ts")], tabId("src/b.ts"), [tabId("src/a.ts"), tabId("src/b.ts")]);

    const { result } = renderHook(() => useEditorTabs());
    await settle();

    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/b.ts"]);
    expect(getRemoteFileLoads().map((l) => l.status)).toEqual(["failed"]);
    // The parked tab stays in the saved list at its position, so a reload keeps it.
    expect(loadEditorTabs()?.tabs.map((t) => t.path)).toEqual(["src/a.ts", "src/b.ts"]);
  });

  it("tabs appear in saved order whatever order their loads finish in", async () => {
    routes.set("src/a.ts", "manual");
    routes.set("src/b.ts", "manual");
    saveEditorTabs(
      [savedTabs("src/a.ts"), savedTabs("src/b.ts"), savedTabs("src/c.ts")],
      null,
      [tabId("src/a.ts"), tabId("src/b.ts"), tabId("src/c.ts")],
    );

    const { result } = renderHook(() => useEditorTabs());
    await settle();
    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/c.ts"]);

    await release("src/a.ts");
    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/a.ts", "src/c.ts"]);

    await release("src/b.ts");
    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/a.ts", "src/b.ts", "src/c.ts"]);
  });

  it("activates the saved active tab once it opens, and a late restored tab does not steal focus from a user choice", async () => {
    routes.set("src/a.ts", "manual");
    saveEditorTabs([savedTabs("src/a.ts"), savedTabs("src/b.ts")], tabId("src/a.ts"), [tabId("src/a.ts"), tabId("src/b.ts")]);

    const { result } = renderHook(() => useEditorTabs());
    await settle();
    // b opened, but the saved active tab (a) is still loading, so b is shown as a fallback.
    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/b.ts"]);

    // A local open (no host): its id has no host segment.
    await act(async () => {
      await result.current.handleOpenFile("src/x.ts");
    });
    expect(result.current.activeEditorTabId).toBe("editor-src/x.ts");

    await release("src/a.ts");
    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/a.ts", "src/b.ts", "src/x.ts"]);
    expect(result.current.activeEditorTabId).toBe("editor-src/x.ts");
  });

  it("applies the saved includeInContext to each restored tab as it opens", async () => {
    routes.set("src/b.ts", "manual");
    saveEditorTabs([savedTabs("src/a.ts", true), savedTabs("src/b.ts", true)], null, [tabId("src/a.ts"), tabId("src/b.ts")]);

    const { result } = renderHook(() => useEditorTabs());
    await settle();
    // b is still loading: a must already carry its saved opt-in.
    expect(result.current.editorTabs.map((t) => [t.path, t.includeInContext])).toEqual([["src/a.ts", true]]);

    await release("src/b.ts");
    expect(result.current.editorTabs.map((t) => [t.path, t.includeInContext])).toEqual([
      ["src/a.ts", true],
      ["src/b.ts", true],
    ]);
  });

  it("keeps a draft for a tab that is still loading, through a save", async () => {
    routes.set("src/a.ts", "manual");
    saveEditorTabs([savedTabs("src/a.ts")], null, [tabId("src/a.ts")]);
    saveEditorDraft(tabId("src/a.ts"), { content: "unsaved edits", baseHash: "h" });

    renderHook(() => useEditorTabs());
    await settle();

    expect(loadEditorDraft(tabId("src/a.ts"))?.content).toBe("unsaved edits");
  });

  it("a cancelled restore keeps the draft of that tab and its saved entry", async () => {
    routes.set("src/a.ts", "manual");
    saveEditorTabs([savedTabs("src/a.ts"), savedTabs("src/b.ts")], null, [tabId("src/a.ts"), tabId("src/b.ts")]);
    saveEditorDraft(tabId("src/a.ts"), { content: "unsaved edits", baseHash: "h" });

    const { result } = renderHook(() => useEditorTabs());
    await settle();
    cancelRemoteFileLoad(getRemoteFileLoads()[0].id);
    await settle();

    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/b.ts"]);
    expect(loadEditorDraft(tabId("src/a.ts"))?.content).toBe("unsaved edits");
    expect(loadEditorTabs()?.tabs.map((t) => t.path)).toEqual(["src/a.ts", "src/b.ts"]);
  });

  it("starts at most three remote restore loads at once", async () => {
    const paths = ["src/1.ts", "src/2.ts", "src/3.ts", "src/4.ts", "src/5.ts"];
    for (const p of paths) routes.set(p, "manual");
    saveEditorTabs(paths.map((p) => savedTabs(p)), null, paths.map(tabId));

    renderHook(() => useEditorTabs());
    await settle();
    expect(maxInFlight).toBe(3);
    expect(inFlight).toBe(3);

    await release("src/1.ts");
    expect(inFlight).toBe(3);
    expect(maxInFlight).toBe(3);
  });

  it("a parked load holds no restore slot, so later tabs still open", async () => {
    routes.set("src/1.ts", "fail");
    routes.set("src/2.ts", "fail");
    routes.set("src/3.ts", "fail");
    routes.set("src/4.ts", "ok");
    const paths = ["src/1.ts", "src/2.ts", "src/3.ts", "src/4.ts"];
    saveEditorTabs(paths.map((p) => savedTabs(p)), null, paths.map(tabId));

    const { result } = renderHook(() => useEditorTabs());
    await settle();

    expect(getRemoteFileLoads()).toHaveLength(3);
    expect(getRemoteFileLoads().every((l) => l.status === "failed")).toBe(true);
    expect(result.current.editorTabs.map((t) => t.path)).toEqual(["src/4.ts"]);
  });
});
