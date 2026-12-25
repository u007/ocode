// App-level wiring: the Mobile top-level tab switches activeView to "mobile"
// and App renders MobilePanel for it (unsupported card in jsdom, which has no
// WebCodecs). Heavy children are stubbed like App.browser.test; TopTabs and
// MobilePanel stay real.
import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, it, expect, vi, beforeAll, beforeEach } from "vitest";
import { MemoryRouter } from "react-router-dom";

const appApi = vi.hoisted(() => ({
  listProjects: vi.fn(),
  getCurrentProject: vi.fn(),
  listProjectSessions: vi.fn(),
  listGroups: vi.fn(),
  getSpending: vi.fn(),
}));

beforeAll(() => {
  class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  vi.stubGlobal("ResizeObserver", ResizeObserverStub);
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

vi.mock("../../api/client", () => {
  const impl: Record<string, unknown> = {
    listProjects: appApi.listProjects,
    getCurrentProject: appApi.getCurrentProject,
    listProjectSessions: appApi.listProjectSessions,
    listGroups: appApi.listGroups,
    getSpending: appApi.getSpending,
  };
  const api = new Proxy({} as Record<string, unknown>, {
    get: (target, prop: string) => {
      if (!(prop in target)) {
        target[prop] = impl[prop] ?? vi.fn(async () => ({}));
      }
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
    getBrowseBase: vi.fn(async () => "http://browse.test"),
    mintBrowseGrant: vi.fn(async () => "G1"),
    revokeBrowseSession: vi.fn(async () => {}),
    browseSrc: (base: string, grant: string | null, key: string) =>
      `${base}/b/${key}/${grant ? "g" : "n"}`,
  };
});

vi.mock("../../lib/eventBus", () => ({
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

vi.mock("../../components/Layout/SyncStatusWidget", () => ({ default: () => null }));
vi.mock("../../components/Layout/PortMapsWidget", () => ({ default: () => null }));
vi.mock("../../components/Pulse/PulseAssistantWindow", () => ({
  default: () => null,
  AssistantToggleButton: () => null,
  PulseAssistantWindow: () => null,
  usePulseAssistantHotkey: () => {},
}));

vi.mock("../../components/Browser/BrowserPanel", () => ({
  BrowserPanel: () => <div data-testid="browser-panel" />,
}));
vi.mock("../../components/Chat/ChatPanel", () => ({ default: () => <div data-testid="chat-panel" /> }));
vi.mock("../../components/Chat/AgentPreview", () => ({ default: () => null }));
vi.mock("../../components/Agents/AgentsPanel", () => ({ default: () => null }));
vi.mock("../../components/Chat/ChatInput", () => ({ default: () => null }));
vi.mock("../../components/common/StatusBar", () => ({ default: () => null }));
vi.mock("../../components/Status/StatusPanel", () => ({ default: () => null }));
vi.mock("../../components/common/CommandPalette", () => ({ default: () => null }));
vi.mock("../../components/Git/GitPanel", () => ({ default: () => null }));
vi.mock("../../components/Changes/ChangesPanel", () => ({ default: () => null }));
vi.mock("../../components/Files/FileTree", () => ({ default: () => null }));
vi.mock("../../components/Files/FileEditor", () => ({ default: () => null }));
vi.mock("../../components/Logs/LogPanel", () => ({ default: () => null }));
vi.mock("../../components/Terminal/TerminalTabs", () => ({
  default: () => <div data-testid="terminal-tabs" />,
}));
vi.mock("../../components/Assets/AssetsPanel", () => ({ default: () => null }));
vi.mock("../../components/Cron/CronPanel", () => ({ default: () => null }));
vi.mock("../../components/Layout/SessionDialog", () => ({ default: () => null }));
vi.mock("../../components/Layout/ModelDialog", () => ({ default: () => null }));
vi.mock("../../components/Chat/PermissionDialog", () => ({ default: () => null }));
vi.mock("../../components/Chat/QuestionDialog", () => ({ default: () => null }));
vi.mock("../../components/Settings/SettingsPanel", () => ({ default: () => null }));
vi.mock("../../components/Layout/EditorTabBar", () => ({ default: () => null }));
vi.mock("../../components/Layout/ProjectSidebar", () => ({ default: () => null }));
vi.mock("../../components/Layout/SessionSubTabs", () => ({ default: () => null }));
vi.mock("../../components/Layout/SessionTabSync", () => ({ default: () => null }));
vi.mock("../../components/Layout/CoworkSidebar", () => ({ default: () => null }));
vi.mock("../../components/Files/FilePicker", () => ({ default: () => null }));
vi.mock("../../components/Files/ConfirmCloseDialog", () => ({ default: () => null }));
vi.mock("../../pages/SessionPage", () => ({ default: () => null }));
vi.mock("../../lib/debug/frontendMemoryReporter", () => ({ default: () => null }));
vi.mock("../../components/common/ErrorBoundary", () => ({
  default: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

import App from "../../App";

function renderApp() {
  return render(
    <MemoryRouter>
      <App />
    </MemoryRouter>,
  );
}

beforeEach(() => {
  window.localStorage.clear();
  appApi.listProjects.mockReset().mockResolvedValue([{ path: "/proj", name: "proj" }]);
  appApi.getCurrentProject.mockReset().mockResolvedValue({ project: { path: "/proj", name: "proj" } });
  appApi.listProjectSessions.mockReset().mockResolvedValue([]);
  appApi.listGroups.mockReset().mockResolvedValue([]);
  appApi.getSpending.mockReset().mockResolvedValue({ spending_usd: 0 });
  // jsdom has no WebCodecs: MobilePanel must show its explicit unsupported state.
  Object.defineProperty(window, "VideoDecoder", { configurable: true, writable: true, value: undefined });
});

describe("App Mobile view wiring", () => {
  it("renders MobilePanel when the Mobile top-level tab is selected", async () => {
    renderApp();
    const mobileTab = await screen.findByRole("tab", { name: /Mobile/ });
    expect(mobileTab).toBeInTheDocument();
    act(() => {
      fireEvent.mouseDown(mobileTab, { button: 0, ctrlKey: false });
    });
    expect(await screen.findByTestId("mobile-unsupported")).toBeInTheDocument();
  });
});
