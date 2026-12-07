import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import type { GitStatus } from "../api/types";
import {
  GIT_COUNTS_POLL_MS,
  NO_GIT_COUNTS,
  __resetProjectGitCountsForTests,
  useProjectGitCounts,
} from "./projectGitCounts";
import { remoteHostRetryInMs } from "./remoteHostGate";

// ── Mocks ───────────────────────────────────────────────────────────────────
// api.getGitStatus is the only client call the store makes; eventBus is
// stubbed so no real SSE stream starts from a test.

const apiFake = vi.hoisted(() => ({
  calls: [] as Array<{ project?: string; host?: string }>,
  status: null as GitStatus | null,
  failNext: false,
  // The error a `failNext` read rejects with. Defaults to a plain Error (the
  // host answered: NOT an unreachable host); a test that wants the retry
  // window set a TypeError or a 502 ApiError-shaped error.
  failNextError: null as unknown,
  // When holdAll is set, requests stay pending until release() — a stand-in
  // for an unreachable remote host holding its request for the ssh timeout.
  holdAll: false,
  held: [] as Array<() => void>,
}));

vi.mock("../api/client", () => ({
  api: {
    getGitStatus: (project?: string, host?: string) => {
      apiFake.calls.push({ project, host });
      if (apiFake.failNext) {
        apiFake.failNext = false;
        return Promise.reject(
          apiFake.failNextError ?? new Error("git status unavailable"),
        );
      }
      if (apiFake.holdAll) {
        // Capture the snapshot AT CALL TIME: a real read returns the repo
        // state as of when the server ran it, so a read released after a
        // commit still carries the pre-commit counts.
        const snapshot = apiFake.status;
        return new Promise((resolve) => {
          apiFake.held.push(() =>
            resolve(
              snapshot ?? {
                branch: "main",
                staged_files: [],
                changed_files: [],
                has_changes: false,
                is_repo: true,
                ahead: 0,
                behind: 0,
                has_upstream: false,
              },
            ),
          );
        });
      }
      return Promise.resolve(
        apiFake.status ?? {
          branch: "main",
          staged_files: [],
          changed_files: [],
          has_changes: false,
          is_repo: true,
          ahead: 0,
          behind: 0,
          has_upstream: false,
        },
      );
    },
  },
}));

const busFake = vi.hoisted(() => ({
  handlers: new Map<string, Set<(env: unknown) => void>>(),
}));

vi.mock("./eventBus", () => ({
  eventBus: {
    on: (event: string, handler: (env: unknown) => void) => {
      let set = busFake.handlers.get(event);
      if (!set) {
        set = new Set();
        busFake.handlers.set(event, set);
      }
      set.add(handler);
      return () => busFake.handlers.get(event)?.delete(handler);
    },
  },
}));

function statusOf(over: Partial<GitStatus> = {}): GitStatus {
  return {
    branch: "main",
    staged_files: [],
    changed_files: [],
    conflicts: [],
    has_changes: true,
    is_repo: true,
    ahead: 0,
    behind: 0,
    has_upstream: false,
    ...over,
  };
}

function emitGitStatus(project: string, data: GitStatus = statusOf()): void {
  for (const handler of busFake.handlers.get("git_status") ?? []) {
    handler({ event: "git_status", project, seq: 1, data });
  }
}

/** Flush pending microtasks (and any setState they triggered). */
async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
  });
}

let errorSpy: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  apiFake.calls.length = 0;
  apiFake.status = null;
  apiFake.failNext = false;
  apiFake.failNextError = null;
  apiFake.holdAll = false;
  apiFake.held.length = 0;
  busFake.handlers.clear();
  __resetProjectGitCountsForTests();
  errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  __resetProjectGitCountsForTests();
  vi.useRealTimers();
  errorSpy.mockRestore();
});

// ── Tests ───────────────────────────────────────────────────────────────────

