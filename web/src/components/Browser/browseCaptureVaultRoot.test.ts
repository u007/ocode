// Login fill in ROOT mode: the page is served from its own per-tab origin, so the
// site the frame shows is the bound upstream (scheme + host with port). Same
// jsdom harness as browseCaptureVault.test.ts; a separate file because the bundle
// reads its mode once, at evaluation.
import { describe, it, expect, beforeAll, beforeEach, afterEach, vi } from "vitest";
import captureBundle from "../../../../internal/browse/capture.js?raw";

const STATE = "tab:abc";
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

function sendFill(origin: string | undefined): void {
  window.dispatchEvent(
    new MessageEvent("message", {
      data: { type: "ocode:browse:fill-credentials", stateKey: STATE, username: "alice", password: "root-pass", origin },
      origin: SPA,
      source: SPA_WINDOW,
    }),
  );
}

function mountFormLogin(): void {
  document.body.innerHTML = `
    <form id="login">
      <input type="password" id="pw">
      <input type="text" id="user">
    </form>`;
}

function passwordValue(): string {
  return (document.getElementById("pw") as HTMLInputElement).value;
}

beforeAll(() => {
  (window as unknown as { __OCODE_BROWSE__: Record<string, unknown> }).__OCODE_BROWSE__ = {
    stateKey: STATE,
    spaOrigin: SPA,
    rootMode: true,
    scheme: "https",
    host: "bank.example:8443",
  };
  (0, eval)(captureBundle);
});

beforeEach(() => {
  posts = [];
  embedIn(SPA_WINDOW, SPA_WINDOW);
  document.body.innerHTML = "";
  mountFormLogin();
});

afterEach(() => {
  vi.restoreAllMocks();
  if (PARENT_DESC) Object.defineProperty(window, "parent", PARENT_DESC);
  if (TOP_DESC) Object.defineProperty(window, "top", TOP_DESC);
});

describe("root-mode fill site check", () => {
  it("fills when the claimed origin is the bound upstream's site, port included", () => {
    sendFill("https://bank.example:8443");
    expect(passwordValue()).toBe("root-pass");
  });

  it("refuses a claimed origin that is the same host on another port", () => {
    sendFill("https://bank.example");
    expect(passwordValue()).toBe("");
  });

  it("refuses a claimed origin on another host", () => {
    sendFill("https://evil.example:8443");
    expect(passwordValue()).toBe("");
  });

  it("refuses a fill with no origin", () => {
    sendFill(undefined);
    expect(passwordValue()).toBe("");
  });
});
