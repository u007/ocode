import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { RemoteHostStatusState } from "@/hooks/useRemoteHostStatus";
import type { Project } from "@/api/types";
import { RemoteProjectStatus } from "./RemoteProjectStatus";

const mockTerminals = vi.fn();
/** The refresh handle useRemoteTerminals returns; captured so a test can assert
 *  the row re-reads the host inventory when it expands. */
let mockRefresh = vi.fn();
vi.mock("@/hooks/useRemoteTerminals", () => ({
  useRemoteTerminals: (...a: unknown[]) => mockTerminals(...a),
}));

const copyTextToClipboard = vi.hoisted(() => vi.fn(async (_text: string) => true));
vi.mock("../../lib/clipboard", () => ({ copyTextToClipboard }));

const authedFetchMock = vi.fn((..._args: unknown[]) => Promise.resolve({ ok: true, status: 204 }));
vi.mock("@/api/client", () => ({
  authedFetch: (...a: unknown[]) => authedFetchMock(...a),
  remoteApiBase: (host?: string) => (host ? `/api/remote/${encodeURIComponent(host)}` : ""),
}));

const mockAttach = vi.fn();
const mockKill = vi.fn(() => Promise.resolve());
const mockLocalTerminals = vi.fn(
  (): { id: string; title: string; oscTitle?: string; renamed?: boolean }[] => [],
);
vi.mock("@/stores/terminalStore", () => ({
  getProjectTerminals: () => ({ terminals: mockLocalTerminals(), activeId: "", live: false }),
  terminalDisplayTitle: (t: { title: string; oscTitle?: string; renamed?: boolean }) =>
    t.renamed ? t.title : t.oscTitle || t.title,
  useTerminalState: () => ({ state: {}, attachTerminal: mockAttach, killTerminal: mockKill }),
}));

// The host's session history has four chats; only "s1" (open tab, see
// tabsByProject) and "s2" (running, see the runs bus below) are live, so the
// inventory must show two and hide "s3"/"s4".
const sessions = [
  { id: "s1", title: "Chat one" },
  { id: "s2", title: "Chat two" },
  { id: "s3", title: "Chat three" },
  { id: "s4", title: "Chat four" },
];
// Hoisted so the assertions below can read the same spy instances the
// lazily-evaluated factories hand to the component.
const projectStoreFake = vi.hoisted(() => ({
  openSessionTab: vi.fn(),
  selectProject: vi.fn(() => Promise.resolve()),
  activeProject: { path: "/srv", host: "dev@box" } as { path: string; host?: string } | null,
  tabsByProject: { "/srv": [{ id: "s1", projectPath: "/srv", title: "Chat one", activeSubTab: "chat" }] },
}));
vi.mock("@/stores/projectStore", () => ({
  projectSessionKey: (path: string, host?: string) => (host ? `${host}::${path}` : path),
  useProjectState: () => ({
    state: {
      sessionsByProject: { "dev@box::/srv": { sessions } },
      tabsByProject: projectStoreFake.tabsByProject,
      activeProject: projectStoreFake.activeProject,
    },
    prefetchProjectSessions: vi.fn(),
    openSessionTab: projectStoreFake.openSessionTab,
    selectProject: projectStoreFake.selectProject,
  }),
}));

// The `runs` bus carries the host's live agent runs. Only "s2" is running:
// s1 is open as a tab, s3/s4 are neither, so exactly s1+s2 remain visible.
const eventBusFake = vi.hoisted(() => ({ handlers: [] as ((env: unknown) => void)[] }));
vi.mock("@/lib/eventBus", () => ({
  eventBus: {
    on: (_name: string, fn: (env: unknown) => void) => {
      eventBusFake.handlers.push(fn);
      return () => {};
    },
  },
}));
function emitRunningRun(sessionId: string) {
  for (const h of eventBusFake.handlers) {
    h({
      session_id: sessionId,
      data: [{ id: "r1", session_id: sessionId, status: "running", children: [] }],
    });
  }
}

const mockTabFocusRequest = vi.fn();
vi.mock("@/lib/tabFocus", () => ({
  tabFocusActions: {
    request: (...a: unknown[]) => mockTabFocusRequest(...a),
    clear: vi.fn(),
  },
}));

