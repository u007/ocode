import { beforeEach, describe, expect, it, vi } from "vitest";

// fetchFileRaw threads an optional AbortSignal to both branches: the remote
// branch hands it to the resumable loader, the local branch to fetch itself.
describe("api.fetchFileRaw abort signal", () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.resetModules();
    sessionStorage.clear();
    fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
    vi.spyOn(console, "warn").mockImplementation(() => {});
  });

  it("local branch passes the signal to fetch, which rejects once it aborts", async () => {
    fetchSpy.mockImplementation(
      (_url: string, init?: RequestInit) =>
        new Promise<Response>((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        }),
    );
    const { api } = await import("./client");
    const ac = new AbortController();
    const outcome = api.fetchFileRaw("docs/a.pdf", "/proj", undefined, ac.signal).then(
      () => "resolved",
      (err: unknown) => err,
    );
    expect((fetchSpy.mock.calls[0][1] as RequestInit).signal).toBe(ac.signal);

    ac.abort();
    const err = await outcome;
    expect((err as DOMException).name).toBe("AbortError");
  });

  it("remote branch aborts the underlying request when the signal aborts", async () => {
    fetchSpy.mockImplementation(
      (_url: string, init?: RequestInit) =>
        new Promise<Response>((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        }),
    );
    const { api } = await import("./client");
    const ac = new AbortController();
    const outcome = api.fetchFileRaw("docs/a.pdf", "/proj", "user@box", ac.signal).then(
      () => "resolved",
      (err: unknown) => err,
    );
    await vi.waitFor(() => expect(fetchSpy).toHaveBeenCalled());
    const requestSignal = (fetchSpy.mock.calls[0][1] as RequestInit).signal;
    expect(requestSignal?.aborted).toBe(false);

    ac.abort();
    const err = await outcome;
    expect((err as DOMException).name).toBe("AbortError");
    expect(requestSignal?.aborted).toBe(true);
  });
});
