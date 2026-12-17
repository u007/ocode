---
type: Gotcha
title: Proxied HTML comment rewrite broke React 19.2 hydration and froze ocode.app on click
description: The browse proxy re-rendered comments with x/net/html, which escaped the & in React 19.2 Activity markers; React looped hydrating and froze ocode.app. Comments now pass through verbatim.
resource: internal/browse/rewrite.go
tags: [desktop, browse, embedded-browser, react, hydration, freeze, html-rewrite]
timestamp: 2026-12-17T12:06:41Z
status: active
---

# Proxied HTML comment rewrite broke React 19.2 hydration and froze ocode.app on click

## Symptom

- An embedded browser tab shows a Next 16 / React 19.2 page through the browse proxy.
- After the first click or a tab switch, ocode.app becomes completely unclickable.
- The WebContent process loops throwing errors and grows to about 4 GB of memory.
- The tab's iframe runs in the same WKWebView WebContent process as the SPA, so the
  page's loop takes the app's own UI with it. In a standalone WKWebView probe, a child
  frame stuck in a `mousedown` handler stopped the parent from receiving further
  clicks, while the parent's timers kept running. That is why the whole window stops
  responding, not only the tab.

## Root cause

`rewriteHTML` in `internal/browse/rewrite.go` parses every proxied HTML page with
`golang.org/x/net/html` and re-renders it. The renderer escapes `&` in comment text.
React 19.2 writes its Activity hydration markers as the comments `<!--&-->` and
`<!--/&-->`. Served as `<!--&amp;-->` and `<!--/&amp;-->`, they no longer match what
React looks for, so React keeps hydrating and loops on the first click.

## Fix

`rewriteHTML` emits a comment as `html.RawNode`, verbatim, unless its text could close
the comment early. `commentTextRawSafe` makes that call: it rejects text that starts
with `>` or `->`, or that contains `-->` or `--!>`. Unsafe comments still take the
escaping path, so comment text cannot break out into markup.

Tests in `internal/browse/rewrite_test.go`:

- `TestRewriteHTMLCommentsVerbatim` checks that the hydration markers and other comment
  text come out unescaped.
- `TestRewriteHTMLCommentBreakout` checks that comment text cannot close the comment and
  inject a `<script>`.

## Proof

WKWebView harness: the page in an iframe, loaded through a real `ocode serve` tab
origin, with random clicks while it loads.

- Unfixed: froze on load 4, after 217 clicks.
- Fixed: 25 loads and 1667 clicks, no freeze.
- Single-variable A/B, where only the marker was replaced: same result.

## Diagnosing a page that breaks only inside the browse proxy

Diff the HTML the proxy serves against the HTML upstream sends. Earlier attempts that
did not reproduce the freeze injected a script into the raw HTML without
re-serializing it, so they never ran the rewrite. A clean result from such a test says
nothing about what the proxy serves.

## Deployment

For a remote project the rewrite runs on the host's `ocode serve --remote`. A host that
already holds a binary of the same version does not re-upload it. The fix therefore
needed a version bump to 0.9.62 (`internal/version/version.go`) and a host restart or
Update before it takes effect on a remote host.

## Rejected approaches

- A webview reload watchdog in `cmd/ocode-desktop` was tried, rejected by the user as a
  band-aid, and removed. It is not in the tree; do not add it back as the fix.
- The private `SiteIsolationEnabled` WebKit feature was tested and rejected. It did not
  stop the input loss.

## Status

Uncommitted. The fix was verified in the WKWebView harness, not yet in a rebuilt
ocode.app. **Not yet confirmed by the user inside ocode.app.**
