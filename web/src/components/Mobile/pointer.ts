export interface RectLike {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface FramePoint {
  x: number;
  y: number;
}

export interface FittedVideoRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

/**
 * Contain-fit a frame inside a box, centered. Dimensions are CSS pixels,
 * so devicePixelRatio never enters the mapping (canvas backing scale applies
 * only when drawing).
 */
export function fitVideoRect(
  containerWidth: number,
  containerHeight: number,
  frameWidth: number,
  frameHeight: number,
): FittedVideoRect | null {
  if (
    containerWidth <= 0 ||
    containerHeight <= 0 ||
    frameWidth <= 0 ||
    frameHeight <= 0
  ) {
    return null;
  }
  const scale = Math.min(containerWidth / frameWidth, containerHeight / frameHeight);
  const width = frameWidth * scale;
  const height = frameHeight * scale;
  return {
    left: (containerWidth - width) / 2,
    top: (containerHeight - height) / 2,
    width,
    height,
  };
}

/**
 * Map a CSS client point to the current video frame coordinates using the
 * rendered (letterboxed) video rect, clamped to [0, frameWidth-1] x
 * [0, frameHeight-1]. Returns null when sizes are stale/unknown (zero or
 * negative) so the caller drops the event instead of sending bogus coords.
 */
export function mapClientToFrame(
  clientX: number,
  clientY: number,
  containerRect: RectLike,
  frameWidth: number,
  frameHeight: number,
): FramePoint | null {
  if (frameWidth <= 0 || frameHeight <= 0) return null;
  const fitted = fitVideoRect(
    containerRect.width,
    containerRect.height,
    frameWidth,
    frameHeight,
  );
  if (!fitted) return null;
  const localX = clientX - containerRect.left - fitted.left;
  const localY = clientY - containerRect.top - fitted.top;
  const rawX = Math.floor((localX / fitted.width) * frameWidth);
  const rawY = Math.floor((localY / fitted.height) * frameHeight);
  return {
    x: clamp(rawX, 0, frameWidth - 1),
    y: clamp(rawY, 0, frameHeight - 1),
  };
}

function clamp(v: number, min: number, max: number): number {
  if (v < min) return min;
  if (v > max) return max;
  return v;
}
