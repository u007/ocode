import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { ProjectProvider, useProjectState } from "../stores/projectStore";
import { ChatProvider } from "../stores/chatStore";
import { useChat } from "./useChat";

const mockSendMessage = vi.fn().mockResolvedValue({ status: "ok" });
const mockChat = vi.fn().mockResolvedValue({ sessionId: "ses_new" });

vi.mock("../api/client", async () => {
  const actual = await vi.importActual<typeof import("../api/client")>("../api/client");
  return {
    ApiError: actual.ApiError,
    api: {
      sendMessage: (...a: unknown[]) => mockSendMessage(...a),
      chat: (...a: unknown[]) => mockChat(...a),
      getSessionState: vi.fn().mockResolvedValue({ bootstrap_stage: "ready", turn_active: false, last_seq: 0 }),
      listProjects: vi.fn().mockResolvedValue([]),
      getCurrentProject: vi.fn().mockResolvedValue(null),
      listProjectSessions: vi.fn().mockResolvedValue([]),
      listGroups: vi.fn().mockResolvedValue([]),
      getTabs: vi.fn().mockResolvedValue({ projects: {} }),
      setTabs: vi.fn().mockResolvedValue({ status: "ok" }),
    },
  };
});
vi.mock("../lib/eventBus", () => ({
  eventBus: { on: () => () => {}, onReconnect: () => () => {} },
}));

const localProject = { path: "/proj", name: "proj", added_at: "", last_used_at: "", order: 1, group: "" };
const remoteProject = { path: "/srv/app", name: "app", host: "devbox", added_at: "", last_used_at: "", order: 1, group: "" };

function Wrapper({ children }: { children: React.ReactNode }) {
  return (
    <ProjectProvider>
      <ChatProvider>{children}</ChatProvider>
    </ProjectProvider>
  );
}

function renderWithSession(sessionId: string) {
  return renderHook(
    () => ({ chat: useChat(sessionId), project: useProjectState() }),
    { wrapper: Wrapper },
  );
}

describe("useChat chat folder", () => {
  beforeEach(() => {
    mockSendMessage.mockClear();
    mockChat.mockClear();
  });

  it("sends the draft's chatFolder as active_cwd on the creating request, project_path unchanged", async () => {
    const { result } = renderWithSession("new-folder-local");
    act(() => {
      result.current.project.dispatch({ type: "SET_PROJECTS", projects: [localProject] });
      result.current.project.dispatch({ type: "SET_ACTIVE_PROJECT", project: localProject });
      result.current.project.dispatch({
        type: "ADD_TAB",
        tab: { id: "new-folder-local", projectPath: "/proj", title: "New", activeSubTab: "chat", chatFolder: "/proj/src" },
      });
    });

    await act(async () => {
      await result.current.chat.sendMessage("hello");
    });

    expect(mockChat).toHaveBeenCalledTimes(1);
    const args = mockChat.mock.calls[0];
    expect(args[4]).toBe("/proj");
    expect(args[5]).toBeUndefined();
    expect(args[7]).toBe("/proj/src");
  });

  it("remote draft: folder rides active_cwd, the checkout and host routing are unchanged", async () => {
    const { result } = renderWithSession("new-folder-remote");
    act(() => {
      result.current.project.dispatch({ type: "SET_PROJECTS", projects: [remoteProject] });
      result.current.project.dispatch({ type: "SET_ACTIVE_PROJECT", project: remoteProject });
      result.current.project.dispatch({
        type: "ADD_TAB",
        tab: { id: "new-folder-remote", projectPath: "/srv/app", title: "New", activeSubTab: "chat", chatFolder: "/srv/app/src" },
      });
    });

    await act(async () => {
      await result.current.chat.sendMessage("hello");
    });

    expect(mockChat).toHaveBeenCalledWith(
      "hello",
      undefined,
      undefined,
      "new-folder-remote",
      "/srv/app",
      "devbox",
      undefined,
      "/srv/app/src",
    );
  });

  it("uses a folder picked after the hook rendered (no stale closure)", async () => {
    const { result } = renderWithSession("new-late-pick");
    act(() => {
      result.current.project.dispatch({ type: "SET_PROJECTS", projects: [localProject] });
      result.current.project.dispatch({ type: "SET_ACTIVE_PROJECT", project: localProject });
      result.current.project.dispatch({
        type: "ADD_TAB",
        tab: { id: "new-late-pick", projectPath: "/proj", title: "New", activeSubTab: "chat" },
      });
    });
    act(() => {
      result.current.project.dispatch({ type: "SET_TAB_CHAT_FOLDER", id: "new-late-pick", chatFolder: "/proj/docs" });
    });

    await act(async () => {
      await result.current.chat.sendMessage("hello");
    });

    expect(mockChat.mock.calls[0][7]).toBe("/proj/docs");
  });

  it("an existing session never sends a folder", async () => {
    const { result } = renderWithSession("ses_existing");
    act(() => {
      result.current.project.dispatch({ type: "SET_PROJECTS", projects: [localProject] });
      result.current.project.dispatch({ type: "SET_ACTIVE_PROJECT", project: localProject });
      result.current.project.dispatch({
        type: "ADD_TAB",
        tab: { id: "ses_existing", projectPath: "/proj", title: "Real", activeSubTab: "chat" },
      });
    });

    await act(async () => {
      await result.current.chat.sendMessage("again");
    });

    expect(mockChat).not.toHaveBeenCalled();
    expect(mockSendMessage).toHaveBeenCalledTimes(1);
    expect(mockSendMessage.mock.calls[0]).toHaveLength(5);
    expect(mockSendMessage.mock.calls[0]).not.toContain("/proj/src");
  });
});
