import { describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { useRef } from "react";
import { useIframeFind } from "./useIframeFind";
import { HTML_FIND_RESULT } from "./htmlFindAgent";

/** A fake iframe whose contentWindow is the `source` of injected messages. */
function setup(frameOrigin?: string | null) {
  const win = { postMessage: vi.fn() };
  const iframe = { contentWindow: win } as unknown as HTMLIFrameElement;
  const view = renderHook(() => {
    const ref = useRef<HTMLIFrameElement | null>(iframe);
    return useIframeFind({ iframeRef: ref, frameOrigin });
  });
  const reply = (origin: string, current: number) =>
    act(() => {
      window.dispatchEvent(
        Object.assign(new MessageEvent("message", {
          data: { [HTML_FIND_RESULT]: true, count: 5, current },
          origin,
          source: win as unknown as MessageEventSource,
        })),
      );
    });
  return { view, win, reply };
}

describe("useIframeFind frameOrigin gate", () => {
  it("accepts a reply only from the named origin", () => {
    const { view, reply } = setup("http://127.0.0.1:4100");
    reply("http://127.0.0.1:9999", 3);
    expect(view.result.current.current).toBe(0);
    reply("http://127.0.0.1:4100", 3);
    expect(view.result.current.count).toBe(5);
    expect(view.result.current.current).toBe(3);
  });

  it("posts to the named origin, never \"*\"", () => {
    const { view, win } = setup("http://127.0.0.1:4100");
    act(() => view.result.current.show());
    const post = (win as { postMessage: ReturnType<typeof vi.fn> }).postMessage;
    expect(post).toHaveBeenCalled();
    for (const call of post.mock.calls) expect(call[1]).toBe("http://127.0.0.1:4100");
  });

  it("sends nothing while the browser's origin is still unknown (null)", () => {
    const { view, win } = setup(null);
    act(() => view.result.current.show());
    act(() => view.result.current.setQuery("docs"));
    expect((win as { postMessage: ReturnType<typeof vi.fn> }).postMessage).not.toHaveBeenCalled();
  });

  it("keeps the srcDoc preview behavior (window only) when no origin is given", () => {
    const { view, reply } = setup(undefined);
    reply("null", 2);
    expect(view.result.current.current).toBe(2);
  });
});
