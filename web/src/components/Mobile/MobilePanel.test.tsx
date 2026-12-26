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

describe("MobilePanel local zoom", () => {
  it("ctrl+wheel zooms the view locally and sends no scroll message", async () => {
    const { ws, canvas } = await startMirroring();
    ws.sent = [];
    // deltaY -50 -> zoom * exp(0.5) = ~1.65
    const notCancelled = fireEvent.wheel(canvas, { ctrlKey: true, deltaY: -50 });
    expect(notCancelled).toBe(false);
    expect(await screen.findByRole("button", { name: "Reset zoom" })).toHaveTextContent("165%");
    expect(canvas.style.width).toMatch(/^164\.87/);
    expect(canvas.style.height).toMatch(/^164\.87/);
    expect(ws.sent).toEqual([]);
  });

  it("plain wheel still sends scroll and does not zoom", async () => {
    const { ws, canvas } = await startMirroring();
    ws.sent = [];
    const notCancelled = fireEvent.wheel(canvas, { deltaX: 0, deltaY: 120 });
    expect(notCancelled).toBe(false);
    expect(sentJSON(ws)).toEqual([expect.objectContaining({ type: "scroll" })]);
    expect(screen.queryByRole("button", { name: "Reset zoom" })).toBeNull();
    expect(canvas.style.width).toBe("100%");
  });

  it("Reset zoom button restores 100%", async () => {
    const { canvas } = await startMirroring();
    fireEvent.wheel(canvas, { ctrlKey: true, deltaY: -100 });
    const reset = await screen.findByRole("button", { name: "Reset zoom" });
    expect(reset).toHaveTextContent("272%");
    expect(canvas.style.width).not.toBe("100%");

    fireEvent.click(reset);
    expect(screen.queryByRole("button", { name: "Reset zoom" })).toBeNull();
    expect(canvas.style.width).toBe("100%");
    expect(canvas.style.height).toBe("100%");
  });

  it("Safari gesture pinch scales from the zoom captured at gesturestart (non-touch only)", async () => {
    Object.defineProperty(navigator, "maxTouchPoints", { configurable: true, value: 0 });
    try {
      const { canvas } = await startMirroring();
      act(() => {
        canvas.dispatchEvent(new Event("gesturestart", { cancelable: true }));
      });
      const change = Object.assign(new Event("gesturechange", { cancelable: true }), { scale: 2 });
      act(() => {
        canvas.dispatchEvent(change);
      });
      expect(await screen.findByRole("button", { name: "Reset zoom" })).toHaveTextContent("200%");
      expect(change.defaultPrevented).toBe(true);
    } finally {
      Reflect.deleteProperty(navigator, "maxTouchPoints");
    }
  });
});

