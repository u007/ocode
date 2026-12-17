// Streaming, resumable reads of files on a remote SSH project host.
//
// The server streams the bytes from `offset` to the end of the file. A dropped
// connection shows up as a reader error or a short body; the load then retries
// from the bytes it already holds (sending the `version` it saw), so a flaky
// link costs a reconnect rather than the whole download. After three retries
// the load parks in `failed` until the user chooses Resume, Restart or Cancel.
// There is no total timeout: a slow link just makes progress slowly.

import { apiPath, authHeaders } from "../api/client";

export type RemoteFileKind = "content" | "raw";
export type RemoteLoadStatus = "loading" | "reconnecting" | "failed";

/** Immutable view of one active load, for `useSyncExternalStore`. */
export interface RemoteFileLoadInfo {
  id: string;
  name: string;
  received: number;
  /** Total file size in bytes; 0 until the first response reports it. */
  total: number;
  status: RemoteLoadStatus;
  /** Retry number while `reconnecting` (1..3); 3 once `failed`; 0 otherwise. */
  attempt: number;
  lastError: string;
}

const MAX_RETRIES = 3;
const RETRY_DELAYS_MS = [1000, 2000, 4000];
const PROGRESS_THROTTLE_MS = 100;

/** A failure worth retrying: network, reader, short body, 502/503/504. */
class RetryableLoadError extends Error {}

/** 409: the file changed since `version`; the received bytes are stale. */
class FileChangedError extends Error {}

interface Pending {
  resolve: () => void;
  reject: (err: Error) => void;
}

/**
 * Caps how many loads may hold a browser connection at once. A load takes a
 * slot only while one request is in flight: a backoff wait or a parked
 * failure holds none, so a stuck link cannot starve the others.
 */
export interface RemoteLoadGate {
  readonly limit: number;
  active: number;
  queue: Array<() => void>;
}

export function createRemoteLoadGate(limit: number): RemoteLoadGate {
  return { limit, active: 0, queue: [] };
}

interface LoadRecord {
  id: string;
  kind: RemoteFileKind;
  path: string;
  projectRoot: string | undefined;
  host: string;
  name: string;
  chunks: Uint8Array[];
  received: number;
  total: number;
  version: string | undefined;
  status: RemoteLoadStatus;
  failures: number;
  attempt: number;
  lastError: string;
  controller: AbortController | null;
  gate: RemoteLoadGate | undefined;
  /** The backoff wait or the failed-state wait; settled by timer or user action. */
  pending: Pending | null;
  cancelled: boolean;
  lastEmit: number;
  emitTimer: ReturnType<typeof setTimeout> | null;
}

const records = new Map<string, LoadRecord>();
const listeners = new Set<() => void>();
// Rebuilt only in publish(), so getSnapshot returns a stable reference.
let snapshot: readonly RemoteFileLoadInfo[] = [];
let seq = 0;

function publish(): void {
  snapshot = Array.from(records.values(), (r) => ({
    id: r.id,
    name: r.name,
    received: r.received,
    total: r.total,
    status: r.status,
    attempt: r.attempt,
    lastError: r.lastError,
  }));
  for (const listener of listeners) listener();
}

/** Publishes now and cancels any pending throttled progress notification. */
function publishNow(rec: LoadRecord): void {
  if (rec.emitTimer !== null) {
    clearTimeout(rec.emitTimer);
    rec.emitTimer = null;
  }
  rec.lastEmit = Date.now();
  publish();
}

/** Byte progress is throttled; status changes always go through publishNow. */
function scheduleEmit(rec: LoadRecord): void {
  if (rec.emitTimer !== null) return;
  const wait = Math.max(0, PROGRESS_THROTTLE_MS - (Date.now() - rec.lastEmit));
  rec.emitTimer = setTimeout(() => {
    rec.emitTimer = null;
    rec.lastEmit = Date.now();
    publish();
  }, wait);
}

function setStatus(rec: LoadRecord, status: RemoteLoadStatus): void {
  rec.status = status;
  publishNow(rec);
}

