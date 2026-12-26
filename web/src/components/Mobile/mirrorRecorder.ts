import { describeMicError } from "@/components/Chat/useVoiceRecorder";
import { saveBlobAsFile } from "@/lib/saveBlob";
import type { NativeFrameCanvas } from "./nativeFrameCanvas";
import type { PhoneAudio, RecordingTap } from "./phoneAudio";
import { fitVideoRect } from "./pointer";

export const RECORD_FPS = 30;
const TIMESLICE_MS = 1000;

export const UNSUPPORTED_RECORDING_MESSAGE = "Screen recording is not supported in this browser.";
export const NO_FRAME_TO_RECORD_MESSAGE = "No frame to record yet.";
export const NO_CONTEXT_FOR_MIC_MESSAGE =
  "Microphone recording needs the phone audio context, which this browser does not provide.";
const CANCELLED_MESSAGE = "Recording was cancelled.";

export interface RecordingFormat {
  mimeType: string;
  extension: "mp4" | "webm";
}

/** First supported wins. avc1.42E01E (level 3.0) is too small for a phone frame. */
const FORMAT_CANDIDATES: ReadonlyArray<RecordingFormat> = [
  { mimeType: "video/mp4;codecs=avc1,mp4a.40.2", extension: "mp4" },
  { mimeType: "video/mp4", extension: "mp4" },
  { mimeType: "video/webm;codecs=vp9,opus", extension: "webm" },
  { mimeType: "video/webm;codecs=vp8,opus", extension: "webm" },
  { mimeType: "video/webm", extension: "webm" },
];

export function chooseRecordingFormat(
  isTypeSupported: (type: string) => boolean,
): RecordingFormat | null {
  for (const candidate of FORMAT_CANDIDATES) {
    if (isTypeSupported(candidate.mimeType)) return { ...candidate };
  }
  return null;
}

/** Round down to an even number (encoders need even sides), minimum 2. */
export function evenDimension(n: number): number {
  return Math.max(2, Math.floor(n / 2) * 2);
}

/** ISO stamp with no colons or dots, safe in file names on every platform. */
function fileStamp(date: Date): string {
  return date.toISOString().replace(/[:.]/g, "-");
}

export function recordingFilename(extension: "mp4" | "webm", date: Date): string {
  return `ocode-mobile-recording-${fileStamp(date)}.${extension}`;
}

export function snapshotFilename(date: Date): string {
  return `ocode-mobile-snapshot-${fileStamp(date)}.png`;
}

/** m:ss, or h:mm:ss from one hour. */
export function formatElapsed(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  const ss = String(seconds).padStart(2, "0");
  if (hours > 0) return `${hours}:${String(minutes).padStart(2, "0")}:${ss}`;
  return `${minutes}:${ss}`;
}

export function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function browserSupports(type: string): boolean {
  if (typeof MediaRecorder === "undefined" || typeof MediaRecorder.isTypeSupported !== "function") {
    return false;
  }
  return MediaRecorder.isTypeSupported(type);
}

function defaultGetUserMedia(constraints: MediaStreamConstraints): Promise<MediaStream> {
  return navigator.mediaDevices.getUserMedia(constraints);
}

function defaultCreateCanvas(): HTMLCanvasElement {
  return document.createElement("canvas");
}

export interface MirrorRecordingOptions {
  native: NativeFrameCanvas;
  audio: PhoneAudio;
  includeMic: boolean;
  /** Aborting drops the start: any mic that arrives later is stopped, not recorded. */
  signal?: AbortSignal;
  getUserMedia?: (constraints: MediaStreamConstraints) => Promise<MediaStream>;
  createCanvas?: () => HTMLCanvasElement;
  now?: () => Date;
  /** Receives every problem the user should see (save failure, empty recording, fault). */
  onError?: (message: string) => void;
  /** Called once the file was saved or the attempt was abandoned. */
  onFinished?: () => void;
}

/** Everything a recording holds, released in one place (idempotent). */
interface RecordingResources {
  timer: ReturnType<typeof setInterval> | null;
  mic: MediaStream | null;
  canvasStream: MediaStream | null;
  tap: RecordingTap | null;
}

function stopStreamTracks(stream: MediaStream | null): void {
  if (!stream) return;
  for (const track of stream.getTracks()) {
    try {
      track.stop();
    } catch (err) {
      console.error("mobile: stopping a recording track failed", err);
    }
  }
}

function releaseResources(resources: RecordingResources): void {
  if (resources.timer !== null) {
    clearInterval(resources.timer);
    resources.timer = null;
  }
  stopStreamTracks(resources.mic);
  resources.mic = null;
  stopStreamTracks(resources.canvasStream);
  resources.canvasStream = null;
  resources.tap?.close();
  resources.tap = null;
}

interface SessionParts {
  recorder: MediaRecorder;
  resources: RecordingResources;
  startedAt: number;
  filename: string;
  mimeType: string;
  hasPhoneAudio: boolean;
  hasMic: boolean;
  onError?: (message: string) => void;
  onFinished?: () => void;
}

/**
 * One screen recording. It owns its references and saves its own file, so a
 * stop from anywhere (unmount, socket close, Disconnect) still produces a file.
 * It never touches the AudioContext: the PhoneAudio owner closes that after
 * stop().
 */
export class MirrorRecordingSession {
  readonly startedAt: number;
  readonly filename: string;
  readonly hasPhoneAudio: boolean;
  readonly hasMic: boolean;
  private readonly recorder: MediaRecorder;
  private readonly resources: RecordingResources;
  private readonly chunks: Blob[] = [];
  private readonly mimeType: string;
  private readonly onError?: (message: string) => void;
  private readonly onFinished?: () => void;
  private stopRequested = false;
  private finalizing = false;
  private fault: string | null = null;

