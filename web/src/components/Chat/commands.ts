import {
  INTENT_PACKAGE_NAME,
  type ComputerUseConfig,
  type ContextBudgetReport,
  type MCPStatus,
  type Message,
  type OcrConfig,
  type OcrModelsResponse,
  type UsageSummary,
  type PermissionsResponse,
} from "../../api/types";
import type { LucideIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { api } from "../../api/client";
import { isTempSessionTabId } from "../../lib/tabDrafts";
import {
  getCompactionState,
  setCompactionState,
  clearCompaction,
  markLocalCompactionStart,
  markLocalCompactionEnd,
} from "../../lib/compactionState";
import { reportActionError } from "../../lib/actionErrors";
import { getColorThemeId, setColorThemeId } from "../../lib/appearanceTheme";

import {
  Plus,
  Trash2,
  Settings,
  Archive,
  FileText,
  FileDown,
  Share2,
  HelpCircle,
  History,
  Eye,
  Search,
  MessageCircle,
  Shield,
  Undo2,
  Redo2,
  Type,
  BarChart3,
  Sparkles,
  Zap,
  Bot,
  Puzzle,
  Terminal,
  GitPullRequest,
  ListChecks,
  Activity,
  Gauge,
  Cpu,
  GitBranch,
  CalendarClock,
  Radio,
  RefreshCw,
  Target,
} from "lucide-react";

// ─── Command Definition ────────────────────────────────────────────────────

export interface CommandDef {
  name: string;
  description: string;
  icon: LucideIcon;
}

/**
 * Canonical list of slash commands available in the web UI.
 *
 * Each entry has:
 * - `name` – the command string (e.g. "/new")
 * - `description` – short help text shown in the autocomplete popup
 * - `icon` – a lucide-react icon for the popup
 *
 * The list is used by both `SlashCommandMenu` (autocomplete popup) and
 * `ChatInput` (keyboard navigation).  Edit here only — do not duplicate.
 */
export const COMMANDS: CommandDef[] = [
  { name: "/new", description: "Start a new session", icon: Plus },
  { name: "/clear", description: "Clear conversation history", icon: Trash2 },
  { name: "/model", description: "Open model selector", icon: Settings },
  { name: "/agent", description: "List or switch the active agent", icon: Bot },
  { name: "/session", description: "List, load, or resume sessions", icon: History },
  { name: "/title", description: "Set the current session title", icon: Type },
  { name: "/reset-id", description: "Re-key this chat with a fresh session id (keeps the conversation)", icon: RefreshCw },
  { name: "/ocr", description: "Show OCR status, enable/disable, set model", icon: Eye },
  { name: "/computer", description: "Show computer-use status, enable/disable", icon: Eye },
  { name: "/search", description: "Find a message by keyword", icon: Search },
  { name: "/btw", description: "Add a quick aside to the conversation", icon: MessageCircle },
  { name: "/mask", description: "Show secret redaction status", icon: Shield },
  { name: "/permissions", description: "Show permission rules", icon: Shield },
  { name: "/yolo", description: "Toggle YOLO (auto-approve) mode", icon: Zap },
{ name: "/sandbox", description: "Sandbox: shell commands run without prompts, OS blocks writes outside allowed dirs; secrets (auth.json, ~/.ssh, .env) or config still ask; network stays open", icon: Shield },
  { name: "/undo", description: "Undo the last file change", icon: Undo2 },
  { name: "/redo", description: "Redo the last undone file change", icon: Redo2 },
  { name: "/compact", description: "Compact conversation context", icon: Archive },
  { name: "/recap", description: "Generate session recap", icon: FileText },
  { name: "/usage", description: "Show token usage & spend", icon: BarChart3 },
  { name: "/export", description: "Export session as Markdown", icon: FileDown },
  { name: "/export-claude", description: "Append session to Claude history", icon: FileDown },
  { name: "/init", description: "Create an AGENTS.md for this project", icon: Sparkles },
  { name: "/plugin", description: "List, enable, install, or remove plugins", icon: Puzzle },
  { name: "/share", description: "Share session link", icon: Share2 },
  { name: "/publish", description: "Publish this project as a shareable link (/publish [local])", icon: Share2 },
  { name: "/help", description: "Show available commands", icon: HelpCircle },
  { name: "/review", description: "AI code review of changes, file, commit, branch, or PR", icon: GitPullRequest },
  { name: "/context", description: "Show context window token budget", icon: Gauge },
  { name: "/lsp", description: "Show LSP diagnostics and error counts", icon: Activity },
  { name: "/agents", description: "Show active/queued subagents", icon: Cpu },
  { name: "/skills", description: "List available skills", icon: Sparkles },
  { name: "/mcp", description: "List or toggle MCP servers", icon: Radio },
  { name: "/cron", description: "Manage scheduled jobs", icon: CalendarClock },
  { name: "/small-model", description: "Show or switch the small model", icon: Settings },
  { name: "/advisor", description: "Set the advisor model", icon: Bot },
  { name: "/github", description: "GitHub actions (pr, issue)", icon: GitPullRequest },
  { name: "/max-step", description: "Show or set the per-turn step cap (/max-step [n])", icon: Gauge },
  { name: "/effort", description: "Show or set reasoning effort (off/low/med/high/xhigh/max)", icon: Zap },
  { name: "/thinking", description: "Thinking-block visibility note (web always shows thinking)", icon: Eye },
  { name: "/models", description: "Switch model by name, or open the picker", icon: Settings },
  { name: "/orchestrate", description: "Dispatch a goal to the orchestrator pipeline", icon: ListChecks },
  { name: "/goal", description: "Keep working until a condition is met", icon: Target },
  { name: "/autocontinue", description: "Auto-continue on|off|status|model [name]", icon: Activity },
  { name: "/mem", description: "Memory on|off|status|update [scope] [focus]", icon: Archive },
  { name: "/paths", description: "Show config/data paths for this project", icon: GitBranch },
  { name: "/cd", description: "Add a project root and switch to it", icon: Terminal },
  { name: "/add-dir", description: "List or add extra allowed paths", icon: Plus },
  { name: "/localmodel", description: "Local models: status/add/enable/disable/limit", icon: Cpu },
  { name: "/discover", description: "Codebase discovery: enable/disable/status/model/ignore", icon: Search },
  { name: "/login", description: "Link this app via device-code login", icon: Shield },
  { name: "/logout", description: "Unlink sync + revoke token", icon: Shield },
  { name: "/mcp-auth", description: "MCP OAuth — run in the TUI (token is shared)", icon: Radio },
  { name: "/learn", description: "Audit and improve project skills ([focus])", icon: Sparkles },
  { name: "/doc-sync", description: "Sync docs with recent changes ([session|all])", icon: FileText },
  { name: "/docs", description: "Knowledge system: on|off|status|init|update|cleanup", icon: FileText },
  { name: "/commands", description: "List every available command", icon: HelpCircle },
  { name: "/ban", description: "Banned bash prefixes: list|add|remove", icon: Shield },
  { name: "/allow", description: "Allowed bash prefixes: list|add|remove", icon: Shield },
  { name: "/image", description: "Image gen: status|enable|disable|model|timeout", icon: Sparkles },
  { name: "/upload", description: "Show or set the upload directory", icon: FileDown },
  { name: "/connect", description: "Store a provider API key (/connect provider key)", icon: Bot },

  // ── TUI-parity commands ──
  // These mirror entries in internal/tui/commands.go's `commandSpecs`. The
  // first group is fully functional on the web/desktop SPA; the second group
  // is architecturally TUI-only and answers with an explanatory message
  // rather than silently falling through to the LLM (which is how
  // `/fake-agent` used to "disappear").
  { name: "/fake-agent", description: "Show or switch the harness identity presented to the LLM", icon: Bot },
  { name: "/explorer-model", description: "Explorer agent model: status | enable | disable | model [name]", icon: Cpu },
  { name: "/context-model", description: "Context agent model: status | enable | disable | model [name]", icon: Cpu },
  { name: "/editor", description: "Show or set the default external editor", icon: Terminal },
  { name: "/editor-mode", description: "Set editor open mode (external|tmux-split|tmux-window)", icon: Terminal },
  { name: "/themes", description: "List or switch the color theme", icon: Sparkles },
  { name: "/tools", description: "Detect/install CLI utilities (fd, rg, fzf, eza, bat, grep)", icon: Terminal },
  { name: "/ide", description: "Live VS Code context — desktop/TUI only", icon: Bot },
  { name: "/secret", description: "Encrypt/decrypt files — use the Files context menu", icon: Shield },
  { name: "/sidebar", description: "Toggle the sidebar — use the header toggle on web", icon: Terminal },
  { name: "/details", description: "Tool details are always shown on the web", icon: Eye },
  { name: "/sound", description: "Alert sounds — configure in Settings > Terminal", icon: Activity },
  { name: "/rc", description: "Remote-control the session — this IS the web UI", icon: Radio },
  { name: "/exit", description: "Close the session tab — use the tab's X", icon: Trash2 },
];

// ─── Dynamic commands (custom commands + skills from the server) ──────────────
//
// Custom slash commands (GET /api/commands) and skills (GET /api/skills) are
// merged into the shared COMMANDS array so they surface in every consumer
// (SlashCommandMenu, CommandPalette, and ChatInput's inline autocomplete, which
// all read the same array reference). They are NOT dispatched locally — when
// selected they fall through to the LLM as a chat message (handled: false).
//
// Names are lowercased so ChatInput's case-sensitive `.includes()` filter and
// SlashCommandMenu's lowercased filter stay index-aligned.

let dynamicLoaded = false;
let dynamicLoadPromise: Promise<void> | null = null;
// Names this module appended to COMMANDS, so a reload can remove exactly them
// (built-ins are never touched).
const dynamicNames = new Set<string>();
// Bumped by reloadDynamicCommands. A load that started before a reload must not
// push its (now stale) additions.
let dynamicGeneration = 0;
// The project/host the slash list is scoped to (see setDynamicCommandsScope).
// Empty means the shared, project-agnostic list.
export interface DynamicCommandsScope {
  host?: string;
  projectPath?: string;
}
let dynamicScope: DynamicCommandsScope = {};
const scopeKey = (s: DynamicCommandsScope) => `${s.host ?? ""}\u0000${s.projectPath ?? ""}`;
// useCommands subscribers, notified after a reload so every slash menu/palette
// re-renders with the new list instead of holding its mount-time copy.
const dynamicListeners = new Set<() => void>();

/** Fetch custom commands + skills once and append them (deduped, sorted) to
 *  the shared COMMANDS array. Safe to call from multiple mount points — the
 *  fetch runs at most once. */
export function loadDynamicCommands(): Promise<void> {
  if (dynamicLoaded) return Promise.resolve();
  if (dynamicLoadPromise) return dynamicLoadPromise;

  const gen = dynamicGeneration;
  const scope = dynamicScope;
  dynamicLoadPromise = (async () => {
    const [commands, skills] = await Promise.all([
      api.listCommands().catch((err) => {
        console.error("failed to load custom commands", err);
        return [] as { name: string; description?: string }[];
      }),
      api.listSkills(scope.host, scope.projectPath).catch((err) => {
        console.error("failed to load skills", err);
        return [] as { name: string; description?: string }[];
      }),
    ]);

    const existing = new Set(COMMANDS.map((c) => c.name.toLowerCase()));
    const additions: CommandDef[] = [];

    const add = (rawName: string, description: string, icon: LucideIcon) => {
      const name = ("/" + rawName.replace(/^\//, "")).toLowerCase();
      if (existing.has(name)) return;
      existing.add(name);
      additions.push({ name, description, icon });
    };

    for (const c of commands) {
      add(c.name, c.description || "Custom command", Terminal);
    }
    for (const s of skills) {
      add(s.name, s.description || "Skill", Sparkles);
    }

    if (gen !== dynamicGeneration) return; // a reload superseded this load
    additions.sort((a, b) => a.name.localeCompare(b.name));
    for (const c of additions) dynamicNames.add(c.name);
    COMMANDS.push(...additions);
    dynamicLoaded = true;
  })();

  return dynamicLoadPromise;
}

/** Discard the dynamically-added commands/skills and re-fetch them.
 *
 *  Used after a skill is enabled/disabled from the chat sidebar: the slash list
 *  is a discovery surface, so a disabled skill must stop appearing in it without
 *  a page reload. Every `useCommands` consumer is notified once the fresh list
 *  has been merged. */
export function reloadDynamicCommands(scope?: DynamicCommandsScope): Promise<void> {
  if (scope) dynamicScope = scope;
  dynamicGeneration++;
  if (dynamicNames.size > 0) {
    const kept = COMMANDS.filter((c) => !dynamicNames.has(c.name));
    COMMANDS.length = 0;
    COMMANDS.push(...kept);
    dynamicNames.clear();
  }
  dynamicLoaded = false;
  dynamicLoadPromise = null;
  const done = loadDynamicCommands();
  return done.then(() => {
    for (const notify of dynamicListeners) notify();
  });
}

/** Scope the slash list to a project so a skill disabled for THAT project stops
 *  being offered. A no-op when the scope is unchanged (cheap to call from an
 *  effect); otherwise it reloads. */
export function setDynamicCommandsScope(scope: DynamicCommandsScope): Promise<void> {
  if (scopeKey(scope) === scopeKey(dynamicScope)) return Promise.resolve();
  return reloadDynamicCommands(scope);
}

/** React hook: ensures dynamic commands are loaded and returns the merged
 *  command list (built-ins + custom commands + skills). Re-renders the caller
 *  once the async load completes. */
export function useCommands(): CommandDef[] {
  const [commands, setCommands] = useState<CommandDef[]>(COMMANDS);

  useEffect(() => {
    let cancelled = false;
    const refresh = () => {
      // Copy the shared array into local state so React re-renders with the
      // merged list. Guard against setState-after-unmount.
      if (!cancelled) setCommands([...COMMANDS]);
    };
    dynamicListeners.add(refresh);
    loadDynamicCommands().then(refresh);
    return () => {
      cancelled = true;
      dynamicListeners.delete(refresh);
    };
  }, []);

  return commands;
}

/** Return a `Message` (assistant role) describing the available commands. */
export function helpMessage(): Message {
  const lines = COMMANDS.map(
    (c) => `- **${c.name}** — ${c.description}`,
  );
  return {
    role: "assistant",
    content: `## Available Commands\n\n${lines.join("\n")}\n\nType \`/\` to see the autocomplete menu.`,
  };
}

// ─── Command Handler Dispatch ──────────────────────────────────────────────

/**
 * Result returned by a frontend command handler.
 * - `handled: true` — the command was fully handled on the frontend
 * - `handled: false` — the command should fall through to the LLM as a message
 * - `messages` — optional assistant messages to inject into the chat
 * - `sessionId` — optional session to load / switch to
 * - `newSession` — if true, reset to a fresh session
 * - `prompt` — a user-role message to send through the normal chat pipeline
 *   (used by repo-analysis commands like /review: the
 *   server gathers git context and returns the assembled prompt, which the
 *   client then sends verbatim so the LLM answers it like a TUI turn)
 */
export interface CommandResult {
  handled: boolean;
  messages?: Message[];
  sessionId?: string;
  newSession?: boolean;
  /** Trigger a file download in the browser. */
  download?: {
    filename: string;
    content: string;
    mimeType: string;
  };
  /** User-role message to send through the normal chat send path. */
  prompt?: string;
  /** Open the model picker dialog (web equivalent of the TUI's no-arg /model).
   *  `modelPickerPurpose` selects which settings field the dialog edits —
   *  e.g. `/autocontinue model` opens the auto-continue judge picker. */
  openModelPicker?: boolean;
  modelPickerPurpose?: import("../../components/Layout/ModelDialog").ModelDialogTab;
  /** Open the @tanstack/intent skill checklist (web twin of the TUI picker
   *  that `/plugin install @tanstack/intent` opens). */
  openIntentSkillsDialog?: boolean;
  /** Updated session title for tab label updates. */
  title?: string;
  /** Re-key the current tab to a new session id (server /reset-id). App.tsx
   *  dispatches REKEY_SESSION + UPDATE_TAB_ID so the tab, draft and queue all
   *  follow the new id — the same machinery a `new-*` tab uses on first send. */
  rekeyTo?: { oldId: string; newId: string };
  /** Optimistic per-session advisor model write from /advisor: App dispatches
   *  SET_SESSION_ADVISOR_CONFIG so the sidebar and picker move before the
   *  server's status snapshot confirms the value. */
  advisorOverride?: { sessionId: string; model: string };
  /** Run an independent /btw side query. The panel renders its progress from
   *  the `btw` bus event; nothing is written to the transcript. */
  btw?: { sessionId: string; question: string; host?: string };
}

/**
 * `commandName` — e.g. "/session"
 * `args` — everything after the first space, trimmed
 * `api` — the api client instance (injected so this module has no direct dep)
 */
export interface CommandContext {
  commandName: string;
  args: string;
  /** Caller-provided helpers the handler can use. */
  api: {
    listSessions: (host?: string) => Promise<{ id: string; title: string }[]>;
    getSession: (id: string, opts?: { limit?: number; offset?: number }, host?: string) => Promise<{ messages?: Message[]; title?: string }>;
    getOcrConfig: () => Promise<OcrConfig>;
    setOcrConfig: (cfg: OcrConfig) => Promise<OcrConfig>;
    getComputerUseConfig: () => Promise<ComputerUseConfig>;
    setComputerUseConfig: (enabled: boolean) => Promise<ComputerUseConfig>;
    getOcrModels: () => Promise<OcrModelsResponse>;
    getOcrEnabled: () => Promise<{ enabled: boolean; model: string }>;
    setOcrEnabled: (enabled: boolean) => Promise<unknown>;
    setOcrModel: (model: string) => Promise<unknown>;
    compactSession: (id: string, host?: string, focus?: string) => Promise<{ original_len: number; compacted_len: number; cancelled?: boolean }>;
    recapSession: (id: string, host?: string) => Promise<{ recap: string }>;
    shareSession: (id: string, host?: string) => Promise<{ markdown: string }>;
    btwSession: (id: string, content: string, host?: string) => Promise<{ status: string }>;
    cancelBtw: (id: string, host?: string) => Promise<{ status: string }>;
    getMaskConfig: () => Promise<{ enabled: boolean; mode: string; model: string }>;
    setMaskEnabled: (enabled: boolean) => Promise<{ enabled: boolean }>;
    setMaskMode: (mode: string) => Promise<{ mode: string }>;
    setMaskModel: (model: string) => Promise<{ model: string }>;
    /** Fetch an assembled LLM prompt for a repo-analysis command (/review, /learn, ...). */
    getCommandContext: (name: string, args?: string, project?: string, host?: string) => Promise<{ prompt: string }>;
    /** Token budget for the current session (/context). */
    getSessionContext: (id: string, host?: string) => Promise<{
      session_id: string;
      message_count: number;
      /** Provider-reported context occupancy from the backend (0 = none
       *  recorded yet). */
      current_tokens: number;
      max_tokens?: number;
      model?: string;
      /** Full breakdown shared with the TUI's local /context. */
      report?: import("../../api/types").ContextBudgetReport;
    }>;
    /** LSP server status + aggregated diagnostic counts (/lsp). */
    getLSPStatuses: (host?: string) => Promise<{ lsp_servers: import("../../api/types").LSPStatus[] }>;
    /** Available skills (/skills). */
    listSkills: (host?: string, projectPath?: string) => Promise<import("../../api/types").SkillEntry[]>;
    /** MCP server status (/mcp). */
    getMCP: (host?: string, sessionId?: string) => Promise<import("../../api/types").MCPStatus[]>;
    reloadMCP: (host?: string) => Promise<{ status: string; generation?: number }>;
    /** Blocking reload: polls the server's status until it finishes. */
    reloadMCPAndWait: (host?: string) => Promise<{ status: "reloaded" | "failed"; tools: number; errors: string[] }>;
    /** GitHub PR details + diff (/github pr). */
    getGithubPR: (owner: string, repo: string, number: number) => Promise<{ pr: Record<string, unknown>; diff?: string }>;
    /** GitHub issue list (/github issue list). */
    getGithubIssues: (owner: string, repo: string, state?: string) => Promise<Record<string, unknown>[]>;
    /** Subagent runs (/agents). `host` routes the read to a remote session's
     *  server (`/api/remote/<host>/…`); the local registry is empty for a
     *  remote session, so omitting it reports "no subagents" for active runs. */
    getAgentRuns?: (host?: string) => Promise<{ id: string; agent?: string; title?: string; status?: string; state?: string }[]>;
    /** Scheduled jobs (/cron). */
    getCronJobs?: () => Promise<{ id: string | number; name?: string; next_run?: string }[]>;
    /** Small-model config (/small-model). `host` routes a remote session's
     *  read/write to the server that runs it. */
    getSmallModelWithEnabled?: (host?: string) => Promise<{ model: string; enabled: boolean }>;
    /** Advisor model (/advisor). */
    /** Advisor model. With a sessionId it reports THAT chat's own model (the
     *  advisor is per chat); without one, the default new chats start with. */
    getAdvisor?: (host?: string, sessionId?: string) => Promise<{ model: string }>;
    /** Pins the advisor model (/advisor <provider/model>). With a sessionId it
     *  scopes the write to that chat; without one it moves the new-chat default. */
    setAdvisorFull?: (
      fields: { model: string; provider: string; claude_code: boolean },
      host?: string,
      sessionId?: string,
    ) => Promise<{ model?: string; provider?: string; claude_code?: boolean; checkpoints?: string[] }>;

    // ── Slash-command parity additions ──
    getLimitsConfig?: () => Promise<{ max_steps: number; image_max_dim: number; max_concurrent_agents: number; undo_max_age_delta: number; loop_stuck_threshold_minutes: number }>;
    setLimitsConfig?: (fields: { max_steps: number; image_max_dim: number; max_concurrent_agents: number; undo_max_age_delta: number; loop_stuck_threshold_minutes: number }) => Promise<unknown>;
    getThinkingBudget?: (host?: string) => Promise<{ budget: number; level: string; levels: { level: string; budget: number }[] }>;
    setThinkingBudget?: (level: string, host?: string) => Promise<unknown>;
    // `name` is the canonical provider-qualified id (what the setters accept);
    // `model` is the bare model name; `display_name` is the human label.
    listModels?: (host?: string) => Promise<{ name: string; model: string; provider: string; active: boolean; display_name?: string }[]>;
    getConfigModel?: (host?: string) => Promise<{ model: string }>;
    setConfigModel?: (model: string, host?: string) => Promise<unknown>;
    /** Persist a per-chat model override (/models <name> on a real session). */
    setSessionModel?: (sessionId: string, model: string, host?: string) => Promise<unknown>;
    getFeaturesConfig?: () => Promise<{ memory_enabled: boolean; doc_prompt_enabled: boolean; suggested_responses_enabled?: boolean; communication_style_enabled?: boolean; preference_memory_enabled?: boolean }>;
    // The third through fifth arguments are optional: a caller that omits them
    // leaves the server's stored suggested-responses, communication-style and
    // preference-memory values untouched (the /mem and /docs commands must not
    // silently turn those features off).
    setFeaturesConfig?: (memory_enabled: boolean, doc_prompt_enabled: boolean, suggested_responses_enabled?: boolean, communication_style_enabled?: boolean, preference_memory_enabled?: boolean) => Promise<unknown>;
    getPathsInfo?: () => Promise<{ work_dir: string; extra_allowed_paths: string[]; upload_dir: string; text: string }>;
    getPathsConfig?: () => Promise<{ extra_allowed_paths: string[]; upload_dir: string }>;
    setPathsConfig?: (extra_allowed_paths: string[], upload_dir: string) => Promise<unknown>;
    getMemoryStatus?: () => Promise<import("../../api/types").MemoryStatusResponse>;
    /** Write one bash prefix rule. `host` routes a remote session's write to
     *  the server that actually runs it (bash rules are per server, not per
     *  project, so an omitted host only ever means "this machine"). */
    setBashRule?: (prefix: string, level: "allow" | "deny" | "ask", host?: string) => Promise<unknown>;
    /** Batch delta behind the Settings editor; `remove` is a true DELETE. */
    setBashRules?: (delta: import("../../api/types").BashRulesDelta, host?: string) => Promise<unknown>;
    getPermissions?: (sessionId?: string, host?: string) => Promise<PermissionsResponse>;
    getAutoContinue?: (sessionId?: string, host?: string) => Promise<{ enabled: boolean; model: string }>;
    setAutoContinue?: (fields: { enabled?: boolean; model?: string; clear?: boolean }, sessionId?: string, host?: string) => Promise<{ enabled: boolean; model: string }>;
    connectProvider?: (provider: string, api_key: string) => Promise<{ provider: string; key: string }>;
    addProject?: (path: string) => Promise<unknown>;
    getDocsStatus?: (project?: string, host?: string) => Promise<{ enabled: boolean; text: string }>;
    docsInit?: (project?: string, host?: string) => Promise<{ result: string; annotate_prompt?: string }>;
    docsUpdate?: (sessionId: string, focus: string, project?: string, host?: string) => Promise<{ result: string }>;
    docsCleanup?: (confirm: boolean, project?: string, host?: string) => Promise<{ result: string; cleanup_prompt?: string }>;
    getImageGenConfig?: () => Promise<import("../../api/client").ImageGenConfig>;
    setImageGenConfig?: (cfg: import("../../api/client").ImageGenConfig) => Promise<unknown>;
    getDiscoveryConfig?: (host?: string) => Promise<import("../../api/client").DiscoveryConfig>;
    setDiscoveryConfig?: (cfg: import("../../api/client").DiscoveryConfig, host?: string) => Promise<unknown>;
    /** Config + live runtime discovery status for one session (/discover status). */
    getDiscoveryStatus?: (id: string, host?: string) => Promise<import("../../api/client").DiscoveryStatus>;
    getLocalModelsConfig?: (host?: string) => Promise<Record<string, { enabled: boolean; max_parallel: number }>>;
    setLocalModelsConfig?: (models: Record<string, { enabled: boolean; max_parallel: number }>, host?: string) => Promise<unknown>;
    syncLoginStart?: () => Promise<{ deviceCode: string; userCode: string; verifyUrl: string; expiresIn: number }>;
    syncLogout?: () => Promise<unknown>;

    // ── TUI-parity commands (/fake-agent, /editor, /themes, purpose models) ──
    getFakeAgent?: () => Promise<{ fake_agent: string; active: string; options: string[] }>;
    setFakeAgent?: (name: string) => Promise<{ fake_agent: string; active: string; options: string[] }>;
    getEditorConfig?: () => Promise<{ editor: string; editor_mode: string; ide_mode: string }>;
    setEditorConfig?: (editor: string, editorMode: string, ideMode: string) => Promise<{ editor: string; editor_mode: string; ide_mode: string }>;
    /** Unified appearance theme list (/themes). This is the only theme read
     *  `/themes` needs: "current" comes from the appearance store, which is
     *  already what painted the screen. */
    getAppearanceThemes?: () => Promise<import("../../api/types").AppearanceThemesResponse>;
    getExplorerModel?: (host?: string) => Promise<{ model: string; enabled: boolean }>;
    setExplorerModel?: (model: string, host?: string) => Promise<{ model: string; enabled: boolean }>;
    setExplorerModelEnabled?: (enabled: boolean, host?: string) => Promise<{ model: string; enabled: boolean }>;
    getContextModel?: (host?: string) => Promise<{ model: string; enabled: boolean }>;
    setContextModel?: (model: string, host?: string) => Promise<{ model: string; enabled: boolean }>;
    setContextModelEnabled?: (enabled: boolean, host?: string) => Promise<{ model: string; enabled: boolean }>;
    /** CLI-utility detection (/tools). `host` routes a remote project's probe
     *  to that host's server, so status reflects the remote PATH. */
    getCliTools?: (host?: string) => Promise<import("../../api/client").CliToolsResponse>;
    /** Start a background install (/tools <name>); returns a pollable job id.
     *  Install shells out to the package manager and can take minutes. */
    startCliToolsInstall?: (tool: string, host?: string) => Promise<import("../../api/client").CliToolInstallStartResponse>;
    getCliToolsInstallStatus?: (jobId: string, host?: string) => Promise<import("../../api/client").CliToolInstallStatusResponse>;

    // ── Subcommand parity: /recap, /agents, /cron ──
    /** Recap model config (/recap status|enable|disable). */
    getRecapConfig?: (host?: string) => Promise<{ recap_model: string; recap_model_enabled: boolean; recap_timeout_seconds: number }>;
    setRecapConfig?: (recapModel: string, recapModelEnabled: boolean, recapTimeoutSeconds: number, host?: string) => Promise<{ recap_model: string; recap_model_enabled: boolean; recap_timeout_seconds: number }>;
    /** One scheduled job's detail (/cron describe). */
    getCronJob?: (id: string) => Promise<import("../../api/types").CronJob>;
    /** Remove a scheduled job (/cron remove). */
    deleteCronJob?: (id: string) => Promise<unknown>;

    // ── MCP OAuth (/mcp-auth) ──
    /** Start an MCP OAuth flow; returns a pollable job id. */
    startMCPAuth?: (name: string, host?: string) => Promise<{ job_id: string; server: string; status: string; browser_note?: string }>;
    /** Poll an MCP OAuth job started by startMCPAuth. */
    getMCPAuthStatus?: (jobId: string, host?: string) => Promise<{ job_id: string; server: string; status: string; error?: string }>;

    // ── Session identity (/reset-id) ──
    /** Re-key a chat with a fresh session id, keeping the transcript. */
    resetSessionId?: (sessionId: string, host?: string) => Promise<{ old_id: string; new_id: string }>;

    // ── Session goal (/goal) ──
    getSessionGoal?: (sessionId: string, host?: string) => Promise<import("../../api/client").SessionGoal>;
    setSessionGoal?: (sessionId: string, condition: string, host?: string) => Promise<import("../../api/client").SessionGoal & { kickoff_prompt: string }>;
    clearSessionGoal?: (sessionId: string, host?: string) => Promise<void>;
  };
  /** Current messages in the chat store (used by /export). */
  getMessages?: () => Message[];
  /** Current session ID (used by /export). */
  getSessionId?: () => string | null;
    /** Set the active DRAFT ("new-*") tab's locally-held permission mode. A
     *  draft has no server session yet, so /yolo and /sandbox can't PUT an
     *  override; the pick rides with the first message instead. No-op for a
     *  real session (the command writes the scoped override directly). */
    setDraftPermissionMode?: (mode: string) => void;
  /** SSH/WSL host for the current session's project (undefined for local). */
  host?: string;
  /** Registered project root for the current tab. Threaded into the
   *  repo/docs-scoped reads (/lsp, /mcp, /review, /docs) so a
   *  multi-project or remote tab reads ITS repo, not the server default. */
  projectPath?: string;
  /** Append an assistant message to THIS tab's transcript after the command
   *  handler has already returned. Used by /tools <name>, whose install runs
   *  in the background (package managers can take minutes) — the handler
   *  returns a "started" notice and this delivers the outcome. */
  notify?: (content: string) => void;
}

/** Dispatch a slash command to the appropriate handler. */
export async function dispatchCommand(
  cmd: string,
  ctx: CommandContext,
): Promise<CommandResult> {
  const trimmed = cmd.trim();
  const spaceIdx = trimmed.indexOf(" ");
  const commandName = spaceIdx >= 0 ? trimmed.slice(0, spaceIdx) : trimmed;
  const args = spaceIdx >= 0 ? trimmed.slice(spaceIdx + 1).trim() : "";

  switch (commandName) {
    // ── Frontend-only: return handled without async work ──
    case "/help":
      return { handled: true, messages: [helpMessage()] };

    // ── Frontend-handled with API calls ──
    case "/session":
    case "/sessions":
    case "/resume":
      return handleSession(args, ctx);

    case "/ocr":
      return handleOcr(args, ctx);

    case "/computer":
      return handleComputer(args, ctx);

    // ── Session export (server-side) ──
    case "/export":
      return handleExport(ctx);

    case "/export-claude":
      return handleExportClaude(ctx);

    // ── Session title ──
    case "/title":
      return handleTitle(args, ctx);

    case "/reset-id":
      return handleResetId(ctx);


    // ── File edit history ──
    case "/undo":
      return handleUndo(ctx);

    case "/redo":
      return handleRedo(ctx);

    // ── Usage / init ──
    case "/usage":
      return handleUsage(args, ctx);

    case "/init":
      // Runs the same AGENTS.md analysis prompt the TUI does. Previously this
      // called POST /api/init, which only wrote a static stub file — so `/init`
      // on the web produced a placeholder where the TUI produced real content.
      return handleCommandContext("/init", args, ctx);

    // ── Permissions ──
    case "/permissions":
      return handlePermissions(ctx);
    case "/yolo":
      return handleYolo(args, ctx);

    case "/sandbox":
      return handleSandbox(args, ctx);

    // ── Agent selection ──
    case "/agent":
      return handleAgent(args, ctx);

    // ── Plugins ──
    case "/plugin":
    case "/plugins":
      return handlePlugin(args);

    // ── Frontend-handled via API ──
    case "/mask":
      return handleMask(args, ctx);

    case "/compact":
      return handleCompact(args, ctx);

    case "/recap":
      return handleRecap(args, ctx);

    case "/share":
      return handleShare(ctx);

    case "/btw":
    case "/by-the-way":
      return handleBtw(args, ctx);

    // ── Repo-analysis commands: server assembles the full prompt, client
    //    sends it verbatim through the normal chat pipeline (TUI parity).
    //    /standup and /changes are bundled skills now, so they ride the
    //    skill-as-slash path. ──
    case "/review":
    case "/learn":
    case "/doc-sync":
      return handleCommandContext(commandName, args, ctx);

    // ── Config/state parity commands (TUI parity) ──
    case "/max-step":
    case "/max-steps":
      return handleMaxStep(args, ctx);

    case "/effort":
      return handleEffort(args, ctx);

    case "/thinking":
      return handleThinking();

    case "/models":
    case "/model":
      return handleModels(args, ctx);

    case "/orchestrate":
      return handleOrchestrate(args);

    case "/goal":
      return handleGoal(args, ctx);

    case "/autocontinue":
      return handleAutoContinue(args, ctx);

    case "/mem":
      return handleMem(args, ctx);

    case "/paths":
      return handlePaths(ctx);

    case "/cd":
    case "/cwd":
      return handleCd(args, ctx);

    case "/add-dir":
    case "/add-dirs":
      return handleAddDir(args, ctx);

    case "/localmodel":
      return handleLocalModel(args, ctx);

    case "/discover":
      return handleDiscover(args, ctx);

    case "/login":
      return handleLogin(ctx);

    case "/logout":
    case "/sync-logout":
      return handleLogout(ctx);

    case "/mcp-auth":
      return handleMcpAuth(args, ctx);

    case "/docs":
    case "/doc-mode":
      return handleDocs(args, ctx);

    case "/commands":
      return { handled: true, messages: [helpMessage()] };

    case "/ban":
      return handleBan(args, ctx);

    case "/allow":
      return handleAllow(args, ctx);

    case "/image":
      return handleImage(args, ctx);

    case "/upload":
    case "/uploads":
      return handleUpload(args, ctx);

    case "/connect":
      return handleConnect(args, ctx);

    // ── Token budget / LSP status (assistant message) ──
    case "/context":
      return handleContext(ctx);

    case "/lsp":
      return handleLsp(ctx);

    // ── Status lists (assistant message) ──
    case "/agents":
      return handleAgents(args, ctx);

    case "/skills":
      return handleSkills(ctx);

    case "/mcp":
      return handleMcp(args, ctx);

    case "/cron":
      return handleCron(args, ctx);

    case "/github":
      return handleGithub(args, ctx);

    // ── Config routing (model dialog tabs) ──
    case "/small-model":
      return handleSmallModel(ctx);

    case "/advisor":
      return handleAdvisor(args, ctx);

    // ── Harness identity (TUI /fake-agent parity) ──
    case "/fake-agent":
      return handleFakeAgent(args, ctx);

    // ── Purpose-model overrides (TUI /explorer-model, /context-model parity) ──
    case "/explorer-model":
      return handlePurposeModel("explorer", args, ctx);
    case "/context-model":
      return handlePurposeModel("context", args, ctx);

    // ── Editor config (TUI /editor, /editor-mode parity) ──
    case "/editor":
      return handleEditor(args, ctx);
    case "/editor-mode":
      return handleEditorMode(args, ctx);

    // ── Theme picker (TUI /themes parity) ──
    case "/themes":
    case "/theme":
      return handleThemes(args, ctx);

    // ── In-chat find bar (TUI /search, /find parity) ──
    case "/search":
      return handleSearch(args);
    case "/find":
      return handleSearch(args);

    // ── TUI-only commands: answer with a pointer instead of falling through
    //    to the LLM (which turned e.g. `/fake-agent status` into a model turn). ──
    case "/ide":
      return handleTuiOnly("/ide", "The live VS Code (Claude Code extension) context bridge runs in the TUI. The web UI uses editor tabs + the context chip instead.");
    case "/secret":
      return handleSecretHelp(args, ctx);
    case "/tools":
    case "/tool":
      return handleTools(args, ctx);
    case "/sidebar":
      return handleTuiOnly("/sidebar", "The web UI sidebar is toggled with the button in the app header (or the mobile menu button).");
    case "/details":
      return handleTuiOnly("/details", "The web/desktop chat always renders tool execution details inline — there is no separate toggle.");
    case "/sound":
      return handleTuiOnly("/sound", "Alert sounds are configured in Settings > Terminal (enable toggle + optional custom sound).");
    case "/rc":
      return handleTuiOnly("/rc", "This IS the remote-control web UI. `/rc` starts it from the TUI; there is nothing to start from here.");
    case "/exit":
    case "/quit":
    case "/q":
      return handleTuiOnly("/exit", "Close this session's tab with the tab bar's X (the app stays open).");

    // ── Fall through to LLM (the agent may interpret them) ──
    default:
      return { handled: false };
  }
}

// ─── Individual handlers ───────────────────────────────────────────────────

async function handleSession(
  args: string,
  ctx: CommandContext,
): Promise<CommandResult> {
  const parts = args.split(/\s+/);
  const sub = parts[0]?.toLowerCase();

  // /session load <id>
  if (sub === "load" && parts[1]) {
    try {
      const session = await ctx.api.getSession(parts[1], undefined, ctx.host);
      const message: Message = {
        role: "assistant",
        content: `Loaded session **${session.title || parts[1]}**.`,
      };
      return {
        handled: true,
        messages: [message],
        sessionId: parts[1],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error loading session:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  // /session list (or bare /session)
  try {
    const sessions = await ctx.api.listSessions(ctx.host);
    if (sessions.length === 0) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: "No sessions yet. Start a new conversation to create one.",
        }],
      };
    }
    const lines = sessions.map(
      (s) => `- \`${s.id}\` — ${s.title || "(untitled)"}`,
    );
    const preview = sessions.length > 20
      ? `Showing latest 20 of ${sessions.length} sessions:\n${lines.slice(0, 20).join("\n")}`
      : lines.join("\n");
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `## Sessions\n\n${preview}\n\nUse \`/session load <id>\` to open a session.`,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**Error listing sessions:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

async function handleOcr(
  args: string,
  ctx: CommandContext,
): Promise<CommandResult> {
  const trimmed = args.trim();
  const spaceIdx = trimmed.indexOf(" ");
  const sub = (spaceIdx >= 0 ? trimmed.slice(0, spaceIdx) : trimmed).toLowerCase();
  const rest = spaceIdx >= 0 ? trimmed.slice(spaceIdx + 1).trim() : "";

  if (sub === "" || sub === "status") {
    try {
      const cfg = await ctx.api.getOcrConfig();
      const backend = cfg.backend || "openai-compat";
      const modelName = backend === "paddle"
        ? cfg.paddle.variant
        : cfg.openai.model;
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**OCR status:** ${cfg.enabled ? "✅ enabled" : "❌ disabled"}\n**Backend:** ${backend}\n**Model:** ${modelName || "(not set)"}`,
        }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error fetching OCR status:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  if (sub === "on" || sub === "enable" || sub === "true" || sub === "yes") {
    try {
      const cfg = await ctx.api.getOcrConfig();
      cfg.enabled = true;
      await ctx.api.setOcrConfig(cfg);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "OCR: **enabled.**" }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error enabling OCR:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  if (sub === "off" || sub === "disable" || sub === "false" || sub === "no") {
    try {
      const cfg = await ctx.api.getOcrConfig();
      cfg.enabled = false;
      await ctx.api.setOcrConfig(cfg);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "OCR: **disabled.**" }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error disabling OCR:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  // /ocr model [backend/model | modelName]
  if (sub === "model") {
    const modelArg = rest;
    if (!modelArg) {
      // No arg — show available models
      try {
        const modelsResp = await ctx.api.getOcrModels();
        const lines: string[] = ["**Available OCR models:**"];
        for (const be of modelsResp.backends) {
          lines.push(`\n**${be.name}**`);
          if (be.error) {
            lines.push(`  ⚠️ unavailable: ${be.error}`);
            continue;
          }
          if (be.models.length === 0) {
            lines.push("  _(no models)_");
            continue;
          }
          for (const m of be.models) {
            lines.push(`  • \`${m}\``);
          }
        }
        lines.push("\nUse \`/ocr model <backend>/<name>\` to select one.");
        return { handled: true, messages: [{ role: "assistant", content: lines.join("\n") }] };
      } catch {
        return { handled: true, messages: [{ role: "assistant", content: "Could not fetch OCR models. Is the backend running?" }] };
      }
    }

    // Parse "backend/model" format
    let backend = "openai-compat";
    let modelName = modelArg;
    if (modelArg.includes("/")) {
      const parts = modelArg.split("/", 2);
      backend = parts[0];
      modelName = parts[1];
    }

    try {
      const cfg = await ctx.api.getOcrConfig();
      cfg.backend = backend as "openai-compat" | "paddle" | "lmstudio";
      if (backend === "paddle") {
        cfg.paddle.variant = modelName;
      } else {
        cfg.openai.model = modelName;
      }
      await ctx.api.setOcrConfig(cfg);
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `OCR model set to **${backend}/${modelName}**.`,
        }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error setting OCR model:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: "Usage: \`/ocr [status\\|enable\\|disable\\|model [<backend>/]<name>]\`",
    }],
  };
}

