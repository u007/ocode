import { fireEvent, render, screen, act, within, waitFor } from "@testing-library/react";
import { useEffect, useState } from "react";
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";

import { api } from "../../api/client";
import { ChatProvider, useChatDispatch } from "../../stores/chatStore";
import { TerminalProvider, useTerminalState } from "../../stores/terminalStore";
import { BrowserTabsProvider } from "../../stores/browserTabsStore";
import { browserStore, browserActions } from "../../lib/browserStore";
import { __resetHtrSharedForTests } from "../../hooks/useHtrConnection";
import type { FocusedKind } from "../../lib/viewPersistence";
import UnifiedTabBar from "./UnifiedTabBar";

// terminalStore subscribes to the server's `terminal_tabs_changed` bus event;
// the real eventBus auto-starts an SSE stream on the first on(), calling
// remoteApiBase() from the partial api mock below. Mirrors the real bus surface
// the store uses (on/off/onReconnect/offReconnect).
vi.mock("@/lib/eventBus", () => ({
  eventBus: {
    on: () => () => {},
    off: () => {},
    onReconnect: () => () => {},
    offReconnect: () => {},
  },
}));

vi.mock("@/hooks/useTerminalConfig", () => ({
  useTerminalConfig: () => ({ available: true }),
}));

const mockGetHtrStatus = vi.hoisted(() => vi.fn());
const mockListHtrTabs = vi.hoisted(() => vi.fn());
vi.mock("../../api/client", () => ({
  api: {
    setSessionTitle: vi.fn().mockResolvedValue(undefined),
    closeSession: vi.fn().mockResolvedValue({ cancelled: true }),
    getHtrStatus: (host?: string) => mockGetHtrStatus(host),
    listHtrTabs: (host?: string) => mockListHtrTabs(host),
  },
  // terminalStore (@/api/client → same resolved module) calls these when a
  // terminal tab is closed; the bare api mock would otherwise leave
  // authedFetch undefined and throw inside the close handler.
  authedFetch: vi.fn().mockResolvedValue({ ok: true, status: 200 }),
  remoteApiBase: (host: string) => `/api/remote/${encodeURIComponent(host)}`,
}));

let projectFake: {
  state: { activeProject: { path: string; name: string } | null; projects: unknown[] };
  tabs: { id: string; projectPath: string; title: string; activeSubTab: "chat" | "preview"; previewOpen?: boolean }[];
  activeTabId: string | null;
};
const openSessionTab = vi.fn();
const closeSessionTab = vi.fn();
const openNewSessionTab = vi.fn(() => "new-1");
const toggleSessionPicker = vi.fn();
const projectDispatch = vi.fn();

vi.mock("../../stores/projectStore", () => ({
  useProjectState: () => ({
    state: projectFake.state,
    tabs: projectFake.tabs,
    activeTabId: projectFake.activeTabId,
    openSessionTab,
    closeSessionTab,
    openNewSessionTab,
    toggleSessionPicker,
    dispatch: projectDispatch,
  }),
  // resolveSessionHost (useSessionHost.ts) imports this directly, so the real
  // implementation runs against the stub state in these tests.
  findTabForSession: () => undefined,
  findProjectPathForTab: (_state: { tabsByProject?: Record<string, { id: string }[]> }, tabId: string) => {
    // The real findProjectPathForTab searches tabsByProject, but the test
    // mock uses a flat tabs array with projectPath.  Build a lookup from
    // the fake tabs so the function works in tests.
    for (const tab of projectFake.tabs) {
      if (tab.id === tabId) return tab.projectPath;
    }
    return null;
  },
}));

function barTree(focusedKind: FocusedKind, onFocusKindChange: (kind: FocusedKind) => void) {
  return (
    <ChatProvider>
      <TerminalProvider>
        <BrowserTabsProvider>
          <UnifiedTabBar focusedKind={focusedKind} onFocusKindChange={onFocusKindChange} />
        </BrowserTabsProvider>
      </TerminalProvider>
    </ChatProvider>
  );
}

function renderBar(focusedKind: FocusedKind = "chat") {
  const onFocusKindChange = vi.fn();
  const utils = render(barTree(focusedKind, onFocusKindChange));
  // The project mock reads `projectFake` on every render, so a rerender picks
  // up whatever the fake dispatch below changed.
  const rerenderBar = () => utils.rerender(barTree(focusedKind, onFocusKindChange));
  return { onFocusKindChange, rerenderBar, ...utils };
}

// Applies the two sub-tab actions the preview pill dispatches to the fake
// project state, mirroring the real reducer for these cases.
function applyFakeDispatch(action: { type: string; id?: string; subTab?: string }) {
  const tab = projectFake.tabs.find((t) => t.id === action.id);
  if (!tab) return;
  if (action.type === "SET_TAB_SUB_TAB") {
    if (action.subTab === "preview") {
      tab.activeSubTab = "preview";
      tab.previewOpen = true;
    } else if (action.subTab === "chat") {
      tab.activeSubTab = "chat";
    }
  }
  if (action.type === "CLOSE_TAB_PREVIEW") {
    tab.previewOpen = false;
    if (tab.activeSubTab === "preview") tab.activeSubTab = "chat";
  }
}

