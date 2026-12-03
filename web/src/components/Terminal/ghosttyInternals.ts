import type { ITheme, Terminal } from "ghostty-web";
import type { CellAdjust } from "./terminalAppearance";
import { scaleCellMetrics } from "./terminalAppearance";

// The ONLY file allowed to touch private ghostty-web members.
//
// These helpers exist because ghostty-web has no public API for them yet. The package is pinned
// to the vendored fork tarball in `web/vendor/` (see web/package.json). Each helper validates the
// private shape with typeof checks and throws "ghostty-web internals changed: ..." when it is not
// what that build ships, so a dependency bump fails loudly at open() time instead of silently
// degrading (double clipboard writes, a window.open from the desktop webview, a find bar that
// selects the wrong rows, a second mouse reporter).

type Obj = Record<string, unknown>;

function isObj(v: unknown): v is Obj {
  return typeof v === "object" && v !== null;
}

function internal(term: Terminal, key: string): Obj {
  const v = (term as unknown as Obj)[key];
  if (!isObj(v)) {
    throw new Error(`ghostty-web internals changed: Terminal.${key} is not an object (is the terminal open?)`);
  }
  return v;
}

function selectionManager(term: Terminal): Obj {
  return internal(term, "selectionManager");
}

/** ghostty-web copies every mouse selection to the clipboard itself on mouseup/dblclick.
 *  ocode owns copy (dedupe against Cmd+C / Edit▸Copy, desktop native clipboard, selection
 *  snapshot), so that path is replaced by a no-op. Call after open(). */
export function disableBuiltinSelectionCopy(term: Terminal): void {
  const sm = selectionManager(term);
  if (typeof sm.copyToClipboard !== "function") {
    throw new Error("ghostty-web internals changed: SelectionManager.copyToClipboard is not a function");
  }
  sm.copyToClipboard = () => Promise.resolve();
}

/**
 * Stops ghostty-web's canvas `click` handler from collapsing a DRAG selection to
 * the word under the release cell.
 *
 * ghostty-web treats any canvas click with `event.detail === 2` as a double-click
 * and re-selects the word under the cursor (ghostty-web.js `attachEventListeners`).
 * A drag that starts within the double-click interval of an earlier click — a click
 * to focus, then a quick drag — arrives as `detail === 2` AFTER ocode's mouse-up
 * snapshot, so the phrase the user highlighted shrinks to one word. ocode owns
 * copy from the snapshot (selectionRangeRef), so the collapse must not happen.
 *
 * The tolerance applies to every multi-click (`detail >= 2`), not only to `detail === 2`:
 * a drag that the browser reports with a higher click count at release is still a drag,
 * and would otherwise be replaced by a whole-line selection. A genuine double- or
 * triple-click barely moves the pointer between press and release (a 1px trackpad
 * wobble is normal), so it keeps ghostty-web's own word/line selection; only a movement
 * beyond a small tolerance counts as a drag. Returns a disposer; call after open().
 */
export function disableBuiltinDragWordCollapse(term: Terminal): () => void {
  const renderer = term.renderer as unknown as Obj | undefined;
  if (!renderer || typeof renderer.getCanvas !== "function") {
    throw new Error("ghostty-web internals changed: renderer.getCanvas is not a function");
  }
  const canvas = renderer.getCanvas();
  if (!(canvas instanceof HTMLCanvasElement)) {
    throw new Error("ghostty-web internals changed: renderer.getCanvas() is not an HTMLCanvasElement");
  }
  // Movement at or below this many CSS pixels is a wobble, not a drag. A real
  // drag that collapses a phrase to a word moves whole cells (tens of px).
  const DRAG_TOLERANCE_PX = 4;
  let downX = 0;
  let downY = 0;
  const onDown = (e: MouseEvent) => {
    downX = e.clientX;
    downY = e.clientY;
  };
  const onClick = (e: MouseEvent) => {
    if (e.detail < 2) return;
    // The pointer moved beyond the wobble tolerance between press and release:
    // this is a drag, not a double-click. Keep ghostty-web from re-selecting one word.
    if (Math.abs(e.clientX - downX) > DRAG_TOLERANCE_PX || Math.abs(e.clientY - downY) > DRAG_TOLERANCE_PX) {
      e.stopImmediatePropagation();
    }
  };
  canvas.addEventListener("mousedown", onDown, true);
  canvas.addEventListener("click", onClick, true);
  return () => {
    canvas.removeEventListener("mousedown", onDown, true);
    canvas.removeEventListener("click", onClick, true);
  };
}

