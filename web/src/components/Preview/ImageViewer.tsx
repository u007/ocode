import { useEffect, useState } from "react";
import { api } from "../../api/client";
import { useFitZoom } from "./useFitZoom";
import ZoomToolbar from "./ZoomToolbar";

/**
 * Image preview (png/jpg/gif/webp/svg) fetched as authed bytes → blob URL.
 *
 * When `content` is provided (controlled mode from FileTabContent split view),
 * the image is rendered from the live editor string instead of fetching from
 * disk. SVG content is rendered via a Blob URL (never innerHTML) to prevent
 * script execution.
 */
export default function ImageViewer({
  path,
  projectRoot,
  projectHost,
  content,
}: {
  path: string;
  projectRoot?: string;
  projectHost?: string;
  /** Live editor content for split-view controlled mode. */
  content?: string;
}) {
  const [url, setUrl] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  // Fit-to-pane by default; zoom is explicit px size in the scroll container.
  // The reset key is the file identity, never the blob URL/content, so live
  // SVG edits (a new blob per keystroke) keep the reader's zoom.
  const zoom = useFitZoom({
    enabled: !!url,
    resetKey: `${projectHost ?? ""}::${projectRoot ?? ""}::${path}`,
  });

  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    setUrl(null);
    setError(null);
    let objectUrl = "";

    // Controlled mode: render from live editor content
    if (content !== undefined) {
      // For SVG, we must use a Blob URL — innerHTML would allow script execution
      const isSvg = path.toLowerCase().endsWith(".svg");
      if (isSvg) {
        objectUrl = URL.createObjectURL(new Blob([content], { type: "image/svg+xml" }));
        if (!cancelled) setUrl(objectUrl);
      } else {
        // For binary formats in controlled mode, we'd need base64 encoding
        // which is not practical here. Fall back to fetching from disk.
        api
          .fetchFileRaw(path, projectRoot, projectHost, controller.signal)
          .then((buf) => {
            if (cancelled) return;
            objectUrl = URL.createObjectURL(new Blob([buf]));
            setUrl(objectUrl);
          })
          .catch((e) => {
            if (!cancelled) setError(e instanceof Error ? e.message : String(e));
          });
      }
      return () => {
        cancelled = true;
        controller.abort();
        if (objectUrl) URL.revokeObjectURL(objectUrl);
      };
    }

    // Uncontrolled mode: fetch from disk
    api
      .fetchFileRaw(path, projectRoot, projectHost, controller.signal)
      .then((buf) => {
        if (cancelled) return;
        objectUrl = URL.createObjectURL(new Blob([buf]));
        setUrl(objectUrl);
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      cancelled = true;
      controller.abort();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [path, projectRoot, projectHost, content]);

  if (error) return <div className="p-4 text-xs text-red-400">Image failed: {error}</div>;
  if (!url) return <div className="p-4 text-xs text-muted-foreground">Loading image…</div>;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <ZoomToolbar
        isFit={zoom.isFit}
        percentOfNatural={zoom.percentOfNatural}
        factor={zoom.factor}
        onZoomBy={(step) => zoom.zoomBy(step)}
        onFit={zoom.fit}
        hint="Ctrl/⌘+wheel or double-click to zoom · drag to pan"
      />
      <div ref={zoom.containerRef} className="flex min-h-0 flex-1 overflow-auto bg-muted/20 p-2">
        {/* m-auto (not items/justify-center) keeps every corner reachable by
            scroll when zoomed past the pane; the explicit size replaces the
            max constraints so the scroll area grows with the image. */}
        <img
          ref={(el) => {
            zoom.mediaRef.current = el;
          }}
          src={url}
          alt={path}
          draggable={false}
          onLoad={(e) => zoom.reportNatural(e.currentTarget.naturalWidth, e.currentTarget.naturalHeight)}
          onDoubleClick={(e) => zoom.toggleActual({ x: e.clientX, y: e.clientY })}
          onPointerDown={zoom.onPointerDown}
          onPointerMove={zoom.onPointerMove}
          onPointerUp={zoom.onPointerUp}
          onPointerCancel={zoom.onPointerCancel}
          style={zoom.size ? { width: zoom.size.w, height: zoom.size.h } : undefined}
          className={[
            "m-auto shrink-0 select-none rounded border border-border",
            zoom.isFit ? "max-h-full max-w-full cursor-zoom-in object-contain" : "max-h-none max-w-none",
            zoom.grabbing ? "cursor-grabbing" : zoom.isFit ? "" : "cursor-grab",
          ].join(" ")}
        />
      </div>
    </div>
  );
}
