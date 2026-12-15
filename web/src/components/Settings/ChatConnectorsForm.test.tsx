import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import ChatConnectorsForm from "./ChatConnectorsForm";
import { api, authHeaders } from "../../api/client";

vi.mock("../../api/client", () => ({
  api: { getSyncURLConfig: vi.fn() },
  apiPath: (path: string) => path,
  authHeaders: vi.fn(() => ({})),
}));

// The bus auto-starts a long-lived SSE fetch on first subscribe; the form only
// needs a no-op unsubscribe here.
vi.mock("../../lib/eventBus", () => ({
  eventBus: { on: () => () => {} },
}));

const mockSyncConfig = vi.mocked(api.getSyncURLConfig);

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  vi.clearAllMocks();
  mockSyncConfig.mockResolvedValue({
    sync_url: "",
    resolved_url: "https://hub.mercstudio.com",
  });
  fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    // load() fetches /api/messaging/accounts explicitly; /api/messaging/sync is
    // exercised by the sync-push test below. Anything else fails loudly so an
    // unmocked call never passes silently.
    if (url === "/api/messaging/accounts") {
      return { ok: true, json: async () => [] };
    }
    if (url === "/api/messaging/sync") {
      return { ok: true, json: async () => [] };
    }
    throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url}`);
  });
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("ChatConnectorsForm — messaging sync target", () => {
  it("shows the server-resolved sync target and no editable URL input", async () => {
    render(<ChatConnectorsForm />);

    await waitFor(() =>
      expect(screen.getByText(/hub\.mercstudio\.com/)).toBeTruthy(),
    );
    expect(screen.queryByPlaceholderText(/sync url/i)).toBeNull();
    expect(screen.queryByRole("textbox", { name: /sync url/i })).toBeNull();
  });

  it("pushes without a url so the server resolves the hub itself", async () => {
    render(<ChatConnectorsForm />);

    fireEvent.click(screen.getByRole("button", { name: /sync push/i }));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([input]) => String(input) === "/api/messaging/sync",
      );
      expect(call).toBeTruthy();
      expect(JSON.parse(String(call![1].body))).toEqual({ dir: "push" });
    });
  });
});

describe("ChatConnectorsForm — add and test", () => {
  let lastPostBody: string | null;

  beforeEach(() => {
    lastPostBody = null;
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: any) => {
      const url = String(input);
      const method = (init && init.method) || "GET";
      if (url === "/api/messaging/accounts" && method === "GET") {
        return { ok: true, json: async () => [] };
      }
      if (url === "/api/messaging/accounts" && method === "POST") {
        lastPostBody = init?.body ?? null;
        return { ok: true, status: 200, json: async () => ({ id: "tg-1" }) };
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url} ${method}`);
    });
  });

  it("posts credentials on add, reloads, and reports success", async () => {
    render(<ChatConnectorsForm />);
    await waitFor(() => expect(screen.getByText(/hub\.mercstudio\.com/)).toBeTruthy());

    fireEvent.change(screen.getByPlaceholderText("Bot token"), {
      target: { value: "123456:ABC" },
    });
    fireEvent.click(screen.getByRole("button", { name: /add account/i }));

    await waitFor(() => expect(lastPostBody).not.toBeNull());
    expect(JSON.parse(String(lastPostBody))).toMatchObject({
      provider: "telegram",
      label: "",
      credentials: "123456:ABC",
    });
    await waitFor(() => expect(screen.getByText(/Account added./)).toBeTruthy());
  });

  it("sends the session bearer token on add", async () => {
    vi.mocked(authHeaders).mockReturnValue({ Authorization: "Bearer tok" });
    render(<ChatConnectorsForm />);
    await waitFor(() => expect(screen.getByText(/hub\.mercstudio\.com/)).toBeTruthy());

    fireEvent.change(screen.getByPlaceholderText("Bot token"), {
      target: { value: "123456:ABC" },
    });
    fireEvent.click(screen.getByRole("button", { name: /add account/i }));

    await waitFor(() => expect(lastPostBody).not.toBeNull());
    const post = fetchMock.mock.calls.find(
      (c) => String(c[0]) === "/api/messaging/accounts" && c[1]?.method === "POST",
    );
    expect(post![1].headers).toMatchObject({ Authorization: "Bearer tok" });
    vi.mocked(authHeaders).mockReturnValue({});
  });

  it("shows an error when add fails", async () => {
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: any) => {
      const url = String(input);
      const method = (init && init.method) || "GET";
      if (url === "/api/messaging/accounts" && method === "GET") {
        return { ok: true, json: async () => [] };
      }
      if (url === "/api/messaging/accounts" && method === "POST") {
        return { ok: false, status: 400, text: async () => "invalid token" };
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url} ${method}`);
    });
    render(<ChatConnectorsForm />);
    await waitFor(() => expect(screen.getByText(/hub\.mercstudio\.com/)).toBeTruthy());

    fireEvent.change(screen.getByPlaceholderText("Bot token"), {
      target: { value: "bad" },
    });
    fireEvent.click(screen.getByRole("button", { name: /add account/i }));

    await waitFor(() => expect(screen.getByText(/Add failed:/)).toBeTruthy());
  });

  it("tests a telegram account and shows the result", async () => {
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: any) => {
      const url = String(input);
      const method = (init && init.method) || "GET";
      if (url === "/api/messaging/accounts" && method === "GET") {
        return {
          ok: true,
          json: async () => [
            { id: "tg-1", provider: "telegram", label: "tg", status: "disconnected" },
          ],
        };
      }
      if (url === "/api/messaging/accounts/tg-1/test" && method === "POST") {
        return { ok: true, json: async () => ({ ok: true }) };
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url} ${method}`);
    });
    render(<ChatConnectorsForm />);
    await waitFor(() => expect(screen.getByText(/tg/)).toBeTruthy());

    fireEvent.click(screen.getByRole("button", { name: /test/i }));

    await waitFor(() => expect(screen.getByText(/Token valid./)).toBeTruthy());
  });

  it("shows the error when a test fails", async () => {
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: any) => {
      const url = String(input);
      const method = (init && init.method) || "GET";
      if (url === "/api/messaging/accounts" && method === "GET") {
        return {
          ok: true,
          json: async () => [
            { id: "tg-1", provider: "telegram", label: "tg", status: "disconnected" },
          ],
        };
      }
      if (url === "/api/messaging/accounts/tg-1/test" && method === "POST") {
        return { ok: true, json: async () => ({ ok: false, error: "bad token" }) };
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url} ${method}`);
    });
    render(<ChatConnectorsForm />);
    await waitFor(() => expect(screen.getByText(/tg/)).toBeTruthy());

    fireEvent.click(screen.getByRole("button", { name: /test/i }));

    await waitFor(() => expect(screen.getByText(/bad token/)).toBeTruthy());
  });
});

describe("ChatConnectorsForm — WhatsApp QR pairing", () => {
  it("polls every 3s while an account awaits its QR, then stops once paired", async () => {
    vi.useFakeTimers();
    let status = "awaiting_qr:CODE-1";
    let listCalls = 0;
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: any) => {
      const url = String(input);
      const method = (init && init.method) || "GET";
      if (url === "/api/messaging/accounts" && method === "GET") {
        listCalls++;
        return {
          ok: true,
          json: async () => [{ id: "wa-1", provider: "whatsapp", label: "wa", status: status.startsWith("awaiting_qr") ? "awaiting_qr" : status }],
        };
      }
      if (url === "/api/messaging/accounts/wa-1/qr" && method === "GET") {
        return { ok: true, json: async () => ({ status, qr: "data:image/png;base64,QR" }) };
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url} ${method}`);
    });

    render(<ChatConnectorsForm />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(listCalls).toBe(1);
    expect(screen.getByAltText("WhatsApp QR")).toBeTruthy();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(listCalls).toBe(2);

    // The device pairs out of band; the next poll sees it connected.
    status = "connected";
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(listCalls).toBe(3);
    expect(screen.queryByAltText("WhatsApp QR")).toBeNull();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(9000);
    });
    expect(listCalls).toBe(3);
  });

  it("logs a failed QR fetch instead of swallowing it", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: any) => {
      const url = String(input);
      const method = (init && init.method) || "GET";
      if (url === "/api/messaging/accounts" && method === "GET") {
        return {
          ok: true,
          json: async () => [{ id: "wa-1", provider: "whatsapp", label: "wa", status: "awaiting_qr" }],
        };
      }
      if (url === "/api/messaging/accounts/wa-1/qr") {
        throw new Error("network down");
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url} ${method}`);
    });

    render(<ChatConnectorsForm />);

    await waitFor(() =>
      expect(errSpy).toHaveBeenCalledWith("fetch WhatsApp QR failed", expect.any(Error)),
    );
  });
});

describe("ChatConnectorsForm — account list load", () => {
  it("logs and shows a non-OK account list response instead of ignoring it", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/api/messaging/accounts") {
        return { ok: false, status: 500, text: async () => "store unavailable" };
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url}`);
    });

    render(<ChatConnectorsForm />);

    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("store unavailable"));
    expect(errSpy).toHaveBeenCalledWith("load messaging accounts failed", expect.any(Error));
  });

  it("skips a poll tick while the previous account refresh is still running", async () => {
    vi.useFakeTimers();
    let listCalls = 0;
    let releaseHungList: () => void = () => {};
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: any) => {
      const url = String(input);
      const method = (init && init.method) || "GET";
      if (url === "/api/messaging/accounts" && method === "GET") {
        listCalls++;
        if (listCalls === 2) {
          // The second refresh hangs until the test releases it.
          await new Promise<void>((resolve) => {
            releaseHungList = resolve;
          });
        }
        return {
          ok: true,
          json: async () => [{ id: "wa-1", provider: "whatsapp", label: "wa", status: "awaiting_qr" }],
        };
      }
      if (url === "/api/messaging/accounts/wa-1/qr" && method === "GET") {
        return { ok: true, json: async () => ({ status: "awaiting_qr:CODE-1", qr: "data:image/png;base64,QR" }) };
      }
      throw new Error(`ChatConnectorsForm.test: unexpected fetch to ${url} ${method}`);
    });

    render(<ChatConnectorsForm />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(listCalls).toBe(1);

    // Tick 1 starts and hangs.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(listCalls).toBe(2);

    // Tick 2 lands while tick 1 is still pending: it must be skipped.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(listCalls).toBe(2);

    // Once the hung refresh completes, polling resumes.
    await act(async () => {
      releaseHungList();
      await vi.advanceTimersByTimeAsync(0);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(listCalls).toBe(3);
  });
});
