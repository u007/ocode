// End-to-end find test for the embedded browser: the REAL capture.js (the
// script the browse proxy injects) is evaluated in jsdom, and the REAL
// useIframeFind hook drives it. Each side is tested against the other, never
// against its own format, so a protocol drift (the request shape, the reply
// shape, the stateKey) fails here.
//
// jsdom does not run appended <script> nodes, so the bundle is evaluated with
// an indirect eval in the test realm. The page and the SPA are one window here,
// where a real postMessage to the source window delivers nothing (and jsdom
// drops a post whose targetOrigin is not its own origin), so both directions
// are delivered with an explicit MessageEvent dispatch: origin = the other
// side's origin, source = the other side's window, exactly what a browser
// hands each side of a real frame boundary.
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { useRef } from "react";
import captureBundle from "../../../../internal/browse/capture.js?raw";
import { useIframeFind } from "../Preview/useIframeFind";

const STATE_KEY = "tab:find-live";
const ORIGIN = "http://127.0.0.1:4100";

interface BrowseConfig {
  __OCODE_BROWSE__?: { stateKey: string; spaOrigin: string };
}

// The SPA's stand-in for the iframe window. capture.js is the "page" running in
// this test's window; its parent, and the hook's frame, are these two objects.
const iframeWindow = {
  postMessage: (data: unknown, targetOrigin: string) => {
    if (targetOrigin !== ORIGIN && targetOrigin !== "*") return;
    // Delivered to the page as coming from the SPA, from the iframe window.
    window.dispatchEvent(new MessageEvent("message", { data, origin: ORIGIN, source: iframeWindow as unknown as MessageEventSource }));
  },
} as unknown as Window;

/** What the page posts: capture.js calls window.parent.postMessage(msg, spaOrigin). */
const postToParent = (data: unknown, targetOrigin: string) => {
  if (targetOrigin !== ORIGIN && targetOrigin !== "*") return;
  window.dispatchEvent(new MessageEvent("message", { data, origin: ORIGIN, source: iframeWindow as unknown as MessageEventSource }));
};

// jsdom has no Range rects; one rect per range is enough for the overlay.
const rangeProto = Range.prototype as unknown as { getClientRects?: () => DOMRectList };
const nativeRangeRects = rangeProto.getClientRects;

function installCapture() {
  (window as unknown as BrowseConfig).__OCODE_BROWSE__ = { stateKey: STATE_KEY, spaOrigin: ORIGIN };
  Object.defineProperty(window, "parent", { configurable: true, get: () => ({ postMessage: postToParent }) });
  (0, eval)(captureBundle);
}

/** What the page posted to its parent, in the shape the SPA receives. */
function collectPageMessages(): Array<Record<string, unknown>> {
  const got: Array<Record<string, unknown>> = [];
  window.addEventListener("message", (e) => {
    const d = e.data as Record<string, unknown> | null;
    if (d && typeof d === "object") got.push({ ...d, origin: e.origin });
  });
  return got;
}

/** Delivers a capture.js reply to the hook, as the browser would. */
function deliverToHook(payload: Record<string, unknown>) {
  act(() => {
    window.dispatchEvent(
      new MessageEvent("message", { data: payload, origin: ORIGIN, source: iframeWindow as unknown as MessageEventSource }),
    );
  });
}

function renderFind() {
  return renderHook(() => {
    const ref = useRef<HTMLIFrameElement | null>({ contentWindow: iframeWindow } as unknown as HTMLIFrameElement);
    return useIframeFind({ iframeRef: ref, frameOrigin: ORIGIN, stateKey: STATE_KEY });
  });
}

/** Lets the postMessage tasks from the effect flush before reading the page's. */
async function flush() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

beforeEach(() => {
  document.body.innerHTML = "<h1>Find live page</h1><p>The needle is here: needle one.</p><p>Second needle appears too.</p>";
  window.history.replaceState({}, "", "/");
  rangeProto.getClientRects = function () {
    return [{ left: 10, top: 20, width: 30, height: 12 }] as unknown as DOMRectList;
  };
  installCapture();
});

afterEach(() => {
  document.body.innerHTML = "";
  delete (window as unknown as BrowseConfig).__OCODE_BROWSE__;
  if (nativeRangeRects) rangeProto.getClientRects = nativeRangeRects;
  else delete rangeProto.getClientRects;
});

describe("embedded-browser find, end to end with the real capture.js", () => {
  it("searches, reports the count, and steps through the matches", async () => {
    const page = collectPageMessages();
    const view = renderFind();

    act(() => view.result.current.show());
    act(() => view.result.current.setQuery("needle"));
    await flush();
    const result = page.filter((m) => m.type === "ocode:browse:find-result").pop();
    expect(result, `no find-result posted by capture.js; got ${JSON.stringify(page)}`).toBeTruthy();
    expect(result?.count).toBe(3);
    deliverToHook(result as Record<string, unknown>);
    expect(view.result.current.count).toBe(3);
    expect(view.result.current.current).toBe(0);

    act(() => view.result.current.go(1));
    await flush();
    deliverToHook(page.filter((m) => m.type === "ocode:browse:find-result").pop() as Record<string, unknown>);
    expect(view.result.current.current).toBe(1);

    act(() => view.result.current.go(-1));
    await flush();
    deliverToHook(page.filter((m) => m.type === "ocode:browse:find-result").pop() as Record<string, unknown>);
    expect(view.result.current.current).toBe(0);
  });

  it("ignores a page request for another state key, and a reply from another origin", async () => {
    const page = collectPageMessages();
    const view = renderFind();
    act(() => view.result.current.show());
    // Another tab's request never reaches this page's capture.js.
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { __ocodeFind: true, type: "ocode:browse:find", stateKey: "tab:OTHER", action: "search", query: "needle" },
          origin: ORIGIN,
          source: iframeWindow as unknown as MessageEventSource,
        }),
      );
    });
    await flush();
    // The hook's own empty-query search may reply with count 0; what must NOT
    // appear is a result for the other tab's query (3 needles in the page).
    expect(page.filter((m) => m.type === "ocode:browse:find-result" && m.count !== 0)).toHaveLength(0);
    // A reply from the wrong origin is ignored by the hook.
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "ocode:browse:find-result", stateKey: STATE_KEY, count: 9, current: 9 },
          origin: "http://127.0.0.1:9999",
          source: iframeWindow as unknown as MessageEventSource,
        }),
      );
    });
    expect(view.result.current.count).toBe(0);
  });
});