async function handleComputer(
  args: string,
  ctx: CommandContext,
): Promise<CommandResult> {
  const subcommand = args.trim().toLowerCase() || "status";

  if (subcommand === "status") {
    try {
      const cfg = await ctx.api.getComputerUseConfig();
      return {
        handled: true,
        messages: [{ role: "assistant", content: cfg.status_lines.join("\n") }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error reading computer-use status:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  if (subcommand === "enable" || subcommand === "disable") {
    try {
      const enabled = subcommand === "enable";
      await ctx.api.setComputerUseConfig(enabled);
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `Computer use: ${enabled ? "enabled" : "disabled"}. Takes effect in new sessions.`,
        }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error updating computer use:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: "Usage: `/computer [status|enable|disable]`",
    }],
  };
}

async function handleExport(ctx: CommandContext): Promise<CommandResult> {
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return emptySessionExport();
  }

  try {
    const markdown = await api.exportSessionMarkdown(sessionId, ctx.host);
    const filename = `ocode_export_${sessionId}.md`;
    return {
      handled: true,
      messages: [{ role: "assistant", content: `Exported session to \`${filename}\`` }],
      download: {
        filename,
        content: markdown,
        mimeType: "text/markdown;charset=utf-8",
      },
    };
  } catch (err) {
    return errorMessage("Export failed", err);
  }
}

async function handleExportClaude(ctx: CommandContext): Promise<CommandResult> {
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return emptySessionExport();
  }

  try {
    const { path } = await api.exportClaudeSession(sessionId, ctx.host);
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `Appended session to Claude history:\n\`${path}\``,
      }],
    };
  } catch (err) {
    return errorMessage("Claude export failed", err);
  }
}

