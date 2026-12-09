import { useState } from "react";
import { FolderOpen, Trash2 } from "lucide-react";
import { api } from "@/api/client";
import type { LocalModel, LocalModelState } from "@/api/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { cn } from "@/lib/utils";
import type { LocalModelsStore } from "./useLocalModels";
import { displayModelName, errorMessage, formatSize, MODEL_STATE_LABEL } from "./format";

const STATE_DOT: Record<LocalModelState, string> = {
  stopped: "bg-muted-foreground/50",
  starting: "bg-amber-500 animate-pulse",
  ready: "bg-emerald-500",
};

const ENGINE_LABEL: Record<LocalModel["engine"], string> = {
  llamacpp: "llama.cpp",
  mlx: "MLX",
};

const SOURCE_LABEL: Record<LocalModel["source"], string> = {
  builtin: "Built-in",
  installed: "Installed",
};

type LibraryAction = "start" | "stop" | "remove";

/**
 * Remove is hidden while a model is starting, and for an unregistered built-in:
 * that row has nothing to unregister, so there is nothing to remove.
 */
function canRemove(m: LocalModel): boolean {
  if (m.state === "starting") return false;
  if (m.source === "builtin" && !m.registered) return false;
  return true;
}

export interface LibraryTabProps {
  store: LocalModelsStore;
  onGoToDiscover: () => void;
}

