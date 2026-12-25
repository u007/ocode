// App-level wiring for the Models view: the entry button beside Pulse switches
// the global view, the view is not persisted per project, and the view itself
// is only mounted while it is active. ModelsView's own behaviour is covered by
// components/Models/*.test.tsx, so its body is replaced with a probe here.
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, it, expect, vi, beforeAll, beforeEach } from "vitest";
import { MemoryRouter } from "react-router-dom";

beforeAll(() => {
  // jsdom has neither of these; the shell (panels, resize handles) needs them.
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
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

const appApi = vi.hoisted(() => ({
  listProjects: vi.fn(),
  getCurrentProject: vi.fn(),
  listProjectSessions: vi.fn(),
  listGroups: vi.fn(),
  getSpending: vi.fn(),
  getSyncStatus: vi.fn(),
}));

vi.mock("./api/client", () => {
  const impl: Record<string, unknown> = {
    listProjects: appApi.listProjects,
    getCurrentProject: appApi.getCurrentProject,
    listProjectSessions: appApi.listProjectSessions,
    listGroups: appApi.listGroups,
    getSpending: appApi.getSpending,
    getSyncStatus: appApi.getSyncStatus,
  };
  const api = new Proxy({} as Record<string, unknown>, {
    get: (target, prop: string) => {
      if (!(prop in target)) target[prop] = impl[prop] ?? vi.fn(async () => ({}));
      return target[prop];
    },
  });
  return {
    api,
    authHeaders: () => ({}),
    authToken: () => null,
    isRemoteSession: () => false,
    apiPath: (p: string) => p,
    apiWsPath: (p: string) => `ws://localhost${p}`,
    authedFetch: vi.fn(async () => new Response("{}")),
    isPortMapsAvailable: vi.fn(async () => false),
    getBrowseBase: vi.fn(async () => "http://browse.test"),
    mintBrowseGrant: vi.fn(async () => "G1"),
    revokeBrowseSession: vi.fn(async () => {}),
    browseSrc: () => "",
  };
});

vi.mock("./lib/eventBus", () => ({
  eventBus: {
    on: () => () => {},
    onReconnect: () => () => {},
    emit: () => {},
    start: () => {},
    stop: () => {},
    setProjects: () => {},
    onHostsChange: () => () => {},
    currentHosts: () => [],
    setHosts: () => {},
  },
}));

vi.mock("./components/Models/ModelsView", () => ({
  ModelsView: () => <div data-testid="models-probe" />,
}));

vi.mock("./components/Chat/ChatInput", () => ({ default: () => null }));
vi.mock("./components/Preview/PreviewHost", () => ({ default: () => null }));
vi.mock("./components/Browser/BrowserPanel", () => ({ BrowserPanel: () => null }));
vi.mock("./components/Chat/ChatPanel", () => ({ default: () => null }));
vi.mock("./components/Chat/AgentPreview", () => ({ default: () => null }));
vi.mock("./components/common/StatusBar", () => ({ default: () => null }));
vi.mock("./components/Status/StatusPanel", () => ({ default: () => null }));
vi.mock("./components/common/CommandPalette", () => ({ default: () => null }));
vi.mock("./components/Git/GitPanel", () => ({ default: () => null }));
vi.mock("./components/Changes/ChangesPanel", () => ({ default: () => null }));
vi.mock("./components/Files/FileTree", () => ({ default: () => null }));
vi.mock("./components/Logs/LogPanel", () => ({ default: () => null }));
vi.mock("./components/Terminal/TerminalTabs", () => ({ default: () => null }));
vi.mock("./components/Assets/AssetsPanel", () => ({ default: () => null }));
vi.mock("./components/Cron/CronPanel", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionDialog", () => ({ default: () => null }));
vi.mock("./components/Layout/ModelDialog", () => ({ default: () => null }));
vi.mock("./components/Chat/PermissionDialog", () => ({ default: () => null }));
vi.mock("./components/Chat/QuestionDialog", () => ({ default: () => null }));
vi.mock("./components/Settings/SettingsPanel", () => ({ default: () => null }));
vi.mock("./components/Layout/EditorTabBar", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionSubTabs", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionTabSync", () => ({ default: () => null }));
vi.mock("./components/Layout/CoworkSidebar", () => ({ default: () => null }));
vi.mock("./components/Files/FilePicker", () => ({ default: () => null }));
vi.mock("./components/Files/ConfirmCloseDialog", () => ({ default: () => null }));
vi.mock("./pages/SessionPage", () => ({ default: () => null }));
vi.mock("./lib/debug/frontendMemoryReporter", () => ({ default: () => null }));
vi.mock("./components/common/ErrorBoundary", () => ({
  default: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

import App from "./App";

const PROJECT_A = { path: "/proj-a", name: "proj-a" };
const VIEW_STATE_KEY = "ocode.ui.view-state.v1";

beforeEach(() => {
  window.localStorage.clear();
  appApi.listProjects.mockReset().mockResolvedValue([PROJECT_A]);
  appApi.getCurrentProject.mockReset().mockResolvedValue({ project: PROJECT_A });
  appApi.listProjectSessions.mockReset().mockResolvedValue([]);
  appApi.listGroups.mockReset().mockResolvedValue([]);
  appApi.getSpending.mockReset().mockResolvedValue({ spending_usd: 0 });
  appApi.getSyncStatus.mockReset().mockResolvedValue({
    loggedIn: false,
    config: { version: 0, syncedAt: "2026-01-01T00:00:00Z", synced: false },
    auth: { version: 0, syncedAt: "2026-01-01T00:00:00Z", synced: false },
    authProfiles: { version: 0, syncedAt: "2026-01-01T00:00:00Z", synced: false },
  });
});

function renderApp() {
  return render(
    <MemoryRouter>
      <App />
    </MemoryRouter>,
  );
}

function activeView(): string | null {
  return document.querySelector("main")?.getAttribute("data-active-view") ?? null;
}

describe("App Models view entry", () => {
  it("shows the Models button in the header even with no Pulse activity", async () => {
    renderApp();
    await waitFor(() => expect(appApi.listProjects).toHaveBeenCalled());
    expect(await screen.findByRole("button", { name: "Models" })).toBeInTheDocument();
    expect(screen.queryByTestId("models-probe")).toBeNull();
  });

  it("opens the Models view from its entry button and mounts it only while active", async () => {
    renderApp();
    await waitFor(() => expect(appApi.listProjects).toHaveBeenCalled());

    fireEvent.click(await screen.findByRole("button", { name: "Models" }));

    await waitFor(() => expect(activeView()).toBe("models"));
    expect(screen.getByTestId("models-probe")).toBeInTheDocument();
  });

  it("does not persist the Models view per project", async () => {
    renderApp();
    await waitFor(() => expect(appApi.listProjects).toHaveBeenCalled());

    fireEvent.click(await screen.findByRole("button", { name: "Models" }));
    await waitFor(() => expect(activeView()).toBe("models"));

    // Give the debounced persist effect time to run; it must skip "models".
    await new Promise((resolve) => setTimeout(resolve, 400));
    const stored = window.localStorage.getItem(VIEW_STATE_KEY);
    expect(stored ?? "").not.toContain("models");
  });
});
