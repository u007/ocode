import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { ProjectProvider, useProjectState } from "./projectStore";
import { resolveSessionHost } from "../hooks/useSessionHost";
import { tabRoot } from "../lib/tabRoot";

const projectApi = vi.hoisted(() => ({
  listProjects: vi.fn(),
  getCurrentProject: vi.fn(),
  listProjectSessions: vi.fn(),
  listGroups: vi.fn(),
  renameProject: vi.fn(),
  reorderProjects: vi.fn(),
  setProjectGroup: vi.fn(),
  setProjectProfile: vi.fn(),
  removeProject: vi.fn(),
  deleteGroup: vi.fn(),
  removeRemoteProject: vi.fn(),
  duplicateProjectAsRemote: vi.fn(),
  addProject: vi.fn(),
  addRemoteProject: vi.fn(),
  getTabs: vi.fn(),
  setTabs: vi.fn(),
}));

// ProjectProvider fires api calls on mount (listProjects / getCurrentProject).
// Stub them so the provider settles without network noise or a late
// SET_PROJECTS clobbering the state the tests assert on.
vi.mock("../api/client", () => ({
  api: {
    listProjects: projectApi.listProjects,
    getCurrentProject: projectApi.getCurrentProject,
    listProjectSessions: projectApi.listProjectSessions,
    listGroups: projectApi.listGroups,
    renameProject: projectApi.renameProject,
    reorderProjects: projectApi.reorderProjects,
    setProjectGroup: projectApi.setProjectGroup,
    setProjectProfile: projectApi.setProjectProfile,
    removeProject: projectApi.removeProject,
    deleteGroup: projectApi.deleteGroup,
    removeRemoteProject: projectApi.removeRemoteProject,
    duplicateProjectAsRemote: projectApi.duplicateProjectAsRemote,
    addProject: projectApi.addProject,
    addRemoteProject: projectApi.addRemoteProject,
    getTabs: projectApi.getTabs,
    setTabs: projectApi.setTabs,
  },
}));

// Warm-start hydration reads the offline cache on mount; stub it so tests
// control exactly what a cold start paints before the request settles.
const offlineFake = vi.hoisted(() => ({ loadCachedProjects: vi.fn() }));
vi.mock("../lib/offlineSync", () => ({
  loadCachedProjects: offlineFake.loadCachedProjects,
  projectCacheKey: (p: { path: string; host?: string }) =>
    p.host ? `${p.host}::${p.path}` : p.path,
  pruneProjectCache: vi.fn(),
  removeProjectFromCache: vi.fn(),
}));

// The provider subscribes to the server event bus for cross-window tab sync;
// capture handlers so tests can fire `tabs_changed` without a real stream.
const busHandlers = vi.hoisted(() => new Map<string, (env: unknown) => void>());
vi.mock("../lib/eventBus", () => ({
  eventBus: {
    on: (event: string, handler: (env: unknown) => void) => {
      busHandlers.set(event, handler);
      return () => busHandlers.delete(event);
    },
    onReconnect: () => () => {},
  },
}));

// projectReducer is not exported — drive it through the provider + dispatch,
// same as a real consumer would.
const testProjectA = {
  path: "/proj-a",
  name: "a",
  added_at: "",
  last_used_at: "",
  order: 1,
  group: "",
};
const testRemoteProject = {
  path: "/remote",
  name: "remote",
  host: "dev@example.com",
  added_at: "",
  last_used_at: "",
  order: 1,
  group: "",
};

beforeEach(() => {
  projectApi.listProjects.mockReset().mockResolvedValue([]);
  projectApi.getCurrentProject.mockReset().mockResolvedValue(null);
  projectApi.listProjectSessions.mockReset().mockResolvedValue([]);
  projectApi.listGroups.mockReset().mockResolvedValue([]);
  projectApi.renameProject.mockReset().mockResolvedValue({ status: "ok" });
  projectApi.reorderProjects.mockReset().mockResolvedValue({ status: "ok" });
  projectApi.setProjectGroup.mockReset().mockResolvedValue({ status: "ok" });
  projectApi.setProjectProfile.mockReset().mockResolvedValue({ status: "ok" });
  projectApi.removeRemoteProject
    .mockReset()
    .mockResolvedValue({ status: "ok" });
  projectApi.getTabs.mockReset().mockResolvedValue({ projects: {} });
  projectApi.setTabs.mockReset().mockResolvedValue({ status: "ok" });
  projectApi.duplicateProjectAsRemote.mockReset().mockResolvedValue(undefined);
  projectApi.addProject.mockReset().mockResolvedValue({ status: "ok" });
  projectApi.addRemoteProject.mockReset().mockResolvedValue({ status: "ok" });
  offlineFake.loadCachedProjects.mockReset().mockResolvedValue([]);
  busHandlers.clear();
  window.localStorage.clear();
});

function setup() {
  return renderHook(() => useProjectState(), {
    wrapper: ({ children }) => <ProjectProvider>{children}</ProjectProvider>,
  });
}

describe("projectStore tab actions across projects", () => {
  it("UPDATE_TAB_TITLE updates a tab that belongs to a non-active project", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-b",
          projectPath: "/proj-b",
          title: "old",
          activeSubTab: "chat",
        },
      });
      // Switch active project away from proj-b before renaming its tab.
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "UPDATE_TAB_TITLE",
        id: "sess-b",
        title: "renamed",
      });
    });
    // Flush the provider's mount-time api promises (listProjects etc.) so
    // their late dispatches land inside act, not after the test body.
    await act(async () => {});
    expect(result.current.state.tabsByProject["/proj-b"][0].title).toBe(
      "renamed",
    );
  });

  it("UPDATE_TAB_ID rekeys a tab that belongs to a non-active project", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "new-1",
          projectPath: "/proj-b",
          title: "New session",
          activeSubTab: "chat",
        },
      });
      result.current.dispatch({
        type: "UPDATE_TAB_ID",
        oldId: "new-1",
        newId: "sess-real",
        newTitle: "Real title",
      });
    });
    await act(async () => {});
    const tabs = result.current.state.tabsByProject["/proj-b"];
    expect(tabs.find((t) => t.id === "sess-real")?.title).toBe("Real title");
    expect(tabs.find((t) => t.id === "new-1")).toBeUndefined();
  });

  it("an auto title (manual: false/omitted) never overwrites a manually renamed tab", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-a",
          projectPath: "/proj-a",
          title: "old",
          activeSubTab: "chat",
        },
      });
      result.current.dispatch({
        type: "UPDATE_TAB_TITLE",
        id: "sess-a",
        title: "My Custom Name",
        manual: true,
      });
      // Simulate a later background status broadcast carrying a generated title.
      result.current.dispatch({
        type: "UPDATE_TAB_TITLE",
        id: "sess-a",
        title: "LLM generated title",
      });
    });
    await act(async () => {});
    expect(result.current.state.tabsByProject["/proj-a"][0].title).toBe(
      "My Custom Name",
    );
  });

  it("a second explicit rename (manual: true) can still override a prior manual rename", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-a",
          projectPath: "/proj-a",
          title: "old",
          activeSubTab: "chat",
        },
      });
      result.current.dispatch({
        type: "UPDATE_TAB_TITLE",
        id: "sess-a",
        title: "First rename",
        manual: true,
      });
      result.current.dispatch({
        type: "UPDATE_TAB_TITLE",
        id: "sess-a",
        title: "Second rename",
        manual: true,
      });
    });
    await act(async () => {});
    expect(result.current.state.tabsByProject["/proj-a"][0].title).toBe(
      "Second rename",
    );
  });

  it("re-applying an unchanged auto title leaves the tab object untouched (no render/persist churn)", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-a",
          projectPath: "/proj-a",
          title: "Generated",
          activeSubTab: "chat",
        },
      });
    });
    await act(async () => {});
    const before = result.current.state.tabsByProject["/proj-a"][0];
    act(() => {
      // Reconcile / cross-process revalidation re-sends the same title.
      result.current.dispatch({
        type: "UPDATE_TAB_TITLE",
        id: "sess-a",
        title: "Generated",
      });
    });
    const after = result.current.state.tabsByProject["/proj-a"][0];
    expect(after).toBe(before);
    expect(after.title).toBe("Generated");
  });

  it("UPDATE_TAB_ID preserves a manually-renamed temp tab's title instead of the rekey's newTitle", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "new-1",
          projectPath: "/proj-a",
          title: "New session",
          activeSubTab: "chat",
        },
      });
      result.current.dispatch({
        type: "UPDATE_TAB_TITLE",
        id: "new-1",
        title: "Renamed before first message",
        manual: true,
      });
      result.current.dispatch({
        type: "UPDATE_TAB_ID",
        oldId: "new-1",
        newId: "sess-real",
        newTitle: "New session",
      });
    });
    await act(async () => {});
    const tabs = result.current.state.tabsByProject["/proj-a"];
    expect(tabs.find((t) => t.id === "sess-real")?.title).toBe(
      "Renamed before first message",
    );
  });
});

