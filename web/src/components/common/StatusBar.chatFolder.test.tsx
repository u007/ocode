import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import StatusBar from "./StatusBar";
import { ApiError } from "../../api/client";
import { getActionError, resetActionErrors } from "../../lib/actionErrors";

// jsdom ships no matchMedia; StatusBar reads the mobile breakpoint.
beforeAll(() => {
  window.matchMedia = ((media: string) => ({
    matches: false,
    media,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
});

const h = vi.hoisted(() => ({
  host: undefined as string | undefined,
  /** The folder the (stubbed) picker hands back when it is confirmed. */
  picked: "",
  activeTabId: "session-1" as string,
  tabs: {} as Record<string, { id: string; projectPath: string; worktreePath?: string; chatFolder?: string }>,
  projectDispatch: vi.fn(),
  chatDispatch: vi.fn(),
  chatState: {
    spendingUSD: 0,
    slice: {
      isStreaming: false,
      error: null as string | null,
      live: [] as unknown[],
      tuiStatus: null as Record<string, unknown> | null,
      turnActive: false,
    },
  },
  api: {
    setSessionCwd: vi.fn(),
    getSessionStatus: vi.fn(),
  },
}));

vi.mock("../../api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/client")>();
  return { ...actual, api: h.api };
});

vi.mock("../../lib/sessionWorkspace", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../lib/sessionWorkspace")>();
  return {
    ...actual,
    useSessionWorkspace: () => ({ worktrees: null, state: "ready" as const }),
  };
});

vi.mock("../../hooks/useSessionHost", () => ({
  resolveSessionHost: () => h.host,
}));

vi.mock("../../stores/projectStore", () => ({
  findTabForSession: (_state: unknown, id: string) => h.tabs[id],
  findProjectPathForTab: () => "/Users/me/proj",
  useProjectState: () => ({
    state: { activeProject: { path: "/Users/me/proj", name: "proj" } },
    activeTabId: h.activeTabId,
    dispatch: h.projectDispatch,
  }),
}));

vi.mock("../../stores/chatStore", () => ({
  useChatSelector: (sel: (s: unknown) => unknown) => sel(h.chatState),
  getSessionSlice: (s: typeof h.chatState) => s.slice,
  useChatDispatch: () => h.chatDispatch,
  useChatStateRef: () => ({
    get current() {
      return h.chatState;
    },
  }),
}));

vi.mock("../../components/Speech/SpeechProvider", () => ({
  useSpeech: () => ({ toolbarVisible: false, toggleToolbar: vi.fn() }),
}));

// The real dialog is a full directory browser with its own API calls. This
// stub exposes only what the status bar contract is about: the folder it was
// opened at, the host and project it browses, and a confirm that hands back
// whatever folder the test chose.
vi.mock("../Layout/DirectoryBrowser", async () => {
  const React = await import("react");
  return {
    default: (props: {
      open: boolean;
      initialPath?: string;
      host?: string;
      projectPath?: string;
      onSelect: (path: string) => void;
    }) =>
      props.open
        ? React.createElement(
            "div",
            { "data-testid": "picker", "data-initial": props.initialPath, "data-host": props.host ?? "", "data-project": props.projectPath ?? "" },
            React.createElement("button", { type: "button", onClick: () => props.onSelect(h.picked) }, "confirm pick"),
          )
        : null,
  };
});

function setSnapshot(snap: Record<string, unknown> | null) {
  h.chatState.slice.tuiStatus = snap;
}

function cwdButton() {
  return screen.getByRole("button", { name: "Change chat folder" });
}

