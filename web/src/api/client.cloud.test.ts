import { beforeEach, describe, expect, it, vi } from "vitest";

/**
 * Pinned hub-cloud wire contract. These methods are the only bridge the
 * Settings UI has to kakiit-brokered connectors, so a wrong URL, verb, body
 * key or un-encoded query param here silently breaks every project. Project
 * paths contain spaces and slashes — encoding is load-bearing, not cosmetic.
 */
function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("hub cloud connector client", () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.resetModules();
    window.history.replaceState(null, "", "/");
    fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
  });

  it("lists hub connections with an encoded project and the host", async () => {
    fetchSpy.mockResolvedValue(jsonResponse([{ provider: "dropbox" }]));
    const { api } = await import("./client");
    await api.listHubCloudConnections("/work/my app", "user@box");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/connections?project=%2Fwork%2Fmy%20app&host=user%40box",
    );
  });

  it("registers the callback with a PUT and snake_case body", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ ok: true }));
    const { api } = await import("./client");
    await api.registerHubCloudCallback(
      "/work/app",
      "inst-1",
      "http://127.0.0.1:4321/callback",
      "user@box",
    );
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/oauth/kakiit/callback/register?project=%2Fwork%2Fapp&host=user%40box",
    );
    const init = fetchSpy.mock.calls[0][1] as RequestInit;
    expect(init.method).toBe("PUT");
    expect(JSON.parse(init.body as string)).toEqual({
      install_id: "inst-1",
      callback_url: "http://127.0.0.1:4321/callback",
    });
  });

  it("starts hub OAuth with the four pinned body keys", async () => {
    fetchSpy.mockResolvedValue(
      jsonResponse({ auth_url: "https://dropbox.test/auth" }),
    );
    const { api } = await import("./client");
    await api.startHubCloudOAuth(
      "/work/app",
      {
        provider: "dropbox",
        connector_id: "kakiit",
        install_id: "install-1",
        client_state: "cs-1",
        code_challenge: "chal-1",
      },
      "user@box",
    );
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/oauth/kakiit/start?project=%2Fwork%2Fapp&host=user%40box",
    );
    const init = fetchSpy.mock.calls[0][1] as RequestInit;
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({
      provider: "dropbox",
      connector_id: "kakiit",
      install_id: "install-1",
      client_state: "cs-1",
      code_challenge: "chal-1",
    });
  });

  it("redeems a one-time code with the verifier and client state", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ connection_id: "cx-1" }));
    const { api } = await import("./client");
    await api.redeemHubCloudCode(
      "/work/app",
      { code: "one-time", code_verifier: "verifier", client_state: "cs-1" },
      "user@box",
    );
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/oauth/kakiit/return?project=%2Fwork%2Fapp&host=user%40box",
    );
    const init = fetchSpy.mock.calls[0][1] as RequestInit;
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({
      code: "one-time",
      code_verifier: "verifier",
      client_state: "cs-1",
    });
  });

  it("refreshes a token by connection id", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ access_token: "t" }));
    const { api } = await import("./client");
    await api.refreshHubCloudToken("/work/app", "cx/1", "user@box");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/token/refresh?project=%2Fwork%2Fapp&host=user%40box",
    );
    const init = fetchSpy.mock.calls[0][1] as RequestInit;
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({ connection_id: "cx/1" });
  });

  it("disconnects with a DELETE and both query params encoded", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ ok: true }));
    const { api } = await import("./client");
    await api.disconnectHubCloud("/work/app", "cx 1", "user@box");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/oauth/kakiit/disconnect?project=%2Fwork%2Fapp&host=user%40box&connection_id=cx%201",
    );
    expect((fetchSpy.mock.calls[0][1] as RequestInit).method).toBe("DELETE");
  });

  it("threads the remote host into the URL query and omits it when local", async () => {
    fetchSpy.mockResolvedValue(jsonResponse([]));
    const { api } = await import("./client");

    await api.listHubCloudConnections("/work/app", "wsl:Ubuntu-22.04");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/wsl%3AUbuntu-22.04/api/cloud/connections?project=%2Fwork%2Fapp&host=wsl%3AUbuntu-22.04",
    );

    fetchSpy.mockClear();
    fetchSpy.mockResolvedValue(jsonResponse([]));
    await api.listHubCloudConnections("/work/app");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/cloud/connections?project=%2Fwork%2Fapp",
    );
  });
});

describe("cloud connector file routes", () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.resetModules();
    window.history.replaceState(null, "", "/");
    fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
  });

  it("sends project only when given (hub), never for a local connector", async () => {
    fetchSpy.mockResolvedValue(jsonResponse([]));
    const { api } = await import("./client");

    await api.browseCloudConnector("abc123", "", undefined, "/work/app");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/cloud/browse?id=abc123&path=&project=%2Fwork%2Fapp",
    );

    fetchSpy.mockClear();
    fetchSpy.mockResolvedValue(jsonResponse([]));
    await api.browseCloudConnector("gdrive-main", "");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/cloud/browse?id=gdrive-main&path=",
    );
  });

  it("downloads the file's bytes untouched, not parsed as JSON", async () => {
    const bytes = new Uint8Array([0xff, 0xd8, 0x00, 0x7b]);
    fetchSpy.mockResolvedValue(
      new Response(bytes, {
        status: 200,
        headers: { "Content-Type": "application/octet-stream" },
      }),
    );
    const { api } = await import("./client");

    const res = await api.downloadCloudConnector("cx1", "docs/a.bin", "user@box", "/work/app");
    expect(new Uint8Array(await res.arrayBuffer())).toEqual(bytes);
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/read?id=cx1&path=docs%2Fa.bin&project=%2Fwork%2Fapp",
    );
  });

  it("treats a not-logged-in kakiit answer as an empty hub list, not a failure", async () => {
    fetchSpy.mockResolvedValue(
      new Response("not logged in to kakiit\n", {
        status: 409,
        headers: { "Content-Type": "text/plain" },
      }),
    );
    const { api } = await import("./client");

    await expect(api.listHubCloudConnections("/work/app")).resolves.toEqual([]);
  });

  it("still rejects any other conflict from the hub list", async () => {
    fetchSpy.mockResolvedValue(
      new Response("project not allowed\n", {
        status: 409,
        headers: { "Content-Type": "text/plain" },
      }),
    );
    const { api } = await import("./client");

    await expect(api.listHubCloudConnections("/work/app")).rejects.toThrow(/project not allowed/);
  });

  it("uploads multipart with project in the query and no JSON content type", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ status: "ok" }));
    const { api } = await import("./client");
    const file = new File(["hi"], "a.txt", { type: "text/plain" });

    await api.uploadCloudConnector("cx1", "a.txt", file, undefined, "/work/app");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/cloud/upload?project=%2Fwork%2Fapp",
    );
    const init = fetchSpy.mock.calls[0][1] as RequestInit;
    expect(init.body).toBeInstanceOf(FormData);
    expect(new Headers(init.headers).has("Content-Type")).toBe(false);
  });

  it("writes and deletes with project in the query only for hub connections", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ status: "ok" }));
    const { api } = await import("./client");

    await api.writeCloudConnector("cx1", "a.md", "body", "user@box", "/work/app");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/remote/user%40box/api/cloud/write?project=%2Fwork%2Fapp",
    );

    fetchSpy.mockClear();
    fetchSpy.mockResolvedValue(jsonResponse({ status: "ok" }));
    await api.deleteCloudConnector("gdrive-main", "a.md");
    expect(fetchSpy.mock.calls[0][0]).toBe(
      "/api/cloud/delete?connector_id=gdrive-main&path=a.md",
    );
  });
});
