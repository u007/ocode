import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { TriangleAlert } from "lucide-react";
import * as pdfjsLib from "pdfjs-dist";
import workerSrc from "pdfjs-dist/build/pdf.worker.min.mjs?url";
import { api } from "../../api/client";
import { ensureReadableStreamAsyncIterator } from "../../lib/readableStreamAsyncIterator";
import { saveBlobAsFile } from "@/lib/saveBlob";
import { SelectionToolbar, usePreviewSelection } from "./SelectionToolbar";
import { FindBar } from "./FindBar";
import { isEditableTarget } from "./findDom";
import { usePdfFind } from "./usePdfFind";
import { runFindCommand, useFindStateReport } from "./viewerControlDom";
import { loadPreviewViewState, savePreviewViewState, previewViewKey, type PdfFitMode } from "../../lib/previewViewState";
import { useViewerController, useViewerReport } from "../../lib/viewerContext";
import { throttleTrailing } from "../../lib/viewerDom";
import { isDesktopShell } from "../../lib/desktopShell";
import { documentShell, printDocument } from "./printDocument";
import { addHighlights, sha256Hex, type PdfRect } from "./pdfAnnotate";

// WebKit has no ReadableStream async iteration, which pdf.js's getTextContent()
// needs (`for await … of streamTextContent()`). Install it before the first
// document loads; no-op on Chrome/Firefox. See the shim for the full story.
ensureReadableStreamAsyncIterator();

// pdf.js runs page raster + text extraction in a worker; the bundled worker
// URL keeps preview offline-capable (no CDN, same as monaco-setup).
if (typeof window !== "undefined" && pdfjsLib.GlobalWorkerOptions.workerSrc !== workerSrc) {
  pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc;
}

const PAGE_SCALE = 1.5;
/** Vertical gap between stacked pages. Must match the flex `gap` below. */
const PAGE_GAP = 16;
/** The scroll container's `p-2` padding, in px. */
const CONTAINER_PAD = 8;
/** Pages on each side of the visible one that are kept rasterized. */
const RENDER_AHEAD = 2;
/** Pages beyond this distance from the visible one are unrendered (canvas
 *  backing stores are ~4 MB/page at dpr 2, so an unbounded set is a leak). */
const KEEP_ALIVE = 6;
/** Bound on the background pass that measures every page. Past this the
 *  remaining pages get page 1's geometry until they are rendered. */
const MAX_MEASURE = 200;
const DEFAULT_DIM = { w: 612 * PAGE_SCALE, h: 792 * PAGE_SCALE };
/** Zoom bounds, as multipliers of the default view (25% – 400%). */
const MIN_ZOOM = 0.25;
const MAX_ZOOM = 4;
/** Multiplicative step for keyboard/button zoom. */
const ZOOM_STEP = 1.25;
/** Wheel zoom sensitivity: ratio = exp(-deltaY / WHEEL_ZOOM_DIVISOR). */
const WHEEL_ZOOM_DIVISOR = 450;
/** Print: a blob frame that has not loaded by this long has genuinely failed. */
const PDF_PRINT_LOAD_TIMEOUT_MS = 30_000;
/** Print: pause after onload so the browser's PDF viewer paints before print(). */
const PDF_PRINT_SETTLE_MS = 500;
/** Print: safety teardown if afterprint never fires; the dialog can stay open for minutes. */
const PDF_PRINT_CLEANUP_MS = 600_000;
/** Desktop print: JPEG quality of each rasterized page. */
const PDF_PRINT_JPEG_QUALITY = 0.85;
/** Desktop print: render scale of each page (2 = 144 dpi). */
const PDF_PRINT_SCALE = 2;
/** Desktop print: most pages rasterized for one print. Every page is held as a
 *  JPEG data URL until the document is built, so this bounds that array. The
 *  8 MiB bridge cap (MAX_PRINT_DOCUMENT_BYTES) is the real output ceiling and
 *  is checked later, after every page is rendered. */
const PDF_PRINT_DESKTOP_MAX_PAGES = 50;
/** Desktop print: how long the failed indicator stays on the Print button. */
const PDF_PRINT_FAILED_RESET_MS = 2500;
/** Highlight: how long the "Select text on a page first" hint stays beside the button. */
const PDF_HIGHLIGHT_HINT_MS = 2500;
/** Desktop print: one page per sheet, no margins, no break after the last page. */
const PDF_PRINT_CSS =
  "@page { margin: 0 } html, body { margin: 0; background: #fff } main img { display: block; width: 100%; page-break-after: always } main img:last-child { page-break-after: auto }";

type PageDim = { w: number; h: number };
/** How to re-map the scroll position after a zoom layout change. */
type ZoomRemap = {
  ratio: number;
  /** Content-space point that must stay put (scroll + cursor offset). */
  anchorX: number;
  anchorY: number;
  /** Same point's offset inside the viewport. */
  cursorX: number;
  cursorY: number;
};

async function measurePage(doc: pdfjsLib.PDFDocumentProxy, n: number, rotation: number): Promise<PageDim | null> {
  try {
    const pg = await doc.getPage(n);
    const viewport = pg.getViewport({ scale: PAGE_SCALE, rotation: (((pg.rotate as number) || 0) + rotation) % 360 });
    return { w: viewport.width, h: viewport.height };
  } catch {
    return null; // destroyed document / bad page — keep the placeholder size
  }
}

function isCancelledRender(e: unknown): boolean {
  // pdf.js rejects an in-flight render with RenderingCancelledException when
  // the page is unrendered or the document is torn down. That is expected.
  return !!e && typeof e === "object" && (e as { name?: string }).name === "RenderingCancelledException";
}

/** Shared 2D context for text metrics (null where canvas is unavailable). */
let metricsCtx: CanvasRenderingContext2D | null | undefined;
function getMetricsCtx(): CanvasRenderingContext2D | null {
  if (metricsCtx === undefined) metricsCtx = canBlit() ? document.createElement("canvas").getContext("2d") : null;
  return metricsCtx;
}

/** Ascent as a fraction of the font's line box, as pdf.js's TextLayer
 *  computes it: measured from the browser font when metrics are available,
 *  else the PDF font's own ascent/descent, else pdf.js's 0.8. Cached per
 *  family + PDF metrics: several embedded fonts map to one DOM family and the
 *  metric fallback differs between them. */
const ascentCache = new Map<string, number>();
function textAscentRatio(fontFamily: string, style: { ascent?: number; descent?: number }): number {
  const key = `${fontFamily}|${style.ascent ?? ""}|${style.descent ?? ""}`;
  const cached = ascentCache.get(key);
  if (cached !== undefined) return cached;
  let ratio = 0.8;
  const ctx = getMetricsCtx();
  const m = ctx ? (ctx.font = `30px ${fontFamily}`, ctx.measureText("")) : null;
  if (m && m.fontBoundingBoxAscent) {
    ratio = m.fontBoundingBoxAscent / (m.fontBoundingBoxAscent + Math.abs(m.fontBoundingBoxDescent));
  } else if (style.ascent) {
    ratio = style.ascent;
  } else if (style.descent) {
    ratio = 1 + style.descent;
  }
  ascentCache.set(key, ratio);
  return ratio;
}

/** Width of `str` as the DOM will lay it out; 0 where canvas is unavailable. */
function measureTextWidth(str: string, fontSize: number, fontFamily: string): number {
  const ctx = getMetricsCtx();
  if (!ctx) return 0;
  ctx.font = `${fontSize}px ${fontFamily}`;
  return ctx.measureText(str).width;
}

/** One-time probe: can this environment give us a 2D context for blitting?
 *  jsdom (and other no-canvas environments) answer false, so the viewer skips
 *  the copy and just sizes the backing store — enough for tests. */
let blitSupport: boolean | null = null;
function canBlit(): boolean {
  if (blitSupport === null) {
    try {
      // jsdom has no canvas implementation (getContext returns null and logs a
      // "Not implemented" error) — skip the copy there; sizing the backing
      // store is all the tests need.
      blitSupport = typeof navigator !== "undefined" && /jsdom/i.test(navigator.userAgent)
        ? false
        : !!document.createElement("canvas").getContext("2d");
    } catch {
      blitSupport = false;
    }
  }
  return blitSupport;
}

