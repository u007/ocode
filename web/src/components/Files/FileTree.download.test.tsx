import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { render, screen, waitFor, fireEvent, cleanup } from "@testing-library/react";
import FileTree, { archiveNameFromResponse, dropDestination, transferHasFolder } from "./FileTree";

const mocks = vi.hoisted(() => ({
  fsDownloadStream: vi.fn(),
  fsArchiveStream: vi.fn(),
  fsCompress: vi.fn(),
  fsUpload: vi.fn(),
  saveResponseAsFile: vi.fn(),
  getPathsConfig: vi.fn(),
}));

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: {
      ...actual.api,
      getPathsConfig: mocks.getPathsConfig,
      fsDownloadStream: mocks.fsDownloadStream,
      fsArchiveStream: mocks.fsArchiveStream,
      fsCompress: mocks.fsCompress,
      fsUpload: mocks.fsUpload,
    },
    apiPath: (p: string) => p,
    authHeaders: () => ({}),
  };
});

vi.mock("@/lib/saveBlob", () => ({ saveResponseAsFile: mocks.saveResponseAsFile }));

// Stock shadcn Dialog (Radix portal + focus guards) deadlocks jsdom/React when
// opened inside a test container; these tests never drive a dialog.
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
};

function mockTree() {
  return vi.spyOn(globalThis as any, "fetch").mockImplementation(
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

/** The pane wrapper the tree's drop handlers are attached to (viewport -> root -> pane). */
function paneEl(): HTMLElement {
  const viewport = document.querySelector("[data-radix-scroll-area-viewport]") as HTMLElement;
  return viewport.parentElement!.parentElement! as HTMLElement;
}

function rowEl(treePath: string): HTMLElement {
  const row = document.querySelector<HTMLElement>(`[data-tree-path="${treePath}"]`);
  if (!row) throw new Error(`no tree row for ${treePath}`);
  return row;
}

function osFile(name: string, body = "bytes") {
  return new File([body], name, { type: "image/png" });
}

/** A drop carrying OS files, the way a Finder/Explorer drag arrives. */
function dropFiles(target: Element, files: File[], opts: { folder?: boolean } = {}) {
  const items = opts.folder
    ? [{ kind: "file", type: "", getAsFile: () => null, webkitGetAsEntry: () => ({ isDirectory: true }) }]
    : files.map((file) => ({
        kind: "file",
        type: file.type,
        getAsFile: () => file,
        webkitGetAsEntry: () => ({ isDirectory: false }),
      }));
  fireEvent.drop(target, { dataTransfer: { types: ["Files"], files, items } });
}

describe("dropDestination / transferHasFolder", () => {
  /** A row-shaped fixture: a marked wrapper holding one inner button. */
  function rowFixture(treePath: string | null, isDir: boolean): HTMLElement {
    const wrapper = document.createElement("div");
    if (treePath !== null) wrapper.setAttribute("data-tree-path", treePath);
    if (isDir) wrapper.setAttribute("data-tree-dir", "");
    const inner = document.createElement("button");
    wrapper.appendChild(inner);
    document.body.appendChild(wrapper);
    return inner;
  }

  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("a folder row takes the files", () => {
    expect(dropDestination("/proj", rowFixture("src", true))).toBe("/proj/src");
  });

  it("a file row sends the files beside itself", () => {
    expect(dropDestination("/proj", rowFixture("src/a.ts", false))).toBe("/proj/src");
  });

  it("anything outside a row lands in the browsed root", () => {
    expect(dropDestination("/proj", rowFixture(null, false))).toBe("/proj");
    expect(dropDestination("/proj", null)).toBe("/proj");
  });

  it("a folder entry in the payload is detected, a plain file is not", () => {
    const folder = {
      items: [{ kind: "file", webkitGetAsEntry: () => ({ isDirectory: true }) }],
    } as unknown as DataTransfer;
    const plain = {
      items: [{ kind: "file", webkitGetAsEntry: () => ({ isDirectory: false }) }],
    } as unknown as DataTransfer;
    expect(transferHasFolder(folder)).toBe(true);
    expect(transferHasFolder(plain)).toBe(false);
  });
});

describe("FileTree download and drop", () => {
  let fetchSpy: ReturnType<typeof mockTree>;

  beforeEach(() => {
    vi.clearAllMocks();
    mocks.getPathsConfig.mockResolvedValue({ extra_allowed_paths: [], upload_dir: "" });
    mocks.fsDownloadStream.mockResolvedValue(new Response("remote bytes", { headers: { "Content-Length": "12" } }));
    mocks.fsArchiveStream.mockResolvedValue(
      new Response("zip bytes", {
        headers: {
          "Content-Length": "9",
          "Content-Disposition": `attachment; filename="archive.zip"; filename*=UTF-8''archive.zip`,
        },
      }),
    );
    mocks.fsCompress.mockResolvedValue({ success: true, path: "/proj/src.zip" });
    mocks.fsUpload.mockResolvedValue({ success: true, path: "/proj/a.png" });
    fetchSpy = mockTree();
  });

  afterEach(() => {
    fetchSpy.mockRestore();
    localStorage.clear();
    cleanup();
  });

  async function renderTree() {
    render(<FileTree onOpenFile={vi.fn()} projectPath="/proj" />);
    await screen.findByText("a.ts");
  }

  describe("right-click Download", () => {
    it("offers Download, archive downloads and compress formats on files and folders", async () => {
      await renderTree();

      fireEvent.contextMenu(screen.getByText("a.ts"));
      expect(await screen.findByRole("menuitem", { name: /^Download$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Download as ZIP$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Download as TGZ$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Compress as ZIP$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Compress as TGZ$/ })).toBeTruthy();
      cleanup();

      await renderTree();
      fireEvent.contextMenu(screen.getByText("src"));
      expect(await screen.findByRole("menuitem", { name: /^Download$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Download as ZIP$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Download as TGZ$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Compress as ZIP$/ })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: /^Compress as TGZ$/ })).toBeTruthy();
    });

    it("compresses a selection into the project and refreshes the tree", async () => {
      await renderTree();
      fireEvent.click(screen.getByRole("button", { name: "src — select" }));
      fireEvent.click(screen.getByRole("button", { name: "a.ts — select" }));
      fireEvent.contextMenu(screen.getByText("src"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Compress as ZIP$/ }));

      await waitFor(() =>
        expect(mocks.fsCompress).toHaveBeenCalledWith(["/proj/src", "/proj/a.ts"], "zip", "/proj", undefined),
      );
      await waitFor(() => expect(screen.getByText("Compressed as ZIP")).toBeTruthy());
      expect(mocks.saveResponseAsFile).not.toHaveBeenCalled();
      expect(fetchSpy.mock.calls.some(([url]) => String(url).includes("/api/files/tree"))).toBe(true);
    });

    it("compresses as TGZ from the columns view", async () => {
      localStorage.setItem("ocode.ui.filetree_view.v1", "columns");
      await renderTree();
      fireEvent.contextMenu(screen.getByText("src"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Compress as TGZ$/ }));

      await waitFor(() =>
        expect(mocks.fsCompress).toHaveBeenCalledWith(["/proj/src"], "tgz", "/proj", undefined),
      );
    });

    it("surfaces a compress failure as a notice", async () => {
      mocks.fsCompress.mockRejectedValueOnce(
        new Error("zip is not installed on the remote host; use tgz instead"),
      );
      await renderTree();
      fireEvent.contextMenu(screen.getByText("a.ts"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Compress as ZIP$/ }));

      await waitFor(() =>
        expect(screen.getByText("Error: zip is not installed on the remote host; use tgz instead")).toBeTruthy(),
      );
    });

    it("auto-zips a folder on Download", async () => {
      mocks.fsArchiveStream.mockResolvedValueOnce(
        new Response("zip bytes", {
          headers: { "Content-Disposition": `attachment; filename="src.zip"; filename*=UTF-8''src.zip` },
        }),
      );
      await renderTree();
      fireEvent.contextMenu(screen.getByText("src"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download$/ }));

      await waitFor(() =>
        expect(mocks.fsArchiveStream).toHaveBeenCalledWith(["/proj/src"], "zip", "/proj", undefined),
      );
      expect(mocks.fsDownloadStream).not.toHaveBeenCalled();
      const [, name] = mocks.saveResponseAsFile.mock.calls[0];
      expect(name).toBe("src.zip");
      await waitFor(() => expect(screen.getByText("Downloaded src.zip")).toBeTruthy());
    });

    it("downloads a file as TGZ from the context menu", async () => {
      mocks.fsArchiveStream.mockResolvedValueOnce(
        new Response("tgz bytes", {
          headers: { "Content-Disposition": `attachment; filename="a.ts.tgz"; filename*=UTF-8''a.ts.tgz` },
        }),
      );
      await renderTree();
      fireEvent.contextMenu(screen.getByText("a.ts"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download as TGZ$/ }));

      await waitFor(() =>
        expect(mocks.fsArchiveStream).toHaveBeenCalledWith(["/proj/a.ts"], "tgz", "/proj", undefined),
      );
      const [, name] = mocks.saveResponseAsFile.mock.calls[0];
      expect(name).toBe("a.ts.tgz");
    });

    it("bundles a multi-selection into one archive", async () => {
      await renderTree();
      fireEvent.click(screen.getByRole("button", { name: "src — select" }));
      fireEvent.click(screen.getByRole("button", { name: "a.ts — select" }));
      fireEvent.contextMenu(screen.getByText("src"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download as ZIP$/ }));

      await waitFor(() =>
        expect(mocks.fsArchiveStream).toHaveBeenCalledWith(["/proj/src", "/proj/a.ts"], "zip", "/proj", undefined),
      );
      const [, name] = mocks.saveResponseAsFile.mock.calls[0];
      expect(name).toBe("archive.zip");
    });

    it("surfaces an archive failure as a notice", async () => {
      mocks.fsArchiveStream.mockRejectedValueOnce(new Error("zip is not installed on the remote host; use tgz instead"));
      await renderTree();
      fireEvent.contextMenu(screen.getByText("a.ts"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download as ZIP$/ }));

      await waitFor(() =>
        expect(screen.getByText("Error: zip is not installed on the remote host; use tgz instead")).toBeTruthy(),
      );
    });

    it("saves the file under its own name, fetched relative to the project root", async () => {
      await renderTree();
      fireEvent.contextMenu(screen.getByText("a.ts"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download$/ }));

      await waitFor(() => expect(mocks.saveResponseAsFile).toHaveBeenCalledTimes(1));
      expect(mocks.fsDownloadStream).toHaveBeenCalledWith("/proj/a.ts", "/proj", undefined);
      const [response, name] = mocks.saveResponseAsFile.mock.calls[0];
      expect(response).toBeInstanceOf(Response);
      expect(name).toBe("a.ts");
      await waitFor(() => expect(screen.getByText("Downloaded 1 file")).toBeTruthy());
    });

    it("reports a failed download and keeps the notice honest", async () => {
      mocks.fsDownloadStream.mockRejectedValueOnce(new Error("file is too large to download"));
      await renderTree();
      fireEvent.contextMenu(screen.getByText("a.ts"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download$/ }));

      await waitFor(() =>
        expect(screen.getByText("Downloaded 0 files — a.ts: file is too large to download")).toBeTruthy(),
      );
      expect(mocks.saveResponseAsFile).not.toHaveBeenCalled();
    });

    it("applies to every selected file, even when a folder row is right-clicked", async () => {
      await renderTree();
      fireEvent.click(screen.getByRole("button", { name: "src — select" }));
      fireEvent.click(screen.getByRole("button", { name: "a.ts — select" }));
      fireEvent.contextMenu(screen.getByText("src"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download$/ }));

      await waitFor(() => expect(mocks.fsDownloadStream).toHaveBeenCalledTimes(2));
      expect(mocks.fsDownloadStream).toHaveBeenCalledWith("/proj/a.ts", "/proj", undefined);
    });

    it("is offered from the columns view too", async () => {
      localStorage.setItem("ocode.ui.filetree_view.v1", "columns");
      await renderTree();
      fireEvent.contextMenu(screen.getByText("a.ts"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download$/ }));

      await waitFor(() => expect(mocks.fsDownloadStream).toHaveBeenCalledWith("/proj/a.ts", "/proj", undefined));
    });

    it("offers archive download for a folder from the columns view", async () => {
      localStorage.setItem("ocode.ui.filetree_view.v1", "columns");
      await renderTree();
      fireEvent.contextMenu(screen.getByText("src"));
      fireEvent.click(await screen.findByRole("menuitem", { name: /^Download as TGZ$/ }));

      await waitFor(() =>
        expect(mocks.fsArchiveStream).toHaveBeenCalledWith(["/proj/src"], "tgz", "/proj", undefined),
      );
    });
  });

  describe("archiveNameFromResponse", () => {
    it("reads the RFC 5987 filename from Content-Disposition", () => {
      const res = new Response("x", {
        headers: { "Content-Disposition": `attachment; filename="caf_.zip"; filename*=UTF-8''caf%C3%A9.zip` },
      });
      expect(archiveNameFromResponse(res, "zip")).toBe("café.zip");
    });

    it("falls back to the plain filename or archive.<ext>", () => {
      const plain = new Response("x", { headers: { "Content-Disposition": `attachment; filename="src.tgz"` } });
      expect(archiveNameFromResponse(plain, "tgz")).toBe("src.tgz");
      expect(archiveNameFromResponse(new Response("x"), "tgz")).toBe("archive.tgz");
      expect(archiveNameFromResponse(new Response("x"), "zip")).toBe("archive.zip");
    });
  });

  describe("drag OS files onto the tree", () => {
    it("drops into a folder row", async () => {
      await renderTree();
      dropFiles(rowEl("src"), [osFile("photo.png")]);

      await waitFor(() =>
        expect(mocks.fsUpload).toHaveBeenCalledWith("/proj/src", expect.any(File), "/proj", undefined, expect.any(AbortSignal)),
      );
    });

    it("drops beside a file row, into its parent folder", async () => {
      await renderTree();
      dropFiles(rowEl("a.ts"), [osFile("photo.png")]);

      await waitFor(() =>
        expect(mocks.fsUpload).toHaveBeenCalledWith("/proj", expect.any(File), "/proj", undefined, expect.any(AbortSignal)),
      );
    });

    it("drops on empty pane space into the project root", async () => {
      await renderTree();
      dropFiles(paneEl(), [osFile("photo.png")]);

      await waitFor(() =>
        expect(mocks.fsUpload).toHaveBeenCalledWith("/proj", expect.any(File), "/proj", undefined, expect.any(AbortSignal)),
      );
    });

    it("refuses a dropped folder with an explanation and uploads nothing", async () => {
      await renderTree();
      dropFiles(rowEl("src"), [], { folder: true });

      await waitFor(() => expect(screen.getByText("Folders can't be added — drop the files inside instead")).toBeTruthy());
      expect(mocks.fsUpload).not.toHaveBeenCalled();
    });

    it("ignores drags that carry no files, so they pass through", async () => {
      await renderTree();
      const notPrevented = fireEvent.dragOver(paneEl(), { dataTransfer: { types: ["text/plain"] } });
      expect(notPrevented).toBe(true);
      fireEvent.drop(paneEl(), { dataTransfer: { types: ["text/plain"], files: [], items: [] } });
      expect(mocks.fsUpload).not.toHaveBeenCalled();
    });

    it("accepts a file drag over a row (dragover is claimed so the drop fires)", async () => {
      await renderTree();
      const notPrevented = fireEvent.dragOver(rowEl("src"), { dataTransfer: { types: ["Files"] } });
      expect(notPrevented).toBe(false);
    });
  });
});
