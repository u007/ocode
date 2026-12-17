import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { api } from "../../api/client";
import { SelectionToolbar, usePreviewSelection } from "./SelectionToolbar";
import { useViewerController, useViewerReport } from "../../lib/viewerContext";
import { requestURLOpen } from "../../lib/externalLinks";
import { useURLOpenOwner } from "../../lib/urlOpenContext";
import { selectText } from "./viewerControlDom";
import { createDeckRenderer, deckTexts, ignoreLink, loadDeck, type DeckRenderer, type LinkTarget } from "./pptxDeck";

/** Width and height of an element, updated on resize. Zero until the first layout. */
function useElementSize(ref: RefObject<HTMLElement | null>): { width: number; height: number } {
  const [size, setSize] = useState({ width: 0, height: 0 });
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const observer = new ResizeObserver(() => setSize({ width: el.clientWidth, height: el.clientHeight }));
    observer.observe(el);
    return () => observer.disconnect();
  }, [ref]);
  return size;
}

/** Whether the element is near the viewport. Filmstrip thumbnails mount only while visible. */
function useNearViewport(ref: RefObject<HTMLElement | null>): boolean {
  const [near, setNear] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const observer = new IntersectionObserver(
      (entries) => setNear(entries[entries.length - 1]?.isIntersecting === true),
      { rootMargin: "200px 0px" },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [ref]);
  return near;
}

/**
 * One slide drawn by the renderer at `width` CSS px. Link clicks in the slide go
 * to `onNavigate`; a browser never follows an anchor from a slide. The handle is
 * disposed when the slide, the width or the deck changes, and on unmount.
 */
function SlideView({
  renderer,
  index,
  width,
  onNavigate,
}: {
  renderer: DeckRenderer;
  index: number;
  width: number;
  onNavigate: (target: LinkTarget) => void;
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  const [failure, setFailure] = useState<string | null>(null);
  // Read at click time, so a new handler identity does not redraw the slide.
  const navigate = useRef(onNavigate);
  useEffect(() => {
    navigate.current = onNavigate;
  }, [onNavigate]);
  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    // Captured before the renderer's own click handlers, so no anchor reaches the browser's default action.
    const onClick = (event: MouseEvent) => {
      const anchor = event.target instanceof Element ? event.target.closest("a[href]") : null;
      if (!anchor) return;
      event.preventDefault();
      event.stopPropagation();
      const href = anchor.getAttribute("href");
      if (href !== null) navigate.current({ url: href });
    };
    host.addEventListener("click", onClick, true);
    return () => host.removeEventListener("click", onClick, true);
  }, []);
  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    const handle = renderer.renderSlide(index, host, width, (target) => navigate.current(target));
    if (!handle) {
      setFailure(`slide ${index + 1} could not be rendered`);
      return;
    }
    setFailure(null);
    handle.ready.catch((error: unknown) => {
      console.error(`pptx: slide ${index + 1} resources failed to load`, error);
    });
    return () => handle.dispose();
  }, [renderer, index, width]);
  return (
    <>
      <div ref={hostRef} />
      {failure && <div className="p-4 text-xs text-red-400">{failure}</div>}
    </>
  );
}

/**
 * The main-view slide, sized to the pane it sits in. Nothing is drawn until the
 * pane has been measured, so a slide is never drawn at a guessed size.
 */
function FittedSlide({ renderer, index, onNavigate }: { renderer: DeckRenderer; index: number; onNavigate: (target: LinkTarget) => void }) {
  // The measured box is the bordered frame itself: clientWidth excludes the border, so the slide fits inside it.
  const ref = useRef<HTMLDivElement>(null);
  const { width } = useElementSize(ref);
  return (
    <div ref={ref} className="w-full overflow-hidden rounded border border-border bg-white">
      {width > 0 && <SlideView renderer={renderer} index={index} width={width} onNavigate={onNavigate} />}
    </div>
  );
}

