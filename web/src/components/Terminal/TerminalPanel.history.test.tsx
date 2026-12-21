import { act, render, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import TerminalPanel from "./TerminalPanel";
import { FakeTerminal } from "./ghosttyWebMock";

// The panel mounts asynchronously (it awaits the libghostty wasm load before the
// history restore starts), so fake-timer tests drain microtasks first.
async function flushMount() {
  await act(async () => {
    for (let i = 0; i < 20; i++) await Promise.resolve();
  });
}

const h = vi.hoisted(() => ({
  events: [] as string[],
  sockets: [] as MockSocket[],
}));

class MockSocket {
  static OPEN = 1;
  readyState = 1;
  binaryType = "";
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: unknown }) => void) | null = null;
  onerror: (() => void) | null = null;
  onclose:
    | ((event: { wasClean: boolean; code: number; reason: string }) => void)
    | null = null;
  send = vi.fn();
  close = vi.fn();

  constructor(public url: string) {
    h.events.push("socket");
    h.sockets.push(this);
  }
}

// The shared fake Terminal, with a full reset (the panel writes RIS, `ESC c`, never
// term.reset(): ghostty-web's reset() recreates the wasm terminal) also
// recorded in `events` so a test can assert it ran before the live socket opened.
const RIS = "\x1bc";
vi.mock("ghostty-web", async () => {
  const mod = (await import("./ghosttyWebMock")).ghosttyWebModule();
  class Terminal extends mod.Terminal {
    constructor(opts: Record<string, unknown>) {
      super(opts);
      const write = this.write;
      this.write = vi.fn((data: string | Uint8Array, cb?: () => void) => {
        if (data === RIS) h.events.push("reset");
        return write.call(this, data, cb);
      });
    }
  }
  return { ...mod, Terminal };
});
vi.mock("./ghosttyInternals", async () =>
  (await import("./ghosttyWebMock")).ghosttyInternalsMock(),
);
vi.mock("./terminalMouse", async () =>
  (await import("./ghosttyWebMock")).terminalMouseMock(),
);

vi.mock("./terminalLinkProvider", () => ({
  registerFileLinkProvider: vi.fn(() => ({ dispose: vi.fn() })),
  registerUrlLinkProvider: vi.fn(() => ({ dispose: vi.fn() })),
  urlAtPoint: vi.fn(() => null),
}));

// The key bar reads the composer quick actions on mount, which would consume
// one of the restore fetches this file queues in order. Quick actions are not
// under test here, so the hook returns an empty strip.
vi.mock("@/lib/quickActions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/quickActions")>()),
  useQuickActions: () => ({
    chips: [],
    loading: false,
    error: null,
    revision: "",
  }),
}));

vi.mock("@/api/client", () => ({
  // TerminalPanel mounts the voice recorder; its lifecycle reads these.
  api: {
    prewarmSpeech: () => Promise.resolve(true),
    cancelPrewarmSpeech: () => Promise.resolve(true),
  },
  apiPath: (path: string) => path,
  apiWsPath: (path: string) => `ws://localhost${path}`,
  remoteApiBase: (host?: string) =>
    host ? `/api/remote/${encodeURIComponent(host)}` : "",
  authHeaders: () => ({}),
  authToken: () => "token",
  isRemoteSession: () => false,
}));

vi.mock("../../stores/terminalStore", () => ({
  useTerminalState: () => ({
    markAlerted: vi.fn(),
    setOscTitle: vi.fn(),
    openTerminal: vi.fn(),
    closeTerminal: vi.fn(),
  }),
}));

vi.mock("@/lib/debug/terminalRegistry", () => ({
  registerTerminal: vi.fn(),
  unregisterTerminal: vi.fn(),
}));

function base64(text: string): string {
  return btoa(text);
}

function page(
  id: string,
  offset: number,
  text: string,
  snapshotEnd: number,
  eof: boolean,
) {
  return {
    id,
    offset,
    next_offset: offset + text.length,
    snapshot_end: snapshotEnd,
    eof,
    data: base64(text),
    state: "active",
  };
}

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  h.events.length = 0;
  h.sockets.length = 0;
  FakeTerminal.instances.length = 0;
  window.localStorage.clear();
  vi.stubGlobal("WebSocket", MockSocket as unknown as typeof WebSocket);
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal(
    "requestAnimationFrame",
    (() => 0) as unknown as typeof requestAnimationFrame,
  );
  vi.stubGlobal(
    "cancelAnimationFrame",
    (() => {}) as unknown as typeof cancelAnimationFrame,
  );
});