  constructor(parts: SessionParts) {
    this.recorder = parts.recorder;
    this.resources = parts.resources;
    this.startedAt = parts.startedAt;
    this.filename = parts.filename;
    this.mimeType = parts.mimeType;
    this.hasPhoneAudio = parts.hasPhoneAudio;
    this.hasMic = parts.hasMic;
    this.onError = parts.onError;
    this.onFinished = parts.onFinished;

    this.recorder.ondataavailable = (event: BlobEvent) => {
      if (event.data && event.data.size > 0) this.chunks.push(event.data);
    };
    this.recorder.onerror = (event: Event) => {
      console.error("mobile: screen recording failed", event);
      if (!this.fault) this.fault = "Screen recording stopped unexpectedly.";
      // Browsers fire stop after error: the file is saved there, once.
      this.stop();
    };
    this.recorder.onstop = () => {
      this.finalize();
    };
    this.recorder.start(TIMESLICE_MS);
  }

  /**
   * Stop the recording and save the file. Idempotent. The recorder stops first:
   * its onstop finalizes the file, then mic, canvas tracks and the tap are released.
   */
  stop(): void {
    if (this.stopRequested) return;
    this.stopRequested = true;
    if (this.recorder.state !== "inactive") {
      try {
        this.recorder.stop();
      } catch (err) {
        console.error("mobile: stopping the recorder failed", err);
      }
    }
    releaseResources(this.resources);
  }

  /** Stop without saving (a start that was cancelled after it resolved). */
  discard(): void {
    this.finalizing = true;
    this.stop();
  }

  private finalize(): void {
    if (this.finalizing) return;
    this.finalizing = true;
    releaseResources(this.resources);
    void this.saveAndReport();
  }

  private async saveAndReport(): Promise<void> {
    const problems: string[] = [];
    if (this.fault) problems.push(this.fault);
    const blob = new Blob(this.chunks.splice(0), {
      type: this.recorder.mimeType || this.mimeType,
    });
    if (blob.size === 0) {
      console.error("mobile: recording produced no data; nothing was saved");
      problems.push("The recording was empty, so no file was saved.");
    } else {
      try {
        await saveBlobAsFile(blob, this.filename);
      } catch (err) {
        console.error("mobile: saving the recording failed", err);
        problems.push(`Could not save the recording: ${messageOf(err)}`);
      }
    }
    if (problems.length > 0) this.onError?.(problems.join(" "));
    this.onFinished?.();
  }
}

/**
 * Start a screen recording of the native frame, with phone audio and an
 * optional mic. Rejects with a user-facing message when it cannot start.
 */
export async function startMirrorRecording(
  opts: MirrorRecordingOptions,
): Promise<MirrorRecordingSession> {
  const format = chooseRecordingFormat(browserSupports);
  if (!format) throw new Error(UNSUPPORTED_RECORDING_MESSAGE);
  const size = opts.native.size();
  if (size.width <= 0 || size.height <= 0) throw new Error(NO_FRAME_TO_RECORD_MESSAGE);
  const tap = opts.audio.openRecordingTap();
  if (opts.includeMic && !tap) throw new Error(NO_CONTEXT_FOR_MIC_MESSAGE);

  const resources: RecordingResources = { timer: null, mic: null, canvasStream: null, tap };
  try {
    if (opts.signal?.aborted) throw new Error(CANCELLED_MESSAGE);
    if (opts.includeMic) {
      const getUserMedia = opts.getUserMedia ?? defaultGetUserMedia;
      let stream: MediaStream;
      try {
        stream = await getUserMedia({ audio: true });
      } catch (err) {
        console.error("mobile: microphone unavailable", err);
        throw new Error(describeMicError(err));
      }
      resources.mic = stream;
      if (opts.signal?.aborted) throw new Error(CANCELLED_MESSAGE);
      tap?.addMic(stream);
    }

    // A fixed-size canvas: rotation letterboxes into it instead of resizing it.
    const canvas = (opts.createCanvas ?? defaultCreateCanvas)();
    canvas.width = evenDimension(size.width);
    canvas.height = evenDimension(size.height);
    const g = canvas.getContext("2d");
    if (!g) throw new Error("Screen recording is not available in this browser.");
    const drawFrame = () => {
      const width = canvas.width;
      const height = canvas.height;
      const native = opts.native.size();
      g.fillStyle = "#000";
      g.fillRect(0, 0, width, height);
      const fitted = fitVideoRect(width, height, native.width, native.height);
      if (fitted) {
        g.drawImage(opts.native.canvas, fitted.left, fitted.top, fitted.width, fitted.height);
      }
    };
    drawFrame();
    // A static phone screen produces no new frames, so redraw on a timer.
    resources.timer = setInterval(drawFrame, 1000 / RECORD_FPS);

    const canvasStream = canvas.captureStream(RECORD_FPS);
    resources.canvasStream = canvasStream;
    const hasPhoneAudio = tap !== null && opts.audio.isAvailable;
    const hasMic = resources.mic !== null;
    // Audio goes on the stream before the recorder is built: tracks cannot be
    // changed once recording has started.
    if (tap && (hasPhoneAudio || hasMic)) {
      for (const track of tap.stream.getAudioTracks()) canvasStream.addTrack(track);
    }

    const recorder = new MediaRecorder(canvasStream, { mimeType: format.mimeType });
    const now = (opts.now ?? (() => new Date()))();
    return new MirrorRecordingSession({
      recorder,
      resources,
      startedAt: Date.now(),
      filename: recordingFilename(format.extension, now),
      mimeType: format.mimeType,
      hasPhoneAudio,
      hasMic,
      onError: opts.onError,
      onFinished: opts.onFinished,
    });
  } catch (err) {
    releaseResources(resources);
    throw err;
  }
}
