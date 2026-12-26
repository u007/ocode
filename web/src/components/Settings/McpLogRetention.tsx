import { useEffect, useState } from "react";
import { api } from "../../api/client";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Loader2 } from "lucide-react";

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/** Retention for the MCP traffic log, in whole days (server minimum 1). */
export default function McpLogRetention() {
  const [saved, setSaved] = useState<number | null>(null);
  const [draft, setDraft] = useState("");
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let cancelled = false;
    const run = async () => {
      try {
        const res = await api.getMCPLogRetention();
        if (cancelled) return;
        setSaved(res.days);
        setDraft(String(res.days));
      } catch (err) {
        if (cancelled) return;
        console.error("load MCP log retention failed", err);
        setLoadError(`Could not read the retention setting: ${errorMessage(err)}`);
      }
    };
    void run();
    return () => {
      cancelled = true;
    };
  }, []);

  const days = Number(draft);
  const valid = draft.trim() !== "" && Number.isInteger(days) && days >= 1;
  const canSave = valid && saved !== null && days !== saved && !saving;

  const save = async () => {
    setSaving(true);
    setSaveError(null);
    try {
      const res = await api.setMCPLogRetention(days);
      setSaved(res.days);
      setDraft(String(res.days));
    } catch (err) {
      console.error("save MCP log retention failed", err);
      setSaveError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-2 border-t border-border pt-3">
      <div className="flex items-center gap-2">
        <label htmlFor="mcp-log-retention" className="text-xs text-foreground">
          Keep logs for (days)
        </label>
        <Input
          id="mcp-log-retention"
          type="number"
          min={1}
          step={1}
          aria-label="Keep MCP logs for (days)"
          value={draft}
          disabled={saved === null}
          onChange={(e) => {
            setDraft(e.target.value);
            setSaveError(null);
          }}
          className="h-8 w-24 text-xs"
        />
        <Button size="sm" className="h-8 text-xs" disabled={!canSave} onClick={save}>
          {saving && <Loader2 className="w-3.5 h-3.5 animate-spin mr-1.5" />}
          Save
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        Entries older than this are deleted automatically. Default 5 days.
      </p>
      {loadError && <div className="text-xs text-red-400">{loadError}</div>}
      {saveError && <div className="text-xs text-red-400">{saveError}</div>}
    </div>
  );
}
