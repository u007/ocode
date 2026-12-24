import { render, waitFor, act, fireEvent, screen, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { ANNOTATION_NO_CHAT_ERROR } from "./annotation";
import type { StateKey } from "../../lib/browserStore";
import { __resetHtrSharedForTests } from "../../hooks/useHtrConnection";
import { normalizeBrowseURL as realNormalizeBrowseURL } from "../../lib/browseURL";

const mockBypass = vi.hoisted(() => vi.fn(async () => {}));
const mockHtrNotice = vi.hoisted(() => vi.fn(() => ""));

const state = {
  url: "https://example.com/",
  history: ["https://example.com/"],
  historyIndex: 0,
  panelOpen: true,
  collapsed: false,
  status: 200,
  loading: false,
  mode: "chrome" as const,
  error: "",
  consoleEvents: [],
  networkEvents: [],
  responseBodies: {},
  perfMetrics: {},
  perfRecording: false,
};
const actions = {
  navigate: vi.fn(), back: vi.fn(), forward: vi.fn(),
  pushConsole: vi.fn(), pushNetwork: vi.fn(),
  clearConsole: vi.fn(), clearNetwork: vi.fn(),
  setCollapsed: vi.fn(), close: vi.fn(),
  setError: vi.fn(),
  syncPageURL: vi.fn((_key: string, _url: string, _kind: string): { url: string; idx: number } | null => null),
  beginDomInspect: vi.fn(() => 1),
  setDomTree: vi.fn(),
  setDomError: vi.fn(),
  selectDomNode: vi.fn(),
  hoverDomNode: vi.fn(),
  setDomPick: vi.fn(),
  clearDom: vi.fn(),
};
vi.mock("../../lib/browserStore", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../lib/browserStore")>();
  return {
    ...actual,
    useBrowserStore: (_key: string) => ({ ...state }),
    useBrowserActions: () => actions,
  };
});
const mockIsRemoteSession = vi.hoisted(() => vi.fn(() => false));
const mockBrowseRemoteMode = vi.hoisted(() => vi.fn(() => false));
const mockGetBrowseBase = vi.hoisted(() => vi.fn(async (_host: string) => "http://127.0.0.1:54321"));
// Default: this client cannot use a root-mounted origin, so the panel loads in prefix mode.
const mockOpenTabOrigin = vi.hoisted(() => vi.fn(async (_key: string, _url: string, _host: string): Promise<unknown> => ({ kind: "unavailable" })));
const mockGetHtrStatus = vi.hoisted(() => vi.fn(async (_host?: string) => ({ running: false })));
const mockListHtrTabs = vi.hoisted(() => vi.fn(async (_host?: string) => ({
  tabs: [{ id: 42, url: "https://example.com/", title: "", active: true, browser: "chrome" }],
})));
const mockMintGrant = vi.hoisted(() => vi.fn(async () => "GRANT123"));
const mockVault = vi.hoisted(() => ({
  status: vi.fn(async (_surface: string): Promise<{ exists: boolean; unlocked: boolean }> => ({ exists: true, unlocked: true })),
  match: vi.fn(async (_url: string, _surface: string): Promise<{ items: unknown[] }> => ({ items: [] })),
  reveal: vi.fn(async (_id: string, _surface: string): Promise<unknown> => ({})),
  create: vi.fn(async (_item: unknown, _surface: string): Promise<unknown> => ({})),
  update: vi.fn(async (_id: string, _item: unknown, _surface: string): Promise<unknown> => ({})),
  unlock: vi.fn(async (_master: string, _surface: string): Promise<unknown> => ({ unlocked: true })),
}));
vi.mock("../../api/client", () => ({
  getBrowseBase: (host: string) => mockGetBrowseBase(host),
  getBrowseHTRNotice: mockHtrNotice,
  getBrowseRemoteMode: mockBrowseRemoteMode,
  mintBrowseGrant: mockMintGrant,
  openBrowseTabOrigin: (key: string, url: string, host: string) => mockOpenTabOrigin(key, url, host),
  bypassBrowseTLS: (...args: unknown[]) => (mockBypass as unknown as (...a: unknown[]) => unknown)(...args),
  // The real normalizer: it throws for about:blank and chrome-error:// like production does.
  normalizeBrowseURL: (u: string) => realNormalizeBrowseURL(u),
  isRemoteSession: mockIsRemoteSession,
  // Vault client for the save banner and the credential picker.
  api: {
    vaultStatus: (surface: string) => mockVault.status(surface),
    vaultMatch: (url: string, surface: string) => mockVault.match(url, surface),
    vaultReveal: (id: string, surface: string) => mockVault.reveal(id, surface),
    vaultCreate: (item: unknown, surface: string) => mockVault.create(item, surface),
    vaultUpdate: (id: string, item: unknown, surface: string) => mockVault.update(id, item, surface),
    vaultUnlock: (master: string, surface: string) => mockVault.unlock(master, surface),
    getHtrStatus: (host?: string) => mockGetHtrStatus(host),
    listHtrTabs: (host?: string) => mockListHtrTabs(host),
  },
  ApiError: class ApiError extends Error {
    readonly status: number;
    constructor(message: string, status: number) {
      super(message);
      this.name = "ApiError";
      this.status = status;
    }
  },
  // Reconciled to Part 08's real signature: (base, grant, stateKey, url).
  browseSrc: (base: string, grant: string | null, key: string, _url: string) =>
    `${base}/b/${key}/https/example.com/${grant ? "?__grant=" + grant : ""}`,
}));

import { BrowserPanel } from "./BrowserPanel";

// Mock ChromeViewport to a stub so surface-selection is testable without the
// socket stack. The stub records the props the panel passed (the vault hooks
// are passed only on this machine) and registers a fake socket fill sender.
const mockChrome = vi.hoisted(() => ({
  props: null as Record<string, unknown> | null,
  sendVaultFill: vi.fn((_username: string, _password: string, _origin: string): boolean => true),
}));
vi.mock("./ChromeViewport", () => ({
  ChromeViewport: (props: Record<string, unknown>) => {
    mockChrome.props = props;
    const fillRef = props.vaultFillRef as { current: unknown } | undefined;
    if (fillRef) fillRef.current = mockChrome.sendVaultFill;
    return (
      <div data-testid="chrome-viewport" data-url={String(props.url)} data-host={String(props.host)}>
        <input data-testid="chrome-focus-target" />
      </div>
    );
  },
}));

/** Resets the shared fixture and mock defaults before each case. */
function resetBrowserFixtures() {
  __resetHtrSharedForTests();
  vi.clearAllMocks();
  mockVault.status.mockImplementation(async () => ({ exists: true, unlocked: true }));
  mockVault.match.mockImplementation(async () => ({ items: [] }));
  mockGetBrowseBase.mockImplementation(async () => "http://127.0.0.1:54321");
  mockOpenTabOrigin.mockImplementation(async () => ({ kind: "unavailable" }));
  mockMintGrant.mockImplementation(async () => "GRANT123");
  mockHtrNotice.mockReturnValue("");
  mockGetHtrStatus.mockImplementation(async () => ({ enabled: true, running: false }));
  mockListHtrTabs.mockImplementation(async () => ({
    tabs: [{ id: 42, url: "https://example.com/", title: "", active: true, browser: "chrome" }],
  }));
  mockIsRemoteSession.mockReturnValue(false);
  mockBrowseRemoteMode.mockReturnValue(false);
  mockChrome.props = null;
  state.error = "";
  state.url = "https://example.com/";
  state.status = 200;
  state.loading = false;
  (state as unknown as Record<string, unknown>).mode = "chrome";
  (state as unknown as Record<string, unknown>).collapsed = false;
  state.history = ["https://example.com/"];
  state.historyIndex = 0;
}