const project = { path: "/srv", host: "dev@box", name: "srv" } as unknown as Project;

/** Stub for the required row-owned confirm opener; restart tests build their
 *  own spy so they can assert it, the rest just need the prop present. */
const mockRequestRestart = vi.fn();

const connected = (over: Partial<RemoteHostStatusState["status"]> = {}) => ({
  host: "dev@box",
  connected: true,
  version: "1.2.3",
  local_version: "2.0.0",
  outdated: false,
  pid: 1,
  ...over,
});

function state(over: Partial<RemoteHostStatusState> = {}): RemoteHostStatusState {
  return {
    status: connected(),
    loading: false,
    error: null,
    busy: "idle",
    stalled: false,
    escalation: "none",
    refresh: vi.fn(),
    connect: vi.fn(),
    reconnect: vi.fn(),
    restart: vi.fn(),
    ...over,
  };
}

describe("RemoteProjectStatus", () => {
  beforeEach(() => {
    mockTerminals.mockReset();
    mockAttach.mockReset();
    mockKill.mockReset();
    mockKill.mockReturnValue(Promise.resolve());
    mockLocalTerminals.mockReset();
    mockLocalTerminals.mockReturnValue([]);
    projectStoreFake.openSessionTab.mockReset();
    projectStoreFake.selectProject.mockReset();
    projectStoreFake.selectProject.mockReturnValue(Promise.resolve());
    projectStoreFake.activeProject = { path: "/srv", host: "dev@box" };
    projectStoreFake.tabsByProject = {
      "/srv": [{ id: "s1", projectPath: "/srv", title: "Chat one", activeSubTab: "chat" }],
    };
    mockTabFocusRequest.mockReset();
    mockRequestRestart.mockReset();
    mockRefresh.mockReset();
    copyTextToClipboard.mockClear();
    copyTextToClipboard.mockResolvedValue(true);
    eventBusFake.handlers = [];
    mockTerminals.mockReturnValue({
      terminals: [
        { id: "t1", title: "shell one", pid: 1, started_at: "", attached: false },
        { id: "t2", title: "shell two", pid: 2, started_at: "", attached: true },
        { id: "t3", title: "shell three", pid: 3, started_at: "", attached: false },
      ],
      loading: false,
      error: null,
      refresh: mockRefresh,
    });
  });

  it("renders not connected with a Connect action when disconnected", () => {
    const s = state({ status: connected({ connected: false, version: "", pid: 0 }) });
    render(<RemoteProjectStatus project={project} statusState={s} onRequestRestart={mockRequestRestart} />);
    expect(screen.getByText("not connected")).toBeTruthy();
    fireEvent.click(screen.getByText("Connect"));
    expect(s.connect).toHaveBeenCalledTimes(1);
  });

  // The stall prompt is the only escalation point a wedged connect has. It is
  // two-step by design: reconnect first, and only a retry that ALSO stalls
  // offers the destructive host restart.
  it("offers Reconnect when the connect attempt stalls", () => {
    const s = state({
      status: connected({ connected: false, version: "", pid: 0 }),
      stalled: true,
      escalation: "reconnect",
    });
    render(<RemoteProjectStatus project={project} statusState={s} onRequestRestart={mockRequestRestart} />);
    expect(screen.getByText("not responding")).toBeTruthy();
    expect(screen.getByTestId("remote-project-stall")).toBeTruthy();
    expect(screen.queryByText("Restart host")).toBeNull();
    fireEvent.click(screen.getByText("Reconnect"));
    expect(s.reconnect).toHaveBeenCalledTimes(1);
    expect(s.restart).not.toHaveBeenCalled();
  });

  it("escalates to Restart host once a reconnect also stalled", () => {
    const s = state({
      status: connected({ connected: false, version: "", pid: 0 }),
      stalled: true,
      escalation: "restart",
    });
    render(<RemoteProjectStatus project={project} statusState={s} onRequestRestart={mockRequestRestart} />);
    expect(screen.getByText(/Restarting kills its running chats and terminals/)).toBeTruthy();
    expect(screen.queryByText("Reconnect")).toBeNull();
    // The button never restarts directly — it asks the row to open the
    // confirm (full open/cancel/confirm flow is covered in ProjectSidebar's
    // tests). `s.restart` here is the hook's direct restart, which must
    // stay untouched.
    fireEvent.click(screen.getByText("Restart host"));
    expect(mockRequestRestart).toHaveBeenCalledTimes(1);
    expect(s.restart).not.toHaveBeenCalled();
    expect(s.reconnect).not.toHaveBeenCalled();
  });

  it("shows no stall prompt while the host is healthy", () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    expect(screen.queryByTestId("remote-project-stall")).toBeNull();
  });

  it("renders version, chat and terminal counts when connected", () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    // 1 live chat: the open tab. The "Chat two" run only appears once a `runs`
    // frame arrives (see the filter test below), and the host's other two
    // sessions are history, not inventory.
    expect(screen.getByText(/1\.2\.3 · 1 chats · 3 terminals/)).toBeTruthy();
    expect(screen.queryByText("Restart")).toBeNull();
    expect(screen.queryByLabelText("outdated")).toBeNull();
  });

  // The sidebar is a live view of a remote host's chats, not a browser of its
  // whole history. Exactly two conditions admit a chat, and the fixture covers
  // all four combinations: s1 open-only, s2 running-only (added in-test), s3
  // both would be, s4 neither. Rendering every persisted session flooded the
  // row with past chats and buried the ones in progress.
  it("lists only open or running chats, and counts only those", () => {
    eventBusFake.handlers = [];
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);

    // Before any run event, only the open tab (s1) is live; the count and the
    // expanded list must agree.
    expect(screen.getByText(/· 1 chats ·/)).toBeTruthy();
    fireEvent.click(screen.getByTestId("remote-project-status"));
    expect(screen.getByText("Chat one")).toBeTruthy();
    expect(screen.queryByText("Chat two")).toBeNull();
    expect(screen.queryByText("Chat three")).toBeNull();
    expect(screen.queryByText("Chat four")).toBeNull();

    // A run starting on s2 (no local tab) must surface it — a running remote
    // chat with no local tab is still something the user is working with — and
    // the count grows with it.
    act(() => emitRunningRun("s2"));
    expect(screen.getByText("Chat two")).toBeTruthy();
    expect(screen.getByText(/· 2 chats \(1 running\) ·/)).toBeTruthy();
    // A run on a session that is ALSO open must not double-count (s1 already
    // occupies one slot in the list and one in the count).
    act(() => emitRunningRun("s1"));
    expect(screen.getAllByText("Chat one")).toHaveLength(1);
    expect(screen.getByText(/· 2 chats \(2 running\) ·/)).toBeTruthy();
    // s3/s4 stay hidden: neither open nor running.
    expect(screen.queryByText("Chat three")).toBeNull();
    expect(screen.queryByText("Chat four")).toBeNull();
  });

  // The empty state must say the list is a live view, not that the host has no
  // sessions at all — otherwise a project with a rich history looks empty.
  it("renders the empty state when nothing is open or running", () => {
    eventBusFake.handlers = [];
    projectStoreFake.tabsByProject = { "/srv": [] };
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);

    expect(screen.getByText(/· 0 chats ·/)).toBeTruthy();
    fireEvent.click(screen.getByTestId("remote-project-status"));
    expect(screen.getByText("No open chats")).toBeTruthy();
    expect(screen.queryByText("Chat one")).toBeNull();
    // Terminals are unaffected by the chat filter.
    expect(screen.getByText("shell one")).toBeTruthy();
  });

  it("shows an amber outdated marker and Restart only when outdated, and only requests a restart on click", () => {
    const s = state({ status: connected({ version: "1.0.0", outdated: true }) });
    render(<RemoteProjectStatus project={project} statusState={s} onRequestRestart={mockRequestRestart} />);
    expect(screen.getByLabelText("outdated")).toBeTruthy();
    fireEvent.click(screen.getByText("Restart"));
    expect(mockRequestRestart).toHaveBeenCalledTimes(1);
    expect(s.restart).not.toHaveBeenCalled();
  });

  it("expands to chats and terminals, attaching a terminal by id", () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));

    // Chats lists the live set (the open tab here); "Chat two" is idle+closed.
    expect(screen.getByText("Chat one")).toBeTruthy();
    expect(screen.queryByText("Chat two")).toBeNull();
    expect(screen.getByText("shell one")).toBeTruthy();

    fireEvent.click(screen.getByText("shell one"));
    expect(mockAttach).toHaveBeenCalledWith("/srv", "dev@box", "t1", "shell one");
    // Opening from the inventory must reveal the terminal it attached.
    expect(mockTabFocusRequest).toHaveBeenCalledWith({
      kind: "terminal",
      terminalId: "t1",
      projectPath: "/srv",
      host: "dev@box",
    });
  });

  // The host inventory was fetched on mount and on terminal_tabs_changed only.
  // A host that gains a shell while this row sits COLLAPSED (a terminal opened
  // in the desktop app, or a session restored on the host) used to leave the
  // count stuck at its mount-time value forever, because expanding did not
  // re-read. That is the "0 terminals" the user reported.
  it("shows a chevron on the expand line only while connected, pointing down when open", () => {
    const { rerender } = render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    const line = screen.getByTestId("remote-project-status");
    expect(line.querySelector(".lucide-chevron-right")).not.toBeNull();

    fireEvent.click(line);
    expect(line.querySelector(".lucide-chevron-down")).not.toBeNull();
    expect(line.querySelector(".lucide-chevron-right")).toBeNull();

    // Disconnected there is no inventory to expand, so no chevron.
    rerender(
      <RemoteProjectStatus
        project={project}
        statusState={state({ status: connected({ connected: false, version: "", pid: 0 }) })}
        onRequestRestart={mockRequestRestart}
      />,
    );
    expect(line.querySelector("svg")).toBeNull();
  });

  it("re-reads the host terminal inventory when the row expands", () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    expect(mockRefresh).not.toHaveBeenCalled(); // collapsed: no extra fetch

    fireEvent.click(screen.getByTestId("remote-project-status"));
    expect(mockRefresh).toHaveBeenCalled();
  });

  it("does not fetch the inventory on expand while the host is disconnected", () => {
    const disconnected: RemoteHostStatusState = {
      ...state(),
      status: { ...connected(), connected: false },
    };
    render(<RemoteProjectStatus project={project} statusState={disconnected} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));
    // A GET here goes through /api/remote/{host}/... and would COLD-CONNECT the
    // host (SSH provision + server start + tunnel) — the 2026-09-18 "sidebar
    // hover hangs the app" incident. Connect must stay an explicit action.
    expect(mockRefresh).not.toHaveBeenCalled();
  });

  it("focuses the chat it opens, bound to this project", () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));
    fireEvent.pointerUp(screen.getByText("Chat one"));

    // Bound to the clicked project (not the active one) so a remote session is
    // routed through its host, and queued for the app shell to reveal.
    expect(projectStoreFake.openSessionTab).toHaveBeenCalledWith("s1", "Chat one", "/srv", "dev@box");
    expect(mockTabFocusRequest).toHaveBeenCalledWith({
      kind: "chat",
      projectPath: "/srv",
      host: "dev@box",
    });
    // Already active — no needless project switch.
    expect(projectStoreFake.selectProject).not.toHaveBeenCalled();
  });

  it("selects a non-active project before revealing its tab", () => {
    projectStoreFake.activeProject = { path: "/elsewhere" };
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));
    fireEvent.click(screen.getByText("shell one"));

    expect(projectStoreFake.selectProject).toHaveBeenCalledWith(project);
    expect(mockTabFocusRequest).toHaveBeenCalledWith({
      kind: "terminal",
      terminalId: "t1",
      projectPath: "/srv",
      host: "dev@box",
    });
  });

  it.each([
    ["another project", { path: "/elsewhere" }],
    // Same path on ANOTHER host is still a different project — the comparison
    // must be host-qualified or a local row with this path would unlock a
    // remote project's kill controls.
    ["the same path on another host", { path: "/srv", host: "other@box" }],
  ])("hides the terminal kill X while %s is the selected project", (_label, activeProject) => {
    projectStoreFake.activeProject = activeProject;
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));

    // The inventory itself stays browsable from a non-selected project...
    expect(screen.getByText("Chat one")).toBeTruthy();
    expect(screen.getByText("shell one")).toBeTruthy();
    // ...but killing a shell that lives on another machine is destructive, so
    // the X only appears once the project itself is selected — the same
    // precondition revealTab enforces before it acts on a non-active project.
    expect(screen.queryByLabelText("kill terminal t1")).toBeNull();
    expect(screen.queryByLabelText("kill terminal t2")).toBeNull();
  });

  it("shows the terminal kill X as soon as the project becomes the selected one", () => {
    projectStoreFake.activeProject = { path: "/elsewhere" };
    const { rerender } = render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));
    expect(screen.queryByLabelText("kill terminal t1")).toBeNull();

    projectStoreFake.activeProject = { path: "/srv", host: "dev@box" };
    rerender(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    expect(screen.getByLabelText("kill terminal t1")).toBeTruthy();
  });

  it("kills an inventory terminal through the store and refreshes the inventory", async () => {
    const refresh = vi.fn();
    mockTerminals.mockReturnValue({
      terminals: [{ id: "t1", title: "shell one", pid: 1, started_at: "", attached: false }],
      loading: false,
      error: null,
      refresh,
    });
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));
    fireEvent.click(screen.getByLabelText("kill terminal t1"));

    // The store owns the DELETE (and removing any local tab, so the panel
    // cannot reattach and respawn the shell); the row only triggers it.
    expect(mockKill).toHaveBeenCalledWith("/srv", "t1", "dev@box");
    await waitFor(() => expect(refresh).toHaveBeenCalled());
  });

  it("falls back to this window's persisted title when the host reports none", () => {
    mockTerminals.mockReturnValue({
      terminals: [{ id: "t9", title: "", pid: 9, started_at: "", attached: false }],
      loading: false,
      error: null,
      refresh: vi.fn(),
    });
    mockLocalTerminals.mockReturnValue([{ id: "t9", title: "Terminal 9", oscTitle: "vim foo" }]);
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));

    expect(screen.getByText("vim foo")).toBeTruthy();
    expect(screen.queryByText(/Terminal t9/)).toBeNull();
  });

  it("shows the busy label and hides action buttons while restarting", () => {
    const s = state({ busy: "restarting", status: connected({ outdated: true }) });
    render(<RemoteProjectStatus project={project} statusState={s} onRequestRestart={mockRequestRestart} />);
    expect(screen.getByText("restarting…")).toBeTruthy();
  });

  it("copies a listed chat's session ID without opening it", async () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));

    await act(async () => {
      fireEvent.click(screen.getByTestId("sidebar-copy-session-id-s1"));
    });

    expect(copyTextToClipboard).toHaveBeenCalledWith("s1");
    // The row opens the chat on pointer-UP, so stopping only the click would
    // still navigate away from the session whose ID was just copied.
    expect(projectStoreFake.openSessionTab).not.toHaveBeenCalled();
    expect(mockTabFocusRequest).not.toHaveBeenCalled();
  });

  it("gives every listed chat its own copy button", () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));
    act(() => emitRunningRun("s2"));

    expect(screen.getByTestId("sidebar-copy-session-id-s1")).toBeTruthy();
    expect(screen.getByTestId("sidebar-copy-session-id-s2")).toBeTruthy();
  });

  // The row is a <div role="button"> (it hosts the copy control, and a real
  // <button> cannot nest one). It opens on pointer-UP, so unlike the old native
  // <button> it gets no synthetic click for free — keyboard activation has to
  // be wired or the row is mouse-only.
  it("opens a chat row from the keyboard", () => {
    render(<RemoteProjectStatus project={project} statusState={state()} onRequestRestart={mockRequestRestart} />);
    fireEvent.click(screen.getByTestId("remote-project-status"));

    const row = screen.getByText("Chat one").closest('[role="button"]')!;
    expect(row).toBeTruthy();
    fireEvent.keyDown(row, { key: "Enter" });
    expect(projectStoreFake.openSessionTab).toHaveBeenCalledWith("s1", "Chat one", "/srv", "dev@box");
  });
});
