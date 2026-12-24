---
type: Concept
title: Embedded browser DOM inspector and annotations (Chrome)
description: Element inspector, picker, hover highlight and add-annotation flow for the embedded browser's Chrome CDP screencast, covering the DOM tree model, node identity, zoom input and composer-only notes.
resource: web/src/lib/domInspector.ts; web/src/lib/browserStore.ts; web/src/components/Browser/{ChromeViewport,BrowserPanel,DevConsole,DomTree,AnnotationPopover,annotation}.tsx; web/src/components/Browser/useCdpSocket.ts; internal/browse/cdp/target.go; internal/browse/cdpsocket.go
tags:
  - concept
  - web
  - browser
  - devtools
  - inspector
  - annotation
  - cdp
timestamp: 2026-12-24T11:10:55Z
---
# Embedded browser DOM inspector and annotations (Chrome)

> **Scope (2026-12-24):** every tab renders in Chrome, local and remote projects alike
> ([browser-local-projects-render-in-chrome.md](browser-local-projects-render-in-chrome.md)).
> The reverse-proxy iframe and its `capture.js` inspector are no longer used by any
> tab. They remain in the tree, so the iframe-only inspector path is not described here.

Right-click in the embedded browser offers **Inspect element** and **Add
annotation…**. The data arrives from the page's headless Chrome over the CDP
screencast socket, and the flow is the same for a remote tab, whose Chrome runs on
the remote host.

## Surface

- **Menu:** `ChromeViewport` builds its own context menu on the screencast canvas.
- **Tree source:** `DOM.getDocument` (depth `-1`, `pierce: false`) over `cdp_request`.
- **Node id:** Chrome `backendNodeId` (number) from pointer and menu lookups, mapped to the tree's `nodeId` before use (see Node identity).
- **Highlight:** an SPA overlay div positioned from the `DOM.getBoxModel` `content` quad, multiplied by page zoom.
- **Picker:** canvas pointer-down → `DOM.getNodeForLocation` with `x/zoom, y/zoom`.
- **Screenshot:** crop the live screencast canvas (`cropScreencast`).

## Entry points

- **Context menu.** `ChromeViewport`'s canvas `onContextMenu` → `openContextMenuAt`
  asks the page for the node under the pointer (`getNodeAt(x / zoom, y / zoom)`,
  then `describeNode` by its `backendNodeId`), then renders "Inspect element"
  (`inspectNode`) and "Add annotation…" (`openAnnotation`). Both resolve the node
  with `resolveBackendNode`, see Node identity below.
- **DOM tab.** The tree shows in the shared `DevConsole` DOM tab (`DomTree`),
  which has a Refresh button (`DevConsole`, `aria-label="Refresh DOM"`). Its
  `onRefreshDom` in `BrowserPanel` calls `beginDomInspect`, and `ChromeViewport` performs the fetch. DevConsole switches to the DOM tab only on a
  transition: a tree fetch starts, or a node becomes selected. A user who then
  changes tab or collapses the console is left alone.

## DOM tree model

`web/src/lib/domInspector.ts` defines the shape the tree normalizes to:

```ts
interface DomNode { id: string; tag: string; attrs: Record<string,string>; text?: string; children?: DomNode[] }
```

- `normalizeChromeTree` flattens Chrome's `attributes: [{name,value}]` array into
  `attrs` and uses `nodeId` as `id`.
- Helpers: `pathToNode` / `findNode` (ancestor chain / lookup by id),
  `selectorFor` (nearest `id` anchor, else an `:nth-of-type` chain),
  `serializeNode` (escaped HTML for "Copy HTML"), `rowLabel` (one-line row text).
- `DOM_NODE_LIMIT` (5000) caps the tree; a capped tree is flagged `truncated`.

Per-surface state is `BrowserTabState.dom` (`DomInspectState { mode, status,
error, root, truncated, selectedId, hoverId, pick, gen }`) in
`web/src/lib/browserStore.ts`. It is **display-only and never persisted**, and
`gen` is bumped per fetch so a reply for an older page/tree is dropped.

## Node identity

Chrome's `nodeId` is meaningful only for the document reply that produced it.
`DOM.getDocument` discards existing bindings, and Chrome omits `nodeId` from
`DOM.getNodeForLocation` until a document has been requested, so the pointer and
menu lookups return the stable `backendNodeId` instead. `resolveBackendNode`
(`ChromeViewport.tsx`) maps it to the current tree:

1. Map against the cached tree with `pushNodesByBackendIds`
   (`DOM.pushNodesByBackendIdsToFrontend`, `useCdpSocket.ts`). A `0` from Chrome
   means the node is no longer in the document.
