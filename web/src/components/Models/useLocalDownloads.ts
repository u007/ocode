import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "@/api/client";
import type { LocalDownloadJob } from "@/api/types";
import { eventBus } from "@/lib/eventBus";
import { errorMessage, isActiveDownload, LIVE_REFRESH_INTERVAL_MS } from "./format";

export interface LocalDownloadsStore {
  /** Newest first, as the server orders them. */
  jobs: LocalDownloadJob[];
  status: "loading" | "ready" | "error";
  error: string;
  refresh: () => Promise<void>;
  /**
   * Adds a job the server just returned from a POST, unless the job is already
   * listed. A `local_download` event for the same job can arrive before the POST
   * answer, and that event is newer, so the answer must never overwrite it.
   */
  insertIfMissing: (job: LocalDownloadJob) => void;
}

export interface UseLocalDownloadsOptions {
  /** Fired once when a job transitions to "completed" (the model is now installed). */
  onCompleted?: () => void;
}

/**
 * Download jobs, kept live by `local_download` events (one per progress tick
 * and state change). Lives at the view level so a job keeps updating while the
 * user is on another tab.
 */
export function useLocalDownloads(options: UseLocalDownloadsOptions = {}): LocalDownloadsStore {
  const [jobs, setJobs] = useState<LocalDownloadJob[]>([]);
  const [status, setStatus] = useState<LocalDownloadsStore["status"]>("loading");
  const [error, setError] = useState("");
  const onCompletedRef = useRef(options.onCompleted);
  const refreshSeq = useRef(0);
  // Job ids already reported as completed (or seen completed on the first
  // load). Both the event path and the poll path consult it, so one job fires
  // onCompleted once, whichever path sees it first.
  const completedNotified = useRef(new Set<string>());
  const loadedOnce = useRef(false);

  useEffect(() => {
    onCompletedRef.current = options.onCompleted;
  }, [options.onCompleted]);

  const refresh = useCallback(async () => {
    const seq = ++refreshSeq.current;
    try {
      const res = await api.listLocalDownloads();
      if (seq !== refreshSeq.current) return;
      setJobs(res.jobs);
      setStatus("ready");
      setError("");
      // A dropped local_download event leaves the event path blind, so the
      // poll compares the answer with what this view has already seen. The
      // first successful load only records completions: those jobs were
      // completed before this view existed, so nothing newly completed.
      const firstLoad = !loadedOnce.current;
      loadedOnce.current = true;
      const newlyCompleted = res.jobs.filter(
        (j) => j.state === "completed" && !completedNotified.current.has(j.id),
      );
      for (const job of newlyCompleted) completedNotified.current.add(job.id);
      if (!firstLoad) newlyCompleted.forEach(() => onCompletedRef.current?.());
    } catch (err) {
      if (seq !== refreshSeq.current) return;
      console.error("Models: failed to load the download list (GET /api/local/downloads)", err);
      setStatus("error");
      setError(errorMessage(err));
    }
  }, []);

  const insertIfMissing = useCallback((job: LocalDownloadJob) => {
    setJobs((prev) => (prev.some((j) => j.id === job.id) ? prev : [job, ...prev]));
  }, []);

  // A dropped progress event would leave a row on Downloading forever, so while
  // any job is active the list is refetched on a timer. The timer keys on the
  // boolean, not the list, so a progress tick does not restart it.
  const anyActive = jobs.some((j) => isActiveDownload(j.state));
  useEffect(() => {
    if (!anyActive) return;
    const timer = setInterval(() => {
      void refresh();
    }, LIVE_REFRESH_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [anyActive, refresh]);

  useEffect(() => {
    void refresh();
    const offJob = eventBus.on("local_download", (env) => {
      // Relayed frames carry the remote host; this view lists local jobs only.
      if (env.host) return;
      const job = env.data as LocalDownloadJob;
      setJobs((prev) =>
        prev.some((j) => j.id === job.id)
          ? prev.map((j) => (j.id === job.id ? job : j))
          : [job, ...prev],
      );
      if (job.state === "completed" && !completedNotified.current.has(job.id)) {
        completedNotified.current.add(job.id);
        onCompletedRef.current?.();
      }
    });
    const offReconnect = eventBus.onReconnect(() => {
      void refresh();
    });
    return () => {
      offJob();
      offReconnect();
      refreshSeq.current++;
    };
  }, [refresh]);

  return { jobs, status, error, refresh, insertIfMissing };
}
