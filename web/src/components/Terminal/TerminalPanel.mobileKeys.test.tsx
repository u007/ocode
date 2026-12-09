import { render, act, waitFor, cleanup, fireEvent } from "@testing-library/react";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { TerminalProvider } from "../../stores/terminalStore";
import TerminalPanel, { writeClipboardText } from "./TerminalPanel";
import { FakeTerminal } from "./ghosttyWebMock";

// Regression suite for nav keys typed on a PHONE soft keyboard (SwiftKey's
// arrow row, Gboard's cursor keys). ghostty-web resolves these from
// `event.code` and bails out entirely on `keyCode === 229` (the Android IME
// marker), so a soft-key arrow used to reach neither the encoder nor the pty
// while ordinary text worked (that rides `beforeinput`, not `keydown`). The
// panel now owns the leftovers in a capture-phase listener.

const h = vi.hoisted(() => ({
  sockets: [] as Array<{
    readyState: number;
    onopen: (() => void) | null;
    onmessage: ((e: { data: unknown }) => void) | null;
    onclose: ((e: { wasClean: boolean; code: number; reason: string }) => void) | null;
    send: ((data: string) => void) & { mockClear: () => void };
  }>,
}));

vi.mock("@/lib/eventBus", () => ({
  eventBus: {
    on: () => () => {},
    off: () => {},
    onReconnect: () => () => {},
    offReconnect: () => {},
  },
}));

vi.mock("ghostty-web", async () => (await import("./ghosttyWebMock")).ghosttyWebModule());
vi.mock("./ghosttyInternals", async () => (await import("./ghosttyWebMock")).ghosttyInternalsMock());
vi.mock("./terminalMouse", async () => (await import("./ghosttyWebMock")).terminalMouseMock());
vi.mock("@/api/client", () => ({
  api: {
    cancelPrewarmSpeech: () => Promise.resolve(true),
    prewarmSpeech: () => Promise.resolve(true),
  },
  apiPath: (p: string) => p,
  apiWsPath: (p: string) => `ws://localhost${p}`,
  authToken: () => "tok",
  authHeaders: () => ({}),
  isRemoteSession: () => false,
}));
vi.mock("./terminalAlertSound", () => ({ playAlertSound: vi.fn() }));
vi.mock("./terminalFocus", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./terminalFocus")>()),
  registerTerminalFocus: vi.fn(),
  unregisterTerminalFocus: vi.fn(),
}));
vi.mock("./terminalPersistence", () => ({
  loadProjectTerminals: () => ({ terminals: [{ id: "t1", title: "Terminal 1" }], activeId: "t1" }),
  saveProjectTerminals: vi.fn(),
  loadTerminalBuffer: () => null,
  saveTerminalBuffer: vi.fn(),
}));
vi.mock("@/lib/debug/terminalRegistry", () => ({
  registerTerminal: vi.fn(),
  unregisterTerminal: vi.fn(),
}));
vi.mock("./terminalHistory", () => ({
  restoreTerminalHistory: vi.fn(() => Promise.resolve({ kind: "missing" as const })),
  TerminalHistoryError: class extends Error {},
}));
vi.mock("../Speech/SpeechProvider", () => ({ requestSpeech: vi.fn() }));
vi.mock("../Speech/speechUtils", () => ({ sanitizeSpeechText: (s: string) => s }));

class MockSocket {
  static OPEN = 1;
  readyState = 1;
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onerror: (() => void) | null = null;
  onclose: ((e: { wasClean: boolean; code: number; reason: string }) => void) | null = null;
  send = vi.fn();
  close = vi.fn();
  constructor(public url: string) {
    h.sockets.push(this);
  }
}

const writeText = vi.fn<(text: string) => Promise<void>>(() => Promise.resolve());

Object.defineProperty(navigator, "clipboard", {
  value: { writeText },
  configurable: true,
  writable: true,
});

