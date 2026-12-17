import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cancelRemoteFileLoad,
  decodeRemoteFileContent,
  getRemoteFileLoads,
  loadRemoteFile,
  resumeRemoteFileLoad,
  restartRemoteFileLoad,
  subscribeRemoteFileLoads,
} from "./remoteFileLoad";

vi.mock("../api/client", () => ({
  apiPath: (p: string) => p,
  authHeaders: () => ({}),
}));

const enc = (s: string) => new TextEncoder().encode(s);
const text = (b: Uint8Array) => new TextDecoder().decode(b);

/**
 * A 200 response that delivers `chunks` and then either ends or drops the
 * connection (a reader error). Pull-based so the error does not discard the
 * chunks that were already queued.
 */
function bodyResponse(chunks: Uint8Array[], { size, version = "v1", drop = false }: { size: number; version?: string; drop?: boolean }) {
  let i = 0;
  const stream = new ReadableStream<Uint8Array>({
    pull(controller) {
      if (i < chunks.length) {
        controller.enqueue(chunks[i++]);
        return;
      }
      if (drop) controller.error(new TypeError("connection reset"));
      else controller.close();
    },
  });
  return new Response(stream, {
    status: 200,
    headers: { "X-File-Size": String(size), "X-File-Version": version },
  });
}

function jsonError(status: number, error: string): Response {
  return new Response(JSON.stringify({ error }), { status });
}

const fetchMock = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>();

/** The query parameters of the Nth fetch call. */
function paramsOf(call: number): URLSearchParams {
  return new URL(String(fetchMock.mock.calls[call][0]), "http://localhost").searchParams;
}