describe("TerminalPanel history restore handoff", () => {
  it("attaches with the restore snapshot cursor without resetting the restored terminal", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(jsonResponse(page("t1", 0, "hello", 11, false)))
        .mockResolvedValueOnce(jsonResponse(page("t1", 5, " world", 11, true))),
    );

    const { unmount } = render(
      <TerminalPanel
        id="t1"
        active
        projectPath="/project"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );

    await waitFor(() => expect(h.sockets).toHaveLength(1));

    expect(h.sockets[0].url).toContain("history_offset=11");
    // The server rejects anything above terminalHistoryMaxPage with a 400, and a
    // smaller page multiplies round-trips on a remote restore; pin the pairing.
    const fetchMock = (
      globalThis.fetch as unknown as { mock: { calls: [string][] } }
    ).mock;
    expect(fetchMock.calls[0][0]).toContain("limit=262144");
    expect(FakeTerminal.instances[0].reset).not.toHaveBeenCalled();
    expect(FakeTerminal.instances[0].write).not.toHaveBeenCalledWith(RIS);
    expect(h.events).toEqual(["socket"]);
    unmount();
  });

  it("resets partial restored output before attaching without a history cursor", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(
          jsonResponse(page("t1", 0, "partial", 12, false)),
        )
        .mockResolvedValueOnce(new Response("gone", { status: 404 })),
    );

    const { unmount } = render(
      <TerminalPanel
        id="t1"
        active
        projectPath="/project"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );

    await waitFor(() => expect(h.sockets).toHaveLength(1));

    expect(FakeTerminal.instances[0].reset).not.toHaveBeenCalled();
    expect(h.events.filter((e) => e === "reset")).toHaveLength(1);
    expect(h.sockets[0].url).not.toContain("history_offset=");
    expect(h.events.indexOf("reset")).toBeLessThan(h.events.indexOf("socket"));
    unmount();
  });

  it("uses the localStorage buffer and writes the explicit fallback marker for first-page 404", async () => {
    window.localStorage.setItem(
      "ocode.term.buf.t1",
      JSON.stringify({ text: "cached terminal output", cols: 80, rows: 24 }),
    );
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(new Response("missing", { status: 404 })),
    );

    const { unmount } = render(
      <TerminalPanel
        id="t1"
        active
        projectPath="/project"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );

    await waitFor(() => expect(h.sockets).toHaveLength(1));

    const writes = FakeTerminal.instances[0].write.mock.calls
      .map(([text]) => String(text))
      .join("");
    expect(writes).toContain("cached terminal output");
    expect(writes).toContain(
      "── local terminal cache fallback; server history unavailable ──",
    );
    expect(h.sockets[0].url).not.toContain("history_offset=");
    unmount();
  });

  it("omits the fallback marker on first-page 404 when there is no localStorage buffer", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(new Response("missing", { status: 404 })),
    );

    const { unmount } = render(
      <TerminalPanel
        id="t1"
        active
        projectPath="/project"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );

    await waitFor(() => expect(h.sockets).toHaveLength(1));

    const writes = FakeTerminal.instances[0].write.mock.calls
      .map(([text]) => String(text))
      .join("");
    expect(writes).not.toContain("local terminal cache fallback");
    expect(h.sockets[0].url).not.toContain("history_offset=");
    unmount();
  });

  it("persists the rendered buffer when the shell exits (desktop-quit path)", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(jsonResponse(page("t1", 0, "hello", 11, false)))
        .mockResolvedValueOnce(jsonResponse(page("t1", 5, " world", 11, true))),
    );

    const { unmount } = render(
      <TerminalPanel
        id="t1"
        active
        projectPath="/project"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );

    await waitFor(() => expect(h.sockets).toHaveLength(1));
    // A large final frame arrives right before the exit close and lands in
    // the chunked render queue; the close must flush it before saving, or
    // the persisted buffer would miss the last output.
    const finalOutput = `FINAL-${"x".repeat(70 * 1024)}`;
    h.sockets[0].onmessage?.({
      data: new TextEncoder().encode(finalOutput).buffer,
    });
    h.sockets[0].onclose?.({ wasClean: true, code: 1000, reason: "" });

    // ghostty-web parses synchronously, so the close handler's save has already
    // run; waitFor keeps the assertion robust against scheduling.
    await waitFor(() =>
      expect(window.localStorage.getItem("ocode.term.buf.t1")).not.toBeNull(),
    );

    const writes = FakeTerminal.instances[0].write.mock.calls
      .map(([text]) => String(text))
      .join("");
    expect(writes).toContain("FINAL-");
    expect(writes).toContain("[terminal session ended]");
    const saved = window.localStorage.getItem("ocode.term.buf.t1");
    expect(saved).not.toBeNull();
    unmount();
  });
});

