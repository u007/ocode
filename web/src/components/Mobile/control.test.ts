import { describe, expect, it } from "vitest";
import {
  ANDROID_KEYCODE,
  buildKeycodeMessage,
  buildTouchDown,
  buildTouchMove,
  buildTouchUp,
  buildResetVideoMessage,
  buildRotateMessage,
  buildScrollMessage,
  buildTextMessage,
  encodeClientMessage,
  keyPressMessages,
  normalizeScrollDelta,
  splitTextChunks,
} from "./control";

describe("scroll normalization", () => {
  it("normalizes wheel deltas to -1..1 and clamps", () => {
    expect(normalizeScrollDelta(0)).toBe(0);
    expect(normalizeScrollDelta(100)).toBe(1);
    expect(normalizeScrollDelta(50)).toBe(0.5);
    expect(normalizeScrollDelta(-250)).toBe(-1);
    expect(normalizeScrollDelta(10_000)).toBe(1);
    expect(normalizeScrollDelta(Number.NaN)).toBe(0);
  });

  it("centers scroll x/y and carries screen size", () => {
    const msg = buildScrollMessage(0, 120, 1080, 2400);
    expect(msg).toEqual({
      type: "scroll",
      x: 540,
      y: 1200,
      screenWidth: 1080,
      screenHeight: 2400,
      hScroll: 0,
      vScroll: -1,
    });
  });

  it("maps horizontal wheel delta to hScroll", () => {
    const msg = buildScrollMessage(-50, -25, 100, 200, 1);
    expect(msg).toMatchObject({ hScroll: -0.5, vScroll: 0.25, buttons: 1 });
  });
});

describe("control message shapes", () => {
  it("encodes key down+up pairs and Android keycodes", () => {
    expect(ANDROID_KEYCODE).toEqual({ HOME: 3, BACK: 4, APP_SWITCH: 187 });
    expect(keyPressMessages(ANDROID_KEYCODE.BACK)).toEqual([
      { type: "keycode", action: 0, keycode: 4 },
      { type: "keycode", action: 1, keycode: 4 },
    ]);
    expect(buildKeycodeMessage(1, 3, 2, 5)).toEqual({
      type: "keycode",
      action: 1,
      keycode: 3,
      repeat: 2,
      metaState: 5,
    });
  });

  it("encodes touch actions in scrcpy order (DOWN=0, UP=1, MOVE=2) with explicit pressure", () => {
    expect(buildTouchDown(7, 10, 20, 1080, 2400)).toEqual({
      type: "touch",
      action: 0,
      pointerId: 7,
      x: 10,
      y: 20,
      screenWidth: 1080,
      screenHeight: 2400,
      pressure: 1,
    });
    expect(buildTouchMove(7, 30, 40, 1080, 2400)).toEqual({
      type: "touch",
      action: 2,
      pointerId: 7,
      x: 30,
      y: 40,
      screenWidth: 1080,
      screenHeight: 2400,
      pressure: 1,
    });
    expect(buildTouchUp(7, 50, 60, 1080, 2400)).toEqual({
      type: "touch",
      action: 1,
      pointerId: 7,
      x: 50,
      y: 60,
      screenWidth: 1080,
      screenHeight: 2400,
      pressure: 0,
    });
  });

  it("encodes text, rotate and reset_video JSON", () => {
    expect(encodeClientMessage(buildTextMessage("hello"))).toBe(
      '{"type":"text","text":"hello"}',
    );
    expect(buildRotateMessage()).toEqual({ type: "rotate" });
    expect(buildResetVideoMessage()).toEqual({ type: "reset_video" });
  });

  it("splits long text into UTF-8-safe chunks within the 300-byte cap", () => {
    expect(splitTextChunks("")).toEqual([]);
    expect(splitTextChunks("hello")).toEqual(["hello"]);
    const text = "a".repeat(299) + "é" + "b";
    const chunks = splitTextChunks(text);
    expect(chunks.join("")).toBe(text);
    for (const chunk of chunks) {
      expect(new TextEncoder().encode(chunk).length).toBeLessThanOrEqual(300);
    }
    expect(chunks).toHaveLength(2);
    const emoji = "😀".repeat(100);
    const emojiChunks = splitTextChunks(emoji);
    expect(emojiChunks.join("")).toBe(emoji);
    for (const chunk of emojiChunks) {
      expect(new TextEncoder().encode(chunk).length).toBeLessThanOrEqual(300);
    }
  });
});
