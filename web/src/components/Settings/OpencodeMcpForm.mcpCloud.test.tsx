import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import OpencodeMcpForm from "./OpencodeMcpForm";
import type { MCPCloudStatus } from "../../api/types";

const getMCP = vi.fn();
const getMCPAccessConfig = vi.fn();
const setMCPAccessConfig = vi.fn();
const getMCPClients = vi.fn();
const getMCPCloudConfig = vi.fn();
const setMCPCloudConfig = vi.fn();

vi.mock("../../api/client", () => ({
  api: {
    getMCP: (...a: unknown[]) => getMCP(...a),
    getMCPAccessConfig: (...a: unknown[]) => getMCPAccessConfig(...a),
    setMCPAccessConfig: (...a: unknown[]) => setMCPAccessConfig(...a),
    getMCPClients: (...a: unknown[]) => getMCPClients(...a),
    getMCPCloudConfig: (...a: unknown[]) => getMCPCloudConfig(...a),
    setMCPCloudConfig: (...a: unknown[]) => setMCPCloudConfig(...a),
  },
}));

const cloudBase: MCPCloudStatus = {
  enabled: false,
  available: true,
  device_id: "device-12345678",
  device_name: "james-mac",
  public_url: "https://hub.mercstudio.com/api/mcp/ocode/device-12345678",
  relay: { running: false, device_id: "device-12345678", device_name: "james-mac" },
};

describe("OpencodeMcpForm cloud connector", () => {
  let consoleError: ReturnType<typeof vi.spyOn>;
  const writeText = vi.fn();

  beforeEach(() => {
    getMCP.mockReset().mockResolvedValue([]);
    getMCPAccessConfig.mockReset().mockResolvedValue({ enabled: true });
    setMCPAccessConfig.mockReset();
    getMCPClients.mockReset().mockResolvedValue({ clients: [] });
    getMCPCloudConfig.mockReset().mockResolvedValue(cloudBase);
    setMCPCloudConfig.mockReset();
    writeText.mockReset().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
  });

  afterEach(() => {
    consoleError.mockRestore();
  });

  it("shows the target machine and public URL", async () => {
    render(<OpencodeMcpForm />);

    expect(await screen.findByText("Cloud connector")).toBeTruthy();
    await waitFor(() => expect(screen.getByText("james-mac")).toBeTruthy());
    expect(screen.getByText("(device-12345678)")).toBeTruthy();
    expect(
      screen.getByText("https://hub.mercstudio.com/api/mcp/ocode/device-12345678"),
    ).toBeTruthy();
    expect(screen.getByText("Disabled")).toBeTruthy();
  });

  it("enables the cloud connector and shows the running relay", async () => {
    setMCPCloudConfig.mockResolvedValue({
      ...cloudBase,
      enabled: true,
      relay: { ...cloudBase.relay, running: true },
    });
    render(<OpencodeMcpForm />);
    const button = await screen.findByRole("button", { name: "Enable cloud connector" });

    fireEvent.click(button);

    await waitFor(() => expect(setMCPCloudConfig).toHaveBeenCalledWith(true));
    expect(await screen.findByText("Relay connected")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Disable cloud connector" })).toBeTruthy();
  });

  it("says the relay is retrying, not connected, while it reports an error", async () => {
    getMCPCloudConfig.mockResolvedValue({
      ...cloudBase,
      enabled: true,
      relay: { ...cloudBase.relay, running: true, last_error: "poll returned HTTP 502" },
    });
    render(<OpencodeMcpForm />);

    expect(await screen.findByText("Relay retrying")).toBeTruthy();
    expect(screen.getByText("— poll returned HTTP 502", { exact: false })).toBeTruthy();
    expect(screen.queryByText("Relay connected")).toBeNull();
  });

  it("disables enabling until sync login is available", async () => {
    getMCPCloudConfig.mockResolvedValue({ ...cloudBase, available: false });
    render(<OpencodeMcpForm />);

    const button = (await screen.findByRole("button", {
      name: "Enable cloud connector",
    })) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    expect(screen.getByText(/Sign in to sync \(kakiit\)/)).toBeTruthy();
  });

  it("copies the public URL", async () => {
    render(<OpencodeMcpForm />);
    await screen.findByText("https://hub.mercstudio.com/api/mcp/ocode/device-12345678");

    fireEvent.click(screen.getByRole("button", { name: "Copy" }));

    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(
        "https://hub.mercstudio.com/api/mcp/ocode/device-12345678",
      ),
    );
    expect(await screen.findByRole("button", { name: "Copied" })).toBeTruthy();
  });

  it("shows and logs a toggle error", async () => {
    setMCPCloudConfig.mockRejectedValue(new Error("not logged in to sync"));
    render(<OpencodeMcpForm />);
    const button = await screen.findByRole("button", { name: "Enable cloud connector" });

    fireEvent.click(button);

    await waitFor(() => expect(screen.getByText("not logged in to sync")).toBeTruthy());
    expect(consoleError).toHaveBeenCalledWith(
      "toggle MCP cloud connector failed",
      expect.any(Error),
    );
  });
});
