import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import MobilePanel from "./MobilePanel";

const mobileApi = vi.hoisted(() => ({
  MOBILE_TOUCH_DOWN: 0 as const,
  MOBILE_TOUCH_UP: 1 as const,
  MOBILE_TOUCH_MOVE: 2 as const,
  listMobileDevices: vi.fn(),
  startMobileSession: vi.fn(),
  stopMobileSession: vi.fn(),
  getMobileSessionState: vi.fn(),
  mobileStreamPath: vi.fn((id: string) => `ws://localhost/api/mobile/sessions/${id}/stream`),
}));

vi.mock("@/api/mobile", () => mobileApi);

class FakeWebSocket {
  static OPEN = 1;
  static CONNECTING = 0;
  static CLOSING = 2;
  static CLOSED = 3;
  static instances: FakeWebSocket[] = [];

  readonly url: string;
  binaryType = "blob";
  readyState = 0;
  sent: string[] = [];
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  closed = false;

  constructor(url: string) {
    this.url = url;
    FakeWebSocket.instances.push(this);
  }

  send(data: string): void {
    this.sent.push(data);
  }

  close(): void {
    this.closed = true;
    this.readyState = FakeWebSocket.CLOSED;
  }

  open(): void {
    this.readyState = FakeWebSocket.OPEN;
    this.onopen?.(new Event("open"));
  }

  serverMessage(data: unknown): void {
    this.onmessage?.({ data } as MessageEvent);
  }

  serverClose(): void {
    this.readyState = FakeWebSocket.CLOSED;
    this.onclose?.({} as CloseEvent);
  }
}

class FakePointerEvent extends MouseEvent {
  readonly pointerId: number;
  readonly pressure: number;
  constructor(type: string, init: PointerEventInit = {}) {
    super(type, init);
    this.pointerId = init.pointerId ?? 0;
    this.pressure = init.pressure ?? 0.5;
  }
}

const fakeCtx = {
  clearRect: vi.fn(),
  setTransform: vi.fn(),
  fillRect: vi.fn(),
  drawImage: vi.fn(),
  fillStyle: "",
};

function setSupport(overrides: { insecure?: boolean; webcodecs?: boolean } = {}) {
  Object.defineProperty(window, "isSecureContext", {
    configurable: true,
    value: overrides.insecure ? false : true,
  });
  const decoder = overrides.webcodecs === false ? undefined : function VideoDecoder() {};
  const chunk =
    overrides.webcodecs === false ? undefined : function EncodedVideoChunk() {};
  Object.defineProperty(window, "VideoDecoder", { configurable: true, writable: true, value: decoder });
  Object.defineProperty(window, "EncodedVideoChunk", { configurable: true, writable: true, value: chunk });
}

function mockCanvasRect(canvas: HTMLElement) {
  vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue({
    left: 0,
    top: 0,
    right: 400,
    bottom: 800,
    width: 400,
    height: 800,
    x: 0,
    y: 0,
    toJSON: () => ({}),
  } as DOMRectReadOnly);
}

function sentJSON(ws: FakeWebSocket): Array<Record<string, unknown>> {
  return ws.sent.map((raw) => JSON.parse(raw) as Record<string, unknown>);
}

async function startMirroring(serial = "abc", sessionId = "sess1") {
  mobileApi.listMobileDevices.mockResolvedValue({
    devices: [{ serial, state: "device", model: "Pixel 8" }],
  });
  mobileApi.startMobileSession.mockResolvedValue({ session_id: sessionId });
  render(<MobilePanel />);
  await screen.findByText("Pixel 8");
  fireEvent.click(screen.getByRole("button", { name: "Start" }));
  await waitFor(() => expect(FakeWebSocket.instances).toHaveLength(1));
  const ws = FakeWebSocket.instances[0];
  act(() => ws.open());
  act(() => ws.serverMessage(JSON.stringify({ type: "video_meta", codec: "h264", width: 1080, height: 2400 })));
  const canvas = screen.getByTestId("mobile-canvas") as HTMLCanvasElement;
  mockCanvasRect(canvas);
  return { ws, canvas };
}

