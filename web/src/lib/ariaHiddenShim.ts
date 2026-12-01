// Replaces the `aria-hidden` package (aliased in vite.config.ts; vitest externalizes Radix, so tests still load the real package).
// Radix calls hideOthers() on every modal dialog, menu, popover and select. The real
// package toggles aria-hidden on #root, and WebKit then recomputes accessibility state
// and computed style for every descendant: 5-11 s of blocked main thread per open and
// per close at ~19k DOM nodes whenever an accessibility client is attached.
// A dialog gets aria-modal instead, which hides the background without that walk.
// shortcut: menus, popovers and selects no longer hide the background from assistive
// tech; restore the package once WebKit makes the aria-hidden recompute incremental.
// intentional: the reported bug was React hanging on that WebKit main-thread stall.

type Undo = () => void;

export function hideOthers(target: Element | Element[]): Undo {
  const marked = (Array.isArray(target) ? target : [target]).filter((el) => {
    const role = el.getAttribute("role");
    return (role === "dialog" || role === "alertdialog") && !el.hasAttribute("aria-modal");
  });
  for (const el of marked) el.setAttribute("aria-modal", "true");
  return () => {
    for (const el of marked) el.removeAttribute("aria-modal");
  };
}
