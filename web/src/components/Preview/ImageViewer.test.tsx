import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { api } from "../../api/client";
import ImageViewer from "./ImageViewer";

vi.mock("../../api/client", () => ({
  api: { fetchFileRaw: vi.fn() },
}));

// jsdom rects are all-zero; the zoom hook reads the media + container rects,
// so stub both (fit size 400×300 in a 400×300 pane, natural 800×600).
function stubRects(img: HTMLElement) {
  const rect = (w: number, h: number) =>
    ({ width: w, height: h, left: 0, top: 0, right: w, bottom: h, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;
  // The img rect follows its explicit zoom size once set, like a real layout.
  Object.defineProperty(img, "getBoundingClientRect", {
    value: () => rect(parseFloat(img.style.width) || 400, parseFloat(img.style.height) || 300),
    configurable: true,
  });
  const box = img.parentElement as HTMLElement;
  Object.defineProperty(box, "getBoundingClientRect", { value: () => rect(400, 300), configurable: true });
  return box;
}

async function renderImage(path = "shot.png") {
  vi.mocked(api.fetchFileRaw).mockResolvedValue(new ArrayBuffer(8));
  const utils = render(<ImageViewer path={path} projectRoot="/proj" />);
  const img = await screen.findByAltText(path);
  Object.defineProperty(img, "naturalWidth", { value: 800, configurable: true });
  Object.defineProperty(img, "naturalHeight", { value: 600, configurable: true });
  fireEvent.load(img);
  return { ...utils, img: img as HTMLImageElement, box: stubRects(img) };
}

beforeEach(() => {
  vi.clearAllMocks();
  URL.createObjectURL = vi.fn(() => "blob:mock");
  URL.revokeObjectURL = vi.fn();
});

describe("ImageViewer fit/zoom", () => {
  it("fits the pane by default with no explicit size", async () => {
    const { img } = await renderImage();
    expect(img.style.width).toBe("");
    expect(img.className).toContain("max-w-full");
    expect(screen.getByText("Fit")).toBeInTheDocument();
  });

  it("zoom-in button applies an explicit size and shows % of natural", async () => {
    const { img } = await renderImage();
    fireEvent.click(screen.getByLabelText("Zoom in"));
    expect(img.style.width).toBe("500px");
    expect(img.style.height).toBe("375px");
    // 500 of 800 natural px = 63% (rounded).
    expect(screen.getByText("63%")).toBeInTheDocument();
  });

  it("Fit button returns to fit", async () => {
    const { img } = await renderImage();
    fireEvent.click(screen.getByLabelText("Zoom in"));
    fireEvent.click(screen.getByLabelText("Fit to pane"));
    expect(img.style.width).toBe("");
    expect(screen.getByText("Fit")).toBeInTheDocument();
  });

  it("ctrl+wheel zooms, plain wheel is ignored", async () => {
    const { img, box } = await renderImage();
    fireEvent.wheel(box, { deltaY: -100 });
    expect(img.style.width).toBe("");
    fireEvent.wheel(box, { deltaY: -450, ctrlKey: true });
    await waitFor(() => expect(img.style.width).not.toBe(""));
    expect(parseFloat(img.style.width)).toBeGreaterThan(400);
  });

  it("WebKit gesture pinch applies cumulative scale once, not per-event", async () => {
    const { img, box } = await renderImage();
    const change = (scale: number) => {
      const e = new Event("gesturechange", { cancelable: true, bubbles: true }) as Event & { scale: number };
      e.scale = scale;
      fireEvent(box, e);
    };
    fireEvent(box, new Event("gesturestart", { cancelable: true, bubbles: true }));
    change(2);
    await waitFor(() => expect(img.style.width).toBe("800px"));
    // Scale is cumulative from gesturestart: 3× fit = 1200px. Re-multiplying
    // the already-zoomed factor by 3 would run away to 2400px.
    change(3);
    await waitFor(() => expect(img.style.width).toBe("1200px"));
  });

  it("double-click toggles fit ⇄ actual size", async () => {
    const { img } = await renderImage();
    fireEvent.doubleClick(img, { clientX: 200, clientY: 150 });
    expect(img.style.width).toBe("800px");
    expect(screen.getByText("100%")).toBeInTheDocument();
    fireEvent.doubleClick(img, { clientX: 200, clientY: 150 });
    expect(img.style.width).toBe("");
  });

  it("resets to fit when the path changes", async () => {
    const { img, rerender } = await renderImage("a.png");
    fireEvent.click(screen.getByLabelText("Zoom in"));
    expect(img.style.width).toBe("500px");
    rerender(<ImageViewer path="b.png" projectRoot="/proj" />);
    const next = await screen.findByAltText("b.png");
    expect((next as HTMLImageElement).style.width).toBe("");
    expect(screen.getByText("Fit")).toBeInTheDocument();
  });
});