async function handleResetId(ctx: CommandContext): Promise<CommandResult> {
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "No active session to reset — send a message first." }],
    };
  }
  const reset = ctx.api.resetSessionId ?? ((id: string, host?: string) => api.resetSessionId(id, host));
  try {
    const res = await reset(sessionId, ctx.host);
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `Reset session id: \`${res.old_id}\` → \`${res.new_id}\`\n\nThe conversation is unchanged; the provider will treat it as a new chat.`,
      }],

      rekeyTo: { oldId: res.old_id, newId: res.new_id },
    };
  } catch (err) {
    return errorMessage("Failed to reset session id", err);
  }
}

async function handleTitle(args: string, ctx: CommandContext): Promise<CommandResult> {

  const title = args.trim();
  if (!title) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: "Usage: `/title <text>` — set a title for the current session.",
      }],
    };
  }

  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "No active session to title." }],
    };
  }

  try {
    await api.setSessionTitle(sessionId, title, ctx.host);
    return {
      handled: true,
      messages: [{ role: "assistant", content: `Session title set to **${title}**.` }],
      title,
    };
  } catch (err) {
    return errorMessage("Failed to set title", err);
  }
}

async function handleUndo(ctx: CommandContext): Promise<CommandResult> {
  try {
    const res = await api.undoFileChange(activeSessionId(ctx), ctx.host);
    return {
      handled: true,
      messages: [{ role: "assistant", content: `Undid last change to \`${res.path}\`.` }],
    };
  } catch (err) {
    return errorMessage("Undo failed", err);
  }
}

async function handleRedo(ctx: CommandContext): Promise<CommandResult> {
  try {
    const res = await api.redoFileChange(activeSessionId(ctx), ctx.host);
    return {
      handled: true,
      messages: [{ role: "assistant", content: `Redid change to \`${res.path}\`.` }],
    };
  } catch (err) {
    return errorMessage("Redo failed", err);
  }
}

async function handleUsage(args: string, ctx: CommandContext): Promise<CommandResult> {
  const range = args.trim() || undefined;
  try {
    const summary = await api.getUsage(range, activeSessionId(ctx), ctx.host);
    return {
      handled: true,
      messages: [{ role: "assistant", content: formatUsage(summary) }],
    };
  } catch (err) {
    return errorMessage("Failed to fetch usage", err);
  }
}

async function handlePermissions(ctx: CommandContext): Promise<CommandResult> {
  try {
    const p = await api.getPermissions(activeSessionId(ctx), ctx.host);
    return {
      handled: true,
      messages: [{ role: "assistant", content: formatPermissions(p) }],
    };
  } catch (err) {
    return errorMessage("Failed to fetch permissions", err);
  }
}

async function handleYolo(args: string, ctx: CommandContext): Promise<CommandResult> {
  const sub = args.trim().toLowerCase();
  const sessionId = activeSessionId(ctx);

  try {
    if (sub === "" || sub === "status") {
      const { yolo } = await api.getYolo(sessionId, ctx.host);
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**YOLO mode:** ${yolo ? "on (tools auto-approved)" : "off"}`,
        }],
      };
    }
    if (sub === "on" || sub === "enable" || sub === "true") {
      if (!sessionId) {
        ctx.setDraftPermissionMode?.("yolo");
        return {
          handled: true,
          messages: [{ role: "assistant", content: "YOLO mode: **on** — applies to this new chat once you send a message." }],
        };
      }
      await api.setYolo(true, sessionId, ctx.host);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "YOLO mode: **on** — tools are auto-approved for this chat." }],
      };
    }
    if (sub === "off" || sub === "disable" || sub === "false") {
      if (!sessionId) {
        ctx.setDraftPermissionMode?.("normal");
        return {
          handled: true,
          messages: [{ role: "assistant", content: "YOLO mode: **off** for this new chat." }],
        };
      }
      await api.setYolo(false, sessionId, ctx.host);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "YOLO mode: **off** for this chat." }],
      };
    }
    return {
      handled: true,
      messages: [{ role: "assistant", content: "Usage: `/yolo [on\\|off\\|status]`" }],
    };
  } catch (err) {
    return errorMessage("YOLO command failed", err);
  }
}

async function handleSandbox(args: string, ctx: CommandContext): Promise<CommandResult> {
  const sub = args.trim().toLowerCase();
  const sessionId = activeSessionId(ctx);

  try {
    if (sub === "" || sub === "status") {
      const perm = await api.getPermissions(sessionId, ctx.host);
      const behavior = perm.effective_behavior;
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content:
            `**Sandbox mode:** ${perm.mode === "sandbox" ? "**on**" : "off"}` +
            (behavior && perm.mode === "sandbox" ? ` (${behavior})` : ""),
        }],
      };
    }
    if (sub === "on" || sub === "enable" || sub === "true") {
      if (!sessionId) {
        ctx.setDraftPermissionMode?.("sandbox");
        return {
          handled: true,
          messages: [{ role: "assistant", content: "Sandbox mode: **on** — applies to this new chat once you send a message." }],
        };
      }
      await api.setPermissionMode("sandbox", sessionId, ctx.host);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "Sandbox mode: **on** — filesystem writes are OS-confined to writable roots." }],
      };
    }
    if (sub === "off" || sub === "disable" || sub === "false") {
      if (!sessionId) {
        ctx.setDraftPermissionMode?.("normal");
        return {
          handled: true,
          messages: [{ role: "assistant", content: "Sandbox mode: **off** for this new chat." }],
        };
      }
      await api.setPermissionMode("normal", sessionId, ctx.host);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "Sandbox mode: **off** (back to normal)." }],
      };
    }
    return {
      handled: true,
      messages: [{ role: "assistant", content: "Usage: `/sandbox [on\\|off\\|status]`" }],
    };
  } catch (err) {
    return errorMessage("Sandbox command failed", err);
  }
}

async function handleAgent(args: string, ctx: CommandContext): Promise<CommandResult> {
  const name = args.trim();
  try {
    if (!name) {
      const agents = await api.listAgents(ctx.host);
      const lines = agents
        .slice()
        .sort((a, b) => a.name.localeCompare(b.name))
        .map((a) => `- **${a.name}** — ${a.description || "(no description)"}`);
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `## Agents\n\n${lines.join("\n")}\n\nUse \`/agent <name>\` to switch.`,
        }],
      };
    }

    const sessionId = activeSessionId(ctx);
    const res = await api.setAgent(name, sessionId, ctx.host);
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `Switched to agent **${res.name}** — ${res.description || ""}`.trim(),
      }],
    };
  } catch (err) {
    return errorMessage("Agent command failed", err);
  }
}

