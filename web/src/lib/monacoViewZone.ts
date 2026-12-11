/**
 * Monaco paints `.view-lines` over view zones, so a button inside a zone never
 * receives the click. Lift the buttons only — lifting the whole zone (a
 * full-width strip) would hide Monaco's in-editor popups (suggest, hover,
 * parameter hints) that share the `.lines-content` layer with no z-index.
 */
export function raiseViewZoneForClicks(zoneDomNode: HTMLElement): void {
  for (const btn of zoneDomNode.querySelectorAll<HTMLElement>("button")) {
    if (!btn.style.position) btn.style.position = "relative";
    btn.style.zIndex = "1";
  }
}
