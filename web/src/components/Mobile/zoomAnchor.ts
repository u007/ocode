/**
 * Scroll offsets that keep the content point under the pointer fixed while the
 * mirror canvas is rescaled from `fromZoom` to `toZoom`.
 *
 * `x`/`y` are the pointer offset inside the scroll container; `scrollLeft` and
 * `scrollTop` are the container's offsets BEFORE the resize. The canvas scales
 * linearly with zoom, so the content point at `scroll + pointer` moves to
 * `(scroll + pointer) * toZoom / fromZoom`; the new scroll puts it back under
 * the pointer. The browser clamps the result to the new scrollable range.
 */
export interface ZoomAnchor {
  x: number;
  y: number;
  scrollLeft: number;
  scrollTop: number;
  fromZoom: number;
  toZoom: number;
}

export function zoomAnchorScroll(anchor: ZoomAnchor): { left: number; top: number } {
  const { x, y, scrollLeft, scrollTop, fromZoom, toZoom } = anchor;
  // A zoom that is not a positive finite number has no defined ratio: keep the scroll.
  if (!(Number.isFinite(fromZoom) && fromZoom > 0) || !Number.isFinite(toZoom)) {
    return { left: scrollLeft, top: scrollTop };
  }
  const ratio = toZoom / fromZoom;
  return {
    left: (scrollLeft + x) * ratio - x,
    top: (scrollTop + y) * ratio - y,
  };
}