const TAB_KEY: StateKey = "tab:abc";

describe("BrowserPanel", () => {
  beforeEach(() => {
    resetBrowserFixtures();
  });

  it("chrome mode mounts ChromeViewport and no iframe", async () => {
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    await waitFor(() => expect(container.querySelector("[data-testid='chrome-viewport']")).toBeTruthy());
    expect(container.querySelector("iframe")).toBeNull();
  });

  it("renders a localhost page in Chrome on a local project, never the iframe", async () => {
    state.url = "https://localhost:3510/";
    (state as unknown as Record<string, unknown>).mode = "local";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    await waitFor(() => expect(container.querySelector("[data-testid='chrome-viewport']")).toBeTruthy());
    expect(container.querySelector("iframe")).toBeNull();
  });

  it("hands the panel's project host to ChromeViewport", async () => {
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="ssh:box" />);
    await waitFor(() => expect(container.querySelector("[data-testid='chrome-viewport']")).toBeTruthy());
    expect(container.querySelector("[data-testid='chrome-viewport']")?.getAttribute("data-host")).toBe("ssh:box");
  });

  it("blurs a backgrounded viewport so stale browser focus cannot capture input", async () => {
    const view = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" active host="" />);
    const input = await screen.findByTestId("chrome-focus-target");
    input.focus();
    expect(document.activeElement).toBe(input);

    view.rerender(<BrowserPanel stateKey={"tab:abc" as any} mode="full" active={false} host="" />);
    await waitFor(() => expect(document.activeElement).not.toBe(input));
  });

  it("shows the htrcli connected banner with the daemon tab id", async () => {
    mockGetHtrStatus.mockImplementation(async () => ({ enabled: true, running: true }));
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    const banner = await screen.findByTestId("htr-connected-banner");
    expect(banner.textContent).toContain("Connected to htrcli");
    expect(banner.textContent).toContain("tab 42");
    expect(banner.textContent).toContain("chrome");
  });

  it("shows no htrcli banner while the daemon is off", async () => {
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    await waitFor(() => expect(mockGetHtrStatus).toHaveBeenCalled());
    await waitFor(() => expect(mockListHtrTabs).not.toHaveBeenCalled());
    expect(screen.queryByTestId("htr-connected-banner")).toBeNull();
  });

  it("keeps an HTR startup failure visible while browsing continues", async () => {
    mockHtrNotice.mockReturnValue("daemon failed to start");
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(await screen.findByTestId("htr-fallback-banner")).toHaveTextContent("daemon failed to start");
    expect(screen.getByTestId("chrome-viewport")).toBeTruthy();
  });

  it("local mode mounts the iframe and no chrome viewport", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    await waitFor(() => expect(container.querySelector("iframe")).toBeTruthy());
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("mode null renders a public or a private page in Chrome on a local project", async () => {
    (state as unknown as Record<string, unknown>).mode = null;
    const pub = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="" />);
    await waitFor(() => expect(pub.container.querySelector("[data-testid='chrome-viewport']")).toBeTruthy());
    pub.unmount();
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const priv = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="" />);
    await waitFor(() => expect(priv.container.querySelector("[data-testid='chrome-viewport']")).toBeTruthy());
    expect(priv.container.querySelector("iframe")).toBeNull();
  });

  it("mode null on a remote project renders the iframe", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = null;
    (state as unknown as Record<string, unknown>).url = "https://example.com/";
    const { container } = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    await waitFor(() => expect(container.querySelector("iframe")).toBeTruthy());
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("a remote project never mounts ChromeViewport, including before its browse config resolves", async () => {
    // Remote mode reads false until the config loads, as in production. The first
    // origin read stays pending until the test resolves it.
    let configLoaded = false;
    let resolveBase: (base: string) => void = () => {};
    mockGetBrowseBase.mockImplementationOnce(() => new Promise<string>((resolve) => {
      resolveBase = (base: string) => {
        configLoaded = true;
        resolve(base);
      };
    }));
    mockBrowseRemoteMode.mockImplementation(() => configLoaded);
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const { container } = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    await act(async () => {});
    expect(mockChrome.props).toBeNull();
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();

    await act(async () => {
      resolveBase("http://localhost:40263");
    });
    await waitFor(() => expect(container.querySelector("iframe")?.getAttribute("src")).toContain("__grant=GRANT123"));
    expect(mockChrome.props).toBeNull();
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("a host switch never mounts ChromeViewport with the new host before its config loads", async () => {
    mockGetBrowseBase.mockImplementation((h: string) => (h === "" ? Promise.resolve("http://127.0.0.1:54321") : new Promise<string>(() => {})));
    const view = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="" />);
    await waitFor(() => expect(mockChrome.props).not.toBeNull());
    mockChrome.props = null;
    view.rerender(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    await act(async () => {});
    expect(mockChrome.props).toBeNull();
    expect(view.container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("collapsed mounts neither surface", () => {
    (state as unknown as Record<string, unknown>).collapsed = true;
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector("iframe")).toBeNull();
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("mounts the iframe with the grant only on first load", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    // Local mode: the iframe path (chrome mode mounts the viewport instead).
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    const iframe = await waitFor(() => container.querySelector("iframe")!);
    expect(iframe).toBeTruthy();
    await waitFor(() => expect(iframe.getAttribute("src")).toContain("__grant=GRANT123"));
    expect(iframe.getAttribute("sandbox")).toBe("allow-scripts allow-forms allow-same-origin");
  });

  it("does not mount an iframe when collapsed", () => {
    state.collapsed = true;
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="side" host="" />);
    expect(container.querySelector("iframe")).toBeNull();
  });

  it("shows TLS bypass banner when error is TLS certificate", async () => {
    state.error = "TLS certificate not trusted — x509: certificate signed by unknown authority";
    (state as unknown as Record<string, unknown>).url = "https://192.168.0.99:3000/";
    (state as unknown as Record<string, unknown>).mode = "local";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector('[data-testid="tls-bypass-banner"]')).toBeTruthy();
    expect(container.textContent).toContain("Certificate isn’t trusted");
    expect(container.textContent).toContain("192.168.0.99:3000");
  });

  it("does not show TLS banner for non-TLS errors", async () => {
    state.error = "connection refused";
    (state as unknown as Record<string, unknown>).mode = "local";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector('[data-testid="tls-bypass-banner"]')).toBeNull();
  });

  it("never shows the TLS bypass banner for a public host in chrome mode", async () => {
    state.error = "TLS certificate not trusted — net::ERR_CERT_AUTHORITY_INVALID";
    (state as unknown as Record<string, unknown>).mode = "chrome";
    (state as unknown as Record<string, unknown>).url = "https://example.com/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector('[data-testid="tls-bypass-banner"]')).toBeNull();
  });

  it("offers the bypass for a private host in chrome mode and reloads through the socket", async () => {
    state.error = "TLS certificate not trusted — net::ERR_CERT_AUTHORITY_INVALID";
    (state as unknown as Record<string, unknown>).mode = "chrome";
    (state as unknown as Record<string, unknown>).url = "https://192.168.0.99:3000/page";
    const cdpSends: unknown[] = [];
    const onSend = (e: Event) => cdpSends.push((e as CustomEvent).detail);
    window.addEventListener("cdp:send", onSend);
    try {
      const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
      // The Chrome viewport mounts once the host's config loads; wait for it so the
      // errored page has settled before the bypass POST is in flight.
      await waitFor(() => expect(container.querySelector("[data-testid='chrome-viewport']")).toBeTruthy());
      const btn = container.querySelector('[data-testid="tls-bypass-banner"] button') as HTMLButtonElement;
      expect(btn).toBeTruthy();
      const { fireEvent } = await import("@testing-library/react");
      await act(async () => {
        fireEvent.click(btn);
      });
      await waitFor(() => expect(mockBypass).toHaveBeenCalledWith("tab:abc", "192.168.0.99:3000", ""));
      await waitFor(() => expect(cdpSends).toEqual([{ t: "reload", stateKey: "tab:abc" }]));
      expect(actions.navigate).toHaveBeenCalledWith("tab:abc", "https://192.168.0.99:3000/page");
    } finally {
      window.removeEventListener("cdp:send", onSend);
    }
  });

  it("shows TLS banner for IPv6 loopback with TLS error", async () => {
    state.error = "TLS certificate not trusted — x509: unknown authority";
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "https://[::1]:8443/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector('[data-testid="tls-bypass-banner"]')).toBeTruthy();
    expect(container.textContent).toContain("[::1]:8443");
  });

  it("calls bypassBrowseTLS and reloads on Continue anyway", async () => {
    state.error = "TLS certificate not trusted — x509: unknown authority";
    (state as unknown as Record<string, unknown>).url = "https://192.168.0.99:3000/page";
    (state as unknown as Record<string, unknown>).mode = "local";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    const btn = container.querySelector('[data-testid="tls-bypass-banner"] button') as HTMLButtonElement;
    expect(btn).toBeTruthy();
    const { fireEvent } = await import("@testing-library/react");
    await act(async () => {
      fireEvent.click(btn);
    });
    await waitFor(() => expect(mockBypass).toHaveBeenCalledWith("tab:abc", "192.168.0.99:3000", ""));
  });

  it("routes console messages only from the browse origin", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    // Local mode registers the capture-script postMessage listener.
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    // The listener registers once browseBase resolves; the iframe src being
    // set is the same-effect-batch signal that the message listener is live.
    await waitFor(() => {
      const f = container.querySelector("iframe");
      expect(f?.getAttribute("src")).toContain("__grant=GRANT123");
    });
    const frame = container.querySelector("iframe")!.contentWindow;
    act(() => {
      window.dispatchEvent(new MessageEvent("message", {
        origin: "http://127.0.0.1:54321",
        source: frame,
        data: { type: "ocode:browse:console", stateKey: "tab:abc", level: "log", args: ["hi"], ts: 1 },
      }));
    });
    expect(actions.pushConsole).toHaveBeenCalled();
    act(() => {
      window.dispatchEvent(new MessageEvent("message", {
        origin: "https://evil.example",
        source: frame,
        data: { type: "ocode:browse:console", stateKey: "tab:abc", level: "log", args: ["x"], ts: 2 },
      }));
    });
    expect(actions.pushConsole).toHaveBeenCalledTimes(1); // foreign origin dropped
    act(() => {
      window.dispatchEvent(new MessageEvent("message", {
        origin: "http://127.0.0.1:54321",
        source: window,
        data: { type: "ocode:browse:console", stateKey: "tab:abc", level: "log", args: ["y"], ts: 3 },
      }));
    });
    expect(actions.pushConsole).toHaveBeenCalledTimes(1); // right origin, wrong window: dropped
  });

  it("a local project renders a localhost page in ChromeViewport, even with s.mode local", async () => {
    (state as unknown as Record<string, unknown>).mode = "local";
    state.url = "https://localhost:3510/admin";
    const { container } = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="" />);
    await waitFor(() => expect(container.querySelector("[data-testid='chrome-viewport']")).toBeTruthy());
    expect(container.querySelector("iframe")).toBeNull();
  });

  it("a remote project keeps the iframe even when a CDP nav event reported mode chrome", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    state.url = "https://localhost:3510/admin";
    (state as unknown as Record<string, unknown>).mode = "chrome";
    const { container } = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    await waitFor(() => expect(container.querySelector("iframe")?.getAttribute("src")).toContain("__grant=GRANT123"));
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("shows the Not secure warning for a loopback https page in chrome mode", async () => {
    state.url = "https://localhost:3510/admin";
    (state as unknown as Record<string, unknown>).mode = "chrome";
    render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="" />);
    expect(await screen.findByTestId("loopback-insecure-banner")).toHaveTextContent("Not secure");
  });

  it("shows the Not secure warning for a loopback https page in the iframe", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    state.url = "https://localhost:3510/admin";
    (state as unknown as Record<string, unknown>).mode = "local";
    render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    expect(await screen.findByTestId("loopback-insecure-banner")).toHaveTextContent("Not secure");
  });

  it("shows the indeterminate loading bar + connecting overlay on first load", () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    state.loading = true;
    state.status = 0;
    (state as unknown as Record<string, unknown>).mode = "local";
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(screen.getByTestId("browser-loading-bar")).toBeInTheDocument();
    expect(screen.getByTestId("browser-loading-overlay")).toBeInTheDocument();
    expect(screen.getByText(/Connecting to example\.com/i)).toBeInTheDocument();
  });

  it("chrome mode shows only the top bar on first load — ChromeViewport owns the centered spinner", () => {
    // Default mock mode is chrome; the panel must NOT stack its connecting
    // overlay on top of ChromeViewport's own first-frame spinner.
    state.loading = true;
    state.status = 0;
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(screen.getByTestId("browser-loading-bar")).toBeInTheDocument();
    expect(screen.queryByTestId("browser-loading-overlay")).not.toBeInTheDocument();
  });

  it("keeps only the top bar after the first successful load", async () => {
    state.loading = false;
    state.status = 200;
    const { rerender } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    // First load completes → everLoaded flips; then a later navigation shows
    // the progress bar again but never the full-page overlay.
    await waitFor(() => expect(screen.queryByTestId("browser-loading-overlay")).not.toBeInTheDocument());
    (state as unknown as Record<string, unknown>).loading = true;
    (state as unknown as Record<string, unknown>).status = 0;
    rerender(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(screen.getByTestId("browser-loading-bar")).toBeInTheDocument();
    expect(screen.queryByTestId("browser-loading-overlay")).not.toBeInTheDocument();
  });

  it("shows no loading indicators while idle", () => {
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(screen.queryByTestId("browser-loading-bar")).not.toBeInTheDocument();
    expect(screen.queryByTestId("browser-loading-overlay")).not.toBeInTheDocument();
  });

  it("renders the normal panel in a remote session (browse origin is tunneled)", () => {
    mockIsRemoteSession.mockReturnValue(true);
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(screen.queryByTestId("browser-full-remote-unavailable")).not.toBeInTheDocument();
    expect(screen.getByTestId("browser-full")).toBeInTheDocument();
  });

  it("an unknown project host loads nothing and reports it, never falling back to local", async () => {
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host={null} />);
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", expect.stringContaining("host is unknown")));
    expect(mockGetBrowseBase).not.toHaveBeenCalled();
    expect(container.querySelector("iframe")?.getAttribute("src")).toBeFalsy();
  });

  it("a failed origin read becomes the tab's visible error", async () => {
    mockGetBrowseBase.mockImplementation(async () => { throw new Error("browse config: 502"); });
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", "Browse origin unavailable: browse config: 502"));
  });

  it("a slow origin read for a previous host never installs that host's origin", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    let resolveLocal: ((base: string) => void) | null = null;
    mockGetBrowseBase.mockImplementation((host: string) => {
      if (host === "") return new Promise<string>((resolve) => { resolveLocal = resolve; });
      return Promise.resolve("http://localhost:40263");
    });
    const view = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    view.rerender(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    const iframe = await waitFor(() => view.container.querySelector("iframe")!);
    await waitFor(() => expect(iframe.getAttribute("src")).toContain("http://localhost:40263/b/"));
    await act(async () => { resolveLocal!("http://127.0.0.1:1"); });
    expect(iframe.getAttribute("src")).toContain("http://localhost:40263/b/");
    expect(iframe.getAttribute("src")).not.toContain("127.0.0.1:1");
  });

  it("loads a local tab through its root-mounted origin, with the grant in that URL", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/app/dashboard";
    mockOpenTabOrigin.mockImplementation(async () => ({
      kind: "tab",
      origin: "http://localhost:41001",
      url: "http://localhost:41001/app/dashboard?__grant=TABGRANT",
    }));
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    const iframe = await waitFor(() => container.querySelector("iframe")!);
    await waitFor(() => expect(iframe.getAttribute("src")).toBe("http://localhost:41001/app/dashboard?__grant=TABGRANT"));
    expect(mockOpenTabOrigin).toHaveBeenCalledWith("tab:abc", "http://localhost:3000/app/dashboard", "");
    expect(mockMintGrant).not.toHaveBeenCalled();
    // The tab's own origin gates messages; the prefix base no longer does.
    act(() => {
      window.dispatchEvent(new MessageEvent("message", {
        origin: "http://127.0.0.1:54321",
        source: iframe.contentWindow,
        data: { type: "ocode:browse:console", stateKey: "tab:abc", level: "log", args: ["old"], ts: 1 },
      }));
    });
    expect(actions.pushConsole).not.toHaveBeenCalled();
    act(() => {
      window.dispatchEvent(new MessageEvent("message", {
        origin: "http://localhost:41001",
        source: iframe.contentWindow,
        data: { type: "ocode:browse:console", stateKey: "tab:abc", level: "log", args: ["tab"], ts: 2 },
      }));
    });
    expect(actions.pushConsole).toHaveBeenCalledTimes(1);
  });

  it("surfaces a tab-origin failure as the tab's error and never loads prefix mode", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    mockOpenTabOrigin.mockImplementation(async () => { throw new Error("tab origin: host is not a saved project"); });
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", "tab origin: host is not a saved project"));
    expect(mockMintGrant).not.toHaveBeenCalled();
    expect(container.querySelector("iframe")?.getAttribute("src")).toBeFalsy();
  });

  it("retries a connecting remote host after Retry-After, then loads the tab", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    mockOpenTabOrigin
      .mockImplementationOnce(async () => ({ kind: "connecting", retryAfterMs: 5 }))
      .mockImplementationOnce(async () => ({ kind: "tab", origin: "http://localhost:41002", url: "http://localhost:41002/?__grant=G2" }));
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    const iframe = await waitFor(() => container.querySelector("iframe")!);
    await waitFor(() => expect(iframe.getAttribute("src")).toBe("http://localhost:41002/?__grant=G2"));
    expect(mockOpenTabOrigin).toHaveBeenCalledTimes(2);
    expect(actions.setError).not.toHaveBeenCalled();
  });

  it("re-reads a remote host's origin for every load", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    mockGetBrowseBase.mockImplementation(async () => "http://localhost:40263");
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    const iframe = await waitFor(() => container.querySelector("iframe")!);
    await waitFor(() => expect(iframe.getAttribute("src")).toContain("__grant=GRANT123"));
    // One read on mount, one more inside the load itself.
    expect(mockGetBrowseBase.mock.calls.filter(([h]) => h === "user@box").length).toBeGreaterThanOrEqual(2);
  });

  it("retries a failed load when the effect runs again for the same index", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    state.url = "http://localhost:3000/a";
    mockOpenTabOrigin
      .mockImplementationOnce(async () => { throw new Error("tab origin down"); })
      .mockImplementationOnce(async () => ({ kind: "tab", origin: "http://localhost:41001", url: "http://localhost:41001/b?__grant=G" }));
    const tree = () => <BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />;
    const { rerender } = render(tree());
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", "tab origin down"));
    // Same index and origin, new path: the effect runs again and must retry, not skip.
    state.url = "http://localhost:3000/b";
    rerender(tree());
    await waitFor(() => expect(mockOpenTabOrigin).toHaveBeenCalledTimes(2));
    expect(mockOpenTabOrigin).toHaveBeenLastCalledWith("tab:abc", "http://localhost:3000/b", "");
  });

  it("re-loads the page at the same index when the browse base changes", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    state.url = "http://localhost:3000/app";
    mockGetBrowseBase.mockImplementation(async (h: string) => (h === "user@box" ? "http://localhost:40263" : "http://127.0.0.1:54321"));
    mockOpenTabOrigin.mockImplementation(async () => ({ kind: "tab", origin: "http://localhost:41001", url: "http://localhost:41001/app?__grant=G" }));
    const tree = (host: string) => <BrowserPanel stateKey={"tab:abc" as any} mode="full" host={host} />;
    const { rerender, container } = render(tree(""));
    await waitFor(() => expect(container.querySelector("iframe")?.getAttribute("src")).toContain("__grant=G"));
    expect(mockOpenTabOrigin).toHaveBeenCalledTimes(1);
    // Same tab, same index, same page origin: only the host (and so the base) changed.
    rerender(tree("user@box"));
    await waitFor(() => expect(mockOpenTabOrigin).toHaveBeenCalledTimes(2));
    expect(mockOpenTabOrigin).toHaveBeenLastCalledWith("tab:abc", "http://localhost:3000/app", "user@box");
  });

  it("a page nav hint is applied and the iframe it came from is not reloaded", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    state.url = "http://localhost:3000/app";
    mockOpenTabOrigin.mockImplementation(async () => ({ kind: "tab", origin: "http://localhost:41001", url: "http://localhost:41001/app?__grant=G" }));
    actions.syncPageURL.mockReturnValueOnce({ url: "http://localhost:3000/app/next", idx: 1 });
    const tree = () => <BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />;
    const { container, rerender } = render(tree());
    await waitFor(() => expect(container.querySelector("iframe")?.getAttribute("src")).toContain("__grant=G"));
    const iframe = container.querySelector("iframe")!;
    const post = (data: Record<string, unknown>) => act(() => {
      window.dispatchEvent(new MessageEvent("message", { origin: "http://localhost:41001", source: iframe.contentWindow, data: { stateKey: "tab:abc", ...data } }));
    });
    post({ type: "ocode:browse:nav", url: "http://localhost:3000/app/next", kind: "push", ts: 1 });
    expect(actions.syncPageURL).toHaveBeenCalledWith("tab:abc", "http://localhost:3000/app/next", "push");
    // A popstate hint reaches the store as a traverse; an unknown kind is a replace.
    post({ type: "ocode:browse:nav", url: "http://localhost:3000/app", kind: "traverse", ts: 2 });
    expect(actions.syncPageURL).toHaveBeenLastCalledWith("tab:abc", "http://localhost:3000/app", "traverse");
    post({ type: "ocode:browse:nav", url: "http://localhost:3000/app", kind: "bogus", ts: 3 });
    expect(actions.syncPageURL).toHaveBeenLastCalledWith("tab:abc", "http://localhost:3000/app", "replace");
    // The store now reflects the page's own URL at the new index: no reload.
    state.url = "http://localhost:3000/app/next";
    state.history = ["http://localhost:3000/app", "http://localhost:3000/app/next"];
    state.historyIndex = 1;
    rerender(tree());
    expect(mockOpenTabOrigin).toHaveBeenCalledTimes(1);
  });

  it("a nav hint that lands while a load awaits its grant supersedes that load", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    state.url = "http://localhost:3000/a";
    mockOpenTabOrigin.mockImplementationOnce(async () => ({ kind: "tab", origin: "http://localhost:41001", url: "http://localhost:41001/a?__grant=GA" }));
    // The load for /b stays pending until the test releases it.
    let releaseB: (tab: unknown) => void = () => {};
    mockOpenTabOrigin.mockImplementationOnce(() => new Promise((resolve) => { releaseB = resolve; }));
    actions.syncPageURL.mockReturnValueOnce({ url: "http://localhost:3000/c", idx: 2 });
    const tree = () => <BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />;
    const { container, rerender } = render(tree());
    await waitFor(() => expect(container.querySelector("iframe")?.getAttribute("src")).toContain("__grant=GA"));
    const iframe = container.querySelector("iframe")!;
    // The user navigates to /b. The iframe still shows /a.
    state.url = "http://localhost:3000/b";
    state.history = ["http://localhost:3000/a", "http://localhost:3000/b"];
    state.historyIndex = 1;
    rerender(tree());
    await waitFor(() => expect(mockOpenTabOrigin).toHaveBeenCalledTimes(2));
    // The page the iframe still shows reports a same-origin pushState to /c.
    act(() => {
      window.dispatchEvent(new MessageEvent("message", { origin: "http://localhost:41001", source: iframe.contentWindow, data: { stateKey: "tab:abc", type: "ocode:browse:nav", url: "http://localhost:3000/c", kind: "push", ts: 1 } }));
    });
    expect(actions.syncPageURL).toHaveBeenCalledWith("tab:abc", "http://localhost:3000/c", "push");
    // The store now holds /c at index 2, and the record matches it: no reissue.
    state.url = "http://localhost:3000/c";
    state.history = ["http://localhost:3000/a", "http://localhost:3000/b", "http://localhost:3000/c"];
    state.historyIndex = 2;
    rerender(tree());
    expect(mockOpenTabOrigin).toHaveBeenCalledTimes(2);
    // The superseded /b load now resolves. It must not assign its grant to the iframe.
    await act(async () => {
      releaseB({ kind: "tab", origin: "http://localhost:41001", url: "http://localhost:41001/b?__grant=GB" });
    });
    expect(iframe.getAttribute("src")).toContain("__grant=GA");
    expect(iframe.getAttribute("src")).not.toContain("GB");
  });

  // ── local-mode inspector ────────────────────────────────────────────────
  function localFrame(container: HTMLElement) {
    return container.querySelector("iframe") as HTMLIFrameElement;
  }

  function captureMessage(frame: HTMLIFrameElement, data: Record<string, unknown>) {
    return new MessageEvent("message", {
      data: { stateKey: "tab:abc", ...data },
      origin: "http://127.0.0.1:54321",
      source: frame.contentWindow,
    });
  }

  it("local right-click opens the host menu and Inspect requests the DOM tree", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    const iframe = await waitFor(() => localFrame(container));
    await waitFor(() => expect(iframe.getAttribute("src")).toContain("__grant=GRANT123"));
    const post = vi.fn();
    Object.defineProperty(iframe.contentWindow!, "postMessage", { configurable: true, value: post });

    act(() => {
      window.dispatchEvent(
        captureMessage(iframe, { type: "ocode:browse:contextmenu", x: 10, y: 20, path: "0/1/2", label: "button#save" }),
      );
    });
    fireEvent.click(await screen.findByText("Inspect element"));

    const call = post.mock.calls.find((c) => (c[0] as { type: string }).type === "ocode:browse:inspector-tree");
    expect(call).toBeTruthy();
    expect(call![0]).toMatchObject({ stateKey: "tab:abc", type: "ocode:browse:inspector-tree" });
    expect(call![1]).toBe("http://127.0.0.1:54321");

    act(() => {
      window.dispatchEvent(
        captureMessage(iframe, {
          type: "ocode:browse:inspector-tree",
          requestId: (call![0] as { requestId: string }).requestId,
          root: { id: "0", tag: "html", attrs: {}, children: [{ id: "0/1", tag: "body", attrs: {}, children: [{ id: "0/1/2", tag: "button", attrs: { id: "save" } }] }] },
          truncated: false,
        }),
      );
    });
    await waitFor(() =>
      expect(actions.setDomTree).toHaveBeenCalledWith("tab:abc", 1, expect.objectContaining({ truncated: false })),
    );
    expect(actions.selectDomNode).toHaveBeenCalledWith("tab:abc", "0/1/2");
  });

  it("local Add annotation injects the note and the capture.js screenshot into the chat event", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    const iframe = await waitFor(() => localFrame(container));
    await waitFor(() => expect(iframe.getAttribute("src")).toContain("__grant=GRANT123"));
    const post = vi.fn();
    Object.defineProperty(iframe.contentWindow!, "postMessage", { configurable: true, value: post });

    act(() => {
      window.dispatchEvent(
        captureMessage(iframe, { type: "ocode:browse:contextmenu", x: 10, y: 20, path: "0/1/2", label: "button#save" }),
      );
    });
    fireEvent.click(await screen.findByText("Add annotation…"));

    // The tree is fetched before the popover opens.
    await waitFor(() => {
      const call = post.mock.calls.find((c) => (c[0] as { type: string }).type === "ocode:browse:inspector-tree");
      expect(call).toBeTruthy();
      act(() => {
        window.dispatchEvent(
          captureMessage(iframe, {
            type: "ocode:browse:inspector-tree",
            requestId: (call![0] as { requestId: string }).requestId,
            root: { id: "0", tag: "html", attrs: {}, children: [{ id: "0/1/2", tag: "button", attrs: { id: "save" } }] },
            truncated: false,
          }),
        );
      });
    });

    const note = await screen.findByLabelText("Note");
    fireEvent.change(note, { target: { value: "Fix the label" } });

    const events: CustomEvent[] = [];
    const onEvent = (e: Event) => events.push(e as CustomEvent);
    window.addEventListener("ocode:annotation", onEvent);
    fireEvent.click(screen.getByText("Add"));

    await waitFor(() => {
      const call = post.mock.calls.find((c) => (c[0] as { type: string }).type === "ocode:browse:inspector-capture");
      expect(call).toBeTruthy();
      act(() => {
        window.dispatchEvent(
          captureMessage(iframe, {
            type: "ocode:browse:inspector-capture",
            requestId: (call![0] as { requestId: string }).requestId,
            dataUrl: "data:image/png;base64,aGk=",
          }),
        );
      });
    });

    await waitFor(() => expect(events).toHaveLength(1));
    window.removeEventListener("ocode:annotation", onEvent);
    const detail = events[0].detail as { text: string; image: Blob | null };
    expect(detail.text).toContain("Element: `#save`");
    expect(detail.text).toContain("Note: Fix the label");
    expect(detail.image).toBeInstanceOf(Blob);
  });

  describe("local annotation popover", () => {
    // Local mode must be set before the panel renders (the mount decides the surface).
    function renderLocal() {
      mockBrowseRemoteMode.mockReturnValue(true);
      (state as unknown as Record<string, unknown>).mode = "local";
      (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
      return render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    }

    // Opens the popover on the iframe's element and answers the tree request.
    async function openLocalPopover(container: HTMLElement) {
      const iframe = await waitFor(() => localFrame(container));
      await waitFor(() => expect(iframe.getAttribute("src")).toContain("__grant=GRANT123"));
      const post = vi.fn();
      Object.defineProperty(iframe.contentWindow!, "postMessage", { configurable: true, value: post });
      act(() => {
        window.dispatchEvent(
          captureMessage(iframe, { type: "ocode:browse:contextmenu", x: 10, y: 20, path: "0/1/2", label: "button#save" }),
        );
      });
      fireEvent.click(await screen.findByText("Add annotation…"));
      await waitFor(() => {
        const call = post.mock.calls.find((c) => (c[0] as { type: string }).type === "ocode:browse:inspector-tree");
        expect(call).toBeTruthy();
        act(() => {
          window.dispatchEvent(
            captureMessage(iframe, {
              type: "ocode:browse:inspector-tree",
              requestId: (call![0] as { requestId: string }).requestId,
              root: { id: "0", tag: "html", attrs: {}, children: [{ id: "0/1/2", tag: "button", attrs: { id: "save" } }] },
              truncated: false,
            }),
          );
        });
      });
      return { iframe, post };
    }

    it("cancelling while the screenshot is pending injects nothing", async () => {
      const { container } = renderLocal();
      const { iframe, post } = await openLocalPopover(container);
      fireEvent.change(await screen.findByLabelText("Note"), { target: { value: "Fix the label" } });

      const events: Event[] = [];
      const onEvent = (e: Event) => events.push(e);
      window.addEventListener("ocode:annotation", onEvent);
      try {
        fireEvent.click(screen.getByText("Add"));
        const call = await waitFor(() => {
          const c = post.mock.calls.find((x) => (x[0] as { type: string }).type === "ocode:browse:inspector-capture");
          expect(c).toBeTruthy();
          return c!;
        });

        fireEvent.click(screen.getByRole("button", { name: "Cancel annotation" }));
        expect(screen.queryByTestId("annotation-popover")).toBeNull();

        act(() => {
          window.dispatchEvent(
            captureMessage(iframe, {
              type: "ocode:browse:inspector-capture",
              requestId: (call[0] as { requestId: string }).requestId,
              dataUrl: "data:image/png;base64,aGk=",
            }),
          );
        });
        await act(async () => {
          await new Promise((resolve) => setTimeout(resolve, 0));
        });
        expect(events).toHaveLength(0);
        expect(screen.queryByTestId("annotation-popover")).toBeNull();
      } finally {
        window.removeEventListener("ocode:annotation", onEvent);
      }
    });

    it("with no composer to take it, keeps the popover and the note open with an error", async () => {
      const { container } = renderLocal();
      await openLocalPopover(container);
      fireEvent.change(await screen.findByLabelText("Note"), { target: { value: "Fix the label" } });
      fireEvent.click(screen.getByLabelText(/Attach screenshot/));

      fireEvent.click(screen.getByText("Add"));

      expect(await screen.findByRole("alert")).toHaveTextContent(ANNOTATION_NO_CHAT_ERROR);
      expect(screen.getByLabelText("Note")).toHaveValue("Fix the label");
      expect(screen.getByRole("button", { name: "Add" })).toBeEnabled();
    });

    it("closes the popover once a composer accepts the note", async () => {
      const { container } = renderLocal();
      await openLocalPopover(container);
      fireEvent.change(await screen.findByLabelText("Note"), { target: { value: "Fix the label" } });
      fireEvent.click(screen.getByLabelText(/Attach screenshot/));

      const onAccept = (e: Event) => {
        (e as CustomEvent<{ accepted?: boolean }>).detail.accepted = true;
      };
      window.addEventListener("ocode:annotation", onAccept);
      try {
        fireEvent.click(screen.getByText("Add"));
        await waitFor(() => expect(screen.queryByTestId("annotation-popover")).toBeNull());
      } finally {
        window.removeEventListener("ocode:annotation", onAccept);
      }
    });
  });
});

