import { useCallback, useEffect, useRef, useState } from "react";
import type { RefObject } from "react";
import type { FindOptions } from "./findDom";
import { HTML_FIND_MESSAGE, HTML_FIND_READY, HTML_FIND_RESULT } from "./htmlFindAgent";

/** How long the bar shows "…" before giving up on a frame that never replies
 *  (a CSP that blocks the injected agent, or a page that replaced itself). */
const IFRAME_FIND_REPLY_TIMEOUT_MS = 1200;

/** The embedded browser's page-script protocol (internal/browse/capture.js,
 *  "find in page (local mode)"). The HTML preview's agent uses its own keys
 *  (HTML_FIND_MESSAGE/RESULT in htmlFindAgent.ts); one sent message carries
 *  both shapes. */
export const BROWSE_FIND_MESSAGE = "ocode:browse:find";
export const BROWSE_FIND_RESULT = "ocode:browse:find-result";

/**
 * Find for the HTML preview.
 *
 * The iframe is sandboxed without `allow-same-origin`, so the parent cannot
 * inspect its DOM. `htmlFindAgent` is injected into the `srcDoc` and the two
 * sides speak the small postMessage protocol documented there. The parent owns
 * the bar state and the query; the frame owns matching, painting and scrolling.
 */
export function useIframeFind(params: {
  iframeRef: RefObject<HTMLIFrameElement | null>;
  /** Origin the frame is expected to be on, when it is NOT the SPA's own
   *  (the embedded browser loads each tab on its own loopback origin). When
   *  set, replies must come from exactly this origin as well as this frame's
   *  window; when omitted (the HTML preview, whose srcDoc frame is opaque),
   *  only the window is checked, as before. Sends always go to this origin
   *  when given, never "*". */
  frameOrigin?: string | null;
  /** The browse surface's state key. When set, each request also carries the
   *  embedded-browser fields (`type` and `stateKey`) that capture.js requires;
   *  the HTML preview's agent ignores keys it does not know. */
  stateKey?: string;
}) {
  const { iframeRef, frameOrigin, stateKey } = params;
  const [active, setActive] = useState(false);
  const [query, setQuery] = useState("");
  const [opts, setOpts] = useState<FindOptions>({ caseSensitive: false, wholeWord: false });
  const [count, setCount] = useState(0);
  const [current, setCurrent] = useState(0);
  const [searching, setSearching] = useState(false);
  // Bumped on every frame load (and on the agent's ready message): both mean
  // the document inside was replaced, so an open query must be re-sent.
  const [frameGeneration, setFrameGeneration] = useState(0);
  const replyTimer = useRef<number | null>(null);

  const clearReplyTimer = () => {
    if (replyTimer.current !== null) {
      window.clearTimeout(replyTimer.current);
      replyTimer.current = null;
    }
  };

  const awaitReply = useCallback(() => {
    setSearching(true);
    clearReplyTimer();
    replyTimer.current = window.setTimeout(() => {
      replyTimer.current = null;
      setSearching(false);
    }, IFRAME_FIND_REPLY_TIMEOUT_MS);
  }, []);

  const post = useCallback(
    (payload: Record<string, unknown>) => {
      const win = iframeRef.current?.contentWindow;
      if (!win) return;
      // The browser surface passes a frameOrigin prop that is null until the
      // first load: send NOTHING then, rather than broadcast the query (and the
      // page's replies) to whatever document is in the frame.
      if (frameOrigin === null) return;
      // One message carries both shapes: the HTML preview's agent reads
      // `__ocodeFind`, and capture.js (the embedded browser's page script)
      // reads `type` + `stateKey` and ignores the rest. Keys each side does not
      // know are ignored on both sides, so a single sender serves both.
      win.postMessage(
        { [HTML_FIND_MESSAGE]: true, ...(stateKey ? { type: BROWSE_FIND_MESSAGE, stateKey } : {}), ...payload },
        frameOrigin || "*",
      );
    },
    [iframeRef, frameOrigin, stateKey],
  );

  const onFrameLoad = useCallback(() => {
    setFrameGeneration((g) => g + 1);
  }, []);

  // Search whenever the bar opens, the query/options change, or the frame
  // reloads (srcDoc edits reload it on every debounced keystroke).
  useEffect(() => {
    if (!active) return;
    awaitReply();
    setCount(0);
    setCurrent(0);
    post({
      action: "search",
      query,
      caseSensitive: opts.caseSensitive,
      wholeWord: opts.wholeWord,
    });
  }, [active, query, opts.caseSensitive, opts.wholeWord, frameGeneration, awaitReply, post]);

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      const frame = iframeRef.current;
      if (!frame || event.source !== frame.contentWindow) return;
      if (frameOrigin && event.origin !== frameOrigin) return;
      const data = event.data as Record<string, unknown> | null;
      if (!data) return;
      if (data[HTML_FIND_READY] === true) {
        // The agent installed after our last send — re-run the open query.
        setFrameGeneration((g) => g + 1);
        return;
      }
      // Two reply shapes, same fields: the preview agent's `__ocodeFindResult`
      // and capture.js's `ocode:browse:find-result`. A state key, when this
      // caller has one, must match: another tab's page is a different frame.
      const isPreviewReply = data[HTML_FIND_RESULT] === true;
      const isBrowseReply = data.type === BROWSE_FIND_RESULT;
      if (!isPreviewReply && !isBrowseReply) return;
      if (isBrowseReply && stateKey && data.stateKey !== stateKey) return;
      clearReplyTimer();
      setSearching(false);
      setCount(typeof data.count === "number" ? data.count : 0);
      setCurrent(typeof data.current === "number" ? data.current : 0);
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [iframeRef, frameOrigin, stateKey]);

  useEffect(() => clearReplyTimer, []);

  const show = useCallback(() => setActive(true), []);
  const hide = useCallback(() => {
    post({ action: "close" });
    setActive(false);
    setSearching(false);
    setCount(0);
    setCurrent(0);
    clearReplyTimer();
  }, [post]);

  const go = useCallback(
    (dir: 1 | -1) => {
      if (!count) return;
      awaitReply();
      post({ action: "step", dir });
    },
    [awaitReply, post, count],
  );

  const toggleOption = useCallback((key: keyof FindOptions) => {
    setOpts((o) => ({ ...o, [key]: !o[key] }));
  }, []);

  return {
    active,
    show,
    hide,
    query,
    setQuery,
    opts,
    toggleOption,
    count,
    current,
    searching,
    go,
    onFrameLoad,
  };
}
