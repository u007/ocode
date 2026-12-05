import { useState } from "react";
import { api } from "@/api/client";
import type { LocalDownloadJob } from "@/api/types";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import type { LocalDownloadsStore } from "./useLocalDownloads";
import {
  DOWNLOAD_STATE_LABEL,
  errorMessage,
  formatSize,
  isActiveDownload,
  progressPercent,
} from "./format";

export interface DownloadsTabProps {
  store: LocalDownloadsStore;
  onGoToLibrary: () => void;
}

/** Download jobs with live progress, plus cancel, retry and a link to the Library. */
export function DownloadsTab({ store, onGoToLibrary }: DownloadsTabProps) {
  const { jobs, status, error, refresh, insertIfMissing } = store;
  const [busyId, setBusyId] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");

  const cancel = async (job: LocalDownloadJob) => {
    setBusyId(job.id);
    setActionError("");
    try {
      // 204. The state change arrives as an event; the refetch reconciles now.
      await api.cancelLocalDownload(job.id);
      await refresh();
    } catch (err) {
      console.error(`Models: failed to cancel download ${job.id} (${job.repo}/${job.file})`, err);
      setActionError(`Could not cancel ${job.file}: ${errorMessage(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  const retry = async (job: LocalDownloadJob) => {
    setBusyId(job.id);
    setActionError("");
    try {
      // Same repo, file and projector, as a new job. The projector is sent only
      // when the job had one: the request never carries "".
      const res = await api.startLocalDownload({
        repo: job.repo,
        file: job.file,
        ...(job.mmproj_file ? { mmproj_file: job.mmproj_file } : {}),
      });
      insertIfMissing(res.job);
    } catch (err) {
      console.error(`Models: failed to retry download of ${job.repo}/${job.file}`, err);
      setActionError(`Could not retry ${job.file}: ${errorMessage(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  if (status === "loading") {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Loading downloads...
      </p>
    );
  }

  return (
    <div className="space-y-3">
      {error && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
          <span>Could not load downloads: {error}</span>
          <Button size="sm" variant="outline" onClick={() => void refresh()}>
            Retry
          </Button>
        </div>
      )}
      {actionError && (
        <p role="alert" className="text-sm text-destructive">
          {actionError}
        </p>
      )}

      {status === "ready" && jobs.length === 0 && (
        <p className="rounded-md border border-dashed p-6 text-center text-sm text-muted-foreground">
          No downloads yet. Find a model in Discover.
        </p>
      )}

      {jobs.length > 0 && (
        <ul aria-label="Downloads" className="divide-y rounded-md border">
          {jobs.map((job) => {
            const percent = progressPercent(job.done, job.total);
            const busy = busyId === job.id;
            const active = isActiveDownload(job.state);
            return (
              <li key={job.id} className="space-y-2 p-3">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <div className="min-w-0">
                    <p className="break-all font-mono text-xs">{job.file}</p>
                    <p className="break-all text-xs text-muted-foreground">{job.repo}</p>
                  </div>
                  <p className="text-sm">
                    <span className="font-medium">{DOWNLOAD_STATE_LABEL[job.state]}</span>
                  </p>
                </div>
                <Progress value={percent} aria-label={`Progress for ${job.file}`} />
                <p className="text-xs tabular-nums text-muted-foreground">
                  {job.total > 0
                    ? `${formatSize(job.done)} of ${formatSize(job.total)}`
                    : formatSize(job.done)}
                </p>
                {job.error && <p className="text-xs text-destructive">{job.error}</p>}
                <div className="flex flex-wrap gap-2">
                  {active && (
                    <Button
                      size="sm"
                      variant="outline"
                      aria-label={`Cancel download of ${job.file}`}
                      disabled={busy}
                      onClick={() => void cancel(job)}
                    >
                      Cancel
                    </Button>
                  )}
                  {(job.state === "failed" || job.state === "cancelled") && (
                    <Button
                      size="sm"
                      variant="outline"
                      aria-label={`Retry download of ${job.file}`}
                      disabled={busy}
                      onClick={() => void retry(job)}
                    >
                      Retry
                    </Button>
                  )}
                  {job.state === "completed" && (
                    <Button size="sm" variant="link" onClick={onGoToLibrary}>
                      Open in Library
                    </Button>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
