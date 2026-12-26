import { describe, expect, it } from "vitest";
import {
  buildAvcC,
  buildDecoderCandidates,
  containsNalType,
  encodeMediaPacket,
  extractSpsPps,
  hasAnnexBStart,
  isMobileAudioFrame,
  joinAnnexB,
  parseMediaPacket,
  pickFirstSupported,
  splitAnnexB,
  spsToCodecString,
} from "./decode";

// Minimal NAL bodies: SPS with 0x67 (type 7), profile 0x64, compat 0x00, level 0x0a.
const SPS = new Uint8Array([0x67, 0x64, 0x00, 0x0a, 0xac, 0xd9]);
const PPS = new Uint8Array([0x68, 0xee, 0x3c, 0x80]);
const IDR = new Uint8Array([0x65, 0x88, 0x84, 0x00]);
const DELTA = new Uint8Array([0x41, 0x9a, 0x01]);

describe("isMobileAudioFrame", () => {
  it("flags bit-63 audio frames and never a video media header", () => {
    // Audio: bit 63 set, PTS 42, 4-byte PCM payload (server encodeMobileAudioPacket).
    const audio = new Uint8Array(12 + 4);
    const view = new DataView(audio.buffer);
    view.setBigUint64(0, (1n << 63n) | 42n);
    view.setUint32(8, 4);
    expect(isMobileAudioFrame(audio)).toBe(true);

    // Video keyframe built by the existing helper: first byte stays below 0x80.
    const video = encodeMediaPacket({ key: true, payload: IDR });
    expect(isMobileAudioFrame(video)).toBe(false);
    expect(isMobileAudioFrame(new Uint8Array(0))).toBe(false);
  });
});

function annexB(...nals: Uint8Array[]): Uint8Array {
  const sc = [0, 0, 0, 1];
  const parts: number[] = [];
  for (const nal of nals) {
    parts.push(...sc, ...nal);
  }
  return new Uint8Array(parts);
}

describe("parseMediaPacket", () => {
  it("parses pts, flags and payload from the 12-byte header", () => {
    const payload = annexB(SPS, PPS);
    const bytes = encodeMediaPacket({ pts: 123456, isConfig: true, payload });
    const packet = parseMediaPacket(bytes);
    expect(packet.pts).toBe(123456);
    expect(packet.isConfig).toBe(true);
    expect(packet.key).toBe(false);
    expect(Array.from(packet.payload)).toEqual(Array.from(payload));
  });

  it("parses keyframe flag and accepts ArrayBuffer input", () => {
    const payload = annexB(IDR);
    const bytes = encodeMediaPacket({ pts: 42, key: true, payload });
    const packet = parseMediaPacket(bytes.buffer as ArrayBuffer);
    expect(packet).toMatchObject({ pts: 42, isConfig: false, key: true });
  });

  it("rejects short headers and size mismatches loudly", () => {
    expect(() => parseMediaPacket(new Uint8Array(8))).toThrow(/too short/);
    const bytes = encodeMediaPacket({ pts: 1, payload: new Uint8Array([1, 2, 3]) });
    // Claim more payload than present.
    new DataView(bytes.buffer).setUint32(8, 99);
    expect(() => parseMediaPacket(bytes)).toThrow(/size mismatch/);
  });
});

