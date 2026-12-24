import { afterEach, describe, expect, it, vi } from "vitest";
import { notifyWailsRuntimeReady } from "./wails";

describe("notifyWailsRuntimeReady", () => {
  it("notifies an injected Wails bridge", () => {
    const invoke = vi.fn();
    const target = { _wails: { invoke } } as unknown as Window;

    expect(notifyWailsRuntimeReady(target)).toBe(true);
    expect(invoke).toHaveBeenCalledWith("wails:runtime:ready");
  });

  it("reports when the bridge has not been injected yet", () => {
    expect(notifyWailsRuntimeReady({} as Window)).toBe(false);
  });
});

describe("writeDesktopClipboard", () => {
  afterEach(() => {
    window.history.replaceState({}, "", "/");
    vi.resetModules();
  });

  // wails.ts reads ?clip= once at module load, so each case loads a fresh copy
  // after setting the location it should see.
  async function loadWithLocation(path: string) {
    window.history.replaceState({}, "", path);
    vi.resetModules();
    return import("./wails");
  }

  it("sends the nonce from the window URL with the text", async () => {
    const { writeDesktopClipboard } = await loadWithLocation(
      "/session/abc?token=t&clip=abc123",
    );
    const invoke = vi.fn();
    const target = { _wails: { invoke } } as unknown as Window;

    expect(writeDesktopClipboard("hello", target)).toBe(true);
    expect(invoke).toHaveBeenCalledWith("ocode:clipboard-write:abc123:hello");
  });

  it("keeps the nonce after the router rewrites the location", async () => {
    const { writeDesktopClipboard } = await loadWithLocation("/?clip=abc123");
    window.history.replaceState({}, "", "/session/next");
    const invoke = vi.fn();
    const target = { _wails: { invoke } } as unknown as Window;

    expect(writeDesktopClipboard("hi", target)).toBe(true);
    expect(invoke).toHaveBeenCalledWith("ocode:clipboard-write:abc123:hi");
  });

  it("sends nothing and reports false when the page has no nonce", async () => {
    const { writeDesktopClipboard } = await loadWithLocation(
      "/session/abc?token=t",
    );
    const invoke = vi.fn();
    const target = { _wails: { invoke } } as unknown as Window;

    expect(writeDesktopClipboard("hello", target)).toBe(false);
    expect(invoke).not.toHaveBeenCalled();
  });
});

type PrintStepBody = { id: string; seq?: number; data?: string; size?: number; chunks?: number };

function parsePrintMessage(message: string): { step: string; body: PrintStepBody } | null {
  const m = /^ocode:print-document-(start|chunk|end):abc123:(.*)$/s.exec(message);
  if (!m) return null;
  return { step: m[1], body: JSON.parse(m[2]) as PrintStepBody };
}

function decodeBase64Utf8(data: string): string {
  const binary = atob(data);
  return new TextDecoder().decode(Uint8Array.from(binary, (c) => c.charCodeAt(0)));
}

/** A fake desktop bridge that acks each print document message on the next tick (cmd/ocode-desktop/print.go). */
function printAckingBridge(refuseStep?: "start" | "chunk" | "end") {
  return vi.fn((message: string) => {
    const parsed = parsePrintMessage(message);
    if (!parsed) return;
    const detail = {
      id: parsed.body.id,
      step: parsed.step,
      seq: parsed.step === "chunk" ? parsed.body.seq : 0,
      ok: parsed.step !== refuseStep,
    };
    setTimeout(() => window.dispatchEvent(new CustomEvent("ocode:print-ack", { detail })), 0);
  });
}

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