describe("BrowserPanel login autofill", () => {
  const TAB: StateKey = "tab:abc";
  const PAGE_ORIGIN = "http://127.0.0.1:54321";

  beforeEach(() => {
    resetBrowserFixtures();
  });

  // Renders a local-mode tab on a private host and waits until the iframe has its
  // src, which is when the panel has recorded the page origin.
  async function renderLocal() {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const view = render(<BrowserPanel stateKey={TAB} mode="full" host="" />);
    await waitFor(() => expect(view.container.querySelector("iframe")?.getAttribute("src")).toContain("__grant=GRANT123"));
    const iframe = view.container.querySelector("iframe")!;
    return { ...view, iframe };
  }

  function fromFrame(iframe: HTMLIFrameElement, data: Record<string, unknown>) {
    act(() => {
      window.dispatchEvent(new MessageEvent("message", { origin: PAGE_ORIGIN, source: iframe.contentWindow, data }));
    });
  }

  // Fires the iframe's load (jsdom does not load the page) and returns the port the
  // panel transferred to the page, plus the spy on the frame's postMessage.
  function loadFrame(iframe: HTMLIFrameElement) {
    const post = vi.spyOn(iframe.contentWindow as Window, "postMessage").mockImplementation(() => {});
    fireEvent.load(iframe);
    // The typed postMessage overload does not describe the transfer list, so the last call is cast.
    const [, , transfer] = post.mock.calls[post.mock.calls.length - 1] as unknown as [unknown, string, MessagePort[]];
    return { post, port: transfer[0] };
  }

  // The page sends on the port it was given; the panel reads it on a later task.
  async function fromPage(port: MessagePort, data: Record<string, unknown>) {
    await act(async () => {
      port.postMessage(data);
      await new Promise((resolve) => setTimeout(resolve, 10));
    });
  }

  it("shows the key button in local and chrome mode on this machine", async () => {
    const chrome = render(<BrowserPanel stateKey={TAB} mode="full" host="" />);
    expect(await chrome.findByTestId("chrome-viewport")).toBeInTheDocument();
    expect(chrome.queryByLabelText("Fill saved login")).toBeInTheDocument();
    chrome.unmount();

    await renderLocal();
    expect(screen.getByLabelText("Fill saved login")).toBeInTheDocument();
  });

  it("posts a vault-port with a transferred port to the page origin on each iframe load, never '*'", async () => {
    const { iframe } = await renderLocal();
    const { post } = loadFrame(iframe);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith({ type: "ocode:browse:vault-port", stateKey: TAB }, PAGE_ORIGIN, [expect.any(MessagePort)]);
    for (const call of post.mock.calls) expect(call[1]).not.toBe("*");
  });

  it("ignores a credentials-captured window message from the page, even with the right origin, source and stateKey", async () => {
    const { iframe } = await renderLocal();
    loadFrame(iframe);
    fromFrame(iframe, { type: "ocode:browse:credentials-captured", stateKey: TAB, username: "alice", password: "pw-1" });
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));

    expect(screen.queryByText("Save login?")).toBeNull();
  });

  it("shows the save banner after a login capture on the private port", async () => {
    const { iframe } = await renderLocal();
    const { port } = loadFrame(iframe);
    await fromPage(port, { type: "ocode:browse:credentials-captured", stateKey: TAB, site: "http://localhost:3000", username: "alice", password: "pw-1" });

    expect(await screen.findByRole("region", { name: "Save login" })).toBeInTheDocument();
    expect(screen.getByText("Save login?")).toBeInTheDocument();
    expect(screen.getByText("localhost:3000")).toBeInTheDocument();
  });

  it("shows no save banner for a capture whose site is not the page the panel shows", async () => {
    // The page pushState'd to another site's route, so the panel's URL moved on; the
    // login was submitted on the site the frame was served for (bank.example).
    const { iframe } = await renderLocal();
    const { port } = loadFrame(iframe);
    await fromPage(port, { type: "ocode:browse:credentials-captured", stateKey: TAB, site: "https://bank.example", username: "alice", password: "pw-1" });
    expect(screen.queryByText("Save login?")).toBeNull();
  });

  it("shows no save banner for a capture that names no site", async () => {
    const { iframe } = await renderLocal();
    const { port } = loadFrame(iframe);
    await fromPage(port, { type: "ocode:browse:credentials-captured", stateKey: TAB, username: "alice", password: "pw-1" });
    expect(screen.queryByText("Save login?")).toBeNull();
  });

  it("ignores the port's messages after a second load: the old port is closed", async () => {
    const { iframe } = await renderLocal();
    const first = loadFrame(iframe).port;
    const second = loadFrame(iframe).port;
    await fromPage(first, { type: "ocode:browse:credentials-captured", stateKey: TAB, site: "http://localhost:3000", username: "old", password: "pw-old" });
    expect(screen.queryByText("Save login?")).toBeNull();

    await fromPage(second, { type: "ocode:browse:credentials-captured", stateKey: TAB, site: "http://localhost:3000", username: "new", password: "pw-new" });
    expect(await screen.findByText("Save login?")).toBeInTheDocument();
  });

  it("closes the login port on unmount", async () => {
    // The panel keeps port1; the page holds port2. Spy on the prototype to see the panel's close.
    const { iframe, unmount } = await renderLocal();
    loadFrame(iframe);
    const close = vi.spyOn(MessagePort.prototype, "close");
    unmount();
    expect(close).toHaveBeenCalledTimes(1);
  });

  it("keeps the host the login was submitted from even after the panel's url moves on", async () => {
    const { iframe, rerender } = await renderLocal();
    const { port } = loadFrame(iframe);
    await fromPage(port, { type: "ocode:browse:credentials-captured", stateKey: TAB, site: "http://localhost:3000", username: "alice", password: "pw-1" });
    expect(await screen.findByText("Save login?")).toBeInTheDocument();

    // A login submit can navigate the page to another host (SSO redirect).
    (state as unknown as Record<string, unknown>).url = "http://localhost:4000/";
    rerender(<BrowserPanel stateKey={TAB} mode="full" host="" />);

    expect(screen.getByText("localhost:3000")).toBeInTheDocument();
    expect(screen.queryByText("localhost:4000")).toBeNull();
  });

  it("opens the picker on the key button and fills the page with its origin, never '*'", async () => {
    mockVault.match.mockImplementation(async () => ({
      items: [{ id: "7", site: "localhost:3000", url: "http://localhost:3000/", title: "", username: "alice" }],
    }));
    mockVault.reveal.mockImplementation(async () => ({
      id: "7", site: "localhost:3000", url: "http://localhost:3000/", title: "", username: "alice",
      password: "pw-7", notes: "", created: "", updated: "",
    }));
    const { iframe } = await renderLocal();
    const post = vi.spyOn(iframe.contentWindow as Window, "postMessage");

    fireEvent.click(screen.getByLabelText("Fill saved login"));
    fireEvent.click(await screen.findByRole("button", { name: /alice/ }));

    await waitFor(() => expect(post).toHaveBeenCalled());
    expect(post).toHaveBeenCalledWith(
      { type: "ocode:browse:fill-credentials", stateKey: TAB, username: "alice", password: "pw-7", origin: "http://localhost:3000" },
      PAGE_ORIGIN,
    );
    for (const call of post.mock.calls) expect(call[1]).not.toBe("*");
  });

  it("opens the picker from a request-fill message from the page", async () => {
    const { iframe } = await renderLocal();
    fromFrame(iframe, { type: "ocode:browse:request-fill", stateKey: TAB });
    expect(await screen.findByText("Fill saved login")).toBeInTheDocument();
  });

  it("drops a pending login when the user navigates", async () => {
    const { iframe } = await renderLocal();
    const { port } = loadFrame(iframe);
    await fromPage(port, { type: "ocode:browse:credentials-captured", stateKey: TAB, site: "http://localhost:3000", username: "alice", password: "pw-1" });
    expect(await screen.findByText("Save login?")).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText("Reload"));

    expect(screen.queryByText("Save login?")).toBeNull();
  });
});

