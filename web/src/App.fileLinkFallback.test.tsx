// App-level wiring for the "file link did not resolve" fallback: dispatching
// `ocode:open-file` for a path with no on-disk file must open the quick file
// lookup (Ctrl/Cmd+P) seeded with the link's basename, instead of silently
// doing nothing. All heavy children are stubbed, mirroring
// App.previewActivation.test.tsx; only the FilePicker is captured.
import { render, act, waitFor } from "@testing-library/react";
import { describe, it, expect, vi, beforeAll, beforeEach } from "vitest";
import { MemoryRouter } from "react-router-dom";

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

const appApi = vi.hoisted(() => ({
  listProjects: vi.fn(),
  getCurrentProject: vi.fn(),
  listProjectSessions: vi.fn(),
  listGroups: vi.fn(),
  getSpending: vi.fn(),
}));

vi.mock("./api/client", () => {
  const impl: Record<string, unknown> = {
    listProjects: appApi.listProjects,
    getCurrentProject: appApi.getCurrentProject,
    listProjectSessions: appApi.listProjectSessions,
    listGroups: appApi.listGroups,
    getSpending: appApi.getSpending,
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

const picker = vi.hoisted(() => ({ open: false, initialQuery: undefined as string | undefined }));
vi.mock("./components/Files/FilePicker", () => ({
  default: ({ open, initialQuery }: { open: boolean; initialQuery?: string }) => {
    picker.open = open;
    picker.initialQuery = initialQuery;
    return null;
  },
}));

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
vi.mock("./components/Layout/ProjectSidebar", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionSubTabs", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionTabSync", () => ({ default: () => null }));
vi.mock("./components/Layout/CoworkSidebar", () => ({ default: () => null }));
vi.mock("./components/Layout/TopTabs", () => ({ default: () => null }));
vi.mock("./components/Files/ConfirmCloseDialog", () => ({ default: () => null }));
vi.mock("./components/Preview/PreviewHost", () => ({ default: () => null }));
vi.mock("./components/Preview/PreviewTabPage", () => ({ default: () => null }));
vi.mock("./pages/SessionPage", () => ({ default: () => null }));
vi.mock("./lib/debug/frontendMemoryReporter", () => ({ default: () => null }));
vi.mock("./components/common/ErrorBoundary", () => ({
  default: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

import App from "./App";
import { OPEN_FILE_EVENT } from "./lib/fileLinks";

beforeEach(() => {
  window.localStorage.clear();
  picker.open = false;
  picker.initialQuery = undefined;
  appApi.listProjects.mockReset().mockResolvedValue([{ path: "/proj", name: "proj" }]);
  appApi.getCurrentProject.mockReset().mockResolvedValue({ project: { path: "/proj", name: "proj" } });
  appApi.listProjectSessions.mockReset().mockResolvedValue([]);
  appApi.listGroups.mockReset().mockResolvedValue([]);
  appApi.getSpending.mockReset().mockResolvedValue({ spending_usd: 0 });
  // Every file read fails — the linked path is not in the project.
  vi.stubGlobal("fetch", vi.fn(async () => new Response("", { status: 404 })));
});

describe("App file-link fallback", () => {
  it("opens the quick file lookup seeded with the basename when the link does not resolve", async () => {
    render(
      <MemoryRouter>
        <App />
      </MemoryRouter>,
    );

    await act(async () => {
      window.dispatchEvent(
        new CustomEvent(OPEN_FILE_EVENT, { detail: { path: "src/gone/Widget.tsx", line: 3 } }),
      );
    });

    await waitFor(() => expect(picker.open).toBe(true));
    expect(picker.initialQuery).toBe("Widget.tsx");
  });
});

describe("App file-link preview-first", () => {
  // When the linked file resolves, openFileAndShow switches the session to its
  // Preview sub-tab and dispatches `ocode:open-preview` (tagged source "chat",
  // carrying the resolved `host` as projectHost) instead of jumping to the
  // Files tab. The unresolved-file quick picker must not open.
  it("dispatches an in-session preview instead of the Files tab when the file resolves", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: unknown) => {
        if (String(url).includes("/api/files/content")) {
          return new Response(
            JSON.stringify({ content: "hello", is_binary: false }),
            { status: 200 },
          );
        }
        return new Response("", { status: 404 });
      }),
    );

    const dispatchSpy = vi.spyOn(window, "dispatchEvent");

    render(<MemoryRouter><App /></MemoryRouter>);

    await act(async () => {
      window.dispatchEvent(
        new CustomEvent(OPEN_FILE_EVENT, {
          detail: { path: "docs/spec.md", line: 3, projectRoot: "/proj" },
        }),
      );
    });

    const preview = dispatchSpy.mock.calls.find(
      ([e]) => (e as CustomEvent).type === "ocode:open-preview",
    );
    expect(preview).toBeDefined();
    const detail = ((preview as [CustomEvent])[0] as CustomEvent).detail;
    expect(detail.path).toBe("docs/spec.md");
    expect(detail.kind).toBe("markdown");
    expect(detail.page).toBe(1);
    expect(detail.projectRoot).toBe("/proj");
    // `host` is resolved from the active project (absent in this unit test),
    // so projectHost is undefined here — the wiring `dispatchOpenPreview(…,
    // projectRoot, host, line, "chat")` is verified by the call site itself.
    expect(detail.projectHost).toBeUndefined();
    expect(detail.line).toBe(3);
    expect(detail.source).toBe("chat");
    // The file resolved, so the unresolved-file quick picker must not open.
    expect(picker.open).toBe(false);

    dispatchSpy.mockRestore();
  });
});
