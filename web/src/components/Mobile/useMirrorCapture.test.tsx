import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeMediaRecorder, installVoiceEnv, removeVoiceEnv, type VoiceEnv } from "@/components/Chat/voiceTestUtils";
import { saveBlobAsFile } from "@/lib/saveBlob";
import { fitVideoRect } from "./pointer";
import {
  NO_AUDIO_CONTEXT_NOTICE,
  NO_PHONE_AUDIO_RECORDING_NOTICE,
  useMirrorCapture,
} from "./useMirrorCapture";
import {
  FakeMediaStreamLike,
  FakePlaybackContext,
  audioContextCtor,
  fakeVideoFrame,
  makeTrack,
  removeCanvasCapture,
  stubCanvasCapture,
  stubCanvasContexts,
  type FakeContext2D,
} from "./mirrorTestUtils";

vi.mock("@/lib/saveBlob", () => ({ saveBlobAsFile: vi.fn(async () => {}) }));

const MP4 = "video/mp4;codecs=avc1,mp4a.40.2";
const LIVE = { type: "audio_status", available: true, sampleRate: 48000, channels: 2 } as const;

/** A MediaRecorder whose stop() only queues onstop: the test fires it later. */
class DeferredMediaRecorder extends FakeMediaRecorder {
  stop = vi.fn(() => {
    this.state = "inactive";
  });

  finish() {
    this.ondataavailable?.({ data: new Blob(["clip"], { type: this.mimeType }) });
    this.onstop?.();
  }
}

let voice: VoiceEnv;
let ctx: FakePlaybackContext;
let captureStream: FakeMediaStreamLike;
let canvas: ReturnType<typeof stubCanvasContexts>;
let toBlob: ReturnType<typeof stubCanvasCapture>["toBlob"];
let captureStreamFn: ReturnType<typeof stubCanvasCapture>["captureStream"];