describe("StatusBar chat folder button", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    resetActionErrors();
    h.chatDispatch.mockReset();
    h.host = undefined;
    h.picked = "";
    h.activeTabId = "session-1";
    h.tabs = {};
    h.chatState.slice.isStreaming = false;
    h.chatState.slice.turnActive = false;
    h.chatState.slice.tuiStatus = null;
    h.api.setSessionCwd.mockResolvedValue({ cwd: "/Users/me/proj", active_cwd: "" });
    h.api.getSessionStatus.mockResolvedValue({ session_id: "session-1", cwd: "/Users/me/proj" });
    window.localStorage.clear();
  });

  describe("display", () => {
    it("shows the session's active_cwd when the chat is in a subfolder", () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj", active_cwd: "/Users/me/proj/src" });
      render(<StatusBar />);
      expect(cwdButton().textContent).toBe("cwd: ~/proj/src");
      expect(cwdButton().getAttribute("title")).toBe("/Users/me/proj/src");
    });

    it("falls back to the project root cwd when there is no active_cwd", () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj" });
      render(<StatusBar />);
      expect(cwdButton().textContent).toBe("cwd: ~/proj");
    });

    it("shows a draft's chatFolder", () => {
      h.activeTabId = "new-1";
      h.tabs["new-1"] = { id: "new-1", projectPath: "/Users/me/proj", chatFolder: "/Users/me/proj/docs" };
      render(<StatusBar />);
      expect(cwdButton().textContent).toBe("cwd: ~/proj/docs");
    });

    it("shows the draft's checkout when it has no chatFolder, the worktree for a worktree draft", () => {
      h.activeTabId = "new-2";
      h.tabs["new-2"] = { id: "new-2", projectPath: "/Users/me/proj", worktreePath: "/Users/me/proj-wt" };
      render(<StatusBar />);
      expect(cwdButton().textContent).toBe("cwd: ~/proj-wt");
      expect(cwdButton().getAttribute("title")).toBe("/Users/me/proj-wt");
    });

    it("keeps the button hidden for a real session whose snapshot has no cwd yet", () => {
      setSnapshot(null);
      render(<StatusBar />);
      expect(screen.queryByRole("button", { name: "Change chat folder" })).toBeNull();
    });
  });

  describe("picking", () => {
    it("on a real session: sets the folder with the session's host, then refreshes the status", async () => {
      h.host = "devbox";
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj" });
      render(<StatusBar />);

      fireEvent.click(cwdButton());
      const picker = screen.getByTestId("picker");
      expect(picker.getAttribute("data-initial")).toBe("/Users/me/proj");
      expect(picker.getAttribute("data-host")).toBe("devbox");
      expect(picker.getAttribute("data-project")).toBe("/Users/me/proj");

      h.picked = "/Users/me/proj/src";
      fireEvent.click(screen.getByRole("button", { name: "confirm pick" }));

      await waitFor(() =>
        expect(h.api.setSessionCwd).toHaveBeenCalledWith("session-1", "/Users/me/proj/src", "devbox"),
      );
      await waitFor(() =>
        expect(h.api.getSessionStatus).toHaveBeenCalledWith("session-1", "devbox"),
      );
      expect(h.chatDispatch).toHaveBeenCalledWith({
        type: "SET_TUI_STATUS",
        sessionId: "session-1",
        status: { session_id: "session-1", cwd: "/Users/me/proj" },
      });
    });

    it("picking the project root itself clears the folder with an empty path", async () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj", active_cwd: "/Users/me/proj/src" });
      render(<StatusBar />);
      fireEvent.click(cwdButton());
      h.picked = "/Users/me/proj";
      fireEvent.click(screen.getByRole("button", { name: "confirm pick" }));
      await waitFor(() => expect(h.api.setSessionCwd).toHaveBeenCalledWith("session-1", "", undefined));
    });

    it("on a draft: stores the folder on the tab and does not call the server", async () => {
      h.activeTabId = "new-3";
      h.tabs["new-3"] = { id: "new-3", projectPath: "/Users/me/proj" };
      render(<StatusBar />);
      fireEvent.click(cwdButton());
      h.picked = "/Users/me/proj/src";
      fireEvent.click(screen.getByRole("button", { name: "confirm pick" }));

      expect(h.projectDispatch).toHaveBeenCalledWith({
        type: "SET_TAB_CHAT_FOLDER",
        id: "new-3",
        chatFolder: "/Users/me/proj/src",
      });
      expect(h.api.setSessionCwd).not.toHaveBeenCalled();
    });

    it("a draft pick of the checkout root stores no folder", async () => {
      h.activeTabId = "new-4";
      h.tabs["new-4"] = { id: "new-4", projectPath: "/Users/me/proj", chatFolder: "/Users/me/proj/src" };
      render(<StatusBar />);
      fireEvent.click(cwdButton());
      h.picked = "/Users/me/proj";
      fireEvent.click(screen.getByRole("button", { name: "confirm pick" }));
      expect(h.projectDispatch).toHaveBeenCalledWith({
        type: "SET_TAB_CHAT_FOLDER",
        id: "new-4",
        chatFolder: undefined,
      });
    });

    it("applies the pick to the chat that was active when the picker opened", async () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj" });
      const { rerender } = render(<StatusBar />);
      fireEvent.click(cwdButton());

      // The user switches tabs while the picker is open.
      h.activeTabId = "session-2";
      setSnapshot({ session_id: "session-2", cwd: "/Users/me/other" });
      rerender(<StatusBar />);

      h.picked = "/Users/me/proj/src";
      fireEvent.click(screen.getByRole("button", { name: "confirm pick" }));
      await waitFor(() =>
        expect(h.api.setSessionCwd).toHaveBeenCalledWith("session-1", "/Users/me/proj/src", undefined),
      );
      expect(h.api.setSessionCwd).not.toHaveBeenCalledWith("session-2", expect.anything(), expect.anything());
    });

    it("shows the server's message when the change is refused", async () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj" });
      h.api.setSessionCwd.mockRejectedValue(
        new ApiError("a turn is running; wait for it to finish", 409, {}),
      );
      render(<StatusBar />);
      fireEvent.click(cwdButton());
      h.picked = "/Users/me/proj/src";
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "confirm pick" }));
      });

      await waitFor(() =>
        expect(getActionError()?.message).toBe(
          "Changing chat folder failed: a turn is running; wait for it to finish (HTTP 409)",
        ),
      );
      expect(h.api.getSessionStatus).not.toHaveBeenCalled();
      expect(h.chatDispatch).not.toHaveBeenCalled();
    });

    it("a failed status refresh after a saved change shows the new folder and names the refresh", async () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj" });
      h.api.setSessionCwd.mockResolvedValue({ cwd: "/Users/me/proj", active_cwd: "/Users/me/proj/src" });
      h.api.getSessionStatus.mockRejectedValue(new ApiError("status unavailable", 503, {}));
      // Apply SET_TUI_STATUS to the fake store, as the real reducer would.
      h.chatDispatch.mockImplementation((action: { type: string; status?: Record<string, unknown> }) => {
        if (action.type === "SET_TUI_STATUS") h.chatState.slice.tuiStatus = action.status ?? null;
      });
      const { rerender } = render(<StatusBar />);
      fireEvent.click(cwdButton());
      h.picked = "/Users/me/proj/src";
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "confirm pick" }));
      });

      await waitFor(() =>
        expect(getActionError()?.message).toBe(
          "Refreshing chat status failed: status unavailable (HTTP 503)",
        ),
      );
      // The change itself was saved, so it is not reported as failed.
      expect(getActionError()?.message).not.toMatch(/Changing chat folder/);
      expect(h.api.setSessionCwd).toHaveBeenCalledWith("session-1", "/Users/me/proj/src", undefined);

      rerender(<StatusBar />);
      expect(cwdButton().textContent).toBe("cwd: ~/proj/src");
      expect(h.chatState.slice.tuiStatus).toEqual({
        session_id: "session-1",
        cwd: "/Users/me/proj",
        active_cwd: "/Users/me/proj/src",
      });
    });

    it("is disabled with an explaining title while a turn is streaming", () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj" });
      h.chatState.slice.isStreaming = true;
      render(<StatusBar />);
      const btn = cwdButton() as HTMLButtonElement;
      expect(btn.disabled).toBe(true);
      expect(btn.getAttribute("title")).toMatch(/after this turn finishes/);
    });

    it("is disabled while a turn runs that a TUI started", () => {
      setSnapshot({ session_id: "session-1", cwd: "/Users/me/proj" });
      h.chatState.slice.turnActive = true;
      render(<StatusBar />);
      expect((cwdButton() as HTMLButtonElement).disabled).toBe(true);
    });
  });
});
