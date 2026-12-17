import { render, act } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ImageViewer from "./ImageViewer";

const fetchFileRaw = vi.hoisted(() => vi.fn());

vi.mock("../../api/client", () => ({
  api: { fetchFileRaw },
  apiPath: (p: string) => p,
  authHeaders: () => ({}),
}));

/** A read that only ends when its signal aborts, like a slow download. */
function hangingRead(signal: AbortSignal | undefined): Promise<ArrayBuffer> {
  return new Promise<ArrayBuffer>((_resolve, reject) => {
    signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
  });
}

describe("ImageViewer abort on unmount and file switch", () => {
  let errorSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    fetchFileRaw.mockReset();
    errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
  });

  afterEach(() => {
    errorSpy.mockRestore();
  });

  it("aborts the in-flight read when the viewer unmounts, without logging an error", async () => {
    let signal: AbortSignal | undefined;
    fetchFileRaw.mockImplementation((_p: string, _r: string, _h: string, s?: AbortSignal) => {
      signal = s;
      return hangingRead(s);
    });
    const view = render(<ImageViewer path="/proj/a.png" projectRoot="/proj" projectHost="me@box" />);
    expect(signal).toBeDefined();
    expect(signal!.aborted).toBe(false);

    await act(async () => {
      view.unmount();
      await Promise.resolve();
    });
    expect(signal!.aborted).toBe(true);
    expect(errorSpy).not.toHaveBeenCalled();
  });

  it("aborts the previous file's read when the path changes", async () => {
    const signals: AbortSignal[] = [];
    fetchFileRaw.mockImplementation((_p: string, _r: string, _h: string, s?: AbortSignal) => {
      if (s) signals.push(s);
      return hangingRead(s);
    });
    const view = render(<ImageViewer path="/proj/a.png" projectRoot="/proj" projectHost="me@box" />);
    view.rerender(<ImageViewer path="/proj/b.png" projectRoot="/proj" projectHost="me@box" />);

    expect(signals).toHaveLength(2);
    expect(signals[0].aborted).toBe(true);
    expect(signals[1].aborted).toBe(false);
    view.unmount();
    expect(errorSpy).not.toHaveBeenCalled();
  });
});