export function subscribeRemoteFileLoads(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function getRemoteFileLoads(): readonly RemoteFileLoadInfo[] {
  return snapshot;
}

/** Resumes a `failed` load from the bytes it already holds. */
export function resumeRemoteFileLoad(id: string): void {
  const rec = records.get(id);
  if (!rec || rec.status !== "failed") return;
  rec.failures = 0;
  rec.pending?.resolve();
}

/** Drops the received bytes and starts a `failed` load again from offset 0. */
export function restartRemoteFileLoad(id: string): void {
  const rec = records.get(id);
  if (!rec || rec.status !== "failed") return;
  dropBytes(rec);
  rec.failures = 0;
  rec.pending?.resolve();
}

/** Aborts the load wherever it is: in flight, backing off, or failed. */
export function cancelRemoteFileLoad(id: string): void {
  const rec = records.get(id);
  if (!rec) return;
  rec.cancelled = true;
  rec.controller?.abort();
  rec.pending?.reject(abortError());
}

export function isAbortError(err: unknown): boolean {
  return typeof err === "object" && err !== null && "name" in err && err.name === "AbortError";
}

function abortError(): DOMException {
  return new DOMException("File load cancelled", "AbortError");
}

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function basename(path: string): string {
  return path.split(/[\\/]/).pop() || path;
}

function dropBytes(rec: LoadRecord): void {
  rec.chunks = [];
  rec.received = 0;
  rec.total = 0;
  rec.version = undefined;
}

/** Waits for `ms`, or until a user action settles it when `ms` is undefined. */
function pause(rec: LoadRecord, ms: number | undefined): Promise<void> {
  return new Promise<void>((resolve, reject) => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const settle = () => {
      if (timer !== undefined) clearTimeout(timer);
      rec.pending = null;
    };
    if (ms !== undefined) {
      timer = setTimeout(() => {
        settle();
        resolve();
      }, ms);
    }
    rec.pending = {
      resolve: () => {
        settle();
        resolve();
      },
      reject: (err) => {
        settle();
        reject(err);
      },
    };
  });
}

/** Reads the server's JSON `{"error": ...}` body, falling back to the status text. */
async function readErrorMessage(res: Response): Promise<string> {
  try {
    const body: unknown = await res.json();
    if (typeof body === "object" && body !== null && "error" in body && typeof body.error === "string" && body.error) {
      return body.error;
    }
  } catch (err) {
    console.warn("Remote file load: error body was not JSON", err);
  }
  return res.statusText || `Failed to load file (${res.status})`;
}

/** One request from the current offset. Resolves when every byte has arrived. */
async function attempt(rec: LoadRecord): Promise<void> {
  const controller = new AbortController();
  rec.controller = controller;
  const offset = rec.received;
  const params = new URLSearchParams({ path: rec.path, host: rec.host, offset: String(offset) });
  if (rec.projectRoot) params.set("project_root", rec.projectRoot);
  if (rec.version !== undefined) params.set("version", rec.version);

  let res: Response;
  try {
    res = await fetch(apiPath(`/api/files/${rec.kind}?${params.toString()}`), {
      headers: authHeaders(),
      signal: controller.signal,
    });
  } catch (err) {
    throw new RetryableLoadError(`network error: ${errorMessage(err)}`);
  }

  if (res.status === 409) throw new FileChangedError(await readErrorMessage(res));
  if (res.status === 502 || res.status === 503 || res.status === 504) {
    throw new RetryableLoadError(await readErrorMessage(res));
  }
  if (!res.ok) throw new Error(await readErrorMessage(res));

  const sizeHeader = res.headers.get("X-File-Size");
  const size = sizeHeader === null ? Number.NaN : Number(sizeHeader);
  if (!Number.isInteger(size) || size < 0) throw new Error("server did not report the file size");
  const version = res.headers.get("X-File-Version") ?? undefined;
  if (
    (rec.version !== undefined && version !== undefined && version !== rec.version) ||
    (rec.total > 0 && rec.total !== size) ||
    offset > size
  ) {
    throw new FileChangedError("file changed while loading");
  }
  rec.total = size;
  if (version !== undefined) rec.version = version;

  if (res.body) {
    const reader = res.body.getReader();
    for (;;) {
      let step: ReadableStreamReadResult<Uint8Array>;
      try {
        step = await reader.read();
      } catch (err) {
        throw new RetryableLoadError(`connection dropped: ${errorMessage(err)}`);
      }
      if (step.done) break;
      rec.chunks.push(step.value);
      rec.received += step.value.byteLength;
      scheduleEmit(rec);
    }
  }
  if (rec.received !== rec.total) {
    throw new RetryableLoadError(`connection closed after ${rec.received} of ${rec.total} bytes`);
  }
}