async function handlePlugin(args: string): Promise<CommandResult> {
  const trimmed = args.trim();
  const spaceIdx = trimmed.indexOf(" ");
  const sub = (spaceIdx >= 0 ? trimmed.slice(0, spaceIdx) : trimmed).toLowerCase();
  const rest = spaceIdx >= 0 ? trimmed.slice(spaceIdx + 1).trim() : "";

  try {
    if (sub === "" || sub === "list") {
      const [plugins, enabled] = await Promise.all([
        api.listPlugins(),
        api.getPluginsEnabledConfig(),
      ]);
      const builtinLines = [
        `- **ast** ${enabled.ast ? "✅" : "❌"} — ast-grep structural search/rewrite`,
      ];
      const installedLines = plugins.map(
        (p) => `- **${p.name}** ${p.enabled ? "✅" : "❌"} — ${p.description || p.source || "(no description)"}`,
      );
      const installedSection =
        plugins.length === 0
          ? "\n\n_No installed plugins — use `/plugin install <source>` to add one._"
          : `\n\n**Installed plugins:**\n${installedLines.join("\n")}`;
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `## Plugins\n\n**Builtin plugins:**\n${builtinLines.join("\n")}${installedSection}\n\n\`/plugin enable\\|disable <name>\`, \`/plugin install <source>\` (or \`/plugin install @tanstack/intent\` for its skills), \`/plugin remove <name>\``,
        }],
      };
    }

    if ((sub === "enable" || sub === "disable") && rest) {
      // Builtin ast is gated via plugins-enabled config, not external_plugins.
      if (rest.toLowerCase() === "ast") {
        await api.setPluginsEnabledConfig(sub === "enable");
        return {
          handled: true,
          messages: [{ role: "assistant", content: `Plugin **ast**: ${sub === "enable" ? "enabled" : "disabled"}.` }],
        };
      }
      const res = await api.setPluginEnabled(rest, sub === "enable");
      return {
        handled: true,
        messages: [{ role: "assistant", content: `Plugin **${res.name}**: ${res.status}.` }],
      };
    }

    if (sub === "install" && rest) {
      if (rest === INTENT_PACKAGE_NAME) {
        return { handled: true, openIntentSkillsDialog: true };
      }
      const res = await api.installPlugin(rest);
      if ("skill" in res) {
        return {
          handled: true,
          messages: [{ role: "assistant", content: `Bundled skill **${res.skill}**: ${res.report}.` }],
        };
      }
      return {
        handled: true,
        messages: [{ role: "assistant", content: `Installed plugin **${res.name}** from \`${res.source}\`.` }],
      };
    }

    if (sub === "remove" && rest) {
      await api.removePlugin(rest);
      return {
        handled: true,
        messages: [{ role: "assistant", content: `Removed plugin **${rest}**.` }],
      };
    }

    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: "Usage: `/plugin [list\\|enable <name>\\|disable <name>\\|install <source\\|@tanstack/intent>\\|remove <name>]`",
      }],
    };
  } catch (err) {
    return errorMessage("Plugin command failed", err);
  }
}

// ─── Rendering helpers ───────────────────────────────────────────────────────

function errorMessage(prefix: string, err: unknown): CommandResult {
  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: `**${prefix}:** ${err instanceof Error ? err.message : String(err)}`,
    }],
  };
}

// cacheRate returns the cache hit rate as a percentage of (prompt + cache
// read) tokens, i.e. how much of the input context was served from cache
// rather than sent fresh.
function cacheRate(promptTokens: number, cacheReadTokens: number): string {
  const denom = promptTokens + cacheReadTokens;
  if (denom <= 0) return "0.0%";
  return `${((cacheReadTokens / denom) * 100).toFixed(1)}%`;
}

function formatUsage(s: UsageSummary): string {
  const lines: string[] = ["## Token Usage"];
  lines.push("");
  lines.push(`**Requests:** ${s.total_requests.toLocaleString()}  `);
  lines.push(`**Total tokens:** ${s.total_tokens.toLocaleString()}  `);
  lines.push(
    `**Cache rate:** ${cacheRate(s.total_prompt_tokens, s.total_cache_read_tokens)}  `,
  );
  lines.push(`**Spend:** $${s.total_spend.toFixed(4)}`);
  lines.push("");

  if (s.by_model.length > 0) {
    lines.push("| Model | Requests | Prompt | Completion | Cache read | Cache % | Total | Spend |");
    lines.push("|---|--:|--:|--:|--:|--:|--:|--:|");
    for (const m of s.by_model) {
      lines.push(
        `| ${m.model} | ${m.request_count.toLocaleString()} | ${m.prompt_tokens.toLocaleString()} | ${m.completion_tokens.toLocaleString()} | ${m.cache_read_tokens.toLocaleString()} | ${cacheRate(m.prompt_tokens, m.cache_read_tokens)} | ${m.total_tokens.toLocaleString()} | $${m.spend.toFixed(4)} |`,
      );
    }
  }
  return lines.join("\n");
}

function formatPermissions(p: PermissionsResponse): string {
  const lines: string[] = ["## Permissions"];
  lines.push("");
  lines.push(`**Mode:** ${p.mode}  `);
  lines.push(`**Auto-allow:** ${p.auto_allow ? "on" : "off"}`);
  lines.push("");

  if (p.rules.length > 0) {
    lines.push("**Tool rules**");
    lines.push("");
    lines.push("| Tool | Level |");
    lines.push("|---|---|");
    for (const r of p.rules) {
      lines.push(`| \`${r.tool}\` | ${r.level} |`);
    }
    lines.push("");
  }

  if (p.bash_rules.length > 0) {
    lines.push("**Bash prefix rules**");
    lines.push("");
    lines.push("| Prefix | Level |");
    lines.push("|---|---|");
    for (const r of p.bash_rules) {
      lines.push(`| \`${r.tool}\` | ${r.level} |`);
    }
  }

  if (p.rules.length === 0 && p.bash_rules.length === 0) {
    lines.push("_No explicit rules configured._");
  }
  return lines.join("\n");
}

async function handleMask(args: string, ctx: CommandContext): Promise<CommandResult> {
  const sub = args.toLowerCase();

  if (sub === "" || sub === "status") {
    try {
      const mask = await ctx.api.getMaskConfig();
      const modeDesc = mask.mode === "full" ? "full (scans every message)" : "lenient (scans on keyword match)";
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Secret redaction:** ${mask.enabled ? "✅ enabled" : "❌ disabled"}\n**Mode:** ${modeDesc}\n**Tier-2 model:** ${mask.model || "(not set)"}`,
        }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error fetching mask status:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  if (sub === "on" || sub === "enable" || sub === "true" || sub === "yes") {
    try {
      await ctx.api.setMaskEnabled(true);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "Secret redaction: **enabled.**" }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error enabling redaction:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  if (sub === "off" || sub === "disable" || sub === "false" || sub === "no") {
    try {
      await ctx.api.setMaskEnabled(false);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "Secret redaction: **disabled.**" }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error disabling redaction:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  if (sub.startsWith("mode ")) {
    const mode = sub.slice(5).trim();
    if (mode === "lenient" || mode === "full") {
      try {
        await ctx.api.setMaskMode(mode);
        return {
          handled: true,
          messages: [{ role: "assistant", content: `Scan mode set to **${mode}**.` }],
        };
      } catch (err) {
        return {
          handled: true,
          messages: [{
            role: "assistant",
            content: `**Error setting mode:** ${err instanceof Error ? err.message : String(err)}`,
          }],
        };
      }
    }
  }

  if (sub.startsWith("model ")) {
    const modelName = sub.slice(6).trim();
    if (modelName) {
      try {
        await ctx.api.setMaskModel(modelName);
        return {
          handled: true,
          messages: [{ role: "assistant", content: `Tier-2 model set to **${modelName}**.` }],
        };
      } catch (err) {
        return {
          handled: true,
          messages: [{
            role: "assistant",
            content: `**Error setting model:** ${err instanceof Error ? err.message : String(err)}`,
          }],
        };
      }
    }
  }

  if (sub === "mode") {
    try {
      const mask = await ctx.api.getMaskConfig();
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `Current mode: **${mask.mode}**\n\n• \`lenient\` — LLM scans only when input contains a sensitive keyword or value pattern\n• \`full\` — LLM scans every message`,
        }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `**Error fetching mask config:** ${err instanceof Error ? err.message : String(err)}`,
        }],
      };
    }
  }

  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: "Usage: `/mask [status\\|on\\|off\\|mode [lenient\\|full]\\|model <name>]`",
    }],
  };
}

async function handleCompact(args: string, ctx: CommandContext): Promise<CommandResult> {
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "No active session to compact." }],
    };
  }

  // Synchronous state change closes the submission race before the API awaits.
  if (getCompactionState(sessionId)?.status === "active") return { handled: true };
  markLocalCompactionStart(sessionId);
  try {
    // Optional focus steers the summary (TUI `/compact <focus>`); an empty
    // focus is the plain compaction the no-arg form has always done.
    const result = await ctx.api.compactSession(sessionId, ctx.host, args.trim() || undefined);
    if (result?.cancelled) {
      // The user (the bar's Cancel button, or Stop) interrupted the pass. The
      // transcript is untouched and there is no summary notice to report it, so
      // say so — otherwise the bar just vanishes as if the pass had finished.
      markLocalCompactionEnd(sessionId);
      clearCompaction(sessionId);
      return {
        handled: true,
        messages: [{ role: "assistant", content: "Compaction cancelled — the conversation was left unchanged." }],
      };
    }
    // Completion is reported by the persisted compaction-summary notice now
    // rendered inline in the transcript, so drop the composer bottom bar
    // instead of retaining a "Compacted: X → Y" banner until dismissed.
    markLocalCompactionEnd(sessionId);
    clearCompaction(sessionId);
    return { handled: true };
  } catch (err) {
    markLocalCompactionEnd(sessionId);
    const message = err instanceof Error ? err.message : String(err);
    setCompactionState(sessionId, { status: "error", error: message });
    reportActionError(err, "Compact conversation");
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**Compaction failed:** ${message}`,
      }],
    };
  }
}

async function handleRecap(args: string, ctx: CommandContext): Promise<CommandResult> {
  const parts = args.trim().split(/\s+/).filter(Boolean);
  const sub = parts[0]?.toLowerCase();

  // ── Config subcommands (TUI parity: /recap status|enable|disable|model) ──
  // These MUST be checked before the default "run a recap" branch: a bare
  // `handleRecap` ignoring its args would spend an LLM call on `/recap status`.
  if (sub === "status" || sub === "enable" || sub === "on" || sub === "disable" || sub === "off") {
    if (!ctx.api.getRecapConfig || !ctx.api.setRecapConfig) return unsupported("/recap");
    try {
      const cur = await ctx.api.getRecapConfig(ctx.host);
      if (sub === "status") {
        const model = cur.recap_model
          ? `\`${cur.recap_model}\``
          : "(not set — will use small model, then main model)";
        return ok(
          [
            "## Recap Status",
            "",
            `- **Model:** ${model}`,
            `- **Auto-recap:** ${cur.recap_model_enabled ? "● enabled" : "○ disabled"}`,
            `- **Timeout:** ${cur.recap_timeout_seconds}s`,
            "",
            "Usage: `/recap [status|enable|disable|model <id>|auto]`",
          ].join("\n"),
        );
      }
      const enabled = sub === "enable" || sub === "on";
      await ctx.api.setRecapConfig(cur.recap_model, enabled, cur.recap_timeout_seconds, ctx.host);
      return ok(`**Recap model:** ${enabled ? "enabled" : "disabled"}.`);
    } catch (err) {
      return fail("/recap", err);
    }
  }

  if (sub === "auto") {
    // Top-level `auto` is advertised in the usage string below and must clear
    // the model, exactly like `model auto`. Falling through to the default
    // branch would spend an LLM call on a config command (the same class of
    // bug as `/recap status` used to be).
    if (!ctx.api.getRecapConfig || !ctx.api.setRecapConfig) return unsupported("/recap");
    try {
      const cur = await ctx.api.getRecapConfig(ctx.host);
      await ctx.api.setRecapConfig("", cur.recap_model_enabled, cur.recap_timeout_seconds, ctx.host);
      return ok("**Recap model** cleared — falling back to the small model, then the main model.");
    } catch (err) {
      return fail("/recap", err);
    }
  }

  if (sub === "model") {
    if (!ctx.api.getRecapConfig || !ctx.api.setRecapConfig) return unsupported("/recap");
    const target = parts.slice(1).join(" ").trim();
    if (!target) {
      // No-arg mirrors the TUI's recap-model picker; App opens the dialog.
      return { handled: true, openModelPicker: true, modelPickerPurpose: "recap" };
    }
    try {
      const cur = await ctx.api.getRecapConfig(ctx.host);
      const model = target.toLowerCase() === "auto" ? "" : target;
      await ctx.api.setRecapConfig(model, cur.recap_model_enabled, cur.recap_timeout_seconds, ctx.host);
      return ok(
        model
          ? `**Recap model:** \`${model}\`.`
          : "**Recap model** cleared — falling back to the small model, then the main model.",
      );
    } catch (err) {
      return fail("/recap", err);
    }
  }

  // ── Default: run a recap now ──
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "No active session to recap." }],
    };
  }

  try {
    const result = await ctx.api.recapSession(sessionId, ctx.host);
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `## Recap\n\n${result.recap}`,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**Recap failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

async function handleShare(ctx: CommandContext): Promise<CommandResult> {
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "No active session to share." }],
    };
  }

  try {
    const result = await ctx.api.shareSession(sessionId, ctx.host);
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: result.markdown,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**Share failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}


async function handleBtw(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!args) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: "Usage: `/btw <message>` — add a quick aside to the conversation.",
      }],
    };
  }

  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "No active session to add a note to." }],
    };
  }

  try {
    await ctx.api.btwSession(sessionId, args, ctx.host);
    // The server starts an independent side query; the answer streams into the
    // docked panel via the `btw` bus event. Nothing is recorded in the
    // transcript, so no assistant message is returned.
    return {
      handled: true,
      btw: { sessionId, question: args, host: ctx.host },
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**BTW failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── Repo-analysis commands (/review, /learn, ...) ──────────────────

/**
 * Server-side prompt assembly. The server gathers the same repo context the
 * TUI uses and returns the full LLM prompt; the client sends it verbatim
 * through the normal send path so the web behaves exactly like the TUI
 * /review.
 */
async function handleCommandContext(
  commandName: string,
  args: string,
  ctx: CommandContext,
): Promise<CommandResult> {
  const name = commandName.slice(1); // strip leading "/"
  try {
    const { prompt } = await ctx.api.getCommandContext(name, args || undefined, ctx.projectPath, ctx.host);
    return { handled: true, prompt };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**${commandName} failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── Slash-command parity handlers (TUI parity for web/desktop) ───────────

/** errText normalizes an unknown thrown value into a display string. */
function errText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/** unsupported builds the standard "method missing" guard result. */
function unsupported(what: string): CommandResult {
  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: `**${what}** is not available — the server does not expose the required endpoint (is ocode up to date?).`,
    }],
  };
}

const EFFORT_LEVELS: Record<string, number> = {
  off: 0, none: 0, "0": 0,
  low: 1024, "1024": 1024,
  med: 8000, medium: 8000, "8000": 8000,
  high: 16000, "16000": 16000,
  xhigh: 32000, "32000": 32000,
  max: 65536, "65536": 65536,
};

// ─── /max-step [n] — per-turn step cap ─────────────────────────────────────

async function handleMaxStep(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getLimitsConfig || !ctx.api.setLimitsConfig) return unsupported("/max-step");
  try {
    const cur = await ctx.api.getLimitsConfig();
    const trimmed = args.trim();
    if (!trimmed) {
      return ok(`**Max steps:** ${cur.max_steps === 0 ? "unlimited (hard cap applies)" : cur.max_steps}\n\nUse \`/max-step <n>\` to change it (0 = unlimited).`);
    }
    const n = Number.parseInt(trimmed, 10);
    if (!Number.isFinite(n) || n < 0) {
      return ok("Usage: `/max-step <n>` where n is a non-negative integer (0 = unlimited).");
    }
    await ctx.api.setLimitsConfig({ ...cur, max_steps: n });
    return ok(`**Max steps:** set to ${n === 0 ? "unlimited (hard cap applies)" : n}.`);
  } catch (err) {
    return fail("/max-step", err);
  }
}

// ─── /effort [level] — reasoning effort ────────────────────────────────────

async function handleEffort(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getThinkingBudget || !ctx.api.setThinkingBudget) return unsupported("/effort");
  try {
    const cur = await ctx.api.getThinkingBudget(ctx.host);
    const key = args.trim().toLowerCase();
    if (!key) {
      return ok([
        `**Reasoning effort:** ${cur.budget === 0 ? "off" : cur.level} (${cur.budget.toLocaleString()} tokens)`,
        "",
        `Levels: ${cur.levels.map((l) => `\`${l.level}\``).join(" · ")}`,
        "Example: `/effort high`",
      ].join("\n"));
    }
    const known = cur.levels.find((l) => l.level === key || String(l.budget) === key);
    if (!known && !(key in EFFORT_LEVELS)) {
      return ok(`Unknown level \`${key}\`. Use ${cur.levels.map((l) => l.level).join(" | ")}.`);
    }
    const level = known?.level ?? key;
    const r = await ctx.api.setThinkingBudget(level, ctx.host);
    const budget = (r as { budget?: number })?.budget ?? EFFORT_LEVELS[level] ?? 0;
    return ok(`**Reasoning effort:** ${budget === 0 ? "off" : level} (${budget.toLocaleString()} tokens).`);
  } catch (err) {
    return fail("/effort", err);
  }
}

// ─── /thinking — visibility note ───────────────────────────────────────────

function handleThinking(): CommandResult {
  return ok("Web/desktop always renders thinking blocks as they stream in — there is no separate toggle. Use `/effort` to control how much thinking budget the model gets.");
}

// ─── /models [name] — model switch ─────────────────────────────────────────

