import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, act, waitFor } from "@testing-library/react";
import { useState } from "react";

// Harness: a component that mounts the hook with fixed params and records
// status/error transitions.
const { useCdpSocket } = await import("./useCdpSocket");
const { browserActions, browserStore } = await import("../../lib/browserStore");

let lastApi: ReturnType<typeof useCdpSocket> | null = null;
function Harness(props: { stateKey: "tab:abc"; host: string; base: string | null; enabled: boolean; acceptFrames?: boolean }) {
  const api = useCdpSocket(props.stateKey, props.base, props.host, props.enabled, props.acceptFrames);
  lastApi = api;
  const [status, setStatus] = useState(api.status);
  // keep a re-render on status change
  if (api.status !== status) setStatus(api.status);
  return (
    <div>
      <span data-testid="status">{api.status}</span>
      <span data-testid="error">{api.error ?? ""}</span>
    </div>
  );
}

// FakeWebSocket: minimal spec-compliant double installed on globalThis.
class FakeWebSocket {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSING = 2;
  static CLOSED = 3;
  static instances: FakeWebSocket[] = [];
  url: string;
  binaryType = "blob";
  readyState = 0;
  onopen: (() => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  sent: (string | ArrayBuffer)[] = [];
  closed = false;
  constructor(url: string) {
    this.url = url;
    FakeWebSocket.instances.push(this);
  }
  send(data: string | ArrayBuffer) {
    this.sent.push(data);
  }
  close() {
    this.closed = true;
    this.readyState = 3;
    if (!this.onclose) return;
    const cb = this.onclose;
    this.onclose = null;
    cb();
  }
  // test helpers
  serverOpen() {
    this.readyState = 1;
    this.onopen?.();
  }
  serverMessage(data: string | ArrayBuffer) {
    this.onmessage?.(new MessageEvent("message", { data }));
  }
  serverClose() {
    this.readyState = 3;
    const cb = this.onclose;
    this.onclose = null;
    cb?.();
  }
}

const mockGrant = vi.hoisted(() =>
  vi.fn(async (_key: string, _host: string) => "GRANT-" + Math.random().toString(36).slice(2)),
);

const mockStreamViaMain = vi.hoisted(() => vi.fn((_host: string) => false));

const mockBrowseCdpWsConnection = vi.hoisted(() =>
  vi.fn((key: string, grant: string, _host: string) => ({
    url: `wss://main.example/api/browse/cdp/${key}?__grant=${grant}`,
    protocols: undefined,
  })),
);

vi.mock("../../api/client", () => ({
  mintBrowseGrant: (key: string, host: string) => mockGrant(key, host),
  getBrowseStreamViaMain: (host: string) => mockStreamViaMain(host),
  browseCdpWsConnection: (key: string, grant: string, host: string) => mockBrowseCdpWsConnection(key, grant, host),
}));

beforeEach(() => {
  FakeWebSocket.instances = [];
  vi.stubGlobal("WebSocket", FakeWebSocket as unknown as typeof WebSocket);
  mockGrant.mockClear();
  mockStreamViaMain.mockClear();
  mockBrowseCdpWsConnection.mockClear();
  mockStreamViaMain.mockReturnValue(false);
  // Fake timers with immediate microtask draining: the hook's grant promise
  // chain resolves on microtasks, and waitFor polls on timers — this config
  // lets both progress deterministically.
  vi.useFakeTimers({ shouldAdvanceTime: true });
  browserStore.setState(() => ({ byKey: {} }));
  browserActions.open("tab:abc");
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

function lastSocket(): FakeWebSocket {
  return FakeWebSocket.instances[FakeWebSocket.instances.length - 1];
}

describe("useCdpSocket", () => {
  it("mints a grant and opens the __cdp ws URL with arraybuffer binary type", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    const grant = await mockGrant.mock.results[0].value;
    // stateKey is percent-encoded in the path; compare decoded form.
    expect(decodeURIComponent(ws.url)).toBe(
      "ws://127.0.0.1:54321/b/tab:abc/__cdp?__grant=" + grant,
    );
    expect(ws.binaryType).toBe("arraybuffer");
  });

  it("converts https base to wss", async () => {
    render(<Harness stateKey="tab:abc" host="" base="https://browse.example" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    expect(lastSocket().url).toMatch(/^wss:\/\//);
  });

  it("does not connect when disabled", () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled={false} />);
    expect(FakeWebSocket.instances.length).toBe(0);
  });

  it("streams over the main origin, not the browse listener, when the client is on another device", async () => {
    mockStreamViaMain.mockReturnValue(true);
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    expect(lastSocket().url).toMatch(/^wss:\/\/main\.example\/api\/browse\/cdp\/tab:abc\?__grant=/);
    expect(mockBrowseCdpWsConnection).toHaveBeenCalledWith("tab:abc", expect.any(String), "");
  });

  it("uses the tab's project host for the grant, the stream check and the main-origin socket", async () => {
    mockStreamViaMain.mockReturnValue(true);
    render(<Harness stateKey="tab:abc" host="ssh:box" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    expect(mockGrant).toHaveBeenCalledWith("tab:abc", "ssh:box");
    expect(mockStreamViaMain).toHaveBeenCalledWith("ssh:box");
    expect(mockBrowseCdpWsConnection).toHaveBeenCalledWith("tab:abc", expect.any(String), "ssh:box");
  });

  it("queues sends before open and flushes in order", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => {
      lastApi!.send({ t: "back" });
      lastApi!.send({ t: "nav", url: "https://a.com/" });
    });
    expect(ws.sent).toEqual([]); // still queued (CONNECTING)
    act(() => ws.serverOpen());
    expect(ws.sent).toEqual([JSON.stringify({ t: "back" }), JSON.stringify({ t: "nav", url: "https://a.com/" })]);
  });

  it("routes fileChooser messages to onFileChooser subscribers", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());
    const seen: boolean[] = [];
    const off = lastApi!.onFileChooser((multiple) => seen.push(multiple));
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "fileChooser", multiple: true }));
    });
    expect(seen).toEqual([true]);
    off();
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "fileChooser", multiple: false }));
    });
    expect(seen).toEqual([true]);
  });

  it("routes findResult messages to onFindResult subscribers", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());
    const seen: { query?: string; found: boolean; active: number; total: number }[] = [];
    const off = lastApi!.onFindResult((res) => seen.push(res));
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "findResult", query: "hello", found: true, active: 2, total: 5 }));
    });
    expect(seen).toEqual([{ query: "hello", found: true, active: 2, total: 5 }]);
    off();
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "findResult", query: "hello", found: false, active: 0, total: 0 }));
    });
    expect(seen).toEqual([{ query: "hello", found: true, active: 2, total: 5 }]);
  });

  it("routes console telemetry into browserActions.pushConsole", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => {
      ws.serverOpen();
      ws.serverMessage(JSON.stringify({ t: "console", level: "warn", args: ["a", "b"], ts: 42 }));
    });
    const evs = browserStore.state.byKey["tab:abc"].consoleEvents;
    expect(evs.length).toBe(1);
    expect(evs[0]).toEqual({ level: "warn", text: "a b", ts: 42 });
  });

  it("routes network telemetry into browserActions.pushNetwork", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => {
      ws.serverOpen();
      ws.serverMessage(JSON.stringify({ t: "network", method: "GET", url: "https://x/", status: 200, durationMs: 7, ts: 9 }));
    });
    const evs = browserStore.state.byKey["tab:abc"].networkEvents;
    expect(evs.length).toBe(1);
    expect(evs[0].durationMs).toBe(7);
  });

  it("routes perfState into perfRecording (attach sync + toggle ack)", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => {
      ws.serverOpen();
      ws.serverMessage(JSON.stringify({ t: "perfState", recording: false }));
    });
    expect(browserStore.state.byKey["tab:abc"].perfRecording).toBe(false);
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "perfState", recording: true }));
    });
    expect(browserStore.state.byKey["tab:abc"].perfRecording).toBe(true);
  });

  it("decodes binary frames big-endian into an ImageBitmap and fires onFrame callbacks", async () => {
    // jsdom has no createImageBitmap; stub it and assert the hook decodes
    // the JPEG payload through it instead of forwarding raw bytes (which
    // drawImage rejects, leaving ChromeViewport's spinner up forever).
    const bitmap = { width: 640, height: 480, close: vi.fn() } as unknown as ImageBitmap;
    const create = vi.fn(async (_blob: Blob) => bitmap);
    (globalThis as unknown as { createImageBitmap: typeof create }).createImageBitmap = create;
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    const seen: { bitmap: ImageBitmap; w: number; h: number }[] = [];
    act(() => lastApi!.onFrame((b, w, h) => seen.push({ bitmap: b, w, h })));
    act(() => ws.serverOpen());
    const buf = new ArrayBuffer(12);
    const dv = new DataView(buf);
    dv.setUint32(0, 640);
    dv.setUint32(4, 480);
    new Uint8Array(buf, 8).set([0xff, 0xd8, 0xff, 0xd9]); // minimal jpeg markers
    act(() => ws.serverMessage(buf));
    await waitFor(() => expect(seen).toEqual([{ bitmap, w: 640, h: 480 }]));
    expect(create).toHaveBeenCalledTimes(1);
    const blob = create.mock.calls[0][0];
    expect(blob).toBeInstanceOf(Blob);
    expect(blob.type).toBe("image/jpeg");
    expect(blob.size).toBe(4);
  });

  it("keeps only the newest frame waiting while a decode is in flight", async () => {
    // A slow decoder must not queue every frame: that backlog grew the desktop
    // webview by ~1 GB per 20 s on a live remote screencast.
    const resolvers: ((b: ImageBitmap) => void)[] = [];
    const create = vi.fn((_blob: Blob) => new Promise<ImageBitmap>((r) => resolvers.push(r)));
    (globalThis as unknown as { createImageBitmap: typeof create }).createImageBitmap = create;
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    const seen: number[] = [];
    act(() => lastApi!.onFrame((_b, w) => seen.push(w)));
    act(() => ws.serverOpen());
    const frame = (w: number) => {
      const buf = new ArrayBuffer(12);
      new DataView(buf).setUint32(0, w);
      new DataView(buf).setUint32(4, 1);
      return buf;
    };
    for (const w of [1, 2, 3, 4, 5]) act(() => ws.serverMessage(frame(w)));
    expect(create).toHaveBeenCalledTimes(1); // frame 1 decoding; 2-4 dropped, 5 waits
    const bitmap = { close: vi.fn() } as unknown as ImageBitmap;
    await act(async () => resolvers[0](bitmap));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(2));
    await act(async () => resolvers[1](bitmap));
    await waitFor(() => expect(seen).toEqual([1, 5]));
    expect(create).toHaveBeenCalledTimes(2);
  });

  it("does not decode background frames while keeping the socket connected", async () => {
    const create = vi.fn(async (_blob: Blob) => ({ close: vi.fn() } as unknown as ImageBitmap));
    (globalThis as unknown as { createImageBitmap: typeof create }).createImageBitmap = create;
    const { rerender } = render(
      <Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled acceptFrames={false} />,
    );
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());

    const buf = new ArrayBuffer(12);
    const dv = new DataView(buf);
    dv.setUint32(0, 640);
    dv.setUint32(4, 480);
    new Uint8Array(buf, 8).set([0xff, 0xd8, 0xff, 0xd9]);
    act(() => ws.serverMessage(buf));
    await Promise.resolve();
    expect(create).not.toHaveBeenCalled();
    expect(ws.closed).toBe(false);

    rerender(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled acceptFrames />);
    act(() => ws.serverMessage(buf));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(ws.closed).toBe(false);
  });

  it("correlates DOM requests and unwraps describeNode responses", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());

    let nodePromise!: Promise<unknown>;
    act(() => {
      nodePromise = lastApi!.getNodeAt(12, 34);
    });
    const request = JSON.parse(ws.sent[0] as string) as { requestId: string; method: string; params: unknown };
    expect(request.method).toBe("DOM.getNodeForLocation");
    expect(request.params).toEqual({ x: 12, y: 34 });
    act(() => ws.serverMessage(JSON.stringify({ t: "cdp_response", requestId: request.requestId, result: { backendNodeId: 8 } })));
    await expect(nodePromise).resolves.toEqual({ backendNodeId: 8 });

    let descriptionPromise!: Promise<unknown>;
    act(() => {
      descriptionPromise = lastApi!.describeNode(8);
    });
    const descriptionRequest = JSON.parse(ws.sent[1] as string) as { requestId: string; method: string; params: unknown };
    expect(descriptionRequest.method).toBe("DOM.describeNode");
    expect(descriptionRequest.params).toEqual({ backendNodeId: 8, depth: 0, pierce: false });
    act(() => ws.serverMessage(JSON.stringify({
      t: "cdp_response",
      requestId: descriptionRequest.requestId,
      result: { node: { nodeId: 7, nodeName: "A", attributes: ["href", "https://example.com/"] } },
    })));
    await expect(descriptionPromise).resolves.toEqual({ nodeId: 7, nodeName: "A", attributes: ["href", "https://example.com/"] });
  });

  it("rejects DOM requests on timeout and ignores late responses", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());
    let requestPromise!: Promise<unknown>;
    act(() => {
      requestPromise = lastApi!.getNodeAt(1, 2);
    });
    const request = JSON.parse(ws.sent[0] as string) as { requestId: string };
    act(() => vi.advanceTimersByTime(5000));
    await expect(requestPromise).rejects.toThrow("timeout");
    act(() => ws.serverMessage(JSON.stringify({ t: "cdp_response", requestId: request.requestId, result: { nodeId: 9 } })));
  });

  it("rejects pending DOM requests when the socket disconnects", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());
    let requestPromise!: Promise<unknown>;
    act(() => {
      requestPromise = lastApi!.getNodeAt(1, 2);
      ws.serverClose();
    });
    await expect(requestPromise).rejects.toThrow("disconnected");
  });

  it("maps backendNodeIds with DOM.pushNodesByBackendIdsToFrontend", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());

    let pushPromise!: Promise<unknown>;
    act(() => {
      pushPromise = lastApi!.pushNodesByBackendIds([8]);
    });
    const request = JSON.parse(ws.sent[0] as string) as { requestId: string; method: string; params: unknown };
    expect(request.method).toBe("DOM.pushNodesByBackendIdsToFrontend");
    expect(request.params).toEqual({ backendNodeIds: [8] });
    act(() => ws.serverMessage(JSON.stringify({ t: "cdp_response", requestId: request.requestId, result: { nodeIds: [42] } })));
    await expect(pushPromise).resolves.toEqual({ nodeIds: [42] });
  });

  it("times DOM.getDocument out at 15 s, while other requests still time out at 5 s", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());

    const outcomes: Record<string, string> = {};
    act(() => {
      lastApi!.getDocument().then(() => { outcomes.doc = "resolved"; }, (err: Error) => { outcomes.doc = err.message; });
      lastApi!.getNodeAt(1, 2).then(() => { outcomes.node = "resolved"; }, (err: Error) => { outcomes.node = err.message; });
    });

    // Past 5 s: the node lookup has timed out, the whole-document fetch has not.
    await act(async () => {
      vi.advanceTimersByTime(5000);
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });
    expect(outcomes).toEqual({ node: "timeout" });

    // Still inside the 15 s bound (well short of it, so real-clock drift
    // under shouldAdvanceTime cannot flip the result).
    await act(async () => {
      vi.advanceTimersByTime(9000);
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });
    expect(outcomes).toEqual({ node: "timeout" });

    // Past 15 s: the document request has timed out too.
    await act(async () => {
      vi.advanceTimersByTime(2000);
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });
    expect(outcomes).toEqual({ node: "timeout", doc: "timeout" });
  });

  it("reconnects with new grant + backoff on close without error", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const first = lastSocket();
    act(() => {
      first.serverOpen();
      first.serverClose();
    });
    expect(lastApi!.status).toBe("reconnecting");
    // 500ms backoff
    act(() => vi.advanceTimersByTime(500));
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(2));
    const grants = mockGrant.mock.calls.length;
    expect(grants).toBeGreaterThanOrEqual(2); // fresh grant per attempt
    // 1s
    act(() => {
      lastSocket().serverClose();
    });
    act(() => vi.advanceTimersByTime(500));
    expect(FakeWebSocket.instances.length).toBe(2);
    act(() => vi.advanceTimersByTime(500));
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(3));
    // 2s
    act(() => {
      lastSocket().serverClose();
    });
    act(() => vi.advanceTimersByTime(3500));
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(4));
    // cap at 5s
    act(() => {
      lastSocket().serverClose();
    });
    act(() => vi.advanceTimersByTime(4999));
    expect(FakeWebSocket.instances.length).toBe(4);
    act(() => vi.advanceTimersByTime(1));
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(5));
  });

  it("error message sets error state, closes, and does not reconnect", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => {
      ws.serverOpen();
      ws.serverMessage(JSON.stringify({ t: "error", message: "chrome not found — set browser.chrome_path" }));
    });
    expect(lastApi!.status).toBe("closed");
    expect(lastApi!.error).toBe("chrome not found — set browser.chrome_path");
    act(() => vi.advanceTimersByTime(10000));
    expect(FakeWebSocket.instances.length).toBe(1); // no reconnect
  });

  // A shared tab's screencast has ONE sink. When another window/device takes
  // it, the server sends "detached" (not "error"): the viewer must keep its
  // panel and offer "Take over", and must NOT auto-reconnect — that would
  // ping-pong the two viewers forever.
  it("a detached frame stops reconnecting and reconnect() re-attaches", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => {
      ws.serverOpen();
      ws.serverMessage(JSON.stringify({ t: "detached", reason: "superseded" }));
    });
    expect(lastApi!.status).toBe("closed");
    expect(lastApi!.detached).toBe("superseded");
    expect(lastApi!.error).toBeNull();
    act(() => vi.advanceTimersByTime(10000));
    expect(FakeWebSocket.instances.length).toBe(1); // no auto-reconnect

    act(() => lastApi!.reconnect());
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(2));
    expect(lastApi!.detached).toBeNull();
  });

  it("unmount closes the socket without reconnecting", async () => {
    const { unmount } = render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());
    unmount();
    expect(ws.closed).toBe(true);
    act(() => vi.advanceTimersByTime(10000));
    expect(FakeWebSocket.instances.length).toBe(1);
  });

  it("toggle enabled=false closes the socket", async () => {
    const { rerender } = render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());
    rerender(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled={false} />);
    expect(ws.closed).toBe(true);
  });
});

