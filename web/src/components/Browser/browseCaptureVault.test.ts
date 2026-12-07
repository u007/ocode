// Login autofill in the embedded-browser capture bundle: detection, the in-field
// key icon, the fill receiver, capture-on-submit, the postData redaction, and
// the icon's exclusion from the inspector tree. Same jsdom harness as
// browseCapture.smoke.test.ts: the real internal/browse/capture.js is evaluated
// once per file, so its listeners are registered once and the state they keep
// (the icon host, the capture dedupe window) is shared across the cases below.
import { describe, it, expect, beforeAll, afterAll, beforeEach, afterEach, vi } from "vitest";
import captureBundle from "../../../../internal/browse/capture.js?raw";

const STATE = "side:chat:abc";
const SPA = window.location.origin;
const PARENT_DESC = Object.getOwnPropertyDescriptor(window, "parent");
const TOP_DESC = Object.getOwnPropertyDescriptor(window, "top");
const originalAttachShadow = Element.prototype.attachShadow;
const shadowRootOf = new WeakMap<Element, ShadowRoot>();

interface Posted {
  type: string;
  [key: string]: unknown;
}

// Everything the bundle posts to the window it is embedded in (window.parent).
let posts: Posted[] = [];

// A stand-in window whose postMessage records into `posts`. Used as the SPA
// window the page document is embedded in, and as a nested sub-frame's parent.
function fakeWindow(): Window {
  return {
    postMessage: (msg: Posted) => {
      posts.push(msg);
    },
  } as unknown as Window;
}

// The SPA window. The bundle posts through window.parent, and fills must come
// from it (the receiver checks e.source === window.parent).
const SPA_WINDOW = fakeWindow();

// Makes this document look framed: window.parent and window.top are the given
// windows. jsdom's default (parent === top === window) is "not framed".
function embedIn(parent: Window, top: Window): void {
  Object.defineProperty(window, "parent", { configurable: true, get: () => parent });
  Object.defineProperty(window, "top", { configurable: true, get: () => top });
}

