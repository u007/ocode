export interface FrameSize {
  width: number;
  height: number;
}

/**
 * Offscreen canvas holding the most recent decoded frame at the phone's native
 * size. Snapshots and recordings read from here, not from the visible canvas,
 * which is zoomed and letterboxed for display.
 */
export class NativeFrameCanvas {
  readonly canvas: HTMLCanvasElement;
  private width = 0;
  private height = 0;

  constructor(createCanvas: () => HTMLCanvasElement = () => document.createElement("canvas")) {
    this.canvas = createCanvas();
  }

  /** Draw a frame at native size. The caller still owns (and closes) the frame. */
  draw(frame: VideoFrame): void {
    const width = frame.displayWidth;
    const height = frame.displayHeight;
    if (width <= 0 || height <= 0) return;
    if (width !== this.width || height !== this.height) {
      this.canvas.width = width;
      this.canvas.height = height;
    }
    const ctx = this.canvas.getContext("2d");
    if (!ctx) return;
    ctx.drawImage(frame, 0, 0, width, height);
    this.width = width;
    this.height = height;
  }

  size(): FrameSize {
    return { width: this.width, height: this.height };
  }

  /** Forget the frame so a new session starts clean. */
  reset(): void {
    this.width = 0;
    this.height = 0;
    this.canvas.width = 0;
    this.canvas.height = 0;
  }

  /** PNG of the native-size frame. Rejects when no frame has been drawn. */
  snapshot(): Promise<Blob> {
    if (this.width <= 0 || this.height <= 0) {
      return Promise.reject(new Error("No frame to snapshot yet."));
    }
    const canvas = this.canvas;
    return new Promise<Blob>((resolve, reject) => {
      canvas.toBlob((blob) => {
        if (blob) resolve(blob);
        else reject(new Error("Could not encode the snapshot as PNG."));
      }, "image/png");
    });
  }
}
