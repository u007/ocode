import { describe, expect, it, vi } from "vitest";
import { useEffect } from "react";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import StatusPanel from "./StatusPanel";
import { ChatProvider, useChatDispatch } from "../../stores/chatStore";

vi.mock("../../api/client", () => ({
  api: {
    getModifiedFiles: vi.fn(async () => ({ modified_files: [] })),
    getLSPStatuses: vi.fn(async () => ({ lsp_servers: [] })),
    getSpending: vi.fn(async () => ({ spending_usd: 0, records: 0 })),
    getMCP: vi.fn(async () => []),
  },
}));

vi.mock("../../stores/projectStore", () => ({
  useProjectSelector: () => "s1",
  selectActiveTabId: "activeTabId",
}));

vi.mock("../../hooks/useSessionHost", () => ({
  useSessionHost: () => undefined,
}));

function Seed({
  snapshotModel,
  override,
}: {
  snapshotModel?: string;
  override?: string;
}) {
  const dispatch = useChatDispatch();
  useEffect(() => {
    dispatch({
      type: "SET_TUI_STATUS",
      sessionId: "s1",
      status: {
        updated_at: "2026-12-25T14:00:00Z",
        ...(snapshotModel !== undefined ? { advisor_model: snapshotModel } : {}),
      },
    } as never);
    if (override !== undefined) {
      dispatch({
        type: "SET_SESSION_ADVISOR_CONFIG",
        sessionId: "s1",
        model: override,
      });
    }
  }, [dispatch, snapshotModel, override]);
  return null;
}

describe("StatusPanel advisor model", () => {
  it("shows the pending session override before a status snapshot confirms it", async () => {
    render(
      <ChatProvider>
        <Seed snapshotModel="opencode/claude-opus-5-6" override="openai/gpt-5.1" />
        <StatusPanel />
      </ChatProvider>,
    );
    await waitFor(() =>
      expect(screen.getByText("openai/gpt-5.1 (off)")).toBeTruthy(),
    );
    cleanup();
  });

  it("shows the optimistic clear instead of the stale snapshot", async () => {
    render(
      <ChatProvider>
        <Seed snapshotModel="opencode/claude-opus-5-6" override="" />
        <StatusPanel />
      </ChatProvider>,
    );
    await waitFor(() => {
      expect(screen.queryByText("opencode/claude-opus-5-6 (off)")).toBeNull();
      expect(screen.getAllByText("(none)").length).toBeGreaterThanOrEqual(3);
    });
    cleanup();
  });
});
