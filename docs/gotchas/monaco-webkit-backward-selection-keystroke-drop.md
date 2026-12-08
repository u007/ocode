---
type: Gotcha
title: Monaco drops the first keystroke typed over a backward selection in WebKit
description: In Safari and the desktop WKWebView (no EditContext, textarea input path), Monaco encodes a right-to-left selection by swapping the hidden textarea's offsets. WebKit collapses the reversed range to a caret, deduceInput routes the edit to composition, and the character is discarded — the first key after a backward selection vanishes, the second works. Patched at Monaco setup by ordering the offsets; upstream 0.58 still swaps them, so an upgrade does not fix it.
resource: web/src/lib/monacoSelectionPatch.ts
tags: [web, monaco, webkit, editor, selection]
timestamp: 2026-12-08T05:08:46Z
status: active
---
## SYMPTOM

In the code editor (Monaco), after highlighting text with a **backward** (right-to-left) selection — e.g. Shift+Option+Left, or dragging the mouse right-to-left — the first typed key does not register. A second keypress works, so it looks like typing "fixed itself".

Reproduced live in Playwright WebKit: with the text `Foo` selected backward from column 4 to 1, pressing `a` left the buffer as `Foo`.

## ROOT CAUSE

`monaco-editor` 0.53.0 ships `SimplePagedScreenReaderStrategy.fromEditorSelection` in `esm/vs/editor/browser/controller/editContext/screenReaderUtils.js`. It encodes selection direction by **swapping the offsets**: for a right-to-left selection (`SelectionDirection.RTL`, direction 1) it returns `selectionStart > selectionEnd`.

That swapped pair is fine for the EditContext path (Chrome), which carries direction separately and is unaffected. It breaks on the **textarea input path** used by Safari and the desktop WKWebView — neither has `EditContext` (`typeof window.EditContext === "undefined"` in WebKit). There Monaco writes the pair to the hidden textarea via `textarea.setSelectionRange(start, end)` with no direction argument.

WebKit collapses a reversed range (observed: range 3→0 becomes a 0,0 caret), so the character lands at a collapsed caret while Monaco's cached `TextAreaState` still holds the reversed pair. `deduceInput` then routes the edit to **composition**, and the composition operation discards it. The next keypress re-reads the real textarea state and deduces cleanly — which is why typing again appears to work.

## EVIDENCE

- Unit test, red before the patch: a backward selection returned `selectionStart=3, selectionEnd=0`; after the patch it returns ordered 0..3, and the forward case is unchanged (`web/src/lib/monacoSelectionPatch.test.ts`).
- Throwaway Vite harness + Playwright WebKit (real WebKit, textarea path): without the patch a backward selection dropped the key (buffer stayed `Foo`); with the patch it registered (`a`); forward selections worked in both. Harness files were deleted.
- Playwright Chromium showed no drop — Chrome uses the EditContext path.
- Upstream issue: [microsoft/monaco-editor#5390](https://github.com/microsoft/monaco-editor/issues/5390) (open). Checked the latest release, 0.58.0: it still swaps the offsets, but in `TextAreaState.fromScreenReaderContentState`, so an upgrade does not fix it and the patch location moves at >= 0.55.

## FIX

`fixWebKitBackwardSelectionKeystroke()` (`web/src/lib/monacoSelectionPatch.ts`) wraps `SimplePagedScreenReaderStrategy.prototype.fromEditorSelection` and returns `Math.min`/`Math.max` offsets, leaving `value`, `selection` and `startPositionWithinEditor` untouched. Direction is carried by `state.selection` and the DOM `selection.direction`, not by the offsets, so ordering them loses nothing — it restores the pre-EditContext encoding.

It is called from `web/src/lib/monaco-setup.ts` next to `disableMonacoWebKitClipboardWorkaround()`, before the first editor mounts; that module is imported by `FileEditor` (Files tab, Preview text/code viewer). The deep internal module `monaco-editor/esm/vs/editor/browser/controller/editContext/screenReaderUtils.js` is declared in `web/src/monaco-internal.d.ts` (which already declares the clipboard internal module), so there is no untyped deep import.

## RULE

**shortcut: the patch targets Monaco 0.53 internals — re-verify this bug and move the patch on upgrade.** Upstream 0.58.0 still swaps the offsets, but in `TextAreaState.fromScreenReaderContentState` (>= 0.55); patching `fromEditorSelection` after that move would silently no-op. Carry the upstream link and re-run the regression test against the new version before dropping the patch.

Verify editor input bugs in a real WebKit engine, not only unit tests: jsdom/Chromium cannot reproduce a WebKit textarea range collapse, and the desktop app is WKWebView, so it hits this same textarea path even though Chrome is unaffected.

## REFERENCES

- `web/src/lib/monacoSelectionPatch.ts`, `web/src/lib/monacoSelectionPatch.test.ts`
- `web/src/lib/monaco-setup.ts`, `web/src/monaco-internal.d.ts`
- `node_modules/monaco-editor/esm/vs/editor/browser/controller/editContext/screenReaderUtils.js` (`SimplePagedScreenReaderStrategy.fromEditorSelection`)
- Upstream: https://github.com/microsoft/monaco-editor/issues/5390
- Same pattern — patch Monaco internals at setup: [Monaco's WebKit clipboard workaround spams NotAllowedError and lags every keystroke](monaco-webkit-clipboard-workaround.md)
