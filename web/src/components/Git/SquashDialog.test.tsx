import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ComponentProps } from "react";
import type { GitCommit, GitStatus, GitWorkspace } from "@/api/types";

const mocks = vi.hoisted(() => ({
  gitLog: vi.fn(),
  gitSquash: vi.fn(),
}));

vi.mock("@/api/client", () => ({ api: mocks }));

import SquashDialog from "./SquashDialog";

const cleanStatus: GitStatus = {
  branch: "main",
  staged_files: [],
  changed_files: [],
  conflicts: [],
  has_changes: false,
  is_repo: true,
  ahead: 0,
  behind: 0,
  has_upstream: false,
};

const cleanWorkspace: GitWorkspace = { status: cleanStatus, staged: [], unstaged: [] };

function commit(short: string, parents: string[], extra: Partial<GitCommit> = {}): GitCommit {
  return {
    hash: short,
    short,
    message: `subject ${short}`,
    author: "Ada",
    email: "ada@example.com",
    date: "2026-10-30T00:00:00Z",
    parents,
    refs: [],
    ...extra,
  };
}

const chain: GitCommit[] = [
  commit("h4", ["h3"], { refs: [{ name: "main", kind: "head", current: true }] }),
  commit("h3", ["h2"]),
  commit("h2", ["h1"]),
  commit("h1", []),
];

function renderDialog(props: Partial<ComponentProps<typeof SquashDialog>> = {}) {
  const onClose = vi.fn();
  const onSquashed = vi.fn();
  const onWorkspaceChanged = vi.fn();
  const utils = render(
    <SquashDialog
      projectPath="/proj"
      branch="main"
      initialHash="h4"
      workspace={cleanWorkspace}
      onWorkspaceChanged={onWorkspaceChanged}
      onClose={onClose}
      onSquashed={onSquashed}
      {...props}
    />,
  );
  return { ...utils, onClose, onSquashed, onWorkspaceChanged };
}

function checkboxFor(short: string): HTMLInputElement {
  return screen.getByRole("checkbox", {
    name: `Squash ${short} into previous commit`,
  }) as HTMLInputElement;
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.gitLog.mockResolvedValue(chain);
  mocks.gitSquash.mockResolvedValue({ workspace: cleanWorkspace, output: "ok" });
});