beforeEach(async () => {
  FakeTerminal.instances.length = 0;
  h.sockets.length = 0;
  // The key bar's collapsed state persists in localStorage; a test that collapses it must not leak.
  localStorage.clear();
  cleanup();
  await writeClipboardText("__reset__");
  await writeClipboardText("");
  writeText.mockClear();
  vi.stubGlobal("WebSocket", MockSocket as unknown as typeof WebSocket);
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response("", { status: 404 }))));
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function mountPanel() {
  const utils = render(
    <TerminalProvider>
      <TerminalPanel
        active
        id="t1"
        projectPath="/proj"
        scrollbackLines={1000}
        fontFamily="mono"
        fontSize={12}
        keybinds={[]}
      />
    </TerminalProvider>,
  );
  await act(async () => {
    for (let i = 0; i < 20; i++) await Promise.resolve();
  });
  expect(FakeTerminal.instances.length).toBe(1);
  const term = FakeTerminal.instances[0];
  // Finish the attach handshake so `term.onData` is allowed to drive the pty.
  await act(async () => {
    h.sockets[0]?.onopen?.();
    h.sockets[0]?.onmessage?.({ data: JSON.stringify({ type: "attach", resumed: true }) });
  });
  return { utils, term, socket: h.sockets[0] };
}

interface SoftKeyInit {
  key: string;
  code?: string;
  keyCode?: number;
  ctrlKey?: boolean;
  altKey?: boolean;
  metaKey?: boolean;
  shiftKey?: boolean;
}

function fireKeyDown(target: HTMLElement, init: SoftKeyInit): { event: KeyboardEvent } {
  const event = new KeyboardEvent("keydown", {
    key: init.key,
    code: init.code ?? "",
    bubbles: true,
    cancelable: true,
    ctrlKey: init.ctrlKey ?? false,
    altKey: init.altKey ?? false,
    metaKey: init.metaKey ?? false,
    shiftKey: init.shiftKey ?? false,
  });
  Object.defineProperty(event, "keyCode", { get: () => init.keyCode ?? 0 });
  target.dispatchEvent(event);
  return { event };
}

