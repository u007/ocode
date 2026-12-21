import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type AutoPermissionConfig, type RelaxableConcern } from "../../api/client";
import type { PermissionLevelName } from "../../api/types";
import type { AutoGrant } from "../../api/types";
import {
  dedupeRows,
  diffBashRules,
  isEmptyDelta,
  normalizePrefix,
  rowsFromResponse,
  validateRule,
  type BashRuleRow,
} from "../../lib/bashRulesDiff";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Loader2, X } from "lucide-react";
import ModelDialog from "../Layout/ModelDialog";

// Adds one allowed host the way the add row does: trimmed, empty ignored, and a
// host already in the list (compared trimmed, as it is saved) not repeated.
// Shared by addHost and save so a host typed but never entered is normalised
// exactly like one that was.
function withAllowedHost(list: string[], raw: string): string[] {
  const host = raw.trim();
  if (!host) return list;
  if (list.some((h) => h.trim() === host)) return list;
  return [...list, host];
}

const EMPTY_AUTO: AutoPermissionConfig = {
  enabled: false, allow_destructive: false, prompt: "",
  max_context_bytes: 0, max_context_sources: 0, max_context_lines_per_source: 0, min_confidence: 0,
  relaxed_concerns: [],
};

const DEFAULT_MODE_OPTIONS: { value: string; auto: boolean; label: string }[] = [
  { value: "normal", auto: false, label: "Normal" },
  { value: "normal", auto: true, label: "Normal + auto-approve" },
  { value: "yolo", auto: false, label: "Yolo" },
  { value: "sandbox", auto: false, label: "Sandbox" },
];

const RULE_LEVEL_OPTIONS: { value: PermissionLevelName; label: string }[] = [
  { value: "allow", label: "allow — run without asking" },
  { value: "ask", label: "ask — prompt every time" },
  { value: "deny", label: "deny — always blocked" },
];

const RULE_INPUT_CLASS =
  "h-7 rounded-md bg-muted border border-border px-2 text-xs text-foreground font-mono";

/** Shared select styling for the level column. */
const RULE_SELECT_CLASS =
  "h-7 rounded-md bg-muted border border-border px-1 text-xs text-foreground";

function isTmpPath(p: string): boolean {
  const n = p.replace(/\/+$/, "");
  return n === "/tmp" || n === "/var/tmp" || n.startsWith("/tmp/") || n.startsWith("/var/tmp/");
}

