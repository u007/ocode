import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { api } from "@/api/client";
import type { BusEnvelope } from "@/lib/eventBus";
import type { LocalDownloadJob } from "@/api/types";
import { useLocalDownloads } from "./useLocalDownloads";
import { LIVE_REFRESH_INTERVAL_MS } from "./format";

const bus = vi.hoisted(() => ({
  handlers: new Map<string, Set<(env: BusEnvelope) => void>>(),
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
    onReconnect: () => () => {},
  },
}));

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    api: { ...actual.api, listLocalDownloads: vi.fn() },
  };
});

const mocked = vi.mocked(api);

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

/** Delivers a `local_download` frame the way the bus does. */
function sseJob(j: LocalDownloadJob) {
  for (const h of bus.handlers.get("local_download") ?? []) {
    h({ event: "local_download", seq: 0, data: j, host: "" });
  }
}

const running = job({ id: "j1", state: "downloading" });
const completed = job({ id: "j1", state: "completed", done: 100, model_id: "org/model-q4" });

beforeEach(() => {
  bus.handlers.clear();
  mocked.listLocalDownloads.mockReset();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("useLocalDownloads completion detection", () => {
  it("fires onCompleted when the 3s poll sees a completion the SSE stream dropped", async () => {
    vi.useFakeTimers();
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [running] })
      .mockResolvedValue({ jobs: [completed] });
    const onCompleted = vi.fn();

    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    // Flush the initial list read, then let the poll interval run once.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(result.current.jobs[0].state).toBe("downloading");
    expect(onCompleted).not.toHaveBeenCalled();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(LIVE_REFRESH_INTERVAL_MS);
    });

    expect(result.current.jobs[0].state).toBe("completed");
    expect(onCompleted).toHaveBeenCalledTimes(1);
  });

  it("fires once when the poll sees a completion and the SSE event for it arrives after", async () => {
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [running] })
      .mockResolvedValue({ jobs: [completed] });
    const onCompleted = vi.fn();

    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await act(async () => {});
    await act(async () => {
      await result.current.refresh();
    });
    expect(onCompleted).toHaveBeenCalledTimes(1);

    act(() => sseJob(completed));
    await act(async () => {
      await result.current.refresh();
    });

    expect(onCompleted).toHaveBeenCalledTimes(1);
  });

  it("fires once when the SSE event for a completion arrives before the poll sees it", async () => {
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [running] })
      .mockResolvedValue({ jobs: [completed] });
    const onCompleted = vi.fn();

    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await act(async () => {});

    act(() => sseJob(completed));
    expect(onCompleted).toHaveBeenCalledTimes(1);
    await act(async () => {
      await result.current.refresh();
    });

    expect(onCompleted).toHaveBeenCalledTimes(1);
  });

  it("does not fire for jobs already completed when the list first loads", async () => {
    mocked.listLocalDownloads.mockResolvedValue({ jobs: [completed] });
    const onCompleted = vi.fn();

    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await act(async () => {});
    await act(async () => {
      await result.current.refresh();
    });

    expect(result.current.jobs[0].state).toBe("completed");
    expect(onCompleted).not.toHaveBeenCalled();
  });

  it("fires for a job that first appears already completed after the list has loaded", async () => {
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [] })
      .mockResolvedValue({ jobs: [completed] });
    const onCompleted = vi.fn();

    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await act(async () => {});
    await act(async () => {
      await result.current.refresh();
    });

    expect(onCompleted).toHaveBeenCalledTimes(1);
  });
});

describe("useLocalDownloads poll versus SSE ordering", () => {
  /** A list read the test resolves by hand, so the poll can be in flight while events land. */
  function gatedListRead() {
    let resolve!: (v: { jobs: LocalDownloadJob[] }) => void;
    const read = new Promise<{ jobs: LocalDownloadJob[] }>((r) => {
      resolve = r;
    });
    return { read, resolve: (jobs: LocalDownloadJob[]) => resolve({ jobs }) };
  }

  it("does not let a poll that began before a completion event overwrite it", async () => {
    const gate = gatedListRead();
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [running] })
      .mockImplementationOnce(() => gate.read);
    const onCompleted = vi.fn();

    const { result } = renderHook(() => useLocalDownloads({ onCompleted }));
    await act(async () => {});

    let pending!: Promise<void>;
    act(() => {
      pending = result.current.refresh();
    });
    // The completion event lands while the GET is still in flight.
    act(() => sseJob(completed));
    // The GET then answers with the older "downloading" row.
    await act(async () => {
      gate.resolve([running]);
      await pending;
    });

    expect(result.current.jobs[0].state).toBe("completed");
    expect(onCompleted).toHaveBeenCalledTimes(1);
  });

  it("still applies a poll row for a job whose last event arrived before the poll began", async () => {
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [running] })
      .mockResolvedValue({ jobs: [job({ id: "j1", state: "downloading", done: 60 })] });

    const { result } = renderHook(() => useLocalDownloads());
    await act(async () => {});

    act(() => sseJob(job({ id: "j1", state: "downloading", done: 50 })));
    await act(async () => {
      await result.current.refresh();
    });

    expect(result.current.jobs[0].done).toBe(60);
  });

  it("keeps a job that an event created while the poll was in flight, even though the poll omits it", async () => {
    const gate = gatedListRead();
    mocked.listLocalDownloads
      .mockResolvedValueOnce({ jobs: [] })
      .mockImplementationOnce(() => gate.read);

    const { result } = renderHook(() => useLocalDownloads());
    await act(async () => {});

    let pending!: Promise<void>;
    act(() => {
      pending = result.current.refresh();
    });
    act(() => sseJob(running));
    await act(async () => {
      gate.resolve([]);
      await pending;
    });

    expect(result.current.jobs.map((j) => j.id)).toEqual(["j1"]);
  });
});
