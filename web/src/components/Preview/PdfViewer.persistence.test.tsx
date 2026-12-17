import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render as renderView, waitFor } from "@testing-library/react";

// Viewer-state persistence: a project switch UNMOUNTS the sidebar's viewer (the
// panel is keyed by the active session tab), so the PDF must resume at the
// stored zoom and scroll offset instead of resetting to 100% / page 1.
const mocks = vi.hoisted(() => {
  const renderMock = vi.fn(() => ({ promise: Promise.resolve(), cancel: vi.fn() }));
  const getPage = vi.fn(async () => ({
    getViewport: ({ scale }: { scale: number }) => ({
      width: 400 * (scale / 1.5),
      height: 500 * (scale / 1.5),
      scale,
      transform: [scale, 0, 0, -scale, 0, 500 * (scale / 1.5)],
    }),
    rotate: 0,
    render: renderMock,
    getTextContent: async () => ({ items: [] }),
  }));
  const doc = { numPages: 12, cleanup: vi.fn(), getPage };
  const getDocument = vi.fn(() => ({ promise: Promise.resolve(doc) }));
  return { renderMock, getPage, doc, getDocument };
});

vi.mock("pdfjs-dist", () => ({
  GlobalWorkerOptions: { workerSrc: "" },
  Util: { transform: vi.fn() },
  getDocument: mocks.getDocument,
}));

vi.mock("../../api/client", () => ({
  api: { fetchFileRaw: vi.fn().mockResolvedValue(new ArrayBuffer(0)) },
  apiPath: (p: string) => p,
}));

import PdfViewer from "./PdfViewer";
import { savePreviewViewState, previewViewKey } from "../../lib/previewViewState";

const PAGE_H = 500;
const PAGE_GAP = 16;

async function mount(view: { container: HTMLElement }, expectedWidth = 400) {
  await waitFor(() => expect(view.container.querySelectorAll("canvas").length).toBe(12));
  await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(expectedWidth));
  return view.container.querySelector('[aria-label="PDF pages"]') as HTMLElement;
}

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  mocks.renderMock.mockImplementation(() => ({ promise: Promise.resolve(), cancel: vi.fn() }));
});
afterEach(() => cleanup());

