import { describe, expect, it, vi, afterEach } from "vitest";
import { cleanup, render } from "@testing-library/react";
import CoworkSidebar from "./CoworkSidebar";
import { ChatProvider } from "../../stores/chatStore";
import type { GitStatus, ManageableSkill } from "../../api/types";
import { eventBus } from "../../lib/eventBus";

// The Skills section lists every discoverable skill for the active project with
// its effective enabled state: enabled first, disabled dimmed below. "Enabled"
// means discoverable — the toggle writes the PROJECT layer (.ocode/settings.json)
// and the server rebuilds this chat's agent so the catalog takes effect.
vi.mock("../Chat/commands", () => ({
  reloadDynamicCommands: vi.fn(() => Promise.resolve()),
}));

vi.mock("../../stores/projectStore", () => ({
  findProjectPathForTab: () => undefined,
  findTabForSession: () => undefined,
  useProjectState: () => ({
    activeTabId: "session-1",
    state: { activeProject: null },
    dispatch: vi.fn(),
  }),
}));

const SKILLS: ManageableSkill[] = [
  // Deliberately unordered: the component must put enabled ones on top.
  { name: "alpha", description: "disabled one", enabled: false, source: "/tmp/skills/alpha/SKILL.md" },
  { name: "gamma", description: "enabled one", enabled: true, source: "/tmp/skills/gamma/SKILL.md" },
  { name: "beta", description: "enabled one", enabled: true, source: "/tmp/skills/beta/SKILL.md" },
];

vi.mock("../../api/client", () => ({
  api: {
    listAgents: vi.fn(() => Promise.resolve([])),
    getConfigModel: vi.fn(() => Promise.resolve({ model: "test-model" })),
    getThinkingBudget: vi.fn(() => Promise.resolve({ budget: 0 })),
    getPermissionModel: vi.fn(() => Promise.resolve({ model: "", enabled: false })),
    getYolo: vi.fn(() => Promise.resolve({ yolo: false })),
    getRecapConfig: vi.fn(() => Promise.resolve({})),
    getAdvisor: vi.fn(() => Promise.resolve({ model: "" })),
    getAdvisorEnabled: vi.fn(() => Promise.resolve({ enabled: false })),
    getSmallModelWithEnabled: vi.fn(() => Promise.resolve({ model: "", enabled: false })),
    getExplorerModel: vi.fn(() => Promise.resolve({ model: "", enabled: false })),
    getContextModel: vi.fn(() => Promise.resolve({ model: "", enabled: false })),
    getAutoContinue: vi.fn(() => Promise.resolve({ enabled: false, model: "" })),
    setAutoContinue: vi.fn(() => Promise.resolve({ enabled: false, model: "" })),
    getDiscoveryConfig: vi.fn(() => Promise.resolve(null)),
    getPathsConfig: vi.fn(() => Promise.resolve({ extra_allowed_paths: [], upload_dir: "" })),
    setDiscoveryConfig: vi.fn(),
    getCompactConfig: vi.fn(() =>
      Promise.resolve({
        enabled: false,
        threshold_pct: 0,
        summary_model: "",
        max_summary_input_tokens: 0,
        summary_timeout_seconds: 0,
        summary_first_token_timeout_seconds: 0,
        summary_max_tokens: 0,
        keep_recent_messages: 0,
      }),
    ),
    setCompactConfig: vi.fn(() => Promise.resolve({})),
    getSpeechSummaryConfig: vi.fn(() =>
      Promise.resolve({ enabled: false, model: "" }),
    ),
    setSpeechSummaryConfig: vi.fn(() => Promise.resolve({})),
    getSessionStatus: vi.fn(() => Promise.resolve({})),
    getMCP: vi.fn(() => Promise.resolve([])),
    setMCPEnabled: vi.fn(() => Promise.resolve({ name: "", status: "" })),
    getManageableSkills: vi.fn(() => Promise.resolve({ project_root: "", skills: SKILLS })),
    setSkillEnabled: vi.fn(() =>
      Promise.resolve({ name: "alpha", enabled: true, project_root: "" }),
    ),
    revealInFileManager: vi.fn(() => Promise.resolve({ path: "", status: "opened" })),
  },
  apiPath: (p: string) => p,
  remoteApiBase: (host?: string) => (host ? `/api/remote/${encodeURIComponent(host)}` : ""),
  authHeaders: () => ({}),
  // eventBus's SSE loop calls this on a failed stream; without it the mock
  // throws "No reportAuthFailure export" noise into every test.
  reportAuthFailure: vi.fn(),
}));

const fetchMock = vi.fn(() => Promise.resolve({ json: () => Promise.resolve({}) } as Response));
vi.stubGlobal("fetch", fetchMock);

afterEach(() => {
  cleanup();
});

describe("CoworkSidebar git_status frame", () => {
  it("a failed git action emits a real GitStatus frame: the sidebar handler does not throw", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    // render() flushes the sidebar's effects, so its git_status handler is subscribed.
    render(
      <ChatProvider>
        <CoworkSidebar isOpen onClose={() => {}} activeAgent="build" />
      </ChatProvider>,
    );
    // After a failed action the re-read status is published, so the frame carries a full GitStatus.
    const status: GitStatus = {
      branch: "main",
      staged_files: [],
      changed_files: [],
      conflicts: [],
      has_changes: false,
      is_repo: true,
      ahead: 0,
      behind: 1,
      has_upstream: true,
    };
    eventBus.emitLocal({ event: "git_status", seq: 0, data: status });

    expect(errSpy).not.toHaveBeenCalledWith("eventBus: handler for 'git_status' threw", expect.anything());
    errSpy.mockRestore();
  });
});