async function handleModels(args: string, ctx: CommandContext): Promise<CommandResult> {
  const name = args.trim();
  if (!name) {
    // No-arg mirrors the TUI's model picker; on web that is the header dialog.
    return { handled: true, openModelPicker: true };
  }
  if (!ctx.api.setConfigModel) return unsupported("/models");
  try {
    // Resolve a display name / partial id to the canonical provider-prefixed id
    // the server validates: ModelInfo.name IS that id, while ModelInfo.model is
    // the bare model name and would 400 ("no provider prefix").
    let modelId = name;
    if (ctx.api.listModels) {
      const models = await ctx.api.listModels(ctx.host);
      const match = models.find(
        (m) =>
          m.model.toLowerCase() === name.toLowerCase() ||
          m.name.toLowerCase() === name.toLowerCase() ||
          (m.display_name ?? "").toLowerCase() === name.toLowerCase(),
      );
      if (!match && models.length > 0) {
        const suggestions = models
          .filter(
            (m) =>
              m.model.toLowerCase().includes(name.toLowerCase()) ||
              m.name.toLowerCase().includes(name.toLowerCase()) ||
              (m.display_name ?? "").toLowerCase().includes(name.toLowerCase()),
          )
          .slice(0, 8)
          .map((m) => `\`${m.name}\``);
        return ok(
          suggestions.length > 0
            ? `No exact model \`${name}\`. Did you mean:\n${suggestions.join("\n")}`
            : `No model matching \`${name}\` found (${models.length} known models).`,
        );
      }
      if (match) modelId = match.name;
    }
    // A real chat scopes the pick to itself, exactly like the sidebar picker.
    // Only a draft (`new-*`) tab or no tab at all moves the DEFAULT that new
    // chats start with — writing the global model from a live chat is what made
    // one chat's switch show up on every other chat.
    const sid = ctx.getSessionId?.() ?? null;
    if (sid && !sid.startsWith("new-") && ctx.api.setSessionModel) {
      await ctx.api.setSessionModel(sid, modelId, ctx.host);
      return ok(`**Model:** this chat now runs \`${modelId}\`.`);
    }
    await ctx.api.setConfigModel(modelId, ctx.host);
    return ok(`**Model:** new chats will start with \`${modelId}\`. Existing chats keep their own model.`);
  } catch (err) {
    return fail("/models", err);
  }
}

// ─── /orchestrate <text> — orchestrator dispatch ───────────────────────────

async function handleOrchestrate(args: string): Promise<CommandResult> {
  const goal = args.trim();
  if (!goal) {
    return ok("Usage: `/orchestrate <what to accomplish>` — dispatches the goal to the orchestrator agent (plan → implement → validate pipeline).");
  }
  // The TUI rewrites /orchestrate to an /orchestrator agent switch + turn. The web
  // send path cannot switch the session agent mid-tab today, so we frame the
  // goal as an explicit orchestrator-pipeline request to the active agent.
  const prompt = [
    "Act as the orchestrator agent running its full pipeline (plan, implement, validate, iterate) for the following goal.",
    "Dispatch sub-agents via the task tool as the orchestrator workflow prescribes, and verify completion independently before reporting.",
    "",
    `Goal: ${goal}`,
  ].join("\n");
  return { handled: true, prompt };
}

// ─── /autocontinue [on|off|status|model [name]] ────────────────────────────

async function handleAutoContinue(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getAutoContinue || !ctx.api.setAutoContinue) return unsupported("/autocontinue");
  try {
    const parts = args.trim().split(/\s+/).filter(Boolean);
    const sub = parts[0]?.toLowerCase();
    if (!sub || sub === "status") {
      const cur = await ctx.api.getAutoContinue(ctx.getSessionId?.() ?? undefined, ctx.host);
      const model = cur.model ? `\`${cur.model}\`` : "(none — StepLimitHit only)";
      return ok(`**Auto-continue:** ${cur.enabled ? "enabled" : "disabled"}\n**Judge model:** ${model}`);
    }
    if (["on", "true", "yes", "enable"].includes(sub)) {
      const r = await ctx.api.setAutoContinue({ enabled: true }, ctx.getSessionId?.() ?? undefined, ctx.host);
      return ok(`**Auto-continue:** enabled. Judge model: ${r.model ? `\`${r.model}\`` : "(none)"}`);
    }
    if (["off", "false", "no", "disable"].includes(sub)) {
      await ctx.api.setAutoContinue({ enabled: false }, ctx.getSessionId?.() ?? undefined, ctx.host);
      return ok("**Auto-continue:** disabled.");
    }
    if (sub === "model") {
      const target = parts.slice(1).join(" ").trim();
      if (!target) {
        // No-arg opens the interactive judge-model picker, mirroring the TUI's
        // `/autocontinue model` (handled by App's openModelDialog).
        return { handled: true, openModelPicker: true, modelPickerPurpose: "autocontinue" };
      }
      if (["auto", "none", "off"].includes(target.toLowerCase())) {
        const r = await ctx.api.setAutoContinue({ clear: true }, ctx.getSessionId?.() ?? undefined, ctx.host);
        return ok(`**Auto-continue judge model cleared** — falling back to StepLimitHit only. Enabled: ${r.enabled}.`);
      }
      const r = await ctx.api.setAutoContinue({ model: target }, ctx.getSessionId?.() ?? undefined, ctx.host);
      // Setting the judge model does not enable the feature; say so when the
      // gate is off so the user doesn't configure a judge and assume it fires.
      const gate = r.enabled ? "" : "\n**Auto-continue is still DISABLED** — run `/autocontinue on` to arm it.";
      return ok(`**Judge model:** \`${r.model}\`.${gate}`);
    }
    return ok("Usage: `/autocontinue [on|off|status|model [name]]`.");
  } catch (err) {
    return fail("/autocontinue", err);
  }
}

// ─── /goal [<condition> | clear | (none: status)] — session goal loop ─────

const GOAL_CLEAR_VERBS = ["clear", "stop", "off", "reset", "none", "cancel"];

async function handleGoal(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getSessionGoal || !ctx.api.setSessionGoal || !ctx.api.clearSessionGoal) return unsupported("/goal");
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return ok("No active session to set a goal on — send a message first.");
  }
  try {
    if (!args) {
      const goal = await ctx.api.getSessionGoal(sessionId, ctx.host);
      return ok(goal.status_text);
    }
    if (GOAL_CLEAR_VERBS.includes(args.toLowerCase())) {
      await ctx.api.clearSessionGoal(sessionId, ctx.host);
      return ok("Goal cleared.");
    }
    // Surrounding quotes are dropped so `/goal ""` is an empty condition
    // (usage, no request) rather than a PUT the server would refuse.
    const condition = args.replace(/^(["'])(.*)\1$/s, "$2").trim();
    if (!condition) {
      return ok("Usage: `/goal <condition>` — keep working until the condition is met. `/goal` shows status, `/goal clear` stops it.");
    }
    const goal = await ctx.api.setSessionGoal(sessionId, condition, ctx.host);
    // The kickoff prompt rides the normal send path so the first turn starts now.
    return { handled: true, prompt: goal.kickoff_prompt };
  } catch (err) {
    return fail("/goal", err);
  }
}

// ─── /mem [on|off|status|update ...] ───────────────────────────────────────

function renderMemStatus(s: import("../../api/types").MemoryStatusResponse): string {
  const scopeLine = (label: string, sc: { path: string; present: boolean; preview: string }) => {
    const state = !sc.present ? "**not created**" : sc.preview.trim() ? "present" : "**empty**";
    return `- **${label}:** ${sc.path} — ${state}`;
  };
  return [
    "## Memory Status",
    `- **Memory context:** ${s.enabled ? "enabled" : "disabled"}`,
    scopeLine("User preferences", s.scopes.user),
    scopeLine("Project memory", s.scopes.project),
    scopeLine("Global history", s.scopes.global),
    "",
    "`/mem update [user|project|global] [focus]` refreshes a scope with durable knowledge.",
  ].join("\n");
}

async function handleMem(args: string, ctx: CommandContext): Promise<CommandResult> {
  const parts = args.trim().split(/\s+/).filter(Boolean);
  const sub = parts[0]?.toLowerCase();
  if (!sub || sub === "status") {
    if (!ctx.api.getMemoryStatus) return unsupported("/mem status");
    try {
      return ok(renderMemStatus(await ctx.api.getMemoryStatus()));
    } catch (err) {
      return fail("/mem", err);
    }
  }
  if (sub === "on" || sub === "off") {
    if (!ctx.api.getFeaturesConfig || !ctx.api.setFeaturesConfig) return unsupported("/mem on|off");
    try {
      const cur = await ctx.api.getFeaturesConfig();
      await ctx.api.setFeaturesConfig(sub === "on", cur.doc_prompt_enabled);
      return ok(`**Memory context:** ${sub === "on" ? "enabled" : "disabled"}.`);
    } catch (err) {
      return fail("/mem", err);
    }
  }
  if (sub === "update") {
    // Same prompt path as the TUI: server builds the byte-identical prompt.
    return handleCommandContext("mem-update", parts.slice(1).join(" "), ctx);
  }
  return ok("Usage: `/mem [on|off|status|update [user|project|global] [focus]]`.");
}

// ─── /paths — path report ──────────────────────────────────────────────────

async function handlePaths(ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getPathsInfo) return unsupported("/paths");
  try {
    const info = await ctx.api.getPathsInfo();
    return ok(info.text);
  } catch (err) {
    return fail("/paths", err);
  }
}

// ─── /cd <path> — project root ─────────────────────────────────────────────

async function handleCd(args: string, ctx: CommandContext): Promise<CommandResult> {
  const path = args.trim();
  if (!path) {
    return ok("Usage: `/cd <path>` — adds the directory to projects and focuses it. Web sessions are per-project: open the project from the sidebar after adding.");
  }
  if (!ctx.api.addProject) return unsupported("/cd");
  try {
    await ctx.api.addProject(path);
    return ok(`Added **${path}** to projects. Open it from the sidebar to start sessions rooted there (web/desktop sessions follow their project root — no process \`chdir\`).`);
  } catch (err) {
    return fail("/cd", err);
  }
}

// ─── /add-dir [path] — extra allowed paths ─────────────────────────────────

async function handleAddDir(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getPathsConfig || !ctx.api.setPathsConfig) return unsupported("/add-dir");
  try {
    const cfg = await ctx.api.getPathsConfig();
    const add = args.trim();
    if (!add) {
      const lines = cfg.extra_allowed_paths.length
        ? cfg.extra_allowed_paths.map((p) => `- \`${p}\``)
        : ["(none)"];
      return ok([`**Extra allowed paths:**`, ...lines, "", "`/add-dir <path>` to add one."].join("\n"));
    }
    if (cfg.extra_allowed_paths.includes(add)) {
      return ok(`\`${add}\` is already in the extra allowed paths.`);
    }
    await ctx.api.setPathsConfig([...cfg.extra_allowed_paths, add], cfg.upload_dir);
    return ok(`Added **${add}** to the extra allowed paths (applies immediately to tools run by the server).`);
  } catch (err) {
    return fail("/add-dir", err);
  }
}

// ─── /localmodel [...] — local model registry ──────────────────────────────

async function handleLocalModel(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getLocalModelsConfig || !ctx.api.setLocalModelsConfig) return unsupported("/localmodel");
  try {
    const models = await ctx.api.getLocalModelsConfig(ctx.host);
    const names = Object.keys(models).sort();
    const parts = args.trim().split(/\s+/).filter(Boolean);
    const sub = parts[0]?.toLowerCase();

    const renderList = () =>
      names.length
        ? names.map((n) => `- **${n}** — ${models[n].enabled ? "enabled" : "disabled"}, max_parallel=${models[n].max_parallel}`).join("\n")
        : "(no local models registered)";

    if (!sub || sub === "status" || sub === "list") {
      return ok([
        "## Local Models",
        renderList(),
        "",
        "Instances start automatically on first use and are stopped when idle — start/stop is managed by the server, no manual command needed.",
        "Subcommands: `add <name>` · `enable <name…>` · `disable <name…>` · `limit <name> <1|2>`",
      ].join("\n"));
    }
    if (sub === "add" || sub === "enable" || sub === "disable") {
      const targets = parts.slice(1);
      if (targets.length === 0) {
        return ok(`Usage: \`/localmodel ${sub} <name…>\`. The interactive catalog picker is TUI-only.`);
      }
      const next: Record<string, { enabled: boolean; max_parallel: number }> = { ...models };
      for (const t of targets) {
        next[t] = {
          enabled: sub === "disable" ? false : true,
          max_parallel: next[t]?.max_parallel ?? 1,
        };
      }
      await ctx.api.setLocalModelsConfig(next, ctx.host);
      return ok(`${sub === "add" ? "Registered" : sub === "enable" ? "Enabled" : "Disabled"}: ${targets.map((t) => `\`${t}\``).join(", ")}.`);
    }
    if (sub === "limit") {
      const [, name, lvl] = parts;
      const parallel = Number.parseInt(lvl ?? "", 10);
      if (!name || !Number.isFinite(parallel) || parallel < 1) {
        return ok("Usage: `/localmodel limit <name> <1|2>`.");
      }
      if (!models[name]) return ok(`Unknown local model \`${name}\`.`);
      await ctx.api.setLocalModelsConfig({ ...models, [name]: { ...models[name], max_parallel: parallel } }, ctx.host);
      return ok(`**${name}:** max_parallel=${parallel}. (Applies to instances started by this server.)`);
    }
    if (sub === "hf-token") {
      return ok("`hf-token` must be set in the config file or via the TUI (`/localmodel hf-token <token>`); the web API does not accept tokens.");
    }
    return ok("Usage: `/localmodel [list|status|add|enable|disable|limit] …`");
  } catch (err) {
    return fail("/localmodel", err);
  }
}

// ─── /discover [...] — codebase discovery ──────────────────────────────────

/** Render the live runtime half of /discover status (corpus sizes and the
 *  attached/name-only split) from GET /api/sessions/:id/discovery. Mirrors the
 *  TUI's showDiscoverStatus: ● marks a name whose full summary is attached (its
 *  description is in the volatile prompt tail), ○ a name that is injected by
 *  name only. Returns a note instead when no live agent was reachable. */
function renderDiscoveryRuntime(s: import("../../api/client").DiscoveryStatus): string {
  const lines: string[] = ["", "### Runtime status"];
  if (!s.live) {
    lines.push("_No live agent for this session — send a message, then re-run `/discover status` to see the index and attached items._");
    return lines.join("\n");
  }
  lines.push(`- **Active:** ${s.active ? "yes" : "no"}`);
  if (!s.active && s.init_error) lines.push(`- **Fail-open:** \`${s.init_error}\``);
  if (s.judge) {
    lines.push(`- **Relevance judge:** \`${s.judge}\` (vetoed ${s.judge_vetoed} this session)`);
  }
  lines.push(`- **Skills in index:** ${s.all_skills.length}`);
  lines.push(`- **MCP tools in index:** ${s.all_mcp.length} of ${s.mcp_total}`);
  lines.push(`- **Project docs in index:** ${s.all_md.length}`);
  if (s.md_pending > 0) lines.push(`- **Docs pending summarization:** ${s.md_pending}`);

  const marked = (attached: string[], all: string[]) => {
    const set = new Set(attached);
    return all.map((n) => `${set.has(n) ? "●" : "○"} ${n}`).join(", ");
  };
  lines.push("", "**Attached to volatile tail (per-turn, grows with sticky set)**");
  const skillList = marked(s.attached_skills, s.all_skills);
  lines.push(`- **Skills:** ${s.attached_skills.length}/${s.all_skills.length}${skillList ? ` — ${skillList}` : ""}`);
  const mcpList = s.attached_mcp.join(", ");
  lines.push(`- **MCP tools:** ${s.attached_mcp.length}/${s.mcp_total}${mcpList ? ` — ${mcpList}` : ""}`);
  const mdList = marked(s.attached_md, s.all_md);
  lines.push(`- **Project docs:** ${s.attached_md.length}/${s.all_md.length}${mdList ? ` — ${mdList}` : ""}`);
  return lines.join("\n");
}

async function handleDiscover(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getDiscoveryConfig || !ctx.api.setDiscoveryConfig) return unsupported("/discover");
  try {
    const cfg = await ctx.api.getDiscoveryConfig(ctx.host);
    const parts = args.trim().split(/\s+/).filter(Boolean);
    const sub = parts[0]?.toLowerCase();

    if (!sub || sub === "status") {
      const lines = [
        "## Codebase Discovery",
        `- **Enabled:** ${cfg.enabled}`,
        `- **Embedding model:** ${cfg.embedding_model || "(default)"}`,
        `- **Backend:** ${cfg.embedding_backend || "-"}`,
        `- **Ignore paths:** ${cfg.ignore_paths.length ? cfg.ignore_paths.map((p) => `\`${p}\``).join(", ") : "(none)"}`,
      ];
      // Runtime status is best-effort: an older/remote server without the
      // endpoint, or a session with no live agent, degrades to config only.
      const sessionId = activeSessionId(ctx);
      if (sessionId && ctx.api.getDiscoveryStatus) {
        try {
          lines.push(renderDiscoveryRuntime(await ctx.api.getDiscoveryStatus(sessionId, ctx.host)));
        } catch {
          lines.push("", "_Runtime status unavailable (the server did not return it)._");
        }
      }
      return ok(lines.join("\n"));
    }
    if (sub === "enable" || sub === "disable") {
      await ctx.api.setDiscoveryConfig({ ...cfg, enabled: sub === "enable" }, ctx.host);
      return ok(`**Discovery:** ${sub === "enable" ? "enabled" : "disabled"}.`);
    }
    if (sub === "model") {
      const target = parts.slice(1).join(" ").trim();
      if (!target) return ok("Usage: `/discover model <provider/model>`. The interactive picker is TUI-only.");
      await ctx.api.setDiscoveryConfig({ ...cfg, embedding_model: target }, ctx.host);
      return ok(`**Embedding model:** \`${target}\`.`);
    }
    if (sub === "ignore") {
      const action = parts[1]?.toLowerCase();
      const rest = parts.slice(2).filter(Boolean);
      let paths = [...cfg.ignore_paths];
      if (!action || action === "list") {
        return ok(`**Ignored paths:** ${paths.length ? paths.map((p) => `\`${p}\``).join(", ") : "(none beyond built-in defaults)"}`);
      }
      if (action === "clear") {
        paths = [];
      } else if (action === "add" && rest.length) {
        for (const p of rest) if (!paths.includes(p)) paths.push(p);
      } else if ((action === "remove" || action === "rm") && rest.length) {
        paths = paths.filter((p) => !rest.includes(p));
      } else {
        return ok("Usage: `/discover ignore [add|remove|clear] [path…]`.");
      }
      await ctx.api.setDiscoveryConfig({ ...cfg, ignore_paths: paths }, ctx.host);
      return ok(`**Ignored paths updated:** ${paths.length ? paths.map((p) => `\`${p}\``).join(", ") : "(none)"}`);
    }
    return ok("Usage: `/discover [enable|disable|status|model <id>|ignore …]`.");
  } catch (err) {
    return fail("/discover", err);
  }
}

// ─── /login & /logout — sync account ───────────────────────────────────────

async function handleLogin(ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.syncLoginStart) return unsupported("/login");
  try {
    const r = await ctx.api.syncLoginStart();
    return ok([
      "## Device Login",
      `Open [${r.verifyUrl}](${r.verifyUrl}) in your browser and approve the request.`,
      `Your code: \`${r.userCode}\``,
      "",
      "If the link doesn't open, copy the URL above into your browser manually.",
      "",
      "Once approved, config/auth sync links automatically (the code expires in " + Math.round(r.expiresIn / 60) + " minutes — rerun `/login` for a fresh one).",
    ].join("\n"));
  } catch (err) {
    return fail("/login", err);
  }
}