describe("PdfViewer view-state persistence", () => {
  it("restores the stored zoom on mount instead of resetting to 100%", async () => {
    savePreviewViewState(previewViewKey("doc.pdf", "/proj"), { zoom: 1.25 });
    const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
    // Zoom 1.25 → the window rasterizes at scale 1.875 (base width 400 × 1.25 = 500).
    await mount(view, 500);
    expect(view.container.textContent).toContain("125%");
  });

  it("restores the stored scroll offset when it lands within the target page", async () => {
    // Page 3's band at zoom 1: top = 2×(500+16)+8 = 1040.
    const page3Top = 2 * (PAGE_H + PAGE_GAP) + 8;
    savePreviewViewState(previewViewKey("doc.pdf", "/proj"), { page: 3, scrollTop: page3Top + 120 });
    const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={3} onPageChange={() => {}} />);
    const scroller = await mount(view);
    // The restore runs once geometry exists; give it a tick. Do NOT stamp
    // scrollTop afterwards — that would erase what the restore set.
    await waitFor(() => expect(scroller.scrollTop).toBe(page3Top + 120));
  });


  it("persists zoom and scroll as the reader zooms in", async () => {
    const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
    await mount(view);
    fireEvent.click(view.getByLabelText("Zoom in"));
    // Debounced save (250ms).
    await waitFor(() => {
      const raw = window.localStorage.getItem("ocode.ui.previewViewState.v1");
      expect(raw).toBeTruthy();
      const entry = JSON.parse(raw as string)[previewViewKey("doc.pdf", "/proj")];
      expect(entry.zoom).toBe(1.25);
    });
  });

  it("keys state by host+root so two projects' same-path files do not share a position", async () => {
    savePreviewViewState(previewViewKey("doc.pdf", "/proj-a"), { zoom: 1.25 });
    const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj-b" page={1} onPageChange={() => {}} />);
    await mount(view);
    // /proj-b has no stored state → default zoom.
    expect(view.container.textContent).toContain("100%");
  });

  it("persists the scroll offset on the debounced save", async () => {
    const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
    const scroller = await mount(view);
    scroller.scrollTop = 520;
    fireEvent.scroll(scroller);
    await waitFor(() => {
      const raw = window.localStorage.getItem("ocode.ui.previewViewState.v1");
      expect(raw).toBeTruthy();
      const entry = JSON.parse(raw as string)[previewViewKey("doc.pdf", "/proj")];
      expect(entry.scrollTop).toBe(520);
    });
  });

  // Fit-by-default: with no stored zoom the first open fits the page width
  // to the pane ((800 − 16 padding − 2) / 400 base × zoom1 → canvas 782px),
  // instead of the PAGE_SCALE 100% this suite's other cases rely on (jsdom
  // has a 0-width container, which fitTarget treats as unmeasurable).
  function stubPaneWidth(width: number) {
    Object.defineProperty(HTMLElement.prototype, "clientWidth", {
      configurable: true,
      get() {
        return width;
      },
    });
  }
  function unstubPaneWidth() {
    delete (HTMLElement.prototype as { clientWidth?: unknown }).clientWidth;
  }

  it("defaults to fit-width on first open and clears fit on manual zoom", async () => {
    stubPaneWidth(800);
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(782));
      expect(view.container.textContent).toContain("196%");
      expect(view.getByLabelText("Fit width").getAttribute("aria-pressed")).toBe("true");
      fireEvent.click(view.getByLabelText("Zoom in"));
      expect(view.getByLabelText("Fit width").getAttribute("aria-pressed")).toBe("false");
    } finally {
      unstubPaneWidth();
    }
  });

  it("restores a stored fit mode against the current pane width", async () => {
    savePreviewViewState(previewViewKey("doc.pdf", "/proj"), { fitMode: "width" });
    stubPaneWidth(800);
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(782));
    } finally {
      unstubPaneWidth();
    }
  });

  it("persists the manual mode alongside zoom after a manual zoom", async () => {
    // Seed a fit mode so the manual zoom replacing it proves the mode switch.
    savePreviewViewState(previewViewKey("doc.pdf", "/proj"), { fitMode: "width" });
    stubPaneWidth(800);
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(782));
      fireEvent.click(view.getByLabelText("Zoom in"));
      await waitFor(() => {
        const raw = window.localStorage.getItem("ocode.ui.previewViewState.v1");
        const entry = JSON.parse(raw as string)[previewViewKey("doc.pdf", "/proj")];
        expect(entry.zoom).toBeCloseTo(1.955 * 1.25, 2);
        expect(entry.fitMode).toBe("manual");
      });
    } finally {
      unstubPaneWidth();
    }
  });

  it("reopens a legacy zoom:1 entry fitted, scaling its stored scroll", async () => {
    // Pre-fit entries saved zoom 1 on any scroll ("never zoomed"): they must
    // reopen fitted, with scrollTop rescaled from zoom-1 into fit pixels
    // (120px into page 1 at zoom 1 → ~243px at fit 1.955).
    savePreviewViewState(previewViewKey("doc.pdf", "/proj"), { zoom: 1, page: 1, scrollTop: 128 });
    stubPaneWidth(800);
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(782));
      expect(view.getByLabelText("Fit width").getAttribute("aria-pressed")).toBe("true");
      const scroller = view.container.querySelector('[aria-label="PDF pages"]') as HTMLElement;
      await waitFor(() => expect(scroller.scrollTop).toBeGreaterThan(200));
      expect(scroller.scrollTop).toBeLessThan(300);
    } finally {
      unstubPaneWidth();
    }
  });

  it("keeps a legacy zoom other than 1 as manual", async () => {
    savePreviewViewState(previewViewKey("doc.pdf", "/proj"), { zoom: 1.5 });
    stubPaneWidth(800);
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(600));
      expect(view.container.textContent).toContain("150%");
      expect(view.getByLabelText("Fit width").getAttribute("aria-pressed")).toBe("false");
    } finally {
      unstubPaneWidth();
    }
  });

  it("keeps a NEW manual 100% at 100% across a remount", async () => {
    stubPaneWidth(800);
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(782));
      fireEvent.click(view.getByLabelText("Reset zoom"));
      await waitFor(() => {
        const raw = window.localStorage.getItem("ocode.ui.previewViewState.v1");
        const entry = JSON.parse(raw as string)[previewViewKey("doc.pdf", "/proj")];
        expect(entry.zoom).toBeCloseTo(1, 6);
        expect(entry.fitMode).toBe("manual");
      });
      view.unmount();
      const again = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect((again.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(400));
      expect(again.container.textContent).toContain("100%");
      expect(again.getByLabelText("Fit width").getAttribute("aria-pressed")).toBe("false");
    } finally {
      unstubPaneWidth();
    }
  });

  it("completes placement when the fit target clamps to the stored zoom", async () => {
    // Regression: a page too wide for the pane fits below MIN_ZOOM. The
    // unclamped target (0.205) differed from the stored 0.25, so placement
    // applied it, applyZoom clamped back to 0.25 (no change), and placement
    // waited forever for a zoom change — page/scroll never restored and
    // saving stayed off. The clamped target must fall through to placement.
    savePreviewViewState(previewViewKey("doc.pdf", "/proj"), { zoom: 0.25, fitMode: "width", page: 2 });
    // (100 − 16 padding − 2) / 400 base = 0.205 < MIN_ZOOM 0.25.
    stubPaneWidth(100);
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={2} onPageChange={() => {}} />);
      await waitFor(() => expect((view.container.querySelectorAll("canvas")[0] as HTMLCanvasElement).width).toBe(100));
      // Placement landed on page 2 (the pager label is set only there).
      await waitFor(() => expect(view.container.textContent).toContain("2 / 12"));
      // Saving is armed after placement: a scroll now persists scrollTop.
      const scroller = view.container.querySelector('[aria-label="PDF pages"]') as HTMLElement;
      scroller.scrollTop = 160;
      fireEvent.scroll(scroller);
      await waitFor(() => {
        const raw = window.localStorage.getItem("ocode.ui.previewViewState.v1");
        const entry = JSON.parse(raw as string)[previewViewKey("doc.pdf", "/proj")];
        expect(entry.scrollTop).toBe(160);
      });
    } finally {
      unstubPaneWidth();
    }
  });

  it("refits on pane resize while fitted, and not after a manual zoom", async () => {
    // jsdom has no ResizeObserver (the fit-follow effect exits early), so
    // stub it and fire the callback by hand after changing the pane width.
    let paneW = 800;
    const callbacks: Array<() => void> = [];
    class StubResizeObserver {
      constructor(cb: () => void) {
        callbacks.push(cb);
      }
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    Object.defineProperty(globalThis, "ResizeObserver", { value: StubResizeObserver, configurable: true });
    Object.defineProperty(HTMLElement.prototype, "clientWidth", {
      configurable: true,
      get() {
        return paneW;
      },
    });
    const fireResize = () => callbacks[callbacks.length - 1]?.();
    const canvasOf = (c: HTMLElement) => c.querySelectorAll("canvas")[0] as HTMLCanvasElement;
    try {
      const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
      await waitFor(() => expect(canvasOf(view.container).width).toBe(782));
      // Let first placement finish (the fit-follow ignores resizes before it).
      await new Promise((r) => setTimeout(r, 300));
      // Pane narrows 800 → 400: fit refits (400 − 18) / 400 = 0.955 → 382px.
      paneW = 400;
      fireResize();
      await waitFor(() => expect(canvasOf(view.container).width).toBe(382));
      // Manual zoom clears the fit mode; a later resize must not refit.
      fireEvent.click(view.getByLabelText("Zoom in"));
      await waitFor(() => expect(parseFloat(canvasOf(view.container).style.width)).toBeCloseTo(477.5, 1));
      const before = canvasOf(view.container).style.width;
      paneW = 900;
      fireResize();
      await new Promise((r) => setTimeout(r, 250));
      expect(canvasOf(view.container).style.width).toBe(before);
    } finally {
      delete (globalThis as { ResizeObserver?: unknown }).ResizeObserver;
      unstubPaneWidth();
    }
  });

  it("flushes a pending debounced save on unmount", async () => {
    const view = renderView(<PdfViewer path="doc.pdf" projectRoot="/proj" page={1} onPageChange={() => {}} />);
    const scroller = await mount(view);
    scroller.scrollTop = 640;
    fireEvent.scroll(scroller);
    // Unmount BEFORE the 250ms debounce fires: the cleanup must flush, not drop.
    view.unmount();
    const raw = window.localStorage.getItem("ocode.ui.previewViewState.v1");
    expect(raw).toBeTruthy();
    const entry = JSON.parse(raw as string)[previewViewKey("doc.pdf", "/proj")];
    expect(entry.scrollTop).toBe(640);
  });
});
