import { useEffect, useState } from "react";
import { EllipsisVertical, History, KeyRound } from "lucide-react";
import type { BrowseMode } from "../../lib/browserStore";
import { matchURLHistory } from "../../lib/browserHistory";
import { FindBar } from "../Preview/FindBar";
import type { useLocalBrowserFind } from "./useLocalBrowserFind";
import { useIsMobile } from "../../hooks/useIsMobile";
import { Popover, PopoverContent, PopoverTrigger } from "../ui/popover";
import { LoadingSpinner } from "./LoadingSpinner";
import { DEVICE_PRESETS, findDevicePreset, type DevicePreset } from "./devicePresets";
import { NETWORK_PRESETS, findNetworkPreset } from "./networkPresets";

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
  /** Chrome-mode device preset id (null or stale = responsive). */
  deviceId?: string | null;
  /** Chrome-mode device orientation; true = landscape. */
  landscape?: boolean;
  /** Sets the device preset and orientation. Omitted where device emulation is
   *  not offered (local mode), which hides the device control. */
  onDeviceChange?: (deviceId: string | null, landscape: boolean) => void;
  /** Chrome-mode network throttling preset id (null = off). Omitted where
   *  throttling is not offered (local mode), which hides the network control. */
  networkId?: string | null;
  onNetworkChange?: (networkId: string | null) => void;
  onNavigate: (url: string) => void;
  onBack: () => void;
  onForward: () => void;
  onReload: () => void;
  onOpenExternal: () => void;
  onResetZoom?: () => void;
  /** Opens the saved-login picker. Omitted where autofill is not wired (chrome mode), which hides the key button. */
  onVaultClick?: () => void;
  /** This project's visited URLs, most recent first: the input's autocomplete
   *  and the history menu. Omitted (or empty) hides the history button. */
  urlHistory?: string[];
  /** Removes one entry from the project's URL history. */
  onRemoveHistory?: (url: string) => void;
  /** Clear history. */
  onClearHistory?: () => void;
  /** Find-in-page for the local-mode page (the shared FindBar). Omitted in
   *  chrome mode, which has its own find bar inside the viewport. */
  find?: ReturnType<typeof useLocalBrowserFind>;
}

/** The preset picker. "Responsive" (no preset) is the first option. */
function DeviceSelect({ device, landscape, onDeviceChange, className }: {
  device: DevicePreset | undefined;
  landscape: boolean;
  onDeviceChange: (deviceId: string | null, landscape: boolean) => void;
  className: string;
}) {
  return (
    <select
      data-testid="cdp-device-select"
      aria-label="Device size"
      title={device ? "Emulated device size" : "Emulate a mobile device"}
      value={device?.id ?? ""}
      onChange={(e) => onDeviceChange(e.target.value || null, landscape)}
      className={className}
    >
      <option value="">Responsive</option>
      {DEVICE_PRESETS.map((p) => (
        <option key={p.id} value={p.id}>{p.name}</option>
      ))}
    </select>
  );
}

/** The network throttling picker. "No throttling" is the first option. */
function NetworkSelect({ networkId, onNetworkChange, className }: {
  networkId: string | null;
  onNetworkChange: (networkId: string | null) => void;
  className: string;
}) {
  const network = findNetworkPreset(networkId);
  return (
    <select
      data-testid="cdp-network-select"
      aria-label="Network speed"
      title={network ? `Throttled to ${network.name}` : "Throttle the network speed"}
      value={network?.id ?? ""}
      onChange={(e) => onNetworkChange(e.target.value || null)}
      className={className}
    >
      <option value="">No throttling</option>
      {NETWORK_PRESETS.map((p) => (
        <option key={p.id} value={p.id}>{p.name}</option>
      ))}
    </select>
  );
}

function deviceSizeLabel(device: DevicePreset, landscape: boolean): string {
  return `${landscape ? device.h : device.w}×${landscape ? device.w : device.h}`;
}