describe("project metadata readiness", () => {
  it("does not become ready until the initial project request succeeds", async () => {
    let resolve!: (projects: (typeof testRemoteProject)[]) => void;
    projectApi.listProjects.mockReturnValueOnce(
      new Promise((r) => {
        resolve = r;
      }),
    );

    const { result } = setup();
    expect(result.current.state.projectsStatus).toBe("loading");
    expect(result.current.state.projects).toEqual([]);

    await act(async () => resolve([testRemoteProject]));

    await waitFor(() =>
      expect(result.current.state.projectsStatus).toBe("ready"),
    );
    expect(result.current.state.projects).toEqual([testRemoteProject]);
  });

  it("paints the cached list while the first request is still in flight", async () => {
    let resolveList!: (projects: (typeof testProjectA)[]) => void;
    projectApi.listProjects.mockReturnValueOnce(
      new Promise((r) => {
        resolveList = r;
      }),
    );
    offlineFake.loadCachedProjects.mockResolvedValueOnce([{ ...testProjectA }]);

    const { result } = setup();

    await waitFor(() =>
      expect(result.current.state.projects).toEqual([testProjectA]),
    );
    // Painted, but not trusted: terminals/agent runs still wait for the answer.
    expect(result.current.state.loading).toBe(true);
    expect(result.current.state.projectsStatus).toBe("loading");
    expect(result.current.state.offline).toBe(false);

    await act(async () => resolveList([{ ...testProjectA, name: "fresh" }]));
    await waitFor(() =>
      expect(result.current.state.projectsStatus).toBe("ready"),
    );
    expect(result.current.state.projects[0].name).toBe("fresh");
  });

  it("ignores a late cache hydrate once a trusted list is on screen", async () => {
    projectApi.listProjects.mockResolvedValueOnce([testRemoteProject]);
    const { result } = setup();
    await waitFor(() =>
      expect(result.current.state.projectsStatus).toBe("ready"),
    );

    await act(async () => {
      result.current.dispatch({
        type: "HYDRATE_CACHED_PROJECTS",
        projects: [{ ...testProjectA }],
      });
    });

    expect(result.current.state.projects).toEqual([testRemoteProject]);
  });

  it("keeps terminals withheld after an initial failure and allows a safe retry", async () => {
    projectApi.listProjects.mockRejectedValueOnce(new Error("initial failure"));
    projectApi.listProjects.mockResolvedValueOnce([testRemoteProject]);

    const { result } = setup();
    await waitFor(() =>
      expect(result.current.state.projectsStatus).toBe("error"),
    );
    expect(result.current.state.projects).toEqual([]);

    await act(async () => result.current.refreshProjects());

    expect(result.current.state.projectsStatus).toBe("ready");
    expect(result.current.state.projects[0]).toMatchObject({
      path: "/remote",
      host: "dev@example.com",
    });
  });

  it("retains the trusted snapshot when a later refresh fails", async () => {
    projectApi.listProjects.mockResolvedValueOnce([testRemoteProject]);
    const { result } = setup();
    await waitFor(() =>
      expect(result.current.state.projectsStatus).toBe("ready"),
    );

    projectApi.listProjects.mockRejectedValueOnce(new Error("refresh failure"));
    await act(async () => result.current.refreshProjects());

    expect(result.current.state.projectsStatus).toBe("ready");
    expect(result.current.state.projects).toEqual([testRemoteProject]);
    expect(result.current.state.loading).toBe(false);
  });

  it("does not let an older refresh overwrite the newest host snapshot", async () => {
    projectApi.listProjects.mockResolvedValueOnce([testRemoteProject]);
    const { result } = setup();
    await waitFor(() =>
      expect(result.current.state.projectsStatus).toBe("ready"),
    );

    let resolveOlder!: (projects: (typeof testRemoteProject)[]) => void;
    let resolveNewer!: (projects: (typeof testRemoteProject)[]) => void;
    projectApi.listProjects
      .mockReturnValueOnce(
        new Promise((r) => {
          resolveOlder = r;
        }),
      )
      .mockReturnValueOnce(
        new Promise((r) => {
          resolveNewer = r;
        }),
      );
    let older!: Promise<void>;
    let newer!: Promise<void>;
    await act(async () => {
      older = result.current.refreshProjects();
      newer = result.current.refreshProjects();
      resolveNewer([{ ...testRemoteProject, host: "new.example.com" }]);
      await newer;
      resolveOlder([{ ...testRemoteProject, host: "old.example.com" }]);
      await older;
    });

    expect(result.current.state.projects[0].host).toBe("new.example.com");
  });
});

describe("projectStore remote mutations stay host-scoped", () => {
  it("renameProject forwards host for an SSH entry", async () => {
    const { result } = setup();
    await act(async () => {
      await result.current.renameProject("/home/user/app", "renamed", "devbox");
    });
    expect(projectApi.renameProject).toHaveBeenCalledWith(
      "/home/user/app",
      "renamed",
      "devbox",
    );
  });

  it("renameProject forwards host for a WSL entry", async () => {
    const { result } = setup();
    await act(async () => {
      await result.current.renameProject(
        `C:\\Users\\james\\app`,
        "wsl-app",
        "wsl:Ubuntu",
      );
    });
    expect(projectApi.renameProject).toHaveBeenCalledWith(
      `C:\\Users\\james\\app`,
      "wsl-app",
      "wsl:Ubuntu",
    );
  });

  it("setProjectGroup forwards host for a remote entry", async () => {
    const { result } = setup();
    await act(async () => {
      await result.current.setProjectGroup("/home/user/app", "g", "devbox");
    });
    expect(projectApi.setProjectGroup).toHaveBeenCalledWith(
      "/home/user/app",
      "g",
      "devbox",
    );
  });

  it("reorderProjects forwards scoped refs with verbatim remote paths", async () => {
    const { result } = setup();
    const refs = [
      { path: "/home/user/app", host: "wsl:Ubuntu" },
      { path: "/local" },
      { path: "/home/user/app", host: "devbox" },
    ];
    await act(async () => {
      await result.current.reorderProjects(refs);
    });
    expect(projectApi.reorderProjects).toHaveBeenCalledWith(refs);
  });

  it("renameProject propagates errors so the inline editor can display them", async () => {
    projectApi.renameProject.mockRejectedValueOnce(
      new Error("server rejected rename"),
    );
    const { result } = setup();
    await act(async () => {
      await expect(
        result.current.renameProject("/home/user/app", "renamed", "devbox"),
      ).rejects.toThrow("server rejected rename");
    });
    expect(projectApi.renameProject).toHaveBeenCalledWith(
      "/home/user/app",
      "renamed",
      "devbox",
    );
  });
});

