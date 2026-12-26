import { afterEach, describe, expect, it, vi } from "vitest";
import { encodeMediaPacket } from "./decode";
import { PhoneAudio, parseAudioFrame, parseAudioStatus } from "./phoneAudio";
import { FakePlaybackContext, asContext, audioFrame, audioPacket } from "./mirrorTestUtils";

const LIVE = { type: "audio_status", available: true, sampleRate: 48000, channels: 2 } as const;

function setup() {
  const fake = new FakePlaybackContext();
  const createContext = vi.fn(() => asContext(fake));
  const audio = new PhoneAudio({ createContext });
  audio.prime();
  audio.handleStatus(LIVE);
  return { fake, audio, createContext };
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("parseAudioStatus", () => {
  it("parses available and unavailable messages", () => {
    expect(parseAudioStatus(JSON.stringify(LIVE))).toEqual({
      type: "audio_status",
      available: true,
      sampleRate: 48000,
      channels: 2,
      message: undefined,
    });
    expect(
      parseAudioStatus(JSON.stringify({ type: "audio_status", available: false, message: "No audio" })),
    ).toMatchObject({ available: false, message: "No audio" });
  });

  it("returns null for other messages and for invalid JSON, and never throws", () => {
    expect(parseAudioStatus(JSON.stringify({ type: "video_meta" }))).toBeNull();
    expect(parseAudioStatus("audio_status but not json")).toBeNull();
    expect(parseAudioStatus("{")).toBeNull();
    expect(parseAudioStatus(JSON.stringify({ type: "audio_status" }))).toBeNull();
  });
});

describe("parseAudioFrame", () => {
  it("reads the frame count from the payload", () => {
    const frame = parseAudioFrame(audioFrame(4));
    expect(frame.frames).toBe(4);
    expect(frame.view.getInt16(0, true)).toBe(1000);
  });

  it("rejects a payload that is not whole stereo s16 frames", () => {
    const bad = audioPacket(new Uint8Array(3));
    expect(() => parseAudioFrame(bad)).toThrow(/multiple of 4/);
  });

  it("rejects a short packet", () => {
    expect(() => parseAudioFrame(new ArrayBuffer(4))).toThrow(/too short/);
  });

  it("ignores bytes past the declared payload length", () => {
    const packet = encodeMediaPacket({ payload: new Uint8Array(8) });
    packet[0] |= 0x80;
    const padded = new Uint8Array(packet.length + 4);
    padded.set(packet);
    expect(parseAudioFrame(padded.buffer as ArrayBuffer).frames).toBe(2);
  });
});

describe("PhoneAudio playback", () => {
  it("prime creates one context at 48 kHz, resumes it, and reuses it", () => {
    const { fake, audio, createContext } = setup();
    expect(createContext).toHaveBeenCalledTimes(1);
    expect(fake.resume).toHaveBeenCalled();
    audio.prime();
    expect(createContext).toHaveBeenCalledTimes(1);
    expect(audio.hasContext).toBe(true);
  });

  it("schedules chunks back to back", () => {
    const { fake, audio } = setup();
    audio.handleFrame(audioFrame(4800)); // 0.1 s
    audio.handleFrame(audioFrame(4800));
    expect(fake.sources[0].start).toHaveBeenCalledWith(0);
    expect(fake.sources[1].start).toHaveBeenCalledWith(0.1);
  });

  it("resets and stops already-queued sources when the queue runs more than 0.3 s ahead", () => {
    const { fake, audio } = setup();
    audio.handleFrame(audioFrame(9600)); // 0.2 s each
    audio.handleFrame(audioFrame(9600));
    expect(fake.sources[0].stop).not.toHaveBeenCalled();
    audio.handleFrame(audioFrame(9600)); // queue is now 0.4 s ahead of 0
    expect(fake.sources[0].stop).toHaveBeenCalled();
    expect(fake.sources[1].stop).toHaveBeenCalled();
    expect(fake.sources[2].start).toHaveBeenCalledWith(0);
  });

  it("drops chunks while the context is not running", () => {
    const { fake, audio } = setup();
    fake.state = "suspended";
    audio.handleFrame(audioFrame(480));
    expect(fake.sources).toHaveLength(0);
  });

  it("skips a malformed frame with console.error and does not throw", () => {
    const { fake, audio } = setup();
    const error = vi.spyOn(console, "error").mockImplementation(() => {});
    expect(() => audio.handleFrame(audioPacket(new Uint8Array(3)))).not.toThrow();
    expect(error).toHaveBeenCalled();
    expect(fake.sources).toHaveLength(0);
  });

  it("an unavailable status shows the message and does NOT close the context", () => {
    const { fake, audio } = setup();
    audio.handleStatus({ type: "audio_status", available: false, message: "Audio capture is off" });
    expect(audio.isAvailable).toBe(false);
    expect(audio.notice).toBe("Audio capture is off");
    expect(fake.close).not.toHaveBeenCalled();
    expect(audio.hasContext).toBe(true);
  });

  it("treats a wrong channel count or sample rate as unavailable with a message", () => {
    const { fake, audio } = setup();
    audio.handleStatus({ type: "audio_status", available: true, sampleRate: 48000, channels: 1 });
    expect(audio.isAvailable).toBe(false);
    expect(audio.notice).toMatch(/1 channel/);
    audio.handleStatus({ ...LIVE, sampleRate: 44100 });
    expect(audio.notice).toMatch(/44100 Hz/);
    audio.handleStatus(LIVE);
    expect(audio.isAvailable).toBe(true);
    expect(audio.notice).toBeNull();
    expect(fake.close).not.toHaveBeenCalled();
  });

  it("notifies subscribers when the notice changes", () => {
    const { audio } = setup();
    const listener = vi.fn();
    const unsubscribe = audio.subscribe(listener);
    audio.handleStatus({ type: "audio_status", available: false, message: "Off" });
    expect(listener).toHaveBeenLastCalledWith("Off");
    unsubscribe();
    audio.handleStatus(LIVE);
    expect(listener).toHaveBeenCalledTimes(1);
  });
});

describe("PhoneAudio recording tap", () => {
  it("returns null without a context", () => {
    const audio = new PhoneAudio({ createContext: () => null });
    audio.prime();
    expect(audio.openRecordingTap()).toBeNull();
  });

  it("feeds phone audio and mic into one destination, and never the speakers", () => {
    const { fake, audio } = setup();
    const tap = audio.openRecordingTap();
    expect(tap).not.toBeNull();
    const dest = fake.destinations[0];
    const micStream = { getTracks: () => [] } as unknown as MediaStream;
    tap!.addMic(micStream);

    const output = fake.gains[0];
    expect(output.connections).toContain(fake.destination);
    expect(output.connections).toContain(dest);
    const mic = fake.micSources[0];
    expect(mic.stream).toBe(micStream);
    expect(mic.node.connections).toEqual([dest]);
    expect(mic.node.connections).not.toContain(fake.destination);
  });

  it("close disconnects the tap only (speakers stay connected) and stops the destination tracks", () => {
    const { fake, audio } = setup();
    const tap = audio.openRecordingTap()!;
    tap.addMic({ getTracks: () => [] } as unknown as MediaStream);
    const dest = fake.destinations[0];
    tap.close();
    tap.close(); // idempotent

    expect(fake.gains[0].connections).toEqual([fake.destination]);
    expect(fake.micSources[0].node.disconnect).toHaveBeenCalled();
    expect(dest.stream.tracks[0].stop).toHaveBeenCalledTimes(1);
  });
});

describe("PhoneAudio close", () => {
  it("stops scheduled sources, closes the context and resets state", () => {
    const { fake, audio } = setup();
    audio.handleFrame(audioFrame(9600));
    audio.handleFrame(audioFrame(9600));
    audio.close();
    expect(fake.sources[0].stop).toHaveBeenCalled();
    expect(fake.sources[1].stop).toHaveBeenCalled();
    expect(fake.close).toHaveBeenCalledTimes(1);
    expect(audio.hasContext).toBe(false);
    expect(audio.isAvailable).toBe(false);
    expect(audio.notice).toBeNull();
  });

  it("with no AudioContext available, prime is a no-op and frames are dropped", () => {
    const audio = new PhoneAudio({ createContext: () => null });
    expect(() => audio.prime()).not.toThrow();
    audio.handleStatus(LIVE);
    expect(() => audio.handleFrame(audioFrame(480))).not.toThrow();
    expect(audio.hasContext).toBe(false);
  });
});