describe("Annex B / SPS/PPS helpers", () => {
  it("detects Annex B start codes (3 or 4 byte)", () => {
    expect(hasAnnexBStart(new Uint8Array([0, 0, 0, 1, 0x65]))).toBe(true);
    expect(hasAnnexBStart(new Uint8Array([0, 0, 1, 0x65]))).toBe(true);
    expect(hasAnnexBStart(new Uint8Array([0, 0, 2, 0x65]))).toBe(false);
  });

  it("splits NAL units and extracts SPS/PPS", () => {
    const stream = annexB(SPS, PPS, IDR);
    const nals = splitAnnexB(stream);
    expect(nals.map((n) => n.type)).toEqual([7, 8, 5]);
    const { sps, pps } = extractSpsPps(stream);
    expect(Array.from(sps!)).toEqual(Array.from(SPS));
    expect(Array.from(pps!)).toEqual(Array.from(PPS));
    expect(containsNalType(stream, 5)).toBe(true);
    expect(containsNalType(annexBDelta(), 5)).toBe(false);
  });

  it("joins SPS/PPS back into Annex B", () => {
    const joined = joinAnnexB(SPS, PPS);
    expect(Array.from(joined)).toEqual(
      Array.from(new Uint8Array([0, 0, 0, 1, ...SPS, 0, 0, 0, 1, ...PPS])),
    );
  });

  it("derives the codec string from SPS bytes", () => {
    expect(spsToCodecString(SPS)).toBe("avc1.64000A");
  });

  it("builds the avcC description with SPS/PPS lengths", () => {
    const avcc = buildAvcC(SPS, PPS);
    expect(avcc[0]).toBe(1);
    expect(Array.from(avcc.slice(1, 4))).toEqual([0x64, 0x00, 0x0a]);
    expect(avcc[4]).toBe(0xff);
    expect(avcc[5]).toBe(0xe1);
    expect((avcc[6] << 8) | avcc[7]).toBe(SPS.length);
    expect(Array.from(avcc.slice(8, 8 + SPS.length))).toEqual(Array.from(SPS));
    const ppsLenOffset = 8 + SPS.length + 1;
    expect(avcc[8 + SPS.length]).toBe(1);
    expect((avcc[ppsLenOffset] << 8) | avcc[ppsLenOffset + 1]).toBe(PPS.length);
    expect(Array.from(avcc.slice(ppsLenOffset + 2))).toEqual(Array.from(PPS));
  });
});

describe("buildDecoderCandidates / pickFirstSupported", () => {
  it("prefers annexb_no_desc first for Annex B payloads, with avcC fallbacks", () => {
    const candidates = buildDecoderCandidates({
      codec: "h264",
      width: 1080,
      height: 2400,
      sps: SPS,
      pps: PPS,
      annexb: true,
    });
    expect(candidates.map((c) => c.kind)).toEqual(["annexb_no_desc", "avcc_desc", "annexb_desc"]);
    const first = candidates[0].config;
    expect(first.codec).toBe("avc1.64000A");
    expect(first.codedWidth).toBe(1080);
    expect(first.codedHeight).toBe(2400);
    expect(first.optimizeForLatency).toBe(true);
    expect(first.avc).toEqual({ format: "annexb" });
    expect(first.description).toBeUndefined();
    const second = candidates[1].config;
    expect(second.avc).toEqual({ format: "avc" });
    expect(second.description).toBeInstanceOf(Uint8Array);
    expect(Array.from(second.description as Uint8Array)).toEqual(Array.from(buildAvcC(SPS, PPS)));
  });

  it("prefers avcc_desc first for non-Annex-B payloads", () => {
    const candidates = buildDecoderCandidates({
      codec: "h264",
      width: 1080,
      height: 2400,
      sps: SPS,
      pps: PPS,
      annexb: false,
    });
    expect(candidates.map((c) => c.kind)).toEqual(["avcc_desc", "annexb_no_desc", "annexb_desc"]);
  });

  it("uses an explicit avc1 codec from video_meta and omits description candidates without PPS", () => {
    const candidates = buildDecoderCandidates({
      codec: "avc1.64000A",
      width: 1080,
      height: 2400,
      sps: SPS,
      pps: null,
      annexb: true,
    });
    expect(candidates.map((c) => c.kind)).toEqual(["annexb_no_desc"]);
    expect(candidates[0].config.codec).toBe("avc1.64000A");
  });

  it("throws when dimensions or SPS/codec are missing", () => {
    expect(() =>
      buildDecoderCandidates({ codec: "h264", width: 0, height: 2400, sps: SPS, pps: PPS, annexb: true }),
    ).toThrow(/dimensions/);
    expect(() =>
      buildDecoderCandidates({ codec: "h264", width: 1080, height: 2400, sps: null, pps: PPS, annexb: true }),
    ).toThrow(/SPS/);
  });

  it("picks the first candidate the platform reports as supported", () => {
    const candidates = buildDecoderCandidates({
      codec: "h264",
      width: 1080,
      height: 2400,
      sps: SPS,
      pps: PPS,
      annexb: true,
    });
    expect(pickFirstSupported(candidates, (c) => c.kind === "avcc_desc")?.kind).toBe("avcc_desc");
    expect(pickFirstSupported(candidates, () => false)).toBeNull();
  });
});

function annexBDelta(): Uint8Array {
  return annexB(DELTA);
}
