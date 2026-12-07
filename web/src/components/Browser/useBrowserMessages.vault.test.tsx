// Login-autofill messages reach the panel only through the same trusted-origin
// and stateKey gate as every other capture message. A captured login never comes
// over a window message at all: it arrives on the panel's private port (see
// BrowserPanel.test.tsx), so a forged window message is ignored.
import { describe, it, expect, beforeEach, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { useBrowserMessages } from "./useBrowserMessages";

const ORIGIN = "http://browse.test:5001";
const STATE_KEY = "side:chat:abc" as const;
const BASE = "/browse";

function setup() {
  const frame = { name: "iframe" } as unknown as Window;
  const handlers = {
    pushConsole: vi.fn(),
    pushNetwork: vi.fn(),
    pushResponseBody: vi.fn(),
    fillNetworkStatus: vi.fn(),
    onRequestFill: vi.fn(),
  };
  renderHook(() =>
    useBrowserMessages(
      STATE_KEY,
      BASE,
      {
        originRef: { current: ORIGIN },
        frameRef: { current: { contentWindow: frame } as unknown as HTMLIFrameElement },
      },
      handlers,
    ),
  );
  const post = (data: Record<string, unknown>, origin = ORIGIN, source: unknown = frame) =>
    act(() => {
      window.dispatchEvent(new MessageEvent("message", { data, origin, source: source as MessageEventSource }));
    });
  return { handlers, post, frame };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("useBrowserMessages login autofill", () => {
  it("passes request-fill to its handler with the stateKey", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:request-fill", stateKey: STATE_KEY });
    expect(handlers.onRequestFill).toHaveBeenCalledWith(STATE_KEY);
  });

  it("ignores a forged credentials-captured window message, even from the iframe with the right origin and stateKey", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, username: "alice", password: "s3cret" });
    expect(handlers.onRequestFill).not.toHaveBeenCalled();
    expect(handlers.pushConsole).not.toHaveBeenCalled();
    expect(handlers.pushNetwork).not.toHaveBeenCalled();
    expect(handlers.pushResponseBody).not.toHaveBeenCalled();
  });

  it("drops request-fill for another stateKey", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:request-fill", stateKey: "side:other:zzz" });
    expect(handlers.onRequestFill).not.toHaveBeenCalled();
  });

  it("drops request-fill from a foreign origin", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:request-fill", stateKey: STATE_KEY }, "http://evil.test");
    expect(handlers.onRequestFill).not.toHaveBeenCalled();
  });

  it("drops request-fill from a frame that is not the iframe", () => {
    const { handlers, post } = setup();
    const other = { name: "other-frame" };
    post({ type: "ocode:browse:request-fill", stateKey: STATE_KEY }, ORIGIN, other);
    expect(handlers.onRequestFill).not.toHaveBeenCalled();
  });
});
