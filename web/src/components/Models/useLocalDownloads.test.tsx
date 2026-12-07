import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { api } from "@/api/client";
import type { LocalDownloadJob } from "@/api/types";
import type { BusEnvelope } from "@/lib/eventBus";
import { useLocalDownloads } from "./useLocalDownloads";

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
    api: { ...actual.api, listLocalDownloads: vi.fn() },
  };
});

function job(id: string, state: LocalDownloadJob["state"]): LocalDownloadJob {
  return {
    id,
    repo: "org/repo",
    file: `${id}.gguf`,
    mmproj_file: "",
    done: 0,
    total: 0,
    state,
    error: "",
    model_id: state === "completed" ? `local/${id}` : "",
  };
}

function emit(event: string, data: unknown, host = "") {
  act(() => {
    for (const h of bus.handlers.get(event) ?? []) h({ event, seq: 0, data, host });
  });
}

const list = vi.mocked(api.listLocalDownloads);

beforeEach(() => {
  bus.handlers.clear();
  bus.reconnect.clear();
  vi.clearAllMocks();
});

afterEach(() => {
  cleanup();
});

describe("useLocalDownloads onCompleted", () => {
  it("does not fire for a job that was already completed on the first load", async () => {
    list.mockResolvedValue({ jobs: [job("a", "completed")] });
    const onCompleted = vi.fn();
    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await waitFor(() => expect(result.current.status).toBe("ready"));

    await act(async () => {
      await result.current.refresh();
    });

    expect(onCompleted).not.toHaveBeenCalled();
  });

  it("fires once when a poll sees a job newly completed after a dropped event", async () => {
    list.mockResolvedValue({ jobs: [job("a", "completed"), job("b", "downloading")] });
    const onCompleted = vi.fn();
    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await waitFor(() => expect(result.current.status).toBe("ready"));

    list.mockResolvedValue({ jobs: [job("a", "completed"), job("b", "completed")] });
    await act(async () => {
      await result.current.refresh();
    });
    expect(onCompleted).toHaveBeenCalledTimes(1);

    await act(async () => {
      await result.current.refresh();
    });
    expect(onCompleted).toHaveBeenCalledTimes(1);
  });

  it("does not fire again for a job the event path already reported", async () => {
    list.mockResolvedValue({ jobs: [job("b", "queued")] });
    const onCompleted = vi.fn();
    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await waitFor(() => expect(result.current.status).toBe("ready"));

    emit("local_download", job("b", "completed"));
    expect(onCompleted).toHaveBeenCalledTimes(1);

    list.mockResolvedValue({ jobs: [job("b", "completed")] });
    await act(async () => {
      await result.current.refresh();
    });
    expect(onCompleted).toHaveBeenCalledTimes(1);
  });

  it("ignores a local_download frame relayed from a remote host", async () => {
    list.mockResolvedValue({ jobs: [] });
    const onCompleted = vi.fn();
    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await waitFor(() => expect(result.current.status).toBe("ready"));

    emit("local_download", job("remote", "completed"), "box");

    expect(onCompleted).not.toHaveBeenCalled();
    expect(result.current.jobs.some((j) => j.id === "remote")).toBe(false);
  });
});
