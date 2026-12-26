import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  Camera,
  Circle,
  Home as HomeIcon,
  Layers,
  Maximize2,
  RefreshCw,
  RotateCw,
  Send,
  Smartphone,
  Square,
  X,
} from "lucide-react";
import {
  listMobileDevices,
  mobileStreamPath,
  startMobileSession,
  stopMobileSession,
  type MobileClientMessage,
  type MobileDevice,
  type MobileServerTextMessage,
  type MobileVideoMetaMessage,
} from "@/api/mobile";
import { detectMobileSupport } from "./support";
import { isMobileAudioFrame } from "./decode";
import { formatElapsed } from "./mirrorRecorder";
import { parseAudioStatus } from "./phoneAudio";
import { StreamDecoder } from "./streamDecoder";
import { zoomAnchorScroll, type ZoomAnchor } from "./zoomAnchor";
import { useMirrorCapture } from "./useMirrorCapture";
import { fitVideoRect, mapClientToFrame } from "./pointer";
import { PointerTransition } from "./pointerTransition";
import {
  ANDROID_KEYCODE,
  buildScrollMessage,
  encodeClientMessage,
  keyPressMessages,
  buildRotateMessage,
  buildTextMessage,
  splitTextChunks,
} from "./control";
import { ApiError } from "@/api/client";

type SessionStatus = "idle" | "starting" | "connecting" | "streaming" | "disconnected";

// Local view zoom only (trackpad pinch). Never sent to the phone.
const MIN_ZOOM = 0.5;
const MAX_ZOOM = 4;

function clampZoom(z: number): number {
  return Number.isFinite(z) ? Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, z)) : 1;
}

// Safari/WKWebView trackpad pinch fires these non-standard gesture events.
type GestureLikeEvent = Event & { scale: number };

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function parseServerText(raw: string): MobileServerTextMessage | null {
  let value: unknown;
  try {
    value = JSON.parse(raw);
  } catch (err) {
    console.error("mobile: invalid JSON server message", err);
    return null;
  }
  if (!value || typeof value !== "object") return null;
  const obj = value as Record<string, unknown>;
  if (obj.type === "video_meta" && typeof obj.width === "number" && typeof obj.height === "number") {
    return {
      type: "video_meta",
      codec: typeof obj.codec === "string" ? obj.codec : "h264",
      width: obj.width,
      height: obj.height,
      sessionCount: typeof obj.sessionCount === "number" ? obj.sessionCount : undefined,
      clientResized: typeof obj.clientResized === "boolean" ? obj.clientResized : undefined,
    };
  }
  if (obj.type === "error" && typeof obj.message === "string") {
    return { type: "error", message: obj.message };
  }
  if (obj.type === "closed" && typeof obj.reason === "string") {
    return { type: "closed", reason: obj.reason };
  }
  return null;
}

/**
 * Mobile screen-mirror view: device list -> session -> H.264 WebCodecs canvas
 * with pointer/key/text toolbar controls. Global view like Pulse/Models.
 */
