import type { RefObject } from "react";
import { useEffect } from "react";
import { useIframeFind } from "../Preview/useIframeFind";
import { isEditableTarget, previewWantsFindShortcut } from "../Preview/findDom";
import { isTrustedBrowseMessage } from "./browseOrigin";

/** How the page reports a find shortcut (capture.js), since a key pressed in
 *  the cross-origin frame never reaches the SPA's own window listener. */
export const FIND_KEY_MESSAGE = "ocode:browse:find-key";

export type FindKeyAction = "open" | "next" | "prev" | "close";

/**
 * Find-in-page for the LOCAL-mode embedded browser.
 *
 * The local page is served from its own loopback origin, so the SPA cannot
 * touch its DOM. The find work therefore runs inside the page: capture.js (the
 * script the browse proxy already injects) owns matching, painting and
 * scrolling, and the SPA's bar only sends queries and shows the count. This
 * hook is the thin join: useIframeFind carries the bar state and the message
 * protocol, `frameOrigin` pins replies to the tab's own origin.
 *
 * Shortcuts arrive two ways: the SPA's window listener covers the bar and the
 * app chrome, and capture.js forwards the same keys pressed while the PAGE has
 * focus. Both feed the same handlers.
 *
 * Chrome mode keeps its own find bar inside ChromeViewport (it drives the page
 * over CDP); this hook is only for the local iframe.
 */
export function useLocalBrowserFind(params: {
  iframeRef: RefObject<HTMLIFrameElement | null>;
  /** The browse surface's state key, carried in every find request so the
   *  page script can tell this frame's requests from another tab's. */
  stateKey: string;
  /** Origin of the document the iframe was last pointed at. Null before the
   *  first load: find stays idle, since there is no origin to trust yet. */
  frameOrigin: string | null;
  /** False while the surface is hidden (inactive tab): its shortcut must not
   *  fire for another tab's page. */
  active: boolean;
  /** The panel's root element. Ctrl/Cmd+F is claimed only while the reader is
   *  actually in this surface (focused, hovering or selecting inside it), the
   *  same rule the preview find surfaces use, so a visible-but-unfocused
   *  browser does not steal the key from the chat's own find bar. */
  rootRef: RefObject<HTMLElement | null>;
}) {
  const { iframeRef, frameOrigin, stateKey, active: surfaceActive, rootRef } = params;
  const find = useIframeFind({ iframeRef, frameOrigin, stateKey });
  const { active, show, hide, go } = find;

  // One handler for both sources: a key event from this window, or an action
  // forwarded by the page.
  const applyKey = (action: FindKeyAction, shiftKey: boolean) => {
    if (action === "open") show();
    else if (action === "next") go(shiftKey ? -1 : 1);
    else if (action === "prev") go(-1);
    else if (action === "close") hide();
  };

  // Keys pressed while the app chrome (the find bar, the address bar) has
  // focus. Claimed only on the active surface: an inactive tab's panel stays
  // mounted (CSS-hidden).
  useEffect(() => {
    if (!frameOrigin || !surfaceActive) return;
    const onKey = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey;
      let action: FindKeyAction | null = null;
      if (mod && !e.altKey && e.key.toLowerCase() === "f" && !isEditableTarget(e.target)) {
        if (!previewWantsFindShortcut(rootRef.current)) return;
        action = "open";
      }
      else if ((e.key === "F3" || (mod && e.key.toLowerCase() === "g")) && active) action = e.shiftKey ? "prev" : "next";
      else if (e.key === "Escape" && active && !isEditableTarget(e.target)) action = "close";
      if (!action) return;
      e.preventDefault();
      applyKey(action, e.shiftKey);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
    // applyKey reads only stable find handlers.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [frameOrigin, surfaceActive, active, show, hide, go, rootRef]);

  // Keys pressed while the page has focus, forwarded by capture.js. Gated like
  // every page message: the tab's own origin AND the iframe's window.
  useEffect(() => {
    if (!frameOrigin || !surfaceActive) return;
    const onMessage = (e: MessageEvent) => {
      const frame = iframeRef.current ? iframeRef.current.contentWindow : null;
      if (!isTrustedBrowseMessage(e, { origin: frameOrigin, frame })) return;
      const d = e.data;
      if (!d || typeof d !== "object" || d.type !== FIND_KEY_MESSAGE) return;
      const action = d.action;
      if (action === "open" || action === "next" || action === "prev" || action === "close") applyKey(action, false);
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [iframeRef, frameOrigin, surfaceActive, show, hide, go]);

  return find;
}
