import { useCallback, useEffect, useRef, useState } from "react";
import { saveBlobAsFile } from "@/lib/saveBlob";
import { NativeFrameCanvas } from "./nativeFrameCanvas";
import { PhoneAudio } from "./phoneAudio";
import {
  MirrorRecordingSession,
  messageOf,
  snapshotFilename,
  startMirrorRecording,
} from "./mirrorRecorder";

export const NO_PHONE_AUDIO_RECORDING_NOTICE = "This recording has no phone audio.";
export const NO_AUDIO_CONTEXT_NOTICE =
  "Phone audio is not available in this browser, so the phone's sound will not play here.";
const ELAPSED_TICK_MS = 1000;

export interface MirrorCapture {
  /** Stable. drawFrame writes each decoded frame here. */
  readonly nativeFrame: NativeFrameCanvas;
  /** Stable. Owns the playback AudioContext. */
  readonly audio: PhoneAudio;
  readonly recording: boolean;
  readonly starting: boolean;
  readonly elapsedMs: number;
  readonly includeMic: boolean;
  setIncludeMic(value: boolean): void;
  readonly error: string | null;
  dismissError(): void;
  readonly notice: string | null;
  /** Call synchronously from the Start click, before startSession. */
  beginSession(): void;
  /** Stop and save any recording, then close audio. Idempotent. */
  endSession(): void;
  startRecording(): Promise<void>;
  stopRecording(): void;
  takeSnapshot(): Promise<void>;
  resetFrames(): void;
}

/**
 * React state for mirror capture: audio playback, snapshot and recording.
 * Every method is stable (its identity never changes), so callers may use it
 * from effects and socket callbacks.
 */
export function useMirrorCapture(): MirrorCapture {
  const mountedRef = useRef(true);
  const [nativeFrame] = useState(() => new NativeFrameCanvas());
  const [audio] = useState(() => new PhoneAudio());
  const [audioNotice, setAudioNotice] = useState<string | null>(null);
  const [recordingNotice, setRecordingNotice] = useState<string | null>(null);
  const [recording, setRecording] = useState(false);
  const [starting, setStarting] = useState(false);
  const [startedAt, setStartedAt] = useState<number | null>(null);
  const [elapsedMs, setElapsedMs] = useState(0);
  const [includeMic, setIncludeMicState] = useState(false);
  const includeMicRef = useRef(false);
  const [error, setError] = useState<string | null>(null);
  const sessionRef = useRef<MirrorRecordingSession | null>(null);
  // One controller per start attempt: endSession aborts the attempt in flight.
  const pendingRef = useRef<AbortController | null>(null);

  useEffect(
    () =>
      audio.subscribe((notice) => {
        if (mountedRef.current) setAudioNotice(notice);
      }),
    [audio],
  );

  const endSession = useCallback(() => {
    const pending = pendingRef.current;
    pendingRef.current = null;
    pending?.abort();
    const session = sessionRef.current;
    sessionRef.current = null;
    // Recorder first (its onstop saves the file), then the context.
    session?.stop();
    audio.close();
    if (mountedRef.current) {
      setRecording(false);
      setStarting(false);
      setStartedAt(null);
      setRecordingNotice(null);
    }
  }, [audio]);

  const beginSession = useCallback(() => {
    audio.prime();
    if (!mountedRef.current) return;
    setError(null);
    setAudioNotice(audio.hasContext ? audio.notice : NO_AUDIO_CONTEXT_NOTICE);
  }, [audio]);

  const resetFrames = useCallback(() => {
    nativeFrame.reset();
  }, [nativeFrame]);

  const setIncludeMic = useCallback((value: boolean) => {
    includeMicRef.current = value;
    setIncludeMicState(value);
  }, []);

  const dismissError = useCallback(() => {
    setError(null);
  }, []);

  const stopRecording = useCallback(() => {
    const session = sessionRef.current;
    if (!session) return;
    sessionRef.current = null;
    session.stop();
    if (mountedRef.current) {
      setRecording(false);
      setStartedAt(null);
    }
  }, []);

  const startRecording = useCallback(async () => {
    if (sessionRef.current || pendingRef.current) return;
    const controller = new AbortController();
    pendingRef.current = controller;
    setError(null);
    setStarting(true);
    let self: MirrorRecordingSession | null = null;
    try {
      audio.prime();
      const session = await startMirrorRecording({
        native: nativeFrame,
        audio,
        includeMic: includeMicRef.current,
        signal: controller.signal,
        onError: (message) => {
          if (mountedRef.current) setError(message);
        },
        onFinished: () => {
          // A stale session finishing must not clear a newer one's state.
          if (self === null || sessionRef.current !== self) return;
          sessionRef.current = null;
          if (mountedRef.current) {
            setRecording(false);
            setStartedAt(null);
          }
        },
      });
      if (controller.signal.aborted) {
        // Dropped: the attempt was cancelled after the session resolved.
        session.discard();
        return;
      }
      sessionRef.current = session;
      self = session;
      setElapsedMs(0);
      setStartedAt(session.startedAt);
      setRecording(true);
      setRecordingNotice(session.hasPhoneAudio ? null : NO_PHONE_AUDIO_RECORDING_NOTICE);
    } catch (err) {
      if (controller.signal.aborted) return;
      console.error("mobile: starting the recording failed", err);
      if (mountedRef.current) setError(messageOf(err));
    } finally {
      // Only the attempt that still owns the slot may clear `starting`.
      if (pendingRef.current === controller) {
        pendingRef.current = null;
        if (mountedRef.current) setStarting(false);
      }
    }
  }, [audio, nativeFrame]);

  const takeSnapshot = useCallback(async () => {
    let blob: Blob;
    try {
      blob = await nativeFrame.snapshot();
    } catch (err) {
      console.error("mobile: snapshot failed", err);
      if (mountedRef.current) setError(messageOf(err));
      return;
    }
    try {
      await saveBlobAsFile(blob, snapshotFilename(new Date()));
    } catch (err) {
      console.error("mobile: saving the snapshot failed", err);
      if (mountedRef.current) setError(`Could not save the snapshot: ${messageOf(err)}`);
    }
  }, [nativeFrame]);

  useEffect(() => {
    if (!recording || startedAt === null) return;
    const tick = () => {
      if (mountedRef.current) setElapsedMs(Date.now() - startedAt);
    };
    tick();
    const id = setInterval(tick, ELAPSED_TICK_MS);
    return () => clearInterval(id);
  }, [recording, startedAt]);

  // Unmount: stop the recording (which saves) and close audio. Re-setting
  // mountedRef in the effect body keeps StrictMode's remount working.
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      endSession();
    };
  }, [endSession]);

  const notice =
    [audioNotice, recordingNotice].filter((n): n is string => n !== null).join(" ") || null;

  return {
    nativeFrame,
    audio,
    recording,
    starting,
    elapsedMs,
    includeMic,
    setIncludeMic,
    error,
    dismissError,
    notice,
    beginSession,
    endSession,
    startRecording,
    stopRecording,
    takeSnapshot,
    resetFrames,
  };
}