function assemble(rec: LoadRecord): Uint8Array {
  const out = new Uint8Array(rec.received);
  let at = 0;
  for (const chunk of rec.chunks) {
    out.set(chunk, at);
    at += chunk.byteLength;
  }
  rec.chunks = [];
  return out;
}

/**
 * Waits for a gate slot. A cancel while queued removes the waiter and rejects,
 * so a load that gave up never later takes a slot it does not use.
 */
function acquireSlot(rec: LoadRecord, gate: RemoteLoadGate): Promise<void> {
  if (gate.active < gate.limit) {
    gate.active += 1;
    return Promise.resolve();
  }
  return new Promise<void>((resolve, reject) => {
    const grant = () => {
      rec.pending = null;
      resolve();
    };
    gate.queue.push(grant);
    rec.pending = {
      resolve: () => {},
      reject: (err) => {
        const at = gate.queue.indexOf(grant);
        if (at >= 0) gate.queue.splice(at, 1);
        rec.pending = null;
        reject(err);
      },
    };
  });
}

function releaseSlot(gate: RemoteLoadGate): void {
  gate.active -= 1;
  const next = gate.queue.shift();
  if (next) {
    gate.active += 1;
    next();
  }
}

/** One attempt, holding a gate slot for exactly as long as the request runs. */
async function gatedAttempt(rec: LoadRecord): Promise<void> {
  const gate = rec.gate;
  if (!gate) return attempt(rec);
  await acquireSlot(rec, gate);
  try {
    await attempt(rec);
  } finally {
    releaseSlot(gate);
  }
}

/** Retry loop: attempts until the file is complete, a fatal error, or a cancel. */
async function drive(rec: LoadRecord): Promise<Uint8Array> {
  for (;;) {
    // A cancel can land while no timer or request is pending (a backoff timer
    // fired and its continuation has not run yet); nothing else would notice.
    if (rec.cancelled) throw abortError();
    const startReceived = rec.received;
    setStatus(rec, "loading");
    try {
      await gatedAttempt(rec);
      if (rec.cancelled) throw abortError();
      return assemble(rec);
    } catch (err) {
      if (rec.cancelled) throw abortError();
      console.warn(`Remote file load failed for ${rec.path}`, err);
      if (!(err instanceof RetryableLoadError) && !(err instanceof FileChangedError)) throw err;
      // An attempt that moved the file forward starts a new failure streak.
      if (rec.received > startReceived) rec.failures = 0;
      if (err instanceof FileChangedError) dropBytes(rec);
      rec.failures += 1;
      rec.lastError = errorMessage(err);
      if (rec.failures > MAX_RETRIES) {
        rec.attempt = MAX_RETRIES;
        setStatus(rec, "failed");
        await pause(rec, undefined);
        continue;
      }
      rec.attempt = rec.failures;
      setStatus(rec, "reconnecting");
      await pause(rec, RETRY_DELAYS_MS[rec.failures - 1]);
    }
  }
}

/**
 * Loads a file from a remote host with progress, automatic resume and a
 * user-driven recovery after repeated failures. Rejects with the server's
 * message for non-retryable errors, and with an AbortError on Cancel or when
 * `signal` aborts. An abort ends the load in every state (in flight, backing
 * off, parked as failed) and removes its card; a signal that is already
 * aborted rejects before any request or card exists. `gate`, when given, bounds
 * how many of the loads sharing it run a request at once.
 */