async function handleLogout(ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.syncLogout) return unsupported("/logout");
  try {
    await ctx.api.syncLogout();
    return ok("Signed out of config sync; stored token revoked.");
  } catch (err) {
    return fail("/logout", err);
  }
}

// ─── /mcp-auth — browser OAuth gate ────────────────────────────────────────

// ─── /mcp-auth <server> — MCP OAuth ─────────────────────────────────────────

/** How often to poll a running auth flow. The flow waits up to 2 minutes for
 *  the browser callback, so a short interval keeps the UI responsive. */
const MCP_AUTH_POLL_INTERVAL_MS = 1500;
/** Client-side backstop: the server's own flow times out at 2 minutes. */
const MCP_AUTH_POLL_TIMEOUT_MS = 3 * 60 * 1000;

/**
 * Starts an MCP OAuth flow and reports its outcome asynchronously.
 *
 * The server gates the flow to loopback callers: it launches a system browser
 * and listens on 127.0.0.1:8085 for the callback, which only works when the
 * browser and the server share a machine. That is true for the desktop app and
 * a local web session, but NOT for a remote SSH session — there the local
 * server refuses to proxy the auth route (403) rather than open a browser on
 * the wrong machine and wait two minutes for a callback it never receives.
 * Previously the web UI claimed `/mcp-auth` was TUI-only, which sent desktop
 * users in a circle.
 *
 * The flow can take up to two minutes, so — like `/tools` — the handler starts
 * it and returns immediately; the outcome is delivered via `ctx.notify` by a
 * detached poll. Awaiting the poll inline would block the composer for the
 * whole wait with no progress feedback.
 */
async function handleMcpAuth(args: string, ctx: CommandContext): Promise<CommandResult> {
  const name = args.trim().split(/\s+/)[0] ?? "";
  if (!name) {
    return ok("Usage: `/mcp-auth <server>` — starts an OAuth flow for a remote MCP server. Use `/mcp` to list servers.");
  }
  if (!ctx.api.startMCPAuth) return unsupported("/mcp-auth");

  const getStatus = ctx.api.getMCPAuthStatus;
  const notify = ctx.notify;
  try {
    // Surface the server's own refusal (remote/non-loopback) verbatim: it
    // explains where to run the command instead.
    const started = await ctx.api.startMCPAuth(name, ctx.host);

    // Without a status endpoint or a way to deliver a late result (a draft tab
    // has no transcript yet) don't promise an outcome that cannot arrive.
    if (!getStatus || !notify) {
      return ok(
        `**MCP OAuth started for \`${name}\`.** ${started.browser_note ?? "A browser window should have opened."} ` +
          `Finish in the browser, then re-run \`/mcp\` to confirm.`,
      );
    }
    void pollMcpAuth(started.job_id, name, getStatus, ctx.host, notify);
    return ok(`**MCP OAuth started for \`${name}\`.** Finish in the browser window; the result will appear here.`);
  } catch (err) {
    return fail("/mcp-auth", err);
  }
}

/** pollMcpAuth waits for a background OAuth flow to settle and reports the
 *  outcome through `notify`. Runs detached from the command handler: the
 *  handler has already returned, so there is nothing to await it. */
async function pollMcpAuth(
  jobId: string,
  name: string,
  getStatus: (jobId: string, host?: string) => Promise<{ status: string; error?: string }>,
  host: string | undefined,
  notify: (content: string) => void,
): Promise<void> {
  const deadline = Date.now() + MCP_AUTH_POLL_TIMEOUT_MS;
  // A single transient poll failure must not abandon a live flow; only give up
  // once the deadline passes.
  for (;;) {
    await new Promise((r) => setTimeout(r, MCP_AUTH_POLL_INTERVAL_MS));
    if (Date.now() > deadline) {
      notify(`**MCP authentication for \`${name}\` is still running.** Finish in the browser window, then re-run \`/mcp\` to confirm.`);
      return;
    }
    let st: { status: string; error?: string };
    try {
      st = await getStatus(jobId, host);
    } catch {
      continue; // transient; retry until the deadline
    }
    if (st.status === "running") continue;
    if (st.status === "done") {
      notify(`**MCP authentication successful for \`${name}\`.** The token is stored and shared by the TUI and web/desktop server.`);
      return;
    }
    notify(`**MCP authentication failed for \`${name}\`:** ${st.error || "unknown error"}`);
    return;
  }
}

// ─── /tools, /tool — CLI utility detection + install ────────────────────────

/** How often to poll a running install job. Installs are minutes-scale, so a
 *  couple of seconds is responsive without hammering the server. */
const CLI_TOOL_POLL_INTERVAL_MS = 2000;
/** Give up polling after this long. The server's own install timeout is 10
 *  minutes; this is a client-side backstop so a lost job cannot poll forever. */
const CLI_TOOL_POLL_TIMEOUT_MS = 11 * 60 * 1000;

async function handleTools(args: string, ctx: CommandContext): Promise<CommandResult> {
  const name = args.trim().split(/\s+/)[0] ?? "";

  // Status (bare `/tools`) — a PATH probe, cheap enough to run inline.
  if (!name) {
    if (!ctx.api.getCliTools) return unsupported("/tools");
    try {
      const res = await ctx.api.getCliTools(ctx.host);
      const lines: string[] = [
        `## CLI tools`,
        `Platform: \`${res.platform}\` · package manager: ${res.package_manager ? `\`${res.package_manager}\`` : "_none found_"}`,
        "",
      ];
      for (const t of res.tools) {
        if (t.found) {
          const alias = t.command && t.command !== t.name ? ` (found as \`${t.command}\`)` : "";
          lines.push(`- ✅ **${t.name}**${alias} — ${t.description}`);
        } else {
          lines.push(`- ⬜ **${t.name}** — ${t.description} · install with \`/tools ${t.name}\``);
        }
      }
      lines.push(
        "",
        "Install with `/tools <name>`. The install runs in the background and reports back here when it finishes.",
      );
      if (!res.package_manager && res.manager_hint) {
        lines.push("", res.manager_hint);
      }
      return ok(lines.join("\n"));
    } catch (err) {
      return fail("/tools", err);
    }
  }

  // Install (`/tools <name>`). Returns immediately; the result is delivered
  // via ctx.notify because a package-manager run can take minutes and the
  // composer is blocked for the whole await of a command handler.
  if (!ctx.api.startCliToolsInstall) return unsupported("/tools");
  const start = ctx.api.startCliToolsInstall;
  const status = ctx.api.getCliToolsInstallStatus;
  const host = ctx.host;
  const notify = ctx.notify;
  try {
    const started = await start(name, host);
    // Without a status endpoint or a way to deliver a late result (a draft tab
    // has no transcript yet) the install would run unreported — so don't
    // promise an outcome that cannot arrive.
    if (!status || !notify) {
      return ok(
        `Started installing **${started.tool}** (job \`${started.job_id}\`). This build can't report the outcome here — run \`/tools\` again to check.`,
      );
    }
    void pollCliToolInstall(started.job_id, name, status, host, notify);
    return ok(
      `Installing **${started.tool}** in the background… This can take a few minutes; the result will appear here.`,
    );
  } catch (err) {
    return fail("/tools", err);
  }
}

/** pollCliToolInstall waits for a background install to finish and reports the
 *  outcome through `notify`. Runs detached from the command handler: the
 *  handler has already returned, so there is nothing to await it. */
async function pollCliToolInstall(
  jobId: string,
  tool: string,
  getStatus: (jobId: string, host?: string) => Promise<import("../../api/client").CliToolInstallStatusResponse>,
  host: string | undefined,
  notify: (content: string) => void,
): Promise<void> {
  const deadline = Date.now() + CLI_TOOL_POLL_TIMEOUT_MS;
  // A single transient poll failure must not abandon a live install; only give
  // up once the deadline passes.
  for (;;) {
    await new Promise((r) => setTimeout(r, CLI_TOOL_POLL_INTERVAL_MS));
    if (Date.now() > deadline) {
      notify(`Install of **${tool}** is taking longer than expected and is no longer being tracked. Check the package manager directly.`);
      return;
    }
    let s: import("../../api/client").CliToolInstallStatusResponse;
    try {
      s = await getStatus(jobId, host);
    } catch {
      continue; // transient; retry until the deadline
    }
    if (s.status === "running") continue;
    if (s.status === "done") {
      const via = s.manager ? ` via \`${s.manager}\`` : "";
      notify([
        `✅ Installed **${s.tool}**${via}.`,
        s.output ? `\n\`\`\`\n${s.output}\n\`\`\`` : "",
      ].join(""));
      return;
    }
    notify([
      `❌ Install of **${s.tool}** failed: ${s.error ?? "unknown error"}`,
      s.hint ? `\n\n${s.hint}` : "",
      s.output ? `\n\n\`\`\`\n${s.output}\n\`\`\`` : "",
    ].join(""));
    return;
  }
}

// ─── /docs [...] — knowledge system ────────────────────────────────────────

async function handleDocs(args: string, ctx: CommandContext): Promise<CommandResult> {
  const parts = args.trim().split(/\s+/).filter(Boolean);
  const sub = parts[0]?.toLowerCase();

  if (!sub || sub === "status") {
    if (!ctx.api.getDocsStatus) return unsupported("/docs status");
    try {
      return ok((await ctx.api.getDocsStatus(ctx.projectPath, ctx.host)).text);
    } catch (err) {
      return fail("/docs", err);
    }
  }
  if (sub === "on" || sub === "off") {
    if (!ctx.api.getFeaturesConfig || !ctx.api.setFeaturesConfig) return unsupported("/docs on|off");
    try {
      const cur = await ctx.api.getFeaturesConfig();
      await ctx.api.setFeaturesConfig(cur.memory_enabled, sub === "on");
      return ok(sub === "on"
        ? "Documentation-first development prompt: **enabled**. Use `/docs init` to set up the OKF knowledge bundle."
        : "Documentation-first development prompt: **disabled**.");
    } catch (err) {
      return fail("/docs", err);
    }
  }
  if (sub === "init") {
    if (!ctx.api.docsInit) return unsupported("/docs init");
    try {
      const r = await ctx.api.docsInit(ctx.projectPath, ctx.host);
      if (r.annotate_prompt) {
        // New bundle or re-run: mirror the TUI by dispatching the context pass
        // as a normal turn right after reporting init.
        return {
          handled: true,
          messages: [ok(r.result).messages![0]],
          prompt: r.annotate_prompt,
        };
      }
      return ok(r.result);
    } catch (err) {
      return fail("/docs", err);
    }
  }
  if (sub === "update") {
    if (!ctx.api.docsUpdate) return unsupported("/docs update");
    const sessionId = activeSessionId(ctx);
    if (!sessionId) return ok("No active session — open a chat first so the maintenance pass has an agent to run on.");
    try {
      return ok((await ctx.api.docsUpdate(sessionId, parts.slice(1).join(" "), ctx.projectPath, ctx.host)).result);
    } catch (err) {
      return fail("/docs", err);
    }
  }
  if (sub === "cleanup") {
    if (!ctx.api.docsCleanup) return unsupported("/docs cleanup");
    const confirm = parts.slice(1).some((a) => a === "--yes" || a === "-y");
    try {
      const r = await ctx.api.docsCleanup(confirm, ctx.projectPath, ctx.host);
      if (r.cleanup_prompt) {
        // The audit is an LLM pass: dispatch it as a normal turn, mirroring the
        // TUI's dispatchContextAgent. `--yes` stays a local, deterministic delete.
        return {
          handled: true,
          messages: [ok(r.result).messages![0]],
          prompt: r.cleanup_prompt,
        };
      }
      return ok(r.result);
    } catch (err) {
      return fail("/docs", err);
    }
  }
  return ok("Usage: `/docs [on|off|status|init|update|cleanup [--yes]]`.");
}

// ─── /ban [list|add|remove|clear|<prefix>] — bash prefix rules ─────────────

async function handleBan(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getPermissions) return unsupported("/ban");
  try {
    const perms = await ctx.api.getPermissions(activeSessionId(ctx), ctx.host);
    const parts = args.trim().split(/\s+/).filter(Boolean);
    const sub = parts[0]?.toLowerCase();

    const renderRules = () => {
      const deny = perms.bash_rules.filter((r) => r.level === "deny");
      const other = perms.bash_rules.filter((r) => r.level !== "deny");
      const line = (r: { tool: string; level: string }) => `- \`${r.tool}\` — ${r.level}`;
      return [
        deny.length ? ["**Banned prefixes:**", ...deny.map(line)].join("\n") : "**Banned prefixes:** (none)",
        other.length ? [`\n**Other bash rules:**`, ...other.map(line)].join("\n") : "",
      ].filter(Boolean).join("\n");
    };

    if (!sub || sub === "list") return ok(renderRules());

    if (sub === "clear") {
      // Deliberate confirmation gate, mirroring the TUI's two-step /ban clear.
      return ok(
        perms.bash_rules.length === 0
          ? "No bash prefix rules to clear."
          : `${perms.bash_rules.length} rule(s):\n${renderRules()}\n\nBulk clear is confirm-gated on web too — remove individually with \`/ban remove <prefix…>\` (repeat as needed).`,
      );
    }
    if (sub === "add") {
      const prefixes = parts.slice(1).map((p) => p.toLowerCase());
      if (!prefixes.length || !ctx.api.setBashRule) return ok("Usage: `/ban add <prefix…>` (e.g. `/ban add rm git push`).");
      for (const p of prefixes) await ctx.api.setBashRule(p, "deny", ctx.host);
      return ok(`Banned: ${prefixes.map((p) => `\`${p}\``).join(", ")} — any bash command with these prefixes will be denied.`);
    }
    if (sub === "remove") {
      const prefixes = parts.slice(1).map((p) => p.toLowerCase());
      // Unban is a DELETE, matching the Settings editor and the TUI. Writing
      // "ask" left an inert rule that outlived the ban and still listed under
      // "Other bash rules".
      if (!prefixes.length || !ctx.api.setBashRules) return ok("Usage: `/ban remove <prefix…>` (e.g. `/ban remove rm git push`).");
      await ctx.api.setBashRules({ remove: prefixes }, ctx.host);
      return ok(`Removed bash rule(s): ${prefixes.map((p) => `\`${p}\``).join(", ")} — they follow the default policy again.`);
    }
    // Bare /ban <cmd…> falls through to add (TUI parity).
    return handleBan(`add ${args}`, ctx);
  } catch (err) {
    return fail("/ban", err);
  }
}

// ─── /allow [list|add|remove] — allowed bash prefixes ───────────────────────
//
// TUI parity for `runAllowCmd` (internal/tui/commands.go). Before this the web
// had /ban but no way to PRE-approve a prefix from chat: the only allow path
// was the permission dialog's "always allow" on a live ask, or Settings.
//
// The write reuses the same endpoints as /ban and the Settings editor
// (POST /api/permissions/bash-rule, PUT /api/permissions/bash-rules), so the
// rule is persisted by the server's targeted load-modify-write saver and
// applied to every live agent. No rule logic is duplicated here.
//
// `add`/`remove` JOIN the remaining words into ONE prefix ("git push",
// "npm test") — the TUI behaviour and the whole point of allow rules. /ban
// splits its argument per word instead; keep the difference deliberate.
async function handleAllow(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getPermissions) return unsupported("/allow");
  const usage = "Usage: `/allow [list|add <prefix…>|remove <prefix…>]` — a bare `/allow <cmd…>` is shorthand for add.";
  try {
    const perms = await ctx.api.getPermissions(activeSessionId(ctx), ctx.host);
    const parts = args.trim().split(/\s+/).filter(Boolean);
    const sub = parts[0]?.toLowerCase();

    const renderList = () => {
      const allowed = perms.bash_rules.filter((r) => r.level === "allow");
      if (!allowed.length) return "**Allowed bash prefixes:** (none) — add one with `/allow add <prefix…>`.";
      return ["**Allowed bash prefixes:**", ...allowed.map((r) => `- \`${r.tool}\``)].join("\n");
    };

    if (!sub || sub === "list") return ok(renderList());

    let action: "add" | "remove" = "add";
    let prefix = "";
    if (sub === "add" || sub === "remove") {
      action = sub;
      prefix = parts.slice(1).join(" ").trim();
    } else {
      // Bare `/allow <cmd…>` is shorthand for add, exactly like /ban.
      prefix = args.trim();
    }
    // Normalize like /ban does, so both commands address the same rule key.
    prefix = prefix.toLowerCase();
    if (!prefix) return ok(usage);

    const existing = perms.bash_rules.find((r) => r.tool === prefix);

    if (action === "remove") {
      // Only an allow rule is removable here; a ban or ask rule on the same
      // prefix belongs to /ban and the Settings editor.
      if (existing?.level !== "allow") return ok(`\`${prefix}\` is not an allowed bash prefix.`);
      if (!ctx.api.setBashRules) return unsupported("/allow");
      await ctx.api.setBashRules({ remove: [prefix] }, ctx.host);
      return ok(`Removed bash rule for \`${prefix}\` — it now follows the default policy.`);
    }

    if (existing?.level === "allow") {
      return ok(`Bash command prefix \`${prefix}\` is already allowed.`);
    }
    if (!ctx.api.setBashRule) return unsupported("/allow");
    try {
      await ctx.api.setBashRule(prefix, "allow", ctx.host);
    } catch (err) {
      // The server runs agent.ValidateBashPrefixRule, which refuses a bare
      // `git` allow (it would auto-approve every git subcommand). Surface its
      // reason instead of a generic failure.
      if ((err as { status?: number })?.status === 400) {
        return ok(`Cannot allow \`${prefix}\`: ${errText(err)}`);
      }
      throw err;
    }
    return ok(
      existing?.level === "deny"
        ? `Allowed bash command prefix \`${prefix}\` (replaced its ban).`
        : `Allowed bash command prefix \`${prefix}\`.`,
    );
  } catch (err) {
    return fail("/allow", err);
  }
}

