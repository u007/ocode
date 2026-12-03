import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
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

// jsdom has no layout engine: give every element a fixed scroll geometry and
// keep scrollTop writes, so the test can see where the results list was moved.
const scrollTops = new WeakMap<Element, number>();
const originals = {
  scrollTop: Object.getOwnPropertyDescriptor(Element.prototype, "scrollTop"),
  scrollHeight: Object.getOwnPropertyDescriptor(Element.prototype, "scrollHeight"),
  clientHeight: Object.getOwnPropertyDescriptor(Element.prototype, "clientHeight"),
};

beforeEach(() => {
  Object.defineProperty(Element.prototype, "scrollTop", {
    configurable: true,
    get(this: Element) {
      return scrollTops.get(this) ?? 0;
    },
    set(this: Element, value: number) {
      scrollTops.set(this, value);
    },
  });
  Object.defineProperty(Element.prototype, "scrollHeight", {
    configurable: true,
    get: () => 1000,
  });
  Object.defineProperty(Element.prototype, "clientHeight", {
    configurable: true,
    get: () => 200,
  });
});

afterEach(() => {
  for (const [name, desc] of Object.entries(originals)) {
    if (desc) Object.defineProperty(Element.prototype, name, desc);
  }
  vi.restoreAllMocks();
  window.localStorage.clear();
});

function response(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

const STREAM_BODY =
  `event: result\ndata: ${JSON.stringify({
    results: [
      { path: "src/a.ts", line: 3, text: "needle one" },
      { path: "src/b.ts", line: 9, text: "needle two" },
    ],
  })}\n\n` +
  `event: done\ndata: ${JSON.stringify({ total: 2, capped: false })}\n\n`;

function renderContentSearch() {
  const fetchSpy = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input) => {
      const url = String(input);
      if (url.includes("/api/files/search/stream"))
        return new Response(STREAM_BODY, {
          status: 200,
          headers: { "Content-Type": "text/event-stream" },
        });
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

// The results list is the Radix viewport that holds the first match row.
async function resultsViewport(): Promise<HTMLElement> {
  const row = await screen.findByText("src/a.ts:3");
  const vp = row.closest("[data-radix-scroll-area-viewport]");
  if (!(vp instanceof HTMLElement)) throw new Error("results viewport not found");
  return vp;
}

const twoFrames = () =>
  new Promise<void>((resolve) =>
    requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
  );

describe("FileTree content search list scroll", () => {
  it("does not pull the results list down as batches stream in", async () => {
    renderContentSearch();
    const vp = await resultsViewport();
    await twoFrames();
    expect(vp.scrollTop).toBe(0);
  });

  it("returns the results list to the top when a new search starts", async () => {
    const fetchSpy = renderContentSearch();
    const vp = await resultsViewport();
    await twoFrames();
    vp.scrollTop = 500;

    fireEvent.change(screen.getByPlaceholderText("Search file contents..."), {
      target: { value: "needles" },
    });
    await waitFor(() =>
      expect(
        fetchSpy.mock.calls.filter(([input]) =>
          String(input).includes("/api/files/search/stream"),
        ),
      ).toHaveLength(2),
    );
    expect(vp.scrollTop).toBe(0);
  });
});
