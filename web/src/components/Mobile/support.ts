export interface MobileSupportResult {
  supported: boolean;
  /** "insecure" when WebCodecs exists but the origin is not a secure context. */
  reason: "insecure" | "no-webcodecs" | null;
  message: string;
}

type SupportWindow = Pick<Window, "isSecureContext" | "location"> & {
  VideoDecoder?: unknown;
  EncodedVideoChunk?: unknown;
};

function isLoopbackHost(hostname: string): boolean {
  return (
    hostname === "localhost" ||
    hostname === "127.0.0.1" ||
    hostname === "[::1]" ||
    hostname === "::1"
  );
}

function isSecureOrigin(win: SupportWindow): boolean {
  if (typeof win.isSecureContext === "boolean") return win.isSecureContext;
  const loc = win.location;
  return loc.protocol === "https:" || isLoopbackHost(loc.hostname);
}

/**
 * Explicit support check for the Mobile view. Reports unsupported rather than
 * rendering a dead canvas: WebCodecs (VideoDecoder + EncodedVideoChunk) requires
 * a secure context, so plain HTTP on a non-localhost origin is an explicit state.
 */
export function detectMobileSupport(win: SupportWindow = window as unknown as SupportWindow): MobileSupportResult {
  if (!isSecureOrigin(win)) {
    return {
      supported: false,
      reason: "insecure",
      message:
        "Screen mirroring needs a secure context (HTTPS or localhost) for WebCodecs video decoding.",
    };
  }
  if (typeof win.VideoDecoder !== "function" || typeof win.EncodedVideoChunk !== "function") {
    return {
      supported: false,
      reason: "no-webcodecs",
      message: "This browser does not support WebCodecs (VideoDecoder/EncodedVideoChunk).",
    };
  }
  return { supported: true, reason: null, message: "" };
}
