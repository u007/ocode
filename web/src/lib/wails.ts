import { uuidv4 } from "./dbIds";

type WailsWindow = Window & {
  _wails?: {
    invoke?: (message: string) => void;
  };
};

// The SPA is served by ocode's HTTP server rather than Wails' asset server,
// so the full Wails runtime does not post the ready message for us. The
// desktop shell calls this until its minimal bridge has been injected.
export function notifyWailsRuntimeReady(target: Window = window): boolean {
  const invoke = (target as WailsWindow)._wails?.invoke;
  if (!invoke) {
    return false;
  }
  invoke("wails:runtime:ready");
  return true;
}

/**
 * Send a raw message to the desktop shell. Messages that do not start with
 * "wails:" reach application.Options.RawMessageHandler on the Go side; this is
 * how the SPA talks to native code without loading the full runtime module.
 *
 * Returns false in a plain browser (no bridge), so callers can no-op.
 */
export function invokeWails(message: string, target: Window = window): boolean {
  const invoke = (target as WailsWindow)._wails?.invoke;
  if (!invoke) {
    return false;
  }
  invoke(message);
  return true;
}

/**
 * Ask the desktop shell to raise and focus its window.
 *
 * Used when the user opens the Pulse dashboard from the tray or the app menu
 * while ocode is in the background: the page already switched views, but
 * without this the new view appears behind whatever app is in front, which
 * reads as "nothing happened". Returns false in a plain browser.
 */
export function focusDesktopWindow(target: Window = window): boolean {
  return invokeWails("ocode:focus-window", target);
}

// The per-launch secret the desktop shell appends to the window URL as ?clip=
// (cmd/ocode-desktop/main.go). Read once at module load: the router may rewrite
// the location later, and the shell only accepts clipboard writes and print
// requests that echo this value.
const clipboardNonce = new URLSearchParams(window.location.search).get("clip");

/**
 * Put text on the system clipboard through the desktop shell's native
 * clipboard (cmd/ocode-desktop/main.go msgClipboardWrite). Unlike
 * navigator.clipboard and execCommand("copy"), WKWebView does not require it
 * to run inside a user gesture, so a copy that arrives over a websocket (a
 * terminal program's OSC 52) still lands. Returns false in a plain browser,
 * and when the page was not opened with the clipboard nonce.
 */
export function writeDesktopClipboard(
  text: string,
  target: Window = window,
): boolean {
  if (!clipboardNonce) {
    return false;
  }
  return invokeWails(`ocode:clipboard-write:${clipboardNonce}:${text}`, target);
}

/**
 * Largest print document sent over the bridge, in UTF-8 bytes of the document
 * itself. The shell enforces the same limit (cmd/ocode-desktop/print.go
 * printMaxDocumentBytes); keep them equal. The document is streamed in bounded
 * chunks, so this is a memory bound on the assembled document, not on one
 * bridge message.
 */
export const MAX_PRINT_DOCUMENT_BYTES = 512 * 1024 * 1024;

/**
 * UTF-16 code units sliced per print chunk. A code unit encodes to at most 3
 * UTF-8 bytes, so a chunk is ≤ 6 MiB decoded and ≤ 8 MiB base64 — the size of
 * a save chunk message (SAVE_CHUNK_BYTES) the webview's IPC path already carries.
 */
const PRINT_CHUNK_CHARS = 2 * 1024 * 1024;

/**
 * Hand a complete HTML document to the desktop shell for printing. The shell
 * renders it in its own native window and runs the native print panel, because
 * WKWebView ignores window.print(). See cmd/ocode-desktop/print.go.
 *
 * The document is streamed as start → chunk* → end messages over the bridge,
 * each chunk base64 UTF-8 bytes, and each waits for the shell's ack
 * (postAckStep) so the messages stay in order and peak bridge memory stays per
 * chunk. Resolves once the shell has accepted the whole document; the print
 * window opens and prints asynchronously after that.
 *
 * Throws when the page was not opened with the clipboard nonce (the shell
 * checks the same nonce), when the bridge goes missing, when the shell refuses
 * a message or does not ack it in time, or when the document is over
 * MAX_PRINT_DOCUMENT_BYTES. The length guard rejects an over-long string before
 * anything is sent; a multibyte document whose UTF-8 bytes exceed the cap is
 * refused by the shell as chunks arrive and the shell aborts the transfer.
 */
