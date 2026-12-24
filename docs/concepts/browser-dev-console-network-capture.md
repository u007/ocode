---
type: Concept
title: Browser DevConsole network capture (Chrome)
description: How the embedded browser's DevConsole Network panel is fed in Chrome/CDP mode, the only mode a tab uses. Covers on-demand bodies, header redaction, store retention and tail-follow scrolling.
resource: internal/browse/cdp/target.go; web/src/components/Browser/DevConsole.tsx; web/src/lib/browserStore.ts
tags:
  - concept
  - web
  - browser
  - devtools
  - network
timestamp: 2026-12-24T11:10:55Z
---
# Browser DevConsole network capture (Chrome)

> **Scope (2026-12-24):** every tab renders in Chrome, local and remote projects alike
> ([browser-local-projects-render-in-chrome.md](browser-local-projects-render-in-chrome.md)).
> The reverse-proxy iframe feeder (`internal/browse/capture.js`, which wrapped `fetch`
> and XHR inside the page) is no longer used by any tab. It remains in the tree, so
> the iframe-only rules are not described here.

The Network panel is fed by the browser's own network stack. The CDP network domain
reports `cdp.NetworkEvent` values (`internal/browse/cdp/manager.go:74`) with
request/response headers, post data, size and content type. Response **bodies are
fetched lazily** via `Network.getResponseBody` (`Target.GetResponseBody`,
`internal/browse/cdp/target.go:1042`) only when a row is expanded. Everything the
panel shows is display state pushed to `browserStore`; nothing is persisted.

## Rules that are easy to get wrong

- **Bodies are on-demand.** `DevConsole.toggleRow` calls `onRequestBody` only for a
  row with a truthy requestId (`toggleRow` in `web/src/components/Browser/DevConsole.tsx`). A synthetic row id (`` `${ts}-${i}` `` when a row has no requestId)
  must never trigger a CDP request for an id the backend never saw.
- **Every row must expand.** Expansion is unconditional. A row with nothing recorded
  renders explicit `No headers available` and body sections rather than refusing the
  click. Do not reintroduce a `hasDetails` gate.
- **Bounds and redaction** (`internal/browse/cdp/target.go`, `redactHeaders` at
  line 444): at most `maxHeaderCount` (20) headers per side, values capped at
  `maxHeaderValueLen` (200) characters, and `authorization`, `proxy-authorization`,
  `cookie`, `set-cookie`, `x-api-key`, `x-auth-token` and `x-csrf-token` become
  `[redacted]`. `GetResponseBody` returns a `truncated` flag when a body is cut.
- **Body text is not redacted** (decision recorded 2026-11-05). Redaction would hurt
  auth debugging, and the body is data the page already holds, shown only to the
  parent SPA in an in-memory ring buffer. Sensitive headers are still redacted at
  capture. Password-field values are not blanked from CDP request bodies (a TODO).
  If body redaction is ever wanted, do it at display time in `DevConsole` behind a
  reveal toggle, so every surface is covered.
- **Request bodies are not secret-scanned** (header values are). See TODO.md.
- **Readability is not negotiable.** An opaque response with no readable body is
  shown with its status and timing and NO body. Nothing is invented.
- **Body retention in `browserStore`** (`retainBodies`, `web/src/lib/browserStore.ts:268`,
  run by `pushNetwork` at `:525`): a fetched body is kept while its row is still in
  the `NETWORK_CAP` (1000) ring buffer (`browserStore.ts:198`). `setResponseBody`
  does not prune, and `clearNetwork` drops rows and bodies together.
- **Tab clicks re-open, never collapse.** Clicking Console/Network/Performance
  calls `selectTab`, which sets the tab and forces the panel open
  (`selectTab` in `DevConsole.tsx`); clicking an already-selected tab must not toggle it shut.

## Tail-follow behaviour (console, network, performance)

Console, Network and Performance are logs, so the one shared scroll container
(`data-testid="devconsole-content"`, `flex-1 overflow-auto text-[11px] leading-relaxed select-text`)
follows its tail: `pinToBottom` sets `scrollTop = scrollHeight` from a
`useLayoutEffect` — deliberately not `useEffect`, so the very first paint already
shows the newest row instead of flashing the old scroll position. `stickRef` is
"the reader is at the tail": `onContentScroll` clears it once the container is
more than `STICK_THRESHOLD_PX` (8 CSS px) from the bottom and re-arms it at the
bottom, so output arriving while the reader is scrolled up is never pulled back
down; it also clears on the wheel itself (`onContentWheel`, an upward
`deltaY < 0`) — but only while the list actually overflows
(`scrollHeight > clientHeight`), since a short list would never fire the `scroll`
event that re-arms the follow — so a burst of rows landing between the gesture and
its `scroll` event cannot pin the reader back down (`ChatPanel` uses the same
gate). Two layout effects split the work: one re-arms the follow and lands on the
newest row on every tab switch and every fresh open of the collapsed panel; the
other pins only while `stickRef` is true, keyed on `props.consoleEvents`,
`props.networkEvents`, `props.perfMetrics` and the panel `height` (a resize must
not leave the tail out of view).

**The DOM tab is exempt.** It is a tree, not a log: switching to it resets the
scroll to 0, and `DomTree` scrolls the selected node into view itself — its
passive effect runs after the parent layout effect, so it wins.

Pinned by the `follows the tail` block in
`web/src/components/Browser/DevConsole.test.tsx`: opens at the newest output,
follows new console rows while at the tail, leaves a scrolled-up reader alone,
honours an upward wheel before its `scroll` event lands, keeps following when an
upward wheel cannot move a short list, re-arms once back at the bottom, starts
Network and Performance at the bottom and re-arms their follow, and leaves the DOM
tab at 0. jsdom has no layout, so that block installs
`scrollHeight`/`clientHeight` getters on `HTMLElement.prototype` for each test and
deletes them in `afterEach` — a test added there cannot assume real geometry.

## Tests worth knowing

`web/src/components/Browser/DevConsole.test.tsx` covers the expansion and on-demand-fetch
contract, and `web/src/lib/browserStore.test.ts` covers the body cap and a
`retainBodies equivalence` block that checks the early-exit walk against a full-recompute
reference.

## Related

- [Embedded browser DOM inspector and annotations (Chrome)](browser-dom-inspector-annotations.md) — the sibling DevConsole DOM tab, element picker, hover highlight and composer annotation.
