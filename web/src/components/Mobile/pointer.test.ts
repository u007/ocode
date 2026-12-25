import { describe, expect, it } from "vitest";
import { fitVideoRect, mapClientToFrame } from "./pointer";
import { PointerTransition } from "./pointerTransition";
import type { MobileTouchMessage } from "@/api/mobile";

describe("fitVideoRect", () => {
  it("letterboxes a portrait frame inside a landscape box", () => {
    // 1080x2400 frame in a 800x600 container: height-bound, pillarboxed.
    const fit = fitVideoRect(800, 600, 1080, 2400);
    expect(fit).not.toBeNull();
    expect(fit!.height).toBe(600);
    expect(fit!.width).toBe(270);
    expect(fit!.left).toBe(265);
    expect(fit!.top).toBe(0);
  });

  it("pillarboxes a landscape frame inside a portrait box", () => {
    const fit = fitVideoRect(400, 800, 1920, 1080);
    expect(fit).not.toBeNull();
    expect(fit!.width).toBe(400);
    expect(fit!.height).toBe(225);
    expect(fit!.left).toBe(0);
    expect(fit!.top).toBe(287.5);
  });

  it("returns null for zero/negative sizes (stale)", () => {
    expect(fitVideoRect(0, 600, 1080, 2400)).toBeNull();
    expect(fitVideoRect(800, 600, 0, 2400)).toBeNull();
    expect(fitVideoRect(800, 600, 1080, -1)).toBeNull();
  });
});

describe("mapClientToFrame", () => {
  const rect = { left: 100, top: 50, width: 800, height: 600 };

  it("maps letterboxed client coords into the video frame", () => {
    // frame 1080x2400 in 800x600 box -> rendered 270x600 at left offset 265.
    const origin = mapClientToFrame(100 + 265, 50, rect, 1080, 2400);
    expect(origin).toEqual({ x: 0, y: 0 });

    const bottomRight = mapClientToFrame(100 + 265 + 270, 50 + 600, rect, 1080, 2400);
    // Clamped to the last valid pixel (exclusive edge).
    expect(bottomRight).toEqual({ x: 1079, y: 2399 });

    const center = mapClientToFrame(100 + 400, 50 + 300, rect, 1080, 2400);
    expect(center).toEqual({ x: 540, y: 1200 });
  });

  it("clamps points outside the rendered video rect (pillar/letterbox bars)", () => {
    expect(mapClientToFrame(100, 50, rect, 1080, 2400)).toEqual({ x: 0, y: 0 });
    expect(mapClientToFrame(900, 650, rect, 1080, 2400)).toEqual({ x: 1079, y: 2399 });
  });

  it("rejects stale/unknown frame sizes", () => {
    expect(mapClientToFrame(400, 300, rect, 0, 2400)).toBeNull();
    expect(mapClientToFrame(400, 300, rect, 1080, 0)).toBeNull();
    expect(mapClientToFrame(400, 300, { left: 0, top: 0, width: 0, height: 0 }, 1080, 2400)).toBeNull();
  });

  it("maps in CSS pixels regardless of devicePixelRatio (backing scale excluded)", () => {
    // The canvas backing store may be rect.width * dpr (e.g. 800 * 3 = 2400),
    // but pointer math uses the CSS rect, so the frame point is unchanged.
    const dpr = 3;
    const backingWidth = rect.width * dpr;
    expect(backingWidth).toBe(2400);
    expect(mapClientToFrame(500, 350, rect, 1080, 2400)).toEqual({ x: 540, y: 1200 });
  });
});

