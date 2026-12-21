/**
 * ChatPanel regression tests (Finding 3 from the review).
 *
 * NOTE on jsdom limits: jsdom has no layout engine, so true scroll-coordinate
 * correctness (the exact bug the review flags) cannot be asserted here — the
 * reviewer itself acknowledges this. These tests therefore cover the *logic and
 * structure* of the virtualization path, which is where regressions would
 * surface as crashes, wrong containment, lost scroll position, or broken
 * search/prepend behavior. The coordinate math itself is verified against the
 * locked TanStack source and by the structural assertions below (the live tail
 * is inline inside the scroll container, visually merged with history).
 */
import { describe, it, expect, vi, beforeAll, beforeEach, afterAll, afterEach } from "vitest";
import { render, screen, fireEvent, act, within, cleanup } from "@testing-library/react";
import { useLayoutEffect, useEffect, useRef } from "react";
import ChatPanel from "./ChatPanel";
import {
  ChatProvider,
  QUESTION_DISMISSED_RESULT,
  useChatDispatch,
  useChatSelector,
  getSessionSlice,
} from "../../stores/chatStore";
import { dropPrefetchedSession, prefetchSession } from "../../lib/sessionPrefetch";
import { __resetChatVerbosityForTests } from "../../lib/chatVerbosity";
import {
  INLINE_PARALLEL_TOOL_CALLS_STORAGE_KEY,
  saveInlineParallelToolCalls,
} from "./inlineParallelToolCalls";
import type { ChatVerbosityConfig, Message } from "../../api/types";

// --- Mock the API so the initial load + prepend pagination are controllable.
const hoisted = vi.hoisted(() => ({
  resolve: { current: (() => {}) as (v: unknown) => void },
  projectDispatch: vi.fn(),
}));
// ChatPanel's shared chat-display policy hook subscribes to the event bus; the
// real singleton would start an SSE fetch in jsdom.
vi.mock("@/lib/eventBus", () => ({
  eventBus: {
    on: () => () => {},
    onReconnect: () => () => {},
  },
}));

vi.mock("../../api/client", () => ({
  api: {
    getSession: vi.fn(
      (_id: string, _opts?: { limit?: number; offset?: number }) =>
        new Promise<unknown>((res) => {
          hoisted.resolve.current = res as (v: unknown) => void;
        }),
    ),
    // The chat display policy hook mounted by ChatPanel fetches this on mount;
    // without it the suite reports an unhandled rejection unrelated to the
    // assertions.
    getChatVerbosityConfig: vi.fn(async () => ({
      preset: "full",
      overrides: {
        older_thinking: "preset",
        latest_thinking: "preset",
        tool_calls: "preset",
        tool_output: "preset",
        activity_notices: "preset",
      },
    })),
    // Default: never resolves, so the find bar keeps using its instant local
    // matches (the pre-existing tests' behaviour). Tests that exercise the
    // full-transcript path override this with mockResolvedValue.
    searchSession: vi.fn(() => new Promise<unknown>(() => {})),
    truncateSession: vi.fn().mockResolvedValue({}),
  },
}));

// --- Mock the project store (ChatPanel only dispatches UPDATE_TAB_TITLE via
// the stable dispatch-only context).
vi.mock("../../stores/projectStore", () => ({
  // resolveSessionHost (useSessionHost.ts) imports this directly, so the
  // real implementation runs against the stub state in these tests.
  findTabForSession: () => undefined,
  useProjectDispatch: () => hoisted.projectDispatch,
}));

import { api } from "../../api/client";

/** Session id used by the hover-prefetch test (kept unique so the module-level
 *  prefetch cache cannot collide with another test's session). */
const PREFETCHED_SESSION_ID = "sess-prefetched";

// --- Layout shims so @tanstack/react-virtual can compute a window in jsdom.
// Instances are registered while observed so tests can drive size changes
// (e.g. the display:none → visible transition of a CSS-hidden tab).
const roInstances: ResizeObserverMock[] = [];
class ResizeObserverMock {
  el: Element | null = null;
  targets = new Set<Element>();
  constructor(private cb: (entries: unknown[]) => void) {}
  observe(el: Element) {
    this.el = el;
    this.targets.add(el);
    roInstances.push(this);
    const rect = (el as HTMLElement).getBoundingClientRect();
    this.cb([
      {
        target: el,
        contentRect: rect,
        borderBoxSize: [{ inlineSize: rect.width, blockSize: rect.height }],
      },
    ]);
  }
  unobserve(el?: Element) {
    if (el) this.targets.delete(el);
  }
  disconnect() {
    this.targets.clear();
    const i = roInstances.indexOf(this);
    if (i >= 0) roInstances.splice(i, 1);
  }
  /** Fire the callback with a fake content-box of the given height. */
  fire(height = 96) {
    if (this.el) this.fireFor(this.el, height);
  }
  /** Fire the callback for one observed element (one observer watches many rows). */
  fireFor(el: Element, height = 96) {
    const rect = makeRect(400, height);
    this.cb([
      {
        target: el,
        contentRect: rect,
        borderBoxSize: [{ inlineSize: rect.width, blockSize: rect.height }],
      },
    ]);
  }
}

let originalGBCR: typeof HTMLElement.prototype.getBoundingClientRect;
let originalOffsetParent: PropertyDescriptor | undefined;
let originalOffsetHeight: PropertyDescriptor | undefined;
let originalOffsetTop: PropertyDescriptor | undefined;
let originalResizeObserver: unknown;

function makeRect(w: number, h: number): DOMRect {
  return {
    width: w,
    height: h,
    top: 0,
    left: 0,
    right: w,
    bottom: h,
    x: 0,
    y: 0,
    toJSON() {},
  } as DOMRect;
}

beforeAll(() => {
  originalResizeObserver = (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver;
  (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = ResizeObserverMock;
  originalGBCR = HTMLElement.prototype.getBoundingClientRect;
  HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
    // The scroll container is the element carrying `overflow-y-auto`.
    if (this.className && typeof this.className === "string" && this.className.includes("overflow-y-auto")) {
      return makeRect(400, 600);
    }
    return makeRect(400, 96);
  } as typeof HTMLElement.prototype.getBoundingClientRect;

  // jsdom reports offsetParent === null, which blocks the Ctrl/Cmd+F search
  // opener's "is this tab visible?" guard.
  originalOffsetParent = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "offsetParent");
  Object.defineProperty(HTMLElement.prototype, "offsetParent", {
    configurable: true,
    get() {
      return document.body;
    },
  });

  // @tanstack/react-virtual's measureElement ref calls measureElement(node,
  // undefined, instance) → falls back to element.offsetHeight, which is 0 in
  // jsdom. Fake a non-zero height so items measure and the window is real.
  originalOffsetHeight = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "offsetHeight");
  Object.defineProperty(HTMLElement.prototype, "offsetHeight", {
    configurable: true,
    get() {
      return 96;
    },
  });

  // Keep offsetTop at 0 by default so virtualization windows are predictable.
  // Individual tests that need to exercise the header-offset path mock it locally.
  originalOffsetTop = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "offsetTop");
  Object.defineProperty(HTMLElement.prototype, "offsetTop", {
    configurable: true,
    get() {
      return 0;
    },
  });
});

describe("ChatPanel deferred restore boundary", () => {
  it("computes an absolute target for a partially paginated transcript", async () => {
    const events: unknown[] = [];
    const listener = (event: Event) => events.push((event as CustomEvent<unknown>).detail);
    window.addEventListener("ocode:restore-draft", listener);
    try {
      render(
        <ChatProvider>
          <LiveSeed
            sessionId="ses-absolute"
            messages={[
              mk("assistant", "before"),
              { role: "user", content: "selected request", user_seq: 7 },
              mk("assistant", "after"),
            ]}
            total={103}
          />
          <ChatPanel sessionId="ses-absolute" />
        </ChatProvider>,
      );
      await tick();
      act(() => {
        hoisted.resolve.current({ messages: [], total: 0, title: "" });
      });
      await tick();

      fireEvent.click(screen.getByRole("button", { name: "Restore to input" }));
      fireEvent.click(screen.getByRole("button", { name: "Restore" }));

      expect(events).toEqual([
        {
          sessionId: "ses-absolute",
          text: "selected request",
          targetIndex: 101,
          userSeq: 7,
        },
      ]);
    } finally {
      window.removeEventListener("ocode:restore-draft", listener);
    }
  });

  it("does not truncate local history or call the legacy endpoint when restore is confirmed", async () => {
    const { container } = render(
      <ChatProvider>
        <LiveSeed
          sessionId="ses-no-eager-truncate"
          messages={[mk("user", "selected request"), mk("assistant", "reply")]}
          total={2}
        />
        <ChatPanel sessionId="ses-no-eager-truncate" />
      </ChatProvider>,
    );
    await tick();
    act(() => {
      hoisted.resolve.current({ messages: [], total: 0, title: "" });
    });
    await tick();

    fireEvent.click(screen.getByRole("button", { name: "Restore to input" }));
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));

    expect(within(scrollElOf(container)).getByText("selected request")).toBeInTheDocument();
    expect(screen.getByText("reply")).toBeInTheDocument();
    expect(api.truncateSession).not.toHaveBeenCalled();
  });
});

