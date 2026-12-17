import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./client";

// Chat folder wire contract: `active_cwd` rides only on the request that
// creates a session, `project_path` stays the checkout root, and the cwd
// setter targets the session's own host.

function okJSON(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
}

function sentBody(spy: ReturnType<typeof vi.spyOn>, call = 0): Record<string, unknown> {
  const init = (spy.mock.calls[call] as unknown[])[1] as RequestInit;
  return JSON.parse(String(init.body)) as Record<string, unknown>;
}

describe("api.chat chat folder", () => {
  let spy: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    spy = vi.spyOn(globalThis, "fetch").mockResolvedValue(okJSON({ sessionId: "ses_new" }));
  });
  afterEach(() => spy.mockRestore());

  it("sends active_cwd on the creating request and keeps project_path as the checkout root (local)", async () => {
    await api.chat(
      "hello",
      undefined,
      undefined,
      "new-1",
      "/proj",
      undefined,
      undefined,
      "/proj/src/lib",
    );
    const body = sentBody(spy);
    expect(body.active_cwd).toBe("/proj/src/lib");
    expect(body.project_path).toBe("/proj");
    expect(String((spy.mock.calls[0] as unknown[])[0])).toContain("/api/chat");
    expect(String((spy.mock.calls[0] as unknown[])[0])).not.toContain("/api/remote/");
  });

  it("keeps project_path and the remote route unchanged when a folder is sent to a remote host", async () => {
    await api.chat(
      "hello",
      undefined,
      undefined,
      "new-2",
      "/srv/app",
      "devbox",
      undefined,
      "/srv/app/src",
    );
    const body = sentBody(spy);
    expect(body.active_cwd).toBe("/srv/app/src");
    expect(body.project_path).toBe("/srv/app");
    expect(String((spy.mock.calls[0] as unknown[])[0])).toContain("/api/remote/devbox/api/chat");
  });

  it("omits active_cwd when no folder is chosen", async () => {
    await api.chat("hello", undefined, undefined, "new-3", "/proj");
    const body = sentBody(spy);
    expect("active_cwd" in body).toBe(false);
    expect(body.project_path).toBe("/proj");
  });
});

describe("api.sendMessage on an existing session", () => {
  it("never carries active_cwd", async () => {
    const spy = vi.spyOn(globalThis, "fetch").mockResolvedValue(okJSON({ status: "ok" }));
    await api.sendMessage("ses_existing", "hi", undefined, undefined, "/proj");
    const body = sentBody(spy);
    expect("active_cwd" in body).toBe(false);
    spy.mockRestore();
  });
});

describe("api.setSessionCwd", () => {
  let spy: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    spy = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      okJSON({ cwd: "/proj", active_cwd: "/proj/src" }),
    );
  });
  afterEach(() => spy.mockRestore());

  it("PUTs the folder to the session's cwd route", async () => {
    const res = await api.setSessionCwd("ses_1", "/proj/src");
    const [url, init] = spy.mock.calls[0] as unknown[];
    expect(String(url)).toContain("/api/sessions/ses_1/cwd");
    expect((init as RequestInit).method).toBe("PUT");
    expect(sentBody(spy)).toEqual({ path: "/proj/src" });
    expect(res).toEqual({ cwd: "/proj", active_cwd: "/proj/src" });
  });

  it('sends an empty path to return to the project root', async () => {
    await api.setSessionCwd("ses_1", "");
    expect(sentBody(spy)).toEqual({ path: "" });
  });

  it("routes through the session's remote host", async () => {
    await api.setSessionCwd("ses_1", "/srv/app/src", "devbox");
    expect(String((spy.mock.calls[0] as unknown[])[0])).toContain("/api/remote/devbox/api/sessions/ses_1/cwd");
  });
});

describe("api.browseDirectory remote project", () => {
  it("sends the saved project in X-Ocode-Project with a host", async () => {
    const spy = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      okJSON({ current_path: "/srv/app", parent_path: "/srv", directories: [] }),
    );
    await api.browseDirectory("/srv/app/src", "devbox", "/srv/app");
    const [url, init] = spy.mock.calls[0] as unknown[];
    expect(String(url)).toContain("/api/remote/devbox/api/browse?path=");
    const headers = new Headers((init as RequestInit).headers);
    expect(headers.get("X-Ocode-Project")).toBe("/srv/app");
    spy.mockRestore();
  });

  it("local browse sends no project header", async () => {
    const spy = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      okJSON({ current_path: "/", parent_path: "", directories: [] }),
    );
    await api.browseDirectory("/proj");
    const [url, init] = spy.mock.calls[0] as unknown[];
    expect(String(url)).not.toContain("/api/remote/");
    expect(new Headers((init as RequestInit).headers).get("X-Ocode-Project")).toBeNull();
    spy.mockRestore();
  });
});
