import { describe, expect, it, vi, afterEach } from "vitest";
import {
  getMobileSessionState,
  listMobileDevices,
  mobileStreamPath,
  startMobileSession,
  stopMobileSession,
} from "./mobile";

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("mobile API contract", () => {
  it("GET /api/mobile/devices", async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ devices: [] }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(listMobileDevices()).resolves.toEqual({ devices: [] });
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("/api/mobile/devices");
    expect(init.method).toBeUndefined();
  });

  it("POST /api/mobile/sessions with {serial}", async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ session_id: "s1" }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(startMobileSession({ serial: "abc" })).resolves.toEqual({ session_id: "s1" });
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("/api/mobile/sessions");
    expect(init.method).toBe("POST");
    expect(init.body).toBe('{"serial":"abc"}');
  });

  it("DELETE /api/mobile/sessions/{id} and GET /state", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse({}))
      .mockResolvedValueOnce(
        jsonResponse({
          session_id: "s1",
          serial: "abc",
          width: 1080,
          height: 2400,
          codec: "h264",
          active: true,
        }),
      );
    vi.stubGlobal("fetch", fetchMock);
    await expect(stopMobileSession("s 1")).resolves.toEqual({});
    expect(fetchMock.mock.calls[0][0]).toBe("/api/mobile/sessions/s%201");
    expect(fetchMock.mock.calls[0][1].method).toBe("DELETE");

    const state = await getMobileSessionState("s1");
    expect(state.active).toBe(true);
    expect(fetchMock.mock.calls[1][0]).toBe("/api/mobile/sessions/s1/state");
  });

  it("builds the WS stream URL through apiWsPath", () => {
    expect(mobileStreamPath("sess1")).toMatch(
      /^ws:\/\/.*\/api\/mobile\/sessions\/sess1\/stream$/,
    );
  });
});
