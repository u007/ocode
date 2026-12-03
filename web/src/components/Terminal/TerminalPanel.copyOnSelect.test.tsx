import { render, fireEvent, act, waitFor, screen, cleanup } from "@testing-library/react";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { TerminalProvider } from "../../stores/terminalStore";
import TerminalPanel, { writeClipboardText } from "./TerminalPanel";
import { FakeTerminal } from "./ghosttyWebMock";
import { setSelectionAbsolute } from "./ghosttyInternals";
import { requestSpeech } from "../Speech/SpeechProvider";

// lib/wails.ts reads the desktop clipboard nonce from ?clip= once, when it is
// first imported. vi.hoisted runs before the static imports above, so the page
// URL carries the nonce by the time that happens.
vi.hoisted(() => {
  window.history.replaceState({}, "", "/?clip=testnonce");
});

// Regression suite for terminal copy-on-selection (TUI parity): the TUI copies
// a dragged selection to the system clipboard on mouse release
// (internal/tui/model.go clipboard.WriteAll); the desktop/web terminal only
// copied via right-click → Copy, so a selection never reached the system
// clipboard. This file locks in: (1) mouse-up copies the active selection,
// (2) a plain click without a selection never touches the clipboard, (3) the
// debounced onSelectionChange fallback copies after the selection settles, and
// (4) a cleared selection schedules a no-op that writes nothing.

// ghostty-web needs canvas/layout jsdom lacks, so the Terminal is stubbed
// (ghosttyWebMock.ts). The stub exposes the selection handlers the panel
// registers and a mutable selection string the tests control.
const h = vi.hoisted(() => ({
  sockets: [] as Array<{ onopen: (() => void) | null; send: (data: string) => void }>,
}));