// The displayed URL is authoritative store state (fed by server nav events),
// never a value reported by the proxied page or the screencast — page JS
// could spoof it.
export function AddressBar(props: AddressBarProps) {
  const { url, status, mode, error, canBack, canForward, zoom } = props;
  const [draft, setDraft] = useState(url);
  useEffect(() => setDraft(url), [url]);
  // Autocomplete: the dropdown lists matches from the project's URL history.
  // `highlight` is the row Enter opens, -1 until an arrow key picks one, so
  // Enter on a freshly typed URL navigates what was typed.
  const [suggestOpen, setSuggestOpen] = useState(false);
  const [highlight, setHighlight] = useState(-1);
  // The history popover is controlled so opening a row can close it again.
  const [historyOpen, setHistoryOpen] = useState(false);
  const isMobile = useIsMobile();
  const history = props.urlHistory ?? [];
  const matches = suggestOpen ? matchURLHistory(history, draft) : [];

  const openURL = (target: string) => {
    setSuggestOpen(false);
    setHighlight(-1);
    setHistoryOpen(false);
    props.onNavigate(target);
  };

  const loading = status === 0 && !error;
  const zoomed = !!zoom && Math.abs(zoom - 1) > 0.001;
  const device = findDevicePreset(props.deviceId);
  const landscape = !!props.landscape;
  const onDeviceChange = props.onDeviceChange;
  const onNetworkChange = props.onNetworkChange;
  const find = props.find;
  const sizeLabel = device ? deviceSizeLabel(device, landscape) : "";

  return (
    <>
    <div className="flex items-center gap-1 px-2 py-1 border-b border-neutral-200 dark:border-neutral-800 text-sm">
      <button aria-label="Back" disabled={!canBack} onClick={props.onBack}
        className="px-1 disabled:opacity-30">‹</button>
      <button aria-label="Forward" disabled={!canForward} onClick={props.onForward}
        className="px-1 disabled:opacity-30">›</button>
      {/* On a phone the reload button competes with the address input for
          width, so it moves into the overflow menu. */}
      {!isMobile && (
        <button aria-label="Reload" onClick={props.onReload} className="px-1">⟳</button>
      )}
      <div className="relative flex-1 min-w-0">
        <input
          role="textbox"
          aria-label="Address"
          className="w-full rounded bg-neutral-100 dark:bg-neutral-900 px-2 py-1"
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value);
            setSuggestOpen(true);
            setHighlight(-1);
          }}
          onFocus={() => setSuggestOpen(true)}
          onBlur={() => {
            setSuggestOpen(false);
            setHighlight(-1);
          }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" && matches.length) {
              e.preventDefault();
              setHighlight((i) => (i + 1) % matches.length);
            } else if (e.key === "ArrowUp" && matches.length) {
              e.preventDefault();
              setHighlight((i) => (i <= 0 ? matches.length - 1 : i - 1));
            } else if (e.key === "Escape") {
              setSuggestOpen(false);
              setHighlight(-1);
            } else if (e.key === "Enter") {
              openURL(highlight >= 0 && matches[highlight] ? matches[highlight] : draft.trim());
            }
          }}
          aria-autocomplete="list"
          aria-controls="address-suggestions"
          aria-expanded={matches.length > 0}
        />
        {matches.length > 0 && (
          // onMouseDown prevents the input's blur from closing the list before
          // the click lands on a row.
          <ul
            id="address-suggestions"
            role="listbox"
            aria-label="Address suggestions"
            onMouseDown={(e) => e.preventDefault()}
            className="absolute left-0 right-0 top-full z-40 mt-1 max-h-64 overflow-y-auto rounded border border-border bg-popover py-1 text-popover-foreground shadow-md"
          >
            <li className="flex items-center justify-between px-2 py-0.5 text-xs text-muted-foreground" aria-live="polite">
              <span>{matches.length === 1 ? "1 match" : `${matches.length} matches`}</span>
              <span className="tabular-nums">
                {highlight >= 0 ? `${highlight + 1}/${matches.length}` : `${matches.length}`}
              </span>
            </li>
            {matches.map((u, i) => (
              <li
                key={u}
                role="option"
                aria-selected={i === highlight}
                title={u}
                onMouseEnter={() => setHighlight(i)}
                onClick={() => openURL(u)}
                className={
                  "cursor-pointer truncate px-2 py-1 " +
                  (i === highlight ? "bg-muted text-foreground" : "text-muted-foreground hover:bg-muted")
                }
              >
                {u}
              </li>
            ))}
          </ul>
        )}
      </div>
      {history.length > 0 && (
        <Popover open={historyOpen} onOpenChange={setHistoryOpen}>
          <PopoverTrigger asChild>
            <button aria-label="History" title="URL history" className="px-1">
              <History className="w-3.5 h-3.5" />
            </button>
          </PopoverTrigger>
          <PopoverContent align="end" className="w-80 p-1 text-sm">
            <div className="flex items-center justify-between px-2 py-1 text-xs text-muted-foreground">
              <span>{history.length === 1 ? "1 visited URL" : `${history.length} visited URLs`}</span>
              {props.onClearHistory && (
                <button
                  onClick={props.onClearHistory}
                  className="rounded px-1 text-xs text-red-500 hover:bg-muted hover:text-red-600"
                >
                  Clear history
                </button>
              )}
            </div>
            <ul className="max-h-72 overflow-y-auto" aria-label="URL history">
              {history.map((u) => (
                <li key={u} className="group flex items-center gap-1 rounded px-1 hover:bg-muted">
                  <button
                    onClick={() => openURL(u)}
                    title={u}
                    className="min-w-0 flex-1 truncate px-1 py-1 text-left text-muted-foreground group-hover:text-foreground"
                  >
                    {u}
                  </button>
                  {props.onRemoveHistory && (
                    <button
                      aria-label={`Remove ${u} from history`}
                      title="Remove from history"
                      onClick={() => props.onRemoveHistory!(u)}
                      className="shrink-0 rounded px-1 text-neutral-400 opacity-0 hover:bg-muted hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100"
                    >
                      ✕
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </PopoverContent>
        </Popover>
      )}
      {loading && (
        <span aria-label="Loading" className="px-1 flex items-center">
          <LoadingSpinner className="w-3.5 h-3.5" />
        </span>
      )}
      {/* Everything below is status chrome: inline on a desktop, folded into
          one overflow menu on a phone so the address stays readable. Each item
          keeps its own aria-label in both layouts. */}
      {!isMobile && (
        <>
          {status > 0 && (
            <span className={"px-1 tabular-nums " + (status >= 400 ? "text-red-500" : "text-neutral-500")}>
              {status}
            </span>
          )}
          {mode && <span className="px-1 text-xs uppercase text-neutral-400">{mode}</span>}
          {onDeviceChange && (
            <>
              <DeviceSelect
                device={device}
                landscape={landscape}
                onDeviceChange={onDeviceChange}
                className="max-w-40 bg-transparent px-1 text-xs outline-none"
              />
              {device && (
                <>
                  <span data-testid="cdp-device-size" className="px-1 text-xs tabular-nums text-neutral-500 dark:text-neutral-400">
                    {sizeLabel}
                  </span>
                  <button
                    data-testid="cdp-device-rotate"
                    title={landscape ? "Rotate to portrait" : "Rotate to landscape"}
                    aria-label="Rotate device"
                    onClick={() => onDeviceChange(device.id, !landscape)}
                    className="px-1"
                  >
                    {"\u21BB"}
                  </button>
                  <button
                    data-testid="cdp-device-close"
                    title="Back to responsive mode"
                    aria-label="Clear device"
                    onClick={() => onDeviceChange(null, false)}
                    className="px-1"
                  >
                    {"\u2715"}
                  </button>
                </>
              )}
            </>
          )}
          {onNetworkChange && (
            <NetworkSelect
              networkId={props.networkId ?? null}
              onNetworkChange={onNetworkChange}
              className="max-w-28 bg-transparent px-1 text-xs outline-none"
            />
          )}
          {zoomed && (
            <button
              aria-label="Reset zoom"
              title="Reset zoom to 100%"
              onClick={props.onResetZoom}
              className="px-1 text-xs tabular-nums text-neutral-500 hover:text-neutral-700 dark:hover:text-neutral-300"
            >
              {Math.round(zoom! * 100)}%
            </button>
          )}
          {error && <span className="px-1 text-xs text-red-500 truncate max-w-48">{error}</span>}
          {props.onVaultClick && (
            <button aria-label="Fill saved login" title="Fill saved login" onClick={props.onVaultClick} className="px-1">
              <KeyRound className="w-3.5 h-3.5" />
            </button>
          )}
          <button aria-label="Open externally" onClick={props.onOpenExternal} className="px-1">↗</button>
        </>
      )}
      {isMobile && (
        <Popover>
          <PopoverTrigger asChild>
            <button aria-label="More browser actions" className="px-1">
              <EllipsisVertical className="w-4 h-4" />
            </button>
          </PopoverTrigger>
          <PopoverContent align="end" className="w-48 p-1 text-sm">
            <button role="menuitem" onClick={props.onReload} className="w-full rounded px-2 py-1 text-left hover:bg-muted">
              Reload
            </button>
            {onDeviceChange && (
              <div className="px-2 py-1">
                <DeviceSelect
                  device={device}
                  landscape={landscape}
                  onDeviceChange={onDeviceChange}
                  className="w-full rounded bg-neutral-100 px-1 py-0.5 text-xs outline-none dark:bg-neutral-900"
                />
              </div>
            )}
            {onDeviceChange && device && (
              <>
                <div className="px-2 py-0.5 text-xs tabular-nums text-neutral-500 dark:text-neutral-400">{sizeLabel}</div>
                <button
                  role="menuitem"
                  data-testid="cdp-device-rotate"
                  aria-label="Rotate device"
                  onClick={() => onDeviceChange(device.id, !landscape)}
                  className="w-full rounded px-2 py-1 text-left hover:bg-muted"
                >
                  {landscape ? "Rotate to portrait" : "Rotate to landscape"}
                </button>
                <button
                  role="menuitem"
                  data-testid="cdp-device-close"
                  aria-label="Clear device"
                  onClick={() => onDeviceChange(null, false)}
                  className="w-full rounded px-2 py-1 text-left hover:bg-muted"
                >
                  Back to responsive mode
                </button>
              </>
            )}
            {onNetworkChange && (
              <div className="px-2 py-1">
                <NetworkSelect
                  networkId={props.networkId ?? null}
                  onNetworkChange={onNetworkChange}
                  className="w-full rounded bg-neutral-100 px-1 py-0.5 text-xs outline-none dark:bg-neutral-900"
                />
              </div>
            )}
            {zoomed && (
              <button role="menuitem" onClick={props.onResetZoom} className="w-full rounded px-2 py-1 text-left hover:bg-muted">
                Reset zoom ({Math.round(zoom! * 100)}%)
              </button>
            )}
            {props.onVaultClick && (
              <button role="menuitem" onClick={props.onVaultClick} className="w-full rounded px-2 py-1 text-left hover:bg-muted">
                Fill saved login
              </button>
            )}
            <button role="menuitem" onClick={props.onOpenExternal} className="w-full rounded px-2 py-1 text-left hover:bg-muted">
              Open externally
            </button>
            {(status > 0 || mode || error) && (
              <div className="px-2 py-1 text-xs text-neutral-500 dark:text-neutral-400 truncate">
                {[status > 0 ? String(status) : "", mode ?? "", error].filter(Boolean).join(" · ")}
              </div>
            )}
          </PopoverContent>
        </Popover>
      )}
    </div>
    {find?.active && (
      // The shared FindBar, the same markup every preview surface uses. It
      // sits under the address row and drives the page through capture.js.
      <FindBar
        query={find.query}
        onQueryChange={find.setQuery}
        current={find.current}
        count={find.count}
        searching={find.searching}
        opts={find.opts}
        onToggleOption={find.toggleOption}
        onNext={() => find.go(1)}
        onPrev={() => find.go(-1)}
        onClose={find.hide}
        placeholder="Find in page"
      />
    )}
  </>
  );
}
