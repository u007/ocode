// App-level coverage for the file-grant loader's host-switch guard (the
// `grantHost` effect in App.tsx). When the active host changes while a grant
// list is still in flight, the superseded host's late response must not land
// on the new host's granted roots.
//
// Heavy children are stubbed as in App.editorTabScope.test.tsx. The project
// sidebar is replaced by a button that selects host B through the real
// project store, and the editor tab bar is replaced by a probe of the tabs
// App makes visible. Grant visibility is the only thing that can show a tab
// rooted at /a or /b, since neither root is an active project path.
import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeAll, beforeEach } from "vitest";
import { useEffect } from "react";
import { MemoryRouter } from "react-router-dom";
import { useProjectState } from "./stores/projectStore";
import type { Project } from "./api/types";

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

const projects = vi.hoisted(() => ({
  A: { path: "/proj-a", name: "proj-a", host: "a-host" } as Project,
  B: { path: "/proj-b", name: "proj-b", host: "b-host" } as Project,
}));

const tabs = vi.hoisted(() => {
  const base = {
    diffVersion: 0,
    externalChange: false,
    includeInContext: true,
    baseHash: "",
    content: "",
    originalContent: "",
    isBinary: false,
    isDirty: false,
  };
  const A = { ...base, id: "editor-/a::/a/a.ts", path: "/a/a.ts", projectRoot: "/a" };
  const B = { ...base, id: "editor-/b::/b/b.ts", path: "/b/b.ts", projectRoot: "/b" };
  return { A, B, list: [A, B] };
});

// Every listFileGrants(host) call for a real host gets a deferred, so the test
// decides which response arrives first. The boot call with no host (before a
// project is active) resolves at once and never races anything.
const grantCalls = vi.hoisted(() => [] as Array<{ host: string; resolve: (res: { roots: string[] }) => void }>);
const tabBar = vi.hoisted(() => ({ paths: [] as string[], mounts: 0 }));

const appApi = vi.hoisted(() => ({
  listProjects: vi.fn(),
  getCurrentProject: vi.fn(),
  listProjectSessions: vi.fn(),
  listGroups: vi.fn(),
  getSpending: vi.fn(),
  listFileGrants: vi.fn(),
}));

