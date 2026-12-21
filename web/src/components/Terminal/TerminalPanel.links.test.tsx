import { render } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import TerminalPanel from "./TerminalPanel";

// Verify that TerminalPanel registers the URL link provider (http(s) URLs, e.g. Vite
// localhost) and the file-link provider (src/*.ts:line → ocode:open-file) exactly
// once per terminal and disposes both on unmount. This is the wiring that was
// missing before the original fix — the screenshot shows https://localhost:3510/
// in the terminal with no clickable underline.

const urlProviderSpy = vi.fn((..._args: unknown[]) => ({ dispose: vi.fn() }));
const fileProviderSpy = vi.fn((..._args: unknown[]) => ({ dispose: vi.fn() }));
const urlAtPointSpy = vi.fn((..._args: unknown[]): string | null => null);

const requestURLSpy = vi.fn();
vi.mock("../../lib/externalLinks", () => ({
  requestURLOpen: (...args: unknown[]) => requestURLSpy(...args),
}));

vi.mock("./terminalLinkProvider", () => ({
  registerFileLinkProvider: (...args: unknown[]) => fileProviderSpy(...args),
  registerUrlLinkProvider: (...args: unknown[]) => urlProviderSpy(...args),
  urlAtPoint: (...args: unknown[]) => urlAtPointSpy(...args),
}));

vi.mock("ghostty-web", async () =>
  (await import("./ghosttyWebMock")).ghosttyWebModule(),
);
vi.mock("./ghosttyInternals", async () =>
  (await import("./ghosttyWebMock")).ghosttyInternalsMock(),
);
vi.mock("./terminalMouse", async () =>
  (await import("./ghosttyWebMock")).terminalMouseMock(),
);
vi.mock("../../api/client", () => ({
  // TerminalPanel mounts the voice recorder; its lifecycle reads these.
  api: {
    prewarmSpeech: () => Promise.resolve(true),
    cancelPrewarmSpeech: () => Promise.resolve(true),
  },
  apiPath: (p: string) => p,
  apiWsPath: (p: string) => `ws://localhost${p}`,
  authToken: () => null,
  authHeaders: () => ({}),
  isRemoteSession: () => false,
}));
vi.mock("./terminalPersistence", () => ({
  loadTerminalBuffer: () => null,
  saveTerminalBuffer: vi.fn(),
}));
vi.mock("../../lib/debug/terminalRegistry", () => ({
  registerTerminal: vi.fn(),
  unregisterTerminal: vi.fn(),
}));
vi.mock("../../stores/terminalStore", () => ({
  useTerminalState: () => ({
    markAlerted: vi.fn(),
    openTerminal: vi.fn(),
    closeTerminal: vi.fn(),
  }),
}));
vi.mock("./terminalFocus", () => ({
  registerTerminalFocus: vi.fn(),
  unregisterTerminalFocus: vi.fn(),
  focusTerminalInput: vi.fn(),
}));
vi.mock("./terminalAlertSound", () => ({ playAlertSound: vi.fn() }));

// Stub WebSocket globally so TerminalPanel doesn't throw on `new WebSocket(...)`
class StubWS {
  static OPEN = 1;
  readyState = 1;
  binaryType = "";
  onopen: (() => void) | null = null;
  onmessage: ((e: unknown) => void) | null = null;
  onclose: ((e: unknown) => void) | null = null;
  onerror: ((e: unknown) => void) | null = null;
  send = vi.fn();
  close = vi.fn();
  addEventListener = vi.fn();
  removeEventListener = vi.fn();
}
(globalThis as unknown as { WebSocket: unknown }).WebSocket =
  StubWS as unknown as typeof WebSocket;