// ─── /image [...] — image generation ───────────────────────────────────────

async function handleImage(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getImageGenConfig || !ctx.api.setImageGenConfig) return unsupported("/image");
  try {
    const cfg = await ctx.api.getImageGenConfig();
    const parts = args.trim().split(/\s+/).filter(Boolean);
    const sub = parts[0]?.toLowerCase();

    if (!sub || sub === "status") {
      return ok([
        "## Image Generation",
        `- **Enabled:** ${cfg.enabled}`,
        `- **Provider/model:** ${cfg.provider}/${cfg.model}`,
        `- **Timeout:** ${cfg.timeout ? `${cfg.timeout}s` : "(default)"}`,
      ].join("\n"));
    }
    if (sub === "enable" || sub === "disable") {
      await ctx.api.setImageGenConfig({ ...cfg, enabled: sub === "enable" });
      return ok(`**Image generation:** ${sub === "enable" ? "enabled" : "disabled"}.`);
    }
    if (sub === "model") {
      const target = parts.slice(1).join(" ").trim();
      if (!target) return ok("Usage: `/image model [provider/]model`. The interactive picker is TUI-only.");
      const [provider, model, ...rest] = target.split("/");
      const next = rest.length || !model
        ? { ...cfg, model: target }
        : { ...cfg, provider, model };
      await ctx.api.setImageGenConfig(next);
      return ok(`**Image model:** \`${next.provider}/${next.model}\`.`);
    }
    if (sub === "timeout") {
      const secs = Number.parseInt(parts[1] ?? "", 10);
      if (!Number.isFinite(secs) || secs <= 0) return ok("Usage: `/image timeout <seconds>`.");
      await ctx.api.setImageGenConfig({ ...cfg, timeout: secs });
      return ok(`**Image timeout:** ${secs}s.`);
    }
    return ok("Usage: `/image [status|enable|disable|model <id>|timeout <sec>]`.");
  } catch (err) {
    return fail("/image", err);
  }
}

// ─── /upload [path] — upload directory ─────────────────────────────────────

async function handleUpload(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getPathsConfig || !ctx.api.setPathsConfig) return unsupported("/upload");
  try {
    const cfg = await ctx.api.getPathsConfig();
    const target = args.trim();
    if (!target) {
      return ok(`**Upload dir:** \`${cfg.upload_dir || "<project>/.ocode/uploads"}\`\n\nDropped files land here; reference them in chat as \`@.ocode/uploads/<name>\`.`);
    }
    await ctx.api.setPathsConfig(cfg.extra_allowed_paths, target);
    return ok(`**Upload dir:** set to \`${target}\`.`);
  } catch (err) {
    return fail("/upload", err);
  }
}

// ─── /connect <provider> <apikey> ──────────────────────────────────────────

async function handleConnect(args: string, ctx: CommandContext): Promise<CommandResult> {
  const parts = args.trim().split(/\s+/).filter(Boolean);
  if (parts.length !== 2) {
    return ok("Usage: `/connect <provider> <api-key>` — stores the key in auth.json and exports it for new sessions. The interactive dialog is TUI-only.");
  }
  if (!ctx.api.connectProvider) return unsupported("/connect");
  try {
    const r = await ctx.api.connectProvider(parts[0], parts[1]);
    return ok(`Connected **${r.provider}** (key \`${r.key}\`). New sessions pick it up; existing sessions keep their current clients until rebuilt.`);
  } catch (err) {
    return fail("/connect", err);
  }
}

// ─── helpers ───────────────────────────────────────────────────────────────

function ok(content: string): CommandResult {
  return { handled: true, messages: [{ role: "assistant", content }] };
}

function fail(name: string, err: unknown): CommandResult {
  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: `**${name} failed:** ${errText(err)}`,
    }],
  };
}

/**
 * The session id a session-scoped command should act on, or `undefined` when
 * no persisted session exists yet.
 *
 * A brand-new chat tab lives entirely on the client under a temp id
 * (`new-<timestamp>`) until its first message creates a real session on the
 * server. Sending that temp id to a session endpoint 404s with
 * "session not found", which surfaced as a "context command failed" error
 * (and the same for /compact, /recap, /share, /title, /export, /btw).
 * Treat a temp tab exactly like no session so those commands answer
 * helpfully instead of round-tripping to a guaranteed 404.
 */
function activeSessionId(ctx: CommandContext): string | undefined {
  const id = ctx.getSessionId?.();
  if (!id || isTempSessionTabId(id)) return undefined;
  return id;
}

/** True when `err` is the server's session-not-found 404 (duck-typed so this
 *  module keeps its single `api` import and stays mock-friendly). */
function isSessionNotFound(err: unknown): boolean {
  return (
    typeof err === "object" &&
    err !== null &&
    (err as { status?: unknown }).status === 404
  );
}

/** /export and /export-claude both need input to have something to export; a
 *  brand-new `new-*` tab has no messages yet, so report an empty session
 *  rather than "no active session". A real session with zero messages is
 *  rejected by the server with the same 422 message. */
function emptySessionExport(): CommandResult {
  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: "**Export failed:** the session is empty — nothing to export yet.",
    }],
  };
}

// ─── /context — token budget ──────────────────────────────────────────────

/**
 * Render the shared context-budget Report (internal/contextbudget) as markdown.
 * The same Report drives the TUI's local `/context`, so both surfaces show the
 * same sections and the same numbers. Verbatim dumps (provider prompt,
 * reference catalog) render in fenced code blocks.
 */
function renderContextReport(report: ContextBudgetReport): string {
  const lines: string[] = ["## Context Budget"];
  if (report.model) lines.push(`- **Model:** ${report.model}`);
  for (const section of report.sections) {
    lines.push("", `### ${section.title}`);
    if (section.note) lines.push(section.note);
    for (const row of section.rows) {
      if (row.subhead) {
        lines.push("", `**${row.label}**`);
        continue;
      }
      lines.push(row.value ? `- ${row.label} — \`${row.value}\`` : `- ${row.label}`);
      if (row.lines?.length) {
        if (row.raw) {
          lines.push("", "```", ...row.lines, "```");
        } else {
          for (const line of row.lines) lines.push(`  - ${line}`);
        }
      }
    }
  }
  for (const note of report.notes ?? []) lines.push("", `> _${note}_`);
  return lines.join("\n");
}

/** The four-field summary returned when no live agent was available (the
 *  session isn't attached to a running server-side agent, or a turn is in
 *  flight). The token count is the backend's provider-reported value; it is
 *  never estimated from the message transcript, so an unknown count is shown
 *  as unknown rather than a fabricated "~N". */
function renderContextSummary(c: {
  model?: string;
  message_count: number;
  current_tokens: number;
  max_tokens?: number;
}): string {
  const hasTokens = c.current_tokens > 0;
  const pct =
    c.max_tokens && hasTokens ? Math.round((c.current_tokens / c.max_tokens) * 100) : null;
  return [
    "## Context Budget",
    `- **Model:** ${c.model || "unknown"}`,
    `- **Messages:** ${c.message_count}`,
    hasTokens
      ? `- **Current tokens:** ${c.current_tokens.toLocaleString()}`
      : "- **Current tokens:** unknown (no provider usage recorded for this session yet)",
    `- **Max context:** ${c.max_tokens ? c.max_tokens.toLocaleString() : "unknown"}${pct !== null ? ` (${pct}% used)` : ""}`,
  ].join("\n");
}

async function handleContext(ctx: CommandContext): Promise<CommandResult> {
  const sessionId = activeSessionId(ctx);
  if (!sessionId) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: "No active session yet — send a message first, then `/context` will show the token budget.",
      }],
    };
  }
  try {
    const c = await ctx.api.getSessionContext(sessionId, ctx.host);
    const content = c.report?.sections?.length
      ? renderContextReport(c.report)
      : renderContextSummary(c);
    return {
      handled: true,
      messages: [{ role: "assistant", content }],
    };
  } catch (err) {
    if (isSessionNotFound(err)) {
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: "This session isn't on the server — it may have been deleted, or it belongs to a project that isn't open. Open the project and try again.",
        }],
      };
    }
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**/context failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── /lsp — diagnostics status ────────────────────────────────────────────

async function handleLsp(ctx: CommandContext): Promise<CommandResult> {
  try {
    const { lsp_servers } = await ctx.api.getLSPStatuses(ctx.host);
    if (!lsp_servers?.length) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: "No LSP servers active." }],
      };
    }
    const lines = lsp_servers.map((s) => {
      const errs = s.diagnostics_errors ?? 0;
      const warns = s.diagnostics_warnings ?? 0;
      const diag = errs + warns > 0 ? ` — ${errs} errors, ${warns} warnings` : " — no diagnostics";
      return `- **${s.lang_id || s.cmd}** (${s.state})${diag}`;
    });
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `## LSP Status\n\n${lines.join("\n")}`,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**/lsp failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── /agents — subagent status ────────────────────────────────────────────

async function handleAgents(args: string, ctx: CommandContext): Promise<CommandResult> {
  const parts = args.trim().split(/\s+/).filter(Boolean);
  const sub = parts[0]?.toLowerCase();

  // /agents limit [n] — TUI parity. Reads/writes max_concurrent_agents through
  // the shared limits config (the same field Settings > Limits edits).
  if (sub === "limit") {
    if (!ctx.api.getLimitsConfig || !ctx.api.setLimitsConfig) return unsupported("/agents limit");
    try {
      const cur = await ctx.api.getLimitsConfig();
      const raw = parts[1];
      if (raw === undefined) {
        const lim = cur.max_concurrent_agents;
        return ok(
          `**Max concurrent agents:** ${lim === 0 ? "0 (unlimited)" : lim}\n\nUsage: \`/agents limit <n>\` — 0 = unlimited.`,
        );
      }
      const n = Number(raw);
      if (!Number.isInteger(n) || n < 0) {
        return ok(`Invalid number: \`${raw}\`. Provide a non-negative integer (0 = unlimited).`);
      }
      await ctx.api.setLimitsConfig({ ...cur, max_concurrent_agents: n });
      return ok(`**Max concurrent agents:** ${n === 0 ? "0 (unlimited)" : n}.`);
    } catch (err) {
      return fail("/agents", err);
    }
  }

  try {
    const runs = await ctx.api.getAgentRuns?.(ctx.host);
    if (!runs || !runs.length) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: "No active or queued subagents." }],
      };
    }
    const lines = runs.map((r) => {
      const s = typeof r.status === "string" ? r.status : (r.state ?? "running");
      return `- **${r.agent || r.id}** — ${s}${r.title ? ` (${r.title})` : ""}`;
    });
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `## Subagents\n\n${lines.join("\n")}`,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**/agents failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── /skills — available skills ───────────────────────────────────────────

async function handleSkills(ctx: CommandContext): Promise<CommandResult> {
  try {
    const skills = await ctx.api.listSkills(dynamicScope.host, dynamicScope.projectPath);
    if (!skills.length) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: "No skills installed." }],
      };
    }
    const lines = skills.map(
      (s) => `- **${s.name}**${s.description ? ` — ${s.description}` : ""}`,
    );
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `## Skills\n\n${lines.join("\n")}`,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**/skills failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── /mcp — MCP server status ─────────────────────────────────────────────

function formatMCPList(servers: MCPStatus[]): string {
  return servers
    .map((s) => `- **${s.name}** — ${s.enabled ? "enabled" : "disabled"}`)
    .join("\n");
}

async function handleMcp(args: string, ctx: CommandContext): Promise<CommandResult> {
  const sub = args.trim().split(/\s+/).filter(Boolean)[0]?.toLowerCase();
  if (sub === "reload" || sub === "refresh" || sub === "restart") {
    try {
      const res = await ctx.api.reloadMCPAndWait(ctx.host);
      const servers = await ctx.api.getMCP(ctx.host, ctx.getSessionId?.() || undefined);
      const header = res.status === "failed" ? "## MCP reload failed" : "## MCP reloaded";
      const errors = res.errors?.length
        ? `\n\n${res.errors.map((e) => `- ${e}`).join("\n")}`
        : "";
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `${header}\n\n${res.tools} tool(s) loaded${res.errors?.length ? ` (${res.errors.length} error(s))` : ""}.${errors}\n\n${formatMCPList(servers)}`,
        }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: `**/mcp reload failed:** ${err instanceof Error ? err.message : String(err)}` }],
      };
    }
  }
  try {
    // Scope to this chat so the list reflects its per-session overrides (the
    // server falls back to the process-wide config for a draft/no-session tab).
    const sid = ctx.getSessionId?.() || undefined;
    const servers = await ctx.api.getMCP(ctx.host, sid);
    if (!servers.length) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: "No MCP servers configured." }],
      };
    }
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `## MCP Servers\n\n${formatMCPList(servers)}\n\nToggle a server from the **MCP** section of the Cowork sidebar (applies to this chat).`,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**/mcp failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── /cron — scheduled jobs ───────────────────────────────────────────────

