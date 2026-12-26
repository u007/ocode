import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NativeFrameCanvas } from "./nativeFrameCanvas";
import {
  FakeMediaStreamLike,
  fakeVideoFrame,
  removeCanvasCapture,
  stubCanvasCapture,
  stubCanvasContexts,
} from "./mirrorTestUtils";

let contexts: ReturnType<typeof stubCanvasContexts>;
let toBlob: ReturnType<typeof stubCanvasCapture>["toBlob"];

beforeEach(() => {
  contexts = stubCanvasContexts();
  toBlob = stubCanvasCapture(new FakeMediaStreamLike([])).toBlob;
});

afterEach(() => {
  removeCanvasCapture();
  vi.restoreAllMocks();
});

describe("NativeFrameCanvas", () => {
  it("has no size before the first frame", () => {
    expect(new NativeFrameCanvas().size()).toEqual({ width: 0, height: 0 });
  });

  it("draws each frame at its native size and tracks that size", () => {
    const native = new NativeFrameCanvas();
    native.draw(fakeVideoFrame(1080, 2400));
    expect(native.size()).toEqual({ width: 1080, height: 2400 });
    expect(native.canvas.width).toBe(1080);
    expect(native.canvas.height).toBe(2400);
    expect(contexts.contextOf(native.canvas).drawImage).toHaveBeenCalledWith(
      expect.anything(),
      0,
      0,
      1080,
      2400,
    );
  });

  it("follows a rotation by resizing to the new native size", () => {
    const native = new NativeFrameCanvas();
    native.draw(fakeVideoFrame(1080, 2400));
    native.draw(fakeVideoFrame(2400, 1080));
    expect(native.canvas.width).toBe(2400);
    expect(native.canvas.height).toBe(1080);
  });

  it("ignores a frame with no size", () => {
    const native = new NativeFrameCanvas();
    native.draw(fakeVideoFrame(0, 0));
    expect(native.size()).toEqual({ width: 0, height: 0 });
  });

  it("reset clears the size so a new session starts clean", () => {
    const native = new NativeFrameCanvas();
    native.draw(fakeVideoFrame(1080, 2400));
    native.reset();
    expect(native.size()).toEqual({ width: 0, height: 0 });
    expect(native.canvas.width).toBe(0);
  });

  it("snapshot rejects when no frame has been drawn", async () => {
    await expect(new NativeFrameCanvas().snapshot()).rejects.toThrow("No frame to snapshot yet.");
    expect(toBlob).not.toHaveBeenCalled();
  });

  it("snapshot encodes the NATIVE canvas as image/png, not some other canvas", async () => {
    const native = new NativeFrameCanvas();
    native.draw(fakeVideoFrame(1080, 2400));
    const visible = document.createElement("canvas");
    const blob = await native.snapshot();
    expect(blob.type).toBe("image/png");
    expect(toBlob).toHaveBeenCalledTimes(1);
    expect(toBlob.mock.contexts[0]).toBe(native.canvas);
    expect(toBlob.mock.contexts).not.toContain(visible);
    expect(toBlob.mock.calls[0][1]).toBe("image/png");
  });

  it("snapshot rejects when the browser returns no blob", async () => {
    toBlob.mockImplementationOnce(function (cb: (blob: Blob | null) => void) {
      cb(null);
    });
    const native = new NativeFrameCanvas();
    native.draw(fakeVideoFrame(1080, 2400));
    await expect(native.snapshot()).rejects.toThrow("Could not encode the snapshot as PNG.");
  });
});
