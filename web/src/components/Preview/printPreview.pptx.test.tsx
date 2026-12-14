import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import { buildPrintDocument } from "./printPreview";
import { createDeckRenderer } from "./pptxDeck";

// Deck parsing and the renderer library load slowly on a loaded machine; the default 5 s is too tight.
vi.setConfig({ testTimeout: 30_000 });

// The renderer draws real slide markup, and printing trusts none of it. This file
// stands in a renderer whose slide carries raw hostile markup, to prove the
// sanitizer (not the renderer) removes it. It lives apart from
// printPreview.kinds.test.ts, which runs the real renderer.

vi.mock("../../api/client", () => ({ api: { fetchFileRaw: vi.fn(), getFileContent: vi.fn() } }));

vi.mock("./pptxDeck", () => ({
  loadDeck: vi.fn(async () => ({ slides: [{}] })),
  ignoreLink: () => {},
  createDeckRenderer: vi.fn(async () => ({
    renderSlide: (_index: number, host: HTMLElement) => {
      const element = document.createElement("div");
      element.innerHTML =
        '<p onclick="x()">hi</p><img src="x" onerror="alert(1)"><a href="javascript:alert(2)">l</a><script>alert(3)</script><span style="color:red">kept</span>';
      host.appendChild(element);
      return { element, ready: Promise.resolve(), dispose: () => element.remove() };
    },
  })),
}));

describe("buildPrintDocument: pptx sanitizing", () => {
  it("removes script, event handlers and javascript: URLs from each slide, and keeps inline styles", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(new ArrayBuffer(0));

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "deck.pptx" }, "deck.pptx");

    expect(html).toContain('<span style="color:red">kept</span>');
    expect(html).not.toContain("alert(");
    expect(html).not.toContain("onclick");
    expect(html).not.toContain("onerror");
    expect(html).not.toContain("javascript:");
  });
});

describe("buildPrintDocument: pptx charts", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("prints a chart's canvas as an image of its pixels, with its size kept", async () => {
    vi.spyOn(HTMLCanvasElement.prototype, "toDataURL").mockReturnValue("data:image/png;base64,Q0FOVkFT");
    vi.mocked(createDeckRenderer).mockResolvedValueOnce({
      renderSlide: (_index: number, host: HTMLElement) => {
        const element = document.createElement("div");
        element.innerHTML = '<canvas style="position: absolute; width: 300px; height: 200px"></canvas>';
        host.appendChild(element);
        return { element, ready: Promise.resolve(), dispose: () => element.remove() };
      },
    } as unknown as Awaited<ReturnType<typeof createDeckRenderer>>);
    vi.mocked(api.fetchFileRaw).mockResolvedValue(new ArrayBuffer(0));

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "chart.pptx" }, "chart.pptx");

    expect(html).not.toContain("<canvas");
    expect(html).toContain('<img src="data:image/png;base64,Q0FOVkFT" style="position: absolute; width: 300px; height: 200px"');
  });
});
