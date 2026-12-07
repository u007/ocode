import { useCallback, useEffect, useId, useRef, useState } from "react";
import { Copy } from "lucide-react";
import { api } from "@/api/client";
import type { LocalServerInfo } from "@/api/types";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { copyTextToClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import type { LocalModelsStore } from "./useLocalModels";
import { displayModelName, errorMessage } from "./format";

export const PORT_RANGE = { min: 1024, max: 65535 } as const;
export const MAX_LOADED_RANGE = { min: 1, max: 16 } as const;

/** Whole-number text within [min, max], or null. Rejects "", "80.5", "1e3" and "-1". */
export function parseIntInRange(text: string, min: number, max: number): number | null {
  const trimmed = text.trim();
  if (!/^\d+$/.test(trimmed)) return null;
  const n = Number(trimmed);
  return n >= min && n <= max ? n : null;
}

const PORT_MESSAGE = `Port must be a whole number from ${PORT_RANGE.min} to ${PORT_RANGE.max}.`;
const MAX_LOADED_MESSAGE = `Models loaded at once must be a whole number from ${MAX_LOADED_RANGE.min} to ${MAX_LOADED_RANGE.max}.`;

interface ServerDraft {
  enabled: boolean;
  port: string;
  maxLoaded: string;
}

/** The form's starting values from a server answer. Pure, so it is safe in callbacks. */
function draftFrom(info: LocalServerInfo): ServerDraft {
  return { enabled: info.enabled, port: String(info.port), maxLoaded: String(info.max_loaded) };
}

/** The status line text for the server's own state (never the draft). */
export function serverStatusText(info: LocalServerInfo): string {
  switch (info.status) {
    case "listening":
      return `Listening at ${info.base_url}`;
    case "port_in_use":
      return `Port ${info.port} is in use by another program.`;
    case "error":
      return info.error !== "" ? `Error: ${info.error}` : "Error: the server could not start.";
    case "stopped":
      return "Stopped";
  }
}

const STATUS_DOT: Record<LocalServerInfo["status"], string> = {
  stopped: "bg-muted-foreground/50",
  listening: "bg-emerald-500",
  port_in_use: "bg-amber-500",
  error: "bg-destructive",
};

/** A copyable value with its own Copied / Copy failed status. */
function CopyButton({ text, label }: { text: string; label: string }) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  const copy = async () => {
    const ok = await copyTextToClipboard(text);
    if (!ok) console.error(`Models: failed to copy ${label} to the clipboard`);
    setState(ok ? "copied" : "failed");
  };
  return (
    <span className="inline-flex items-center gap-2">
      <Button size="sm" variant="outline" aria-label={`Copy ${label}`} onClick={() => void copy()}>
        <Copy className="h-3.5 w-3.5" aria-hidden="true" />
        Copy
      </Button>
      <span role="status" className="text-xs text-muted-foreground">
        {state === "copied" ? "Copied" : state === "failed" ? "Copy failed" : ""}
      </span>
    </span>
  );
}

export interface ServerTabProps {
  /** The Models list, owned by ModelsView. Used only for the example model id. */
  models: LocalModelsStore;
}

/**
 * The Server tab: turns on the local OpenAI/Anthropic-compatible API server,
 * sets its port and concurrency, manages its key, and shows how to connect.
 */
