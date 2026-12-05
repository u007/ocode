import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { SaveLoginBanner, type PendingLogin } from "./SaveLoginBanner";
import { api, ApiError } from "../../api/client";
import type { VaultItemMeta } from "../../api/types";

vi.mock("../../api/client", () => {
  class ApiError extends Error {
    readonly status: number;
    constructor(message: string, status: number) {
      super(message);
      this.name = "ApiError";
      this.status = status;
    }
  }
  return {
    ApiError,
    api: {
      vaultStatus: vi.fn(),
      vaultUnlock: vi.fn(),
      vaultMatch: vi.fn(),
      vaultReveal: vi.fn(),
      vaultCreate: vi.fn(),
      vaultUpdate: vi.fn(),
    },
  };
});

const KEY = "side:chat:abc";
// The query and fragment must not reach the stored URL.
const LOGIN: PendingLogin = { username: "alice", password: "hunter2-XYZ", pageUrl: "https://example.com/login?next=/x#top" };
const mockStatus = vi.mocked(api.vaultStatus);
const mockUnlock = vi.mocked(api.vaultUnlock);
const mockMatch = vi.mocked(api.vaultMatch);
const mockReveal = vi.mocked(api.vaultReveal);
const mockCreate = vi.mocked(api.vaultCreate);
const mockUpdate = vi.mocked(api.vaultUpdate);

beforeEach(() => {
  vi.clearAllMocks();
  mockStatus.mockResolvedValue({ exists: true, unlocked: true });
  mockMatch.mockResolvedValue({ items: [] });
  mockCreate.mockResolvedValue({} as never);
  mockUpdate.mockResolvedValue({} as never);
});

describe("SaveLoginBanner", () => {
  it("creates a new login for the snapshotted host and path, with no query or fragment", async () => {
    const onDone = vi.fn();
    render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={onDone} />);

    fireEvent.click(await screen.findByRole("button", { name: "Save" }));

    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mockMatch).toHaveBeenCalledWith(LOGIN.pageUrl, KEY);
    expect(mockCreate).toHaveBeenCalledWith(
      { site: "example.com", url: "https://example.com/login", title: "example.com", username: "alice", password: "hunter2-XYZ" },
      KEY,
    );
    expect(mockUpdate).not.toHaveBeenCalled();
  });

  it("updates the existing login for the same username, sending the full stored record", async () => {
    mockMatch.mockResolvedValue({
      items: [{ id: "7", site: "example.com", url: "https://example.com/", title: "Ex", username: "alice" }],
    });
    mockReveal.mockResolvedValue({
      id: "7", site: "example.com", url: "https://example.com/", title: "Ex", username: "alice",
      password: "old", notes: "keep me", created: "c", updated: "u",
    });
    const onDone = vi.fn();
    render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={onDone} />);

    fireEvent.click(await screen.findByRole("button", { name: "Update" }));

    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(mockReveal).toHaveBeenCalledWith("7", KEY);
    expect(mockUpdate).toHaveBeenCalledWith(
      "7",
      { site: "example.com", url: "https://example.com/", title: "Ex", username: "alice", notes: "keep me", password: "hunter2-XYZ" },
      KEY,
    );
    expect(mockCreate).not.toHaveBeenCalled();
  });

  it("creates rather than updates when the stored login has a different username", async () => {
    mockMatch.mockResolvedValue({
      items: [{ id: "9", site: "example.com", url: "https://example.com/", title: "", username: "bob" }],
    });
    render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={vi.fn()} />);

    fireEvent.click(await screen.findByRole("button", { name: "Save" }));

    await waitFor(() => expect(mockCreate).toHaveBeenCalled());
    expect(mockUpdate).not.toHaveBeenCalled();
  });

  it("offers an inline unlock when locked, then the save once unlocked", async () => {
    mockStatus
      .mockResolvedValueOnce({ exists: true, unlocked: false })
      .mockResolvedValueOnce({ exists: true, unlocked: true });
    mockUnlock.mockResolvedValue({ unlocked: true });
    render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={vi.fn()} />);

    fireEvent.change(await screen.findByLabelText("Vault master password"), { target: { value: "master-pw" } });
    fireEvent.click(screen.getByRole("button", { name: "Unlock" }));

    expect(mockUnlock).toHaveBeenCalledWith("master-pw", KEY);
    expect(await screen.findByRole("button", { name: "Save" })).toBeInTheDocument();
  });

  it("offers only Dismiss when no vault exists", async () => {
    mockStatus.mockResolvedValue({ exists: false, unlocked: false });
    const onDone = vi.fn();
    render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={onDone} />);

    expect(await screen.findByText(/No password vault yet — create one in Settings → Passwords/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onDone).toHaveBeenCalled();
    expect(mockCreate).not.toHaveBeenCalled();
  });

  it("dismisses without saving", async () => {
    const onDone = vi.fn();
    render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={onDone} />);
    fireEvent.click(await screen.findByRole("button", { name: "Never mind" }));
    expect(onDone).toHaveBeenCalled();
    expect(mockCreate).not.toHaveBeenCalled();
  });

  it("refuses to update another username's item when the login changes while its match is pending", async () => {
    let resolveFirst!: (v: { items: VaultItemMeta[] }) => void;
    mockMatch.mockImplementationOnce(() => new Promise((r) => { resolveFirst = r; }));
    mockReveal.mockResolvedValue({
      id: "7", site: "example.com", url: "https://example.com/", title: "", username: "alice",
      password: "old", notes: "", created: "c", updated: "u",
    });
    const view = render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={vi.fn()} />);
    await waitFor(() => expect(mockMatch).toHaveBeenCalledTimes(1));

    // The same banner now holds bob's login; bob has no saved login of his own.
    view.rerender(<SaveLoginBanner stateKey={KEY} login={{ ...LOGIN, username: "bob", password: "pw-bob" }} onDone={vi.fn()} />);
    await screen.findByRole("button", { name: "Save" });

    // alice's match resolves last, with alice's item.
    await act(async () => resolveFirst({ items: [{ id: "7", site: "example.com", url: "https://example.com/", title: "", username: "alice" }] }));
    fireEvent.click(screen.getByRole("button", { name: /^(Save|Update)$/ }));

    expect(await screen.findByRole("alert")).toHaveTextContent("nothing was saved");
    expect(mockReveal).not.toHaveBeenCalled();
    expect(mockUpdate).not.toHaveBeenCalled();
    expect(mockCreate).not.toHaveBeenCalled();
  });

  it("shows the save error, keeps the banner open, and never renders the password", async () => {
    mockCreate.mockRejectedValue(new ApiError("server error", 500));
    const onDone = vi.fn();
    const { container } = render(<SaveLoginBanner stateKey={KEY} login={LOGIN} onDone={onDone} />);

    fireEvent.click(await screen.findByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("server error");
    expect(onDone).not.toHaveBeenCalled();
    expect(container.textContent).not.toContain("hunter2-XYZ");
  });
});
