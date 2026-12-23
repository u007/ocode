import { describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { useRef } from "react";
import { useLocalBrowserFind, FIND_KEY_MESSAGE } from "./useLocalBrowserFind";
import { HTML_FIND_MESSAGE, HTML_FIND_RESULT } from "../Preview/htmlFindAgent";

const ORIGIN = "http://127.0.0.1:4100";

/** A fake iframe whose contentWindow is the `source` of injected messages. */
function setup() {
  const win = { postMessage: vi.fn() };
  const iframe = { contentWindow: win } as unknown as HTMLIFrameElement;
  const view = renderHook(() => {
    const ref = useRef<HTMLIFrameElement | null>(iframe);
    const rootRef = useRef<HTMLElement | null>(null);
    return useLocalBrowserFind({ iframeRef: ref, frameOrigin: ORIGIN, stateKey: "tab:test", active: true, rootRef });
  });
  const result = (count: number, current: number, origin = ORIGIN) =>
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { [HTML_FIND_RESULT]: true, count, current },
          origin,
          source: win as unknown as MessageEventSource,
        }),
      );
    });
  const pageKey = (action: string, origin = ORIGIN) =>
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: FIND_KEY_MESSAGE, action },
          origin,
          source: win as unknown as MessageEventSource,
        }),
      );
    });
  const lastPost = () => {
    const calls = (win.postMessage as ReturnType<typeof vi.fn>).mock.calls;
    return calls[calls.length - 1];
  };
  return { view, result, pageKey, lastPost };
}

describe("useLocalBrowserFind", () => {
  it("shows n of N from a page reply and steps next/previous", () => {
    const { view, result, lastPost } = setup();
    act(() => view.result.current.show());
    act(() => view.result.current.setQuery("docs"));
    expect(lastPost()?.[0]).toMatchObject({ [HTML_FIND_MESSAGE]: true, action: "search", query: "docs" });
    result(5, 2);
    expect(view.result.current.count).toBe(5);
    expect(view.result.current.current).toBe(2);
    act(() => view.result.current.go(1));
    expect(lastPost()?.[0]).toMatchObject({ action: "step", dir: 1 });
    act(() => view.result.current.go(-1));
    expect(lastPost()?.[0]).toMatchObject({ action: "step", dir: -1 });
  });

  it("ignores a reply from the wrong origin", () => {
    const { view, result } = setup();
    act(() => view.result.current.show());
    result(9, 9, "http://127.0.0.1:9999");
    expect(view.result.current.count).toBe(0);
    expect(view.result.current.current).toBe(0);
  });

  it("closes on hide, telling the page to drop its overlay", () => {
    const { view, lastPost } = setup();
    act(() => view.result.current.show());
    act(() => view.result.current.hide());
    expect(view.result.current.active).toBe(false);
    expect(lastPost()?.[0]).toMatchObject({ action: "close" });
  });

  it("opens on a Cmd/Ctrl+F pressed in the page, forwarded by capture.js", () => {
    const { view, pageKey } = setup();
    expect(view.result.current.active).toBe(false);
    pageKey("open");
    expect(view.result.current.active).toBe(true);
  });

  it("ignores a forwarded key from another origin", () => {
    const { view, pageKey } = setup();
    pageKey("open", "http://127.0.0.1:9999");
    expect(view.result.current.active).toBe(false);
  });
});