export function ServerTab({ models }: ServerTabProps) {
  const ids = useId();
  const statusId = `${ids}-status`;
  const portErrorId = `${ids}-port-error`;
  const maxErrorId = `${ids}-max-error`;

  const [info, setInfo] = useState<LocalServerInfo | null>(null);
  const [status, setStatus] = useState<"loading" | "ready" | "error">("loading");
  const [loadError, setLoadError] = useState("");
  const [draft, setDraft] = useState<ServerDraft>({ enabled: false, port: "", maxLoaded: "" });
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState("");

  // The one-time key. It lives only in this state: a remount (reload or a
  // return to the tab) drops it, and so do Replace and Remove.
  const [newKey, setNewKey] = useState<string | null>(null);
  const [keyBusy, setKeyBusy] = useState(false);
  const [keyError, setKeyError] = useState("");
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [removeError, setRemoveError] = useState("");

  const loadSeq = useRef(0);
  const load = useCallback(async () => {
    const seq = ++loadSeq.current;
    try {
      const next = await api.getLocalServer();
      if (seq !== loadSeq.current) return;
      setInfo(next);
      setDraft(draftFrom(next));
      setStatus("ready");
      setLoadError("");
    } catch (err) {
      if (seq !== loadSeq.current) return;
      console.error("Models: failed to load the local server settings (GET /api/local/server)", err);
      setStatus("error");
      setLoadError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
    return () => {
      loadSeq.current++;
    };
  }, [load]);

  // A reconcile after a key change. It updates the server facts but not the
  // form drafts, so unsaved edits survive it.
  const reconcileInfo = async () => {
    try {
      setInfo(await api.getLocalServer());
    } catch (err) {
      console.error("Models: failed to reload the local server settings (GET /api/local/server)", err);
      setKeyError(`Could not reload the server settings: ${errorMessage(err)}`);
    }
  };

  // ── Settings form ──
  const port = parseIntInRange(draft.port, PORT_RANGE.min, PORT_RANGE.max);
  const maxLoaded = parseIntInRange(draft.maxLoaded, MAX_LOADED_RANGE.min, MAX_LOADED_RANGE.max);
  const portError = port === null ? PORT_MESSAGE : "";
  const maxLoadedError = maxLoaded === null ? MAX_LOADED_MESSAGE : "";
  const dirty =
    info !== null &&
    port !== null &&
    maxLoaded !== null &&
    (draft.enabled !== info.enabled || port !== info.port || maxLoaded !== info.max_loaded);
  const canSave = dirty && !saving;

  const save = async () => {
    if (port === null || maxLoaded === null) return;
    setSaving(true);
    setSaveError("");
    try {
      const next = await api.updateLocalServer({ enabled: draft.enabled, port, max_loaded: maxLoaded });
      setInfo(next);
      setDraft(draftFrom(next));
    } catch (err) {
      console.error("Models: failed to save the local server settings (PUT /api/local/server)", err);
      setSaveError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  };

  // ── API key ──
  const createKey = async () => {
    setKeyBusy(true);
    setKeyError("");
    try {
      const res = await api.createLocalServerKey();
      setNewKey(res.api_key);
      setInfo((prev) => (prev ? { ...prev, api_key_set: true } : prev));
      await reconcileInfo();
    } catch (err) {
      console.error("Models: failed to create the local server key (POST /api/local/server/key)", err);
      setKeyError(`Could not create a key: ${errorMessage(err)}`);
    } finally {
      setKeyBusy(false);
    }
  };

  const removeKey = async () => {
    setRemoving(true);
    setRemoveError("");
    try {
      await api.removeLocalServerKey();
      setNewKey(null);
      setConfirmRemove(false);
      setInfo((prev) => (prev ? { ...prev, api_key_set: false } : prev));
      await reconcileInfo();
    } catch (err) {
      console.error("Models: failed to remove the local server key (DELETE /api/local/server/key)", err);
      setRemoveError(`Could not remove the key: ${errorMessage(err)}`);
    } finally {
      setRemoving(false);
    }
  };

  // ── Connect examples ──
  const listening = info?.status === "listening";
  const base = info ? info.base_url.replace(/\/+$/, "") : "";
  const keySet = info?.api_key_set === true;
  // The local API server serves only registered models; the list is sorted by id.
  const servedModel =
    models.status === "ready" ? models.models.find((m) => m.registered === true) : undefined;
  const modelId = servedModel ? displayModelName(servedModel.id) : "<model>";
  // Each keyLine carries its own leading " \" so the base line ends with the continuation
  // backslash exactly once, with or without a key.
  const keyLine = keySet ? ` \\\n  -H "Authorization: Bearer <your key>"` : "";
  const chatCurl = `curl ${base}/v1/chat/completions${keyLine} \\\n  -H "Content-Type: application/json" \\\n  -d '{"model": "${modelId}", "messages": [{"role": "user", "content": "Hello"}]}'`;
  const anthropicKeyLine = keySet ? ` \\\n  -H "x-api-key: <your key>"` : "";
  const messagesCurl = `curl ${base}/v1/messages${anthropicKeyLine} \\\n  -H "anthropic-version: 2023-06-01" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model": "${modelId}", "max_tokens": 256, "messages": [{"role": "user", "content": "Hello"}]}'`;

  if (status === "loading") {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Loading server settings...
      </p>
    );
  }

  if (status === "error" || info === null) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
        <span>Could not load the server settings: {loadError}</span>
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setStatus("loading");
            void load();
          }}
        >
          Retry
        </Button>
      </div>
    );
  }

  return (
    <div className="max-w-2xl space-y-6">
      <p className="text-sm text-muted-foreground">
        Turn on the local API server to let other programs on this computer use your local models through
        OpenAI- and Anthropic-compatible endpoints. The server only accepts connections from this computer,
        and web pages cannot call it.
      </p>

      {/* Enable and status */}
      <section aria-label="Server status" className="space-y-2">
        <div className="flex items-center justify-between gap-4">
          <span id={`${ids}-enabled-label`} className="text-sm font-medium">
            Serve local models to other programs
          </span>
          <Switch
            aria-labelledby={`${ids}-enabled-label`}
            aria-describedby={statusId}
            checked={draft.enabled}
            disabled={saving}
            onCheckedChange={(enabled) => setDraft((d) => ({ ...d, enabled }))}
          />
        </div>
        <p id={statusId} role="status" className="flex items-center gap-2 text-sm">
          <span aria-hidden="true" className={cn("h-2 w-2 shrink-0 rounded-full", STATUS_DOT[info.status])} />
          <span className="break-all">{serverStatusText(info)}</span>
        </p>
      </section>

      {/* Settings */}
      <section aria-label="Server settings" className="space-y-3">
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1">
            <label htmlFor={`${ids}-port`} className="text-sm font-medium">
              Port
            </label>
            <Input
              id={`${ids}-port`}
              type="number"
              inputMode="numeric"
              min={PORT_RANGE.min}
              max={PORT_RANGE.max}
              step={1}
              value={draft.port}
              disabled={saving}
              aria-invalid={portError !== ""}
              aria-describedby={portError !== "" ? portErrorId : undefined}
              onChange={(e) => setDraft((d) => ({ ...d, port: e.target.value }))}
            />
            {portError !== "" && (
              <p id={portErrorId} className="text-xs text-destructive">
                {portError}
              </p>
            )}
          </div>
          <div className="space-y-1">
            <label htmlFor={`${ids}-max`} className="text-sm font-medium">
              Models loaded at once
            </label>
            <Input
              id={`${ids}-max`}
              type="number"
              inputMode="numeric"
              min={MAX_LOADED_RANGE.min}
              max={MAX_LOADED_RANGE.max}
              step={1}
              value={draft.maxLoaded}
              disabled={saving}
              aria-invalid={maxLoadedError !== ""}
              aria-describedby={maxLoadedError !== "" ? maxErrorId : undefined}
              onChange={(e) => setDraft((d) => ({ ...d, maxLoaded: e.target.value }))}
            />
            {maxLoadedError !== "" && (
              <p id={maxErrorId} className="text-xs text-destructive">
                {maxLoadedError}
              </p>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <Button size="sm" disabled={!canSave} onClick={() => void save()}>
            {saving ? "Saving..." : "Save"}
          </Button>
          {saveError !== "" && (
            <p role="alert" className="text-sm text-destructive">
              Could not save: {saveError}
            </p>
          )}
        </div>
      </section>

      {/* API key */}
      <section aria-labelledby={`${ids}-key-heading`} className="space-y-3">
        <h3 id={`${ids}-key-heading`} className="text-sm font-semibold">
          API key
        </h3>
        {!keySet && (
          <p className="text-sm text-muted-foreground">
            No key is set, so any program on this computer can use the server. Create a key to require one.
          </p>
        )}
        {keySet && <p className="text-sm">A key is set.</p>}

        {newKey !== null && (
          <div className="space-y-2 rounded-md border p-3">
            <p className="text-sm">
              Copy this key now. It will not be shown again. If you lose it, replace it with a new key.
            </p>
            <div className="flex flex-wrap items-center gap-2">
              <Input
                readOnly
                aria-label="New API key"
                value={newKey}
                onFocus={(e) => e.currentTarget.select()}
                className="font-mono text-xs"
              />
              <CopyButton text={newKey} label="API key" />
            </div>
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          {!keySet && (
            <Button size="sm" disabled={keyBusy} onClick={() => void createKey()}>
              {keyBusy ? "Creating..." : "Create key"}
            </Button>
          )}
          {keySet && (
            <>
              <Button size="sm" variant="outline" disabled={keyBusy} onClick={() => void createKey()}>
                {keyBusy ? "Replacing..." : "Replace key"}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                disabled={keyBusy}
                onClick={() => {
                  setRemoveError("");
                  setConfirmRemove(true);
                }}
              >
                Remove key
              </Button>
            </>
          )}
        </div>
        {keyError !== "" && (
          <p role="alert" className="text-sm text-destructive">
            {keyError}
          </p>
        )}
      </section>

      {/* Connect */}
      {listening && (
        <section aria-labelledby={`${ids}-connect-heading`} className="space-y-4">
          <h3 id={`${ids}-connect-heading`} className="text-sm font-semibold">
            Connect
          </h3>
          {models.status === "loading" && (
            <p role="status" className="text-sm text-muted-foreground">
              Loading model names...
            </p>
          )}
          {models.status === "error" && (
            <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
              <span>Could not load the model names, so the examples use &lt;model&gt;: {models.error}</span>
              <Button size="sm" variant="outline" onClick={() => void models.refresh()}>
                Retry
              </Button>
            </div>
          )}

          <div className="space-y-1">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-sm font-medium">OpenAI base URL</span>
              <CopyButton text={`${base}/v1`} label="OpenAI base URL" />
            </div>
            <code className="block break-all rounded bg-muted px-2 py-1 font-mono text-xs">{`${base}/v1`}</code>
          </div>

          <div className="space-y-1">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-sm font-medium">Anthropic base URL</span>
              <CopyButton text={base} label="Anthropic base URL" />
            </div>
            <code className="block break-all rounded bg-muted px-2 py-1 font-mono text-xs">{base}</code>
          </div>

          <div className="space-y-1">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-sm font-medium">Chat completions example</span>
              <CopyButton text={chatCurl} label="chat completions example" />
            </div>
            <pre className="overflow-x-auto whitespace-pre rounded bg-muted px-2 py-1 font-mono text-xs">{chatCurl}</pre>
          </div>

          <div className="space-y-1">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-sm font-medium">Anthropic messages example</span>
              <CopyButton text={messagesCurl} label="Anthropic messages example" />
            </div>
            <pre className="overflow-x-auto whitespace-pre rounded bg-muted px-2 py-1 font-mono text-xs">{messagesCurl}</pre>
          </div>
          {keySet && (
            <p className="text-xs text-muted-foreground">
              Replace &lt;your key&gt; with the key you copied when it was created.
            </p>
          )}
        </section>
      )}

      <Dialog
        open={confirmRemove}
        onOpenChange={(open) => {
          if (!open && !removing) setConfirmRemove(false);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Remove the API key?</DialogTitle>
            <DialogDescription>
              Programs that use this key will be refused until you create a new one. Without a key, any
              program on this computer can use the server.
            </DialogDescription>
          </DialogHeader>
          {removeError !== "" && (
            <p role="alert" className="text-sm text-destructive">
              {removeError}
            </p>
          )}
          <DialogFooter>
            <Button variant="outline" disabled={removing} onClick={() => setConfirmRemove(false)}>
              Cancel
            </Button>
            <Button variant="destructive" disabled={removing} onClick={() => void removeKey()}>
              {removing ? "Removing..." : "Remove key"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