describe("printDesktopDocument", () => {
  afterEach(() => {
    delete (window as Window & { _wails?: unknown })._wails;
    window.history.replaceState({}, "", "/");
    vi.resetModules();
  });

  // The nonce is read at module load, so each case loads a fresh copy.
  async function loadWithNonce() {
    window.history.replaceState({}, "", "/?clip=abc123");
    vi.resetModules();
    return import("./wails");
  }

  it("rejects and sends nothing when the page has no nonce", async () => {
    window.history.replaceState({}, "", "/session/abc?token=t");
    vi.resetModules();
    const { printDesktopDocument } = await import("./wails");
    const invoke = vi.fn();
    (window as Window & { _wails?: unknown })._wails = { invoke };

    await expect(printDesktopDocument("<p>doc</p>")).rejects.toThrow(
      "print: desktop bridge unavailable",
    );
    expect(invoke).not.toHaveBeenCalled();
  });

  it("streams the document as acked start → chunk → end messages", async () => {
    const { printDesktopDocument } = await loadWithNonce();
    const invoke = printAckingBridge();
    (window as Window & { _wails?: unknown })._wails = { invoke };
    const html = "<p>café 😀</p>";

    await printDesktopDocument(html);

    expect(invoke).toHaveBeenCalledTimes(3);
    const steps = invoke.mock.calls.map((c) => parsePrintMessage(c[0] as string));
    expect(steps.map((s) => s?.step)).toEqual(["start", "chunk", "end"]);
    expect(steps[1]?.body.seq).toBe(0);
    expect(decodeBase64Utf8(steps[1]?.body.data ?? "")).toBe(html);
    expect(steps[2]?.body).toMatchObject({
      id: steps[0]?.body.id,
      size: new TextEncoder().encode(html).length,
      chunks: 1,
    });
  });

  it("splits the document into chunks without splitting a surrogate pair", async () => {
    const { printDesktopDocument } = await loadWithNonce();
    const invoke = printAckingBridge();
    (window as Window & { _wails?: unknown })._wails = { invoke };
    const chars = 2 * 1024 * 1024; // PRINT_CHUNK_CHARS in wails.ts
    const html = "a".repeat(chars - 1) + "😀b";

    await printDesktopDocument(html);

    const steps = invoke.mock.calls.map((c) => parsePrintMessage(c[0] as string));
    const chunks = steps.filter((s) => s?.step === "chunk");
    expect(chunks).toHaveLength(2);
    expect(decodeBase64Utf8(chunks[0]?.body.data ?? "")).toBe("a".repeat(chars - 1));
    expect(decodeBase64Utf8(chunks[1]?.body.data ?? "")).toBe("😀b");
    const text = chunks.map((s) => decodeBase64Utf8(s?.body.data ?? "")).join("");
    expect(text).toBe(html);
    expect(text).not.toContain("\uFFFD");
    expect(steps[steps.length - 1]?.body).toMatchObject({
      size: new TextEncoder().encode(html).length,
      chunks: 2,
    });
  });

  it("posts each message only after the shell acks the one before", async () => {
    const { printDesktopDocument } = await loadWithNonce();
    const invoke = vi.fn();
    (window as Window & { _wails?: unknown })._wails = { invoke };

    const done = printDesktopDocument("<p>doc</p>");
    await flush();
    expect(invoke).toHaveBeenCalledTimes(1);
    const start = parsePrintMessage(invoke.mock.calls[0][0] as string);
    expect(start?.step).toBe("start");
    const id = start?.body.id ?? "";
    const ack = (step: string, seq: number) =>
      window.dispatchEvent(new CustomEvent("ocode:print-ack", { detail: { id, step, seq, ok: true } }));

    ack("start", 0);
    await flush();
    expect(invoke).toHaveBeenCalledTimes(2);
    expect(parsePrintMessage(invoke.mock.calls[1][0] as string)?.step).toBe("chunk");

    ack("chunk", 0);
    await flush();
    expect(invoke).toHaveBeenCalledTimes(3);
    expect(parsePrintMessage(invoke.mock.calls[2][0] as string)?.step).toBe("end");

    ack("end", 0);
    await expect(done).resolves.toBeUndefined();
  });

  it("encodes a full 2 MiB chunk of 3-byte characters as 8,388,608 base64 characters", async () => {
    const { printDesktopDocument } = await loadWithNonce();
    const invoke = printAckingBridge();
    (window as Window & { _wails?: unknown })._wails = { invoke };
    const chars = 2 * 1024 * 1024; // PRINT_CHUNK_CHARS in wails.ts
    const html = "世".repeat(chars);

    await printDesktopDocument(html);

    expect(invoke).toHaveBeenCalledTimes(3);
    const steps = invoke.mock.calls.map((c) => parsePrintMessage(c[0] as string));
    expect(steps.map((s) => s?.step)).toEqual(["start", "chunk", "end"]);
    expect(steps[1]?.body.data).toHaveLength(8_388_608);
    expect(atob(steps[1]?.body.data ?? "")).toHaveLength(3 * chars);
    expect(steps[2]?.body).toMatchObject({ size: 3 * chars, chunks: 1 });
  });

  it("ignores an ack on the save channel and waits for the print ack", async () => {
    const { printDesktopDocument } = await loadWithNonce();
    const invoke = vi.fn();
    (window as Window & { _wails?: unknown })._wails = { invoke };

    const done = printDesktopDocument("<p>doc</p>");
    await flush();
    expect(invoke).toHaveBeenCalledTimes(1);
    const id = parsePrintMessage(invoke.mock.calls[0][0] as string)?.body.id ?? "";
    const detail = (step: string, seq: number) => ({ id, step, seq, ok: true });

    window.dispatchEvent(new CustomEvent("ocode:save-ack", { detail: detail("start", 0) }));
    await flush();
    expect(invoke).toHaveBeenCalledTimes(1);

    window.dispatchEvent(new CustomEvent("ocode:print-ack", { detail: detail("start", 0) }));
    await flush();
    expect(invoke).toHaveBeenCalledTimes(2);
    window.dispatchEvent(new CustomEvent("ocode:print-ack", { detail: detail("chunk", 0) }));
    await flush();
    expect(invoke).toHaveBeenCalledTimes(3);
    window.dispatchEvent(new CustomEvent("ocode:print-ack", { detail: detail("end", 0) }));
    await expect(done).resolves.toBeUndefined();
  });

  it("rejects when the shell refuses a chunk, and sends no end", async () => {
    const { printDesktopDocument } = await loadWithNonce();
    const invoke = printAckingBridge("chunk");
    (window as Window & { _wails?: unknown })._wails = { invoke };

    await expect(printDesktopDocument("<p>doc</p>")).rejects.toThrow(
      "print: document refused by the desktop shell at chunk",
    );
    expect(invoke).toHaveBeenCalledTimes(2);
  });

  it("rejects and sends nothing when the document is over the cap", async () => {
    const { printDesktopDocument, MAX_PRINT_DOCUMENT_BYTES } = await loadWithNonce();
    const invoke = vi.fn();
    (window as Window & { _wails?: unknown })._wails = { invoke };
    // Only length is read before the guard fires, so the 512 MiB string is never allocated.
    const html = { length: MAX_PRINT_DOCUMENT_BYTES + 1 } as unknown as string;

    await expect(printDesktopDocument(html)).rejects.toThrow(
      `print: document is over the ${MAX_PRINT_DOCUMENT_BYTES}-byte print limit`,
    );
    expect(invoke).not.toHaveBeenCalled();
  });

  it("rejects when the desktop bridge is missing", async () => {
    const { printDesktopDocument } = await loadWithNonce();
    await expect(printDesktopDocument("<p>doc</p>")).rejects.toThrow(
      "print: document not sent, the desktop bridge is missing",
    );
  });
});
describe("openDesktopExternalURL", () => {
  afterEach(() => {
    window.history.replaceState({}, "", "/");
    vi.resetModules();
  });

  // wails.ts reads ?clip= once at module load, so each case loads a fresh copy
  // after setting the location it should see.
  async function loadWithNonce(path: string = "/?clip=abc123") {
    window.history.replaceState({}, "", path);
    vi.resetModules();
    return import("./wails");
  }

  it("sends the nonce from the window URL with the URL", async () => {
    const { openDesktopExternalURL } = await loadWithNonce();
    const invoke = vi.fn();
    const target = { _wails: { invoke } } as unknown as Window;

    expect(openDesktopExternalURL("https://example.com/a?b=c#d", target)).toBe(
      true,
    );
    expect(invoke).toHaveBeenCalledWith(
      "ocode:open-external:abc123:https://example.com/a?b=c#d",
    );
  });

  it("sends nothing and reports false when the page has no nonce", async () => {
    const { openDesktopExternalURL } = await loadWithNonce("/session/abc");
    const invoke = vi.fn();
    const target = { _wails: { invoke } } as unknown as Window;

    expect(openDesktopExternalURL("https://example.com", target)).toBe(false);
    expect(invoke).not.toHaveBeenCalled();
  });
});