describe("TerminalPanel link wiring", () => {
  beforeEach(() => {
    urlProviderSpy.mockClear();
    fileProviderSpy.mockClear();
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(new Response("", { status: 404 }))),
    );
    // jsdom lacks ResizeObserver
    (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver =
      class {
        observe = vi.fn();
        disconnect = vi.fn();
        unobserve = vi.fn();
      };
  });

  it("registers the URL and file link providers exactly once per terminal", async () => {
    const { unmount } = render(
      <TerminalPanel
        id="t1"
        active
        projectPath="/proj"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );
    // The mount is async (it awaits the libghostty wasm load), so let it settle.
    await new Promise((r) => setTimeout(r, 0));
    expect(urlProviderSpy).toHaveBeenCalledTimes(1);
    expect(fileProviderSpy).toHaveBeenCalledTimes(1);
    expect(fileProviderSpy).toHaveBeenCalledWith(
      expect.any(Object),
      "/proj",
      expect.any(Function),
    );
    const fileDispose = fileProviderSpy.mock.results[0].value
      .dispose as ReturnType<typeof vi.fn>;
    const urlDispose = urlProviderSpy.mock.results[0].value
      .dispose as ReturnType<typeof vi.fn>;
    unmount();
    expect(fileDispose).toHaveBeenCalledTimes(1);
    expect(urlDispose).toHaveBeenCalledTimes(1);
  });

  it("asks the chooser only for http(s) URLs", async () => {
    requestURLSpy.mockClear();
    const { unmount } = render(
      <TerminalPanel
        id="t3"
        active
        projectPath="/proj"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );
    await new Promise((r) => setTimeout(r, 0));
    const open = urlProviderSpy.mock.calls[0][1] as (uri: string) => void;
    const url =
      "https://claude.com/cai/oauth/authorize?code=true&client_id=9d1c250a&redirect_uri=https%3A%2F%2Fplatform.claude.com%2Foauth%2Fcode%2Fcallback&scope=org%3Acreate_api_key+user%3Aprofile&state=Lbv_ZqZchTvEz5Zyxdt";
    open(url);
    expect(requestURLSpy).toHaveBeenCalledWith(url, {
      projectPath: "/proj",
      host: undefined,
    });
    requestURLSpy.mockClear();
    open("ftp://example.com");
    expect(requestURLSpy).not.toHaveBeenCalled();
    unmount();
  });

  it("passes the drag guard to the URL provider", async () => {
    const { unmount } = render(
      <TerminalPanel
        id="t4"
        active
        projectPath="/proj"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );
    await new Promise((r) => setTimeout(r, 0));
    expect(typeof urlProviderSpy.mock.calls[0][2]).toBe("function");
    unmount();
  });

  it("passes current projectPath to file provider", async () => {
    const { unmount } = render(
      <TerminalPanel
        id="t2"
        active
        projectPath="/my/project"
        scrollbackLines={100}
        fontFamily="mono"
        fontSize={12}
      />,
    );
    await new Promise((r) => setTimeout(r, 0));
    expect(fileProviderSpy).toHaveBeenCalledWith(
      expect.any(Object),
      "/my/project",
      expect.any(Function),
    );
    unmount();
  });
});

it("passes drag-guard callback to file provider", async () => {
  const { unmount } = render(
    <TerminalPanel
      id="t5"
      active
      projectPath="/proj"
      scrollbackLines={100}
      fontFamily="mono"
      fontSize={12}
    />,
  );
  await new Promise((r) => setTimeout(r, 0));
  const lastCall =
    fileProviderSpy.mock.calls[fileProviderSpy.mock.calls.length - 1];
  expect(typeof lastCall[2]).toBe("function");
  unmount();
});

