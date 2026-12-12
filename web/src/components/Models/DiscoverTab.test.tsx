import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ModelsView } from "./ModelsView";
import { api, ApiError } from "@/api/client";
import type { BusEnvelope } from "@/lib/eventBus";

import { requestURLOpen } from "../../lib/externalLinks";
import type { CatalogFile, CatalogModel, LocalDownloadJob } from "@/api/types";

const bus = vi.hoisted(() => ({
  handlers: new Map<string, Set<(env: BusEnvelope) => void>>(),
  reconnect: new Set<() => void>(),
}));

vi.mock("@/lib/eventBus", () => ({
  eventBus: {
    on: (event: string, handler: (env: BusEnvelope) => void) => {
      let set = bus.handlers.get(event);
      if (!set) {
        set = new Set();
        bus.handlers.set(event, set);
      }
      set.add(handler);
      return () => {
        set.delete(handler);
      };
    },
    onReconnect: (handler: () => void) => {
      bus.reconnect.add(handler);
      return () => {
        bus.reconnect.delete(handler);
      };
    },
  },
}));

vi.mock("../../lib/externalLinks", () => ({
  requestURLOpen: vi.fn(),
  isHTTPURL: (value: string) => {
    try {
      const url = new URL(value);
      return url.protocol === "http:" || url.protocol === "https:";
    } catch {
      return false;
    }
  },
}));


vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      listLocalModels: vi.fn(),
      startLocalModel: vi.fn(),
      stopLocalModel: vi.fn(),
      removeLocalModel: vi.fn(),
      listLocalDownloads: vi.fn(),
      cancelLocalDownload: vi.fn(),
      startLocalDownload: vi.fn(),
      listLocalCatalog: vi.fn(),
      getLocalCatalogFiles: vi.fn(),
      getLocalCatalogCard: vi.fn(),
      getLocalCatalogArch: vi.fn(),
    },
  };
});

function emit(event: string, data: unknown) {
  act(() => {
    for (const h of bus.handlers.get(event) ?? []) h({ event, seq: 0, data, host: "" });
  });
}

function catalog(over: Partial<CatalogModel> & { id: string }): CatalogModel {
  return {
    author: over.id.split("/")[0] ?? "",
    downloads: 0,
    likes: 0,
    gated: false,
    trust: [],
    tags: [],
    pipeline_tag: "text-generation",
    last_modified: "2026-11-01T00:00:00Z",
    ...over,
  };
}

function file(over: Partial<CatalogFile> & { path: string }): CatalogFile {
  return {
    size: 1_000_000,
    sha256: "",
    downloadable: true,
    installed: false,
    mmproj: false,
    ...over,
  };
}

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const mocked = vi.mocked(api);

function openTab(name: string) {
  fireEvent.mouseDown(screen.getByRole("tab", { name }), { button: 0 });
}

function openDiscover() {
  openTab("Discover");
  return screen.getByRole("searchbox", { name: "Search Hugging Face models" });
}

function pickOption(triggerLabel: string, optionName: string) {
  const trigger = screen.getByRole("combobox", { name: triggerLabel });
  fireEvent.keyDown(trigger, { key: "Enter" });
  fireEvent.click(screen.getByRole("option", { name: optionName }));
}

beforeAll(() => {
  // Radix Select needs pointer capture and ResizeObserver, which jsdom lacks.
  const proto = HTMLElement.prototype as unknown as Record<string, unknown>;
  proto.hasPointerCapture ??= () => false;
  proto.setPointerCapture ??= () => {};
  proto.releasePointerCapture ??= () => {};
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
});

beforeEach(() => {
  vi.resetAllMocks();
  bus.handlers.clear();
  bus.reconnect.clear();
  mocked.listLocalModels.mockResolvedValue({ models: [] });
  mocked.listLocalDownloads.mockResolvedValue({ jobs: [] });
  mocked.listLocalCatalog.mockResolvedValue({ models: [], next: "" });
  mocked.getLocalCatalogFiles.mockResolvedValue({ files: [], downloads_supported: true });
  mocked.getLocalCatalogCard.mockResolvedValue({ markdown: "" });
  mocked.getLocalCatalogArch.mockResolvedValue({ architecture: "", moe: false });
});

afterEach(() => {
  cleanup();
});

