import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ModelsView } from "./ModelsView";
import { api, ApiError } from "@/api/client";
import type { BusEnvelope } from "@/lib/eventBus";
import type { LocalModel } from "@/api/types";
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
      revealLocalModel: vi.fn(),
      listLocalDownloads: vi.fn(),
      cancelLocalDownload: vi.fn(),
      startLocalDownload: vi.fn(),
      listLocalCatalog: vi.fn(),
      getLocalCatalogFiles: vi.fn(),
      getLocalServer: vi.fn(),
      updateLocalServer: vi.fn(),
      createLocalServerKey: vi.fn(),
      removeLocalServerKey: vi.fn(),
    },
  };
});

function emit(event: string, data: unknown) {
  act(() => {
    for (const h of bus.handlers.get(event) ?? []) h({ event, seq: 0, data, host: "" });
  });
}

function model(over: Partial<LocalModel> & { id: string }): LocalModel {
  return {
    source: "installed",
    repo: "owner/repo",
    file: "model.gguf",
    size: 1024,
    engine: "llamacpp",
    registered: true,
    enabled: true,
    port: 0,
    max_parallel: 1,
    context_size: 4096,
    state: "stopped",
    error: "",
    ...over,
  };
}

const QWEN = model({ id: "local/qwen-7b", size: 4_500_000_000 });
const PHI = model({ id: "local/phi-mini", source: "builtin", state: "ready", port: 8081 });

const mocked = vi.mocked(api);

function openTab(name: string) {
  fireEvent.mouseDown(screen.getByRole("tab", { name }), { button: 0 });
}

beforeEach(() => {
  vi.resetAllMocks();
  bus.handlers.clear();
  bus.reconnect.clear();
  mocked.listLocalModels.mockResolvedValue({ models: [QWEN, PHI] });
  mocked.listLocalDownloads.mockResolvedValue({ jobs: [] });
  mocked.listLocalCatalog.mockResolvedValue({ models: [], next: "" });
  mocked.startLocalModel.mockResolvedValue(undefined);
  mocked.stopLocalModel.mockResolvedValue(undefined);
  mocked.removeLocalModel.mockResolvedValue(undefined);
  mocked.revealLocalModel.mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
});

