import { describe, it, expect, afterEach, vi } from "vitest";
import { api } from "./client";
import type { VeloStatus } from "./types";

// Velo's two calls. Each stubs global fetch and checks the verb, the path and
// that a remote host goes through /api/remote/{host} (never built by hand).

const STATUS: VeloStatus = {
  enabled: true,
  state: "running",
  pid: 4242,
  binary: "/usr/local/bin/velo",
  version: "0.3.0",
  store: "/work/proj/.velo",
  last_snapshot: "2026-12-11T10:00:00Z",
  configured_binary: "/opt/velo",
};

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

describe("velo client methods", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("getVeloStatus GETs the status path with the project query and the host prefix", async () => {
    const fn = stubFetch(jsonResponse(JSON.stringify(STATUS)));
    await expect(api.getVeloStatus("/work/proj", "host-a")).resolves.toEqual(STATUS);
    const { url, init } = callOf(fn);
    expect(url).toContain("/api/remote/host-a/api/velo/status");
    expect(url).toContain("project=%2Fwork%2Fproj");
    expect(init.method ?? "GET").toBe("GET");
  });

  it("setVelo PUTs /api/velo through the remote host and sends exactly the input", async () => {
    const fn = stubFetch(jsonResponse(JSON.stringify(STATUS)));
    await expect(
      api.setVelo({ project: "/work/proj", enabled: true }, "host-a"),
    ).resolves.toEqual(STATUS);
    const { url, init } = callOf(fn);
    expect(url).toContain("/api/remote/host-a/api/velo");
    expect(init.method).toBe("PUT");
    expect(JSON.parse(String(init.body))).toEqual({ project: "/work/proj", enabled: true });
  });

  it("setVelo keeps an explicit binary override in the body", async () => {
    const fn = stubFetch(jsonResponse(JSON.stringify(STATUS)));
    await api.setVelo({ project: "/work/proj", enabled: false, binary: "/opt/velo" });
    const { url, init } = callOf(fn);
    expect(url).not.toContain("/api/remote/");
    expect(JSON.parse(String(init.body))).toEqual({
      project: "/work/proj",
      enabled: false,
      binary: "/opt/velo",
    });
  });
});
