// Login-autofill messages reach the panel only through the same trusted-origin
// and stateKey gate as every other capture message. A captured password is never
// routed to the console or network stores.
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
    onCredentialsCaptured: vi.fn(),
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

  it("passes username and password from credentials-captured, coerced to strings", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, username: "alice", password: "s3cret" });
    expect(handlers.onCredentialsCaptured).toHaveBeenCalledWith(STATE_KEY, { username: "alice", password: "s3cret" });
  });

  it("treats a missing username as empty but keeps the capture", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, password: "pw" });
    expect(handlers.onCredentialsCaptured).toHaveBeenCalledWith(STATE_KEY, { username: "", password: "pw" });
  });

  it("drops a capture with an empty or missing password", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, username: "alice", password: "" });
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, username: "alice" });
    expect(handlers.onCredentialsCaptured).not.toHaveBeenCalled();
  });

  it("drops both messages for another stateKey", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:request-fill", stateKey: "side:other:zzz" });
    post({ type: "ocode:browse:credentials-captured", stateKey: "side:other:zzz", username: "a", password: "b" });
    expect(handlers.onRequestFill).not.toHaveBeenCalled();
    expect(handlers.onCredentialsCaptured).not.toHaveBeenCalled();
  });

  it("drops both messages from a foreign origin", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:request-fill", stateKey: STATE_KEY }, "http://evil.test");
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, username: "a", password: "b" }, "http://evil.test");
    expect(handlers.onRequestFill).not.toHaveBeenCalled();
    expect(handlers.onCredentialsCaptured).not.toHaveBeenCalled();
  });

  it("drops both messages from a frame that is not the iframe", () => {
    const { handlers, post } = setup();
    const other = { name: "other-frame" };
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, username: "a", password: "b" }, ORIGIN, other);
    expect(handlers.onCredentialsCaptured).not.toHaveBeenCalled();
  });

  it("never routes a captured login into the console or network stores", () => {
    const { handlers, post } = setup();
    post({ type: "ocode:browse:credentials-captured", stateKey: STATE_KEY, username: "alice", password: "s3cret" });
    post({ type: "ocode:browse:request-fill", stateKey: STATE_KEY });
    expect(handlers.pushConsole).not.toHaveBeenCalled();
    expect(handlers.pushNetwork).not.toHaveBeenCalled();
    expect(handlers.pushResponseBody).not.toHaveBeenCalled();
  });
});
