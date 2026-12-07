import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import OcodePluginsForm from "./OcodePluginsForm";
import { api } from "../../api/client";

vi.mock("../../api/client", () => ({
  api: {
    getPluginsEnabledConfig: vi.fn(),
    setPluginsEnabledConfig: vi.fn(),
    listPlugins: vi.fn(),
    getLocalModelsConfig: vi.fn(),
    setLocalModelEnabled: vi.fn(),
    setPluginEnabled: vi.fn(),
    removePlugin: vi.fn(),
    installPlugin: vi.fn(),
    listIntentSkills: vi.fn(),
    installIntentSkills: vi.fn(),
  },
}));

const mockList = vi.mocked(api.listPlugins);
const mockToggle = vi.mocked(api.setPluginEnabled);

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.getPluginsEnabledConfig).mockResolvedValue({ ast: false });
  vi.mocked(api.getLocalModelsConfig).mockResolvedValue({} as never);
  mockToggle.mockResolvedValue(undefined as never);
  mockList.mockResolvedValue([
    { name: "superpowers", source: "claude-code", dir: "/h/.claude/plugins/cache/m/superpowers/6", enabled: false },
    { name: "mine", source: "github.com/u/mine", dir: "/h/.config/opencode/plugins/mine", enabled: true },
  ]);
});

function row(name: string): HTMLElement {
  const el = screen.getByText(name).closest("div.flex.items-center.justify-between");
  if (!el) throw new Error(`row for ${name} not found`);
  return el as HTMLElement;
}

describe("OcodePluginsForm with Claude Code plugins", () => {
  it("badges a Claude Code plugin and offers toggle but no remove", async () => {
    render(<OcodePluginsForm />);
    await waitFor(() => expect(screen.getByText("superpowers")).toBeTruthy());

    const cc = row("superpowers");
    expect(within(cc).getByText("Claude Code")).toBeTruthy();
    expect(within(cc).getAllByRole("button")).toHaveLength(1); // toggle only

    const own = row("mine");
    expect(within(own).queryByText("Claude Code")).toBeNull();
    expect(within(own).getAllByRole("button")).toHaveLength(2); // toggle + remove
  });

  it("routes @tanstack/intent to the skill checklist instead of the git installer", async () => {
    vi.mocked(api.listIntentSkills).mockResolvedValue({
      version: "0.5.6",
      skills: [{ name: "generate-skill", description: "Use when generating skills." }],
    });
    render(<OcodePluginsForm />);
    await waitFor(() => expect(screen.getByText("superpowers")).toBeTruthy());

    fireEvent.change(screen.getByPlaceholderText("name, git URL, or owner/repo@ref"), {
      target: { value: "@tanstack/intent" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Install/ }));

    expect(await screen.findByText("generate-skill")).toBeTruthy();
    expect(api.listIntentSkills).toHaveBeenCalledTimes(1);
    expect(api.installPlugin).not.toHaveBeenCalled();
  });

  it("toggles a Claude Code plugin through ocode's plugin API", async () => {
    render(<OcodePluginsForm />);
    await waitFor(() => expect(screen.getByText("superpowers")).toBeTruthy());

    fireEvent.click(within(row("superpowers")).getByRole("button", { name: "Off" }));
    await waitFor(() => expect(mockToggle).toHaveBeenCalledWith("superpowers", true));
  });

  it("filters external plugins by keyword and reports when none match", async () => {
    render(<OcodePluginsForm />);
    await waitFor(() => expect(screen.getByText("superpowers")).toBeTruthy());

    const filter = screen.getByLabelText("Filter plugins");
    fireEvent.change(filter, { target: { value: "GITHUB.COM/U" } });
    expect(screen.queryByText("superpowers")).toBeNull();
    expect(screen.getByText("mine")).toBeTruthy();

    fireEvent.change(filter, { target: { value: "zzz" } });
    expect(screen.getByText(/No plugins match/)).toBeTruthy();
    expect(screen.queryByText("mine")).toBeNull();
  });
function localRow(name: string): HTMLElement {
  const el = screen.getByText(name).closest("div.flex.items-center.justify-between");
  if (!el) throw new Error(`local model row for ${name} not found`);
  return el as HTMLElement;
}

describe("OcodePluginsForm local model toggle", () => {
  it("toggles one model through the per-id endpoint and takes the server's full map", async () => {
    vi.mocked(api.getLocalModelsConfig).mockResolvedValue({
      alpha: { enabled: false, max_parallel: 1 },
    } as never);
    // The server also knows about "beta", which this form did not mount with.
    vi.mocked(api.setLocalModelEnabled).mockResolvedValue({
      alpha: { enabled: true, max_parallel: 1 },
      beta: { enabled: false, max_parallel: 2 },
    } as never);
    render(<OcodePluginsForm />);
    await waitFor(() => expect(screen.getByText("alpha")).toBeTruthy());

    fireEvent.click(within(localRow("alpha")).getByRole("button", { name: "Off" }));

    await waitFor(() => expect(api.setLocalModelEnabled).toHaveBeenCalledWith("alpha", true));
    expect(await screen.findByText("beta")).toBeTruthy();
    expect(within(localRow("alpha")).getByRole("button", { name: "On" })).toBeTruthy();
  });

  it("restores the previous state and shows the error when the toggle fails", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    vi.mocked(api.getLocalModelsConfig).mockResolvedValue({
      alpha: { enabled: false, max_parallel: 1 },
    } as never);
    vi.mocked(api.setLocalModelEnabled).mockRejectedValue(new Error("config write refused"));
    render(<OcodePluginsForm />);
    await waitFor(() => expect(screen.getByText("alpha")).toBeTruthy());

    fireEvent.click(within(localRow("alpha")).getByRole("button", { name: "Off" }));

    expect(await screen.findByText("config write refused")).toBeTruthy();
    expect(within(localRow("alpha")).getByRole("button", { name: "Off" })).toBeTruthy();
    expect(errSpy).toHaveBeenCalledWith("Settings: failed to toggle local model", "alpha", expect.any(Error));
    errSpy.mockRestore();
  });
});
});
