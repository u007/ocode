/**
 * Mobile screen-mirror API + WebSocket contract (m4 server routes in
 * internal/server/handler_mobile.go will implement these paths).
 *
 * Kept in one module with exported types so a later backend-contract change
 * only has to edit this file. Shapes are exact per brief m2:
 *  - GET    /api/mobile/devices
 *  - POST   /api/mobile/sessions            { serial }
 *  - DELETE /api/mobile/sessions/{id}
 *  - GET    /api/mobile/sessions/{id}/state (optional read; WS sends video_meta)
 *  - WS     /api/mobile/sessions/{id}/stream
 *     binary = one scrcpy media packet (12-byte header + payload)
 *     text   = JSON server messages / JSON client control messages
 */
import { apiWsPath, authToken, fetchJSON, isRemoteSession } from "./client";

export type MobileDeviceState = "device" | "unauthorized" | "offline" | "unknown";

export interface MobileDevice {
  serial: string;
  state: MobileDeviceState;
  model?: string;
  product?: string;
  device?: string;
  usb?: boolean;
}

export interface MobileDevicesResponse {
  devices: MobileDevice[];
}

export interface MobileStartSessionRequest {
  serial: string;
}

export interface MobileStartSessionResponse {
  session_id: string;
}

export interface MobileSessionState {
  session_id: string;
  serial: string;
  width: number;
  height: number;
  codec: string;
  active: boolean;
  error?: string;
}

export interface MobileVideoMetaMessage {
  type: "video_meta";
  codec: string;
  width: number;
  height: number;
  sessionCount?: number;
  clientResized?: boolean;
}

export interface MobileErrorServerMessage {
  type: "error";
  message: string;
}

export interface MobileClosedServerMessage {
  type: "closed";
  reason: string;
}

/** Phone audio availability. Audio frames are PCM s16le stereo at 48 kHz. */
export interface MobileAudioStatusMessage {
  type: "audio_status";
  available: boolean;
  sampleRate?: number;
  channels?: number;
  message?: string;
}

export type MobileServerTextMessage =
  | MobileVideoMetaMessage
  | MobileErrorServerMessage
  | MobileClosedServerMessage
  | MobileAudioStatusMessage;

// scrcpy v5.2 touch actions: Android MotionEvent DOWN=0, UP=1, MOVE=2.
// The server adds ACTION_POINTER_* itself for multi-touch.
export const MOBILE_TOUCH_DOWN = 0 as const;
export const MOBILE_TOUCH_UP = 1 as const;
export const MOBILE_TOUCH_MOVE = 2 as const;
export type MobileTouchAction =
  | typeof MOBILE_TOUCH_DOWN
  | typeof MOBILE_TOUCH_UP
  | typeof MOBILE_TOUCH_MOVE;

export interface MobileTouchMessage {
  type: "touch";
  action: MobileTouchAction;
  pointerId: number;
  x: number;
  y: number;
  screenWidth: number;
  screenHeight: number;
  pressure: number;
}

export interface MobileScrollMessage {
  type: "scroll";
  x: number;
  y: number;
  screenWidth: number;
  screenHeight: number;
  hScroll: number;
  vScroll: number;
  buttons?: number;
}

export interface MobileKeycodeMessage {
  type: "keycode";
  action: 0 | 1;
  keycode: number;
  repeat?: number;
  metaState?: number;
}

export interface MobileTextMessage {
  type: "text";
  text: string;
}

export interface MobileBackOrScreenOnMessage {
  type: "back_or_screen_on";
  action: 0 | 1;
}

export interface MobilePanelMessage {
  type: "panel";
  panel: "notifications" | "settings";
}

export interface MobileCollapsePanelsMessage {
  type: "collapse_panels";
}

export interface MobileSetPowerMessage {
  type: "set_power";
  on: boolean;
}

export interface MobileRotateMessage {
  type: "rotate";
}

export interface MobileResetVideoMessage {
  type: "reset_video";
}

export type MobileClientMessage =
  | MobileTouchMessage
  | MobileScrollMessage
  | MobileKeycodeMessage
  | MobileTextMessage
  | MobileBackOrScreenOnMessage
  | MobilePanelMessage
  | MobileCollapsePanelsMessage
  | MobileSetPowerMessage
  | MobileRotateMessage
  | MobileResetVideoMessage;

export function listMobileDevices(): Promise<MobileDevicesResponse> {
  return fetchJSON<MobileDevicesResponse>("/api/mobile/devices");
}

export function startMobileSession(
  req: MobileStartSessionRequest,
): Promise<MobileStartSessionResponse> {
  return fetchJSON<MobileStartSessionResponse>("/api/mobile/sessions", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export function stopMobileSession(sessionId: string): Promise<Record<string, never>> {
  return fetchJSON<Record<string, never>>(
    `/api/mobile/sessions/${encodeURIComponent(sessionId)}`,
    { method: "DELETE" },
  );
}

export function getMobileSessionState(sessionId: string): Promise<MobileSessionState> {
  return fetchJSON<MobileSessionState>(
    `/api/mobile/sessions/${encodeURIComponent(sessionId)}/state`,
  );
}

export function mobileStreamPath(sessionId: string): string {
  const token = authToken();
  const query = token && !isRemoteSession() ? `?token=${encodeURIComponent(token)}` : "";
  return apiWsPath(`/api/mobile/sessions/${encodeURIComponent(sessionId)}/stream${query}`);
}
