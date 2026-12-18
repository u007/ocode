import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import PermissionsForm from "./PermissionsForm";
import { api } from "../../api/client";

vi.mock("../../stores/chatStore", () => ({
  ChatStoreProvider: ({ children }: { children: React.ReactNode }) => children,
  useChatState: () => ({}),
  useChatDispatch: () => vi.fn(),
  useChatSelector: (_sel: unknown) => undefined,
}));

vi.mock("../../api/client", () => ({
  api: {
    getPermissions: vi.fn(),
    getAutoPermissionConfig: vi.fn(),
    setPermissionMode: vi.fn(),
    getPermissionModeConfig: vi.fn(),
    setPermissionModeConfig: vi.fn(),
    setAutoPermissionConfig: vi.fn(),
    setPermissionModel: vi.fn(),
    setYolo: vi.fn(),
    getPermissionConcerns: vi.fn(),
    getAllowedHosts: vi.fn(),
    setAllowedHosts: vi.fn(),
    getPermissionContentGuard: vi.fn(),
    setPermissionContentGuard: vi.fn(),
    listAutoGrants: vi.fn(),
    revokeAutoGrant: vi.fn(),
  },
}));

const mockGetGuard = vi.mocked(api.getPermissionContentGuard);
const mockSetGuard = vi.mocked(api.setPermissionContentGuard);

const AUTO = {
  enabled: false,
  allow_destructive: false,
  prompt: "",
  max_context_bytes: 0,
  max_context_sources: 0,
  max_context_lines_per_source: 0,
  min_confidence: 0.85,
};

function setup(urls: string[] = [], browserEnabled = true) {
  vi.clearAllMocks();
  vi.mocked(api.getPermissions).mockResolvedValue({
    mode: "normal",
    auto_allow: false,
    sandbox_supported: true,
    effective_behavior: "confined",
    rules: [],
    bash_rules: [],
  } as never);
  vi.mocked(api.getAutoPermissionConfig).mockResolvedValue(AUTO as never);
  vi.mocked(api.getPermissionModeConfig).mockResolvedValue({ mode: "normal" } as never);
  vi.mocked(api.getPermissionConcerns).mockResolvedValue({ concerns: [] } as never);
  vi.mocked(api.getAllowedHosts).mockResolvedValue({ hosts: [] } as never);
  mockGetGuard.mockResolvedValue({ allowed_urls: urls, browser_enabled: browserEnabled } as never);
  mockSetGuard.mockImplementation(async (cfg) => ({
    allowed_urls: cfg.allowed_urls,
    browser_enabled: cfg.browser_enabled,
  }) as never);
  vi.mocked(api.setAutoPermissionConfig).mockResolvedValue({} as never);
}

describe("PermissionsForm browser content guardrails", () => {
  beforeEach(() => setup(["shop.example/checkout"], true));

  it("renders loaded URLs and the enabled toggle", async () => {
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");

    expect(screen.getByLabelText("Content guard allowed URL shop.example/checkout")).toBeTruthy();
    const toggle = screen.getByLabelText("Enable browser content guardrails") as HTMLInputElement;
    expect(toggle.checked).toBe(true);
  });

  it("renders the toggle off when the server says browser_enabled is false", async () => {
    setup([], false);
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");
    const toggle = screen.getByLabelText("Enable browser content guardrails") as HTMLInputElement;
    expect(toggle.checked).toBe(false);
  });

  it("toggling off and saving sends browser_enabled=false with the URLs", async () => {
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");

    fireEvent.click(screen.getByLabelText("Enable browser content guardrails"));
    fireEvent.click(screen.getByText("Save"));

    await waitFor(() => expect(mockSetGuard).toHaveBeenCalledTimes(1));
    expect(mockSetGuard).toHaveBeenCalledWith({
      allowed_urls: ["shop.example/checkout"],
      browser_enabled: false,
    });
  });

  it("adds a URL prefix and saves it", async () => {
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");

    const input = screen.getByLabelText("New content guard allowed URL");
    fireEvent.change(input, { target: { value: "  docs.example.com/guide " } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getByLabelText("Content guard allowed URL docs.example.com/guide")).toBeTruthy();

    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(mockSetGuard).toHaveBeenCalledTimes(1));
    expect(mockSetGuard).toHaveBeenCalledWith({
      allowed_urls: ["shop.example/checkout", "docs.example.com/guide"],
      browser_enabled: true,
    });
  });

  it("saves a URL still typed in the add row when Save is clicked without Enter", async () => {
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");

    fireEvent.change(screen.getByLabelText("New content guard allowed URL"), {
      target: { value: "  staging.example.net " },
    });
    fireEvent.click(screen.getByText("Save"));

    await waitFor(() => expect(mockSetGuard).toHaveBeenCalledTimes(1));
    expect(mockSetGuard).toHaveBeenCalledWith({
      allowed_urls: ["shop.example/checkout", "staging.example.net"],
      browser_enabled: true,
    });
  });

  it("removes a URL row and saves the remaining list", async () => {
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");

    fireEvent.click(screen.getByLabelText("Remove content guard URL shop.example/checkout"));
    fireEvent.click(screen.getByText("Save"));

    await waitFor(() => expect(mockSetGuard).toHaveBeenCalledTimes(1));
    expect(mockSetGuard).toHaveBeenCalledWith({
      allowed_urls: [],
      browser_enabled: true,
    });
  });

  it("keeps the staged toggle and shows the error when the save fails", async () => {
    mockSetGuard.mockRejectedValueOnce(new Error("save failed"));
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");

    fireEvent.click(screen.getByLabelText("Enable browser content guardrails"));
    fireEvent.click(screen.getByText("Save"));

    expect(await screen.findByText("save failed")).toBeTruthy();
    const toggle = screen.getByLabelText("Enable browser content guardrails") as HTMLInputElement;
    expect(toggle.checked).toBe(false);
  });

  it("does not call setPermissionContentGuard when nothing changed", async () => {
    render(<PermissionsForm />);
    await screen.findByText("Browser content guardrails");

    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(api.setAutoPermissionConfig).toHaveBeenCalledTimes(1));
    expect(mockSetGuard).not.toHaveBeenCalled();
  });
});
