import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import SessionDialog, { SESSION_DIALOG_PAGE_SIZE } from "./SessionDialog";
import { tabFocusActions, tabFocusStore } from "../../lib/tabFocus";

const mocks = vi.hoisted(() => ({
  closeSessionBackend: vi.fn(),
  cancelLiveDeltas: vi.fn(),
  chatDispatch: vi.fn(),
  closeSessionTab: vi.fn(),
  openSessionTab: vi.fn(),
  toggleSessionPicker: vi.fn(),
  projectSessions: [] as Array<{ id: string; title: string; created_at: string; updated_at: string }>,
  sessionsError: null as string | null,
  activeProject: { path: "/project", name: "Project" } as { path: string; name: string; host?: string },
}));

const session = {
  id: "session-1",
  title: "Alpha session",
  created_at: "",
  updated_at: "",
};

vi.mock("../../stores/chatStore", () => ({
  useChatDispatch: () => mocks.chatDispatch,
}));

vi.mock("../../stores/projectStore", () => ({
  // resolveSessionHost (useSessionHost.ts) imports this directly, so the
  // real implementation runs against the stub state in these tests.
  findTabForSession: () => undefined,
  findProjectPathForTab: () => null,
  useProjectState: () => ({
    state: {
      projectSessions: mocks.projectSessions,
      sessionsLoading: false,
      sessionsError: mocks.sessionsError,
      sessionPickerOpen: true,
      activeProject: mocks.activeProject,
    },
    tabs: [{ id: "session-1" }],
    activeTabId: "session-1",
    closeSessionTab: mocks.closeSessionTab,
    openSessionTab: mocks.openSessionTab,
    toggleSessionPicker: mocks.toggleSessionPicker,
    openNewSessionTab: vi.fn(),
    prefetchProjectSessions: vi.fn(),
  }),
}));

vi.mock("../../lib/sessionEvents", () => ({
  closeSessionBackend: mocks.closeSessionBackend,
  cancelLiveDeltas: mocks.cancelLiveDeltas,
}));

describe("SessionDialog tab closing", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.projectSessions = [session];
    mocks.activeProject = { path: "/project", name: "Project" };
  });

  it("asks for confirmation when the X is clicked", () => {
    render(<SessionDialog />);

    fireEvent.click(screen.getByRole("button", { name: "Close Alpha session" }));

    expect(screen.getByText("Close session tab?")).toBeInTheDocument();
    expect(mocks.closeSessionBackend).not.toHaveBeenCalled();
    expect(mocks.closeSessionTab).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    expect(screen.queryByText("Close session tab?")).not.toBeInTheDocument();
    expect(mocks.closeSessionBackend).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Close Alpha session" }));
    fireEvent.click(screen.getByRole("button", { name: "Close tab" }));

    expect(mocks.closeSessionBackend).toHaveBeenCalledTimes(1);
    expect(mocks.closeSessionBackend).toHaveBeenCalledWith(session.id, undefined);
    expect(mocks.closeSessionTab).toHaveBeenCalledTimes(1);
    expect(mocks.closeSessionTab).toHaveBeenCalledWith(session.id);
  });

  it("closes immediately on middle-click without showing confirmation", () => {
    render(<SessionDialog />);

    fireEvent.mouseDown(screen.getByText("Alpha session"), { button: 1 });

    expect(mocks.closeSessionBackend).toHaveBeenCalledWith(session.id, undefined);
    expect(mocks.closeSessionTab).toHaveBeenCalledWith(session.id);
    expect(screen.queryByText("Close session tab?")).not.toBeInTheDocument();
  });
});

describe("SessionDialog session list", () => {
  const mainSession = (n: number) => ({
    id: `ses_2026-09-24-1200${String(n).padStart(2, "0")}-abcdef`,
    title: `Session ${n}`,
    created_at: "",
    updated_at: "",
  });

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("hides child-context (subagent) sessions", () => {
    mocks.projectSessions = [
      mainSession(1),
      {
        id: "ses_2026-09-24-133707-d5eda0e8_child_context_2026-09-24-133958",
        title: "Subagent scratchpad",
        created_at: "",
        updated_at: "",
      },
      mainSession(2),
    ];

    render(<SessionDialog />);

    expect(screen.getByText("Session 1")).toBeInTheDocument();
    expect(screen.getByText("Session 2")).toBeInTheDocument();
    expect(screen.queryByText("Subagent scratchpad")).not.toBeInTheDocument();
  });

  it("renders only the first page and streams more in on demand", () => {
    const total = SESSION_DIALOG_PAGE_SIZE + 10;
    mocks.projectSessions = Array.from({ length: total }, (_, i) => mainSession(i + 1));

    render(<SessionDialog />);

    // Only the first page is in the DOM, so a project with thousands of
    // sessions cannot block the dialog from opening.
    expect(screen.getAllByText(/^Session \d+$/)).toHaveLength(SESSION_DIALOG_PAGE_SIZE);

    const loadMore = screen.getByRole("button", { name: /Load more/ });
    fireEvent.click(loadMore);

    expect(screen.getAllByText(/^Session \d+$/)).toHaveLength(total);
    expect(screen.queryByRole("button", { name: /Load more/ })).not.toBeInTheDocument();
  });
});


