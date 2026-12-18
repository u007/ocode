import { useCallback, useEffect, useRef, useState } from "react";
import { History, RotateCcw, AlertTriangle } from "lucide-react";
import { api } from "@/api/client";
import type { VeloDiffHunk, VeloFileDiff, VeloFileVersion } from "@/api/types";
import { Button } from "../ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "../ui/dialog";

const PAGE_SIZE = 50;

const STATUS_LABELS: Record<string, string> = {
  A: "Added",
  M: "Modified",
  D: "Deleted",
  R: "Renamed",
};

export interface VeloHistoryTabProps {
  path: string;
  projectRoot?: string;
  projectHost?: string;
  /** True when a file editor tab for this path (same project/host) is open
   *  with unsaved edits. Restore writes disk; the dirty buffer will conflict
   *  on save, so the tab warns before replacing the file. */
  hasUnsavedEditor?: boolean;
  /** Called after a successful restore so open clean editor tabs of the same
   *  file can reload the new contents immediately. */
  onRestored?: (path: string, projectRoot?: string, projectHost?: string) => void;
}

interface PendingRestore {
  kind: "file" | "chunk";
  hunk?: VeloDiffHunk;
}

function fileNameFromPath(path: string): string {
  return path.split(/[\\/]/).pop() || path;
}

function shortSnapshot(id: string): string {
  return id.length > 20 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id;
}

function statusLabel(status: string): string {
  return STATUS_LABELS[status] ?? status;
}

function describeError(err: unknown): string {
  if (err instanceof Error) return err.message;
  return String(err);
}

/** A 404 from a remote host most likely means its ocode predates this route. */
function describeHistoryError(err: unknown, host?: string): string {
  const msg = describeError(err);
  const status = (err as { status?: number } | null)?.status;
  if (host && status === 404) {
    return `${msg} — the remote host may be running an older ocode; update and restart it.`;
  }
  return msg;
}

function hunkRangeLabel(h: VeloDiffHunk, comparePrevious: boolean): string {
  const oldLabel = comparePrevious ? "previous version" : "this version";
  const newLabel = comparePrevious ? "this version" : "current";
  const oldText =
    h.old_end > h.old_start
      ? `${oldLabel} lines ${h.old_start + 1}–${h.old_end}`
      : `${oldLabel} line ${h.old_start + 1}`;
  const newText =
    h.new_end > h.new_start
      ? `${newLabel} lines ${h.new_start + 1}–${h.new_end}`
      : `${newLabel} line ${h.new_start + 1}`;
  return `${oldText} → ${newText}`;
}

function lineClass(kind: string): string {
  switch (kind) {
    case "delete":
      return "bg-red-500/10 text-red-400";
    case "insert":
      return "bg-green-500/10 text-green-400";
    default:
      return "text-muted-foreground";
  }
}

function linePrefix(kind: string): string {
  switch (kind) {
    case "delete":
      return "-";
    case "insert":
      return "+";
    default:
      return " ";
  }
}

/**
 * Read-only Velo version history for one file: lists snapshots that touched
 * the file, shows each selected snapshot's diff against the current working
 * file, and restores either the whole file or one changed chunk from it.
 */
