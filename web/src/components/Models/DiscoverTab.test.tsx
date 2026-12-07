import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ModelsView } from "./ModelsView";
import { api, ApiError } from "@/api/client";
import type { BusEnvelope } from "@/lib/eventBus";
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
