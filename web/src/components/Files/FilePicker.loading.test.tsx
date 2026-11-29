import {
  describe,
  it,
  expect,
  vi,
  afterEach,
  beforeAll,
  afterAll,
} from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import FilePicker from "./FilePicker";

class ResizeObserverMock {
  constructor(private cb: (entries: unknown[]) => void) {}
  observe(el: Element) {
    this.cb([
      {
        target: el,
        contentRect: { width: 400, height: 300 },
        borderBoxSize: [{ inlineSize: 400, blockSize: 300 }],
      },
    ]);
  }
  unobserve() {}
  disconnect() {}
}

let originalGBCR: () => DOMRect;
beforeAll(() => {
  if (!(globalThis as any).ResizeObserver)
    (globalThis as any).ResizeObserver = ResizeObserverMock;
  originalGBCR = HTMLElement.prototype.getBoundingClientRect;
  HTMLElement.prototype.getBoundingClientRect = function () {
    return {
      width: 400,
      height: 300,
      top: 0,
      left: 0,
      right: 400,
      bottom: 300,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect;
  };
});
afterAll(() => {
  if (originalGBCR) HTMLElement.prototype.getBoundingClientRect = originalGBCR;
});

vi.mock("@/api/client", async () => {
  const actual =
    await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return { ...actual, apiPath: (p: string) => p, authHeaders: () => ({}) };
});

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
const OUTSIDE = "/tmp/outside/file.txt";

describe("FilePicker non-blocking loading", () => {
  let fetchSpy: ReturnType<typeof vi.spyOn> | undefined;

  afterEach(() => fetchSpy?.mockRestore());

  it("shows progress while the index loads but keeps the list usable", async () => {
    let resolveTree!: (value: Response) => void;
    const treePromise = new Promise<Response>((resolve) => {
      resolveTree = resolve;
    });
    fetchSpy = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async (input) => {
        const url = String(input);
        if (url.includes("/api/files/tree")) return treePromise;
        if (url.includes("/api/files/stat")) return json({ exists: false });
        return json({});
      });

    const onOpenOutsideProject = vi.fn();
    render(
      <FilePicker
        open
        onClose={vi.fn()}
        onOpenFile={vi.fn()}
        onOpenOutsideProject={onOpenOutsideProject}
        projectPath="/proj"
      />,
    );

    expect(await screen.findByLabelText("Loading files")).toBeInTheDocument();
    expect(screen.getAllByText(/Loading files…/).length).toBeGreaterThan(0);
    expect(screen.queryByText("No files found")).toBeNull();

    // The list is not blocked: a typed outside path gets its grant row, and it
    // is clickable while the index request is still pending.
    fireEvent.change(screen.getByPlaceholderText("Filter by keywords..."), {
      target: { value: OUTSIDE },
    });
    fireEvent.click(
      await screen.findByText(`Open outside the project: ${OUTSIDE}`),
    );
    expect(onOpenOutsideProject).toHaveBeenCalledWith(OUTSIDE);
    expect(screen.queryByText("No matching files")).toBeNull();

    // Clear the query so the loaded index can show its files.
    fireEvent.change(screen.getByPlaceholderText("Filter by keywords..."), {
      target: { value: "" },
    });
    resolveTree(
      json({
        children: [{ name: "a.ts", path: "src/a.ts", is_dir: false }],
        truncated: false,
      }),
    );
    await waitFor(() =>
      expect(screen.getByText("src/a.ts")).toBeInTheDocument(),
    );
    expect(screen.queryByLabelText("Loading files")).toBeNull();
  });
});
