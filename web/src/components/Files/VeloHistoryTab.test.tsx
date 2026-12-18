import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import VeloHistoryTab from "./VeloHistoryTab";
import type { VeloFileDiff, VeloFileHistory } from "@/api/types";

const mocks = vi.hoisted(() => ({
  getVeloFileHistory: vi.fn(),
  getVeloFileDiff: vi.fn(),
  restoreVeloFile: vi.fn(),
  restoreVeloChunk: vi.fn(),
}));

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: {
      ...actual.api,
      getVeloFileHistory: mocks.getVeloFileHistory,
      getVeloFileDiff: mocks.getVeloFileDiff,
      restoreVeloFile: mocks.restoreVeloFile,
      restoreVeloChunk: mocks.restoreVeloChunk,
    },
  };
});

// Radix Dialog's portal/focus guards deadlock jsdom; render its body inline.
vi.mock("../ui/dialog", () => ({
  Dialog: ({ open, children }: { open?: boolean; children?: React.ReactNode }) =>
    open ? <>{children}</> : null,
  DialogContent: ({ children }: { children?: React.ReactNode }) => <div role="dialog">{children}</div>,
  DialogHeader: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
  DialogTitle: ({ children }: { children?: React.ReactNode }) => <h2>{children}</h2>,
  DialogDescription: ({ children }: { children?: React.ReactNode }) => <p>{children}</p>,
  DialogFooter: ({ children }: { children?: React.ReactNode }) => <div>{children}</div>,
}));

const HISTORY: VeloFileHistory = {
  enabled: true,
  versions: [
    { snapshot: "20261217T155129.437Z", date: "2026-12-17 23:51:29 +0800", status: "M", tags: ["v2"] },
    { snapshot: "20261217T155112.177Z", date: "2026-12-17 23:51:12 +0800", status: "A" },
  ],
  has_more: false,
};

const DIFF: VeloFileDiff = {
  snapshot: "20261217T155129.437Z",
  against: "current",
  status: "diff",
  snapshot_exists: true,
  against_exists: true,
  current_hash: "hash-current",
  is_binary: false,
  hunks: [
    {
      old_start: 1,
      old_end: 2,
      new_start: 1,
      new_end: 2,
      lines: [
        { kind: "context", text: "same line", old_line: 1, new_line: 1 },
        { kind: "delete", text: "old line", old_line: 2 },
        { kind: "insert", text: "new line", new_line: 2 },
      ],
    },
  ],
};

beforeEach(() => {
  mocks.getVeloFileHistory.mockResolvedValue(HISTORY);
  mocks.getVeloFileDiff.mockResolvedValue(DIFF);
  mocks.restoreVeloFile.mockResolvedValue({ restored: true });
  mocks.restoreVeloChunk.mockResolvedValue({ restored: true });
});

afterEach(() => {
  vi.clearAllMocks();
});

function renderTab(props: Partial<React.ComponentProps<typeof VeloHistoryTab>> = {}) {
  return render(<VeloHistoryTab path="src/a.ts" projectRoot="/proj" {...props} />);
}

