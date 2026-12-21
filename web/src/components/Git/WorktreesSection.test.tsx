import type { ComponentProps } from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { GitWorktree } from "@/api/types";
import { ApiError } from "@/api/client";
import WorktreesSection, { savedPathForWorktree } from "./WorktreesSection";

const mocks = vi.hoisted(() => ({
  gitWorktrees: vi.fn(),
  gitWorktreeCreate: vi.fn(),
  gitWorktreeRemove: vi.fn(),
}));

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return { ...actual, api: mocks };
});

const main: GitWorktree = {
  path: "/proj",
  head: "aaaaaaa1111",
  branch: "main",
  detached: false,
  locked: false,
  prunable: false,
  is_main: true,
  is_current: true,
};

const linked: GitWorktree = {
  path: "/proj/.worktrees/feature/x",
  head: "bbbbbbb2222",
  branch: "feature/x",
  detached: false,
  locked: false,
  prunable: false,
  is_main: false,
  is_current: false,
};

function renderSection(
  overrides: Partial<ComponentProps<typeof WorktreesSection>> = {},
) {
  const props = {
    projectPath: "/proj",
    projectHost: undefined,
    expanded: true,
    onToggle: vi.fn(),
    onOpenWorktree: vi.fn().mockResolvedValue(undefined),
    className: "",
    ...overrides,
  };
  render(<WorktreesSection {...props} />);
  return props;
}