/** Removes the OSC 8 + URL providers open() registered (they window.open on ctrl/cmd-click,
 *  which must never happen inside the desktop webview). Call after open(), before registering ours. */
export function clearBuiltinLinkProviders(term: Terminal): void {
  const detector = internal(term, "linkDetector");
  const providers = detector.providers;
  if (!Array.isArray(providers)) {
    throw new Error("ghostty-web internals changed: LinkDetector.providers is not an array");
  }
  for (const p of providers) {
    if (isObj(p) && typeof p.dispose === "function") p.dispose();
  }
  providers.length = 0;
  // Drop links cached from the providers just removed.
  if (typeof detector.invalidateCache !== "function") {
    throw new Error("ghostty-web internals changed: LinkDetector.invalidateCache is not a function");
  }
  detector.invalidateCache();
}

/** The vendored ghostty-web build reports the mouse itself (press/release/motion/wheel listeners on
 *  the host). ocode's terminalMouse.ts owns reporting (focus events, shift/alt selection escape,
 *  one wheel report per event, release outside the host), so the library's listeners are removed.
 *  Call after open(). */
export function disableBuiltinMouseReporting(term: Terminal): void {
  const ih = internal(term, "inputHandler");
  const container = ih.container;
  if (!(container instanceof EventTarget)) {
    throw new Error("ghostty-web internals changed: InputHandler.container is not an EventTarget");
  }
  const pairs = [
    ["mousedownListener", "mousedown"],
    ["mouseupListener", "mouseup"],
    ["mousemoveListener", "mousemove"],
    ["wheelListener", "wheel"],
  ] as const;
  for (const [field, type] of pairs) {
    const fn = ih[field];
    if (typeof fn !== "function") {
      throw new Error(`ghostty-web internals changed: InputHandler.${field} is not a function (is the terminal open?)`);
    }
    container.removeEventListener(type, fn as EventListener);
    // Nulled so the library's own dispose() skips the removal it would otherwise repeat.
    ih[field] = null;
  }
}

interface AbsPos {
  col: number;
  absoluteRow: number;
}

function isAbsPos(v: unknown): v is AbsPos {
  return isObj(v) && typeof v.col === "number" && typeof v.absoluteRow === "number";
}

/** Sets the selection in ABSOLUTE buffer coordinates (0-based, inclusive). Terminal.select()
 *  is viewport-relative and mis-computes when scrollback exists, so the find bar uses this. */
export function setSelectionAbsolute(
  term: Terminal,
  startCol: number,
  startAbsRow: number,
  endCol: number,
  endAbsRow: number,
): void {
  const sm = selectionManager(term);
  const dirty = sm.dirtySelectionRows;
  if (!(dirty instanceof Set)) {
    throw new Error("ghostty-web internals changed: SelectionManager.dirtySelectionRows is not a Set");
  }
  const emitter = sm.selectionChangedEmitter;
  if (!isObj(emitter) || typeof emitter.fire !== "function") {
    throw new Error("ghostty-web internals changed: SelectionManager.selectionChangedEmitter.fire is not a function");
  }
  if (!("selectionStart" in sm) || !("selectionEnd" in sm)) {
    throw new Error("ghostty-web internals changed: SelectionManager.selectionStart/selectionEnd are missing");
  }
  if (typeof sm.requestRender !== "function") {
    throw new Error("ghostty-web internals changed: SelectionManager.requestRender is not a function");
  }

  // The renderer only repaints rows flagged dirty: flag the old selection's rows (to un-paint
  // them) and the new ones.
  if (isAbsPos(sm.selectionStart) && isAbsPos(sm.selectionEnd)) {
    const lo = Math.min(sm.selectionStart.absoluteRow, sm.selectionEnd.absoluteRow);
    const hi = Math.max(sm.selectionStart.absoluteRow, sm.selectionEnd.absoluteRow);
    for (let r = lo; r <= hi; r++) dirty.add(r);
  }
  for (let r = Math.min(startAbsRow, endAbsRow); r <= Math.max(startAbsRow, endAbsRow); r++) dirty.add(r);

  sm.selectionStart = { col: startCol, absoluteRow: startAbsRow } satisfies AbsPos;
  sm.selectionEnd = { col: endCol, absoluteRow: endAbsRow } satisfies AbsPos;
  sm.requestRender();
  emitter.fire();
}