2. If the mapped `nodeId` is missing from the cached tree (for example a modal
   opened after the fetch), refetch the tree once with `ensureDomTree(true)` and
   map again. There is no loop: a second miss returns `null`. Inspect then selects
   nothing, and an annotation opens without a selector.

`describeNode(backendNodeId)` sends the `backendNodeId` too. The server forwards
it as `opts.backendNodeId` with `nodeId` omitted, so a node known only by its
backend id can be described. A malformed `backendNodeIds` list (empty, or any
entry that is not a positive integer) is refused with `invalid_backend_node_ids`.

## Transport

`Target.GetDocument(ctx, depth)`, `Target.GetBoxModel(ctx,
nodeId)`, `Target.GetNodeForLocation`, `Target.DescribeNode(ctx, nodeId, opts)`
and `Target.PushNodesByBackendIdsToFrontend` in `internal/browse/cdp/target.go`.
The `cdp_request` case in `internal/browse/cdpsocket.go` dispatches
`DOM.getNodeForLocation`, `DOM.describeNode`, `DOM.getDocument`,
`DOM.getBoxModel` and `DOM.pushNodesByBackendIdsToFrontend`. The optional
interfaces (`nodeLocationTarget`, `describeNodeTarget`, `getDocumentTarget`,
`getBoxModelTarget` in `internal/browse/server.go`, and `pushNodesTarget` in
`internal/browse/cdpsocket.go`) let a target that does not implement them fail
with the shared disconnect error. `domNodeIDParam` accepts a `float64`, `int` or
string `nodeId`.

**Timeouts are per method on both sides.** The server bounds each request with
its own context: 15 s for `DOM.getDocument` (a whole-page reply is far slower
than a node lookup) and 5 s for every other method. `cdpRequestTimeoutMs` in
`useCdpSocket.ts` mirrors that split. The tree fetch therefore has its own 15 s
bound and is not held to the 5 s one.

## Zoom authority

Chrome-mode input has to agree with the layout
`Emulation.setDeviceMetricsOverride` created, and the page zoom is owned by the
surface, not by the CDP target.

- **A target outlives its socket.** `Manager.Attach` reuses the target for a
  `stateKey`, and `DetachSink` only stops the screencast — it does not reset
  zoom. A reconnecting viewer can therefore find the previous viewer's zoom, so
  `ChromeViewport` sends its surface zoom on EVERY socket open, 100% included,
  instead of assuming a fresh target starts at 100%. Pinned by the
  `ChromeViewport.test.tsx` case "sends the surface zoom on every socket open,
  100% included".
- **Zoom is published only after the layout accepted it.** `Resize` and
  `SetZoom` both call `Target.applyViewportAt` directly (no `applyViewport`
  wrapper remains). It commits `t.zoom` AND sets `zoomApplied` in the same
  critical section immediately after `Emulation.setDeviceMetricsOverride`
  succeeds, BEFORE `restartScreencastWith`: the screencast restart is a separate
  best-effort step, so a failure there must not leave the page laid out at the
  new zoom while `InputScale()` still reports the old one. `InputScale()` returns
  `1/zoom` only once metrics were actually accepted (`zoomApplied`), else `1`, so
  a failed first resize does not scale input and a failed zoom change keeps the
  previously applied factor. `SetZoom` is a no-op when
  `t.zoomApplied && t.zoom == factor`, so the SPA's per-socket-open re-send does
  not re-run `Emulation.setDeviceMetricsOverride` or restart the screencast when
  the layout already carries that factor; a stale factor still applies. Pinned by
  `TestTargetSetZoomKeepsAppliedFactorOnMetricsFailure`,
  `TestTargetSetZoomCommitsFactorBeforeScreencastRestart`,
  `TestTargetSetZoomSkipsRedundantApply` and
  `TestTargetInputScaleStaysOneForUnsizedZoomThenFailedResize`.
- **Only the socket scales.** The `mouse` and `touch` messages in
  `internal/browse/cdpsocket.go` multiply mouse `x`/`y`, wheel `deltaX`/`deltaY`
  and touch points by `InputScale()`, converting the SPA's canvas CSS px into the
  layout px `Input.*` takes. DOM-quad callers (`Target.Click`, `ClickElement`,
  the browser tool) are already layout px and must NOT be scaled. Pinned by
  `TestTargetInputScaleTracksAppliedZoom`, `TestTargetClickKeepsLayoutCoordinates`
  and `TestCDP_InputScaledFromCanvasToLayout`.

## Highlight and picker

- **Highlight** is an SPA div positioned from the `content` quad, scaled
  by page zoom.
- **Pick:** `onPointerDown` while `pick` is armed calls
  `getNodeAt(x / z, y / z)`, maps the returned `backendNodeId` through
  `resolveBackendNode`, and forwards no mouse event to the page. Pointer moves
  are suppressed while picking so a click never becomes a drag.
