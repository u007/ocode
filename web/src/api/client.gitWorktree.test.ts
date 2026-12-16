import { beforeEach, describe, expect, it, vi } from "vitest";

// Worktree calls for a remote project go through the host's reverse proxy
// (/api/remote/<host>/api/git/worktree*), where the host runs its own local
// handlers. The ?project= param is kept and ?host= is never sent.

describe("git worktree API client", () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.resetModules();
    sessionStorage.clear();
    window.history.replaceState(null, "", "/");
    fetchSpy = vi.fn(async () => new Response(JSON.stringify([]), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    }));
    vi.stubGlobal("fetch", fetchSpy);
  });

  it("lists worktrees locally when no host is given", async () => {
    const { api } = await import("./client");
    await api.gitWorktrees("/proj");

    expect(fetchSpy.mock.calls[0][0]).toBe("/api/git/worktrees?project=%2Fproj");
  });

  it("lists worktrees through the remote proxy with the host in the path", async () => {
    const { api } = await import("./client");
    await api.gitWorktrees("~/app", { host: "devbox" });

    const url = fetchSpy.mock.calls[0][0] as string;
    expect(url.startsWith("/api/remote/devbox/api/git/worktrees?")).toBe(true);
    expect(url).toContain("project=");
    expect(url).not.toContain("host=");
  });

  it("creates a worktree through the remote proxy", async () => {
    const { api } = await import("./client");
    await api.gitWorktreeCreate("feat", "~/app", "devbox");

    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url.startsWith("/api/remote/devbox/api/git/worktree?")).toBe(true);
    expect(url).not.toContain("host=");
    expect(init.method).toBe("POST");
    expect(init.body).toBe(JSON.stringify({ branch: "feat" }));
  });

  it("removes a worktree through the remote proxy", async () => {
    const { api } = await import("./client");
    await api.gitWorktreeRemove("/home/u/app/.worktrees/feat", true, "~/app", "devbox");

    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url.startsWith("/api/remote/devbox/api/git/worktree/remove?")).toBe(true);
    expect(url).not.toContain("host=");
    expect(init.method).toBe("POST");
    expect(init.body).toBe(JSON.stringify({ path: "/home/u/app/.worktrees/feat", force: true }));
  });

  it("keeps local create and remove on the bare routes", async () => {
    const { api } = await import("./client");
    await api.gitWorktreeCreate("feat", "/proj");
    await api.gitWorktreeRemove("/proj/.worktrees/feat", false, "/proj");

    expect(fetchSpy.mock.calls[0][0]).toBe("/api/git/worktree?project=%2Fproj");
    expect(fetchSpy.mock.calls[1][0]).toBe("/api/git/worktree/remove?project=%2Fproj");
  });

  // The proxy admits on ?project= and falls back to X-Ocode-Project. Both are
  // sent for a remote call, and neither is sent for a local one.
  it("sends the project header for remote calls and not for local ones", async () => {
    const { api } = await import("./client");
    await api.gitWorktrees("~/app", { host: "devbox" });
    await api.gitWorktreeCreate("feat", "~/app", "devbox");
    await api.gitWorktreeRemove("/home/u/app/.worktrees/feat", false, "~/app", "devbox");
    await api.gitWorktrees("/proj");
    await api.gitWorktreeCreate("feat", "/proj");
    await api.gitWorktreeRemove("/proj/.worktrees/feat", false, "/proj");

    const header = (i: number) => (fetchSpy.mock.calls[i][1] as RequestInit).headers as Headers;
    expect(header(0).get("X-Ocode-Project")).toBe("~/app");
    expect(header(1).get("X-Ocode-Project")).toBe("~/app");
    expect(header(2).get("X-Ocode-Project")).toBe("~/app");
    expect(header(3).get("X-Ocode-Project")).toBeNull();
    expect(header(4).get("X-Ocode-Project")).toBeNull();
    expect(header(5).get("X-Ocode-Project")).toBeNull();
  });
});
