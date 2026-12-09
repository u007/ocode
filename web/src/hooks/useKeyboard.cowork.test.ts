import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { useKeyboard } from "./useKeyboard";

/** Fire a keydown on window the way the browser would. `key` is the produced
 *  character, which useKeyboard matches on. */
function press(
  key: string,
  opts: {
    meta?: boolean;
    ctrl?: boolean;
    alt?: boolean;
    shift?: boolean;
    target?: Element;
  } = {},
) {
  const event = new KeyboardEvent("keydown", {
    key,
    metaKey: opts.meta ?? false,
    ctrlKey: opts.ctrl ?? false,
    altKey: opts.alt ?? false,
    shiftKey: opts.shift ?? false,
    bubbles: true,
    cancelable: true,
  });
  (opts.target ?? window).dispatchEvent(event);
  return event;
}

beforeEach(() => {
  vi.stubGlobal("__wails", undefined);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("useKeyboard ⌘B cowork sidebar toggle", () => {
  it("calls onToggleCoworkSidebar once on Cmd+B and prevents the default", () => {
    const onToggleCoworkSidebar = vi.fn();
    renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
    const event = press("b", { meta: true });
    expect(onToggleCoworkSidebar).toHaveBeenCalledTimes(1);
    expect(event.defaultPrevented).toBe(true);
  });

  it("calls onToggleCoworkSidebar once on Ctrl+B", () => {
    const onToggleCoworkSidebar = vi.fn();
    renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
    press("b", { ctrl: true });
    expect(onToggleCoworkSidebar).toHaveBeenCalledTimes(1);
  });

  it("does not fire for bare B", () => {
    const onToggleCoworkSidebar = vi.fn();
    renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
    press("b");
    expect(onToggleCoworkSidebar).not.toHaveBeenCalled();
  });

  it("does not fire for Cmd+Alt+B or Cmd+Shift+B", () => {
    const onToggleCoworkSidebar = vi.fn();
    renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
    // Option+B on macOS produces "∫".
    press("∫", { meta: true, alt: true });
    press("B", { meta: true, shift: true });
    expect(onToggleCoworkSidebar).not.toHaveBeenCalled();
  });

  it("does not steal Ctrl+B from an embedded terminal", () => {
    // Ctrl+B is readline "cursor back" and the tmux prefix.
    const onToggleCoworkSidebar = vi.fn();
    const termHost = document.createElement("div");
    termHost.className = "terminal-host";
    const input = document.createElement("input");
    termHost.appendChild(input);
    document.body.appendChild(termHost);
    try {
      renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
      const event = press("b", { ctrl: true, target: input });
      expect(onToggleCoworkSidebar).not.toHaveBeenCalled();
      expect(event.defaultPrevented).toBe(false);
    } finally {
      termHost.remove();
    }
  });

  it("does not steal Ctrl+B from a text field (macOS cursor back one character)", () => {
    const onToggleCoworkSidebar = vi.fn();
    const textarea = document.createElement("textarea");
    document.body.appendChild(textarea);
    try {
      renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
      const event = press("b", { ctrl: true, target: textarea });
      expect(onToggleCoworkSidebar).not.toHaveBeenCalled();
      expect(event.defaultPrevented).toBe(false);
    } finally {
      textarea.remove();
    }
  });

  it("still toggles on Cmd+B from a text field", () => {
    const onToggleCoworkSidebar = vi.fn();
    const textarea = document.createElement("textarea");
    document.body.appendChild(textarea);
    try {
      renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
      press("b", { meta: true, target: textarea });
      expect(onToggleCoworkSidebar).toHaveBeenCalledTimes(1);
    } finally {
      textarea.remove();
    }
  });

  it("toggles on Ctrl+B when focus is on the document body", () => {
    const onToggleCoworkSidebar = vi.fn();
    renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
    press("b", { ctrl: true, target: document.body });
    expect(onToggleCoworkSidebar).toHaveBeenCalledTimes(1);
  });

  it("still works from the terminal on Cmd+B (macOS never sends it to the pty)", () => {
    const onToggleCoworkSidebar = vi.fn();
    const termHost = document.createElement("div");
    termHost.className = "terminal-host";
    const input = document.createElement("input");
    termHost.appendChild(input);
    document.body.appendChild(termHost);
    try {
      renderHook(() => useKeyboard({ onToggleCoworkSidebar }));
      press("b", { meta: true, target: input });
      expect(onToggleCoworkSidebar).toHaveBeenCalledTimes(1);
    } finally {
      termHost.remove();
    }
  });
});
