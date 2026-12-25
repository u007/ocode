import {
  MOBILE_TOUCH_DOWN,
  MOBILE_TOUCH_MOVE,
  MOBILE_TOUCH_UP,
  type MobileBackOrScreenOnMessage,
  MobileClientMessage,
  MobileCollapsePanelsMessage,
  MobileKeycodeMessage,
  MobilePanelMessage,
  MobileResetVideoMessage,
  type MobileRotateMessage,
  type MobileScrollMessage,
  type MobileSetPowerMessage,
  type MobileTextMessage,
  type MobileTouchAction,
  type MobileTouchMessage,
} from "@/api/mobile";

/** Android keycodes used by the mirror toolbar. */
export const ANDROID_KEYCODE = {
  HOME: 3,
  BACK: 4,
  APP_SWITCH: 187,
} as const;

export function buildTouchMessage(
  action: MobileTouchAction,
  pointerId: number,
  x: number,
  y: number,
  screenWidth: number,
  screenHeight: number,
  pressure?: number,
): MobileTouchMessage {
  return {
    type: "touch",
    action,
    pointerId,
    x,
    y,
    screenWidth,
    screenHeight,
    // scrcpy pressure is 1.0 for DOWN/MOVE and 0 for UP; send it explicitly.
    pressure: action === MOBILE_TOUCH_UP ? 0 : (pressure ?? 1),
  };
}

export function buildTouchDown(
  pointerId: number,
  x: number,
  y: number,
  screenWidth: number,
  screenHeight: number,
  pressure?: number,
): MobileTouchMessage {
  return buildTouchMessage(
    MOBILE_TOUCH_DOWN,
    pointerId,
    x,
    y,
    screenWidth,
    screenHeight,
    pressure,
  );
}

export function buildTouchMove(
  pointerId: number,
  x: number,
  y: number,
  screenWidth: number,
  screenHeight: number,
  pressure?: number,
): MobileTouchMessage {
  return buildTouchMessage(
    MOBILE_TOUCH_MOVE,
    pointerId,
    x,
    y,
    screenWidth,
    screenHeight,
    pressure,
  );
}

export function buildTouchUp(
  pointerId: number,
  x: number,
  y: number,
  screenWidth: number,
  screenHeight: number,
): MobileTouchMessage {
  return buildTouchMessage(
    MOBILE_TOUCH_UP,
    pointerId,
    x,
    y,
    screenWidth,
    screenHeight,
    0,
  );
}

/**
 * Normalize a pixel wheel/trackpad delta to scrcpy's -1..1 scroll range.
 * One wheel notch (~100 CSS px) maps to a full unit.
 * shortcut: wheel delta is treated as ~100px/notch; revisit if trackpads need
 * finer raw fractions.
 */
export function normalizeScrollDelta(delta: number): number {
  if (!Number.isFinite(delta) || delta === 0) return 0;
  const scaled = delta / 100;
  return Math.max(-1, Math.min(1, scaled));
}

/**
 * Build a scroll message. Per contract, x/y are the screen centre and
 * hScroll/vScroll are the normalized deltas (-1..1).
 */
export function buildScrollMessage(
  deltaX: number,
  deltaY: number,
  screenWidth: number,
  screenHeight: number,
  buttons?: number,
): MobileScrollMessage {
  const msg: MobileScrollMessage = {
    type: "scroll",
    x: Math.floor(screenWidth / 2),
    y: Math.floor(screenHeight / 2),
    screenWidth,
    screenHeight,
    hScroll: normalizeScrollDelta(deltaX),
    // DOM wheel down is positive deltaY, while Android's scroll direction is
    // the opposite (positive vScroll scrolls toward the top).
    vScroll: normalizeScrollDelta(-deltaY),
  };
  if (buttons !== undefined) msg.buttons = buttons;
  return msg;
}

export function buildKeycodeMessage(
  action: 0 | 1,
  keycode: number,
  repeat?: number,
  metaState?: number,
): MobileKeycodeMessage {
  const msg: MobileKeycodeMessage = { type: "keycode", action, keycode };
  if (repeat !== undefined) msg.repeat = repeat;
  if (metaState !== undefined) msg.metaState = metaState;
  return msg;
}

/** Down + up pair for a toolbar key press (Back/Home/Recents). */
export function keyPressMessages(keycode: number): MobileKeycodeMessage[] {
  return [buildKeycodeMessage(0, keycode), buildKeycodeMessage(1, keycode)];
}

export function buildTextMessage(text: string): MobileTextMessage {
  return { type: "text", text };
}

export const MOBILE_TEXT_MAX_BYTES = 300;

/** Split text into UTF-8 chunks that each fit the server's 300-byte inject cap. */
export function splitTextChunks(text: string, maxBytes = MOBILE_TEXT_MAX_BYTES): string[] {
  if (!text) return [];
  const encoder = new TextEncoder();
  const chunks: string[] = [];
  let current = "";
  let bytes = 0;
  for (const rune of text) {
    const size = encoder.encode(rune).length;
    if (bytes + size > maxBytes && current) {
      chunks.push(current);
      current = "";
      bytes = 0;
    }
    current += rune;
    bytes += size;
  }
  if (current) chunks.push(current);
  return chunks;
}

export function buildBackOrScreenOnMessage(action: 0 | 1): MobileBackOrScreenOnMessage {
  return { type: "back_or_screen_on", action };
}

export function buildPanelMessage(panel: "notifications" | "settings"): MobilePanelMessage {
  return { type: "panel", panel };
}

export function buildCollapsePanelsMessage(): MobileCollapsePanelsMessage {
  return { type: "collapse_panels" };
}

export function buildSetPowerMessage(on: boolean): MobileSetPowerMessage {
  return { type: "set_power", on };
}

export function buildRotateMessage(): MobileRotateMessage {
  return { type: "rotate" };
}

export function buildResetVideoMessage(): MobileResetVideoMessage {
  return { type: "reset_video" };
}

export function encodeClientMessage(msg: MobileClientMessage): string {
  return JSON.stringify(msg);
}