export default function VeloHistoryTab({
  path,
  projectRoot,
  projectHost,
  hasUnsavedEditor,
  onRestored,
}: VeloHistoryTabProps) {
  const [versions, setVersions] = useState<VeloFileVersion[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [enabled, setEnabled] = useState<boolean | null>(null);
  const [listLoading, setListLoading] = useState(true);
  const [listError, setListError] = useState<string | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [listRev, setListRev] = useState(0);
  // Server-side offset of the next page. Tracked separately from
  // `versions.length` because a new snapshot arriving between pages shifts the
  // server's offsets: reusing the unique-row count would re-request the same
  // tail forever, and a repeated id is filtered on append to avoid duplicate
  // React keys.
  const nextSkipRef = useRef(0);

  const [selected, setSelected] = useState<string | null>(null);
  const [compareMode, setCompareMode] = useState<"current" | "previous">("current");
  const [diff, setDiff] = useState<VeloFileDiff | null>(null);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState<string | null>(null);
  const [diffRev, setDiffRev] = useState(0);

  const [pending, setPending] = useState<PendingRestore | null>(null);
  const [acting, setActing] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const selectedIndex = selected ? versions.findIndex((v) => v.snapshot === selected) : -1;
  const selectedVersion = selectedIndex >= 0 ? versions[selectedIndex] : null;
  // The previous version is the file's own next-older history row, never the
  // project's previous snapshot (the file may be unchanged there).
  const prevVersion =
    selectedIndex >= 0 && selectedIndex + 1 < versions.length ? versions[selectedIndex + 1] : null;
  const comparePrevious = compareMode === "previous" && prevVersion !== null;
  const againstSnapshot = comparePrevious ? prevVersion.snapshot : undefined;

  useEffect(() => {
    if (!projectRoot) {
      setListLoading(false);
      return;
    }
    let cancelled = false;
    setListLoading(true);
    setListError(null);
    api
      .getVeloFileHistory(projectRoot, path, { limit: PAGE_SIZE }, projectHost)
      .then((res) => {
        if (cancelled) return;
        const next = res?.versions ?? [];
        setEnabled(!!res?.enabled);
        setVersions(next);
        nextSkipRef.current = next.length;
        setHasMore(!!res?.has_more);
        setSelected((prev) => {
          if (prev && next.some((v) => v.snapshot === prev)) return prev;
          return next[0]?.snapshot ?? null;
        });
      })
      .catch((err) => {
        if (cancelled) return;
        setEnabled(null);
        setVersions([]);
        setHasMore(false);
        setListError(describeHistoryError(err, projectHost));
      })
      .finally(() => {
        if (!cancelled) setListLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [projectRoot, path, projectHost, listRev]);

  useEffect(() => {
    if (!projectRoot || !selected || enabled !== true) {
      setDiff(null);
      setDiffLoading(false);
      setDiffError(null);
      return;
    }
    let cancelled = false;
    setDiffLoading(true);
    setDiffError(null);
    const opts = againstSnapshot ? { against: againstSnapshot } : undefined;
    api
      .getVeloFileDiff(projectRoot, path, selected, opts, projectHost)
      .then((res) => {
        if (!cancelled) setDiff(res);
      })
      .catch((err) => {
        if (cancelled) return;
        setDiff(null);
        setDiffError(describeHistoryError(err, projectHost));
      })
      .finally(() => {
        if (!cancelled) setDiffLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [projectRoot, path, selected, againstSnapshot, projectHost, enabled, diffRev]);

  const loadMore = useCallback(async () => {
    if (!projectRoot || loadingMore) return;
    setLoadingMore(true);
    setListError(null);
    try {
      const res = await api.getVeloFileHistory(
        projectRoot,
        path,
        { skip: nextSkipRef.current, limit: PAGE_SIZE },
        projectHost,
      );
      const raw = res?.versions ?? [];
      nextSkipRef.current += raw.length;
      setVersions((prev) => {
        const seen = new Set(prev.map((v) => v.snapshot));
        return [...prev, ...raw.filter((v) => !seen.has(v.snapshot))];
      });
      setHasMore(!!res?.has_more);
    } catch (err) {
      setListError(describeHistoryError(err, projectHost));
    } finally {
      setLoadingMore(false);
    }
  }, [projectRoot, path, projectHost, loadingMore]);

  const selectVersion = (snapshot: string) => {
    const idx = versions.findIndex((v) => v.snapshot === snapshot);
    if (compareMode === "previous" && idx >= 0 && idx + 1 >= versions.length) {
      // The newly selected version is the oldest loaded row: fall back to the
      // current comparison so the toggle never shows a previous-mode label
      // with a current-mode diff after the user later moves to a newer row.
      setCompareMode("current");
    }
    setSelected(snapshot);
    setNotice(null);
    setActionError(null);
  };

  const openRestoreDialog = (kind: "file" | "chunk", hunk?: VeloDiffHunk) => {
    setActionError(null);
    setNotice(null);
    setPending({ kind, hunk });
  };

  const performRestore = async () => {
    if (!pending || !selected || !projectRoot || !diff) return;
    if (diff.against !== "current") {
      setActionError("Switch to Compare with current to restore from this version");
      return;
    }
    setActing(true);
    setActionError(null);
    setNotice(null);
    try {
      if (pending.kind === "file") {
        await api.restoreVeloFile(
          { project: projectRoot, path, snapshot: selected, current_hash: diff.current_hash },
          projectHost,
        );
        setNotice(`Restored ${fileNameFromPath(path)} from ${shortSnapshot(selected)}`);
      } else if (pending.hunk) {
        const h = pending.hunk;
        await api.restoreVeloChunk(
          {
            project: projectRoot,
            path,
            snapshot: selected,
            current_hash: diff.current_hash,
            old_start: h.old_start,
            old_end: h.old_end,
            new_start: h.new_start,
            new_end: h.new_end,
          },
          projectHost,
        );
        setNotice("Restored the chunk into the current file");
      }
      setPending(null);
      onRestored?.(path, projectRoot, projectHost);
      setDiffRev((r) => r + 1);
      setListRev((r) => r + 1);
    } catch (err) {
      // Keep the dialog open so the error is shown next to the action.
      setActionError(describeHistoryError(err, projectHost));
    } finally {
      setActing(false);
    }
  };

  const closeDialog = () => {
    if (acting) return;
    setPending(null);
    setActionError(null);
  };

  const canRestoreFile =
    !!diff &&
    diff.against === "current" &&
    !comparePrevious &&
    diff.snapshot_exists &&
    diff.status !== "identical" &&
    diff.current_hash !== "" &&
    !diffLoading;
  const restoreFileHint = comparePrevious
    ? "Switch to Compare with current to restore from this version"
    : !diff
      ? "Load a version first"
      : !diff.snapshot_exists
        ? "The file is not present in this version"
        : diff.status === "identical"
          ? "The current file already matches this version"
          : "Replace the whole working file with this version";

  if (!projectRoot) {
    return (
      <div className="flex h-full items-center justify-center p-4 text-sm text-muted-foreground">
        No project root for this file's history.
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 w-full" data-testid="velo-history-tab">
      <aside className="w-72 shrink-0 border-r border-border flex flex-col min-h-0">
        <div className="px-3 py-2 border-b border-border">
          <div className="flex items-center gap-1.5 text-xs font-medium">
            <History className="w-3.5 h-3.5" />
            <span className="truncate" title={path}>
              {fileNameFromPath(path)}
            </span>
          </div>
          <div className="mt-0.5 text-[11px] text-muted-foreground">Version history</div>
        </div>
        <div className="flex-1 min-h-0 overflow-auto p-2 space-y-1">
          {listLoading && (
            <div className="p-2 text-xs text-muted-foreground">Loading history…</div>
          )}
          {!listLoading && listError && (
            <div className="p-2 space-y-2">
              <div role="alert" className="text-xs text-red-400 break-words">
                {listError}
              </div>
              <Button size="sm" variant="outline" onClick={() => setListRev((r) => r + 1)}>
                Retry
              </Button>
            </div>
          )}
          {!listLoading && !listError && enabled === false && (
            <div className="p-2 text-xs text-muted-foreground space-y-1" data-testid="velo-history-disabled">
              <p>Velo is not enabled for this project.</p>
              <p>
                Enable it from the project&apos;s right-click menu or Settings → Files &amp; Data to
                start recording file versions.
              </p>
            </div>
          )}
          {!listLoading && !listError && enabled === true && versions.length === 0 && (
            <div className="p-2 text-xs text-muted-foreground" data-testid="velo-history-empty">
              No snapshots recorded for this file yet.
            </div>
          )}
          {!listLoading &&
            !listError &&
            enabled === true &&
            versions.map((v) => {
              const isSelected = v.snapshot === selected;
              return (
                <button
                  key={v.snapshot}
                  type="button"
                  data-testid={`velo-version-${v.snapshot}`}
                  aria-pressed={isSelected}
                  onClick={() => selectVersion(v.snapshot)}
                  className={`w-full text-left rounded-md border px-2 py-1.5 transition-colors ${
                    isSelected
                      ? "border-blue-500/40 bg-blue-600/15 text-foreground"
                      : "border-transparent hover:bg-muted text-muted-foreground hover:text-foreground"
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-medium truncate">{v.date}</span>
                    <span
                      className="shrink-0 text-[10px] uppercase tracking-wide px-1.5 py-0.5 rounded border border-border text-muted-foreground"
                      title={v.status}
                    >
                      {statusLabel(v.status)}
                    </span>
                  </div>
                  <div className="mt-0.5 flex items-center gap-1.5 text-[10px] text-muted-foreground font-mono">
                    <span title={v.snapshot}>{shortSnapshot(v.snapshot)}</span>
                    {v.tags?.map((t) => (
                      <span key={t} className="px-1 rounded bg-muted text-foreground/80">
                        {t}
                      </span>
                    ))}
                  </div>
                </button>
              );
            })}
          {!listLoading && !listError && enabled === true && hasMore && (
            <Button
              size="sm"
              variant="outline"
              className="w-full"
              onClick={() => void loadMore()}
              disabled={loadingMore}
            >
              {loadingMore ? "Loading…" : "Load more versions"}
            </Button>
          )}
        </div>
      </aside>

      <section className="flex-1 min-w-0 min-h-0 flex flex-col">
        {selected && selectedVersion ? (
          <>
            <div className="px-3 py-2 border-b border-border flex flex-wrap items-center gap-2">
              <div className="min-w-0 flex-1">
                <div className="text-xs font-medium">
                  {comparePrevious
                    ? `What changed in ${selectedVersion.date}`
                    : `Changes from ${selectedVersion.date}`}
                </div>
                <div
                  className="text-[11px] text-muted-foreground font-mono truncate"
                  title={selectedVersion.snapshot}
                >
                  {comparePrevious && prevVersion
                    ? `${prevVersion.snapshot} → ${selectedVersion.snapshot}`
                    : `${selectedVersion.snapshot} → current working file`}
                </div>
              </div>
              <div
                className="flex items-center rounded-md border border-border overflow-hidden shrink-0"
                role="group"
                aria-label="Compare with"
              >
                <button
                  type="button"
                  aria-pressed={!comparePrevious}
                  onClick={() => setCompareMode("current")}
                  className={`px-2 py-1 text-xs transition-colors ${
                    !comparePrevious
                      ? "bg-blue-600/20 text-blue-400"
                      : "text-muted-foreground hover:bg-muted hover:text-foreground"
                  }`}
                >
                  Compare with current
                </button>
                <button
                  type="button"
                  aria-pressed={comparePrevious}
                  disabled={!prevVersion}
                  title={
                    prevVersion
                      ? "Compare with the previous version to see what this version changed"
                      : selectedIndex === versions.length - 1 && hasMore
                        ? "Load more versions to compare with the previous version"
                        : "No earlier version is recorded for this file"
                  }
                  onClick={() => {
                    setCompareMode("previous");
                    setNotice(null);
                    setActionError(null);
                  }}
                  className={`px-2 py-1 text-xs border-l border-border transition-colors disabled:opacity-40 disabled:cursor-not-allowed ${
                    comparePrevious
                      ? "bg-blue-600/20 text-blue-400"
                      : "text-muted-foreground hover:bg-muted hover:text-foreground disabled:hover:bg-transparent"
                  }`}
                >
                  Previous change
                </button>
              </div>
              <Button
                size="sm"
                variant="outline"
                onClick={() => openRestoreDialog("file")}
                disabled={!canRestoreFile || acting}
                title={restoreFileHint}
              >
                <RotateCcw className="w-3.5 h-3.5 mr-1.5" />
                Restore file
              </Button>
            </div>
            {hasUnsavedEditor && !comparePrevious && (
              <div
                data-testid="velo-unsaved-warning"
                className="px-3 py-1.5 border-b border-border flex items-start gap-1.5 text-[11px] text-amber-500"
              >
                <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                <span>
                  An open editor tab has unsaved changes to this file. Restoring changes the file on
                  disk; saving that tab later may conflict.
                </span>
              </div>
            )}
            {notice && (
              <div role="status" className="px-3 py-1.5 border-b border-border text-xs text-green-400">
                {notice}
              </div>
            )}
            <div className="flex-1 min-h-0 overflow-auto p-3">
              {diffLoading && <div className="text-xs text-muted-foreground">Loading differences…</div>}
              {!diffLoading && diffError && (
                <div role="alert" className="text-xs text-red-400 break-words">
                  {diffError}
                </div>
              )}
              {!diffLoading && !diffError && diff && (
                <DiffBody
                  diff={diff}
                  selectedVersion={selectedVersion}
                  comparePrevious={comparePrevious}
                  acting={acting}
                  onRestoreChunk={(h) => openRestoreDialog("chunk", h)}
                />
              )}
            </div>
          </>
        ) : (
          <div className="flex-1 flex items-center justify-center p-4 text-sm text-muted-foreground">
            {enabled === false
              ? "Version history is unavailable while Velo is disabled."
              : listLoading
                ? "Loading history…"
                : "Select a version to compare it with the current file."}
          </div>
        )}
      </section>

      <Dialog
        open={pending !== null}
        onOpenChange={(open) => {
          if (!open) closeDialog();
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {pending?.kind === "chunk" ? "Restore this chunk?" : "Restore entire file?"}
            </DialogTitle>
            <DialogDescription>
              {pending?.kind === "chunk"
                ? `Replace the current lines with the lines from version ${selected ? shortSnapshot(selected) : ""}${
                    pending.hunk ? ` (${hunkRangeLabel(pending.hunk, false)})` : ""
                  }. The current working file is snapshotted first.`
                : `Replace ${fileNameFromPath(path)} with the copy from version ${
                    selected ? shortSnapshot(selected) : ""
                  }. The current working file is snapshotted first.`}
            </DialogDescription>
          </DialogHeader>
          {actionError && (
            <p role="alert" className="text-sm text-red-400 break-words">
              {actionError}
            </p>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={closeDialog} disabled={acting}>
              Cancel
            </Button>
            <Button variant="destructive" onClick={() => void performRestore()} disabled={acting}>
              {acting ? "Restoring…" : "Restore"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function DiffBody({
  diff,
  selectedVersion,
  comparePrevious,
  acting,
  onRestoreChunk,
}: {
  diff: VeloFileDiff;
  selectedVersion: VeloFileVersion;
  comparePrevious: boolean;
  acting: boolean;
  onRestoreChunk: (hunk: VeloDiffHunk) => void;
}) {
  const oldExists = comparePrevious ? diff.against_exists : diff.snapshot_exists;
  const newExists = comparePrevious ? diff.snapshot_exists : diff.against_exists;
  if (diff.status === "identical") {
    return (
      <div className="text-xs text-muted-foreground" data-testid="velo-diff-identical">
        {comparePrevious
          ? "This version is identical to the previous version."
          : "This version matches the current file."}
      </div>
    );
  }
  if (diff.status === "binary" || diff.is_binary) {
    return (
      <div className="text-xs text-muted-foreground" data-testid="velo-diff-binary">
        Binary file — differences are not shown.
        {!comparePrevious && " Restore the whole file if needed."}
      </div>
    );
  }
  if (diff.status === "too_large") {
    return (
      <div className="text-xs text-muted-foreground" data-testid="velo-diff-too-large">
        {diff.message || "This file is too large to diff."}
      </div>
    );
  }
  if (!oldExists && !newExists) {
    return (
      <div className="text-xs text-muted-foreground" data-testid="velo-diff-none">
        {comparePrevious
          ? "The file is not present in either version."
          : "The file is not present in this version or in the current working tree."}
      </div>
    );
  }
  if (diff.hunks.length === 0) {
    return (
      <div className="text-xs text-muted-foreground space-y-1" data-testid="velo-diff-empty">
        {comparePrevious ? (
          <>
            {!oldExists && <p>The file was added in this version.</p>}
            {oldExists && !newExists && <p>The file was removed in this version.</p>}
            {oldExists && newExists && <p>No textual differences.</p>}
          </>
        ) : (
          <>
            {!diff.snapshot_exists && <p>The file is not present in version {selectedVersion.snapshot}.</p>}
            {diff.snapshot_exists && !diff.against_exists && (
              <p>The file is missing from the current working tree.</p>
            )}
            {diff.snapshot_exists && diff.against_exists && <p>No textual differences.</p>}
          </>
        )}
      </div>
    );
  }
  const banner = comparePrevious
    ? !diff.snapshot_exists
      ? "The file was removed in this version."
      : !diff.against_exists
        ? "The file is new in this version."
        : ""
    : !diff.snapshot_exists
      ? "The file is not present in this version, so restoring it is disabled."
      : "";
  return (
    <div className="space-y-3">
      <div className="text-[11px] text-muted-foreground">
        {comparePrevious
          ? "Showing what this version changed compared with the previous version (old → this version). Read-only: switch to Compare with current to restore."
          : "Showing changes from the selected version (snapshot) to the current working file. Restoring a chunk replaces the current lines with the version's lines."}
      </div>
      {banner && (
        <div className="text-xs text-amber-500" data-testid="velo-diff-snapshot-missing">
          {banner}
        </div>
      )}
      {diff.hunks.map((h, i) => (
        <div
          key={`${h.old_start}-${h.old_end}-${h.new_start}-${h.new_end}-${i}`}
          data-testid="velo-hunk"
          className="border border-border rounded-md overflow-hidden"
        >
          <div className="flex flex-wrap items-center justify-between gap-2 px-2 py-1 bg-muted/50 border-b border-border">
            <span className="text-[11px] text-muted-foreground font-mono">
              {hunkRangeLabel(h, comparePrevious)}
            </span>
            <Button
              size="sm"
              variant="outline"
              onClick={() => onRestoreChunk(h)}
              disabled={acting || comparePrevious || !diff.snapshot_exists}
              title={
                comparePrevious
                  ? "Switch to Compare with current to restore this chunk"
                  : diff.snapshot_exists
                    ? "Replace the current lines with this chunk from the selected version"
                    : "The file is not present in this version"
              }
            >
              Restore chunk
            </Button>
          </div>
          <div className="font-mono text-xs">
            {h.lines.map((line, li) => (
              <div
                key={li}
                className={`flex px-2 ${lineClass(line.kind)}`}
                data-kind={line.kind}
              >
                <span className="select-none w-4 shrink-0" aria-hidden="true">
                  {linePrefix(line.kind)}
                </span>
                <span className="select-none w-8 shrink-0 text-right pr-2 text-[10px] leading-5 text-muted-foreground/70">
                  {line.new_line ?? line.old_line ?? ""}
                </span>
                <span className="whitespace-pre-wrap break-words flex-1">{line.text}</span>
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
