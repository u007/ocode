import type { PresentationData } from "@aiden0z/pptx-renderer";
import pdfModuleUrl from "pdfjs-dist/build/pdf.min.mjs?url";
import pdfWorkerUrl from "pdfjs-dist/build/pdf.worker.min.mjs?url";

// Deck rendering goes through @aiden0z/pptx-renderer, the only renderer for
// .pptx. The library is imported here and nowhere else, so it loads lazily with
// the viewer and the print path (it pulls in ECharts). Every deck is untrusted:
// ZIP limits apply on parse, and external media is blocked on render, so no
// deck content makes a network request. The EMF-PDF fallback uses the project's
// own pdfjs-dist assets, given as absolute URLs so the library's blob worker
// can import them.

export type Deck = PresentationData;

const LIMIT_PREFIX = "PPTX zip limit exceeded: ";

/** Parses and builds `buffer` into a deck. A deck over a safety limit is refused with the limit that tripped. */
export async function loadDeck(buffer: ArrayBuffer): Promise<Deck> {
  const lib = await import("@aiden0z/pptx-renderer");
  try {
    const files = await lib.parseZip(buffer, lib.RECOMMENDED_ZIP_LIMITS);
    return lib.buildPresentation(files);
  } catch (error) {
    if (error instanceof Error && error.message.startsWith(LIMIT_PREFIX)) {
      throw new Error(`deck refused: it exceeds a size limit for untrusted files (${error.message.slice(LIMIT_PREFIX.length)})`);
    }
    throw error;
  }
}

/** Plain text of every slide, in order, as the renderer draws it (master and layout text included when shown). */
export async function deckTexts(deck: Deck): Promise<string[]> {
  const lib = await import("@aiden0z/pptx-renderer");
  const parts: string[][] = deck.slides.map(() => []);
  for (const entry of lib.buildTextIndex(deck)) {
    parts[entry.slideIndex]?.push(entry.text);
  }
  return parts.map((lines) => lines.join("\n"));
}

function absoluteUrl(url: string): string {
  return new URL(url, window.location.href).href;
}

/** Where a slide link points: a slide (0-based index) or an external URL. */
export type LinkTarget = { slideIndex?: number; url?: string };

/** A link activation that does nothing. Thumbnails and print use it, so those surfaces never navigate. */
export function ignoreLink(_target: LinkTarget): void {}

/** One slide drawn into a container. Dispose removes it and releases its charts and blob URLs. */
export interface DeckSlide {
  readonly element: HTMLElement;
  readonly ready: Promise<void>;
  dispose(): void;
}

export interface DeckRenderer {
  readonly slideWidth: number;
  readonly slideHeight: number;
  readonly slideCount: number;
  /**
   * Draws slide `index` at `width` CSS px into `container`, sized the way the
   * library sizes a thumbnail. Link activations go to `onNavigate`; nothing here
   * opens a link, so the caller decides what a click does.
   */
  renderSlide(index: number, container: HTMLElement, width: number, onNavigate: (target: LinkTarget) => void): DeckSlide | null;
}

/**
 * A renderer for `deck`. Each slide is drawn with the library's standalone
 * renderSlide, so its link clicks reach `onNavigate` with the exact target.
 */
export async function createDeckRenderer(deck: Deck): Promise<DeckRenderer> {
  const lib = await import("@aiden0z/pptx-renderer");
  const pdfjs = { moduleUrl: absoluteUrl(pdfModuleUrl), workerUrl: absoluteUrl(pdfWorkerUrl) };
  return {
    slideWidth: deck.width,
    slideHeight: deck.height,
    slideCount: deck.slides.length,
    renderSlide(index, container, width, onNavigate) {
      const slide = deck.slides[index];
      if (!slide) return null;
      // Same wrapper the library builds for a thumbnail: the slide is laid out at its intrinsic size, then scaled.
      const scale = width / deck.width;
      const frame = document.createElement("div");
      frame.dataset.slideIndex = String(index);
      frame.dataset.pptxThumbnail = "true";
      frame.style.cssText = `width: ${deck.width * scale}px; height: ${deck.height * scale}px; overflow: hidden; position: relative; background: #fff; contain: layout paint style;`;
      container.appendChild(frame);
      const handle = lib.renderSlide(deck, slide, { externalMedia: "block", pdfjs, onNavigate });
      if (scale !== 1) {
        handle.element.style.transform = `scale(${scale})`;
        handle.element.style.transformOrigin = "top left";
      }
      frame.appendChild(handle.element);
      let disposed = false;
      return {
        element: frame,
        ready: handle.ready,
        dispose() {
          if (disposed) return;
          disposed = true;
          handle.dispose();
          frame.remove();
        },
      };
    },
  };
}