describe("useCdpSocket login autofill", () => {
  async function openSocket() {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    act(() => ws.serverOpen());
    return ws;
  }

  it("delivers a captured login to onVaultCaptured subscribers", async () => {
    const ws = await openSocket();
    const seen: { username: string; password: string }[] = [];
    const off = lastApi!.onVaultCaptured((cred) => seen.push(cred));
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "vaultCaptured", username: "alice", password: "pw-1" }));
    });
    expect(seen).toEqual([{ username: "alice", password: "pw-1" }]);
    off();
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "vaultCaptured", username: "bob", password: "pw-2" }));
    });
    expect(seen).toHaveLength(1);
  });

  it("coerces a missing username to an empty string instead of the text 'undefined'", async () => {
    const ws = await openSocket();
    const seen: { username: string; password: string }[] = [];
    const off = lastApi!.onVaultCaptured((cred) => seen.push(cred));
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "vaultCaptured", password: "pw-1" }));
    });
    expect(seen).toEqual([{ username: "", password: "pw-1" }]);
    off();
  });

  it("drops a captured login whose password is empty or missing", async () => {
    const ws = await openSocket();
    const seen: unknown[] = [];
    const off = lastApi!.onVaultCaptured((cred) => seen.push(cred));
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "vaultCaptured", username: "alice", password: "" }));
      ws.serverMessage(JSON.stringify({ t: "vaultCaptured", username: "alice" }));
    });
    expect(seen).toEqual([]);
    off();
  });

  it("routes vaultRequestFill to onVaultRequestFill subscribers", async () => {
    const ws = await openSocket();
    let count = 0;
    const off = lastApi!.onVaultRequestFill(() => {
      count += 1;
    });
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "vaultRequestFill" }));
    });
    expect(count).toBe(1);
    off();
  });

  it("sendVaultFill writes a vaultFill frame on an open socket", async () => {
    const ws = await openSocket();
    let ok = false;
    act(() => {
      ok = lastApi!.sendVaultFill("alice", "pw-1", "https://example.com");
    });
    expect(ok).toBe(true);
    expect(ws.sent.map((m) => (typeof m === "string" ? JSON.parse(m) : m))).toContainEqual({ t: "vaultFill", username: "alice", password: "pw-1", origin: "https://example.com" });
  });

  it("sendVaultFill sends nothing and reports false while the socket is connecting, and never queues it", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    // Still CONNECTING: the password must not be queued for the next open.
    let ok = true;
    act(() => {
      ok = lastApi!.sendVaultFill("alice", "pw-1", "https://example.com");
    });
    expect(ok).toBe(false);
    act(() => ws.serverOpen());
    expect(ws.sent.some((m) => typeof m === "string" && m.includes("vaultFill"))).toBe(false);
  });

  it("sendVaultCollect writes a vaultCollect frame", async () => {
    const ws = await openSocket();
    act(() => lastApi!.sendVaultCollect());
    expect(ws.sent).toContain(JSON.stringify({ t: "vaultCollect" }));
  });

  it("sendEval writes a correlated eval frame only while the socket is open and never queues it", async () => {
    render(<Harness stateKey="tab:abc" host="" base="http://127.0.0.1:54321" enabled />);
    await waitFor(() => expect(FakeWebSocket.instances.length).toBe(1));
    const ws = lastSocket();
    let ok = true;
    act(() => {
      ok = lastApi!.sendEval("1 + 1");
    });
    expect(ok).toBe(false);
    act(() => ws.serverOpen());
    expect(ws.sent.some((m) => typeof m === "string" && m.includes('"eval"'))).toBe(false);

    act(() => {
      ok = lastApi!.sendEval("1 + 1");
    });
    expect(ok).toBe(true);
    const sent = ws.sent.map((m) => (typeof m === "string" ? JSON.parse(m) : m)) as Array<Record<string, unknown>>;
    const frame = sent.find((m) => m.t === "eval");
    expect(frame).toMatchObject({ t: "eval", expression: "1 + 1" });
    expect(typeof frame?.requestId).toBe("string");
    expect(String(frame?.requestId).length).toBeGreaterThan(0);
  });

  it("routes evalResult into consoleEvents and clears the pending eval", async () => {
    const ws = await openSocket();
    act(() => {
      expect(lastApi!.sendEval("1 + 1")).toBe(true);
    });
    const frame = JSON.parse(String(ws.sent[ws.sent.length - 1])) as { requestId: string };
    act(() => {
      ws.serverMessage(JSON.stringify({ t: "evalResult", requestId: frame.requestId, level: "log", text: "2", ts: 123 }));
    });
    expect(browserStore.state.byKey["tab:abc"].consoleEvents).toContainEqual({ level: "log", text: "2", ts: 123 });
    act(() => ws.serverClose());
    const events = browserStore.state.byKey["tab:abc"].consoleEvents;
    expect(events.some((e) => e.text.includes("connection closed"))).toBe(false);
  });

  it("reports a pending eval as lost when its socket closes before the result", async () => {
    const ws = await openSocket();
    act(() => {
      expect(lastApi!.sendEval("fetch('/slow')\n.then(r => r.text())")).toBe(true);
    });
    act(() => ws.serverClose());
    const events = browserStore.state.byKey["tab:abc"].consoleEvents;
    expect(
      events.some((e) => e.level === "error" && e.text.includes("connection closed") && e.text.includes("fetch('/slow')")),
    ).toBe(true);
  });
});
