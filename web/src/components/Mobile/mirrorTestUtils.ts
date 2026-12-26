import { vi, type Mock } from "vitest";
import { encodeMediaPacket } from "./decode";
import type { PlaybackContext } from "./phoneAudio";

/** Test-only helpers for the mirror capture modules. Not used by production code. */

export class FakeAudioNode {
  readonly connections: unknown[] = [];
  connect = vi.fn((dest: unknown) => {
    this.connections.push(dest);
    return dest;
  });
  disconnect = vi.fn((dest?: unknown) => {
    if (dest === undefined) {
      this.connections.length = 0;
      return;
    }
    const index = this.connections.indexOf(dest);
    if (index >= 0) this.connections.splice(index, 1);
  });
}

export interface FakeTrack {
  kind: "audio" | "video";
  stop: Mock;
}

export class FakeMediaStreamLike {
  tracks: FakeTrack[];

  constructor(tracks: FakeTrack[]) {
    this.tracks = tracks;
  }

  getTracks(): FakeTrack[] {
    return [...this.tracks];
  }

  getAudioTracks(): FakeTrack[] {
    return this.tracks.filter((t) => t.kind === "audio");
  }

  getVideoTracks(): FakeTrack[] {
    return this.tracks.filter((t) => t.kind === "video");
  }

  addTrack(track: FakeTrack): void {
    this.tracks.push(track);
  }
}

export function makeTrack(kind: "audio" | "video"): FakeTrack {
  return { kind, stop: vi.fn() };
}

export class FakeSource extends FakeAudioNode {
  buffer: unknown = null;
  onended: (() => void) | null = null;
  start = vi.fn((_when: number) => undefined);
  stop = vi.fn(() => undefined);
}

export class FakeDestination extends FakeAudioNode {
  readonly stream: FakeMediaStreamLike;

  constructor() {
    super();
    this.stream = new FakeMediaStreamLike([makeTrack("audio")]);
  }
}

/** A fake AudioContext. Cast with asContext() where a PlaybackContext is needed. */
export class FakePlaybackContext {
  state = "running";
  currentTime = 0;
  readonly destination = new FakeAudioNode();
  readonly sources: FakeSource[] = [];
  readonly gains: FakeAudioNode[] = [];
  readonly micSources: Array<{ stream: unknown; node: FakeAudioNode }> = [];
  readonly destinations: FakeDestination[] = [];

  resume = vi.fn(async () => {
    this.state = "running";
  });
  close = vi.fn(async () => {
    this.state = "closed";
  });

  createBuffer = vi.fn((channels: number, length: number, sampleRate: number) => {
    const data = Array.from({ length: channels }, () => new Float32Array(length));
    return {
      numberOfChannels: channels,
      length,
      sampleRate,
      getChannelData: (i: number) => data[i],
    };
  });

  createBufferSource = vi.fn(() => {
    const source = new FakeSource();
    this.sources.push(source);
    return source;
  });

  createGain = vi.fn(() => {
    const gain = new FakeAudioNode();
    this.gains.push(gain);
    return gain;
  });

  createMediaStreamDestination = vi.fn(() => {
    const dest = new FakeDestination();
    this.destinations.push(dest);
    return dest;
  });

  createMediaStreamSource = vi.fn((stream: unknown) => {
    const node = new FakeAudioNode();
    this.micSources.push({ stream, node });
    return node;
  });
}

export function asContext(fake: FakePlaybackContext): PlaybackContext {
  return fake as unknown as PlaybackContext;
}

/** An AudioContext constructor that hands back one fake, for `new AudioContext()`. */
export function audioContextCtor(fake: FakePlaybackContext): new () => unknown {
  return class {
    constructor() {
      return fake;
    }
  } as unknown as new () => unknown;
}

/** A 12-byte media packet with the given payload and the audio bit (bit 63) set. */
export function audioPacket(payload: Uint8Array): ArrayBuffer {
  const packet = encodeMediaPacket({ pts: 0, payload });
  packet[0] |= 0x80;
  return packet.buffer as ArrayBuffer;
}

/** `frames` stereo s16le frames (left 1000, right -1000). */
export function audioFrame(frames: number): ArrayBuffer {
  const payload = new Uint8Array(frames * 4);
  const view = new DataView(payload.buffer);
  for (let i = 0; i < frames; i++) {
    view.setInt16(i * 4, 1000, true);
    view.setInt16(i * 4 + 2, -1000, true);
  }
  return audioPacket(payload);
}

export function fakeVideoFrame(width: number, height: number): VideoFrame {
  return {
    displayWidth: width,
    displayHeight: height,
    close: vi.fn(),
  } as unknown as VideoFrame;
}

export interface FakeContext2D {
  fillStyle: string;
  fillRect: Mock;
  drawImage: Mock;
  clearRect: Mock;
  setTransform: Mock;
}

function makeFakeContext2D(): FakeContext2D {
  return {
    fillStyle: "",
    fillRect: vi.fn(),
    drawImage: vi.fn(),
    clearRect: vi.fn(),
    setTransform: vi.fn(),
  };
}

/** One fake 2D context per canvas element, so tests can tell canvases apart. */
export function stubCanvasContexts(): { contextOf: (canvas: HTMLCanvasElement) => FakeContext2D } {
  const contexts = new WeakMap<HTMLCanvasElement, FakeContext2D>();
  const contextOf = (canvas: HTMLCanvasElement): FakeContext2D => {
    let ctx = contexts.get(canvas);
    if (!ctx) {
      ctx = makeFakeContext2D();
      contexts.set(canvas, ctx);
    }
    return ctx;
  };
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(function (
    this: HTMLCanvasElement,
  ) {
    return contextOf(this) as unknown as CanvasRenderingContext2D;
  } as never);
  return { contextOf };
}

/**
 * jsdom has neither canvas.toBlob nor captureStream. toBlob returns a PNG blob;
 * captureStream returns `stream`. The mocks record the canvas as `mock.contexts`.
 */
export function stubCanvasCapture(stream: FakeMediaStreamLike): {
  toBlob: Mock;
  captureStream: Mock;
} {
  const toBlob = vi.fn(function (cb: (blob: Blob | null) => void) {
    cb(new Blob(["png"], { type: "image/png" }));
  });
  const captureStream = vi.fn(() => stream as unknown as MediaStream);
  Object.defineProperty(HTMLCanvasElement.prototype, "toBlob", {
    configurable: true,
    writable: true,
    value: toBlob,
  });
  Object.defineProperty(HTMLCanvasElement.prototype, "captureStream", {
    configurable: true,
    writable: true,
    value: captureStream,
  });
  return { toBlob, captureStream };
}

export function removeCanvasCapture(): void {
  Reflect.deleteProperty(HTMLCanvasElement.prototype, "toBlob");
  Reflect.deleteProperty(HTMLCanvasElement.prototype, "captureStream");
}