// The live socket is only opened after the REST history restore settles, so a
// restore fetch that never settles would leave the terminal permanently blank.
// A remote project's history lives on the host, and after a desktop restart the
// host is usually still connecting: the endpoint answers 502/503. That is not a
// history failure, and treating it as one reset the buffer and attached a fresh
// shell — the restored terminal showed only new output and the scrollback looked
// lost. It must retry until the host answers, then replay normally.
describe("TerminalPanel remote history restore", () => {
  it("retries while the remote host is still connecting instead of attaching without restore", async () => {
    vi.useFakeTimers();
    try {
      const fetchMock = vi
        .fn()
        .mockResolvedValueOnce(new Response("{}", { status: 503 }))
        .mockResolvedValueOnce(
          jsonResponse(page("t1", 0, "restored-output", 15, true)),
        );
      vi.stubGlobal("fetch", fetchMock);

      const { unmount } = render(
        <TerminalPanel
          id="t1"
          active
          projectPath="/project"
          host="u@box"
          scrollbackLines={100}
          fontFamily="mono"
          fontSize={12}
        />,
      );
      await flushMount();

      // The 503 must NOT end the restore: no socket, no "attached without restore".
      expect(fetchMock).toHaveBeenCalledTimes(1);
      expect(h.sockets).toHaveLength(0);

      await act(async () => {
        vi.advanceTimersByTime(1000);
        await Promise.resolve();
        await Promise.resolve();
      });

      expect(fetchMock).toHaveBeenCalledTimes(2);
      expect(h.sockets).toHaveLength(1);
      expect(h.sockets[0].url).toContain("history_offset=15");
      const writes = FakeTerminal.instances[0].write.mock.calls
        .map(([text]) => String(text))
        .join("");
      expect(writes).toContain("restored-output");
      expect(writes).not.toContain("attached without restore");
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("gives up with the explicit banner when the host never answers", async () => {
    vi.useFakeTimers();
    try {
      vi.stubGlobal(
        "fetch",
        vi.fn(() => Promise.resolve(new Response("{}", { status: 502 }))),
      );
      const { unmount } = render(
        <TerminalPanel
          id="t1"
          active
          projectPath="/project"
          host="u@box"
          scrollbackLines={100}
          fontFamily="mono"
          fontSize={12}
        />,
      );
      await flushMount();

      // Retry budget is finite: keep advancing until the bounded restore window
      // expires, then the panel must attach instead of retrying forever.
      for (let i = 0; i < 10 && h.sockets.length === 0; i++) {
        await act(async () => {
          vi.advanceTimersByTime(9000);
          await Promise.resolve();
          await Promise.resolve();
        });
      }
      expect(h.sockets).toHaveLength(1);
      const writes = FakeTerminal.instances[0].write.mock.calls
        .map(([text]) => String(text))
        .join("");
      expect(writes).toContain("live terminal attached without restore");
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });
});

// Replaying before the first stable fit parses the log at the saved geometry and
// reflows it when the real fit lands, which is what clipped/duplicated the last
// row after a desktop restart. A panel WITH layout must wait for that fit.
describe("TerminalPanel restore layout ordering", () => {
  it("starts the history fetch only after the first stable fit", async () => {
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", ((cb: FrameRequestCallback) => {
      frames.push(cb);
      return frames.length;
    }) as unknown as typeof requestAnimationFrame);
    Object.defineProperty(HTMLElement.prototype, "clientWidth", {
      configurable: true,
      get: () => 800,
    });
    Object.defineProperty(HTMLElement.prototype, "clientHeight", {
      configurable: true,
      get: () => 400,
    });
    let observer: ResizeObserverCallback | null = null;
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(cb: ResizeObserverCallback) {
          observer = cb;
        }
        observe() {
          observer?.([], this as unknown as ResizeObserver);
        }
        disconnect() {}
      },
    );
    const fetchMock = vi
      .fn()
      .mockResolvedValue(jsonResponse(page("t1", 0, "hello", 5, true)));
    vi.stubGlobal("fetch", fetchMock);

    try {
      const { unmount } = render(
        <TerminalPanel
          id="t1"
          active
          projectPath="/project"
          scrollbackLines={100}
          fontFamily="mono"
          fontSize={12}
        />,
      );
      await flushMount();
      // The fit settles over two frames; the restore must not have run yet.
      expect(fetchMock).not.toHaveBeenCalled();

      await act(async () => {
        for (let i = 0; i < 6 && frames.length; i++) {
          const batch = frames.splice(0);
          for (const cb of batch) cb(0);
          await Promise.resolve();
        }
      });
      expect(fetchMock).toHaveBeenCalled();
      unmount();
    } finally {
      delete (HTMLElement.prototype as unknown as { clientWidth?: number })
        .clientWidth;
      delete (HTMLElement.prototype as unknown as { clientHeight?: number })
        .clientHeight;
    }
  });
});

