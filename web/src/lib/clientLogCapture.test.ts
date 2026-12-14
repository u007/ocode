import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const FLAG = "__ocodeClientLogCapture__";
const LEVELS = ["debug", "info", "log", "warn", "error"] as const;

type Sent = { window: string; entries: Array<{ level: string; message: string }> };

function sentEntries(fetchMock: ReturnType<typeof vi.fn>): Sent["entries"] {
  return fetchMock.mock.calls.flatMap(([, init]) => (JSON.parse((init as RequestInit).body as string) as Sent).entries);
}

/** Installs the capture and starts sending, the way main.tsx does after the migration. */
async function startCapture() {
  const mod = await import("./clientLogCapture");
  mod.installClientLogCapture();
  await mod.startClientLogSending();
  return mod;
}

describe("clientLogCapture", () => {
  let fetchMock: ReturnType<typeof vi.fn>;
  let saved: Record<(typeof LEVELS)[number], (...args: unknown[]) => void>;

  beforeEach(() => {
    vi.useFakeTimers();
    vi.resetModules();
    delete (globalThis as Record<string, unknown>)[FLAG];
    fetchMock = vi.fn(() => Promise.resolve(new Response(null, { status: 204 })));
    vi.stubGlobal("fetch", fetchMock);
    saved = {} as typeof saved;
    for (const level of LEVELS) saved[level] = console[level];
  });

  afterEach(() => {
    for (const level of LEVELS) console[level] = saved[level];
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("runs the original console call and posts the entry in one batch", async () => {
    const original = vi.fn();
    console.log = original;
    await startCapture();

    console.log("hello", { a: 1 });
    expect(original).toHaveBeenCalledWith("hello", { a: 1 });
    expect(fetchMock).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(2_000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(String(url)).toContain("/api/client-logs");
    expect(init.method).toBe("POST");
    expect(sentEntries(fetchMock)).toEqual([{ level: "log", message: 'hello {"a":1}', time: expect.any(String) }]);
  });

  it("holds entries until sending starts, so nothing loads the app early", async () => {
    console.log = vi.fn();
    const mod = await import("./clientLogCapture");
    mod.installClientLogCapture();

    console.log("before start");
    await vi.advanceTimersByTimeAsync(10_000);
    expect(fetchMock).not.toHaveBeenCalled();

    await mod.startClientLogSending();
    await vi.advanceTimersByTimeAsync(2_000);
    expect(sentEntries(fetchMock).map((e) => e.message)).toEqual(["before start"]);
  });

  it("does not feed its own send failure back into the capture", async () => {
    const errorSpy = vi.fn();
    console.error = errorSpy;
    fetchMock.mockImplementation(() => Promise.reject(new Error("offline")));
    await startCapture();

    console.log("one");
    await vi.advanceTimersByTimeAsync(2_000);
    await vi.advanceTimersByTimeAsync(20_000);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(errorSpy).not.toHaveBeenCalled();
  });

  it("bounds the queue and drops the oldest entries first", async () => {
    console.log = vi.fn();
    const mod = await import("./clientLogCapture");
    mod.installClientLogCapture();
    for (let i = 0; i < 400; i++) console.log(`m${i}`);
    await mod.startClientLogSending();
    for (let i = 0; i < 20; i++) await vi.advanceTimersByTimeAsync(2_000);

    const sent = sentEntries(fetchMock).map((e) => e.message);
    expect(sent.length).toBeLessThanOrEqual(300);
    expect(sent).not.toContain("m0");
    expect(sent).toContain("m399");
    for (const call of fetchMock.mock.calls) {
      expect((JSON.parse((call[1] as RequestInit).body as string) as Sent).entries.length).toBeLessThanOrEqual(50);
    }
  });

  it("never throws on a circular value", async () => {
    console.log = vi.fn();
    await startCapture();

    const circular: Record<string, unknown> = {};
    circular.self = circular;
    expect(() => console.log(circular)).not.toThrow();
    await vi.advanceTimersByTimeAsync(2_000);
    expect(sentEntries(fetchMock)).toHaveLength(1);
  });

  it("installs once, so a second call does not double-capture", async () => {
    console.log = vi.fn();
    const mod = await startCapture();
    mod.installClientLogCapture();

    console.log("only once");
    await vi.advanceTimersByTimeAsync(2_000);
    expect(sentEntries(fetchMock)).toHaveLength(1);
  });

  it("captures uncaught window errors as error entries", async () => {
    console.log = vi.fn();
    await startCapture();

    window.dispatchEvent(new ErrorEvent("error", { message: "boom in widget" }));
    await vi.advanceTimersByTimeAsync(2_000);

    const entries = sentEntries(fetchMock);
    expect(entries.some((e) => e.level === "error" && e.message.includes("boom in widget"))).toBe(true);
  });
});
