import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import FileTree from "./FileTree";

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: { ...actual.api, getPathsConfig: vi.fn(async () => ({ extra_allowed_paths: [] })) },
    apiPath: (p: string) => p,
    authHeaders: () => ({}),
  };
});

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({ open, children }: { open?: boolean; children?: React.ReactNode }) => (open ? <>{children}</> : null),
  DialogContent: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  DialogHeader: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  DialogTitle: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
}));

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const LOCAL_ROOT = { children: [{ name: "local.txt", path: "local.txt", is_dir: false }], truncated: false };
const REMOTE_ROOT = { children: [{ name: "remote.txt", path: "remote.txt", is_dir: false }], truncated: false };
const SRV_ROOT = { children: [{ name: "asrc", path: "asrc", is_dir: true }], truncated: false };
const SRV_CHILD = { children: [{ name: "child.ts", path: "asrc/child.ts", is_dir: false }], truncated: false };

// Local project /Users/me/app; remote project ~/www/app on host dev-box; and a
// path (/srv/app) shared by a local and a remote project for the host-only switch.
function mockTree() {
  return vi.spyOn(globalThis, "fetch").mockImplementation(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (!url.includes("/api/files/tree")) return json({});
    const u = new URL(url, "http://test");
    const path = u.searchParams.get("path") ?? "";
    const host = u.searchParams.get("host");
    if (path === "/Users/me/app") return json(LOCAL_ROOT);
    if (path === "~/www/app" && host === "dev-box") return json(REMOTE_ROOT);
    if (path === "/srv/app") return json(SRV_ROOT);
    if (path.endsWith("/asrc")) return json(SRV_CHILD);
    return json({ error: "unexpected request" }, 500);
  });
}

function treeRequests(spy: ReturnType<typeof mockTree>): URL[] {
  return spy.mock.calls
    .map((c) => new URL(String(c[0]), "http://test"))
    .filter((u) => u.pathname.endsWith("/api/files/tree"));
}

beforeAll(() => {
  if (!(globalThis as any).PointerEvent) (globalThis as any).PointerEvent = MouseEvent;
  if (!(globalThis as any).ResizeObserver) {
    (globalThis as any).ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

describe("FileTree remount on project or host switch", () => {
  let fetchSpy: ReturnType<typeof mockTree>;

  beforeEach(() => {
    window.localStorage.clear();
    fetchSpy = mockTree();
  });

  afterEach(() => {
    fetchSpy.mockRestore();
    window.localStorage.clear();
  });

  it("never requests the previous local folder on the remote host after a switch", async () => {
    const { rerender } = render(<FileTree onOpenFile={vi.fn()} projectPath="/Users/me/app" />);
    await screen.findByText("local.txt");
    fetchSpy.mockClear();

    rerender(<FileTree onOpenFile={vi.fn()} projectPath="~/www/app" projectHost="dev-box" />);
    await screen.findByText("remote.txt");

    const requests = treeRequests(fetchSpy);
    expect(requests.length).toBeGreaterThan(0);
    for (const u of requests) {
      expect(u.searchParams.get("host")).toBe("dev-box");
      expect(u.searchParams.get("path")).toBe("~/www/app");
    }
    expect(screen.queryByText("local.txt")).toBeNull();
  });

  it("does not reuse the local expansion when the same path gains a remote host", async () => {
    const { rerender } = render(<FileTree onOpenFile={vi.fn()} projectPath="/srv/app" />);
    fireEvent.click(await screen.findByText("asrc"));
    await screen.findByText("child.ts");
    fetchSpy.mockClear();

    rerender(<FileTree onOpenFile={vi.fn()} projectPath="/srv/app" projectHost="dev-box" />);
    await screen.findByText("asrc");
    // The expansion is keyed by host too, so the remote folder starts collapsed.
    expect(screen.queryByText("child.ts")).toBeNull();

    fireEvent.click(screen.getByText("asrc"));
    await screen.findByText("child.ts");
    const requests = treeRequests(fetchSpy);
    expect(requests.length).toBeGreaterThan(0);
    for (const u of requests) expect(u.searchParams.get("host")).toBe("dev-box");
  });
});
