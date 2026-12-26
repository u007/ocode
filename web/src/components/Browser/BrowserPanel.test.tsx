import { render, waitFor, act, fireEvent, screen, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import type { StateKey } from "../../lib/browserStore";
import type { RemoteHostStatusState } from "../../hooks/useRemoteHostStatus";
import { __resetHtrSharedForTests } from "../../hooks/useHtrConnection";
import { normalizeBrowseURL as realNormalizeBrowseURL } from "../../lib/browseURL";

const mockBypass = vi.hoisted(() => vi.fn(async () => {}));
const mockHtrNotice = vi.hoisted(() => vi.fn(() => ""));
const mockHostStatus = vi.hoisted(() => vi.fn());
// The stall bound after which a still-connecting host shows its message. Tests lower
// it to hit that path without waiting a real minute.
const stall = vi.hoisted(() => ({ ms: 60_000 }));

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
  beginDomInspect: vi.fn(() => 1),
  setDomTree: vi.fn(),
  setDomError: vi.fn(),
  selectDomNode: vi.fn(),
  hoverDomNode: vi.fn(),
  setDomPick: vi.fn(),
};
vi.mock("../../lib/browserStore", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../lib/browserStore")>();
  return {
    ...actual,
    useBrowserStore: (_key: string) => ({ ...state }),
    useBrowserActions: () => actions,
  };
});
vi.mock("../../hooks/useRemoteHostStatus", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../hooks/useRemoteHostStatus")>();
  return {
    ...actual,
    get REMOTE_STALL_AFTER_MS() {
      return stall.ms;
    },
    useRemoteHostStatus: (...a: unknown[]) => mockHostStatus(...a),
  };
});
const mockIsRemoteSession = vi.hoisted(() => vi.fn(() => false));
const mockGetBrowseBase = vi.hoisted(() => vi.fn(async (_host: string) => "http://127.0.0.1:54321"));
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
  mintBrowseGrant: mockMintGrant,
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
  stall.ms = 60_000;
  mockHostStatus.mockReturnValue({
    status: null,
    loading: false,
    error: null,
    busy: "idle",
    stalled: false,
    escalation: "none",
    refresh: vi.fn(),
    connect: vi.fn(),
    reconnect: vi.fn(),
    restart: vi.fn(),
  } satisfies RemoteHostStatusState);
  mockVault.status.mockImplementation(async () => ({ exists: true, unlocked: true }));
  mockVault.match.mockImplementation(async () => ({ items: [] }));
  mockGetBrowseBase.mockImplementation(async () => "http://127.0.0.1:54321");
  mockMintGrant.mockImplementation(async () => "GRANT123");
  mockHtrNotice.mockReturnValue("");
  mockGetHtrStatus.mockImplementation(async () => ({ enabled: true, running: false }));
  mockListHtrTabs.mockImplementation(async () => ({
    tabs: [{ id: 42, url: "https://example.com/", title: "", active: true, browser: "chrome" }],
  }));
  mockIsRemoteSession.mockReturnValue(false);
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