describe("VeloHistoryTab", () => {
  it("shows the disabled notice when velo is not enabled for the project", async () => {
    mocks.getVeloFileHistory.mockResolvedValue({ enabled: false, versions: [], has_more: false });
    renderTab();

    expect(await screen.findByTestId("velo-history-disabled")).toBeInTheDocument();
    expect(mocks.getVeloFileHistory).toHaveBeenCalledWith("/proj", "src/a.ts", { limit: 50 }, undefined);
    expect(mocks.getVeloFileDiff).not.toHaveBeenCalled();
  });

  it("lists versions, auto-selects the newest, and shows its diff against current", async () => {
    renderTab();

    expect(await screen.findByText("2026-12-17 23:51:29 +0800")).toBeInTheDocument();
    expect(screen.getByText("2026-12-17 23:51:12 +0800")).toBeInTheDocument();
    expect(screen.getByText("v2")).toBeInTheDocument();

    await waitFor(() =>
      expect(mocks.getVeloFileDiff).toHaveBeenCalledWith(
        "/proj",
        "src/a.ts",
        "20261217T155129.437Z",
        undefined,
        undefined,
      ),
    );
    expect(await screen.findByText("Changes from 2026-12-17 23:51:29 +0800")).toBeInTheDocument();
    expect(screen.getByTestId("velo-hunk")).toBeInTheDocument();
    expect(screen.getByText("old line")).toBeInTheDocument();
    expect(screen.getByText("new line")).toBeInTheDocument();
    expect(screen.getByText("same line")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Restore file" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Restore chunk" })).toBeEnabled();
  });

  it("selecting another version loads that version's diff", async () => {
    renderTab();
    await screen.findByText("2026-12-17 23:51:29 +0800");
    await waitFor(() => expect(mocks.getVeloFileDiff).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByText("2026-12-17 23:51:12 +0800"));

    await waitFor(() =>
      expect(mocks.getVeloFileDiff).toHaveBeenCalledWith(
        "/proj",
        "src/a.ts",
        "20261217T155112.177Z",
        undefined,
        undefined,
      ),
    );
  });

  it("compares a version with the previous version (read-only) and can switch back", async () => {
    const previousDiff: VeloFileDiff = {
      snapshot: "20261217T155129.437Z",
      against: "20261217T155112.177Z",
      status: "diff",
      snapshot_exists: true,
      against_exists: true,
      current_hash: "",
      is_binary: false,
      hunks: [
        {
          old_start: 1,
          old_end: 2,
          new_start: 1,
          new_end: 2,
          lines: [
            { kind: "delete", text: "line2", old_line: 2 },
            { kind: "insert", text: "line2 changed", new_line: 2 },
          ],
        },
      ],
    };
    mocks.getVeloFileDiff.mockImplementation(async (_project, _path, _snapshot, opts) =>
      opts?.against ? previousDiff : DIFF,
    );
    renderTab();
    await screen.findByTestId("velo-hunk");

    const prevButton = screen.getByRole("button", { name: "Previous change" });
    expect(prevButton).toBeEnabled();
    fireEvent.click(prevButton);

    await waitFor(() =>
      expect(mocks.getVeloFileDiff).toHaveBeenCalledWith(
        "/proj",
        "src/a.ts",
        "20261217T155129.437Z",
        { against: "20261217T155112.177Z" },
        undefined,
      ),
    );
    expect(await screen.findByText("What changed in 2026-12-17 23:51:29 +0800")).toBeInTheDocument();
    expect(
      screen.getByText("20261217T155112.177Z → 20261217T155129.437Z"),
    ).toBeInTheDocument();
    expect(screen.getByText("line2 changed")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Restore file" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Restore chunk" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Previous change" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );

    fireEvent.click(screen.getByRole("button", { name: "Compare with current" }));
    await waitFor(() =>
      expect(mocks.getVeloFileDiff).toHaveBeenLastCalledWith(
        "/proj",
        "src/a.ts",
        "20261217T155129.437Z",
        undefined,
        undefined,
      ),
    );
    await screen.findByText("Changes from 2026-12-17 23:51:29 +0800");
    expect(screen.getByRole("button", { name: "Restore file" })).toBeEnabled();
  });

  it("disables Previous change for the oldest loaded version", async () => {
    renderTab();
    await screen.findByText("2026-12-17 23:51:12 +0800");
    await waitFor(() => expect(mocks.getVeloFileDiff).toHaveBeenCalled());

    fireEvent.click(screen.getByText("2026-12-17 23:51:12 +0800"));
    await screen.findByText("Changes from 2026-12-17 23:51:12 +0800");

    const prevButton = screen.getByRole("button", { name: "Previous change" });
    expect(prevButton).toBeDisabled();
    expect(prevButton).toHaveAttribute("title", "No earlier version is recorded for this file");
    expect(mocks.getVeloFileDiff).not.toHaveBeenCalledWith(
      expect.anything(),
      expect.anything(),
      expect.anything(),
      { against: "20261217T150000.000Z" },
      expect.anything(),
    );
  });

  it("loads the next page with skip = loaded count", async () => {
    mocks.getVeloFileHistory
      .mockResolvedValueOnce({ ...HISTORY, has_more: true })
      .mockResolvedValueOnce({
        enabled: true,
        versions: [{ snapshot: "20261217T150000.000Z", date: "2026-12-17 23:50:00 +0800", status: "M" }],
        has_more: false,
      });
    renderTab();

    const more = await screen.findByRole("button", { name: "Load more versions" });
    fireEvent.click(more);

    await waitFor(() =>
      expect(mocks.getVeloFileHistory).toHaveBeenCalledWith(
        "/proj",
        "src/a.ts",
        { skip: 2, limit: 50 },
        undefined,
      ),
    );
    expect(await screen.findByText("2026-12-17 23:50:00 +0800")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Load more versions" })).not.toBeInTheDocument();
  });

  it("does not duplicate rows (or keys) when a new snapshot shifts the pagination offset", async () => {
    mocks.getVeloFileHistory
      .mockResolvedValueOnce({ ...HISTORY, has_more: true })
      .mockResolvedValueOnce({
        enabled: true,
        // A new snapshot arrived server-side, shifting the offset: the last
        // loaded row (155112) repeats along with one genuinely older row.
        versions: [
          { snapshot: "20261217T155112.177Z", date: "2026-12-17 23:51:12 +0800", status: "A" },
          { snapshot: "20261217T150000.000Z", date: "2026-12-17 23:50:00 +0800", status: "M" },
        ],
        has_more: false,
      });
    renderTab();

    fireEvent.click(await screen.findByRole("button", { name: "Load more versions" }));
    expect(await screen.findByText("2026-12-17 23:50:00 +0800")).toBeInTheDocument();
    expect(screen.getAllByText("2026-12-17 23:51:12 +0800")).toHaveLength(1);
    expect(screen.getAllByTestId(/^velo-version-/)).toHaveLength(3);
  });

  it("restores the entire file after confirmation with current_hash and refreshes", async () => {
    const onRestored = vi.fn();
    renderTab({ onRestored });
    await screen.findByTestId("velo-hunk");

    fireEvent.click(screen.getByRole("button", { name: "Restore file" }));
    expect(await screen.findByRole("heading", { name: "Restore entire file?" })).toBeInTheDocument();
    expect(mocks.restoreVeloFile).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Restore" }));

    await waitFor(() =>
      expect(mocks.restoreVeloFile).toHaveBeenCalledWith(
        {
          project: "/proj",
          path: "src/a.ts",
          snapshot: "20261217T155129.437Z",
          current_hash: "hash-current",
        },
        undefined,
      ),
    );
    expect(onRestored).toHaveBeenCalledWith("src/a.ts", "/proj", undefined);
    await waitFor(() => expect(mocks.getVeloFileDiff.mock.calls.length).toBeGreaterThanOrEqual(2));
    expect(await screen.findByRole("status")).toHaveTextContent(/Restored a\.ts/);
    expect(screen.queryByRole("heading", { name: "Restore entire file?" })).not.toBeInTheDocument();
  });

  it("restores one chunk with its change ranges and current_hash", async () => {
    renderTab();
    await screen.findByTestId("velo-hunk");

    fireEvent.click(screen.getByRole("button", { name: "Restore chunk" }));
    expect(await screen.findByRole("heading", { name: "Restore this chunk?" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));

    await waitFor(() =>
      expect(mocks.restoreVeloChunk).toHaveBeenCalledWith(
        {
          project: "/proj",
          path: "src/a.ts",
          snapshot: "20261217T155129.437Z",
          current_hash: "hash-current",
          old_start: 1,
          old_end: 2,
          new_start: 1,
          new_end: 2,
        },
        undefined,
      ),
    );
    await waitFor(() => expect(mocks.getVeloFileDiff.mock.calls.length).toBeGreaterThanOrEqual(2));
    expect(await screen.findByRole("status")).toHaveTextContent(/Restored the chunk/);
  });

  it("keeps the dialog open and surfaces an API error (e.g. stale current_hash)", async () => {
    mocks.restoreVeloChunk.mockRejectedValue(
      Object.assign(new Error("file has changed on disk since the diff was loaded; refresh and try again"), {
        status: 409,
      }),
    );
    renderTab();
    await screen.findByTestId("velo-hunk");

    fireEvent.click(screen.getByRole("button", { name: "Restore chunk" }));
    await screen.findByRole("heading", { name: "Restore this chunk?" });
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/file has changed on disk/);
    expect(screen.getByRole("heading", { name: "Restore this chunk?" })).toBeInTheDocument();
  });

  it("mentions updating an older remote host on a 404 history error", async () => {
    mocks.getVeloFileHistory.mockRejectedValue(
      Object.assign(new Error("404 Not Found"), { status: 404 }),
    );
    renderTab({ projectHost: "me@ssh" });

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/older ocode/);
    expect(alert).toHaveTextContent(/restart/);
  });

  it("disables restore when the version matches the current file", async () => {
    mocks.getVeloFileDiff.mockResolvedValue({ ...DIFF, status: "identical", hunks: [] });
    renderTab();

    expect(await screen.findByTestId("velo-diff-identical")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Restore file" })).toBeDisabled();
  });

  it("warns when an open editor tab has unsaved changes for this file", async () => {
    renderTab({ hasUnsavedEditor: true });
    await screen.findByTestId("velo-hunk");
    expect(screen.getByTestId("velo-unsaved-warning")).toHaveTextContent(/unsaved changes/);
  });
});
