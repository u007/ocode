import { describe, expect, it, vi, beforeEach } from "vitest";
import { useEffect } from "react";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import ModelDialog from "./ModelDialog";
import { ChatProvider, getSessionSlice, useChatDispatch, useChatSelector } from "../../stores/chatStore";

const models = vi.hoisted(() => [
  { name: "opencode/claude-opus-5-6", model: "claude-opus-5-6", provider: "opencode", active: false },
  { name: "openai/gpt-5.1", model: "gpt-5.1", provider: "openai", active: false },
  { name: "google/gemini-2.5-pro", model: "gemini-2.5-pro", provider: "google", active: false },
]);

const mocks = vi.hoisted(() => ({
  getAdvisor: vi.fn(),
  setAdvisorFull: vi.fn(async () => ({})),
}));

vi.mock("../../api/client", () => ({
  api: {
    listModels: vi.fn(async () => models),
    listLocalModels: vi.fn(async () => ({
      models: [{ id: "qwen3-8b", registered: true, enabled: true, state: "ready" }],
    })),
    getConfigModel: vi.fn(async () => ({ model: "" })),
    getSmallModel: vi.fn(async () => ({ model: "" })),
    getAdvisor: mocks.getAdvisor,
    setAdvisorFull: mocks.setAdvisorFull,
    getPermissionModel: vi.fn(async () => ({ model: "" })),
    getContextModel: vi.fn(async () => ({ model: "" })),
    getExplorerModel: vi.fn(async () => ({ model: "" })),
    getAutoContinue: vi.fn(async () => ({ enabled: false, model: "" })),
  },
  API_BASE: "",
}));

vi.mock("../../lib/eventBus", () => ({
  eventBus: { on: () => () => {}, onReconnect: () => () => {}, start: () => {}, stop: () => {} },
}));

function Seed({ sessionId }: { sessionId: string }) {
  const dispatch = useChatDispatch();
  useEffect(() => {
    dispatch({
      type: "SET_TUI_STATUS",
      sessionId,
      status: {
        advisor_model: "opencode/claude-opus-5-6",
        advisor_checkpoints: ["plan", "done"],
        updated_at: "2026-12-25T14:00:00Z",
      },
    } as never);
  }, [dispatch, sessionId]);
  return null;
}

/** Applies the server-side status snapshot a session-scoped advisor PUT produces. */
function Push({
  statusModel,
  cleared,
  sessionId,
}: {
  statusModel?: string;
  cleared?: boolean;
  sessionId: string;
}) {
  const dispatch = useChatDispatch();
  useEffect(() => {
    if (cleared) {
      // A session pinned to the built-in default sends no advisor_model
      // (omitempty) in its status snapshot.
      dispatch({
        type: "SET_TUI_STATUS",
        sessionId,
        status: {
          advisor_checkpoints: ["plan", "done"],
          updated_at: "2026-12-25T14:02:00Z",
        },
      } as never);
      return;
    }
    if (statusModel === undefined) return;
    dispatch({
      type: "SET_TUI_STATUS",
      sessionId,
      status: {
        advisor_model: statusModel,
        advisor_checkpoints: ["plan", "done"],
        updated_at: "2026-12-25T14:01:00Z",
      },
    } as never);
  }, [dispatch, statusModel, cleared, sessionId]);
  return null;
}

/** Mirrors an optimistic per-session override, as App dispatches for /advisor. */
function Override({ model }: { model?: string }) {
  const dispatch = useChatDispatch();
  useEffect(() => {
    if (model === undefined) return;
    dispatch({ type: "SET_SESSION_ADVISOR_CONFIG", sessionId: "sess-1", model });
  }, [dispatch, model]);
  return null;
}

/** Mirrors CoworkSidebar's advisor row label. */
function SidebarProbe({ sessionId }: { sessionId: string }) {
  const text = useChatSelector((s) => {
    const slice = getSessionSlice(s, sessionId);
    if (slice.advisorModel !== undefined) return slice.advisorModel || "(default)";
    if (slice.tuiStatus) return slice.tuiStatus.advisor_model || "(default)";
    return "(default)";
  });
  return <div data-testid="sidebar-advisor">{text}</div>;
}

function SliceProbe({ sessionId }: { sessionId: string }) {
  const model = useChatSelector((s) => getSessionSlice(s, sessionId).advisorModel);
  return <div data-testid="slice-advisor">{String(model)}</div>;
}

