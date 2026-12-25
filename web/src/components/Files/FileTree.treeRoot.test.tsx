import { fireEvent, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi, type MockInstance } from "vitest";
import FileTree from "./FileTree";

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    api: {
      ...actual.api,
      getPathsConfig: vi.fn(async () => ({ extra_allowed_paths: [] })),
      listFileGrants: vi.fn(async () => ({ roots: [] })),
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

describe("FileTree tree requests carry the browsed root", () => {
  let fetchSpy: MockInstance<typeof fetch>;

  beforeEach(() => {
    fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async () => json({ children: [], truncated: false }));
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  it("sends root=<activeRoot> on the root load so nested paths come back relative to it", async () => {
    render(<FileTree onOpenFile={vi.fn()} projectPath="/projects/active" />);

    await waitFor(() => expect(treeRequests(fetchSpy).length).toBeGreaterThan(0));
    for (const url of treeRequests(fetchSpy)) {
      expect(url).toContain("root=%2Fprojects%2Factive");
    }
  });

  it("sends root= on a lazy folder expand, where the nested path differs from the root", async () => {
    fetchSpy.mockImplementation(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (!url.includes("/api/files/tree")) return json({});
      const path = new URL(url, "http://test").searchParams.get("path") ?? "";
      if (path.endsWith("/asrc")) {
        return json({ children: [{ name: "a-child.ts", path: "asrc/a-child.ts", is_dir: false }], truncated: false });
      }
      return json({ children: [{ name: "asrc", path: "asrc", is_dir: true }], truncated: false });
    });

    const { findByText } = render(<FileTree onOpenFile={vi.fn()} projectPath="/projects/active" />);
    fireEvent.click(await findByText("asrc"));

    await waitFor(() =>
      expect(treeRequests(fetchSpy).some((url) => url.includes("path=%2Fprojects%2Factive%2Fasrc"))).toBe(true),
    );
    const nested = treeRequests(fetchSpy).find((url) => url.includes("path=%2Fprojects%2Factive%2Fasrc"));
    expect(nested).toContain("&root=%2Fprojects%2Factive");
  });
});
