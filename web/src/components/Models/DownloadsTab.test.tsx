import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ModelsView } from "./ModelsView";
import { api, ApiError } from "@/api/client";
import type { BusEnvelope } from "@/lib/eventBus";
import type { LocalDownloadJob } from "@/api/types";
import { LIVE_REFRESH_INTERVAL_MS } from "./format";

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

function job(over: Partial<LocalDownloadJob> & { id: string }): LocalDownloadJob {
  return {
    repo: "org/model",
    file: "model.gguf",
    mmproj_file: "",
    done: 0,
    total: 100,
    state: "downloading",
    error: "",
    model_id: "",
    ...over,
  };
}

const mocked = vi.mocked(api);

function openDownloads() {
  fireEvent.mouseDown(screen.getByRole("tab", { name: "Downloads" }), { button: 0 });
}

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

describe("DownloadsTab", () => {
  it("loads the initial list with a progress bar and byte counts", async () => {
    mocked.listLocalDownloads.mockResolvedValue({
      jobs: [job({ id: "job-1", file: "alpha.gguf", done: 50, total: 100 })],
    });
    render(<ModelsView />);
    openDownloads();

    expect(await screen.findByText("Downloading")).toBeInTheDocument();
    expect(screen.getByText("50 B of 100 B")).toBeInTheDocument();
    const bar = screen.getByRole("progressbar", { name: "Progress for alpha.gguf" });
    expect(bar).toHaveAttribute("aria-valuenow", "50");
    expect(mocked.listLocalDownloads).toHaveBeenCalledTimes(1);
  });

  it("refetches every 3 seconds while a job is active, and stops once none is", async () => {
    vi.useFakeTimers();
    try {
      mocked.listLocalDownloads.mockResolvedValue({ jobs: [job({ id: "job-1", file: "alpha.gguf" })] });
      render(<ModelsView />);
      openDownloads();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(mocked.listLocalDownloads).toHaveBeenCalledTimes(1);

      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIVE_REFRESH_INTERVAL_MS);
      });
      expect(mocked.listLocalDownloads).toHaveBeenCalledTimes(2);

      // The server now reports the job completed, so the timer is released.
      mocked.listLocalDownloads.mockResolvedValue({
        jobs: [job({ id: "job-1", file: "alpha.gguf", state: "completed", done: 100 })],
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIVE_REFRESH_INTERVAL_MS);
      });
      expect(mocked.listLocalDownloads).toHaveBeenCalledTimes(3);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIVE_REFRESH_INTERVAL_MS * 3);
      });
      expect(mocked.listLocalDownloads).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  });

  it("applies a local_download event to the matching job only", async () => {
    mocked.listLocalDownloads.mockResolvedValue({
      jobs: [
        job({ id: "job-1", file: "alpha.gguf", done: 10, total: 100 }),
        job({ id: "job-2", file: "beta.gguf", done: 0, total: 100 }),
      ],
    });
    render(<ModelsView />);
    openDownloads();
    await screen.findByText("beta.gguf");

    emit("local_download", job({ id: "job-2", file: "beta.gguf", done: 80, total: 100, state: "downloading" }));

    const betaRow = within(screen.getByText("beta.gguf").closest("li")!);
    expect(await betaRow.findByText("80 B of 100 B")).toBeInTheDocument();
    const alphaRow = within(screen.getByText("alpha.gguf").closest("li")!);
    expect(alphaRow.getByText("10 B of 100 B")).toBeInTheDocument();
  });

  it("prepends a job that the list does not have yet", async () => {
    render(<ModelsView />);
    openDownloads();
    expect(await screen.findByText("No downloads yet. Find a model in Discover.")).toBeInTheDocument();

    emit("local_download", job({ id: "job-new", file: "fresh.gguf", state: "queued", done: 0, total: 0 }));

    expect(await screen.findByText("fresh.gguf")).toBeInTheDocument();
    expect(screen.getByText("Queued")).toBeInTheDocument();
  });

  it("shows a failed job's error and retries it with the same repo and file", async () => {
    mocked.listLocalDownloads.mockResolvedValue({
      jobs: [job({ id: "job-f", repo: "org/model", file: "gamma.gguf", state: "failed", error: "connection reset", done: 40 })],
    });
    mocked.startLocalDownload.mockResolvedValue({
      job: job({ id: "job-retry", repo: "org/model", file: "gamma.gguf", state: "queued", done: 0 }),
    });
    render(<ModelsView />);
    openDownloads();

    expect(await screen.findByText("connection reset")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Retry download of gamma.gguf" }));

    await waitFor(() => expect(mocked.startLocalDownload).toHaveBeenCalledWith({ repo: "org/model", file: "gamma.gguf" }));
    expect(mocked.startLocalDownload.mock.calls[0]![0]).not.toHaveProperty("mmproj_file");
    // The retry's own job is added from the POST answer.
    await waitFor(() => expect(screen.getByText("Queued")).toBeInTheDocument());
    expect(screen.getByText("Failed")).toBeInTheDocument();
  });

  it("retries a job with a projector with the projector as well", async () => {
    mocked.listLocalDownloads.mockResolvedValue({
      jobs: [job({ id: "job-v", repo: "org/vision", file: "vis.gguf", state: "failed", error: "reset", mmproj_file: "mmproj-vis.gguf" })],
    });
    mocked.startLocalDownload.mockResolvedValue({
      job: job({ id: "job-v2", repo: "org/vision", file: "vis.gguf", state: "queued", mmproj_file: "mmproj-vis.gguf" }),
    });
    render(<ModelsView />);
    openDownloads();

    fireEvent.click(await screen.findByRole("button", { name: "Retry download of vis.gguf" }));

    await waitFor(() =>
      expect(mocked.startLocalDownload).toHaveBeenCalledWith({
        repo: "org/vision",
        file: "vis.gguf",
        mmproj_file: "mmproj-vis.gguf",
      }),
    );
  });

  it("shows a retry failure inline", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.listLocalDownloads.mockResolvedValue({
      jobs: [job({ id: "job-c", file: "delta.gguf", state: "cancelled" })],
    });
    mocked.startLocalDownload.mockRejectedValue(new ApiError("repo not found", 404));
    render(<ModelsView />);
    openDownloads();
    fireEvent.click(await screen.findByRole("button", { name: "Retry download of delta.gguf" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not retry delta.gguf: repo not found");
    expect(console.error).toHaveBeenCalled();
  });

  it("cancels an active job by id, then reconciles with a refetch", async () => {
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [job({ id: "job-x", file: "epsilon.gguf", state: "downloading" })] })
      .mockResolvedValueOnce({ jobs: [job({ id: "job-x", file: "epsilon.gguf", state: "cancelled", done: 30 })] });
    mocked.cancelLocalDownload.mockResolvedValue(undefined);
    render(<ModelsView />);
    openDownloads();

    fireEvent.click(await screen.findByRole("button", { name: "Cancel download of epsilon.gguf" }));
    await waitFor(() => expect(mocked.cancelLocalDownload).toHaveBeenCalledWith("job-x"));
    expect(await screen.findByText("Cancelled")).toBeInTheDocument();
    expect(mocked.listLocalDownloads).toHaveBeenCalledTimes(2);
    // Cancelled jobs are retryable, not cancellable.
    expect(screen.queryByRole("button", { name: "Cancel download of epsilon.gguf" })).toBeNull();
    expect(screen.getByRole("button", { name: "Retry download of epsilon.gguf" })).toBeInTheDocument();
  });

  it("a completed job links to the Library tab", async () => {
    mocked.listLocalDownloads.mockResolvedValue({
      jobs: [job({ id: "job-done", file: "zeta.gguf", state: "completed", done: 100, total: 100, model_id: "local/zeta" })],
    });
    render(<ModelsView />);
    openDownloads();
    fireEvent.click(await screen.findByRole("button", { name: "Open in Library" }));
    expect(screen.getByRole("tab", { name: "Library" })).toHaveAttribute("aria-selected", "true");
  });

  it("shows an inline error and a retry when the list cannot load", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.listLocalDownloads.mockRejectedValueOnce(new ApiError("store locked", 500));
    render(<ModelsView />);
    openDownloads();
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not load downloads: store locked");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("No downloads yet. Find a model in Discover.")).toBeInTheDocument();
  });
});
