import { useEffect, useState } from "react";
import { EllipsisVertical, KeyRound } from "lucide-react";
import type { BrowseMode } from "../../lib/browserStore";
import { useIsMobile } from "../../hooks/useIsMobile";
import { Popover, PopoverContent, PopoverTrigger } from "../ui/popover";
import { LoadingSpinner } from "./LoadingSpinner";
import { DEVICE_PRESETS, findDevicePreset, type DevicePreset } from "./devicePresets";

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
  onNavigate: (url: string) => void;
  onBack: () => void;
  onForward: () => void;
  onReload: () => void;
  onOpenExternal: () => void;
  onResetZoom?: () => void;
  /** Opens the saved-login picker. Omitted where autofill is not wired (chrome mode), which hides the key button. */
  onVaultClick?: () => void;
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
  const isMobile = useIsMobile();

  const loading = status === 0 && !error;
  const zoomed = !!zoom && Math.abs(zoom - 1) > 0.001;
  const device = findDevicePreset(props.deviceId);
  const landscape = !!props.landscape;
  const onDeviceChange = props.onDeviceChange;
  const sizeLabel = device ? deviceSizeLabel(device, landscape) : "";

  return (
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
  );
}