describe("SessionDialog keyboard navigation", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.projectSessions = [session];
  });

  it("moves from search to a session and opens it with Enter", () => {
    render(<SessionDialog />);
    const input = screen.getByPlaceholderText("Search sessions...");
    const row = screen.getByText("Alpha session").closest("button");
    expect(row).not.toBeNull();

    act(() => input.focus());
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row);

    fireEvent.keyDown(row!, { key: "Enter" });
    expect(mocks.openSessionTab).toHaveBeenCalledWith("session-1", "Alpha session", "/project", undefined);
    expect(mocks.toggleSessionPicker).toHaveBeenCalled();

    mocks.openSessionTab.mockClear();
    const close = screen.getByRole("button", { name: "Close Alpha session" });
    act(() => close.focus());
    fireEvent.keyDown(close, { key: "ArrowDown" });
    expect(document.activeElement).toBe(close);
    expect(mocks.openSessionTab).not.toHaveBeenCalled();
  });

  it("loads the next visible page and focuses its first new row", async () => {
    mocks.projectSessions = Array.from({ length: SESSION_DIALOG_PAGE_SIZE + 1 }, (_, index) => ({
      id: `session-${index}`,
      title: `Session ${index}`,
      created_at: "",
      updated_at: "",
    }));
    render(<SessionDialog />);
    const rows = Array.from(document.querySelectorAll<HTMLElement>("[data-list-nav-row]"));
    expect(rows).toHaveLength(SESSION_DIALOG_PAGE_SIZE);

    act(() => rows[SESSION_DIALOG_PAGE_SIZE - 1].focus());
    fireEvent.keyDown(rows[SESSION_DIALOG_PAGE_SIZE - 1], { key: "ArrowDown" });

    await waitFor(() => {
      expect(document.querySelectorAll("[data-list-nav-row]")).toHaveLength(SESSION_DIALOG_PAGE_SIZE + 1);
      expect(document.activeElement).toBe(
        screen.getByText(`Session ${SESSION_DIALOG_PAGE_SIZE}`).closest("button"),
      );
    });
  });
});

describe("SessionDialog load failure", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.projectSessions = [];
    mocks.sessionsError = null;
    mocks.activeProject = { path: "/project", name: "Project" };
  });

  it("reports why the list could not load instead of claiming there are none", () => {
    // A remote listing that 404s/502s used to be indistinguishable from an
    // empty project, so the user saw "No sessions yet" (or an endless spinner)
    // with no reason at all.
    mocks.sessionsError = "remote connect failed: exit 127 (stage remote-connect)";
    render(<SessionDialog />);

    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("Couldn't load sessions");
    expect(alert.textContent).toContain("stage remote-connect");
    expect(screen.queryByText("No sessions yet")).toBeNull();
  });

  it('still says "No sessions yet" for a project that genuinely has none', () => {
    mocks.sessionsError = null;
    render(<SessionDialog />);

    expect(screen.getByText("No sessions yet")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("prefers the error over an empty list even when sessions are cached", () => {
    // A stale cached list plus a failed revalidation must not read as healthy.
    mocks.projectSessions = [session];
    mocks.sessionsError = "network error";
    render(<SessionDialog />);

    expect(screen.getByRole("alert").textContent).toContain("network error");
    expect(screen.queryByText("Alpha session")).toBeNull();
  });
});

// With the sidebar's remote chat inventory now a live view (open ∪ running
// only), this dialog is the path to a CLOSED remote chat — so its host binding
// is load-bearing: opening from here must carry the project's host or the
// session would be routed through the local server.
describe("SessionDialog remote open", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.projectSessions = [session];
    mocks.sessionsError = null;
    mocks.activeProject = { path: "/srv", name: "srv", host: "dev@box" };
  });

  it("opens a closed remote session with its host bound", () => {
    render(<SessionDialog />);
    fireEvent.click(screen.getByText("Alpha session"));

    expect(mocks.openSessionTab).toHaveBeenCalledWith("session-1", "Alpha session", "/srv", "dev@box");
  });

  it("queues a chat reveal so the opened tab takes focus from Files, terminal or browser", () => {
    tabFocusActions.clear();
    render(<SessionDialog />);
    fireEvent.click(screen.getByText("Alpha session"));

    expect(tabFocusStore.state.pending).toEqual({ kind: "chat", projectPath: "/srv", host: "dev@box" });
  });
});
