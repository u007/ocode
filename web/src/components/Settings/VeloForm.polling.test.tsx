import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { api } from "../../api/client";
import type { VeloStatus } from "../../api/types";
import VeloForm from "./VeloForm";

const DISABLED: VeloStatus = { enabled: false, state: "disabled" };
const STARTING: VeloStatus = { enabled: true, state: "starting" };
const RUNNING: VeloStatus = { enabled: true, state: "running", version: "0.3.0" };
const INITIALIZING: VeloStatus = { enabled: true, state: "running", initializing: true };
const STARTING_LABEL = "Starting velo… this can take a while";
const INITIALIZING_LABEL = "Initializing velo… taking the first snapshot";
const SLOW_LABEL = "Still starting — velo is slow to respond (check the binary path)";

let getVeloStatus: Mock<typeof api.getVeloStatus>;
let setVelo: Mock<typeof api.setVelo>;

/** Advance fake time and let the resulting promise callbacks settle. */
async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

const saveButton = () => screen.getByRole("button", { name: "Save" });

beforeEach(() => {
  vi.useFakeTimers();
  getVeloStatus = vi.fn(async () => DISABLED);
  setVelo = vi.fn(async () => RUNNING);
  vi.spyOn(api, "getVeloStatus").mockImplementation(getVeloStatus);
  vi.spyOn(api, "setVelo").mockImplementation(setVelo);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("VeloForm while the watcher is starting", () => {
  it("shows the initial-snapshot spinner and polls while initializing", async () => {
    getVeloStatus.mockResolvedValue(INITIALIZING);
    render(<VeloForm project="/work/proj" />);
    await advance(0);

    expect(screen.getByText(INITIALIZING_LABEL)).toBeDefined();
    expect(screen.queryByText(STARTING_LABEL)).toBeNull();

    await advance(1500);
    expect(getVeloStatus).toHaveBeenCalledTimes(2);

    getVeloStatus.mockResolvedValue(RUNNING);
    await advance(1500);
    expect(getVeloStatus).toHaveBeenCalledTimes(3);
    expect(screen.queryByText(INITIALIZING_LABEL)).toBeNull();

    await advance(15_000);
    expect(getVeloStatus).toHaveBeenCalledTimes(3);
  });

  it("shows the spinner row, disables Save, and polls every 1.5s until running", async () => {
    getVeloStatus.mockResolvedValue(STARTING);
    render(<VeloForm project="/work/proj" />);
    await advance(0);

    expect(screen.getByText(STARTING_LABEL)).toBeDefined();
    expect(saveButton()).toBeDisabled();
    expect(getVeloStatus).toHaveBeenCalledTimes(1);

    await advance(1499);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);
    await advance(1);
    expect(getVeloStatus).toHaveBeenCalledTimes(2);

    getVeloStatus.mockResolvedValue(RUNNING);
    await advance(1500);
    expect(getVeloStatus).toHaveBeenCalledTimes(3);
    expect(screen.queryByText(STARTING_LABEL)).toBeNull();
    expect(saveButton()).toBeEnabled();

    // Polling stops once the state leaves "starting".
    await advance(15_000);
    expect(getVeloStatus).toHaveBeenCalledTimes(3);
  });

  it("shows the slow-start hint only after 10s of starting", async () => {
    getVeloStatus.mockResolvedValue(STARTING);
    render(<VeloForm project="/work/proj" />);
    await advance(0);

    await advance(9000);
    expect(screen.queryByText(SLOW_LABEL)).toBeNull();

    await advance(1000);
    expect(screen.getByText(SLOW_LABEL)).toBeDefined();
    // The spinner row stays alongside the hint.
    expect(screen.getByText(STARTING_LABEL)).toBeDefined();
  });

  it("stops polling on unmount", async () => {
    getVeloStatus.mockResolvedValue(STARTING);
    const { unmount } = render(<VeloForm project="/work/proj" />);
    await advance(0);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);

    unmount();
    await advance(10_000);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);
  });

  it("stops polling the old project when the project changes", async () => {
    getVeloStatus.mockImplementation(async (project: string) => (project === "/work/a" ? STARTING : DISABLED));
    const { rerender } = render(<VeloForm project="/work/a" />);
    await advance(0);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);

    rerender(<VeloForm project="/work/b" />);
    await advance(0);
    expect(screen.queryByText(STARTING_LABEL)).toBeNull();

    await advance(10_000);
    const polledA = getVeloStatus.mock.calls.filter(([project]) => project === "/work/a");
    expect(polledA).toHaveLength(1);
  });

  it("drops a poll that resolves after the project changed", async () => {
    // The old project's poll is still in flight when the user switches projects.
    // Its late answer must not replace the new project's status.
    let resolveOldPoll!: (status: VeloStatus) => void;
    let oldCalls = 0;
    getVeloStatus.mockImplementation(async (project: string) => {
      if (project !== "/work/a") return DISABLED;
      oldCalls += 1;
      if (oldCalls === 1) return STARTING;
      return new Promise<VeloStatus>((resolve) => {
        resolveOldPoll = resolve;
      });
    });
    const { rerender } = render(<VeloForm project="/work/a" />);
    await advance(0);
    await advance(1500);
    expect(oldCalls).toBe(2);

    rerender(<VeloForm project="/work/b" />);
    await advance(0);
    expect(screen.queryByText(STARTING_LABEL)).toBeNull();

    await act(async () => {
      resolveOldPoll(RUNNING);
    });
    expect(screen.queryByText("0.3.0")).toBeNull();
    expect(screen.queryByText(STARTING_LABEL)).toBeNull();
  });

  it("starts polling when a save returns starting", async () => {
    render(<VeloForm project="/work/proj" />);
    await advance(0);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);

    setVelo.mockResolvedValue(STARTING);
    fireEvent.click(screen.getByRole("checkbox", { name: "Enable Velo watch" }));
    fireEvent.click(saveButton());
    await advance(0);

    expect(screen.getByText(STARTING_LABEL)).toBeDefined();
    expect(saveButton()).toBeDisabled();

    getVeloStatus.mockResolvedValue(RUNNING);
    await advance(1500);
    expect(getVeloStatus).toHaveBeenCalledTimes(2);
    expect(screen.queryByText(STARTING_LABEL)).toBeNull();
  });

  it("keeps an in-progress binary edit when a poll returns", async () => {
    getVeloStatus.mockResolvedValue(STARTING);
    render(<VeloForm project="/work/proj" />);
    await advance(0);

    fireEvent.change(screen.getByPlaceholderText("Automatic (system, then bundled)"), {
      target: { value: "/my/velo" },
    });
    getVeloStatus.mockResolvedValue(RUNNING);
    await advance(1500);

    expect(screen.getByDisplayValue("/my/velo")).toBeDefined();
  });

  it("stops polling and shows the error when a poll read fails", async () => {
    getVeloStatus.mockResolvedValue(STARTING);
    render(<VeloForm project="/work/proj" />);
    await advance(0);

    getVeloStatus.mockRejectedValue(new Error("connection reset"));
    await advance(1500);
    expect(screen.getByText("connection reset")).toBeDefined();

    await advance(10_000);
    expect(getVeloStatus).toHaveBeenCalledTimes(2);
  });
});

describe("VeloForm does not poll otherwise", () => {
  it("does not poll a running watcher", async () => {
    getVeloStatus.mockResolvedValue(RUNNING);
    render(<VeloForm project="/work/proj" />);
    await advance(0);
    await advance(15_000);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);
  });

  it("does not poll a disabled watcher", async () => {
    getVeloStatus.mockResolvedValue(DISABLED);
    render(<VeloForm project="/work/proj" />);
    await advance(0);
    await advance(15_000);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);
  });

  it("does not poll when the state is error, and shows the message in red", async () => {
    getVeloStatus.mockResolvedValue({
      enabled: true,
      state: "error",
      message: "velo binary not found",
    });
    render(<VeloForm project="/work/proj" />);
    await advance(0);

    expect(screen.getByText("velo binary not found").className).toContain("text-red-400");
    await advance(15_000);
    expect(getVeloStatus).toHaveBeenCalledTimes(1);
  });

  it("keeps a non-error status message amber", async () => {
    getVeloStatus.mockResolvedValue({ enabled: true, state: "external", message: "managed elsewhere" });
    render(<VeloForm project="/work/proj" />);
    await advance(0);

    expect(screen.getByText("managed elsewhere").className).toContain("text-amber-400");
  });
});
