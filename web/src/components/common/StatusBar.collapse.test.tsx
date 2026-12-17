import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";
import StatusBar from "./StatusBar";
import { STATUS_BAR_COLLAPSED_STORAGE_KEY } from "./statusBarCollapse";

// StatusBar reads two stores and the speech provider; stub all three so the
// test drives only the collapse behavior.
const state: {
  spendingUSD: number;
  slice: {
    isStreaming: boolean;
    error: string | null;
    live: unknown[];
    tuiStatus: Record<string, unknown> | null;
    turnActive: boolean;
  };
} = {
  spendingUSD: 0,
  slice: { isStreaming: false, error: null, live: [], tuiStatus: null, turnActive: false },
};

vi.mock("../../stores/projectStore", () => ({
  // resolveSessionHost (useSessionHost.ts) imports this directly, so the
  // real implementation runs against the stub state in these tests.
  findTabForSession: () => undefined,
  // StatusBar now resolves the session's host for the workspace chip; an
  // unknown path must resolve to "no host", not throw.
  findProjectPathForTab: () => undefined,
  useProjectState: () => ({
    state: { activeProject: { name: "my-project", path: "/my-project" }, projects: [] },
    activeTabId: "session-1",
  }),
}));
vi.mock("../../stores/chatStore", () => ({
  useChatSelector: (sel: (s: unknown) => unknown) => sel(state),
  getSessionSlice: (s: typeof state) => s.slice,
  // StatusBar dispatches a folder pick through this; no test here picks one.
  useChatDispatch: () => vi.fn(),
  useChatStateRef: () => ({ current: state }),
}));
vi.mock("../../components/Speech/SpeechProvider", () => ({
  useSpeech: () => ({ toolbarVisible: false, toggleToolbar: vi.fn() }),
}));

// Phone layout is decided by useIsMobile (max-width: 767px). Mutable so one
// describe can flip it without affecting the desktop cases.
const viewport = vi.hoisted(() => ({ mobile: false }));
vi.mock("../../hooks/useIsMobile", () => ({ useIsMobile: () => viewport.mobile }));

const KEY = STATUS_BAR_COLLAPSED_STORAGE_KEY;

