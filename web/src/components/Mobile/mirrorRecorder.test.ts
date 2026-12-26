import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeMediaRecorder, installVoiceEnv, removeVoiceEnv, type VoiceEnv } from "@/components/Chat/voiceTestUtils";
import { saveBlobAsFile } from "@/lib/saveBlob";
import { NativeFrameCanvas } from "./nativeFrameCanvas";
import { PhoneAudio } from "./phoneAudio";
import {
  NO_CONTEXT_FOR_MIC_MESSAGE,
  NO_FRAME_TO_RECORD_MESSAGE,
  UNSUPPORTED_RECORDING_MESSAGE,
  chooseRecordingFormat,
  evenDimension,
  formatElapsed,
  recordingFilename,
  snapshotFilename,
  startMirrorRecording,
} from "./mirrorRecorder";
import {
  FakeMediaStreamLike,
  FakePlaybackContext,
  asContext,
  fakeVideoFrame,
  makeTrack,
  removeCanvasCapture,
  stubCanvasCapture,
  stubCanvasContexts,
} from "./mirrorTestUtils";

vi.mock("@/lib/saveBlob", () => ({ saveBlobAsFile: vi.fn(async () => {}) }));

const MP4 = "video/mp4;codecs=avc1,mp4a.40.2";
const DATE = new Date("2026-12-26T10:05:33.123Z");

let voice: VoiceEnv;
let captureStream: FakeMediaStreamLike;
let ctx: FakePlaybackContext;

beforeEach(() => {
  voice = installVoiceEnv();
  FakeMediaRecorder.supported = new Set([MP4]);
  stubCanvasContexts();
  captureStream = new FakeMediaStreamLike([makeTrack("video")]);
  stubCanvasCapture(captureStream);
  ctx = new FakePlaybackContext();
  vi.mocked(saveBlobAsFile).mockReset();
  vi.mocked(saveBlobAsFile).mockResolvedValue(undefined);
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  removeCanvasCapture();
  removeVoiceEnv();
  vi.restoreAllMocks();
});

function nativeWithFrame(width = 1080, height = 2400): NativeFrameCanvas {
  const native = new NativeFrameCanvas();
  native.draw(fakeVideoFrame(width, height));
  return native;
}

function primedAudio(): PhoneAudio {
  const audio = new PhoneAudio({ createContext: () => asContext(ctx) });
  audio.prime();
  return audio;
}

describe("chooseRecordingFormat", () => {
  it("picks the first supported candidate and its extension", () => {
    const supported = new Set(["video/webm;codecs=vp8,opus", "video/webm"]);
    expect(chooseRecordingFormat((t) => supported.has(t))).toEqual({
      mimeType: "video/webm;codecs=vp8,opus",
      extension: "webm",
    });
    expect(chooseRecordingFormat((t) => t === MP4)).toEqual({ mimeType: MP4, extension: "mp4" });
  });

  it("prefers mp4 over webm when both are supported", () => {
    expect(chooseRecordingFormat(() => true)).toEqual({
      mimeType: "video/mp4;codecs=avc1,mp4a.40.2",
      extension: "mp4",
    });
  });

  it("returns null when nothing is supported", () => {
    expect(chooseRecordingFormat(() => false)).toBeNull();
  });
});

describe("filenames, sizes and elapsed time", () => {
  it("builds filenames with no colons", () => {
    expect(recordingFilename("mp4", DATE)).toBe("ocode-mobile-recording-2026-12-26T10-05-33-123Z.mp4");
    expect(snapshotFilename(DATE)).toBe("ocode-mobile-snapshot-2026-12-26T10-05-33-123Z.png");
    expect(recordingFilename("webm", DATE)).not.toMatch(/:/);
    expect(snapshotFilename(DATE)).not.toMatch(/:/);
  });

  it("rounds each side down to an even number, minimum 2", () => {
    expect(evenDimension(1081)).toBe(1080);
    expect(evenDimension(1080)).toBe(1080);
    expect(evenDimension(1)).toBe(2);
  });

  it("formats elapsed time as m:ss, then h:mm:ss", () => {
    expect(formatElapsed(0)).toBe("0:00");
    expect(formatElapsed(65_000)).toBe("1:05");
    expect(formatElapsed(3_723_000)).toBe("1:02:03");
  });
});