beforeEach(() => {
  vi.useFakeTimers();
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
  vi.spyOn(console, "warn").mockImplementation(() => {});
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("loadRemoteFile", () => {
  it("streams the file and reports progress while bytes arrive", async () => {
    // A body the test feeds by hand, so progress can be observed between chunks.
    let push!: (s: string) => void;
    let end!: () => void;
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        push = (s) => controller.enqueue(enc(s));
        end = () => controller.close();
      },
    });
    fetchMock.mockResolvedValueOnce(
      new Response(stream, { status: 200, headers: { "X-File-Size": "6", "X-File-Version": "v1" } }),
    );

    const pending = loadRemoteFile("raw", "docs/a.pdf", "/proj", "me@box");
    await vi.advanceTimersByTimeAsync(10);
    push("abc");
    await vi.advanceTimersByTimeAsync(150); // past the 100ms progress throttle
    expect(getRemoteFileLoads()).toEqual([
      expect.objectContaining({ name: "a.pdf", received: 3, total: 6, status: "loading" }),
    ]);

    push("def");
    end();
    const bytes = await pending;
    expect(text(bytes)).toBe("abcdef");
    expect(getRemoteFileLoads()).toEqual([]);
  });

  it("resumes from the received offset with the version after a dropped connection", async () => {
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("abc")], { size: 6, drop: true }));
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("def")], { size: 6 }));

    const pending = loadRemoteFile("content", "src/a.ts", "/proj", "me@box");
    await vi.runAllTimersAsync();

    expect(text(await pending)).toBe("abcdef");
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(paramsOf(0).get("offset")).toBe("0");
    expect(paramsOf(1).get("offset")).toBe("3");
    expect(paramsOf(1).get("version")).toBe("v1");
    expect(paramsOf(1).get("host")).toBe("me@box");
  });

  it("parks in failed after three retries, and Resume finishes the load", async () => {
    for (let n = 0; n < 4; n++) fetchMock.mockRejectedValueOnce(new TypeError("network down"));
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("hello")], { size: 5 }));

    const pending = loadRemoteFile("content", "src/a.ts", "/proj", "me@box");
    await vi.runAllTimersAsync();

    expect(fetchMock).toHaveBeenCalledTimes(4);
    const [failed] = getRemoteFileLoads();
    expect(failed).toMatchObject({ status: "failed", attempt: 3 });
    expect(failed.lastError).toContain("network down");

    resumeRemoteFileLoad(failed.id);
    expect(text(await pending)).toBe("hello");
    expect(fetchMock).toHaveBeenCalledTimes(5);
  });

  it("Restart drops the received bytes and requests offset 0 with no version", async () => {
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("abc")], { size: 6, drop: true }));
    for (let n = 0; n < 3; n++) fetchMock.mockRejectedValueOnce(new TypeError("network down"));

    const pending = loadRemoteFile("content", "src/a.ts", "/proj", "me@box");
    await vi.runAllTimersAsync();

    const [failed] = getRemoteFileLoads();
    expect(failed).toMatchObject({ status: "failed", received: 3 });

    fetchMock.mockResolvedValueOnce(bodyResponse([enc("abcdef")], { size: 6 }));
    restartRemoteFileLoad(failed.id);
    expect(text(await pending)).toBe("abcdef");
    expect(paramsOf(4).get("offset")).toBe("0");
    expect(paramsOf(4).has("version")).toBe(false);
  });

  it("Cancel during a backoff wait rejects with an AbortError", async () => {
    fetchMock.mockRejectedValueOnce(new TypeError("network down"));

    const outcome = loadRemoteFile("content", "src/a.ts", "/proj", "me@box").then(
      () => "resolved",
      (err: unknown) => err,
    );
    await vi.advanceTimersByTimeAsync(10);
    const [waiting] = getRemoteFileLoads();
    expect(waiting.status).toBe("reconnecting");

    cancelRemoteFileLoad(waiting.id);
    const err = await outcome;
    expect(err).toBeInstanceOf(DOMException);
    expect((err as DOMException).name).toBe("AbortError");
    expect(getRemoteFileLoads()).toEqual([]);
  });

  it("Cancel aborts the in-flight request and rejects with an AbortError", async () => {
    fetchMock.mockImplementationOnce(
      (_url, init) =>
        new Promise<Response>((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        }),
    );

    const outcome = loadRemoteFile("content", "src/a.ts", "/proj", "me@box").then(
      () => "resolved",
      (err: unknown) => err,
    );
    await vi.advanceTimersByTimeAsync(10);
    cancelRemoteFileLoad(getRemoteFileLoads()[0].id);

    const err = await outcome;
    expect((err as DOMException).name).toBe("AbortError");
    expect(fetchMock.mock.calls[0][1]?.signal?.aborted).toBe(true);
  });

  it("rejects a non-retryable 404 at once with the server's message", async () => {
    fetchMock.mockResolvedValueOnce(jsonError(404, "path is outside the project root"));

    await expect(loadRemoteFile("content", "/etc/hosts", "/proj", "me@box")).rejects.toThrow(
      "path is outside the project root",
    );
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(getRemoteFileLoads()).toEqual([]);
  });

  it("on 409 discards the bytes and starts again from offset 0 with no version", async () => {
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("abc")], { size: 6, drop: true }));
    fetchMock.mockResolvedValueOnce(jsonError(409, "file changed"));
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("xyzxyz")], { size: 6, version: "v2" }));

    const pending = loadRemoteFile("content", "src/a.ts", "/proj", "me@box");
    await vi.runAllTimersAsync();

    expect(text(await pending)).toBe("xyzxyz");
    expect(paramsOf(2).get("offset")).toBe("0");
    expect(paramsOf(2).has("version")).toBe(false);
  });

  it("notifies subscribers when a load starts and when it settles", async () => {
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("ok")], { size: 2 }));
    const listener = vi.fn();
    const unsubscribe = subscribeRemoteFileLoads(listener);

    await loadRemoteFile("content", "src/a.ts", "/proj", "me@box");
    unsubscribe();

    expect(listener).toHaveBeenCalled();
    expect(getRemoteFileLoads()).toEqual([]);
  });
});

