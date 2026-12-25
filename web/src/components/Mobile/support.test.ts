import { describe, expect, it } from "vitest";
import { detectMobileSupport } from "./support";

function win(overrides: {
  isSecureContext?: boolean;
  protocol?: string;
  hostname?: string;
  VideoDecoder?: unknown;
  EncodedVideoChunk?: unknown;
}) {
  return {
    isSecureContext: overrides.isSecureContext ?? true,
    location: {
      protocol: overrides.protocol ?? "https:",
      hostname: overrides.hostname ?? "example.com",
    },
    VideoDecoder:
      "VideoDecoder" in overrides ? overrides.VideoDecoder : function VideoDecoder() {},
    EncodedVideoChunk:
      "EncodedVideoChunk" in overrides
        ? overrides.EncodedVideoChunk
        : function EncodedVideoChunk() {},
  } as unknown as Parameters<typeof detectMobileSupport>[0];
}

describe("detectMobileSupport", () => {
  it("reports supported when secure context + WebCodecs exist", () => {
    const res = detectMobileSupport(win({}));
    expect(res).toMatchObject({ supported: true, reason: null });
  });

  it("reports the insecure state on plain HTTP non-localhost (even with WebCodecs)", () => {
    const res = detectMobileSupport(
      win({ isSecureContext: false, protocol: "http:", hostname: "192.168.1.20" }),
    );
    expect(res.supported).toBe(false);
    expect(res.reason).toBe("insecure");
    expect(res.message).toMatch(/secure context/i);
  });

  it("treats localhost loopback as secure when isSecureContext is absent", () => {
    const res = detectMobileSupport(
      win({ isSecureContext: undefined, protocol: "http:", hostname: "localhost" }),
    );
    expect(res.supported).toBe(true);
  });

  it("reports missing WebCodecs explicitly", () => {
    const noDecoder = detectMobileSupport(win({ VideoDecoder: undefined }));
    expect(noDecoder.supported).toBe(false);
    expect(noDecoder.reason).toBe("no-webcodecs");
    const noChunk = detectMobileSupport(win({ EncodedVideoChunk: undefined }));
    expect(noChunk.supported).toBe(false);
    expect(noChunk.reason).toBe("no-webcodecs");
  });
});