describe("BrowserPanel chrome-mode login autofill", () => {
  const TAB: StateKey = "tab:abc";
  type Login = { username: string; password: string };

  beforeEach(() => {
    resetBrowserFixtures();
    mockChrome.props = null;
    mockChrome.sendVaultFill.mockClear();
  });

  function renderChrome(host: string | null) {
    return render(<BrowserPanel stateKey={TAB} mode="full" host={host} />);
  }

  it("host '' shows the key button; picking a login types it over the socket and never posts to an iframe", async () => {
    mockVault.match.mockImplementation(async () => ({
      items: [{ id: "7", site: "example.com", url: "https://example.com/", title: "", username: "alice" }],
    }));
    mockVault.reveal.mockImplementation(async () => ({
      id: "7", site: "example.com", url: "https://example.com/", title: "", username: "alice",
      password: "pw-7", notes: "", created: "", updated: "",
    }));
    renderChrome("");
    await screen.findByTestId("chrome-viewport");
    expect(screen.getByTestId("chrome-viewport")).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText("Fill saved login"));
    fireEvent.click(await screen.findByRole("button", { name: /alice/ }));

    await waitFor(() => expect(mockChrome.sendVaultFill).toHaveBeenCalledWith("alice", "pw-7", "https://example.com"));
    expect(mockChrome.sendVaultFill).toHaveBeenCalledTimes(1);
    expect(document.querySelector("iframe")).toBeNull();
  });

  it("the viewport's request-fill opens the picker on this machine", async () => {
    mockVault.match.mockImplementation(async () => ({ items: [] }));
    renderChrome("");
    await screen.findByTestId("chrome-viewport");
    const onRequestFill = mockChrome.props?.onVaultRequestFill as (() => void) | undefined;
    expect(onRequestFill).toBeTypeOf("function");
    act(() => onRequestFill!());
    expect(await screen.findByText("Fill saved login")).toBeInTheDocument();
  });

  it("a login captured in chrome mode shows the save banner for the page it was submitted from", async () => {
    renderChrome("");
    await screen.findByTestId("chrome-viewport");
    const onCaptured = mockChrome.props?.onVaultCaptured as ((cred: Login) => void) | undefined;
    expect(onCaptured).toBeTypeOf("function");
    act(() => onCaptured!({ username: "alice", password: "pw-1" }));

    const banner = await screen.findByRole("region", { name: "Save login" });
    expect(within(banner).getByText("example.com")).toBeInTheDocument();
  });

  it("navigating drops a pending chrome-mode login", async () => {
    renderChrome("");
    await screen.findByTestId("chrome-viewport");
    const onCaptured = mockChrome.props?.onVaultCaptured as ((cred: Login) => void) | undefined;
    act(() => onCaptured!({ username: "alice", password: "pw-1" }));
    expect(await screen.findByText("Save login?")).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText("Reload"));

    expect(screen.queryByText("Save login?")).toBeNull();
  });

  it("a remote host gets no key button, no vault hooks on its viewport, and no fill or banner", async () => {
    renderChrome("remote-box");
    // The chrome viewport still renders; only the vault wiring is absent.
    expect(await screen.findByTestId("chrome-viewport")).toBeInTheDocument();
    expect(screen.queryByLabelText("Fill saved login")).toBeNull();
    expect(mockChrome.props?.onVaultCaptured).toBeUndefined();
    expect(mockChrome.props?.onVaultRequestFill).toBeUndefined();
    expect(mockChrome.props?.vaultFillRef).toBeUndefined();
    expect(mockChrome.sendVaultFill).not.toHaveBeenCalled();
    expect(screen.queryByText("Save login?")).toBeNull();
  });

  it("an unknown host (null) gets no key button and no chrome viewport", () => {
    renderChrome(null);
    expect(screen.queryByLabelText("Fill saved login")).toBeNull();
    expect(screen.queryByTestId("chrome-viewport")).toBeNull();
  });
});

