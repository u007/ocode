import { FIT_ZOOM_STEP } from "./useFitZoom";

/**
 * Shared − / % / + toolbar for the fit/zoom media viewers (image, video).
 * The centre button reads "Fit" while fitted; zoomed it shows the
 * percentage of natural size when known (else of fit) and clicking it
 * returns to fit — the PdfViewer reset-% pattern.
 */
export default function ZoomToolbar({
  isFit,
  percentOfNatural,
  factor,
  onZoomBy,
  onFit,
  hint,
}: {
  isFit: boolean;
  percentOfNatural: number | null;
  factor: number;
  onZoomBy: (step: number) => void;
  onFit: () => void;
  hint: string;
}) {
  const label = isFit
    ? "Fit"
    : percentOfNatural !== null
      ? `${percentOfNatural}%`
      : `${Math.round(factor * 100)}%`;
  const btn = "rounded px-1.5 py-0.5 hover:bg-muted disabled:opacity-40";
  return (
    <div className="flex shrink-0 items-center gap-1 border-b border-border px-2 py-1 text-xs">
      <button
        type="button"
        onClick={() => onZoomBy(1 / FIT_ZOOM_STEP)}
        className={btn}
        aria-label="Zoom out"
        title="Zoom out"
      >
        −
      </button>
      <button
        type="button"
        onClick={onFit}
        disabled={isFit}
        className={`${btn} min-w-10 text-center text-muted-foreground`}
        aria-label="Fit to pane"
        title={isFit ? "Fit to pane" : "Fit to pane (reset zoom)"}
      >
        {label}
      </button>
      <button
        type="button"
        onClick={() => onZoomBy(FIT_ZOOM_STEP)}
        className={btn}
        aria-label="Zoom in"
        title="Zoom in"
      >
        +
      </button>
      <span className="ml-auto hidden truncate text-muted-foreground sm:inline">{hint}</span>
    </div>
  );
}
