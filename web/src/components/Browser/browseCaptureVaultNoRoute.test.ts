// Prefix-mode site pinning when the served route is unknown: the bundle reads the
// route once at bootstrap, finds no site (bootSite ""), so it refuses every fill
// and reports captured logins with no site, which the SPA does not offer for saving.
// Same jsdom harness as browseCaptureVaultBoot.test.ts. A separate file because the
// bundle is evaluated once per file, so the boot route is fixed here.
import { describe, it, expect, beforeAll, beforeEach, afterEach, vi } from "vitest";
import captureBundle from "../../../../internal/browse/capture.js?raw";

const STATE = "side:chat:abc";
const SPA = window.location.origin;
const PARENT_DESC = Object.getOwnPropertyDescriptor(window, "parent");
const TOP_DESC = Object.getOwnPropertyDescriptor(window, "top");
const BOOT_PAGE = "/not-a-route";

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

function sendToCapture(data: Record<string, unknown>, ports: MessagePort[] = []): void {
  window.dispatchEvent(new MessageEvent("message", { data, origin: SPA, source: SPA_WINDOW, ports }));
}

function fillMessage(origin: string): Record<string, unknown> {
  return { type: "ocode:browse:fill-credentials", stateKey: STATE, username: "alice", password: "correct-horse", origin };
}

function mountFormLogin(): void {
  document.body.innerHTML = `
    <form id="login">
      <input type="password" id="pw">
      <input type="text" id="user">
    </form>`;
}

function byId<T extends HTMLElement>(id: string): T {
  const el = document.getElementById(id);
  if (!el) throw new Error(`missing #${id}`);
  return el as T;
}

// A user's own event (see browseCaptureVault.test.ts): the capture listeners ignore untrusted events.
function trusted<E extends Event>(ev: E): E {
  const key = Object.getOwnPropertySymbols(ev).find((s) => s.toString() === "Symbol(impl)");
  if (!key) throw new Error("jsdom event impl not found; cannot mark the event trusted");
  const impl = (ev as unknown as Record<symbol, object>)[key];
  Object.defineProperty(impl, "isTrusted", { configurable: true, get: () => true, set: () => {} });
  return ev;
}

let loginPort1: MessagePort | null = null;
let loginRecv: Posted[] = [];
function handOverLoginPort(): void {
  loginPort1?.close();
  const channel = new MessageChannel();
  channel.port1.onmessage = (e: MessageEvent) => {
    loginRecv.push(e.data as Posted);
  };
  loginPort1 = channel.port1;
  sendToCapture({ type: "ocode:browse:vault-port", stateKey: STATE }, [channel.port2]);
}

async function capturedLogins(): Promise<Posted[]> {
  await new Promise((resolve) => setTimeout(resolve, 10));
  return loginRecv;
}

beforeAll(() => {
  window.history.replaceState(null, "", BOOT_PAGE);
  (window as unknown as { __OCODE_BROWSE__: { stateKey: string; spaOrigin: string } }).__OCODE_BROWSE__ = {
    stateKey: STATE,
    spaOrigin: SPA,
  };
  (0, eval)(captureBundle);
});

beforeEach(() => {
  window.history.replaceState(null, "", BOOT_PAGE);
  posts = [];
  loginRecv = [];
  embedIn(SPA_WINDOW, SPA_WINDOW);
  handOverLoginPort();
  document.body.innerHTML = "";
});

afterEach(() => {
  loginPort1?.close();
  loginPort1 = null;
  vi.restoreAllMocks();
  if (PARENT_DESC) Object.defineProperty(window, "parent", PARENT_DESC);
  if (TOP_DESC) Object.defineProperty(window, "top", TOP_DESC);
});

describe("prefix mode with no known served route", () => {
  it("refuses a fill for any origin", () => {
    mountFormLogin();
    sendToCapture(fillMessage("https://bank.example"));
    sendToCapture(fillMessage("http://localhost:3000"));
    expect(byId<HTMLInputElement>("pw").value).toBe("");
    expect(byId<HTMLInputElement>("user").value).toBe("");
  });

  it("sends a capture with an empty site", async () => {
    mountFormLogin();
    byId<HTMLInputElement>("user").value = "gina";
    byId<HTMLInputElement>("pw").value = "gina-horse";
    byId<HTMLFormElement>("login").dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    expect(await capturedLogins()).toEqual([
      { type: "ocode:browse:credentials-captured", stateKey: STATE, site: "", username: "gina", password: "gina-horse" },
    ]);
  });
});