export function loadRemoteFile(
  kind: RemoteFileKind,
  path: string,
  projectRoot: string | undefined,
  host: string,
  signal?: AbortSignal,
  gate?: RemoteLoadGate,
): Promise<Uint8Array> {
  if (signal?.aborted) return Promise.reject(abortError());
  seq += 1;
  const rec: LoadRecord = {
    id: `remote-file-${seq}`,
    kind,
    path,
    projectRoot,
    host,
    name: basename(path),
    chunks: [],
    received: 0,
    total: 0,
    version: undefined,
    status: "loading",
    failures: 0,
    attempt: 0,
    lastError: "",
    controller: null,
    gate,
    pending: null,
    cancelled: false,
    lastEmit: 0,
    emitTimer: null,
  };
  records.set(rec.id, rec);
  publish();
  const onAbort = () => cancelRemoteFileLoad(rec.id);
  signal?.addEventListener("abort", onAbort, { once: true });
  return drive(rec).finally(() => {
    signal?.removeEventListener("abort", onAbort);
    if (rec.emitTimer !== null) clearTimeout(rec.emitTimer);
    records.delete(rec.id);
    publish();
  });
}

/**
 * Mirrors the Go server's editorTextContent (internal/server/text_content.go):
 * UTF-32 and UTF-16 BOMs are transcoded with the BOM removed; anything else is
 * UTF-8 with a UTF-8 BOM kept, and is binary when it contains a NUL byte.
 */
export function decodeRemoteFileContent(bytes: Uint8Array): { content: string; is_binary: boolean } {
  const startsWith = (...sig: number[]) => sig.every((b, i) => bytes[i] === b);
  // UTF-32LE (FF FE 00 00) must be tested before UTF-16LE (FF FE).
  if (startsWith(0xff, 0xfe, 0x00, 0x00)) return { content: decodeUTF32(bytes.subarray(4), true), is_binary: false };
  if (startsWith(0x00, 0x00, 0xfe, 0xff)) return { content: decodeUTF32(bytes.subarray(4), false), is_binary: false };
  if (startsWith(0xff, 0xfe)) return { content: decodeUTF16(bytes.subarray(2), true), is_binary: false };
  if (startsWith(0xfe, 0xff)) return { content: decodeUTF16(bytes.subarray(2), false), is_binary: false };
  const content = new TextDecoder("utf-8", { ignoreBOM: true }).decode(bytes);
  return { content, is_binary: bytes.indexOf(0) >= 0 };
}

const REPLACEMENT = "\uFFFD";

// Like Go's utf16.Decode: a valid surrogate pair joins, a lone surrogate becomes
// U+FFFD, and an odd trailing byte is dropped.
function decodeUTF16(bytes: Uint8Array, littleEndian: boolean): string {
  const units: number[] = [];
  for (let i = 0; i + 1 < bytes.length; i += 2) {
    units.push(littleEndian ? bytes[i] | (bytes[i + 1] << 8) : (bytes[i] << 8) | bytes[i + 1]);
  }
  const parts: string[] = [];
  for (let i = 0; i < units.length; i++) {
    const u = units[i];
    const next = units[i + 1];
    if (u >= 0xd800 && u <= 0xdbff && next !== undefined && next >= 0xdc00 && next <= 0xdfff) {
      parts.push(String.fromCharCode(u, next));
      i++;
    } else if (u >= 0xd800 && u <= 0xdfff) {
      parts.push(REPLACEMENT);
    } else {
      parts.push(String.fromCharCode(u));
    }
  }
  return parts.join("");
}

// Like Go's WriteRune: an out-of-range or surrogate code point becomes U+FFFD,
// and a trailing partial unit is dropped.
function decodeUTF32(bytes: Uint8Array, littleEndian: boolean): string {
  const parts: string[] = [];
  for (let i = 0; i + 3 < bytes.length; i += 4) {
    const v = littleEndian
      ? (bytes[i] | (bytes[i + 1] << 8) | (bytes[i + 2] << 16) | (bytes[i + 3] << 24)) >>> 0
      : ((bytes[i] << 24) | (bytes[i + 1] << 16) | (bytes[i + 2] << 8) | bytes[i + 3]) >>> 0;
    parts.push(v > 0x10ffff || (v >= 0xd800 && v <= 0xdfff) ? REPLACEMENT : String.fromCodePoint(v));
  }
  return parts.join("");
}
