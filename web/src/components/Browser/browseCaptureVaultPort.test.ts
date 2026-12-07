// The private login channel between the capture bundle and the SPA: the bundle
// accepts exactly one ocode:browse:vault-port from the SPA window at the SPA
// origin, sends captured logins only on that port, and stops the accepted event
// before page listeners run. Same jsdom harness as browseCaptureVault.test.ts.
// Order matters within this file: the first case runs before any port exists.
import { describe, it, expect, beforeAll, afterAll, beforeEach, afterEach, vi } from "vitest";
import captureBundle from "../../../../internal/browse/capture.js?raw";

const STATE = "side:chat:abc";
const SPA = window.location.origin;
const PARENT_DESC = Object.getOwnPropertyDescriptor(window, "parent");
const TOP_DESC = Object.getOwnPropertyDescriptor(window, "top");

interface Posted {
  type: string;
  [key: string]: unknown;
}

let posts: Posted[] = [];

function fakeWindow(): Window {
  return {
    postMessage: (msg: Posted) => {
      posts.push(msg);
    },
  } as unknown as Window;
}

const SPA_WINDOW = fakeWindow();

function embedIn(parent: Window, top: Window): void {
  Object.defineProperty(window, "parent", { configurable: true, get: () => parent });
  Object.defineProperty(window, "top", { configurable: true, get: () => top });
}

function sendToCapture(
  data: Record<string, unknown>,
  opts: { origin?: string; source?: Window | null; ports?: MessagePort[] } = {},
): void {
  window.dispatchEvent(
    new MessageEvent("message", {
      data,
      origin: opts.origin ?? SPA,
      source: opts.source === undefined ? SPA_WINDOW : opts.source,
      ports: opts.ports ?? [],
    }),
  );
}

// A user's own event (see browseCaptureVault.test.ts): the capture listeners
// ignore untrusted events, so the test marks the submit as the browser would.
function trusted<E extends Event>(ev: E): E {
  const key = Object.getOwnPropertySymbols(ev).find((s) => s.toString() === "Symbol(impl)");
  if (!key) throw new Error("jsdom event impl not found; cannot mark the event trusted");
  const impl = (ev as unknown as Record<symbol, object>)[key];
  Object.defineProperty(impl, "isTrusted", { configurable: true, get: () => true, set: () => {} });
  return ev;
}

function mountFormLogin(): void {
  document.body.innerHTML = `
    <form id="login">
      <input type="password" id="pw">
      <input type="text" id="user">
    </form>`;
}

function submitLogin(username: string, password: string): void {
  mountFormLogin();
  (document.getElementById("user") as HTMLInputElement).value = username;
  (document.getElementById("pw") as HTMLInputElement).value = password;
  document.getElementById("login")!.dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
}

function vaultPortMessage(): Record<string, unknown> {
  return { type: "ocode:browse:vault-port", stateKey: STATE };
}

// A channel whose port1 records what arrives on it. MessagePort delivery is a
// task, so reads wait for a turn of the event loop.
const channels: MessageChannel[] = [];
function newChannel(): { port2: MessagePort; received: Posted[] } {
  const channel = new MessageChannel();
  channels.push(channel);
  const received: Posted[] = [];
  channel.port1.onmessage = (e: MessageEvent) => {
    received.push(e.data as Posted);
  };
  return { port2: channel.port2, received };
}
async function settle(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 10));
}

beforeAll(() => {
  // The bundle reads the served route once, at evaluation: boot on a bank page.
  window.history.replaceState(null, "", "/b/side:chat:abc/https/bank.example/login");
  (window as unknown as { __OCODE_BROWSE__: { stateKey: string; spaOrigin: string } }).__OCODE_BROWSE__ = {
    stateKey: STATE,
    spaOrigin: SPA,
  };
  (0, eval)(captureBundle);
});

afterAll(() => {
  for (const channel of channels) {
    channel.port1.close();
    channel.port2.close();
  }
});

beforeEach(() => {
  posts = [];
  embedIn(SPA_WINDOW, SPA_WINDOW);
  document.body.innerHTML = "";
});