export async function printDesktopDocument(
  html: string,
  target: Window = window,
): Promise<void> {
  if (!clipboardNonce) {
    throw new Error("print: desktop bridge unavailable");
  }
  // Every UTF-16 code unit encodes to at least one UTF-8 byte, so a string
  // longer than the byte cap is over it without measuring the encoding.
  if (html.length > MAX_PRINT_DOCUMENT_BYTES) {
    throw new Error(
      `print: document is over the ${MAX_PRINT_DOCUMENT_BYTES}-byte print limit`,
    );
  }
  const id = uuidv4();
  await postAckStep(
    PRINT_ACK,
    `ocode:print-document-start:${clipboardNonce}:${JSON.stringify({ id })}`,
    { id, step: "start", seq: 0 },
    "document",
    target,
  );
  let seq = 0;
  let total = 0;
  for (let start = 0; start < html.length; ) {
    let end = Math.min(start + PRINT_CHUNK_CHARS, html.length);
    // Never split a surrogate pair: each half would encode as U+FFFD and the
    // printed document would carry the replacement characters.
    if (end < html.length) {
      const last = html.charCodeAt(end - 1);
      if (last >= 0xd800 && last <= 0xdbff) end -= 1;
    }
    const bytes = new TextEncoder().encode(html.slice(start, end));
    const body = JSON.stringify({ id, seq, data: bytesToBase64(bytes) });
    await postAckStep(
      PRINT_ACK,
      `ocode:print-document-chunk:${clipboardNonce}:${body}`,
      { id, step: "chunk", seq },
      "document",
      target,
    );
    total += bytes.length;
    seq += 1;
    start = end;
  }
  await postAckStep(
    PRINT_ACK,
    `ocode:print-document-end:${clipboardNonce}:${JSON.stringify({ id, size: total, chunks: seq })}`,
    { id, step: "end", seq: 0 },
    "document",
    target,
  );
}

/**
 * Ask the desktop shell to open an HTTP(S) URL in the system browser
 * (cmd/ocode-desktop/main.go msgOpenExternal). The shell authenticates the
 * sender with the same per-launch nonce as clipboard writes and print
 * requests, so only the nonce-bound form is sent. Returns false in a plain
 * browser, and when the page was not opened with the nonce.
 */
export function openDesktopExternalURL(
  url: string,
  target: Window = window,
): boolean {
  if (!clipboardNonce) {
    return false;
  }
  return invokeWails(`ocode:open-external:${clipboardNonce}:${url}`, target);
}

/**
 * Largest file saved through the desktop shell, in decoded bytes. The shell
 * enforces the same limit (cmd/ocode-desktop/save_file.go, desktopSaveMaxBytes);
 * keep them equal. The shell streams the bytes to a temp file in bounded
 * chunks, so this cap does not multiply the webview's memory.
 */
export const MAX_DESKTOP_SAVE_BYTES = 2 * 1024 * 1024 * 1024;

/**
 * Decoded bytes per save chunk. Each chunk message lands on the bridge as
 * ~11 MB of JSON, small enough for the webview's IPC path; the shell writes
 * each chunk to the temp file as it arrives.
 */
export const SAVE_CHUNK_BYTES = 8 * 1024 * 1024;

/** Throws when a desktop save of `bytes` decoded bytes would exceed MAX_DESKTOP_SAVE_BYTES. */
export function assertDesktopSaveSize(name: string, bytes: number): void {
  if (bytes > MAX_DESKTOP_SAVE_BYTES) {
    throw new Error(
      `save: ${name} is ${bytes} bytes, over the ${MAX_DESKTOP_SAVE_BYTES}-byte desktop save limit`,
    );
  }
}

/** True when the page runs inside the desktop shell's webview. */
export function isDesktopShell(target: Window = window): boolean {
  return Boolean((target as WailsWindow)._wails?.invoke);
}

/**
 * One message of a start → chunk* → end bridge transfer: the session id, the
 * step, and the chunk seq (0 for start and end).
 */
type AckKey = { id: string; step: "start" | "chunk" | "end"; seq: number };

/** The ack the shell dispatches after handling one transfer message (cmd/ocode-desktop/bridgeAckScript). */
type Ack = AckKey & { ok: boolean };

/** A transfer channel: the shell answers each of its messages on `event`, and errors name `label`. */
type AckChannel = { event: string; label: string };

