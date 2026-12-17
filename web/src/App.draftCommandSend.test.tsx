// A slash command sent from a `new-*` draft ("Start chat here" + /review) must
// create the session exactly as a typed first message does: same model and
// permission-mode picks, and the tab's chatFolder on the create request. Heavy
// children are stubbed, mirroring App.continueInterrupted.test.tsx; the
// FileTree stub exposes the "Start chat here" callback and the ChatPanel stub
// exposes the command send (onContinueInterrupted runs sendCommandToSession).
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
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
  sendMessage: vi.fn(),
  chat: vi.fn(),
}));

vi.mock("./api/client", () => {
  const impl: Record<string, unknown> = {
    listProjects: appApi.listProjects,
    getCurrentProject: appApi.getCurrentProject,
    listProjectSessions: appApi.listProjectSessions,
    listGroups: appApi.listGroups,
    getSpending: appApi.getSpending,
    sendMessage: appApi.sendMessage,
    chat: appApi.chat,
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

// FileTree stub: a button that starts a chat in /proj/sub, as the tree's
// "Start chat here" menu item does.
vi.mock("./components/Files/FileTree", () => ({
  default: (props: { onStartChatHere?: (folder: string) => void }) => (
    <button type="button" data-testid="start-chat-here" onClick={() => props.onStartChatHere?.("/proj/sub")}>
      start
    </button>
  ),
}));

// ChatPanel stub: records the session it is showing, sets the draft's
// permission mode through the real chat store, and sends "/review" through
// the same onContinueInterrupted -> sendCommandToSession path a command uses.
vi.mock("./components/Chat/ChatPanel", async () => {
  const { useChatDispatch } = await import("./stores/chatStore");
  const panel = { sessionId: null as string | null };
  return {
    default: function ChatPanelStub(props: {
      sessionId: string;
      onContinueInterrupted?: (sessionId: string) => void;
    }) {
      const dispatch = useChatDispatch();
      panel.sessionId = props.sessionId;
      (globalThis as { __chatPanel?: typeof panel }).__chatPanel = panel;
      return (
        <div data-testid="chat-panel">
          <button
            type="button"
            data-testid="set-permission"
            onClick={() => dispatch({ type: "SET_SESSION_PERMISSION_MODE", sessionId: props.sessionId, mode: "plan" })}
          >
            perm
          </button>
          <button type="button" data-testid="send-command" onClick={() => props.onContinueInterrupted?.(props.sessionId)}>
            send
          </button>
        </div>
      );
    },
  };
});

vi.mock("./components/Preview/PreviewHost", () => ({ default: () => null }));
vi.mock("./components/Browser/BrowserPanel", () => ({ BrowserPanel: () => null }));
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
vi.mock("./components/Layout/EditorTabBar", () => ({ default: () => null }));
vi.mock("./components/Layout/ProjectSidebar", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionSubTabs", () => ({ default: () => null }));
vi.mock("./components/Layout/SessionTabSync", () => ({ default: () => null }));
vi.mock("./components/Layout/CoworkSidebar", () => ({ default: () => null }));
vi.mock("./components/Layout/TopTabs", () => ({ default: () => null }));
vi.mock("./components/Files/FilePicker", () => ({ default: () => null }));
vi.mock("./components/Files/ConfirmCloseDialog", () => ({ default: () => null }));
vi.mock("./pages/SessionPage", () => ({ default: () => null }));
vi.mock("./lib/debug/frontendMemoryReporter", () => ({ default: () => null }));
vi.mock("./components/common/ErrorBoundary", () => ({
  default: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

import App from "./App";

beforeEach(() => {
  window.localStorage.clear();
  appApi.listProjects.mockReset().mockResolvedValue([{ path: "/proj", name: "proj" }]);
  appApi.getCurrentProject.mockReset().mockResolvedValue({ project: { path: "/proj", name: "proj" } });
  appApi.listProjectSessions.mockReset().mockResolvedValue([]);
  appApi.listGroups.mockReset().mockResolvedValue([]);
  appApi.getSpending.mockReset().mockResolvedValue({ spending_usd: 0 });
  appApi.sendMessage.mockReset().mockResolvedValue({});
  appApi.chat.mockReset().mockResolvedValue({ sessionId: "ses_from_draft" });
});

describe("App draft slash-command send", () => {
  it("creates the session with the draft's permission mode and chatFolder", async () => {
    render(
      <MemoryRouter>
        <App />
      </MemoryRouter>,
    );
    fireEvent.click(await screen.findByTestId("start-chat-here"));
    await screen.findByTestId("chat-panel");
    const draftId = (globalThis as { __chatPanel?: { sessionId: string | null } }).__chatPanel?.sessionId;
    expect(draftId?.startsWith("new-")).toBe(true);

    fireEvent.click(screen.getByTestId("set-permission"));
    fireEvent.click(screen.getByTestId("send-command"));

    await waitFor(() => expect(appApi.chat).toHaveBeenCalledTimes(1));
    const args = appApi.chat.mock.calls[0];
    // chat(content, sessionId, model, requestId, projectPath, host, permissionMode, activeCwd)
    expect(args[0]).toBe("continue");
    expect(args[3]).toBe(draftId);
    expect(args[6]).toBe("plan");
    expect(args[7]).toBe("/proj/sub");
  });
});