afterEach(() => {
  vi.restoreAllMocks();
  if (PARENT_DESC) Object.defineProperty(window, "parent", PARENT_DESC);
  if (TOP_DESC) Object.defineProperty(window, "top", TOP_DESC);
});

describe("private login port", () => {
  // Runs first: the bundle keeps the first accepted port for the file, so a
  // capture is held only while no valid port has arrived.
  it("ignores bad vault-ports, holds a capture until a valid port arrives, then delivers it once", async () => {
    submitLogin("held", "held-pass");

    const wrongOrigin = newChannel();
    sendToCapture(vaultPortMessage(), { origin: "https://evil.example", ports: [wrongOrigin.port2] });
    const wrongSource = newChannel();
    sendToCapture(vaultPortMessage(), { source: fakeWindow(), ports: [wrongSource.port2] });
    const wrongState = newChannel();
    sendToCapture({ type: "ocode:browse:vault-port", stateKey: "side:chat:other" }, { ports: [wrongState.port2] });
    const twoPorts = newChannel();
    const twoPortsExtra = newChannel();
    sendToCapture(vaultPortMessage(), { ports: [twoPorts.port2, twoPortsExtra.port2] });
    await settle();
    expect(wrongOrigin.received).toHaveLength(0);
    expect(wrongSource.received).toHaveLength(0);
    expect(wrongState.received).toHaveLength(0);
    expect(twoPorts.received).toHaveLength(0);
    expect(twoPortsExtra.received).toHaveLength(0);

    const valid = newChannel();
    sendToCapture(vaultPortMessage(), { ports: [valid.port2] });
    await settle();
    expect(valid.received).toEqual([
      { type: "ocode:browse:credentials-captured", stateKey: STATE, site: "https://bank.example", username: "held", password: "held-pass" },
    ]);
    expect(wrongOrigin.received).toHaveLength(0);
    expect(wrongSource.received).toHaveLength(0);

    submitLogin("later", "later-pass");
    await settle();
    expect(valid.received).toHaveLength(2);
    expect(valid.received[1]).toEqual({
      type: "ocode:browse:credentials-captured",
      stateKey: STATE,
      site: "https://bank.example",
      username: "later",
      password: "later-pass",
    });
  });

  it("does not hand an accepted vault-port to a page listener registered after bootstrap", async () => {
    const pageListener = vi.fn();
    window.addEventListener("message", pageListener);
    try {
      // Sanity: the page listener does hear an ordinary message on this window.
      sendToCapture({ type: "ocode:browse:unknown", stateKey: STATE });
      expect(pageListener).toHaveBeenCalledTimes(1);

      pageListener.mockClear();
      const port = newChannel();
      sendToCapture(vaultPortMessage(), { ports: [port.port2] });
      expect(pageListener).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener("message", pageListener);
    }
  });

  it("sends a capture on the port, never through window.parent.postMessage", async () => {
    const port = newChannel();
    sendToCapture(vaultPortMessage(), { ports: [port.port2] });
    submitLogin("port-user", "port-pass");
    await settle();
    expect(port.received).toEqual([
      { type: "ocode:browse:credentials-captured", stateKey: STATE, site: "https://bank.example", username: "port-user", password: "port-pass" },
    ]);
    expect(posts.filter((m) => m.type === "ocode:browse:credentials-captured")).toHaveLength(0);
  });

  it("keeps sending on the port after MessagePort.prototype.postMessage is patched, because the bundle saved the original", async () => {
    const port = newChannel();
    sendToCapture(vaultPortMessage(), { ports: [port.port2] });
    const spy = vi.spyOn(MessagePort.prototype, "postMessage");
    submitLogin("patched-user", "patched-pass");
    await settle();
    expect(port.received).toEqual([
      { type: "ocode:browse:credentials-captured", stateKey: STATE, site: "https://bank.example", username: "patched-user", password: "patched-pass" },
    ]);
    expect(spy).not.toHaveBeenCalled();
  });
});