/** A selection range in ABSOLUTE buffer coordinates, ordered so `start` is the earlier cell. */
export interface AbsoluteSelectionRange {
  start: AbsPos;
  end: AbsPos;
}

/**
 * The live selection's range in absolute buffer coordinates, or undefined when there is no
 * selection. Unlike `Terminal.getSelectionPosition()`, which is viewport-relative (clamped when
 * partly visible, undefined when off screen), this range does not move when the viewport scrolls
 * or the buffer is rewritten, so it stays comparable across time. Call only after checking the
 * live text: ghostty-web also sets start/end on a bare mousedown, before any text is selected.
 */
export function getSelectionRangeAbsolute(term: Terminal): AbsoluteSelectionRange | undefined {
  const sm = selectionManager(term);
  if (!("selectionStart" in sm) || !("selectionEnd" in sm)) {
    throw new Error("ghostty-web internals changed: SelectionManager.selectionStart/selectionEnd are missing");
  }
  const { selectionStart: a, selectionEnd: b } = sm;
  if (a === null || b === null) return undefined;
  if (!isAbsPos(a) || !isAbsPos(b)) {
    throw new Error("ghostty-web internals changed: SelectionManager.selectionStart/selectionEnd are not {col, absoluteRow}");
  }
  const aFirst = a.absoluteRow < b.absoluteRow || (a.absoluteRow === b.absoluteRow && a.col <= b.col);
  const first = aFirst ? a : b;
  const last = aFirst ? b : a;
  return { start: { col: first.col, absoluteRow: first.absoluteRow }, end: { col: last.col, absoluteRow: last.absoluteRow } };
}

/**
 * Applies Ghostty-style cell-size deltas (adjust-cell-width/-height) to an OPEN
 * terminal.
 *
 * ghostty-web has no such option: the cell is whatever the font measures. The
 * renderer's metrics are the only lever, and FitAddon/mouse reporting/selection
 * all read them, so scaling them keeps every coordinate system consistent.
 *
 * `remeasureFont()` first is load-bearing: it restores the NATURAL metrics for
 * the current font, so calling this twice does not compound the delta (which is
 * exactly what would happen after a font-size change).
 */
export function applyCellAdjust(
  term: Terminal,
  widthAdjust: CellAdjust | undefined,
  heightAdjust: CellAdjust | undefined,
): void {
  const renderer = term.renderer;
  // No renderer means open() has not run (or the terminal is disposed): nothing
  // to adjust, and no internals contract to check.
  if (!renderer) return;
  const raw = renderer as unknown as Obj & { remeasureFont?: unknown; metrics?: unknown };
  if (typeof raw.remeasureFont !== "function") {
    throw new Error("ghostty-web internals changed: CanvasRenderer.remeasureFont is not a function");
  }
  raw.remeasureFont();
  raw.metrics = scaleCellMetrics(renderer.getMetrics(), widthAdjust, heightAdjust);
  // Re-sizes the canvas from the new metrics (its own width/height math), then
  // repaints: a metrics change alone leaves a stale, wrongly-spaced frame.
  renderer.resize(term.cols, term.rows);
  redrawTerminal(term);
}

/** Stops the render loop of a terminal whose panel is hidden. A `display: none` canvas still
 *  gets a full frame per rAF tick, which is wasted work on the one UI thread. No-op when already
 *  paused. Pair with resumeRenderLoop. */