// A failed removal used to be logged and swallowed, so the sidebar's confirm
// dialog closed as if the project were gone. Both destructive list mutations
// must reject like renameProject does, and must still log the attempt.
describe("projectStore destructive mutations propagate failures", () => {
  it("removeProject propagates a local failure", async () => {
    projectApi.removeProject.mockRejectedValueOnce(
      new Error("remove project: 404"),
    );
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const { result } = setup();
    await act(async () => {
      await expect(result.current.removeProject("/proj-a")).rejects.toThrow(
        "404",
      );
    });
    // Logged at the boundary, not only rendered.
    expect(errSpy).toHaveBeenCalledWith(
      "Failed to remove project:",
      expect.any(Error),
    );
    errSpy.mockRestore();
  });

  it("removeProject propagates a remote failure without touching the local call", async () => {
    // Mocks are not auto-cleared between tests in this file.
    projectApi.removeProject.mockClear();
    projectApi.removeRemoteProject.mockRejectedValueOnce(
      new Error("remote connect failed"),
    );
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const { result } = setup();
    await act(async () => {
      await expect(
        result.current.removeProject("/remote", "dev@example.com"),
      ).rejects.toThrow("remote connect failed");
    });
    expect(projectApi.removeRemoteProject).toHaveBeenCalledWith(
      "/remote",
      "dev@example.com",
    );
    expect(projectApi.removeProject).not.toHaveBeenCalled();
    errSpy.mockRestore();
  });

  it("duplicateProjectAsRemote propagates a conflict so the dialog can show it", async () => {
    projectApi.duplicateProjectAsRemote.mockRejectedValueOnce(
      new Error("that project is already in the list for this host"),
    );
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const { result } = setup();
    await act(async () => {
      await expect(
        result.current.duplicateProjectAsRemote({
          host: "devbox",
          path: "/home/user/app",
          name: "My App",
          group: "work",
        }),
      ).rejects.toThrow("already in the list");
    });
    expect(projectApi.duplicateProjectAsRemote).toHaveBeenCalledWith({
      host: "devbox",
      path: "/home/user/app",
      name: "My App",
      group: "work",
    });
    expect(errSpy).toHaveBeenCalledWith(
      "Failed to duplicate project as remote:",
      expect.any(Error),
    );
    errSpy.mockRestore();
  });

  it("deleteGroup propagates a failure", async () => {
    projectApi.deleteGroup.mockRejectedValueOnce(
      new Error("delete group: 404"),
    );
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const { result } = setup();
    await act(async () => {
      await expect(result.current.deleteGroup("g")).rejects.toThrow("404");
    });
    expect(errSpy).toHaveBeenCalledWith(
      "Failed to delete group:",
      expect.any(Error),
    );
    errSpy.mockRestore();
  });
});

describe("projectStore session sub-tabs", () => {
  it("ADD_TAB defaults a new tab's activeSubTab to chat", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-1",
          projectPath: "/proj-a",
          title: "s1",
          activeSubTab: "chat",
        },
      });
    });
    await act(async () => {});
    expect(
      result.current.tabs.find((t) => t.id === "sess-1")?.activeSubTab,
    ).toBe("chat");
  });

  it("SET_TAB_SUB_TAB updates a tab that belongs to a non-active project", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-b",
          projectPath: "/proj-b",
          title: "b",
          activeSubTab: "chat",
        },
      });
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "SET_TAB_SUB_TAB",
        id: "sess-b",
        subTab: "agents",
      });
    });
    await act(async () => {});
    expect(result.current.state.tabsByProject["/proj-b"][0].activeSubTab).toBe(
      "agents",
    );
  });

  it("SET_TAB_SUB_TAB is a no-op for an unknown tab id", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "SET_TAB_SUB_TAB",
        id: "does-not-exist",
        subTab: "agents",
      });
    });
    await act(async () => {});
    expect(result.current.state.tabsByProject["/proj-a"]).toBeUndefined();
  });
});

describe("no auto-ensured New session tab", () => {
  it("selectProject does not create a New session tab", async () => {
    const { result } = setup();
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });
    await act(async () => {});
    expect(result.current.state.tabsByProject["/proj-a"]).toBeUndefined();
    expect(result.current.activeTabId).toBeNull();
  });

  it("openNewSessionTab still creates a New tab on explicit user action", async () => {
    const { result } = setup();
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });
    await act(async () => {
      result.current.openNewSessionTab(false);
    });
    expect(result.current.state.tabsByProject["/proj-a"]).toHaveLength(1);
    expect(result.current.state.tabsByProject["/proj-a"][0].id).toMatch(
      /^new-/,
    );
    expect(result.current.activeTabId).toBe(
      result.current.state.tabsByProject["/proj-a"][0].id,
    );
  });
});

describe("projectStore server-side tab persistence", () => {
  it("restores open tabs from the server on mount, mapping sub_tab", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": {
          tabs: [
            { id: "s1", title: "One", sub_tab: "changes" },
            { id: "s2", title: "Two" },
          ],
          active: "s1",
        },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    expect(
      result.current.state.tabsByProject["/proj-a"].map((t) => t.id),
    ).toEqual(["s1", "s2"]);
    expect(result.current.state.tabsByProject["/proj-a"][0].activeSubTab).toBe(
      "changes",
    );
    expect(result.current.state.activeTabByProject["/proj-a"]).toBe("s1");
  });

  it("restores a stale db sub-tab as chat (DB is a project tab now)", async () => {
    // Deliberate one-time migration: the server may still hold a sub_tab value
    // persisted while DB was a session sub-tab. There is no equivalent session
    // sub-tab any more, so it falls back to Chat rather than rendering nothing.
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": {
          tabs: [{ id: "s1", title: "One", sub_tab: "db" }],
          active: "s1",
        },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    expect(result.current.state.tabsByProject["/proj-a"][0].activeSubTab).toBe(
      "chat",
    );
  });

  it("persists tab changes to the server as a full projects map", async () => {
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-1",
          projectPath: "/proj-a",
          title: "One",
          activeSubTab: "logs",
        },
      });
    });
    await waitFor(() => expect(projectApi.setTabs).toHaveBeenCalled());
    const last =
      projectApi.setTabs.mock.calls[
        projectApi.setTabs.mock.calls.length - 1
      ]?.[0];
    expect(last).toEqual({
      "/proj-a": {
        tabs: [{ id: "sess-1", title: "One", sub_tab: "logs" }],
        active: "sess-1",
      },
    });
  });

  it("never writes to the server before the restore settled", async () => {
    let resolveGet: (v: { projects: Record<string, never> }) => void = () => {};
    projectApi.getTabs.mockReturnValue(
      new Promise((r) => {
        resolveGet = r;
      }),
    );
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-1",
          projectPath: "/proj-a",
          title: "One",
          activeSubTab: "chat",
        },
      });
      await new Promise((r) => setTimeout(r, 500));
    });
    expect(projectApi.setTabs).not.toHaveBeenCalled();
    await act(async () => {
      resolveGet({ projects: {} });
    });
    // The locally-added tab survives the restore and is then written through.
    await waitFor(() => expect(projectApi.setTabs).toHaveBeenCalled());
    expect(result.current.state.tabsByProject["/proj-a"][0].id).toBe("sess-1");
  });

  it("migrates legacy localStorage tabs once when the server has none", async () => {
    window.localStorage.setItem(
      "ocode.ui.tabs.v1",
      JSON.stringify({
        version: 1,
        projects: {
          "/proj-a": {
            tabs: [{ id: "old", title: "Old", subTab: "agents" }],
            active: "old",
          },
        },
      }),
    );
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    expect(result.current.state.tabsByProject["/proj-a"][0]).toMatchObject({
      id: "old",
      activeSubTab: "agents",
    });
    expect(window.localStorage.getItem("ocode.ui.tabs.v1")).toBeNull();
    await waitFor(() => expect(projectApi.setTabs).toHaveBeenCalled());
  });

  it("refetches and merges on a tabs_changed bus event, keeping local new-* tabs", async () => {
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "new-1",
          projectPath: "/proj-a",
          title: "New",
          activeSubTab: "chat",
        },
      });
    });
    await waitFor(() => expect(projectApi.setTabs).toHaveBeenCalled());
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": {
          tabs: [{ id: "remote-1", title: "Opened elsewhere" }],
          active: "remote-1",
        },
      },
    });
    await act(async () => {
      busHandlers.get("tabs_changed")?.({
        event: "tabs_changed",
        seq: 1,
        data: null,
      });
    });
    await waitFor(() =>
      expect(
        result.current.state.tabsByProject["/proj-a"].map((t) => t.id),
      ).toEqual(["remote-1", "new-1"]),
    );
    expect(result.current.state.activeTabByProject["/proj-a"]).toBe("new-1");
  });

  it("sends an explicit empty entry when a known project's last tab closes (server deletes it)", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": { tabs: [{ id: "s1", title: "One" }], active: "s1" },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({ type: "REMOVE_TAB", id: "s1" });
    });
    // The bulk PUT merges, so the closed project must be sent as an explicit
    // empty entry — omitting it would leave the old tabs on the server.
    await waitFor(() => {
      const calls = projectApi.setTabs.mock.calls;
      expect(calls[calls.length - 1]?.[0]).toEqual({
        "/proj-a": { tabs: [], active: "" },
      });
    });
  });

  it("rekeys tabs onto the new path and explicitly empties the old path", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": { tabs: [{ id: "s1", title: "One" }], active: "s1" },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "REKEY_TABS",
        oldPath: "/proj-a",
        newPath: "/proj-b",
      });
    });
    // The old path is gone locally but must be sent as an explicit deletion.
    // (A later write, after the deletion is acknowledged, omits it again.)
    await waitFor(() => {
      expect(
        projectApi.setTabs.mock.calls.some((c) => {
          const payload = c[0] as Record<string, unknown>;
          return (
            JSON.stringify(payload?.["/proj-a"]) ===
              JSON.stringify({ tabs: [], active: "" }) &&
            JSON.stringify(payload?.["/proj-b"]) ===
              JSON.stringify({
                tabs: [{ id: "s1", title: "One", sub_tab: "chat" }],
                active: "s1",
              })
          );
        }),
      ).toBe(true);
    });
    expect(result.current.state.tabsByProject["/proj-a"]).toBeUndefined();
  });

  it("clears a pending deletion once the write carrying it succeeds", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": { tabs: [{ id: "s1", title: "One" }], active: "s1" },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({ type: "REMOVE_TAB", id: "s1" });
    });
    expect(result.current.state.pendingTabDeletes).toContain("/proj-a");
    await waitFor(() =>
      expect(result.current.state.pendingTabDeletes).toEqual([]),
    );
  });

  it("does not resurrect a closed project when a refetch returns it before the delete is acknowledged", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": { tabs: [{ id: "s1", title: "One" }], active: "s1" },
      },
    });
    // The delete write fails, so the server still holds the old tabs and the
    // deletion stays pending — exactly the race the pending set guards.
    projectApi.setTabs.mockRejectedValue(new Error("offline"));
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({ type: "REMOVE_TAB", id: "s1" });
    });
    await act(async () => {
      await new Promise((r) => setTimeout(r, 500));
    });
    expect(result.current.state.pendingTabDeletes).toContain("/proj-a");
    // Refetch (as a tabs_changed event would) still returns the old tabs.
    await act(async () => {
      busHandlers.get("tabs_changed")?.({
        event: "tabs_changed",
        seq: 1,
        data: null,
      });
      await new Promise((r) => setTimeout(r, 20));
    });
    expect(result.current.state.tabsByProject["/proj-a"] ?? []).toEqual([]);
  });
});