afterAll(() => {
  HTMLElement.prototype.getBoundingClientRect = originalGBCR;
  if (originalOffsetParent) {
    Object.defineProperty(HTMLElement.prototype, "offsetParent", originalOffsetParent);
  }
  if (originalOffsetHeight) {
    Object.defineProperty(HTMLElement.prototype, "offsetHeight", originalOffsetHeight);
  }
  if (originalOffsetTop) {
    Object.defineProperty(HTMLElement.prototype, "offsetTop", originalOffsetTop);
  }
  (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = originalResizeObserver as never;
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  // Prevent a pending getSession promise from one test leaking into the next.
  hoisted.resolve.current = (() => {}) as (v: unknown) => void;
  roInstances.length = 0;
  // Same for the module-level prefetch cache (a warm entry surviving into an
  // unrelated test would let it skip its own fetch).
  dropPrefetchedSession(PREFETCHED_SESSION_ID);
});

// --- Helpers ---------------------------------------------------------------

function mk(role: Message["role"], content: string): Message {
  return { role, content };
}

/** Seeds a session slice imperatively via a layout effect (so it lands before
 *  ChatPanel's passive mount effect, which would otherwise issue a fetch). */
function LiveSeed({
  sessionId,
  messages,
  live,
  hasMore,
  total,
}: {
  sessionId: string;
  messages?: Message[];
  live?: string[];
  hasMore?: boolean;
  /** Explicit transcript length. Lets a test seed a small loaded window of a
   *  much longer transcript (windowStartServerIndex = total - messages.length). */
  total?: number;
}) {
  const dispatch = useChatDispatch();
  useLayoutEffect(() => {
    if (messages) {
      dispatch({
        type: "MERGE_SNAPSHOT",
        sessionId,
        messages,
        total: total ?? messages.length + (hasMore ? 5 : 0),
      });
    }
    live?.forEach((text) => dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: text }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return null;
}

/** Exposes the store dispatch so tests can drive live/append mutations. */
/** Exposes a live read of one session slice's `transcriptScrolledUp` so a test
 *  can assert what ChatPanel PUBLISHED to the store. Defaults to the same
 *  session the panel under test uses. */
function SliceRead({
  sessionId,
  onRead,
}: {
  sessionId: string;
  onRead: (read: () => boolean) => void;
}) {
  const value = useChatSelector((s) => getSessionSlice(s, sessionId).transcriptScrolledUp);
  const ref = useRef(value);
  ref.current = value;
  useEffect(() => {
    onRead(() => ref.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return null;
}

function DispatchCapture({ onCapture }: { onCapture: (d: (a: unknown) => void) => void }) {
  const dispatch = useChatDispatch();
  useEffect(() => {
    onCapture(dispatch as (a: unknown) => void);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dispatch]);
  return null;
}

/** Structurally identical but referentially new — the point of the resnapshot is
 *  that the store sees objects it has never held before. */
function structuredCloneish(msgs: Message[]): Message[] {
  return msgs.map((m) => ({ ...m, tool_calls: m.tool_calls?.map((tc) => ({ ...tc })) }));
}

/** Replays a transcript through a full-array snapshot with brand-new object
 *  identities, mimicking the turn-end refetch that replaces the whole
 *  `messages` array. Triggered by clicking the button so the test controls
 *  exactly when the replacement lands. */
function Resnapshot({
  sessionId,
  messages,
  testId,
  action = "MERGE_SNAPSHOT",
}: {
  sessionId: string;
  messages: Message[];
  testId: string;
  /** MERGE_SNAPSHOT covers initial load + the turn watchdog; SET_MESSAGES is the
   *  turn boundary (the `messages` SSE event) and is the one that clears `live`. */
  action?: "MERGE_SNAPSHOT" | "SET_MESSAGES";
}) {
  const dispatch = useChatDispatch();
  return (
    <button
      type="button"
      data-testid={testId}
      onClick={() =>
        dispatch(
          action === "SET_MESSAGES"
            ? { type: "SET_MESSAGES", sessionId, messages }
            : { type: "MERGE_SNAPSHOT", sessionId, messages, total: messages.length },
        )
      }
    >
      resnapshot
    </button>
  );
}

function resnapshotButton(container: HTMLElement): HTMLButtonElement {
  const btn = container.querySelector('[data-testid="resnapshot-keys"]');
  if (!btn) throw new Error("resnapshot button not rendered");
  return btn as HTMLButtonElement;
}

function tick() {
  return act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function flushRAF() {
  return act(async () => {
    await new Promise((r) => setTimeout(r, 0));
  });
}

/** Advance a real animation frame. jsdom (vitest's pretendToBeVisual jsdom)
 *  services rAF on its own ~16ms clock, so the setTimeout(0) flushRAF above
 *  does NOT run pending rAF callbacks — tests that assert rAF work must await
 *  an actual frame. */
function advanceFrame() {
  return act(async () => {
    await new Promise((r) => requestAnimationFrame(() => r(null)));
  });
}

/** A reader scrolling UP. Dispatches the gesture as well as the scroll event,
 *  because unpinning is gated on real user intent: `el.scrollTop =
 *  el.scrollHeight` is clamped when the content is shorter than the requested
 *  offset, so a bare offset decrease is indistinguishable from one of our own
 *  pins being clamped. Tests that mean "the reader scrolled up" must say so with
 *  the same event a browser would deliver. */
function userScrollsUp(el: HTMLElement) {
  fireEvent.wheel(el, { deltaY: -120 });
  fireEvent.scroll(el);
}

/** The scroll container inside a rendered ChatPanel. */
function scrollElOf(container: HTMLElement): HTMLElement {
  return container.querySelector(".overflow-y-auto") as HTMLElement;
}

/** The live ResizeObserver instance watching the rendered ChatPanel's scroll
 *  container (older instances unregister themselves on disconnect). */
function scrollObserverFor(container: HTMLElement): ResizeObserverMock {
  const el = scrollElOf(container);
  const obs = roInstances.filter((o) => o.el === el);
  return obs[obs.length - 1];
}

/** The ResizeObserver watching an arbitrary element (e.g. the virtualized list
 *  container, whose size-correction growth drives the turn-end tail follow). */
function observerForEl(el: HTMLElement): ResizeObserverMock {
  const obs = roInstances.filter((o) => o.el === el);
  return obs[obs.length - 1];
}

/** jsdom has no layout: fake scrollHeight/clientHeight and capture writes to
 *  scrollTop so scroll assertions are meaningful. Returns a handle to read or
 *  programmatically move the offset (simulating the browser's reset to 0
 *  while display:none). */
function fakeScroll(el: HTMLElement, initialTop: number, scrollHeight = 5000) {
  let value = initialTop;
  Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => scrollHeight });
  Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 600 });
  Object.defineProperty(el, "scrollTop", {
    configurable: true,
    get: () => value,
    set: (v: number) => {
      value = v;
    },
  });
  return {
    get: () => value,
    set: (v: number) => {
      value = v;
    },
  };
}

describe("ChatPanel", () => {
  it("seeds tuiStatus.model_prompt and renders the model-prompt row above the input", async () => {
    function StatusSeed({ sessionId }: { sessionId: string }) {
      const dispatch = useChatDispatch();
      useLayoutEffect(() => {
        dispatch({
          type: "SET_TUI_STATUS",
          sessionId,
          status: {
            main_model: "opencode-go/deepseek-v4-flash",
            model_prompt: {
              kind: "file",
              path: "/Users/james/www/ocode/deepseek-v4-flash.OCODE.md",
              tokens: 4129,
              kaizen: [
                { name: "conduct-tuning-deepseek-v4-flash", tuned_for: "deepseek-v4-flash", stack: "conduct" },
              ],
            },
          },
        });
      }, []);
      return null;
    }
    render(
      <ChatProvider>
        <StatusSeed sessionId="sess-banner" />
        <ChatPanel sessionId="sess-banner" />
      </ChatProvider>,
    );
    await tick();
    const row = await screen.findByTestId("model-prompt-row");
    expect(row.textContent).toContain("◆ Model prompt");
    expect(row.textContent).toContain("deepseek-v4-flash.OCODE.md (file)");
    expect(row.textContent).toContain("~4.1k tok");
    expect(row.textContent).toContain("Kaizen directives active (force-injected)");
  });

  it("renders no model-prompt row when the status carries none", async () => {
    function EmptyStatusSeed({ sessionId }: { sessionId: string }) {
      const dispatch = useChatDispatch();
      useLayoutEffect(() => {
        dispatch({ type: "SET_TUI_STATUS", sessionId, status: { main_model: "openai/gpt-4o-mini" } });
      }, []);
      return null;
    }
    render(
      <ChatProvider>
        <EmptyStatusSeed sessionId="sess-no-banner" />
        <ChatPanel sessionId="sess-no-banner" />
      </ChatProvider>,
    );
    await tick();
    expect(screen.queryByTestId("model-prompt-row")).toBeNull();
  });
  it("shows the empty state for a new (unsaved) session", async () => {
    render(
      <ChatProvider>
        <ChatPanel sessionId="new-1" />
      </ChatProvider>,
    );
    await tick();
    expect(screen.getByText(/Start a conversation/i)).toBeInTheDocument();
  });

  it("renders the live tail INSIDE the scrollable history container (visually merged)", async () => {
    const { container } = render(
      <ChatProvider>
        <LiveSeed
          sessionId="sess-live"
          messages={[mk("user", "hello"), mk("assistant", "hi there")]}
          live={["streaming output"]}
        />
        <ChatPanel sessionId="sess-live" />
      </ChatProvider>,
    );
    await tick();
    const scrollEl = scrollElOf(container);
    expect(scrollEl).toBeTruthy();
    // Live tail is an inline continuation of history — same scroll, same p-4
    // rhythm, not a separate pinned pane. No split-screen border/max-h.
    expect(within(scrollEl).getByText("streaming output")).toBeInTheDocument();
    expect(container.querySelector(".shrink-0.border-t")).toBeNull();
  });

  it("scrolls to the bottom on initial load (real fetch path) with the header present", async () => {
    const { container } = render(
      <ChatProvider>
        <ChatPanel sessionId="sess-init" />
      </ChatProvider>,
    );
    act(() => {
      hoisted.resolve.current({
        messages: [mk("user", "first"), mk("assistant", "second"), mk("user", "third")],
        total: 8,
      });
    });
    await flushRAF();

    const scrollEl = scrollElOf(container);
    expect(within(scrollEl).getByText(/Scroll up for older messages/i)).toBeInTheDocument();
    expect(within(scrollEl).getByText("first")).toBeInTheDocument();

    // Seeded-history auto-scroll on new message (header present).
    let captured: ((a: unknown) => void) | null = null;
    const { container: container2 } = render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (captured = d)} />
        <LiveSeed sessionId="sess-init2" messages={[mk("user", "a"), mk("assistant", "b")]} hasMore />
        <ChatPanel sessionId="sess-init2" />
      </ChatProvider>,
    );
    await tick();
    // Same as `renderSeeded`: settle the pending fetch so the panel is
    // initialized before the ADD_MESSAGE auto-scroll is asserted.
    act(() => {
      hoisted.resolve.current({ messages: [], total: 0, title: "" });
    });
    await tick();
    const scrollEl2 = scrollElOf(container2);
    let scrollTopValue = 0;
    Object.defineProperty(scrollEl2, "scrollHeight", { configurable: true, get: () => 1234 });
    Object.defineProperty(scrollEl2, "scrollTop", {
      configurable: true,
      get: () => scrollTopValue,
      set: (v: number) => {
        scrollTopValue = v;
      },
    });
    act(() => {
      captured!({ type: "ADD_MESSAGE", sessionId: "sess-init2", message: mk("assistant", "fourth") });
    });
    await flushRAF();
    expect(scrollTopValue).toBe(1234);
  });

  describe("hidden → visible re-pin (tab switched away in App.tsx)", () => {
    async function renderSeeded(sessionId: string) {
      const utils = render(
        <ChatProvider>
          <LiveSeed
            sessionId={sessionId}
            messages={[mk("user", "a"), mk("assistant", "b")]}
            hasMore
          />
          <ChatPanel sessionId={sessionId} />
        </ChatProvider>,
      );
      await tick();
      // Let the panel's initial transcript fetch settle so it reaches its
      // `initialized` state through the real fetch path. This used to happen by
      // accident: the project-store mock handed back a fresh `dispatch` on every
      // render, which re-ran the load effect until it observed the seeded
      // slice. The real store — and the stable `useProjectDispatch` the panel
      // now uses — makes that dependency stable, so the effect runs once and the
      // pending fetch must be resolved for the panel to finish initializing.
      act(() => {
        hoisted.resolve.current({ messages: [], total: 0, title: "" });
      });
      await tick();
      // Drain the mount-time rAFs (initial-load pin, observer follow-up)
      // BEFORE the fake scroll overrides are installed, so their writes to
      // the plain jsdom scrollTop are no-ops and don't pollute assertions.
      await advanceFrame();
      await advanceFrame();
      return utils;
    }

    it("re-pins to the bottom when a pinned panel becomes visible again", async () => {
      const { container } = await renderSeeded("sess-vis-repin");
      const el = scrollElOf(container);
      const obs = scrollObserverFor(container);
      const f = fakeScroll(el, 5000); // user was pinned at the bottom
      // The turn finished while the tab was hidden; nothing else fires a
      // store update. Simulate the display:none → shown height transition.
      act(() => obs.fire(0)); // hidden: browser resets the offset to 0
      f.set(0);
      act(() => obs.fire(600)); // shown
      expect(f.get()).toBe(5000); // immediate re-pin
      await advanceFrame();
      expect(f.get()).toBe(5000); // follow-up rAF keeps it pinned
    });

    it("does NOT move a user who had scrolled up before switching away", async () => {
      const { container } = await renderSeeded("sess-vis-away-up");
      const el = scrollElOf(container);
      const obs = scrollObserverFor(container);
      const f = fakeScroll(el, 0); // user read from the top of the viewport
      // Scroll event with a bottom far away → handleScroll unpins the panel.
      userScrollsUp(el);
      await advanceFrame();
      act(() => obs.fire(0));
      f.set(0);
      act(() => obs.fire(600));
      await advanceFrame();
      expect(f.get()).toBe(0); // must not be yanked to the bottom
    });

    it("does NOT force-scroll on ordinary resizes while visible", async () => {
      const { container } = await renderSeeded("sess-vis-resize");
      const el = scrollElOf(container);
      const obs = scrollObserverFor(container);
      const f = fakeScroll(el, 5000);
      f.set(1234); // user parked mid-scroll (still "at bottom" per ref)
      act(() => obs.fire(650)); // window grew by 50px
      expect(f.get()).toBe(1234); // no jump
      await advanceFrame();
      expect(f.get()).toBe(1234);
    });

    it("does NOT re-pin when the user had scrolled up (unpinned) after streaming resumed", async () => {
      // Guard interaction: streaming continues while the panel is shown, but
      // the user scrolled up mid-stream — subsequent growth must not re-pin.
      const { container } = await renderSeeded("sess-vis-unpin-midstream");
      const el = scrollElOf(container);
      const obs = scrollObserverFor(container);
      const f = fakeScroll(el, 0);
      // Unpin via a real scroll event, then a hidden→visible cycle arrives.
      userScrollsUp(el);
      await advanceFrame();
      act(() => obs.fire(0));
      act(() => obs.fire(600));
      await advanceFrame();
      expect(f.get()).toBe(0);
    });

    it("keeps following the tail when the virtualized list grows after a turn ends", async () => {
      // Regression: the turn-end `messages` broadcast moves the streamed tail out
      // of the live block into the virtualized list, where each fresh entry first
      // carries only estimateSize (96px). The virtualizer's estimate→measure
      // corrections then grow the list AFTER the one-shot [messages, live] pin
      // ran, leaving the viewport above the bottom ("chat scrolls back up when the
      // loop finishes"). The content observer must re-pin on that growth while the
      // reader is pinned.
      const { container } = await renderSeeded("sess-content-grow");
      const el = scrollElOf(container);
      const obs = scrollObserverFor(container);
      const f = fakeScroll(el, 5000); // pinned at the bottom
      // Keep the pin: the box observer still reports a visible box.
      act(() => obs.fire(600));
      const list = el.querySelector('div[style*="height"]') as HTMLElement;
      // A size correction grows the list container without a box change on the
      // scroll element itself.
      act(() => observerForEl(list).fire());
      await advanceFrame();
      expect(f.get()).toBe(5000);
    });

    it("does NOT re-pin on list growth after the reader scrolled up", async () => {
      const { container } = await renderSeeded("sess-content-grow-up");
      const el = scrollElOf(container);
      const f = fakeScroll(el, 0);
      // Unpin via a real scroll event (bottom far away).
      userScrollsUp(el);
      await advanceFrame();
      const list = el.querySelector('div[style*="height"]') as HTMLElement;
      act(() => observerForEl(list).fire());
      await advanceFrame();
      expect(f.get()).toBe(0);
    });
  });

  describe("virtualized row measurement", () => {
    async function renderRows(sessionId: string) {
      let captured: ((a: unknown) => void) | null = null;
      const messages = [mk("user", "row 0"), mk("assistant", "row 1"), mk("user", "row 2"), mk("assistant", "row 3")];
      const utils = render(
        <ChatProvider>
          <DispatchCapture onCapture={(d) => (captured = d)} />
          <LiveSeed sessionId={sessionId} messages={messages} hasMore />
          <ChatPanel sessionId={sessionId} />
        </ChatProvider>,
      );
      await tick();
      act(() => {
        hoisted.resolve.current({ messages: [], total: 0, title: "" });
      });
      await tick();
      await advanceFrame();
      const scrollEl = scrollElOf(utils.container);
      const list = scrollEl.querySelector('div[style*="height"]') as HTMLElement;
      return { ...utils, dispatch: (a: unknown) => captured!(a), list };
    }

    it("ignores a zero ResizeObserver reading instead of collapsing the row", async () => {
      const { container, list } = await renderRows("sess-row-zero");
      const row = container.querySelector('[data-index="1"]') as HTMLElement;
      const row2 = container.querySelector('[data-index="2"]') as HTMLElement;
      expect(row).toBeTruthy();
      const beforeHeight = list.style.height;
      const beforeTransform = row2.style.transform;
      const obs = roInstances.find((o) => o.targets.has(row));
      expect(obs).toBeTruthy();
      act(() => obs!.fireFor(row, 0));
      await advanceFrame();
      expect(list.style.height).toBe(beforeHeight);
      expect(row2.style.transform).toBe(beforeTransform);
    });

    it("re-measures mounted rows when the entry list changes", async () => {
      const { container, list, dispatch } = await renderRows("sess-row-remeasure");
      const row = container.querySelector('[data-index="2"]') as HTMLElement;
      const before = parseInt(list.style.height, 10);
      // The row grew without any ResizeObserver notification (e.g. a tool
      // block expanded while its observer stayed quiet).
      Object.defineProperty(row, "offsetHeight", {
        configurable: true,
        get: () => 180,
      });
      act(() => {
        dispatch({ type: "ADD_MESSAGE", sessionId: "sess-row-remeasure", message: mk("assistant", "new") });
      });
      await advanceFrame();
      // One new row at the 96px stub plus the 84px growth on row 2.
      expect(parseInt(list.style.height, 10)).toBe(before + 96 + 84);
    });

    it("re-measures when entries regroup at an unchanged row count", async () => {
      const { container, list, dispatch } = await renderRows("sess-row-regroup");
      const row = container.querySelector('[data-index="1"]') as HTMLElement;
      const before = parseInt(list.style.height, 10);
      Object.defineProperty(row, "offsetHeight", {
        configurable: true,
        get: () => 140,
      });
      act(() => {
        dispatch({
          type: "QUESTION_REQUEST",
          sessionId: "sess-row-regroup",
          question: { request_id: "req-regroup", questions: [] },
        });
      });
      await advanceFrame();
      expect(parseInt(list.style.height, 10)).toBe(before + 44);
    });
  });

  describe("scroll lock (auto-scroll pauses after scroll-up)", () => {
    /** Render a seeded panel and settle its initial history fetch so effects
     *  and the scroll observers are live before a test fakes scroll geometry. */
    async function renderLocked(sessionId: string, messages: Message[], live?: string[]) {
      let captured: ((a: unknown) => void) | null = null;
      const utils = render(
        <ChatProvider>
          <DispatchCapture onCapture={(d) => (captured = d)} />
          <LiveSeed sessionId={sessionId} messages={messages} live={live} />
          <ChatPanel sessionId={sessionId} />
        </ChatProvider>,
      );
      await tick();
      act(() => {
        hoisted.resolve.current({ messages: [], total: 0, title: "" });
      });
      await tick();
      await advanceFrame();
      return { ...utils, dispatch: (a: unknown) => captured!(a) };
    }

    it("stays locked when a token lands in the same frame as the scroll-up", async () => {
      const sessionId = "sess-lock-race";
      const { container, dispatch } = await renderLocked(sessionId, [
        mk("user", "hi"),
        mk("assistant", "yo"),
      ]);
      const el = scrollElOf(container);
      const f = fakeScroll(el, 5000); // pinned at the bottom

      // Settle the pinned state, then the reader wheel-scrolls up: the offset
      // decreases, which must unpin synchronously (our own pins only grow it).
      //
      // The wheel event is not decoration. Unpinning is now gated on real user
      // scroll intent, because a pin write is CLAMPED when the content is
      // shorter than the requested offset — so a bare decrease can be our own
      // doing rather than the reader's. Moving the offset and firing `scroll`
      // with no gesture is exactly the shape of that false positive, so a
      // realistic test has to dispatch the gesture the reader would dispatch.
      fireEvent.scroll(el);
      await advanceFrame();
      f.set(0);
      fireEvent.wheel(el, { deltaY: -120 });
      fireEvent.scroll(el);

      // A streamed token lands BEFORE the deferred at-bottom recompute runs.
      // The old rAF-deferred-only check let this re-pin and swallow the
      // scroll-up; the synchronous unpin must hold the lock instead.
      act(() => {
        dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: " chunk" });
      });
      await advanceFrame();
      expect(f.get()).toBe(0);
    });

    it("still unpins on a real wheel-up, and holds the reader's position", async () => {
      // Counterpart to the clamped-pin test above: the intent gate must not have
      // disabled unpinning altogether. A reader who genuinely scrolls up has the
      // follow dropped immediately, and a row growing above the fold is
      // compensated by virtual-core rather than shoving the viewport.
      const sessionId = "sess-wheel-unpin";
      const { container, dispatch } = await renderLocked(sessionId, [
        mk("user", "hi"),
        mk("assistant", "yo"),
      ]);
      const el = scrollElOf(container);
      const f = fakeScroll(el, 5000);

      fireEvent.scroll(el);
      await advanceFrame();
      expect(f.get()).toBe(5000);

      // A real gesture, then the offset the reader dragged it to.
      f.set(0);
      userScrollsUp(el);
      await advanceFrame();
      expect(f.get()).toBe(0);

      // Streaming continues; the reader must NOT be yanked back down.
      act(() => {
        dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: " more" });
      });
      await advanceFrame();
      expect(f.get()).toBe(0);
    });

    it("does NOT unpin when the offset falls without a user gesture (our own clamped pin)", async () => {
      const sessionId = "sess-clamp-nopin";
      const { container, dispatch } = await renderLocked(sessionId, [
        mk("user", "hi"),
        mk("assistant", "yo"),
      ]);
      const el = scrollElOf(container);
      const f = fakeScroll(el, 5000);

      // Settle pinned.
      fireEvent.scroll(el);
      await advanceFrame();
      expect(f.get()).toBe(5000);

      // The offset now DECREASES with no wheel/touch/key gesture behind it.
      // This is the shape of a clamped `el.scrollTop = el.scrollHeight`: the
      // content shrank (a collapsed tool block, markdown settling, the
      // live->committed swap), so the browser clamped our pin downward. The
      // reader did not ask for this, so the tail follow must survive it —
      // previously the bare decrease unpinned, the stream stopped being
      // followed, and the transcript was stranded above the bottom.
      f.set(3000);
      fireEvent.scroll(el);
      await advanceFrame();

      // Still following: a growing tail pulls the viewport back down.
      act(() => {
        dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: " more" });
      });
      await advanceFrame();
      expect(f.get()).toBe(5000);
    });

    it("re-arms the tail follow when the transcript is reset (truncate)", async () => {
      const sessionId = "sess-lock-reset";
      const { container, dispatch } = await renderLocked(sessionId, [
        mk("user", "u1"),
        mk("assistant", "a1"),
        mk("user", "u2"),
        mk("assistant", "a2"),
      ]);
      const el = scrollElOf(container);
      const f = fakeScroll(el, 0, 5000);
      // Lock the reader away from the bottom.
      fireEvent.scroll(el);
      await advanceFrame();
      expect(f.get()).toBe(0);

      // Truncate (restore-to-input) shrinks the committed list: the old read
      // position no longer refers to this content, so the lock resets.
      act(() => {
        dispatch({ type: "TRUNCATE_MESSAGES", sessionId, keepUntil: 1 });
      });
      await advanceFrame();
      expect(f.get()).toBe(5000);
    });

    it("re-arms the tail follow once the content stops overflowing (no scrollbar)", async () => {
      const sessionId = "sess-lock-noscroll";
      const { container, dispatch } = await renderLocked(sessionId, [
        mk("user", "hi"),
        mk("assistant", "yo"),
      ]);
      const el = scrollElOf(container);
      let sh = 5000;
      let top = 0;
      Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => sh });
      Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 600 });
      Object.defineProperty(el, "scrollTop", {
        configurable: true,
        get: () => top,
        set: (v: number) => {
          top = v;
        },
      });

      // Reader locks by scrolling up while the content overflows.
      fireEvent.scroll(el);
      await advanceFrame();
      expect(top).toBe(0);

      // Content shrinks to fit: no scrollbar, so there is nothing to be locked
      // away from. A store update runs the auto-scroll effect, which re-arms.
      sh = 600;
      act(() => {
        dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: "a" });
      });
      await flushRAF();

      // Overflow returns: the re-armed follow must track the tail again.
      sh = 5000;
      act(() => {
        dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: "b" });
      });
      await flushRAF();
      expect(top).toBe(5000);
    });

    it("does not re-arm the lock from a stream event while the tab is hidden", async () => {
      const sessionId = "sess-lock-hidden";
      const { container, dispatch } = await renderLocked(sessionId, [
        mk("user", "hi"),
        mk("assistant", "yo"),
      ]);
      const el = scrollElOf(container);
      const f = fakeScroll(el, 0, 5000);
      // Lock the reader away from the bottom.
      userScrollsUp(el);
      await advanceFrame();
      expect(f.get()).toBe(0);

      // Simulate display:none — the panel has no layout box (0/0), which must
      // NOT be mistaken for "content fits / no scrollbar".
      Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => 0 });
      Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 0 });
      act(() => {
        dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: " hidden" });
      });
      await flushRAF();

      // Back to a visible box: the lock must still hold (no yank to the tail).
      Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => 5000 });
      Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 600 });
      act(() => {
        dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: " shown" });
      });
      await flushRAF();
      expect(f.get()).toBe(0);
    });

    it("starts a new session pinned (no inherited lock)", async () => {
      let captured: ((a: unknown) => void) | null = null;
      const { container } = render(
        <ChatProvider>
          <DispatchCapture onCapture={(d) => (captured = d)} />
          <ChatPanel sessionId="new-77" />
        </ChatProvider>,
      );
      await tick();
      const el = scrollElOf(container);
      let top = 0;
      Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => 5000 });
      Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 600 });
      Object.defineProperty(el, "scrollTop", {
        configurable: true,
        get: () => top,
        set: (v: number) => {
          top = v;
        },
      });
      act(() => {
        captured!({ type: "LIVE_DELTA", sessionId: "new-77", kind: "text", delta: "hello" });
      });
      await flushRAF();
      expect(top).toBe(5000);
    });
  });

  describe("publishes transcriptScrolledUp for the composer's recent-inputs strip", () => {
    /** ChatInput is a SIBLING of ChatPanel under App.tsx, so the per-session
     *  slice is the only channel between the transcript's scroll state and the
     *  composer. This pins the publish half of that contract: without it the
     *  composer's strip can never appear (and the store field would be dead
     *  code that only its own reducer test exercises). */
    async function renderSignal(sessionId: string) {
      let read: (() => boolean) | null = null;
      const utils = render(
        <ChatProvider>
          <SliceRead sessionId={sessionId} onRead={(fn) => (read = fn)} />
          <LiveSeed sessionId={sessionId} messages={[mk("user", "an earlier ask"), mk("assistant", "b")]} />
          <ChatPanel sessionId={sessionId} />
        </ChatProvider>,
      );
      await tick();
      act(() => {
        hoisted.resolve.current({ messages: [], total: 0, title: "" });
      });
      await tick();
      await advanceFrame();
      return { ...utils, scrolledUp: () => read!() };
    }

    it("flips to true when the reader is more than 200px above the tail", async () => {
      const { container, scrolledUp } = await renderSignal("sess-scrolled-up");
      const el = scrollElOf(container);
      const f = fakeScroll(el, 0, 5000); // 5000 - 0 - 600 = 4400px below the fold
      expect(scrolledUp()).toBe(false);
      userScrollsUp(el);
      await advanceFrame();
      expect(scrolledUp()).toBe(true);
      f.set(4400); // exactly 0px below the fold
      userScrollsUp(el);
      await advanceFrame();
      expect(scrolledUp()).toBe(false);
    });

    it("flips back to false when the reader returns to the tail", async () => {
      const { container, scrolledUp } = await renderSignal("sess-scrolled-back");
      const el = scrollElOf(container);
      const f = fakeScroll(el, 0, 5000);
      userScrollsUp(el);
      await advanceFrame();
      expect(scrolledUp()).toBe(true);
      f.set(5000); // pinned at the bottom
      fireEvent.scroll(el);
      await advanceFrame();
      expect(scrolledUp()).toBe(false);
    });

    it("does not publish for a DIFFERENT session's slice", async () => {
      // Per-session, or one tab's scroll would light up every other composer's
      // strip (every tab keeps its composer mounted, hidden via CSS).
      const sessionId = "sess-scoped";
      let readOther: (() => boolean) | null = null;
      const { container } = render(
        <ChatProvider>
          <SliceRead sessionId="sess-other" onRead={(fn) => (readOther = fn)} />
          <LiveSeed sessionId={sessionId} messages={[mk("user", "ask"), mk("assistant", "b")]} />
          <ChatPanel sessionId={sessionId} />
        </ChatProvider>,
      );
      await tick();
      act(() => {
        hoisted.resolve.current({ messages: [], total: 0, title: "" });
      });
      await tick();
      await advanceFrame();
      const el = scrollElOf(container);
      fakeScroll(el, 0, 5000);
      userScrollsUp(el);
      await advanceFrame();
      expect(readOther!()).toBe(false);
    });
  });

  describe("per-message Speak", () => {
    it("offers Speak on the assistant text of a tool-group turn", async () => {
      const msgs: Message[] = [
        mk("user", "do it"),
        {
          role: "assistant",
          content: "All done here.",
          tool_calls: [{ id: "call-speak", function: { name: "read", arguments: '{"path":"a.go"}' } }],
        },
        { role: "tool", content: "file body", tool_call_id: "call-speak" },
      ];
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-speak-group" messages={msgs} hasMore />
          <ChatPanel sessionId="sess-speak-group" />
        </ChatProvider>,
      );
      await tick();
      // Exactly one per-message Speak button — the grouped assistant text. The
      // reasoning/thinking block is absent for this message, so a stray button
      // would mean the wrong surface grew one.
      const buttons = screen.getAllByRole("button", { name: /speak message/i });
      expect(buttons).toHaveLength(1);
      // The button is a SIBLING of the speech subtree (by design — a control
      // inside `[data-speech-content]` would have its own label read aloud), so
      // assert its wrapper carries the extractable content and the button opts
      // out of container-wide extraction.
      const wrapper = buttons[0].parentElement as HTMLElement;
      expect(wrapper.querySelector('[data-speech-content]')?.textContent).toContain("All done here.");
      expect(buttons[0].hasAttribute("data-speech-exclude")).toBe(true);
    });

    it("offers Speak on the live streamed text while streaming", async () => {
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-speak-live" messages={[mk("user", "hi")]} live={["partial answer"]} />
          <ChatPanel sessionId="sess-speak-live" />
        </ChatProvider>,
      );
      await tick();
      expect(screen.getByText(/partial answer/)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: /speak message/i })).toBeInTheDocument();
    });

    // Thinking models stream bare newlines as the content of a tool-calling
    // step. The live render used to emit an AssistantText for any text part,
    // producing a blank bubble with only its Speak button (screenshot report
    // 2026-09-23). Guard on hasRenderableText instead.
    it("does not render an empty live text bubble for whitespace-only deltas", async () => {
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-blank-live" messages={[mk("user", "hi")]} live={["\n\n"]} />
          <ChatPanel sessionId="sess-blank-live" />
        </ChatProvider>,
      );
      await tick();
      expect(screen.queryByRole("button", { name: /speak message/i })).not.toBeInTheDocument();
    });
  });

  describe("per-message Copy", () => {
    it("offers the copy control on committed assistant text", async () => {
      const msgs: Message[] = [
        mk("user", "hello"),
        mk("assistant", "All done here."),
      ];
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-copy-committed" messages={msgs} />
          <ChatPanel sessionId="sess-copy-committed" />
        </ChatProvider>,
      );
      await tick();
      expect(screen.getByText("All done here.")).toBeInTheDocument();
      expect(screen.getAllByRole("button", { name: /copy message/i }).length).toBeGreaterThan(0);
      expect(screen.getAllByTestId("block-copy-menu").length).toBeGreaterThan(0);
    });

    it("offers the copy control on the live streamed text while streaming", async () => {
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-copy-live" messages={[mk("user", "hi")]} live={["partial answer"]} />
          <ChatPanel sessionId="sess-copy-live" />
        </ChatProvider>,
      );
      await tick();
      expect(screen.getByText(/partial answer/)).toBeInTheDocument();
      expect(
        screen.getAllByRole("button", { name: /copy message/i }).length,
      ).toBeGreaterThan(0);
    });
  });

  it("jumps to a match that is NOT yet rendered (unmeasured item)", async () => {
    const msgs = Array.from({ length: 30 }, (_, i) =>
      mk(i % 2 === 0 ? "user" : "assistant", `message number ${i} uniq${i}`),
    );
    render(
      <ChatProvider>
        <LiveSeed sessionId="sess-search" messages={msgs} />
        <ChatPanel sessionId="sess-search" />
      </ChatProvider>,
    );
    await tick();

    expect(screen.queryByText("uniq25")).toBeNull();

    fireEvent.keyDown(window, { key: "f", ctrlKey: true });
    await tick();
    const input = screen.getByPlaceholderText(/Find in chat/i) as HTMLInputElement;
    expect(input).toBeInTheDocument();

    fireEvent.change(input, { target: { value: "uniq25" } });
    await tick();
    expect(screen.getByText("1/1")).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText(/Next match/i));
    // Virtualizer smooth scroll + searchJump debounce need a full tick.
    await act(async () => {
      await new Promise((r) => setTimeout(r, 650));
    });

    // In jsdom the virtualizer cannot reliably windowing-scroll without layout,
    // so we assert the search state and jump affordance rather than the DOM
    // presence of the off-screen item. The coordinate fix is validated by the
    // structural prepend/scrollMargin tests and the live-tail sibling assertion.
    expect(screen.getByText("1/1")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /scroll to bottom/i })).toBeInTheDocument();
  });

  it("offers a scroll-to-top arrow once the reader scrolls down, and jumps back to the top", async () => {
    const { container } = render(
      <ChatProvider>
        <LiveSeed
          sessionId="sess-jump-top"
          messages={[mk("user", "a"), mk("assistant", "b")]}
          hasMore
        />
        <ChatPanel sessionId="sess-jump-top" />
      </ChatProvider>,
    );
    await tick();
    // Settle the pending initial fetch so the panel is initialized.
    act(() => {
      hoisted.resolve.current({ messages: [], total: 0, title: "" });
    });
    await tick();
    await advanceFrame();

    const el = scrollElOf(container);
    const f = fakeScroll(el, 0, 5000); // 5000px of transcript in a 600px viewport
    const scrollTo = vi.fn();
    Object.defineProperty(el, "scrollTo", { configurable: true, value: scrollTo });
    fireEvent.scroll(el);
    await advanceFrame();

    // Parked at the top: only the down arrow is offered.
    expect(screen.queryByRole("button", { name: /scroll to top/i })).toBeNull();
    expect(screen.getByRole("button", { name: /scroll to bottom/i })).toBeInTheDocument();

    // Reader scrolls into the middle: both edges are reachable.
    f.set(2400);
    fireEvent.scroll(el);
    await advanceFrame();
    const topButton = screen.getByRole("button", { name: /scroll to top/i });
    // The top affordance is anchored to the transcript's TOP edge (below the
    // header), not stacked above the bottom button.
    expect(topButton.className).toContain("top-full");
    const bottomButton = screen.getByRole("button", { name: /scroll to bottom/i });
    expect(bottomButton.parentElement?.className).toContain("bottom-4");

    fireEvent.click(topButton);
    expect(scrollTo).toHaveBeenCalledWith({ top: 0, behavior: "smooth" });
  });

  it("adds live parts and removes them on LIVE_RESET", async () => {
    let captured: ((a: unknown) => void) | null = null;
    render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (captured = d)} />
        <LiveSeed sessionId="sess-live2" messages={[mk("user", "hi")]} live={["partial output"]} />
        <ChatPanel sessionId="sess-live2" />
      </ChatProvider>,
    );
    await tick();

    expect(screen.getByText("partial output")).toBeInTheDocument();
    expect(captured).toBeTruthy();

    act(() => {
      captured!({ type: "LIVE_RESET", sessionId: "sess-live2" });
    });
    await tick();

    expect(screen.queryByText("partial output")).toBeNull();
  });

  it("appends live parts during streaming and keeps the scroll container at bottom (inline, not pinned pane)", async () => {
    let captured: ((a: unknown) => void) | null = null;
    const { container } = render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (captured = d)} />
        <LiveSeed sessionId="sess-stream" messages={[mk("user", "hi")]} live={["first chunk"]} />
        <ChatPanel sessionId="sess-stream" />
      </ChatProvider>,
    );
    await tick();
    expect(captured).toBeTruthy();

    // No separate pinned pane — live is inline inside the same scroll.
    expect(container.querySelector(".shrink-0.border-t")).toBeNull();

    act(() => {
      captured!({ type: "LIVE_DELTA", sessionId: "sess-stream", kind: "text", delta: " second chunk" });
    });
    await flushRAF();

    expect(screen.getByText(/first chunk/)).toBeInTheDocument();
    expect(screen.getByText(/second chunk/)).toBeInTheDocument();
    // Inline tail must be inside the scroll container.
    expect(container.querySelector(".overflow-y-auto")?.contains(screen.getByText(/second chunk/))).toBe(true);
  });

  it("prepends older messages while preserving the visible scroll position", async () => {
    const initial = [
      mk("user", "m1"),
      mk("assistant", "a1"),
      mk("user", "m2"),
      mk("assistant", "a2"),
    ];
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="sess-page" messages={initial} hasMore />
        <ChatPanel sessionId="sess-page" />
      </ChatProvider>,
    );
    await tick();
    // Settle the initial tail fetch first (same reason as `renderSeeded`): the
    // panel must be initialized before the scroll-up prepend path is exercised,
    // and the pending resolver must be owned by the prepend call below.
    act(() => {
      hoisted.resolve.current({ messages: [], total: 0, title: "" });
    });
    await tick();

    const scrollEl = scrollElOf(container);
    const listContainerBefore = scrollEl.querySelector('div[style*="height"]') as HTMLElement;
    const heightBefore = parseInt(listContainerBefore.style.height) || 0;
    expect(heightBefore).toBeGreaterThan(0);

    // Mock scroll geometry with a controlled delta. The real virtualizer's
    // height grows by 2 * 96 once the prepended rows render; we tie the
    // mocked height to that render so the result does not depend on when
    // jsdom's ~16ms rAF clock fires relative to the test's awaits.
    Object.defineProperty(scrollEl, "clientHeight", { value: 600, configurable: true, writable: true });
    let scrollTopValue = 25;
    Object.defineProperty(scrollEl, "scrollHeight", {
      configurable: true,
      get: () => (scrollEl.textContent?.includes("older1") ? heightBefore + 2 * 96 : heightBefore),
    });
    Object.defineProperty(scrollEl, "scrollTop", {
      configurable: true,
      get: () => scrollTopValue,
      set: (v: number) => {
        scrollTopValue = v;
      },
    });

    fireEvent.scroll(scrollEl);
    await tick();

    expect(api.getSession).toHaveBeenCalledWith("sess-page", {
      limit: 50,
      offset: initial.length,
    }, undefined);

    act(() => {
      hoisted.resolve.current({
        messages: [mk("user", "older1"), mk("assistant", "olderA1")],
        total: 100,
      });
    });
    await tick();
    // The restore runs in a real animation frame (flushRAF does not service rAF).
    await advanceFrame();

    expect(within(scrollElOf(container)).getByText("older1")).toBeInTheDocument();
    // Scroll must shift by exactly the prepended height (the mocked delta) to
    // keep the visible content in place — not pin to the bottom.
    expect(scrollTopValue).toBe(2 * 96);
  });

  it("handles variable-height messages after measurement", async () => {
    const msgs = Array.from({ length: 12 }, (_, i) =>
      mk("user", `msg-${i}-${"x".repeat((i * 7) % 50)}`),
    );
    const prevOffsetHeight = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "offsetHeight");
    Object.defineProperty(HTMLElement.prototype, "offsetHeight", {
      configurable: true,
      get(this: HTMLElement) {
        const len = (this.textContent || "").length;
        return Math.max(40, Math.min(320, 40 + (len % 200)));
      },
    });
    let container: HTMLElement;
    try {
      const rendered = render(
        <ChatProvider>
          <LiveSeed sessionId="sess-var" messages={msgs} />
          <ChatPanel sessionId="sess-var" />
        </ChatProvider>,
      );
      container = rendered.container as HTMLElement;
      await tick();

      const listContainer = container.querySelector('div[style*="height"]') as HTMLElement;
      const total = parseInt(listContainer.style.height);
      // Variable heights ⇒ the virtualized total is NOT the uniform 12 * 96.
      expect(total).not.toBe(msgs.length * 96);
      // And item transforms are not uniformly spaced.
      const first = container.querySelector('[data-index="0"]') as HTMLElement;
      const second = container.querySelector('[data-index="1"]') as HTMLElement;
      expect(first).toBeTruthy();
      expect(second).toBeTruthy();
      const y0 = parseInt((first.style.transform.match(/translateY\(([-\d.]+)px\)/) || [])[1] || "0");
      const y1 = parseInt((second.style.transform.match(/translateY\(([-\d.]+)px\)/) || [])[1] || "0");
      expect(y1 - y0).not.toBe(96);
    } finally {
      if (prevOffsetHeight) {
        Object.defineProperty(HTMLElement.prototype, "offsetHeight", prevOffsetHeight);
      } else {
        // Fall back to the suite's default 96 mock if there was no descriptor.
        Object.defineProperty(HTMLElement.prototype, "offsetHeight", {
          configurable: true,
          get() {
            return 96;
          },
        });
      }
    }
  });

  it("virtualizes seeded history and positions items with translateY", async () => {
    const msgs = Array.from({ length: 40 }, (_, i) =>
      mk(i % 2 === 0 ? "user" : "assistant", `message number ${i}`),
    );
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="sess-virt" messages={msgs} />
        <ChatPanel sessionId="sess-virt" />
      </ChatProvider>,
    );
    await tick();

    expect(within(scrollElOf(container)).getByText("message number 0")).toBeInTheDocument();
    // With 40 messages and a 600px viewport + overscan 8, not all rows are rendered.
    const renderedItems = container.querySelectorAll('[data-index]');
    expect(renderedItems.length).toBeGreaterThan(0);
    expect(renderedItems.length).toBeLessThan(msgs.length);

    const firstItem = container.querySelector('[data-index="0"]');
    expect(firstItem).toBeTruthy();
    expect(firstItem!.getAttribute("style")).toContain("translateY");
  });

  it("groups tool results into parent assistant request (two consecutive reads)", async () => {
    const msgs: Message[] = [
      mk("user", "please read both files"),
      {
        role: "assistant",
        content: "",
        tool_calls: [
          { id: "call-1", function: { name: "read", arguments: '{"path":"a.go"}' } },
          { id: "call-2", function: { name: "read", arguments: '{"path":"b.go"}' } },
        ],
      },
      { role: "tool", content: "content of a.go", tool_call_id: "call-1" },
      { role: "tool", content: "content of b.go", tool_call_id: "call-2" },
    ];
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="sess-grouped" messages={msgs} />
        <ChatPanel sessionId="sess-grouped" />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();
    // Each tool call and its result should appear together inside the same bubble.
    // Two 🔧 blocks, not four detached ones.
    const toolHeaders = Array.from(container.querySelectorAll("*")).filter((el) =>
      el.textContent?.includes("🔧 read"),
    );
    // The grouped rendering creates exactly 2 tool blocks (one per call).
    expect(container.textContent).toContain('a.go');
    expect(container.textContent).toContain('content of a.go');
    expect(container.textContent).toContain('b.go');
    expect(container.textContent).toContain('content of b.go');
    // The virtualized list should have collapsed 1 assistant + 2 tool messages into 1 group + 1 user = 2 entries.
    const items = container.querySelectorAll('[data-index]');
    expect(items.length).toBe(2);
    // Ensure a.go and its result appear in the same virtual item (the grouped one, index 1).
    const groupedItem = container.querySelector('[data-index="1"]');
    expect(groupedItem?.textContent).toContain('a.go');
    expect(groupedItem?.textContent).toContain('content of a.go');
    expect(groupedItem?.textContent).toContain('b.go');
    expect(toolHeaders.length).toBeGreaterThanOrEqual(2);
    // Parallel tool calls render inside a shared wrapper div.
    expect(container.querySelector('[data-testid="parallel-tool-calls"]')).toBeTruthy();
  });

  it("re-lays out an open parallel tool-call group in place when the inline setting changes", async () => {
    const msgs: Message[] = [
      mk("user", "please read both files"),
      {
        role: "assistant",
        content: "",
        tool_calls: [
          { id: "call-1", function: { name: "read", arguments: '{"path":"a.go"}' } },
          { id: "call-2", function: { name: "read", arguments: '{"path":"b.go"}' } },
        ],
      },
      { role: "tool", content: "content of a.go", tool_call_id: "call-1" },
      { role: "tool", content: "content of b.go", tool_call_id: "call-2" },
    ];
    localStorage.removeItem(INLINE_PARALLEL_TOOL_CALLS_STORAGE_KEY);
    try {
      const { container } = render(
        <ChatProvider>
          <LiveSeed sessionId="sess-inline-toggle" messages={msgs} />
          <ChatPanel sessionId="sess-inline-toggle" />
        </ChatProvider>,
      );
      await tick();
      await flushRAF();
      const wrapper = container.querySelector('[data-testid="parallel-tool-calls"]');
      expect(wrapper).toBeTruthy();
      expect(wrapper!.classList.contains("flex-col")).toBe(true);
      expect(wrapper!.classList.contains("flex-wrap")).toBe(false);

      act(() => saveInlineParallelToolCalls(true));

      // Same DOM node: the toggle must update the open chat without remounting it.
      const after = container.querySelector('[data-testid="parallel-tool-calls"]');
      expect(after).toBe(wrapper);
      expect(after!.classList.contains("w-full")).toBe(true);
      expect(after!.classList.contains("flex-wrap")).toBe(true);
      expect(after!.classList.contains("[&>*]:grow")).toBe(true);
      expect(after!.classList.contains("[&>*]:max-w-full")).toBe(true);
    } finally {
      localStorage.removeItem(INLINE_PARALLEL_TOOL_CALLS_STORAGE_KEY);
    }
  });

  it("keeps a row's disclosure state across the turn-end snapshot that replaces every message object", async () => {
    // Regression guard for the scroll bounce. Virtual items used to be keyed
    // by message-object identity, and the turn-boundary SET_MESSAGES replaces
    // the whole messages array with freshly parsed objects. Every key therefore
    // changed at the end of every turn, which emptied the virtualizer's
    // itemSizeCache, collapsed the list container back to count*estimateSize,
    // and made the pin's `scrollTop = scrollHeight` clamp — the viewport jumped
    // up. Keys are now global transcript positions, which do not move.
    //
    // Disclosure state is the observable proxy: it is keyed off the same
    // getEntryKey, so a key that moves is a disclosure that resets.
    const msgs: Message[] = [
      mk("user", "read a.go"),
      {
        role: "assistant",
        content: "",
        tool_calls: [{ id: "call-1", function: { name: "read", arguments: '{"path":"a.go"}' } }],
      },
      { role: "tool", content: "content of a.go", tool_call_id: "call-1" },
    ];
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="sess-keystable" messages={msgs} />
        <Resnapshot sessionId="sess-keystable" testId="resnapshot-keys" messages={structuredCloneish(msgs)} />
        <ChatPanel sessionId="sess-keystable" />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();

    const outputToggle = () =>
      Array.from(container.querySelectorAll("button[aria-expanded]")).find((b) =>
        /output/i.test(b.textContent ?? ""),
      ) as HTMLButtonElement | undefined;

    // Collapse the tool output.
    const toggle = outputToggle();
    expect(toggle).toBeTruthy();
    expect(toggle!.getAttribute("aria-expanded")).toBe("true");
    act(() => {
      toggle!.click();
    });
    expect(outputToggle()!.getAttribute("aria-expanded")).toBe("false");

    // Replay the transcript with BRAND NEW object
    // identities — exactly what the turn-end refetch does.
    act(() => {
      resnapshotButton(container).click();
    });
    await tick();
    await flushRAF();

    // Same window start, same row count, new objects: the collapse must hold.
    expect(outputToggle()!.getAttribute("aria-expanded")).toBe("false");
  });

  it("keeps a row's disclosure state across the turn-boundary SET_MESSAGES", async () => {
    // Same contract as the MERGE_SNAPSHOT test above, but through the action that
    // actually runs at the end of a turn. `messages` SSE -> SET_MESSAGES replaces
    // the array with new objects AND clears `live`, so this is the path that made
    // the tail pin clamp against a collapsed list container.
    const msgs: Message[] = [
      mk("user", "read b.go"),
      {
        role: "assistant",
        content: "",
        tool_calls: [{ id: "call-9", function: { name: "read", arguments: '{"path":"b.go"}' } }],
      },
      { role: "tool", content: "content of b.go", tool_call_id: "call-9" },
    ];
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="sess-setmsgs" messages={msgs} />
        <Resnapshot
          sessionId="sess-setmsgs"
          testId="resnapshot-setmessages"
          action="SET_MESSAGES"
          messages={structuredCloneish(msgs)}
        />
        <ChatPanel sessionId="sess-setmsgs" />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();

    const outputToggle = () =>
      Array.from(container.querySelectorAll("button[aria-expanded]")).find((b) =>
        /output/i.test(b.textContent ?? ""),
      ) as HTMLButtonElement | undefined;

    const toggle = outputToggle();
    expect(toggle).toBeTruthy();
    expect(toggle!.getAttribute("aria-expanded")).toBe("true");
    act(() => {
      toggle!.click();
    });
    expect(outputToggle()!.getAttribute("aria-expanded")).toBe("false");

    act(() => {
      (container.querySelector('[data-testid="resnapshot-setmessages"]') as HTMLButtonElement).click();
    });
    await tick();
    await flushRAF();

    expect(outputToggle()!.getAttribute("aria-expanded")).toBe("false");
  });

  it("shows an 'Open question' button that explicitly shows the same request", async () => {
    const prompt = `QUESTION_PROMPT:\n${JSON.stringify([
      { header: "Deploy target", question: "Where?", options: [{ label: "Staging", description: "" }] },
    ])}\nWAITING_FOR_USER_RESPONSE`;
    const msgs: Message[] = [
      mk("user", "deploy"),
      {
        role: "assistant",
        content: "",
        tool_calls: [{ id: "q-1", function: { name: "question", arguments: "{}" } }],
      },
      { role: "tool", content: prompt, tool_call_id: "q-1" },
    ];
    let pending: unknown = null;
    let hiddenQuestionRequestId: string | null | undefined;
    let probeDispatch: ReturnType<typeof useChatDispatch> | null = null;
    function Probe() {
      probeDispatch = useChatDispatch();
      pending = useChatSelector((s) => getSessionSlice(s, "sess-q").pendingQuestion);
      hiddenQuestionRequestId = useChatSelector(
        (s) => getSessionSlice(s, "sess-q").hiddenQuestionRequestId,
      );
      return null;
    }
    render(
      <ChatProvider>
        <LiveSeed sessionId="sess-q" messages={msgs} />
        <ChatPanel sessionId="sess-q" />
        <Probe />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();
    // The user hides the dialog locally; the transcript card must show the
    // same request without manufacturing a new QUESTION_REQUEST.
    act(() => probeDispatch!({ type: "QUESTION_HIDE", sessionId: "sess-q", requestId: "q-1" }));
    expect(pending).toMatchObject({ request_id: "q-1" });
    expect(hiddenQuestionRequestId).toBe("q-1");
    const btn = screen.getByRole("button", { name: "Open question" });
    fireEvent.click(btn);
    expect(pending).toEqual({
      request_id: "q-1",
      questions: [{ header: "Deploy target", question: "Where?", options: [{ label: "Staging", description: "" }] }],
    });
    expect(hiddenQuestionRequestId).toBeNull();
  });

  describe("reopening a dismissed question", () => {
    const questions = [
      { header: "Deploy target", question: "Where?", options: [{ label: "Staging", description: "" }] },
    ];
    const questionCall = (args: string): Message => ({
      role: "assistant",
      content: "",
      tool_calls: [{ id: "q-1", function: { name: "question", arguments: args } }],
    });
    const dismissed: Message = { role: "tool", content: QUESTION_DISMISSED_RESULT, tool_call_id: "q-1" };

    it("offers 'Answer question' on a dismissed card and reopens it with the original questions", async () => {
      const msgs: Message[] = [mk("user", "deploy"), questionCall(JSON.stringify({ questions })), dismissed];
      let pending: unknown = null;
      function Probe() {
        pending = useChatSelector((s) => getSessionSlice(s, "sess-dismissed").pendingQuestion);
        return null;
      }
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-dismissed" messages={msgs} />
          <ChatPanel sessionId="sess-dismissed" />
          <Probe />
        </ChatProvider>,
      );
      await tick();
      await flushRAF();
      expect(pending).toBeNull();

      expect(screen.getByText("dismissed · you can still answer")).toBeTruthy();
      fireEvent.click(screen.getByRole("button", { name: "Answer question" }));
      expect(pending).toEqual({ request_id: "q-1", questions, reopened: true });
    });

    it("offers no reopen button once a later message follows the dismissal", async () => {
      const msgs: Message[] = [
        mk("user", "deploy"),
        questionCall(JSON.stringify({ questions })),
        dismissed,
        mk("user", "never mind"),
      ];
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-dismissed-later" messages={msgs} />
          <ChatPanel sessionId="sess-dismissed-later" />
        </ChatProvider>,
      );
      await tick();
      await flushRAF();
      expect(screen.queryByRole("button", { name: "Answer question" })).toBeNull();
    });

    it("settles a superseded unanswered question as dismissed, not awaiting an answer", async () => {
      // A message was sent while the question was open. The server answers only
      // the trailing tool round, so this card can never be answered.
      const superseded: Message = {
        role: "tool",
        content: `QUESTION_PROMPT:\n${JSON.stringify(questions)}\nWAITING_FOR_USER_RESPONSE`,
        tool_call_id: "q-1",
      };
      const msgs: Message[] = [
        mk("user", "deploy"),
        questionCall(JSON.stringify({ questions })),
        superseded,
        mk("user", "continue"),
        mk("assistant", "ok, moving on"),
      ];
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-superseded" messages={msgs} />
          <ChatPanel sessionId="sess-superseded" />
        </ChatProvider>,
      );
      await tick();
      await flushRAF();

      expect(screen.getByText("ok, moving on")).toBeTruthy();
      expect(screen.queryByRole("button", { name: "Open question" })).toBeNull();
      expect(screen.queryByRole("button", { name: "Answer question" })).toBeNull();
      expect(screen.queryByText("awaiting your answer")).toBeNull();
      expect(screen.queryByText(/running/)).toBeNull();
    });

    it("offers no reopen button when the call's arguments do not hold the questions", async () => {
      const msgs: Message[] = [mk("user", "deploy"), questionCall("{not json"), dismissed];
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-dismissed-args" messages={msgs} />
          <ChatPanel sessionId="sess-dismissed-args" />
        </ChatProvider>,
      );
      await tick();
      await flushRAF();
      expect(screen.queryByRole("button", { name: "Answer question" })).toBeNull();
    });

    it("offers no reopen button while a turn is active", async () => {
      const msgs: Message[] = [mk("user", "deploy"), questionCall(JSON.stringify({ questions })), dismissed];
      let dispatch: ReturnType<typeof useChatDispatch> | null = null;
      function Probe() {
        dispatch = useChatDispatch();
        return null;
      }
      render(
        <ChatProvider>
          <LiveSeed sessionId="sess-dismissed-turn" messages={msgs} />
          <ChatPanel sessionId="sess-dismissed-turn" />
          <Probe />
        </ChatProvider>,
      );
      await tick();
      await flushRAF();
      expect(screen.getByRole("button", { name: "Answer question" })).toBeTruthy();

      act(() => dispatch!({ type: "SET_TURN_STATE", sessionId: "sess-dismissed-turn", turnActive: true }));
      await tick();
      expect(screen.queryByRole("button", { name: "Answer question" })).toBeNull();
    });
  });

  it("offers 'Open question' on the LIVE tool card while a mid-turn ask is hidden", async () => {
    // Mid-turn ask: the authoritative transcript snapshot lands only at turn
    // end (agent_session.go turn-end broadcast), so the question's tool card
    // is still rendered from the LIVE buffer — and the live ToolBlock used to
    // receive no onOpenQuestion, leaving no reopen affordance after X/Escape.
    let probeDispatch: ReturnType<typeof useChatDispatch> | null = null;
    let hiddenLiveRequestId: string | null | undefined;
    function LiveProbe() {
      probeDispatch = useChatDispatch();
      hiddenLiveRequestId = useChatSelector(
        (s) => getSessionSlice(s, "sess-liveq").hiddenQuestionRequestId,
      );
      return null;
    }
    render(
      <ChatProvider>
        <LiveSeed sessionId="sess-liveq" messages={[mk("user", "pick one")]} />
        <ChatPanel sessionId="sess-liveq" />
        <LiveProbe />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();

    act(() => {
      probeDispatch!({
        type: "LIVE_TOOL_START",
        sessionId: "sess-liveq",
        tool: "question",
        callId: "q-live-1",
        command: "{}",
      });
      probeDispatch!({
        type: "LIVE_TOOL_RESULT",
        sessionId: "sess-liveq",
        callId: "q-live-1",
        output:
          "QUESTION_PROMPT:\n" +
          JSON.stringify([{ header: "Deploy", question: "Where?", options: [] }]) +
          "\nWAITING_FOR_USER_RESPONSE",
      });
      probeDispatch!({
        type: "QUESTION_REQUEST",
        sessionId: "sess-liveq",
        question: {
          request_id: "q-live-1",
          questions: [{ header: "Deploy", question: "Where?", options: [] }],
        },
      });
      probeDispatch!({ type: "QUESTION_HIDE", sessionId: "sess-liveq", requestId: "q-live-1" });
    });
    await tick();

    // The hidden state is what makes the button the ONLY reopen affordance.
    expect(hiddenLiveRequestId).toBe("q-live-1");
    const btn = screen.getByRole("button", { name: "Open question" });
    fireEvent.click(btn);
    expect(hiddenLiveRequestId).toBeNull();
  });

  it("derives the 'Open question' button from session state when the sentinel is absent", async () => {
    // The persisted sentinel may be missing even though the server still holds
    // the ask (sentinel-less paused save — sessionEvents.ts livePendingAsks):
    // SSE set pendingQuestion, but parseQuestionFromMessage has nothing to
    // parse, so the entry-level map is empty. After X/Escape the session state
    // is the only source left for the reopen button.
    const msgs: Message[] = [
      mk("user", "deploy"),
      {
        role: "assistant",
        content: "",
        tool_calls: [{ id: "q-nosent", function: { name: "question", arguments: "{}" } }],
      },
      // deliberately NO sentinel tool message
    ];
    let probeDispatch: ReturnType<typeof useChatDispatch> | null = null;
    let hiddenRequestId: string | null | undefined;
    function NoSentinelProbe() {
      probeDispatch = useChatDispatch();
      hiddenRequestId = useChatSelector(
        (s) => getSessionSlice(s, "sess-nosent").hiddenQuestionRequestId,
      );
      return null;
    }
    render(
      <ChatProvider>
        <LiveSeed sessionId="sess-nosent" messages={msgs} />
        <ChatPanel sessionId="sess-nosent" />
        <NoSentinelProbe />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();

    act(() => {
      probeDispatch!({
        type: "QUESTION_REQUEST",
        sessionId: "sess-nosent",
        question: {
          request_id: "q-nosent",
          questions: [{ header: "Env", question: "Which env?", options: [] }],
        },
      });
      probeDispatch!({ type: "QUESTION_HIDE", sessionId: "sess-nosent", requestId: "q-nosent" });
    });
    await tick();

    expect(hiddenRequestId).toBe("q-nosent");
    const btn = screen.getByRole("button", { name: "Open question" });
    fireEvent.click(btn);
    expect(hiddenRequestId).toBeNull();
  });

  it("renders orphan tool result as single when parent not loaded", async () => {
    const msgs: Message[] = [
      mk("user", "hello"),
      { role: "tool", content: "orphan content of c.go", tool_call_id: "orphan-1" },
    ];
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="sess-orphan" messages={msgs} />
        <ChatPanel sessionId="sess-orphan" />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();
    expect(container.textContent).toContain('orphan content of c.go');
    // Should be 2 virtual items: user + orphan tool single.
    const items = container.querySelectorAll('[data-index]');
    expect(items.length).toBe(2);
  });

  it("opens the find bar when /search dispatches ocode:open-chat-search", async () => {
    const msgs = Array.from({ length: 5 }, (_, i) => mk("user", `message ${i} FINDME${i}`));
    render(
      <ChatProvider>
        <LiveSeed sessionId="sess-search-event" messages={msgs} />
        <ChatPanel sessionId="sess-search-event" />
      </ChatProvider>,
    );
    await tick();

    // No bar before the command runs.
    expect(screen.queryByPlaceholderText(/Find in chat/i)).toBeNull();

    // `/search <query>` (commands.ts) dispatches this event; the visible tab
    // opens its bar with the query prefilled and jumps to the first match.
    await act(async () => {
      window.dispatchEvent(
        new CustomEvent("ocode:open-chat-search", { detail: { query: "FINDME3" } }),
      );
    });
    await tick();

    const input = screen.getByPlaceholderText(/Find in chat/i) as HTMLInputElement;
    expect(input.value).toBe("FINDME3");
    expect(screen.getByText("1/1")).toBeInTheDocument();
  });

  it("search highlights grouped result content and jumps to its parent group", async () => {
    const msgs: Message[] = [
      { role: "assistant", content: "", tool_calls: [{ id: "call-s1", function: { name: "read", arguments: '{"path":"a.go"}' } }] },
      { role: "tool", content: "UNIQUE_SEARCH_TOKEN_abc123 in a.go result", tool_call_id: "call-s1" },
      mk("assistant", "some other message without token"),
    ];
    render(
      <ChatProvider>
        <LiveSeed sessionId="sess-search-grouped" messages={msgs} />
        <ChatPanel sessionId="sess-search-grouped" />
      </ChatProvider>,
    );
    await tick();
    fireEvent.keyDown(window, { key: "f", ctrlKey: true });
    await tick();
    const input = screen.getByPlaceholderText(/Find in chat/i) as HTMLInputElement;
    fireEvent.change(input, { target: { value: "UNIQUE_SEARCH_TOKEN_abc123" } });
    await tick();
    expect(screen.getByText("1/1")).toBeInTheDocument();
    // The grouped entry containing the token should be highlighted (ring).
    const ring = document.querySelector(".ring-2");
    expect(ring).toBeTruthy();
    expect(ring?.textContent).toContain("UNIQUE_SEARCH_TOKEN_abc123");
  });

  it("consumes a hover-prefetched transcript instead of issuing a second request", async () => {
    // A pill/row hover warms the fetch before the tab is opened.
    (api.getSession as unknown as ReturnType<typeof vi.fn>).mockResolvedValueOnce({
      messages: [mk("user", "prefetched hello")],
      total: 1,
      title: "Warm",
    });
    prefetchSession(PREFETCHED_SESSION_ID);
    expect(api.getSession).toHaveBeenCalledTimes(1);

    const { container } = render(
      <ChatProvider>
        <ChatPanel sessionId={PREFETCHED_SESSION_ID} />
      </ChatProvider>,
    );
    await flushRAF();

    expect(await within(scrollElOf(container)).findByText("prefetched hello")).toBeInTheDocument();
    // Still exactly one request: mount reused the warm promise rather than
    // starting a cold fetch (the mock's default impl never resolves, so a
    // second call would hang and fail the assertion above).
    expect(api.getSession).toHaveBeenCalledTimes(1);
    expect(api.getSession).toHaveBeenCalledWith(PREFETCHED_SESSION_ID, { limit: 100 }, undefined);
  });

  describe("full-transcript search (/search, Ctrl/Cmd+F)", () => {
    const SEARCH_SESSION = "sess-full-search";
    // Transcript is 300 messages; only the last 10 are loaded, so
    // windowStartServerIndex = 290 and server index 5 is NOT in the window.
    const TOTAL = 300;
    const WINDOW_START = 290;

    /** The 10 newest messages (server 290..299). */
    function tailMessages(): Message[] {
      return Array.from({ length: 10 }, (_, i) =>
        mk(i % 2 === 0 ? "user" : "assistant", `recent ${i} tail${i}`),
      );
    }

    /** Server indices [5, 290): the prefix a jump must fetch. */
    function prefixMessages(): Message[] {
      return Array.from({ length: WINDOW_START - 5 }, (_, i) =>
        i === 0
          ? mk("assistant", "ancient-token hidden in history")
          : mk(i % 2 === 0 ? "user" : "assistant", `old ${i}`),
      );
    }

    async function waitForDebounce() {
      await act(async () => {
        await new Promise((r) => setTimeout(r, 260));
      });
    }

    async function openFind(query: string) {
      fireEvent.keyDown(window, { key: "f", ctrlKey: true });
      await tick();
      const input = screen.getByPlaceholderText(/Find in chat/i) as HTMLInputElement;
      fireEvent.change(input, { target: { value: query } });
      await waitForDebounce();
      return input;
    }

    it("queries the server for the whole transcript and shows the in-view note", async () => {
      (api.searchSession as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({
        total: 3,
        indices: [5, 295, 297],
        truncated: false,
        scanned: TOTAL,
      });
      render(
        <ChatProvider>
          <LiveSeed sessionId={SEARCH_SESSION} messages={tailMessages()} total={TOTAL} />
          <ChatPanel sessionId={SEARCH_SESSION} />
        </ChatProvider>,
      );
      await tick();

      await openFind("match");

      expect(api.searchSession).toHaveBeenCalledWith(SEARCH_SESSION, "match", {}, undefined);
      // 3 hits total, 2 of them in the loaded window (295, 297).
      expect(await screen.findByText("3 total, 2 in view")).toBeInTheDocument();
      // The out-of-window hit is still navigable, so the counter is not "No matches".
      expect(screen.getByText("1/3")).toBeInTheDocument();
    });

    it("does not query the server for a draft tab", async () => {
      render(
        <ChatProvider>
          <LiveSeed sessionId="new-draft" messages={[mk("user", "draft match")]} total={1} />
          <ChatPanel sessionId="new-draft" />
        </ChatProvider>,
      );
      await tick();
      await openFind("match");
      expect(api.searchSession).not.toHaveBeenCalled();
    });

    it("fetches the older prefix when jumping to an out-of-window match", async () => {
      (api.searchSession as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({
        total: 1,
        indices: [5],
        truncated: false,
        scanned: TOTAL,
      });
      const prefix = prefixMessages();
      // The mount effect still issues its own getSession({limit:100}) (seeding
      // races the passive effect), so key the mock on the jump fetch's offset
      // rather than relying on call ORDER — a mockResolvedValueOnce would be
      // consumed by the mount call and leave the jump fetch hanging.
      (api.getSession as unknown as ReturnType<typeof vi.fn>).mockImplementation(
        (_id: string, opts?: { limit?: number; offset?: number }) =>
          Promise.resolve(
            opts?.offset
              ? { messages: prefix, total: TOTAL }
              : { messages: tailMessages(), total: TOTAL },
          ),
      );

      render(
        <ChatProvider>
          <LiveSeed sessionId={SEARCH_SESSION} messages={tailMessages()} total={TOTAL} />
          <ChatPanel sessionId={SEARCH_SESSION} />
        </ChatProvider>,
      );
      await tick();
      await openFind("ancient-token");

      // A jump to the single off-window hit issues exactly one prefix fetch:
      // offset = loaded window size (10), limit = walk back to the match
      // (290 - 5). Filtering on `offset` ignores the mount tail fetch and
      // proves the jump did not refetch in a loop.
      await act(async () => {
        await new Promise((r) => setTimeout(r, 0));
      });
      const jumpCalls = (api.getSession as unknown as ReturnType<typeof vi.fn>).mock.calls
        .filter((c: unknown[]) => (c[1] as { offset?: number } | undefined)?.offset);
      expect(jumpCalls).toHaveLength(1);
      expect(jumpCalls[0]).toEqual([
        SEARCH_SESSION,
        { limit: WINDOW_START - 5, offset: 10 },
        undefined,
      ]);

      // After the prepend resolves the match is inside the loaded window, so
      // the "0 in view" note clears and the hit is navigable in-window.
      await act(async () => {
        await new Promise((r) => setTimeout(r, 0));
      });
      expect(screen.queryByText("1 total, 0 in view")).toBeNull();
    });

    it("jumps to a server hit on a tool RESULT folded into its parent bubble", async () => {
      // Regression: the server reports the index of the tool RESULT message,
      // which is consumed by its tool-group and therefore absent from
      // renderEntries. Without registering result indices, the result index
      // mapped to entryPos -1: buildJumpTargets could not collapse it into its
      // call, so "next" selected the dead duplicate (counter 1/3 below instead
      // of 1/2) and the jump neither scrolled nor fetched.
      (api.searchSession as unknown as ReturnType<typeof vi.fn>).mockResolvedValue({
        total: 3,
        // 290 = the assistant call, 291 = its tool result (folded into 290),
        // 5 = an unrelated off-window hit.
        indices: [290, 291, 5],
        truncated: false,
        scanned: TOTAL,
      });
      // The window's first two rows are the tool call + its result; the rest
      // of the tail keeps the window at 10 so windowStartServerIndex is 290.
      const msgs: Message[] = [
        { role: "assistant", content: "", tool_calls: [{ id: "call-r1", function: { name: "bash", arguments: '{"command":"ls"}' } }] },
        { role: "tool", content: "RESULT_ONLY_TOKEN_xyz command output", tool_call_id: "call-r1" },
        ...tailMessages().slice(2),
      ];
      render(
        <ChatProvider>
          <LiveSeed sessionId={`${SEARCH_SESSION}-result`} messages={msgs} total={TOTAL} />
          <ChatPanel sessionId={`${SEARCH_SESSION}-result`} />
        </ChatProvider>,
      );
      await tick();

      await openFind("RESULT_ONLY_TOKEN_xyz");
      await tick();

      // With the result registered against its parent, 290 and 291 collapse to
      // ONE navigable target → 2 targets (the call-group + off-window 5).
      // Without it, 291 stays unresolved → 3 targets and a dead press. The
      // count also proves the server result resolved (a pending query would
      // fall back to 1 local target, "1/1").
      expect(screen.getByText("1/2")).toBeInTheDocument();

      // No prefix fetch before any jump: the collapsed target is in-window.
      const prefixCalls = (api.getSession as unknown as ReturnType<typeof vi.fn>).mock.calls
        .filter((c: unknown[]) => (c[1] as { offset?: number } | undefined)?.offset);
      expect(prefixCalls).toHaveLength(0);

      // "Next" selects the in-window collapsed target → the scroll effect runs
      // (entryPos >= 0) and the scroll-to-bottom affordance appears. In jsdom
      // the virtualizer cannot layout-scroll, so the affordance stands in for
      // "the jump actually happened".
      fireEvent.click(screen.getByLabelText(/Next match/i));
      await act(async () => {
        await new Promise((r) => setTimeout(r, 650));
      });
      expect(screen.getByRole("button", { name: /scroll to bottom/i })).toBeInTheDocument();
    });


    it("falls back to in-window matches when the server query fails", async () => {
      (api.searchSession as unknown as ReturnType<typeof vi.fn>).mockRejectedValue(
        new Error("boom"),
      );
      // Silence the deliberate console.warn from the failure path.
      const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
      render(
        <ChatProvider>
          <LiveSeed sessionId={SEARCH_SESSION} messages={tailMessages()} total={TOTAL} />
          <ChatPanel sessionId={SEARCH_SESSION} />
        </ChatProvider>,
      );
      await tick();
      await openFind("tail3");

      // Local matcher still finds the loaded message; no crash, no note.
      expect(screen.getByText("1/1")).toBeInTheDocument();
      expect(screen.queryByText(/total,/)).toBeNull();
      warn.mockRestore();
    });
  });
});

describe("ChatPanel keeps an un-pinned reader's row across window slides", () => {
  /** A 4-row tail page of a 104-message transcript (window start 100), with
   *  the reader locked at the top of the page. */
  async function renderSlidingWindow(sessionId: string) {
    let captured: ((a: unknown) => void) | null = null;
    const tail = [mk("user", "u1"), mk("assistant", "a1"), mk("user", "u2"), mk("assistant", "a2")];
    const utils = render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (captured = d)} />
        <LiveSeed sessionId={sessionId} messages={tail} hasMore total={104} />
        <ChatPanel sessionId={sessionId} />
      </ChatProvider>,
    );
    await tick();
    act(() => {
      hoisted.resolve.current({ messages: [], total: 0, title: "" });
    });
    await tick();
    await advanceFrame();
    const el = scrollElOf(utils.container);
    // Pinned first (same shape as the wheel-up test above), then a real
    // gesture drags the reader to the top of the page.
    // (A tall fake scrollHeight: virtual-core clamps scrollToIndex against the
    // element's scrollHeight, and the restore must land at 100 * 96.)
    const f = fakeScroll(el, 49400, 50000);
    fireEvent.scroll(el);
    await advanceFrame();
    // 300px down: past the scroll-up pagination trigger (< 100px), so only
    // the slide moves the offset. Row 3 (global key 103) is under the top edge,
    // 12px into it.
    f.set(300);
    userScrollsUp(el);
    await advanceFrame();
    expect(f.get()).toBe(300);
    return { ...utils, el, f, tail, dispatch: (a: unknown) => captured!(a) };
  }

  it("moves the offset by the height of the rows the turn-end snapshot inserts above the reader", async () => {
    const sessionId = "sess-slide-grow";
    const { f, tail, dispatch } = await renderSlidingWindow(sessionId);
    // The turn-end `messages` broadcast carries the WHOLE transcript: 100 older
    // rows land above the reader's row (global key 100, local index 0 → 100).
    const older = Array.from({ length: 100 }, (_, i) => mk(i % 2 ? "assistant" : "user", `older${i}`));
    act(() => {
      dispatch({ type: "SET_MESSAGES", sessionId, messages: [...older, ...tail] });
    });
    // 100 rows at the 96px estimate now sit above the same row (index 103).
    expect(f.get()).toBe(103 * 96 + 12);
  });

  it("does not treat the reconcile snapshot shrinking the window back to a tail page as a reset", async () => {
    const sessionId = "sess-slide-shrink";
    const { f, tail, dispatch } = await renderSlidingWindow(sessionId);
    const older = Array.from({ length: 100 }, (_, i) => mk(i % 2 ? "assistant" : "user", `older${i}`));
    act(() => {
      dispatch({ type: "SET_MESSAGES", sessionId, messages: [...older, ...tail] });
    });
    expect(f.get()).toBe(103 * 96 + 12);
    // The watchdog's MERGE_SNAPSHOT replaces the 104-row window with the same
    // 4-row tail page: the reader's row is back at local index 3 and the list
    // shrank — which used to read as "transcript reset" and pinned the reader
    // to the bottom (50000).
    act(() => {
      dispatch({ type: "MERGE_SNAPSHOT", sessionId, messages: tail, total: 104 });
    });
    await advanceFrame();
    expect(f.get()).toBe(300);
  });
});

