/**
 * Pure H.264 / scrcpy media-packet helpers ported from the s2 spike
 * (`spike/s2/web/index.html`) minus the spike's measurement scaffolding.
 * The working path is Annex B without a description; avcC (SPS/PPS) is
 * still built as a fallback for decoders that require a description.
 */

export const NAL_TYPE_IDR = 5;
export const NAL_TYPE_SPS = 7;
export const NAL_TYPE_PPS = 8;

export interface ParsedMediaPacket {
  /** Presentation timestamp (lower 61 bits of the header). */
  pts: number;
  /** Config packet flag (bit 62): payload carries SPS/PPS. */
  isConfig: boolean;
  /** Keyframe flag (bit 61). */
  key: boolean;
  payload: Uint8Array;
}

const CONFIG_FLAG = 1n << 62n;
const KEY_FLAG = 1n << 61n;
const PTS_MASK = (1n << 61n) - 1n;
export const SCRCPY_PACKET_HEADER_BYTES = 12;

/**
 * Parse one scrcpy media packet: 8-byte big-endian PTS+flags (config bit 62,
 * keyframe bit 61, PTS lower 61 bits) + 4-byte big-endian payload size +
 * payload bytes. Throws on short/mismatched input (caller reports, does not
 * silently skip).
 */
export function parseMediaPacket(input: ArrayBuffer | Uint8Array): ParsedMediaPacket {
  const bytes = input instanceof Uint8Array ? input : new Uint8Array(input);
  if (bytes.byteLength < SCRCPY_PACKET_HEADER_BYTES) {
    throw new Error(`mobile packet too short: ${bytes.byteLength} bytes (< 12)`);
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const ptsFlags = view.getBigUint64(0);
  const size = view.getUint32(8);
  if (SCRCPY_PACKET_HEADER_BYTES + size > bytes.byteLength) {
    throw new Error(
      `mobile packet size mismatch: header says ${size} payload bytes, message has ${bytes.byteLength - SCRCPY_PACKET_HEADER_BYTES}`,
    );
  }
  const payload = bytes.subarray(SCRCPY_PACKET_HEADER_BYTES, SCRCPY_PACKET_HEADER_BYTES + size);
  return {
    pts: Number(ptsFlags & PTS_MASK),
    isConfig: (ptsFlags & CONFIG_FLAG) !== 0n,
    key: (ptsFlags & KEY_FLAG) !== 0n,
    payload,
  };
}

/** Build a scrcpy media packet (used by tests and rejected-packet fixtures). */
export function encodeMediaPacket(opts: {
  pts?: number;
  isConfig?: boolean;
  key?: boolean;
  payload: Uint8Array;
}): Uint8Array {
  const out = new Uint8Array(SCRCPY_PACKET_HEADER_BYTES + opts.payload.length);
  const view = new DataView(out.buffer);
  let flags = BigInt(opts.pts ?? 0) & PTS_MASK;
  if (opts.isConfig) flags |= CONFIG_FLAG;
  if (opts.key) flags |= KEY_FLAG;
  view.setBigUint64(0, flags);
  view.setUint32(8, opts.payload.length);
  out.set(opts.payload, SCRCPY_PACKET_HEADER_BYTES);
  return out;
}

/**
 * True for a mobile audio frame. The server sets bit 63 of the 8-byte word
 * (the scrcpy session bit) on audio frames only; a video media frame never
 * sets it, so its first byte is below 0x80. Audio is raw PCM, never H.264.
 */
export function isMobileAudioFrame(input: ArrayBuffer | Uint8Array): boolean {
  const bytes = input instanceof Uint8Array ? input : new Uint8Array(input);
  return bytes.byteLength > 0 && (bytes[0] & 0x80) !== 0;
}

export function hasAnnexBStart(u8: Uint8Array): boolean {
  return (
    u8.length >= 3 &&
    u8[0] === 0 &&
    u8[1] === 0 &&
    (u8[2] === 1 || (u8[2] === 0 && u8.length > 3 && u8[3] === 1))
  );
}

export function findStartCodeAt(u8: Uint8Array, i: number): number {
  if (i + 4 <= u8.length && u8[i] === 0 && u8[i + 1] === 0 && u8[i + 2] === 0 && u8[i + 3] === 1)
    return 4;
  if (i + 3 <= u8.length && u8[i] === 0 && u8[i + 1] === 0 && u8[i + 2] === 1) return 3;
  return 0;
}

export interface NalUnit {
  type: number;
  body: Uint8Array;
}

export function splitAnnexB(u8: Uint8Array): NalUnit[] {
  const starts: Array<{ sc: number; body: number }> = [];
  let i = 0;
  while (i < u8.length) {
    const sc = findStartCodeAt(u8, i);
    if (sc > 0) {
      starts.push({ sc: i, body: i + sc });
      i += sc;
    } else {
      i++;
    }
  }
  const nals: NalUnit[] = [];
  for (let k = 0; k < starts.length; k++) {
    const end = k + 1 < starts.length ? starts[k + 1].sc : u8.length;
    let b = end;
    while (b > starts[k].body && u8[b - 1] === 0) b--;
    if (b > starts[k].body) {
      const body = u8.subarray(starts[k].body, b);
      nals.push({ type: body[0] & 0x1f, body });
    }
  }
  return nals;
}

export function containsNalType(u8: Uint8Array, wanted: number): boolean {
  let i = 0;
  while (i + 3 <= u8.length) {
    const sc = findStartCodeAt(u8, i);
    if (sc > 0) {
      const j = i + sc;
      if (j < u8.length && (u8[j] & 0x1f) === wanted) return true;
      i += sc;
    } else {
      i++;
    }
  }
  return false;
}

export function joinAnnexB(
  spsBody: Uint8Array | null,
  ppsBody: Uint8Array | null,
): Uint8Array {
  const sc = [0, 0, 0, 1];
  const parts: Uint8Array[] = [];
  if (spsBody) {
    parts.push(new Uint8Array(sc), spsBody);
  }
  if (ppsBody) {
    parts.push(new Uint8Array(sc), ppsBody);
  }
  const total = parts.reduce((n, p) => n + p.length, 0);
  const out = new Uint8Array(total);
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  return out;
}

/** Build an AVCDecoderConfigurationRecord (avcC) description from SPS/PPS. */
export function buildAvcC(spsBody: Uint8Array, ppsBody: Uint8Array): Uint8Array {
  const out = new Uint8Array(11 + spsBody.length + ppsBody.length);
  let o = 0;
  out[o++] = 1;
  out[o++] = spsBody[1];
  out[o++] = spsBody[2];
  out[o++] = spsBody[3];
  out[o++] = 0xff;
  out[o++] = 0xe1;
  out[o++] = (spsBody.length >> 8) & 0xff;
  out[o++] = spsBody.length & 0xff;
  out.set(spsBody, o);
  o += spsBody.length;
  out[o++] = 1;
  out[o++] = (ppsBody.length >> 8) & 0xff;
  out[o++] = ppsBody.length & 0xff;
  out.set(ppsBody, o);
  o += ppsBody.length;
  return out.slice(0, o);
}

/** Derive the codec string (`avc1.PPCCLL`) from an SPS NAL body. */
export function spsToCodecString(spsBody: Uint8Array): string {
  if (spsBody.length < 4) throw new Error("SPS too short to derive codec string");
  const hex = [spsBody[1], spsBody[2], spsBody[3]]
    .map((b) => b.toString(16).toUpperCase().padStart(2, "0"))
    .join("");
  return `avc1.${hex}`;
}

export interface SpsPps {
  sps: Uint8Array | null;
  pps: Uint8Array | null;
}

/** Extract the first SPS (type 7) and PPS (type 8) NAL bodies from Annex B. */
export function extractSpsPps(annexB: Uint8Array): SpsPps {
  let sps: Uint8Array | null = null;
  let pps: Uint8Array | null = null;
  for (const nal of splitAnnexB(annexB)) {
    if (nal.type === NAL_TYPE_SPS && !sps) sps = new Uint8Array(nal.body);
    if (nal.type === NAL_TYPE_PPS && !pps) pps = new Uint8Array(nal.body);
  }
  return { sps, pps };
}

export type DecoderVariantKind = "annexb_no_desc" | "avcc_desc" | "annexb_desc";

/**
 * TS lib.dom in this toolchain predates the AVC registration option (`avc`);
 * Chrome/WebKit/WebCodecs accept it at runtime (verified in the s2 spike).
 */
export interface AvcDecoderConfig extends VideoDecoderConfig {
  avc?: { format: "annexb" | "avc" };
}

export interface DecoderCandidate {
  kind: DecoderVariantKind;
  config: AvcDecoderConfig;
}

export interface DecoderCandidateInput {
  /** codec from video_meta: "h264" or an explicit "avc1.XXXXXX". */
  codec?: string;
  width: number;
  height: number;
  sps?: Uint8Array | null;
  pps?: Uint8Array | null;
  /** Whether the media payload uses Annex B start codes. */
  annexb: boolean;
}

/**
 * Build the ordered decoder config candidates. The s2 spike agreed with this
 * order: Annex B without description first when payloads are Annex B, then
 * avcC-description fallbacks; raw (length-prefixed) payloads prefer avcC.
 */
export function buildDecoderCandidates(input: DecoderCandidateInput): DecoderCandidate[] {
  const { width, height, sps, pps, annexb } = input;
  if (width <= 0 || height <= 0) throw new Error("missing frame dimensions from video_meta");
  let codec = input.codec && /^avc1\.[0-9a-f]{6}$/i.test(input.codec) ? input.codec : "";
  if (!codec) {
    if (!sps) throw new Error("missing SPS: no codec string in video_meta and no SPS/PPS config");
    codec = spsToCodecString(sps);
  }
  const base = { codec, codedWidth: width, codedHeight: height, optimizeForLatency: true };
  const desc = sps && pps ? buildAvcC(sps, pps) : null;
  const annexbNoDesc: DecoderCandidate = {
    kind: "annexb_no_desc",
    config: { ...base, avc: { format: "annexb" } },
  };
  const avccDesc: DecoderCandidate | null = desc
    ? { kind: "avcc_desc", config: { ...base, description: desc, avc: { format: "avc" } } }
    : null;
  const annexbDesc: DecoderCandidate | null = desc
    ? { kind: "annexb_desc", config: { ...base, description: desc, avc: { format: "annexb" } } }
    : null;
  const ordered: Array<DecoderCandidate | null> = annexb
    ? [annexbNoDesc, avccDesc, annexbDesc]
    : [avccDesc, annexbNoDesc, annexbDesc];
  return ordered.filter((c): c is DecoderCandidate => c !== null);
}

/** Pick the first candidate the caller reports as supported. */
export function pickFirstSupported(
  candidates: DecoderCandidate[],
  isSupported: (candidate: DecoderCandidate) => boolean,
): DecoderCandidate | null {
  for (const candidate of candidates) {
    if (isSupported(candidate)) return candidate;
  }
  return null;
}