describe("project session-list cache (snappy project switching)", () => {
  const mkSession = (id: string, title: string) => ({
    id,
    title,
    created_at: "",
    updated_at: "",
  });

  it("a cache hit paints the list immediately and revalidates without a spinner", async () => {
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("s1", "One"),
    ]);
    const { result } = setup();
    await act(async () => {});

    // First visit: a real fetch (cache miss).
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "s1",
    ]);

    // Park the revalidation so we can prove the cached list is already visible
    // before the network reply lands.
    let resolveRevalidation!: (v: unknown) => void;
    projectApi.listProjectSessions.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveRevalidation = res as (v: unknown) => void;
        }),
    );

    await act(async () => {
      await result.current.selectProject(testProjectA);
    });

    // Painted from cache: list present, no loading state, revalidation in flight.
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "s1",
    ]);
    expect(result.current.state.sessionsLoading).toBe(false);
    expect(projectApi.listProjectSessions).toHaveBeenCalledTimes(2);

    // The background reply refreshes the list in place.
    await act(async () => {
      resolveRevalidation([mkSession("s1", "One"), mkSession("s2", "Two")]);
    });
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "s1",
      "s2",
    ]);
  });

  it("prefetchProjectSessions warms the cache so the click has no fetch on its path", async () => {
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("w1", "Warm"),
    ]);
    const { result } = setup();
    await act(async () => {});

    // Hover-warm.
    await act(async () => {
      result.current.prefetchProjectSessions(testProjectA);
    });
    await act(async () => {});
    expect(projectApi.listProjectSessions).toHaveBeenCalledWith(
      "/proj-a",
      undefined,
    );
    expect(
      result.current.state.sessionsByProject["/proj-a"].sessions.map(
        (s) => s.id,
      ),
    ).toEqual(["w1"]);

    // Click: paints from the warm cache without entering the loading state.
    let resolveRevalidation!: (v: unknown) => void;
    projectApi.listProjectSessions.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveRevalidation = res as (v: unknown) => void;
        }),
    );
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });
    expect(result.current.state.sessionsLoading).toBe(false);
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "w1",
    ]);
    await act(async () => {
      resolveRevalidation([]);
    });
  });

  it("keeps each host:path pair's session list in its own cache entry", async () => {
    projectApi.listProjectSessions.mockImplementation(
      async (_path: string, host?: string) => [
        mkSession(host ? "remote-1" : "local-1", host ? "Remote" : "Local"),
      ],
    );
    const { result } = setup();
    await act(async () => {});

    await act(async () => {
      await result.current.selectProject(testProjectA);
    });
    await act(async () => {
      await result.current.selectProject(testRemoteProject);
    });

    // Remote listings never come from this server's local session directory;
    // the handler returns [] for a remote host, so the cache must be keyed by
    // (host, path) rather than path alone.
    expect(projectApi.listProjectSessions).toHaveBeenCalledWith(
      "/proj-a",
      undefined,
    );
    expect(projectApi.listProjectSessions).toHaveBeenCalledWith(
      "/remote",
      "dev@example.com",
    );
    // Keys are `host::path`, so the remote entry can never shadow the local
    // `/proj-a` entry (or a same-named local path).
    expect(
      result.current.state.sessionsByProject[
        "dev@example.com::/remote"
      ].sessions.map((s) => s.id),
    ).toEqual(["remote-1"]);
    expect(
      result.current.state.sessionsByProject["/proj-a"].sessions.map(
        (s) => s.id,
      ),
    ).toEqual(["local-1"]);
  });

  it("binds a resumed remote session's tab under its own project so the host resolves", async () => {
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("remote-s1", "Remote one"),
    ]);
    const { result } = setup();
    await act(async () => {});

    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testRemoteProject],
      });
      await result.current.selectProject(testRemoteProject);
    });

    // Resuming the session from the list (SessionDialog's open action).
    await act(async () => {
      result.current.openSessionTab("remote-s1", "Remote one");
    });
    await act(async () => {});

    // The tab is owned by the remote project, so findProjectPathForTab +
    // getTrustedTerminalProject resolve "dev@example.com" — a tab bound to the
    // local path would silently route the resumed session to the local server.
    expect(
      result.current.state.tabsByProject["/remote"].map((t) => t.id),
    ).toContain("remote-s1");
    expect(resolveSessionHost(result.current.state, "remote-s1")).toBe(
      "dev@example.com",
    );
  });

  it("binds a session opened from a non-active project's list to that project", async () => {
    const { result } = setup();
    await act(async () => {});

    // Active project is the local one; the user is browsing the remote
    // project's chat list in the sidebar (RemoteProjectStatus).
    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testProjectA, testRemoteProject],
      });
      await result.current.selectProject(testProjectA);
    });

    await act(async () => {
      result.current.openSessionTab(
        "remote-s2",
        "Remote two",
        testRemoteProject.path,
      );
    });

    // Threaded explicitly: with only the active project's path the tab would be
    // filed under /proj-a and its session routed through the local server.
    expect(
      result.current.state.tabsByProject["/remote"].map((t) => t.id),
    ).toContain("remote-s2");
    expect(resolveSessionHost(result.current.state, "remote-s2")).toBe(
      "dev@example.com",
    );
    expect(result.current.state.tabsByProject["/proj-a"] ?? []).toHaveLength(0);
  });

  it("clears the spinner when a joined in-flight fetch fails", async () => {
    // Why this is reachable for a REMOTE project specifically: the listing is a
    // proxied round-trip, so it is routinely still in flight when the click
    // lands. `selectProject` raises the spinner and then JOINS the hover run
    // instead of issuing its own, so the run's captured `background: true`
    // decides the error path — and a background failure deliberately skips
    // `SET_SESSIONS_LOADING false`. Nobody else clears the flag, so the
    // "Sessions — <project>" dialog spins forever and never even shows an
    // error. Reported against "dev aims" (~/www/aimsai2 @ 217.216.72.49).
    let rejectHover!: (e: unknown) => void;
    projectApi.listProjectSessions.mockImplementationOnce(
      () =>
        new Promise((_res, rej) => {
          rejectHover = rej;
        }),
    );
    const { result } = setup();
    await act(async () => {});

    // Hover-warm the remote project (ProjectSidebar / RemoteProjectStatus).
    await act(async () => {
      result.current.prefetchProjectSessions(testRemoteProject);
    });

    // The user clicks the row before that fetch lands. Hold the returned
    // promise open so the click is still parked on the hover run.
    let click!: Promise<void>;
    await act(async () => {
      click = result.current.selectProject(testRemoteProject);
    });
    expect(result.current.state.sessionsLoading).toBe(true);

    // The remote listing fails (502 at remote-connect/remote-register, or the
    // host dropping between the hover and the click).
    await act(async () => {
      rejectHover(new Error("remote connect failed"));
      await click;
    });

    // Must settle, not spin: the picker shows "No sessions yet".
    expect(result.current.state.sessionsLoading).toBe(false);
  });

  it("records the failure reason so the dialog can report it", async () => {
    projectApi.listProjectSessions.mockRejectedValueOnce(
      new Error("remote connect failed"),
    );
    const { result } = setup();
    await act(async () => {});

    await act(async () => {
      await result.current.selectProject(testRemoteProject);
    });

    // Without this the dialog said "No sessions yet" for a project whose
    // listing was never actually retrieved.
    expect(result.current.state.sessionsError).toBe("remote connect failed");
    expect(result.current.state.sessionsLoading).toBe(false);
  });

  it("clears a previous failure once a later fetch succeeds", async () => {
    projectApi.listProjectSessions.mockRejectedValueOnce(new Error("boom"));
    const { result } = setup();
    await act(async () => {});

    await act(async () => {
      await result.current.selectProject(testRemoteProject);
    });
    expect(result.current.state.sessionsError).toBe("boom");

    // A second, different project succeeds — the stale error must not follow
    // the user to an unrelated project's list.
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("ok-1", "Fine"),
    ]);
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });
    expect(result.current.state.sessionsError).toBeNull();
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "ok-1",
    ]);
  });

  it("does not strand the spinner when a slow selection is superseded by a cached one", async () => {
    // The superseded fetch's `finally` deliberately declines to clear (its
    // project is no longer on screen), and the successor takes the cache-hit
    // branch, which raises no spinner of its own. So the flag has to be reset
    // by the project change itself or the new project spins forever too.
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("warm-1", "Warm"),
    ]);
    const { result } = setup();
    await act(async () => {});

    // Warm B's cache.
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });

    // A's fetch is slow and uncached.
    let resolveA!: (v: unknown) => void;
    projectApi.listProjectSessions.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveA = res as (v: unknown) => void;
        }),
    );
    await act(async () => {
      result.current.selectProject(testRemoteProject);
    });
    expect(result.current.state.sessionsLoading).toBe(true);

    // B is already cached, so selecting it returns early and raises nothing.
    // Its revalidation is parked unresolved on purpose: a revalidation that
    // SUCCEEDS clears the flag as a side effect of the cache-key match, which
    // would hide the very thing under test. The project change itself is the
    // only thing that must clear the abandoned flag here.
    projectApi.listProjectSessions.mockImplementationOnce(
      () => new Promise(() => {}),
    );
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });

    // A's fetch finally lands.
    await act(async () => {
      resolveA([]);
      await new Promise((r) => setTimeout(r, 20));
    });

    // B is on screen and settled — not stuck on A's abandoned spinner.
    expect(result.current.state.activeProject?.path).toBe("/proj-a");
    expect(result.current.state.sessionsLoading).toBe(false);
  });

  it("does not show the previous project's error over the new project's list", async () => {
    // The dialog prefers the error panel over the list, so an error left behind
    // by a project the user has left would cover the new project's valid
    // sessions — the same "confident lie", inverted.
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("b-1", "B one"),
    ]);
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });

    projectApi.listProjectSessions.mockRejectedValueOnce(
      new Error("remote blew up"),
    );
    await act(async () => {
      await result.current.selectProject(testRemoteProject);
    });
    expect(result.current.state.sessionsError).toBe("remote blew up");

    // Switch to the project that is already cached. Its revalidation is made to
    // FAIL on purpose: a revalidation that SUCCEEDS writes the cache and clears
    // the error as a side effect, which would hide the thing under test. With it
    // failing, the cached list is still on screen and the project change is the
    // only thing that can drop the stale error.
    projectApi.listProjectSessions.mockRejectedValueOnce(
      new Error("revalidation failed"),
    );
    await act(async () => {
      await result.current.selectProject(testProjectA);
      await new Promise((r) => setTimeout(r, 20));
    });
    expect(result.current.state.sessionsError).toBeNull();
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "b-1",
    ]);
  });

  it("a superseded failure does not stamp its error onto the project now on screen", async () => {
    // The slow selection fails only AFTER the user has moved on. Reporting it
    // would put an error for project A on top of project B's sessions.
    let rejectA!: (e: unknown) => void;
    projectApi.listProjectSessions.mockImplementationOnce(
      () =>
        new Promise((_res, rej) => {
          rejectA = rej;
        }),
    );
    const { result } = setup();
    await act(async () => {});

    let pendingA!: Promise<void>;
    await act(async () => {
      pendingA = result.current.selectProject(testRemoteProject);
    });

    // Move to a different project while A's fetch is still in the air.
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("b-1", "B one"),
    ]);
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });

    await act(async () => {
      rejectA(new Error("late failure from the project the user left"));
      await pendingA;
    });

    expect(result.current.state.activeProject?.path).toBe("/proj-a");
    expect(result.current.state.sessionsError).toBeNull();
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "b-1",
    ]);
    expect(result.current.state.sessionsLoading).toBe(false);
  });

  it("a background revalidation that recovers the list drops the error", async () => {
    // The dialog's forced prefetch and a hover warm are background calls: they
    // cannot clear the spinner, but a success DOES mean the recorded failure no
    // longer describes the list, so the error panel must not sit on top of it.
    projectApi.listProjectSessions.mockRejectedValueOnce(
      new Error("host blip"),
    );
    const { result } = setup();
    await act(async () => {});

    await act(async () => {
      await result.current.selectProject(testRemoteProject);
    });
    expect(result.current.state.sessionsError).toBe("host blip");

    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("r-1", "Recovered"),
    ]);
    await act(async () => {
      result.current.prefetchProjectSessions(testRemoteProject, {
        force: true,
      });
      await new Promise((r) => setTimeout(r, 20));
    });

    expect(result.current.state.sessionsError).toBeNull();
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "r-1",
    ]);
  });

  it("a silent revalidation failure never rejects unhandled", async () => {
    // The cache-hit branch revalidates in the background with nothing to show
    // for it. refreshProjectSessions rethrows so the cold path can report, so
    // this branch must swallow explicitly or the window gets an unhandled
    // rejection every time a remote host blips.
    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("s1", "One"),
    ]);
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      await result.current.selectProject(testProjectA);
    });

    const unhandled: unknown[] = [];
    const onUnhandled = (e: PromiseRejectionEvent) => unhandled.push(e.reason);
    window.addEventListener("unhandledrejection", onUnhandled);
    try {
      projectApi.listProjectSessions.mockRejectedValueOnce(
        new Error("host blip"),
      );
      await act(async () => {
        await result.current.selectProject(testProjectA);
        await new Promise((r) => setTimeout(r, 20));
      });
    } finally {
      window.removeEventListener("unhandledrejection", onUnhandled);
    }

    expect(unhandled).toEqual([]);
    // The cached list stays painted and no error is shown: a background
    // revalidation of a warm cache is not a user-visible failure.
    expect(result.current.state.sessionsError).toBeNull();
    expect(result.current.state.projectSessions.map((s) => s.id)).toEqual([
      "s1",
    ]);
  });
});