describe("WorktreesSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.gitWorktrees.mockResolvedValue([main, linked]);
  });

  it("fetches while collapsed so the header can flag unused checkouts, but renders no rows", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      { ...main, owner_session_count: 1 },
      { ...linked, owner_session_count: 0 },
      { ...linked, path: "/proj/.worktrees/feature/y", branch: "feature/y", owner_session_count: 0 },
    ]);
    renderSection({ expanded: false });
    await waitFor(() => expect(mocks.gitWorktrees).toHaveBeenCalledWith("/proj", { host: undefined }));

    const flag = await screen.findByTestId("worktrees-unused-flag");
    expect(flag.textContent).toContain("2 no session");
    expect(flag.getAttribute("title")).toContain("2 linked checkouts have no chat session");
    // Collapsed still means collapsed: the rows themselves are not mounted.
    expect(screen.queryByText("feature/x")).toBeNull();
  });

  it("shows no header flag when every checkout has a session", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      { ...main, owner_session_count: 1 },
      { ...linked, owner_session_count: 2 },
    ]);
    renderSection();
    await screen.findByText("feature/x");
    expect(screen.queryByTestId("worktrees-unused-flag")).toBeNull();
  });

  it("flags a failed list in the collapsed header instead of hiding it", async () => {
    mocks.gitWorktrees.mockRejectedValue(new Error("not a git repository"));
    renderSection({ expanded: false });

    const flag = await screen.findByTestId("worktrees-load-error-flag");
    expect(flag.textContent).toContain("unavailable");
    expect(flag.getAttribute("title")).toContain("not a git repository");
    // Still collapsed: the detailed alert lives in the expanded body.
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("lists checkouts with main and open markers", async () => {
    renderSection();
    await screen.findByText("feature/x");
    expect(mocks.gitWorktrees).toHaveBeenCalledWith("/proj", { host: undefined });
    expect(screen.getAllByText("main").length).toBeGreaterThan(0);
    const badge = screen.getByTestId("worktree-current-badge");
    expect(badge.textContent).toContain("Current");
    expect(screen.getByText("(2)")).toBeTruthy();
  });

  it("refuses to remove the main worktree, offering no remove button for it", async () => {
    renderSection();
    await screen.findByText("feature/x");
    expect(screen.queryByRole("button", { name: `Remove worktree ${main.path}` })).toBeNull();
    expect(screen.getByRole("button", { name: `Remove worktree ${linked.path}` })).toBeTruthy();
  });

  it("marks the checkout the project is already on and offers no Open button there", async () => {
    renderSection();
    const row = (await screen.findByText("feature/x")).closest("div.group") as HTMLElement;
    const mainRow = screen.getByText("/proj").closest("div.group") as HTMLElement;
    // The open checkout (main here) carries the Current badge + aria-current
    // and no Open button; the linked row has neither badge nor aria-current
    // and keeps an enabled Open button.
    expect(within(mainRow).getByTestId("worktree-current-badge").textContent).toContain("Current");
    expect(mainRow.getAttribute("data-current")).toBe("true");
    expect(mainRow.getAttribute("aria-current")).toBe("true");
    expect(within(mainRow).queryByRole("button", { name: "Open" })).toBeNull();
    expect(within(row).queryByTestId("worktree-current-badge")).toBeNull();
    expect(row.getAttribute("aria-current")).toBeNull();
    const openLinked = within(row).getByRole("button", { name: "Open" });
    expect((openLinked as HTMLButtonElement).disabled).toBe(false);
  });

  it("marks a linked checkout as current when it is the open project", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      { ...main, path: "/home/u/app", is_current: false },
      { ...linked, path: "/home/u/app/.worktrees/feature/x", is_current: true },
    ]);
    renderSection({ projectPath: "~/app/.worktrees/feature/x", projectHost: "devbox" });
    const linkedRow = (await screen.findByText("feature/x")).closest("div.group") as HTMLElement;
    const mainRow = screen.getByText("/home/u/app").closest("div.group") as HTMLElement;
    expect(within(linkedRow).getByTestId("worktree-current-badge")).toBeTruthy();
    expect(linkedRow.getAttribute("aria-current")).toBe("true");
    expect(within(linkedRow).queryByRole("button", { name: "Open" })).toBeNull();
    expect(within(mainRow).queryByTestId("worktree-current-badge")).toBeNull();
    expect(mainRow.getAttribute("aria-current")).toBeNull();
    expect((within(mainRow).getByRole("button", { name: "Open" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("disables Open on the other rows while a worktree is opening", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      { ...main, is_current: false },
      { ...linked, is_current: false },
    ]);
    renderSection({ onOpenWorktree: vi.fn(() => new Promise<void>(() => {})) });
    const row = (await screen.findByText("feature/x")).closest("div.group") as HTMLElement;
    const mainRow = screen.getByText("/proj").closest("div.group") as HTMLElement;
    fireEvent.click(within(row).getByRole("button", { name: "Open" }));
    await waitFor(() =>
      expect((within(mainRow).getByRole("button", { name: "Open" }) as HTMLButtonElement).disabled).toBe(true),
    );
  });

  it("opens a linked checkout through the handler", async () => {
    const props = renderSection();
    const row = (await screen.findByText("feature/x")).closest("div.group") as HTMLElement;
    fireEvent.click(within(row).getByRole("button", { name: "Open" }));
    await waitFor(() => expect(props.onOpenWorktree).toHaveBeenCalledWith(linked.path));
  });

  it("shows the reason when opening fails", async () => {
    renderSection({
      onOpenWorktree: vi.fn().mockRejectedValue(new Error("add project: denied")),
    });
    const row = (await screen.findByText("feature/x")).closest("div.group") as HTMLElement;
    fireEvent.click(within(row).getByRole("button", { name: "Open" }));
    expect(await screen.findByText(/add project: denied/)).toBeTruthy();
  });

  it("hides the Open action when no handler is given", async () => {
    renderSection({ onOpenWorktree: undefined });
    await screen.findByText("feature/x");
    expect(screen.queryByRole("button", { name: "Open" })).toBeNull();
  });

  it("lists a remote project's checkouts through its host, by the saved path", async () => {
    renderSection({ projectPath: "~/app", projectHost: "devbox" });
    await screen.findByText("feature/x");
    expect(mocks.gitWorktrees).toHaveBeenCalledWith("~/app", { host: "devbox" });
    expect(screen.queryByText(/local projects only/)).toBeNull();
  });

  it("creates and removes a remote project's checkouts through its host", async () => {
    mocks.gitWorktreeCreate.mockResolvedValue([main, linked]);
    mocks.gitWorktreeRemove.mockResolvedValue([main]);
    renderSection({ projectPath: "~/app", projectHost: "devbox" });
    await screen.findByText("feature/x");

    fireEvent.click(screen.getByRole("button", { name: /New/ }));
    fireEvent.change(screen.getByLabelText("Branch name"), { target: { value: "feat" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => expect(mocks.gitWorktreeCreate).toHaveBeenCalledWith("feat", "~/app", "devbox"));

    fireEvent.click(screen.getByRole("button", { name: `Remove worktree ${linked.path}` }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));
    await waitFor(() =>
      expect(mocks.gitWorktreeRemove).toHaveBeenCalledWith(linked.path, false, "~/app", "devbox"),
    );
  });

  it("opens a remote checkout under the saved ~ spelling", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      { ...main, path: "/home/u/app", is_current: true },
      { ...linked, path: "/home/u/app/.worktrees/feature/x", is_current: false },
    ]);
    const props = renderSection({ projectPath: "~/app", projectHost: "devbox" });
    const row = (await screen.findByText("feature/x")).closest("div.group") as HTMLElement;
    fireEvent.click(within(row).getByRole("button", { name: "Open" }));
    await waitFor(() => expect(props.onOpenWorktree).toHaveBeenCalledWith("~/app/.worktrees/feature/x"));
  });

  it("opens a remote main checkout as the saved project when open from a worktree", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      { ...main, path: "/home/u/app", is_current: false },
      { ...linked, path: "/home/u/app/.worktrees/feature/x", is_current: true },
    ]);
    const props = renderSection({ projectPath: "~/app/.worktrees/feature/x", projectHost: "devbox" });
    await screen.findByText("feature/x");
    const mainRow = screen.getByText("/home/u/app").closest("div.group") as HTMLElement;
    fireEvent.click(within(mainRow).getByRole("button", { name: "Open" }));
    await waitFor(() => expect(props.onOpenWorktree).toHaveBeenCalledWith("~/app"));
  });

  it("keeps Loading and asks again while the host is still connecting", async () => {
    mocks.gitWorktrees
      .mockRejectedValueOnce(new ApiError("connecting", 503, { stage: "remote-connecting" }))
      .mockResolvedValueOnce([main, linked]);
    renderSection({ projectPath: "~/app", projectHost: "devbox" });

    expect(screen.getByText("Loading…")).toBeTruthy();
    expect(await screen.findByText("feature/x", {}, { timeout: 4000 })).toBeTruthy();
    expect(mocks.gitWorktrees).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("stops the connecting retry on unmount", async () => {
    mocks.gitWorktrees.mockRejectedValue(new ApiError("connecting", 503, { stage: "remote-connecting" }));
    const { unmount } = render(
      <WorktreesSection
        projectPath="~/app"
        projectHost="devbox"
        expanded
        onToggle={vi.fn()}
        className=""
      />,
    );
    await waitFor(() => expect(mocks.gitWorktrees).toHaveBeenCalledTimes(1));
    unmount();
    await new Promise((resolve) => setTimeout(resolve, 2500));
    expect(mocks.gitWorktrees).toHaveBeenCalledTimes(1);
  });

  it("offers Retry after a load error and reloads on click", async () => {
    mocks.gitWorktrees
      .mockRejectedValueOnce(new Error("ssh timed out"))
      .mockResolvedValueOnce([main, linked]);
    renderSection({ projectPath: "~/app", projectHost: "devbox" });

    expect(await screen.findByRole("alert")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("feature/x")).toBeTruthy();
    expect(mocks.gitWorktrees).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows a load error inside the section", async () => {
    mocks.gitWorktrees.mockRejectedValue(new Error("not a git repository"));
    renderSection();
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.getByText(/not a git repository/)).toBeTruthy();
  });

  it("creates a worktree from the dialog and shows the refreshed list", async () => {
    const created: GitWorktree = { ...linked, path: "/proj/.worktrees/new", branch: "new", is_current: false };
    mocks.gitWorktreeCreate.mockResolvedValue([main, linked, created]);
    renderSection();
    await screen.findByText("feature/x");

    fireEvent.click(screen.getByRole("button", { name: /New/ }));
    const input = screen.getByLabelText("Branch name");
    fireEvent.change(input, { target: { value: "  new  " } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await waitFor(() => expect(mocks.gitWorktreeCreate).toHaveBeenCalledWith("new", "/proj", undefined));
    expect(await screen.findByText("(3)")).toBeTruthy();
  });

  it("keeps the create dialog open with git's reason when creation is refused", async () => {
    mocks.gitWorktreeCreate.mockRejectedValue(new Error("git worktree add failed: already checked out"));
    renderSection();
    await screen.findByText("feature/x");

    fireEvent.click(screen.getByRole("button", { name: /New/ }));
    fireEvent.change(screen.getByLabelText("Branch name"), { target: { value: "main" } });
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    expect(await screen.findByText(/already checked out/)).toBeTruthy();
    expect(screen.getByLabelText("Branch name")).toBeTruthy();
  });

  it("removes a checkout after confirmation", async () => {
    mocks.gitWorktreeRemove.mockResolvedValue([main]);
    renderSection();
    await screen.findByText("feature/x");

    fireEvent.click(screen.getByRole("button", { name: `Remove worktree ${linked.path}` }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));

    await waitFor(() => expect(mocks.gitWorktreeRemove).toHaveBeenCalledWith(linked.path, false, "/proj", undefined));
    expect(await screen.findByText("(1)")).toBeTruthy();
  });

  it("keeps the confirm open with git's refusal for a dirty checkout", async () => {
    mocks.gitWorktreeRemove.mockRejectedValue(new Error("contains modified or untracked files"));
    renderSection();
    await screen.findByText("feature/x");

    fireEvent.click(screen.getByRole("button", { name: `Remove worktree ${linked.path}` }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));

    expect(await screen.findByText(/modified or untracked files/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Remove" })).toBeTruthy();
  });

  it("offers Force delete after git refuses with 409, and force-removes on click", async () => {
    mocks.gitWorktreeRemove
      .mockRejectedValueOnce(new ApiError("contains modified or untracked files", 409))
      .mockResolvedValueOnce([main]);
    renderSection();
    await screen.findByText("feature/x");

    fireEvent.click(screen.getByRole("button", { name: `Remove worktree ${linked.path}` }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));

    expect(await screen.findByText(/modified or untracked files/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Force delete" }));

    await waitFor(() => expect(mocks.gitWorktreeRemove).toHaveBeenLastCalledWith(linked.path, true, "/proj", undefined));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(await screen.findByText("(1)")).toBeTruthy();
  });

  it("does not offer Force delete for a refusal that is not a 409", async () => {
    mocks.gitWorktreeRemove.mockRejectedValue(new ApiError("internal error", 500));
    renderSection();
    await screen.findByText("feature/x");

    fireEvent.click(screen.getByRole("button", { name: `Remove worktree ${linked.path}` }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));

    expect(await screen.findByText(/internal error/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Force delete" })).toBeNull();
    expect(screen.getByRole("button", { name: "Remove" })).toBeTruthy();
  });

  // ── Derived state ────────────────────────────────────────────────────────

  it("shows the checkout's divergence, dirtiness, owners and last commit", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      main,
      {
        ...linked,
        exists: true,
        dirty: 2,
        ahead: 3,
        behind: 0,
        contained_in_base: false,
        base_ref: "main",
        base_known: true,
        owner_sessions: [{ session_id: "ses_1" }],
        owner_session_count: 1,
        last_commit: "2026-10-28T12:00:00+08:00",
      },
    ]);
    renderSection();
    await screen.findByText("feature/x");

    const stateLine = screen.getByText(/↑3 vs main/);
    expect(stateLine.textContent).toContain("2 changed");
    expect(stateLine.textContent).toContain("1 session");
    expect(stateLine.textContent).toContain("last commit 2026-10-28");
    expect(stateLine.getAttribute("title")).toContain("Not contained in main");
  });

  it("reports containment without ever calling it merged", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      main,
      {
        ...linked,
        ahead: 0,
        behind: 0,
        contained_in_base: true,
        base_ref: "main",
        base_known: true,
        owner_session_count: 1,
      },
    ]);
    renderSection();
    await screen.findByText("feature/x");

    const stateLine = screen.getByText(/contained in main/);
    expect(stateLine.textContent).not.toContain("merged");
    expect(stateLine.getAttribute("title")).toContain("squash/rebase merges are not detected");
  });

  it("marks a linked checkout nobody has used, but never the main checkout", async () => {
    mocks.gitWorktrees.mockResolvedValue([
      { ...main, owner_session_count: 0 },
      { ...linked, owner_session_count: 0 },
    ]);
    renderSection();
    await screen.findByText("feature/x");

    const linkedRow = screen.getByText("/proj/.worktrees/feature/x").closest("div.group") as HTMLElement;
    const mainRow = screen.getByText("/proj").closest("div.group") as HTMLElement;
    expect(within(linkedRow).getByText("no session")).toBeTruthy();
    expect(within(mainRow).queryByText("no session")).toBeNull();
  });

  it("invents no derived state against an older server", async () => {
    // Every new field absent: the row may name the checkout, but it must not
    // claim it is clean, contained or unowned.
    mocks.gitWorktrees.mockResolvedValue([main, linked]);
    renderSection();
    await screen.findByText("feature/x");

    expect(screen.queryByText("no session")).toBeNull();
    expect(screen.queryByText(/changed/)).toBeNull();
    expect(screen.queryByText(/contained/)).toBeNull();
    expect(screen.queryByText(/↑/)).toBeNull();
  });
});

describe("savedPathForWorktree", () => {
  it("turns the host's absolute main path into the saved ~ spelling", () => {
    expect(savedPathForWorktree("/home/u/app", "~/app/.worktrees/feat", "/home/u/app/.worktrees/feat")).toBe("~/app");
  });

  it("keeps a checkout under the host's home as a ~ path", () => {
    expect(savedPathForWorktree("/home/u/app/.worktrees/x", "~/app", "/home/u/app")).toBe("~/app/.worktrees/x");
  });

  it("does not treat a sibling that shares the home prefix as under home", () => {
    expect(savedPathForWorktree("/home/uu/app", "~/app", "/home/u/app")).toBe("/home/uu/app");
  });

  it("returns the absolute path when the saved project is not a ~ path", () => {
    expect(savedPathForWorktree("/srv/app", "/srv/app", "/srv/app")).toBe("/srv/app");
  });

  it("returns the absolute path when the current checkout does not match the saved tail", () => {
    expect(savedPathForWorktree("/home/u/app", "~/app", "/elsewhere/other")).toBe("/home/u/app");
  });

  it("returns the absolute path when there is no current checkout to anchor on", () => {
    expect(savedPathForWorktree("/home/u/app", "~/app", undefined)).toBe("/home/u/app");
  });

  it("returns the absolute path when it is outside the host's home", () => {
    expect(savedPathForWorktree("/srv/other", "~/app", "/home/u/app")).toBe("/srv/other");
  });
});
