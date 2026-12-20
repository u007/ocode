// Chrome's device-mode preset list, shared by the chrome-mode viewport's
// picker and the touch/mobile flags it sends. The Go side (internal/browse/cdp)
// carries only the generic fields, so this is the ONE definition of a preset.
//
// Sizes are the CSS viewport Chrome emulates (not the panel size), in portrait.
// Rotating swaps width/height. The user agent is the mobile UA the device would
// really send, so sites that sniff it serve their mobile layout.

export interface DevicePreset {
  /** Stable id, persisted per surface. */
  id: string;
  /** Display name in the picker. */
  name: string;
  /** CSS viewport width/height in portrait. */
  w: number;
  h: number;
  /** Device pixel ratio. */
  dpr: number;
  /** The page sees a touch-capable mobile device (Emulation mobile flag). */
  mobile: boolean;
  /** navigator.platform the page should see. */
  platform: string;
  /** Mobile user agent; empty keeps the browser's own. */
  userAgent: string;
}

const IPHONE_UA =
  "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1";
const IPAD_UA =
  "Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1";
const ANDROID_UA =
  "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36";

function preset(id: string, name: string, w: number, h: number, dpr: number, platform: string, userAgent: string): DevicePreset {
  return { id, name, w, h, dpr, mobile: true, platform, userAgent };
}

/** Chrome's emulated devices, grouped by family in the picker. */
export const DEVICE_PRESETS: DevicePreset[] = [
  // Phones
  preset("iphone-se", "iPhone SE", 375, 667, 2, "iPhone", IPHONE_UA),
  preset("iphone-xr", "iPhone XR", 414, 896, 2, "iPhone", IPHONE_UA),
  preset("iphone-12-pro", "iPhone 12 Pro", 390, 844, 3, "iPhone", IPHONE_UA),
  preset("iphone-14-pro-max", "iPhone 14 Pro Max", 430, 932, 3, "iPhone", IPHONE_UA),
  preset("pixel-7", "Pixel 7", 412, 915, 2.625, "Linux armv8l", ANDROID_UA),
  preset("galaxy-s8-plus", "Galaxy S8+", 360, 740, 4, "Linux armv8l", ANDROID_UA),
  preset("galaxy-s20-ultra", "Galaxy S20 Ultra", 412, 915, 3.5, "Linux armv8l", ANDROID_UA),
  preset("galaxy-fold", "Galaxy Fold", 280, 653, 3, "Linux armv8l", ANDROID_UA),
  // Tablets
  preset("ipad-mini", "iPad Mini", 768, 1024, 2, "iPad", IPAD_UA),
  preset("ipad-air", "iPad Air", 820, 1180, 2, "iPad", IPAD_UA),
  preset("ipad-pro", "iPad Pro", 1024, 1366, 2, "iPad", IPAD_UA),
  preset("surface-pro-7", "Surface Pro 7", 912, 1368, 2, "Win32", ""),
  preset("surface-duo", "Surface Duo", 540, 720, 2.5, "Linux armv8l", ANDROID_UA),
  // Smart displays
  preset("nest-hub", "Nest Hub", 1024, 600, 2, "Linux armv8l", ANDROID_UA),
  preset("nest-hub-max", "Nest Hub Max", 1280, 800, 2, "Linux armv8l", ANDROID_UA),
];

/** Look up a preset by id; undefined for a stale persisted id. */
export function findDevicePreset(id: string | null | undefined): DevicePreset | undefined {
  if (!id) return undefined;
  return DEVICE_PRESETS.find((p) => p.id === id);
}

/** The wire payload for one preset at an orientation, or null to clear. */
export function devicePayload(p: DevicePreset, landscape: boolean): {
  w: number;
  h: number;
  dpr: number;
  mobile: boolean;
  screenW: number;
  screenH: number;
  orientation: "portrait" | "landscape";
  userAgent: string;
  platform: string;
} {
  return {
    w: landscape ? p.h : p.w,
    h: landscape ? p.w : p.h,
    dpr: p.dpr,
    mobile: p.mobile,
    screenW: landscape ? p.h : p.w,
    screenH: landscape ? p.w : p.h,
    orientation: landscape ? "landscape" : "portrait",
    userAgent: p.userAgent,
    platform: p.platform,
  };
}