describe("projectStore worktree checkout binding", () => {
  const mkSession = (id: string, title: string) => ({
    id,
    title,
    created_at: "",
    updated_at: "",
  });

  it("restores a legacy tab with no worktree_path bound to its project path", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": { tabs: [{ id: "s1", title: "One" }], active: "s1" },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    const tab = result.current.state.tabsByProject["/proj-a"][0];
    // Nothing is invented on restore: tabRoot resolves the owner path.
    expect(tab.worktreePath).toBeUndefined();
    expect(tabRoot(tab)).toBe("/proj-a");
  });

  it("round-trips worktree_path between restore and persistence", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": {
          tabs: [{ id: "s1", title: "One", worktree_path: "/proj-a-wt" }],
          active: "s1",
        },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    expect(result.current.state.tabsByProject["/proj-a"][0].worktreePath).toBe(
      "/proj-a-wt",
    );

    await act(async () => {
      result.current.openSessionTab(
        "s2",
        "Two",
        "/proj-a",
        undefined,
        "/proj-a-wt2",
      );
    });
    await waitFor(() => {
      const last =
        projectApi.setTabs.mock.calls[
          projectApi.setTabs.mock.calls.length - 1
        ]?.[0];
      expect(last?.["/proj-a"]?.tabs.map((t: { id: string }) => t.id)).toEqual([
        "s1",
        "s2",
      ]);
    });
    const last =
      projectApi.setTabs.mock.calls[
        projectApi.setTabs.mock.calls.length - 1
      ]?.[0];
    expect(last).toEqual({
      "/proj-a": {
        tabs: [
          {
            id: "s1",
            title: "One",
            sub_tab: "chat",
            worktree_path: "/proj-a-wt",
          },
          {
            id: "s2",
            title: "Two",
            sub_tab: "chat",
            worktree_path: "/proj-a-wt2",
          },
        ],
        active: "s2",
      },
    });
  });

  it("opens a worktree session without switching the active project", async () => {
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testProjectA],
      });
      await result.current.selectProject(testProjectA);
    });
    await act(async () => {
      result.current.openSessionTab(
        "sess-w",
        "Worktree",
        "/proj-a",
        undefined,
        "/proj-a-wt",
      );
    });

    expect(result.current.state.activeProject?.path).toBe("/proj-a");
    // The checkout is not a project: tabs stay keyed by the owner, and no
    // phantom project entry appears under the checkout path.
    const tabs = result.current.state.tabsByProject["/proj-a"];
    expect(tabs.map((t) => t.id)).toEqual(["sess-w"]);
    expect(tabs[0].worktreePath).toBe("/proj-a-wt");
    expect(result.current.state.tabsByProject["/proj-a-wt"]).toBeUndefined();
  });

  it("new tabs inherit the checkout of the tab they open beside", async () => {
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testProjectA],
      });
      await result.current.selectProject(testProjectA);
      result.current.openSessionTab(
        "sess-w",
        "Worktree",
        "/proj-a",
        undefined,
        "/proj-a-wt",
      );
    });

    let inherited: string | null = null;
    await act(async () => {
      inherited = result.current.openNewSessionTab();
    });
    expect(
      result.current.state.tabsByProject["/proj-a"].find(
        (t) => t.id === inherited,
      )?.worktreePath,
    ).toBe("/proj-a-wt");

    // An explicit checkout wins over the inherited one.
    let explicit: string | null = null;
    await act(async () => {
      explicit = result.current.openNewSessionTab(
        false,
        "/proj-a",
        "/proj-a-other",
      );
    });
    expect(
      result.current.state.tabsByProject["/proj-a"].find(
        (t) => t.id === explicit,
      )?.worktreePath,
    ).toBe("/proj-a-other");
  });

  it("drops a superseded checkout session response", async () => {
    const { result } = setup();
    await act(async () => {});
    let resolveFirst!: (v: unknown) => void;
    projectApi.listProjectSessions.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveFirst = res as (v: unknown) => void;
        }),
    );
    let first!: Promise<void>;
    await act(async () => {
      first = result.current.loadCheckoutSessions(testProjectA, "/proj-a-wt");
    });
    expect(result.current.state.checkoutSessions["/proj-a-wt"]?.loading).toBe(
      true,
    );

    projectApi.listProjectSessions.mockResolvedValueOnce([
      mkSession("fresh", "Fresh"),
    ]);
    await act(async () => {
      await result.current.loadCheckoutSessions(testProjectA, "/proj-a-wt", {
        force: true,
      });
    });
    expect(
      result.current.state.checkoutSessions["/proj-a-wt"]?.sessions.map(
        (s) => s.id,
      ),
    ).toEqual(["fresh"]);

    await act(async () => {
      resolveFirst([mkSession("stale", "Stale")]);
      await first;
    });
    // The stale reply arrived last but must not overwrite the newer result.
    expect(
      result.current.state.checkoutSessions["/proj-a-wt"]?.sessions.map(
        (s) => s.id,
      ),
    ).toEqual(["fresh"]);
    expect(result.current.state.checkoutSessions["/proj-a-wt"]?.loading).toBe(
      false,
    );
  });

  it("carries a checkout load failure on its own entry", async () => {
    projectApi.listProjectSessions.mockRejectedValueOnce(
      new Error("checkout gone"),
    );
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      await result.current.loadCheckoutSessions(testProjectA, "/proj-a-wt");
    });
    expect(result.current.state.checkoutSessions["/proj-a-wt"]).toMatchObject({
      loading: false,
      error: "checkout gone",
    });
    // The active project's own list state is untouched.
    expect(result.current.state.sessionsError).toBeNull();
  });

  it("disables a tab whose named checkout is missing without retargeting it", async () => {
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testProjectA],
      });
      await result.current.selectProject(testProjectA);
      result.current.openSessionTab(
        "sess-w",
        "Worktree",
        "/proj-a",
        undefined,
        "/proj-a-wt",
      );
      result.current.openSessionTab("sess-main", "Main", "/proj-a");
    });

    await act(async () => {
      result.current.applyWorktreeAvailability("/proj-a", ["/proj-a"]);
    });
    let tabs = result.current.state.tabsByProject["/proj-a"];
    expect(tabs.find((t) => t.id === "sess-w")?.worktreeMissing).toBe(true);
    // Never silently retargeted to the owner path.
    expect(tabs.find((t) => t.id === "sess-w")?.worktreePath).toBe(
      "/proj-a-wt",
    );
    // A legacy/main-checkout tab resolves through projectPath and is never disabled.
    expect(tabs.find((t) => t.id === "sess-main")?.worktreeMissing).toBeFalsy();

    await act(async () => {
      result.current.applyWorktreeAvailability("/proj-a", [
        "/proj-a",
        "/proj-a-wt",
      ]);
    });
    tabs = result.current.state.tabsByProject["/proj-a"];
    expect(tabs.find((t) => t.id === "sess-w")?.worktreeMissing).toBeFalsy();
  });

  it("treats an empty worktree listing as a failed discovery", async () => {
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testProjectA],
      });
      await result.current.selectProject(testProjectA);
      result.current.openSessionTab(
        "sess-w",
        "Worktree",
        "/proj-a",
        undefined,
        "/proj-a-wt",
      );
    });

    await act(async () => {
      result.current.applyWorktreeAvailability("/proj-a", []);
    });
    expect(
      result.current.state.tabsByProject["/proj-a"][0].worktreeMissing,
    ).toBeFalsy();
  });

  it("does not let a local listing disable a remote project's worktree tab", async () => {
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testProjectA],
      });
      await result.current.selectProject(testProjectA);
      // A remote project tab sharing the local project's path (a path saved
      // on two hosts), rooted at a named checkout.
      result.current.openSessionTab(
        "sess-remote",
        "Remote",
        "/proj-a",
        "me@host",
        "/proj-a-wt",
      );
    });

    await act(async () => {
      result.current.applyWorktreeAvailability("/proj-a", ["/proj-a"]);
    });
    // Worktree discovery is local-only, so the listing says nothing about
    // the remote checkout: the remote tab must not be disabled by it.
    expect(
      result.current.state.tabsByProject["/proj-a"][0].worktreeMissing,
    ).toBeFalsy();
  });

  it("matches a checkout that differs only by a trailing separator", async () => {
    const { result } = setup();
    await act(async () => {});
    await act(async () => {
      result.current.dispatch({
        type: "SET_PROJECTS",
        projects: [testProjectA],
      });
      await result.current.selectProject(testProjectA);
      result.current.openSessionTab(
        "sess-w",
        "Worktree",
        "/proj-a",
        undefined,
        "/proj-a-wt/",
      );
    });

    await act(async () => {
      result.current.applyWorktreeAvailability("/proj-a", [
        "/proj-a",
        "/proj-a-wt",
      ]);
    });
    expect(
      result.current.state.tabsByProject["/proj-a"][0].worktreeMissing,
    ).toBeFalsy();
  });
});

