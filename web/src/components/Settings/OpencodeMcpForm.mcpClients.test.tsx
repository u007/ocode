import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import OpencodeMcpForm from "./OpencodeMcpForm";
import type { MCPCloudStatus } from "../../api/types";

const getMCP = vi.fn();
const getMCPAccessConfig = vi.fn();
const setMCPAccessConfig = vi.fn();
const getMCPClients = vi.fn();
const connectMCPClient = vi.fn();
const getMCPCloudConfig = vi.fn();
const openExternalURL = vi.fn();

vi.mock("../../api/client", () => ({
  api: {
    getMCP: (...a: unknown[]) => getMCP(...a),
    getMCPAccessConfig: (...a: unknown[]) => getMCPAccessConfig(...a),
    setMCPAccessConfig: (...a: unknown[]) => setMCPAccessConfig(...a),
    getMCPClients: (...a: unknown[]) => getMCPClients(...a),
    connectMCPClient: (...a: unknown[]) => connectMCPClient(...a),
    getMCPCloudConfig: (...a: unknown[]) => getMCPCloudConfig(...a),
  },
}));

vi.mock("../../lib/externalLinks", () => ({
  openExternalURL: (...a: unknown[]) => openExternalURL(...a),
}));

const PUBLIC_URL = "https://hub.mercstudio.com/api/mcp/ocode/device-12345678";
const CLAUDE_LINK =
  "https://claude.ai/customize/connectors?modal=add-custom-connector&connectorName=ocode&connectorUrl=https%3A%2F%2Fhub.mercstudio.com%2Fapi%2Fmcp%2Focode%2Fdevice-12345678";

const cloudWithURL: MCPCloudStatus = {
  enabled: true,
  available: true,
  device_id: "device-12345678",
  device_name: "james-mac",
  public_url: PUBLIC_URL,
  relay: { running: true, device_id: "device-12345678", device_name: "james-mac" },
};

const cloudWithoutURL: MCPCloudStatus = {
  enabled: false,
  available: true,
  device_id: "device-12345678",
  device_name: "james-mac",
  relay: { running: false, device_id: "device-12345678", device_name: "james-mac" },
};

describe("OpencodeMcpForm desktop AI app connectors", () => {
  let consoleError: ReturnType<typeof vi.spyOn>;
  const writeText = vi.fn();

  beforeEach(() => {
    getMCP.mockReset().mockResolvedValue([]);
    getMCPAccessConfig.mockReset().mockResolvedValue({ enabled: true });
    setMCPAccessConfig.mockReset();
    getMCPClients.mockReset().mockResolvedValue({ clients: [] });
    connectMCPClient.mockReset();
    getMCPCloudConfig.mockReset().mockResolvedValue(cloudWithURL);
    openExternalURL.mockReset();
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

  it("disables every Connect button and explains why when there is no public URL", async () => {
    getMCPCloudConfig.mockResolvedValue(cloudWithoutURL);
    render(<OpencodeMcpForm />);

    expect(await screen.findByText("Disabled")).toBeTruthy();
    expect(screen.getByText("Enable the cloud connector above to connect an app.")).toBeTruthy();
    const buttons = screen.getAllByRole("button", { name: "Connect" });
    expect(buttons).toHaveLength(3);
    for (const button of buttons) {
      expect((button as HTMLButtonElement).disabled).toBe(true);
    }
  });

  it("opens Claude's add-connector page with the public URL and does not write a local config", async () => {
    render(<OpencodeMcpForm />);
    await screen.findByText(PUBLIC_URL);

    const buttons = screen.getAllByRole("button", { name: "Connect" });
    expect((buttons[0] as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(buttons[0]);

    await waitFor(() => expect(openExternalURL).toHaveBeenCalledWith(CLAUDE_LINK));
    expect(connectMCPClient).not.toHaveBeenCalled();
    expect(await screen.findByText("Confirm the connector in Claude, then sign in.")).toBeTruthy();
  });

  it("copies the public URL for ChatGPT, opens Plugins and shows the steps", async () => {
    render(<OpencodeMcpForm />);
    await screen.findByText(PUBLIC_URL);

    fireEvent.click(screen.getAllByRole("button", { name: "Connect" })[1]);

    await waitFor(() => expect(writeText).toHaveBeenCalledWith(PUBLIC_URL));
    expect(openExternalURL).toHaveBeenCalledWith("https://chatgpt.com/plugins");
    expect(
      await screen.findByText(
        "MCP address copied. In ChatGPT Plugins, select the plus button, then Add custom MCP server. Name it ocode, paste the address as the Server URL, choose OAuth, accept the warning, select Create as a plugin, sign in with your kakiit account when asked, then install the plugin.",
      ),
    ).toBeTruthy();
    expect(connectMCPClient).not.toHaveBeenCalled();
  });

  it("still opens the app when the clipboard write fails, and shows and logs the error", async () => {
    writeText.mockRejectedValue(new Error("clipboard denied"));
    render(<OpencodeMcpForm />);
    await screen.findByText(PUBLIC_URL);

    fireEvent.click(screen.getAllByRole("button", { name: "Connect" })[2]);

    await waitFor(() =>
      expect(screen.getByText(/Could not copy the MCP address/)).toBeTruthy(),
    );
    expect(openExternalURL).toHaveBeenCalledWith("https://gemini.google.com/");
    expect(consoleError).toHaveBeenCalledWith("copy MCP connector URL failed", expect.any(Error));
  });

  it("hides the desktop app section while MCP access is off", async () => {
    getMCPAccessConfig.mockResolvedValue({ enabled: false });
    render(<OpencodeMcpForm />);

    await screen.findByRole("switch", { name: "Let other AI tools access this app (MCP)" });
    await waitFor(() => expect(screen.queryByText("Connect a desktop AI app")).toBeNull());
    expect(getMCPClients).not.toHaveBeenCalled();
  });
});
