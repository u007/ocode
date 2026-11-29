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

describe("FileTree path filter loading", () => {
  let fetchSpy: ReturnType<typeof vi.spyOn>;

  afterEach(() => {
    fetchSpy?.mockRestore();
    window.localStorage.clear();
  });

  it("keeps filtered rows visible and clickable while the full tree loads", async () => {
    const rootChildren = [
      { name: "alpha.ts", path: "src/alpha.ts", is_dir: false },
    ];
    let resolveFullTree!: (value: Response) => void;
    const fullTreePromise = new Promise<Response>((resolve) => {
      resolveFullTree = resolve;
    });
    fetchSpy = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async (input) => {
        const url = String(input);
        if (url.includes("/api/files/tree?") && url.includes("depth=0"))
          return fullTreePromise;
        if (url.includes("/api/files/tree?"))
          return response({ children: rootChildren, truncated: false });
        return response({});
      });

    const onOpenFile = vi.fn();
    render(<FileTree onOpenFile={onOpenFile} projectPath="/project" />);
    await waitFor(() =>
      expect(screen.getByText("alpha.ts")).toBeInTheDocument(),
    );

    fireEvent.change(screen.getByPlaceholderText("Filter by keywords..."), {
      target: { value: "alpha" },
    });

    // Small inline indicator, no full-pane spinner replacing the list.
    expect(await screen.findByLabelText("Searching files")).toBeInTheDocument();
    expect(screen.getByText("Searching…")).toBeInTheDocument();
    expect(screen.queryByText("Filtering…")).toBeNull();

    // The partial matches from the shallow tree stay rendered and clickable.
    fireEvent.click(screen.getByText("alpha.ts"));
    expect(onOpenFile).toHaveBeenCalled();

    resolveFullTree(response({ children: rootChildren, truncated: false }));
    await waitFor(() =>
      expect(screen.getByText(/1 match/)).toBeInTheDocument(),
    );
    expect(screen.queryByLabelText("Searching files")).toBeNull();
  });
});