beforeEach(() => {
  __resetHtrSharedForTests();
  window.localStorage.clear();
  // browserStore is a module singleton; without this a leaked tab: slice from
  // an earlier case could satisfy the open-slice assertion by accident.
  browserStore.setState(() => ({ byKey: {} }));
  openSessionTab.mockClear();
  closeSessionTab.mockClear();
  openNewSessionTab.mockClear();
  toggleSessionPicker.mockClear();
  projectDispatch.mockClear();
  (api.closeSession as unknown as ReturnType<typeof vi.fn>).mockClear?.();
  (api.setSessionTitle as unknown as ReturnType<typeof vi.fn>).mockClear?.();
  // HTR off by default: no badge, and the tab list is never requested.
  mockGetHtrStatus.mockReset();
  mockGetHtrStatus.mockResolvedValue({ enabled: true, running: false });
  mockListHtrTabs.mockReset();
  mockListHtrTabs.mockResolvedValue({ tabs: [{ id: 42, url: "https://example.com/", title: "", active: true, browser: "chrome" }] });
  projectFake = {
    state: { activeProject: { path: "/proj", name: "proj" }, projects: [] },
    tabs: [{ id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat" }],
    activeTabId: "s1",
  };
});

describe("UnifiedTabBar", () => {
  it("renders a chat pill with the chat emoji", () => {
    renderBar();
    // The dropdown trigger next to the pills duplicates the tab title text on
    // phones, so scope the query to the pill itself.
    expect(within(screen.getByRole("tab", { name: /chat one/i })).getByText("Chat One")).toBeTruthy();
  });

  it("bounds an oversized tab title so the nowrap label cannot jank the strip", () => {
    // A tab title can mirror a session title derived from a multi-megabyte
    // first user message. Rendering it raw into the nowrap/ellipsis pill forces
    // the browser to lay out the whole string on every reflow (~300ms for
    // 1.4MB). The label must be bounded before it reaches the DOM.
    const huge = "standup review of recent commits ".repeat(50000);
    projectFake.tabs = [{ id: "s1", projectPath: "/proj", title: huge, activeSubTab: "chat" }];
    renderBar();
    const pill = screen.getByRole("tab", { name: /standup review of recent commits/i });
    expect((pill.textContent ?? "").length).toBeLessThanOrEqual(100);
    expect((pill.getAttribute("title") ?? "").length).toBeLessThanOrEqual(100);
  });

  it("renders a Browser add button and opens a browser pill", () => {
    const { onFocusKindChange } = renderBar();
    const addBrowser = screen.getByRole("button", { name: /new browser tab/i });
    fireEvent.click(addBrowser);
    expect(onFocusKindChange).toHaveBeenCalledWith("browser");
    expect(screen.getByRole("tab", { name: /new tab/i })).toBeInTheDocument();
    // A new browser tab must also open its live page-state slice, or the
    // full-width BrowserPanel renders nothing. Exactly one slice, freshly
    // created (beforeEach cleared the store).
    const keys = Object.keys(browserStore.state.byKey).filter((k) => k.startsWith("tab:"));
    expect(keys).toHaveLength(1);
    expect(browserStore.state.byKey[keys[0]].panelOpen).toBe(true);
  });

  it("renders a trailing action inside the action row, not beside the bar", () => {
    // The side-panel toggle is passed in from App. It must live in the action
    // cluster: the bar is top-aligned while its pill column wraps, so anything
    // outside the row drifts vertically as pills wrap.
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <UnifiedTabBar
              focusedKind="chat"
              onFocusKindChange={vi.fn()}
              trailingAction={<button type="button">side toggle</button>}
            />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    const actions = screen.getByTestId("tabbar-actions");
    const trailing = screen.getByRole("button", { name: "side toggle" });
    expect(actions.contains(trailing)).toBe(true);
    expect(within(actions).getByRole("button", { name: /all sessions/i })).toBeTruthy();
  });

  it("swaps the browser tab globe for a spinner while that tab is loading", () => {
    renderBar();
    fireEvent.click(screen.getByRole("button", { name: /new browser tab/i }));
    const key = Object.keys(browserStore.state.byKey).find((k) => k.startsWith("tab:"))!;
    const pill = screen.getByRole("tab", { name: /new tab/i });
    // Idle → identity globe visible (the add-button's own 🌐 is outside the pill).
    expect(within(pill).getByText("🌐")).toBeInTheDocument();
    // navigate() marks the slice loading → the globe yields to a spinner.
    act(() => browserActions.navigate(key as never, "https://example.com/"));
    expect(within(pill).queryByText("🌐")).not.toBeInTheDocument();
    // Title stays put (the swap is the leading icon slot only).
    expect(screen.getByText("New tab")).toBeInTheDocument();
    // Server nav event resolves the load → globe returns.
    act(() =>
      browserActions.applyNavEvent(key as never, {
        state_key: key,
        url: "https://example.com/",
        status: 200,
        mode: "chrome",
      }),
    );
    expect(within(pill).getByText("🌐")).toBeInTheDocument();
  });

  it("shows the htrcli badge with the daemon tab id once connected", async () => {
    mockGetHtrStatus.mockResolvedValue({ enabled: true, running: true });
    renderBar();
    fireEvent.click(screen.getByRole("button", { name: /new browser tab/i }));
    const key = Object.keys(browserStore.state.byKey).find((k) => k.startsWith("tab:"))!;
    const pill = screen.getByRole("tab", { name: /new tab/i });
    // Disconnected until the first daemon read lands.
    expect(within(pill).queryByTestId("tab-htr")).not.toBeInTheDocument();
    act(() =>
      browserActions.applyNavEvent(key as never, {
        state_key: key,
        url: "https://example.com/",
        status: 200,
        mode: "chrome",
      }),
    );
    const badge = await waitFor(() => within(pill).getByTestId("tab-htr"));
    expect(badge.textContent).toContain("#42");
    expect(badge.getAttribute("title")).toContain("tab 42");
  });

  it("shows no htr badge and never lists daemon tabs while htrcli is off", async () => {
    renderBar();
    fireEvent.click(screen.getByRole("button", { name: /new browser tab/i }));
    const key = Object.keys(browserStore.state.byKey).find((k) => k.startsWith("tab:"))!;
    const pill = screen.getByRole("tab", { name: /new tab/i });
    act(() =>
      browserActions.applyNavEvent(key as never, {
        state_key: key,
        url: "https://example.com/",
        status: 200,
        mode: "chrome",
      }),
    );
    await waitFor(() => expect(mockGetHtrStatus).toHaveBeenCalled());
    expect(within(pill).queryByTestId("tab-htr")).not.toBeInTheDocument();
    expect(mockListHtrTabs).not.toHaveBeenCalled();
  });

  it("keeps the leading icon slot a fixed size across loading and idle states", () => {
    // Regression: the spinner used to replace the emoji with a differently
    // sized element, resizing the pill and reflowing the wrapping bar.
    renderBar();
    fireEvent.click(screen.getByRole("button", { name: /new browser tab/i }));
    const key = Object.keys(browserStore.state.byKey).find((k) => k.startsWith("tab:"))!;
    const pill = screen.getByRole("tab", { name: /new tab/i });
    const slotClass = () => within(pill).getByTestId("tab-icon").className;
    const idleClass = slotClass();
    expect(idleClass).toMatch(/h-4/);
    expect(idleClass).toMatch(/w-4/);
    act(() => browserActions.navigate(key as never, "https://example.com/"));
    expect(slotClass()).toBe(idleClass);
    act(() =>
      browserActions.applyNavEvent(key as never, {
        state_key: key,
        url: "https://example.com/",
        status: 200,
        mode: "chrome",
      }),
    );
    expect(slotClass()).toBe(idleClass);
  });

  it("keeps the pending-dot slot rendered across tab switches so the bar never reflows", () => {
    // Regression: the pending dot was conditionally rendered, and it flips on
    // exactly the two tabs involved in a switch (old gains it, new loses it),
    // so every tab switch resized two pills and reshuffled the wrapping bar.
    projectFake.tabs = [
      { id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat" },
      { id: "s2", projectPath: "/proj", title: "Chat Two", activeSubTab: "chat" },
    ];
    projectFake.activeTabId = "s1";
    function SeedPending() {
      const dispatch = useChatDispatch();
      useEffect(() => {
        // Pending on s1, which starts ACTIVE so its dot is hidden; switching
        // to s2 flips that same pill's slot to visible.
        dispatch({ type: "PERMISSION_REQUEST", sessionId: "s1", permission: { tool: "bash", request_id: "r1" } });
      }, [dispatch]);
      return null;
    }
    const onFocusKindChange = vi.fn();
    // Fresh elements per render: reusing one element object lets React's
    // context bailout skip the whole subtree (provider values unchanged), so
    // the mocked project state flip below would never reach the bar.
    const makeTree = () => (
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedPending />
            <UnifiedTabBar focusedKind={("chat" as FocusedKind)} onFocusKindChange={onFocusKindChange} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>
    );
    const utils = render(makeTree());
    const dotIn = (name: RegExp) => within(screen.getByRole("tab", { name })).getByTestId("tab-pending");
    // s1 starts active so its pending ask stays hidden behind a transparent
    // placeholder of identical size; s2 has nothing pending.
    expect(dotIn(/chat one/i).dataset.active).toBe("false");
    expect(dotIn(/chat one/i).className).toMatch(/bg-transparent/);
    expect(dotIn(/chat two/i).dataset.active).toBe("false");
    const orderBefore = screen.getAllByRole("tab").map((t) => t.getAttribute("aria-label"));
    const geometry = (el: HTMLElement) => el.className.replace(/bg-\S+/g, "").trim();
    const geomBefore = [geometry(dotIn(/chat one/i)), geometry(dotIn(/chat two/i))];

    // Switch tabs: the dot flips sides, but no slot is added/removed and the
    // geometry classes are unchanged, so pill widths (and wrap rows) hold.
    projectFake.activeTabId = "s2";
    utils.rerender(makeTree());
    expect(dotIn(/chat one/i).dataset.active).toBe("true");
    expect(dotIn(/chat one/i).className).toMatch(/bg-amber-400/);
    expect(dotIn(/chat two/i).dataset.active).toBe("false");
    expect([geometry(dotIn(/chat one/i)), geometry(dotIn(/chat two/i))]).toEqual(geomBefore);
    expect(screen.getAllByRole("tab").map((t) => t.getAttribute("aria-label"))).toEqual(orderBefore);
  });

  it("shows a running badge on a chat pill while its turn is active", () => {
    function SeedRunning() {
      const dispatch = useChatDispatch();
      useEffect(() => {
        dispatch({ type: "SET_TURN_STATE", sessionId: "s1", turnActive: true });
      }, [dispatch]);
      return null;
    }
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedRunning />
            <UnifiedTabBar focusedKind="chat" onFocusKindChange={() => {}} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    const slot = within(screen.getByRole("tab", { name: /chat one/i })).getByTestId("tab-turn-state");
    expect(slot.dataset.state).toBe("running");
    // A glyph is actually rendered (the idle slot is empty).
    expect(slot.querySelector("svg")).toBeTruthy();
  });

  it("shows a stalled badge when the active turn stops heartbeating", () => {
    function SeedStalled() {
      const dispatch = useChatDispatch();
      useEffect(() => {
        dispatch({ type: "SET_TURN_STATE", sessionId: "s1", turnActive: true });
        dispatch({ type: "SET_TURN_STALLED", sessionId: "s1", stalled: true });
      }, [dispatch]);
      return null;
    }
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedStalled />
            <UnifiedTabBar focusedKind="chat" onFocusKindChange={() => {}} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    const slot = within(screen.getByRole("tab", { name: /chat one/i })).getByTestId("tab-turn-state");
    expect(slot.dataset.state).toBe("stalled");
    expect(slot.getAttribute("title")).toMatch(/stalled/i);
    expect(slot.querySelector("svg")).toBeTruthy();
  });

  it("renders no running/stalled glyph on an idle chat pill", () => {
    renderBar();
    const slot = within(screen.getByRole("tab", { name: /chat one/i })).getByTestId("tab-turn-state");
    expect(slot.dataset.state).toBe("idle");
    expect(slot.querySelector("svg")).toBeNull();
  });

  it("shows the turn badge on a background (non-active) chat tab", () => {
    projectFake.tabs = [
      { id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat" },
      { id: "s2", projectPath: "/proj", title: "Chat Two", activeSubTab: "chat" },
    ];
    projectFake.activeTabId = "s1";
    function SeedBackground() {
      const dispatch = useChatDispatch();
      useEffect(() => {
        dispatch({ type: "SET_TURN_STATE", sessionId: "s2", turnActive: true });
      }, [dispatch]);
      return null;
    }
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedBackground />
            <UnifiedTabBar focusedKind="chat" onFocusKindChange={() => {}} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    const slotIn = (name: RegExp) => within(screen.getByRole("tab", { name })).getByTestId("tab-turn-state");
    expect(slotIn(/chat two/i).dataset.state).toBe("running");
    expect(slotIn(/chat one/i).dataset.state).toBe("idle");
  });

  it("mirrors the turn badge in the mobile dropdown trigger and rows", () => {
    projectFake.tabs = [
      { id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat" },
      { id: "s2", projectPath: "/proj", title: "Chat Two", activeSubTab: "chat" },
    ];
    projectFake.activeTabId = "s1";
    function SeedBackground() {
      const dispatch = useChatDispatch();
      useEffect(() => {
        dispatch({ type: "SET_TURN_STATE", sessionId: "s2", turnActive: true });
      }, [dispatch]);
      return null;
    }
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedBackground />
            <UnifiedTabBar focusedKind="chat" onFocusKindChange={() => {}} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    // Active tab (s1) is idle → the closed trigger shows no turn badge.
    const trigger = screen.getByTestId("mobile-tab-dropdown-trigger");
    expect(trigger.querySelector('[data-testid="mobile-tab-dropdown-active-turn-state"]')).toBeNull();
    fireEvent.click(trigger);
    const items = screen.getAllByTestId("mobile-tab-dropdown-item");
    const s2row = items.find((el) => el.textContent?.includes("Chat Two"))!;
    expect(within(s2row).getByTestId("mobile-tab-dropdown-turn-state").dataset.state).toBe("running");
    const s1row = items.find((el) => el.textContent?.includes("Chat One"))!;
    expect(s1row.querySelector('[data-testid="mobile-tab-dropdown-turn-state"]')).toBeNull();
  });

  it("lists a persisted-but-never-activated terminal as a pill (peek, no pty)", () => {
    window.localStorage.setItem(
      "ocode.ui.terminals.project.v1",
      JSON.stringify({ version: 1, projects: { "/proj": { terminals: [{ id: "term-1-1", title: "Terminal 1" }], activeId: "term-1-1" } } }),
    );
    renderBar();
    expect(screen.getByText("Terminal 1")).toBeTruthy();
  });

  it("💬+ creates a new chat session and switches focus to chat", () => {
    const { onFocusKindChange } = renderBar("terminal");
    fireEvent.click(screen.getByLabelText("New chat session"));
    expect(openNewSessionTab).toHaveBeenCalledTimes(1);
    expect(onFocusKindChange).toHaveBeenCalledWith("chat");
  });

  it("X on a chat tab shows confirmation before closing (confirm -> closes backend)", async () => {
    renderBar();
    fireEvent.click(screen.getByLabelText("Close Chat One"));
    // X should not close immediately — it shows a confirmation dialog
    expect(closeSessionTab).not.toHaveBeenCalled();
    expect(screen.getByText(/Close chat tab\?/)).toBeInTheDocument();
    // Confirming closes it AND terminates the backend session
    fireEvent.click(screen.getByRole("button", { name: "Close tab" }));
    expect(closeSessionTab).toHaveBeenCalledWith("s1");
    // The closed session's backend must be released (cancel + agent teardown),
    // not just hidden — otherwise the server keeps running the turn nobody is
    // viewing. Mock api.closeSession asserts the fire-and-forget call.
    expect(api.closeSession).toHaveBeenCalledWith("s1", undefined);
  });

  it("X on a chat tab confirmation Cancel preserves the tab", async () => {
    renderBar();
    fireEvent.click(screen.getByLabelText("Close Chat One"));
    expect(screen.getByText(/Close chat tab\?/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(closeSessionTab).not.toHaveBeenCalled();
    expect(api.closeSession).not.toHaveBeenCalled();
    // Tab still visible (the pill — the dropdown trigger duplicates the text)
    expect(screen.getByRole("tab", { name: "Chat One" })).toBeInTheDocument();
  });

  it("middle-click on a chat tab closes immediately without confirmation", async () => {
    renderBar();
    const pill = screen.getByRole("tab", { name: "Chat One" });
    fireEvent(pill, new MouseEvent("auxclick", { button: 1, bubbles: true }));
    expect(closeSessionTab).toHaveBeenCalledWith("s1");
    expect(api.closeSession).toHaveBeenCalledWith("s1", undefined);
    // No dialog should appear
    expect(screen.queryByText(/Close chat tab\?/)).not.toBeInTheDocument();
  });

  it("middle-click on a browser tab closes immediately without confirmation", async () => {
    renderBar();
    // Browser tab exists from beforeEach (id: b1, title: New tab)
    // The default projectFake has no browser tab; browser tabs come from provider's persisted state.
    // To have a browser tab, create one via the store before render.
    // However renderBar already sets up browser tabs via beforeEach? Let's open one explicitly.
    const addBtn = screen.getByRole("button", { name: /new browser tab/i });
    fireEvent.click(addBtn);
    expect(screen.getByRole("tab", { name: /New tab/ })).toBeInTheDocument();
    const pill = screen.getByRole("tab", { name: /New tab/ });
    fireEvent(pill, new MouseEvent("auxclick", { button: 1, bubbles: true }));
    // Browser close should not trigger chat close
    expect(closeSessionTab).not.toHaveBeenCalled();
    // The specific browser pill should be removed, but chat pill remains.
    // After closing, no browser pill should remain (we opened one and closed it).
    expect(screen.queryByRole("tab", { name: /New tab/ })).not.toBeInTheDocument();
    expect(screen.queryByText(/Close browser tab\?/)).not.toBeInTheDocument();
  });

  it("X on a browser tab shows confirmation before closing", async () => {
    renderBar();
    const addBtn = screen.getByRole("button", { name: /new browser tab/i });
    fireEvent.click(addBtn);
    expect(screen.getByRole("tab", { name: /New tab/ })).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("Close New tab"));
    expect(screen.getByText(/Close browser tab\?/)).toBeInTheDocument();
    // Dialog is open, tab is hidden from accessibility tree while modal is open,
    // so check via hidden-aware query or just ensure close not yet happened.
    expect(screen.queryByText(/Close browser tab\?/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Close tab" }));
    // After confirm, dialog closes and browser pill should be gone
    expect(screen.queryByText(/Close browser tab\?/)).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: /New tab/, hidden: false } as any)).not.toBeInTheDocument();
  });

  // Terminal tabs close through the SAME confirm dialog as chat/browser; only
  // middle-click bypasses. Unlike a peeked terminal (which lives only in
  // localStorage and produces no re-render on close), a live one dispatches
  // CLOSE_TERMINAL, so activate the seeded project to observe the pill leave.
  function seedTerminalTab() {
    window.localStorage.setItem(
      "ocode.ui.terminals.project.v1",
      JSON.stringify({ version: 1, projects: { "/proj": { terminals: [{ id: "term-1-1", title: "Terminal 1" }], activeId: "term-1-1" } } }),
    );
  }

  function renderBarWithLiveTerminal() {
    function ActivateTerminal() {
      const { activate } = useTerminalState();
      useEffect(() => {
        activate("/proj");
      }, [activate]);
      return null;
    }
    return render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <ActivateTerminal />
            <UnifiedTabBar focusedKind="chat" onFocusKindChange={vi.fn()} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
  }

  it("X on a terminal tab shows confirmation before closing", () => {
    seedTerminalTab();
    renderBarWithLiveTerminal();
    expect(screen.getByRole("tab", { name: "Terminal 1" })).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("Close Terminal 1"));
    // Not closed yet — the X opens the confirm dialog.
    expect(screen.getByText(/Close terminal tab\?/)).toBeInTheDocument();
    // Still mounted behind the modal (raw DOM: role queries can't match while
    // Radix marks the page aria-hidden).
    expect(document.querySelector('[role="tab"][aria-label="Terminal 1"]')).not.toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close tab" }));
    expect(screen.queryByRole("tab", { name: "Terminal 1" })).not.toBeInTheDocument();
  });

  it("X on a terminal tab confirmation Cancel preserves the tab", () => {
    seedTerminalTab();
    renderBarWithLiveTerminal();
    fireEvent.click(screen.getByLabelText("Close Terminal 1"));
    expect(screen.getByText(/Close terminal tab\?/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByText(/Close terminal tab\?/)).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Terminal 1" })).toBeInTheDocument();
  });

  it("middle-click on a terminal tab closes immediately without confirmation", () => {
    seedTerminalTab();
    renderBarWithLiveTerminal();
    const pill = screen.getByRole("tab", { name: "Terminal 1" });
    fireEvent(pill, new MouseEvent("auxclick", { button: 1, bubbles: true }));
    expect(screen.queryByText(/Close terminal tab\?/)).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Terminal 1" })).not.toBeInTheDocument();
  });

  // Closing the LAST terminal of the focused terminal view hands the user back
  // to the chat. Without this, focusedKind stays "terminal" and — since it is
  // persisted per project — every later launch restores an empty terminal panel
  // where the user's chat used to be. Paired with the "no minimum-one
  // terminal" change in terminalStore.activate (which stopped resurrecting a
  // shell on reload), this makes "closed them all" actually mean closed.
  describe("leaving the terminal view on the last close", () => {
    function seedTerminals(terminals: { id: string; title: string }[], activeId: string) {
      window.localStorage.setItem(
        "ocode.ui.terminals.project.v1",
        JSON.stringify({ version: 1, projects: { "/proj": { terminals, activeId } } }),
      );
    }

    /** Renders the bar with the terminal view focused, a live project, and a
     *  spy on the focus change so the hand-off is observable. */
    function renderTerminalFocused(terminals: { id: string; title: string }[], activeId: string) {
      seedTerminals(terminals, activeId);
      const onFocusKindChange = vi.fn();
      function ActivateTerminal() {
        const { activate } = useTerminalState();
        useEffect(() => {
          activate("/proj");
        }, [activate]);
        return null;
      }
      render(
        <ChatProvider>
          <TerminalProvider>
            <BrowserTabsProvider>
              <ActivateTerminal />
              <UnifiedTabBar focusedKind="terminal" onFocusKindChange={onFocusKindChange} />
            </BrowserTabsProvider>
          </TerminalProvider>
        </ChatProvider>,
      );
      return onFocusKindChange;
    }

    it("hands back to the chat when the only terminal is closed", () => {
      const onFocusKindChange = renderTerminalFocused([{ id: "term-1-1", title: "Terminal 1" }], "term-1-1");
      fireEvent.click(screen.getByLabelText("Close Terminal 1"));
      fireEvent.click(screen.getByRole("button", { name: "Close tab" }));
      expect(onFocusKindChange).toHaveBeenCalledWith("chat");
    });

    it("stays in the terminal view when another terminal remains", () => {
      const onFocusKindChange = renderTerminalFocused(
        [
          { id: "term-1-1", title: "Terminal 1" },
          { id: "term-2-2", title: "Terminal 2" },
        ],
        "term-2-2",
      );
      fireEvent.click(screen.getByLabelText("Close Terminal 2"));
      fireEvent.click(screen.getByRole("button", { name: "Close tab" }));
      expect(screen.getByRole("tab", { name: "Terminal 1" })).toBeInTheDocument();
      expect(onFocusKindChange).not.toHaveBeenCalled();
    });

    it("stays in the terminal view when the close happens from the chat", () => {
      // The same close, but the user is not looking at the terminal region.
      seedTerminals([{ id: "term-1-1", title: "Terminal 1" }], "term-1-1");
      const onFocusKindChange = vi.fn();
      function ActivateTerminal() {
        const { activate } = useTerminalState();
        useEffect(() => {
          activate("/proj");
        }, [activate]);
        return null;
      }
      render(
        <ChatProvider>
          <TerminalProvider>
            <BrowserTabsProvider>
              <ActivateTerminal />
              <UnifiedTabBar focusedKind="chat" onFocusKindChange={onFocusKindChange} />
            </BrowserTabsProvider>
          </TerminalProvider>
        </ChatProvider>,
      );
      fireEvent.click(screen.getByLabelText("Close Terminal 1"));
      fireEvent.click(screen.getByRole("button", { name: "Close tab" }));
      expect(screen.queryByRole("tab", { name: "Terminal 1" })).not.toBeInTheDocument();
      expect(onFocusKindChange).not.toHaveBeenCalled();
    });
  });

  it("⌨️+ creates a new terminal (visible as a pill) and switches focus to terminal", () => {
    // Terminal titles come from a module-level counter shared across this
    // whole test file (see terminalStore.tsx's bumpSeqPast) — assert a
    // "Terminal N" pill appeared, not a specific number.
    const { onFocusKindChange } = renderBar("chat");
    fireEvent.click(screen.getByLabelText("New terminal"));
    expect(onFocusKindChange).toHaveBeenCalledWith("terminal");
    expect(screen.getByText(/^Terminal \d+$/)).toBeTruthy();
  });

  it("clicking a peeked terminal pill switches focus to terminal", () => {
    window.localStorage.setItem(
      "ocode.ui.terminals.project.v1",
      JSON.stringify({ version: 1, projects: { "/proj": { terminals: [{ id: "term-1-1", title: "Terminal 1" }], activeId: "term-1-1" } } }),
    );
    const { onFocusKindChange } = renderBar("chat");
    fireEvent.click(screen.getByText("Terminal 1"));
    expect(onFocusKindChange).toHaveBeenCalledWith("terminal");
  });

  it("respects a previously saved merged tab order on render", () => {
    window.localStorage.setItem(
      "ocode.ui.terminals.project.v1",
      JSON.stringify({ version: 1, projects: { "/proj": { terminals: [{ id: "term-1-1", title: "Terminal 1" }], activeId: "term-1-1" } } }),
    );
    window.localStorage.setItem(
      "ocode.ui.tabOrder.v1",
      JSON.stringify({ version: 1, projects: { "/proj": ["term:term-1-1", "chat:s1"] } }),
    );
    renderBar();
    // Pill order in the DOM mirrors the saved tab order. (Assert via role so
    // the mobile dropdown trigger's title copy can't pollute the query.)
    const labels = screen.getAllByRole("tab").map((t) => t.getAttribute("aria-label"));
    expect(labels).toEqual(["Terminal 1", "Chat One"]);
  });

  it("shows the Processes pinned tab and All sessions button", () => {
    renderBar();
    expect(screen.getByText("Processes")).toBeTruthy();
    expect(screen.getByText("All sessions")).toBeTruthy();
  });

  it("shows the tab dropdown on phones and keeps the pill grid from lg up", () => {
    // Regression: the pills were fixed at 208px, so once the mobile sidebar /
    // cowork overlay squeezed the centre column they painted over the action
    // buttons ("sessions tab list messy"). Phones/tablets now collapse the
    // strip into a dropdown whose trigger shows the ACTIVE tab, while the
    // new-chat/new-terminal/new-browser buttons stay on the right.
    const { container } = renderBar();

    // The action cluster is rendered exactly once and shared by both layouts.
    expect(screen.getByRole("button", { name: /new chat session/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /new terminal/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /new browser tab/i })).toBeInTheDocument();

    // Dropdown trigger shows the active tab (emoji + title + chevron).
    const trigger = screen.getByTestId("mobile-tab-dropdown-trigger");
    expect(trigger).toHaveAttribute("aria-label", "Sessions: Chat One");
    expect(trigger).toHaveTextContent("Chat One");

    // The pill grid still exists for ≥lg (unchanged desktop experience).
    const pill = screen.getByRole("tab", { name: /chat one/i });
    expect(pill.className).toMatch(/w-full/);
    expect(pill.className).toMatch(/lg:w-52/);
    const root = container.firstElementChild as HTMLElement;
    expect(root.className).toMatch(/lg:grid/);
  });

  it("opens a dropdown of all session tabs and switches on row click", () => {
    projectFake.tabs = [
      { id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat" },
      { id: "s2", projectPath: "/proj", title: "Chat Two", activeSubTab: "chat" },
    ];
    projectFake.activeTabId = "s1";
    const { onFocusKindChange } = renderBar();

    fireEvent.click(screen.getByTestId("mobile-tab-dropdown-trigger"));
    const items = screen.getAllByTestId("mobile-tab-dropdown-item");
    // Every tab + the Processes pseudo-tab are listed.
    expect(items).toHaveLength(3);

    // The Processes row routes to the Processes view.
    const processes = items.find((el) => el.textContent?.includes("Processes"))!;
    fireEvent.click(within(processes).getByText("Processes"));
    expect(onFocusKindChange).toHaveBeenCalledWith("terminal");

    // Reopen — clicking a different chat row activates it via the same
    // session-open path the pills use (keep-alive surfaces are switched).
    fireEvent.click(screen.getByTestId("mobile-tab-dropdown-trigger"));
    const second = screen
      .getAllByTestId("mobile-tab-dropdown-item")
      .find((el) => el.textContent?.includes("Chat Two"))!;
    fireEvent.click(within(second).getByText("Chat Two"));
    expect(onFocusKindChange).toHaveBeenCalledWith("chat");
    expect(openSessionTab).toHaveBeenCalledWith("s2", "Chat Two");
  });

  it("shows a pending dot on dropdown rows for tabs waiting on a response", () => {
    projectFake.tabs = [
      { id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat" },
      { id: "s2", projectPath: "/proj", title: "Chat Two", activeSubTab: "chat" },
    ];
    projectFake.activeTabId = "s1";
    function SeedPending() {
      const dispatch = useChatDispatch();
      useEffect(() => {
        dispatch({ type: "PERMISSION_REQUEST", sessionId: "s2", permission: { tool: "bash", request_id: "r2" } });
      }, [dispatch]);
      return null;
    }
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedPending />
            <UnifiedTabBar focusedKind="chat" onFocusKindChange={() => {}} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    const items = () => screen.getAllByTestId("mobile-tab-dropdown-item");
    fireEvent.click(screen.getByTestId("mobile-tab-dropdown-trigger"));
    const pending = (title: string) =>
      within(items().find((el) => el.textContent?.includes(title))!).getByTestId("mobile-tab-dropdown-pending");
    expect(pending("Chat Two").dataset.active).toBe("true");
    expect(pending("Chat One").dataset.active).toBe("false");
    // The trigger's own slot is a transparent placeholder of the same size.
    expect(screen.getByTestId("mobile-tab-dropdown-active-pending").dataset.active).toBe("false");
  });

  it("shows the unread bell on an alerted terminal row in the dropdown", () => {
    window.localStorage.setItem(
      "ocode.ui.terminals.project.v1",
      JSON.stringify({ version: 1, projects: { "/proj": { terminals: [{ id: "term-1-1", title: "Terminal 1" }], activeId: "term-1-1" } } }),
    );
    function SeedAlert() {
      const { activate, markAlerted } = useTerminalState();
      useEffect(() => {
        // activate() marks the project's terminal region live; alerts only
        // surface on live entries (peeked terminals never show the bell).
        activate("/proj");
        markAlerted("/proj", "term-1-1");
      }, [activate, markAlerted]);
      return null;
    }
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedAlert />
            <UnifiedTabBar focusedKind="chat" onFocusKindChange={() => {}} />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    fireEvent.click(screen.getByTestId("mobile-tab-dropdown-trigger"));
    const termRow = screen
      .getAllByTestId("mobile-tab-dropdown-item")
      .find((el) => el.textContent?.includes("Terminal 1"))!;
    expect(within(termRow).getByTestId("mobile-tab-dropdown-alert")).toBeInTheDocument();
  });

  it("closing a tab from the dropdown goes through the same confirmation", () => {
    renderBar();
    fireEvent.click(screen.getByTestId("mobile-tab-dropdown-trigger"));
    const item = screen
      .getAllByTestId("mobile-tab-dropdown-item")
      .find((el) => el.textContent?.includes("Chat One"))!;
    fireEvent.click(within(item).getByLabelText("Close Chat One"));
    expect(closeSessionTab).not.toHaveBeenCalled();
    expect(screen.getByText(/Close chat tab\?/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(closeSessionTab).not.toHaveBeenCalled();
    expect(screen.getByRole("tab", { name: "Chat One" })).toBeInTheDocument();
  });

});

// --- Terminal alert badge auto-clear (3s) timer -------------------------------
// The badge must appear on an alerted terminal and vanish 3s after the
// terminal tab gains focus; switching focus away before then must cancel the
// timer (badge persists), and a fresh bell while focused must restart the 3s
// window. These use fake timers so the 3s wait is instant.
describe("terminal alert badge auto-clear timer", () => {
  let capturedMarkAlerted: ((p: string, id: string) => void) | null = null;

  function SeedHarness() {
    const { activate, markAlerted } = useTerminalState();
    useEffect(() => {
      activate("/proj");
      markAlerted("/proj", "term-1-1");
      capturedMarkAlerted = markAlerted;
    }, [activate, markAlerted]);
    return null;
  }

  function renderFocused(initial: FocusedKind = "terminal") {
    function Wrapper() {
      const [kind, setKind] = useState<FocusedKind>(initial);
      return <UnifiedTabBar focusedKind={kind} onFocusKindChange={setKind} />;
    }
    const utils = render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <SeedHarness />
            <Wrapper />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    return utils;
  }

  const alertLabel = () => screen.getByRole("tab", { name: /Terminal 1/ }).getAttribute("aria-label") ?? "";

  beforeEach(() => {
    window.localStorage.setItem(
      "ocode.ui.terminals.project.v1",
      JSON.stringify({
        version: 1,
        projects: { "/proj": { terminals: [{ id: "term-1-1", title: "Terminal 1" }], activeId: "term-1-1" } },
      }),
    );
    capturedMarkAlerted = null;
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows the badge on the alerted active terminal and clears it after 3s", () => {
    renderFocused("terminal");
    expect(alertLabel()).toContain("has unread activity");
    act(() => {
      vi.advanceTimersByTime(3000);
    });
    expect(alertLabel()).not.toContain("has unread activity");
  });

  it("keeps the badge when focus leaves the terminal before the 3s timer fires", () => {
    renderFocused("terminal");
    expect(alertLabel()).toContain("has unread activity");
    act(() => {
      fireEvent.click(screen.getByText("Chat One"));
    });
    act(() => {
      vi.advanceTimersByTime(3000);
    });
    // Timer was cancelled on focus change, so the badge survives the 3s window.
    expect(alertLabel()).toContain("has unread activity");
  });

  it("restarts the 3s window when a fresh bell arrives while the terminal is focused", () => {
    renderFocused("terminal");
    expect(alertLabel()).toContain("has unread activity");
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    // Fresh bell resets the 3s countdown.
    act(() => {
      capturedMarkAlerted?.("/proj", "term-1-1");
    });
    act(() => {
      vi.advanceTimersByTime(2000); // 4s since first bell, 2s since last -> still shown
    });
    expect(alertLabel()).toContain("has unread activity");
    act(() => {
      vi.advanceTimersByTime(1000); // 3s since the last bell -> cleared
    });
    expect(alertLabel()).not.toContain("has unread activity");
  });

  it("keeps the badge when focus switches to a different terminal before the 3s timer fires", () => {
    // Second terminal so switching active terminal is distinct from switching
    // to chat; the timer dependency includes activeTerminalId.
    window.localStorage.setItem(
      "ocode.ui.terminals.project.v1",
      JSON.stringify({
        version: 1,
        projects: {
          "/proj": {
            terminals: [
              { id: "term-1-1", title: "Terminal 1" },
              { id: "term-2-2", title: "Terminal 2" },
            ],
            activeId: "term-1-1",
          },
        },
      }),
    );
    renderFocused("terminal");
    expect(alertLabel()).toContain("has unread activity");
    act(() => {
      vi.advanceTimersByTime(1500);
    });
    // Switch active terminal to Terminal 2 (still focused on terminal kind).
    act(() => {
      fireEvent.click(screen.getByText("Terminal 2"));
    });
    act(() => {
      vi.advanceTimersByTime(3000);
    });
    // Timer was cancelled when activeTerminalId changed; badge on Terminal 1 remains.
    expect(alertLabel()).toContain("has unread activity");
  });

  it("truncates a long session title to one line with full title in tooltip", () => {
    projectFake.tabs = [
      { id: "long", projectPath: "/proj", title: "This is an extremely long session title that should wrap to two lines inside the pill", activeSubTab: "chat" },
    ];
    projectFake.activeTabId = "long";
    renderBar();
    const pill = screen.getByRole("tab", { name: /this is an extremely long/i });
    const titleSpan = within(pill).getByText(/this is an extremely long session title/i);
    // Single-line truncation: truncate (overflow-hidden + text-ellipsis + whitespace-nowrap)
    expect(titleSpan.className).toMatch(/truncate/);
    expect(titleSpan.className).toMatch(/whitespace-nowrap/);
    expect(titleSpan.className).not.toMatch(/break-words/);
    // Full title available via tooltip attribute
    expect(titleSpan.getAttribute("title")).toBe("This is an extremely long session title that should wrap to two lines inside the pill");
    // Pill renders correctly with long title (truncated, not overflowing)
    expect(pill).toBeInTheDocument();
  });

  it("never appends the running tool label to the session tab", () => {
    function BarWithLiveTool() {
      const dispatch = useChatDispatch();
      useEffect(() => {
        dispatch({ type: "SET_TURN_STATE", sessionId: "s1", turnActive: true });
        dispatch({ type: "LIVE_TOOL_START", sessionId: "s1", tool: "read", command: JSON.stringify({ command: "ls" }) });
      }, [dispatch]);
      return <UnifiedTabBar focusedKind="chat" onFocusKindChange={() => {}} />;
    }

    // Idle: no tool running → no badge.
    const idle = renderBar();
    const idlePill = screen.getByRole("tab", { name: /chat one/i });
    expect(idlePill.className).toMatch(/w-52/);
    expect(idlePill.className).toMatch(/overflow-hidden/);
    expect(idlePill.querySelector('[data-testid="tab-process"]')).toBeNull();
    idle.unmount();

    // Active tool call: still no badge, and the title is unchanged.
    render(
      <ChatProvider>
        <TerminalProvider>
          <BrowserTabsProvider>
            <BarWithLiveTool />
          </BrowserTabsProvider>
        </TerminalProvider>
      </ChatProvider>,
    );
    const activePill = screen.getByRole("tab", { name: /chat one/i });
    expect(activePill.className).toMatch(/w-52/);
    expect(activePill.className).toMatch(/overflow-hidden/);
    expect(activePill.querySelector('[data-testid="tab-process"]')).toBeNull();
    expect(within(activePill).getByText("Chat One")).toBeInTheDocument();
  });
  it("passes the host to closeSession for a remote project tab", async () => {
    const remoteProject = { path: "/srv/app", name: "app", host: "devbox" };
    projectFake = {
      state: { activeProject: { path: "/srv/app", name: "app" }, projects: [remoteProject] },
      tabs: [{ id: "s-remote", projectPath: "/srv/app", title: "Remote Chat", activeSubTab: "chat" }],
      activeTabId: "s-remote",
    };
    renderBar();
    // Close via the X button → confirm dialog
    fireEvent.click(screen.getByLabelText("Close Remote Chat"));
    expect(screen.getByText(/Close chat tab\?/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Close tab" }));
    // The host should have been passed to closeSession
    expect(api.closeSession).toHaveBeenCalledWith("s-remote", "devbox");
  });


});

describe("UnifiedTabBar session preview pill", () => {
  beforeEach(() => {
    projectDispatch.mockImplementation(applyFakeDispatch);
  });
  afterEach(() => {
    projectDispatch.mockReset();
  });

  it("renders the preview pill directly after its chat pill", () => {
    projectFake.tabs = [
      { id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat", previewOpen: true },
      { id: "s2", projectPath: "/proj", title: "Chat Two", activeSubTab: "chat" },
    ];
    renderBar();
    const labels = screen.getAllByRole("tab").map((t) => t.getAttribute("aria-label"));
    expect(labels).toEqual(["Chat One", "Preview", "Chat Two"]);
  });

  it("omits the preview pill when the session has no open preview", () => {
    renderBar();
    expect(screen.queryByRole("tab", { name: "Preview" })).toBeNull();
  });

  it("clicking the preview pill focuses it; clicking the chat pill returns to chat", () => {
    projectFake.tabs = [{ id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "chat", previewOpen: true }];
    const { onFocusKindChange, rerenderBar } = renderBar();

    fireEvent.click(screen.getByRole("tab", { name: "Preview" }));
    expect(onFocusKindChange).toHaveBeenCalledWith("chat");
    expect(projectDispatch).toHaveBeenCalledWith({ type: "SET_TAB_SUB_TAB", id: "s1", subTab: "preview" });
    rerenderBar();
    expect(screen.getByRole("tab", { name: "Preview" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tab", { name: "Chat One" })).toHaveAttribute("aria-selected", "false");

    fireEvent.click(screen.getByRole("tab", { name: "Chat One" }));
    expect(projectDispatch).toHaveBeenCalledWith({ type: "SET_TAB_SUB_TAB", id: "s1", subTab: "chat" });
    rerenderBar();
    expect(screen.getByRole("tab", { name: "Chat One" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tab", { name: "Preview" })).toHaveAttribute("aria-selected", "false");
  });

  it("closing the preview pill removes it without a confirmation dialog", () => {
    projectFake.tabs = [{ id: "s1", projectPath: "/proj", title: "Chat One", activeSubTab: "preview", previewOpen: true }];
    const { rerenderBar } = renderBar();

    fireEvent.click(screen.getByRole("button", { name: "Close Preview" }));
    expect(projectDispatch).toHaveBeenCalledWith({ type: "CLOSE_TAB_PREVIEW", id: "s1" });
    expect(screen.queryByRole("dialog")).toBeNull();
    rerenderBar();
    expect(screen.queryByRole("tab", { name: "Preview" })).toBeNull();
    expect(screen.getByRole("tab", { name: "Chat One" })).toHaveAttribute("aria-selected", "true");
  });

  it("the New preview tab button opens a preview for the active session", () => {
    const { onFocusKindChange } = renderBar();
    fireEvent.click(screen.getByRole("button", { name: "New preview tab" }));
    expect(onFocusKindChange).toHaveBeenCalledWith("chat");
    expect(projectDispatch).toHaveBeenCalledWith({ type: "SET_TAB_SUB_TAB", id: "s1", subTab: "preview" });
  });
});

