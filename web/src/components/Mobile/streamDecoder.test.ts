import { describe, expect, it, vi } from "vitest";
import {
  buildAvcC,
  encodeMediaPacket,
  type AvcDecoderConfig,
} from "./decode";
import { StreamDecoder, type DecoderLike } from "./streamDecoder";

const SPS = new Uint8Array([0x67, 0x64, 0x00, 0x0a, 0xac, 0xd9]);
const SPS2 = new Uint8Array([0x67, 0x64, 0x00, 0x1f, 0xac, 0xd9]);
const PPS = new Uint8Array([0x68, 0xee, 0x3c, 0x80]);
const IDR = new Uint8Array([0x65, 0x88, 0x84, 0x00]);
const DELTA = new Uint8Array([0x41, 0x9a, 0x01]);

function annexB(...nals: Uint8Array[]): Uint8Array {
  const sc = [0, 0, 0, 1];
  const out: number[] = [];
  for (const nal of nals) out.push(...sc, ...nal);
  return new Uint8Array(out);
}

interface RecordedChunk {
  type: EncodedVideoChunkType;
  timestamp: number;
  data: Uint8Array;
}

class FakeDecoder implements DecoderLike {
  state: CodecState = "unconfigured";
  decodeQueueSize = 0;
  configs: AvcDecoderConfig[] = [];
  chunks: RecordedChunk[] = [];
  closed = false;
  resets = 0;

  constructor(readonly init: VideoDecoderInit) {}

  configure(config: VideoDecoderConfig): void {
    this.configs.push(config as AvcDecoderConfig);
    this.state = "configured";
  }

  decode(chunk: EncodedVideoChunk): void {
    const init = chunk as unknown as RecordedChunk;
    this.chunks.push({ type: init.type, timestamp: init.timestamp, data: init.data });
  }

  reset(): void {
    this.resets++;
    this.state = "unconfigured";
  }

  close(): void {
    this.state = "closed";
    this.closed = true;
  }
}

function makeDecoder(opts: {
  supportedKinds?: string[];
  maxDecodeQueue?: number;
} = {}) {
  const decoders: FakeDecoder[] = [];
  const frames: VideoFrame[] = [];
  const errors: Error[] = [];
  const resetVideo = vi.fn();
  const supported = opts.supportedKinds ?? ["annexb_no_desc", "avcc_desc", "annexb_desc"];
  const decoder = new StreamDecoder({
    onFrame: (frame) => frames.push(frame),
    onError: (err) => errors.push(err),
    onResetVideo: resetVideo,
    maxDecodeQueue: opts.maxDecodeQueue,
    createDecoder: (init) => {
      const fake = new FakeDecoder(init);
      decoders.push(fake);
      return fake;
    },
    createChunk: (init) => init as unknown as EncodedVideoChunk,
    isConfigSupported: async (config) => {
      const avc = (config as AvcDecoderConfig).avc;
      const kind = !config.description
        ? "annexb_no_desc"
        : avc?.format === "avc"
          ? "avcc_desc"
          : "annexb_desc";
      return { supported: supported.includes(kind) };
    },
  });
  return { decoder, decoders, frames, errors, resetVideo };
}

async function flushAsync() {
  for (let i = 0; i < 5; i++) await Promise.resolve();
}