describe("projectStore keeps one tab per session across projects", () => {
  it("ADD_TAB refuses a second copy of a session under another project and focuses the existing one", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-x",
          projectPath: "/proj-b",
          title: "x",
          activeSubTab: "chat",
        },
      });
      // A deep link / picker opens the same session while /proj-a is active.
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-x",
          projectPath: "/proj-a",
          title: "x",
          activeSubTab: "chat",
        },
      });
    });
    await act(async () => {});
    expect(result.current.state.tabsByProject["/proj-a"]).toBeUndefined();
    expect(
      result.current.state.tabsByProject["/proj-b"].map((t) => t.id),
    ).toEqual(["sess-x"]);
    expect(result.current.state.activeTabByProject["/proj-b"]).toBe("sess-x");
  });

  it("RESTORE_TABS drops a session the server holds under two projects", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "RESTORE_TABS",
        tabsByProject: {
          "/proj-a": [
            {
              id: "sess-x",
              projectPath: "/proj-a",
              title: "x",
              activeSubTab: "chat",
            },
          ],
          "/proj-b": [
            {
              id: "sess-x",
              projectPath: "/proj-b",
              title: "x",
              activeSubTab: "chat",
            },
            {
              id: "sess-y",
              projectPath: "/proj-b",
              title: "y",
              activeSubTab: "chat",
            },
          ],
        },
        activeTabByProject: { "/proj-a": "sess-x", "/proj-b": "sess-x" },
      });
    });
    await act(async () => {});
    expect(
      result.current.state.tabsByProject["/proj-a"].map((t) => t.id),
    ).toEqual(["sess-x"]);
    expect(
      result.current.state.tabsByProject["/proj-b"].map((t) => t.id),
    ).toEqual(["sess-y"]);
  });

  // The dedupe pass runs AFTER the active ids are resolved, so a project whose
  // active tab was the one dropped was left pointing at a tab that no longer
  // exists anywhere it can reach. `mergeExternalTabs` already re-points after
  // deduping; RESTORE_TABS has to agree, or the two paths disagree about which
  // tab the user is looking at.
  it("RESTORE_TABS re-points an active id whose tab was dropped as a duplicate", async () => {
    const { result } = setup();
    // Wait for the provider's OWN restore to land first. It dispatches
    // RESTORE_TABS asynchronously on mount, and a late second pass happens to
    // re-point the stale id — which would make this test pass for the wrong
    // reason (the reducer output is what is under test, and in production this
    // dispatch IS the only pass).
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "RESTORE_TABS",
        tabsByProject: {
          "/proj-a": [
            {
              id: "sess-x",
              projectPath: "/proj-a",
              title: "x",
              activeSubTab: "chat",
            },
          ],
          "/proj-b": [
            {
              id: "sess-x",
              projectPath: "/proj-b",
              title: "x",
              activeSubTab: "chat",
            },
            {
              id: "sess-y",
              projectPath: "/proj-b",
              title: "y",
              activeSubTab: "chat",
            },
          ],
        },
        activeTabByProject: { "/proj-a": "sess-x", "/proj-b": "sess-x" },
      });
    });
    await act(async () => {});
    // /proj-b lost sess-x to /proj-a, so its active id must move to a tab that
    // still exists — not stay on the dropped one.
    expect(result.current.state.activeTabByProject["/proj-b"]).toBe("sess-y");
    expect(result.current.state.activeTabByProject["/proj-a"]).toBe("sess-x");
  });

  it("RESTORE_TABS forgets the active id of a project left with no tabs", async () => {
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "RESTORE_TABS",
        tabsByProject: {
          "/proj-a": [
            {
              id: "sess-x",
              projectPath: "/proj-a",
              title: "x",
              activeSubTab: "chat",
            },
          ],
          "/proj-b": [
            {
              id: "sess-x",
              projectPath: "/proj-b",
              title: "x",
              activeSubTab: "chat",
            },
          ],
        },
        activeTabByProject: { "/proj-a": "sess-x", "/proj-b": "sess-x" },
      });
    });
    await act(async () => {});
    // /proj-b's only tab was the duplicate, so the project is gone entirely and
    // must not keep an active id.
    expect(result.current.state.tabsByProject["/proj-b"]).toBeUndefined();
    expect(result.current.state.activeTabByProject["/proj-b"]).toBeUndefined();
  });
});