describe("decodeRemoteFileContent", () => {
  it("decodes a UTF-16LE BOM file, drops the BOM, and is not binary", () => {
    const bytes = new Uint8Array([0xff, 0xfe, 0x68, 0x00, 0x69, 0x00]);
    expect(decodeRemoteFileContent(bytes)).toEqual({ content: "hi", is_binary: false });
  });

  it("decodes UTF-16BE and joins surrogate pairs", () => {
    // "A" then U+1F600 (surrogates D83D DE00), big-endian.
    const bytes = new Uint8Array([0xfe, 0xff, 0x00, 0x41, 0xd8, 0x3d, 0xde, 0x00]);
    expect(decodeRemoteFileContent(bytes)).toEqual({ content: "A\u{1F600}", is_binary: false });
  });

  it("checks UTF-32LE before UTF-16LE", () => {
    const bytes = new Uint8Array([0xff, 0xfe, 0x00, 0x00, 0x41, 0x00, 0x00, 0x00]);
    expect(decodeRemoteFileContent(bytes)).toEqual({ content: "A", is_binary: false });
  });

  it("keeps a UTF-8 BOM in the text", () => {
    const bytes = new Uint8Array([0xef, 0xbb, 0xbf, 0x61]);
    expect(decodeRemoteFileContent(bytes)).toEqual({ content: "\uFEFFa", is_binary: false });
  });

  it("reports a NUL byte in untagged bytes as binary", () => {
    expect(decodeRemoteFileContent(new Uint8Array([0x61, 0x00, 0x62])).is_binary).toBe(true);
  });

  it("reports plain UTF-8 text as not binary", () => {
    expect(decodeRemoteFileContent(enc("hello"))).toEqual({ content: "hello", is_binary: false });
  });
});

describe("loadRemoteFile abort signal", () => {
  it("rejects at once, with no request and no card, when the signal is already aborted", async () => {
    const ac = new AbortController();
    ac.abort();
    await expect(loadRemoteFile("content", "src/a.ts", "/proj", "me@box", ac.signal)).rejects.toMatchObject({
      name: "AbortError",
    });
    expect(fetchMock).not.toHaveBeenCalled();
    expect(getRemoteFileLoads()).toEqual([]);
  });

  it("aborting the signal cancels the in-flight request, removes the card and rejects with an AbortError", async () => {
    fetchMock.mockImplementationOnce(
      (_url, init) =>
        new Promise<Response>((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        }),
    );
    const ac = new AbortController();
    const outcome = loadRemoteFile("content", "src/a.ts", "/proj", "me@box", ac.signal).then(
      () => "resolved",
      (err: unknown) => err,
    );
    await vi.advanceTimersByTimeAsync(10);
    expect(getRemoteFileLoads()).toHaveLength(1);

    ac.abort();
    const err = await outcome;
    expect((err as DOMException).name).toBe("AbortError");
    expect(fetchMock.mock.calls[0][1]?.signal?.aborted).toBe(true);
    expect(getRemoteFileLoads()).toEqual([]);
  });

  it("aborting while parked as failed ends the load and removes its card", async () => {
    for (let i = 0; i < 4; i++) fetchMock.mockRejectedValueOnce(new TypeError("network down"));
    const ac = new AbortController();
    const outcome = loadRemoteFile("content", "src/a.ts", "/proj", "me@box", ac.signal).then(
      () => "resolved",
      (err: unknown) => err,
    );
    await vi.runAllTimersAsync();
    expect(getRemoteFileLoads()[0].status).toBe("failed");

    ac.abort();
    const err = await outcome;
    expect((err as DOMException).name).toBe("AbortError");
    expect(getRemoteFileLoads()).toEqual([]);
  });

  it("an abort that lands as the backoff timer fires starts no further request", async () => {
    fetchMock.mockRejectedValueOnce(new TypeError("network down"));
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("abc")], { size: 3 }));
    const ac = new AbortController();
    const outcome = loadRemoteFile("content", "src/a.ts", "/proj", "me@box", ac.signal).then(
      () => "resolved",
      (err: unknown) => err,
    );
    await vi.advanceTimersByTimeAsync(10);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    // The backoff timer fires and the abort lands before the awaiting loop
    // continues: no record is left to reject, so the loop itself must notice.
    vi.advanceTimersByTime(1000);
    ac.abort();

    const err = await outcome;
    expect((err as DOMException).name).toBe("AbortError");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(getRemoteFileLoads()).toEqual([]);
  });

  it("removes its abort listener when the load settles", async () => {
    fetchMock.mockResolvedValueOnce(bodyResponse([enc("abc")], { size: 3 }));
    const ac = new AbortController();
    const removeSpy = vi.spyOn(ac.signal, "removeEventListener");
    await loadRemoteFile("content", "src/a.ts", "/proj", "me@box", ac.signal);
    expect(removeSpy).toHaveBeenCalledWith("abort", expect.any(Function));
  });
});
