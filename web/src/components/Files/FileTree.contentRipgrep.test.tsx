import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import FileTree from "./FileTree";

vi.mock("@/api/client", async () => {
  const actual =
    await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: {
      ...actual.api,
      getPathsConfig: vi.fn(async () => ({ extra_allowed_paths: [] })),
    },
    apiPath: (path: string) => path,
    authHeaders: () => ({}),
  };
});

function response(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

function sseResponse(body: string): Response {
  return new Response(body, {
    status: 200,
    headers: { "Content-Type": "text/event-stream" },
  });
}

// Renders the Files panel, switches it to content search (Ctrl+F), and types a
// query. The stream answer is whatever the test passes as sseBody.
function searchContentFor(sseBody: string) {
  const fetchSpy = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input) => {
      const url = String(input);
      if (url.includes("/api/files/search/stream")) return sseResponse(sseBody);
      if (url.includes("/api/files/tree?"))
        return response({ children: [], truncated: false });
      return response({});
    });
  render(<FileTree onOpenFile={vi.fn()} projectPath="/project" />);
  fireEvent.keyDown(window, { key: "f", ctrlKey: true });
  fireEvent.change(screen.getByPlaceholderText("Search file contents..."), {
    target: { value: "needle" },
  });
  return fetchSpy;
}

describe("FileTree content search when ripgrep is missing", () => {
  let fetchSpy: ReturnType<typeof vi.spyOn> | undefined;

  afterEach(() => {
    fetchSpy?.mockRestore();
    fetchSpy = undefined;
    window.localStorage.clear();
  });

  it("explains the missing ripgrep with install steps instead of No matching content", async () => {
    const errorFrame = {
      error:
        "content search requires ripgrep (rg) on ci.local; install ripgrep there and search again",
      code: "ripgrep-missing",
    };
    fetchSpy = searchContentFor(
      `event: error\ndata: ${JSON.stringify(errorFrame)}\n\n`,
    );

    expect(
      await screen.findByText(/content search requires ripgrep \(rg\) on ci\.local/),
    ).toBeInTheDocument();
    expect(screen.getByText("sudo apt install ripgrep")).toBeInTheDocument();
    expect(screen.getByText("sudo dnf install ripgrep")).toBeInTheDocument();
    expect(screen.getByText("sudo pacman -S ripgrep")).toBeInTheDocument();
    expect(screen.getByText("sudo apk add ripgrep")).toBeInTheDocument();
    expect(screen.getByText("brew install ripgrep")).toBeInTheDocument();
    expect(screen.getByText(/On WSL, run the install command inside the distro/)).toBeInTheDocument();
    expect(screen.queryByText("No matching content")).toBeNull();
    await waitFor(() =>
      expect(screen.queryByText("Searching contents…")).toBeNull(),
    );
  });

  it("does not show other search failures in the panel", async () => {
    const errorFrame = { error: "remote search failed: ssh: connect refused" };
    fetchSpy = searchContentFor(
      `event: error\ndata: ${JSON.stringify(errorFrame)}\n\n`,
    );

    expect(await screen.findByText("No matching content")).toBeInTheDocument();
    expect(screen.queryByText(/connect refused/)).toBeNull();
    expect(screen.queryByText(/ripgrep/)).toBeNull();
  });
});