describe("startMirrorRecording", () => {
  it("rejects when the browser has no candidate format", async () => {
    FakeMediaRecorder.supported = new Set();
    await expect(
      startMirrorRecording({ native: nativeWithFrame(), audio: primedAudio(), includeMic: false }),
    ).rejects.toThrow(UNSUPPORTED_RECORDING_MESSAGE);
  });

  it("rejects when there is no frame yet", async () => {
    await expect(
      startMirrorRecording({ native: new NativeFrameCanvas(), audio: primedAudio(), includeMic: false }),
    ).rejects.toThrow(NO_FRAME_TO_RECORD_MESSAGE);
  });

  it("refuses the mic without a context, before asking for the mic", async () => {
    const audio = new PhoneAudio({ createContext: () => null });
    audio.prime();
    await expect(
      startMirrorRecording({ native: nativeWithFrame(), audio, includeMic: true }),
    ).rejects.toThrow(NO_CONTEXT_FOR_MIC_MESSAGE);
    expect(voice.getUserMedia).not.toHaveBeenCalled();
  });

  it("records video only when there is no phone audio and no mic", async () => {
    const session = await startMirrorRecording({
      native: nativeWithFrame(),
      audio: new PhoneAudio({ createContext: () => null }),
      includeMic: false,
      now: () => DATE,
    });
    expect(session.hasPhoneAudio).toBe(false);
    expect(session.hasMic).toBe(false);
    expect(session.filename).toBe("ocode-mobile-recording-2026-12-26T10-05-33-123Z.mp4");
    expect(captureStream.getAudioTracks()).toHaveLength(0);
    expect(FakeMediaRecorder.instances[0].mimeType).toBe(MP4);
    expect(FakeMediaRecorder.instances[0].start).toHaveBeenCalledWith(1000);
    session.stop();
  });

  it("records phone audio when the status is live, and adds its track to the recording", async () => {
    const audio = primedAudio();
    audio.handleStatus({ type: "audio_status", available: true, sampleRate: 48000, channels: 2 });
    const session = await startMirrorRecording({ native: nativeWithFrame(), audio, includeMic: false });
    expect(session.hasPhoneAudio).toBe(true);
    expect(session.hasMic).toBe(false);
    expect(captureStream.getAudioTracks()).toContain(ctx.destinations[0].stream.tracks[0]);
    session.stop();
  });

  it("stop saves exactly once, and a second stop is a no-op", async () => {
    const onFinished = vi.fn();
    const session = await startMirrorRecording({
      native: nativeWithFrame(),
      audio: primedAudio(),
      includeMic: false,
      onFinished,
    });
    session.stop();
    session.stop();
    expect(FakeMediaRecorder.instances[0].stop).toHaveBeenCalledTimes(1);
    await vi.waitFor(() => expect(onFinished).toHaveBeenCalledTimes(1));
    expect(saveBlobAsFile).toHaveBeenCalledTimes(1);
    const [blob, name] = vi.mocked(saveBlobAsFile).mock.calls[0];
    expect(blob.type).toBe(MP4);
    expect(name).toMatch(/^ocode-mobile-recording-.*\.mp4$/);
  });

  it("surfaces an empty recording as an error and logs it", async () => {
    const onError = vi.fn();
    const session = await startMirrorRecording({
      native: nativeWithFrame(),
      audio: primedAudio(),
      includeMic: false,
      onError,
    });
    FakeMediaRecorder.instances[0].emitData = false;
    session.stop();
    await vi.waitFor(() => expect(onError).toHaveBeenCalledTimes(1));
    expect(onError.mock.calls[0][0]).toMatch(/empty/);
    expect(saveBlobAsFile).not.toHaveBeenCalled();
    expect(console.error).toHaveBeenCalled();
  });

  it("surfaces a save failure and logs it", async () => {
    vi.mocked(saveBlobAsFile).mockRejectedValueOnce(new Error("disk full"));
    const onError = vi.fn();
    const onFinished = vi.fn();
    const session = await startMirrorRecording({
      native: nativeWithFrame(),
      audio: primedAudio(),
      includeMic: false,
      onError,
      onFinished,
    });
    session.stop();
    await vi.waitFor(() => expect(onFinished).toHaveBeenCalledTimes(1));
    expect(onError).toHaveBeenCalledWith("Could not save the recording: disk full");
    expect(console.error).toHaveBeenCalled();
  });

  it("a mic permission failure aborts, shows describeMicError text, and records nothing", async () => {
    voice.getUserMedia.mockRejectedValueOnce(Object.assign(new Error("no"), { name: "NotAllowedError" }));
    const audio = primedAudio();
    await expect(
      startMirrorRecording({ native: nativeWithFrame(), audio, includeMic: true }),
    ).rejects.toThrow(/Microphone permission was denied/);
    expect(FakeMediaRecorder.instances).toHaveLength(0);
    // The tap opened before the mic request is closed again.
    expect(ctx.destinations[0].stream.tracks[0].stop).toHaveBeenCalled();
  });

  it("a mic that arrives after the attempt was aborted is stopped and nothing is recorded", async () => {
    let resolveMic!: (stream: MediaStream) => void;
    const trackStop = vi.fn();
    voice.getUserMedia.mockImplementationOnce(
      () =>
        new Promise<MediaStream>((resolve) => {
          resolveMic = resolve;
        }),
    );
    const controller = new AbortController();
    const started = startMirrorRecording({
      native: nativeWithFrame(),
      audio: primedAudio(),
      includeMic: true,
      signal: controller.signal,
    });
    controller.abort();
    resolveMic({ getTracks: () => [{ stop: trackStop }] } as unknown as MediaStream);
    await expect(started).rejects.toThrow("Recording was cancelled.");
    expect(trackStop).toHaveBeenCalled();
    expect(FakeMediaRecorder.instances).toHaveLength(0);
    expect(saveBlobAsFile).not.toHaveBeenCalled();
  });

  it("adds the mic to the recorded audio and never plays it back", async () => {
    const audio = primedAudio();
    const session = await startMirrorRecording({
      native: nativeWithFrame(),
      audio,
      includeMic: true,
    });
    expect(session.hasMic).toBe(true);
    expect(voice.getUserMedia).toHaveBeenCalledWith({ audio: true });
    const dest = ctx.destinations[0];
    expect(captureStream.getAudioTracks()).toContain(dest.stream.tracks[0]);
    expect(ctx.micSources[0].node.connections).toEqual([dest]);
    expect(ctx.micSources[0].node.connections).not.toContain(ctx.destination);
    session.stop();
    expect(voice.trackStop).toHaveBeenCalled();
  });
});