describe("MobilePanel mirror layout", () => {
  it("takes the canvas out of flow and keeps the placeholder overlaid above it", async () => {
    const { canvas } = await startMirroring();
    const area = canvas.parentElement as HTMLElement;
    expect(canvas.className).toMatch(/\babsolute\b/);
    expect(canvas.className).toMatch(/\bleft-0\b/);
    expect(canvas.className).toMatch(/\btop-0\b/);
    expect(area.className).toMatch(/\brelative\b/);
    expect(area.className).toMatch(/\boverflow-auto\b/);

    const placeholder = screen.getByTestId("mobile-placeholder");
    expect(placeholder.className).toMatch(/\babsolute\b/);
    expect(placeholder.className).toMatch(/\binset-0\b/);
    expect(placeholder.className).toMatch(/\bpointer-events-none\b/);
    // Later in DOM order, so it paints above the canvas.
    expect(canvas.compareDocumentPosition(placeholder) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("gives the mirror area always-visible scrollbars, scoped to that class", async () => {
    const { canvas } = await startMirroring();
    expect((canvas.parentElement as HTMLElement).classList.contains("mobile-mirror-scroll")).toBe(true);
    expect(canvas.classList.contains("mobile-mirror-scroll")).toBe(false);
  });
});

describe("MobilePanel zoom anchoring", () => {
  function mockAreaRect(area: HTMLElement) {
    vi.spyOn(area, "getBoundingClientRect").mockReturnValue({
      left: 10,
      top: 20,
      right: 410,
      bottom: 820,
      width: 400,
      height: 800,
      x: 10,
      y: 20,
      toJSON: () => ({}),
    } as DOMRectReadOnly);
  }

  it("ctrl+wheel keeps the content under the pointer fixed while zooming", async () => {
    const { canvas } = await startMirroring();
    const area = canvas.parentElement as HTMLElement;
    mockAreaRect(area);
    area.scrollLeft = 100;
    area.scrollTop = 40;

    // Pointer at client (60, 50) is offset (50, 30) inside the area (rect origin 10,20).
    // deltaY -50 -> factor exp(0.5).
    fireEvent.wheel(canvas, { ctrlKey: true, clientX: 60, clientY: 50, deltaY: -50 });
    const ratio = Math.exp(0.5);
    expect(area.scrollLeft).toBeCloseTo((100 + 50) * ratio - 50, 6);
    expect(area.scrollTop).toBeCloseTo((40 + 30) * ratio - 30, 6);
  });

  it("consecutive ctrl+wheel steps compose into one anchored zoom", async () => {
    const { canvas } = await startMirroring();
    const area = canvas.parentElement as HTMLElement;
    mockAreaRect(area);
    area.scrollLeft = 100;
    area.scrollTop = 40;

    fireEvent.wheel(canvas, { ctrlKey: true, clientX: 60, clientY: 50, deltaY: -50 });
    fireEvent.wheel(canvas, { ctrlKey: true, clientX: 60, clientY: 50, deltaY: -50 });
    const total = Math.exp(1);
    expect(screen.getByRole("button", { name: "Reset zoom" })).toHaveTextContent("272%");
    expect(area.scrollLeft).toBeCloseTo((100 + 50) * total - 50, 6);
    expect(area.scrollTop).toBeCloseTo((40 + 30) * total - 30, 6);
  });

  it("Safari gesture pinch anchors at the last pointer seen over the mirror area", async () => {
    Object.defineProperty(navigator, "maxTouchPoints", { configurable: true, value: 0 });
    try {
      const { canvas } = await startMirroring();
      const area = canvas.parentElement as HTMLElement;
      mockAreaRect(area);
      area.scrollLeft = 80;
      area.scrollTop = 10;
      fireEvent.pointerMove(area, { clientX: 110, clientY: 70 });

      act(() => {
        canvas.dispatchEvent(new Event("gesturestart", { cancelable: true }));
      });
      const change = Object.assign(new Event("gesturechange", { cancelable: true }), { scale: 2 });
      act(() => {
        canvas.dispatchEvent(change);
      });
      // Pointer offset inside the area: (110-10, 70-20) = (100, 50).
      expect(area.scrollLeft).toBeCloseTo((80 + 100) * 2 - 100, 6);
      expect(area.scrollTop).toBeCloseTo((10 + 50) * 2 - 50, 6);
    } finally {
      Reflect.deleteProperty(navigator, "maxTouchPoints");
    }
  });

  it("Reset zoom does not re-apply the last zoom's anchor", async () => {
    const { canvas } = await startMirroring();
    const area = canvas.parentElement as HTMLElement;
    mockAreaRect(area);
    area.scrollLeft = 100;
    fireEvent.wheel(canvas, { ctrlKey: true, clientX: 60, clientY: 50, deltaY: -50 });
    // The user pans away, then resets. A stale anchor (from 1 -> 1 with scroll 100)
    // would pull the scroll back to 100; reset must leave it alone.
    area.scrollLeft = 300;
    fireEvent.click(screen.getByRole("button", { name: "Reset zoom" }));
    expect(area.scrollLeft).toBe(300);
  });
});
