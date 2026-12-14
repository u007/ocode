---
type: Decision
title: PPTX decks render through @aiden0z/pptx-renderer
description: The web PPTX viewer and print path draw slides with @aiden0z/pptx-renderer ^1.4 (Apache-2.0), replacing the hand-written parser that showed only text and images. Chosen over the ChristopherVR pptx viewer; viewer only, binary .ppt still opens in the OS app.
resource: web/src/components/Preview/pptxDeck.ts; web/src/components/Preview/PptxViewer.tsx; web/src/components/Preview/printPreview.tsx; web/package.json
tags: [web, preview, pptx, decision, dependency]
timestamp: 2026-12-14T12:12:58Z
status: active
---
# PPTX decks render through @aiden0z/pptx-renderer

## Decision

`.pptx` files are drawn by `@aiden0z/pptx-renderer` (`^1.4`, Apache-2.0),
chosen on 2026-12-14. The renderer is used for the main viewer, the filmstrip
thumbnails, Present mode and the print document.

## Why

The old hand parser showed only text and images. It had no slide backgrounds,
themes or layout, so a deck looked different from PowerPoint.

## Alternatives

- **ChristopherVR pptx viewer.** Rejected: far heavier, and very young.
- **Scope is viewing only.** There is no PPTX editor in this decision. Binary
  `.ppt` is not rendered in the browser. It still falls through to the OS-open
  fallback (`LEGACY_OFFICE_RE` in `web/src/lib/previewKind.ts`).

## How it is wired

- `pptxDeck.ts` is the only module that loads the library at runtime, through
  dynamic imports, so the library stays out of the entry chunk.
- `loadDeck` parses with `RECOMMENDED_ZIP_LIMITS`. A deck over a limit is refused
  with the limit that tripped.
- `createDeckRenderer` sets `externalMedia: "block"`, so no deck content makes a
  network request.
- Slides are drawn with the library's standalone `renderSlide`, not its viewer.
  `createDeckRenderer` wraps it as `DeckRenderer.renderSlide`, which passes the
  caller's `onNavigate` to the library, so every link activation in a slide
  reaches that callback with its exact target. Nothing in `pptxDeck.ts` opens a
  link.
- **Main view and Present.** `SlideView` in `PptxViewer.tsx` listens for clicks in
  the capture phase on its host. Any `a[href]` is stopped there (no default
  action, no propagation) and sent to `onNavigate` as `{ url }`. The viewer's
  navigate handler sends a slide-jump target (`slideIndex`) to `onSlideChange`,
  and a URL to `requestURLOpen`, the app's confirm-before-open chooser. A URL is
  never opened with `window.open`.
- **Thumbnails never follow links.** The filmstrip thumbnail box has
  `pointer-events: none`, so a click lands on the thumbnail button and selects the
  slide. Thumbnails render with `ignoreLink`.
- **Present keys.** Present advances one slide per step. Its key handler returns
  without acting while another `role="dialog"` element is open, such as the
  open-link chooser, which owns the keys.
- The viewer's `visibleText` comes from `deckTexts` and may include master and
  layout text, since the renderer draws it.
- **Print.** Each slide is drawn with `renderSlide` and `ignoreLink`, then every
  link is stripped (`removeLiveLinks`: `href` and `target` removed, link text kept).
  Print renders each slide through the same library, fitted to a landscape page
  (965 x 703 px box), waits for chart canvases to settle (5 s cap), and sanitizes
  each slide with DOMPurify. It is capped at 200 slides. The print-side wiring is
  in `docs/concepts/preview-print-save-as-pdf.md`.

## Invariant: keep link confirmation

Never switch the PPTX viewer back to the library's viewer without keeping link
confirmation. The link path above depends on `renderSlide`'s `onNavigate`
callback feeding `requestURLOpen`. A viewer swap that skips that path would let a
slide link open without the chooser.

## Status

The viewer (main view, filmstrip and Present) and the print path, including slide
links, were browser-checked in headless Chrome on 2026-12-14. Neither the viewer nor
print has been checked in WebKit or the desktop app, including the desktop print
window. Deck fonts are not carried into print.
