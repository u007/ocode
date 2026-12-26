import { describe, expect, it } from "vitest";
import { zoomAnchorScroll } from "./zoomAnchor";

describe("zoomAnchorScroll", () => {
  it("keeps the content point under the pointer when zooming in", () => {
    // Content point at scroll 100 + pointer 50 = 150 at zoom 1; at zoom 2 it sits at 300,
    // so the scroll that keeps it under the pointer is 300 - 50 = 250.
    expect(
      zoomAnchorScroll({ x: 50, y: 20, scrollLeft: 100, scrollTop: 40, fromZoom: 1, toZoom: 2 }),
    ).toEqual({ left: 250, top: 100 });
  });

  it("keeps the content point under the pointer when zooming out", () => {
    // Content point 150 at zoom 2 moves to 75 at zoom 1; scroll becomes 75 - 50 = 25.
    expect(
      zoomAnchorScroll({ x: 50, y: 20, scrollLeft: 100, scrollTop: 40, fromZoom: 2, toZoom: 1 }),
    ).toEqual({ left: 25, top: 10 });
  });

  it("is a no-op when the zoom does not change", () => {
    expect(
      zoomAnchorScroll({ x: 30, y: 70, scrollLeft: 12, scrollTop: 34, fromZoom: 1.5, toZoom: 1.5 }),
    ).toEqual({ left: 12, top: 34 });
  });

  it("composes: one step to Z equals two steps through an intermediate zoom", () => {
    const start = { x: 80, y: 60, scrollLeft: 200, scrollTop: 150 };
    const direct = zoomAnchorScroll({ ...start, fromZoom: 1, toZoom: 2.5 });
    const mid = zoomAnchorScroll({ ...start, fromZoom: 1, toZoom: 1.7 });
    const twoStep = zoomAnchorScroll({ x: 80, y: 60, scrollLeft: mid.left, scrollTop: mid.top, fromZoom: 1.7, toZoom: 2.5 });
    expect(twoStep.left).toBeCloseTo(direct.left, 9);
    expect(twoStep.top).toBeCloseTo(direct.top, 9);
  });

  it("keeps the scroll when fromZoom is not a positive finite number", () => {
    expect(
      zoomAnchorScroll({ x: 5, y: 5, scrollLeft: 9, scrollTop: 8, fromZoom: 0, toZoom: 2 }),
    ).toEqual({ left: 9, top: 8 });
    expect(
      zoomAnchorScroll({ x: 5, y: 5, scrollLeft: 9, scrollTop: 8, fromZoom: Number.NaN, toZoom: 2 }),
    ).toEqual({ left: 9, top: 8 });
  });
});