// terminalStore subscribes to the server's `terminal_tabs_changed` bus event;
// the real eventBus auto-starts an SSE stream on the first on(), calling
// remoteApiBase() from this suite's partial api mock. Mirrors the real bus
// surface the store uses (on/off/onReconnect/offReconnect).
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
  // TerminalPanel now owns a voice recorder, whose unmount cancels a model
  // prewarm; the stub keeps that cleanup from throwing in a suite that never
  // records.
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
vi.mock("./terminalFocus", () => ({
  registerTerminalFocus: vi.fn(),
  unregisterTerminalFocus: vi.fn(),
  focusTerminalInput: vi.fn(),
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

// navigator.clipboard.writeText is undefined in jsdom; install a stub the
// tests can assert against.
const writeText = vi.fn<(text: string) => Promise<void>>(() => Promise.resolve());

// jsdom has no navigator.clipboard at all; install the stub BEFORE the reset
// writes below (writeClipboardText would otherwise take its execCommand
// fallback, which jsdom also lacks).
Object.defineProperty(navigator, "clipboard", {
  value: { writeText },
  configurable: true,
  writable: true,
});

beforeEach(async () => {
  FakeTerminal.instances.length = 0;
  h.sockets.length = 0;
  // The panel dedupes same-text clipboard writes within a short window (one
  // physical Cmd+C can legitimately take two copy paths in the desktop
  // shell). Tests that intentionally re-copy the same text must not observe
  // a leftover window from a previous test: run two throwaway writes so the
  // last seen text is "" rather than a payload of the previous test, then
  // clear the spy so per-test "never called" assertions stay valid.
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
  vi.useRealTimers();
});

function Panel() {
  return (
    <TerminalProvider>
      <TerminalPanel active id="t1" projectPath="/proj" scrollbackLines={1000} fontFamily="mono" fontSize={12} />
    </TerminalProvider>
  );
}

// The panel mounts asynchronously (it awaits the libghostty wasm load, then the
// mocked history restore, before constructing the terminal and opening the
// socket), so drain microtasks until both exist.
async function mountPanel() {
  const utils = render(<Panel />);
  await act(async () => {
    for (let i = 0; i < 20; i++) await Promise.resolve();
  });
  expect(FakeTerminal.instances.length).toBe(1);
  expect(h.sockets.length).toBeGreaterThan(0);
  return utils;
}

describe("terminal clipboard shortcuts (Cmd/Ctrl+C copy, Cmd/Ctrl+V paste)", () => {
  // The stub Terminal must capture the custom key handler the panel installs.
  beforeEach(() => {
    for (const t of FakeTerminal.instances) t._customKeyHandler = null;
  });

  function fireKey(init: { key: string; metaKey?: boolean; ctrlKey?: boolean; altKey?: boolean; shiftKey?: boolean }) {
    const term = FakeTerminal.instances[0];
    expect(term._customKeyHandler).toBeTruthy();
    const { key, ...modifiers } = init;
    const e = new KeyboardEvent("keydown", { key, ...modifiers, bubbles: true, cancelable: true });
    // The stub records the handler; invoke it the way ghostty-web's keydown
    // path does: true = handled (the terminal is skipped AND ghostty-web calls
    // preventDefault); false = carry on, event untouched.
    const handled = term._customKeyHandler!(e);
    if (handled) e.preventDefault();
    return { handled, defaultPrevented: e.defaultPrevented };
  }

  it("copies with Cmd/Ctrl+C when a selection exists and handles the key (no \\x03)", async () => {
    await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "selected command output";

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    // mac: metaKey+C
    const mac = fireKey({ key: "c", metaKey: true });
    expect(mac.handled).toBe(true); // ghostty-web must not process the keydown
    expect(mac.defaultPrevented).toBe(true); // nor run native copy a second time
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("selected command output"));
  });

  it("copies with Ctrl+C with a selection on linux/windows too", async () => {
    await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "selected command output";

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const win = fireKey({ key: "c", ctrlKey: true });
    expect(win.handled).toBe(true);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("selected command output"));
  });

  it("dedupes same-text copies racing for one keystroke (menu copy event + keydown write)", async () => {
    vi.useFakeTimers();
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "dup copy text";

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    // Path 1: the desktop native Edit ▸ Copy role fires the WKWebView copy:
    // selector → a DOM copy event over the terminal selection (the container
    // listener writes it into clipboardData and marks it seen).
    const host = container.firstElementChild as HTMLElement;
    const store = new Map<string, string>();
    const dt = {
      setData: (type: string, value: string) => void store.set(type, value),
      getData: (type: string) => store.get(type) ?? "",
    };
    const copyEv = new Event("copy", { bubbles: true, cancelable: true }) as ClipboardEvent;
    Object.defineProperty(copyEv, "clipboardData", { value: dt });
    fireEvent(host, copyEv);
    expect(copyEv.defaultPrevented).toBe(true);
    expect(dt.getData("text/plain")).toBe("dup copy text");
    expect(writeText).not.toHaveBeenCalled();

    // Path 2: the SAME keystroke's keydown also reached the page; the
    // Clipboard-API write must be recognized as the duplicate and dropped.
    const key = fireKey({ key: "c", metaKey: true });
    expect(key.handled).toBe(true);
    expect(key.defaultPrevented).toBe(true);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(100);
    });
    expect(writeText).not.toHaveBeenCalled();

    // After the window passes, copying the same text again is a fresh,
    // deliberate copy and must write.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(300);
    });
    const again = fireKey({ key: "c", metaKey: true });
    expect(again.handled).toBe(true);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(writeText).toHaveBeenCalledWith("dup copy text");
  });

  it("dedupes mouse-up + debounced selection-change double writes", async () => {
    vi.useFakeTimers();
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "dragged text";

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const host = container.firstElementChild as HTMLElement;
    // Mouse-up inside the container: immediate copy-on-selection write.
    fireEvent.mouseUp(host, { clientX: 10, clientY: 10 });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(writeText).toHaveBeenCalledTimes(1);
    expect(writeText).toHaveBeenCalledWith("dragged text");

    // The debounced onSelectionChange fallback then fires for the same
    // settled selection: same text inside the window → no second write.
    act(() => {
      term._selectionChange?.();
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(writeText).toHaveBeenCalledTimes(1);
  });

  it("lets Ctrl+C fall through when there is no selection (SIGINT)", async () => {
    await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "";

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const r = fireKey({ key: "c", ctrlKey: true });
    expect(r.handled).toBe(false); // the terminal converts it to \x03 as usual
    expect(r.defaultPrevented).toBe(false);
    expect(writeText).not.toHaveBeenCalled();
  });

  // ── Cmd/Ctrl+V: the browser's `paste` event is the ONLY paste path ────
  //
  // A browser's Cmd/Ctrl+V default action is to dispatch a `paste`
  // ClipboardEvent on the focused editable element — for a terminal that is
  // ghostty-web's hidden textarea. ghostty-web listens for that event itself and
  // pastes the clipboard, and it skips (ctrl|meta)+KeyV in its keydown path
  // without preventDefault. So a clipboard read in the keydown handler is a
  // second paste of the same text: one from the read, one from ghostty-web's own
  // listener. The helper below models the real DOM shape — the terminal's
  // hidden textarea (inside the host element term.open() received) carrying its
  // own paste listener, inside the panel container that owns the event.
  function withGhosttyPasteListener(term: FakeTerminal) {
    const textarea = term.textarea!;
    textarea.addEventListener("paste", (e) => {
      const data = (e as ClipboardEvent).clipboardData?.getData("text/plain") ?? "";
      // Exactly what ghostty-web's paste handler does with the event.
      if (data) term.paste(data);
    });
    return textarea;
  }

  function firePaste(target: HTMLElement, text: string) {
    const store = new Map<string, string>([["text/plain", text]]);
    const dt = {
      getData: (type: string) => store.get(type) ?? "",
      setData: (type: string, value: string) => void store.set(type, value),
    };
    const ev = new Event("paste", { bubbles: true, cancelable: true }) as ClipboardEvent;
    Object.defineProperty(ev, "clipboardData", { value: dt });
    fireEvent(target, ev);
    return { defaultPrevented: ev.defaultPrevented };
  }

  it("Cmd/Ctrl+V keydown is not handled (no preventDefault) and leaves the paste to the browser's paste event", async () => {
    const readText = vi.fn(() => Promise.resolve("pasted text"));
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText, readText },
      configurable: true,
      writable: true,
    });
    await mountPanel();
    const term = FakeTerminal.instances[0];
    const paste = vi.fn();
    term.paste = paste;
    const textarea = withGhosttyPasteListener(term);

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const mac = fireKey({ key: "v", metaKey: true });
    // ghostty-web already skips (ctrl|meta)+KeyV before encoding (no \x16);
    // returning true here would preventDefault and kill the browser's `paste`.
    expect(mac.handled).toBe(false);
    expect(mac.defaultPrevented).toBe(false); // the browser must still fire `paste`
    const win = fireKey({ key: "v", ctrlKey: true });
    expect(win.handled).toBe(false);
    expect(win.defaultPrevented).toBe(false);
    await act(async () => {
      await Promise.resolve();
    });

    // The keydown must not paste by itself: the browser's own paste event
    // does, so a clipboard read here is the double paste.
    expect(readText).not.toHaveBeenCalled();
    expect(paste).not.toHaveBeenCalled();
    // Never a raw socket write: paste goes through term.paste (bracketed-paste aware).
    expect(h.sockets[0]?.send).not.toHaveBeenCalled();

    // …and that one event pastes exactly once, even though ghostty-web has a paste
    // listener of its own on the focused element.
    firePaste(textarea, "pasted text");
    expect(paste).toHaveBeenCalledTimes(1);
    expect(paste).toHaveBeenCalledWith("pasted text");
  });

  it("pastes a native paste event once and keeps ghostty-web's own paste listener from seeing it", async () => {
    await mountPanel();
    const term = FakeTerminal.instances[0];
    const paste = vi.fn();
    term.paste = paste;
    const textarea = withGhosttyPasteListener(term);

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const ev = firePaste(textarea, "hello from the clipboard");
    expect(paste).toHaveBeenCalledTimes(1);
    expect(paste).toHaveBeenCalledWith("hello from the clipboard");
    // The panel owns the paste: the event is consumed at the container, so the
    // terminal cannot paste the same text a second time.
    expect(ev.defaultPrevented).toBe(true);
  });

  it("drops a duplicate paste event for one physical paste (shell menu role + keydown default action)", async () => {
    await mountPanel();
    const term = FakeTerminal.instances[0];
    const paste = vi.fn();
    term.paste = paste;
    const textarea = withGhosttyPasteListener(term);

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    // The desktop shell's Edit ▸ Paste role and the Cmd+V keydown default
    // action are separate routes for one keystroke (the copy path has the
    // same dual route, see the dedupe above). One keystroke, one paste.
    firePaste(textarea, "pasted once");
    const dup = firePaste(textarea, "pasted once");
    expect(paste).toHaveBeenCalledTimes(1);
    expect(dup.defaultPrevented).toBe(true);
  });

  // 100ms pins the window as SHORT: the two deliveries of one physical paste
  // land within a few ms, so anything near the copy window's 250ms would start
  // swallowing a user's own rapid repeat.
  it("still pastes the same text again 100ms later — the dedupe window stays short", async () => {
    vi.useFakeTimers();
    await mountPanel();
    const term = FakeTerminal.instances[0];
    const paste = vi.fn();
    term.paste = paste;
    const textarea = withGhosttyPasteListener(term);

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    firePaste(textarea, "again");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(100);
    });
    firePaste(textarea, "again");
    expect(paste).toHaveBeenCalledTimes(2);
  });

  it("leaves a paste aimed at another input inside the panel (the find bar) alone", async () => {
    const readText = vi.fn(() => Promise.resolve("should not reach the shell"));
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText, readText },
      configurable: true,
      writable: true,
    });
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    const paste = vi.fn();
    term.paste = paste;
    const host = container.firstElementChild as HTMLElement;
    withGhosttyPasteListener(term);

    // TerminalFindBar renders its own search input inside the same container,
    // and this listener runs in the capture phase on that container — so it
    // sees a paste aimed at the find field too. A capture-phase hijack is
    // invisible in the shell and just breaks the find box.
    const findInput = document.createElement("input");
    host.appendChild(findInput);
    const ev = firePaste(findInput, "query text");

    expect(paste).not.toHaveBeenCalled();
    expect(ev.defaultPrevented).toBe(false);
  });

  it("pastes the right-click menu Paste through term.paste, never a raw socket write", async () => {
    const readText = vi.fn(() => Promise.resolve("menu paste"));
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText, readText },
      configurable: true,
      writable: true,
    });
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    const paste = vi.fn();
    term.paste = paste;

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    // The context menu's Paste is a distinct action (not a delivery of the
    // Cmd/Ctrl+V keystroke, so it is deliberately not deduped) but it must
    // use the same path: a raw sock.send would skip bracketed-paste wrapping
    // and the attach handshake that term.onData guards.
    fireEvent.contextMenu(container.firstElementChild as HTMLElement);
    const menuItem = await screen.findByText("Paste");
    await act(async () => {
      fireEvent.click(menuItem);
      await Promise.resolve();
    });

    expect(readText).toHaveBeenCalled();
    expect(paste).toHaveBeenCalledWith("menu paste");
    expect(h.sockets[0]?.send).not.toHaveBeenCalled();
  });

  it("never drops a paste of different text inside the duplicate window", async () => {
    await mountPanel();
    const term = FakeTerminal.instances[0];
    const paste = vi.fn();
    term.paste = paste;
    const textarea = withGhosttyPasteListener(term);

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    firePaste(textarea, "first");
    firePaste(textarea, "second");
    expect(paste).toHaveBeenCalledTimes(2);
    expect(paste).toHaveBeenNthCalledWith(1, "first");
    expect(paste).toHaveBeenNthCalledWith(2, "second");
  });

  it("does not send \\x03 or \\x16 through onData for clipboard shortcuts", async () => {
    const readText = vi.fn(() => Promise.resolve("x"));
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText, readText },
      configurable: true,
      writable: true,
    });
    await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "sel";
    const paste = vi.fn();
    term.paste = paste;

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    fireKey({ key: "c", metaKey: true });
    fireKey({ key: "v", metaKey: true });
    await act(async () => {
      await Promise.resolve();
    });

    const sent = (h.sockets[0]!.send as ReturnType<typeof vi.fn>).mock.calls.map((c: unknown[]) => String(c[0]));
    expect(sent.join("")).not.toContain("\x03");
    expect(sent.join("")).not.toContain("\x16");
  });

  it("Shift+Enter sends CSI-u once and cancels the keydown so the follow-up keypress cannot send \\r", async () => {
    await mountPanel();
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const down = fireKey({ key: "Enter", shiftKey: true });
    // Handled: ghostty-web skips its own encoding of this Enter and itself
    // calls preventDefault, so the browser cannot fire a follow-up keypress
    // that would send "\r".
    expect(down.handled).toBe(true);
    expect(down.defaultPrevented).toBe(true);

    const sent = (h.sockets[0]!.send as ReturnType<typeof vi.fn>).mock.calls.map((c: unknown[]) => String(c[0]));
    expect(sent).toEqual(["\x1b[13;2u"]);
  });

  it("container copy event writes the terminal selection to clipboardData (desktop Edit-menu fallback)", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "menu copy text";

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const host = container.firstElementChild as HTMLElement;
    // jsdom has no DataTransfer; a minimal {getData, setData} stub is all
    // the handler touches.
    const store = new Map<string, string>();
    const dt = {
      setData: (type: string, value: string) => void store.set(type, value),
      getData: (type: string) => store.get(type) ?? "",
    };
    // jsdom lacks ClipboardEvent too — synthesize from Event.
    const ev = new Event("copy", { bubbles: true, cancelable: true }) as ClipboardEvent;
    Object.defineProperty(ev, "clipboardData", { value: dt });
    fireEvent(host, ev);

    expect(ev.defaultPrevented).toBe(true);
    expect(dt.getData("text/plain")).toBe("menu copy text");
  });

  it("leaves copying from unrelated text fields alone", async () => {
    await mountPanel();
    FakeTerminal.instances[0].selectionText = "stale terminal selection";
    const input = document.createElement("input");
    document.body.appendChild(input);
    try {
      input.focus();
      const setData = vi.fn();
      const event = new Event("copy", { bubbles: true, cancelable: true });
      Object.defineProperty(event, "clipboardData", { value: { setData } });
      fireEvent(input, event);
      expect(event.defaultPrevented).toBe(false);
      expect(setData).not.toHaveBeenCalled();
      expect(writeText).not.toHaveBeenCalled();
    } finally {
      input.remove();
    }
  });

  it("leaves a copy from the find bar's input alone when the terminal shows no selection", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;
    // A drag leaves a snapshot behind; the terminal then drops its own selection.
    term.selectionText = "stale snapshot";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("stale snapshot"));
    term.selectionText = "";
    act(() => term._selectionChange?.());

    const input = document.createElement("input");
    host.appendChild(input);
    input.focus();
    const setData = vi.fn();
    const event = new Event("copy", { bubbles: true, cancelable: true });
    Object.defineProperty(event, "clipboardData", { value: { setData } });
    fireEvent(input, event);
    expect(event.defaultPrevented).toBe(false);
    expect(setData).not.toHaveBeenCalled();
  });
});