/** One filmstrip entry: a thumbnail (mounted only near the viewport) and its number. */
function FilmstripItem({
  renderer,
  index,
  selected,
  onSelect,
}: {
  renderer: DeckRenderer;
  index: number;
  selected: boolean;
  onSelect: () => void;
}) {
  // The thumbnail is drawn at the box's measured width, so a scrollbar that narrows the strip narrows the slide with it.
  const ref = useRef<HTMLDivElement>(null);
  const near = useNearViewport(ref);
  const { width } = useElementSize(ref);
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-label={`Slide ${index + 1}`}
      aria-current={selected ? "true" : undefined}
      className={`rounded border p-1 hover:bg-muted ${selected ? "border-primary bg-muted" : "border-border"}`}
    >
      <div
        ref={ref}
        // A thumbnail takes no pointer events, so a click on a link inside it reaches this button and selects the slide.
        className="pointer-events-none w-full overflow-hidden bg-white"
        style={{ aspectRatio: `${renderer.slideWidth} / ${renderer.slideHeight}` }}
      >
        {near && width > 0 && <SlideView renderer={renderer} index={index} width={width} onNavigate={ignoreLink} />}
      </div>
      <span className="mt-0.5 block font-mono text-[10px] text-muted-foreground">{index + 1}</span>
    </button>
  );
}

/**
 * Fullscreen Present mode. Advances one slide per step: the library's DOM has
 * no per-shape animation hooks, so the slide's entrance steps are not replayed.
 * Click or → / Space go forward, ← back, Esc exits.
 */
function PresentOverlay({
  renderer,
  slide,
  total,
  onStep,
  onExit,
  onNavigate,
}: {
  renderer: DeckRenderer;
  slide: number;
  total: number;
  onStep: (delta: number) => void;
  onExit: () => void;
  onNavigate: (target: LinkTarget) => void;
}) {
  const stageRef = useRef<HTMLDivElement>(null);
  const overlayRef = useRef<HTMLDivElement>(null);
  const { width, height } = useElementSize(stageRef);
  const aspect = renderer.slideWidth / renderer.slideHeight;
  const fitWidth = width > 0 && height > 0 ? Math.min(width, height * aspect) : 0;

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      // Another dialog, such as the open-link chooser, is over the presentation and owns the keys.
      const others = Array.from(document.querySelectorAll('[role="dialog"]')).filter((el) => el !== overlayRef.current);
      if (others.length > 0) return;
      if (event.key === "Escape") onExit();
      else if (event.key === "ArrowRight" || event.key === " ") {
        event.preventDefault();
        onStep(1);
      } else if (event.key === "ArrowLeft") {
        event.preventDefault();
        onStep(-1);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onExit, onStep]);

  return (
    <div ref={overlayRef} className="fixed inset-0 z-50 flex flex-col bg-black/95 p-6" role="dialog" aria-label={`Presenting slide ${slide} of ${total}`}>
      <div className="mb-3 flex items-center gap-2 text-xs text-white/60">
        <span>Slide {slide} / {total}</span>
        <span className="ml-auto">Click or → to advance · ← back · Esc exits</span>
        <button type="button" onClick={onExit} className="rounded bg-white/10 px-2 py-0.5 text-white hover:bg-white/20">
          Exit
        </button>
      </div>
      <div ref={stageRef} className="flex min-h-0 flex-1 items-center justify-center">
        {fitWidth > 0 && (
          <div style={{ width: fitWidth }} onClick={() => onStep(1)}>
            <SlideView renderer={renderer} index={slide - 1} width={fitWidth} onNavigate={onNavigate} />
          </div>
        )}
      </div>
    </div>
  );
}

interface LoadedDeck {
  renderer: DeckRenderer;
  texts: string[];
}

/**
 * PowerPoint viewer. The deck is drawn by @aiden0z/pptx-renderer, so slides keep
 * their backgrounds, themes, layouts and pictures. Filmstrip + one slide view
 * with a pager; Present is fullscreen and advances per slide.
 */
