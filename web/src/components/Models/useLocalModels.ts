import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "@/api/client";
import type { LocalModel, LocalModelStateEvent } from "@/api/types";
import { eventBus } from "@/lib/eventBus";
import { errorMessage, LIVE_REFRESH_INTERVAL_MS } from "./format";

export interface LocalModelsStore {
  models: LocalModel[];
  /** "loading" only before the first answer; a failed refresh keeps the last list. */
  status: "loading" | "ready" | "error";
  error: string;
  refresh: () => Promise<void>;
}

/**
 * The installed/built-in model list, kept live by `local_model_state` events.
 * A refetch is the reconcile path: on mount, on bus reconnect, and when an
 * event names a model the list does not have yet.
 */
export function useLocalModels(): LocalModelsStore {
  const [models, setModels] = useState<LocalModel[]>([]);
  const [status, setStatus] = useState<LocalModelsStore["status"]>("loading");
  const [error, setError] = useState("");
  const modelsRef = useRef<LocalModel[]>([]);
  // Bumped by every refresh; an answer from an older refresh is dropped.
  const refreshSeq = useRef(0);

  useEffect(() => {
    modelsRef.current = models;
  }, [models]);

  const refresh = useCallback(async () => {
    const seq = ++refreshSeq.current;
    try {
      const res = await api.listLocalModels();
      if (seq !== refreshSeq.current) return;
      setModels(res.models);
      setStatus("ready");
      setError("");
    } catch (err) {
      if (seq !== refreshSeq.current) return;
      console.error("Models: failed to load the local model list (GET /api/local/models)", err);
      setStatus("error");
      setError(errorMessage(err));
    }
  }, []);

  // A starting model changes state by its own process. While any model is
  // starting, refetch on a timer, so a dropped event cannot leave its row on
  // Starting. The timer keys on the boolean, not the list, so a list update does
  // not restart it.
  const anyStarting = models.some((m) => m.state === "starting");
  useEffect(() => {
    if (!anyStarting) return;
    const timer = setInterval(() => {
      void refresh();
    }, LIVE_REFRESH_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [anyStarting, refresh]);

  useEffect(() => {
    void refresh();
    const offState = eventBus.on("local_model_state", (env) => {
      // Relayed frames carry the remote host; this view lists local models only.
      if (env.host) return;
      const { id, state, error } = env.data as LocalModelStateEvent;
      const applicable = state === "stopped" || state === "starting" || state === "ready";
      if (!applicable || !modelsRef.current.some((m) => m.id === id)) {
        // A removed model leaves the list, a state this view cannot show is not
        // applied, and a model the list has never shown has no row to update:
        // fetch the list rather than guess.
        void refresh();
        return;
      }
      setModels((prev) => prev.map((m) => (m.id === id ? { ...m, state, error } : m)));
    });
    const offReconnect = eventBus.onReconnect(() => {
      void refresh();
    });
    return () => {
      offState();
      offReconnect();
      refreshSeq.current++;
    };
  }, [refresh]);

  return { models, status, error, refresh };
}