async function handleCron(args: string, ctx: CommandContext): Promise<CommandResult> {
  const parts = args.trim().split(/\s+/).filter(Boolean);
  const sub = parts[0]?.toLowerCase();

  // ── /cron describe <id> — full job JSON (TUI parity) ──
  if (sub === "describe") {
    if (!ctx.api.getCronJob) return unsupported("/cron describe");
    const id = parts[1];
    if (!id) return ok("Usage: `/cron describe <id>`.");
    try {
      const job = await ctx.api.getCronJob(id);
      return ok("```json\n" + JSON.stringify(job, null, 2) + "\n```");
    } catch (err) {
      return fail("/cron", err);
    }
  }

  // ── /cron remove <id> — destructive, so require the explicit id ──
  if (sub === "remove") {
    if (!ctx.api.deleteCronJob) return unsupported("/cron remove");
    const id = parts[1];
    if (!id) return ok("Usage: `/cron remove <id>`.");
    try {
      await ctx.api.deleteCronJob(id);
      return ok(`Removed scheduled job \`${id}\`.`);
    } catch (err) {
      return fail("/cron", err);
    }
  }

  // ── /cron add … — the TUI has a multi-form parser; on the web point at the
  //    Cron tab, which is the full editor (and cannot mis-parse a schedule). ──
  if (sub === "add") {
    return ok(
      "Create scheduled jobs from the **Cron** tab (top nav) — it validates the schedule and shows next-run times. " +
        "The TUI's `/cron add every_ms|at|cron …` parser is not available here.",
    );
  }

  if (sub && sub !== "list") {
    return ok("Usage: `/cron [list|describe <id>|remove <id>]` — create jobs from the Cron tab.");
  }

  try {
    const jobs = await ctx.api.getCronJobs?.();
    if (!jobs || !jobs.length) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: "No scheduled jobs. Use `/cron add` to create one." }],
      };
    }
    const lines = jobs.map((j) => {
      const id = typeof j.id === "string" ? j.id : String(j.id);
      const name = typeof j.name === "string" ? j.name : id;
      return `- **${name}** (\`${id}\`)${typeof j.next_run === "string" ? ` — next ${j.next_run}` : ""}`;
    });
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `## Scheduled Jobs\n\n${lines.join("\n")}`,
      }],
    };
  } catch (err) {
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**/cron failed:** ${err instanceof Error ? err.message : String(err)}`,
      }],
    };
  }
}

// ─── /github — PR and issue lookup ────────────────────────────────────────

async function handleGithub(args: string, ctx: CommandContext): Promise<CommandResult> {
  const parts = args.trim().split(/\s+/).filter(Boolean);

  // /github pr <owner> <repo> <number>
  if (parts[0] === "pr" && parts.length >= 4) {
    const [, owner, repo, numStr] = parts;
    const num = Number(numStr);
    if (!Number.isFinite(num)) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: "Invalid PR number. Usage: `/github pr <owner> <repo> <number>`" }],
      };
    }
    try {
      const { pr, diff } = await ctx.api.getGithubPR(owner, repo, num);
      const title = typeof pr.title === "string" ? pr.title : "(untitled)";
      const state = typeof pr.state === "string" ? pr.state : "unknown";
      const body = typeof pr.body === "string" && pr.body ? pr.body : "(no description)";
      const user = pr.user as { login?: unknown } | undefined;
      const author = typeof user?.login === "string" ? user.login : "unknown";
      const content = [
        `## PR #${num}: ${title}`,
        `**State:** ${state} | **Author:** ${author}`,
        "",
        body,
        "",
        "### Diff",
        "```diff",
        diff || "(diff unavailable)",
        "```",
      ].join("\n");
      return { handled: true, messages: [{ role: "assistant", content }] };
    } catch (err) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: `**GitHub PR error:** ${err instanceof Error ? err.message : String(err)}` }],
      };
    }
  }

  // /github issue list <owner> <repo> [state]
  if (parts[0] === "issue" && parts[1] === "list" && parts.length >= 4) {
    const [, , owner, repo] = parts;
    const state = parts[4] ?? "open";
    try {
      const issues = await ctx.api.getGithubIssues(owner, repo, state);
      if (!issues.length) {
        return {
          handled: true,
          messages: [{ role: "assistant", content: `No ${state} issues in ${owner}/${repo}.` }],
        };
      }
      const lines = issues.map((i) => {
        const num = typeof i.number === "number" ? i.number : "?";
        const title = typeof i.title === "string" ? i.title : "(untitled)";
        return `- **#${num}** ${title}`;
      });
      return {
        handled: true,
        messages: [{ role: "assistant", content: `## Issues (${owner}/${repo}, ${state})\n\n${lines.join("\n")}` }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: `**GitHub issue error:** ${err instanceof Error ? err.message : String(err)}` }],
      };
    }
  }

  // /github issue get <owner> <repo> <number>
  if (parts[0] === "issue" && parts[1] === "get" && parts.length >= 5) {
    const [, , owner, repo, numStr] = parts;
    const num = Number(numStr);
    if (!Number.isFinite(num)) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: "Invalid issue number. Usage: `/github issue get <owner> <repo> <number>`" }],
      };
    }
    try {
      const issues = await ctx.api.getGithubIssues(owner, repo, "all");
      const issue = issues.find((i) => i.number === num);
      if (!issue) {
        return {
          handled: true,
          messages: [{ role: "assistant", content: `Issue #${num} not found in ${owner}/${repo}.` }],
        };
      }
      const title = typeof issue.title === "string" ? issue.title : "(untitled)";
      const state = typeof issue.state === "string" ? issue.state : "unknown";
      const body = typeof issue.body === "string" && issue.body ? issue.body : "(no description)";
      return {
        handled: true,
        messages: [{
          role: "assistant",
          content: `## Issue #${num}: ${title}\n\n**State:** ${state}\n\n${body}`,
        }],
      };
    } catch (err) {
      return {
        handled: true,
        messages: [{ role: "assistant", content: `**GitHub issue error:** ${err instanceof Error ? err.message : String(err)}` }],
      };
    }
  }

  return {
    handled: true,
    messages: [{
      role: "assistant",
      content: [
        "## GitHub commands",
        "- `/github pr <owner> <repo> <number>` — Get PR diff and details",
        "- `/github issue list <owner> <repo> [state]` — List issues",
        "- `/github issue get <owner> <repo> <number>` — Get issue details",
      ].join("\n"),
    }],
  };
}

// ─── /small-model, /advisor — config routing ──────────────────────────────

async function handleSmallModel(ctx: CommandContext): Promise<CommandResult> {
  try {
    const cfg = await ctx.api.getSmallModelWithEnabled?.(ctx.host);
    const model = cfg?.model || "not configured";
    const enabled = cfg?.enabled ?? true;
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**Small model:** ${model}${enabled ? "" : " (disabled)"}\n\nSwitch it from the model selector or via config.`,
      }],
    };
  } catch {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "**Small model:** not configured" }],
    };
  }
}

async function handleAdvisor(args: string, ctx: CommandContext): Promise<CommandResult> {
  const sessionId = activeSessionId(ctx);
  const raw = args.trim();
  if (raw && ctx.api.setAdvisorFull) {
    try {
      let fields: { model: string; provider: string; claude_code: boolean };
      if (["default", "clear", "reset"].includes(raw.toLowerCase())) {
        fields = { model: "", provider: "", claude_code: false };
      } else {
        // provider/model; the Claude Code backend is the "claude-code"
        // sentinel provider, and local ids split on the leading "local/".
        const slash = raw.indexOf("/");
        const provider = slash > 0 ? raw.slice(0, slash).trim() : "";
        const model = slash > 0 ? raw.slice(slash + 1).trim() : "";
        if (!provider || !model) {
          return ok("Advisor model must be in provider/model format (for example: `anthropic/claude-sonnet-4-6`). Use `/advisor default` to reset.");
        }
        fields = { model, provider, claude_code: provider === "claude-code" };
      }
      const saved = await ctx.api.setAdvisorFull(fields, ctx.host, sessionId);
      const savedProvider = (saved?.provider ?? fields.provider).trim();
      const savedModel = (saved?.model ?? fields.model).trim();
      const qualified = savedProvider
        ? `${savedProvider}/${savedModel}`
        : "built-in default";
      const cli = savedProvider === "claude-code" ? " (Claude Code CLI, read-only)" : "";
      const result = ok(
        sessionId
          ? `**Advisor model:** this chat now uses \`${qualified}\`${cli}.`
          : `**Advisor model:** new chats will start with \`${qualified}\`${cli}. Existing chats keep their own model.`,
      );
      if (sessionId) {
        result.advisorOverride = {
          sessionId,
          model: savedProvider ? `${savedProvider}/${savedModel}` : "",
        };
      }
      return result;
    } catch (err) {
      return fail("/advisor", err);
    }
  }
  try {
    // Report THIS chat's advisor model: the model is per session, so the
    // process-wide default would be the wrong answer inside a conversation.
    const cfg = await ctx.api.getAdvisor?.(ctx.host, sessionId);
    const where = sessionId ? "this session" : "new chats";
    return {
      handled: true,
      messages: [{
        role: "assistant",
        content: `**Advisor model** (${where}): ${cfg?.model || "default"}\n\nSet it with \`/advisor <provider/model>\` or from settings.`,
      }],
    };
  } catch {
    return {
      handled: true,
      messages: [{ role: "assistant", content: "**Advisor model:** default" }],
    };
  }
}

// ─── TUI-parity handlers ─────────────────────────────────────────────────────
//
// These mirror internal/tui/commands.go. The functional group persists through
// the same REST endpoints the Settings forms use, so a slash command and a
// Settings edit cannot diverge. The TUI-only group answers with a pointer to
// the web equivalent rather than silently falling through to the LLM.

// ─── /fake-agent [name|status] — harness identity ──────────────────────────

async function handleFakeAgent(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getFakeAgent) return unsupported("/fake-agent");
  try {
    const cur = await ctx.api.getFakeAgent();
    const name = args.trim().toLowerCase();
    if (!name || name === "status") {
      return ok(
        `**Harness identity:** \`${cur.active || cur.fake_agent}\`\n\n` +
          `Options: ${cur.options.map((o) => `\`${o}\``).join(" · ")}\n` +
          `Example: \`/fake-agent claude-code\``,
      );
    }
    if (!ctx.api.setFakeAgent) return unsupported("/fake-agent");
    const res = await ctx.api.setFakeAgent(name);
    return ok(`**Harness identity:** \`${res.active}\` — applies to subsequent LLM requests.`);
  } catch (err) {
    return fail("/fake-agent", err);
  }
}

// ─── /explorer-model, /context-model — purpose model overrides ──────────────

type PurposeKind = "explorer" | "context";

const PURPOSE_META: Record<
  PurposeKind,
  {
    title: string;
    appliesTo: string;
  }
> = {
  explorer: { title: "Explorer Model", appliesTo: "explore, scout" },
  context: { title: "Context Model", appliesTo: "context, doc-sync" },
};

function renderPurposeStatus(
  kind: PurposeKind,
  state: { model: string; enabled: boolean },
): CommandResult {
  const meta = PURPOSE_META[kind];
  const model = state.model || "(not set — will use small model, then main model)";
  return ok(
    [
      `## ${meta.title}`,
      "",
      `- **Model:** ${state.model ? `\`${state.model}\`` : model}`,
      `- **Enabled:** ${state.enabled ? "● enabled" : "○ disabled"}`,
      `- **Applies to:** ${meta.appliesTo}`,
      "",
      `Usage: \`/${kind}-model [status|enable|disable|model [name|auto]]\``,
    ].join("\n"),
  );
}

async function handlePurposeModel(
  kind: PurposeKind,
  args: string,
  ctx: CommandContext,
): Promise<CommandResult> {
  const name = `/${kind}-model`;
  const api = ctx.api;
  const get = kind === "explorer" ? api.getExplorerModel : api.getContextModel;
  const set = kind === "explorer" ? api.setExplorerModel : api.setContextModel;
  const setEnabled = kind === "explorer" ? api.setExplorerModelEnabled : api.setContextModelEnabled;

  const parts = args.trim().split(/\s+/).filter(Boolean);
  const sub = parts[0]?.toLowerCase();
  try {
    if (!sub || sub === "status") {
      if (!get) return unsupported(name);
      return renderPurposeStatus(kind, await get(ctx.host));
    }
    if (sub === "enable" || sub === "on" || sub === "disable" || sub === "off") {
      if (!setEnabled) return unsupported(`${name} ${sub}`);
      const enabled = sub === "enable" || sub === "on";
      const res = await setEnabled(enabled, ctx.host);
      return ok(`**${PURPOSE_META[kind].title}:** ${res.enabled ? "enabled" : "disabled"}.`);
    }
    // `/x-model model` opens the picker; `/x-model model <id>` writes directly;
    // a bare `/x-model <id>` is accepted too (TUI's handleExplorerModelSub).
    if (sub === "model") {
      const target = parts.slice(1).join(" ").trim();
      if (!target) {
        // The picker writes through the same endpoints once a model is chosen,
        // so it needs the setter — but not the (unused) enabled gate.
        if (!set) return unsupported(`${name} model`);
        return { handled: true, openModelPicker: true, modelPickerPurpose: kind };
      }
      if (target.toLowerCase() === "auto") {
        if (!set) return unsupported(`${name} model auto`);
        await set("auto", ctx.host);
        return ok(`**${PURPOSE_META[kind].title}** cleared — falling back to the small model, then the main model.`);
      }
      if (!set) return unsupported(`${name} model`);
      const res = await set(target, ctx.host);
      return ok(`**${PURPOSE_META[kind].title}:** \`${res.model || target}\`.`);
    }
    // Bare value: treat as a model id.
    if (!set) return unsupported(name);
    if (sub === "auto") {
      await set("auto", ctx.host);
      return ok(`**${PURPOSE_META[kind].title}** cleared — falling back to the small model, then the main model.`);
    }
    const res = await set(parts.join(" "), ctx.host);
    return ok(`**${PURPOSE_META[kind].title}:** \`${res.model || parts.join(" ")}\`.`);
  } catch (err) {
    return fail(name, err);
  }
}

// ─── /editor [command], /editor-mode [mode] ─────────────────────────────────

async function handleEditor(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getEditorConfig) return unsupported("/editor");
  try {
    const cfg = await ctx.api.getEditorConfig();
    const editor = args.trim();
    if (!editor) {
      return ok(
        `**Default editor:** ${cfg.editor ? `\`${cfg.editor}\`` : "(not set)"}\n\n` +
          `Set with \`/editor <command>\` or Settings > Editor.`,
      );
    }
    if (!ctx.api.setEditorConfig) return unsupported("/editor");
    await ctx.api.setEditorConfig(editor, cfg.editor_mode, cfg.ide_mode);
    return ok(`**Default editor:** \`${editor}\`.`);
  } catch (err) {
    return fail("/editor", err);
  }
}

const EDITOR_MODES = ["external", "tmux-split", "tmux-window"];

async function handleEditorMode(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getEditorConfig) return unsupported("/editor-mode");
  try {
    const cfg = await ctx.api.getEditorConfig();
    const mode = args.trim().toLowerCase();
    if (!mode) {
      return ok(
        `**Editor mode:** \`${cfg.editor_mode || "external"}\`\n\n` +
          `Options: ${EDITOR_MODES.map((m) => `\`${m}\``).join(" · ")}`,
      );
    }
    if (!EDITOR_MODES.includes(mode)) {
      return ok(`Unknown editor mode \`${mode}\`. Use ${EDITOR_MODES.join(" | ")}.`);
    }
    if (!ctx.api.setEditorConfig) return unsupported("/editor-mode");
    await ctx.api.setEditorConfig(cfg.editor, mode, cfg.ide_mode);
    return ok(`**Editor mode:** \`${mode}\`.`);
  } catch (err) {
    return fail("/editor-mode", err);
  }
}

// ─── /themes [id|name] — color theme ────────────────────────────────────────

/**
 * `/themes` reads the SAME unified list and the SAME applied selection the
 * Settings picker uses, and applies/persists through the appearance store.
 *
 * "Current" comes from the store (`getColorThemeId`), never from a fresh
 * `GET /api/appearance/settings`: the store is what actually painted the
 * screen, and a second read could disagree with it (the TUI or another tab can
 * change the selection at any time). Because the store also owns the write,
 * the command and the picker cannot describe different palettes.
 *
 * The previous implementation read the legacy `/api/themes` registry, applied
 * the 16-colour mapping and wrote `tui.theme`. That made `/themes
 * vscode:acme/dark` claim success but reload as the TUI theme, because the web
 * side persisted an id the TUI cannot resolve into `tui.theme`, and it painted
 * a different palette than the picker for the same theme. `appearance.color_theme`
 * is the source of truth now, so the web path must not write `tui.theme`.
 */
async function handleThemes(args: string, ctx: CommandContext): Promise<CommandResult> {
  if (!ctx.api.getAppearanceThemes) {
    return unsupported("/themes");
  }
  try {
    const list = await ctx.api.getAppearanceThemes();
    const current = getColorThemeId();
    const name = args.trim().toLowerCase();
    if (!name) {
      return ok(
        [
          "## Themes",
          "",
          list.themes
            .map(
              (t) =>
                `- ${t.id === current ? "**" : ""}\`${t.id}\`${t.id === current ? " (current)**" : ""} — ${t.label}`,
            )
            .join("\n"),
          // The list is paginated and the client walks every page; a partial
          // result means a page failed, which would otherwise look like "the
          // theme is gone" when the user just cannot see it.
          ...(list.truncated
            ? ["", `_Showing ${list.themes.length} of ${list.total} themes — the list was truncated._`]
            : []),
          "",
          "Switch with `/themes <id>` or Settings > Theme.",
        ].join("\n"),
      );
    }
    const match = list.themes.find(
      (t) => t.id.toLowerCase() === name || t.label.toLowerCase() === name,
    );
    if (!match) {
      return ok(
        `Unknown theme \`${name}\`. Available: ${list.themes.map((t) => `\`${t.id}\``).join(", ")}.`,
      );
    }
    // Persist and apply through the appearance store: a `vscode:` id survives a
    // reload because the server's effective selection is read back on startup,
    // while a builtin name still routes through the legacy /api/theme palette.
    await setColorThemeId(match.id);
    return ok(`**Theme:** ${match.label} (\`${match.id}\`).`);
  } catch (err) {
    return fail("/themes", err);
  }
}

// ─── /search, /find — open the in-chat find bar ─────────────────────────────

function handleSearch(args: string): CommandResult {
  const query = args.trim();
  // ChatPanel owns the find bar state and listens for this event; each tab
  // guards on its own visibility. Mirrors the TUI's /search <query>.
  window.dispatchEvent(new CustomEvent("ocode:open-chat-search", { detail: { query } }));
  return ok(
    query
      ? `Find bar opened for **${query}**.`
      : "Find bar opened. Type to search this conversation (Ctrl/Cmd+F also works).",
  );
}

// ─── TUI-only command pointers ──────────────────────────────────────────────

function handleTuiOnly(name: string, reason: string): CommandResult {
  return ok(`**${name}** is not available in the web/desktop UI. ${reason}`);
}

function handleSecretHelp(args: string, ctx: CommandContext): CommandResult {
  const sub = args.trim().toLowerCase();
  if (!sub || sub === "status") {
    return ok(
      [
        `**/secret** encrypts/decrypts files in place — the web UI does this from the **Files** tab: right-click a file (or folder) → **Encrypt / Decrypt**.`,
        "",
        "The TUI's `/secret <init|encrypt|decrypt|rekey>` runs the interactive CLI, which needs a local terminal.",
        ctx.projectPath ? `\nProject: \`${ctx.projectPath}\`` : "",
      ].join("\n"),
    );
  }
  return handleTuiOnly("/secret", "Use the Files tab context menu (Encrypt / Decrypt), or run `ocode secret` in a terminal.");
}