function posted(type: string): Posted[] {
  return posts.filter((m) => m.type === type);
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

// The page is served under the prefix-mode route for this site, so the bundle
// derives the site the page is on from the pathname (originalURL()).
const BANK_PAGE = "/b/side:chat:abc/https/bank.example/login";
const BANK_ORIGIN = "https://bank.example";

function fillMessage(username: string, password: string, stateKey = STATE, origin: string | undefined = BANK_ORIGIN): Record<string, unknown> {
  return { type: "ocode:browse:fill-credentials", stateKey, username, password, origin };
}

// The login port the SPA hands this frame on each load. Captures arrive on
// port1; MessagePort delivery is a task, so reads go through capturedLogins().
let loginPort1: MessagePort | null = null;
let loginRecv: Posted[] = [];
function handOverLoginPort(): void {
  loginPort1?.close();
  const channel = new MessageChannel();
  channel.port1.onmessage = (e: MessageEvent) => {
    loginRecv.push(e.data as Posted);
  };
  loginPort1 = channel.port1;
  sendToCapture({ type: "ocode:browse:vault-port", stateKey: STATE }, { ports: [channel.port2] });
}
async function capturedLogins(): Promise<Posted[]> {
  await new Promise((resolve) => setTimeout(resolve, 10));
  return loginRecv;
}

function byId<T extends HTMLElement>(id: string): T {
  const el = document.getElementById(id);
  if (!el) throw new Error(`missing #${id}`);
  return el as T;
}

// A user's own event. jsdom builds what a test dispatches as untrusted, which is
// what page script produces, and the capture listeners ignore untrusted events.
// Marking the event trusted stands in for the browser's own dispatch. The
// wrapper's isTrusted is a non-configurable getter over the impl object (kept
// under the wrapper's Symbol(impl) key). jsdom's dispatchEvent writes false to
// that impl field before it dispatches, so the impl's field is replaced with an
// accessor that ignores that write and reads true. Test-only; the capture
// script's isTrusted check is unchanged.
function trusted<E extends Event>(ev: E): E {
  const key = Object.getOwnPropertySymbols(ev).find((s) => s.toString() === "Symbol(impl)");
  if (!key) throw new Error("jsdom event impl not found; cannot mark the event trusted");
  const impl = (ev as unknown as Record<symbol, object>)[key];
  Object.defineProperty(impl, "isTrusted", { configurable: true, get: () => true, set: () => {} });
  return ev;
}

// <form> with the username field after the password, so a "first text input in
// the form" rule and a "closest preceding text input" rule pick different fields.
function mountFormLogin(): void {
  document.body.innerHTML = `
    <input type="text" id="before">
    <form id="login">
      <input type="password" id="pw">
      <input type="text" id="user">
    </form>`;
}

// A fetch the test resolves by hand. The bundle wraps whatever window.fetch is
// at evaluation time, so this stands in for the page's network.
let settleFetch: ((res: unknown) => void) | null = null;
const fetchStub = () =>
  new Promise((resolve) => {
    settleFetch = resolve;
  });

beforeAll(() => {
  Element.prototype.attachShadow = function (this: Element, init: ShadowRootInit): ShadowRoot {
    const root = originalAttachShadow.call(this, init);
    shadowRootOf.set(this, root);
    return root;
  };
  // jsdom has no sendBeacon; the bundle wraps it only when it exists. Stubbed
  // so the redaction case can drive the postData path synchronously.
  Object.defineProperty(navigator, "sendBeacon", { configurable: true, writable: true, value: () => true });
  window.fetch = fetchStub as unknown as typeof window.fetch;
  // The bundle reads the served route once, at evaluation: boot on the bank page.
  window.history.replaceState(null, "", BANK_PAGE);
  (window as unknown as { __OCODE_BROWSE__: { stateKey: string; spaOrigin: string } }).__OCODE_BROWSE__ = {
    stateKey: STATE,
    spaOrigin: SPA,
  };
  (0, eval)(captureBundle);
});

afterAll(() => {
  Element.prototype.attachShadow = originalAttachShadow;
  delete (navigator as unknown as { sendBeacon?: unknown }).sendBeacon;
});

beforeEach(() => {
  window.history.replaceState(null, "", BANK_PAGE);
  posts = [];
  loginRecv = [];
  // The default is the embedded case: this page document is a direct child of
  // the SPA. The not-framed and nested cases override it explicitly.
  embedIn(SPA_WINDOW, SPA_WINDOW);
  handOverLoginPort();
  const active = document.activeElement as HTMLElement | null;
  if (active && active !== document.body) active.blur();
  document.body.innerHTML = "";
});

afterEach(() => {
  loginPort1?.close();
  loginPort1 = null;
  vi.restoreAllMocks();
  if (PARENT_DESC) Object.defineProperty(window, "parent", PARENT_DESC);
  if (TOP_DESC) Object.defineProperty(window, "top", TOP_DESC);
});

describe("login detection", () => {
  it("picks the username field inside the password's form, not the nearest preceding input", async () => {
    mountFormLogin();
    byId<HTMLInputElement>("user").value = "alice";
    byId<HTMLInputElement>("before").value = "not-this-one";
    byId<HTMLInputElement>("pw").value = "correct-horse";
    byId<HTMLFormElement>("login").dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    const captured = await capturedLogins();
    expect(captured).toHaveLength(1);
    expect(captured[0].username).toBe("alice");
  });

  it("falls back to the nearest preceding text input in document order for a formless login", async () => {
    document.body.innerHTML = `
      <input type="email" id="mail" value="bob@example.com">
      <input type="password" id="pw" value="formless-pass">
      <button id="go">Sign in</button>`;
    byId<HTMLButtonElement>("go").dispatchEvent(trusted(new MouseEvent("click", { bubbles: true, cancelable: true })));
    const captured = await capturedLogins();
    expect(captured).toHaveLength(1);
    expect(captured[0].username).toBe("bob@example.com");
    expect(captured[0].password).toBe("formless-pass");
  });
});

describe("in-field key icon", () => {
  it("posts only {type, stateKey} when the icon is clicked", () => {
    mountFormLogin();
    byId<HTMLInputElement>("pw").focus();
    const host = document.querySelector("[data-ocode-autofill]");
    expect(host).not.toBeNull();
    const root = host ? shadowRootOf.get(host) : undefined;
    const button = root?.querySelector("button");
    expect(button).toBeTruthy();
    button?.dispatchEvent(trusted(new MouseEvent("click", { bubbles: true, cancelable: true })));
    expect(posts.filter((m) => m.type === "ocode:browse:request-fill")).toEqual([
      { type: "ocode:browse:request-fill", stateKey: STATE },
    ]);
  });

  it("ignores a click the page script dispatches on the icon", () => {
    mountFormLogin();
    byId<HTMLInputElement>("pw").focus();
    const host = document.querySelector("[data-ocode-autofill]");
    const button = host ? shadowRootOf.get(host)?.querySelector("button") : undefined;
    expect(button).toBeTruthy();
    // click() is an untrusted dispatch, as is a synthetic MouseEvent.
    button?.click();
    button?.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    expect(posts.filter((m) => m.type === "ocode:browse:request-fill")).toHaveLength(0);
  });

  it("is excluded from the inspector tree", () => {
    mountFormLogin();
    byId<HTMLInputElement>("pw").focus();
    expect(document.querySelector("[data-ocode-autofill]")).not.toBeNull();
    sendToCapture({ type: "ocode:browse:inspector-tree", stateKey: STATE, requestId: "r1" });
    const tree = posted("ocode:browse:inspector-tree");
    expect(tree).toHaveLength(1);
    const json = JSON.stringify(tree[0].root);
    // The tree still walks the page, so the login form is present...
    expect(json).toContain('"tag":"form"');
    // ...but not the icon host.
    expect(json).not.toContain("data-ocode-autofill");
  });
});

describe("fill receiver", () => {
  it("ignores a message from the wrong origin", () => {
    mountFormLogin();
    sendToCapture(fillMessage("mallory", "evil-pass"), { origin: "https://evil.example" });
    expect(byId<HTMLInputElement>("pw").value).toBe("");
    expect(byId<HTMLInputElement>("user").value).toBe("");
  });

  it("ignores a message for a different stateKey", () => {
    mountFormLogin();
    sendToCapture(fillMessage("mallory", "evil-pass", "side:chat:other"));
    expect(byId<HTMLInputElement>("pw").value).toBe("");
  });

  it("ignores a message whose source is not the parent window", () => {
    mountFormLogin();
    sendToCapture(fillMessage("mallory", "evil-pass"), { source: null });
    expect(byId<HTMLInputElement>("pw").value).toBe("");
  });

  it("ignores a fill in a sub-frame nested inside the page (parent is not the top SPA window)", () => {
    mountFormLogin();
    // This document's parent is the page, and the top is the SPA. The source
    // check passes (source === parent), so only the frame check can reject it.
    const pageDocument = fakeWindow();
    embedIn(pageDocument, SPA_WINDOW);
    sendToCapture(fillMessage("mallory", "evil-pass"), { source: pageDocument });
    expect(byId<HTMLInputElement>("pw").value).toBe("");
    expect(byId<HTMLInputElement>("user").value).toBe("");
  });

  it("refuses a fill with no origin", () => {
    mountFormLogin();
    sendToCapture({ type: "ocode:browse:fill-credentials", stateKey: STATE, username: "alice", password: "correct-horse" });
    expect(byId<HTMLInputElement>("pw").value).toBe("");
    expect(byId<HTMLInputElement>("user").value).toBe("");
  });

  it("refuses a fill for another site's origin, though the browse origin matches (prefix mode)", () => {
    // The real attack: every site is served from the same browse origin, and the
    // served route names the site the frame is on. A picker for another site must not fill here.
    mountFormLogin();
    sendToCapture(fillMessage("alice", "correct-horse", STATE, "https://evil.example"));
    expect(byId<HTMLInputElement>("pw").value).toBe("");
    expect(byId<HTMLInputElement>("user").value).toBe("");
  });

  it("normalizes the claimed origin's host case and default port", () => {
    mountFormLogin();
    sendToCapture(fillMessage("alice", "correct-horse", STATE, "https://BANK.example:443"));
    expect(byId<HTMLInputElement>("pw").value).toBe("correct-horse");
  });

  it("sets both fields and fires bubbling input and change events", () => {
    mountFormLogin();
    const user = byId<HTMLInputElement>("user");
    const pw = byId<HTMLInputElement>("pw");
    const events: string[] = [];
    for (const el of [user, pw]) {
      el.addEventListener("input", () => events.push(`${el.id}:input`));
      el.addEventListener("change", () => events.push(`${el.id}:change`));
    }
    sendToCapture(fillMessage("alice", "correct-horse"));
    expect(user.value).toBe("alice");
    expect(pw.value).toBe("correct-horse");
    expect(events.sort()).toEqual(["pw:change", "pw:input", "user:change", "user:input"]);
  });
});

describe("site pinned at bootstrap (prefix mode)", () => {
  // The page pushState's its own URL to another site's /b/ route. The bootstrap
  // site (the route the server served, BANK_ORIGIN here) must not follow it.
  function pushToOtherSite(): void {
    window.history.pushState(null, "", "/b/side:chat:abc/https/evil.example/login");
  }

  it("refuses a fill for the other site after the page pushState'd to that site's route", () => {
    pushToOtherSite();
    mountFormLogin();
    sendToCapture(fillMessage("alice", "correct-horse", STATE, "https://evil.example"));
    expect(byId<HTMLInputElement>("pw").value).toBe("");
    expect(byId<HTMLInputElement>("user").value).toBe("");
  });

  it("still fills the original site after the page pushState'd away from it", () => {
    pushToOtherSite();
    mountFormLogin();
    sendToCapture(fillMessage("alice", "correct-horse", STATE, BANK_ORIGIN));
    expect(byId<HTMLInputElement>("pw").value).toBe("correct-horse");
    expect(byId<HTMLInputElement>("user").value).toBe("alice");
  });

  it("refuses a foreign claim after the page replaces window.URL with one that parses everything to the boot site", () => {
    // The bundle parses claims with the URL constructor it saved at bootstrap, so a
    // replacement the page installs afterwards cannot make a foreign origin match.
    const realURL = window.URL;
    class FakeURL {
      origin = BANK_ORIGIN;
    }
    window.URL = FakeURL as unknown as typeof URL;
    try {
      mountFormLogin();
      sendToCapture(fillMessage("alice", "correct-horse", STATE, "https://evil.example"));
      expect(byId<HTMLInputElement>("pw").value).toBe("");
      expect(byId<HTMLInputElement>("user").value).toBe("");
    } finally {
      window.URL = realURL;
    }
  });

  it("names the bootstrap site, not the live route, in a capture made after pushState", async () => {
    pushToOtherSite();
    mountFormLogin();
    // Its own pair: the capture dedupe window is shared across this file.
    byId<HTMLInputElement>("user").value = "erin";
    byId<HTMLInputElement>("pw").value = "erin-horse";
    byId<HTMLFormElement>("login").dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    expect(await capturedLogins()).toEqual([
      { type: "ocode:browse:credentials-captured", stateKey: STATE, site: BANK_ORIGIN, username: "erin", password: "erin-horse" },
    ]);
  });
});

describe("capture on submit", () => {
  it("sends credentials-captured with the bootstrap site, username and password (plus stateKey) on the login port", async () => {
    mountFormLogin();
    // Credentials unlike the earlier cases: the capture dedupe window is shared
    // across this file, so a repeated pair inside 5 s would be suppressed.
    byId<HTMLInputElement>("user").value = "dana";
    byId<HTMLInputElement>("pw").value = "dana-horse";
    byId<HTMLFormElement>("login").dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    expect(await capturedLogins()).toEqual([
      { type: "ocode:browse:credentials-captured", stateKey: STATE, site: BANK_ORIGIN, username: "dana", password: "dana-horse" },
    ]);
    expect(posted("ocode:browse:credentials-captured")).toHaveLength(0);
  });

  it("does not post on a bare input or change event", async () => {
    mountFormLogin();
    const pw = byId<HTMLInputElement>("pw");
    const user = byId<HTMLInputElement>("user");
    user.value = "alice";
    pw.value = "half-typed";
    pw.dispatchEvent(new Event("input", { bubbles: true }));
    pw.dispatchEvent(new Event("change", { bubbles: true }));
    user.dispatchEvent(new Event("change", { bubbles: true }));
    expect(await capturedLogins()).toHaveLength(0);
  });

  it("does not capture a submit inside a sub-frame nested in the page", async () => {
    mountFormLogin();
    const pageDocument = fakeWindow();
    embedIn(pageDocument, SPA_WINDOW);
    byId<HTMLInputElement>("user").value = "nested-user";
    byId<HTMLInputElement>("pw").value = "nested-pass";
    byId<HTMLFormElement>("login").dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    expect(await capturedLogins()).toHaveLength(0);
  });

  it("posts an identical pair only once within 5 seconds", async () => {
    mountFormLogin();
    byId<HTMLInputElement>("user").value = "dedupe-user";
    byId<HTMLInputElement>("pw").value = "dedupe-pass";
    const form = byId<HTMLFormElement>("login");
    const now = vi.spyOn(Date, "now");
    now.mockReturnValue(1_000_000);
    form.dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    now.mockReturnValue(1_002_000);
    form.dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    expect(await capturedLogins()).toHaveLength(1);
    now.mockReturnValue(1_006_000);
    form.dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    expect(await capturedLogins()).toHaveLength(2);
  });
});

describe("postData redaction", () => {
  it("replaces the password value in a recorded request body", () => {
    mountFormLogin();
    byId<HTMLInputElement>("pw").value = "hunter22";
    navigator.sendBeacon("https://tracker.example/collect", "user=alice&pw=hunter22&q=x");
    const net = posted("ocode:browse:network");
    expect(net).toHaveLength(1);
    const body = String(net[0].postData);
    expect(body).not.toContain("hunter22");
    expect(body).toBe("user=alice&pw=[redacted]&q=x");
  });

  it("also replaces the form-encoded spelling of the password", () => {
    mountFormLogin();
    byId<HTMLInputElement>("pw").value = "p@ss wd";
    navigator.sendBeacon("https://tracker.example/collect", "pw=p%40ss+wd&other=1");
    const net = posted("ocode:browse:network");
    expect(net).toHaveLength(1);
    expect(String(net[0].postData)).toBe("pw=[redacted]&other=1");
  });

  it("replaces a URLSearchParams body, which escapes ! ' ( ) ~ that encodeURIComponent leaves bare", () => {
    mountFormLogin();
    byId<HTMLInputElement>("pw").value = "Hunter2!";
    navigator.sendBeacon("https://tracker.example/collect", new URLSearchParams({ pw: "Hunter2!" }));
    const net = posted("ocode:browse:network");
    expect(net).toHaveLength(1);
    expect(String(net[0].postData)).toBe("pw=[redacted]");
  });

  it("renders the body when the request is made, so a password cleared before the response is still redacted", async () => {
    mountFormLogin();
    byId<HTMLInputElement>("pw").value = "fetch-pass-1";
    const pending = window.fetch("/login", {
      method: "POST",
      body: JSON.stringify({ password: "fetch-pass-1" }),
    });
    // The form goes away while the request is in flight (a success unmount).
    document.body.innerHTML = "";
    settleFetch?.({ status: 200, type: "opaque", headers: new Map<string, string>() });
    await pending;
    await new Promise((resolve) => setTimeout(resolve, 0));
    const net = posted("ocode:browse:network");
    expect(net).toHaveLength(1);
    expect(String(net[0].postData)).toBe('{"password":"[redacted]"}');
  });
});

describe("submit-like clicks", () => {
  it("posts a type=button login click (SPA logins with no submit event)", async () => {
    document.body.innerHTML = `
      <form id="login">
        <input type="text" id="user">
        <input type="password" id="pw">
        <button type="button" id="signin">Sign in</button>
      </form>`;
    byId<HTMLInputElement>("user").value = "spa-user";
    byId<HTMLInputElement>("pw").value = "spa-pass-9";
    byId<HTMLButtonElement>("signin").dispatchEvent(trusted(new MouseEvent("click", { bubbles: true, cancelable: true })));
    const captured = await capturedLogins();
    expect(captured).toHaveLength(1);
    expect(captured[0].username).toBe("spa-user");
    expect(captured[0].password).toBe("spa-pass-9");
  });

  it("ignores a click or submit that page script dispatches (not the user's)", async () => {
    document.body.innerHTML = `
      <form id="login">
        <input type="text" id="user">
        <input type="password" id="pw">
        <button type="button" id="signin">Sign in</button>
      </form>`;
    byId<HTMLInputElement>("user").value = "page-user";
    byId<HTMLInputElement>("pw").value = "page-pass-7";
    // Untrusted: click() and a synthetic MouseEvent, plus a synthetic submit.
    byId<HTMLButtonElement>("signin").click();
    byId<HTMLButtonElement>("signin").dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    byId<HTMLFormElement>("login").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    expect(await capturedLogins()).toHaveLength(0);
  });

  it("does not post while the inspector picker is on", async () => {
    mountFormLogin();
    byId<HTMLInputElement>("user").value = "picked-user";
    byId<HTMLInputElement>("pw").value = "picker-pass";
    const button = document.createElement("button");
    button.type = "submit";
    byId<HTMLFormElement>("login").appendChild(button);
    sendToCapture({ type: "ocode:browse:inspector-pick-set", stateKey: STATE, on: true });
    button.click();
    expect(await capturedLogins()).toHaveLength(0);
    sendToCapture({ type: "ocode:browse:inspector-pick-set", stateKey: STATE, on: false });
  });
});

describe("page frame gate", () => {
  it("does not fill or capture in a document that is not framed at all (window.parent === window)", async () => {
    embedIn(window, window);
    // Route any post into `posts`, so the capture assertion below can fail if the gate is broken.
    vi.spyOn(window, "postMessage").mockImplementation((msg: unknown) => {
      posts.push(msg as Posted);
    });
    mountFormLogin();
    sendToCapture(fillMessage("mallory", "evil-pass"), { source: window });
    expect(byId<HTMLInputElement>("pw").value).toBe("");
    expect(byId<HTMLInputElement>("user").value).toBe("");
    byId<HTMLInputElement>("user").value = "unframed-user";
    byId<HTMLInputElement>("pw").value = "unframed-pass";
    byId<HTMLFormElement>("login").dispatchEvent(trusted(new Event("submit", { bubbles: true, cancelable: true })));
    expect(await capturedLogins()).toHaveLength(0);
  });
});
