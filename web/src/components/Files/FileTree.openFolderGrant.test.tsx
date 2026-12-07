import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi, type MockInstance } from "vitest";
import FileTree from "./FileTree";

const grantFilePath = vi.hoisted(() =>
  vi.fn(async (path: string) => ({ root: path, path, granted: true, roots: [path] })),
);

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: {
      ...actual.api,
      getPathsConfig: vi.fn(async () => ({ extra_allowed_paths: [] })),
      listFileGrants: vi.fn(async () => ({ roots: [] })),
      grantFilePath,
    },
    apiPath: (path: string) => path,
    authHeaders: () => ({}),
  };
});

function json(body: unknown): Response {
  return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
}

function treeRequests(fetchSpy: MockInstance<typeof fetch>): string[] {
  return fetchSpy.mock.calls
    .map(([input]) => String(input))
    .filter((url) => url.includes("/api/files/tree"));
}

function requestedRoot(url: string): string {
  return new URL(url, "http://test").searchParams.get("path") ?? "";
}

describe("FileTree Open folder… (root selector)", () => {
  let fetchSpy: MockInstance<typeof fetch>;

  beforeEach(() => {
    window.localStorage.clear();
    grantFilePath.mockClear();
    fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async () => json({ children: [], truncated: false }));
  });

  afterEach(() => {
    vi.restoreAllMocks();
    window.localStorage.clear();
  });

  it("submitting a valid absolute path calls the grant-add function with that path", async () => {
    render(<FileTree onOpenFile={vi.fn()} projectPath="/proj" />);
    await waitFor(() => expect(treeRequests(fetchSpy).map(requestedRoot)).toContain("/proj"));

    const trigger = screen.getByRole("combobox");
    fireEvent.keyDown(trigger, { key: "Enter" });
    const openFolderItem = await screen.findByRole("option", { name: "Open folder…" });
    fireEvent.keyDown(openFolderItem, { key: "Enter" });

    const input = await screen.findByLabelText("Folder path");
    fireEvent.change(input, { target: { value: "  /granted/dir  " } });
    fireEvent.click(screen.getByRole("button", { name: "Open" }));

    await waitFor(() => expect(grantFilePath).toHaveBeenCalledWith("/granted/dir", undefined));
    await waitFor(() => expect(treeRequests(fetchSpy).map(requestedRoot)).toContain("/granted/dir"));
    // Closing the Select-launched dialog must not leave the page non-interactive.
    expect(document.body.style.pointerEvents).not.toBe("none");
  });
});
