import { useEffect, useState } from "react";
import { KeyRound } from "lucide-react";
import type { BrowseMode } from "../../lib/browserStore";
import { LoadingSpinner } from "./LoadingSpinner";

export interface AddressBarProps {
  url: string;
  status: number; // 0 = loading/no response yet
  mode: BrowseMode | null; // null before the first server nav event
  error: string;
  canBack: boolean;
  canForward: boolean;
  /** Chrome-mode page zoom (1 = 100%); omitted in local (iframe) mode, which
   *  has no independent zoom. */
  zoom?: number;
  onNavigate: (url: string) => void;
  onBack: () => void;
  onForward: () => void;
  onReload: () => void;
  onOpenExternal: () => void;
  onResetZoom?: () => void;
  /** Opens the saved-login picker. Omitted where autofill is not wired (chrome mode), which hides the key button. */
  onVaultClick?: () => void;
}

// The displayed URL is authoritative store state (fed by server nav events),
// never a value reported by the proxied page or the screencast — page JS
// could spoof it.
export function AddressBar(props: AddressBarProps) {
  const { url, status, mode, error, canBack, canForward, zoom } = props;
  const [draft, setDraft] = useState(url);
  useEffect(() => setDraft(url), [url]);

  const loading = status === 0 && !error;

  return (
    <div className="flex items-center gap-1 px-2 py-1 border-b border-neutral-200 dark:border-neutral-800 text-sm">
      <button aria-label="Back" disabled={!canBack} onClick={props.onBack}
        className="px-1 disabled:opacity-30">‹</button>
      <button aria-label="Forward" disabled={!canForward} onClick={props.onForward}
        className="px-1 disabled:opacity-30">›</button>
      <button aria-label="Reload" onClick={props.onReload} className="px-1">⟳</button>
      <input
        role="textbox"
        aria-label="Address"
        className="flex-1 min-w-0 rounded bg-neutral-100 dark:bg-neutral-900 px-2 py-1"
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => { if (e.key === "Enter") props.onNavigate(draft.trim()); }}
      />
      {loading && (
        <span aria-label="Loading" className="px-1 flex items-center">
          <LoadingSpinner className="w-3.5 h-3.5" />
        </span>
      )}
      {status > 0 && (
        <span className={"px-1 tabular-nums " + (status >= 400 ? "text-red-500" : "text-neutral-500")}>
          {status}
        </span>
      )}
      {mode && <span className="px-1 text-xs uppercase text-neutral-400">{mode}</span>}
      {!!zoom && Math.abs(zoom - 1) > 0.001 && (
        <button
          aria-label="Reset zoom"
          title="Reset zoom to 100%"
          onClick={props.onResetZoom}
          className="px-1 text-xs tabular-nums text-neutral-500 hover:text-neutral-700 dark:hover:text-neutral-300"
        >
          {Math.round(zoom * 100)}%
        </button>
      )}
      {error && <span className="px-1 text-xs text-red-500 truncate max-w-48">{error}</span>}
      {props.onVaultClick && (
        <button aria-label="Fill saved login" title="Fill saved login" onClick={props.onVaultClick} className="px-1">
          <KeyRound className="w-3.5 h-3.5" />
        </button>
      )}
      <button aria-label="Open externally" onClick={props.onOpenExternal} className="px-1">↗</button>
    </div>
  );
}