/** Installed and built-in models, with Start / Stop / Remove per row. */
export function LibraryTab({ store, onGoToDiscover }: LibraryTabProps) {
  const { models, status, error, refresh } = store;
  const [busy, setBusy] = useState<{ id: string; action: LibraryAction } | null>(null);
  const [actionError, setActionError] = useState("");
  const [pendingRemove, setPendingRemove] = useState<LocalModel | null>(null);
  const [removeError, setRemoveError] = useState("");
  const [revealError, setRevealError] = useState("");

  const reveal = async (model: LocalModel) => {
    setRevealError("");
    try {
      await api.revealLocalModel(model.id);
    } catch (err) {
      console.error(`Models: failed to show local model ${model.id} in the file manager`, err);
      setRevealError(`Could not open ${displayModelName(model.id)}: ${errorMessage(err)}`);
    }
  };

  const startOrStop = async (model: LocalModel, action: "start" | "stop") => {
    setBusy({ id: model.id, action });
    setActionError("");
    try {
      // The server answers 202 and the state arrives as a local_model_state
      // event; the refetch reconciles this list with whatever it has by now.
      if (action === "start") await api.startLocalModel(model.id);
      else await api.stopLocalModel(model.id);
      await refresh();
    } catch (err) {
      console.error(`Models: failed to ${action} local model ${model.id}`, err);
      setActionError(`Could not ${action} ${displayModelName(model.id)}: ${errorMessage(err)}`);
    } finally {
      setBusy(null);
    }
  };

  const confirmRemove = async () => {
    const model = pendingRemove;
    if (!model) return;
    setBusy({ id: model.id, action: "remove" });
    setRemoveError("");
    try {
      await api.removeLocalModel(model.id);
      setPendingRemove(null);
      await refresh();
    } catch (err) {
      console.error(`Models: failed to remove local model ${model.id}`, err);
      setRemoveError(`Could not remove ${displayModelName(model.id)}: ${errorMessage(err)}`);
    } finally {
      setBusy(null);
    }
  };

  const removing = busy?.action === "remove";

  if (status === "loading") {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Loading models...
      </p>
    );
  }

  return (
    <div className="space-y-3">
      {error && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
          <span>Could not load the model list: {error}</span>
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
      {revealError && (
        <p role="alert" className="text-sm text-destructive">
          {revealError}
        </p>
      )}

      {status === "ready" && models.length === 0 && (
        <div className="rounded-md border border-dashed p-6 text-center text-sm text-muted-foreground">
          <p>No local models yet.</p>
          <p className="mt-1">Find one to download in Discover.</p>
          <Button className="mt-3" size="sm" variant="outline" onClick={onGoToDiscover}>
            Go to Discover
          </Button>
        </div>
      )}

      {models.length > 0 && (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <caption className="sr-only">Local models</caption>
            <thead>
              <tr className="border-b text-left text-muted-foreground">
                <th scope="col" className="py-2 pr-3 font-medium">Model</th>
                <th scope="col" className="py-2 pr-3 font-medium">Source</th>
                <th scope="col" className="py-2 pr-3 font-medium">Engine</th>
                <th scope="col" className="py-2 pr-3 font-medium">Size</th>
                <th scope="col" className="py-2 pr-3 font-medium">State</th>
                <th scope="col" className="py-2 pr-3 font-medium">Port</th>
                <th scope="col" className="py-2 pr-3 font-medium">
                  <span className="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {models.map((m) => {
                const name = displayModelName(m.id);
                const rowBusy = busy?.id === m.id;
                return (
                  <tr key={m.id} className="border-b align-middle">
                    <td className="py-2 pr-3 font-mono text-xs break-all">{name}</td>
                    <td className="py-2 pr-3">
                      <Badge variant="secondary">{SOURCE_LABEL[m.source]}</Badge>
                    </td>
                    <td className="py-2 pr-3">{ENGINE_LABEL[m.engine]}</td>
                    <td className="py-2 pr-3 tabular-nums">
                      {m.size === 0 ? (
                        <span role="img" aria-label="Size unknown">
                          —
                        </span>
                      ) : (
                        formatSize(m.size)
                      )}
                    </td>
                    <td className="py-2 pr-3">
                      <span className="inline-flex items-center gap-2">
                        <span aria-hidden="true" className={cn("h-2 w-2 rounded-full", STATE_DOT[m.state])} />
                        <span>{MODEL_STATE_LABEL[m.state]}</span>
                      </span>
                      {m.error && <p className="mt-1 text-xs text-destructive">{m.error}</p>}
                    </td>
                    <td className="py-2 pr-3 tabular-nums">{m.state === "ready" ? m.port : "—"}</td>
                    <td className="py-2 pr-3">
                      <div className="flex justify-end gap-2">
                        {m.state === "stopped" && (
                          <Button
                            size="sm"
                            variant="outline"
                            aria-label={`Start ${name}`}
                            disabled={rowBusy}
                            onClick={() => void startOrStop(m, "start")}
                          >
                            Start
                          </Button>
                        )}
                        {(m.state === "ready" || m.state === "starting") && (
                          <Button
                            size="sm"
                            variant="outline"
                            aria-label={`Stop ${name}`}
                            disabled={rowBusy}
                            onClick={() => void startOrStop(m, "stop")}
                          >
                            Stop
                          </Button>
                        )}
                        {m.source !== "builtin" && (
                          <Button
                            size="sm"
                            variant="ghost"
                            aria-label={`Show ${name} in file manager`}
                            onClick={() => void reveal(m)}
                          >
                            <FolderOpen className="h-3.5 w-3.5" aria-hidden="true" />
                            Show in folder
                          </Button>
                        )}
                        {canRemove(m) && (
                          <Button
                            size="sm"
                            variant="ghost"
                            aria-label={`Remove ${name}`}
                            disabled={rowBusy}
                            onClick={() => {
                              setRemoveError("");
                              setPendingRemove(m);
                            }}
                          >
                            <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                            Remove
                          </Button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <Dialog
        open={pendingRemove !== null}
        onOpenChange={(open) => {
          if (!open && !removing) setPendingRemove(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Remove {pendingRemove ? displayModelName(pendingRemove.id) : ""}?</DialogTitle>
            <DialogDescription>
              {pendingRemove?.source === "builtin"
                ? "This stops the model and unregisters it from your local models. It is built in, so no files are deleted, and Start registers it again."
                : "This stops the model, removes it from your local models, and deletes its installed files from disk. This cannot be undone."}
            </DialogDescription>
          </DialogHeader>
          {removeError && (
            <p role="alert" className="text-sm text-destructive">
              {removeError}
            </p>
          )}
          <DialogFooter>
            <Button variant="outline" disabled={removing} onClick={() => setPendingRemove(null)}>
              Cancel
            </Button>
            <Button variant="destructive" disabled={removing} onClick={() => void confirmRemove()}>
              {removing ? "Removing..." : "Remove model"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
