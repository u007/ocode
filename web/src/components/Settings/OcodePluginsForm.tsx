import { useCallback, useEffect, useState } from "react";
import { api } from "../../api/client";
import { INTENT_PACKAGE_NAME, isClaudeCodePlugin, type PluginInfo } from "../../api/types";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import IntentSkillsDialog from "../Layout/IntentSkillsDialog";
import { matchesKeywords, parseKeywords } from "../../lib/keywordFilter";
import { Loader2, Trash2, Download } from "lucide-react";

export default function OcodePluginsForm() {
  const [astEnabled, setAstEnabled] = useState(false);
  const [plugins, setPlugins] = useState<PluginInfo[]>([]);
  const [query, setQuery] = useState("");
  const [source, setSource] = useState("");
  const [installing, setInstalling] = useState(false);
  const [intentOpen, setIntentOpen] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [localModels, setLocalModels] = useState<Record<string, { enabled: boolean; max_parallel: number }>>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [pluginsEnabled, list, models] = await Promise.all([
        api.getPluginsEnabledConfig(),
        api.listPlugins(),
        api.getLocalModelsConfig(),
      ]);
      setAstEnabled(!!pluginsEnabled?.ast);
      setPlugins(Array.isArray(list) ? list.slice().sort((a, b) => a.name.localeCompare(b.name)) : []);
      setLocalModels(models && typeof models === "object" ? models : {});
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const saveAst = async (next: boolean) => {
    setSaving(true);
    setError(null);
    try {
      await api.setPluginsEnabledConfig(next);
      setAstEnabled(next);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const toggleExternal = async (p: PluginInfo) => {
    setBusy(p.name);
    setError(null);
    try {
      await api.setPluginEnabled(p.name, !p.enabled);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(null);
    }
  };

  const removeExternal = async (p: PluginInfo) => {
    setBusy(p.name);
    setError(null);
    try {
      await api.removePlugin(p.name);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(null);
    }
  };

  const install = async () => {
    const src = source.trim();
    if (!src) return;
    // Same routing as the TUI: the TanStack Intent package is a skill picker.
    if (src === INTENT_PACKAGE_NAME) {
      setSource("");
      setIntentOpen(true);
      return;
    }
    setInstalling(true);
    setError(null);
    try {
      await api.installPlugin(src);
      setSource("");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setInstalling(false);
    }
  };

  // Flips one model on the server, which saves only that key. The whole map
  // this form mounted with would erase models added since, so the server's
  // answer (the full saved map) replaces local state instead.
  const toggleLocalModel = async (name: string) => {
    const previousEnabled = localModels[name].enabled;
    setLocalModels((prev) => ({ ...prev, [name]: { ...prev[name], enabled: !previousEnabled } }));
    setSaving(true);
    setError(null);
    try {
      const saved = await api.setLocalModelEnabled(name, !previousEnabled);
      if (!saved || typeof saved !== "object") throw new Error("unexpected response from local-models toggle");
      setLocalModels(saved);
    } catch (err) {
      console.error("Settings: failed to toggle local model", name, err);
      setLocalModels((prev) => ({ ...prev, [name]: { ...prev[name], enabled: previousEnabled } }));
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const keywords = parseKeywords(query);
  const visiblePlugins = plugins.filter((p) => matchesKeywords([p.name, p.description, p.source].join(" "), keywords));

  if (loading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="w-5 h-5 text-muted-foreground animate-spin" />
      </div>
    );
  }

  return (
    <div className="p-6 max-w-lg space-y-6">
      <div>
        <h2 className="text-sm font-semibold text-foreground mb-2">Plugins & Local Models</h2>
        {error && <div className="text-xs text-red-400 mb-2">{error}</div>}
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          <input
            type="checkbox"
            checked={astEnabled}
            disabled={saving}
            onChange={(e) => saveAst(e.target.checked)}
          />
          AST structural search/rewrite tool (ast_grep) enabled
        </label>
      </div>

      <div className="border-t border-border pt-4">
        <div className="text-xs font-semibold text-foreground mb-2">External plugins</div>
        <div className="flex items-center gap-2 mb-3">
          <Input
            value={source}
            onChange={(e) => setSource(e.target.value)}
            placeholder="name, git URL, or owner/repo@ref"
            className="h-8 text-xs"
            onKeyDown={(e) => {
              if (e.key === "Enter") install();
            }}
          />
          <Button size="sm" className="h-8 gap-1.5 text-xs shrink-0" onClick={install} disabled={installing || !source.trim()}>
            {installing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Download className="w-3.5 h-3.5" />}
            Install
          </Button>
        </div>
        {plugins.length > 0 && (
          <Input
            aria-label="Filter plugins"
            placeholder="Filter plugins by keyword"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="h-8 text-xs mb-3"
          />
        )}
        {plugins.length === 0 ? (
          <div className="text-xs text-muted-foreground">No plugins installed.</div>
        ) : visiblePlugins.length === 0 ? (
          <div className="text-xs text-muted-foreground">No plugins match &ldquo;{query.trim()}&rdquo;.</div>
        ) : (
          <div className="space-y-1">
            {visiblePlugins.map((p) => (
              <div key={p.name} className="flex items-center justify-between gap-2 py-2 px-3 rounded-md hover:bg-muted">
                <div className="min-w-0 text-sm text-foreground truncate">
                  {p.name}
                  {isClaudeCodePlugin(p) && (
                  <span className="ml-1.5 rounded border border-border px-1 text-[10px] text-muted-foreground" title="Installed by Claude Code. Toggling here only affects ocode; uninstall it in Claude Code.">
                    Claude Code
                  </span>
                )}
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <Button
                    variant={p.enabled ? "default" : "outline"}
                    size="sm"
                    className="h-7 text-xs min-w-[56px]"
                    onClick={() => toggleExternal(p)}
                    disabled={busy === p.name}
                  >
                    {busy === p.name ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : p.enabled ? "On" : "Off"}
                  </Button>
                  {!isClaudeCodePlugin(p) && (
                    <Button
                      variant="ghost"
                      size="sm"
                      className="h-7 w-7 p-0 text-muted-foreground hover:text-red-400"
                      onClick={() => removeExternal(p)}
                      disabled={busy === p.name}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </Button>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="border-t border-border pt-4">
        <div className="text-xs font-semibold text-foreground mb-2">Local models</div>
        {Object.keys(localModels).length === 0 ? (
          <div className="text-xs text-muted-foreground">No local models registered.</div>
        ) : (
          <div className="space-y-1">
            {Object.entries(localModels).map(([name, m]) => (
              <div key={name} className="flex items-center justify-between gap-2 py-2 px-3 rounded-md hover:bg-muted">
                <div className="min-w-0 text-sm text-foreground truncate font-mono">{name}</div>
                <Button
                  variant={m.enabled ? "default" : "outline"}
                  size="sm"
                  className="h-7 text-xs min-w-[56px]"
                  onClick={() => toggleLocalModel(name)}
                >
                  {m.enabled ? "On" : "Off"}
                </Button>
              </div>
            ))}
          </div>
        )}
      </div>
      <IntentSkillsDialog open={intentOpen} onOpenChange={setIntentOpen} />
    </div>
  );
}