describe("projectStore profile binding sync", () => {
  it("refreshes projects on a project_bound event but not on profile CRUD events", async () => {
    setup();
    await waitFor(() => expect(projectApi.listProjects).toHaveBeenCalled());
    projectApi.listProjects.mockClear();

    // Creating/renaming/deleting a profile does not change any project row.
    await act(async () => {
      busHandlers.get("profile.changed")?.({
        event: "profile.changed",
        seq: 2,
        data: { action: "created", name: "work" },
      });
    });
    expect(projectApi.listProjects).not.toHaveBeenCalled();

    // A binding changed in another window must land here.
    await act(async () => {
      busHandlers.get("profile.changed")?.({
        event: "profile.changed",
        seq: 3,
        data: {
          action: "project_bound",
          path: "/proj-a",
          host: "",
          profile: "work",
        },
      });
    });
    await waitFor(() =>
      expect(projectApi.listProjects).toHaveBeenCalledTimes(1),
    );
  });
});

describe("projectStore profile binding writes", () => {
  it("surfaces a rejected binding instead of resolving like a no-op", async () => {
    projectApi.setProjectProfile.mockRejectedValueOnce(
      new Error("profile not found"),
    );
    const { result } = setup();
    await waitFor(() => expect(projectApi.listProjects).toHaveBeenCalled());
    const calls = projectApi.listProjects.mock.calls.length;

    await expect(
      result.current.setProjectProfile("/proj-a", "ghost"),
    ).rejects.toThrow("profile not found");
    // A failed write must not look like a successful refresh.
    expect(projectApi.listProjects.mock.calls.length).toBe(calls);
  });
});

describe("projectStore session preview tab", () => {
  it("SET_TAB_SUB_TAB preview opens the preview pill; CLOSE_TAB_PREVIEW closes it and returns to chat", async () => {
    const { result } = setup();
    await act(async () => {
      result.current.dispatch({
        type: "SET_ACTIVE_PROJECT",
        project: testProjectA,
      });
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-p",
          projectPath: "/proj-a",
          title: "p",
          activeSubTab: "chat",
        },
      });
    });
    await act(async () => {
      result.current.dispatch({
        type: "SET_TAB_SUB_TAB",
        id: "sess-p",
        subTab: "preview",
      });
    });
    expect(result.current.tabs.find((t) => t.id === "sess-p")).toMatchObject({
      activeSubTab: "preview",
      previewOpen: true,
    });

    await act(async () => {
      result.current.dispatch({ type: "CLOSE_TAB_PREVIEW", id: "sess-p" });
    });
    expect(result.current.tabs.find((t) => t.id === "sess-p")).toMatchObject({
      activeSubTab: "chat",
      previewOpen: false,
    });
  });

  it("a restored sub_tab preview reopens the preview pill", async () => {
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": {
          tabs: [{ id: "sess-r", title: "r", sub_tab: "preview" }],
          active: "sess-r",
        },
      },
    });
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    expect(result.current.state.tabsByProject["/proj-a"][0]).toMatchObject({
      id: "sess-r",
      previewOpen: true,
    });
  });

  it("a tabs_changed refetch keeps an open preview pill", async () => {
    const { result } = setup();
    await waitFor(() => expect(result.current.state.tabsRestored).toBe(true));
    await act(async () => {
      result.current.dispatch({
        type: "ADD_TAB",
        tab: {
          id: "sess-p",
          projectPath: "/proj-a",
          title: "p",
          activeSubTab: "chat",
        },
      });
      result.current.dispatch({
        type: "SET_TAB_SUB_TAB",
        id: "sess-p",
        subTab: "preview",
      });
    });
    await waitFor(() => expect(projectApi.setTabs).toHaveBeenCalled());
    // The server still reports the chat sub-tab, as a refetch racing the
    // debounced write would.
    projectApi.getTabs.mockResolvedValue({
      projects: {
        "/proj-a": {
          tabs: [{ id: "sess-p", title: "p", sub_tab: "chat" }],
          active: "sess-p",
        },
      },
    });
    const fetchesBefore = projectApi.getTabs.mock.calls.length;
    await act(async () => {
      busHandlers.get("tabs_changed")?.({
        event: "tabs_changed",
        seq: 2,
        data: null,
      });
    });
    await waitFor(() =>
      expect(projectApi.getTabs.mock.calls.length).toBeGreaterThan(
        fetchesBefore,
      ),
    );
    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });
    expect(
      result.current.state.tabsByProject["/proj-a"].find(
        (t) => t.id === "sess-p",
      )?.previewOpen,
    ).toBe(true);
  });
});

