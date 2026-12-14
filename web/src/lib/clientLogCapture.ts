/**
 * Captures this window's console output and uncaught errors, and posts them in
 * small batches to POST /api/client-logs, where the read_logs peer tool reads
 * them.
 *
 * This module imports no app code. It is loaded before the desktop storage
 * migration, and app modules read localStorage at import time. Capture starts
 * with installClientLogCapture (console wrapping only). Sending starts later,
 * from startClientLogSending, once the app has started. Until then entries wait
 * in the bounded queue.
 *
 * It never feeds itself. The original console method runs first, so the
 * developer console is unchanged. The send path makes no console call, and a
 * failed send is dropped silently rather than reported. A re-entrancy flag makes
 * any console call made during a capture step pass straight through. Sends use
 * raw fetch, not the api helpers, so a failure inside them cannot re-enter here.
 * Nothing is awaited on the UI path.
 */

type CaptureLevel = "debug" | "info" | "log" | "warn" | "error";

const LEVELS: readonly CaptureLevel[] = ["debug", "info", "log", "warn", "error"];

/** Delay before a queued batch is sent. Bursts coalesce into one request. */
const FLUSH_DELAY_MS = 2_000;
/** Newest entries kept while sending is pending; the oldest are dropped first. */
const QUEUE_MAX = 300;
/** Entries per POST. The server refuses more than 100 in one batch. */
const BATCH_MAX = 50;
/** Characters kept per entry before it is queued. The server clips to 2000 runes. */
const MESSAGE_MAX = 2_000;
const INSTALLED_FLAG = "__ocodeClientLogCapture__";

interface QueuedLine {
  level: CaptureLevel;
  message: string;
  time: string;
}

/** What a batch needs to be sent. Known only once the app modules have loaded. */
interface Sender {
  url: string;
  headers: () => Record<string, string>;
  windowId: string;
}

let queue: QueuedLine[] = [];
let timer: ReturnType<typeof setTimeout> | null = null;
let capturing = false;
let sender: Sender | null = null;
let startPromise: Promise<void> | null = null;

/** Renders one console argument as text. Circular or unprintable values never throw. */
function describe(value: unknown): string {
  if (typeof value === "string") return value;
  if (value instanceof Error) return value.stack || `${value.name}: ${value.message}`;
  if (value === undefined) return "undefined";
  try {
    const json = JSON.stringify(value);
    if (json !== undefined) return json;
  } catch {
    // Circular or otherwise unserializable: fall back to String() below.
  }
  try {
    return String(value);
  } catch {
    return "[unprintable]";
  }
}

function schedule(): void {
  if (timer === null && sender !== null && queue.length > 0) {
    timer = setTimeout(flush, FLUSH_DELAY_MS);
  }
}

function enqueue(level: CaptureLevel, args: unknown[]): void {
  if (capturing) return;
  capturing = true;
  try {
    const message = args.map(describe).join(" ").slice(0, MESSAGE_MAX);
    if (message.trim() === "") return;
    queue.push({ level, message, time: new Date().toISOString() });
    if (queue.length > QUEUE_MAX) queue.splice(0, queue.length - QUEUE_MAX);
    schedule();
  } catch {
    // Never throw into the page's own logging.
  } finally {
    capturing = false;
  }
}

function flush(): void {
  timer = null;
  const target = sender;
  if (target === null || queue.length === 0) return;
  const batch = queue.splice(0, BATCH_MAX);
  capturing = true;
  try {
    void fetch(target.url, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...target.headers() },
      body: JSON.stringify({ window: target.windowId, entries: batch }),
    }).catch(() => undefined);
  } catch {
    // Dropped: a failed send is never reported back into the capture.
  } finally {
    capturing = false;
  }
  schedule();
}

/**
 * Installs the console and error capture once per page. A second call, from
 * StrictMode or hot reload, is a no-op, so no console method is wrapped twice.
 * It loads no app module, so it is safe before the storage migration.
 */
export function installClientLogCapture(): void {
  const scope = globalThis as unknown as Record<string, unknown>;
  if (scope[INSTALLED_FLAG] === true) return;
  scope[INSTALLED_FLAG] = true;

  for (const level of LEVELS) {
    const original = console[level].bind(console);
    console[level] = (...args: unknown[]) => {
      original(...args);
      enqueue(level, args);
    };
  }

  window.addEventListener("error", (event) => {
    enqueue("error", [event.message, event.error ?? `${event.filename}:${event.lineno}:${event.colno}`]);
  });
  window.addEventListener("unhandledrejection", (event) => {
    enqueue("error", ["Unhandled promise rejection:", event.reason]);
  });
}

/**
 * Starts sending queued entries. Call it once the app has started, after the
 * storage migration, never at module load. The app modules (the api client for
 * the URL and auth headers, and the editor-tabs hook for the window id) are
 * loaded here, not at import time. Repeat calls return the same promise. If the
 * modules fail to load, entries stay queued and nothing is sent.
 */
export function startClientLogSending(): Promise<void> {
  if (startPromise === null) {
    startPromise = Promise.all([import("../api/client"), import("../hooks/useEditorTabsSync")]).then(
      ([api, sync]) => {
        sender = {
          url: api.apiPath("/api/client-logs"),
          headers: api.authHeaders,
          windowId: sync.windowViewerId,
        };
        schedule();
      },
      () => {
        // The app modules did not load: the queue stays bounded and unsent.
      },
    );
  }
  return startPromise;
}
