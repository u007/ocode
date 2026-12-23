// Network throttling presets for Chrome mode, shared by the address bar's
// picker and the viewport that sends them. The Go side
// (internal/browse/cdp) carries only the generic conditions, so this is the
// ONE definition of a preset. Latency is in ms and throughputs in bytes/s;
// the numbers are ocode's own approximations of a slow connection (not a copy
// of any current DevTools preset), so tune them freely.

export interface NetworkPreset {
  /** Stable id, kept per surface. */
  id: string;
  /** Display name in the picker. */
  name: string;
  /** Round-trip latency added to each request, in ms. */
  latency: number;
  /** Max download throughput in bytes/s (-1 = unlimited). */
  downloadThroughput: number;
  /** Max upload throughput in bytes/s (-1 = unlimited). */
  uploadThroughput: number;
}

const Mbps = (n: number) => (n * 1_000_000) / 8;

/** ocode's throttling presets, slow to fast. Off is "no preset" (null). */
export const NETWORK_PRESETS: NetworkPreset[] = [
  { id: "slow-3g", name: "Slow 3G", latency: 400, downloadThroughput: Mbps(0.4), uploadThroughput: Mbps(0.4) },
  { id: "fast-3g", name: "Fast 3G", latency: 150, downloadThroughput: Mbps(1.6), uploadThroughput: Mbps(0.75) },
  { id: "4g", name: "4G", latency: 20, downloadThroughput: Mbps(4), uploadThroughput: Mbps(3) },
];

/** Look up a preset by id; undefined for a stale id from a previous session. */
export function findNetworkPreset(id: string | null | undefined): NetworkPreset | undefined {
  if (!id) return undefined;
  return NETWORK_PRESETS.find((p) => p.id === id);
}

/** The wire payload for one preset. Mirrors cdp.NetworkConditions on the Go side. */
export function networkPayload(p: NetworkPreset): {
  latency: number;
  downloadThroughput: number;
  uploadThroughput: number;
} {
  return {
    latency: p.latency,
    downloadThroughput: p.downloadThroughput,
    uploadThroughput: p.uploadThroughput,
  };
}
