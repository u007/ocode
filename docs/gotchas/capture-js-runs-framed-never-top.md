---
type: Gotcha
title: capture.js always runs framed, so a window.top gate silently disables it
description: capture.js runs inside the SPA iframe, so window.top is the SPA. A top-frame gate kills fill, icon and capture in real use while jsdom tests pass. Gate on parent===top instead.
resource: internal/browse/capture.js
tags: [browser, capture-js, iframe, vault, testing]
timestamp: 2026-12-24T15:49:34Z
status: deprecated
deprecated_reason: capture.js and the iframe reverse proxy were removed 2026-12-24; every embedded-browser tab renders in headless Chrome over CDP, so there is no framed capture.js to gate. Kept as history only.
---
# capture.js always runs framed: never gate on window.top

## Symptom

Password vault fill, the in-field key icon and submit capture did nothing in the
real embedded browser (local iframe mode). The jsdom unit tests for them passed.

## Cause

The spec gated fill on `window.top === window`. In local mode the proxied page
is embedded in the SPA's iframe, so `window.top` is the SPA window. The check was
false for the page the user sees, so every fill, icon and capture was a no-op.
jsdom is unframed by default (`window.top === window`), so the tests never
exercised the broken branch.

## Rule

- In `internal/browse/capture.js`, use `isPageFrame()`:
  `window.parent !== window && window.parent === window.top`. It is true for the
  page the SPA embeds directly, and false for a nested sub-frame.
- The Chrome-mode observer (`internal/browse/cdp/vault_observer.go`) runs in a
  real top-level page, so `window.top === window` is correct there. Do not copy
  one check into the other context.
- Any new capture.js code that depends on frame position must be tested framed.
  Use the `embedIn(parent, top)` helper in
  `web/src/components/Browser/browseCaptureVault.test.ts`, which sets the parent
  and top windows explicitly. An unframed jsdom test cannot catch a top-frame gate.

Related: the vault design, `docs/superpowers/specs/2026-09-24-browser-password-vault-design.md`
(§6 as-built note).
