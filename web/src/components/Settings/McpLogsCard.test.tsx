import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import McpLogsCard from "./McpLogsCard";
import type { MCPLogEntry, MCPLogsPage } from "../../api/types";

const getMCPLogs = vi.fn();
const getMCPLogRetention = vi.fn();
const setMCPLogRetention = vi.fn();

vi.mock("../../api/client", () => ({
  api: {
    getMCPLogs: (...a: unknown[]) => getMCPLogs(...a),
    getMCPLogRetention: (...a: unknown[]) => getMCPLogRetention(...a),
    setMCPLogRetention: (...a: unknown[]) => setMCPLogRetention(...a),
  },
}));

const TOTAL = 120;

function entry(id: number, over: Partial<MCPLogEntry> = {}): MCPLogEntry {
  return {
    id,
    ts: "2026-12-26T10:00:00Z",
    direction: "inbound",
    transport: "http",
    peer: "claude",
    method: "tools/call",
    tool: "ocode_read",
    session_id: "",
    status: "ok",
    duration_ms: 12,
    scopes: "",
    detail: "",
    error: "",
    ...over,
  };
}

// A server-shaped page: entries newest first, ids counting down from TOTAL.
function pageAt(offset: number, limit = 50): MCPLogsPage {
  const count = Math.max(0, Math.min(limit, TOTAL - offset));
  return {
    entries: Array.from({ length: count }, (_, i) => entry(TOTAL - offset - i)),
    total: TOTAL,
    limit,
    offset,
  };
}

function searchBox() {
  return screen.getByRole("searchbox", { name: "Search MCP logs" }) as HTMLInputElement;
}

function retentionInput() {
  return screen.getByLabelText("Keep MCP logs for (days)") as HTMLInputElement;
}

function saveButton() {
  return screen.getByRole("button", { name: "Save" }) as HTMLButtonElement;
}

describe("McpLogsCard", () => {
  let consoleError: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    getMCPLogs.mockReset().mockImplementation((_q: string, _limit: number, offset: number) =>
      Promise.resolve(pageAt(offset)),
    );
    getMCPLogRetention.mockReset().mockResolvedValue({ days: 5 });
    setMCPLogRetention.mockReset();
    consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
  });

  afterEach(() => {
    consoleError.mockRestore();
  });

  it("renders rows in the order the server returned them", async () => {
    getMCPLogs.mockResolvedValue({
      entries: [entry(9, { method: "initialize" }), entry(3, { method: "tools/list" })],
      total: 2,
      limit: 50,
      offset: 0,
    });
    render(<McpLogsCard />);

    await screen.findByText("initialize");
    const rows = screen.getAllByRole("row");
    expect(rows).toHaveLength(3); // header + 2 entries
    expect(rows[1].textContent).toContain("initialize");
    expect(rows[2].textContent).toContain("tools/list");
    expect(getMCPLogs).toHaveBeenCalledWith("", 50, 0);
  });

  it("submitting a search sends q and resets the offset to 0", async () => {
    render(<McpLogsCard />);
    await screen.findByText("Showing 1-50 of 120");

    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByText("Showing 51-100 of 120");

    fireEvent.change(searchBox(), { target: { value: "  tools  " } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));

    await waitFor(() => expect(getMCPLogs).toHaveBeenLastCalledWith("tools", 50, 0));
    await screen.findByText("Showing 1-50 of 120");
  });

  it("pressing Enter in the search box submits the search", async () => {
    render(<McpLogsCard />);
    await screen.findByText("Showing 1-50 of 120");

    fireEvent.change(searchBox(), { target: { value: "ocode" } });
    fireEvent.submit(searchBox().closest("form") as HTMLFormElement);

    await waitFor(() => expect(getMCPLogs).toHaveBeenLastCalledWith("ocode", 50, 0));
  });

  it("paging sends the right offset and keeps the applied search", async () => {
    render(<McpLogsCard />);
    await screen.findByText("Showing 1-50 of 120");
    expect((screen.getByRole("button", { name: "Previous" }) as HTMLButtonElement).disabled).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByText("Showing 51-100 of 120");
    expect(getMCPLogs).toHaveBeenLastCalledWith("", 50, 50);

    fireEvent.change(searchBox(), { target: { value: "ocode" } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    await screen.findByText("Showing 1-50 of 120");

    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByText("Showing 51-100 of 120");
    expect(getMCPLogs).toHaveBeenLastCalledWith("ocode", 50, 50);

    fireEvent.click(screen.getByRole("button", { name: "Previous" }));
    await screen.findByText("Showing 1-50 of 120");
    expect(getMCPLogs).toHaveBeenLastCalledWith("ocode", 50, 0);
  });

  it("shows the empty state when the window has no entries", async () => {
    getMCPLogs.mockResolvedValue({ entries: [], total: 0, limit: 50, offset: 0 });
    render(<McpLogsCard />);

    expect(await screen.findByText("No MCP activity in the retention window")).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("shows the server message when the log cannot be read", async () => {
    getMCPLogs.mockRejectedValue(new Error("log store unavailable"));
    render(<McpLogsCard />);

    expect(await screen.findByText("log store unavailable")).toBeTruthy();
    expect(consoleError).toHaveBeenCalledWith("load MCP logs failed", expect.any(Error));
  });

  it("shows a spinner while the first page is loading", async () => {
    getMCPLogs.mockReturnValue(new Promise(() => {}));
    const { container } = render(<McpLogsCard />);

    await waitFor(() => expect(container.querySelector(".animate-spin")).not.toBeNull());
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("loads the retention value and disables Save below 1 or when unchanged", async () => {
    render(<McpLogsCard />);

    await waitFor(() => expect(retentionInput().value).toBe("5"));
    expect(saveButton().disabled).toBe(true); // unchanged

    fireEvent.change(retentionInput(), { target: { value: "0" } });
    expect(saveButton().disabled).toBe(true); // below 1

    fireEvent.change(retentionInput(), { target: { value: "-3" } });
    expect(saveButton().disabled).toBe(true);

    fireEvent.change(retentionInput(), { target: { value: "7" } });
    expect(saveButton().disabled).toBe(false);
  });

  it("saves a changed retention value through PUT", async () => {
    setMCPLogRetention.mockResolvedValue({ days: 7 });
    render(<McpLogsCard />);
    await waitFor(() => expect(retentionInput().value).toBe("5"));

    fireEvent.change(retentionInput(), { target: { value: "7" } });
    fireEvent.click(saveButton());

    await waitFor(() => expect(setMCPLogRetention).toHaveBeenCalledWith(7));
    await waitFor(() => expect(saveButton().disabled).toBe(true));
    expect(retentionInput().value).toBe("7");
  });

  it("shows the server's 400 message when retention is rejected", async () => {
    setMCPLogRetention.mockRejectedValue(new Error("retention must be at least 1 day"));
    render(<McpLogsCard />);
    await waitFor(() => expect(retentionInput().value).toBe("5"));

    fireEvent.change(retentionInput(), { target: { value: "3" } });
    fireEvent.click(saveButton());

    expect(await screen.findByText("retention must be at least 1 day")).toBeTruthy();
    expect(consoleError).toHaveBeenCalledWith("save MCP log retention failed", expect.any(Error));
  });
});