export default function PermissionsForm() {
  // This form is process-wide settings. The live permission mode is now PER
  // CHAT SESSION (toggled from the sidebar pill, /yolo, /sandbox), so it is
  // deliberately not edited here: a session-less live-mode write would be the
  // process-global footgun this design removes. Settings owns the persisted
  // default a brand-new session starts in.
  const [sandboxSupported, setSandboxSupported] = useState(true);
  // The persisted default a new TUI/web/RC session starts in. Loaded from and
  // saved to GET|PUT /api/config/ocode/permissions-mode.
  const [defaultMode, setDefaultMode] = useState<string>("normal");
  const [loadedDefaultMode, setLoadedDefaultMode] = useState<string>("normal");
  const [auto, setAuto] = useState<AutoPermissionConfig>(EMPTY_AUTO);
  // The checkbox catalog is served by Go (next to the Jev rubric) so the list,
  // the rubric and the chat judge prompt share one vocabulary.
  const [concerns, setConcerns] = useState<RelaxableConcern[]>([]);
  // Hosts the agent may reach without asking (permissions.allowed_hosts). Staged
  // like the rules: loadedHosts is the last-known server list, and Save writes
  // the whole list only when it differs.
  const [hosts, setHosts] = useState<string[]>([]);
  const [loadedHosts, setLoadedHosts] = useState<string[]>([]);
  const [newHost, setNewHost] = useState("");
  // Browser content-guardrail settings (permissions.content_guard). Staged the
  // same way as allowed hosts: saved only when a URL or the toggle differs.
  const [guardUrls, setGuardUrls] = useState<string[]>([]);
  const [loadedGuardUrls, setLoadedGuardUrls] = useState<string[]>([]);
  const [newGuardUrl, setNewGuardUrl] = useState("");
  const [guardEnabled, setGuardEnabled] = useState(true);
  const [loadedGuardEnabled, setLoadedGuardEnabled] = useState(true);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [permDialogOpen, setPermDialogOpen] = useState(false);

  // ── Bash prefix rules (the /ban list) ──────────────────────────────────
  // Staged, not applied on edit: the Save button at the bottom of this form
  // writes the whole delta in one request, so a half-typed prefix never becomes
  // a live permission rule. `loadedBashRules` is the last-known server state
  // and the baseline the diff is computed against — without it, a rule another
  // surface added (TUI /ban) would look deleted and be removed on save.
  const [bashRules, setBashRules] = useState<BashRuleRow[]>([]);
  const [loadedBashRules, setLoadedBashRules] = useState<BashRuleRow[]>([]);
  const [newPrefix, setNewPrefix] = useState("");
  const [newLevel, setNewLevel] = useState<PermissionLevelName>("deny");
  const [rulesError, setRulesError] = useState<string | null>(null);

  // ── Whitelisted scripts (durable interpreter grants) ──
  const [grants, setGrants] = useState<AutoGrant[]>([]);
  const [grantsLoading, setGrantsLoading] = useState(false);
  const [grantsError, setGrantsError] = useState<string | null>(null);
  const [revokingIndex, setRevokingIndex] = useState<number | null>(null);

  const loadGrants = useCallback(async () => {
    setGrantsLoading(true);
    setGrantsError(null);
    try {
      const res = await api.listAutoGrants();
      setGrants(res?.grants ?? []);
    } catch (err) {
      setGrantsError(err instanceof Error ? err.message : String(err));
    } finally {
      setGrantsLoading(false);
    }
  }, []);

  const revokeGrant = useCallback(async (index: number) => {
    setRevokingIndex(index);
    setGrantsError(null);
    try {
      await api.revokeAutoGrant(index);
      await loadGrants();
    } catch (err) {
      setGrantsError(err instanceof Error ? err.message : String(err));
    } finally {
      setRevokingIndex(null);
    }
  }, [loadGrants]);

  useEffect(() => {
    loadGrants();
  }, [loadGrants]);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [perms, autoCfg, defaultModeCfg, concernsCfg, hostsCfg, guardCfg] = await Promise.all([
        api.getPermissions(),
        api.getAutoPermissionConfig(),
        api.getPermissionModeConfig(),
        api.getPermissionConcerns(),
        api.getAllowedHosts(),
        api.getPermissionContentGuard(),
      ]);
      setSandboxSupported(perms.sandbox_supported ?? true);
      setDefaultMode(defaultModeCfg.mode || "normal");
      setLoadedDefaultMode(defaultModeCfg.mode || "normal");
      setAuto({ ...EMPTY_AUTO, ...autoCfg });
      setConcerns(concernsCfg?.concerns ?? []);
      setHosts(hostsCfg?.hosts ?? []);
      setLoadedHosts(hostsCfg?.hosts ?? []);
      setGuardUrls(guardCfg?.allowed_urls ?? []);
      setLoadedGuardUrls(guardCfg?.allowed_urls ?? []);
      const guardOn = guardCfg?.browser_enabled ?? true;
      setGuardEnabled(guardOn);
      setLoadedGuardEnabled(guardOn);
      const rows = rowsFromResponse(perms.bash_rules);
      setBashRules(rows);
      setLoadedBashRules(rows);
      setRulesError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const save = async () => {
    setSaving(true);
    setError(null);
    try {
      if (defaultMode !== loadedDefaultMode) {
        await api.setPermissionModeConfig(defaultMode);
        window.dispatchEvent(new CustomEvent("ocode:permission-mode-config-changed"));
      }
      // Model is persisted separately via SavePermissionModel; preserve separation
      // so setAutoPermissionConfig doesn't clobber the model (it preserves it).
      const { model, ...rest } = auto;
      await api.setAutoPermissionConfig(rest as AutoPermissionConfig);
      if (model !== undefined) {
        await api.setPermissionModel(model ?? "");
      }
      // The host list is written whole, and only when it differs from what the
      // server last returned, so a plain Save never sends an unchanged list.
      // A host still typed in the add row (no Enter pressed) is part of this save.
      const stagedHosts = withAllowedHost(hosts, newHost);
      const cleanHosts = stagedHosts.map((h) => h.trim()).filter((h) => h !== "");
      if (cleanHosts.join("\n") !== loadedHosts.join("\n")) {
        const res = await api.setAllowedHosts(cleanHosts);
        const saved = res?.hosts ?? cleanHosts;
        setHosts(saved);
        setLoadedHosts(saved);
      }
      const stagedGuardUrls = withAllowedHost(guardUrls, newGuardUrl);
      const cleanGuardUrls = stagedGuardUrls.map((h) => h.trim()).filter((h) => h !== "");
      if (
        cleanGuardUrls.join("\n") !== loadedGuardUrls.join("\n") ||
        guardEnabled !== loadedGuardEnabled
      ) {
        const res = await api.setPermissionContentGuard({
          allowed_urls: cleanGuardUrls,
          browser_enabled: guardEnabled,
        });
        const savedUrls = res?.allowed_urls ?? cleanGuardUrls;
        const savedEnabled = res?.browser_enabled ?? guardEnabled;
        setGuardUrls(savedUrls);
        setLoadedGuardUrls(savedUrls);
        setGuardEnabled(savedEnabled);
        setLoadedGuardEnabled(savedEnabled);
      }
      setNewGuardUrl("");
      // Reached only once the host write (if any) succeeded, so a failed save
      // keeps the typed host in the input for a retry.
      setNewHost("");
      // Rule changes go last and only when there is something to change, so a
      // plain Save never fires an empty write (and never fails on a batch with
      // no entries). The response carries server truth, which becomes both the
      // staged rows and the new diff baseline.
      if (!isEmptyDelta(rulesDelta)) {
        const res = await api.setBashRules(rulesDelta);
        const rows = rowsFromResponse(res?.bash_rules);
        setBashRules(rows);
        setLoadedBashRules(rows);
      }
      setRulesError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  // The diff is recomputed from the staged rows on every render so the
  // "unsaved changes" count and the payload can never disagree.
  const rulesDelta = useMemo(
    () => diffBashRules(loadedBashRules, bashRules),
    [loadedBashRules, bashRules],
  );
  const pendingCount =
    Object.keys(rulesDelta.set ?? {}).length + (rulesDelta.remove ?? []).length;

  // Prefixes held by more than one staged row, normalised the same way
  // diffBashRules normalises on save — so the warning names the key that will
  // actually be written, and a row that differs only by surrounding whitespace
  // is reported as the collision it will become rather than looking distinct.
  const duplicatePrefixes = useMemo(() => {
    const seen = new Set<string>();
    const dupes = new Set<string>();
    for (const row of bashRules) {
      const prefix = normalizePrefix(row.prefix);
      if (!prefix) continue;
      if (seen.has(prefix)) dupes.add(prefix);
      seen.add(prefix);
    }
    return dupes;
  }, [bashRules]);

  // Editing must NOT dedupe. dedupeRows is keyed by prefix, so backspacing
  // "git push" down to "git" — a prefix another row already holds — collapsed the
  // two into one, keeping the EDITED row's level and dropping the original row
  // from the staged list. diffBashRules then saw "git" as staged and no longer
  // loaded, so Save emitted remove:["git"] and deleted an unrelated saved rule
  // the user never touched. Collisions are surfaced as a per-row warning instead
  // (duplicatePrefixes below); resolving one is the user's decision, not a
  // side effect of typing. dedupeRows still guards addRule, where a collision is
  // an explicit act rather than an intermediate keystroke.
  const updateRule = (index: number, patch: Partial<BashRuleRow>) => {
    setBashRules((rows) => rows.map((row, i) => (i === index ? { ...row, ...patch } : row)));
    setRulesError(null);
  };
  const removeRule = (prefix: string) => {
    setBashRules((rows) => rows.filter((row) => row.prefix !== prefix));
    setRulesError(null);
  };
  const addRule = () => {
    const prefix = normalizePrefix(newPrefix);
    const problem = validateRule(prefix, newLevel);
    if (problem) {
      setRulesError(problem);
      return;
    }
    setBashRules((rows) => dedupeRows([...rows, { prefix, level: newLevel }]));
    setNewPrefix("");
    setRulesError(null);
  };

  // Enforcement is stored inverted: a ticked box means "enforce", so it is the
  // ABSENCE of the key from relaxed_concerns. Saving writes the unticked keys in
  // catalog order, which keeps the persisted list stable and diffable.
  const addHost = () => {
    if (!newHost.trim()) return;
    setHosts((rows) => withAllowedHost(rows, newHost));
    setNewHost("");
  };
  const updateHost = (index: number, value: string) => {
    setHosts((rows) => rows.map((row, i) => (i === index ? value : row)));
  };
  const removeHost = (index: number) => {
    setHosts((rows) => rows.filter((_, i) => i !== index));
  };

  const addGuardUrl = () => {
    if (!newGuardUrl.trim()) return;
    setGuardUrls((rows) => withAllowedHost(rows, newGuardUrl));
    setNewGuardUrl("");
  };
  const updateGuardUrl = (index: number, value: string) => {
    setGuardUrls((rows) => rows.map((row, i) => (i === index ? value : row)));
  };
  const removeGuardUrl = (index: number) => {
    setGuardUrls((rows) => rows.filter((_, i) => i !== index));
  };

  const relaxedSet = new Set(auto.relaxed_concerns ?? []);
  const toggleConcern = (key: string, enforced: boolean) => {
    const next = new Set(auto.relaxed_concerns ?? []);
    if (enforced) next.delete(key);
    else next.add(key);
    setAuto({ ...auto, relaxed_concerns: concerns.filter((c) => next.has(c.key)).map((c) => c.key) });
  };

  if (loading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="w-5 h-5 text-muted-foreground animate-spin" />
      </div>
    );
  }

  return (
    <div className="p-6 max-w-lg space-y-4">
      <h2 className="text-sm font-semibold text-foreground">Permissions</h2>
      {error && <div className="text-xs text-red-400">{error}</div>}

      <p className="text-xs text-muted-foreground">
        The live permission mode (normal / yolo / locked / sandbox) is set per
        chat session — use the Permission pill in the chat sidebar or
        <span className="font-mono"> /yolo</span> and
        <span className="font-mono"> /sandbox</span>. It never affects other
        chats or projects.
      </p>

      <div className="border-t border-border pt-4 space-y-2">
        <div className="text-xs font-semibold text-foreground">Default on startup</div>
        <p className="text-xs text-muted-foreground">
          The permission mode a new TUI, web, or remote session starts in.
        </p>
        <div className="space-y-1.5">
          {DEFAULT_MODE_OPTIONS.map((opt) => {
            const disabled = opt.value === "sandbox" && !sandboxSupported;
            const checked = defaultMode === opt.value && Boolean(auto.enabled) === opt.auto;
            return (
              <label
                key={`${opt.value}-${opt.auto}`}
                className={`flex items-center gap-2 text-xs ${disabled ? "text-muted-foreground/50" : "text-muted-foreground"}`}
              >
                <input
                  type="radio"
                  name="default-permission-mode"
                  disabled={disabled}
                  checked={checked}
                  onChange={() => {
                    setDefaultMode(opt.value);
                    setAuto({ ...auto, enabled: opt.auto });
                  }}
                />
                {opt.label}
                {disabled && " (not supported on this OS)"}
              </label>
            );
          })}
        </div>
      </div>

      <div className="border-t border-border pt-4 space-y-2">
        <div className="flex items-center justify-between">
          <div className="text-xs font-semibold text-foreground">Bash command rules</div>
          {pendingCount > 0 && (
            <span className="text-[11px] text-muted-foreground" data-testid="bash-rules-pending">
              {pendingCount} unsaved change{pendingCount === 1 ? "" : "s"}
            </span>
          )}
        </div>
        <p className="text-xs text-muted-foreground">
          A rule matches a bash command by its leading words, so
          <span className="font-mono text-foreground"> git push</span> covers
          <span className="font-mono text-foreground"> git push origin main</span>.
          A <span className="font-mono text-foreground">deny</span> rule is a hard block that
          neither the LLM judge nor yolo mode reconsiders. Same list as
          <span className="font-mono"> /ban</span> and
          <span className="font-mono"> /permissions bash:</span>.
        </p>
        {defaultMode === "yolo" && (
          <p
            className="text-xs text-amber-400"
            data-testid="bash-rules-yolo-warning"
          >
            New sessions default to yolo, where bash is allowed without consulting these
            rules. Switch the default to normal or sandbox for them to apply.
          </p>
        )}
        {rulesError && (
          <p className="text-xs text-red-400" role="alert">
            {rulesError}
          </p>
        )}

        {bashRules.length === 0 ? (
          <p className="text-xs text-muted-foreground/70">
            No bash rules yet — every command falls back to the built-in safe lists.
          </p>
        ) : (
          <div className="space-y-1.5">
            {bashRules.map((row, i) => {
              // Server-invalid first: a rule the batch save would reject outright
              // is a harder stop than a duplicate. Duplicates are reported per
              // row because nothing collapses them any more.
              const invalid = validateRule(normalizePrefix(row.prefix), row.level);
              const problem = invalid ?? (duplicatePrefixes.has(normalizePrefix(row.prefix)) ? "another row has this prefix — the last one wins" : null);
              return (
                // Keyed by INDEX, not by prefix: the prefix is EDITABLE, so a
                // prefix key changes on the first keystroke, which remounts the
                // input and throws away focus mid-typing. Rows are only
                // appended, edited in place and removed wholesale, so the index
                // is stable for the life of a row.
                <div key={i} className="flex items-center gap-2">
                  <Input
                    value={row.prefix}
                    aria-label={`Rule prefix ${row.prefix}`}
                    onChange={(e) => updateRule(i, { prefix: e.target.value })}
                    className={`${RULE_INPUT_CLASS} flex-1 min-w-0`}
                  />
                  <select
                    value={row.level}
                    aria-label={`Level for ${row.prefix}`}
                    onChange={(e) =>
                      updateRule(i, { level: e.target.value as PermissionLevelName })
                    }
                    className={RULE_SELECT_CLASS}
                  >
                    {RULE_LEVEL_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    aria-label={`Remove rule ${row.prefix}`}
                    title="Remove rule"
                    onClick={() => removeRule(row.prefix)}
                    className="shrink-0 rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                  {problem && (
                    <span className="text-[11px] text-red-400" role="alert">
                      {problem}
                    </span>
                  )}
                </div>
              );
            })}
          </div>
        )}

        <div className="flex items-center gap-2 pt-1">
          <Input
            value={newPrefix}
            placeholder="git push"
            aria-label="New rule prefix"
            onChange={(e) => {
              setNewPrefix(e.target.value);
              setRulesError(null);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                addRule();
              }
            }}
            className={`${RULE_INPUT_CLASS} flex-1 min-w-0`}
          />
          <select
            value={newLevel}
            aria-label="New rule level"
            onChange={(e) => setNewLevel(e.target.value as PermissionLevelName)}
            className={RULE_SELECT_CLASS}
          >
            {RULE_LEVEL_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
          <Button
            size="sm"
            variant="outline"
            type="button"
            onClick={addRule}
            disabled={newPrefix.trim() === ""}
            className="h-7 shrink-0 text-xs"
          >
            Add
          </Button>
        </div>
      </div>

      <div className="border-t border-border pt-4 space-y-4">
        <div className="text-xs font-semibold text-foreground">Auto-approval (LLM-assisted)</div>
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          <input
            type="checkbox"
            checked={Boolean(auto.enabled)}
            onChange={(e) => setAuto({ ...auto, enabled: e.target.checked })}
          />
          Enabled
        </label>
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          <input
            type="checkbox"
            checked={Boolean(auto.allow_destructive)}
            onChange={(e) => setAuto({ ...auto, allow_destructive: e.target.checked })}
          />
          Allow destructive actions
        </label>
        <div className="space-y-1.5">
          <label className="text-xs text-muted-foreground">Permission model</label>
          <div className="flex items-center gap-2">
            <div className="flex-1 h-8 px-3 rounded-md bg-muted border border-border text-xs text-foreground flex items-center truncate" title={auto.model || undefined}>
              {auto.model || "Default: jev-1.16.0 (small model if no TypeSafe)"}
            </div>
            <Button size="sm" variant="outline" type="button" onClick={() => setPermDialogOpen(true)} className="h-8 text-xs">
              Change…
            </Button>
          </div>
          <ModelDialog
            open={permDialogOpen}
            onClose={() => setPermDialogOpen(false)}
            purpose="permission"
            currentValues={{ permission: auto.model ?? "" }}
            onPick={(_, selectedModel) => {
              setAuto({ ...auto, model: selectedModel });
            }}
          />
        </div>
        <div className="space-y-1.5">
          <label className="text-xs text-muted-foreground">Prompt</label>
          <textarea
            value={auto.prompt ?? ""}
            onChange={(e) => setAuto({ ...auto, prompt: e.target.value })}
            rows={3}
            className="w-full rounded-md border border-border bg-muted px-2 py-1.5 text-xs text-foreground"
          />
        </div>
        <div className="grid grid-cols-3 gap-2">
          <div className="space-y-1.5">
            <label className="text-xs text-muted-foreground">Max context bytes</label>
            <Input
              type="number"
              value={auto.max_context_bytes ?? 0}
              onChange={(e) => setAuto({ ...auto, max_context_bytes: Number(e.target.value) })}
              className="h-8 text-xs"
            />
          </div>
          <div className="space-y-1.5">
            <label className="text-xs text-muted-foreground">Max sources</label>
            <Input
              type="number"
              value={auto.max_context_sources ?? 0}
              onChange={(e) => setAuto({ ...auto, max_context_sources: Number(e.target.value) })}
              className="h-8 text-xs"
            />
          </div>
          <div className="space-y-1.5">
            <label className="text-xs text-muted-foreground">Max lines/source</label>
            <Input
              type="number"
              value={auto.max_context_lines_per_source ?? 0}
              onChange={(e) => setAuto({ ...auto, max_context_lines_per_source: Number(e.target.value) })}
              className="h-8 text-xs"
            />
          </div>
        </div>

        <div className="border-t border-border pt-4 space-y-2">
          <div className="flex items-center justify-between">
            <div className="text-xs font-semibold text-foreground">Categories the judge must enforce</div>
            <div className="flex gap-2">
              <button
                type="button"
                className="text-[11px] text-muted-foreground hover:text-foreground"
                onClick={() => setAuto({ ...auto, relaxed_concerns: [] })}
              >
                All
              </button>
              <button
                type="button"
                className="text-[11px] text-muted-foreground hover:text-foreground"
                onClick={() => setAuto({ ...auto, relaxed_concerns: concerns.map((c) => c.key) })}
              >
                None
              </button>
            </div>
          </div>
          <p className="text-xs text-muted-foreground">
            Ticked categories are enforced by the LLM judge. Untick one to let it auto-approve a
            call whose ONLY concern is that category. Go's own guards — hard blocks, dangerous rm,
            out-of-scope paths — always apply, so an unticked box cannot auto-grant those.
          </p>
          {concerns.length === 0 && (
            <p className="text-xs text-muted-foreground/70">No categories reported by the server.</p>
          )}
          <div className="space-y-2">
            {concerns.map((c) => (
              <label key={c.key} className="flex items-start gap-2 text-xs text-muted-foreground">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  checked={!relaxedSet.has(c.key)}
                  aria-label={`Enforce ${c.key}`}
                  onChange={(e) => toggleConcern(c.key, e.target.checked)}
                />
                <span className="min-w-0">
                  <span className="font-mono text-foreground">{c.key}</span>
                  <span className="block">{c.label}</span>
                  {c.note && <span className="block text-muted-foreground/70">{c.note}</span>}
                </span>
              </label>
            ))}
          </div>
        </div>

        <div className="border-t border-border pt-4 space-y-2">
          <div className="text-xs font-semibold text-foreground">Allowed hosts</div>
          <p className="text-xs text-muted-foreground">
            The agent fetches or opens a listed host or URL prefix without asking, and Jev does not check the
            request or scan the page. <code className="font-mono">*.example.com</code> covers subdomains;{" "}
            <code className="font-mono">example.com/docs</code> covers only that path and below. Shell commands
            (curl) are still checked.
          </p>
          <div className="space-y-1.5">
            {hosts.map((host, i) => (
              <div key={i} className="flex items-center gap-2">
                <Input
                  value={host}
                  aria-label={`Allowed host ${host}`}
                  onChange={(e) => updateHost(i, e.target.value)}
                  className="h-7 text-xs font-mono"
                />
                <button
                  type="button"
                  aria-label={`Remove host ${host}`}
                  className="text-muted-foreground hover:text-foreground"
                  onClick={() => removeHost(i)}
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
            <Input
              value={newHost}
              aria-label="New allowed host"
              placeholder="app.example.com, *.example.com or example.com/docs"
              onChange={(e) => setNewHost(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  addHost();
                }
              }}
              className="h-7 text-xs font-mono"
            />
          </div>
        </div>

        <div className="border-t border-border pt-4 space-y-2">
          <div className="text-xs font-semibold text-foreground">Browser content guardrails</div>
          <p className="text-xs text-muted-foreground">
            Jev scans page content returned by browser reads and browser_run for prompt injection.
            Turning this off delivers browser results unscanned; webfetch and other tools keep their
            own scan.
          </p>
          <label className="flex items-start gap-2 text-xs text-muted-foreground">
            <input
              type="checkbox"
              className="mt-0.5"
              checked={guardEnabled}
              aria-label="Enable browser content guardrails"
              onChange={(e) => setGuardEnabled(e.target.checked)}
            />
            <span>Scan browser page content with Jev (off: deliver browser results unscanned)</span>
          </label>
          <p className="text-xs text-muted-foreground">
            Allowed URLs skip the content scan for browser reads and webfetch — one entry covers
            both tools. They never grant permission or skip the outbound-network guard. Same host
            and prefix forms as allowed hosts;{" "}
            <code className="font-mono">*.example.com</code> covers subdomains and{" "}
            <code className="font-mono">example.com/docs</code> covers that path and below. Console,
            network and tab listings stay scanned. Applies to sessions on this host; remote hosts
            use their own settings.
          </p>
          <div className="space-y-1.5">
            {guardUrls.map((url, i) => (
              <div key={i} className="flex items-center gap-2">
                <Input
                  value={url}
                  aria-label={`Content guard allowed URL ${url}`}
                  onChange={(e) => updateGuardUrl(i, e.target.value)}
                  className="h-7 text-xs font-mono"
                />
                <button
                  type="button"
                  aria-label={`Remove content guard URL ${url}`}
                  className="text-muted-foreground hover:text-foreground"
                  onClick={() => removeGuardUrl(i)}
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
            <Input
              value={newGuardUrl}
              aria-label="New content guard allowed URL"
              placeholder="app.example.com, *.example.com or example.com/docs"
              onChange={(e) => setNewGuardUrl(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  addGuardUrl();
                }
              }}
              className="h-7 text-xs font-mono"
            />
          </div>
        </div>
      </div>

      <div className="border-t border-border pt-4 space-y-2">
        <div className="text-xs font-semibold text-foreground">Whitelisted scripts</div>
        <p className="text-xs text-muted-foreground">
          Durable interpreter grants (whitelisted scripts) the auto-approver has
          remembered. Revoking one takes effect immediately.
        </p>
        {grantsError && (
          <p className="text-xs text-red-400" role="alert">
            {grantsError}
          </p>
        )}
        {grantsLoading && grants.length === 0 ? (
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Loader2 className="w-3.5 h-3.5 animate-spin" />
            Loading…
          </div>
        ) : grants.length === 0 ? (
          <p className="text-xs text-muted-foreground/70">
            No whitelisted scripts yet.
          </p>
        ) : (
          <div className="space-y-1.5">
            {grants.map((g) => {
              const tmp = isTmpPath(g.entrypoint_path) || isTmpPath(g.cwd);
              return (
                <div
                  key={g.index}
                  className="flex items-start gap-2 text-xs border border-border rounded-md p-2"
                  data-testid={`grant-${g.index}`}
                >
                  <div className="min-w-0 flex-1 space-y-0.5">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="font-mono text-foreground">{g.language || g.kind}</span>
                      {g.destructive && (
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-red-500/15 text-red-400 border border-red-500/30">
                          destructive
                        </span>
                      )}
                      {tmp && (
                        <span
                          className="text-[10px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-400 border border-amber-500/30"
                          title="Path is under /tmp or /var/tmp — may be ephemeral"
                          data-testid="tmp-warning"
                        >
                          /tmp path
                        </span>
                      )}
                    </div>
                    <div className="font-mono text-muted-foreground break-all">{g.entrypoint_path}</div>
                    {g.entrypoint_sha256 && (
                      <div className="text-muted-foreground/70 font-mono">
                        sha256 {g.entrypoint_sha256}…
                      </div>
                    )}
                    {g.cwd && (
                      <div className="text-muted-foreground/70 font-mono">cwd {g.cwd}</div>
                    )}
                    {g.normalized_command && (
                      <div className="text-muted-foreground/70 font-mono break-all">
                        {g.normalized_command}
                      </div>
                    )}
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    type="button"
                    disabled={revokingIndex === g.index}
                    onClick={() => revokeGrant(g.index)}
                    className="h-7 shrink-0 text-xs"
                    aria-label={`Revoke grant ${g.index}`}
                  >
                    {revokingIndex === g.index ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      "Revoke"
                    )}
                  </Button>
                </div>
              );
            })}
          </div>
        )}
      </div>

      <Button size="sm" onClick={save} disabled={saving} className="h-8 text-xs">
        {saving && <Loader2 className="w-3.5 h-3.5 animate-spin mr-1.5" />}
        Save
      </Button>
    </div>
  );
}