- **Zoom invariant.** `Target.applyViewportAt` calls
  `Emulation.setDeviceMetricsOverride` with `width = viewport/zoom`, so the page
  is laid out at `viewport / zoom` and the canvas is `viewport` CSS px wide:
  layout CSS px = canvas CSS px / zoom. The picker, the context-menu node
  lookup, the hover outline and the annotation crop all apply that factor, and
  the socket applies the same factor to forwarded mouse and touch input (see
  Zoom authority).

## Annotation

`AnnotationPopover.tsx` collects a note; `annotation.ts` builds the message.

- **The note is injected into the chat composer, never sent.** The tab calls
  `dispatchBrowserAnnotation` (`annotation.ts`), which dispatches the window
  `ocode:annotation` event with `{ stateKey, text, image: Blob | null, imageName }`
  and returns whether a composer accepted it (the listener sets `accepted`).
  `App` resolves the target with `resolveAnnotationTarget` and calls
  `ChatInputHandle.addAnnotation` on that chat:
  - a `side:chat:<id>` key goes to that chat and nothing else;
  - a browser tab in a known project goes to the active chat when it is in that
    project, else to another chat in that project, never a chat in another project;
  - a browser tab whose project is unknown goes to the active chat.

  Only a chat with a registered composer qualifies. When none does, nothing
  receives the note: the sender keeps its popover and typed text open with
  `ANNOTATION_NO_CHAT_ERROR`.
- **Composer, not a turn.** `addAnnotation` writes the text into the draft
  first, then (if there is a screenshot) uploads the PNG through the existing
  `/api/uploads` path, so a slow or failed upload can never lose the note. A
  later send prefixes `@.ocode/uploads/<name>` and the agent's read tool can see
  it. The user edits and sends; the annotation itself never triggers a turn.
- **Text shape** (`composeAnnotationText`): `[Browsers note] <title> — <url>` /
  `` Element: `<selector>` `` / `Note: <remark>`. Every page-derived field
  (title, URL, selector, label) is collapsed to one line, length-capped and
  backtick-stripped, so a hostile `<title>` cannot inject instructions, a fake
  `@.ocode/uploads/...` ref, or a line break that reads as its own message. Only
  the user's note keeps line breaks.
- **Screenshot:** `cropScreencast` crops the live screencast canvas
  around the `DOM.getBoxModel` rect (with padding and the same outline colour the
  picker used). A crop failure logs a warning to the console and still injects the note.

**Reopen and resubmit invalidate the submit.** `annotationSeqRef` (ChromeViewport) is
the request token. Opening a popover and starting a submit each bump it, and every await
in the submit checks it, so a capture that finishes after a reopen or a newer submit
neither injects its note nor touches the popover. Pinned by `ChromeViewport.test.tsx`
("cancelling while the screenshot is pending dispatches no annotation").

## Invalidation

A node id/path is only valid for the document that produced it, so the tree is
cleared on:

- a **real navigation** — `navigate` / `back` / `forward` / `applySharedNavigation`
  and `applyNavEvent` (URL changed) drop `dom`.

A **same-document `pushState` does not clear it** — the paths stay valid.

Chrome's `nodeId`s also go stale on every `DOM.getDocument`, which is why the
inspect and annotation paths map `backendNodeId`s against the tree they are about
to use (see Node identity). The
store test `browserStore.dom.test.ts` pins both the clearing and the
same-document keep.

## Verification status

- **Zoom input is test-covered end to end and live-verified against a real
  browser**, including the socket boundary: the `InputScale()` factor and its
  publish-after-apply rule (`TestTargetInputScaleTracksAppliedZoom`,
  `TestTargetSetZoomKeepsAppliedFactorOnMetricsFailure`,
  `TestTargetSetZoomCommitsFactorBeforeScreencastRestart`,
  `TestTargetInputScaleStaysOneForUnsizedZoomThenFailedResize`), the DOM-quad
  callers staying in layout px (`TestTargetClickKeepsLayoutCoordinates`), and the
  canvas-to-layout conversion at the socket
  (`TestCDP_InputScaledFromCanvasToLayout`). `TestCDP_InputScalingLiveAtZoom`
  (`internal/browse/live_zoom_test.go`, gated on `OCODE_CHROME_PATH` like
  `internal/server/browser_frames_live_test.go`) proves the same conversion
  against headless Chrome: it starts a real `cdp.Manager`, serves a page with a
  button at layout (100,100,120,40), sends `resize 800x600 dpr 1`, `zoom 1.5`
  and `nav` over the per-tab CDP socket, clicks at canvas (240,180), and
  asserts the page logged `HIT 160,120` — the canvas click arrived as the
  layout point. It passed locally (2.9 s) and skips without
  `OCODE_CHROME_PATH`. What remains unverified is only the SPA's overlay and
  crop at zoom ≠ 1 (unit-tested math, the bullet below and `TODO.md`), not the
  input path.
