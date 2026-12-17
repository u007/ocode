import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

/**
 * Fit/zoom state for a single media element (image or video) inside a scroll
 * container.
 *
 * Fit (the default) is responsive: the caller renders the element with
 * `max-w-full max-h-full` and no explicit size, so it tracks the pane.
 * Zoom freezes an explicit pixel size derived from the element's CURRENT
 * displayed rect times a factor relative to fit (1 = fit; 2.5 = 250% of
 * fit), so the container's native scrollbars pan it. Returning to fit
 * drops the explicit size entirely.
 *
 * Zoom entry points: toolbar buttons (factor step, viewport centre kept),
 * ctrl/⌘+wheel at the cursor (trackpad pinch arrives as ctrl+wheel),
 * double-click / actual-size toggle, and mouse drag-to-pan while zoomed.
 */
export const FIT_ZOOM_STEP = 1.25;
const MIN_FACTOR = 0.25;
/** Floor for the zoom cap: 16× fit. The effective cap also covers the
 *  actual-pixel factor (natural ÷ fit width) when that is larger, so a very
 *  large image shrunk into a small pane can still reach 100% natural. */
const MAX_FACTOR = 16;
/** Wheel sensitivity, matching PdfViewer's WHEEL_ZOOM_DIVISOR. */
const WHEEL_ZOOM_DIVISOR = 450;

export interface FitZoomSize {
  w: number;
  h: number;
  /** Multiplier relative to the fit size at the moment zoom was entered. */
  factor: number;
}

interface AnchorRemap {
  /** Point under the cursor, as a fraction (0–1) across the media rect. */
  fx: number;
  fy: number;
  /** Cursor offset inside the scroll container's viewport, px. */
  cx: number;
  cy: number;
}