describe("soft-keyboard navigation keys in the terminal", () => {
  it("sends an arrow that ghostty-web drops (empty code + Android IME keyCode 229)", async () => {
    const { term, socket } = await mountPanel();
    // SwiftKey delegates its arrow row through InputConnection.sendKeyEvent,
    // and Android marks soft-key events with keyCode 229.
    const { event } = fireKeyDown(term.textarea!, { key: "ArrowUp", code: "", keyCode: 229 });
    expect(socket.send).toHaveBeenCalledWith("\x1b[A");
    expect(event.defaultPrevented).toBe(true);
  });

  it("maps all four arrows", async () => {
    const { term, socket } = await mountPanel();
    const cases: Array<[string, string]> = [
      ["ArrowUp", "\x1b[A"],
      ["ArrowDown", "\x1b[B"],
      ["ArrowRight", "\x1b[C"],
      ["ArrowLeft", "\x1b[D"],
    ];
    for (const [key, seq] of cases) {
      socket.send.mockClear();
      fireKeyDown(term.textarea!, { key, code: "", keyCode: 229 });
      expect(socket.send).toHaveBeenCalledWith(seq);
    }
  });

  it("uses the application-cursor form when DECCKM (mode 1) is on", async () => {
    const { term, socket } = await mountPanel();
    term.modes[1] = true;
    fireKeyDown(term.textarea!, { key: "ArrowUp", code: "", keyCode: 229 });
    expect(socket.send).toHaveBeenCalledWith("\x1bOA");
  });

  it("leaves a hardware arrow to ghostty-web (code present, real keyCode)", async () => {
    const { term, socket } = await mountPanel();
    const { event } = fireKeyDown(term.textarea!, {
      key: "ArrowUp",
      code: "ArrowUp",
      keyCode: 38,
    });
    // ghostty-web's own keydown path encodes this one; intercepting it here
    // would bypass its Kitty/CSI-u encoding and double-send.
    expect(socket.send).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it("leaves a keypad arrow to ghostty-web (physical code it encodes separately)", async () => {
    const { term, socket } = await mountPanel();
    // Numpad8 with numlock off reports key ArrowUp + keyCode 38 but a physical
    // `code`; the keypad has its own encoding (application keypad mode) that
    // only ghostty-web's encoder knows, so it must not be synthesised here.
    const { event } = fireKeyDown(term.textarea!, {
      key: "ArrowUp",
      code: "Numpad8",
      keyCode: 38,
    });
    expect(socket.send).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it("never claims a modified arrow", async () => {
    const { term, socket } = await mountPanel();
    for (const mods of [{ ctrlKey: true }, { altKey: true }, { metaKey: true }, { shiftKey: true }]) {
      const { event } = fireKeyDown(term.textarea!, {
        key: "ArrowLeft",
        code: "",
        keyCode: 229,
        ...mods,
      });
      expect(event.defaultPrevented).toBe(false);
    }
    expect(socket.send).not.toHaveBeenCalled();
  });

  it("ignores a nav key while an IME composition is in progress", async () => {
    const { term, socket } = await mountPanel();
    // During a CJK/predictive composition the arrow keys move between candidates;
    // sending an escape sequence then would corrupt the composition.
    const event = new KeyboardEvent("keydown", {
      key: "ArrowUp",
      code: "",
      bubbles: true,
      cancelable: true,
      isComposing: true,
    });
    Object.defineProperty(event, "keyCode", { get: () => 229 });
    term.textarea!.dispatchEvent(event);
    expect(socket.send).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it("falls back to keyCode when the key string is Unidentified", async () => {
    const { term, socket } = await mountPanel();
    fireKeyDown(term.textarea!, { key: "Unidentified", code: "", keyCode: 40 });
    expect(socket.send).toHaveBeenCalledWith("\x1b[B");
  });

  it("maps Home/End/PageUp/PageDown soft keys too", async () => {
    const { term, socket } = await mountPanel();
    const cases: Array<[string, number, string]> = [
      ["Home", 36, "\x1b[H"],
      ["End", 35, "\x1b[F"],
      ["PageUp", 33, "\x1b[5~"],
      ["PageDown", 34, "\x1b[6~"],
    ];
    for (const [key, keyCode, seq] of cases) {
      socket.send.mockClear();
      fireKeyDown(term.textarea!, { key, code: "", keyCode });
      expect(socket.send).toHaveBeenCalledWith(seq);
    }
  });

  it("ignores keys typed into the find bar", async () => {
    const { term, socket } = await mountPanel();
    // ctrl+f opens the panel's own find bar (inside the container, outside the
    // terminal host) — its ArrowUp must edit the field, never the shell.
    act(() => {
      const e = new KeyboardEvent("keydown", { key: "f", ctrlKey: true, cancelable: true });
      term._customKeyHandler!(e);
    });
    const input = await waitFor(() => {
      const el = document.querySelector<HTMLInputElement>('input[aria-label="Find in terminal"]');
      expect(el).toBeTruthy();
      return el!;
    });
    const { event } = fireKeyDown(input, { key: "ArrowUp", code: "", keyCode: 229 });
    expect(socket.send).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });
});

function fireBeforeInput(target: HTMLElement, inputType: string, isComposing = false): { event: InputEvent } {
  const event = new InputEvent("beforeinput", { bubbles: true, cancelable: true, isComposing });
  // jsdom may not expose inputType on InputEvent, so pin the fields explicitly.
  Object.defineProperty(event, "inputType", { get: () => inputType });
  Object.defineProperty(event, "isComposing", { get: () => isComposing });
  target.dispatchEvent(event);
  return { event };
}

describe("soft-keyboard Backspace in the terminal", () => {
  it("sends DEL once for a soft-keyboard Backspace keydown (keyCode 229)", async () => {
    const { term, socket } = await mountPanel();
    socket.send.mockClear();
    const { event } = fireKeyDown(term.textarea!, { key: "Backspace", code: "", keyCode: 229 });
    expect(socket.send).toHaveBeenCalledTimes(1);
    expect(socket.send).toHaveBeenCalledWith("\x7f");
    expect(event.defaultPrevented).toBe(true);
  });

  it("sends DEL once for a deleteContentBackward beforeinput", async () => {
    const { term, socket } = await mountPanel();
    socket.send.mockClear();
    const { event } = fireBeforeInput(term.textarea!, "deleteContentBackward");
    expect(socket.send).toHaveBeenCalledTimes(1);
    expect(socket.send).toHaveBeenCalledWith("\x7f");
    expect(event.defaultPrevented).toBe(true);
  });

  it("leaves other beforeinput types alone", async () => {
    const { term, socket } = await mountPanel();
    socket.send.mockClear();
    const { event } = fireBeforeInput(term.textarea!, "insertText");
    expect(socket.send).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it("sends nothing for a deleteContentBackward during an IME composition", async () => {
    const { term, socket } = await mountPanel();
    socket.send.mockClear();
    // The IME is still editing its own composed text; the browser owns that delete.
    const { event } = fireBeforeInput(term.textarea!, "deleteContentBackward", true);
    expect(socket.send).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it("leaves a hardware Backspace keydown to ghostty-web (real code, keyCode 8)", async () => {
    const { term, socket } = await mountPanel();
    socket.send.mockClear();
    // ghostty-web encodes this one itself; intercepting it here would double-send.
    const { event } = fireKeyDown(term.textarea!, { key: "Backspace", code: "Backspace", keyCode: 8 });
    expect(socket.send).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });
});

describe("key bar and sticky Ctrl", () => {
  it("docks the key bar after the canvas instead of covering it", async () => {
    const { term } = await mountPanel();
    const bar = document.querySelector('[data-testid="terminal-keyboard-pad"]')!;
    expect(bar).toBeTruthy();
    // A floating/absolute bar would paint over the terminal's last rows.
    expect(bar.className).not.toMatch(/\b(absolute|fixed)\b/);
    // The bar is the column's last child, so it follows the terminal host.
    expect(term.element!.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("folds the next typed character into a control byte, then disarms", async () => {
    const { term, socket } = await mountPanel();
    const ctrl = document.querySelector<HTMLButtonElement>('[data-testid="terminal-keyboard-ctrl"]')!;
    expect(ctrl).toBeEnabled();

    fireEvent.click(ctrl);
    expect(ctrl).toHaveAttribute("aria-pressed", "true");

    socket.send.mockClear();
    act(() => {
      term.input("a", true);
    });
    expect(socket.send).toHaveBeenCalledWith("\x01");
    expect(ctrl).toHaveAttribute("aria-pressed", "false");

    // One shot per arm: the next character is ordinary text again.
    socket.send.mockClear();
    act(() => {
      term.input("a", true);
    });
    expect(socket.send).toHaveBeenCalledWith("a");
  });

  it("keeps Ctrl armed when the key bar collapses, since the keys stay visible", async () => {
    localStorage.setItem("ocode.terminal.keybar.collapsed", "0");
    const { term, socket } = await mountPanel();
    const ctrl = document.querySelector<HTMLButtonElement>('[data-testid="terminal-keyboard-ctrl"]')!;
    fireEvent.click(ctrl);
    expect(ctrl).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(document.querySelector<HTMLElement>('[data-testid="terminal-keyboard-toggle"]')!);
    const keys = document.querySelector<HTMLElement>('[data-testid="terminal-keyboard-keys"]')!;
    expect(keys).not.toBeNull();
    expect(keys.className).not.toContain("flex-wrap");
    expect(ctrl).toHaveAttribute("aria-pressed", "true");

    // The armed modifier is consumed as a control byte, exactly as a hardware
    // Ctrl would send it.
    socket.send.mockClear();
    act(() => {
      term.input("c", true);
    });
    expect(socket.send).toHaveBeenCalledWith("\x03");
    expect(ctrl).toHaveAttribute("aria-pressed", "false");
  });

  it("keeps the voice mic reachable while the key bar is collapsed", async () => {
    localStorage.setItem("ocode.terminal.keybar.collapsed", "1");
    await mountPanel();
    const keys = document.querySelector<HTMLElement>('[data-testid="terminal-keyboard-keys"]')!;
    expect(keys).not.toBeNull();
    expect(keys.className).not.toContain("flex-wrap");
    expect(document.querySelector('[aria-label="Start voice input"]')).not.toBeNull();
  });

  it("keeps Ctrl armed across a terminal-generated reply", async () => {
    const { term, socket } = await mountPanel();
    const ctrl = document.querySelector<HTMLButtonElement>('[data-testid="terminal-keyboard-ctrl"]')!;
    fireEvent.click(ctrl);

    // Focus reports and mouse reports ride the same onData path as typing.
    socket.send.mockClear();
    act(() => {
      term.input("\x1b[I", true);
    });
    expect(socket.send).toHaveBeenCalledWith("\x1b[I");
    expect(ctrl).toHaveAttribute("aria-pressed", "true");

    socket.send.mockClear();
    act(() => {
      term.input("l", true);
    });
    expect(socket.send).toHaveBeenCalledWith("\x0c");
  });

  it("disarms Ctrl when the socket drops and reattaches", async () => {
    const { term, socket } = await mountPanel();
    const ctrl = document.querySelector<HTMLButtonElement>('[data-testid="terminal-keyboard-ctrl"]')!;
    fireEvent.click(ctrl);
    expect(ctrl).toHaveAttribute("aria-pressed", "true");

    // Lose the socket unexpectedly, then reattach on wake. A fresh socket must
    // start with the modifier disarmed, or the next plain keystroke becomes a
    // C0 byte that can interrupt a foreground job the user never meant to signal.
    act(() => {
      socket.readyState = 3; // WebSocket.CLOSED
      socket.onclose?.({ wasClean: false, code: 1006, reason: "" });
    });
    act(() => {
      window.dispatchEvent(new Event("online"));
    });
    expect(h.sockets.length).toBe(2);
    const next = h.sockets[1];
    await act(async () => {
      next.onopen?.();
      next.onmessage?.({ data: JSON.stringify({ type: "attach", resumed: true }) });
    });

    next.send.mockClear();
    act(() => {
      term.input("a", true);
    });
    expect(next.send).toHaveBeenCalledWith("a");
    expect(next.send).not.toHaveBeenCalledWith("\x01");
    expect(ctrl).toHaveAttribute("aria-pressed", "false");
  });
});

describe("terminal focus on a phone", () => {
  it("focuses the hidden textarea, not the contenteditable host, when the tab becomes active", async () => {
    const panel = (active: boolean) => (
      <TerminalProvider>
        <TerminalPanel
          active={active}
          id="t1"
          projectPath="/proj"
          scrollbackLines={1000}
          fontFamily="mono"
          fontSize={12}
          keybinds={[]}
        />
      </TerminalProvider>
    );
    const { rerender } = render(panel(false));
    await waitFor(() => expect(FakeTerminal.instances.length).toBe(1));
    const term = FakeTerminal.instances[0];
    await act(async () => {
      rerender(panel(true));
    });
    // A soft keyboard types into whatever is focused; only the textarea's beforeinput reaches the pty.
    expect(document.activeElement).toBe(term.textarea);
    expect(document.activeElement).not.toBe(term.element);
  });
});
