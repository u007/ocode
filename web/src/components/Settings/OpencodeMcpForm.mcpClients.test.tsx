import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import OpencodeMcpForm from "./OpencodeMcpForm";
import type { MCPClientStatus } from "../../api/types";

const getMCP = vi.fn();
const getMCPAccessConfig = vi.fn();
const setMCPAccessConfig = vi.fn();
const getMCPClients = vi.fn();
const connectMCPClient = vi.fn();
const getMCPCloudConfig = vi.fn();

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

const clients: MCPClientStatus[] = [
  {
    id: "claude",
    name: "Claude Desktop",
    available: true,
    connected: false,
    detail: "Adds ocode as a local MCP server in claude_desktop_config.json.",
  },
  {
    id: "chatgpt",
    name: "ChatGPT Desktop",
    available: true,
    connected: false,
    detail: "Adds ocode to ChatGPT Desktop's Codex MCP settings (~/.codex/config.toml).",
  },
  {
    id: "gemini",
    name: "Gemini Desktop",
    available: false,
    connected: false,
    detail: "Gemini desktop app was not found on this machine.",
  },
];

describe("OpencodeMcpForm desktop AI app connections", () => {
  let consoleError: ReturnType<typeof vi.spyOn>;
  const writeText = vi.fn();

  beforeEach(() => {
    getMCP.mockReset().mockResolvedValue([]);
    getMCPAccessConfig.mockReset().mockResolvedValue({ enabled: true });
    setMCPAccessConfig.mockReset();
    getMCPClients.mockReset().mockResolvedValue({ clients });
    connectMCPClient.mockReset();
    getMCPCloudConfig.mockReset().mockResolvedValue({
      enabled: false,
      available: false,
      device_id: "device-12345678",
      device_name: "test-mac",
      relay: { running: false, device_id: "device-12345678", device_name: "test-mac" },
    });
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

  it("shows a Connect button for each desktop app once MCP access is on", async () => {
    render(<OpencodeMcpForm />);

    expect(await screen.findByText("Claude Desktop")).toBeTruthy();
    expect(screen.getByText("ChatGPT Desktop")).toBeTruthy();
    expect(screen.getByText("Gemini Desktop")).toBeTruthy();
    const buttons = screen.getAllByRole("button", { name: "Connect" });
    expect(buttons).toHaveLength(3);
    // Gemini is unavailable in this fixture, so its button is disabled.
    expect((buttons[2] as HTMLButtonElement).disabled).toBe(true);
    expect((buttons[0] as HTMLButtonElement).disabled).toBe(false);
  });

  it("hides the desktop app section while MCP access is off", async () => {
    getMCPAccessConfig.mockResolvedValue({ enabled: false });
    render(<OpencodeMcpForm />);

    await screen.findByRole("switch", { name: "Let other AI tools access this app (MCP)" });
    await waitFor(() => expect(screen.queryByText("Connect a desktop AI app")).toBeNull());
    expect(getMCPClients).not.toHaveBeenCalled();
  });

  it("connects Claude Desktop and updates its row to Reconnect", async () => {
    connectMCPClient.mockResolvedValue({
      client: { ...clients[0], connected: true, detail: "Connected to Claude Desktop (restart it if it was open)." },
      message: "Added ocode to Claude Desktop. Quit and reopen Claude Desktop to load it.",
    });
    render(<OpencodeMcpForm />);
    await screen.findByText("Claude Desktop");

    fireEvent.click(screen.getAllByRole("button", { name: "Connect" })[0]);

    await waitFor(() => expect(connectMCPClient).toHaveBeenCalledWith("claude"));
    expect(await screen.findByText(/Quit and reopen Claude Desktop/)).toBeTruthy();
    expect(screen.getAllByRole("button", { name: "Reconnect" })).toHaveLength(1);
  });

  it("shows the Gemini launcher path with a working Copy button", async () => {
    getMCPClients.mockResolvedValue({
      clients: clients.map((c) =>
        c.id === "gemini"
          ? { ...c, available: true, detail: "Prepares a launcher path for Gemini." }
          : c,
      ),
    });
    connectMCPClient.mockResolvedValue({
      client: { ...clients[2], available: true, connected: true },
      message:
        "Launcher ready. In Gemini: Customize → Connectors → Custom → Local MCP, choose Command, and paste the path below.",
      command: "/Users/test/.local/share/ocode/mcp/gemini-ocode-mcp.sh",
    });
    render(<OpencodeMcpForm />);
    await screen.findByText("Gemini Desktop");

    const geminiButton = screen.getAllByRole("button", { name: "Connect" })[2];
    fireEvent.click(geminiButton);

    await waitFor(() => expect(connectMCPClient).toHaveBeenCalledWith("gemini"));
    expect(
      await screen.findByText("/Users/test/.local/share/ocode/mcp/gemini-ocode-mcp.sh"),
    ).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Copy" }));
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(
        "/Users/test/.local/share/ocode/mcp/gemini-ocode-mcp.sh",
      ),
    );
    expect(await screen.findByRole("button", { name: "Copied" })).toBeTruthy();
  });

  it("shows and logs a connect error", async () => {
    connectMCPClient.mockRejectedValue(new Error("disk full"));
    render(<OpencodeMcpForm />);
    await screen.findByText("Claude Desktop");

    fireEvent.click(screen.getAllByRole("button", { name: "Connect" })[0]);

    await waitFor(() => expect(screen.getByText("disk full")).toBeTruthy());
    expect(consoleError).toHaveBeenCalledWith("connect MCP desktop client failed", expect.any(Error));
  });
});
