import { useEffect, useState, useSyncExternalStore } from "react";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import {
  cancelRemoteFileLoad,
  getRemoteFileLoads,
  restartRemoteFileLoad,
  resumeRemoteFileLoad,
  subscribeRemoteFileLoads,
  type RemoteFileLoadInfo,
} from "@/lib/remoteFileLoad";

// A fast open never shows a card; a load that is still running after this
// long does. Reconnecting and failed loads show immediately.
const SHOW_AFTER_MS = 400;
const MAX_RETRIES = 3;

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function LoadCard({ load }: { load: RemoteFileLoadInfo }) {
  const [revealed, setRevealed] = useState(false);
  useEffect(() => {
    if (revealed) return;
    const timer = window.setTimeout(() => setRevealed(true), SHOW_AFTER_MS);
    return () => window.clearTimeout(timer);
  }, [revealed]);

  if (load.status === "loading" && !revealed) return null;

  const percent = load.total > 0 ? Math.min(100, Math.floor((load.received / load.total) * 100)) : 0;

  return (
    <div
      role="status"
      aria-label={`Loading ${load.name}`}
      className="pointer-events-auto flex flex-col gap-2 rounded-md border border-border bg-popover p-3 text-popover-foreground shadow-md"
    >
      <div className="truncate text-sm font-medium" title={load.name}>
        {load.name}
      </div>

      {load.status === "loading" && (
        <>
          <Progress value={percent} aria-label={`Loading ${load.name}`} />
          <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
            <span>
              {percent}% · {formatBytes(load.received)}
              {load.total > 0 ? ` / ${formatBytes(load.total)}` : ""}
            </span>
            <Button size="sm" variant="ghost" aria-label={`Cancel loading ${load.name}`} onClick={() => cancelRemoteFileLoad(load.id)}>
              Cancel
            </Button>
          </div>
        </>
      )}

      {load.status === "reconnecting" && (
        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <span>
            Disconnected. Reconnecting ({load.attempt}/{MAX_RETRIES})…
          </span>
          <Button size="sm" variant="ghost" aria-label={`Cancel loading ${load.name}`} onClick={() => cancelRemoteFileLoad(load.id)}>
            Cancel
          </Button>
        </div>
      )}

      {load.status === "failed" && (
        <>
          <div className="text-xs text-muted-foreground">
            <div className="font-medium text-foreground">Disconnected</div>
            {load.lastError && <div className="break-words">{load.lastError}</div>}
          </div>
          <div className="flex justify-end gap-1">
            <Button size="sm" variant="outline" aria-label={`Resume loading ${load.name}`} onClick={() => resumeRemoteFileLoad(load.id)}>
              Resume
            </Button>
            <Button size="sm" variant="outline" aria-label={`Restart loading ${load.name}`} onClick={() => restartRemoteFileLoad(load.id)}>
              Restart
            </Button>
            <Button size="sm" variant="ghost" aria-label={`Cancel loading ${load.name}`} onClick={() => cancelRemoteFileLoad(load.id)}>
              Cancel
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

/** Bottom-right stack of active remote file loads. Mount once, at app level. */
export default function RemoteFileLoads() {
  const loads = useSyncExternalStore(subscribeRemoteFileLoads, getRemoteFileLoads, getRemoteFileLoads);
  if (loads.length === 0) return null;
  return (
    <div className="pointer-events-none fixed bottom-4 right-4 z-50 flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2">
      {loads.map((load) => (
        <LoadCard key={load.id} load={load} />
      ))}
    </div>
  );
}