function highlightedModels() {
  return Array.from(document.querySelectorAll("button"))
    .filter(
      (b) =>
        ["claude-opus-5-6", "gpt-5.1", "gemini-2.5-pro", "qwen3-8b"].includes(
          b.textContent?.trim() ?? "",
        ) && b.className.includes("bg-blue-600/20"),
    )
    .map((b) => b.textContent?.trim());
}

function Harness({
  open,
  pushedModel,
  cleared = false,
  overrideModel,
  onClose = vi.fn(),
}: {
  open: boolean;
  pushedModel?: string;
  cleared?: boolean;
  overrideModel?: string;
  onClose?: () => void;
}) {
  return (
    <ChatProvider>
      <Seed sessionId="sess-1" />
      <SidebarProbe sessionId="sess-1" />
      <SliceProbe sessionId="sess-1" />
      <Push statusModel={pushedModel} cleared={cleared} sessionId="sess-1" />
      <Override model={overrideModel} />
      <ModelDialog open={open} onClose={onClose} purpose="advisor" sessionId="sess-1" />
    </ChatProvider>
  );
}

beforeEach(() => {
  cleanup();
  vi.clearAllMocks();
  mocks.setAdvisorFull.mockImplementation(async () => ({}));
  mocks.getAdvisor.mockResolvedValue({
    provider: "opencode",
    model: "claude-opus-5-6",
    checkpoints: ["plan", "done"],
  });
});

