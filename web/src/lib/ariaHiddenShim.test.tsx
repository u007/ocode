import { describe, expect, it } from "vitest";
import { hideOthers } from "./ariaHiddenShim";

function mount(role: string): { root: HTMLElement; target: HTMLElement } {
  const root = document.createElement("div");
  const target = document.createElement("div");
  target.setAttribute("role", role);
  document.body.append(root, target);
  return { root, target };
}

describe("aria-hidden shim", () => {
  it("marks a dialog modal, never touches its siblings, and undoes the mark", () => {
    const { root, target } = mount("dialog");
    const undo = hideOthers(target);
    expect(target.getAttribute("aria-modal")).toBe("true");
    expect(root.hasAttribute("aria-hidden")).toBe(false);
    undo();
    expect(target.hasAttribute("aria-modal")).toBe(false);
  });

  it("leaves a menu and its siblings unchanged", () => {
    const { root, target } = mount("menu");
    hideOthers(target)();
    expect(target.hasAttribute("aria-modal")).toBe(false);
    expect(root.hasAttribute("aria-hidden")).toBe(false);
  });

  it("keeps an aria-modal the dialog already set", () => {
    const { target } = mount("alertdialog");
    target.setAttribute("aria-modal", "true");
    hideOthers(target)();
    expect(target.getAttribute("aria-modal")).toBe("true");
  });
});