describe("projectStore openProjectPath", () => {
  it("registers a remote project with its host and port, and selects the row matched by host and path", async () => {
    const localSamePath = { ...testProjectA, path: "/home/u/app", name: "local" };
    const remoteRow = { ...testRemoteProject, path: "/home/u/app", name: "app" };
    projectApi.listProjects.mockResolvedValue([localSamePath, remoteRow]);
    const { result } = setup();
    await act(async () => {
      await result.current.openProjectPath("/home/u/app", "dev@example.com", 2222);
    });
    expect(projectApi.addRemoteProject).toHaveBeenCalledWith("dev@example.com", "/home/u/app", 2222);
    expect(projectApi.addProject).not.toHaveBeenCalled();
    expect(result.current.state.activeProject?.host).toBe("dev@example.com");
    expect(result.current.state.activeProject?.path).toBe("/home/u/app");
  });

  it("refuses a remote open when no saved row matches the host and path", async () => {
    projectApi.listProjects.mockResolvedValue([{ ...testProjectA, path: "/home/u/app" }]);
    const { result } = setup();
    await act(async () => {
      await expect(
        result.current.openProjectPath("/home/u/app", "dev@example.com"),
      ).rejects.toThrow("project not found after registering /home/u/app on dev@example.com");
    });
    expect(result.current.state.activeProject?.host).toBeUndefined();
  });

  it("keeps the local behaviour when no host is given", async () => {
    projectApi.listProjects.mockResolvedValue([testProjectA]);
    const { result } = setup();
    await act(async () => {
      await result.current.openProjectPath("/proj-a");
    });
    expect(projectApi.addProject).toHaveBeenCalledWith("/proj-a");
    expect(projectApi.addRemoteProject).not.toHaveBeenCalled();
    expect(result.current.state.activeProject?.path).toBe("/proj-a");
  });
});

describe("chat folder on a not-yet-started chat", () => {
  async function activateProjectA(result: { current: ReturnType<typeof useProjectState> }) {
    await act(async () => {
      result.current.dispatch({ type: "SET_PROJECTS", projects: [testProjectA] });
      await result.current.selectProject(testProjectA);
    });
  }

  it("a new chat never inherits the chatFolder of the draft it opens beside", async () => {
    const { result } = setup();
    await act(async () => {});
    await activateProjectA(result);

    let draft: string | null = null;
    await act(async () => {
      draft = result.current.openNewSessionTab(false, "/proj-a", undefined, "/proj-a/src");
    });
    expect(
      result.current.state.tabsByProject["/proj-a"].find((t) => t.id === draft)
        ?.chatFolder,
    ).toBe("/proj-a/src");

    // The folder draft is now the active tab. A plain New chat beside it must
    // start at the project root, not in the folder.
    let plain: string | null = null;
    await act(async () => {
      plain = result.current.openNewSessionTab(false);
    });
    const plainTab = result.current.state.tabsByProject["/proj-a"].find(
      (t) => t.id === plain,
    );
    expect(plain).not.toBe(draft);
    expect(plainTab?.chatFolder).toBeUndefined();
  });

  it("reuses an empty draft only when its chatFolder equals the requested one", async () => {
    const { result } = setup();
    await act(async () => {});
    await activateProjectA(result);

    let folderDraft: string | null = null;
    await act(async () => {
      folderDraft = result.current.openNewSessionTab(false, "/proj-a", undefined, "/proj-a/src");
    });

    // New chat (no folder) beside a folder draft: a fresh root chat.
    let rootChat: string | null = null;
    await act(async () => {
      rootChat = result.current.openNewSessionTab(true, "/proj-a");
    });
    expect(rootChat).not.toBe(folderDraft);

    // The same folder requested again reuses the folder draft, once it is the
    // active tab again (reuse only ever applies to the active tab).
    await act(async () => {
      result.current.dispatch({ type: "SET_ACTIVE_TAB", id: folderDraft! });
    });
    const before = result.current.state.tabsByProject["/proj-a"].length;
    let reused: string | null = null;
    await act(async () => {
      reused = result.current.openNewSessionTab(true, "/proj-a", undefined, "/proj-a/src");
    });
    expect(reused).toBe(folderDraft);
    expect(result.current.state.tabsByProject["/proj-a"].length).toBe(before);
  });

  it("two root-chat requests (both undefined) still reuse the empty draft", async () => {
    const { result } = setup();
    await act(async () => {});
    await activateProjectA(result);

    let first: string | null = null;
    await act(async () => {
      first = result.current.openNewSessionTab(true, "/proj-a");
    });
    let second: string | null = null;
    await act(async () => {
      second = result.current.openNewSessionTab(true, "/proj-a");
    });
    expect(second).toBe(first);
  });

  it("SET_TAB_CHAT_FOLDER sets and clears the folder on a draft, and ignores a real session", async () => {
    const { result } = setup();
    await act(async () => {});
    await activateProjectA(result);

    let draft: string | null = null;
    await act(async () => {
      draft = result.current.openNewSessionTab(false, "/proj-a");
    });
    await act(async () => {
      result.current.dispatch({ type: "SET_TAB_CHAT_FOLDER", id: draft!, chatFolder: "/proj-a/docs" });
    });
    expect(result.current.state.tabsByProject["/proj-a"].find((t) => t.id === draft)?.chatFolder).toBe(
      "/proj-a/docs",
    );

    await act(async () => {
      result.current.dispatch({ type: "SET_TAB_CHAT_FOLDER", id: draft!, chatFolder: undefined });
    });
    const cleared = result.current.state.tabsByProject["/proj-a"].find((t) => t.id === draft);
    expect(cleared).toBeDefined();
    expect("chatFolder" in cleared!).toBe(false);

    await act(async () => {
      result.current.openSessionTab("sess-real", "Real", "/proj-a");
    });
    await act(async () => {
      result.current.dispatch({ type: "SET_TAB_CHAT_FOLDER", id: "sess-real", chatFolder: "/proj-a/docs" });
    });
    expect(
      result.current.state.tabsByProject["/proj-a"].find((t) => t.id === "sess-real")?.chatFolder,
    ).toBeUndefined();
  });

  it("UPDATE_TAB_ID drops the chatFolder once the draft becomes a real session", async () => {
    const { result } = setup();
    await act(async () => {});
    await activateProjectA(result);

    let draft: string | null = null;
    await act(async () => {
      draft = result.current.openNewSessionTab(false, "/proj-a", undefined, "/proj-a/src");
    });
    await act(async () => {
      result.current.dispatch({ type: "UPDATE_TAB_ID", oldId: draft!, newId: "sess-started" });
    });
    const started = result.current.state.tabsByProject["/proj-a"].find((t) => t.id === "sess-started");
    expect(started).toBeDefined();
    expect("chatFolder" in started!).toBe(false);
  });
});
