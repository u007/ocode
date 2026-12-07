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
  // Ids of jobs whose completion is already accounted for. Both the SSE handler
  // and the poll (refresh) check it, so a completion seen by both fires once.
  const completedSeen = useRef(new Set<string>());
  // False until the first successful list read. Jobs already completed at that
  // point were not transitions while the view was open, so they are recorded
  // without firing.
  const listSeeded = useRef(false);
  // Sequence of the latest `local_download` event, and for each job id the
  // sequence of its latest event. A poll takes the seq when it starts; a row for
  // a job whose event came after that is older than the event, so it is skipped.
  const eventSeq = useRef(0);
  const lastEventSeq = useRef(new Map<string, number>());

  useEffect(() => {
    onCompletedRef.current = options.onCompleted;
  }, [options.onCompleted]);

  const markCompleted = useCallback((id: string) => {
    if (completedSeen.current.has(id)) return;
    completedSeen.current.add(id);
    onCompletedRef.current?.();
  }, []);

  const refresh = useCallback(async () => {
    const seq = ++refreshSeq.current;
    const pollStartedAt = eventSeq.current;
    try {
      const res = await api.listLocalDownloads();
      if (seq !== refreshSeq.current) return;
      // Jobs with an event that arrived after this poll began: the event is newer
      // than the poll's copy, so the poll must not overwrite it.
      const newer = new Set<string>();
      for (const [id, at] of lastEventSeq.current) {
        if (at > pollStartedAt) newer.add(id);
      }
      setJobs((prev) => {
        const current = new Map(prev.map((j) => [j.id, j]));
        const polled = res.jobs.flatMap((j) => {
          if (!newer.has(j.id)) return [j];
          const kept = current.get(j.id);
          return kept ? [kept] : [];
        });
        // A job an event created after the poll began is not in the poll's list.
        const polledIds = new Set(res.jobs.map((j) => j.id));
        const created = prev.filter((j) => newer.has(j.id) && !polledIds.has(j.id));
        return [...created, ...polled];
      });
      setStatus("ready");
      setError("");
      // The SSE event is the usual path to "completed", but a dropped event
      // would leave Library stale, so the poll checks for the transition too.
      for (const job of res.jobs) {
        if (newer.has(job.id)) continue; // the event already settled this job
        if (job.state !== "completed") continue;
        if (listSeeded.current) {
          markCompleted(job.id);
        } else {
          completedSeen.current.add(job.id);
        }
      }
      listSeeded.current = true;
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
      eventSeq.current += 1;
      lastEventSeq.current.set(job.id, eventSeq.current);
      setJobs((prev) =>
        prev.some((j) => j.id === job.id)
          ? prev.map((j) => (j.id === job.id ? job : j))
          : [job, ...prev],
      );
      if (job.state === "completed") markCompleted(job.id);
    });
    const offReconnect = eventBus.onReconnect(() => {
      void refresh();
    });
    return () => {
      offJob();
      offReconnect();
      refreshSeq.current++;
    };
  }, [refresh, markCompleted]);

  return { jobs, status, error, refresh, insertIfMissing };
}