/**
 * Continuous multi-page PDF viewer (pdf.js, Mozilla — stable/maintained).
 * Every page is stacked in one scroll container, each rasterized to a canvas
 * with an overlaid selectable text layer, so scrolling reads like a native
 * reader. Pages are drawn lazily for a window around the visible page and
 * released once far out of view; the page currently in view drives the
 * Ask-LLM citation label ("p.3") and the `onPageChange` callback.
 *
 * Zoom: pages are laid out from zoom-invariant base geometry (`dims` at the
 * default view) times a `zoom` multiplier, so zooming re-renders only the
 * visible window and re-maps the scroll position around an anchor — the
 * mouse cursor for ctrl/⌘+wheel and space+wheel, the current reading
 * position for keyboard/button zoom. Held Space turns the wheel into
 * zoom-at-cursor and left-drag into panning. `usePdfFind` adds full-document
 * search with highlights.
 */
export default function PdfViewer({
  path,
  projectRoot,
  projectHost,
  page,
  onPageChange,
  active = true,
  allowHighlight = false,
}: {
  path: string;
  projectRoot?: string;
  projectHost?: string;
  page: number;
  onPageChange: (page: number) => void;
  /** False while the owning tab/pane is hidden. Hidden viewers must not answer
   *  global find shortcuts (every visited pane stays mounted across tabs and
   *  projects) and release their rasterized window so a backgrounded PDF does
   *  not pin tens of MB of canvas backing stores indefinitely. */
  active?: boolean;
  /** Show the "Highlight selection" toolbar button, which rewrites the file on
   *  disk. Only the Files tab opts in; sidebar and Preview-tab hosts stay
   *  read-only. */
  allowHighlight?: boolean;
}) {
  const [total, setTotal] = useState(0);
  /** Per-page geometry in CSS px at the default view (PAGE_SCALE, zoom 1).
   *  Zoom-invariant: the displayed size is base × zoom, so zooming never
   *  needs re-measuring — pdf.js viewports are linear in scale. */
  const [dims, setDims] = useState<PageDim[]>([]);
  /** User zoom multiplier: 1 = 100% (the default view). */
  const [zoom, setZoom] = useState(1);
  /** Active fit mode ("width" is the first-open default): the zoom tracks
   *  the pane size until a manual zoom clears it. Null = manual zoom. */
  const [fitMode, setFitMode] = useState<PdfFitMode | null>(null);
  const fitModeRef = useRef<PdfFitMode | null>(null);
  /** Whether the initial fit zoom has been applied for this document. The
   *  first-placement effect sets the zoom, then re-runs (zoom dep) to place
   *  the scroll with the fitted geometry committed. */
  const fitAppliedRef = useRef(false);
  /** User rotation offset in degrees (0/90/180/270), added to each page's
   *  inherent /Rotate. */
  const [, setRotation] = useState(0);  // rotation lives in rotationRef; state only forces a re-render
  const [visiblePage, setVisiblePage] = useState(1);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  /** Bumped whenever a page's text spans are (re)built or cleared; drives the
   *  find-highlight overlay re-measure. */
  const [renderTick, setRenderTick] = useState(0);
  /** Bumped when a new document lands; resets the find bar state. */
  const [docVersion, setDocVersion] = useState(0);
  const [spaceHeld, setSpaceHeld] = useState(false);
  const [dragging, setDragging] = useState(false);
  /** Desktop print: "busy" while pages are rasterized, "failed" briefly after a
   *  failure. A print failure never touches `error`, so the viewer stays loaded. */
  const [printState, setPrintState] = useState<"idle" | "busy" | "failed">("idle");
  const [printFailure, setPrintFailure] = useState("");
  const printResetTimer = useRef<number | undefined>(undefined);
  /** Highlight of the selected text: `busy` while the file is rewritten. A
   *  note (hint or failure) shows beside the button; it never touches `error`,
   *  so the viewer stays loaded. */
  const [highlightBusy, setHighlightBusy] = useState(false);
  const [highlightNote, setHighlightNote] = useState<{ tone: "hint" | "error"; text: string } | null>(null);
  const highlightNoteTimer = useRef<number | undefined>(undefined);
  /** Bumped after a highlight is saved: the load effect re-fetches the file. */
  const [reloadTick, setReloadTick] = useState(0);

  const docRef = useRef<pdfjsLib.PDFDocumentProxy | null>(null);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const canvasRefs = useRef(new Map<number, HTMLCanvasElement>());
  const textRefs = useRef(new Map<number, HTMLDivElement>());
  // Stable per-page ref callbacks: an inline `(el) => …` would be a fresh
  // function on every render, and React detaches/reattaches refs whose identity
  // changed — which would blank the ref maps mid-render whenever the host
  // re-renders this viewer (it does, on every reported page change).
  const canvasRefCbs = useRef(new Map<number, (el: HTMLCanvasElement | null) => void>());
  const textRefCbs = useRef(new Map<number, (el: HTMLDivElement | null) => void>());
  const renderedRef = useRef(new Set<number>());
  const renderTasksRef = useRef(new Map<number, pdfjsLib.RenderTask>());
  const totalRef = useRef(0);
  const dimsRef = useRef<PageDim[]>([]);
  const visibleRef = useRef(1);
  const pagePropRef = useRef(page);
  // Set once the first page placement has happened for the current document;
  // before that the viewer must not treat the `page` prop as a scroll request.
  const placedRef = useRef(false);
  /** Generation of the render pipeline. Bumped on zoom/rotate/reload so a
   *  render that started under an older generation never mutates shared state
   *  (it was cancelled; a newer render owns the page). */
  const renderGenRef = useRef(0);
  const zoomRef = useRef(1);
  const rotationRef = useRef(0);
  /** Rotation to keep across the reload that follows a highlight save; null
   *  for an ordinary load, which starts unrotated. */
  const keepRotationRef = useRef<number | null>(null);
  /** Zoom scroll remap, consumed in a layout effect once the new geometry
   *  has been committed (before paint, so there is no flicker). */
  const pendingRemapRef = useRef<ZoomRemap | null>(null);
  const spaceRef = useRef(false);
  const dragRef = useRef<{ x: number; y: number; sl: number; st: number } | null>(null);
  /** Snapshot of the loaded PDF's bytes as a Blob. pdf.js may transfer the
   *  ArrayBuffer handed to getDocument (detaching it), so print/download work
   *  from an independent copy taken at load. The object URL is minted per
   *  action and revoked immediately after use. */
  const blobRef = useRef<Blob | null>(null);

  const find = usePdfFind({ docRef, textRefs, canvasRefs, renderTick, docVersion });
  const findInputRef = useRef<HTMLInputElement | null>(null);

  const report = useViewerReport(path);
  const { ref: selContainerRef, sel, clear } = usePreviewSelection<HTMLDivElement>(() => `p.${visibleRef.current}`, (text) => report({ selection: text }));
  // Where the reader is, and the visible page's text layer. Re-reported when
  // the page or count changes and when a text layer is (re)built or dropped
  // (`renderTick`); an unbuilt layer reports no text.
  const reportView = useMemo(
    () =>
      throttleTrailing(() => {
        const text = textRefs.current.get(visibleRef.current)?.textContent ?? "";
        report({ location: { page: visibleRef.current, pageCount: totalRef.current }, visibleText: text });
      }, 250),
    [report],
  );
  useEffect(() => () => reportView.cancel(), [reportView]);
  useEffect(() => {
    if (total) reportView();
  }, [reportView, total, visiblePage, renderTick]);

  /** Storage key for this file's viewer state (page/zoom/scroll). A host- or
   *  root-qualified key keeps a remote project's file distinct from a local
   *  one with the same path. Restoring the reading position matters most in the
   *  sidebar, whose host remounts the whole panel (and this viewer) on every
   *  project/session switch. */
  const viewKeyRef = useRef("");
  viewKeyRef.current = previewViewKey(path, projectRoot, projectHost);
  /** Armed once the first placement + restore pass has run for the current
   *  document, so the initial state (pre-restore) never overwrites the stored
   *  position. */
  const restoreDoneRef = useRef(false);
  const saveTimerRef = useRef<number | null>(null);
  /** Last observed scroll offset. Kept in a ref because the scroll container's
   *  ref is detached before passive-effect cleanup on unmount, so the final
   *  flush could not read it otherwise. */
  const lastScrollTopRef = useRef(0);

  totalRef.current = total;
  dimsRef.current = dims;
  visibleRef.current = visiblePage;
  pagePropRef.current = page;
  zoomRef.current = zoom;

  // The scroll container is both the selection anchor and our geometry source.
  const attachScroll = useCallback(
    (el: HTMLDivElement | null) => {
      scrollRef.current = el;
      selContainerRef.current = el;
    },
    [selContainerRef],
  );

  /** Stable ref callback per page so re-renders don't detach live canvases. */
  const canvasRefFor = useCallback((n: number) => {
    let cb = canvasRefCbs.current.get(n);
    if (!cb) {
      cb = (el: HTMLCanvasElement | null) => {
        if (el) canvasRefs.current.set(n, el);
        else canvasRefs.current.delete(n);
      };
      canvasRefCbs.current.set(n, cb);
    }
    return cb;
  }, []);

  /** Stable ref callback per page for the selectable text layer. */
  const textRefFor = useCallback((n: number) => {
    let cb = textRefCbs.current.get(n);
    if (!cb) {
      cb = (el: HTMLDivElement | null) => {
        if (el) textRefs.current.set(n, el);
        else textRefs.current.delete(n);
      };
      textRefCbs.current.set(n, cb);
    }
    return cb;
  }, []);

  /** Top of each page in stack coordinates (page 1 starts at 0). */
  const offsets = useMemo(() => {
    const out: number[] = new Array(dims.length);
    let y = 0;
    for (let i = 0; i < dims.length; i++) {
      out[i] = y;
      y += dims[i].h * zoom + PAGE_GAP;
    }
    return out;
  }, [dims, zoom]);
  const offsetsRef = useRef(offsets);
  offsetsRef.current = offsets;

  const clampPage = useCallback((n: number) => {
    const max = totalRef.current || 1;
    return Math.min(Math.max(1, Math.floor(n) || 1), max);
  }, []);

  /** Persist the reading position (page + zoomed scroll offset). Debounced:
   *  scroll fires at frame rate. No-op until the first-placement restore pass
   *  has run, so pre-restore state never overwrites the stored position. */
  const schedulePersist = useCallback(() => {
    if (!restoreDoneRef.current) return;
    // Capture the file identity NOW. The setTimeout resolves ~250ms later; if
    // the document changed in between, reading viewKeyRef.current inside the
    // callback would persist THIS document's page/scroll under the NEXT file's
    // key (e.g. re-previewing B within 250ms of scrolling A).
    const key = viewKeyRef.current;
    if (saveTimerRef.current !== null) window.clearTimeout(saveTimerRef.current);
    saveTimerRef.current = window.setTimeout(() => {
      saveTimerRef.current = null;
      savePreviewViewState(key, {
        page: visibleRef.current,
        zoom: zoomRef.current,
        // Stored mode: the active fit, or "manual" (no fit = hand zoom).
        fitMode: fitModeRef.current ?? "manual",
        scrollTop: lastScrollTopRef.current,
      });
    }, 250);
  }, []);


  const unrenderPage = useCallback((n: number) => {
    renderedRef.current.delete(n);
    const task = renderTasksRef.current.get(n);
    if (task) {
      try {
        task.cancel();
      } catch {
        /* already settled */
      }
      renderTasksRef.current.delete(n);
    }
    const canvas = canvasRefs.current.get(n);
    if (canvas) {
      canvas.width = 0;
      canvas.height = 0;
    }
    const layer = textRefs.current.get(n);
    if (layer) layer.innerHTML = "";
    setRenderTick((t) => t + 1); // spans are gone → drop this page's highlights
  }, []);

  const renderPage = useCallback(async (n: number) => {
    const doc = docRef.current;
    if (!doc || renderedRef.current.has(n)) return;
    const gen = renderGenRef.current;
    renderedRef.current.add(n);
    let task: pdfjsLib.RenderTask | null = null;
    try {
      const pg = await doc.getPage(n);
      if (docRef.current !== doc || gen !== renderGenRef.current) {
        if (gen === renderGenRef.current) renderedRef.current.delete(n);
        return;
      }
      const canvas = canvasRefs.current.get(n);
      if (!canvas) {
        if (gen === renderGenRef.current) renderedRef.current.delete(n);
        return;
      }
      // Render the raster at the device pixel ratio (cap 3 to bound memory)
      // so retina/hi-DPI screens get a crisp page. Without this the canvas
      // backing store is 1× CSS pixels and the display upscales it by
      // devicePixelRatio — the "blurry PDF" bug on Mac/WKWebView. The backing
      // store is dpr× the CSS size; the text layer keeps the 1:1 viewport so
      // glyph positions stay aligned with the rendered page.
      const dpr = Math.min(Math.max(window.devicePixelRatio || 1, 1), 3);
      const zoomNow = zoomRef.current;
      const viewport = pg.getViewport({
        scale: PAGE_SCALE * zoomNow,
        rotation: (((pg.rotate as number) || 0) + rotationRef.current) % 360,
      });
      const known = dimsRef.current[n - 1];
      if (known && (Math.abs(known.w - viewport.width / zoomNow) > 0.5 || Math.abs(known.h - viewport.height / zoomNow) > 0.5)) {
        const next = dimsRef.current.slice();
        next[n - 1] = { w: viewport.width / zoomNow, h: viewport.height / zoomNow };
        dimsRef.current = next;
        setDims(next);
      }
      // Draw into an offscreen canvas first, then blit: sizing the live canvas
      // (canvas.width = …) clears its bitmap, which would blank the page for
      // the whole async render when zooming/rotating. The old bitmap stays
      // on-screen (CSS-stretched) until the new raster lands.
      const off = document.createElement("canvas");
      off.width = Math.floor(viewport.width * dpr);
      off.height = Math.floor(viewport.height * dpr);
      task = pg.render({
        canvas: off,
        viewport,
        transform: dpr !== 1 ? [dpr, 0, 0, dpr, 0, 0] : undefined,
      });
      renderTasksRef.current.set(n, task);
      await task.promise;
      if (renderTasksRef.current.get(n) === task) renderTasksRef.current.delete(n);
      if (docRef.current !== doc || gen !== renderGenRef.current) return;
      canvas.width = off.width;
      canvas.height = off.height;
      if (canBlit()) {
        const ctx = canvas.getContext("2d");
        if (ctx) ctx.drawImage(off, 0, 0);
      }
      const tc = await pg.getTextContent();
      const target = textRefs.current.get(n);
      if (docRef.current !== doc || gen !== renderGenRef.current || !target) return;
      target.innerHTML = "";
      target.style.width = `${viewport.width}px`;
      target.style.height = `${viewport.height}px`;
      for (const item of tc.items) {
        if (!("str" in item) || !item.str) continue;
        const tx = pdfjsLib.Util.transform(viewport.transform, item.transform);
        // pdf.js omits a styles entry for some fonts (e.g. Type3); default
        // the family rather than throw and lose the rest of the page's text.
        const style = tc.styles[item.fontName] ?? { fontFamily: "sans-serif" };
        const fontFamily = style.fontFamily;
        const fontHeight = Math.hypot(tx[2], tx[3]);
        const angle = Math.atan2(tx[1], tx[0]) + (style.vertical ? Math.PI / 2 : 0);
        // pdf.js gives the item's origin at its baseline; the span's box starts
        // at the ascender, so lift it by the font ascent (mirrors pdf.js
        // TextLayer) or the selection highlight sits one line below the ink.
        const fontAscent = fontHeight * textAscentRatio(fontFamily, style);
        const left = angle === 0 ? tx[4] : tx[4] + fontAscent * Math.sin(angle);
        const top = angle === 0 ? tx[5] - fontAscent : tx[5] - fontAscent * Math.cos(angle);
        const span = document.createElement("span");
        span.textContent = item.str;
        span.style.cssText = `position:absolute;left:${left}px;top:${top}px;font-size:${fontHeight}px;font-family:${fontFamily};line-height:1;white-space:pre;transform-origin:0 0;`;
        // The DOM font's advance widths differ from the embedded font's, so
        // stretch the span to the item's rendered width or the highlight
        // drifts along the line.
        const rotate = angle !== 0 ? `rotate(${angle}rad)` : "";
        let scaleX = "";
        if (item.str.length > 1) {
          const measured = measureTextWidth(item.str, fontHeight, fontFamily);
          if (measured > 0) scaleX = `scaleX(${(item.width * viewport.scale) / measured})`;
        }
        if (rotate || scaleX) span.style.transform = `${rotate} ${scaleX}`.trim();
        target.appendChild(span);
        target.appendChild(document.createTextNode(" "));
      }
      setRenderTick((t) => t + 1); // spans changed → re-measure find highlights
    } catch (e) {
      if (task && renderTasksRef.current.get(n) === task) renderTasksRef.current.delete(n);
      if (gen === renderGenRef.current) renderedRef.current.delete(n);
      if (isCancelledRender(e)) return;
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  /** Rasterize the window around `cur` and release pages that fell behind.
   *  No-op while the pane is hidden: the release effect below empties the
   *  window, and re-rendering it on a scroll/layout signal from a display:none
   *  pane would just re-pin the memory we are trying to free. */
  const ensureWindow = useCallback(
    (cur: number) => {
      if (!active) return;
      const max = totalRef.current;
      if (!max) return;
      const start = Math.max(1, cur - RENDER_AHEAD);
      const end = Math.min(max, cur + RENDER_AHEAD);
      for (let i = start; i <= end; i++) void renderPage(i);
      for (const n of Array.from(renderedRef.current)) {
        if (n < cur - KEEP_ALIVE || n > cur + KEEP_ALIVE) unrenderPage(n);
      }
    },
    [active, renderPage, unrenderPage],
  );

  // Release the rasterized window while this pane is hidden. display:none does
  // not free canvas backing stores, and every visited editor tab stays mounted
  // across tabs and projects, so without this a backgrounded PDF would pin
  // roughly `RENDER_AHEAD*2+1` × (dpr² × page area) of memory for the life of
  // the app. Only the heavy per-page rasters are dropped; the cheap state
  // (page/zoom/scroll, and the parsed document) is kept, and the window is
  // rebuilt on show. The pdf.js document itself is intentionally retained —
  // re-parsing it on every tab switch would make a switch back slow; that
  // residual cost is accepted (the dominant cost is the page canvases).
  useEffect(() => {
    if (active) {
      ensureWindow(visibleRef.current);
      return;
    }
    for (const n of Array.from(renderedRef.current)) unrenderPage(n);
  }, [active, ensureWindow, unrenderPage]);

  const scrollToPage = useCallback((n: number) => {
    const el = scrollRef.current;
    const off = offsetsRef.current;
    if (!el || !off.length) return;
    el.scrollTop = Math.max(0, off[n - 1] + CONTAINER_PAD);
  }, []);

  /** Navigate to a page: scroll there, update the label, notify the host. */
  const gotoPage = useCallback(
    (n: number) => {
      const target = clampPage(n);
      scrollToPage(target);
      lastScrollTopRef.current = scrollRef.current?.scrollTop ?? lastScrollTopRef.current;
      visibleRef.current = target;
      setVisiblePage(target);
      ensureWindow(target);
      onPageChange(target);
      schedulePersist();
    },
    [clampPage, ensureWindow, onPageChange, schedulePersist, scrollToPage],
  );

  // Agent control. Page and direction go through `gotoPage` (scroll, page label
  // and host callback together; the page prop effect then skips, since the
  // page already matches). Text opens the find bar on that text: pdf.js spans
  // are not a DOM range the viewer can select, so the find highlight is the
  // visible result. Heading and line targets are not this viewer's.
  useViewerController(path, {
    scroll(target) {
      const total = totalRef.current;
      if (target.page !== undefined) {
        if (!total) throw new Error("document not loaded");
        if (!Number.isInteger(target.page) || target.page < 1 || target.page > total) {
          throw new Error(`page ${target.page} out of range 1-${total}`);
        }
        gotoPage(target.page);
        return true;
      }
      if (target.direction !== undefined) {
        if (!total) throw new Error("document not loaded");
        gotoPage(visibleRef.current + (target.direction === "down" ? 1 : -1));
        return true;
      }
      return false;
    },
    select(target) {
      if (target.text === undefined) return false;
      return runFindCommand(find, { op: "open", query: target.text });
    },
    find(cmd) {
      return runFindCommand(find, cmd);
    },
  });
  useFindStateReport(report, { active: find.active, query: find.query, count: find.count, current: find.current, searching: find.searching });

  const onScroll = useCallback(() => {
    const el = scrollRef.current;
    if (!el || !totalRef.current) return;
    const off = offsetsRef.current;
    // Track the raw offset for the unmount flush (refs are detached first).
    lastScrollTopRef.current = el.scrollTop;
    // The page whose band contains a probe ~35% down the viewport is "current".
    const probe = el.scrollTop - CONTAINER_PAD + el.clientHeight * 0.35;
    let n = 1;
    for (let i = 0; i < off.length; i++) {
      if (off[i] <= probe) n = i + 1;
      else break;
    }
    if (n !== visibleRef.current) {
      visibleRef.current = n;
      setVisiblePage(n);
      onPageChange(n);
    }
    ensureWindow(n);
    schedulePersist();
  }, [ensureWindow, onPageChange, schedulePersist]);

  /** Reading-position anchor for keyboard/button zoom: keep the viewport's
   *  top-left content point fixed. */
  const preserveAnchor = useCallback((): Omit<ZoomRemap, "ratio"> => {
    const el = scrollRef.current;
    return el
      ? { anchorX: el.scrollLeft, anchorY: el.scrollTop, cursorX: 0, cursorY: 0 }
      : { anchorX: 0, anchorY: 0, cursorX: 0, cursorY: 0 };
  }, []);

  /** Apply a zoom factor, re-queue the window at the new scale, and schedule
   *  a scroll re-map around `remap` once the new geometry commits. Old
   *  bitmaps stay on-screen (CSS-stretched) until each page re-renders.
   *  `nextFitMode` is the mode after this change: fit buttons pass their
   *  mode, the resize-follow passes the current one, and every manual path
   *  (buttons, keys, wheel, reset) defaults to null — manual zoom clears fit. */
  const applyZoom = useCallback(
    (factor: number, remap: Omit<ZoomRemap, "ratio">, nextFitMode: PdfFitMode | null = null) => {
      fitModeRef.current = nextFitMode;
      setFitMode(nextFitMode);
      const old = zoomRef.current;
      const next = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, old * factor));
      if (next === old) {
        // Zoom unchanged but the fit mode may have changed (Fit/% button at
        // the fitted zoom): persist the mode change.
        schedulePersist();
        return;
      }
      zoomRef.current = next;
      pendingRemapRef.current = { ratio: next / old, ...remap };
      renderGenRef.current++;
      for (const t of renderTasksRef.current.values()) {
        try {
          t.cancel();
        } catch {
          /* already settled */
        }
      }
      renderTasksRef.current.clear();
      renderedRef.current.clear();
      setZoom(next);
      ensureWindow(visibleRef.current);
      schedulePersist();
    },
    [ensureWindow, schedulePersist],
  );

  /** Zoom with the point under the cursor kept fixed (ctrl/⌘+wheel, space+wheel). */
  const zoomAtCursor = useCallback(
    (factor: number, e: { clientX: number; clientY: number }) => {
      const el = scrollRef.current;
      if (!el) return;
      const rect = el.getBoundingClientRect();
      const cx = e.clientX - rect.left;
      const cy = e.clientY - rect.top;
      applyZoom(factor, { anchorX: el.scrollLeft + cx, anchorY: el.scrollTop + cy, cursorX: cx, cursorY: cy });
    },
    [applyZoom],
  );

  const resetZoom = useCallback(() => {
    applyZoom(1 / zoomRef.current, preserveAnchor());
  }, [applyZoom, preserveAnchor]);

  /** The zoom that fits `mode` for a 1-based page in the CURRENT pane size,
   *  or null when the pane/page geometry is not measurable yet (a zero-size
   *  container — jsdom, or a hidden pane — must never collapse the zoom).
   *  Clamped to [MIN_ZOOM, MAX_ZOOM] like applyZoom: an unreachable target
   *  would strand first placement waiting for a zoom change that never comes. */
  const fitTarget = useCallback((mode: PdfFitMode, page: number): number | null => {
    const el = scrollRef.current;
    const d = dimsRef.current[page - 1];
    if (!el || !d || !d.w || el.clientWidth <= 0) return null;
    const targetW = Math.max(0, el.clientWidth - CONTAINER_PAD * 2 - 2) / d.w;
    if (mode === "width") return targetW > 0 ? Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, targetW)) : null;
    if (!d.h || el.clientHeight <= 0) return null;
    const targetH = Math.max(0, el.clientHeight - CONTAINER_PAD * 2 - PAGE_GAP) / d.h;
    const target = Math.min(targetW, targetH);
    return target > 0 ? Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, target)) : null;
  }, []);

  const fitWidth = useCallback(() => {
    const target = fitTarget("width", visibleRef.current);
    if (target === null) return;
    applyZoom(target / zoomRef.current, preserveAnchor(), "width");
  }, [applyZoom, fitTarget, preserveAnchor]);

  const fitPage = useCallback(() => {
    const target = fitTarget("page", visibleRef.current);
    if (target === null) return;
    applyZoom(target / zoomRef.current, preserveAnchor(), "page");
  }, [applyZoom, fitTarget, preserveAnchor]);

  /** Re-measure every page's base geometry (used after rotation changes). */
  const remeasureAll = useCallback(async () => {
    const doc = docRef.current;
    if (!doc) return;
    const limit = Math.min(doc.numPages, MAX_MEASURE);
    for (let n = 1; n <= limit; n++) {
      const dim = await measurePage(doc, n, rotationRef.current);
      if (!dim) continue;
      setDims((prev) => {
        const cur = prev[n - 1];
        if (cur && Math.abs(cur.w - dim.w) < 0.01 && Math.abs(cur.h - dim.h) < 0.01) return prev;
        const next = prev.slice();
        next[n - 1] = dim;
        return next;
      });
    }
  }, []);

  /** File name for print/download: the basename of the previewed path. */
  const pdfFileName = useMemo(() => {
    const clean = path.split(/[\\/]/).pop() || "document.pdf";
    return /\.pdf$/i.test(clean) ? clean : `${clean}.pdf`;
  }, [path]);

  /** Download the original PDF bytes under their file name. */
  const downloadPdf = useCallback(() => {
    const blob = blobRef.current;
    if (!blob) throw new Error(`download: ${pdfFileName} bytes are not loaded`);
    void saveBlobAsFile(blob, pdfFileName);
  }, [pdfFileName]);

  /** Desktop shell: WKWebView ignores iframe print(), so every page is rasterized
   *  to a JPEG on an offscreen canvas (never the on-screen ones) at the page's own
   *  rotation, the same view the browser's PDF engine prints. The document goes
   *  to the shell's print window through printDocument. A document replaced or
   *  unmounted mid-print (docRef no longer holds it) abandons the print quietly. */
  const printPdfDesktop = useCallback(async () => {
    const doc = docRef.current;
    if (!doc) return;
    if (doc.numPages > PDF_PRINT_DESKTOP_MAX_PAGES) {
      throw new Error(`print: ${pdfFileName} has ${doc.numPages} pages, over the ${PDF_PRINT_DESKTOP_MAX_PAGES}-page desktop print limit`);
    }
    const pages: string[] = [];
    try {
      for (let n = 1; n <= doc.numPages; n++) {
        if (docRef.current !== doc) return;
        const pg = await doc.getPage(n);
        const off = document.createElement("canvas");
        try {
          const viewport = pg.getViewport({ scale: PDF_PRINT_SCALE });
          off.width = Math.floor(viewport.width);
          off.height = Math.floor(viewport.height);
          await pg.render({ canvas: off, viewport }).promise;
          const src = off.toDataURL("image/jpeg", PDF_PRINT_JPEG_QUALITY);
          if (!src.startsWith("data:image/jpeg")) throw new Error(`print: page ${n} did not encode as JPEG`);
          pages.push(`<img src="${src}" alt="Page ${n}">`);
        } finally {
          off.width = 0;
          off.height = 0;
          pg.cleanup();
        }
      }
    } catch (err) {
      if (docRef.current === doc) throw err;
      console.warn("pdf print: document replaced or viewer unmounted mid-print, print abandoned", { file: pdfFileName }, err);
      return;
    }
    if (docRef.current !== doc) return;
    await printDocument(documentShell(pdfFileName, `<style>${PDF_PRINT_CSS}</style>`, `<main>${pages.join("")}</main>`));
  }, [pdfFileName]);

  /** Print via a hidden iframe hosting the PDF blob: the browser's own PDF
   *  engine renders it and its print dialog opens. Fallback chain: iframe →
   *  popup tab → forced download (popup blocked). The desktop shell takes
   *  printPdfDesktop instead. */
  const printPdf = useCallback(() => {
    if (isDesktopShell()) {
      window.clearTimeout(printResetTimer.current);
      setPrintState("busy");
      printPdfDesktop()
        .then(() => setPrintState("idle"))
        .catch((err: unknown) => {
          console.error("pdf print: rendering pages for the desktop print window failed", { file: pdfFileName }, err);
          setPrintFailure(err instanceof Error ? err.message : String(err));
          setPrintState("failed");
          printResetTimer.current = window.setTimeout(() => setPrintState("idle"), PDF_PRINT_FAILED_RESET_MS);
        });
      return;
    }
    const blob = blobRef.current;
    if (!blob) return;
    const url = URL.createObjectURL(blob);
    const frame = document.createElement("iframe");
    frame.style.position = "fixed";
    frame.style.right = "0";
    frame.style.bottom = "0";
    frame.style.width = "1px";
    frame.style.height = "1px";
    frame.style.opacity = "0";
    frame.style.border = "0";
    frame.src = url;
    frame.setAttribute("aria-hidden", "true");
    frame.tabIndex = -1;
    let loaded = false;
    // Idempotent: removing the frame makes a second call a no-op.
    const cleanup = () => {
      frame.remove();
      URL.revokeObjectURL(url);
    };
    // The frame cannot host the print dialog: no window to call print() on, or
    // print() itself refused. Open the PDF in a tab; with popups blocked, save it
    // instead. Every failure path goes through here so the click never no-ops.
    const openTab = () => {
      frame.remove();
      const win = window.open(url, "_blank");
      if (!win) downloadPdf(); // popups blocked → last resort: download
      window.setTimeout(() => URL.revokeObjectURL(url), PDF_PRINT_CLEANUP_MS);
    };
    // Genuinely failed load (onerror, or no onload within the watchdog window).
    const fallback = () => {
      if (loaded || !frame.isConnected) return;
      openTab();
    };
    frame.onerror = fallback;
    frame.onload = () => {
      loaded = true;
      window.clearTimeout(watchdog);
      // The PDF viewer may not have painted when load fires; settle before printing.
      window.setTimeout(() => {
        const target = frame.contentWindow;
        if (!target) {
          // A blob: frame can load without an accessible window (WKWebView). Do not
          // swallow the click — take the documented tab/download fallback.
          openTab();
          return;
        }
        try {
          // afterprint fires on the frame's window when the dialog closes.
          // Listen before print(), which can block until then.
          target.addEventListener("afterprint", cleanup);
          target.focus();
          target.print();
        } catch (err) {
          // Cross-origin/sandboxed frame refused print() — open a tab instead.
          console.error("pdf print: frame print() refused, opening the PDF in a tab", { file: pdfFileName }, err);
          openTab();
        }
      }, PDF_PRINT_SETTLE_MS);
      // Safety net in case afterprint never fires; the frame stays while the dialog is open.
      window.setTimeout(cleanup, PDF_PRINT_CLEANUP_MS);
    };
    document.body.appendChild(frame);
    // WKWebView can leave a blob: frame without onload; wait the full window before giving up.
    const watchdog = window.setTimeout(fallback, PDF_PRINT_LOAD_TIMEOUT_MS);
  }, [downloadPdf, pdfFileName, printPdfDesktop]);

  useEffect(() => () => window.clearTimeout(printResetTimer.current), []);

  /** Highlight the selected text in the file. Each selection rectangle is
   *  matched to the rendered page whose canvas contains its centre, then
   *  converted to PDF points through that page's own viewport (the same
   *  rotation expression the renderer uses), so a rotated page maps correctly.
   *  The marks are drawn into a copy of the bytes this view loaded and saved
   *  against their hash, so a file changed on disk fails as a conflict instead
   *  of being overwritten. On success the reader reloads at the same page, zoom
   *  and scroll position. */
  const highlightSelection = useCallback(async () => {
    window.clearTimeout(highlightNoteTimer.current);
    setHighlightNote(null);
    // A hint is transient; a failure stays until the next attempt.
    const showHint = () => {
      setHighlightNote({ tone: "hint", text: "Select text on a page first" });
      highlightNoteTimer.current = window.setTimeout(() => setHighlightNote(null), PDF_HIGHLIGHT_HINT_MS);
    };
    const sel = window.getSelection();
    const scroll = scrollRef.current;
    const range = sel && sel.rangeCount > 0 && !sel.isCollapsed ? sel.getRangeAt(0) : null;
    if (!range || !scroll || !scroll.contains(range.commonAncestorContainer)) {
      showHint();
      return;
    }
    setHighlightBusy(true);
    try {
      const doc = docRef.current;
      const blob = blobRef.current;
      if (!doc || !blob) throw new Error("the document is not loaded");
      const items: { pageIndex: number; rect: PdfRect }[] = [];
      for (const r of Array.from(range.getClientRects())) {
        if (r.width <= 0 || r.height <= 0) continue;
        const cx = r.left + r.width / 2;
        const cy = r.top + r.height / 2;
        let hit: { n: number; box: DOMRect } | null = null;
        for (const [n, canvas] of canvasRefs.current) {
          const box = canvas.getBoundingClientRect();
          if (box.width > 0 && box.height > 0 && cx >= box.left && cx <= box.right && cy >= box.top && cy <= box.bottom) {
            hit = { n, box };
            break;
          }
        }
        // Not over a rendered page (a gap between pages, or the toolbar): no text to mark.
        if (!hit) continue;
        const { n, box } = hit;
        const pg = await doc.getPage(n);
        const vp = pg.getViewport({ scale: 1, rotation: (((pg.rotate as number) || 0) + rotationRef.current) % 360 });
        const toPdf = (x: number, y: number): number[] =>
          vp.convertToPdfPoint(((x - box.left) / box.width) * vp.width, ((y - box.top) / box.height) * vp.height);
        const [x1, y1] = toPdf(r.left, r.top);
        const [x2, y2] = toPdf(r.right, r.bottom);
        items.push({
          pageIndex: n - 1,
          rect: { x: Math.min(x1, x2), y: Math.min(y1, y2), width: Math.abs(x2 - x1), height: Math.abs(y2 - y1) },
        });
      }
      if (items.length === 0) {
        showHint();
        return;
      }
      const original = new Uint8Array(await blob.arrayBuffer());
      const expectedHash = await sha256Hex(original);
      const out = await addHighlights(original, items);
      const bytes = out.buffer.slice(out.byteOffset, out.byteOffset + out.byteLength) as ArrayBuffer;
      const res = await api.saveFileRaw(path, bytes, { projectRoot, host: projectHost, expectedHash });
      if (!res.saved) throw new Error("the file was not saved");
      sel?.removeAllRanges();
      // Write the reading position now (the debounce may still be pending) so
      // the reload restores this page, zoom and scroll offset.
      if (saveTimerRef.current !== null) {
        window.clearTimeout(saveTimerRef.current);
        saveTimerRef.current = null;
      }
      savePreviewViewState(viewKeyRef.current, {
        page: visibleRef.current,
        zoom: zoomRef.current,
        fitMode: fitModeRef.current ?? "manual",
        scrollTop: scroll.scrollTop,
      });
      keepRotationRef.current = rotationRef.current;
      setReloadTick((t) => t + 1);
    } catch (e) {
      console.error("pdf highlight failed", e);
      setHighlightNote({ tone: "error", text: `Highlight failed: ${e instanceof Error ? e.message : String(e)}` });
    } finally {
      setHighlightBusy(false);
    }
  }, [path, projectRoot, projectHost]);

  useEffect(() => () => window.clearTimeout(highlightNoteTimer.current), []);

  const rotate = useCallback(() => {
    const doc = docRef.current;
    if (!doc || !totalRef.current) return;
    rotationRef.current = (rotationRef.current + 90) % 360;
    setRotation(rotationRef.current);
    renderGenRef.current++;
    for (const t of renderTasksRef.current.values()) {
      try {
        t.cancel();
      } catch {
        /* already settled */
      }
    }
    renderTasksRef.current.clear();
    for (const n of Array.from(renderedRef.current)) unrenderPage(n);
    void (async () => {
      await remeasureAll();
      scrollToPage(visibleRef.current);
      ensureWindow(visibleRef.current);
    })();
  }, [ensureWindow, remeasureAll, scrollToPage, unrenderPage]);

  /** Consume the zoom scroll remap after the new geometry is committed but
   *  before paint — no visible jump. */
  useLayoutEffect(() => {
    const p = pendingRemapRef.current;
    if (!p) return;
    pendingRemapRef.current = null;
    const el = scrollRef.current;
    if (!el) return;
    el.scrollLeft = Math.max(0, p.anchorX * p.ratio - p.cursorX);
    el.scrollTop = Math.max(0, p.anchorY * p.ratio - p.cursorY);
  });

  // Keep the current find match ~⅓ down the viewport; when its rects are not
  // measured yet (page not rendered), just navigate to the match's page. The
  // page label + host callback are updated here too — relying on the ensuing
  // scroll event would make match navigation racy (jsdom never fires it, and
  // programmatic scrolls coalesce).
  const findMatch = find.count ? find.matches[find.current] : undefined;
  useEffect(() => {
    if (!find.active || !findMatch) return;
    const el = scrollRef.current;
    if (!el) return;
    const r = find.pageRects.get(findMatch.page)?.find((x) => x.matchIdx === find.current);
    if (r) {
      el.scrollTop = Math.max(0, offsetsRef.current[findMatch.page - 1] + r.top - el.clientHeight / 3);
    } else if (visibleRef.current !== findMatch.page) {
      scrollToPage(findMatch.page);
    }
    if (visibleRef.current !== findMatch.page) {
      visibleRef.current = findMatch.page;
      setVisiblePage(findMatch.page);
      onPageChange(findMatch.page);
    }
    ensureWindow(findMatch.page);
  }, [find.active, find.current, find.pageRects, findMatch, scrollToPage, ensureWindow, onPageChange]);

  // ctrl/⌘+wheel (and trackpad pinch, which arrives as ctrl+wheel) zoom at
  // the cursor; holding Space turns the plain wheel into zoom-at-cursor too.
  // Non-passive so preventDefault can stop the browser page zoom.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey && !spaceRef.current) return;
      e.preventDefault();
      const dy = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY;
      const factor = Math.exp(-dy / WHEEL_ZOOM_DIVISOR);
      if (Math.abs(factor - 1) < 0.004) return;
      zoomAtCursor(factor, e);
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [zoomAtCursor]);

  // Space held anywhere (even if the keyup lands outside the viewer) must not
  // leave the modifier stuck on.
  useEffect(() => {
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key === " " || e.code === "Space") {
        spaceRef.current = false;
        setSpaceHeld(false);
      }
    };
    const onBlur = () => {
      spaceRef.current = false;
      setSpaceHeld(false);
      dragRef.current = null;
      setDragging(false);
    };
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
    };
  }, []);

  // Find shortcuts work even when the viewer itself doesn't have focus.
  // Ctrl/⌘F opens the bar (browser find stays default inside editable
  // targets), F3/Shift+F3 walk matches, Escape closes.
  useEffect(() => {
    // Only the visible viewer may claim these window-level shortcuts. With
    // every visited pane mounted (hidden) across tabs/projects, an ungated
    // listener would flip find.active on all of them for one Ctrl+F and make N
    // viewers race to handle F3.
    if (!active) return;
    const onKey = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey;
      if (mod && !e.altKey && (e.key === "f" || e.key === "F") && !isEditableTarget(e.target)) {
        e.preventDefault();
        find.show();
      } else if (e.key === "F3" && find.active) {
        e.preventDefault();
        find.go(e.shiftKey ? -1 : 1);
      } else if (e.key === "Escape" && find.active && !isEditableTarget(e.target)) {
        find.hide();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [active, find.show, find.go, find.hide, find.active]);

  // Load (or reload) the document. `page` is read through a ref: a page change
  // must not tear down and refetch the PDF.
  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    setTotal(0);
    setDims([]);
    setVisiblePage(clampPage(pagePropRef.current));
    placedRef.current = false;
    // A debounced save may still be in flight from the PREVIOUS document; drop
    // it (its key is captured, but it would still write stale scroll state) and
    // reset the scroll baseline so it cannot leak into this file's entry.
    if (saveTimerRef.current !== null) {
      window.clearTimeout(saveTimerRef.current);
      saveTimerRef.current = null;
    }
    lastScrollTopRef.current = 0;
    renderedRef.current.clear();
    for (const task of renderTasksRef.current.values()) {
      try {
        task.cancel();
      } catch {
        /* already settled */
      }
    }
    renderTasksRef.current.clear();
    renderGenRef.current++;
    // Restore this file's last zoom so a remounted viewer (sidebar project
    // switch, tab revisit) does not silently drop back to 100%. Scroll is
    // restored in the first-placement effect, once the geometry exists.
    // A stored fit mode wins over the stored zoom (it re-fits to the CURRENT
    // pane in first placement). "manual" (or a legacy zoom other than 1)
    // restores the stored zoom as-is. A legacy entry with zoom exactly 1 and
    // no mode was saved by the pre-fit code on any scroll — "never zoomed" —
    // so it reopens fitted like a first open, instead of PAGE_SCALE 100%
    // overflowing most panes. A NEW manual 100% carries "manual" and stays.
    const stored = loadPreviewViewState(viewKeyRef.current);
    const restoredFit: PdfFitMode | null =
      stored?.fitMode === "width" || stored?.fitMode === "page" ? stored.fitMode : null;
    const restoredZoom = stored?.zoom && stored.zoom > 0 ? Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, stored.zoom)) : 1;
    zoomRef.current = restoredZoom;
    setZoom(restoredZoom);
    fitModeRef.current =
      restoredFit ?? (stored?.fitMode === "manual" || (stored?.zoom && stored.zoom !== 1) ? null : "width");
    setFitMode(fitModeRef.current);
    fitAppliedRef.current = false;
    const keepRotation = keepRotationRef.current;
    keepRotationRef.current = null;
    rotationRef.current = keepRotation === null ? 0 : keepRotation;
    setRotation(rotationRef.current);
    pendingRemapRef.current = null;
    restoreDoneRef.current = false;
    setDocVersion((v) => v + 1); // resets the find state

    (async () => {
      try {
        const buf = await api.fetchFileRaw(path, projectRoot, projectHost, controller.signal);
        // pdf.js may transfer the buffer handed to it; keep an independent
        // Blob copy for print/download before that can happen.
        blobRef.current = new Blob([buf.slice(0)], { type: "application/pdf" });
        const doc = await pdfjsLib.getDocument({ data: buf }).promise;
        if (cancelled) {
          void doc.cleanup();
          return;
        }
        docRef.current = doc;
        const start = clampPage(pagePropRef.current);
        const first = await measurePage(doc, start, rotationRef.current);
        if (cancelled) return;
        const initial: PageDim[] = new Array(doc.numPages).fill(first ?? DEFAULT_DIM);
        setDims(initial);
        setTotal(doc.numPages);
        setLoading(false);

        // Measure the other pages in the background so the stack geometry is
        // right for mixed-size documents without blocking first paint.
        const limit = Math.min(doc.numPages, MAX_MEASURE);
        const rest = initial.slice();
        let next = 1;
        const worker = async () => {
          for (;;) {
            const n = next++;
            if (n > limit || cancelled) return;
            if (n === start) continue; // already measured
            const dim = await measurePage(doc, n, rotationRef.current);
            if (dim) rest[n - 1] = dim;
          }
        };
        await Promise.all(Array.from({ length: Math.min(8, limit) }, worker));
        if (!cancelled) setDims(rest.slice());
      } catch (e) {
        if (!cancelled) {
          setError(e instanceof Error ? e.message : String(e));
          setLoading(false);
        }
      }
    })();

    return () => {
      cancelled = true;
      controller.abort();
      blobRef.current = null;
      for (const task of renderTasksRef.current.values()) {
        try {
          task.cancel();
        } catch {
          /* already settled */
        }
      }
      renderTasksRef.current.clear();
      renderedRef.current.clear();
      const doc = docRef.current;
      docRef.current = null;
      if (doc) void doc.cleanup();
    };
    // `page` intentionally omitted — see the comment above.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, projectRoot, projectHost, reloadTick]);

  // First placement, once the page geometry exists. Also restores the stored
  // scroll offset so a remounted viewer resumes mid-page, not just at the
  // page's top — then arms persistence (before this, the initial state would
  // overwrite the stored position with pre-restore values).
  useEffect(() => {
    if (placedRef.current || !total || dims.length === 0) return;
    const target = clampPage(pagePropRef.current);
    // Apply the initial fit zoom first (fit mode or first-open default).
    // Returning here re-runs this effect once the zoom commits (zoom is a
    // dep), so scrollToPage below measures the fitted geometry, not the
    // pre-fit one. An unmeasurable pane (hidden/jsdom) marks fit applied
    // and places at the current zoom; the resize-follow refits when the
    // pane gains size.
    if (fitModeRef.current && !fitAppliedRef.current) {
      fitAppliedRef.current = true;
      const fitZoom = fitTarget(fitModeRef.current, target);
      if (fitZoom !== null && Math.abs(fitZoom / zoomRef.current - 1) > 0.001) {
        applyZoom(fitZoom / zoomRef.current, preserveAnchor(), fitModeRef.current);
        return;
      }
    }
    placedRef.current = true;
    scrollToPage(target);
    const stored = loadPreviewViewState(viewKeyRef.current);
    const el = scrollRef.current;
    if (el && stored?.scrollTop && stored.scrollTop > 0) {
      // Only trust a stored offset that is consistent with the page we landed
      // on; a zoom change or a re-measure would otherwise put us on the wrong
      // page. `scrollTop` is stored in the zoomed content space of the zoom
      // it was saved at — a refit (legacy zoom 1, or a different pane width)
      // moves the page, so scale the offset within the page by
      // current ÷ stored zoom before the consistency check.
      const off = offsetsRef.current;
      const pageTop = off[target - 1] + CONTAINER_PAD;
      const pageBottom = (off[target] ?? Number.POSITIVE_INFINITY) - PAGE_GAP;
      let restoreTop = stored.scrollTop;
      const storedZoom = stored.zoom && stored.zoom > 0 ? stored.zoom : zoomRef.current;
      if (Math.abs(storedZoom - zoomRef.current) > 0.001) {
        let storedPageTop = CONTAINER_PAD;
        for (let i = 0; i < target - 1; i++) {
          storedPageTop += (dimsRef.current[i]?.h ?? 0) * storedZoom + PAGE_GAP;
        }
        restoreTop = pageTop + ((stored.scrollTop - storedPageTop) * zoomRef.current) / storedZoom;
      }
      if (restoreTop >= pageTop && restoreTop < pageBottom) {
        el.scrollTop = restoreTop;
      }
    }
    lastScrollTopRef.current = el?.scrollTop ?? 0;
    visibleRef.current = target;
    setVisiblePage(target);
    ensureWindow(target);
    restoreDoneRef.current = true;
    // A manual zoom that landed during the fit-apply round-trip called
    // schedulePersist while saving was still disarmed, and nothing retried
    // it — persist it now. Only that case: saving on every placement could
    // overwrite the stored position with this mount's pre-restore state.
    if (fitAppliedRef.current && !fitModeRef.current) schedulePersist();
    // `zoom` is a dep so the fit-apply return above re-runs placement with
    // the fitted geometry; placedRef guards every later zoom change.
  }, [total, dims.length, zoom, clampPage, ensureWindow, scrollToPage, fitTarget, applyZoom, preserveAnchor, schedulePersist]);

  // Fit-follow: while a fit mode is active, pane resizes re-fit the zoom
  // (debounced — applyZoom cancels in-flight renders). Manual zoom clears
  // the mode, so this goes inert. Inert before first placement, which owns
  // the initial fit + stored-scroll restore.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    let timer: number | undefined;
    const ro = new ResizeObserver(() => {
      if (!placedRef.current || !fitModeRef.current) return;
      if (timer !== undefined) window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        timer = undefined;
        const mode = fitModeRef.current;
        if (!mode || !placedRef.current) return;
        const target = fitTarget(mode, visibleRef.current);
        if (target !== null && Math.abs(target / zoomRef.current - 1) > 0.01) {
          applyZoom(target / zoomRef.current, preserveAnchor(), mode);
        }
      }, 80);
    });
    ro.observe(el);
    return () => {
      ro.disconnect();
      if (timer !== undefined) window.clearTimeout(timer);
    };
  }, [applyZoom, fitTarget, preserveAnchor]);

  // Flush any pending save on unmount so a project switch (which unmounts the
  // sidebar's viewer) still records where the reader was. Uses the ref-tracked
  // offset, not the scroll element: React detaches refs before passive-effect
  // cleanup runs, so `scrollRef.current` is already null here.
  useEffect(() => {
    return () => {
      if (saveTimerRef.current !== null) {
        window.clearTimeout(saveTimerRef.current);
        saveTimerRef.current = null;
        savePreviewViewState(viewKeyRef.current, {
          page: visibleRef.current,
          zoom: zoomRef.current,
          fitMode: fitModeRef.current ?? "manual",
          scrollTop: lastScrollTopRef.current,
        });
      }
    };
  }, []);





  // Follow an external page request (pager, citation jump). Keyed on the prop
  // alone: a geometry correction must never yank a reader who scrolled away.
  useEffect(() => {
    if (!placedRef.current || !total) return;
    const target = clampPage(pagePropRef.current);
    if (target === visibleRef.current) return;
    scrollToPage(target);
    visibleRef.current = target;
    setVisiblePage(target);
    ensureWindow(target);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page]);

  const safe = total ? Math.min(Math.max(1, visiblePage), total) : 1;
  const idleBtn = "rounded px-1.5 py-0.5 hover:bg-muted disabled:opacity-40";
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex shrink-0 items-center gap-2 border-b border-border px-2 py-1 text-xs">
        <button type="button" disabled={!total || safe <= 1} onClick={() => gotoPage(safe - 1)} className={idleBtn} aria-label="Previous page">←</button>
        <span className="text-muted-foreground">{total ? `${safe} / ${total}` : "…"}</span>
        <button type="button" disabled={!total || safe >= total} onClick={() => gotoPage(safe + 1)} className={idleBtn} aria-label="Next page">→</button>
        <span className="mx-1 h-4 w-px bg-border" aria-hidden="true" />
        <button type="button" disabled={!total} onClick={() => applyZoom(1 / ZOOM_STEP, preserveAnchor())} className={idleBtn} aria-label="Zoom out" title="Zoom out (Ctrl/⌘ −)">−</button>
        <button type="button" disabled={!total} onClick={resetZoom} className={`${idleBtn} min-w-10 text-center`} aria-label="Reset zoom" title="Reset zoom (Ctrl/⌘ 0)">
          {Math.round(zoom * 100)}%
        </button>
        <button type="button" disabled={!total} onClick={() => applyZoom(ZOOM_STEP, preserveAnchor())} className={idleBtn} aria-label="Zoom in" title="Zoom in (Ctrl/⌘ +)">+</button>
        <button type="button" disabled={!total} onClick={fitWidth} className={idleBtn} aria-label="Fit width" aria-pressed={fitMode === "width"} title="Fit page width">Fit</button>
        <button type="button" disabled={!total} onClick={fitPage} className={idleBtn} aria-label="Fit page" aria-pressed={fitMode === "page"} title="Fit whole page">Page</button>
        <button type="button" disabled={!total} onClick={rotate} className={idleBtn} aria-label="Rotate clockwise" title="Rotate 90° clockwise">⟳</button>
        <span className="flex-1" />
        <button
          type="button"
          disabled={!total || printState === "busy"}
          onClick={printPdf}
          className={printState === "failed" ? `${idleBtn} text-destructive` : idleBtn}
          aria-label={printState === "failed" ? "Print failed" : "Print"}
          title={printState === "failed" ? `Print failed: ${printFailure}` : "Print (browser print dialog)"}
        >
          {printState === "failed" && <TriangleAlert className="h-3.5 w-3.5" />}
          {printState === "busy" ? "Printing…" : printState === "failed" ? "Print failed" : "Print"}
        </button>
        <button type="button" disabled={!total} onClick={downloadPdf} className={idleBtn} aria-label="Download" title={`Download ${pdfFileName}`}>Download</button>
        {allowHighlight && (
          <>
            {/* mousedown is cancelled so the click does not clear the text selection it acts on. */}
            <button
              type="button"
              disabled={!total || highlightBusy || loading}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => void highlightSelection()}
              className={idleBtn}
              aria-label="Highlight selection"
              title="Highlight selected text"
            >
              {highlightBusy ? "Highlighting…" : "Highlight"}
            </button>
            {highlightNote && (
              <span
                role="status"
                title={highlightNote.text}
                className={highlightNote.tone === "error" ? "max-w-64 truncate text-destructive" : "max-w-64 truncate text-muted-foreground"}
              >
                {highlightNote.text}
              </span>
            )}
          </>
        )}
        <button type="button" disabled={!total} onClick={find.show} className={idleBtn} aria-label="Find in document" title="Find (Ctrl/⌘ F)">Find</button>
      </div>
      {find.active && (
        <FindBar
          inputRef={findInputRef}
          query={find.query}
          onQueryChange={find.setQuery}
          current={find.current}
          count={find.count}
          searching={find.searching}
          opts={find.opts}
          onToggleOption={(key) => find.setOpts((o) => ({ ...o, [key]: !o[key] }))}
          onNext={() => find.go(1)}
          onPrev={() => find.go(-1)}
          onClose={find.hide}
        />
      )}
      <div
        ref={attachScroll}
        onScroll={onScroll}
        className={`relative min-h-0 flex-1 overflow-auto bg-muted/20 p-2 ${spaceHeld && !dragging ? "cursor-grab select-none" : ""} ${dragging ? "cursor-grabbing select-none" : ""}`}
        aria-label="PDF pages"
        onKeyDown={(e) => {
          const mod = e.ctrlKey || e.metaKey;
          if (e.key === "+" || e.key === "=") {
            e.preventDefault();
            applyZoom(ZOOM_STEP, preserveAnchor());
          } else if (e.key === "-") {
            e.preventDefault();
            applyZoom(1 / ZOOM_STEP, preserveAnchor());
          } else if (mod && e.key === "0") {
            e.preventDefault();
            resetZoom();
          } else if (e.key === "Home") {
            e.preventDefault();
            gotoPage(1);
          } else if (e.key === "End") {
            e.preventDefault();
            gotoPage(totalRef.current || safe);
          } else if (e.key === "ArrowLeft") {
            gotoPage(safe - 1);
          } else if (e.key === "ArrowRight") {
            gotoPage(safe + 1);
          } else if (e.key === "Escape" && find.active) {
            e.preventDefault();
            find.hide();
          } else if ((e.key === " " || e.code === "Space") && !mod && !e.altKey && !isEditableTarget(e.target)) {
            // Space is a modifier here (zoom/pan); eat the default page-scroll.
            e.preventDefault();
            if (!e.repeat) {
              spaceRef.current = true;
              setSpaceHeld(true);
            }
          }
        }}
        onKeyUp={(e) => {
          if (e.key === " " || e.code === "Space") {
            spaceRef.current = false;
            setSpaceHeld(false);
          }
        }}
        onPointerDown={(e) => {
          if (!spaceRef.current || e.button !== 0 || e.ctrlKey || e.metaKey || e.altKey) return;
          const el = scrollRef.current;
          if (!el) return;
          dragRef.current = { x: e.clientX, y: e.clientY, sl: el.scrollLeft, st: el.scrollTop };
          try {
            el.setPointerCapture?.(e.pointerId);
          } catch {
            /* no pointer capture (jsdom) — events still bubble to the handler */
          }
          setDragging(true);
          e.preventDefault();
        }}
        onPointerMove={(e) => {
          const d = dragRef.current;
          const el = scrollRef.current;
          if (!d || !el) return;
          el.scrollLeft = d.sl - (e.clientX - d.x);
          el.scrollTop = d.st - (e.clientY - d.y);
        }}
        onPointerUp={() => {
          dragRef.current = null;
          setDragging(false);
        }}
        onPointerCancel={() => {
          dragRef.current = null;
          setDragging(false);
        }}
        tabIndex={0}
      >
        {loading && <div className="p-2 text-xs text-muted-foreground">Loading PDF…</div>}
        {error && <div className="p-2 text-xs text-red-400">PDF failed: {error}</div>}
        <div className="relative mx-auto flex w-fit flex-col" style={{ gap: PAGE_GAP }}>
          {dims.map((d, i) => {
            const n = i + 1;
            const rects = find.active ? find.pageRects.get(n) : undefined;
            return (
              <div key={n} className="relative">
                <canvas
                  ref={canvasRefFor(n)}
                  style={{ width: d.w * zoom, height: d.h * zoom }}
                  className="block rounded border border-border bg-white"
                />
                {/* Find highlights: page-relative rects measured from the text
                    layer; the current match is orange, the rest yellow. */}
                {rects?.map((r, ri) => (
                  <div
                    key={ri}
                    aria-hidden="true"
                    className={`pointer-events-none absolute rounded-sm ${r.matchIdx === find.current ? "bg-orange-500/60" : "bg-yellow-300/45"}`}
                    style={{ left: r.left, top: r.top, width: r.width, height: r.height }}
                  />
                ))}
                {/* Selectable text layer over the raster: transparent glyphs, visible selection. */}
                <div
                  ref={textRefFor(n)}
                  className="pdf-text-layer absolute left-0 top-0 overflow-hidden select-text"
                  aria-hidden={false}
                />
              </div>
            );
          })}
        </div>
      </div>
      <style>{`.pdf-text-layer span{color:transparent;}.pdf-text-layer span::selection{background:rgba(59,130,246,.35);}`}</style>
      {sel && <SelectionToolbar sel={sel} path={path} label={`p.${safe}`} projectRoot={projectRoot} projectHost={projectHost} onDone={clear} />}
    </div>
  );
}