describe("SquashDialog", () => {
  it("loads current-branch commits, defaults to the right-clicked commit, and squashes a downward selection", async () => {
    const { onSquashed } = renderDialog();
    await screen.findByText("subject h4");
    expect(mocks.gitLog).toHaveBeenCalledWith("/proj", { limit: 200, all: false }, undefined);

    await waitFor(() => expect(checkboxFor("h4").checked).toBe(true));
    expect(checkboxFor("h1").disabled).toBe(true);

    fireEvent.click(checkboxFor("h3"));
    fireEvent.click(checkboxFor("h2"));
    expect(checkboxFor("h3").checked).toBe(true);
    expect(checkboxFor("h2").checked).toBe(true);
    expect(screen.getByTestId("squash-confirm").textContent).toBe("Squash 3 commits");

    fireEvent.click(screen.getByTestId("squash-confirm"));
    await waitFor(() =>
      expect(mocks.gitSquash).toHaveBeenCalledWith(
        { commits: ["h4", "h3", "h2"], head: "h4" },
        "/proj",
        undefined,
      ),
    );
    expect(onSquashed).toHaveBeenCalledWith(cleanWorkspace, "ok");
  });

  it("blocks submission on a dirty worktree and on a halted operation", async () => {
    const dirty = renderDialog({
      workspace: {
        ...cleanWorkspace,
        status: { ...cleanStatus, has_changes: true },
      },
    });
    await screen.findByText("subject h4");
    expect(screen.getByTestId("squash-warning").textContent).toContain(
      "Commit or stash your changes first",
    );
    expect((screen.getByTestId("squash-confirm") as HTMLButtonElement).disabled).toBe(true);
    dirty.unmount();

    renderDialog({
      workspace: {
        ...cleanWorkspace,
        status: {
          ...cleanStatus,
          operation: { kind: "merge", label: "Merging feature", step: 0, total: 0 },
        },
      },
    });
    await screen.findByText("subject h4");
    expect(screen.getByTestId("squash-warning").textContent).toContain(
      "Finish or abort the merge in progress first",
    );
    expect((screen.getByTestId("squash-confirm") as HTMLButtonElement).disabled).toBe(true);
  });

  it("warns without blocking when a selected commit is already on the remote", async () => {
    renderDialog({
      initialHash: "h3",
      workspace: {
        ...cleanWorkspace,
        status: { ...cleanStatus, has_upstream: true, ahead: 1 },
      },
    });
    await screen.findByText("subject h4");
    await waitFor(() => expect(checkboxFor("h3").checked).toBe(true));

    expect(screen.getByTestId("squash-warning").textContent).toContain("already on the remote");
    expect((screen.getByTestId("squash-confirm") as HTMLButtonElement).disabled).toBe(false);
  });

  it("warns when the right-clicked commit is not on the current branch", async () => {
    renderDialog({ initialHash: "elsewhere" });
    await screen.findByText("subject h4");
    expect(screen.getByTestId("squash-warning").textContent).toContain(
      "not in the 200 loaded commits for main",
    );
    expect((screen.getByTestId("squash-confirm") as HTMLButtonElement).disabled).toBe(true);
  });

  it("disables rows that cannot be squashed because of a merge commit", async () => {
    const merge = commit("m1", ["p1", "side"], {
      refs: [{ name: "main", kind: "head", current: true }],
    });
    const merged = [merge, commit("p1", ["r1"]), commit("r1", [])];
    mocks.gitLog.mockResolvedValue(merged);
    renderDialog({ initialHash: "p1" });
    await screen.findByText("subject m1");

    await waitFor(() => expect(checkboxFor("p1").disabled).toBe(true));
    expect(checkboxFor("m1").disabled).toBe(true);
    expect(checkboxFor("r1").disabled).toBe(true);
    expect(screen.getByTestId("squash-warning").textContent).toContain("Merge commit m1");
    expect((screen.getByTestId("squash-confirm") as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows git's error text and keeps the dialog open when the squash is refused", async () => {
    mocks.gitSquash.mockRejectedValue(new Error("error: cannot squash across merge commit"));
    const { onSquashed } = renderDialog();
    await screen.findByText("subject h4");
    await waitFor(() => expect(checkboxFor("h4").checked).toBe(true));

    fireEvent.click(screen.getByTestId("squash-confirm"));
    const alert = await screen.findByTestId("squash-error");
    expect(alert.textContent).toContain("cannot squash across merge commit");
    expect(onSquashed).not.toHaveBeenCalled();
    expect(screen.getByTestId("squash-dialog")).toBeTruthy();
    expect(within(screen.getByTestId("squash-dialog")).getByRole("button", { name: "Cancel" })).toBeTruthy();
  });

  it("passes a 409 workspace back to the panel and warns about the halted operation", async () => {
    const halted: GitWorkspace = {
      ...cleanWorkspace,
      status: {
        ...cleanStatus,
        operation: { kind: "rebase-interactive", label: "Rebasing", step: 1, total: 2 },
      },
    };
    mocks.gitSquash.mockRejectedValue(
      Object.assign(new Error("error: stopped"), {
        status: 409,
        body: { error: "error: stopped", workspace: halted },
      }),
    );
    const { onWorkspaceChanged, onSquashed } = renderDialog();
    await screen.findByText("subject h4");
    await waitFor(() => expect(checkboxFor("h4").checked).toBe(true));

    fireEvent.click(screen.getByTestId("squash-confirm"));
    await waitFor(() => expect(onWorkspaceChanged).toHaveBeenCalledWith(halted));
    expect(onSquashed).not.toHaveBeenCalled();
  });

  it("distinguishes a truncated oldest row from the real root commit", async () => {
    const truncated = [commit("h4", ["h3"]), commit("h3", ["missing-parent"])];
    mocks.gitLog.mockResolvedValue(truncated);
    renderDialog({ initialHash: "h3" });
    await screen.findByText("subject h4");

    await waitFor(() => expect(checkboxFor("h3").disabled).toBe(true));
    expect(screen.getAllByText(/not in the loaded history/).length).toBeGreaterThan(0);
  });
});
