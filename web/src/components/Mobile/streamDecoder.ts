import type { MobileVideoMetaMessage } from "@/api/mobile";
import {
  buildDecoderCandidates,
  extractSpsPps,
  hasAnnexBStart,
  isMobileAudioFrame,
  joinAnnexB,
  NAL_TYPE_IDR,
  NAL_TYPE_PPS,
  NAL_TYPE_SPS,
  parseMediaPacket,
  splitAnnexB,
  type AvcDecoderConfig,
  type DecoderCandidate,
  type ParsedMediaPacket,
} from "./decode";

/** Minimal decoder surface we use; real `VideoDecoder` satisfies it. */
export interface DecoderLike {
  readonly state: CodecState;
  readonly decodeQueueSize: number;
  configure(config: VideoDecoderConfig): void;
  decode(chunk: EncodedVideoChunk): void;
  reset?(): void;
  close(): void;
}

export interface StreamDecoderDeps {
  /** Consumer draws the frame and MUST close it. */
  onFrame: (frame: VideoFrame) => void;
  onError?: (err: Error) => void;
  /**
   * Backpressure recovery hook: asks the backend/server to emit a fresh config
   * + keyframe (`{type:"reset_video"}`). Until that keyframe/config arrives,
   * delta frames are skipped (never arbitrarily dropped while the queue is
   * healthy).
   */
  onResetVideo?: () => void;
  createDecoder?: (init: VideoDecoderInit) => DecoderLike;
  createChunk?: (init: EncodedVideoChunkInit) => EncodedVideoChunk;
  isConfigSupported?: (config: VideoDecoderConfig) => Promise<{ supported?: boolean }>;
  /** Queue-size threshold that triggers reset_video + keyframe wait. */
  maxDecodeQueue?: number;
}

const DEFAULT_MAX_DECODE_QUEUE = 30;
const MAX_PENDING_PACKETS = 120;

type PendingPacket = ParsedMediaPacket & { hasSps?: boolean };

/**
 * H.264 video-only WebCodecs pipeline for one mobile mirror session.
 *
 * Decode core ported from the s2 spike: Annex B without description is the
 * working path; an avcC description (from cached SPS/PPS) is kept as fallback.
 * Keyframes get the cached config packet prepended when the keyframe has no
 * inline SPS/PPS. Config changes reconfigure on the next keyframe. Every
 * output frame is delivered to `onFrame`; the caller owns drawing and closing.
 */
export class StreamDecoder {
  private readonly deps: StreamDecoderDeps;
  private meta: { codec: string; width: number; height: number } | null = null;
  private configPayload: Uint8Array | null = null;
  private sps: Uint8Array | null = null;
  private pps: Uint8Array | null = null;
  private configSig = "";
  private decoder: DecoderLike | null = null;
  private decoderConfigured = false;
  private setupPromise: Promise<void> | null = null;
  private pending: PendingPacket[] = [];
  private chosenKind: DecoderCandidate["kind"] | null = null;
  private chosenConfig: AvcDecoderConfig | null = null;
  private needReconfig = false;
  private waitingForKey = false;
  private resetRequested = false;
  private closed = false;

  constructor(deps: StreamDecoderDeps) {
    this.deps = deps;
  }

  setVideoMeta(meta: Pick<MobileVideoMetaMessage, "codec" | "width" | "height">): void {
    if (this.closed) return;
    const changed =
      !this.meta || this.meta.width !== meta.width || this.meta.height !== meta.height;
    this.meta = { codec: meta.codec, width: meta.width, height: meta.height };
    if (changed && this.decoderConfigured) this.needReconfig = true;
    this.maybeSetup();
  }

