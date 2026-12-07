import { describe, it, expect, vi, beforeEach } from "vitest";
import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { CredentialPicker } from "./CredentialPicker";
import { ScopedDialog, ScopedDialogContent } from "../ui/scoped-dialog";
import { api, ApiError } from "../../api/client";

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
    },
  };
});

const KEY = "side:chat:abc";
const PAGE = "https://example.com/login";
const mockStatus = vi.mocked(api.vaultStatus);
const mockUnlock = vi.mocked(api.vaultUnlock);
const mockMatch = vi.mocked(api.vaultMatch);
const mockReveal = vi.mocked(api.vaultReveal);

// The picker titles itself through the dialog primitives, so it must sit inside
// a ScopedDialog, as it does in the browser panel.
function Harness(props: { pageUrl?: string; onPick: (c: { username: string; password: string }) => void; onClose?: () => void }) {
  const [target, setTarget] = useState<HTMLDivElement | null>(null);
  return (
    <div ref={setTarget}>
      <ScopedDialog open container={target}>
        <ScopedDialogContent>
          <CredentialPicker
            stateKey={KEY}
            pageUrl={props.pageUrl ?? PAGE}
            onPick={props.onPick}
            onClose={props.onClose ?? vi.fn()}
          />
        </ScopedDialogContent>
      </ScopedDialog>
    </div>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("CredentialPicker", () => {
  it("says so when no vault exists", async () => {
    mockStatus.mockResolvedValue({ exists: false, unlocked: false });
    render(<Harness onPick={vi.fn()} />);
    expect(await screen.findByText(/No password vault yet — create one in Settings → Passwords/)).toBeInTheDocument();
    expect(mockMatch).not.toHaveBeenCalled();
  });

  it("unlocks a locked vault, clears the master input, then lists matches", async () => {
    mockStatus
      .mockResolvedValueOnce({ exists: true, unlocked: false })
      .mockResolvedValueOnce({ exists: true, unlocked: true });
    mockUnlock.mockResolvedValue({ unlocked: true });
    mockMatch.mockResolvedValue({ items: [{ id: "1", site: "example.com", url: PAGE, title: "", username: "alice" }] });
    render(<Harness onPick={vi.fn()} />);

    const input = await screen.findByLabelText("Vault master password");
    fireEvent.change(input, { target: { value: "master-pw" } });
    fireEvent.click(screen.getByRole("button", { name: "Unlock" }));

    expect(mockUnlock).toHaveBeenCalledWith("master-pw", KEY);
    expect(await screen.findByText("alice")).toBeInTheDocument();
    expect(mockMatch).toHaveBeenCalledWith(PAGE, KEY);
  });

  it("shows the wrong-password error on a 401 and clears the master input", async () => {
    mockStatus.mockResolvedValue({ exists: true, unlocked: false });
    mockUnlock.mockRejectedValue(new ApiError("unauthorized", 401));
    render(<Harness onPick={vi.fn()} />);

    const input = await screen.findByLabelText("Vault master password");
    fireEvent.change(input, { target: { value: "nope" } });
    fireEvent.click(screen.getByRole("button", { name: "Unlock" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("Wrong master password");
    expect((screen.getByLabelText("Vault master password") as HTMLInputElement).value).toBe("");
  });

  it("reveals the picked login and passes username and password to onPick", async () => {
    mockStatus.mockResolvedValue({ exists: true, unlocked: true });
    mockMatch.mockResolvedValue({ items: [{ id: "7", site: "example.com", url: PAGE, title: "", username: "alice" }] });
    mockReveal.mockResolvedValue({
      id: "7", site: "example.com", url: PAGE, title: "", username: "alice", password: "pw-7", notes: "", created: "", updated: "",
    });
    const onPick = vi.fn();
    render(<Harness onPick={onPick} />);

    fireEvent.click(await screen.findByRole("button", { name: /alice/ }));

    await waitFor(() => expect(onPick).toHaveBeenCalledWith({ username: "alice", password: "pw-7" }));
    expect(mockReveal).toHaveBeenCalledWith("7", KEY);
  });

  it("says there are no saved logins for the host when none match", async () => {
    mockStatus.mockResolvedValue({ exists: true, unlocked: true });
    mockMatch.mockResolvedValue({ items: [] });
    render(<Harness onPick={vi.fn()} />);
    expect(await screen.findByText("No saved logins for example.com.")).toBeInTheDocument();
  });

  it("surfaces a reveal failure and does not call onPick", async () => {
    mockStatus.mockResolvedValue({ exists: true, unlocked: true });
    mockMatch.mockResolvedValue({ items: [{ id: "7", site: "example.com", url: PAGE, title: "", username: "alice" }] });
    mockReveal.mockRejectedValue(new Error("forbidden"));
    const onPick = vi.fn();
    render(<Harness onPick={onPick} />);

    fireEvent.click(await screen.findByRole("button", { name: /alice/ }));

    expect(await screen.findByRole("alert")).toHaveTextContent("forbidden");
    expect(onPick).not.toHaveBeenCalled();
  });

  it("explains a page with no host instead of checking the vault", () => {
    render(<Harness pageUrl="about:blank" onPick={vi.fn()} />);
    expect(screen.getByText("This page has no host to match saved logins against.")).toBeInTheDocument();
    expect(mockStatus).not.toHaveBeenCalled();
  });
});