describe("StatusBar collapse", () => {
  beforeEach(() => {
    viewport.mobile = false;
    window.localStorage.removeItem(KEY);
    state.spendingUSD = 0;
    state.slice = { isStreaming: false, error: null, live: [], tuiStatus: null, turnActive: false };
  });

  it("renders expanded with both rows and the collapse toggle", () => {
    const { container } = render(<StatusBar />);

    // the project name label lives in the expanded action row
    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Collapse status bar" })).toBeInTheDocument();
    // row 2 (session/cwd/context details) is present
    expect(container.querySelectorAll("div > div").length).toBeGreaterThan(1);
  });

  it("keeps the collapse/expand toggle at the right edge in both states", () => {
    const { container } = render(<StatusBar />);

    // Expanded: the collapse chevron is the last control in the right cluster.
    const collapseBtn = screen.getByRole("button", { name: "Collapse status bar" });
    expect(collapseBtn.parentElement?.lastElementChild).toBe(collapseBtn);
    // The project name sits to the collapse button's left.
    expect(collapseBtn.previousElementSibling).toHaveTextContent("my-project");

    fireEvent.click(collapseBtn);

    // Collapsed: the trailing action group (cowork toggle + expand chevron) is
    // pushed to the far right of the slim row, with the chevron last.
    const expandBtn = screen.getByRole("button", { name: "Expand status bar" });
    const trailing = expandBtn.parentElement as HTMLElement;
    expect(trailing.className).toContain("ml-auto");
    expect(trailing.lastElementChild).toBe(expandBtn);
    expect(trailing.parentElement?.lastElementChild).toBe(trailing);
    // Regression: the collapse preference must survive the layout move.
    expect(window.localStorage.getItem(KEY)).toBe("true");
    // Still a single slim inner row.
    const root = container.firstChild as HTMLElement;
    expect(root.querySelectorAll(":scope > div")).toHaveLength(1);
  });

  it("keeps the cowork/sidebar toggle visible and clickable while collapsed", () => {
    const onCoworkToggle = vi.fn();
    render(<StatusBar onCoworkToggle={onCoworkToggle} />);

    fireEvent.click(screen.getByRole("button", { name: "Collapse status bar" }));

    // The slim row is the ONLY trigger left, so the toggle must survive it.
    const toggle = screen.getByRole("button", { name: "Toggle cowork panel" });
    expect(toggle).toBeInTheDocument();
    // It shares the trailing group with the expand chevron (chevron last).
    const expandBtn = screen.getByRole("button", { name: "Expand status bar" });
    expect(toggle.parentElement).toBe(expandBtn.parentElement);

    fireEvent.click(toggle);
    expect(onCoworkToggle).toHaveBeenCalledTimes(1);
  });

  it("renders no cowork toggle in the slim row when no handler is provided", () => {
    render(<StatusBar />);

    fireEvent.click(screen.getByRole("button", { name: "Collapse status bar" }));

    expect(
      screen.queryByRole("button", { name: "Toggle cowork panel" }),
    ).not.toBeInTheDocument();
  });

  it("collapses to a slim row that keeps the working indicator and hides the details", () => {
    state.slice = {
      isStreaming: true,
      error: null,
      live: [],
      tuiStatus: { llm_running: true },
      turnActive: false,
    };
    const { container } = render(<StatusBar />);

    fireEvent.click(screen.getByRole("button", { name: "Collapse status bar" }));

    // details gone, expand toggle present, preference persisted
    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Expand status bar" })).toBeInTheDocument();
    expect(window.localStorage.getItem(KEY)).toBe("true");

    // the single synchronized working signal survives collapsing
    expect(screen.getByTitle("Agent running status")).toHaveTextContent("⟳ llm");
    // collapsed bar is one slim row (root + a single inner group), slimmer
    // than the expanded py-1.5 two-row container
    const root = container.firstChild as HTMLElement;
    expect(root.className).toContain("py-1");
    expect(root.className).not.toContain("py-1.5");
    expect(root.querySelectorAll(":scope > div")).toHaveLength(1);
  });

  it("keeps the error visible while collapsed", () => {
    state.slice = {
      isStreaming: false,
      error: "provider exploded",
      live: [],
      tuiStatus: null,
      turnActive: false,
    };
    render(<StatusBar />);

    fireEvent.click(screen.getByRole("button", { name: "Collapse status bar" }));

    expect(screen.getByText("provider exploded")).toBeInTheDocument();
  });

  it("starts collapsed when the stored preference says so", () => {
    window.localStorage.setItem(KEY, "true");
    render(<StatusBar />);

    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Expand status bar" })).toBeInTheDocument();
  });

  it("re-expands on toggle and persists false", () => {
    window.localStorage.setItem(KEY, "true");
    render(<StatusBar />);

    fireEvent.click(screen.getByRole("button", { name: "Expand status bar" }));

    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(window.localStorage.getItem(KEY)).toBe("false");
  });

  it("follows a cross-window storage event", () => {
    render(<StatusBar />);
    expect(screen.getByText("my-project")).toBeInTheDocument();

    // storage events land outside React's event system — flush inside act
    act(() => {
      window.dispatchEvent(new StorageEvent("storage", { key: KEY, newValue: "true" }));
    });

    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Expand status bar" })).toBeInTheDocument();
  });
});

describe("StatusBar on phones", () => {
  beforeEach(() => {
    viewport.mobile = true;
    window.localStorage.removeItem(KEY);
    state.spendingUSD = 0;
    state.slice = { isStreaming: false, error: null, live: [], tuiStatus: null, turnActive: false };
  });
  afterEach(() => {
    viewport.mobile = false;
  });

  it("starts on the slim row when the viewport is <=767px, even though the desktop preference is expanded", () => {
    render(<StatusBar />);

    // The slim row still shows the project name; detail rows are gone.
    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Expand status bar" })).toBeInTheDocument();
    // ...and the short viewport did NOT overwrite the desktop preference.
    expect(window.localStorage.getItem(KEY)).toBeNull();
  });

  it("shows the cowork/sidebar toggle on the phone slim row", () => {
    const onCoworkToggle = vi.fn();
    render(<StatusBar onCoworkToggle={onCoworkToggle} />);

    // Phones start slim, so this is the default state a phone user sees.
    const toggle = screen.getByRole("button", { name: "Toggle cowork panel" });
    expect(toggle).toBeInTheDocument();

    fireEvent.click(toggle);
    expect(onCoworkToggle).toHaveBeenCalledTimes(1);
  });

  it("expands on demand from the slim row without persisting the phone choice", () => {
    render(<StatusBar />);

    fireEvent.click(screen.getByRole("button", { name: "Expand status bar" }));

    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Collapse status bar" })).toBeInTheDocument();
    // Re-collapsing on a phone must not write the desktop preference either.
    fireEvent.click(screen.getByRole("button", { name: "Collapse status bar" }));
    expect(screen.getByText("my-project")).toBeInTheDocument();
    expect(window.localStorage.getItem(KEY)).toBeNull();
  });
});
