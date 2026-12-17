import { describe, it, expect, vi, beforeEach, afterEach, beforeAll } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import FileTree from "./FileTree";

const mocks = vi.hoisted(() => ({
  getPathsConfig: vi.fn(),
}));

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: { ...actual.api, getPathsConfig: mocks.getPathsConfig },
    apiPath: (p: string) => p,
    authHeaders: () => ({}),
  };
});

// The real shadcn Dialog deadlocks jsdom/React; FileTree imports it.
vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({ open, children }: { open?: boolean; children?: React.ReactNode }) =>
    open ? <>{children}</> : null,
  DialogContent: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  DialogHeader: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  DialogTitle: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
}));

const TREE = {
  children: [
    { name: "src", path: "src", is_dir: true },
    { name: "a.ts", path: "a.ts", is_dir: false },
  ],
  truncated: false,
  is_git_repo: false,
};

beforeAll(() => {
  if (!(globalThis as any).PointerEvent) {
    (globalThis as any).PointerEvent = MouseEvent;
  }
  if (!(globalThis as any).ResizeObserver) {
    (globalThis as any).ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

describe("FileTree Start chat here menu item", () => {
  let fetchSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    vi.clearAllMocks();
    mocks.getPathsConfig.mockResolvedValue({ extra_allowed_paths: [], upload_dir: "", platform: "darwin" });
    fetchSpy = vi.spyOn(globalThis as any, "fetch").mockImplementation(
      (async (input: RequestInfo | URL) => {
        if (String(input).includes("/api/files/tree")) {
          return new Response(JSON.stringify(TREE), {
            status: 200,
            headers: { "content-type": "application/json" },
          });
        }
        return new Response(JSON.stringify({}), { status: 404 });
      }) as any,
    );
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  it("shows on a folder row and starts a chat at that folder", async () => {
    const onStartChatHere = vi.fn();
    render(<FileTree onOpenFile={vi.fn()} projectPath="/proj" onStartChatHere={onStartChatHere} />);
    await screen.findByText("src");

    fireEvent.contextMenu(screen.getByText("src"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /Start chat here/ }));

    expect(onStartChatHere).toHaveBeenCalledWith("/proj/src");
  });

  it("is hidden when no handler is passed", async () => {
    render(<FileTree onOpenFile={vi.fn()} projectPath="/proj" />);
    await screen.findByText("src");

    fireEvent.contextMenu(screen.getByText("src"));
    // The folder menu is open (Show/Open in Finder is always offered) ...
    await screen.findByRole("menuitem", { name: "Open in Finder" });
    // ... but the chat item is not.
    expect(screen.queryByRole("menuitem", { name: /Start chat here/ })).toBeNull();
  });
});