beforeEach(() => {
  FakeWebSocket.instances = [];
  vi.stubGlobal("WebSocket", FakeWebSocket);
  vi.stubGlobal("PointerEvent", FakePointerEvent);
  setSupport();
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(
    () => fakeCtx as unknown as CanvasRenderingContext2D,
  );
  mobileApi.listMobileDevices.mockReset();
  mobileApi.startMobileSession.mockReset();
  mobileApi.stopMobileSession.mockReset().mockResolvedValue({});
  mobileApi.mobileStreamPath.mockClear();
  fakeCtx.clearRect.mockClear();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("MobilePanel unsupported states", () => {
  it("shows an explicit card when WebCodecs is missing (no dead canvas)", () => {
    setSupport({ webcodecs: false });
    render(<MobilePanel />);
    const card = screen.getByTestId("mobile-unsupported");
    expect(card).toHaveTextContent(/WebCodecs/i);
    expect(screen.queryByTestId("mobile-canvas")).toBeNull();
    expect(mobileApi.listMobileDevices).not.toHaveBeenCalled();
  });

  it("shows the insecure-context card on plain HTTP non-localhost", () => {
    setSupport({ insecure: true });
    render(<MobilePanel />);
    const card = screen.getByTestId("mobile-unsupported");
    expect(card).toHaveTextContent(/secure context/i);
  });
});

describe("MobilePanel device list", () => {
  it("loads devices, shows empty state, refreshes, and handles unauthorized", async () => {
    mobileApi.listMobileDevices
      .mockResolvedValueOnce({ devices: [] })
      .mockResolvedValueOnce({
        devices: [
          { serial: "abc", state: "unauthorized", model: "Pixel 8" },
          { serial: "def", state: "device", model: "Galaxy" },
        ],
      });
    render(<MobilePanel />);
    expect(await screen.findByTestId("mobile-no-devices")).toHaveTextContent(/No devices found/);
    expect(mobileApi.listMobileDevices).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: /Refresh/ }));
    expect(await screen.findByText("Pixel 8")).toBeInTheDocument();
    expect(mobileApi.listMobileDevices).toHaveBeenCalledTimes(2);
    expect(screen.getByText(/Authorize USB debugging/)).toBeInTheDocument();
    const buttons = screen.getAllByRole("button", { name: "Start" });
    expect(buttons[0]).toBeDisabled();
    expect(buttons[1]).not.toBeDisabled();
  });

  it("shows a device-list error with adb hint", async () => {
    mobileApi.listMobileDevices.mockRejectedValue(new Error("adb not found"));
    render(<MobilePanel />);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/Could not list devices/);
    expect(alert).toHaveTextContent("adb not found");
    expect(alert).toHaveTextContent(/adb is installed/);
  });
});