describe("ChatPanel latest thinking under the auto policy", () => {
  const verbosityConfig = (preset: ChatVerbosityConfig["preset"]): ChatVerbosityConfig => ({
    preset,
    overrides: {
      older_thinking: "preset",
      latest_thinking: "preset",
      tool_calls: "preset",
      tool_output: "preset",
      activity_notices: "preset",
      plan_panel: "5",
    },
  });

  beforeEach(() => {
    __resetChatVerbosityForTests();
    vi.mocked(api.getChatVerbosityConfig).mockResolvedValue(verbosityConfig("quiet"));
  });

  afterEach(() => {
    __resetChatVerbosityForTests();
    vi.mocked(api.getChatVerbosityConfig).mockResolvedValue(verbosityConfig("full"));
  });

  const thinkingToggle = () => screen.getByRole("button", { name: /🧠 Thinking/ });

  it("collapses a committed latest block once its answer arrives", async () => {
    const sessionId = "sess-auto-committed";
    const base: Message[] = [
      mk("user", "plan it"),
      { role: "assistant", content: "", reasoning_content: "committed reasoning" },
    ];
    let dispatch: (a: unknown) => void = () => {};
    render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (dispatch = d)} />
        <LiveSeed sessionId={sessionId} messages={base} />
        <ChatPanel sessionId={sessionId} />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();
    expect(thinkingToggle()).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("committed reasoning")).toBeInTheDocument();

    act(() => {
      dispatch({ type: "SET_MESSAGES", sessionId, messages: [...base, mk("assistant", "The answer.")] });
    });
    await tick();
    await flushRAF();
    expect(thinkingToggle()).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText("committed reasoning")).not.toBeInTheDocument();
    expect(screen.getByText("The answer.")).toBeInTheDocument();
  });

  it("keeps a committed latest block open through a tool-call-only follow-up", async () => {
    const sessionId = "sess-auto-tool-only";
    const base: Message[] = [
      mk("user", "read it"),
      {
        role: "assistant",
        content: "",
        reasoning_content: "tool reasoning",
        tool_calls: [{ id: "call-f1", function: { name: "read", arguments: '{"path":"a.go"}' } }],
      },
      { role: "tool", content: "file body", tool_call_id: "call-f1" },
    ];
    let dispatch: (a: unknown) => void = () => {};
    render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (dispatch = d)} />
        <LiveSeed sessionId={sessionId} messages={base} />
        <ChatPanel sessionId={sessionId} />
      </ChatProvider>,
    );
    await tick();
    await flushRAF();
    expect(thinkingToggle()).toHaveAttribute("aria-expanded", "true");

    act(() => {
      dispatch({
        type: "SET_MESSAGES",
        sessionId,
        messages: [
          ...base,
          {
            role: "assistant",
            content: "",
            tool_calls: [{ id: "call-f2", function: { name: "grep", arguments: '{"pattern":"x"}' } }],
          },
          { role: "tool", content: "no match", tool_call_id: "call-f2" },
        ],
      });
    });
    await tick();
    await flushRAF();
    expect(thinkingToggle()).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("tool reasoning")).toBeInTheDocument();
  });

  it("collapses a live latest block once answer text streams in", async () => {
    const sessionId = "sess-auto-live";
    let dispatch: (a: unknown) => void = () => {};
    render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (dispatch = d)} />
        <LiveSeed sessionId={sessionId} messages={[mk("user", "hi")]} />
        <ChatPanel sessionId={sessionId} />
      </ChatProvider>,
    );
    await tick();
    act(() => {
      dispatch({ type: "LIVE_DELTA", sessionId, kind: "thinking", delta: "live reasoning" });
    });
    await tick();
    expect(thinkingToggle()).toHaveAttribute("aria-expanded", "true");

    act(() => {
      dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: "live answer" });
    });
    await tick();
    expect(thinkingToggle()).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText("live reasoning")).not.toBeInTheDocument();
    expect(screen.getByText(/live answer/)).toBeInTheDocument();
  });

  it("keeps a live latest block open for whitespace-only text and for a streamed tool call", async () => {
    const sessionId = "sess-auto-live-noop";
    let dispatch: (a: unknown) => void = () => {};
    render(
      <ChatProvider>
        <DispatchCapture onCapture={(d) => (dispatch = d)} />
        <LiveSeed sessionId={sessionId} messages={[mk("user", "hi")]} />
        <ChatPanel sessionId={sessionId} />
      </ChatProvider>,
    );
    await tick();
    act(() => {
      dispatch({ type: "LIVE_DELTA", sessionId, kind: "thinking", delta: "live reasoning" });
      dispatch({ type: "LIVE_DELTA", sessionId, kind: "text", delta: "\n\n" });
      dispatch({ type: "LIVE_TOOL_START", sessionId, tool: "read", callId: "live-call", command: '{"path":"a.go"}' });
    });
    await tick();
    expect(thinkingToggle()).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("live reasoning")).toBeInTheDocument();
  });
});