describe("StreamDecoder", () => {
  it("waits for video_meta + config packet, configures annexb_no_desc, and flushes pending packets", async () => {
    const { decoder, decoders, errors } = makeDecoder();
    const configPayload = annexB(SPS, PPS);
    // Config packet arrives before video_meta: packet is held, not lost.
    decoder.handleBinary(encodeMediaPacket({ pts: 0, isConfig: true, payload: configPayload }));
    decoder.handleBinary(encodeMediaPacket({ pts: 1, key: true, payload: annexB(IDR) }));
    expect(decoders).toHaveLength(0);
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    await flushAsync();
    expect(errors).toEqual([]);
    expect(decoders).toHaveLength(1);
    const fake = decoders[0];
    expect(fake.configs).toHaveLength(1);
    const cfg = fake.configs[0];
    expect(cfg.codec).toBe("avc1.64000A");
    expect(cfg.codedWidth).toBe(1080);
    expect(cfg.codedHeight).toBe(2400);
    expect(cfg.optimizeForLatency).toBe(true);
    expect(cfg.avc).toEqual({ format: "annexb" });
    // Pending keyframe flushed with cached config prepended (no inline SPS/PPS).
    expect(fake.chunks).toHaveLength(1);
    expect(fake.chunks[0].type).toBe("key");
    const expected = new Uint8Array(configPayload.length + annexB(IDR).length);
    expected.set(configPayload, 0);
    expected.set(annexB(IDR), configPayload.length);
    expect(Array.from(fake.chunks[0].data)).toEqual(Array.from(expected));
  });

  it("passes delta frames unchanged as delta chunks", async () => {
    const { decoder, decoders } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const fake = decoders[0];
    const delta = annexB(DELTA);
    decoder.handleBinary(encodeMediaPacket({ pts: 7, payload: delta }));
    expect(fake.chunks).toHaveLength(1);
    expect(fake.chunks[0].type).toBe("delta");
    expect(fake.chunks[0].timestamp).toBe(7);
    expect(Array.from(fake.chunks[0].data)).toEqual(Array.from(delta));
  });

  it("never feeds bit-63 audio frames to the video decoder", async () => {
    const { decoder, decoders, errors, resetVideo } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const fake = decoders[0];
    // Same 12-byte shape as a delta frame; bit 63 marks it as raw PCM audio.
    const audio = encodeMediaPacket({ pts: 9, payload: new Uint8Array([0x01, 0x00, 0xff, 0x7f]) });
    audio[0] |= 0x80;
    decoder.handleBinary(audio);
    expect(fake.chunks).toHaveLength(0);
    expect(errors).toEqual([]);
    expect(resetVideo).not.toHaveBeenCalled();
  });

  it("delivers decoded output frames to onFrame", async () => {
    const { decoder, decoders, frames } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const fake = decoders[0];
    const frame = { close: vi.fn() } as unknown as VideoFrame;
    fake.init.output(frame);
    expect(frames).toEqual([frame]);
  });

  it("reconfigures on the next keyframe when the config changes mid-stream", async () => {
    const { decoder, decoders } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const fake = decoders[0];
    expect(fake.configs).toHaveLength(1);
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS2, PPS) }));
    await flushAsync();
    // Not reconfigured until a keyframe arrives.
    expect(fake.configs).toHaveLength(1);
    decoder.handleBinary(encodeMediaPacket({ key: true, payload: annexB(IDR) }));
    expect(fake.configs).toHaveLength(2);
    expect(fake.configs[1].codec).toBe("avc1.64001F");
    expect(fake.chunks).toHaveLength(1);
  });

  it("recovers from a mid-stream video_meta size change on the next keyframe", async () => {
    const { decoder, decoders } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const fake = decoders[0];
    decoder.setVideoMeta({ codec: "h264", width: 2400, height: 1080 });
    decoder.handleBinary(encodeMediaPacket({ key: true, payload: annexB(IDR) }));
    expect(fake.configs).toHaveLength(2);
    expect(fake.configs[1].codedWidth).toBe(2400);
    expect(fake.configs[1].codedHeight).toBe(1080);
  });

  it("falls back to an avcC description config when annexb_no_desc is unsupported", async () => {
    const { decoder, decoders, errors } = makeDecoder({ supportedKinds: ["avcc_desc"] });
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    expect(errors).toEqual([]);
    const cfg = decoders[0].configs[0];
    expect(cfg.avc).toEqual({ format: "avc" });
    expect(cfg.description).toBeDefined();
    expect(Array.from(cfg.description as Uint8Array)).toEqual(Array.from(buildAvcC(SPS, PPS)));
  });

  it("uses an explicit avc1 codec string from video_meta", async () => {
    const { decoder, decoders } = makeDecoder();
    decoder.setVideoMeta({ codec: "avc1.64000A", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    expect(decoders[0].configs[0].codec).toBe("avc1.64000A");
  });

  it("reports an error when no decoder config is supported", async () => {
    const { decoder, errors } = makeDecoder({ supportedKinds: [] });
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    expect(errors.map((e) => e.message)).toEqual([
      "no supported VideoDecoder config for H.264 stream",
    ]);
  });

  it("reports malformed binary packets as errors without throwing", () => {
    const { decoder, errors } = makeDecoder();
    decoder.handleBinary(new Uint8Array(4));
    expect(errors).toHaveLength(1);
    expect(errors[0].message).toMatch(/too short/);
  });

  it("requests reset_video once on queue backpressure and waits for the next keyframe", async () => {
    const { decoder, decoders, resetVideo } = makeDecoder({ maxDecodeQueue: 5 });
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const fake = decoders[0];
    fake.decodeQueueSize = 10;
    decoder.handleBinary(encodeMediaPacket({ payload: annexB(DELTA) }));
    decoder.handleBinary(encodeMediaPacket({ payload: annexB(DELTA) }));
    expect(resetVideo).toHaveBeenCalledTimes(1);
    // Deltas skipped while waiting for the recovery keyframe.
    expect(fake.chunks).toHaveLength(0);
    fake.decodeQueueSize = 0;
    decoder.handleBinary(encodeMediaPacket({ key: true, payload: annexB(IDR) }));
    expect(fake.resets).toBe(1);
    expect(fake.configs).toHaveLength(2);
    expect(fake.chunks).toHaveLength(1);
    expect(fake.chunks[0].type).toBe("key");
    decoder.handleBinary(encodeMediaPacket({ payload: annexB(DELTA) }));
    expect(fake.chunks).toHaveLength(2);
    // Recovery completed: another healthy delta does not re-trigger reset.
    expect(resetVideo).toHaveBeenCalledTimes(1);
  });

  it("prepends cached config on keyframes that carry inline SPS/PPS only when needed", async () => {
    const { decoder, decoders } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    // Inline SPS/PPS on the keyframe itself sets the cached config.
    const inlineKey = annexB(SPS, PPS, IDR);
    decoder.handleBinary(encodeMediaPacket({ key: true, payload: inlineKey }));
    await flushAsync();
    const fake = decoders[0];
    expect(fake.chunks).toHaveLength(1);
    // hasSps true -> not merged, payload stays identical.
    expect(Array.from(fake.chunks[0].data)).toEqual(Array.from(inlineKey));
  });

  it("rebuilds the decoder after an error and waits for the next keyframe", async () => {
    const { decoder, decoders, errors, resetVideo } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const first = decoders[0];
    first.init.error(new DOMException("decoder boom", "EncodingError"));
    await flushAsync();
    expect(first.closed).toBe(true);
    expect(resetVideo).toHaveBeenCalledTimes(1);
    expect(errors).toHaveLength(1);
    expect(decoders).toHaveLength(2);
    decoder.handleBinary(encodeMediaPacket({ pts: 3, payload: annexB(DELTA) }));
    expect(decoders[1].chunks).toHaveLength(0);
    decoder.handleBinary(encodeMediaPacket({ pts: 4, key: true, payload: annexB(IDR) }));
    expect(decoders[1].chunks).toHaveLength(1);
    expect(decoders[1].chunks[0].type).toBe("key");
  });

  it("caps pending packets before the decoder is configured", async () => {
    const { decoder, decoders } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    for (let i = 0; i < 200; i++) {
      decoder.handleBinary(encodeMediaPacket({ pts: i, payload: annexB(DELTA) }));
    }
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    expect(decoders).toHaveLength(1);
    expect(decoders[0].chunks.length).toBeGreaterThan(0);
    expect(decoders[0].chunks.length).toBeLessThanOrEqual(120);
  });

  it("close() closes the decoder and ignores later packets", async () => {
    const { decoder, decoders } = makeDecoder();
    decoder.setVideoMeta({ codec: "h264", width: 1080, height: 2400 });
    decoder.handleBinary(encodeMediaPacket({ isConfig: true, payload: annexB(SPS, PPS) }));
    await flushAsync();
    const fake = decoders[0];
    decoder.close();
    expect(fake.closed).toBe(true);
    decoder.handleBinary(encodeMediaPacket({ payload: annexB(DELTA) }));
    decoder.setVideoMeta({ codec: "h264", width: 100, height: 100 });
    expect(fake.chunks).toHaveLength(0);
    decoder.close();
  });
});
