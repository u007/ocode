import { SimplePagedScreenReaderStrategy } from "monaco-editor/esm/vs/editor/browser/controller/editContext/screenReaderUtils.js";

/**
 * WebKit drops the first keystroke typed over a BACKWARD (right-to-left)
 * selection, e.g. after Shift+Option+Left or a right-to-left mouse drag.
 *
 * `SimplePagedScreenReaderStrategy.fromEditorSelection` (monaco-editor 0.53,
 * `screenReaderUtils.js`) encodes the selection direction by SWAPPING the
 * offsets (`selectionStart > selectionEnd` for RTL). The textarea input path —
 * the one Safari and the desktop WKWebView use, since neither has EditContext —
 * then calls `textarea.setSelectionRange(start, end)` with the range reversed.
 * WebKit normalizes that to a collapsed caret: the typed character lands at the
 * caret instead of replacing the selection, while Monaco's cached `TextAreaState`
 * still claims a selection, so `deduceInput` routes the edit to composition and
 * `CompositionOperation` discards it. The second keypress re-reads the real
 * textarea and works, which is why typing again appears to register.
 *
 * Writing ordered offsets is the pre-EditContext encoding. Direction is carried
 * by `state.selection` and the DOM `selection.direction`, not by the offsets,
 * so ordering them loses nothing. Upstream still swaps them in 0.58.0 (moved
 * into `TextAreaState.fromScreenReaderContentState`), so an upgrade will not
 * fix this.
 *
 * Upstream: https://github.com/microsoft/monaco-editor/issues/5390
 *
 * shortcut: patches monaco-editor 0.53 internals. When upgrading Monaco,
 * re-verify this bug and move the patch to the module that now swaps the
 * offsets (>= 0.55: `TextAreaState.fromScreenReaderContentState`).
 */
export function fixWebKitBackwardSelectionKeystroke(): void {
  const prototype = SimplePagedScreenReaderStrategy.prototype;
  const original = prototype.fromEditorSelection;
  prototype.fromEditorSelection = function (this: typeof prototype, ...args) {
    const state = original.apply(this, args);
    return {
      ...state,
      selectionStart: Math.min(state.selectionStart, state.selectionEnd),
      selectionEnd: Math.max(state.selectionStart, state.selectionEnd),
    };
  } as typeof original;
}