// A touch tap on a URL opens the same chooser as ctrl/cmd-click: there is no
// modifier on a phone, and the fork's canvas touchend only focuses. The tap
// gate is the touch event itself (single finger, short, barely moved) — a
// scroll drag or a long press over a URL must not open it, and the drag
// scroll path (wheelGuard suite) still owns moved touches.
it("opens the chooser on a short, still tap over a URL", async () => {
  requestURLSpy.mockClear();
  urlAtPointSpy.mockClear();
  urlAtPointSpy.mockReturnValue("https://example.com/tapped");
  const { container, unmount } = render(
    <TerminalPanel
      id="t6"
      active
      projectPath="/proj"
      scrollbackLines={100}
      fontFamily="mono"
      fontSize={12}
    />,
  );
  await new Promise((r) => setTimeout(r, 0));
  const surface = container.querySelector(".terminal-host") as HTMLElement;
  expect(surface).not.toBeNull();
  const touch = (clientX: number, clientY: number) => ({
    clientX,
    clientY,
    identifier: 1,
  });
  const fire = (
    type: string,
    touches: unknown[],
    changedTouches: unknown[],
  ) => {
    const event = new Event(type, { bubbles: true, cancelable: true });
    Object.defineProperties(event, {
      touches: { value: touches },
      changedTouches: { value: changedTouches },
    });
    surface.dispatchEvent(event);
    return event;
  };
  fire("touchstart", [touch(120, 40)], []);
  const end = fire("touchend", [], [touch(121, 41)]);
  expect(urlAtPointSpy).toHaveBeenCalledWith(expect.anything(), 121, 41);
  expect(requestURLSpy).toHaveBeenCalledWith("https://example.com/tapped", {
    projectPath: "/proj",
    host: undefined,
  });
  expect(end.defaultPrevented).toBe(true);
  unmount();
});

it("does not open on a drag, a long press, or a tap off a URL", async () => {
  requestURLSpy.mockClear();
  urlAtPointSpy.mockClear();
  urlAtPointSpy.mockReturnValue("https://example.com/tapped");
  const { container, unmount } = render(
    <TerminalPanel
      id="t7"
      active
      projectPath="/proj"
      scrollbackLines={100}
      fontFamily="mono"
      fontSize={12}
    />,
  );
  await new Promise((r) => setTimeout(r, 0));
  const surface = container.querySelector(".terminal-host") as HTMLElement;
  const touch = (clientX: number, clientY: number) => ({
    clientX,
    clientY,
    identifier: 1,
  });
  const fire = (
    type: string,
    touches: unknown[],
    changedTouches: unknown[],
  ) => {
    const event = new Event(type, { bubbles: true, cancelable: true });
    Object.defineProperties(event, {
      touches: { value: touches },
      changedTouches: { value: changedTouches },
    });
    surface.dispatchEvent(event);
    return event;
  };
  // Drag: lifted 40px from where it started (scroll, not a tap).
  fire("touchstart", [touch(120, 40)], []);
  fire("touchend", [], [touch(120, 80)]);
  expect(requestURLSpy).not.toHaveBeenCalled();
  // Long press: lifted after the tap budget (selection, not a tap).
  const now = vi.spyOn(performance, "now");
  let t = 1000;
  now.mockImplementation(() => t);
  fire("touchstart", [touch(120, 40)], []);
  t = 1601;
  fire("touchend", [], [touch(120, 40)]);
  expect(requestURLSpy).not.toHaveBeenCalled();
  now.mockRestore();
  // Tap off any URL: hit-test misses, nothing opens, focus tap untouched.
  urlAtPointSpy.mockReturnValue(null);
  fire("touchstart", [touch(120, 40)], []);
  const miss = fire("touchend", [], [touch(120, 40)]);
  expect(requestURLSpy).not.toHaveBeenCalled();
  expect(miss.defaultPrevented).toBe(false);
  unmount();
});

it("does not open on a plain mouse click", async () => {
  requestURLSpy.mockClear();
  urlAtPointSpy.mockReturnValue("https://example.com/tapped");
  const { container, unmount } = render(
    <TerminalPanel
      id="t8"
      active
      projectPath="/proj"
      scrollbackLines={100}
      fontFamily="mono"
      fontSize={12}
    />,
  );
  await new Promise((r) => setTimeout(r, 0));
  const surface = container.querySelector(".terminal-host") as HTMLElement;
  surface.dispatchEvent(
    new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      clientX: 121,
      clientY: 41,
      button: 0,
    }),
  );
  expect(requestURLSpy).not.toHaveBeenCalled();
  unmount();
});
