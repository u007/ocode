import { describe, it, expect, vi, beforeEach, afterEach, beforeAll } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import FileTree from "./FileTree";

const mocks = vi.hoisted(() => ({
  getPathsConfig: vi.fn(),
  getVeloStatus: vi.fn(),
}));

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: {
      ...actual.api,
      getPathsConfig: mocks.getPathsConfig,
      getVeloStatus: mocks.getVeloStatus,
    },
    apiPath: (p: string) => p,
    authHeaders: () => ({}),
  };
});

const TREE = {
  children: [
    { name: "src", path: "src", is_dir: true },
    { name: "README.md", path: "README.md", is_dir: false },
  ],
  truncated: false,
};

function mockTree() {
  return vi.spyOn(globalThis as any, "fetch").mockImplementation(
    (async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/api/files/tree")) {
        return new Response(JSON.stringify(TREE), {
          status: 200,
          headers: { "content-type": "application/json" },
        });
      }
      return new Response(JSON.stringify({}), { status: 404 });
    }) as any,
  );
}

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

describe("FileTree Velo history menu", () => {
  let fetchSpy: ReturnType<typeof mockTree>;

  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    mocks.getPathsConfig.mockResolvedValue({ extra_allowed_paths: [], upload_dir: "" });
    mocks.getVeloStatus.mockResolvedValue({ enabled: true, state: "running" });
    fetchSpy = mockTree();
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  it("shows History for a file when the project has velo enabled and opens it with root", async () => {
    const onOpenVeloHistory = vi.fn();
    render(
      <FileTree
        onOpenFile={vi.fn()}
        onOpenVeloHistory={onOpenVeloHistory}
        projectPath="/proj"
      />,
    );
    await screen.findByText("README.md");
    await waitFor(() => expect(mocks.getVeloStatus).toHaveBeenCalledWith("/proj", undefined));

    fireEvent.contextMenu(screen.getByText("README.md"));
    const item = await screen.findByRole("menuitem", { name: "History" });
    fireEvent.click(item);

    expect(onOpenVeloHistory).toHaveBeenCalledWith("README.md", "/proj");
  });

  it("offers no History on directories", async () => {
    render(
      <FileTree onOpenFile={vi.fn()} onOpenVeloHistory={vi.fn()} projectPath="/proj" />,
    );
    await screen.findByText("src");
    await waitFor(() => expect(mocks.getVeloStatus).toHaveBeenCalled());

    fireEvent.contextMenu(screen.getByText("src"));
    await screen.findByRole("menuitem", { name: "Rename…" });
    expect(screen.queryByRole("menuitem", { name: "History" })).not.toBeInTheDocument();
  });

  it("hides History when velo is disabled for the project", async () => {
    mocks.getVeloStatus.mockResolvedValue({ enabled: false, state: "disabled" });
    render(
      <FileTree onOpenFile={vi.fn()} onOpenVeloHistory={vi.fn()} projectPath="/proj" />,
    );
    await screen.findByText("README.md");
    await waitFor(() => expect(mocks.getVeloStatus).toHaveBeenCalled());

    fireEvent.contextMenu(screen.getByText("README.md"));
    await screen.findByRole("menuitem", { name: "Copy" });
    expect(screen.queryByRole("menuitem", { name: "History" })).not.toBeInTheDocument();
  });

  it("re-checks velo status when a menu opens, so enabling it later reveals History", async () => {
    mocks.getVeloStatus.mockResolvedValueOnce({ enabled: false, state: "disabled" });
    mocks.getVeloStatus.mockResolvedValue({ enabled: true, state: "running" });
    render(
      <FileTree onOpenFile={vi.fn()} onOpenVeloHistory={vi.fn()} projectPath="/proj" />,
    );
    await screen.findByText("README.md");
    await waitFor(() => expect(mocks.getVeloStatus).toHaveBeenCalledTimes(1));

    fireEvent.contextMenu(screen.getByText("README.md"));
    expect(await screen.findByRole("menuitem", { name: "History" })).toBeInTheDocument();
    await waitFor(() => expect(mocks.getVeloStatus).toHaveBeenCalledTimes(2));
  });

  it("offers History in column view too (separate render path) and opens with project root", async () => {
    window.localStorage.setItem("ocode.ui.filetree_view.v1", "columns");
    const onOpenVeloHistory = vi.fn();
    render(
      <FileTree
        onOpenFile={vi.fn()}
        onOpenVeloHistory={onOpenVeloHistory}
        projectPath="/proj"
      />,
    );
    await screen.findByText("README.md");
    await waitFor(() => expect(mocks.getVeloStatus).toHaveBeenCalledWith("/proj", undefined));

    fireEvent.contextMenu(screen.getByText("README.md"));
    const item = await screen.findByRole("menuitem", { name: "History" });
    fireEvent.click(item);

    expect(onOpenVeloHistory).toHaveBeenCalledWith("README.md", "/proj");
  });
});