describe("MobilePanel session + input dispatch", () => {
  it("starts a session, connects WS, and dispatches pointer down/move/up with letterbox mapping", async () => {
    const { ws, canvas } = await startMirroring();
    expect(mobileApi.startMobileSession).toHaveBeenCalledWith({ serial: "abc" });
    expect(mobileApi.mobileStreamPath).toHaveBeenCalledWith("sess1");
    expect(ws.url).toBe("ws://localhost/api/mobile/sessions/sess1/stream");
    expect(ws.binaryType).toBe("arraybuffer");
    expect(await screen.findByTestId("mobile-meta")).toHaveTextContent("1080×2400");
    expect(ws.sent).toEqual([]);

    // Frame 1080x2400 in 400x800 canvas -> fitted 360x800 at left 20.
    fireEvent.pointerDown(canvas, { pointerId: 11, clientX: 200, clientY: 400 });
    fireEvent.pointerMove(canvas, { pointerId: 11, clientX: 200, clientY: 500 });
    fireEvent.pointerUp(canvas, { pointerId: 11, clientX: 200, clientY: 500 });

    expect(sentJSON(ws)).toEqual([
      {
        type: "touch",
        action: 0,
        pointerId: 1,
        x: 540,
        y: 1200,
        screenWidth: 1080,
        screenHeight: 2400,
        pressure: 1,
      },
      {
        type: "touch",
        action: 2,
        pointerId: 1,
        x: 540,
        y: 1500,
        screenWidth: 1080,
        screenHeight: 2400,
        pressure: 1,
      },
      {
        type: "touch",
        action: 1,
        pointerId: 1,
        x: 540,
        y: 1500,
        screenWidth: 1080,
        screenHeight: 2400,
        pressure: 0,
      },
    ]);
  });

  it("ignores pointer down before video_meta (stale size rejection)", async () => {
    mobileApi.listMobileDevices.mockResolvedValue({
      devices: [{ serial: "abc", state: "device", model: "Pixel 8" }],
    });
    mobileApi.startMobileSession.mockResolvedValue({ session_id: "sess1" });
    render(<MobilePanel />);
    await screen.findByText("Pixel 8");
    fireEvent.click(screen.getByRole("button", { name: "Start" }));
    await waitFor(() => expect(FakeWebSocket.instances).toHaveLength(1));
    const ws = FakeWebSocket.instances[0];
    act(() => ws.open());
    const canvas = screen.getByTestId("mobile-canvas") as HTMLCanvasElement;
    mockCanvasRect(canvas);
    fireEvent.pointerDown(canvas, { pointerId: 1, clientX: 200, clientY: 400 });
    expect(ws.sent).toEqual([]);
  });

  it("supports multiple pointer ids and sends scroll/key/text/rotate controls", async () => {
    const { ws, canvas } = await startMirroring();
    fireEvent.pointerDown(canvas, { pointerId: 1, clientX: 150, clientY: 400 });
    fireEvent.pointerDown(canvas, { pointerId: 2, clientX: 250, clientY: 400 });
    fireEvent.pointerUp(canvas, { pointerId: 1, clientX: 150, clientY: 400 });
    fireEvent.pointerUp(canvas, { pointerId: 2, clientX: 250, clientY: 400 });
    const touches = sentJSON(ws).filter((m) => m.type === "touch");
    expect(touches.map((m) => [m.action, m.pointerId])).toEqual([
      [0, 1],
      [0, 2],
      [1, 1],
      [1, 2],
    ]);

    ws.sent = [];
    fireEvent.wheel(canvas, { deltaX: -50, deltaY: 150 });
    fireEvent.click(screen.getByRole("button", { name: "Back" }));
    fireEvent.click(screen.getByRole("button", { name: "Home" }));
    fireEvent.click(screen.getByRole("button", { name: "Recents" }));
    fireEvent.click(screen.getByRole("button", { name: "Rotate" }));
    fireEvent.change(screen.getByLabelText("Text to send to phone"), { target: { value: "hunter2" } });
    fireEvent.click(screen.getByRole("button", { name: /Send text/ }));

    expect(sentJSON(ws)).toEqual([
      {
        type: "scroll",
        x: 540,
        y: 1200,
        screenWidth: 1080,
        screenHeight: 2400,
        hScroll: -0.5,
        vScroll: -1,
      },
      { type: "keycode", action: 0, keycode: 4 },
      { type: "keycode", action: 1, keycode: 4 },
      { type: "keycode", action: 0, keycode: 3 },
      { type: "keycode", action: 1, keycode: 3 },
      { type: "keycode", action: 0, keycode: 187 },
      { type: "keycode", action: 1, keycode: 187 },
      { type: "rotate" },
      { type: "text", text: "hunter2" },
    ]);
  });

  it("Disconnect releases active pointers (UP), closes WS, and DELETEs the session", async () => {
    const { ws, canvas } = await startMirroring();
    fireEvent.pointerDown(canvas, { pointerId: 5, clientX: 200, clientY: 400 });
    ws.sent = [];
    fireEvent.click(screen.getByRole("button", { name: "Disconnect" }));
    await waitFor(() => expect(mobileApi.stopMobileSession).toHaveBeenCalledWith("sess1"));
    expect(ws.sent.map((raw) => JSON.parse(raw))).toEqual([
      {
        type: "touch",
        action: 1,
        pointerId: 1,
        x: 540,
        y: 1200,
        screenWidth: 1080,
        screenHeight: 2400,
        pressure: 0,
      },
    ]);
    expect(ws.closed).toBe(true);
    expect(await screen.findByText("Pixel 8")).toBeInTheDocument();
  });

  it("unmount releases active pointers, closes the WS and decoder without DELETE", async () => {
    const { ws, canvas } = await startMirroring();
    fireEvent.pointerDown(canvas, { pointerId: 5, clientX: 200, clientY: 400 });
    ws.sent = [];
    cleanup();
    expect(sentJSON(ws)).toEqual([
      expect.objectContaining({ type: "touch", action: 1, pointerId: 1, pressure: 0 }),
    ]);
    expect(ws.closed).toBe(true);
    expect(mobileApi.stopMobileSession).not.toHaveBeenCalled();
  });

  it("surfaces WS error/closed server messages", async () => {
    const { ws } = await startMirroring();
    act(() => ws.serverMessage(JSON.stringify({ type: "error", message: "OEM input blocked" })));
    expect(await screen.findByText(/OEM input blocked/)).toBeInTheDocument();
    act(() => ws.serverMessage(JSON.stringify({ type: "closed", reason: "device unplugged" })));
    expect(await screen.findByText(/Session closed: device unplugged/)).toBeInTheDocument();
  });

  it("shows session error when starting fails", async () => {
    mobileApi.listMobileDevices.mockResolvedValue({
      devices: [{ serial: "abc", state: "device", model: "Pixel 8" }],
    });
    mobileApi.startMobileSession.mockRejectedValue(new Error("session limit reached"));
    render(<MobilePanel />);
    await screen.findByText("Pixel 8");
    fireEvent.click(screen.getByRole("button", { name: "Start" }));
    expect(await screen.findByText(/session limit reached/)).toBeInTheDocument();
  });
});