describe("terminal copy under a redrawing program (claude code over ssh)", () => {
  // The terminal stores a selection as buffer coordinates, not text. A TUI that
  // redraws in place (claude code's Ink renderer) rewrites the rows under the
  // selection every frame, so a later live read of getSelection() returns a
  // partial/mutated line set. The text the user saw at release must be what
  // every later copy path (Cmd+C, Edit-menu copy event) writes.
  function fireKey(init: { key: string; metaKey?: boolean; ctrlKey?: boolean; shiftKey?: boolean }) {
    const term = FakeTerminal.instances[0];
    const { key, ...modifiers } = init;
    const e = new KeyboardEvent("keydown", { key, ...modifiers, bubbles: true, cancelable: true });
    return term._customKeyHandler!(e);
  }

  it("Cmd+C after a redraw writes the text selected at mouse-up, not the mutated buffer", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "line one\nline two\nline three";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 40 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 40 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("line one\nline two\nline three"));
    writeText.mockClear();

    // Program erases and partially rewrites the rows under the selection.
    term.selectionText = "line one\n\n";
    await new Promise((r) => setTimeout(r, 300));

    expect(fireKey({ key: "c", metaKey: true })).toBe(true);
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
    expect(writeText).toHaveBeenCalledWith("line one\nline two\nline three");
  });

  it("Edit-menu copy event after a redraw carries the text selected at mouse-up", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "alpha\nbeta";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 40 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 40 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("alpha\nbeta"));

    term.selectionText = "alpha\n";
    await new Promise((r) => setTimeout(r, 300));

    const setData = vi.fn();
    const ev = new Event("copy", { bubbles: true, cancelable: true }) as ClipboardEvent;
    Object.defineProperty(ev, "clipboardData", { value: { setData } });
    host.dispatchEvent(ev);
    expect(setData).toHaveBeenCalledWith("text/plain", "alpha\nbeta");
  });

  it("Select All after an earlier drag copies the live selection, not the stale drag snapshot", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "dragged";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("dragged"));
    writeText.mockClear();

    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    fireEvent.click(screen.getByText("Select All"));
    expect(term.selectAll).toHaveBeenCalled();
    term.selectionText = "entire buffer";

    expect(fireKey({ key: "c", metaKey: true })).toBe(true);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("entire buffer"));
  });

  it("ignores onSelectionChange fired by scrollback trim (no pointer gesture) and keeps the clipboard", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "keep me";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("keep me"));
    writeText.mockClear();

    // Output scrolls: the terminal adjusts the selection rows and fires
    // onSelectionChange; the rows now hold rewritten content.
    term.selectionText = "keep";
    act(() => term._selectionChange?.());
    await new Promise((r) => setTimeout(r, 300));
    expect(writeText).not.toHaveBeenCalled();
  });

  it("still copies a drag released outside the container via the debounced path", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    term.selectionText = "released outside";
    act(() => term._selectionChange?.());
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("released outside"));
  });

  it("right-click → Copy copies the word selected even though the mouse-up report cleared it (mouse-tracking app)", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    // claude code has ?1000/?1006 on: a contextmenu listener selects
    // the word under the cursor, then the button-release mouse report counts
    // as user input and the terminal clears that selection again before the user
    // can reach the menu.
    fireEvent.mouseDown(host, { button: 2, clientX: 20, clientY: 20 });
    term.selectionText = "word";
    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    term.selectionText = "";
    act(() => term._selectionChange?.());
    fireEvent.mouseUp(host, { button: 2, clientX: 20, clientY: 20 });

    const copy = screen.getByText("Copy").closest("button")!;
    expect(copy.disabled).toBe(false);
    fireEvent.mouseDown(copy);
    fireEvent.mouseUp(copy);
    await act(async () => {
      fireEvent.click(copy);
      await Promise.resolve();
    });
    expect(writeText).toHaveBeenCalledWith("word");
    expect(screen.queryByText("Copy")).toBeNull();
  });

  it("right-click → Copy after a scrollback trim dropped the selection still copies the dragged text", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "scrolled away";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("scrolled away"));
    writeText.mockClear();
    await new Promise((r) => setTimeout(r, 300));

    term.selectionText = "";
    act(() => term._selectionChange?.());

    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    const copy = screen.getByText("Copy").closest("button")!;
    expect(copy.disabled).toBe(false);
    await act(async () => {
      fireEvent.click(copy);
      await Promise.resolve();
    });
    expect(writeText).toHaveBeenCalledWith("scrolled away");
    expect(screen.queryByText("Copy")).toBeNull();
  });

  it("a plain left click in the terminal drops the snapshot (user deselected)", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "old";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("old"));
    writeText.mockClear();

    term.selectionText = "";
    fireEvent.mouseDown(host, { clientX: 30, clientY: 30 });
    act(() => term._selectionChange?.());
    fireEvent.mouseUp(host, { clientX: 30, clientY: 30 });

    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    const copy = screen.getByText("Copy").closest("button")!;
    expect(copy.disabled).toBe(true);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("a key that reaches the pty drops the snapshot; bare modifiers and Cmd-combos do not", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "typed over";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("typed over"));
    writeText.mockClear();
    term.selectionText = "";
    act(() => term._selectionChange?.());

    fireKey({ key: "Shift" });
    fireKey({ key: "ArrowUp", metaKey: true });
    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    expect((screen.getByText("Copy").closest("button") as HTMLButtonElement).disabled).toBe(false);
    fireEvent.keyDown(document, { key: "Escape" });

    fireKey({ key: "a" });
    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    expect((screen.getByText("Copy").closest("button") as HTMLButtonElement).disabled).toBe(true);
  });

  it("right-click over the dragged range keeps the mouse-up snapshot, not the rewritten rows", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "line one\nline two\nline three";
    term.selectAbsolute(0, 1, 10, 3);
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 40 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 40 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("line one\nline two\nline three"));
    writeText.mockClear();
    // Past the same-text duplicate-copy window, so the Copy below is a real write.
    await new Promise((r) => setTimeout(r, 300));

    // The Ink redraw rewrote the rows under the still-highlighted range.
    term.selectionText = "line one\n\n";
    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    const copy = screen.getByText("Copy").closest("button")!;
    await act(async () => {
      fireEvent.click(copy);
      await Promise.resolve();
    });
    expect(writeText).toHaveBeenCalledWith("line one\nline two\nline three");
  });

  it("right-click that selects a word over a NEW range replaces the snapshot", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "dragged";
    term.selectAbsolute(0, 1, 7, 1);
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("dragged"));
    writeText.mockClear();

    term.selectionText = "word";
    term.selectAbsolute(3, 9, 7, 9);
    fireEvent.contextMenu(host, { clientX: 20, clientY: 90 });
    const copy = screen.getByText("Copy").closest("button")!;
    await act(async () => {
      fireEvent.click(copy);
      await Promise.resolve();
    });
    expect(writeText).toHaveBeenCalledWith("word");
  });

  it("right-click INSIDE the dragged range keeps the whole drag when the mouse report cleared it and a word was re-selected", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "one two three";
    term.selectAbsolute(0, 1, 13, 1);
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 120, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 120, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("one two three"));
    writeText.mockClear();
    await new Promise((r) => setTimeout(r, 300));

    // Mouse-tracking app: the right-button press report cleared the drag and a
    // later selection holds only the word under the cursor, a word inside the
    // range the user highlighted.
    fireEvent.mouseDown(host, { button: 2, clientX: 50, clientY: 12 });
    term.selectionText = "";
    act(() => term._selectionChange?.());
    term.selectionText = "two";
    term.selectAbsolute(4, 1, 7, 1);
    fireEvent.contextMenu(host, { clientX: 50, clientY: 12 });
    fireEvent.mouseUp(host, { button: 2, clientX: 50, clientY: 12 });

    const copy = screen.getByText("Copy").closest("button")!;
    expect(copy.disabled).toBe(false);
    await act(async () => {
      fireEvent.click(copy);
      await Promise.resolve();
    });
    expect(writeText).toHaveBeenCalledWith("one two three");

    fireEvent.contextMenu(host, { clientX: 50, clientY: 12 });
    fireEvent.click(screen.getByText("Play selection").closest("button")!);
    expect(requestSpeech).toHaveBeenCalledWith("one two three");
  });

  it("a right-button press/release never copies the word rightClickSelectsWord picked", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    fireEvent.mouseDown(host, { button: 2, clientX: 20, clientY: 20 });
    term.selectionText = "wordUnderCursor";
    act(() => term._selectionChange?.());
    fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
    fireEvent.mouseUp(host, { button: 2, clientX: 20, clientY: 20 });
    await new Promise((r) => setTimeout(r, 300));
    expect(writeText).not.toHaveBeenCalled();
    // The word is still offered to the menu's Copy.
    expect((screen.getByText("Copy").closest("button") as HTMLButtonElement).disabled).toBe(false);
  });

  it("a press on the panel's own chrome leaves the snapshot alone", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "keep across chrome click";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("keep across chrome click"));
    writeText.mockClear();
    await new Promise((r) => setTimeout(r, 300));

    fireKey({ key: "f", metaKey: true });
    const findInput = await screen.findByRole("search");
    fireEvent.mouseDown(findInput, { clientX: 300, clientY: 10 });
    fireEvent.mouseUp(findInput, { clientX: 300, clientY: 10 });

    term.selectionText = "keep\n\n";
    expect(fireKey({ key: "c", metaKey: true })).toBe(true);
    expect(writeText).toHaveBeenCalledWith("keep across chrome click");
  });

  it("Ctrl+C as SIGINT, Cmd+V and Shift+Enter all drop the snapshot", async () => {
    for (const key of [
      { key: "c", ctrlKey: true },
      { key: "v", metaKey: true },
      { key: "Enter", shiftKey: true },
    ]) {
      // Distinct text per iteration: same-text writes inside the duplicate
      // window are dropped.
      const text = `typed over ${key.key}`;
      cleanup();
      writeText.mockClear();
      FakeTerminal.instances.length = 0;
      h.sockets.length = 0;
      const { container } = await mountPanel();
      const term = FakeTerminal.instances[0];
      await act(async () => {
        h.sockets[0]?.onopen?.();
      });
      const host = container.firstElementChild as HTMLElement;

      term.selectionText = text;
      fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
      fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
      fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
      await waitFor(() => expect(writeText).toHaveBeenCalledWith(text));
      term.selectionText = "";
      act(() => term._selectionChange?.());

      fireKey(key);
      fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
      expect((screen.getByText("Copy").closest("button") as HTMLButtonElement).disabled, JSON.stringify(key)).toBe(true);
    }
  });

  it("drops the snapshot once the selection is cleared so Ctrl+C sends SIGINT again", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    term.selectionText = "old";
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("old"));
    writeText.mockClear();

    term.selectionText = "";
    act(() => term._selectionChange?.());
    expect(fireKey({ key: "c", metaKey: true })).toBe(false);
    await new Promise((r) => setTimeout(r, 300));
    expect(writeText).not.toHaveBeenCalled();
  });

  it("Cmd+C copies a newer, larger live selection instead of a stale one-word snapshot", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    // A prior gesture left a one-word snapshot (e.g. a double-click selected a
    // word, or a right-click that picked one word out of a cleared drag).
    term.selectionText = "word";
    term.selectAbsolute(4, 1, 7, 1);
    fireEvent.mouseDown(host, { clientX: 50, clientY: 12 });
    fireEvent.mouseMove(host, { clientX: 70, clientY: 12 });
    fireEvent.mouseUp(host, { clientX: 70, clientY: 12 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("word"));
    writeText.mockClear();

    // The user then selects a larger phrase whose range lies OUTSIDE the word's
    // range. Cmd+C must copy the phrase, the same text right-click → Copy takes.
    term.selectionText = "one two three";
    term.selectAbsolute(0, 1, 13, 1);
    expect(fireKey({ key: "c", metaKey: true })).toBe(true);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("one two three"));
  });

  it("Cmd+C after the viewport scrolls and the rows are rewritten still copies the mouse-up snapshot", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    await act(async () => {
      h.sockets[0]?.onopen?.();
    });
    const host = container.firstElementChild as HTMLElement;

    // Twenty rows of scrollback sit above the live screen, and the drag is in them: absolute rows 22..24
    // are viewport rows 2..4 while the viewport is at the bottom.
    term.scrollbackLength = 20;
    term.selectionText = "line one\nline two\nline three";
    term.selectAbsolute(0, 22, 10, 24);
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host, { clientX: 60, clientY: 40 });
    fireEvent.mouseUp(host, { clientX: 60, clientY: 40 });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("line one\nline two\nline three"));
    writeText.mockClear();
    // Past the same-text duplicate-copy window, so the Cmd+C below is a real write.
    await new Promise((r) => setTimeout(r, 300));

    // The user scrolls back 5 lines: the same selection now sits at viewport rows 7..9, and the rows under
    // it were rewritten by a redrawing program.
    term.viewportY = 5;
    term.selectionText = "line one\n\n";

    expect(fireKey({ key: "c", metaKey: true })).toBe(true);
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
    expect(writeText).toHaveBeenCalledWith("line one\nline two\nline three");
  });

  describe("find highlights are programmatic selections", () => {
    // ghostty-web's setSelectionAbsolute, modelled on the fake: the range is stored and the selected
    // text is read back from the buffer rows, as the real library does.
    function modelFindHighlight() {
      vi.mocked(setSelectionAbsolute).mockImplementation((t, c0, r0, c1, r1) => {
        (t as unknown as FakeTerminal).selectRangeFromBuffer(c0, r0, c1, r1);
      });
    }

    afterEach(() => {
      vi.mocked(setSelectionAbsolute).mockReset();
    });

    async function findInBar(query: string) {
      act(() => {
        fireKey({ key: "f", metaKey: true });
      });
      const bar = await screen.findByRole("search");
      fireEvent.change(bar.querySelector("input")!, { target: { value: query } });
    }

    it("Select All, Cmd+C, then a find match inside that range: Cmd+C copies the match", async () => {
      const { container } = await mountPanel();
      const term = FakeTerminal.instances[0];
      await act(async () => {
        h.sockets[0]?.onopen?.();
      });
      const host = container.firstElementChild as HTMLElement;
      modelFindHighlight();
      term.setBufferLines(["line one", "line two", "find me here"]);
      term.selectRangeFromBuffer(0, 0, 11, 2);

      // Select All is not a pointer selection: the menu may snapshot what is under it, but Select All drops that.
      fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
      await act(async () => {
        fireEvent.click(screen.getByText("Select All").closest("button")!);
        await Promise.resolve();
      });
      expect(fireKey({ key: "c", metaKey: true })).toBe(true);
      await waitFor(() => expect(writeText).toHaveBeenCalledWith("line one\nline two\nfind me here"));
      writeText.mockClear();
      await new Promise((r) => setTimeout(r, 300));

      await findInBar("find me");
      expect(term.getSelection()).toBe("find me");

      expect(fireKey({ key: "c", metaKey: true })).toBe(true);
      await waitFor(() => expect(writeText).toHaveBeenCalledWith("find me"));
    });

    it("Select All, Cmd+C, then a selection inside that range made without a pointer: Cmd+C copies the new selection", async () => {
      const { container } = await mountPanel();
      const term = FakeTerminal.instances[0];
      await act(async () => {
        h.sockets[0]?.onopen?.();
      });
      const host = container.firstElementChild as HTMLElement;
      term.setBufferLines(["line one", "line two", "find me here"]);
      term.selectRangeFromBuffer(0, 0, 11, 2);

      fireEvent.contextMenu(host, { clientX: 20, clientY: 20 });
      await act(async () => {
        fireEvent.click(screen.getByText("Select All").closest("button")!);
        await Promise.resolve();
      });
      expect(fireKey({ key: "c", metaKey: true })).toBe(true);
      await waitFor(() => expect(writeText).toHaveBeenCalledWith("line one\nline two\nfind me here"));
      writeText.mockClear();
      await new Promise((r) => setTimeout(r, 300));

      // A programmatic selection lying inside the Select All range (no pointer gesture, no find).
      term.selectRangeFromBuffer(0, 2, 6, 2);
      expect(fireKey({ key: "c", metaKey: true })).toBe(true);
      await waitFor(() => expect(writeText).toHaveBeenCalledWith("find me"));
    });

    it("a find match inside a dragged selection is copied as the match, not as the drag snapshot", async () => {
      const { container } = await mountPanel();
      const term = FakeTerminal.instances[0];
      await act(async () => {
        h.sockets[0]?.onopen?.();
      });
      const host = container.firstElementChild as HTMLElement;
      modelFindHighlight();
      term.setBufferLines(["line one", "line two", "find me here"]);

      term.selectRangeFromBuffer(0, 0, 11, 2);
      fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
      fireEvent.mouseMove(host, { clientX: 60, clientY: 40 });
      fireEvent.mouseUp(host, { clientX: 60, clientY: 40 });
      await waitFor(() => expect(writeText).toHaveBeenCalledWith("line one\nline two\nfind me here"));
      writeText.mockClear();
      await new Promise((r) => setTimeout(r, 300));

      // The match lies inside the dragged range, so only the highlight clearing the snapshot keeps it from winning.
      await findInBar("find me");
      expect(term.getSelection()).toBe("find me");

      expect(fireKey({ key: "c", metaKey: true })).toBe(true);
      await waitFor(() => expect(writeText).toHaveBeenCalledWith("find me"));
    });
  });
});