beforeEach(() => {
  vi.useRealTimers();
  voice = installVoiceEnv();
  FakeMediaRecorder.supported = new Set([MP4]);
  ctx = new FakePlaybackContext();
  vi.stubGlobal("AudioContext", audioContextCtor(ctx));
  canvas = stubCanvasContexts();
  captureStream = new FakeMediaStreamLike([makeTrack("video")]);
  ({ toBlob, captureStream: captureStreamFn } = stubCanvasCapture(captureStream));
  vi.mocked(saveBlobAsFile).mockReset();
  vi.mocked(saveBlobAsFile).mockResolvedValue(undefined);
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  removeCanvasCapture();
  removeVoiceEnv();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

/** Mount the hook, start the session, and give the phone a live frame. */
function mountWithFrame(width = 1080, height = 2400) {
  const hook = renderHook(() => useMirrorCapture());
  act(() => hook.result.current.beginSession());
  act(() => hook.result.current.audio.handleStatus(LIVE));
  act(() => hook.result.current.nativeFrame.draw(fakeVideoFrame(width, height)));
  return hook;
}

async function start(result: { current: ReturnType<typeof useMirrorCapture> }) {
  await act(async () => {
    await result.current.startRecording();
  });
}

describe("useMirrorCapture: exits save exactly once", () => {
  it("the Stop button saves once, and a later endSession does not save again", async () => {
    const { result } = mountWithFrame();
    await start(result);
    expect(result.current.recording).toBe(true);
    act(() => result.current.stopRecording());
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
    expect(result.current.recording).toBe(false);
    act(() => result.current.endSession());
    expect(saveBlobAsFile).toHaveBeenCalledTimes(1);
    const [, name] = vi.mocked(saveBlobAsFile).mock.calls[0];
    expect(name).toMatch(/^ocode-mobile-recording-.*\.mp4$/);
    expect(name).not.toMatch(/:/);
  });

  it("Disconnect or socket close (endSession) saves once", async () => {
    const { result } = mountWithFrame();
    await start(result);
    act(() => result.current.endSession());
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
    act(() => result.current.endSession());
    expect(saveBlobAsFile).toHaveBeenCalledTimes(1);
  });

  it("unmount saves once, after the context close is requested, even though the component is gone", async () => {
    FakeMediaRecorder.supported = new Set([MP4]);
    vi.stubGlobal("MediaRecorder", DeferredMediaRecorder);
    const { result, unmount } = mountWithFrame();
    await start(result);
    const recorder = FakeMediaRecorder.instances[0] as DeferredMediaRecorder;

    unmount();
    expect(recorder.stop).toHaveBeenCalledTimes(1);
    expect(ctx.close).toHaveBeenCalledTimes(1);
    expect(recorder.stop.mock.invocationCallOrder[0]).toBeLessThan(
      ctx.close.mock.invocationCallOrder[0],
    );
    expect(saveBlobAsFile).not.toHaveBeenCalled();

    recorder.finish();
    await waitFor(() => expect(saveBlobAsFile).toHaveBeenCalledTimes(1));
    expect(ctx.close.mock.invocationCallOrder[0]).toBeLessThan(
      vi.mocked(saveBlobAsFile).mock.invocationCallOrder[0],
    );
  });
});

describe("useMirrorCapture: late and failed starts", () => {
  it("a mic that resolves after endSession is stopped and nothing is recorded", async () => {
    let resolveMic!: (stream: MediaStream) => void;
    voice.getUserMedia.mockImplementationOnce(
      () =>
        new Promise<MediaStream>((resolve) => {
          resolveMic = resolve;
        }),
    );
    const { result } = mountWithFrame();
    act(() => result.current.setIncludeMic(true));
    let started!: Promise<void>;
    act(() => {
      started = result.current.startRecording();
    });
    act(() => result.current.endSession());
    await act(async () => {
      resolveMic({ getTracks: () => [{ stop: voice.trackStop }] } as unknown as MediaStream);
      await started;
    });
    expect(voice.trackStop).toHaveBeenCalled();
    expect(FakeMediaRecorder.instances).toHaveLength(0);
    expect(result.current.recording).toBe(false);
    expect(result.current.starting).toBe(false);
    expect(saveBlobAsFile).not.toHaveBeenCalled();
  });

  it("a denied mic aborts the recording and shows the describeMicError text", async () => {
    voice.getUserMedia.mockRejectedValueOnce(Object.assign(new Error("no"), { name: "NotAllowedError" }));
    const { result } = mountWithFrame();
    act(() => result.current.setIncludeMic(true));
    await start(result);
    expect(result.current.error).toMatch(/Microphone permission was denied/);
    expect(result.current.recording).toBe(false);
    expect(FakeMediaRecorder.instances).toHaveLength(0);
  });

  it("the mic is requested only when checked, and never reaches the speakers", async () => {
    const first = mountWithFrame();
    await start(first.result);
    expect(voice.getUserMedia).not.toHaveBeenCalled();
    act(() => first.result.current.endSession());

    const second = mountWithFrame();
    act(() => second.result.current.setIncludeMic(true));
    expect(second.result.current.includeMic).toBe(true);
    await start(second.result);
    expect(voice.getUserMedia).toHaveBeenCalledWith({ audio: true });
    const mic = ctx.micSources[0];
    expect(mic.node.connections).not.toContain(ctx.destination);
    act(() => second.result.current.endSession());
  });

  it("with no AudioContext, a mic request refuses to start", async () => {
    vi.stubGlobal("AudioContext", undefined);
    const { result } = mountWithFrame();
    act(() => result.current.setIncludeMic(true));
    await start(result);
    expect(result.current.error).toMatch(/Microphone recording needs the phone audio context/);
    expect(voice.getUserMedia).not.toHaveBeenCalled();
    expect(result.current.recording).toBe(false);
  });

  it("with no phone audio, the recording is video only and says so", async () => {
    const { result } = mountWithFrame();
    act(() => result.current.audio.handleStatus({ type: "audio_status", available: false, message: "Off" }));
    await start(result);
    expect(result.current.recording).toBe(true);
    expect(result.current.notice).toContain(NO_PHONE_AUDIO_RECORDING_NOTICE);
    act(() => result.current.endSession());
  });

  it("with no AudioContext, the notice explains that phone audio is not available", () => {
    vi.stubGlobal("AudioContext", undefined);
    const { result } = renderHook(() => useMirrorCapture());
    act(() => result.current.beginSession());
    expect(result.current.notice).toBe(NO_AUDIO_CONTEXT_NOTICE);
  });
});

describe("useMirrorCapture: audio and frames", () => {
  it("an unavailable audio_status message is shown as the notice", () => {
    const { result } = renderHook(() => useMirrorCapture());
    act(() => result.current.beginSession());
    act(() =>
      result.current.audio.handleStatus({ type: "audio_status", available: false, message: "Audio capture is off" }),
    );
    expect(result.current.notice).toBe("Audio capture is off");
    expect(ctx.close).not.toHaveBeenCalled();
  });

  it("resetFrames clears the native size", () => {
    const { result } = mountWithFrame();
    expect(result.current.nativeFrame.size().width).toBe(1080);
    act(() => result.current.resetFrames());
    expect(result.current.nativeFrame.size()).toEqual({ width: 0, height: 0 });
  });
});

describe("useMirrorCapture: snapshot", () => {
  it("saves a PNG of the native canvas with a colon-free name", async () => {
    const { result } = mountWithFrame();
    await act(async () => {
      await result.current.takeSnapshot();
    });
    expect(toBlob).toHaveBeenCalledTimes(1);
    expect(toBlob.mock.contexts[0]).toBe(result.current.nativeFrame.canvas);
    const [blob, name] = vi.mocked(saveBlobAsFile).mock.calls[0];
    expect(blob.type).toBe("image/png");
    expect(name).toMatch(/^ocode-mobile-snapshot-.*\.png$/);
    expect(name).not.toMatch(/:/);
  });

  it("with no frame yet, shows the error and saves nothing", async () => {
    const { result } = renderHook(() => useMirrorCapture());
    await act(async () => {
      await result.current.takeSnapshot();
    });
    expect(result.current.error).toBe("No frame to snapshot yet.");
    expect(saveBlobAsFile).not.toHaveBeenCalled();
    expect(console.error).toHaveBeenCalled();
  });

  it("a save failure is surfaced and logged", async () => {
    vi.mocked(saveBlobAsFile).mockRejectedValueOnce(new Error("disk full"));
    const { result } = mountWithFrame();
    await act(async () => {
      await result.current.takeSnapshot();
    });
    expect(result.current.error).toBe("Could not save the snapshot: disk full");
    expect(console.error).toHaveBeenCalled();
  });
});

describe("useMirrorCapture: recording canvas", () => {
  it("keeps the recording size fixed through a rotation and letterboxes with fitVideoRect", async () => {
    vi.useFakeTimers();
    const { result } = mountWithFrame(1081, 2401);
    await start(result);
    const recCanvas = captureStreamFn.mock.contexts[0] as HTMLCanvasElement;
    expect(recCanvas.width).toBe(1080);
    expect(recCanvas.height).toBe(2400);

    act(() => result.current.nativeFrame.draw(fakeVideoFrame(2400, 1080)));
    // One timer tick redraws the rotated phone screen.
    await act(async () => {
      vi.advanceTimersByTime(40);
    });
    expect(recCanvas.width).toBe(1080);
    expect(recCanvas.height).toBe(2400);
    const rec: FakeContext2D = canvas.contextOf(recCanvas);
    const calls = rec.drawImage.mock.calls;
    const last = calls[calls.length - 1];
    expect(last.slice(1)).toEqual(Object.values(fitVideoRect(1080, 2400, 2400, 1080)!));
    act(() => result.current.stopRecording());
  });

  it("redraws on a timer while the phone screen is static", async () => {
    vi.useFakeTimers();
    const { result } = mountWithFrame();
    await start(result);
    const recCanvas = captureStreamFn.mock.contexts[0] as HTMLCanvasElement;
    const rec = canvas.contextOf(recCanvas);
    const before = rec.fillRect.mock.calls.length;
    await act(async () => {
      vi.advanceTimersByTime(1000);
    });
    expect(rec.fillRect.mock.calls.length - before).toBeGreaterThanOrEqual(29);
    act(() => result.current.stopRecording());
    const afterStop = rec.fillRect.mock.calls.length;
    await act(async () => {
      vi.advanceTimersByTime(1000);
    });
    expect(rec.fillRect.mock.calls.length).toBe(afterStop);
  });

  it("a second Record while one is running does not start another recorder", async () => {
    const { result } = mountWithFrame();
    await start(result);
    await start(result);
    expect(FakeMediaRecorder.instances).toHaveLength(1);
    act(() => result.current.endSession());
  });
});
