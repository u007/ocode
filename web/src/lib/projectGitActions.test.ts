import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { GitStatus } from "../api/types";

const api = vi.hoisted(() => ({
  getGitStatus: vi.fn(),
  gitFetch: vi.fn(),
  gitPull: vi.fn(),
  gitPush: vi.fn(),
}));
const bus = vi.hoisted(() => ({ emitLocal: vi.fn() }));

vi.mock("../api/client", () => ({ api }));
vi.mock("./eventBus", () => ({ eventBus: bus }));

import { getActionError, resetActionErrors } from "./actionErrors";
import { runProjectGitAction } from "./projectGitActions";

const status = (over: Partial<GitStatus>) => ({ is_repo: true, ahead: 0, behind: 0, ...over }) as unknown as GitStatus;
const target = { name: "app", path: "/work/app" };

beforeEach(() => {
  resetActionErrors();
  vi.clearAllMocks();
});
afterEach(() => resetActionErrors());

describe("runProjectGitAction", () => {
  it("says the project is not a git repo and runs nothing", async () => {
    api.getGitStatus.mockResolvedValue(status({ is_repo: false }));

    await runProjectGitAction("fetch", target);

    expect(api.gitFetch).not.toHaveBeenCalled();
    expect(getActionError()).toMatchObject({ message: "app is not a git repo", tone: "error" });
    expect(bus.emitLocal).toHaveBeenCalledWith(expect.objectContaining({ event: "git_status", project: "/work/app" }));
  });

  it("reports the commits a fetch brought in", async () => {
    api.getGitStatus.mockResolvedValue(status({ behind: 0 }));
    api.gitFetch.mockResolvedValue(status({ behind: 2 }));

    await runProjectGitAction("fetch", target);

    expect(api.gitFetch).toHaveBeenCalledWith("/work/app", undefined);
    expect(getActionError()).toMatchObject({ message: "app: fetched 2 commits", tone: "success" });
  });

  it("reports a push that moved nothing", async () => {
    api.getGitStatus.mockResolvedValue(status({ ahead: 0 }));
    api.gitPush.mockResolvedValue(status({ ahead: 0 }));

    await runProjectGitAction("push", { ...target, host: "box" });

    expect(api.gitPush).toHaveBeenCalledWith("/work/app", false, "box");
    expect(getActionError()).toMatchObject({ message: "app: nothing to push", tone: "success" });
  });

  it("surfaces a failed pull as a sticky error and still refreshes", async () => {
    api.getGitStatus.mockResolvedValue(status({}));
    api.gitPull.mockRejectedValue(Object.assign(new Error("CONFLICT"), { status: 500 }));

    await runProjectGitAction("pull", target);

    expect(getActionError()).toMatchObject({
      message: "app: git pull failed: CONFLICT (HTTP 500)",
      tone: "error",
    });
    expect(bus.emitLocal).toHaveBeenCalledTimes(1);
  });

  it("refuses a second run on the same project while one is in flight", async () => {
    api.getGitStatus.mockResolvedValue(status({}));
    let finish!: (s: GitStatus) => void;
    api.gitFetch.mockReturnValue(new Promise<GitStatus>((resolve) => (finish = resolve)));

    const first = runProjectGitAction("fetch", target);
    await vi.waitFor(() => expect(api.gitFetch).toHaveBeenCalled());
    await runProjectGitAction("fetch", target);

    expect(api.gitFetch).toHaveBeenCalledTimes(1);
    expect(getActionError()).toMatchObject({ message: "app: git fetch already running", tone: "success" });
    finish(status({}));
    await first;
  });
  it("passes the returned status on the git_status frame so listeners see the new branch", async () => {
    const after = status({ behind: 0, branch: "main" } as Partial<GitStatus>);
    api.getGitStatus.mockResolvedValue(status({ behind: 1 }));
    api.gitPull.mockResolvedValue(after);

    await runProjectGitAction("pull", target);

    expect(bus.emitLocal).toHaveBeenCalledWith(
      expect.objectContaining({ event: "git_status", project: "/work/app", data: after }),
    );
  });

  it("after a failed action, publishes the re-read status, never the stale before-status", async () => {
    const before = status({ behind: 1 });
    const reread = status({ behind: 1, branch: "conflicted" } as Partial<GitStatus>);
    api.getGitStatus.mockResolvedValueOnce(before).mockResolvedValueOnce(reread);
    api.gitPull.mockRejectedValue(new Error("CONFLICT"));

    await runProjectGitAction("pull", target);

    expect(bus.emitLocal).toHaveBeenCalledWith(
      expect.objectContaining({ event: "git_status", project: "/work/app", data: reread }),
    );
    expect(bus.emitLocal).not.toHaveBeenCalledWith(expect.objectContaining({ event: "git_status", data: before }));
    expect(bus.emitLocal).not.toHaveBeenCalledWith(expect.objectContaining({ event: "git_status", data: null }));
  });

  it("when the re-read also fails, publishes no git_status frame and calls console.error", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    api.getGitStatus
      .mockResolvedValueOnce(status({ behind: 1 }))
      .mockRejectedValueOnce(new Error("network down"));
    api.gitPull.mockRejectedValue(new Error("CONFLICT"));

    await runProjectGitAction("pull", target);

    expect(bus.emitLocal).not.toHaveBeenCalledWith(expect.objectContaining({ event: "git_status" }));
    expect(errSpy).toHaveBeenCalledWith(
      "app: could not re-read git status after git pull",
      expect.any(Error),
    );
    errSpy.mockRestore();
  });
});
