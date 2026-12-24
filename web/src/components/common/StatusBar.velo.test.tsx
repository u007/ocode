import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import { api } from "../../api/client";
import type { VeloStatus } from "../../api/types";
import StatusBar from "./StatusBar";

// jsdom ships no matchMedia; StatusBar reads the mobile breakpoint.
beforeAll(() => {
  window.matchMedia = ((media: string) => ({
    matches: false,
    media,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
});

vi.mock("../../stores/projectStore", () => ({
  findTabForSession: () => undefined,
  findProjectPathForTab: () => undefined,
  useProjectState: () => ({ state: {}, activeTabId: "s1" }),
}));

const state = {
  spendingUSD: 0,
  slice: {
    isStreaming: false,
    error: null as string | null,
    live: [] as unknown[],
    tuiStatus: { cwd: "/repo", session_id: "s1" } as Record<string, unknown> | null,
    turnActive: false,
  },
};

vi.mock("../../stores/chatStore", () => ({
  useChatSelector: (sel: (s: unknown) => unknown) => sel(state),
  getSessionSlice: (s: typeof state) => s.slice,
  useChatDispatch: () => vi.fn(),
  useChatStateRef: () => ({ current: state }),
}));

vi.mock("../../lib/sessionWorkspace", () => ({
  useSessionWorkspace: () => ({ worktrees: null, state: "ready" }),
  describeSessionWorkspace: () => null,
}));

vi.mock("../../components/Speech/SpeechProvider", () => ({
  useSpeech: () => ({ toolbarVisible: false, toggleToolbar: vi.fn() }),
}));

const DISABLED: VeloStatus = { enabled: false, state: "disabled" };
const STARTING: VeloStatus = { enabled: true, state: "starting" };
const RUNNING: VeloStatus = { enabled: true, state: "running" };

let getVeloStatus: Mock<typeof api.getVeloStatus>;

async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

beforeEach(() => {
  vi.useFakeTimers();
  state.slice.tuiStatus = { cwd: "/repo", session_id: "s1" };
  getVeloStatus = vi.fn(async () => DISABLED);
  vi.spyOn(api, "getVeloStatus").mockImplementation(getVeloStatus);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("StatusBar velo initialization indicator", () => {
  it("shows while starting and polls until it leaves initialization", async () => {
    getVeloStatus.mockResolvedValue(STARTING);
    render(<StatusBar />);
    await advance(0);

    expect(getVeloStatus).toHaveBeenCalledWith("/repo", undefined);
    expect(screen.getByText("velo initializing")).toBeTruthy();
    expect(screen.getByText("· 0s")).toBeTruthy();

    await advance(1000);
    expect(screen.getByText("· 1s")).toBeTruthy();

    getVeloStatus.mockResolvedValue(RUNNING);
    await advance(500);
    expect(getVeloStatus).toHaveBeenCalledTimes(2);
    expect(screen.queryByText("velo initializing")).toBeNull();

    await advance(3000);
    expect(getVeloStatus).toHaveBeenCalledTimes(2);
  });

  it("shows while the first snapshot is being taken", async () => {
    getVeloStatus.mockResolvedValue({ enabled: true, state: "running", initializing: true });
    render(<StatusBar />);
    await advance(0);
    expect(screen.getByText("velo initializing")).toBeTruthy();
  });

  it("re-reads when a toggle event fires", async () => {
    render(<StatusBar />);
    await advance(0);
    expect(screen.queryByText("velo initializing")).toBeNull();
    expect(getVeloStatus).toHaveBeenCalledTimes(1);

    getVeloStatus.mockResolvedValue(STARTING);
    await act(async () => {
      window.dispatchEvent(new CustomEvent("ocode:velo-changed"));
    });
    await advance(0);
    expect(getVeloStatus).toHaveBeenCalledTimes(2);
    expect(screen.getByText("velo initializing")).toBeTruthy();
  });
});