describe("PointerTransition", () => {
  function collect() {
    const sent: MobileTouchMessage[] = [];
    const transition = new PointerTransition((msg) => sent.push(msg));
    return { sent, transition };
  }

  const screen = { width: 1080, height: 2400 };

  it("emits down/move/up with a stable numeric pointerId", () => {
    const { sent, transition } = collect();
    expect(transition.down(7, { x: 10, y: 20 }, screen)).toBe(true);
    expect(transition.move(7, { x: 30, y: 40 }, screen)).toBe(true);
    expect(transition.up(7, { x: 50, y: 60 }, screen)).toBe(true);
    expect(sent).toEqual([
      {
        type: "touch",
        action: 0,
        pointerId: 1,
        x: 10,
        y: 20,
        screenWidth: 1080,
        screenHeight: 2400,
        pressure: 1,
      },
      {
        type: "touch",
        action: 2,
        pointerId: 1,
        x: 30,
        y: 40,
        screenWidth: 1080,
        screenHeight: 2400,
        pressure: 1,
      },
      {
        type: "touch",
        action: 1,
        pointerId: 1,
        x: 50,
        y: 60,
        screenWidth: 1080,
        screenHeight: 2400,
        pressure: 0,
      },
    ]);
    expect(transition.activeCount()).toBe(0);
  });

  it("tracks multiple fingers independently", () => {
    const { sent, transition } = collect();
    transition.down(1, { x: 100, y: 100 }, screen);
    transition.down(2, { x: 900, y: 900 }, screen);
    transition.move(1, { x: 110, y: 120 }, screen);
    transition.move(2, { x: 880, y: 880 }, screen);
    transition.up(1, { x: 110, y: 120 }, screen);
    transition.up(2, { x: 880, y: 880 }, screen);
    expect(sent.filter((m) => m.action === 0).map((m) => m.pointerId)).toEqual([1, 2]);
    expect(sent.filter((m) => m.action === 2).map((m) => m.pointerId)).toEqual([1, 2]);
    expect(sent.filter((m) => m.action === 1).map((m) => m.pointerId)).toEqual([1, 2]);
    expect(transition.activeCount()).toBe(0);
  });

  it("rejects down/move when the point is stale (null) and emits nothing", () => {
    const { sent, transition } = collect();
    expect(transition.down(1, null, screen)).toBe(false);
    expect(sent).toHaveLength(0);
    transition.down(1, { x: 5, y: 5 }, screen);
    expect(transition.move(1, null, screen)).toBe(false);
    expect(sent).toHaveLength(1);
    expect(transition.isActive(1)).toBe(true);
  });

  it("sends the CURRENT screen size on move/up when the video size changes", () => {
    const { sent, transition } = collect();
    transition.down(1, { x: 10, y: 10 }, screen);
    const rotated = { width: 2400, height: 1080 };
    transition.move(1, { x: 20, y: 20 }, rotated);
    transition.up(1, { x: 30, y: 30 }, rotated);
    expect(sent[1]).toMatchObject({ screenWidth: 2400, screenHeight: 1080 });
    expect(sent[2]).toMatchObject({ screenWidth: 2400, screenHeight: 1080 });
  });

  it("up still emits UP (last known coords/size) when mapping fails on stale size", () => {
    const { sent, transition } = collect();
    transition.down(1, { x: 11, y: 22 }, screen);
    expect(transition.up(1, null, { width: 0, height: 0 })).toBe(true);
    expect(sent[sent.length - 1]).toEqual({
      type: "touch",
      action: 1,
      pointerId: 1,
      x: 11,
      y: 22,
      screenWidth: 1080,
      screenHeight: 2400,
      pressure: 0,
    });
  });

  it("cancel emits UP with last known coords", () => {
    const { sent, transition } = collect();
    transition.down(3, { x: 44, y: 55 }, screen);
    expect(transition.cancel(3)).toBe(true);
    expect(sent[sent.length - 1]).toMatchObject({
      action: 1,
      x: 44,
      y: 55,
      pointerId: 1,
      pressure: 0,
    });
    expect(transition.activeCount()).toBe(0);
  });

  it("releaseAll emits UP for every active pointer and clears them", () => {
    const { sent, transition } = collect();
    transition.down(1, { x: 10, y: 10 }, screen);
    transition.down(2, { x: 20, y: 20 }, screen);
    transition.down(3, { x: 30, y: 30 }, screen);
    sent.length = 0;
    expect(transition.releaseAll()).toBe(3);
    expect(sent.map((m) => [m.action, m.pointerId, m.x, m.y, m.pressure])).toEqual([
      [1, 1, 10, 10, 0],
      [1, 2, 20, 20, 0],
      [1, 3, 30, 30, 0],
    ]);
    expect(transition.activeCount()).toBe(0);
    // Idempotent second call emits nothing.
    expect(transition.releaseAll()).toBe(0);
    expect(sent).toHaveLength(3);
  });
});