export default function PptxViewer({
  path,
  projectRoot,
  projectHost,
  slide,
  onSlideChange,
}: {
  path: string;
  projectRoot?: string;
  projectHost?: string;
  slide: number;
  onSlideChange: (slide: number) => void;
}) {
  const [loaded, setLoaded] = useState<LoadedDeck | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [presenting, setPresenting] = useState(false);
  const report = useViewerReport(path);
  const owner = useURLOpenOwner();
  const { ref, sel, clear } = usePreviewSelection<HTMLDivElement>(() => `slide ${slide}`, (text) => report({ selection: text }));

  // A slide link moves to its slide here, and a URL goes through the app's confirm-before-open chooser.
  const navigate = useCallback(
    (target: LinkTarget) => {
      if (target.slideIndex !== undefined) onSlideChange(target.slideIndex + 1);
      else if (target.url !== undefined) requestURLOpen(target.url, owner ?? undefined);
    },
    [onSlideChange, owner],
  );

  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    setLoaded(null);
    setError(null);
    setPresenting(false);
    (async () => {
      const deck = await loadDeck(await api.fetchFileRaw(path, projectRoot, projectHost, controller.signal));
      const texts = await deckTexts(deck);
      const renderer = await createDeckRenderer(deck);
      if (cancelled) return;
      setLoaded({ renderer, texts });
    })().catch((e: unknown) => {
      if (!cancelled) setError(e instanceof Error ? e.message : String(e));
    });

    // Each slide view disposes its own handle as it unmounts, which releases the slide's charts and blob URLs.
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [path, projectRoot, projectHost]);

  useEffect(() => {
    clear();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [slide]);

  const total = loaded?.renderer.slideCount ?? 0;
  const safe = Math.min(Math.max(1, slide), Math.max(1, total));

  // The current slide's text, reported on slide change and after the deck loads.
  useEffect(() => {
    if (!loaded) return;
    report({ location: { slide: safe, slideCount: total }, visibleText: loaded.texts[safe - 1] ?? "" });
  }, [report, loaded, safe, total]);

  // Clamped to the deck. Always reports through onSlideChange, even at an edge, so agent control sees the same call as before.
  const step = useCallback(
    (delta: number) => {
      if (total === 0) return;
      onSlideChange(Math.min(total, Math.max(1, safe + delta)));
    },
    [total, safe, onSlideChange],
  );

  const exitPresent = useCallback(() => setPresenting(false), []);

  // Agent control. Scroll moves between slides through `onSlideChange` (the
  // same path the buttons use). Text selects within the rendered slide. The
  // deck has no find engine, so find is left unsupported.
  useViewerController(path, {
    scroll(target) {
      if (target.slide !== undefined) {
        if (total === 0) throw new Error("deck not loaded");
        if (!Number.isInteger(target.slide) || target.slide < 1 || target.slide > total) {
          throw new Error(`slide ${target.slide} out of range 1-${total}`);
        }
        onSlideChange(target.slide);
        return true;
      }
      if (target.direction !== undefined) {
        if (total === 0) throw new Error("deck not loaded");
        step(target.direction === "down" ? 1 : -1);
        return true;
      }
      return false;
    },
    select(target) {
      if (target.text === undefined) return false;
      report({ selection: selectText(ref.current, target.text) });
      return true;
    },
  });

  if (error) return <div className="p-4 text-xs text-red-400">Deck failed: {error}</div>;
  if (!loaded) return <div className="p-4 text-xs text-muted-foreground">Loading deck…</div>;
  if (total === 0) return <div className="p-4 text-xs text-muted-foreground">No slides.</div>;

  const { renderer } = loaded;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex shrink-0 items-center gap-2 border-b border-border px-2 py-1 text-xs">
        <button type="button" disabled={safe <= 1} onClick={() => step(-1)} className="rounded px-1.5 py-0.5 hover:bg-muted disabled:opacity-40" aria-label="Previous slide">←</button>
        <span className="text-muted-foreground">Slide {safe} / {total}</span>
        <button type="button" disabled={safe >= total} onClick={() => step(1)} className="rounded px-1.5 py-0.5 hover:bg-muted disabled:opacity-40" aria-label="Next slide">→</button>
        <button
          type="button"
          onClick={() => setPresenting(true)}
          className="ml-auto rounded bg-primary px-2 py-0.5 text-primary-foreground hover:opacity-90"
          title="Fullscreen presentation"
        >
          Present
        </button>
      </div>
      <div className="flex min-h-0 flex-1">
        <div className="flex w-32 shrink-0 flex-col gap-1 overflow-auto border-r border-border p-1.5" aria-label="Slides filmstrip">
          {Array.from({ length: total }, (_, i) => (
            <FilmstripItem key={i} renderer={renderer} index={i} selected={i + 1 === safe} onSelect={() => onSlideChange(i + 1)} />
          ))}
        </div>
        <div ref={ref} className="min-w-0 flex-1 overflow-auto p-2">
          <FittedSlide renderer={renderer} index={safe - 1} onNavigate={navigate} />
        </div>
      </div>
      {sel && <SelectionToolbar sel={sel} path={path} label={`slide ${safe}`} projectRoot={projectRoot} projectHost={projectHost} onDone={clear} />}
      {presenting && <PresentOverlay renderer={renderer} slide={safe} total={total} onStep={step} onExit={exitPresent} onNavigate={navigate} />}
    </div>
  );
}
