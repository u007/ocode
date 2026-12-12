import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { api } from "../../api/client";
import type { VeloStatus } from "../../api/types";
import VeloForm from "./VeloForm";

const DISABLED: VeloStatus = { enabled: false, state: "disabled" };
const RUNNING: VeloStatus = {
  enabled: true,
  state: "running",
  pid: 123,
  version: "0.3.0",
  store: "/work/proj/.velo",
  last_snapshot: "2026-12-11T10:00:00Z",
};

let getVeloStatus: Mock<typeof api.getVeloStatus>;
let setVelo: Mock<typeof api.setVelo>;

beforeEach(() => {
  getVeloStatus = vi.fn(async () => DISABLED);
  setVelo = vi.fn(async () => RUNNING);
  vi.spyOn(api, "getVeloStatus").mockImplementation(getVeloStatus);
  vi.spyOn(api, "setVelo").mockImplementation(setVelo);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("VeloForm", () => {
  it("shows the disabled status and saves an enable toggle", async () => {
    render(<VeloForm project="/work/proj" />);

    await waitFor(() => expect(getVeloStatus).toHaveBeenCalledWith("/work/proj", undefined));
    await waitFor(() => expect(screen.getByText("disabled")).toBeDefined());

    fireEvent.click(screen.getByRole("checkbox", { name: "Enable Velo watch" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(setVelo).toHaveBeenCalledWith(
        { project: "/work/proj", enabled: true, binary: "" },
        undefined,
      ),
    );
    // The save response replaces the displayed status.
    await waitFor(() => expect(screen.getByText("running")).toBeDefined());
  });

  it("asks for a project and disables the controls when none is open", () => {
    render(<VeloForm />);

    expect(screen.getByText("Open a project first.")).toBeDefined();
    expect(screen.getByRole("checkbox", { name: "Enable Velo watch" })).toBeDisabled();
    expect(screen.getByPlaceholderText("Automatic (system, then bundled)")).toBeDisabled();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(getVeloStatus).not.toHaveBeenCalled();
  });

  it("warns that .velo keeps copies of .env and deleted files", () => {
    render(<VeloForm />);

    const warning = screen.getByTestId("velo-warning");
    expect(warning.textContent).toContain(".env");
    expect(warning.textContent).toContain("deleted from the project");
    expect(warning.textContent).toContain(".velo");
  });

  it("passes the remote host to both calls", async () => {
    render(<VeloForm project="/work/proj" host="box" />);

    await waitFor(() => expect(getVeloStatus).toHaveBeenCalledWith("/work/proj", "box"));
    await waitFor(() => expect(screen.getByText("disabled")).toBeDefined());

    fireEvent.click(screen.getByRole("checkbox", { name: "Enable Velo watch" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(setVelo).toHaveBeenCalledWith(
        { project: "/work/proj", enabled: true, binary: "" },
        "box",
      ),
    );
  });

  it("sends the binary override from the input", async () => {
    render(<VeloForm project="/work/proj" />);
    await waitFor(() => expect(screen.getByText("disabled")).toBeDefined());

    fireEvent.change(screen.getByPlaceholderText("Automatic (system, then bundled)"), {
      target: { value: "/opt/velo" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(setVelo).toHaveBeenCalledWith(
        { project: "/work/proj", enabled: false, binary: "/opt/velo" },
        undefined,
      ),
    );
  });

  it("seeds the input from configured_binary, not the resolved binary", async () => {
    // The resolved path is version-specific. Seeding the field from it would
    // pin that path back as an override on the next save.
    getVeloStatus.mockResolvedValue({
      enabled: true,
      state: "running",
      binary: "/usr/bin/velo",
      configured_binary: "/opt/velo",
    });
    render(<VeloForm project="/work/proj" />);

    await waitFor(() => expect(screen.getByDisplayValue("/opt/velo")).toBeDefined());
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(setVelo).toHaveBeenCalledWith(
        { project: "/work/proj", enabled: true, binary: "/opt/velo" },
        undefined,
      ),
    );
  });

  it("keeps Save and Enable disabled when the status load fails", async () => {
    // Saving writes `binary` back as the override. With no loaded status the
    // field is empty, so enabling Save here would blank a persisted override.
    getVeloStatus.mockRejectedValue(new Error("network down"));
    render(<VeloForm project="/work/proj" />);

    await waitFor(() => expect(screen.getByText("network down")).toBeDefined());
    expect(screen.getByRole("checkbox", { name: "Enable Velo watch" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(setVelo).not.toHaveBeenCalled();
  });

  it("ignores a stale status response after the project changes", async () => {
    let resolveA!: (value: VeloStatus) => void;
    let resolveB!: (value: VeloStatus) => void;
    const a = new Promise<VeloStatus>((resolve) => { resolveA = resolve; });
    const b = new Promise<VeloStatus>((resolve) => { resolveB = resolve; });
    getVeloStatus.mockImplementation((project) => (project === "/a" ? a : b));

    const { rerender } = render(<VeloForm project="/a" />);
    rerender(<VeloForm project="/b" />);

    resolveB({ enabled: false, state: "disabled", configured_binary: "/b/velo" });
    await waitFor(() => expect(screen.getByDisplayValue("/b/velo")).toBeDefined());

    // The old project's slow response must not overwrite the new project, or a
    // later Save would write project A's override to project B.
    await act(async () => {
      resolveA({ enabled: true, state: "running", configured_binary: "/a/velo" });
    });
    expect(screen.getByDisplayValue("/b/velo")).toBeDefined();
    expect(screen.queryByDisplayValue("/a/velo")).toBeNull();
  });
});