- **Chrome/CDP overlay position and screenshot crop at zoom ≠ 1 are unit-tested
  only** (`ChromeViewport.test.tsx` hover-zoom, `annotation.test.ts` crop math).
  They need an app-level check at a real zoom. `TODO.md` records the gap as
  "Chrome-mode inspector overlay/crop not live-checked at zoom ≠ 1".
- The same `TODO.md` records one neighbouring fact that is NOT this feature's
  regression: `TestNetworkRowMarksProxyBlockedResponses` in
  `internal/browse/cdp` is a pre-existing timing flake — it fails without
  `-race` and passes with it, reproduced at HEAD via `go test -overlay`.
- Remote-tab inspector: not verified in the running app.

## Known limits

- **Chrome captures only the live viewport.** The screencast canvas holds what
  is currently painted, so an element scrolled out of view crops to blank.
- **Text nodes are not selectable targets** for a highlight; `highlightTarget`
  returns `null` for a `#text` node.

## Tests worth knowing

- `web/src/lib/domInspector.test.ts` — Chrome tree normalization, hostile
  payloads, the 5000-node cap, `selectorFor` id anchor vs `:nth-of-type`,
  serialization and row labels.
- `web/src/lib/browserStore.dom.test.ts` — generation bumping, error-per-gen,
  selection disarms the picker, `clearDom`, and navigation vs same-document
  invalidation.
- `web/src/components/Browser/annotation.test.ts` — text composition
  (hostile-title collapse, caps, selector quoting), `cropScreencast`,
  `resolveAnnotationTarget` routing and `dispatchBrowserAnnotation` acceptance.
- `web/src/components/Browser/DevConsole.dom.test.tsx` — the DOM tab renders the
  tree, selection and hover wiring.
- `web/src/components/Browser/ChromeViewport.test.tsx` — inspect, annotation,
  hover outline scaled by zoom, picker (`getNodeAt(x/z, y/z)`, no forwarded
  mouse event), the context-menu lookup in CSS px ("looks the context-menu node
  up in layout CSS px, dividing canvas px by zoom"), the refetch-once remap
  ("refetches the tree once when the node is missing from the cached tree"), and
  sending the surface zoom on every socket open ("sends the surface zoom on
  every socket open, 100% included").
- `web/src/components/Browser/useCdpSocket.test.tsx` — DOM request correlation,
  the per-method timeout (rejects on timeout, ignores late replies) and
  `pushNodesByBackendIds` (`DOM.pushNodesByBackendIdsToFrontend`).
- `web/src/components/Chat/ChatInput.annotation.test.tsx` and
  `web/src/App.annotation.test.tsx` — composer injection and target resolution.
- `internal/browse/cdpsocket_dom_test.go` (`TestCDP_GetDocumentRequestsWholeTree`,
  `TestCDP_GetBoxModelParsesNodeID`, `TestCDP_PushNodesByBackendIDsMapsToNodeIDs`,
  `TestCDP_PushNodesRejectsMalformedIDs`, `TestCDP_DescribeNodeForwardsBackendNodeID`)
  and `internal/browse/cdp/target_dom_test.go` (document depth, box model node id,
  backendNodeId kept without a nodeId, push-nodes round trip, describe by backend
  id, shared error vocabulary).
- `internal/browse/cdp/target_agent_test.go` —
  `TestTargetInputScaleTracksAppliedZoom`, `TestTargetClickKeepsLayoutCoordinates`,
  `TestTargetSetZoomKeepsAppliedFactorOnMetricsFailure`,
  `TestTargetSetZoomCommitsFactorBeforeScreencastRestart`,
  `TestTargetSetZoomSkipsRedundantApply` and
  `TestTargetInputScaleStaysOneForUnsizedZoomThenFailedResize` pin the zoom
  authority rules.
- `internal/browse/cdpsocket_test.go` — `TestCDP_InputScaledFromCanvasToLayout`
  pins the canvas-to-layout conversion at the socket boundary.

## Related

- [Browser DevConsole network capture](browser-dev-console-network-capture.md) — the sibling DevConsole panel.
- [Embedded Browser — Chrome Mode Streams Over the Main Origin](browse-stream-via-main-origin.md) — how Chrome mode reaches a non-local client.
- [Chrome-mode device emulation](browser-device-emulation.md) — mobile-device presets, touch/UA follow-through and the letterbox fit mapping behind the Chrome/CDP screencast canvas.