describe("DiscoverTab results", () => {
  it("renders trust badges, the unverified label, compact counts and the gated lock", async () => {
    mocked.listLocalCatalog.mockResolvedValue({
      models: [
        catalog({
          id: "org/verified-model",
          trust: ["official", "verified"],
          downloads: 8_900_000,
          likes: 1_200,
        }),
        catalog({ id: "someone/bare-upload", trust: [], downloads: 42, likes: 7, gated: true }),
        catalog({ id: "community/converted", trust: ["converter"], downloads: 1_500, likes: 3 }),
      ],
      next: "",
    });
    render(<ModelsView />);
    openDiscover();

    const verified = await screen.findByRole("button", { name: "org/verified-model" });
    const verifiedRow = within(verified.closest("li")!);
    // Fixed display order, whatever order the server sent the trust values in.
    const badges = verifiedRow.getAllByText(/^(Verified|Official|Popular converter)$/).map((b) => b.textContent);
    expect(badges).toEqual(["Verified", "Official"]);
    expect(verifiedRow.getByText("8.9M downloads · 1.2K likes")).toBeInTheDocument();

    const bare = within(screen.getByRole("button", { name: "someone/bare-upload" }).closest("li")!);
    expect(bare.getByText("Unverified publisher")).toBeInTheDocument();
    expect(bare.getByText("Gated")).toBeInTheDocument();

    const converted = within(screen.getByRole("button", { name: "community/converted" }).closest("li")!);
    expect(converted.getByText("Popular converter")).toBeInTheDocument();
    expect(converted.queryByText("Unverified publisher")).toBeNull();
  });

  it("explains a trust badge in a tooltip reachable by keyboard focus", async () => {
    mocked.listLocalCatalog.mockResolvedValue({
      models: [catalog({ id: "org/verified-model", trust: ["verified"] })],
      next: "",
    });
    render(<ModelsView />);
    openDiscover();
    const badge = await screen.findByText("Verified");
    expect(badge).toHaveAttribute("tabindex", "0");
    fireEvent.focus(badge);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "The publisher is a verified Hugging Face account or organization.",
    );
  });

  it("sends the default query first, then the new sort when it changes", async () => {
    render(<ModelsView />);
    openDiscover();
    await waitFor(() => expect(mocked.listLocalCatalog).toHaveBeenCalledTimes(1));
    expect(mocked.listLocalCatalog).toHaveBeenLastCalledWith(
      { q: undefined, format: "gguf", sort: "downloads", limit: 30 },
      expect.any(AbortSignal),
    );

    pickOption("Sort", "Most liked");
    await waitFor(() =>
      expect(mocked.listLocalCatalog).toHaveBeenLastCalledWith(
        expect.objectContaining({ sort: "likes", format: "gguf" }),
        expect.any(AbortSignal),
      ),
    );
  });

  it("debounces the typed search before querying", async () => {
    render(<ModelsView />);
    const input = openDiscover();
    await waitFor(() => expect(mocked.listLocalCatalog).toHaveBeenCalledTimes(1));

    fireEvent.change(input, { target: { value: "llama" } });
    await waitFor(() =>
      expect(mocked.listLocalCatalog).toHaveBeenLastCalledWith(
        expect.objectContaining({ q: "llama" }),
        expect.any(AbortSignal),
      ),
    );
    // One call for the typed term, not one per keystroke.
    expect(mocked.listLocalCatalog).toHaveBeenCalledTimes(2);
  });

  it("pages with the next cursor only on Load more, and appends", async () => {
    mocked.listLocalCatalog
      .mockResolvedValueOnce({ models: [catalog({ id: "a/first" })], next: "cursor-2" })
      .mockResolvedValueOnce({ models: [catalog({ id: "b/second" })], next: "" });
    render(<ModelsView />);
    openDiscover();
    await screen.findByRole("button", { name: "a/first" });
    expect(mocked.listLocalCatalog).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "Load more" }));
    expect(await screen.findByRole("button", { name: "b/second" })).toBeInTheDocument();
    expect(mocked.listLocalCatalog).toHaveBeenLastCalledWith(
      expect.objectContaining({ cursor: "cursor-2", limit: 30 }),
      expect.any(AbortSignal),
    );
    expect(screen.getByRole("button", { name: "a/first" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
  });

  it("ignores a slow response to a superseded query", async () => {
    const slow = deferred<{ models: CatalogModel[]; next: string }>();
    const fast = deferred<{ models: CatalogModel[]; next: string }>();
    mocked.listLocalCatalog.mockReturnValueOnce(slow.promise).mockReturnValueOnce(fast.promise);

    render(<ModelsView />);
    openDiscover();
    await waitFor(() => expect(mocked.listLocalCatalog).toHaveBeenCalledTimes(1));
    const staleSignal = mocked.listLocalCatalog.mock.calls[0]![1]!;

    pickOption("Sort", "Trending");
    await waitFor(() => expect(mocked.listLocalCatalog).toHaveBeenCalledTimes(2));
    expect(staleSignal.aborted).toBe(true);

    await act(async () => {
      fast.resolve({ models: [catalog({ id: "fresh/trending-model" })], next: "" });
    });
    expect(await screen.findByRole("button", { name: "fresh/trending-model" })).toBeInTheDocument();

    await act(async () => {
      slow.resolve({ models: [catalog({ id: "stale/default-sort-model" })], next: "" });
    });
    expect(screen.queryByRole("button", { name: "stale/default-sort-model" })).toBeNull();
    expect(screen.getByRole("button", { name: "fresh/trending-model" })).toBeInTheDocument();
  });

  it("explains a gated repo when the catalog answers 403 with a huggingface message", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.listLocalCatalog.mockRejectedValue(new ApiError("Gated repo: huggingface token required", 403));
    render(<ModelsView />);
    openDiscover();
    expect(await screen.findByRole("alert")).toHaveTextContent("This repo is gated on Hugging Face");
    expect(console.error).toHaveBeenCalled();
  });

  it("shows other search failures inline with a retry", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.listLocalCatalog
      .mockRejectedValueOnce(new ApiError("upstream timeout", 502))
      .mockResolvedValueOnce({ models: [catalog({ id: "ok/after-retry" })], next: "" });
    render(<ModelsView />);
    openDiscover();
    expect(await screen.findByRole("alert")).toHaveTextContent("Search failed: upstream timeout");
    fireEvent.click(screen.getByRole("button", { name: "Retry search" }));
    expect(await screen.findByRole("button", { name: "ok/after-retry" })).toBeInTheDocument();
  });
});

