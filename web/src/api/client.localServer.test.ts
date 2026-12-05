import { describe, it, expect, afterEach, vi } from "vitest";
import { api, ApiError } from "./client";

// The Server tab's four calls. Each stubs global fetch and checks the verb,
// the path and, for PUT, that the body is exactly the three contract fields.

function jsonResponse(body: string, status = 200): Response {
  return new Response(body, { status, headers: { "Content-Type": "application/json" } });
}

function stubFetch(response: Response) {
  const fn = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => response);
  vi.stubGlobal("fetch", fn);
  return fn;
}

function callOf(fn: ReturnType<typeof stubFetch>): { url: string; init: RequestInit } {
  const [input, init] = fn.mock.calls[0];
  return { url: String(input), init: init ?? {} };
}

describe("local server client methods", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("getLocalServer GETs /api/local/server and returns the parsed info", async () => {
    const info = {
      enabled: true,
      port: 8080,
      max_loaded: 2,
      api_key_set: false,
      status: "listening",
      error: "",
      base_url: "http://127.0.0.1:8080",
    };
    const fn = stubFetch(jsonResponse(JSON.stringify(info)));
    await expect(api.getLocalServer()).resolves.toEqual(info);
    const { url, init } = callOf(fn);
    expect(url).toContain("/api/local/server");
    expect(url).not.toContain("/key");
    expect(init.method ?? "GET").toBe("GET");
  });

  it("updateLocalServer PUTs exactly enabled, port and max_loaded", async () => {
    const fn = stubFetch(
      jsonResponse(
        JSON.stringify({
          enabled: true,
          port: 9000,
          max_loaded: 4,
          api_key_set: false,
          status: "listening",
          error: "",
          base_url: "http://127.0.0.1:9000",
        }),
      ),
    );
    // A wider object must not leak its extra fields into the body.
    const req = { enabled: true, port: 9000, max_loaded: 4, status: "listening" };
    await api.updateLocalServer(req);
    const { url, init } = callOf(fn);
    expect(url).toContain("/api/local/server");
    expect(init.method).toBe("PUT");
    expect(JSON.parse(String(init.body))).toEqual({ enabled: true, port: 9000, max_loaded: 4 });
  });

  it("updateLocalServer surfaces a 400 as an ApiError with the server's message", async () => {
    stubFetch(jsonResponse(JSON.stringify({ error: "port must be 1024..65535" }), 400));
    await expect(api.updateLocalServer({ enabled: true, port: 80, max_loaded: 2 })).rejects.toMatchObject({
      status: 400,
      message: "port must be 1024..65535",
    });
    await expect(api.updateLocalServer({ enabled: true, port: 80, max_loaded: 2 })).rejects.toBeInstanceOf(
      ApiError,
    );
  });

  it("createLocalServerKey POSTs to the key path and returns the key once", async () => {
    const fn = stubFetch(jsonResponse(JSON.stringify({ api_key: "sk-local-abc" })));
    await expect(api.createLocalServerKey()).resolves.toEqual({ api_key: "sk-local-abc" });
    const { url, init } = callOf(fn);
    expect(url).toContain("/api/local/server/key");
    expect(init.method).toBe("POST");
  });

  it("removeLocalServerKey DELETEs the key path and resolves on 204", async () => {
    const fn = stubFetch(new Response(null, { status: 204 }));
    await expect(api.removeLocalServerKey()).resolves.toBeUndefined();
    const { url, init } = callOf(fn);
    expect(url).toContain("/api/local/server/key");
    expect(init.method).toBe("DELETE");
  });
});