export default function MobilePanel() {
  const [support] = useState(() => detectMobileSupport());
  const [devices, setDevices] = useState<MobileDevice[] | null>(null);
  const [devicesLoading, setDevicesLoading] = useState(false);
  const [devicesError, setDevicesError] = useState<string | null>(null);

  const [status, setStatus] = useState<SessionStatus>("idle");
  const [sessionId, setSessionId] = useState<string | null>(null);
  const [activeSerial, setActiveSerial] = useState<string | null>(null);
  const [sessionError, setSessionError] = useState<string | null>(null);
  const [serverNotice, setServerNotice] = useState<string | null>(null);
  const [videoMeta, setVideoMeta] = useState<MobileVideoMetaMessage | null>(null);
  const [hasFrame, setHasFrame] = useState(false);
  const [textInput, setTextInput] = useState("");
  const [zoom, setZoom] = useState(1);

  const mountedRef = useRef(true);
  // Zoom bookkeeping. `targetZoomRef` is the latest requested zoom (state lags
  // while wheel/gesture events coalesce); `shownZoomRef` is the zoom the DOM shows.
  const targetZoomRef = useRef(1);
  const shownZoomRef = useRef(1);
  // Set by each zoom step, applied in useLayoutEffect once the canvas has resized.
  const zoomAnchorRef = useRef<Omit<ZoomAnchor, "toZoom"> | null>(null);
  const lastPointerRef = useRef<{ clientX: number; clientY: number } | null>(null);
  const attemptRef = useRef(0);
  const sessionIdRef = useRef<string | null>(null);
  const videoMetaRef = useRef<MobileVideoMetaMessage | null>(null);
  const hasFrameRef = useRef(false);
  const wsRef = useRef<WebSocket | null>(null);
  const decoderRef = useRef<StreamDecoder | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const mirrorAreaRef = useRef<HTMLDivElement | null>(null);
  const capture = useMirrorCapture();

  const sendControlRef = useRef<(msg: MobileClientMessage) => void>(() => {});
  const sendControl = useCallback((msg: MobileClientMessage) => {
    const ws = wsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    ws.send(encodeClientMessage(msg));
  }, []);
  sendControlRef.current = sendControl;

  /** Pointer offset inside the mirror area's padding box (the scroll origin). */
  const areaPointer = useCallback((clientX: number, clientY: number) => {
    const area = mirrorAreaRef.current;
    if (!area) return null;
    const rect = area.getBoundingClientRect();
    return { x: clientX - rect.left - area.clientLeft, y: clientY - rect.top - area.clientTop };
  }, []);

  /**
   * Zoom anchor point: the last pointer seen over the mirror area, or the
   * centre of the visible area when none has been seen (Safari gesture events
   * carry no reliable coordinates).
   */
  const zoomPointer = useCallback(() => {
    const area = mirrorAreaRef.current;
    const last = lastPointerRef.current;
    const fromPointer = last ? areaPointer(last.clientX, last.clientY) : null;
    if (fromPointer) return fromPointer;
    return { x: (area?.clientWidth ?? 0) / 2, y: (area?.clientHeight ?? 0) / 2 };
  }, [areaPointer]);

  /**
   * Set the local view zoom. With a pointer, the scroll position is re-anchored
   * after the resize so the content under the pointer stays put. Without one
   * (reset), any pending anchor is dropped.
   */
  const applyZoom = useCallback((next: number, pointer: { x: number; y: number } | null) => {
    const area = mirrorAreaRef.current;
    zoomAnchorRef.current =
      pointer && area
        ? {
            x: pointer.x,
            y: pointer.y,
            scrollLeft: area.scrollLeft,
            scrollTop: area.scrollTop,
            fromZoom: shownZoomRef.current,
          }
        : null;
    targetZoomRef.current = next;
    setZoom(next);
  }, []);

  const resetZoom = useCallback(() => applyZoom(1, null), [applyZoom]);

  useLayoutEffect(() => {
    shownZoomRef.current = zoom;
    const anchor = zoomAnchorRef.current;
    const area = mirrorAreaRef.current;
    if (!anchor || !area) return;
    const next = zoomAnchorScroll({ ...anchor, toZoom: zoom });
    area.scrollLeft = next.left;
    area.scrollTop = next.top;
  }, [zoom]);

  const [pointers] = useState(
    () => new PointerTransition((msg) => sendControlRef.current(msg)),
  );

  const releaseAllPointers = useCallback(() => {
    pointers.releaseAll();
  }, [pointers]);

  const loadDevices = useCallback(async () => {
    setDevicesLoading(true);
    setDevicesError(null);
    try {
      const res = await listMobileDevices();
      if (!mountedRef.current) return;
      setDevices(res.devices);
    } catch (err) {
      console.error("mobile: listing devices failed", err);
      if (!mountedRef.current) return;
      setDevicesError(errorMessage(err));
      setDevices([]);
    } finally {
      if (mountedRef.current) setDevicesLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!support.supported) return;
    void loadDevices();
  }, [support.supported, loadDevices]);

  const clearCanvas = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (ctx) ctx.clearRect(0, 0, canvas.width, canvas.height);
  }, []);

  const updateMeta = useCallback((meta: MobileVideoMetaMessage | null) => {
    videoMetaRef.current = meta;
    setVideoMeta(meta);
  }, []);

  const drawFrame = useCallback((frame: VideoFrame) => {
    try {
      const canvas = canvasRef.current;
      if (!canvas) return;
      const dpr = window.devicePixelRatio || 1;
      const cssW = canvas.clientWidth || frame.displayWidth;
      const cssH = canvas.clientHeight || frame.displayHeight;
      if (cssW <= 0 || cssH <= 0) return;
      const backingW = Math.round(cssW * dpr);
      const backingH = Math.round(cssH * dpr);
      if (canvas.width !== backingW || canvas.height !== backingH) {
        canvas.width = backingW;
        canvas.height = backingH;
      }
      const ctx = canvas.getContext("2d");
      if (!ctx) return;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.fillStyle = "#000";
      ctx.fillRect(0, 0, cssW, cssH);
      const fitted = fitVideoRect(cssW, cssH, frame.displayWidth, frame.displayHeight);
      if (fitted) ctx.drawImage(frame, fitted.left, fitted.top, fitted.width, fitted.height);
      capture.nativeFrame.draw(frame);
      if (!hasFrameRef.current) {
        hasFrameRef.current = true;
        setHasFrame(true);
      }
    } finally {
      frame.close();
    }
  }, [capture.nativeFrame]);

  const handleServerText = useCallback(
    (raw: string, decoder: StreamDecoder | null) => {
      const audioStatus = parseAudioStatus(raw);
      if (audioStatus) {
        capture.audio.handleStatus(audioStatus);
        return;
      }
      const msg = parseServerText(raw);
      if (!msg) return;
      if (msg.type === "video_meta") {
        updateMeta(msg);
        decoder?.setVideoMeta(msg);
      } else if (msg.type === "error") {
        setSessionError(msg.message);
      } else if (msg.type === "closed") {
        setServerNotice(`Session closed: ${msg.reason}`);
        releaseAllPointers();
        capture.endSession();
        setStatus("disconnected");
      }
    },
    [updateMeta, releaseAllPointers, capture.audio, capture.endSession],
  );

  const teardown = useCallback(
    async (deleteOnServer: boolean) => {
      attemptRef.current++;
      const id = sessionIdRef.current;
      sessionIdRef.current = null;
      releaseAllPointers();
      decoderRef.current?.close();
      decoderRef.current = null;
      const ws = wsRef.current;
      wsRef.current = null;
      if (ws) {
        ws.onopen = null;
        ws.onmessage = null;
        ws.onerror = null;
        ws.onclose = null;
        try {
          ws.close();
        } catch (err) {
          console.error("mobile: closing socket failed", err);
        }
      }
      // Before the mounted check: unmount-time teardown must also stop and save.
      capture.endSession();
      if (!mountedRef.current) return;
      clearCanvas();
      capture.resetFrames();
      setSessionId(null);
      setStatus("idle");
      setVideoMeta(null);
      updateMeta(null);
      hasFrameRef.current = false;
      setHasFrame(false);
      resetZoom();
      setServerNotice(null);
      if (deleteOnServer && id) {
        try {
          await stopMobileSession(id);
        } catch (err) {
          if (err instanceof ApiError && err.status === 404) return;
          console.error(`mobile: stopping session ${id} failed`, err);
          if (mountedRef.current) setSessionError(errorMessage(err));
        }
      }
    },
    [releaseAllPointers, clearCanvas, updateMeta, resetZoom, capture.endSession, capture.resetFrames],
  );

  const startSession = useCallback(
    async (serial: string) => {
      if (status === "starting" || status === "connecting" || status === "streaming") return;
      // teardown(false) runs synchronously up to its end and closes the old
      // audio context; beginSession then creates the new one in the same click.
      const previous = teardown(false);
      capture.beginSession();
      await previous;
      const attempt = ++attemptRef.current;
      setSessionError(null);
      setServerNotice(null);
      setActiveSerial(serial);
      setStatus("starting");
      try {
        const res = await startMobileSession({ serial });
        if (!mountedRef.current || attempt !== attemptRef.current) {
          // A view switch/unmount during Start must not strand a viewer-less
          // session (later starts would otherwise fail with 409).
          try {
            await stopMobileSession(res.session_id);
          } catch (err) {
            console.error(`mobile: stopping stale session ${res.session_id} failed`, err);
          }
          return;
        }
        const id = res.session_id;
        sessionIdRef.current = id;
        setSessionId(id);
        setStatus("connecting");
        const decoder = new StreamDecoder({
          onFrame: drawFrame,
          onError: (err) => {
            console.error("mobile: decoder error", err);
            if (mountedRef.current) setSessionError(err.message);
          },
          onResetVideo: () => sendControlRef.current({ type: "reset_video" }),
        });
        decoderRef.current = decoder;
        const ws = new WebSocket(mobileStreamPath(id));
        ws.binaryType = "arraybuffer";
        wsRef.current = ws;
        ws.onopen = () => {
          if (wsRef.current !== ws || !mountedRef.current) return;
          setStatus("streaming");
        };
        ws.onmessage = (ev: MessageEvent) => {
          if (wsRef.current !== ws || !mountedRef.current) return;
          if (typeof ev.data === "string") {
            handleServerText(ev.data, decoder);
          } else if (ev.data instanceof ArrayBuffer) {
            if (isMobileAudioFrame(ev.data)) {
              capture.audio.handleFrame(ev.data);
              return;
            }
            decoder.handleBinary(ev.data);
          } else {
            console.error("mobile: unexpected binary WS payload", typeof ev.data);
          }
        };
        ws.onerror = () => {
          if (wsRef.current !== ws || !mountedRef.current) return;
          setSessionError("Mobile stream connection error.");
        };
        ws.onclose = () => {
          if (wsRef.current !== ws) return;
          wsRef.current = null;
          releaseAllPointers();
          capture.endSession();
          if (mountedRef.current) setStatus("disconnected");
        };
      } catch (err) {
        console.error(`mobile: starting session for ${serial} failed`, err);
        if (!mountedRef.current || attempt !== attemptRef.current) return;
        capture.endSession();
        setStatus("idle");
        setSessionId(null);
        setSessionError(errorMessage(err));
      }
    },
    [
      status,
      teardown,
      drawFrame,
      handleServerText,
      releaseAllPointers,
      capture.beginSession,
      capture.endSession,
    ],
  );

  // Unmount cleanup: release active pointers, close decoder + socket. No DELETE
  // (server sees the socket close); explicit Disconnect sends DELETE.
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      attemptRef.current++;
      capture.endSession();
      pointers.releaseAll();
      decoderRef.current?.close();
      decoderRef.current = null;
      const ws = wsRef.current;
      wsRef.current = null;
      if (ws) {
        ws.onopen = null;
        ws.onmessage = null;
        ws.onerror = null;
        ws.onclose = null;
        try {
          ws.close();
        } catch (err) {
          console.error("mobile: closing socket during unmount failed", err);
        }
      }
      sessionIdRef.current = null;
    };
  }, [pointers]);

  const screenForEvent = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const meta = videoMetaRef.current;
    const canvas = canvasRef.current;
    if (!meta || !canvas) {
      return { point: null, screen: { width: 0, height: 0 } };
    }
    const rect = canvas.getBoundingClientRect();
    const point = mapClientToFrame(e.clientX, e.clientY, rect, meta.width, meta.height);
    return { point, screen: { width: meta.width, height: meta.height } };
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    e.preventDefault();
    if (!sessionIdRef.current) return;
    if (typeof e.currentTarget.setPointerCapture === "function") {
      try {
        e.currentTarget.setPointerCapture(e.pointerId);
      } catch (err) {
        console.error("mobile: setPointerCapture failed", err);
      }
    }
    const { point, screen } = screenForEvent(e);
    pointers.down(e.pointerId, point, screen);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!pointers.isActive(e.pointerId)) return;
    e.preventDefault();
    const { point, screen } = screenForEvent(e);
    pointers.move(e.pointerId, point, screen);
  };

  const handlePointerUp = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!pointers.isActive(e.pointerId)) return;
    e.preventDefault();
    const { point, screen } = screenForEvent(e);
    pointers.up(e.pointerId, point, screen);
    if (typeof e.currentTarget.hasPointerCapture === "function") {
      try {
        if (e.currentTarget.hasPointerCapture(e.pointerId)) {
          e.currentTarget.releasePointerCapture(e.pointerId);
        }
      } catch (err) {
        console.error("mobile: releasePointerCapture failed", err);
      }
    }
  };

  const handlePointerCancel = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!pointers.isActive(e.pointerId)) return;
    pointers.cancel(e.pointerId);
  };

  // Native non-passive wheel listener: React's synthetic wheel handler is
  // passive at the root, so preventDefault there would warn; keep scroll local.
  useEffect(() => {
    if (!sessionId) return;
    const canvas = canvasRef.current;
    if (!canvas) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      if (e.ctrlKey) {
        // Trackpad pinch (Chrome/Firefox): zoom the view locally, send nothing.
        const next = clampZoom(targetZoomRef.current * Math.exp(-e.deltaY * 0.01));
        if (next !== targetZoomRef.current) {
          applyZoom(next, areaPointer(e.clientX, e.clientY));
        }
        return;
      }
      const meta = videoMetaRef.current;
      if (!meta || !sessionIdRef.current) return;
      sendControlRef.current(buildScrollMessage(e.deltaX, e.deltaY, meta.width, meta.height));
    };
    canvas.addEventListener("wheel", onWheel, { passive: false });

    // Safari/WKWebView pinch. On touch screens two fingers already reach the
    // phone as touch input, so the gesture path is only for non-touch devices.
    const gestureEnabled = navigator.maxTouchPoints === 0;
    let gestureStartZoom = 1;
    const onGestureStart = (e: Event) => {
      e.preventDefault();
      gestureStartZoom = targetZoomRef.current;
    };
    const onGestureChange = (e: Event) => {
      e.preventDefault();
      const next = clampZoom(gestureStartZoom * (e as GestureLikeEvent).scale);
      if (next !== targetZoomRef.current) applyZoom(next, zoomPointer());
    };
    const area = mirrorAreaRef.current;
    const onAreaPointerMove = (e: PointerEvent) => {
      lastPointerRef.current = { clientX: e.clientX, clientY: e.clientY };
    };
    if (gestureEnabled) {
      canvas.addEventListener("gesturestart", onGestureStart);
      canvas.addEventListener("gesturechange", onGestureChange);
      area?.addEventListener("pointermove", onAreaPointerMove);
    }
    return () => {
      canvas.removeEventListener("wheel", onWheel);
      if (gestureEnabled) {
        canvas.removeEventListener("gesturestart", onGestureStart);
        canvas.removeEventListener("gesturechange", onGestureChange);
        area?.removeEventListener("pointermove", onAreaPointerMove);
      }
    };
  }, [sessionId, applyZoom, areaPointer, zoomPointer]);

  const handleKeyPress = (keycode: number) => {
    for (const msg of keyPressMessages(keycode)) sendControl(msg);
  };

  const handleDisconnect = () => {
    void teardown(true);
  };

  const handleFullscreen = () => {
    const el = mirrorAreaRef.current;
    if (!el || typeof el.requestFullscreen !== "function") return;
    el.requestFullscreen().catch((err) => {
      console.error("mobile: fullscreen request failed", err);
    });
  };

  const handleSendText = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!textInput || !controlsEnabled) return;
    for (const chunk of splitTextChunks(textInput)) sendControl(buildTextMessage(chunk));
    setTextInput("");
  };

  if (!support.supported) {
    return (
      <div
        data-testid="mobile-unsupported"
        className="flex-1 min-w-0 overflow-auto p-4"
      >
        <div className="mb-4">
          <h2 className="text-lg font-semibold">Mobile</h2>
          <p className="text-sm text-muted-foreground">Mirror an Android phone over USB.</p>
        </div>
        <div className="max-w-lg rounded-md border border-border p-4 text-sm">
          <p className="font-medium">Screen mirroring unavailable</p>
          <p className="mt-1 text-muted-foreground">{support.message}</p>
        </div>
      </div>
    );
  }

  const inSession = sessionId !== null;
  const busy = status === "starting" || status === "connecting" || status === "streaming";
  const controlsEnabled = status === "streaming";

  return (
    <div
      data-testid="mobile-panel"
      className="flex-1 min-w-0 min-h-0 overflow-y-auto flex flex-col p-4 gap-3"
    >
      <div className="flex items-start justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold flex items-center gap-2">
            <Smartphone className="w-4 h-4" />
            Mobile
          </h2>
          <p className="text-sm text-muted-foreground">
            Mirror an Android phone over USB. No agent tools are attached to this view.
          </p>
        </div>
        {inSession && (
          <div className="flex items-center gap-2 text-xs">
            <span className="rounded bg-muted px-2 py-0.5 font-medium">
              {activeSerial ?? "device"}
            </span>
            <span className="text-muted-foreground" data-testid="mobile-status">
              {status}
            </span>
          </div>
        )}
      </div>

      {!inSession && (
        <div className="flex flex-col gap-2 max-w-2xl">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold">Devices</h3>
            <button
              type="button"
              onClick={() => void loadDevices()}
              disabled={devicesLoading}
              className="inline-flex items-center gap-1.5 rounded-md border border-border px-2.5 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              <RefreshCw className="w-3.5 h-3.5" />
              Refresh
            </button>
          </div>
          {devicesLoading && devices === null && (
            <div className="rounded-md border border-border p-3 text-sm text-muted-foreground">
              Loading devices…
            </div>
          )}
          {devicesError && (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 p-3 text-sm"
            >
              <p className="font-medium text-destructive">Could not list devices</p>
              <p className="mt-1 text-muted-foreground">{devicesError}</p>
              <p className="mt-1 text-xs text-muted-foreground">
                Ensure adb is installed and on PATH, and the phone is connected with USB debugging enabled.
              </p>
            </div>
          )}
          {devices !== null && devices.length === 0 && (
            <div
              data-testid="mobile-no-devices"
              className="rounded-md border border-border p-3 text-sm text-muted-foreground"
            >
              No devices found. Connect an Android phone over USB with USB debugging enabled.
            </div>
          )}
          {devices !== null && devices.length > 0 && (
            <ul className="flex flex-col gap-1.5">
              {devices.map((device) => {
                const ready = device.state === "device";
                return (
                  <li
                    key={device.serial}
                    className="flex items-center justify-between gap-2 rounded-md border border-border p-2.5 text-sm"
                  >
                    <div className="min-w-0">
                      <div className="font-medium truncate">
                        {device.model ?? device.serial}
                      </div>
                      <div className="text-xs text-muted-foreground truncate">
                        {device.serial}
                        {device.product ? ` · ${device.product}` : ""}
                        {device.usb ? " · USB" : ""}
                        {` · ${device.state}`}
                      </div>
                      {device.state === "unauthorized" && (
                        <div className="text-xs text-amber-600 dark:text-amber-400 mt-1">
                          Authorize USB debugging on the phone and accept the RSA prompt.
                        </div>
                      )}
                      {device.state === "offline" && (
                        <div className="text-xs text-muted-foreground mt-1">
                          Reconnect the USB cable or re-enable USB debugging.
                        </div>
                      )}
                    </div>
                    <button
                      type="button"
                      disabled={!ready || busy}
                      onClick={() => void startSession(device.serial)}
                      className="shrink-0 rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"
                    >
                      Start
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
          <p className="text-xs text-muted-foreground">
            If taps do not register, enable “USB debugging (Security settings)” on Xiaomi/MIUI
            devices so input injection is allowed.
          </p>
          {sessionError && (
            <div role="alert" className="rounded-md border border-destructive/40 p-3 text-sm">
              <p className="font-medium text-destructive">Session error</p>
              <p className="mt-1 text-muted-foreground">{sessionError}</p>
            </div>
          )}
        </div>
      )}

      {inSession && (
        <div className="flex flex-col shrink-0 grow gap-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              aria-label="Back"
              disabled={!controlsEnabled}
              onClick={() => handleKeyPress(ANDROID_KEYCODE.BACK)}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
              Back
            </button>
            <button
              type="button"
              aria-label="Home"
              disabled={!controlsEnabled}
              onClick={() => handleKeyPress(ANDROID_KEYCODE.HOME)}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              <HomeIcon className="w-3.5 h-3.5" />
              Home
            </button>
            <button
              type="button"
              aria-label="Recents"
              disabled={!controlsEnabled}
              onClick={() => handleKeyPress(ANDROID_KEYCODE.APP_SWITCH)}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              <Layers className="w-3.5 h-3.5" />
              Recents
            </button>
            <button
              type="button"
              aria-label="Rotate"
              disabled={!controlsEnabled}
              onClick={() => sendControl(buildRotateMessage())}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              <RotateCw className="w-3.5 h-3.5" />
              Rotate
            </button>
            <button
              type="button"
              aria-label="Fullscreen"
              onClick={handleFullscreen}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted"
            >
              <Maximize2 className="w-3.5 h-3.5" />
              Fullscreen
            </button>
            {zoom !== 1 && (
              <button
                type="button"
                aria-label="Reset zoom"
                title="Reset zoom to 100%"
                onClick={resetZoom}
                className="inline-flex items-center rounded-md border border-border px-2 py-1 text-xs tabular-nums hover:bg-muted"
              >
                {Math.round(zoom * 100)}%
              </button>
            )}
            <button
              type="button"
              aria-label="Snapshot"
              title="Save a PNG of the phone screen"
              disabled={!controlsEnabled || !hasFrame}
              onClick={() => void capture.takeSnapshot()}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              <Camera className="w-3.5 h-3.5" />
              Snapshot
            </button>
            {capture.recording ? (
              <>
                <button
                  type="button"
                  aria-label="Stop recording"
                  onClick={capture.stopRecording}
                  className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted"
                >
                  <Square className="w-3.5 h-3.5" />
                  Stop
                </button>
                <span
                  data-testid="mobile-recording-elapsed"
                  className="text-xs tabular-nums text-destructive"
                >
                  {formatElapsed(capture.elapsedMs)}
                </span>
              </>
            ) : (
              <button
                type="button"
                aria-label="Start recording"
                title="Record the phone screen and its sound"
                disabled={!controlsEnabled || !hasFrame || capture.starting}
                onClick={() => void capture.startRecording()}
                className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
              >
                <Circle className="w-3.5 h-3.5" />
                Record
              </button>
            )}
            <label className="inline-flex items-center gap-1 text-xs">
              <input
                type="checkbox"
                checked={capture.includeMic}
                disabled={capture.recording || capture.starting}
                onChange={(e) => capture.setIncludeMic(e.target.checked)}
              />
              Include my mic
            </label>
            <button
              type="button"
              aria-label="Disconnect"
              onClick={handleDisconnect}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted ml-auto"
            >
              <X className="w-3.5 h-3.5" />
              Disconnect
            </button>
          </div>

          <div
            ref={mirrorAreaRef}
            className="mobile-mirror-scroll relative flex-1 min-h-[640px] rounded-md border border-border bg-black overflow-auto"
          >
            {/* Absolute: the canvas never contributes to the layout size. Its
                backing store is set from its own clientWidth/Height in drawFrame,
                so an in-flow canvas could grow the panel in a feedback loop. */}
            <canvas
              ref={canvasRef}
              data-testid="mobile-canvas"
              onPointerDown={handlePointerDown}
              onPointerMove={handlePointerMove}
              onPointerUp={handlePointerUp}
              onPointerCancel={handlePointerCancel}
              onLostPointerCapture={handlePointerCancel}
              style={{
                touchAction: "none",
                width: `${zoom * 100}%`,
                height: `${zoom * 100}%`,
              }}
              className="absolute left-0 top-0 block cursor-crosshair"
            />
            {!hasFrame && (
              <div
                data-testid="mobile-placeholder"
                className="pointer-events-none absolute inset-0 flex items-center justify-center p-4 text-center text-xs text-muted-foreground"
              >
                {status === "starting" || status === "connecting"
                  ? "Connecting to the phone…"
                  : status === "disconnected"
                    ? "Disconnected."
                    : "Waiting for video…"}
              </div>
            )}
          </div>

          {videoMeta && (
            <div className="text-xs text-muted-foreground" data-testid="mobile-meta">
              {videoMeta.width}×{videoMeta.height} · {videoMeta.codec}
            </div>
          )}
          {serverNotice && (
            <div className="text-xs text-muted-foreground" role="status">
              {serverNotice}
            </div>
          )}
          {sessionError && (
            <div role="alert" className="rounded-md border border-destructive/40 p-2 text-xs">
              <span className="font-medium text-destructive">Error:</span> {sessionError}
            </div>
          )}

          <form onSubmit={handleSendText} className="flex items-center gap-1.5">
            <input
              aria-label="Text to send to phone"
              type="text"
              value={textInput}
              onChange={(e) => setTextInput(e.target.value)}
              placeholder="Type text to send to the phone (e.g. login field)"
              className="flex-1 min-w-0 rounded-md border border-border bg-background px-2 py-1 text-sm"
            />
            <button
              type="submit"
              disabled={!controlsEnabled || !textInput}
              className="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              <Send className="w-3.5 h-3.5" />
              Send text
            </button>
          </form>
          <p className="text-xs text-muted-foreground">
            If taps do not register, enable “USB debugging (Security settings)” on Xiaomi/MIUI
            devices.
          </p>
        </div>
      )}

      {/* Outside both branches: a failed save after Disconnect must stay visible. */}
      {capture.error && (
        <div
          role="alert"
          className="flex items-start justify-between gap-2 rounded-md border border-destructive/40 p-2 text-xs"
        >
          <span>{capture.error}</span>
          <button
            type="button"
            onClick={capture.dismissError}
            className="shrink-0 rounded-md border border-border px-2 py-0.5 hover:bg-muted"
          >
            Dismiss
          </button>
        </div>
      )}
      {capture.notice && (
        <div role="status" className="text-xs text-muted-foreground">
          {capture.notice}
        </div>
      )}
    </div>
  );
}