vi.mock("./api/client", () => {
  const impl: Record<string, unknown> = {
    listProjects: appApi.listProjects,
    getCurrentProject: appApi.getCurrentProject,
    listProjectSessions: appApi.listProjectSessions,
    listGroups: appApi.listGroups,
    getSpending: appApi.getSpending,
    listFileGrants: appApi.listFileGrants,
  };
  const api = new Proxy({} as Record<string, unknown>, {
    get: (target, prop: string) => {
      if (!(prop in target)) target[prop] = (impl[prop] as unknown) ?? vi.fn(async () => ({}));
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

vi.mock("./lib/eventBus", () => ({
  eventBus: { on: () => () => {}, onReconnect: () => () => {}, emit: () => {}, start: () => {}, stop: () => {}, setProjects: () => {}, onHostsChange: () => () => {}, currentHosts: () => [], setHosts: () => {} },
}));

vi.mock("./hooks/useEditorTabs", () => ({
  useEditorTabs: () => ({
    editorTabs: tabs.list,
    activeEditorTabId: null,
    setActiveEditorTabId: vi.fn(),
    handleOpenFile: vi.fn(async () => {}),
    handleEditorChange: vi.fn(),
    handleSelectionChange: vi.fn(),
    activeEditorContext: null,
    requestCloseTab: vi.fn(),
    toggleIncludeInContext: vi.fn(),
    closeTabsForPaths: vi.fn(),
    renameTabPath: vi.fn(),
    pendingClose: null,
    confirmSaveAndClose: vi.fn(async () => {}),
    confirmDiscardAndClose: vi.fn(),
    cancelClose: vi.fn(),
    saveError: null,
    saveEditorTab: vi.fn(async () => {}),
    forceSaveEditorTab: vi.fn(async () => {}),
    reloadTabFromDisk: vi.fn(async () => {}),
    dismissExternalChange: vi.fn(),
  }),
}));

// Stand-in for the project sidebar: one button that switches the active
// project to host B through the real store action.
vi.mock("./components/Layout/ProjectSidebar", () => ({
  default: function SidebarStub() {
    const { selectProject } = useProjectState();
    return (
      <button type="button" onClick={() => void selectProject(projects.B)}>
        switch to host B
      </button>
    );
  },
}));

vi.mock("./components/Layout/EditorTabBar", () => ({
  default: ({ editorTabs }: { editorTabs: Array<{ path: string }> }) => {
    tabBar.paths = editorTabs.map((t) => t.path);
    // Counts mounts. A child remounts whenever an ancestor does, so one mount
    // across the switch proves the grant effect's component stayed live.
    useEffect(() => {
      tabBar.mounts += 1;
    }, []);
    return <div data-testid="editor-tab-bar" />;
  },
}));

vi.mock("./components/Files/FileTree", () => ({ default: () => null }));
vi.mock("./components/Files/FileTabContent", () => ({ default: () => null }));
vi.mock("./components/Browser/BrowserPanel", () => ({ BrowserPanel: () => null }));
vi.mock("./components/Chat/ChatPanel", () => ({ default: () => null }));
vi.mock("./components/Chat/AgentPreview", () => ({ default: () => null }));
vi.mock("./components/Agents/AgentsPanel", () => ({ default: () => null }));
vi.mock("./components/Chat/ChatInput", () => ({ default: () => null }));
vi.mock("./components/common/StatusBar", () => ({ default: () => null }));
vi.mock("./components/Status/StatusPanel", () => ({ default: () => null }));
vi.mock("./components/common/CommandPalette", () => ({ default: () => null }));
vi.mock("./components/Git/GitPanel", () => ({ default: () => null }));
vi.mock("./components/Changes/ChangesPanel", () => ({ default: () => null }));
vi.mock("./components/Logs/LogPanel", () => ({ default: () => null }));
vi.mock("./components/Terminal/TerminalTabs", () => ({ default: () => null }));
vi.mock("./components/Assets/AssetsPanel", () => ({ default: () => null }));
vi.mock("./components/Cron/CronPanel", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionDialog", () => ({ default: () => null }));
vi.mock("./components/Layout/ModelDialog", () => ({ default: () => null }));
vi.mock("./components/Chat/PermissionDialog", () => ({ default: () => null }));
vi.mock("./components/Chat/QuestionDialog", () => ({ default: () => null }));
vi.mock("./components/Settings/SettingsPanel", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionTabSync", () => ({ default: () => null }));
vi.mock("./components/Layout/CoworkSidebar", () => ({ default: () => null }));
vi.mock("./components/Layout/TopTabs", () => ({ default: () => null }));
vi.mock("./components/Files/FilePicker", () => ({ default: () => null }));
vi.mock("./components/Files/ConfirmCloseDialog", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionSubTabs", () => ({ default: () => null }));
vi.mock("./pages/SessionPage", () => ({ default: () => null }));
vi.mock("./lib/debug/frontendMemoryReporter", () => ({ default: () => null }));
vi.mock("./components/common/ErrorBoundary", () => ({
  default: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

import App from "./App";

function pendingGrantFor(host: string) {
  return grantCalls.find((c) => c.host === host);
}

/** Lets every queued promise callback (the grant `.then`) run before asserting. */
const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

beforeEach(() => {
  window.localStorage.clear();
  grantCalls.length = 0;
  tabBar.paths = [];
  tabBar.mounts = 0;
  appApi.listProjects.mockReset().mockResolvedValue([projects.A, projects.B]);
  // Boot selects host A, so the grant loader starts for "a-host".
  appApi.getCurrentProject.mockReset().mockResolvedValue({ project: projects.A });
  appApi.listProjectSessions.mockReset().mockResolvedValue([]);
  appApi.listGroups.mockReset().mockResolvedValue([]);
  appApi.getSpending.mockReset().mockResolvedValue({ spending_usd: 0 });
  appApi.listFileGrants.mockReset().mockImplementation((host?: string) => {
    if (host === undefined) return Promise.resolve({ roots: [] });
    return new Promise((resolve) => grantCalls.push({ host, resolve }));
  });
});

describe("file-grant loader across a host switch", () => {
  it("ignores the old host's grant response when it arrives after the new host's", async () => {
    render(
      <MemoryRouter>
        <App />
      </MemoryRouter>,
    );

    // Boot selects host A; its grant list is in flight.
    await waitFor(() => expect(pendingGrantFor("a-host")).toBeDefined());

    // Switch to host B. A's effect run is cleaned up (cancelled = true) while
    // A's request is still pending.
    fireEvent.click(screen.getByRole("button", { name: "switch to host B" }));
    await waitFor(() => expect(pendingGrantFor("b-host")).toBeDefined());
    // The grant effect's component is still the same live instance.
    expect(tabBar.mounts).toBe(1);

    // B answers first and grants /b. The /b tab is visible only through that grant.
    await act(async () => {
      pendingGrantFor("b-host")!.resolve({ roots: ["/b"] });
      await flush();
    });
    await waitFor(() => expect(tabBar.paths).toEqual(["/b/b.ts"]));

    // A answers late with /a. Its run was superseded, so the response is dropped.
    await act(async () => {
      pendingGrantFor("a-host")!.resolve({ roots: ["/a"] });
      await flush();
    });

    expect(tabBar.paths).toEqual(["/b/b.ts"]);
    expect(tabBar.paths).not.toContain("/a/a.ts");
  });
});