function outdatedHostState(): RemoteHostStatusState {
  return {
    status: {
      host: "user@box",
      connected: true,
      version: "0.9.65",
      local_version: "0.9.66",
      outdated: true,
      pid: 1,
    },
    loading: false,
    error: null,
    busy: "idle",
    stalled: false,
    escalation: "none",
    refresh: vi.fn(),
    connect: vi.fn(),
    reconnect: vi.fn(),
    restart: vi.fn(),
  };
}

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

  it("shows the outdated remote server warning inside the browser panel", async () => {
    mockHostStatus.mockReturnValue(outdatedHostState());
    render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    const banner = await screen.findByTestId("remote-version-banner");
    expect(banner).toHaveTextContent("Remote server v0.9.65 is older than this app v0.9.66.");
    expect(mockHostStatus).toHaveBeenCalledWith("user@box", true);
  });

  it("hides the outdated remote server warning on an inactive browser panel", async () => {
    mockHostStatus.mockReturnValue(outdatedHostState());
    render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" active={false} />);
    await waitFor(() => expect(screen.getByTestId("chrome-viewport")).toBeTruthy());
    expect(screen.queryByTestId("remote-version-banner")).toBeNull();
    expect(mockHostStatus).not.toHaveBeenCalled();
  });

  it("does not show the remote server warning in a local project's browser panel", async () => {
    render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="" />);
    await waitFor(() => expect(screen.getByTestId("chrome-viewport")).toBeTruthy());
    expect(screen.queryByTestId("remote-version-banner")).toBeNull();
    expect(mockHostStatus).not.toHaveBeenCalled();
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

  it("mode null on a remote project mounts ChromeViewport for that host", async () => {
    (state as unknown as Record<string, unknown>).mode = null;
    (state as unknown as Record<string, unknown>).url = "https://example.com/";
    const { container } = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    await waitFor(() => expect(container.querySelector("[data-testid='chrome-viewport']")?.getAttribute("data-host")).toBe("user@box"));
    expect(container.querySelector("iframe")).toBeNull();
  });

  it("a remote project never mounts ChromeViewport before its browse config resolves", async () => {
    let resolveBase: (base: string) => void = () => {};
    mockGetBrowseBase.mockImplementationOnce(() => new Promise<string>((resolve) => {
      resolveBase = resolve;
    }));
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    const { container } = render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="user@box" />);
    await act(async () => {});
    expect(mockChrome.props).toBeNull();
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();

    await act(async () => {
      resolveBase("http://localhost:40263");
    });
    await waitFor(() => expect(mockChrome.props?.browseBase).toBe("http://localhost:40263"));
    expect(mockChrome.props?.host).toBe("user@box");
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

  it("collapsed mounts no surface", () => {
    (state as unknown as Record<string, unknown>).collapsed = true;
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector("iframe")).toBeNull();
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("shows TLS bypass banner when error is TLS certificate", async () => {
    state.error = "TLS certificate not trusted — x509: certificate signed by unknown authority";
    (state as unknown as Record<string, unknown>).url = "https://192.168.0.99:3000/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector('[data-testid="tls-bypass-banner"]')).toBeTruthy();
    expect(container.textContent).toContain("Certificate isn’t trusted");
    expect(container.textContent).toContain("192.168.0.99:3000");
  });

  it("does not show TLS banner for non-TLS errors", async () => {
    state.error = "connection refused";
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
    (state as unknown as Record<string, unknown>).url = "https://[::1]:8443/";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    expect(container.querySelector('[data-testid="tls-bypass-banner"]')).toBeTruthy();
    expect(container.textContent).toContain("[::1]:8443");
  });

  it("calls bypassBrowseTLS on Continue anyway for a private host", async () => {
    state.error = "TLS certificate not trusted — x509: unknown authority";
    (state as unknown as Record<string, unknown>).url = "https://192.168.0.99:3000/page";
    const { container } = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    const btn = container.querySelector('[data-testid="tls-bypass-banner"] button') as HTMLButtonElement;
    expect(btn).toBeTruthy();
    const { fireEvent } = await import("@testing-library/react");
    await act(async () => {
      fireEvent.click(btn);
    });
    await waitFor(() => expect(mockBypass).toHaveBeenCalledWith("tab:abc", "192.168.0.99:3000", ""));
  });

  it("shows the Not secure warning for a loopback https page in chrome mode", async () => {
    state.url = "https://localhost:3510/admin";
    (state as unknown as Record<string, unknown>).mode = "chrome";
    render(<BrowserPanel stateKey={TAB_KEY} mode="full" host="" />);
    expect(await screen.findByTestId("loopback-insecure-banner")).toHaveTextContent("Not secure");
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
    expect(container.querySelector("[data-testid='chrome-viewport']")).toBeNull();
  });

  it("a failed origin read becomes the tab's visible error", async () => {
    mockGetBrowseBase.mockImplementation(async () => { throw new Error("browse config: 502"); });
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", "Browse origin unavailable: browse config: 502"));
  });

  it("a slow origin read for a previous host never installs that host's origin", async () => {
    (state as unknown as Record<string, unknown>).url = "http://localhost:3000/";
    let resolveLocal: ((base: string) => void) | null = null;
    mockGetBrowseBase.mockImplementation((host: string) => {
      if (host === "") return new Promise<string>((resolve) => { resolveLocal = resolve; });
      return Promise.resolve("http://localhost:40263");
    });
    const view = render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
    view.rerender(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(mockChrome.props?.browseBase).toBe("http://localhost:40263"));
    await act(async () => { resolveLocal!("http://127.0.0.1:1"); });
    expect(mockChrome.props?.browseBase).toBe("http://localhost:40263");
    expect(mockChrome.props?.host).toBe("user@box");
  });

  it("retries a connecting remote host after its 503, then mounts the viewport", async () => {
    mockGetBrowseBase
      .mockImplementationOnce(async () => { throw new Error("browse config: 503"); })
      .mockImplementationOnce(async () => "http://localhost:40263");
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(mockChrome.props?.browseBase).toBe("http://localhost:40263"), { timeout: 4000 });
    expect(mockGetBrowseBase).toHaveBeenCalledTimes(2);
    expect(actions.setError).not.toHaveBeenCalled();
  });

  it("a remote host still connecting past the stall bound shows the message once and keeps polling", async () => {
    stall.ms = 0;
    mockGetBrowseBase.mockImplementation(async () => { throw new Error("browse config: 503"); });
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", "Remote host user@box is still connecting."));
    // Polling continues past the message: a second read is made after CONNECT_RETRY_MS.
    await waitFor(() => expect(mockGetBrowseBase.mock.calls.length).toBeGreaterThanOrEqual(2), { timeout: 4000 });
    expect(actions.setError).toHaveBeenCalledTimes(1);
    expect(mockChrome.props).toBeNull();
  });

  it("the still-connecting message is shown once, then a later successful read clears it and mounts the viewport", async () => {
    stall.ms = 0;
    mockGetBrowseBase
      .mockImplementationOnce(async () => { throw new Error("browse config: 503"); })
      .mockImplementationOnce(async () => "http://localhost:40263");
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(mockChrome.props?.browseBase).toBe("http://localhost:40263"), { timeout: 4000 });
    expect(mockChrome.props?.host).toBe("user@box");
    expect(mockGetBrowseBase).toHaveBeenCalledTimes(2);
    expect(actions.setError.mock.calls).toEqual([
      ["tab:abc", "Remote host user@box is still connecting."],
      ["tab:abc", null],
    ]);
  });

  it("Reload while the still-connecting message is shown does not clear it before the next read", async () => {
    stall.ms = 0;
    mockGetBrowseBase
      .mockImplementationOnce(async () => { throw new Error("browse config: 503"); })
      .mockImplementationOnce(() => new Promise<string>(() => {}));
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", "Remote host user@box is still connecting."));
    fireEvent.click(screen.getByLabelText("Reload"));
    await waitFor(() => expect(mockGetBrowseBase).toHaveBeenCalledTimes(2));
    expect(actions.setError.mock.calls).toEqual([["tab:abc", "Remote host user@box is still connecting."]]);
  });

  it("Reload starts the origin read again after a failed read, then mounts the viewport", async () => {
    mockGetBrowseBase
      .mockImplementationOnce(async () => { throw new Error("browse config: 502"); })
      .mockImplementationOnce(async () => "http://localhost:40263");
    render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="user@box" />);
    await waitFor(() => expect(actions.setError).toHaveBeenCalledWith("tab:abc", "Browse origin unavailable: browse config: 502"));
    expect(mockChrome.props).toBeNull();

    fireEvent.click(screen.getByLabelText("Reload"));

    await waitFor(() => expect(mockChrome.props?.browseBase).toBe("http://localhost:40263"));
    expect(mockGetBrowseBase).toHaveBeenCalledTimes(2);
    expect(mockChrome.props?.host).toBe("user@box");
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

  it("host '' shows the key button; picking a login types it over the socket", async () => {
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

  it("keeps the host the login was submitted from even after the panel's url moves on", async () => {
    const view = renderChrome("");
    await screen.findByTestId("chrome-viewport");
    const onCaptured = mockChrome.props?.onVaultCaptured as ((cred: Login) => void) | undefined;
    act(() => onCaptured!({ username: "alice", password: "pw-1" }));
    expect(await screen.findByText("Save login?")).toBeInTheDocument();

    // A login submit can navigate the page to another host (SSO redirect).
    (state as unknown as Record<string, unknown>).url = "https://sso.example/";
    view.rerender(<BrowserPanel stateKey={TAB} mode="full" host="" />);

    const banner = screen.getByRole("region", { name: "Save login" });
    expect(within(banner).getByText("example.com")).toBeInTheDocument();
    expect(within(banner).queryByText("sso.example")).toBeNull();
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

  it("a remote tab shows neither the key button nor the save banner", async () => {
    renderChrome("user@box");
    await screen.findByTestId("chrome-viewport");
    expect(screen.queryByLabelText("Fill saved login")).toBeNull();
    expect(screen.queryByRole("region", { name: "Save login" })).toBeNull();
    expect(mockChrome.props?.onVaultCaptured).toBeUndefined();
    expect(mockChrome.props?.onVaultRequestFill).toBeUndefined();
    expect(mockVault.match).not.toHaveBeenCalled();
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

  it("runs a console prompt expression over the CDP socket and echoes it", async () => {
    const cdpSends: unknown[] = [];
    const onSend = (e: Event) => cdpSends.push((e as CustomEvent).detail);
    window.addEventListener("cdp:send", onSend);
    try {
      render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host="" />);
      await screen.findByTestId("chrome-viewport");
      fireEvent.click(screen.getByLabelText("Expand console"));
      const input = screen.getByLabelText("Console input");
      fireEvent.change(input, { target: { value: "document.title" } });
      fireEvent.keyDown(input, { key: "Enter" });
      expect(cdpSends).toEqual([{ t: "eval", expression: "document.title", stateKey: "tab:abc" }]);
      expect(actions.pushConsole).toHaveBeenCalledWith(
        "tab:abc",
        expect.objectContaining({ level: "log", text: "> document.title" }),
      );
    } finally {
      window.removeEventListener("cdp:send", onSend);
    }
  });

  it("reports a console eval when no browser page is mounted", () => {
    const cdpSends: unknown[] = [];
    const onSend = (e: Event) => cdpSends.push((e as CustomEvent).detail);
    window.addEventListener("cdp:send", onSend);
    try {
      render(<BrowserPanel stateKey={"tab:abc" as any} mode="full" host={null} />);
      fireEvent.click(screen.getByLabelText("Expand console"));
      const input = screen.getByLabelText("Console input");
      fireEvent.change(input, { target: { value: "1 + 1" } });
      fireEvent.keyDown(input, { key: "Enter" });
      expect(cdpSends).toEqual([]);
      expect(actions.pushConsole).toHaveBeenCalledWith(
        "tab:abc",
        expect.objectContaining({ level: "error", text: expect.stringContaining("No browser page is connected") }),
      );
    } finally {
      window.removeEventListener("cdp:send", onSend);
    }
  });
});