describe("BrowserPanel vault guards", () => {
  const TAB: StateKey = "tab:abc";
  type Login = { username: string; password: string };
  const saved = { id: "7", site: "example.com", url: "https://example.com/", title: "", username: "alice" };
  const revealed = { ...saved, password: "pw-7", notes: "", created: "", updated: "" };

  beforeEach(() => {
    resetBrowserFixtures();
    mockChrome.props = null;
    mockChrome.sendVaultFill.mockClear();
  });

  function renderChrome() {
    return render(<BrowserPanel stateKey={TAB} mode="full" host="" />);
  }

  function deferred<T>() {
    let resolve!: (v: T) => void;
    const promise = new Promise<T>((r) => {
      resolve = r;
    });
    return { promise, resolve };
  }

  // Opens the picker on the key button and clicks the saved login, leaving the reveal in flight.
  async function pickWithRevealPending() {
    mockVault.match.mockImplementation(async () => ({ items: [saved] }));
    const reveal = deferred<unknown>();
    mockVault.reveal.mockImplementation(() => reveal.promise);
    const view = renderChrome();
    await screen.findByTestId("chrome-viewport");
    fireEvent.click(screen.getByLabelText("Fill saved login"));
    fireEvent.click(await screen.findByRole("button", { name: /alice/ }));
    return { view, reveal };
  }

  it("does not type a login when the page navigated away while the reveal was in flight", async () => {
    const { view, reveal } = await pickWithRevealPending();

    (state as unknown as Record<string, unknown>).url = "https://elsewhere.example/";
    view.rerender(<BrowserPanel stateKey={TAB} mode="full" host="" />);
    await act(async () => reveal.resolve(revealed));

    expect(mockChrome.sendVaultFill).not.toHaveBeenCalled();
  });

  it("does not post a login into the iframe when the page navigated away while the reveal was in flight", async () => {
    mockBrowseRemoteMode.mockReturnValue(true);
    (state as unknown as Record<string, unknown>).mode = "local";
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    mockVault.match.mockImplementation(async () => ({
      items: [{ ...saved, site: "localhost:3000", url: "http://localhost:3000/" }],
    }));
    const reveal = deferred<unknown>();
    mockVault.reveal.mockImplementation(() => reveal.promise);
    const view = render(<BrowserPanel stateKey={TAB} mode="full" host="" />);
    await waitFor(() => expect(view.container.querySelector("iframe")?.getAttribute("src")).toContain("__grant=GRANT123"));
    const iframe = view.container.querySelector("iframe")!;
    const post = vi.spyOn(iframe.contentWindow as Window, "postMessage");
    fireEvent.click(screen.getByLabelText("Fill saved login"));
    fireEvent.click(await screen.findByRole("button", { name: /alice/ }));

    (state as unknown as Record<string, unknown>).url = "http://localhost:4000/";
    view.rerender(<BrowserPanel stateKey={TAB} mode="full" host="" />);
    await act(async () => reveal.resolve(revealed));

    expect(post).not.toHaveBeenCalled();
  });

  it("does not type a login when the picker was cancelled while the reveal was in flight", async () => {
    const { reveal } = await pickWithRevealPending();

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await act(async () => reveal.resolve(revealed));

    expect(mockChrome.sendVaultFill).not.toHaveBeenCalled();
  });

  it.each(["about:blank", "chrome-error://chromewebdata/"])("hides the key button and opens no picker on %s", async (url) => {
    (state as unknown as Record<string, unknown>).url = url;
    renderChrome();
    await screen.findByTestId("chrome-viewport");

    expect(screen.queryByLabelText("Fill saved login")).toBeNull();
    const onRequestFill = mockChrome.props?.onVaultRequestFill as (() => void) | undefined;
    act(() => onRequestFill?.());
    expect(screen.queryByText("Fill saved login")).toBeNull();
  });

  it("ignores a login captured on a non-http page", async () => {
    (state as unknown as Record<string, unknown>).url = "about:blank";
    renderChrome();
    await screen.findByTestId("chrome-viewport");
    const onCaptured = mockChrome.props?.onVaultCaptured as ((cred: Login) => void) | undefined;
    act(() => onCaptured!({ username: "alice", password: "pw-1" }));

    expect(screen.queryByRole("region", { name: "Save login" })).toBeNull();
  });

  it("a second login with another username never updates the first login's saved item", async () => {
    const firstMatch = deferred<{ items: unknown[] }>();
    mockVault.match.mockImplementationOnce(() => firstMatch.promise);
    renderChrome();
    await screen.findByTestId("chrome-viewport");
    const onCaptured = mockChrome.props?.onVaultCaptured as ((cred: Login) => void) | undefined;

    act(() => onCaptured!({ username: "alice", password: "pw-1" }));
    await waitFor(() => expect(mockVault.match).toHaveBeenCalledTimes(1));
    act(() => onCaptured!({ username: "bob", password: "pw-2" }));
    const banner = await screen.findByRole("region", { name: "Save login" });
    await within(banner).findByRole("button", { name: "Save" });

    // alice's match resolves last, with alice's item; bob's banner must not adopt it.
    await act(async () => firstMatch.resolve({ items: [saved] }));
    fireEvent.click(within(banner).getByRole("button", { name: /^(Save|Update)$/ }));

    await waitFor(() => expect(mockVault.create).toHaveBeenCalledWith(expect.objectContaining({ username: "bob" }), TAB));
    expect(mockVault.update).not.toHaveBeenCalled();
  });
});
