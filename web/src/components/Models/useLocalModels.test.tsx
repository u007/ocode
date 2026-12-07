import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { api } from "@/api/client";
import type { LocalModel } from "@/api/types";
import type { BusEnvelope } from "@/lib/eventBus";
import { useLocalModels } from "./useLocalModels";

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
    api: { ...actual.api, listLocalModels: vi.fn() },
  };
});

function model(id: string, state: LocalModel["state"]): LocalModel {
  return { id, state, error: "" } as unknown as LocalModel;
}

function emit(event: string, data: unknown, host = "") {
  act(() => {
    for (const h of bus.handlers.get(event) ?? []) h({ event, seq: 0, data, host });
  });
}

const list = vi.mocked(api.listLocalModels);

beforeEach(() => {
  bus.handlers.clear();
  bus.reconnect.clear();
  vi.clearAllMocks();
});

afterEach(() => {
  cleanup();
});

describe("useLocalModels relayed events", () => {
  it("ignores a local_model_state frame relayed from a remote host for a known model", async () => {
    list.mockResolvedValue({ models: [model("local/a", "stopped")] } as never);
    const { result } = renderHook(() => useLocalModels());
    await waitFor(() => expect(result.current.status).toBe("ready"));

    emit("local_model_state", { id: "local/a", state: "ready", error: "" }, "box");

    expect(result.current.models[0].state).toBe("stopped");
  });

  it("does not refetch the local list for a remote host's frame naming an unknown model", async () => {
    list.mockResolvedValue({ models: [model("local/a", "stopped")] } as never);
    const { result } = renderHook(() => useLocalModels());
    await waitFor(() => expect(result.current.status).toBe("ready"));
    expect(list).toHaveBeenCalledTimes(1);

    emit("local_model_state", { id: "local/remote-only", state: "ready", error: "" }, "box");

    expect(list).toHaveBeenCalledTimes(1);
  });
});
