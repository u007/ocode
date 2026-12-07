import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { GitStatus } from "../api/types";
import type { BusEnvelope } from "./eventBus";

// Unlike projectGitActions.test.ts, the event bus here is the REAL one: these
// tests exist to catch a frame whose payload a real subscriber cannot read.
// Only the API client is mocked. The stream never opens because fetch never
// settles, so no timers or network are involved.
const api = vi.hoisted(() => ({
  getGitStatus: vi.fn(),
  gitFetch: vi.fn(),
  gitPull: vi.fn(),
  gitPush: vi.fn(),
}));

vi.mock("../api/client", () => ({
  api,
  apiPath: (path: string) => path,
  authHeaders: () => ({}),
  readSSEStream: vi.fn(),
}));

import { eventBus } from "./eventBus";
import { branchFromGitStatusEvent } from "./gitStatusEvent";
import { getActionError, resetActionErrors } from "./actionErrors";
import { runProjectGitAction } from "./projectGitActions";

const status = (over: Partial<GitStatus>) =>
  ({ is_repo: true, branch: "main", ahead: 0, behind: 0, ...over }) as unknown as GitStatus;
const target = { name: "app", path: "/work/app" };

let offs: Array<() => void> = [];
function subscribe(handler: (env: BusEnvelope) => void): void {
  offs.push(eventBus.on("git_status", handler));
}

beforeEach(() => {
  vi.clearAllMocks();
  resetActionErrors();
  vi.stubGlobal("fetch", vi.fn(() => new Promise(() => {})));
});

afterEach(() => {
  for (const off of offs) off();
  offs = [];
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("runProjectGitAction emits a real git_status frame", () => {
  it("lets the sidebar read the branch and later subscribers still run", async () => {
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    const branches: string[] = [];
    const later: BusEnvelope[] = [];
    // The sidebar handler, with its real branch read.
    subscribe((env) => branches.push(branchFromGitStatusEvent(env)));
    // A subscriber that ignores the payload, registered after the sidebar.
    subscribe((env) => later.push(env));
    api.getGitStatus.mockResolvedValue(status({ behind: 0 }));
    api.gitFetch.mockResolvedValue(status({ behind: 2 }));

    await runProjectGitAction("fetch", target);

    expect(errors).not.toHaveBeenCalled();
    expect(branches).toEqual(["main"]);
    expect(later).toHaveLength(1);
    expect(later[0]).toMatchObject({ event: "git_status", project: "/work/app", data: { branch: "main", behind: 2 } });
    expect(getActionError()).toMatchObject({ message: "app: fetched 2 commits", tone: "success" });
  });

  it("publishes a re-read status after a failed pull, not the pre-pull snapshot", async () => {
    const seen: BusEnvelope[] = [];
    subscribe((env) => seen.push(env));
    api.getGitStatus
      .mockResolvedValueOnce(status({ branch: "feat", behind: 0 }))
      .mockResolvedValueOnce(status({ branch: "feat", behind: 1 }));
    api.gitPull.mockRejectedValue(Object.assign(new Error("CONFLICT"), { status: 500 }));

    await runProjectGitAction("pull", target);

    expect(seen).toHaveLength(1);
    expect(seen[0].data).toEqual(status({ branch: "feat", behind: 1 }));
    expect(getActionError()).toMatchObject({ tone: "error" });
  });

  it("logs a failed re-read and publishes nothing, without rejecting", async () => {
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    const seen: BusEnvelope[] = [];
    subscribe((env) => seen.push(env));
    api.getGitStatus
      .mockResolvedValueOnce(status({}))
      .mockRejectedValueOnce(new Error("status unreadable"));
    api.gitPush.mockRejectedValue(new Error("rejected"));

    await expect(runProjectGitAction("push", target)).resolves.toBeUndefined();

    expect(seen).toHaveLength(0);
    expect(errors).toHaveBeenCalledWith("app: could not re-read git status after git push", expect.any(Error));
  });
});

describe("eventBus.emitLocal", () => {
  it("keeps delivering to later subscribers when one throws, and logs the throw", () => {
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    const reached = vi.fn();
    subscribe(() => {
      throw new TypeError("boom");
    });
    subscribe(reached);

    expect(() => eventBus.emitLocal({ event: "git_status", project: "/p", seq: 0, data: {} })).not.toThrow();

    expect(reached).toHaveBeenCalledTimes(1);
    expect(errors).toHaveBeenCalledWith("eventBus: handler for 'git_status' threw", expect.any(TypeError));
  });
});

describe("branchFromGitStatusEvent", () => {
  it("names the event and project when the payload is not a GitStatus", () => {
    expect(() =>
      branchFromGitStatusEvent({ event: "git_status", project: "/work/app", seq: 0, data: null }),
    ).toThrow("git_status event for /work/app has no GitStatus payload (got null)");
  });
});
