import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import DirectoryBrowser from "./DirectoryBrowser";

const hoisted = vi.hoisted(() => ({
  api: { browseDirectory: vi.fn() },
}));

vi.mock("../../api/client", () => ({ api: hoisted.api }));

const directories = [
  { name: "Alpha", path: "/root/Alpha" },
  { name: "Beta", path: "/root/Beta" },
];

beforeEach(() => {
  vi.clearAllMocks();
  hoisted.api.browseDirectory.mockResolvedValue({
    current_path: "/root",
    parent_path: "/",
    directories,
  });
});

describe("DirectoryBrowser keyboard navigation", () => {
  it("enters the folder list from search and confirms the focused folder with Enter", async () => {
    const onSelect = vi.fn();
    const onOpenChange = vi.fn();
    render(<DirectoryBrowser open onOpenChange={onOpenChange} onSelect={onSelect} />);
    await waitFor(() => expect(screen.getByText("Alpha")).toBeInTheDocument());

    const filter = screen.getByPlaceholderText("Filter by keywords...");
    const row = screen.getByText("Alpha").closest("button");
    expect(row).not.toBeNull();

    filter.focus();
    fireEvent.keyDown(filter, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row);

    fireEvent.keyDown(row!, { key: "Enter" });
    expect(onSelect).toHaveBeenCalledWith("/root/Alpha");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("keeps double-click as folder navigation", async () => {
    render(<DirectoryBrowser open onOpenChange={vi.fn()} onSelect={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Alpha")).toBeInTheDocument());

    fireEvent.doubleClick(screen.getByText("Alpha").closest("button")!);
    await waitFor(() =>
      expect(hoisted.api.browseDirectory).toHaveBeenLastCalledWith("/root/Alpha"),
    );
  });
});

describe("DirectoryBrowser long paths", () => {
  it("gives the path bar and each row the full path as a title, so a truncated end stays readable", async () => {
    const deep = "/Users/me/projects/very/deeply/nested/checkout/with/a/long/name/src";
    hoisted.api.browseDirectory.mockResolvedValue({
      current_path: deep,
      parent_path: "/Users/me/projects",
      directories: [{ name: "lib", path: `${deep}/lib` }],
    });
    render(<DirectoryBrowser open onOpenChange={vi.fn()} onSelect={vi.fn()} initialPath={deep} />);
    await waitFor(() => expect(screen.getByText("lib")).toBeInTheDocument());

    expect(screen.getByTitle(deep)).toHaveTextContent(deep);
    expect(screen.getByTitle(`${deep}/lib`)).toHaveTextContent(`${deep}/lib`);
  });

  it("opens at the initial folder when given one", async () => {
    render(<DirectoryBrowser open onOpenChange={vi.fn()} onSelect={vi.fn()} initialPath="/root/Alpha" />);
    await waitFor(() => expect(hoisted.api.browseDirectory).toHaveBeenCalledWith("/root/Alpha"));
  });
});

describe("DirectoryBrowser empty folder", () => {
  it("shows 'No subdirectories found' and Select Folder confirms the folder it is showing", async () => {
    // An older server answers a folder with no subfolders with `directories: null`.
    hoisted.api.browseDirectory.mockResolvedValue({
      current_path: "/root/Empty",
      parent_path: "/root",
      directories: [],
    });
    const onSelect = vi.fn();
    const onOpenChange = vi.fn();
    render(
      <DirectoryBrowser open onOpenChange={onOpenChange} onSelect={onSelect} initialPath="/root/Empty" />,
    );
    await waitFor(() => expect(screen.getByText("No subdirectories found")).toBeInTheDocument());

    const confirm = screen.getByRole("button", { name: "Select Folder" });
    expect(confirm).toBeEnabled();
    fireEvent.click(confirm);
    expect(onSelect).toHaveBeenCalledWith("/root/Empty");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("keeps Select Folder disabled when a root listing has nothing selected", async () => {
    hoisted.api.browseDirectory.mockResolvedValue({ current_path: "", parent_path: "", directories: [] });
    render(<DirectoryBrowser open onOpenChange={vi.fn()} onSelect={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("No subdirectories found")).toBeInTheDocument());
    expect(screen.getByRole("button", { name: "Select Folder" })).toBeDisabled();
  });
});