describe("DiscoverTab files and downloads", () => {
  const repoFiles = (...files: CatalogFile[]) => {
    mocked.listLocalCatalog.mockResolvedValue({ models: [catalog({ id: "org/vision-model" })], next: "" });
    mocked.getLocalCatalogFiles.mockResolvedValue({ files, downloads_supported: true });
  };

  it("disables Download where the platform cannot run local models", async () => {
    repoFiles(file({ path: "model-Q4.gguf" }));
    mocked.getLocalCatalogFiles.mockResolvedValue({
      files: [file({ path: "model-Q4.gguf" })],
      downloads_supported: false,
    });
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    expect(await screen.findByRole("button", { name: "Download model-Q4.gguf" })).toBeDisabled();
    expect(screen.getByText(/cannot run on this platform/)).toBeInTheDocument();
  });

  it("sends the single mmproj file with the model file download", async () => {
    repoFiles(
      file({ path: "model-Q4.gguf", size: 4_000_000_000 }),
      file({ path: "mmproj-f16.gguf", mmproj: true, downloadable: false }),
    );
    mocked.startLocalDownload.mockResolvedValue({
      job: {
        id: "job-1",
        repo: "org/vision-model",
        file: "model-Q4.gguf",
        done: 0,
        total: 4_000_000_000,
        state: "queued",
        error: "",
        model_id: "", mmproj_file: "",
      } satisfies LocalDownloadJob,
    });
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    expect(await screen.findByText("Vision projector")).toBeInTheDocument();
    // The projector is listed, not downloadable on its own.
    expect(screen.queryByRole("button", { name: "Download mmproj-f16.gguf" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Download model-Q4.gguf" }));
    await waitFor(() =>
      expect(mocked.startLocalDownload).toHaveBeenCalledWith({
        repo: "org/vision-model",
        file: "model-Q4.gguf",
        mmproj_file: "mmproj-f16.gguf",
      }),
    );

    // The new job appears on the Downloads tab, from the POST answer.
    openTab("Downloads");
    expect(await screen.findByText("Queued")).toBeInTheDocument();
  });

  it("omits mmproj_file entirely when the repo has no projector", async () => {
    repoFiles(file({ path: "model-Q4.gguf" }));
    mocked.startLocalDownload.mockResolvedValue({
      job: { id: "job-2", repo: "org/vision-model", file: "model-Q4.gguf", done: 0, total: 0, state: "queued", error: "", model_id: "", mmproj_file: "" },
    });
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    fireEvent.click(await screen.findByRole("button", { name: "Download model-Q4.gguf" }));
    await waitFor(() => expect(mocked.startLocalDownload).toHaveBeenCalledTimes(1));
    const body = mocked.startLocalDownload.mock.calls[0]![0];
    expect(body).toEqual({ repo: "org/vision-model", file: "model-Q4.gguf" });
    expect(body).not.toHaveProperty("mmproj_file");
  });

  it("omits mmproj_file when the repo has more than one projector", async () => {
    repoFiles(
      file({ path: "model-Q4.gguf" }),
      file({ path: "mmproj-a.gguf", mmproj: true }),
      file({ path: "mmproj-b.gguf", mmproj: true }),
    );
    mocked.startLocalDownload.mockResolvedValue({
      job: { id: "job-3", repo: "org/vision-model", file: "model-Q4.gguf", done: 0, total: 0, state: "queued", error: "", model_id: "", mmproj_file: "" },
    });
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    fireEvent.click(await screen.findByRole("button", { name: "Download model-Q4.gguf" }));
    await waitFor(() => expect(mocked.startLocalDownload).toHaveBeenCalledTimes(1));
    expect(mocked.startLocalDownload.mock.calls[0]![0]).not.toHaveProperty("mmproj_file");
  });

  it("marks installed files and disables Download while the same file is downloading", async () => {
    repoFiles(file({ path: "done.gguf", installed: true }), file({ path: "busy.gguf" }));
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    expect(await screen.findByText("Installed")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Download done.gguf" })).toBeNull();

    emit("local_download", {
      id: "job-9",
      repo: "org/vision-model",
      file: "busy.gguf",
      done: 10,
      total: 100,
      state: "downloading",
      error: "",
      model_id: "", mmproj_file: "",
    });
    expect(await screen.findByRole("button", { name: "Download busy.gguf" })).toBeDisabled();
  });

  it("reloads the file list when a download for the open repo completes", async () => {
    repoFiles(file({ path: "model-Q4.gguf" }));
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    await screen.findByRole("button", { name: "Download model-Q4.gguf" });
    expect(mocked.getLocalCatalogFiles).toHaveBeenCalledTimes(1);

    emit("local_download", {
      id: "job-7",
      repo: "org/vision-model",
      file: "model-Q4.gguf",
      done: 100,
      total: 100,
      state: "completed",
      error: "",
      model_id: "local/vision-model",
    });
    await waitFor(() => expect(mocked.getLocalCatalogFiles).toHaveBeenCalledTimes(2));
  });

  it("MLX results show the file list read-only with the not-available note", async () => {
    repoFiles(file({ path: "model.safetensors" }));
    render(<ModelsView />);
    openDiscover();
    pickOption("Format", "MLX");
    await waitFor(() =>
      expect(mocked.listLocalCatalog).toHaveBeenLastCalledWith(
        expect.objectContaining({ format: "mlx" }),
        expect.any(AbortSignal),
      ),
    );
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    expect(await screen.findByText("MLX downloads are not available yet. The files are listed for reference only.")).toBeInTheDocument();
    expect(screen.getByText("model.safetensors")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Download/ })).toBeNull();
  });

  it("shows a download start failure inline and logs it", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    repoFiles(file({ path: "model-Q4.gguf" }));
    mocked.startLocalDownload.mockRejectedValue(new ApiError("disk full", 507));
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    fireEvent.click(await screen.findByRole("button", { name: "Download model-Q4.gguf" }));
    expect(await screen.findByText("Could not start model-Q4.gguf: disk full")).toBeInTheDocument();
    expect(console.error).toHaveBeenCalledWith(
      "Models: failed to start download of org/vision-model/model-Q4.gguf",
      expect.any(ApiError),
    );
  });
});

describe("DiscoverTab model card and fit estimates", () => {
  const GIB = 1024 * 1024 * 1024;

  const openRepo = async (files: CatalogFile[], memoryBytes = 32 * GIB) => {
    mocked.listLocalCatalog.mockResolvedValue({ models: [catalog({ id: "org/vision-model" })], next: "" });
    mocked.getLocalCatalogFiles.mockResolvedValue({ files, downloads_supported: true, memory_bytes: memoryBytes });
    render(<ModelsView />);
    openDiscover();
    fireEvent.click(await screen.findByRole("button", { name: "org/vision-model" }));
    await screen.findByText(files[0].path);
  };

  it("labels each downloadable model file with its fit and shows the three memory figures", async () => {
    await openRepo([
      file({
        path: "full-Q4.gguf",
        fit: "full",
        required_bytes: 4 * GIB,
        ideal_bytes: 5 * GIB,
        ram_bytes: 4 * GIB,
      }),
      file({
        path: "partial-Q8.gguf",
        fit: "partial",
        required_bytes: 26 * GIB,
        ideal_bytes: 29 * GIB,
        ram_bytes: 29 * GIB,
      }),
      file({
        path: "huge-F16.gguf",
        fit: "too_large",
        required_bytes: 60 * GIB,
        ideal_bytes: 66 * GIB,
        ram_bytes: 66 * GIB,
      }),
      file({ path: "unknown.gguf" }),
    ]);

    const fullRow = within(screen.getByText("full-Q4.gguf").closest("li")!);
    expect(fullRow.getByText("Full GPU Offload Possible")).toBeInTheDocument();
    expect(fullRow.getByText("Required VRAM 4.0 GB · Ideal VRAM 5.0 GB · RAM needed 4.0 GB")).toBeInTheDocument();
    expect(within(screen.getByText("partial-Q8.gguf").closest("li")!).getByText("Partial GPU Offload")).toBeInTheDocument();
    expect(
      within(screen.getByText("huge-F16.gguf").closest("li")!).getByText("Exceeds this machine's memory"),
    ).toBeInTheDocument();

    const unknownRow = within(screen.getByText("unknown.gguf").closest("li")!);
    expect(unknownRow.queryByText(/GPU Offload|memory$|Exceeds/)).toBeNull();
    expect(unknownRow.queryByText(/Required VRAM/)).toBeNull();
  });

  it("explains a fit badge as an estimate against this machine's memory", async () => {
    await openRepo([file({ path: "full-Q4.gguf", fit: "full", required_bytes: GIB, ideal_bytes: GIB, ram_bytes: GIB })], 32 * GIB);
    const badge = screen.getByText("Full GPU Offload Possible");
    expect(badge).toHaveAttribute("tabindex", "0");
    fireEvent.focus(badge);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "Estimate from the file size and this machine's memory (32 GB). Not a guarantee.",
    );
  });

  it("renders the model card above the file list", async () => {
    mocked.getLocalCatalogCard.mockResolvedValue({ markdown: "# Vision Model\n\nA **fast** model." });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    const card = await screen.findByRole("region", { name: "Model card" });
    expect(within(card).getByRole("heading", { name: "Vision Model" })).toBeInTheDocument();
    expect(within(card).getByText("fast").tagName).toBe("STRONG");
    expect(mocked.getLocalCatalogCard).toHaveBeenCalledWith("org/vision-model", expect.any(AbortSignal));
    expect(card.compareDocumentPosition(screen.getByText("model-Q4.gguf"))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  it("does not render raw HTML from a card", async () => {
    mocked.getLocalCatalogCard.mockResolvedValue({ markdown: "Intro\n\n<script>window.pwned = true</script>\n" });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    const card = await screen.findByRole("region", { name: "Model card" });
    expect(card.querySelector("script")).toBeNull();
    expect(card).toHaveTextContent("Intro");
  });

  it("renders benign embedded HTML from a card", async () => {
    mocked.getLocalCatalogCard.mockResolvedValue({ markdown: "Intro\n\n<b>bold</b> and <i>italic</i>\n" });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    const card = await screen.findByRole("region", { name: "Model card" });
    expect(card.querySelector("b")).not.toBeNull();
    expect(card.querySelector("i")).not.toBeNull();
    expect(card).toHaveTextContent("Intro bold and italic");
  });

  it("dispatches an open-url event when a raw <a> link is clicked", async () => {
    vi.mocked(requestURLOpen).mockClear();
    mocked.getLocalCatalogCard.mockResolvedValue({
      markdown: 'Intro\n\n<a href="https://example.com">link</a>\n',
    });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    const card = await screen.findByRole("region", { name: "Model card" });
    const link = card.querySelector('a[href="https://example.com"]');
    expect(link).not.toBeNull();
    await act(async () => {
      fireEvent.click(link!);
    });
    expect(requestURLOpen).toHaveBeenCalledWith("https://example.com", undefined);
  });

  it("does not load a raw <img src> and shows alt text instead", async () => {
    mocked.getLocalCatalogCard.mockResolvedValue({
      markdown: 'Intro\n\n<img src="https://tracker.example/p.png" alt="x">\n',
    });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    const card = await screen.findByRole("region", { name: "Model card" });
    expect(card.querySelector("img[src]")).toBeNull();
    expect(card).toHaveTextContent("Intro");
    expect(card).toHaveTextContent("x");
  });





  it("does not load an image from a card and shows its alt text instead", async () => {
    mocked.getLocalCatalogCard.mockResolvedValue({ markdown: "Intro ![x](https://tracker.example/p.png)\n" });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    const card = await screen.findByRole("region", { name: "Model card" });
    expect(card.querySelector("img")).toBeNull();
    expect(card.querySelector("[src]")).toBeNull();
    expect(card).toHaveTextContent("Intro");
    expect(card).toHaveTextContent("x");
  });

  it("shows nothing for a repo with an empty card and still lists its files", async () => {
    mocked.getLocalCatalogCard.mockResolvedValue({ markdown: "" });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    await waitFor(() => expect(mocked.getLocalCatalogCard).toHaveBeenCalled());
    expect(screen.queryByRole("region", { name: "Model card" })).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByText("model-Q4.gguf")).toBeInTheDocument();
  });

  it("shows a card error inline with Retry while the file list stays usable", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.getLocalCatalogCard.mockRejectedValueOnce(new ApiError("boom", 500));
    mocked.getLocalCatalogCard.mockResolvedValueOnce({ markdown: "# Back" });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    expect(await screen.findByText("Could not load the model card: boom")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Download model-Q4.gguf" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("heading", { name: "Back" })).toBeInTheDocument();
    expect(mocked.getLocalCatalogCard).toHaveBeenCalledTimes(2);
  });

  it("shows a Mixture of experts badge with its architecture for a MoE repo", async () => {
    mocked.getLocalCatalogArch.mockResolvedValue({ architecture: "qwen3moe", moe: true });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    const badge = await screen.findByText("Mixture of experts");
    expect(badge).toHaveAttribute("tabindex", "0");
    fireEvent.focus(badge);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "GGUF architecture qwen3moe. All experts stay in memory, so the memory figures count every expert.",
    );
    expect(mocked.getLocalCatalogArch).toHaveBeenCalledWith("org/vision-model", expect.any(AbortSignal));
  });

  it("shows no MoE label for a dense architecture and still lists the files", async () => {
    mocked.getLocalCatalogArch.mockResolvedValue({ architecture: "llama", moe: false });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    await waitFor(() => expect(mocked.getLocalCatalogArch).toHaveBeenCalled());
    await act(async () => {});
    expect(screen.queryByText("Mixture of experts")).toBeNull();
    expect(screen.queryByText(/Architecture unavailable/)).toBeNull();
    expect(screen.getByText("model-Q4.gguf")).toBeInTheDocument();
  });

  it("shows an architecture error line while the file list and the card stay usable", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.getLocalCatalogArch.mockRejectedValue(new ApiError("boom", 500));
    mocked.getLocalCatalogCard.mockResolvedValue({ markdown: "# Still here" });
    await openRepo([file({ path: "model-Q4.gguf" })]);
    expect(await screen.findByText("Architecture unavailable: boom")).toBeInTheDocument();
    expect(screen.queryByText("Mixture of experts")).toBeNull();
    expect(screen.getByRole("button", { name: "Download model-Q4.gguf" })).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Still here" })).toBeInTheDocument();
  });

  it("reads an MLX-tagged repo picked from the combined listing as read-only", async () => {
    mocked.listLocalCatalog.mockResolvedValue({
      models: [catalog({ id: "org/mlx-model", tags: ["mlx", "safetensors"] })],
      next: "",
    });
    mocked.getLocalCatalogFiles.mockResolvedValue({
      files: [file({ path: "model.safetensors", downloadable: false })],
      downloads_supported: true,
    });
    render(<ModelsView />);
    openDiscover();
    pickOption("Format", "GGUF / MLX");
    fireEvent.click(await screen.findByRole("button", { name: "org/mlx-model" }));
    expect(await screen.findByText("MLX downloads are not available yet. The files are listed for reference only.")).toBeInTheDocument();
    expect(screen.getByText("model.safetensors")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Download/ })).toBeNull();
  });

  it("sends the combined GGUF / MLX format", async () => {
    render(<ModelsView />);
    openDiscover();
    pickOption("Format", "GGUF / MLX");
    await waitFor(() =>
      expect(mocked.listLocalCatalog).toHaveBeenLastCalledWith(
        expect.objectContaining({ format: "gguf/mlx" }),
        expect.any(AbortSignal),
      ),
    );
  });
});