export function useFitZoom({ enabled, resetKey }: { enabled: boolean; resetKey: string }) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const mediaRef = useRef<HTMLElement | null>(null);
  const [natural, setNatural] = useState<{ w: number; h: number } | null>(null);
  const [size, setSize] = useState<FitZoomSize | null>(null);
  const [grabbing, setGrabbing] = useState(false);
  const pendingRemapRef = useRef<AnchorRemap | null>(null);
  /** Factor captured at gesturestart. A ref, not an effect-local: this
   *  effect re-runs on every size change mid-gesture, and a local would
   *  reset the base so each change re-multiplies the cumulative scale. */
  const gestureBaseRef = useRef<number | null>(null);
  const dragRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    scrollLeft: number;
    scrollTop: number;
  } | null>(null);

  // A new file starts fitted at its natural size, never at the last file's zoom.
  useEffect(() => {
    setNatural(null);
    setSize(null);
    pendingRemapRef.current = null;
    dragRef.current = null;
    gestureBaseRef.current = null;
    setGrabbing(false);
  }, [resetKey]);

  const reportNatural = useCallback((w: number, h: number) => {
    if (w > 0 && h > 0) setNatural({ w, h });
  }, []);

  // Ref mirrors for the event handlers: wheel/gesture listeners attach once
  // (not per size change), so they must read current factor/natural from
  // refs — the PdfViewer zoomRef pattern. Synced in render like PdfViewer's.
  const sizeRef = useRef<FitZoomSize | null>(null);
  const naturalRef = useRef<{ w: number; h: number } | null>(null);
  sizeRef.current = size;
  naturalRef.current = natural;

  const remapScroll = useCallback(() => {
    const remap = pendingRemapRef.current;
    const box = containerRef.current;
    const media = mediaRef.current;
    if (!remap || !box || !media) return;
    pendingRemapRef.current = null;
    const boxRect = box.getBoundingClientRect();
    const rect = media.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    // Move scroll so the anchored fraction of the (resized) media sits back
    // under the cursor. Rect-based, so container padding and centring
    // margins need no special cases.
    box.scrollLeft += boxRect.left + remap.cx - remap.fx * rect.width - rect.left;
    box.scrollTop += boxRect.top + remap.cy - remap.fy * rect.height - rect.top;
  }, []);

  const applyFactor = useCallback(
    (factor: number, anchorClient?: { x: number; y: number }) => {
      const box = containerRef.current;
      const media = mediaRef.current;
      if (!box || !media) return;
      const rect = media.getBoundingClientRect();
      if (!rect.width || !rect.height) return;
      const currentSize = sizeRef.current;
      const current = currentSize?.factor ?? 1;
      // Cap at actual pixels when that needs more than the floor: fit width
      // is the current rect divided by the current factor.
      const naturalNow = naturalRef.current;
      const maxFactor = naturalNow
        ? Math.max(MAX_FACTOR, naturalNow.w / (rect.width / current))
        : MAX_FACTOR;
      const next = Math.min(maxFactor, Math.max(MIN_FACTOR, factor));
      if (next === current && currentSize) return;
      const boxRect = box.getBoundingClientRect();
      const ax = anchorClient ? anchorClient.x : boxRect.left + boxRect.width / 2;
      const ay = anchorClient ? anchorClient.y : boxRect.top + boxRect.height / 2;
      pendingRemapRef.current = {
        fx: Math.min(1, Math.max(0, (ax - rect.left) / rect.width)),
        fy: Math.min(1, Math.max(0, (ay - rect.top) / rect.height)),
        cx: ax - boxRect.left,
        cy: ay - boxRect.top,
      };
      const scale = next / current;
      setSize({ w: rect.width * scale, h: rect.height * scale, factor: next });
    },
    [],
  );

  // Re-map scroll after the new size commits. A layout effect (not rAF) so
  // the correction runs before paint with the resized rect in hand — the
  // PdfViewer pending-remap pattern.
  useLayoutEffect(() => {
    if (size) remapScroll();
  }, [remapScroll, size]);

  const zoomBy = useCallback(
    (step: number, anchorClient?: { x: number; y: number }) => {
      applyFactor((sizeRef.current?.factor ?? 1) * step, anchorClient);
    },
    [applyFactor],
  );

  const fit = useCallback(() => {
    pendingRemapRef.current = null;
    dragRef.current = null;
    setGrabbing(false);
    setSize(null);
  }, []);

  /** Fit ⇄ actual (natural) pixels. Actual is relative to the fit rect, so a
   *  large image shrunk into a small pane zooms by far more than 2×. */
  const toggleActual = useCallback(
    (anchorClient?: { x: number; y: number }) => {
      if (sizeRef.current) {
        fit();
        return;
      }
      const media = mediaRef.current;
      const naturalNow = naturalRef.current;
      if (!media || !naturalNow) return;
      const rect = media.getBoundingClientRect();
      if (!rect.width) return;
      applyFactor(naturalNow.w / rect.width, anchorClient);
    },
    [applyFactor, fit],
  );

  // ctrl/⌘+wheel zooms at the cursor (Chrome sends trackpad pinch this way).
  // Non-passive so preventDefault stops the browser page zoom — the
  // PdfViewer pattern. WebKit (Safari, the WKWebView desktop shell) instead
  // sends gesturestart/gesturechange for a trackpad pinch, handled below
  // with the same factors anchored at the viewport centre.
  useEffect(() => {
    if (!enabled) return;
    const el = containerRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      const dy = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY;
      const factor = Math.exp(-dy / WHEEL_ZOOM_DIVISOR);
      if (Math.abs(factor - 1) < 0.004) return;
      zoomBy(factor, { x: e.clientX, y: e.clientY });
    };
    // GestureEvent.scale is cumulative from gesturestart, so capture the
    // factor at gesture start and apply base × scale on each change. The
    // base lives in a ref: this effect does not re-run mid-gesture (stable
    // deps), and a local would reset whenever it did.
    const onGestureStart = (e: Event) => {
      e.preventDefault();
      gestureBaseRef.current = sizeRef.current?.factor ?? 1;
    };
    const onGestureChange = (e: Event) => {
      e.preventDefault();
      if (gestureBaseRef.current === null) gestureBaseRef.current = sizeRef.current?.factor ?? 1;
      const scale = (e as Event & { scale?: number }).scale;
      if (scale !== undefined && scale > 0) applyFactor(gestureBaseRef.current * scale);
    };
    const onGestureEnd = () => {
      gestureBaseRef.current = null;
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("gesturestart", onGestureStart, { passive: false });
    el.addEventListener("gesturechange", onGestureChange, { passive: false });
    el.addEventListener("gestureend", onGestureEnd);
    return () => {
      el.removeEventListener("wheel", onWheel);
      el.removeEventListener("gesturestart", onGestureStart);
      el.removeEventListener("gesturechange", onGestureChange);
      el.removeEventListener("gestureend", onGestureEnd);
    };
  }, [applyFactor, enabled, zoomBy]);

  // Mouse drag pans a zoomed image: the handlers attach to the MEDIA
  // element (not the container, whose scrollbar drags must stay native),
  // capturing the pointer there while scroll moves 1:1 under it. Touch
  // keeps native scroll instead (the browser owns touch panning over an
  // overflow container). Video does not attach these — they would fight
  // the native controls; its panning is the container's own scroll.
  const onPointerDown = useCallback(
    (e: React.PointerEvent) => {
      if (!sizeRef.current || e.button !== 0 || e.pointerType !== "mouse") return;
      const box = containerRef.current;
      if (!box) return;
      dragRef.current = {
        pointerId: e.pointerId,
        startX: e.clientX,
        startY: e.clientY,
        scrollLeft: box.scrollLeft,
        scrollTop: box.scrollTop,
      };
      e.currentTarget.setPointerCapture?.(e.pointerId);
      setGrabbing(true);
    },
    [],
  );

  const onPointerMove = useCallback((e: React.PointerEvent) => {
    const drag = dragRef.current;
    const box = containerRef.current;
    if (!drag || !box || e.pointerId !== drag.pointerId) return;
    box.scrollLeft = drag.scrollLeft - (e.clientX - drag.startX);
    box.scrollTop = drag.scrollTop - (e.clientY - drag.startY);
  }, []);

  const endDrag = useCallback((e: React.PointerEvent) => {
    if (dragRef.current && e.pointerId === dragRef.current.pointerId) {
      dragRef.current = null;
      setGrabbing(false);
    }
  }, []);

  return {
    containerRef,
    mediaRef,
    natural,
    reportNatural,
    /** Explicit px size when zoomed; null = fit. */
    size,
    factor: size?.factor ?? 1,
    /** Displayed size as a percentage of natural size; null when fitted or
     *  the natural size is unknown (e.g. an SVG with no intrinsic size). */
    percentOfNatural: size && natural ? Math.round((size.w / natural.w) * 100) : null,
    isFit: size === null,
    grabbing,
    zoomBy,
    fit,
    toggleActual,
    onPointerDown,
    onPointerMove,
    onPointerUp: endDrag,
    onPointerCancel: endDrag,
  };
}
