import { useState } from "react";
import { Pause } from "lucide-react";
import { Button } from "@/components/ui/button";
import { api } from "../../api/client";

/**
 * PeerPauseBanner — one compact row above the composer while an external agent
 * (peer control socket) has paused this session. Resume clears the pause on the
 * server; the resulting `peer_pause` event clears this row, so the row is not
 * cleared optimistically.
 */
export function PeerPauseBanner({
  sessionId,
  host,
  pausedBy,
}: {
  sessionId: string;
  host?: string;
  pausedBy: string;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const resume = () => {
    setBusy(true);
    setError(null);
    api
      .resumePeerSession(sessionId, host)
      .catch((err: unknown) => setError(err instanceof Error ? err.message : "Resume failed"))
      .finally(() => setBusy(false));
  };

  return (
    <div
      role="status"
      data-testid="peer-pause-banner"
      className="flex flex-wrap items-center gap-x-2 gap-y-1 border-t border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs text-amber-700 dark:text-amber-300"
    >
      <Pause className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
      <span className="min-w-0 flex-1 truncate">
        Paused by <span className="font-medium">{pausedBy}</span>
      </span>
      {error && (
        <span className="min-w-0 max-w-[40%] truncate text-destructive" title={error}>
          {error}
        </span>
      )}
      <Button
        variant="outline"
        size="sm"
        className="h-6 shrink-0 px-2 text-[11px]"
        disabled={busy}
        onClick={resume}
      >
        {busy ? "Resuming…" : "Resume"}
      </Button>
    </div>
  );
}