const SAVE_ACK: AckChannel = { event: "ocode:save-ack", label: "save" };
const PRINT_ACK: AckChannel = { event: "ocode:print-ack", label: "print" };

/** How long a transfer waits for the shell's ack of one message. A refusal the shell cannot tie to a session never acks, so this bounds the wait. */
const ACK_TIMEOUT_MS = 60_000;

const ackWaiters = new Map<string, (ok: boolean) => void>();
const ackListened = new Map<string, WeakSet<Window>>();

function ackId(channel: AckChannel, key: AckKey): string {
  return `${channel.label}|${key.id}|${key.step}|${key.seq}`;
}

/**
 * Post one message of a start → chunk* → end transfer and wait for the shell's
 * ack before the caller sends the next one. Wails runs each page message on its
 * own goroutine, so messages sent back to back can be handled out of order
 * (start, chunk and end from one transfer would then fail); the ack per message
 * keeps them in order and reports a refusal or a failed write back to the page.
 */
async function postAckStep(
  channel: AckChannel,
  message: string,
  key: AckKey,
  name: string,
  target: Window,
): Promise<void> {
  let listened = ackListened.get(channel.event);
  if (listened === undefined) {
    listened = new WeakSet();
    ackListened.set(channel.event, listened);
  }
  if (!listened.has(target)) {
    listened.add(target);
    target.addEventListener(channel.event, (event) => {
      const ack = (event as CustomEvent<Ack>).detail;
      const id = ackId(channel, ack);
      const settle = ackWaiters.get(id);
      // intentionally not logged: a late ack for a transfer already timed out
      if (!settle) return;
      ackWaiters.delete(id);
      settle(ack.ok);
    });
  }
  if (!invokeWails(message, target)) {
    throw new Error(`${channel.label}: ${name} not sent, the desktop bridge is missing`);
  }
  // The shell acks in a later task, so the waiter is registered before any ack can arrive.
  const ok = await new Promise<boolean>((resolve, reject) => {
    const id = ackId(channel, key);
    const timer = setTimeout(() => {
      ackWaiters.delete(id);
      reject(
        new Error(
          `${channel.label}: ${name} got no ${key.step} ack from the desktop shell within ${ACK_TIMEOUT_MS} ms`,
        ),
      );
    }, ACK_TIMEOUT_MS);
    ackWaiters.set(id, (acked) => {
      clearTimeout(timer);
      resolve(acked);
    });
  });
  if (!ok) {
    throw new Error(
      `${channel.label}: ${name} refused by the desktop shell at ${key.step}`,
    );
  }
}

/** Post one save message and wait for the shell's ack (see postAckStep). */
async function postSaveStep(
  message: string,
  key: AckKey,
  name: string,
  target: Window,
): Promise<void> {
  return postAckStep(SAVE_ACK, message, key, name, target);
}

/**
 * Send a Blob to the desktop shell as a stream of start → chunk* → end
 * messages; the shell appends the chunks to a temp file and shows the native
 * save panel when the transfer completes. WKWebView drops a blob `<a download>`
 * click without any error (cmd/ocode-desktop/save_file.go), so a desktop save
 * has to go through the shell. Chunks stream via Blob slices, so peak memory
 * stays ~SAVE_CHUNK_BYTES regardless of file size; the bytes never exist as
 * one string.
 *
 * Each message waits for the shell's ack (postSaveStep), so this resolves when
 * the shell has accepted the whole transfer. A failed write is still shown by
 * the shell as a native error dialog.
 *
 * Throws when the page has no clipboard nonce (the shell refuses the save), when
 * the bridge goes missing, when the shell refuses a message or does not ack it
 * in time, or when the file exceeds MAX_DESKTOP_SAVE_BYTES. Nothing is sent in
 * the last case.
 */