export function pauseRenderLoop(term: Terminal): void {
  const renderer = term.renderer;
  if (!renderer) return;
  const raw = term as unknown as Obj;
  const id = raw.animationFrameId;
  if (id === undefined) return;
  if (typeof id !== "number") {
    throw new Error("ghostty-web internals changed: Terminal.animationFrameId is not a number or undefined");
  }
  cancelAnimationFrame(id);
  raw.animationFrameId = undefined;
}

/** Restarts a paused render loop (a no-op when already running) and repaints the whole viewport,
 *  because the canvas went stale while the loop was stopped. Call when the panel becomes active. */
export function resumeRenderLoop(term: Terminal): void {
  const renderer = term.renderer;
  if (!renderer) return;
  const raw = term as unknown as Obj;
  const start = raw.startRenderLoop;
  if (typeof start !== "function") {
    throw new Error("ghostty-web internals changed: Terminal.startRenderLoop is not a function");
  }
  start.call(term);
  redrawTerminal(term);
}

/** Repaints the whole viewport. Needed after any metrics/theme change, because
 *  the render loop only repaints rows the wasm buffer reports as dirty. */
export function redrawTerminal(term: Terminal): void {
  const renderer = term.renderer;
  const buffer = term.wasmTerm;
  if (!renderer || !buffer) return;
  type Renderable = Parameters<typeof renderer.render>[0];
  renderer.render(buffer as unknown as Renderable, true, term.viewportY, term);
}

/** Re-asserts the canvas from the terminal's CURRENT geometry and repaints the
 *  whole viewport.
 *
 *  `FitAddon.fit()` is a no-op when the proposed cols/rows equal the current
 *  ones, so it cannot repair a canvas whose backing store went stale while the
 *  tab was hidden (an ancestor `display: none`; WKWebView in the desktop shell
 *  is the reported case). The render loop only repaints rows the wasm buffer
 *  flags as dirty, so a lost/descaled backing store stays broken until
 *  something re-creates the canvas — which is what a window resize does, and why
 *  resizing "fixes" it for the user. `CanvasRenderer.resize` is the only
 *  ghostty-web entry point that re-creates the backing store and re-applies the
 *  device-pixel transform, so both are restored by calling it here.
 *
 *  Call on activation only (one canvas allocate + one full-frame repaint), never
 *  from the ResizeObserver path. */
export function resyncTerminalViewport(term: Terminal): void {
  const renderer = term.renderer;
  // No renderer means open() has not run (or the terminal is disposed).
  if (!renderer) return;
  // Without a buffer the redraw would repaint nothing, so resizing first would
  // only blank the canvas.
  if (!term.wasmTerm) return;
  if (typeof renderer.resize !== "function") {
    throw new Error("ghostty-web internals changed: CanvasRenderer.resize is not a function");
  }
  renderer.resize(term.cols, term.rows);
  redrawTerminal(term);
}

/**
 * Applies a theme to an OPEN terminal.
 *
 * Two things must happen: the renderer's colours (immediate) and
 * `options.theme`, which is what `reset()` feeds to the wasm terminal's
 * palette. The wasm palette is fixed at construction, so the CALLER must
 * rebuild the terminal after this (serialize -> reset -> replay): updating only
 * the renderer leaves ANSI-coloured cells on the old palette.
 *
 * The assignment deliberately silences ghostty-web's own
 * "theme changes after open() are not yet fully supported" warning: it is true
 * of ghostty-web's handler, which does nothing, and false of this path, which
 * rebuilds the terminal. Suppression is synchronous and scoped to the setter.
 */
export function applyTerminalTheme(term: Terminal, theme: ITheme): void {
  if (!term.renderer) return;
  term.renderer.setTheme(theme);
  const previousWarn = console.warn;
  console.warn = () => {};
  try {
    (term.options as unknown as { theme: ITheme }).theme = theme;
  } finally {
    console.warn = previousWarn;
  }
}

/** The theme currently in effect, read back from the renderer (which merges
 *  every value onto ghostty-web's defaults). */
export function currentTerminalTheme(term: Terminal): ITheme | undefined {
  const renderer = term.renderer as unknown as Obj | undefined;
  if (!renderer || !isObj(renderer.theme)) return undefined;
  return renderer.theme as ITheme;
}
