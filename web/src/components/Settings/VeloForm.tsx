import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../../api/client";
import type { VeloStatus } from "../../api/types";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Loader2 } from "lucide-react";

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

// Velo starts its watcher in the background after a save, which can take 20s+.
// While the server reports "starting" the status is re-read every
// POLL_INTERVAL_MS; after SLOW_START_MS the form also says it is slow.
const POLL_INTERVAL_MS = 1500;
const SLOW_START_MS = 10_000;

// Settings → Files & Data → Velo.
//
// Project-scoped: the server reads and writes the per-user setting for the
// SELECTED project root, and `host` routes both calls to a remote project's
// server. Status is loaded on mount and whenever the project changes. The one
// exception is state "starting": the status is re-read every 1.5s until the
// state leaves "starting", and the project or host change or unmount stops it.
// Poll results update only the status panel, never the form inputs, so an edit
// in progress is not overwritten.
export default function VeloForm({
  project,
  host,
}: {
  project?: string;
  host?: string;
}) {
  const [status, setStatus] = useState<VeloStatus | null>(null);
  const [enabled, setEnabled] = useState(false);
  const [binary, setBinary] = useState("");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [slowStart, setSlowStart] = useState(false);
  // A request generation invalidates a stale status/save response after the
  // selected project changes. Without it a slow load for project A can apply
  // after the form switched to B, and Save would write A's override to B.
  const genRef = useRef(0);

  const starting = status?.state === "starting";
  const initializing = !starting && status?.initializing === true;
  const loadingStatus = starting || initializing;
  const statusState = status?.state;

  // Polls only while the watcher is starting or taking its first snapshot.
  // Keyed on the state string and initializing flag, not the status object:
  // every poll returns a new object, and re-running the effect on each one
  // would restart the slow-start timer and the poll chain.
  useEffect(() => {
    if (!project || !loadingStatus) {
      setSlowStart(false);
      return;
    }
    let cancelled = false;
    let pollTimer: ReturnType<typeof setTimeout> | undefined;
    const slowTimer = starting
      ? setTimeout(() => {
          if (!cancelled) setSlowStart(true);
        }, SLOW_START_MS)
      : undefined;
    // Chained timeouts, not setInterval: a slow read must not overlap the next one.
    const poll = async () => {
      try {
        const next = await api.getVeloStatus(project, host);
        if (cancelled) return;
        setStatus(next);
        if (next.state === "starting" || next.initializing) {
          pollTimer = setTimeout(poll, POLL_INTERVAL_MS);
        }
      } catch (err) {
        if (cancelled) return;
        // Stop polling on a failed read; the error stays visible until the next load or save.
        setError(errorMessage(err));
      }
    };
    pollTimer = setTimeout(poll, POLL_INTERVAL_MS);
    return () => {
      cancelled = true;
      if (slowTimer !== undefined) clearTimeout(slowTimer);
      clearTimeout(pollTimer);
    };
  }, [project, host, statusState, starting, loadingStatus]);

  const apply = (next: VeloStatus) => {
    setStatus(next);
    setEnabled(next.enabled);
    // Seed the input from the USER'S override, never the resolved path: writing
    // `binary` back would pin the version-specific path on the next disable.
    setBinary(next.configured_binary ?? "");
  };

  const load = useCallback(async () => {
    const gen = ++genRef.current;
    if (!project) {
      setStatus(null);
      setEnabled(false);
      setBinary("");
      setError(null);
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    // A failed load must not leave a previous project's status (and its
    // configured_binary) in the form, or a save would write it to this project.
    setStatus(null);
    try {
      const next = await api.getVeloStatus(project, host);
      if (gen !== genRef.current) return;
      apply(next);
    } catch (err) {
      if (gen !== genRef.current) return;
      setError(errorMessage(err));
    } finally {
      if (gen === genRef.current) setLoading(false);
    }
  }, [project, host]);

  useEffect(() => {
    void load();
  }, [load]);

  const save = async () => {
    if (!project) return;
    const gen = ++genRef.current;
    setSaving(true);
    setError(null);
    try {
      const next = await api.setVelo({ project, enabled, binary }, host);
      if (gen !== genRef.current) return;
      apply(next);
      window.dispatchEvent(new CustomEvent("ocode:velo-changed"));
    } catch (err) {
      if (gen !== genRef.current) return;
      setError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  };

  const noProject = !project;
  // Saving sends `binary` as the override. Until a status load succeeds that
  // value is unset, so a save would blank a persisted override (binary: "").
  // Keep Save/Enable disabled until the status has loaded.
  const controlsDisabled = noProject || saving || !status;

  return (
    <div className="p-6 max-w-lg space-y-4">
      <div className="space-y-1">
        <h2 className="text-sm font-semibold text-foreground">Velo</h2>
        <p className="text-xs text-muted-foreground">
          Watches this project's files and keeps restorable snapshots.
        </p>
      </div>
      {noProject && (
        <div className="text-xs text-muted-foreground">Open a project first.</div>
      )}
      {error && <div className="text-xs text-red-400">{error}</div>}
      {loading ? (
        <div className="flex items-center justify-center py-8">
          <Loader2 className="w-5 h-5 text-muted-foreground animate-spin" />
        </div>
      ) : (
        <>
          {status && (
            <div className="space-y-1 rounded-md border border-border bg-muted/40 p-3 text-xs">
              <div>
                <span className="text-muted-foreground">State: </span>
                {status.state}
                {starting && (
                  <span role="status" className="ml-2 inline-flex items-center gap-1.5 text-muted-foreground">
                    <Loader2 className="w-3 h-3 animate-spin" />
                    Starting velo… this can take a while
                  </span>
                )}
                {initializing && (
                  <span role="status" className="ml-2 inline-flex items-center gap-1.5 text-muted-foreground">
                    <Loader2 className="w-3 h-3 animate-spin" />
                    Initializing velo… taking the first snapshot
                  </span>
                )}
              </div>
              {starting && slowStart && (
                <div className="text-amber-400">
                  Still starting — velo is slow to respond (check the binary path)
                </div>
              )}
              {status.version && (
                <div>
                  <span className="text-muted-foreground">Version: </span>
                  {status.version}
                </div>
              )}
              {status.store && (
                <div>
                  <span className="text-muted-foreground">Store: </span>
                  {status.store}
                </div>
              )}
              {status.last_snapshot && (
                <div>
                  <span className="text-muted-foreground">Last snapshot: </span>
                  {status.last_snapshot}
                </div>
              )}
              {status.message && (
                <div className={status.state === "error" ? "text-red-400" : "text-amber-400"}>
                  {status.message}
                </div>
              )}
            </div>
          )}
          <label className="flex items-center gap-2 text-xs text-foreground">
            <input
              type="checkbox"
              checked={enabled}
              disabled={controlsDisabled}
              onChange={(e) => setEnabled(e.target.checked)}
            />
            Enable Velo watch
          </label>
          <div className="space-y-1.5">
            <label className="text-xs text-muted-foreground" htmlFor="velo-binary">
              Binary override
            </label>
            <Input
              id="velo-binary"
              value={binary}
              disabled={controlsDisabled}
              placeholder="Automatic (system, then bundled)"
              onChange={(e) => setBinary(e.target.value)}
              className="h-8 text-xs"
            />
          </div>
          <Button
            size="sm"
            onClick={save}
            disabled={controlsDisabled || starting}
            className="h-8 text-xs"
          >
            {saving && <Loader2 className="w-3.5 h-3.5 animate-spin mr-1.5" />}
            Save
          </Button>
        </>
      )}
      <div
        data-testid="velo-warning"
        className="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-400"
      >
        Velo stores copies of <code>.env</code>, <code>.env.*</code> and files
        deleted from the project under <code>.velo</code>. Add <code>.velo</code> to
        your <code>.gitignore</code>.
      </div>
    </div>
  );
}
