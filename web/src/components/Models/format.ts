import { ApiError } from "@/api/client";
import type { LocalCatalogFormat, LocalDownloadState, LocalModelState } from "@/api/types";
import { formatBytes } from "@/components/Preview/blobPreview";

const compactCount = new Intl.NumberFormat("en-US", { notation: "compact", maximumFractionDigits: 1 });

/** "8.9M", "1.2K", "950". */
export function formatCount(n: number): string {
  return compactCount.format(n);
}

export function formatSize(bytes: number): string {
  return formatBytes(bytes);
}

/** Percent for a Progress bar, or undefined (indeterminate) when the total is unknown. */
export function progressPercent(done: number, total: number): number | undefined {
  if (!Number.isFinite(done) || !Number.isFinite(total) || total <= 0) return undefined;
  return Math.min(100, Math.max(0, (done / total) * 100));
}

/**
 * How often a Models list with work in flight (a starting model, an active
 * download) refetches. A bus event can be dropped for a slow subscriber, so the
 * refetch is what keeps a row from staying on Starting or Downloading forever.
 */
export const LIVE_REFRESH_INTERVAL_MS = 3000;

export function isActiveDownload(state: LocalDownloadState): boolean {
  return state === "queued" || state === "downloading" || state === "verifying";
}

export function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/**
 * The catalog answers 401/403 with "huggingface" in the message for a gated
 * repo. Returns the user-facing sentence, or null for any other failure.
 */
export function gatedRepoMessage(err: unknown): string | null {
  if (err instanceof ApiError && (err.status === 401 || err.status === 403) && /huggingface/i.test(err.message)) {
    return "This repo is gated on Hugging Face. Downloading it needs a Hugging Face access token that ocode can use.";
  }
  return null;
}

/** A gated-repo sentence when it applies, otherwise the server's own message. */
export function describeCatalogError(err: unknown): string {
  return gatedRepoMessage(err) ?? errorMessage(err);
}

/** "local/qwen-7b" -> "qwen-7b". */
export function displayModelName(id: string): string {
  return id.replace(/^local\//, "");
}

export const MODEL_STATE_LABEL: Record<LocalModelState, string> = {
  stopped: "Stopped",
  starting: "Starting",
  ready: "Ready",
};

export const DOWNLOAD_STATE_LABEL: Record<LocalDownloadState, string> = {
  queued: "Queued",
  downloading: "Downloading",
  verifying: "Verifying",
  completed: "Completed",
  failed: "Failed",
  cancelled: "Cancelled",
};

export const FORMAT_LABEL: Record<LocalCatalogFormat, string> = {
  gguf: "GGUF",
  mlx: "MLX",
  "gguf/mlx": "GGUF / MLX",
};

const GIB = 1024 * 1024 * 1024;

/** Bytes as GB with one decimal. Binary, so a 32 GB Mac reports 32.0. */
export function formatGB(bytes: number): string {
  return `${(bytes / GIB).toFixed(1)} GB`;
}

/** Whole GB, for a machine's total memory in prose. */
export function wholeGB(bytes: number): number {
  return Math.round(bytes / GIB);
}
