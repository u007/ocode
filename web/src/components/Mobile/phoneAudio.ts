import type { MobileAudioStatusMessage } from "@/api/mobile";
import { parseMediaPacket } from "./decode";

/** Phone audio is always 48 kHz, interleaved stereo s16le. */
export const PHONE_AUDIO_SAMPLE_RATE = 48000;
const CHANNELS = 2;
const BYTES_PER_SAMPLE = 2;
const BYTES_PER_FRAME = CHANNELS * BYTES_PER_SAMPLE;
/** Beyond this lead over currentTime, the queue is stale and is reset. */
const MAX_AHEAD_SECONDS = 0.3;

/**
 * The slice of AudioContext this module uses. The real AudioContext satisfies
 * it; tests pass a fake through PhoneAudioOptions.createContext.
 */
export interface PlaybackContext {
  readonly state: string;
  readonly currentTime: number;
  readonly destination: AudioNode;
  resume(): Promise<void>;
  close(): Promise<void>;
  createBuffer(numberOfChannels: number, length: number, sampleRate: number): AudioBuffer;
  createBufferSource(): AudioBufferSourceNode;
  createGain(): GainNode;
  createMediaStreamDestination(): MediaStreamAudioDestinationNode;
  createMediaStreamSource(stream: MediaStream): MediaStreamAudioSourceNode;
}

export interface PhoneAudioOptions {
  /** Returns null when the browser has no usable audio context. */
  createContext?: () => PlaybackContext | null;
}

/** One recording tap: phone audio (and optionally the mic) into one destination. */
export interface RecordingTap {
  readonly stream: MediaStream;
  addMic(stream: MediaStream): void;
  close(): void;
}

export interface AudioFrame {
  pts: number;
  frames: number;
  view: DataView;
}

type NoticeListener = (notice: string | null) => void;

/**
 * Parse a text frame as an audio_status message. Returns null for anything
 * else and never throws (the caller falls through to the video path).
 */
export function parseAudioStatus(raw: string): MobileAudioStatusMessage | null {
  if (!raw.includes("audio_status")) return null;
  let value: unknown;
  try {
    value = JSON.parse(raw);
  } catch {
    // intentionally not logged: the caller falls through to parseServerText, which logs "invalid JSON server message" for the same text.
    return null;
  }
  if (!value || typeof value !== "object") return null;
  const obj = value as Record<string, unknown>;
  if (obj.type !== "audio_status" || typeof obj.available !== "boolean") return null;
  return {
    type: "audio_status",
    available: obj.available,
    sampleRate: typeof obj.sampleRate === "number" ? obj.sampleRate : undefined,
    channels: typeof obj.channels === "number" ? obj.channels : undefined,
    message: typeof obj.message === "string" ? obj.message : undefined,
  };
}

/**
 * Parse one binary audio frame: the 12-byte media header (bit 63 set, PTS in
 * the low 61 bits, u32 payload length) followed by PCM. Throws on a short or
 * mismatched header and on a payload that is not whole stereo s16 frames.
 */
export function parseAudioFrame(buf: ArrayBuffer): AudioFrame {
  const packet = parseMediaPacket(buf);
  if (packet.payload.byteLength % BYTES_PER_FRAME !== 0) {
    throw new Error(
      `mobile audio payload is ${packet.payload.byteLength} bytes, not a multiple of ${BYTES_PER_FRAME}`,
    );
  }
  const view = new DataView(
    packet.payload.buffer,
    packet.payload.byteOffset,
    packet.payload.byteLength,
  );
  return { pts: packet.pts, frames: packet.payload.byteLength / BYTES_PER_FRAME, view };
}

function unavailableText(msg: MobileAudioStatusMessage): string {
  if (!msg.available) {
    const text = msg.message?.trim();
    return text ? text : "Phone audio is unavailable.";
  }
  return (
    `Phone audio is unavailable: the phone sent ${msg.channels ?? "unknown"} channel(s) ` +
    `at ${msg.sampleRate ?? "unknown"} Hz, and this player needs ${CHANNELS} channels at ` +
    `${PHONE_AUDIO_SAMPLE_RATE} Hz.`
  );
}

function defaultCreateContext(): PlaybackContext | null {
  const Ctor = (globalThis as unknown as {
    AudioContext?: new (options?: { sampleRate?: number }) => PlaybackContext;
  }).AudioContext;
  if (typeof Ctor !== "function") return null;
  try {
    return new Ctor({ sampleRate: PHONE_AUDIO_SAMPLE_RATE });
  } catch (err) {
    console.error("mobile: AudioContext at 48 kHz failed, retrying with the default rate", err);
  }
  try {
    return new Ctor();
  } catch (err) {
    console.error("mobile: AudioContext unavailable", err);
    return null;
  }
}

/**
 * Plays the phone's PCM audio through one AudioContext. The context is created
 * and resumed from the Start click (prime), so the browser allows playback.
 * Chunks are scheduled back to back; a queue more than 0.3 s ahead is reset
 * and its sources stopped, so old and new audio never overlap.
 */
export class PhoneAudio {
  private readonly createContext: () => PlaybackContext | null;
  private ctx: PlaybackContext | null = null;
  /** Phone output: feeds the speakers (ctx.destination) and any recording tap. */
  private output: GainNode | null = null;
  private nextTime = 0;
  private readonly scheduled = new Set<AudioBufferSourceNode>();
  private readonly listeners = new Set<NoticeListener>();
  private available = false;
  private noticeText: string | null = null;

  constructor(options: PhoneAudioOptions = {}) {
    this.createContext = options.createContext ?? defaultCreateContext;
  }

  get isAvailable(): boolean {
    return this.available;
  }

