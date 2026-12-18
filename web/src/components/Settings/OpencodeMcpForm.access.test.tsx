import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import OpencodeMcpForm from "./OpencodeMcpForm";

const LABEL = "Let other AI tools access this app (MCP)";

const getMCP = vi.fn();
const getMCPAccessConfig = vi.fn();
const setMCPAccessConfig = vi.fn();
const getMCPClients = vi.fn();
const getMCPCloudConfig = vi.fn();

vi.mock("../../api/client", () => ({
  api: {
    getMCP: (...a: unknown[]) => getMCP(...a),
    getMCPAccessConfig: (...a: unknown[]) => getMCPAccessConfig(...a),
    setMCPAccessConfig: (...a: unknown[]) => setMCPAccessConfig(...a),
    getMCPClients: (...a: unknown[]) => getMCPClients(...a),
    getMCPCloudConfig: (...a: unknown[]) => getMCPCloudConfig(...a),
  },
}));

describe("OpencodeMcpForm MCP access toggle", () => {
  let consoleError: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    getMCP.mockReset().mockResolvedValue([]);
    getMCPAccessConfig.mockReset();
    setMCPAccessConfig.mockReset();
    getMCPClients.mockReset().mockResolvedValue({ clients: [] });
    getMCPCloudConfig.mockReset().mockResolvedValue({
      enabled: false,
      available: false,
      device_id: "device-12345678",
      device_name: "test-mac",
      relay: { running: false, device_id: "device-12345678", device_name: "test-mac" },
    });
    consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
  });

  afterEach(() => {
    consoleError.mockRestore();
  });

  it("renders on by default with its label and one plain line", async () => {
    getMCPAccessConfig.mockResolvedValue({ enabled: true });
    render(<OpencodeMcpForm />);

    const toggle = await screen.findByRole("switch", { name: LABEL });
    expect(toggle.getAttribute("aria-checked")).toBe("true");
    expect(screen.getByText(/read, message and approve sessions in this app/i)).toBeTruthy();
  });

  it("turns access off and saves the new value", async () => {
    getMCPAccessConfig.mockResolvedValue({ enabled: true });
    setMCPAccessConfig.mockResolvedValue({ enabled: false });
    render(<OpencodeMcpForm />);

    const toggle = await screen.findByRole("switch", { name: LABEL });
    fireEvent.click(toggle);

    await waitFor(() => expect(setMCPAccessConfig).toHaveBeenCalledWith(false));
    await waitFor(() =>
      expect(screen.getByRole("switch", { name: LABEL }).getAttribute("aria-checked")).toBe("false"),
    );
  });

  it("shows and logs a save error, and keeps the stored state", async () => {
    getMCPAccessConfig.mockResolvedValue({ enabled: true });
    setMCPAccessConfig.mockRejectedValue(new Error("disk full"));
    render(<OpencodeMcpForm />);

    const toggle = await screen.findByRole("switch", { name: LABEL });
    fireEvent.click(toggle);

    await waitFor(() =>
      expect(screen.getByText(/Could not save the MCP access setting: disk full/)).toBeTruthy(),
    );
    expect(consoleError).toHaveBeenCalledWith("save MCP access setting failed", expect.any(Error));
    expect(screen.getByRole("switch", { name: LABEL }).getAttribute("aria-checked")).toBe("true");
  });

  it("disables the switch and shows the error when the setting cannot be read", async () => {
    getMCPAccessConfig.mockRejectedValue(new Error("cannot read ocode config"));
    render(<OpencodeMcpForm />);

    await waitFor(() =>
      expect(screen.getByText(/Could not read the MCP access setting/)).toBeTruthy(),
    );
    const toggle = screen.getByRole("switch", { name: LABEL }) as HTMLButtonElement;
    expect(toggle.disabled).toBe(true);
    expect(toggle.getAttribute("aria-checked")).toBe("false");
    expect(setMCPAccessConfig).not.toHaveBeenCalled();
  });
});