describe("ModelsView shell", () => {
  it("opens on Library and shows the four tabs", async () => {
    render(<ModelsView />);
    expect(screen.getByRole("tab", { name: "Library" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tab", { name: "Discover" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Downloads" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Server" })).toBeInTheDocument();
    await screen.findByText("qwen-7b");
  });

  it("reaches the Server tab from the shell and shows its settings", async () => {
    mocked.getLocalServer.mockResolvedValue({
      enabled: false,
      port: 8080,
      max_loaded: 2,
      api_key_set: false,
      status: "stopped",
      error: "",
      base_url: "",
    });
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    openTab("Server");
    expect(screen.getByRole("tab", { name: "Server" })).toHaveAttribute("aria-selected", "true");
    expect(
      await screen.findByRole("switch", { name: "Serve local models to other programs" }),
    ).toHaveAttribute("aria-checked", "false");
    expect(screen.getByText("Stopped")).toBeInTheDocument();
    expect(mocked.getLocalServer).toHaveBeenCalledTimes(1);
  });

  it("shows the empty downloads state on the Downloads tab", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    openTab("Downloads");
    expect(await screen.findByText("No downloads yet. Find a model in Discover.")).toBeInTheDocument();
  });
});

describe("LibraryTab", () => {
  it("renders rows with names without the local/ prefix, engine, size, state and port", async () => {
    render(<ModelsView />);
    const row = (await screen.findByText("qwen-7b")).closest("article");
    expect(row).not.toBeNull();
    const qwen = within(row!);
    expect(qwen.getByText("Installed")).toBeInTheDocument();
    expect(qwen.getByText("llama.cpp")).toBeInTheDocument();
    expect(qwen.getByText("4.2 GB")).toBeInTheDocument();
    expect(qwen.getByText("Stopped")).toBeInTheDocument();
    expect(qwen.getByText("—")).toBeInTheDocument();

    const phi = within(screen.getByText("phi-mini").closest("article")!);
    expect(phi.getByText("Built-in")).toBeInTheDocument();
    expect(phi.getByText("Ready")).toBeInTheDocument();
    expect(phi.getByText("8081")).toBeInTheDocument();
  });

  it("reflects a local_model_state event on the matching row", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    expect(screen.queryByRole("button", { name: "Stop qwen-7b" })).toBeNull();

    emit("local_model_state", { id: "local/qwen-7b", state: "ready", error: "" });

    expect(await screen.findByRole("button", { name: "Stop qwen-7b" })).toBeInTheDocument();
    const row = within(screen.getByText("qwen-7b").closest("article")!);
    expect(row.getByText("Ready")).toBeInTheDocument();
    // The list is not refetched for a model it already has.
    expect(mocked.listLocalModels).toHaveBeenCalledTimes(1);
  });

  it("refetches the list when a state event names a model it does not have", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    emit("local_model_state", { id: "local/new-one", state: "starting", error: "" });
    await waitFor(() => expect(mocked.listLocalModels).toHaveBeenCalledTimes(2));
  });

  it("refetches the list when a model is removed, even one the list still shows", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    emit("local_model_state", { id: "local/qwen-7b", state: "removed", error: "" });
    await waitFor(() => expect(mocked.listLocalModels).toHaveBeenCalledTimes(2));
  });

  it("refetches the list for a state event it cannot apply to a known row", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    emit("local_model_state", { id: "local/qwen-7b", state: "gone", error: "" });
    await waitFor(() => expect(mocked.listLocalModels).toHaveBeenCalledTimes(2));
  });

  it("hides Remove while a model is starting, and keeps Stop", async () => {
    mocked.listLocalModels.mockResolvedValue({ models: [model({ id: "local/qwen-7b", state: "starting" })] });
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    expect(screen.getByRole("button", { name: "Stop qwen-7b" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Remove qwen-7b" })).toBeNull();
  });

  it("shows an em dash labelled Size unknown for a model with size 0, not 0 B", async () => {
    mocked.listLocalModels.mockResolvedValue({
      models: [model({ id: "local/phi-mini", source: "builtin", size: 0 })],
    });
    render(<ModelsView />);
    const row = within((await screen.findByText("phi-mini")).closest("article")!);
    expect(row.getByRole("img", { name: "Size unknown" })).toHaveTextContent("—");
    expect(row.queryByText("0 B")).toBeNull();
  });

  it("still shows the formatted size for a model with a known size", async () => {
    render(<ModelsView />);
    const row = within((await screen.findByText("qwen-7b")).closest("article")!);
    expect(row.getByText("4.2 GB")).toBeInTheDocument();
    expect(row.queryByRole("img", { name: "Size unknown" })).toBeNull();
  });

  it("offers no Remove for an unregistered built-in, but keeps Start", async () => {
    mocked.listLocalModels.mockResolvedValue({
      models: [model({ id: "local/phi-mini", source: "builtin", registered: false, state: "stopped" })],
    });
    render(<ModelsView />);
    await screen.findByText("phi-mini");
    expect(screen.queryByRole("button", { name: "Remove phi-mini" })).toBeNull();
    expect(screen.getByRole("button", { name: "Start phi-mini" })).toBeInTheDocument();
  });

  it("keeps Remove for a registered built-in", async () => {
    render(<ModelsView />);
    await screen.findByText("phi-mini");
    expect(screen.getByRole("button", { name: "Remove phi-mini" })).toBeInTheDocument();
  });

  it("keeps Remove for an installed model even when it is not registered", async () => {
    mocked.listLocalModels.mockResolvedValue({
      models: [model({ id: "local/qwen-7b", source: "installed", registered: false, state: "stopped" })],
    });
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    expect(screen.getByRole("button", { name: "Remove qwen-7b" })).toBeInTheDocument();
  });

  it("refetches while a model is starting every 3 seconds, and stops once none is", async () => {
    vi.useFakeTimers();
    try {
      mocked.listLocalModels.mockResolvedValue({ models: [model({ id: "local/qwen-7b", state: "starting" }), PHI] });
      render(<ModelsView />);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(mocked.listLocalModels).toHaveBeenCalledTimes(1);

      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIVE_REFRESH_INTERVAL_MS);
      });
      expect(mocked.listLocalModels).toHaveBeenCalledTimes(2);

      // The server now reports the model stopped, so the timer is released.
      mocked.listLocalModels.mockResolvedValue({ models: [QWEN, PHI] });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIVE_REFRESH_INTERVAL_MS);
      });
      expect(mocked.listLocalModels).toHaveBeenCalledTimes(3);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(LIVE_REFRESH_INTERVAL_MS * 3);
      });
      expect(mocked.listLocalModels).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  });

  it("Start calls the API with the model id, then reconciles with a refetch", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    fireEvent.click(screen.getByRole("button", { name: "Start qwen-7b" }));
    await waitFor(() => expect(mocked.startLocalModel).toHaveBeenCalledWith("local/qwen-7b"));
    await waitFor(() => expect(mocked.listLocalModels).toHaveBeenCalledTimes(2));
  });

  it("Stop calls the API with the model id", async () => {
    render(<ModelsView />);
    await screen.findByText("phi-mini");
    fireEvent.click(screen.getByRole("button", { name: "Stop phi-mini" }));
    await waitFor(() => expect(mocked.stopLocalModel).toHaveBeenCalledWith("local/phi-mini"));
  });

  it("Show in folder calls the reveal API with the installed model id, and only for installed models", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    expect(screen.queryByRole("button", { name: "Show phi-mini in file manager" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Show qwen-7b in file manager" }));
    await waitFor(() => expect(mocked.revealLocalModel).toHaveBeenCalledWith("local/qwen-7b"));
  });

  it("Remove on a built-in model says it only unregisters it and deletes no files", async () => {
    render(<ModelsView />);
    await screen.findByText("phi-mini");

    fireEvent.click(screen.getByRole("button", { name: "Remove phi-mini" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/unregisters it from your local models/)).toBeInTheDocument();
    expect(within(dialog).getByText(/no files are deleted/)).toBeInTheDocument();
    expect(within(dialog).queryByText(/deletes its installed files/)).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("Remove requires confirmation and names the model and the file deletion", async () => {
    render(<ModelsView />);
    await screen.findByText("qwen-7b");

    fireEvent.click(screen.getByRole("button", { name: "Remove qwen-7b" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Remove qwen-7b?")).toBeInTheDocument();
    expect(within(dialog).getByText(/deletes its installed files from disk/)).toBeInTheDocument();
    expect(mocked.removeLocalModel).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(mocked.removeLocalModel).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Remove qwen-7b" }));
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove model" }));
    await waitFor(() => expect(mocked.removeLocalModel).toHaveBeenCalledWith("local/qwen-7b"));
  });

  it("shows an inline error when an action fails and keeps the list", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.startLocalModel.mockRejectedValue(new ApiError("port already in use", 409));
    render(<ModelsView />);
    await screen.findByText("qwen-7b");
    fireEvent.click(screen.getByRole("button", { name: "Start qwen-7b" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not start qwen-7b: port already in use");
    expect(screen.getByText("qwen-7b")).toBeInTheDocument();
  });

  it("shows an empty state that points to Discover", async () => {
    mocked.listLocalModels.mockResolvedValue({ models: [] });
    render(<ModelsView />);
    expect(await screen.findByText("No local models yet.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Go to Discover" }));
    expect(screen.getByRole("tab", { name: "Discover" })).toHaveAttribute("aria-selected", "true");
  });

  it("shows a load error inline and retries", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    mocked.listLocalModels.mockRejectedValueOnce(new ApiError("backend down", 500));
    render(<ModelsView />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not load the model list: backend down");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("qwen-7b")).toBeInTheDocument();
    expect(mocked.listLocalModels).toHaveBeenCalledTimes(2);
    expect(console.error).toHaveBeenCalled();
  });
});