describe("terminal copy-on-selection", () => {
  it("copies the selection to the system clipboard on mouse-up (TUI parity)", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = "hello from the pty";

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    // The panel root div is the terminal host's fit parent and carries the onMouseUp
    // handler. TerminalProvider renders no DOM of its own, so it is the
    // container's first child.
    const host = container.firstElementChild as HTMLElement | null;
    expect(host).toBeTruthy();

    fireEvent.mouseDown(host!, { clientX: 10, clientY: 10 });
    fireEvent.mouseMove(host!, { clientX: 60, clientY: 12 });
    fireEvent.mouseUp(host!, { clientX: 60, clientY: 12 });

    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith("hello from the pty");
    });
  });

  it("does not touch the clipboard on a plain click with no selection", async () => {
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];
    term.selectionText = ""; // plain click: no selection

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const host = container.firstElementChild as HTMLElement;
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    fireEvent.mouseUp(host, { clientX: 10, clientY: 10 });

    // Give any stray async write a chance to run before asserting.
    await act(async () => {
      await Promise.resolve();
    });
    expect(writeText).not.toHaveBeenCalled();
  });

  it("copies via the debounced onSelectionChange fallback once the selection settles", async () => {
    vi.useFakeTimers();
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    // Simulate a drag producing a selection, released outside the container so
    // only the onSelectionChange path fires. The mousedown marks the
    // change as pointer-driven (trim-driven changes are ignored).
    const host = container.firstElementChild as HTMLElement;
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    act(() => {
      term.selectionText = "dragged text";
      term._selectionChange?.();
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(100);
    });
    // Still inside the debounce window: nothing copied yet.
    expect(writeText).not.toHaveBeenCalled();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(100);
    });
    expect(writeText).toHaveBeenCalledWith("dragged text");
  });

  it("does not copy stale text when the selection is cleared", async () => {
    vi.useFakeTimers();
    const { container } = await mountPanel();
    const term = FakeTerminal.instances[0];

    await act(async () => {
      h.sockets[0]?.onopen?.();
    });

    const host = container.firstElementChild as HTMLElement;
    fireEvent.mouseDown(host, { clientX: 10, clientY: 10 });
    act(() => {
      term.selectionText = "do not copy me";
      term._selectionChange?.();
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(writeText).toHaveBeenCalledWith("do not copy me");

    // Clear the selection (plain click / typing): the event fires again with an
    // empty selection; the settled callback must no-op.
    writeText.mockClear();
    act(() => {
      term.selectionText = "";
      term._selectionChange?.();
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(300);
    });
    expect(writeText).not.toHaveBeenCalled();
  });
});