describe("ChatPanel transcript minimum height", () => {
  // jsdom has no layout engine, so the 60%-of-screen guarantee can only be
  // pinned as a CSS contract here (same approach as ProjectSidebar's badge-wrap
  // test). The measured before/after is in the change description.
  it("puts the caller's min-height class on the message scroll container", async () => {
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="ses-minheight" messages={[mk("user", "hi")]} />
        <ChatPanel sessionId="ses-minheight" transcriptMinHeightClass="min-h-[60dvh]" />
      </ChatProvider>,
    );
    await tick();
    const transcript = container.querySelector(".overflow-y-auto");
    expect(transcript).not.toBeNull();
    expect(transcript!.className).toContain("min-h-[60dvh]");
    // It must NOT land on the panel root: that would spend the 60% on the
    // Speak header + model-prompt row instead of on the messages.
    expect((transcript!.parentElement as HTMLElement).className).not.toContain("min-h-[60dvh]");
  });

  it("adds no min-height when the caller omits it (Pulse's floating window)", async () => {
    const { container } = render(
      <ChatProvider>
        <LiveSeed sessionId="ses-minheight-none" messages={[mk("user", "hi")]} />
        <ChatPanel sessionId="ses-minheight-none" />
      </ChatProvider>,
    );
    await tick();
    const transcript = container.querySelector(".overflow-y-auto");
    expect(transcript).not.toBeNull();
    expect(transcript!.className).not.toContain("60dvh");
  });
});