  /** The unavailable message from the server, or null. */
  get notice(): string | null {
    return this.noticeText;
  }

  get hasContext(): boolean {
    return this.ctx !== null;
  }

  /** Called whenever the notice changes. Returns the unsubscribe function. */
  subscribe(listener: NoticeListener): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }

  /**
   * Create the context if absent and resume it. Call synchronously from the
   * Start click; safe to call repeatedly.
   */
  prime(): void {
    if (this.ctx && this.ctx.state === "closed") {
      this.ctx = null;
      this.output = null;
    }
    if (!this.ctx) {
      let ctx: PlaybackContext | null = null;
      try {
        ctx = this.createContext();
      } catch (err) {
        console.error("mobile: creating audio context failed", err);
      }
      if (ctx) this.attach(ctx);
    }
    this.resume();
  }

  /** Resume the context (for example when a recording starts). */
  resume(): void {
    const ctx = this.ctx;
    if (!ctx) return;
    try {
      ctx.resume().catch((err: unknown) => {
        console.error("mobile: resuming audio context failed", err);
      });
    } catch (err) {
      console.error("mobile: resuming audio context failed", err);
    }
  }

  /**
   * Apply an audio_status message. An unavailable status does NOT close the
   * context: the mic path still needs it.
   */
  handleStatus(msg: MobileAudioStatusMessage): void {
    if (msg.available && msg.channels === CHANNELS && msg.sampleRate === PHONE_AUDIO_SAMPLE_RATE) {
      this.available = true;
      this.noticeText = null;
    } else {
      this.available = false;
      this.stopScheduled();
      this.noticeText = unavailableText(msg);
    }
    this.emit();
  }

  /** Decode one audio frame and schedule it. Never throws into the socket. */
  handleFrame(buf: ArrayBuffer): void {
    const ctx = this.ctx;
    const output = this.output;
    // Drop chunks while not running: otherwise they pile up and burst on resume.
    if (!ctx || !output || !this.available || ctx.state !== "running") return;
    let frame: AudioFrame;
    try {
      frame = parseAudioFrame(buf);
    } catch (err) {
      console.error("mobile: malformed audio frame skipped", err);
      return;
    }
    if (frame.frames === 0) return;
    try {
      const audioBuffer = ctx.createBuffer(CHANNELS, frame.frames, PHONE_AUDIO_SAMPLE_RATE);
      const left = audioBuffer.getChannelData(0);
      const right = audioBuffer.getChannelData(1);
      const view = frame.view;
      for (let i = 0; i < frame.frames; i++) {
        const offset = i * BYTES_PER_FRAME;
        left[i] = view.getInt16(offset, true) / 32768;
        right[i] = view.getInt16(offset + BYTES_PER_SAMPLE, true) / 32768;
      }
      const source = ctx.createBufferSource();
      source.buffer = audioBuffer;
      source.connect(output);

      const now = ctx.currentTime;
      if (this.nextTime - now > MAX_AHEAD_SECONDS) {
        this.stopScheduled();
        this.nextTime = now;
      }
      if (this.nextTime < now) this.nextTime = now;
      this.scheduled.add(source);
      source.onended = () => {
        this.scheduled.delete(source);
      };
      source.start(this.nextTime);
      this.nextTime += frame.frames / PHONE_AUDIO_SAMPLE_RATE;
    } catch (err) {
      console.error("mobile: scheduling audio failed", err);
    }
  }

  /**
   * Open a recording tap: the phone output also feeds a MediaStream
   * destination. The mic (addMic) connects only to that destination, never to
   * the speakers. Returns null when there is no context.
   */
  openRecordingTap(): RecordingTap | null {
    const ctx = this.ctx;
    const output = this.output;
    if (!ctx || !output) return null;
    const dest = ctx.createMediaStreamDestination();
    output.connect(dest);
    let mic: MediaStreamAudioSourceNode | null = null;
    let closed = false;
    return {
      stream: dest.stream,
      addMic(stream: MediaStream) {
        if (closed || mic) return;
        mic = ctx.createMediaStreamSource(stream);
        mic.connect(dest);
      },
      close() {
        if (closed) return;
        closed = true;
        try {
          output.disconnect(dest);
        } catch {
          // intentionally not logged: disconnect() throws when the node is already detached, and close() can run after a previous teardown.
        }
        if (mic) {
          try {
            mic.disconnect();
          } catch {
            // intentionally not logged: the mic node may already be detached by an earlier close; teardown is idempotent by design.
          }
          mic = null;
        }
        for (const track of dest.stream.getTracks()) track.stop();
      },
    };
  }

  /** Stop every scheduled source, close the context, and reset state. */
  close(): void {
    this.stopScheduled();
    const ctx = this.ctx;
    this.ctx = null;
    this.output = null;
    this.nextTime = 0;
    this.available = false;
    this.noticeText = null;
    this.emit();
    if (!ctx) return;
    try {
      ctx.close().catch((err: unknown) => {
        console.error("mobile: closing audio context failed", err);
      });
    } catch (err) {
      console.error("mobile: closing audio context failed", err);
    }
  }

  private attach(ctx: PlaybackContext): void {
    const output = ctx.createGain();
    output.connect(ctx.destination);
    this.ctx = ctx;
    this.output = output;
    this.nextTime = 0;
  }

  private stopScheduled(): void {
    for (const source of this.scheduled) {
      try {
        source.stop();
      } catch {
        // intentionally not logged: stop() throws InvalidStateError on a source that never started or already ended, which is expected during a reset.
      }
    }
    this.scheduled.clear();
  }

  private emit(): void {
    for (const listener of this.listeners) listener(this.noticeText);
  }
}