describe("useProjectGitCounts", () => {
  it("fetches on first subscription and reports staged, unstaged, and their total", async () => {
    apiFake.status = statusOf({
      staged_files: ["a.ts"],
      changed_files: ["b.ts", "c.ts"],
    });
    const { result } = renderHook(() => useProjectGitCounts("/proj"));

    await waitFor(() => expect(result.current.total).toBe(3));
    expect(result.current.staged).toBe(1);
    expect(result.current.unstaged).toBe(2);
    expect(result.current.isRepo).toBe(true);
    expect(apiFake.calls).toEqual([{ project: "/proj", host: undefined }]);
  });

  it("shares one request across every subscriber of the same project (row + rail)", async () => {
    apiFake.status = statusOf({ changed_files: ["only.ts"] });
    const row = renderHook(() => useProjectGitCounts("/proj"));
    const rail = renderHook(() => useProjectGitCounts("/proj"));

    await waitFor(() => expect(rail.result.current.total).toBe(1));
    expect(row.result.current.total).toBe(1);
    expect(apiFake.calls.length).toBe(1);
  });

  it("counts conflicted files in the total, and reports them separately", async () => {
    // A conflicted path is deliberately absent from staged_files and
    // changed_files (git listed it three times across those two lists), so the
    // badge must add the conflicts list or it silently undercounts exactly
    // when the user most needs to know something needs resolving.
    apiFake.status = statusOf({
      staged_files: ["a.ts"],
      changed_files: ["b.ts"],
      conflicts: [
        { path: "c.ts", code: "UU", ours: true, theirs: true },
        { path: "d.ts", code: "UD", ours: true, theirs: false },
      ],
    });
    const { result } = renderHook(() => useProjectGitCounts("/proj"));

    await waitFor(() => expect(result.current.total).toBe(4));
    expect(result.current.staged).toBe(1);
    expect(result.current.unstaged).toBe(1);
    expect(result.current.conflicted).toBe(2);
  });

  it("treats a status from a server without the conflicts field as zero, not a crash", async () => {
    // An older server omits the field entirely. The badge must keep working.
    const legacy = statusOf({ changed_files: ["b.ts"] });
    delete (legacy as { conflicts?: unknown }).conflicts;
    apiFake.status = legacy;

    const { result } = renderHook(() => useProjectGitCounts("/proj"));
    await waitFor(() => expect(result.current.total).toBe(1));
    expect(result.current.conflicted).toBe(0);
  });

  it("keeps entries separate per host, so one path on two machines never shares counts", async () => {
    apiFake.status = statusOf({ changed_files: ["local.ts"] });
    const local = renderHook(() => useProjectGitCounts("/same/path"));
    apiFake.status = statusOf({ staged_files: ["r1.ts", "r2.ts"] });
    const remote = renderHook(() =>
      useProjectGitCounts("/same/path", "devbox"),
    );

    await waitFor(() => expect(remote.result.current.staged).toBe(2));
    await waitFor(() => expect(local.result.current.unstaged).toBe(1));
    expect(local.result.current.staged).toBe(0);
    expect(apiFake.calls).toEqual([
      { project: "/same/path", host: undefined },
      { project: "/same/path", host: "devbox" },
    ]);
  });

  it("re-reads through the entry's own host when the bus pushes git_status for the project", async () => {
    apiFake.status = statusOf({ changed_files: ["one.ts"] });
    const { result } = renderHook(() => useProjectGitCounts("/proj", "devbox"));
    await waitFor(() => expect(result.current.total).toBe(1));

    apiFake.status = statusOf({ changed_files: ["one.ts", "two.ts"] });
    act(() => emitGitStatus("/proj"));

    await waitFor(() => expect(result.current.total).toBe(2));
    // The envelope has no host and its payload is never applied directly —
    // the refresh must go out with the entry's own host.
    expect(apiFake.calls[apiFake.calls.length - 1]).toEqual({
      project: "/proj",
      host: "devbox",
    });
  });

  // Regression: a git_status push landing while a read is in flight used to
  // be dropped (refresh() returned early on inFlight). The read that
  // finishes saw the repo BEFORE the change that fired the push — e.g. a
  // commit in the Git tab — so the sidebar badge kept showing the old
  // counts until the next 60s poll, while the Git tab (its own read) was
  // already clean. For a remote project the in-flight read can sit in the
  // host queue behind a slow ssh exec, stretching the stale window to
  // minutes. The trigger must be remembered and re-read once on settle —
  // the same `rerun` contract TopTabs already honors.
  it("re-reads when a git_status push lands mid-read, so the newer counts win", async () => {
    apiFake.holdAll = true;
    apiFake.status = statusOf({ changed_files: ["one.ts", "two.ts"] });
    const { result } = renderHook(() => useProjectGitCounts("/proj", "devbox"));
    await flush();
    // The first read is in flight (held); the badge still shows nothing.
    expect(apiFake.calls.length).toBe(1);
    expect(result.current.total).toBe(0);

    // The repo changes (commit) while that read is still out: the server
    // push arrives mid-read. The held read resolves with the PRE-change
    // snapshot, so applying it would leave the badge at 2.
    apiFake.status = statusOf({ has_changes: false });
    act(() => emitGitStatus("/proj"));
    // Release the pre-change read: it applies its stale counts (2), and the
    // mid-read push must then trigger exactly one rerun, which reads the
    // CURRENT (clean) snapshot and wins.
    await act(async () => {
      for (const release of apiFake.held.splice(0)) release();
    });
    await flush();
    expect(result.current.total).toBe(2);

    await act(async () => {
      for (const release of apiFake.held.splice(0)) release();
    });
    await flush();
    await waitFor(() => expect(result.current.total).toBe(0));
    expect(apiFake.calls.length).toBe(2);
  });

  it("ignores a git_status event for a different project", async () => {
    apiFake.status = statusOf({ changed_files: ["one.ts"] });
    const { result } = renderHook(() => useProjectGitCounts("/proj"));
    await waitFor(() => expect(result.current.total).toBe(1));

    act(() => emitGitStatus("/other"));
    await flush();
    expect(apiFake.calls.length).toBe(1);
  });

  it("never fetches while disabled, and reports no changes until it is enabled", async () => {
    apiFake.status = statusOf({ changed_files: ["remote.ts"] });
    const { result, rerender } = renderHook(
      ({ enabled }: { enabled: boolean }) =>
        useProjectGitCounts("/proj", "devbox", enabled),
      { initialProps: { enabled: false } },
    );

    await flush();
    expect(apiFake.calls.length).toBe(0);
    expect(result.current).toBe(NO_GIT_COUNTS);

    rerender({ enabled: true });
    await waitFor(() => expect(result.current.total).toBe(1));

    // Host disconnects: the badge must clear rather than show stale counts.
    rerender({ enabled: false });
    await flush();
    expect(result.current).toBe(NO_GIT_COUNTS);
    expect(apiFake.calls.length).toBe(1);
  });

  it("keeps the last known counts when a refresh fails", async () => {
    apiFake.status = statusOf({ changed_files: ["one.ts", "two.ts"] });
    const { result } = renderHook(() => useProjectGitCounts("/proj"));
    await waitFor(() => expect(result.current.total).toBe(2));

    apiFake.failNext = true;
    act(() => emitGitStatus("/proj"));
    await waitFor(() => expect(apiFake.calls.length).toBe(2));
    await flush();

    expect(result.current.total).toBe(2);
    expect(errorSpy).toHaveBeenCalled();
  });

  it("polls on the interval while mounted and stops after the last subscriber unmounts", async () => {
    vi.useFakeTimers();
    const { unmount } = renderHook(() => useProjectGitCounts("/proj"));
    await flush();
    expect(apiFake.calls.length).toBe(1);

    await act(async () => {
      vi.advanceTimersByTime(GIT_COUNTS_POLL_MS);
    });
    await flush();
    expect(apiFake.calls.length).toBe(2);

    unmount();
    await act(async () => {
      vi.advanceTimersByTime(GIT_COUNTS_POLL_MS * 5);
    });
    await flush();
    expect(apiFake.calls.length).toBe(2);
    // The bus subscription is released with the last row too.
    expect(busFake.handlers.get("git_status")?.size ?? 0).toBe(0);
  });

  it("asks a remote host for one project at a time, not every project at once", async () => {
    apiFake.holdAll = true;
    for (const p of ["/a", "/b", "/c", "/d"])
      renderHook(() => useProjectGitCounts(p, "devbox"));
    await flush();
    expect(apiFake.calls.length).toBe(1);
  });

  // The queue must not starve the projects that did not win the first slot.
  // A mutex-style gate (drop whoever asks while another read is in flight)
  // always lets the first-registered project win every tick, so the others'
  // badges freeze forever on a perfectly healthy host.
  it("serves every project on a host eventually, not just the first one", async () => {
    vi.useFakeTimers();
    apiFake.holdAll = true;
    for (const p of ["/a", "/b", "/c"])
      renderHook(() => useProjectGitCounts(p, "devbox"));
    await flush();
    // One read is in flight; the others are queued behind it.
    expect(apiFake.calls.length).toBe(1);

    // Let the held reads settle, one after the other.
    for (let i = 0; i < 5; i++) {
      await act(async () => {
        for (const release of apiFake.held.splice(0)) release();
        vi.advanceTimersByTime(GIT_COUNTS_POLL_MS);
      });
      await flush();
    }

    const asked = new Set(apiFake.calls.map((c) => c.project));
    expect([...asked].sort()).toEqual(["/a", "/b", "/c"]);
  });

  it("leaves a remote host that failed alone for the retry window, then asks again", async () => {
    vi.useFakeTimers();
    apiFake.failNext = true;
    // Only an unreachable host opens the window: a 502 or a network TypeError.
    apiFake.failNextError = new TypeError("Failed to fetch");
    renderHook(() => useProjectGitCounts("/a", "devbox"));
    await flush();
    expect(apiFake.calls.length).toBe(1);

    await act(async () => {
      vi.advanceTimersByTime(GIT_COUNTS_POLL_MS);
    });
    await flush();
    expect(apiFake.calls.length).toBe(1);

    await act(async () => {
      vi.advanceTimersByTime(GIT_COUNTS_POLL_MS);
    });
    await flush();
    expect(apiFake.calls.length).toBe(2);
  });

  it("does not blacklist the whole host when a project read fails for a non-host reason", async () => {
    vi.useFakeTimers();
    apiFake.failNext = true;
    // The host ANSWERED: a 404/403/unknown-project is not an unreachable host,
    // so it must not arm the host-wide retry window. Regressing this froze
    // every terminal and panel on the host for two minutes after one bad
    // project read (TODO.md W: projectGitCounts blacklists the whole host).
    apiFake.failNextError = Object.assign(new Error("unknown project"), {
      status: 400,
    });
    renderHook(() => useProjectGitCounts("/a", "devbox"));
    await flush();
    expect(apiFake.calls.length).toBe(1);
    expect(remoteHostRetryInMs("devbox")).toBe(0);

    // The very next tick asks again — no window was armed.
    await act(async () => {
      vi.advanceTimersByTime(GIT_COUNTS_POLL_MS);
    });
    await flush();
    expect(apiFake.calls.length).toBe(2);
    expect(remoteHostRetryInMs("devbox")).toBe(0);
  });

  it("re-probes a directory that is not a repo only every 5 minutes", async () => {
    vi.useFakeTimers();
    apiFake.status = statusOf({ is_repo: false, has_changes: false });
    renderHook(() => useProjectGitCounts("/not-a-repo"));
    await flush();
    expect(apiFake.calls.length).toBe(1);

    // Four poll ticks inside the backoff window: no request.
    await act(async () => {
      vi.advanceTimersByTime(GIT_COUNTS_POLL_MS * 4);
    });
    await flush();
    expect(apiFake.calls.length).toBe(1);

    // The fifth tick reaches the backoff horizon: probe again.
    await act(async () => {
      vi.advanceTimersByTime(GIT_COUNTS_POLL_MS);
    });
    await flush();
    expect(apiFake.calls.length).toBe(2);
  });

  it("reports a clean repo as zero changes (the badge never renders for it)", async () => {
    apiFake.status = statusOf({ has_changes: false });
    const { result } = renderHook(() => useProjectGitCounts("/clean"));
    await waitFor(() => expect(result.current.isRepo).toBe(true));
    expect(result.current.total).toBe(0);
    expect(result.current.staged).toBe(0);
    expect(result.current.unstaged).toBe(0);
  });
});