describe("advisor model on an existing session", () => {
  it("picks with the session scope and shows the new qualified model", async () => {
    mocks.getAdvisor
      .mockResolvedValueOnce({
        provider: "opencode",
        model: "claude-opus-5-6",
        checkpoints: ["plan", "done"],
      })
      .mockResolvedValueOnce({
        provider: "openai",
        model: "gpt-5.1",
        checkpoints: ["plan", "done"],
      });
    const onClose = vi.fn();
    const { rerender } = render(<Harness open onClose={onClose} />);

    await waitFor(() => expect(mocks.getAdvisor).toHaveBeenCalledWith(undefined, "sess-1"));
    await waitFor(() => expect(screen.getByText("gpt-5.1")).toBeTruthy());
    // The qualified GET result highlights the session's current model.
    await waitFor(() => expect(highlightedModels()).toEqual(["claude-opus-5-6"]));

    fireEvent.click(screen.getByText("gpt-5.1"));
    await waitFor(() =>
      expect(mocks.setAdvisorFull).toHaveBeenCalledWith(
        { model: "gpt-5.1", provider: "openai", claude_code: false },
        undefined,
        "sess-1",
      ),
    );
    expect(onClose).toHaveBeenCalled();
    // Optimistically qualified so the status push can confirm it by equality.
    expect(screen.getByTestId("slice-advisor").textContent).toBe("openai/gpt-5.1");
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("openai/gpt-5.1");

    // Server push lands after the dialog closed, then the dialog reopens.
    rerender(<Harness open={false} pushedModel="openai/gpt-5.1" onClose={onClose} />);
    await waitFor(() =>
      expect(screen.getByTestId("sidebar-advisor").textContent).toBe("openai/gpt-5.1"),
    );
    rerender(<Harness open={false} onClose={onClose} />);
    rerender(<Harness open onClose={onClose} />);
    await waitFor(() => expect(screen.getByText("gpt-5.1")).toBeTruthy());
    await waitFor(() => expect(highlightedModels()).toEqual(["gpt-5.1"]));
  });

  it("keeps the sidebar on a /advisor override until the session snapshot agrees", async () => {
    const { rerender } = render(<Harness open />);
    await waitFor(() => expect(mocks.getAdvisor).toHaveBeenCalled());
    // Opening the dialog fetched the old model into the session override.
    expect(screen.getByTestId("slice-advisor").textContent).toBe("opencode/claude-opus-5-6");

    // /advisor openai/gpt-5.1 dispatches the qualified override before the push.
    rerender(<Harness open={false} overrideModel="openai/gpt-5.1" />);
    await waitFor(() =>
      expect(screen.getByTestId("sidebar-advisor").textContent).toBe("openai/gpt-5.1"),
    );
    rerender(<Harness open={false} overrideModel="openai/gpt-5.1" pushedModel="openai/gpt-5.1" />);
    await waitFor(() =>
      expect(screen.getByTestId("sidebar-advisor").textContent).toBe("openai/gpt-5.1"),
    );
  });

  it("restores the previous model when the pick fails", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    mocks.setAdvisorFull.mockRejectedValueOnce(new Error("boom"));
    render(<Harness open />);
    await waitFor(() => expect(screen.getByText("gpt-5.1")).toBeTruthy());
    await waitFor(() =>
      expect(screen.getByTestId("sidebar-advisor").textContent).toBe("opencode/claude-opus-5-6"),
    );
    fireEvent.click(screen.getByText("gpt-5.1"));
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("opencode/claude-opus-5-6"),
    );
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("opencode/claude-opus-5-6");
    expect(highlightedModels()).toEqual(["claude-opus-5-6"]);
    errSpy.mockRestore();
  });

  it("confirms a session clear even when the snapshot omits advisor_model", async () => {
    const { rerender } = render(<Harness open />);
    await waitFor(() => expect(screen.getByText("Clear (not set)")).toBeTruthy());
    fireEvent.click(screen.getByText("Clear (not set)"));
    await waitFor(() =>
      expect(mocks.setAdvisorFull).toHaveBeenCalledWith(
        { model: "", provider: "", claude_code: false },
        undefined,
        "sess-1",
      ),
    );
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("(default)");

    // The cleared session's status snapshot has no advisor_model field.
    rerender(<Harness open={false} cleared />);
    await waitFor(() => expect(screen.getByTestId("slice-advisor").textContent).toBe("undefined"));
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("(default)");
  });

  it("restores the previous model when the clear fails", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    mocks.setAdvisorFull.mockRejectedValueOnce(new Error("boom"));
    render(<Harness open />);
    await waitFor(() => expect(screen.getByText("Clear (not set)")).toBeTruthy());
    fireEvent.click(screen.getByText("Clear (not set)"));
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("opencode/claude-opus-5-6"),
    );
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("opencode/claude-opus-5-6");
    errSpy.mockRestore();
  });

  it("writes a local pick as a qualified id and keeps its row highlighted", async () => {
    const { rerender } = render(<Harness open />);
    await waitFor(() => expect(screen.getByText("qwen3-8b")).toBeTruthy());
    fireEvent.click(screen.getByText("qwen3-8b"));
    await waitFor(() =>
      expect(mocks.setAdvisorFull).toHaveBeenCalledWith(
        { model: "qwen3-8b", provider: "local", claude_code: false },
        undefined,
        "sess-1",
      ),
    );
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("local/qwen3-8b"),
    );
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("local/qwen3-8b");
    await waitFor(() => expect(highlightedModels()).toEqual(["qwen3-8b"]));

    // The server snapshot confirms the qualified local id; the override clears
    // and the picker keeps the local row highlighted.
    rerender(<Harness open pushedModel="local/qwen3-8b" />);
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("undefined"),
    );
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("local/qwen3-8b");
    await waitFor(() => expect(highlightedModels()).toEqual(["qwen3-8b"]));
  });

  it("ignores a late GET response after a newer pick", async () => {
    type AdvisorGet = { provider: string; model: string; checkpoints: string[] };
    let resolveGet!: (value: AdvisorGet) => void;
    mocks.getAdvisor.mockReturnValueOnce(
      new Promise<AdvisorGet>((resolve) => {
        resolveGet = resolve;
      }),
    );
    render(<Harness open />);
    await waitFor(() => expect(screen.getByText("gpt-5.1")).toBeTruthy());
    fireEvent.click(screen.getByText("gpt-5.1"));
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("openai/gpt-5.1"),
    );
    await act(async () => {
      resolveGet({
        provider: "opencode",
        model: "claude-opus-5-6",
        checkpoints: ["plan", "done"],
      });
    });
    expect(screen.getByTestId("slice-advisor").textContent).toBe("openai/gpt-5.1");
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("openai/gpt-5.1");
  });

  it("does not let an older rejection erase a newer pick", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const pending: ((err: Error) => void)[] = [];
    mocks.setAdvisorFull.mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          pending.push(reject);
        }),
    );
    render(<Harness open />);
    await waitFor(() => expect(screen.getByText("gpt-5.1")).toBeTruthy());
    fireEvent.click(screen.getByText("gpt-5.1"));
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("openai/gpt-5.1"),
    );
    fireEvent.click(screen.getByText("gemini-2.5-pro"));
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("google/gemini-2.5-pro"),
    );

    await act(async () => {
      pending[0](new Error("first write failed"));
    });
    expect(screen.getByTestId("slice-advisor").textContent).toBe("google/gemini-2.5-pro");
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("google/gemini-2.5-pro");

    await act(async () => {
      pending[1](new Error("second write failed"));
    });
    await waitFor(() =>
      expect(screen.getByTestId("slice-advisor").textContent).toBe("opencode/claude-opus-5-6"),
    );
    expect(screen.getByTestId("sidebar-advisor").textContent).toBe("opencode/claude-opus-5-6");
    errSpy.mockRestore();
  });
});