  handleBinary(data: ArrayBuffer | Uint8Array): void {
    if (this.closed) return;
    // Audio frames are raw PCM. Nothing plays them yet, and they must never
    // reach the H.264 decoder, whose header parse would accept them.
    if (isMobileAudioFrame(data)) return;
    let packet: ParsedMediaPacket;
    try {
      packet = parseMediaPacket(data);
    } catch (err) {
      this.reportError(err instanceof Error ? err : new Error(String(err)));
      return;
    }
    if (packet.isConfig) {
      this.handleConfigPacket(packet.payload);
      return;
    }
    this.handleMediaPacket(packet);
  }

  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.pending = [];
    const decoder = this.decoder;
    this.decoder = null;
    this.decoderConfigured = false;
    if (decoder && decoder.state !== "closed") {
      try {
        decoder.close();
      } catch (err) {
        // intentionally not logged: close() on an already-shutting-down decoder is benign
        void err;
      }
    }
  }

  get dimensions(): { width: number; height: number } | null {
    return this.meta ? { width: this.meta.width, height: this.meta.height } : null;
  }

  private handleConfigPacket(payload: Uint8Array): void {
    this.configPayload = new Uint8Array(payload);
    const { sps, pps } = extractSpsPps(this.configPayload);
    if (sps) this.sps = sps;
    if (pps) this.pps = pps;
    const sig = `${sps ? hex(sps) : ""}|${pps ? hex(pps) : ""}`;
    if (this.configSig && sig !== this.configSig && this.decoderConfigured && this.sps && this.pps) {
      // Config changed mid-stream: rebuild codec/description and reconfigure on
      // the next keyframe (the spike did the same).
      this.needReconfig = true;
    }
    this.configSig = sig;
    this.maybeSetup();
  }

  private handleMediaPacket(packet: ParsedMediaPacket): void {
    const payload = packet.payload;
    const isAnnexB = hasAnnexBStart(payload);
    let key = packet.key;
    let hasInlineConfig = false;
    if (isAnnexB) {
      for (const nal of splitAnnexB(payload)) {
        if (nal.type === NAL_TYPE_IDR) key = true;
        else if (nal.type === NAL_TYPE_SPS) {
          this.sps = new Uint8Array(nal.body);
          hasInlineConfig = true;
        } else if (nal.type === NAL_TYPE_PPS) {
          this.pps = new Uint8Array(nal.body);
          hasInlineConfig = true;
        }
      }
    }
    if (hasInlineConfig) {
      if (!this.configPayload) {
        this.configPayload = joinAnnexB(this.sps, this.pps);
      }
      if (!this.configSig) {
        this.configSig = `${this.sps ? hex(this.sps) : ""}|${this.pps ? hex(this.pps) : ""}`;
      }
      this.maybeSetup();
    }
    this.feedPacket({ ...packet, key, payload, hasSps: hasInlineConfig });
  }

  private maybeSetup(): void {
    if (this.closed || this.decoder || this.setupPromise) return;
    if (!this.meta || !this.configPayload || !this.sps || !this.pps) return;
    if (!this.meta.width || !this.meta.height) return;
    this.setupPromise = this.setupDecoder()
      .catch((err) => {
        this.reportError(err instanceof Error ? err : new Error(String(err)));
      })
      .finally(() => {
        this.setupPromise = null;
      });
  }

  private async setupDecoder(): Promise<void> {
    if (!this.meta || !this.sps || !this.pps) return;
    const candidates = buildDecoderCandidates({
      codec: this.meta.codec,
      width: this.meta.width,
      height: this.meta.height,
      sps: this.sps,
      pps: this.pps,
      annexb: this.configPayload ? hasAnnexBStart(this.configPayload) : true,
    });
    const isConfigSupported = this.deps.isConfigSupported ?? defaultIsConfigSupported;
    let chosen: DecoderCandidate | null = null;
    for (const candidate of candidates) {
      try {
        const support = await isConfigSupported(candidate.config);
        if (support.supported) {
          chosen = candidate;
          break;
        }
      } catch (err) {
        // intentionally not logged: an unsupported candidate is expected probing; errors don't fail the loop
        void err;
      }
    }
    if (this.closed) return;
    if (!chosen) {
      throw new Error("no supported VideoDecoder config for H.264 stream");
    }
    this.chosenKind = chosen.kind;
    this.chosenConfig = chosen.config;
    const createDecoder = this.deps.createDecoder ?? defaultCreateDecoder;
    let decoder!: DecoderLike;
    decoder = createDecoder({
      output: (frame) => {
        if (this.closed) {
          try {
            frame.close();
          } catch (err) {
            // intentionally not logged: frame already closed during teardown
            void err;
          }
          return;
        }
        this.deps.onFrame(frame);
      },
      error: (err) => {
        this.handleDecoderError(decoder, err);
      },
    });
    this.decoder = decoder;
    decoder.configure(chosen.config);
    this.decoderConfigured = true;
    this.needReconfig = false;
    const pend = this.pending;
    this.pending = [];
    for (const p of pend) this.feedPacket(p);
  }

  private rebuildConfigForChosenKind(): AvcDecoderConfig | null {
    if (!this.meta || !this.sps || !this.pps) return null;
    const candidates = buildDecoderCandidates({
      codec: this.meta.codec,
      width: this.meta.width,
      height: this.meta.height,
      sps: this.sps,
      pps: this.pps,
      annexb: true,
    });
    const match = candidates.find((c) => c.kind === this.chosenKind) ?? candidates[0];
    if (!match) return null;
    this.chosenKind = match.kind;
    this.chosenConfig = match.config;
    return match.config;
  }

  private handleDecoderError(decoder: DecoderLike, err: Error): void {
    if (this.closed || this.decoder !== decoder) return;
    this.decoder = null;
    this.decoderConfigured = false;
    this.waitingForKey = true;
    this.resetRequested = false;
    this.needReconfig = false;
    try {
      if (decoder.state !== "closed") decoder.close();
    } catch (closeErr) {
      console.debug("mobile: closing failed decoder failed", closeErr);
    }
    this.deps.onResetVideo?.();
    this.reportError(err);
    this.maybeSetup();
  }

  private feedPacket(packet: PendingPacket): void {
    if (this.closed) return;
    if (!this.decoder || !this.decoderConfigured) {
      if (this.pending.length >= MAX_PENDING_PACKETS) this.pending.shift();
      this.pending.push(packet);
      return;
    }
    const decoder = this.decoder;
    if (decoder.state === "closed") {
      this.handleDecoderError(decoder, new Error("video decoder closed"));
      return;
    }
    if (decoder.state !== "configured") return;
    if (this.needReconfig && packet.key) {
      const config = this.rebuildConfigForChosenKind();
      if (config) {
        try {
          decoder.configure(config);
        } catch (err) {
          this.reportError(err instanceof Error ? err : new Error(String(err)));
          return;
        }
      }
      this.needReconfig = false;
      this.waitingForKey = true;
    }
    const maxQueue = this.deps.maxDecodeQueue ?? DEFAULT_MAX_DECODE_QUEUE;
    if (decoder.decodeQueueSize > maxQueue && !this.resetRequested) {
      // Backpressure: request a fresh config+keyframe and skip deltas until it
      // arrives. Never drops frames while the queue is healthy.
      this.resetRequested = true;
      this.waitingForKey = true;
      this.deps.onResetVideo?.();
    }
    if (this.waitingForKey) {
      if (!packet.key) return;
      if (this.resetRequested) {
        // Re-arm the decoder before consuming the recovery keyframe.
        try {
          decoder.reset?.();
          if (this.chosenConfig) decoder.configure(this.chosenConfig);
        } catch (err) {
          this.reportError(err instanceof Error ? err : new Error(String(err)));
        }
        this.resetRequested = false;
      }
      this.waitingForKey = false;
    }
    let data: Uint8Array = packet.payload;
    if (
      packet.key &&
      this.configPayload &&
      this.chosenKind === "annexb_no_desc" &&
      !packet.hasSps
    ) {
      const merged = new Uint8Array(this.configPayload.length + packet.payload.length);
      merged.set(this.configPayload, 0);
      merged.set(packet.payload, this.configPayload.length);
      data = merged;
    }
    const chunkType: EncodedVideoChunkType = packet.key ? "key" : "delta";
    try {
      const createChunk = this.deps.createChunk ?? defaultCreateChunk;
      decoder.decode(createChunk({ type: chunkType, timestamp: packet.pts, data }));
    } catch (err) {
      this.reportError(err instanceof Error ? err : new Error(String(err)));
    }
  }

  private reportError(err: Error): void {
    if (this.deps.onError) this.deps.onError(err);
  }
}

function defaultCreateDecoder(init: VideoDecoderInit): DecoderLike {
  return new VideoDecoder(init);
}

function defaultCreateChunk(init: EncodedVideoChunkInit): EncodedVideoChunk {
  return new EncodedVideoChunk(init);
}

async function defaultIsConfigSupported(config: VideoDecoderConfig): Promise<{ supported?: boolean }> {
  return VideoDecoder.isConfigSupported(config);
}

function hex(u8: Uint8Array): string {
  let s = "";
  for (let i = 0; i < u8.length; i++) s += u8[i].toString(16).padStart(2, "0");
  return s;
}