export async function saveDesktopBlob(
  name: string,
  blob: Blob,
  target: Window = window,
): Promise<void> {
  if (!clipboardNonce) {
    throw new Error(`save: ${name} not sent, the page has no desktop nonce`);
  }
  assertDesktopSaveSize(name, blob.size);
  const id = uuidv4();
  const start = JSON.stringify({ id, name, size: blob.size });
  await postSaveStep(
    `ocode:save-file-start:${clipboardNonce}:${start}`,
    { id, step: "start", seq: 0 },
    name,
    target,
  );
  for (let offset = 0; offset < blob.size; offset += SAVE_CHUNK_BYTES) {
    const end = Math.min(offset + SAVE_CHUNK_BYTES, blob.size);
    const bytes = new Uint8Array(await blob.slice(offset, end).arrayBuffer());
    const seq = offset / SAVE_CHUNK_BYTES;
    const body = JSON.stringify({ id, seq, data: bytesToBase64(bytes) });
    await postSaveStep(
      `ocode:save-file-chunk:${clipboardNonce}:${body}`,
      { id, step: "chunk", seq },
      name,
      target,
    );
  }
  await postSaveStep(
    `ocode:save-file-end:${clipboardNonce}:${JSON.stringify({ id })}`,
    { id, step: "end", seq: 0 },
    name,
    target,
  );
}

/**
 * Stream a fetch Response body to the desktop shell, chunk by chunk. Used by
 * the Files-tab download: the body is read with getReader() and forwarded in
 * ~SAVE_CHUNK_BYTES pieces, so a multi-GB file never resides in the webview —
 * the peak is ~one chunk, not ~the whole file. Requires a trustworthy
 * Content-Length (the shell verifies the final byte count); callers fall back
 * to saveDesktopBlob when the stream or the length is missing.
 *
 * As with saveDesktopBlob, each message waits for the shell's ack. Throws when
 * the stream ends early or runs long, or when the shell refuses a message; the
 * shell deletes the session on a refusal, and its stale-save reaper covers one
 * that never ends.
 */
export async function saveDesktopStream(
  name: string,
  body: ReadableStream<Uint8Array>,
  size: number,
  target: Window = window,
): Promise<void> {
  if (!clipboardNonce) {
    throw new Error(`save: ${name} not sent, the page has no desktop nonce`);
  }
  if (!Number.isSafeInteger(size) || size < 0) {
    throw new Error(`save: ${name} has no usable Content-Length`);
  }
  assertDesktopSaveSize(name, size);
  const id = uuidv4();
  const start = JSON.stringify({ id, name, size });
  await postSaveStep(
    `ocode:save-file-start:${clipboardNonce}:${start}`,
    { id, step: "start", seq: 0 },
    name,
    target,
  );
  const sendChunk = (bytes: Uint8Array, seq: number): Promise<void> => {
    const body = JSON.stringify({ id, seq, data: bytesToBase64(bytes) });
    return postSaveStep(
      `ocode:save-file-chunk:${clipboardNonce}:${body}`,
      { id, step: "chunk", seq },
      name,
      target,
    );
  };

  const reader = body.getReader();
  try {
    let pending: Uint8Array[] = [];
    let buffered = 0;
    let received = 0;
    let seq = 0;
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (!value || value.byteLength === 0) continue;
      received += value.byteLength;
      if (received > size) {
        throw new Error(`save: ${name} exceeded the declared ${size} bytes`);
      }
      pending.push(value);
      buffered += value.byteLength;
      if (buffered >= SAVE_CHUNK_BYTES) {
        await sendChunk(concatBytes(pending, buffered), seq);
        seq += 1;
        pending = [];
        buffered = 0;
      }
    }
    if (buffered > 0) {
      await sendChunk(concatBytes(pending, buffered), seq);
    }
    if (received !== size) {
      throw new Error(`save: ${name} ended at ${received} of ${size} bytes`);
    }
    await postSaveStep(
      `ocode:save-file-end:${clipboardNonce}:${JSON.stringify({ id })}`,
      { id, step: "end", seq: 0 },
      name,
      target,
    );
  } finally {
    // Every exit path releases the response, or a failed download holds a
    // WKWebView connection slot (~6 per origin) until GC.
    await reader.cancel().catch(() => {});
  }
}

/** Concatenate chunk slices into one array of exactly `total` bytes. */
function concatBytes(parts: Uint8Array[], total: number): Uint8Array {
  const out = new Uint8Array(total);
  let offset = 0;
  for (const part of parts) {
    out.set(part, offset);
    offset += part.byteLength;
  }
  return out;
}

/** Base64 without spreading the whole array into one call (that overflows the stack for multi-MB files). */
function bytesToBase64(bytes: Uint8Array): string {
  const chunkSize = 0x8000;
  let binary = "";
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunkSize));
  }
  return btoa(binary);
}
