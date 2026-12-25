import type { MobileTouchMessage } from "@/api/mobile";
import { buildTouchDown, buildTouchMove, buildTouchUp } from "./control";
import type { FramePoint } from "./pointer";

export interface TouchScreenSize {
  width: number;
  height: number;
}

interface ActivePointer {
  /** Stable numeric id sent to the server for this browser pointer. */
  pointerId: number;
  x: number;
  y: number;
  screenWidth: number;
  screenHeight: number;
}

/**
 * Pure pointer transition state machine (browser pointerId -> scrcpy touch
 * action). Emits via the injected callback so tests can assert exact control
 * JSON without a DOM or WebSocket.
 *
 * - down/move reject a null point (stale/unknown frame size) and emit nothing.
 * - move/up always send the CURRENT screen size passed by the caller.
 * - up/cancel/releaseAll ALWAYS emit UP for an active pointer, falling back to
 *   its last known coords/size when mapping fails, so the server never keeps a
 *   finger pressed after a lost pointer or disconnect.
 */
export class PointerTransition {
  private readonly active = new Map<number, ActivePointer>();
  private nextPointerId = 1;
  private readonly onMessage: (msg: MobileTouchMessage) => void;

  constructor(onMessage: (msg: MobileTouchMessage) => void) {
    this.onMessage = onMessage;
  }

  down(
    browserPointerId: number,
    point: FramePoint | null,
    screen: TouchScreenSize,
  ): boolean {
    if (!point) return false;
    if (this.active.has(browserPointerId)) return false;
    if (screen.width <= 0 || screen.height <= 0) return false;
    const pointerId = this.nextPointerId++;
    this.active.set(browserPointerId, {
      pointerId,
      x: point.x,
      y: point.y,
      screenWidth: screen.width,
      screenHeight: screen.height,
    });
    this.onMessage(buildTouchDown(pointerId, point.x, point.y, screen.width, screen.height));
    return true;
  }

  move(
    browserPointerId: number,
    point: FramePoint | null,
    screen: TouchScreenSize,
  ): boolean {
    const state = this.active.get(browserPointerId);
    if (!state || !point) return false;
    if (screen.width <= 0 || screen.height <= 0) return false;
    state.x = point.x;
    state.y = point.y;
    state.screenWidth = screen.width;
    state.screenHeight = screen.height;
    this.onMessage(buildTouchMove(state.pointerId, point.x, point.y, screen.width, screen.height));
    return true;
  }

  up(
    browserPointerId: number,
    point: FramePoint | null,
    screen: TouchScreenSize,
  ): boolean {
    const state = this.active.get(browserPointerId);
    if (!state) return false;
    this.active.delete(browserPointerId);
    if (point && screen.width > 0 && screen.height > 0) {
      this.onMessage(buildTouchUp(state.pointerId, point.x, point.y, screen.width, screen.height));
    } else {
      this.onMessage(
        buildTouchUp(state.pointerId, state.x, state.y, state.screenWidth, state.screenHeight),
      );
    }
    return true;
  }

  cancel(browserPointerId: number): boolean {
    const state = this.active.get(browserPointerId);
    if (!state) return false;
    this.active.delete(browserPointerId);
    this.onMessage(
      buildTouchUp(state.pointerId, state.x, state.y, state.screenWidth, state.screenHeight),
    );
    return true;
  }

  /** Emit UP for every active pointer and clear state. Returns the count. */
  releaseAll(): number {
    let count = 0;
    for (const state of this.active.values()) {
      this.onMessage(
        buildTouchUp(state.pointerId, state.x, state.y, state.screenWidth, state.screenHeight),
      );
      count++;
    }
    this.active.clear();
    return count;
  }

  activeCount(): number {
    return this.active.size;
  }

  isActive(browserPointerId: number): boolean {
    return this.active.has(browserPointerId);
  }
}