describe("writeClipboardText fallback", () => {
  // The dedupe guard lives at module scope; the reset in the global
  // beforeEach covers the suites above. These tests call writeClipboardText
  // directly, so reset here too.
  beforeEach(async () => {
    await writeClipboardText("__reset__");
    await writeClipboardText("");
    writeText.mockClear();
  });
  it("preserves the field focused while an async write was pending", async () => {
    const original = document.createElement("input");
    const next = document.createElement("input");
    document.body.append(original, next);
    original.focus();
    let reject!: (error: Error) => void;
    writeText.mockImplementationOnce(() => new Promise<void>((_resolve, fail) => { reject = fail; }));
    Object.defineProperty(document, "execCommand", { configurable: true, value: vi.fn(() => true) });
    try {
      const pending = writeClipboardText("output");
      next.focus();
      reject(new Error("denied"));
      await pending;
      expect(document.activeElement).toBe(next);
    } finally {
      original.remove();
      next.remove();
      delete (document as unknown as Record<string, unknown>).execCommand;
    }
  });

  it("restores terminal input focus after a denied clipboard write", async () => {
    const terminalInput = document.createElement("textarea");
    document.body.appendChild(terminalInput);
    terminalInput.focus();
    writeText.mockRejectedValueOnce(new Error("denied"));
    Object.defineProperty(document, "execCommand", {
      configurable: true,
      value: vi.fn(() => {
        // Model the focus change caused by selecting the fallback textarea.
        const fallback = document.body.lastElementChild as HTMLTextAreaElement;
        fallback.focus();
        return true;
      }),
    });
    try {
      await writeClipboardText("selected output");
      expect(document.activeElement).toBe(terminalInput);
    } finally {
      terminalInput.remove();
      delete (document as unknown as Record<string, unknown>).execCommand;
    }
  });

  it("uses navigator.clipboard.writeText when available", async () => {
    await writeClipboardText("abc");
    expect(writeText).toHaveBeenCalledWith("abc");
  });

  it("falls back to execCommand when the async clipboard write rejects", async () => {
    // jsdom does not implement execCommand; install a document-level stub.
    const execCopy = vi.fn<(command: string) => boolean>(() => true);
    Object.defineProperty(document, "execCommand", {
      value: execCopy,
      configurable: true,
      writable: true,
    });
    try {
      writeText.mockRejectedValueOnce(new Error("denied"));

      await writeClipboardText("fallback text");

      expect(execCopy).toHaveBeenCalledWith("copy");
    } finally {
      delete (document as unknown as Record<string, unknown>).execCommand;
      writeText.mockClear();
    }
  });
});

