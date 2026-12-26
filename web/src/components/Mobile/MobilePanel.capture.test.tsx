import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeMediaRecorder, installVoiceEnv, removeVoiceEnv } from "@/components/Chat/voiceTestUtils";
import { saveBlobAsFile } from "@/lib/saveBlob";
import MobilePanel from "./MobilePanel";
import {
  FakeMediaStreamLike,
  FakePlaybackContext,
  audioContextCtor,
  audioFrame,
  fakeVideoFrame,
  makeTrack,
  removeCanvasCapture,
  stubCanvasCapture,
  stubCanvasContexts,
} from "./mirrorTestUtils";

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

/** Captures the frame callback so a test can deliver a decoded frame. */
const decoderState = vi.hoisted(() => ({
  onFrame: null as null | ((frame: VideoFrame) => void),
  handleBinary: vi.fn(),
}));

vi.mock("@/api/mobile", () => mobileApi);
vi.mock("@/lib/saveBlob", () => ({ saveBlobAsFile: vi.fn(async () => {}) }));
vi.mock("./streamDecoder", () => ({
  StreamDecoder: class {
    constructor(opts: { onFrame: (frame: VideoFrame) => void }) {
      decoderState.onFrame = opts.onFrame;
    }
    handleBinary(buf: ArrayBuffer) {
      decoderState.handleBinary(buf);
    }
    setVideoMeta() {}
    close() {}
  },
}));

class FakeWebSocket {
  static OPEN = 1;
  static CONNECTING = 0;
  static CLOSING = 2;
  static CLOSED = 3;
  static instances: FakeWebSocket[] = [];

  readonly url: string;
  binaryType = "blob";
  readyState = 0;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  closed = false;

  constructor(url: string) {
    this.url = url;
    FakeWebSocket.instances.push(this);
  }

  send(): void {}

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

let captureStream: FakeMediaStreamLike;

beforeEach(() => {
  FakeWebSocket.instances = [];
  decoderState.onFrame = null;
  decoderState.handleBinary.mockClear();
  vi.stubGlobal("WebSocket", FakeWebSocket);
  Object.defineProperty(window, "isSecureContext", { configurable: true, value: true });
  Object.defineProperty(window, "VideoDecoder", { configurable: true, writable: true, value: function VideoDecoder() {} });
  Object.defineProperty(window, "EncodedVideoChunk", { configurable: true, writable: true, value: function EncodedVideoChunk() {} });
  installVoiceEnv();
  FakeMediaRecorder.supported = new Set(["video/mp4;codecs=avc1,mp4a.40.2"]);
  stubCanvasContexts();
  captureStream = new FakeMediaStreamLike([makeTrack("video")]);
  stubCanvasCapture(captureStream);
  vi.mocked(saveBlobAsFile).mockReset();
  vi.mocked(saveBlobAsFile).mockResolvedValue(undefined);
  mobileApi.listMobileDevices.mockReset();
  mobileApi.startMobileSession.mockReset();
  mobileApi.stopMobileSession.mockReset().mockResolvedValue({});
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  removeCanvasCapture();
  removeVoiceEnv();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function startMirroring(): Promise<FakeWebSocket> {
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
  act(() => ws.serverMessage(JSON.stringify({ type: "video_meta", codec: "h264", width: 1080, height: 2400 })));
  return ws;
}

describe("MobilePanel capture controls", () => {
  it("Snapshot and Record wait for a frame, and the mic box starts unchecked", async () => {
    await startMirroring();
    expect(screen.getByRole("button", { name: "Snapshot" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Start recording" })).toBeDisabled();
    expect(screen.getByRole("checkbox", { name: "Include my mic" })).not.toBeChecked();
  });

  it("an unavailable audio_status message is shown", async () => {
    const ws = await startMirroring();
    act(() =>
      ws.serverMessage(JSON.stringify({ type: "audio_status", available: false, message: "Audio capture is off" })),
    );
    expect(await screen.findByRole("status")).toHaveTextContent("Audio capture is off");
  });

  it("Disconnect while recording saves the file exactly once", async () => {
    await startMirroring();
    act(() => decoderState.onFrame?.(fakeVideoFrame(1080, 2400)));
    expect(screen.getByRole("button", { name: "Snapshot" })).toBeEnabled();

    fireEvent.click(screen.getByRole("button", { name: "Start recording" }));
    expect(await screen.findByRole("button", { name: "Stop recording" })).toBeInTheDocument();
    expect(screen.getByTestId("mobile-recording-elapsed")).toHaveTextContent("0:00");

    fireEvent.click(screen.getByRole("button", { name: "Disconnect" }));
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
    const [, name] = vi.mocked(saveBlobAsFile).mock.calls[0];
    expect(name).toMatch(/^ocode-mobile-recording-.*\.mp4$/);
    expect(mobileApi.stopMobileSession).toHaveBeenCalledWith("sess1");
  });
});

async function recordOnce(): Promise<FakeWebSocket> {
  const ws = await startMirroring();
  act(() => decoderState.onFrame?.(fakeVideoFrame(1080, 2400)));
  fireEvent.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Stop recording" });
  return ws;
}

describe("MobilePanel recording exits", () => {
  it("the Stop button saves exactly once", async () => {
    await recordOnce();
    fireEvent.click(screen.getByRole("button", { name: "Stop recording" }));
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
  });

  it("a socket close saves exactly once", async () => {
    const ws = await recordOnce();
    act(() => ws.serverClose());
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId("mobile-status")).toHaveTextContent("disconnected");
  });

  it("a server closed message followed by the socket close still saves once", async () => {
    const ws = await recordOnce();
    act(() => ws.serverMessage(JSON.stringify({ type: "closed", reason: "device unplugged" })));
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
    act(() => ws.serverClose());
    expect(saveBlobAsFile).toHaveBeenCalledTimes(1);
  });

  it("unmount saves exactly once", async () => {
    await recordOnce();
    cleanup();
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
  });

  it("a save failure after Disconnect stays visible on the device list", async () => {
    vi.mocked(saveBlobAsFile).mockRejectedValueOnce(new Error("disk full"));
    await recordOnce();
    fireEvent.click(screen.getByRole("button", { name: "Disconnect" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not save the recording: disk full");
    expect(screen.getByText("Pixel 8")).toBeInTheDocument();
  });

  it("a live audio frame is scheduled for playback and never handed to the video decoder", async () => {
    const ctx = new FakePlaybackContext();
    vi.stubGlobal("AudioContext", audioContextCtor(ctx));
    const ws = await startMirroring();
    act(() =>
      ws.serverMessage(JSON.stringify({ type: "audio_status", available: true, sampleRate: 48000, channels: 2 })),
    );
    act(() => ws.serverMessage(audioFrame(480)));
    expect(ctx.sources).toHaveLength(1);
    expect(decoderState.handleBinary).not.toHaveBeenCalled();
  });
});