// The restore timeout must attach the socket anyway (without a cursor) and say
// so, instead of hanging with no output.
describe("TerminalPanel history restore timeout", () => {
  it("attaches the live socket when the restore fetch never settles", async () => {
    vi.useFakeTimers();
    try {
      vi.stubGlobal(
        "fetch",
        vi.fn(() => new Promise<Response>(() => {})),
      );

      const { unmount } = render(
        <TerminalPanel
          id="t1"
          active
          projectPath="/project"
          scrollbackLines={100}
          fontFamily="mono"
          fontSize={12}
        />,
      );

      await flushMount();
      // Restore is still pending: the socket must not be open yet.
      expect(h.sockets).toHaveLength(0);

      await act(async () => {
        vi.advanceTimersByTime(15000);
        await Promise.resolve();
      });

      expect(h.sockets).toHaveLength(1);
      const writes = FakeTerminal.instances[0].write.mock.calls
        .map(([text]) => String(text))
        .join("");
      expect(writes).toContain("restore timed out");
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("does not open a second live socket when a stalled restore resolves after the timeout", async () => {
    vi.useFakeTimers();
    try {
      const deferred: { resolve?: (response: Response) => void } = {};
      vi.stubGlobal(
        "fetch",
        vi.fn(
          () =>
            new Promise<Response>((resolve) => {
              deferred.resolve = resolve;
            }),
        ),
      );

      const { unmount } = render(
        <TerminalPanel
          id="t1"
          active
          projectPath="/project"
          scrollbackLines={100}
          fontFamily="mono"
          fontSize={12}
        />,
      );

      await flushMount();
      await act(async () => {
        vi.advanceTimersByTime(15000);
        await Promise.resolve();
      });
      expect(h.sockets).toHaveLength(1);
      expect(h.sockets[0].readyState).toBe(MockSocket.OPEN);

      // The stalled REST fetch resolves after the timeout already aborted the
      // controller and attached the live socket. The success path must NOT
      // attach a second socket: two live sockets for one terminal id make the
      // server's supersede close them in turn, and each close reconnects —
      // the endless ~1s "connection lost" loop on remote terminals.
      deferred.resolve?.(new Response("missing", { status: 404 }));
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
        await Promise.resolve();
      });

      expect(h.sockets).toHaveLength(1);
      expect(h.sockets[0].readyState).toBe(MockSocket.OPEN);
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });
});

// Two live sockets for one terminal id on the host server supersede each other
// in turn: each new attach closes the previous socket, whose unexpected close
// arms another reconnect. The loop runs forever at the 1s backoff floor and
// makes a remote terminal print "[terminal connection lost — reconnecting in
// 1s…]" once per second. A socket that is no longer the panel's current one
// must never arm a reconnect or paint a lost banner.
describe("TerminalPanel reconnect supersede", () => {
  it("ignores onclose from a socket that was superseded by a later reconnect", async () => {
    vi.useFakeTimers();
    try {
      vi.stubGlobal(
        "fetch",
        vi.fn().mockResolvedValue(new Response("missing", { status: 404 })),
      );

      const { unmount } = render(
        <TerminalPanel
          id="t1"
          active
          projectPath="/project"
          scrollbackLines={100}
          fontFamily="mono"
          fontSize={12}
        />,
      );
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
        await Promise.resolve();
      });
      expect(h.sockets).toHaveLength(1);
      const first = h.sockets[0];

      // Unexpected drop: the panel arms a 1s reconnect, then opens a new socket.
      first.readyState = 3; // CLOSED
      await act(async () => {
        first.onclose?.({ wasClean: false, code: 1006, reason: "" });
      });
      await act(async () => {
        vi.advanceTimersByTime(1000);
        await Promise.resolve();
      });
      expect(h.sockets).toHaveLength(2);
      const second = h.sockets[1];
      expect(second.readyState).toBe(MockSocket.OPEN);

      // A late onclose from the superseded socket must be inert. Without the
      // socketRef guard it arms another reconnect and a third socket appears.
      await act(async () => {
        first.onclose?.({ wasClean: false, code: 1006, reason: "" });
        vi.advanceTimersByTime(5000);
        await Promise.resolve();
      });
      expect(h.sockets).toHaveLength(2);
      unmount();
    } finally {
      vi.useRealTimers();
    }
  });
});