// Claude Code (mouse-tracking), tmux and vim copy their own selections by
// emitting OSC 52; over ssh it is the only copy path. ghostty-web ignores it, so
// the panel's stream scanner picks it out of the pty bytes. The tests push the
// real escape sequence through the mocked WebSocket.
describe("terminal OSC 52 clipboard write", () => {
  type FrameSocket = { onmessage: ((e: { data: unknown }) => void) | null };

  /** Delivers `c;<payload>` to the panel as an OSC 52 sequence in a binary frame. */
  function osc52(payload: string, terminator = "\x07") {
    const frame = new TextEncoder().encode(`\x1b]52;${payload}${terminator}`).buffer;
    (h.sockets[0] as unknown as FrameSocket).onmessage?.({ data: frame });
  }

  async function openPanel() {
    const { container } = await mountPanel();
    await act(async () => {
      h.sockets[0].onopen?.();
    });
    return { host: container.firstElementChild as HTMLElement, handler: osc52 };
  }

  function b64(text: string) {
    return btoa(String.fromCharCode(...new TextEncoder().encode(text)));
  }

  afterEach(() => vi.restoreAllMocks());

  it("refuses a write with no user input in the terminal", async () => {
    const { handler } = await openPanel();
    handler(`c;${b64("hijack")}`);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("refuses an oversized payload even right after input", async () => {
    const { host, handler } = await openPanel();
    fireEvent.pointerDown(host);
    handler(`c;${"A".repeat(100_004)}`);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("writes the decoded payload after a drag-select release in this terminal", async () => {
    const { host, handler } = await openPanel();
    fireEvent.pointerDown(host);
    fireEvent.pointerUp(window);
    handler(`c;${b64("héllo from ssh")}`);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("héllo from ssh"));
  });

  it("measures the window from the release, not the press", async () => {
    const now = vi.spyOn(performance, "now");
    const { host, handler } = await openPanel();
    now.mockReturnValue(1_000);
    fireEvent.pointerDown(host);
    // A slow drag: released 8 s after the press, copy arrives 1 s later.
    now.mockReturnValue(9_000);
    fireEvent.pointerUp(window);
    now.mockReturnValue(10_000);
    handler(`c;${b64("slow drag")}`);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("slow drag"));
  });

  it("refuses a write once the input window has passed", async () => {
    const now = vi.spyOn(performance, "now");
    const { host, handler } = await openPanel();
    now.mockReturnValue(1_000);
    fireEvent.keyDown(host, { key: "c" });
    now.mockReturnValue(6_001);
    handler(`c;${b64("too late")}`);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("ignores a release whose press began outside the terminal", async () => {
    const { handler } = await openPanel();
    fireEvent.pointerDown(document.body);
    fireEvent.pointerUp(window);
    handler(`c;${b64("elsewhere")}`);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("ignores a release after a cancelled press in the terminal", async () => {
    const now = vi.spyOn(performance, "now");
    const { host, handler } = await openPanel();
    now.mockReturnValue(1_000);
    fireEvent.pointerDown(host);
    fireEvent.pointerCancel(window);
    // Past the input window, so only a release could reopen it.
    now.mockReturnValue(6_001);
    fireEvent.pointerDown(document.body);
    fireEvent.pointerUp(window);
    handler(`c;${b64("cancelled")}`);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("ignores a release after the window blurs mid-press in the terminal", async () => {
    const now = vi.spyOn(performance, "now");
    const { host, handler } = await openPanel();
    now.mockReturnValue(1_000);
    fireEvent.pointerDown(host);
    fireEvent.blur(window);
    now.mockReturnValue(6_001);
    fireEvent.pointerDown(document.body);
    fireEvent.pointerUp(window);
    handler(`c;${b64("blurred")}`);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("ignores clipboard read queries and replayed scrollback", async () => {
    const { container } = await mountPanel();
    const handler = osc52;
    fireEvent.pointerDown(container.firstElementChild as HTMLElement);
    // Before the socket opens the terminal is replaying history.
    handler(`c;${b64("old")}`);
    await act(async () => {
      h.sockets[0].onopen?.();
    });
    handler("c;?");
    handler("c;!!not-base64!!");
    expect(writeText).not.toHaveBeenCalled();
  });
});

// WKWebView refuses navigator.clipboard and execCommand("copy") outside a user
// gesture, which is where an OSC 52 copy arrives, so the desktop shell writes
// through its native clipboard instead (cmd/ocode-desktop/main.go).
describe("writeClipboardText in the desktop shell", () => {
  afterEach(() => {
    delete (window as unknown as { _wails?: unknown })._wails;
    writeText.mockClear();
  });

  it("writes through the native bridge only", async () => {
    const invoke = vi.fn();
    (window as unknown as { _wails: { invoke: typeof invoke } })._wails = { invoke };
    await writeClipboardText("native copy");
    expect(invoke).toHaveBeenCalledWith("ocode:clipboard-write:testnonce:native copy");
    expect(writeText).not.toHaveBeenCalled();
  });
});
