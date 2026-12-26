import { useState, useEffect, useRef } from "react";
import { api, apiPath, authHeaders, type DiscoveryConfig } from "../../api/client";
import { useChatSelector, useChatDispatch, getSessionSlice } from "../../stores/chatStore";
import { useProjectState } from "../../stores/projectStore";
import { resolveSessionHost } from "../../hooks/useSessionHost";
import { eventBus } from "../../lib/eventBus";
import { branchFromGitStatusEvent } from "../../lib/gitStatusEvent";
import { reportActionError } from "../../lib/actionErrors";
import { truncateTitle } from "../../lib/title";
import { matchesKeywords, parseKeywords } from "../../lib/keywordFilter";
import { Input } from "../ui/input";
import { Button } from "../ui/button";
import ConfirmDialog from "../common/ConfirmDialog";
import { setSpeechSummaryConfig, speechSummaryDisplay } from "../../lib/speechSummaryConfig";
import { useSpeechOptional } from "../Speech/SpeechProvider";
import type { AgentInfo, LSPStatus, MCPStatus, ManageableSkill } from "../../api/types";
import { reloadDynamicCommands, setDynamicCommandsScope } from "../Chat/commands";
import { PluginsPanelHost, type PluginsPanelHostHandle } from "./PluginsPanelHost";
import SidebarTodoSection from "./SidebarTodoSection";
import ReasoningLevelSelector from "./ReasoningLevelSelector";
import {
  Bot,
  ChevronDown,
  ChevronRight,
  Hash,
  Zap,
  Target,
  GitBranch,
  FolderTree,
  Puzzle,
  Radio,
  Loader2,
  BookOpen,
  X,
} from "lucide-react";

interface Props {
  isOpen: boolean;
  onClose: () => void;
  activeAgent: string;
  onModelClick?: (tab: "main" | "small" | "advisor" | "permission" | "explorer" | "context" | "autocontinue" | "speechsummary") => void;
  // When true the sidebar becomes a fixed overlay (right side) with a backdrop
  // instead of pushing the chat column. Used for the mobile layout (≤767px).
  isMobile?: boolean;
}

interface ConfigState {
  model: string;
  // Process-level defaults for fields that also live on the per-session
  // TUIStatus snapshot. A brand-new session tab has no snapshot yet (it's
  // only created once the first message lands), so these preinit the
  // sidebar instead of it showing blank/"off" until then. tuiStatus, once
  // present, always wins — see the `tuiStatus?.x ?? config.x` fallbacks below.
  thinkingBudget?: number;
  permissionModel?: string;
  permissionModelEnabled?: boolean;
  yolo?: boolean;
  defaultPermissionMode?: string;
  recapModel?: string;
  recapModelEnabled?: boolean;
  contextMaxTokens?: number;
  // Pre-session fallback for the Extra Dirs list. A live session's TUI status
  // snapshot carries extra_allowed_paths; a brand-new/draft tab has no snapshot
  // yet, so seed from the host's persisted config until one exists.
  extraDirs?: string[];
  advisorModel?: string;
  advisorEnabled?: boolean;
  smallModel?: string;
  smallModelEnabled?: boolean;
  explorerModel?: string;
  explorerModelEnabled?: boolean;
  contextModel?: string;
  contextModelEnabled?: boolean;
  // Auto-continue: process-level defaults backing the sidebar row before a
  // session's TUIStatus snapshot exists (tuiStatus wins once present).
  autoContinueModel?: string;
  autoContinueEnabled?: boolean;
  // Speech-summary row. Unlike every field above, the speech-summary block is
  // persisted GLOBAL config with no per-session TUIStatus counterpart, so this
  // is the only source for both halves of the row.
  speechSummaryModel?: string;
  speechSummaryEnabled?: boolean;
}

// Expanded/collapsed state of the sidebar sections. Persisted to localStorage
// (versioned key, same pattern as the session tabs in projectStore) so the
// user's layout survives reloads. Models/Theme/Tools/Paths sections moved to
// the Settings tab (v2 key so removed section keys don't linger in old state).
const SIDEBAR_SECTIONS_KEY = "ocode.ui.sidebar.v2";

const DEFAULT_SECTIONS: Record<string, boolean> = {
  agent: true,
  context: true,
  lsp: false,
  todo: false,
  git: true,
  permissions: true,
  mcp: false,
  skills: false,
  extra_dirs: false,
};

function loadExpandedSections(): Record<string, boolean> {
  try {
    const raw = window.localStorage.getItem(SIDEBAR_SECTIONS_KEY);
    if (!raw) return DEFAULT_SECTIONS;
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return DEFAULT_SECTIONS;
    // Merge so newly added sections inherit their defaults instead of
    // silently collapsing.
    return { ...DEFAULT_SECTIONS, ...parsed };
  } catch (err) {
    console.error("Failed to load sidebar sections:", err);
    return DEFAULT_SECTIONS;
  }
}

export default function CoworkSidebar({
  isOpen,
  onClose,
  activeAgent,
  onModelClick,
  isMobile,
}: Props) {
  const [titleExpanded, setTitleExpanded] = useState(false);
  // Per-server "reveal the full failure detail" toggle for the LSP section, keyed
  // by the same string as the row key (`root-cmd`). Mirrors the session-title
  // expand above; per-server rather than one global flag so expanding one
  // server's error does not expand every other row.
  const [expandedLspDetails, setExpandedLspDetails] = useState<Record<string, boolean>>({});
  const [agents, setAgents] = useState<AgentInfo[]>([]);
  const [config, setConfig] = useState<ConfigState>({
    model: "",
  });
  const [expandedSections, setExpandedSections] =
    useState<Record<string, boolean>>(loadExpandedSections);
  const projectState = useProjectState();
  const [gitBranch, setGitBranch] = useState<string>("");
  const [permLoading, setPermLoading] = useState(false);
  const [advisorLoading, setAdvisorLoading] = useState(false);
  const [smallLoading, setSmallLoading] = useState(false);
  const [explorerLoading, setExplorerLoading] = useState(false);
  const [contextLoading, setContextLoading] = useState(false);
  const [autoContinueLoading, setAutoContinueLoading] = useState(false);
  const [newExtraDir, setNewExtraDir] = useState("");
  const [addingExtraDir, setAddingExtraDir] = useState(false);
  const [extraDirToRemove, setExtraDirToRemove] = useState<string | null>(null);
  const [speechSummaryLoading, setSummaryLoading] = useState(false);
  // Full discovery config (not just the enabled flag): the PUT replaces the
  // whole block, so a sidebar toggle must round-trip embedding model/backend,
  // pinned skills and ignore paths untouched. null until the fetch resolves.
  const [discoveryCfg, setDiscoveryCfg] = useState<DiscoveryConfig | null>(null);
  const [discoveryLoading, setDiscoveryLoading] = useState(false);
  // Permission-mode cycling (normal → yolo → locked → sandbox). Hoisted with
  // the other hooks: hooks must run unconditionally before any early return
  // (collapsing the sidebar returns null on desktop) or React throws
  // "Rendered fewer hooks than expected" (minified error #300).
  const [modeLoading, setModeLoading] = useState(false);
  // Locally-tracked active agent. The `activeAgent` prop is fixed by the
  // parent, so switching agents is reflected via this optimistic state.
  const [selectedAgent, setSelectedAgent] = useState<string>(activeAgent);
  const [agentBusy, setAgentBusy] = useState(false);
  const pluginsPanelRef = useRef<PluginsPanelHostHandle>(null);
  // MCP servers for the active chat + which one is mid-toggle. The list is
  // session-scoped (the server applies this chat's per-session overrides), so
  // the sidebar reflects the toggle state for THIS conversation.
  const [mcpServers, setMcpServers] = useState<MCPStatus[]>([]);
  const [mcpBusy, setMcpBusy] = useState<string | null>(null);
  const [mcpReloading, setMcpReloading] = useState(false);
  // Skills for the active project, with their effective enabled state. "Enabled"
  // means DISCOVERABLE (catalog / discovery corpus / Kaizen digest / slash list,
  // and loadable by the skill tool). Disabled skills stay in this list so they
  // can be switched back on, and disabling never retracts a skill body that was
  // already attached to the running conversation.
  const [skills, setSkills] = useState<ManageableSkill[]>([]);
  const [skillsLoading, setSkillsLoading] = useState(false);
  const [skillBusy, setSkillBusy] = useState<string | null>(null);
  const [skillQuery, setSkillQuery] = useState("");

  const [titleGenerating, setTitleGenerating] = useState(false);
  const dispatch = useChatDispatch();
  const globalAdvisorModel = useChatSelector((s) => s.advisorModel);
  const globalAdvisorEnabled = useChatSelector((s) => s.advisorEnabled);
  const globalSmallModel = useChatSelector((s) => s.smallModel);
  const globalSmallModelEnabled = useChatSelector((s) => s.smallModelEnabled);
  const { activeTabId: sessionId } = projectState;
  // Draft ("new-*") tabs have no server session yet; never send their id as a
  // session_id to endpoints that resolve a real project root.
  const realSessionId = sessionId && !sessionId.startsWith("new-") ? sessionId : undefined;
  const activeProject = projectState.state.activeProject ?? null;
  // SSH/WSL host for the active session (undefined for local). Session-scoped
  // API calls below must route through /api/remote/{host} for a remote
  // project, or they hit the local server and return the wrong data.
  const sessionHost = resolveSessionHost(projectState.state, sessionId ?? undefined);
  // Speech-summary is a persisted global config owned at runtime by
  // SpeechProvider (the speak path reads it). Prefer the provider so this row
  // and the Settings/model-picker writes cannot drift apart; fall back to the
  // local fetch when the sidebar is rendered without a provider (isolated
  // tests).
  const speech = useSpeechOptional();
  // `sessionModel` is the per-session slice field — a draft tab's locally-picked
  // model before the session exists server-side (see SessionSlice.model). The
  // authoritative model for a real session is `tuiStatus.main_model`, which is
  // that tab's own status snapshot (per-session since the multiproject event
  // work), so switching tabs shows each session's own model, not one global.
  const tuiStatus = useChatSelector((s) => getSessionSlice(s, sessionId).tuiStatus);
  const sessionModel = useChatSelector((s) => getSessionSlice(s, sessionId).model);
  const sessionAdvisorModel = useChatSelector((s) => getSessionSlice(s, sessionId).advisorModel);
  const sessionAdvisorEnabled = useChatSelector((s) => getSessionSlice(s, sessionId).advisorEnabled);
  // A loaded session's advisor_model is authoritative (empty = built-in
  // default); only a draft/pre-session tab falls back to the new-chat default.
  const advisorModelLabel =
    sessionAdvisorModel !== undefined
      ? sessionAdvisorModel || "(default)"
      : tuiStatus
        ? tuiStatus.advisor_model || "(default)"
        : config.advisorModel || globalAdvisorModel || "(default)";
  const sessionAutoContinueEnabled = useChatSelector((s) => getSessionSlice(s, sessionId).autoContinueEnabled);
  // Draft ("new-*") tab's locally-picked permission mode. Hook lives here
  // (before the early return below) to respect the rules of hooks.
  const draftPermissionMode = useChatSelector(
    (s) => getSessionSlice(s, sessionId).permissionMode,
  );
  const effectiveModel = tuiStatus?.main_model || sessionModel || "";
  // This tab's advisor on/off. Precedence: a pending optimistic flip (visible
  // during the PUT round trip) → the session's own snapshot → the process
  // default backing a draft/pre-session tab. `tuiStatus.advisor_enabled` is
  // per-session (stamped by applySessionAdvisorFields), so switching tabs shows
  // each chat's own gate instead of one global value.
  const advisorOn =
    sessionAdvisorEnabled ??
    tuiStatus?.advisor_enabled ??
    config.advisorEnabled ??
    globalAdvisorEnabled;
  const autoContinueOn =
    sessionAutoContinueEnabled ??
    tuiStatus?.auto_continue_enabled ??
    config.autoContinueEnabled ??
    false;
  // The speech-summary block has no per-session snapshot, so the persisted
  // the only source — no `tuiStatus?.x ?? config.x` chain, unlike the rows above.
  // Undefined until the fetch resolves, which renders as off exactly like the
  // other rows' pre-snapshot state. When the provider owns it, read from there:
  // the provider updates on a model pick (which this sidebar never sees) so the
  // row cannot keep showing "(auto: …)" after a pick.
  const speechSummaryOn = speech ? speech.summaryEnabled : config.speechSummaryEnabled ?? false;
  const speechSummaryModel = speech ? speech.summaryModel : config.speechSummaryModel;

  // ── Session title display — mirrors TUI's sidebarDisplayTitle() ────────────
  // Priority: explicit session_title → first user prompt (truncated) → "Untitled".
  // Truncation mirrors the TUI/server's maxGeneratedTitleLen (80 chars) and
  // collapses newlines so the header stays single-line (web uses line-clamp-3
  // instead of TUI's wordWrap, but the underlying title string is the same).
  // Fallback: first visible user message, excluding slash commands (mirrors
  // TUI's isCommandHistoryMessage / firstUserPromptText). Slash-only sessions
  // intentionally show no title until a real prompt or LLM title exists. The
  // selector returns the final string so the sidebar re-renders only when the
  // title changes, not on every streamed token that grows `messages`.
  const fallbackTitle = useChatSelector((s) => {
    const { messages } = getSessionSlice(s, sessionId);
    for (const m of messages) {
      const text = m.content?.trim() || "";
      if (m.role === "user" && text && !text.startsWith("/")) {
        return truncateTitle(text, 80);
      }
    }
    if (messages.length === 0) return "Untitled";
    return "";
  });
  const displayTitle = (() => {
    const rawTitle = tuiStatus?.session_title?.trim() || "";
    if (rawTitle) return truncateTitle(rawTitle, 80);
    return fallbackTitle;
  })();

  const canGenerateTitle = !!sessionId && !sessionId.startsWith("new-");

  const handleGenerateTitle = async () => {
    if (!sessionId || titleGenerating) return;
    setTitleGenerating(true);
    try {
      const res = await api.generateSessionTitle(sessionId);
      if (res?.title) {
        const newStatus = { ...(tuiStatus || {}), session_title: res.title } as typeof tuiStatus;
        dispatch({ type: "SET_TUI_STATUS", sessionId, status: newStatus! });
        projectState.dispatch({ type: "UPDATE_TAB_TITLE", id: sessionId, title: res.title, manual: true });
      } else if (sessionId) {
        // Fallback: refetch status so the SSE broadcast path still updates the tab
        const st = await api.getSessionStatus(sessionId, sessionHost).catch(() => null);
        if (st?.session_title) {
          dispatch({ type: "SET_TUI_STATUS", sessionId, status: st as any });
          projectState.dispatch({ type: "UPDATE_TAB_TITLE", id: sessionId, title: st.session_title, manual: true });
        }
      }
    } catch (e) {
      console.error("generate title failed", e);
    } finally {
      setTitleGenerating(false);
    }
  };

  // Git branch comes from `git_status` events on the shared bus (the server's
  // subscriber-aware watcher emits an initial snapshot for viewed projects and
  // on change — no 10s polling). A one-shot fetch seeds the render for the
  // case where the watcher hasn't ticked for this project yet.
  useEffect(() => {
    let cancelled = false;
    const fetchBranch = async () => {
      try {
        // Seed for the active project, not the server workdir — the legacy
        // no-param form reports the workdir's repo.
        const qs = activeProject
          ? `?project=${encodeURIComponent(activeProject.path)}`
          : "";
        const res = await fetch(apiPath(`/api/git/status${qs}`), { headers: authHeaders() });
        const data = await res.json();
        if (!cancelled && data.branch) setGitBranch(data.branch);
      } catch (err) {
        console.error("Failed to fetch git branch:", err);
      }
    };
    fetchBranch();
    const off = eventBus.on("git_status", (env) => {
      // The git section reflects the active project; events for other viewed
      // projects (another tab in a different project) are ignored.
      if (env.project && activeProject && env.project !== activeProject.path) return;
      const branch = branchFromGitStatusEvent(env);
      if (branch) setGitBranch(branch);
    });
    return () => {
      cancelled = true;
      off();
    };
  }, [activeProject?.path]);

  // MCP servers for the active chat. Session-scoped so the list reflects this
  // chat's per-session overrides; a draft ("new-*") tab has no server session
  // yet, so it shows the process-wide config and the first toggle rides the
  // session created with the first message.
  useEffect(() => {
    let cancelled = false;
    const sid = sessionId && !sessionId.startsWith("new-") ? sessionId : undefined;
    // Optional call: MCP listing is sidebar decoration, so a client without the
    // endpoint (older server, partial test mock) leaves the section empty rather
    // than crashing the whole chat sidebar.
    api
      .getMCP?.(sessionHost, sid)
      ?.then((servers) => {
        if (!cancelled) setMcpServers(servers);
      })
      ?.catch(console.error);
    return () => {
      cancelled = true;
    };
  }, [sessionHost, sessionId]);

  // Skills for the active project. A session id resolves the project root on the
  // server that owns it (canonical, home-expanded — important for remote
  // projects); the path is a fallback for a draft tab that has no session yet.
  useEffect(() => {
    let cancelled = false;
    setSkillsLoading(true);
    // Optional call so an older server / partial test mock leaves the section
    // empty instead of breaking the whole sidebar.
    api
      .getManageableSkills?.(sessionHost, activeProject?.path)
      ?.then((res) => {
        if (!cancelled) setSkills(res.skills ?? []);
        // The slash list follows the active project, so a skill disabled for
        // THIS project is not offered in its slash menu.
        if (!cancelled) {
          void setDynamicCommandsScope({ host: sessionHost, projectPath: activeProject?.path }).catch(
            console.error,
          );
        }
      })
      ?.catch((e) => {
        console.error("failed to load skills", e);
      })
      ?.finally(() => {
        if (!cancelled) setSkillsLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [sessionHost, sessionId, activeProject?.path]);

  useEffect(() => {
    api.listAgents(sessionHost).then(setAgents).catch(console.error);

    // Fetch the main model name plus the other process-level defaults that
    // back the pre-session sidebar fallbacks (see ConfigState). These are
    // session-scoped on the wire (host) because the values that matter are the
    // ones on the SERVER THAT RUNS THE SESSION — a remote SSH project's
    // defaults live on the remote, and reading the local server's config would
    // show the wrong model/gate for every row.
    Promise.all([
      api.getConfigModel(sessionHost).catch(() => null),
      api.getThinkingBudget(sessionHost).catch(() => null),
      api.getPermissionModel(sessionHost).catch(() => null),
      api.getYolo(undefined, sessionHost).catch(() => null),
      (api.getPermissionModeConfig?.(sessionHost) as Promise<any> | undefined)?.catch?.(() => null) ?? Promise.resolve(null),
      api.getRecapConfig(sessionHost).catch(() => null),
      api.getAdvisor(sessionHost).catch(() => null),
      api.getAdvisorEnabled(undefined, sessionHost).catch(() => null),
      api.getSmallModelWithEnabled(sessionHost).catch(() => null),
      api.getExplorerModel(sessionHost).catch(() => null),
      api.getContextModel(sessionHost).catch(() => null),
      api.getAutoContinue(undefined, sessionHost).catch(() => null),
      // Speech-summary settings are a persisted global config (no per-session
      // snapshot), but they still belong to the HOST that runs the session —
      // a remote project's summary model lives on the remote.
      api.getSpeechSummaryConfig(sessionHost).catch(() => null),
      // Discovery is not part of the per-session TUI status snapshot, so the
      // sidebar row seeds itself from the persisted config endpoint (same one
      // the Settings → Discovery tab and /discover write).
      api.getDiscoveryConfig(sessionHost).catch(() => null),
      // Extra allowed paths for the Extra Dirs section, scoped to the active
      // project (and the host that runs it).
      api.getPathsConfig(sessionHost, activeProject?.path, realSessionId).catch(() => null),
    ])
      .then(([modelRes, thinkingRes, permRes, yoloRes, permModeConfigRes, recapRes, advisorRes, advisorEnabledRes, smallRes, explorerRes, contextRes, autoContinueRes, speechRes, discoveryRes, pathsRes]) => {
        setConfig({
          model: modelRes?.model || "",
          thinkingBudget: thinkingRes?.budget,
          permissionModel: permRes?.model,
          permissionModelEnabled: permRes?.enabled,
          yolo: yoloRes?.yolo,
          defaultPermissionMode: permModeConfigRes?.mode,
          recapModel: recapRes?.recap_model,
          recapModelEnabled: recapRes?.recap_model_enabled,
          contextMaxTokens: modelRes?.context_max_tokens,
          advisorModel: advisorRes?.model || "",
          advisorEnabled: advisorEnabledRes?.enabled,
          smallModel: smallRes?.model || "",
          smallModelEnabled: smallRes?.enabled,
          explorerModel: explorerRes?.model || "",
          explorerModelEnabled: explorerRes?.enabled,
          contextModel: contextRes?.model || "",
          contextModelEnabled: contextRes?.enabled,
          autoContinueModel: autoContinueRes?.model || "",
          autoContinueEnabled: autoContinueRes?.enabled,
          // Guard on a real payload so a partially-mocked / errored response
          // never renders a bogus ●on for a block the server never returned.
          speechSummaryModel: speechRes?.model || "",
          speechSummaryEnabled: typeof speechRes?.enabled === "boolean" ? speechRes.enabled : undefined,
          extraDirs: pathsRes?.extra_allowed_paths,
        });
        // Guard against partially-mocked / malformed responses (the boolean
        // check requires a real payload) so the row never renders a bogus
        // ○off for a config the server never returned.
        if (discoveryRes && typeof discoveryRes.enabled === "boolean") {
          setDiscoveryCfg(discoveryRes);
        }
      })
      .catch(console.error);
    // `sessionHost` is required here: the initial project may have no active
    // session yet (host undefined), and the host resolves once a remote tab is
    // activated — without it in deps the sidebar would keep showing the local
    // server's defaults for a remote project.
  }, [sessionHost, realSessionId, activeProject?.path]);

  // Refetch the persisted default permission mode when Settings changes it, so a
  // newly created chat reflects the new default without a page reload/restart.
  useEffect(() => {
    const handler = () => {
      const p = api.getPermissionModeConfig?.(sessionHost) as Promise<any> | undefined;
      if (p) {
        p.then((res: any) => {
          if (res?.mode) {
            setConfig((prev) => ({ ...prev, defaultPermissionMode: res.mode }));
          }
        }).catch(console.error);
      }
    };
    window.addEventListener("ocode:permission-mode-config-changed", handler);
    return () => window.removeEventListener("ocode:permission-mode-config-changed", handler);
  }, [sessionHost]);

  const currentAgent = agents.find((a) => a.name === selectedAgent);

  // Persist the expanded/collapsed section layout so it survives reloads.
  useEffect(() => {
    try {
      window.localStorage.setItem(SIDEBAR_SECTIONS_KEY, JSON.stringify(expandedSections));
    } catch (err) {
      console.error("Failed to persist sidebar sections:", err);
    }
  }, [expandedSections]);

  const toggleSection = (section: string) => {
    setExpandedSections((prev) => ({ ...prev, [section]: !prev[section] }));
  };

  // Switch the active agent for the current session. Optimistically updates the
  // displayed agent; rolls back if the request fails.
  const switchAgent = (name: string) => {
    if (!name || name === selectedAgent) return;
    const prev = selectedAgent;
    setSelectedAgent(name);
    setAgentBusy(true);
    api
      .setAgent(name, sessionId || undefined, sessionHost)
      .catch((err) => {
        console.error("failed to switch agent", err);
        reportActionError(err, "Switching agent");
        setSelectedAgent(prev);
      })
      .finally(() => setAgentBusy(false));
  };

  // Context usage from the per-session status snapshot (populated by the
  // fetch-on-activation status fetch and patched by bus `status` events).
  const contextCurrent = tuiStatus?.context_current_tokens ?? 0;
  const contextMax = tuiStatus?.context_max_tokens ?? config.contextMaxTokens ?? 0;
  const contextModel = tuiStatus?.context_model || effectiveModel || config.model;
  const contextPct =
    contextMax > 0
      ? Math.min(100, Math.round((contextCurrent / contextMax) * 100))
      : 0;
  const inputTokens = tuiStatus?.input_tokens ?? 0;
  const outputTokens = tuiStatus?.output_tokens ?? 0;
  const cachedTokens = tuiStatus?.cached_tokens ?? 0;
  const totalTokens = tuiStatus?.total_tokens ?? 0;
  // Cache hit rate, mirroring the TUI sidebar's "Cache <n> (<pct>%)" line:
  // cached reads+writes over the full prompt. `input_tokens` already excludes
  // cache reads (NormalizedPromptTokens), so the denominator is input+cached.
  const cacheDenom = inputTokens + cachedTokens;
  const cachePct =
    cacheDenom > 0 ? Math.round((cachedTokens / cacheDenom) * 100) : 0;
  const activeRoot = tuiStatus?.cwd ?? "";
  // Extra allowed paths shown in the Extra Dirs section. A live session's
  // status snapshot is authoritative — INCLUDING when its list is empty, which
  // the server omits (json `omitempty`). So an empty snapshot must NOT fall
  // through to the mount-time config, or a dir removed mid-session would
  // reappear from the stale config. The config branch is the restored original
  // behavior (the pre-removal section read `tuiStatus?.extra_allowed_paths ??
  // config.extraDirs ?? []`): it seeds the list for a tab that has no status
  // snapshot yet, and yields to the snapshot the moment one arrives.
  const extraDirs: string[] = tuiStatus
    ? tuiStatus.extra_allowed_paths ?? []
    : config.extraDirs ?? [];
  const lspServers: LSPStatus[] = (tuiStatus?.lsp_servers ?? []).filter(
    (s) => activeRoot === "" || s.root === activeRoot || (s.root === "" && activeRoot === ".")
  );

  // Short discovery status shown next to ●on, mirroring the TUI sidebar row:
  // local backend → server state, http backend → embedding model, else "ready".
  const discoveryStatus = (() => {
    if (!discoveryCfg) return "";
    if (discoveryCfg.embedding_backend === "local") {
      return discoveryCfg.local_model_status || "ready";
    }
    return discoveryCfg.embedding_model || "ready";
  })();

  // On mobile the sidebar is always mounted (so it can slide); when closed it
  // sits off-screen. On desktop it is fully removed when closed so the chat
  // column reclaims the space (push layout).
  if (!isOpen && !isMobile) return null;

  // The effective list is the server's answer. A live session's snapshot wins
  // over config while it exists, so patch it too or the row shows stale data.
  const applyExtraDirs = (list: string[]) => {
    setConfig((prev) => ({ ...prev, extraDirs: list }));
    if (sessionId && !isDraftTab && tuiStatus) {
      dispatch({ type: "SET_TUI_STATUS", sessionId, status: { ...tuiStatus, extra_allowed_paths: list } });
    }
  };

  const addExtraDir = async () => {
    const path = newExtraDir.trim();
    if (path === "") return;
    setAddingExtraDir(true);
    try {
      const res = await api.addExtraAllowedPath(path, sessionHost, activeProject?.path, realSessionId);
      setNewExtraDir("");
      applyExtraDirs(res.extra_allowed_paths);
    } catch (e) {
      console.error("add extra dir error", e);
      reportActionError(e, "Adding an extra dir");
    } finally {
      setAddingExtraDir(false);
    }
  };

  // Rejects on failure: ConfirmDialog then keeps itself open and shows the error.
  const removeExtraDir = async () => {
    if (extraDirToRemove === null) return;
    const res = await api.removeExtraAllowedPath(extraDirToRemove, sessionHost, activeProject?.path, realSessionId);
    setExtraDirToRemove(null);
    applyExtraDirs(res.extra_allowed_paths);
  };

  // Current permission mode for THIS tab. A real session's own status snapshot
  // is authoritative; a draft ("new-*") tab has none yet, so fall back to its
  // locally-picked mode, then the process default. Never read another tab's
  // mode: that is what made yolo look global.
  const isDraftTab = !!sessionId && sessionId.startsWith("new-");

  const currentMode =
    tuiStatus?.permission_mode ||
    draftPermissionMode ||
    (config.defaultPermissionMode || "normal");

  // Cycle permission mode for this tab only: normal → yolo → locked → sandbox
  // → normal. A real session PUTs the scoped override; a draft tab has no
  // server session yet, so the pick is held locally and sent with the first
  // message (api.chat's permission_mode), which persists it at creation.
  const cycleMode = async () => {
    const order = ["normal", "yolo", "locked", "sandbox"];
    const idx = order.indexOf(currentMode);
    const next = order[(idx + 1) % order.length];
    setModeLoading(true);
    try {
      if (!sessionId || isDraftTab) {
        if (sessionId) {
          dispatch({ type: "SET_SESSION_PERMISSION_MODE", sessionId, mode: next });
        }
      } else {
        await api.setPermissionMode(next, sessionId, sessionHost);
        const status = await api.getSessionStatus(sessionId, sessionHost);
        dispatch({ type: "SET_TUI_STATUS", sessionId, status });
      }
    } catch (e) {
      console.error("set permission mode error", e);
      reportActionError(e, "Changing permission mode");
    } finally {
      setModeLoading(false);
    }
  };


  const togglePermEnabled = async () => {
    const enabled = !(tuiStatus?.permission_auto_allow ?? config.permissionModelEnabled);
    setPermLoading(true);
    try {
      await api.setPermissionModelEnabled(enabled, sessionHost);
      if (sessionId) {
        const status = await api.getSessionStatus(sessionId, sessionHost);
        dispatch({ type: "SET_TUI_STATUS", sessionId, status });
      } else {
        setConfig((prev) => ({ ...prev, permissionModelEnabled: enabled }));
      }
    } catch (e) {
      console.error("toggle perm enabled error", e);
      reportActionError(e, "Toggling auto-permission");
    } finally {
      setPermLoading(false);
    }
  };

  const toggleAdvisor = async () => {
    const current = advisorOn;
    const next = !current;
    setAdvisorLoading(true);
    // A real session's toggle is scoped to that tab and persisted per session
    // by the server, so it must not clobber the shared global default that
    // backs draft/pre-session tabs. Only the fallback path writes the store.
    const targetSessionId = sessionId && !isDraftTab ? sessionId : undefined;
    if (targetSessionId) {
      // Optimistic per-session flip so the checkbox moves on click instead of
      // waiting for the PUT + snapshot round trip. The reducer clears it once a
      // snapshot confirms the same value; a racing background poll that still
      // disagrees leaves it in place rather than flashing back.
      dispatch({ type: "SET_SESSION_ADVISOR_ENABLED", sessionId: targetSessionId, enabled: next });
    } else {
      dispatch({ type: "SET_ADVISOR_ENABLED", enabled: next });
    }
    try {
      // Pass the host only when present so a local call stays byte-identical;
      // a remote project's session must reach that host's server.
      await api.setAdvisorEnabled(next, targetSessionId, ...(sessionHost ? [sessionHost] : []));
      if (targetSessionId) {
        const status = await api.getSessionStatus(targetSessionId, sessionHost);
        dispatch({ type: "SET_TUI_STATUS", sessionId: targetSessionId, status });
        // The refetch is authoritative (the server persists synchronously
        // before the PUT returns), so retire the optimistic shadow now. The
        // reducer's keep-on-disagreement rule only needs to cover polls that
        // raced the in-flight PUT; a snapshot fetched after completion must
        // always win, even in the pathological partial-write case.
        dispatch({ type: "SET_SESSION_ADVISOR_ENABLED", sessionId: targetSessionId, enabled: undefined });
      } else {
        setConfig((prev) => ({ ...prev, advisorEnabled: next }));
      }
    } catch (e) {
      console.error("toggle advisor error", e);
      reportActionError(e, "Toggling the advisor");
      if (targetSessionId) {
        // Revert the optimistic flip, then refetch so the sidebar shows the
        // value actually in effect (the PUT may have partially applied).
        dispatch({ type: "SET_SESSION_ADVISOR_ENABLED", sessionId: targetSessionId, enabled: current });
        api
          .getSessionStatus(targetSessionId, sessionHost)
          .then((status) => {
            dispatch({ type: "SET_TUI_STATUS", sessionId: targetSessionId, status });
            dispatch({ type: "SET_SESSION_ADVISOR_ENABLED", sessionId: targetSessionId, enabled: undefined });
          })
          .catch(() => {});
      } else {
        dispatch({ type: "SET_ADVISOR_ENABLED", enabled: current ?? true });
      }
    } finally {
      setAdvisorLoading(false);
    }
  };

  const toggleSmall = async () => {
    const current = tuiStatus?.small_model_enabled ?? config.smallModelEnabled ?? globalSmallModelEnabled;
    const next = !current;
    setSmallLoading(true);
    dispatch({ type: "SET_SMALL_MODEL_ENABLED", enabled: next });
    try {
      // `sessionHost`: the small-model gate is process-global ON THE SERVER
      // THAT RUNS THE SESSION. Without it a remote tab's toggle wrote the
      // local server's config, then refetched the remote status — which was
      // unchanged — so the toggle looked completely inert.
      await api.setSmallModelEnabled(next, sessionHost);
      if (sessionId) {
        const status = await api.getSessionStatus(sessionId, sessionHost);
        dispatch({ type: "SET_TUI_STATUS", sessionId, status });
      } else {
        setConfig((prev) => ({ ...prev, smallModelEnabled: next }));
      }
    } catch (e) {
      console.error("toggle small model error", e);
      reportActionError(e, "Toggling the small model");
      dispatch({ type: "SET_SMALL_MODEL_ENABLED", enabled: current ?? false });
    } finally {
      setSmallLoading(false);
    }
  };

  const toggleExplorer = async () => {
    const current = tuiStatus?.explorer_model_enabled ?? config.explorerModelEnabled ?? false;
    const next = !current;
    setExplorerLoading(true);
    try {
      await api.setExplorerModelEnabled(next, sessionHost);
      if (sessionId) {
        const status = await api.getSessionStatus(sessionId, sessionHost);
        dispatch({ type: "SET_TUI_STATUS", sessionId, status });
      } else {
        setConfig((prev) => ({ ...prev, explorerModelEnabled: next }));
      }
    } catch (e) {
      console.error("toggle explorer model error", e);
      reportActionError(e, "Toggling the explorer model");
    } finally {
      setExplorerLoading(false);
    }
  };

  const toggleContext = async () => {
    const current = tuiStatus?.context_agent_model_enabled ?? config.contextModelEnabled ?? false;
    const next = !current;
    setContextLoading(true);
    try {
      await api.setContextModelEnabled(next, sessionHost);
      if (sessionId) {
        const status = await api.getSessionStatus(sessionId, sessionHost);
        dispatch({ type: "SET_TUI_STATUS", sessionId, status });
      } else {
        setConfig((prev) => ({ ...prev, contextModelEnabled: next }));
      }
    } catch (e) {
      console.error("toggle context model error", e);
      reportActionError(e, "Toggling the context model");
    } finally {
      setContextLoading(false);
    }
  };

  // Auto-continue on/off: PUT /api/config/ocode/autocontinue {enabled}, the
  // same persisted global gate the TUI's sidebar row and /autocontinue write.
  // The handler also broadcasts a fresh status snapshot, so a refetch keeps
  // every open sidebar in sync.
  const toggleAutoContinue = async () => {
    const current = autoContinueOn;
    const next = !current;
    setAutoContinueLoading(true);
    const targetSessionId = sessionId && !isDraftTab ? sessionId : undefined;
    if (targetSessionId) {
      dispatch({ type: "SET_SESSION_AUTO_CONTINUE_ENABLED", sessionId: targetSessionId, enabled: next });
    } else {
      setConfig((prev) => ({ ...prev, autoContinueEnabled: next }));
    }
    try {
      await api.setAutoContinue({ enabled: next }, targetSessionId, ...(sessionHost ? [sessionHost] : []));
      if (targetSessionId) {
        const status = await api.getSessionStatus(targetSessionId, sessionHost);
        dispatch({ type: "SET_TUI_STATUS", sessionId: targetSessionId, status });
        dispatch({ type: "SET_SESSION_AUTO_CONTINUE_ENABLED", sessionId: targetSessionId, enabled: undefined });
      }
    } catch (e) {
      console.error("toggle auto-continue error", e);
      reportActionError(e, "Toggling auto-continue");
      if (targetSessionId) {
        dispatch({ type: "SET_SESSION_AUTO_CONTINUE_ENABLED", sessionId: targetSessionId, enabled: current });
        api
          .getSessionStatus(targetSessionId, sessionHost)
          .then((status) => {
            dispatch({ type: "SET_TUI_STATUS", sessionId: targetSessionId, status });
            dispatch({ type: "SET_SESSION_AUTO_CONTINUE_ENABLED", sessionId: targetSessionId, enabled: undefined });
          })
          .catch(() => {});
      } else {
        setConfig((prev) => ({ ...prev, autoContinueEnabled: current }));
      }
    } finally {
      setAutoContinueLoading(false);
    }
  };

  // Speech-summary on/off. NOT the compaction gate: this flag decides whether
  // assistant text is shortened by a model before TTS reads it. It is
  // deliberately independent of `compact.enabled`.
  // the other rows: picking a model never touches the gate.
  //
  // Optimistic, like every other toggle here, but rolled back to the in-effect
  // value on failure so a rejected write cannot leave the row lying. Only
  // `enabled` is sent: PUT /api/config/ocode/speech-summary merges the present
  // onto the block read fresh from disk, so this cannot reset the threshold,
  // timeout and keep-recent settings the Settings form owns — and cannot revert
  // an edit another window made after this sidebar loaded.
  const toggleSpeechSummary = async () => {
    const current = speechSummaryOn;
    const next = !current;
    setSummaryLoading(true);
    // Optimistic. In production the provider owns the value and flips itself;
    // the local mirror keeps the no-provider fallback in step and is the
    // rollback source if the write fails. Only `enabled` is sent, and the
    // endpoint merges it onto the block read fresh from disk, so a concurrent
    // model pick (or another window) cannot be reverted.
    setConfig((prev) => ({ ...prev, speechSummaryEnabled: next }));
    try {
      const saved = speech
        ? await speech.setSummaryEnabled(next)
        : await setSpeechSummaryConfig({ enabled: next }, sessionHost);
      // The server's saved block is authoritative and carries the model too, so
      // this row picks up a pick made in the model dialog.
      setConfig((prev) => ({
        ...prev,
        speechSummaryEnabled: saved.enabled,
        speechSummaryModel: saved.model,
      }));
    } catch (e) {
      console.error("toggle speech summary error", e);
      reportActionError(e, "Toggling speech summarising");
      setConfig((prev) => ({ ...prev, speechSummaryEnabled: current }));
    } finally {
      setSummaryLoading(false);
    }
  };

  // Discovery on/off: PUT the WHOLE discovery config back with only `enabled`
  // flipped, so the embedding model/backend, pinned skills and ignore paths
  // survive. Mirrors the TUI sidebar's `discover:` row, which writes the same
  // persisted flag (config.SaveDiscoveryEnabled).
  const toggleDiscovery = async () => {
    if (!discoveryCfg) return;
    const next: DiscoveryConfig = { ...discoveryCfg, enabled: !discoveryCfg.enabled };
    setDiscoveryLoading(true);
    try {
      const saved = await api.setDiscoveryConfig(next, sessionHost);
      setDiscoveryCfg(saved && typeof saved.enabled === "boolean" ? saved : next);
    } catch (e) {
      console.error("toggle discovery error", e);
      reportActionError(e, "Toggling discovery");
    } finally {
      setDiscoveryLoading(false);
    }
  };

  // MCP server on/off for THIS chat. The server persists the process-wide
  // config (matching `/mcp`) and, when a session id is supplied, records a
  // per-session override + rebuilds only this chat's agent, so the new tool set
  // lands here without restarting the app or disturbing other chats. A draft
  // ("new-*") tab has no server session yet, so its first toggle just persists
  // globally and the created session inherits it.
  const toggleMcp = async (name: string) => {
    const server = mcpServers.find((s) => s.name === name);
    if (!server) return;
    const next = !server.enabled;
    setMcpBusy(name);
    // Optimistic flip so the switch responds immediately; the refetch below
    // reconciles with the server's authoritative state.
    setMcpServers((prev) =>
      prev.map((s) => (s.name === name ? { ...s, enabled: next } : s)),
    );
    try {
      const sid = sessionId && !sessionId.startsWith("new-") ? sessionId : undefined;
      await api.setMCPEnabled(name, next, sessionHost, sid);
      const fresh = await api.getMCP(sessionHost, sid);
      setMcpServers(fresh);
    } catch (e) {
      console.error("toggle mcp error", e);
      reportActionError(e, `Toggling MCP server ${name}`);
      // Roll back the optimistic flip on failure.
      setMcpServers((prev) =>
        prev.map((s) => (s.name === name ? { ...s, enabled: server.enabled } : s)),
      );
    } finally {
      setMcpBusy(null);
    }
  };

  const reloadAllMcp = async () => {
    setMcpReloading(true);
    try {
      const sid = sessionId && !sessionId.startsWith("new-") ? sessionId : undefined;
      // Stays "reloading" for the whole poll: the server finishes in the
      // background, and the list is only authoritative once it reports back.
      const res = await api.reloadMCPAndWait(sessionHost);
      if (res.status === "failed" && res.errors.length) {
        reportActionError(
          new Error(res.errors.join("; ")),
          "Reloading MCP servers",
        );
      }
      const fresh = await api.getMCP(sessionHost, sid);
      setMcpServers(fresh);
    } catch (e) {
      console.error("reload mcp error", e);
      reportActionError(e, "Reloading MCP servers");
    } finally {
      setMcpReloading(false);
    }
  };

  // Skill on/off for THIS project. The preference is written to the project's
  // .ocode/settings.json (the global config is the default layer), the server
  // rebuilds this chat's agent so the new catalog takes effect, and the slash
  // list is reloaded because it is a discovery surface too.
  const toggleSkill = async (name: string) => {
    const current = skills.find((s) => s.name === name);
    if (!current) return;
    const next = !current.enabled;
    setSkillBusy(name);
    // Optimistic flip; the refetch below reconciles with the server.
    setSkills((prev) =>
      prev.map((s) => (s.name === name ? { ...s, enabled: next } : s)),
    );
    try {
      const sid = sessionId && !sessionId.startsWith("new-") ? sessionId : undefined;
      await api.setSkillEnabled(name, next, sessionHost, activeProject?.path, sid);
      const fresh = await api.getManageableSkills(sessionHost, activeProject?.path);
      setSkills(fresh.skills ?? []);
      // A disabled skill must also disappear from the slash commands; a
      // re-enabled one must come back.
      void reloadDynamicCommands({ host: sessionHost, projectPath: activeProject?.path }).catch(
        console.error,
      );
    } catch (e) {
      console.error("toggle skill error", e);
      reportActionError(e, `Toggling skill ${name}`);
      setSkills((prev) =>
        prev.map((s) => (s.name === name ? { ...s, enabled: current.enabled } : s)),
      );
    } finally {
      setSkillBusy(null);
    }
  };

  // Enabled skills on top, disabled ones dimmed below (the server already sorts
  // this way; re-deriving keeps the contract if that ever changes).
  const orderedSkills = [...skills].sort((a, b) => {
    if (a.enabled !== b.enabled) return a.enabled ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
  const skillKeywords = parseKeywords(skillQuery);
  const visibleSkills = orderedSkills.filter((s) =>
    matchesKeywords([s.name, s.description, s.when_to_use, s.plugin].join(" "), skillKeywords),
  );
  const enabledSkillCount = skills.filter((s) => s.enabled).length;

  const content = (
    <>
      {/* Header */}
      <div className="flex items-center justify-between px-4 py-3 border-b border-border shrink-0">
        <h2 className="text-sm font-semibold text-foreground">Cowork</h2>
        <button
          onClick={onClose}
          className="text-muted-foreground hover:text-foreground text-xs"
        >
          ✕
        </button>
      </div>

      {/* Session title — mirrors TUI sidebar header (◆ title + ✦ gen) */}
      <div className="border-b border-border px-4 py-3 shrink-0">
        <div className="flex items-start gap-2">
          <span className="text-[#7DCFFF] font-bold text-sm leading-5 select-none" aria-hidden>◆</span>
          <span
            className={`flex-1 text-sm font-medium text-foreground break-words leading-5 cursor-pointer ${
              titleExpanded ? "" : "line-clamp-3"
            }`}
            title={titleExpanded ? "Click to collapse" : `${displayTitle}\n\n(click to expand)`}
            onClick={() => setTitleExpanded((v) => !v)}
          >
            {displayTitle}
          </span>
          <button
            type="button"
            onClick={handleGenerateTitle}
            disabled={!canGenerateTitle || titleGenerating}
            title={canGenerateTitle ? "Regenerate title from latest task (✦ gen)" : "No session to title"}
            className="flex-shrink-0 inline-flex items-center gap-1 text-xs font-medium text-[#7DCFFF] hover:text-[#9de2ff] hover:underline disabled:opacity-40 disabled:cursor-not-allowed disabled:no-underline px-1 py-0.5 rounded"
          >
            {titleGenerating ? (
              <>
                <Loader2 className="w-3 h-3 animate-spin" />
                <span>gen</span>
              </>
            ) : (
              "✦ gen"
            )}
          </button>
        </div>
      </div>

      <div className="flex-1 min-h-0 overflow-y-auto overscroll-contain">
        {/* Agent Section */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("agent")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.agent ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <Bot className="w-4 h-4 text-blue-400" />
            Agent
          </button>
          {expandedSections.agent && (
            <div className="px-4 pb-3">
              <div className="rounded-md bg-muted p-3">
                <div className="text-sm font-medium text-foreground">
                  {currentAgent?.name || selectedAgent}
                </div>
                <div className="text-xs text-muted-foreground mt-1">
                  {currentAgent?.description || "No description"}
                </div>
              </div>
              {agents.length > 0 && (
                <select
                  className="mt-2 w-full h-8 px-2 text-xs bg-muted border border-border rounded text-foreground disabled:opacity-50"
                  value={selectedAgent}
                  disabled={agentBusy}
                  onChange={(e) => switchAgent(e.target.value)}
                  title="Switch the active agent for this session"
                >
                  {/* Ensure the current agent is selectable even if not in the
                      fetched list (e.g. the hardcoded default). */}
                  {!agents.some((a) => a.name === selectedAgent) && (
                    <option value={selectedAgent}>{selectedAgent}</option>
                  )}
                  {agents.map((a) => (
                    <option key={a.name} value={a.name}>
                      {a.name}
                    </option>
                  ))}
                </select>
              )}
              <div className="mt-2 text-xs text-muted-foreground">
                <div>Session: {sessionId ? sessionId.slice(0, 12) + "..." : "None"}</div>
              </div>
            </div>
          )}
        </div>

        {/* Model configuration — mirrors TUI's pinned topLines (advisor/small/perm/recap)
            so web/desktop sidebars expose the same selection + toggle controls. */}
        <div className="border-b border-border px-4 py-2.5 space-y-2">
          <button
            type="button"
            onClick={() => onModelClick?.("main")}
            className="w-full rounded px-1 py-1 text-left text-xs transition-colors hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
            disabled={!onModelClick}
          >
            <div className="text-muted-foreground mb-1">Model</div>
            <div className="text-foreground font-mono truncate" title={effectiveModel || undefined}>
              {effectiveModel || config.model || "Not set"}
            </div>
          </button>
          {/* Advisor — model picker + on/off toggle (mirrors TUI's advisor: ●on/○off <model> row) */}
          <button
            type="button"
            onClick={() => onModelClick?.("advisor")}
            className="w-full rounded px-1 py-1 text-left text-xs transition-colors hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
            disabled={!onModelClick}
            title="Pick the advisor model"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground">Advisor</span>
              <span className={`font-mono text-[11px] ${advisorOn ? "text-emerald-400" : "text-muted-foreground"}`}>
                {advisorOn ? "●on" : "○off"}
              </span>
            </div>
            <div className="text-foreground font-mono truncate">
              {advisorModelLabel}
            </div>
          </button>
          <label className="flex items-center justify-between cursor-pointer rounded px-1 py-1 hover:bg-muted">
            <span className="text-xs text-muted-foreground">Advisor enabled</span>
            <input
              type="checkbox"
              checked={Boolean(advisorOn)}
              disabled={advisorLoading}
              onChange={toggleAdvisor}
              className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
            />
          </label>
          {/* Small model — model picker + on/off toggle (mirrors TUI's small: ●on/○off <model> row) */}
          <button
            type="button"
            onClick={() => onModelClick?.("small")}
            className="w-full rounded px-1 py-1 text-left text-xs transition-colors hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
            disabled={!onModelClick}
            title="Pick the small model"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground">Small</span>
              <span className={`font-mono text-[11px] ${(tuiStatus?.small_model_enabled ?? config.smallModelEnabled ?? globalSmallModelEnabled) ? "text-emerald-400" : "text-muted-foreground"}`}>
                {(tuiStatus?.small_model_enabled ?? config.smallModelEnabled ?? globalSmallModelEnabled) ? "●on" : "○off"}
              </span>
            </div>
            <div className="text-foreground font-mono truncate">
              {tuiStatus?.small_model || config.smallModel || globalSmallModel || "(none)"}
            </div>
          </button>
          <label className="flex items-center justify-between cursor-pointer rounded px-1 py-1 hover:bg-muted">
            <span className="text-xs text-muted-foreground">Small model enabled</span>
            <input
              type="checkbox"
              checked={Boolean(tuiStatus?.small_model_enabled ?? config.smallModelEnabled ?? globalSmallModelEnabled)}
              disabled={smallLoading}
              onChange={toggleSmall}
              className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
            />
          </label>
          {/* Explorer model — model picker + on/off toggle for the explore/scout
              agents; off or unset falls back to the small model, then the main
              model (mirrors TUI's explorer: ●on/○off <model> row). */}
          <button
            type="button"
            onClick={() => onModelClick?.("explorer")}
            className="w-full rounded px-1 py-1 text-left text-xs transition-colors hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
            disabled={!onModelClick}
            title="Pick the explorer agent (explore/scout) model"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground">Explorer</span>
              <span className={`font-mono text-[11px] ${(tuiStatus?.explorer_model_enabled ?? config.explorerModelEnabled) ? "text-emerald-400" : "text-muted-foreground"}`}>
                {(tuiStatus?.explorer_model_enabled ?? config.explorerModelEnabled) ? "●on" : "○off"}
              </span>
            </div>
            <div className="text-foreground font-mono truncate">
              {tuiStatus?.explorer_model || config.explorerModel || "(auto)"}
            </div>
          </button>
          <label className="flex items-center justify-between cursor-pointer rounded px-1 py-1 hover:bg-muted">
            <span className="text-xs text-muted-foreground">Explorer model enabled</span>
            <input
              type="checkbox"
              checked={Boolean(tuiStatus?.explorer_model_enabled ?? config.explorerModelEnabled)}
              disabled={explorerLoading}
              onChange={toggleExplorer}
              className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
            />
          </label>
          {/* Context model — model picker + on/off toggle for the context/doc-sync
              agents; off or unset falls back to the small model, then the main
              model (mirrors TUI's context: ●on/○off <model> row). */}
          <button
            type="button"
            onClick={() => onModelClick?.("context")}
            className="w-full rounded px-1 py-1 text-left text-xs transition-colors hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
            disabled={!onModelClick}
            title="Pick the context agent (context/doc-sync) model"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground">Context</span>
              <span className={`font-mono text-[11px] ${(tuiStatus?.context_agent_model_enabled ?? config.contextModelEnabled) ? "text-emerald-400" : "text-muted-foreground"}`}>
                {(tuiStatus?.context_agent_model_enabled ?? config.contextModelEnabled) ? "●on" : "○off"}
              </span>
            </div>
            <div className="text-foreground font-mono truncate">
              {tuiStatus?.context_agent_model || config.contextModel || "(auto)"}
            </div>
          </button>
          <label className="flex items-center justify-between cursor-pointer rounded px-1 py-1 hover:bg-muted">
            <span className="text-xs text-muted-foreground">Context model enabled</span>
            <input
              type="checkbox"
              checked={Boolean(tuiStatus?.context_agent_model_enabled ?? config.contextModelEnabled)}
              disabled={contextLoading}
              onChange={toggleContext}
              className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
            />
          </label>

          {/* Auto-continue — model picker + on/off toggle (mirrors TUI's
              autocont: ●on/○off <model> row). Off or no judge model means a
              turn is only resumed on a hard /max-step cutoff. */}
          <button
            type="button"
            onClick={() => onModelClick?.("autocontinue")}
            className="w-full rounded px-1 py-1 text-left text-xs transition-colors hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
            disabled={!onModelClick}
            title="Pick the auto-continue judge model (clear = StepLimitHit-only resumes)"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground">Auto-continue</span>
              <span className={`font-mono text-[11px] ${autoContinueOn ? "text-emerald-400" : "text-muted-foreground"}`}>
                {autoContinueOn ? "●on" : "○off"}
              </span>
            </div>
            <div className="text-foreground font-mono truncate">
              {tuiStatus?.auto_continue_model || config.autoContinueModel || "(step-limit only)"}
            </div>
          </button>
          <label className="flex items-center justify-between cursor-pointer rounded px-1 py-1 hover:bg-muted">
            <span className="text-xs text-muted-foreground">Auto-continue enabled</span>
            <input
              type="checkbox"
              checked={Boolean(autoContinueOn)}
              disabled={autoContinueLoading}
              onChange={toggleAutoContinue}
              className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
            />
          </label>

          {/* Speech summary — model picker + on/off toggle. Web/desktop
              only: the TUI has no speech-summary picker, so unlike the rows
              above this one has no tuiStatus counterpart and reads the
              persisted speech-summary block directly. ●on means text is
              shortened before being spoken; the model line is the picker, and
              picking a model never flips the gate. */}
          <button
            type="button"
            onClick={() => onModelClick?.("speechsummary")}
            className="w-full rounded px-1 py-1 text-left text-xs transition-colors hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
            disabled={!onModelClick}
            title="Pick the model that summarises text before it is spoken"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground">Speech summary</span>
              <span className={`font-mono text-[11px] ${speechSummaryOn ? "text-emerald-400" : "text-muted-foreground"}`}>
                {speechSummaryOn ? "●on" : "○off"}
              </span>
            </div>
            <div className="text-foreground font-mono truncate">
              {speechSummaryDisplay({ model: speechSummaryModel })}
            </div>
          </button>
          <label className="flex items-center justify-between cursor-pointer rounded px-1 py-1 hover:bg-muted">
            <span className="text-xs text-muted-foreground">Speech summary enabled</span>
            <input
              type="checkbox"
              aria-label="Speech summary enabled"
              checked={speechSummaryOn}
              disabled={speechSummaryLoading}
              onChange={toggleSpeechSummary}
              className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
            />
          </label>

          {/* Discovery — gates retrieval-based skill/MCP discovery. Mirrors the
              TUI sidebar's `discover: ●on/○off <status>` row (click to flip).
              Hidden until the config fetch resolves; the whole config is PUT
              back so embedding/ignore settings survive the toggle. */}
          {discoveryCfg && (
            <label
              className="flex items-center justify-between cursor-pointer rounded px-1 py-1 hover:bg-muted"
              title="Enable/disable retrieval-based skill and doc discovery"
            >
              <span className="text-xs text-muted-foreground">Discovery</span>
              <span className="flex items-center gap-2">
                <span
                  className={`font-mono text-[11px] ${discoveryCfg.enabled ? "text-emerald-400" : "text-muted-foreground"}`}
                >
                  {discoveryCfg.enabled ? `●on ${discoveryStatus}` : "○off"}
                </span>
                <input
                  type="checkbox"
                  aria-label="Discovery enabled"
                  checked={discoveryCfg.enabled}
                  disabled={discoveryLoading}
                  onChange={toggleDiscovery}
                  className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
                />
              </span>
            </label>
          )}

          {/* Reasoning level selector */}
          <ReasoningLevelSelector
            thinkingBudget={tuiStatus?.thinking_budget ?? config.thinkingBudget}
            disabled={!onModelClick}
            sessionId={sessionId ?? undefined}
            host={sessionHost}
          />
        </div>

        {/* Context Section — real token usage from the TUI status snapshot. */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("context")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.context ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <Hash className="w-4 h-4 text-cyan-400" />
            Context
          </button>
          {expandedSections.context && (
            <div className="px-4 pb-3">
              {contextMax > 0 ? (
                contextCurrent > 0 ? (
                  <>
                    <div className="flex items-center justify-between text-xs text-muted-foreground mb-1">
                      <span>Used</span>
                      <span className="font-mono text-muted-foreground">
                        {formatTokenCount(contextCurrent)} / {formatTokenCount(contextMax)}
                      </span>
                    </div>
                    <div className="h-2 w-full rounded bg-muted overflow-hidden">
                      <div
                        className={`h-full transition-all ${
                          contextPct > 85
                            ? "bg-red-500"
                            : contextPct > 65
                              ? "bg-yellow-500"
                              : "bg-emerald-500"
                        }`}
                        style={{ width: `${contextPct}%` }}
                      />
                    </div>
                    <div className="text-right text-[11px] text-muted-foreground mt-1">
                      {contextPct}%
                      {contextModel && (
                        <span className="ml-2 text-foreground font-mono">
                          {contextModel}
                        </span>
                      )}
                    </div>
                  </>
                ) : (
                  // No provider-reported usage yet (e.g. a restored session
                  // before its first turn). Never render a fabricated 0% bar —
                  // say unknown instead.
                  <div className="text-xs text-muted-foreground">
                    Usage unknown — no provider reading yet
                    {contextModel && (
                      <span className="ml-2 text-foreground font-mono">
                        {contextModel}
                      </span>
                    )}
                  </div>
                )
              ) : (
                <div className="text-xs text-muted-foreground">
                  No context data yet
                </div>
              )}
              {/* Per-session token breakdown, mirroring the TUI sidebar's
                  "In … Cache … Out …" usage line. The Cached row also carries
                  the cache hit % (cached ÷ full prompt). Rendered independently
                  of the context gauge so a restored session whose provider
                  reading is unknown still shows its persisted totals. The
                  billed Total row was intentionally dropped: the context gauge
                  already conveys overall usage and the raw Total added noise. */}
              {(inputTokens > 0 || outputTokens > 0 || cachedTokens > 0 || totalTokens > 0) && (
                <div className="mt-2 space-y-0.5 text-[11px] text-muted-foreground">
                  <div className="flex justify-between">
                    <span>Input</span>
                    <span className="font-mono">{formatTokenCount(inputTokens)}</span>
                  </div>
                  <div className="flex justify-between">
                    <span>Cached</span>
                    <span className="font-mono">
                      {formatTokenCount(cachedTokens)}
                      <span className="ml-1 text-muted-foreground">({cachePct}%)</span>
                    </span>
                  </div>
                  <div className="flex justify-between">
                    <span>Output</span>
                    <span className="font-mono">{formatTokenCount(outputTokens)}</span>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>

        {/* TODO Section — reads the session plan store (todo_updated + the
            seed GET), the same source as the chat's PlanPanel. A session with
            no plan keeps the empty state. */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("todo")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.todo ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <Target className="w-4 h-4 text-orange-400" />
            TODO
          </button>
          {expandedSections.todo && (
            <div className="px-4 pb-3">
              <SidebarTodoSection sessionId={sessionId} host={sessionHost} />
            </div>
          )}
        </div>

        {/* Permissions — mirrors TUI sidebar Allowed section + perm toggle */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("permissions")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.permissions ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <Target className="w-4 h-4 text-purple-400" />
            Permissions
          </button>
          {expandedSections.permissions && (
            <div className="px-4 pb-3 space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-xs text-muted-foreground">Mode</span>
                <span className="text-xs font-mono px-2 py-0.5 rounded bg-muted text-foreground">
                  {tuiStatus?.mode || "—"}
                </span>
              </div>
              {tuiStatus?.temperature !== undefined && tuiStatus?.temperature !== null && (
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">Temperature</span>
                  <span className="text-xs font-mono text-foreground">{tuiStatus.temperature}</span>
                </div>
              )}
              <div className="flex items-center justify-between">
                <span className="text-xs text-muted-foreground">Permission</span>
                <button
                  type="button"
                  onClick={cycleMode}
                  disabled={modeLoading}
title="Sandbox: shell commands run without prompts, but the OS blocks writes outside the workspace/allowed dirs; secrets (auth.json, ~/.ssh, .env) or config still ask; network stays open — write protection, not full containment. Cycle: normal → yolo → locked → sandbox"
                  className="text-xs font-mono text-foreground uppercase px-2 py-0.5 rounded border border-border hover:bg-muted disabled:opacity-50"
                >
                  {currentMode}
                  {currentMode === "sandbox" &&
                    tuiStatus?.permission_effective_behavior &&
                    ` · ${tuiStatus.permission_effective_behavior}`}
                </button>
              </div>
              {tuiStatus?.permission_sandbox_supported === false && currentMode === "sandbox" && (
                <p className="text-[11px] text-amber-600">
                  Sandbox not supported on this OS — behaves like normal.
                </p>
              )}
              <label className="flex items-center justify-between cursor-pointer">
                <span className="text-xs text-muted-foreground">Auto-permission</span>
                <input
                  type="checkbox"
                  checked={Boolean(tuiStatus?.permission_auto_allow ?? config.permissionModelEnabled)}
                  disabled={permLoading}
                  onChange={togglePermEnabled}
                  className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
                />
              </label>
              <button
                type="button"
                onClick={() => onModelClick?.("permission")}
                disabled={!onModelClick}
                className="flex items-center justify-between w-full text-left rounded px-1 py-1 hover:bg-muted disabled:cursor-default disabled:hover:bg-transparent"
              >
                <span className="text-xs text-muted-foreground">Permission model</span>
                <span
                  className="text-xs font-mono text-foreground truncate max-w-[140px]"
                  title={tuiStatus?.permission_model || config.permissionModel || "(not set)"}
                >
                  {tuiStatus?.permission_model || config.permissionModel || "(not set)"}{" "}
                  {(tuiStatus?.permission_auto_allow ?? config.permissionModelEnabled) ? "●" : "○"}
                </span>
              </button>
              {tuiStatus?.ide_mode && (
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">IDE</span>
                  <span className="text-xs text-foreground truncate" title={tuiStatus.ide_status || tuiStatus.ide_mode}>
                    {tuiStatus.ide_status || tuiStatus.ide_mode}
                  </span>
                </div>
              )}
              {(tuiStatus?.recap_model || config.recapModel) && (
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">Recap</span>
                  <span
                    className="text-xs font-mono text-foreground truncate"
                    title={tuiStatus?.recap_model || config.recapModel}
                  >
                    {tuiStatus?.recap_model || config.recapModel}{" "}
                    {(tuiStatus?.recap_model_enabled ?? config.recapModelEnabled) ? "●" : "○"}
                  </span>
                </div>
              )}
              {tuiStatus?.spending_usd !== undefined && tuiStatus.spending_usd > 0 && (
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">Spending</span>
                  <span className="text-xs font-mono text-amber-300">${tuiStatus.spending_usd.toFixed(4)}</span>
                </div>
              )}
            </div>
          )}
        </div>

        {/* Git Section */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("git")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.git ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <GitBranch className="w-4 h-4 text-cyan-400" />
            Git
          </button>
          {expandedSections.git && (
            <div className="px-4 pb-3">
              <div className="text-sm font-mono text-foreground">
                {gitBranch || "Loading..."}
              </div>
              {tuiStatus?.cwd && (
                <div className="text-xs text-muted-foreground mt-1 truncate" title={tuiStatus.cwd}>
                  {tuiStatus.cwd}
                </div>
              )}
            </div>
          )}
        </div>

        {/* LSP Statuses Section */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("lsp")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.lsp ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <Zap className="w-4 h-4 text-amber-400" />
            LSP
          </button>
          {expandedSections.lsp && (
            <div className="px-4 pb-3">
              {lspServers.length > 0 ? (
                <div className="space-y-1.5">
                  {lspServers.map((s) => {
                    const errs = s.diagnostics_errors ?? 0;
                    const warns = s.diagnostics_warnings ?? 0;
                    const isIndexing = s.state === "starting";
                    const isFailed = s.state === "failed";
                    let sym = "✓";
                    let label = "clean";
                    let color = "text-emerald-400";
                    if (isFailed) {
                      sym = "✗";
                      label = s.detail || "failed";
                      color = "text-red-400";
                    } else if (isIndexing) {
                      sym = "◌";
                      label = "indexing…";
                      color = "text-muted-foreground";
                    } else if (errs > 0 && warns > 0) {
                      sym = "●";
                      label = `${errs} ${errs === 1 ? "error" : "errors"}, ${warns} ${warns === 1 ? "warning" : "warnings"}`;
                      color = "text-red-400";
                    } else if (errs > 0) {
                      sym = "●";
                      label = `${errs} ${errs === 1 ? "error" : "errors"}`;
                      color = "text-red-400";
                    } else if (warns > 0) {
                      sym = "△";
                      label = `${warns} ${warns === 1 ? "warning" : "warnings"}`;
                      color = "text-yellow-400";
                    }
                    // Row key doubles as the expand-toggle key.
                    const rowKey = `${s.root || "."}-${s.cmd}`;
                    // A FAILED server's `label` is its `detail` (assigned above):
                    // an unbounded exec/stderr string such as
                    // `failed to start gopls: exec: "gopls": executable file not
                    // found in $PATH`. That was the one unbounded string in this
                    // row, and it sat in a `flex-shrink-0` span, so the row could
                    // not shrink below the text's width and grew past the 288px
                    // pane. The sidebar scroller is `overflow-y-auto` with no
                    // overflow-x guard, so overflow-x computes to `auto` and the
                    // pane grew a horizontal scrollbar — only on chats that have
                    // a broken language server, which is why it looked
                    // chat-specific. Truncate it and let the click toggle
                    // reveal the whole message.
                    const canExpand = isFailed && !!s.detail;
                    const expanded = !!expandedLspDetails[rowKey];
                    const statusText = `${sym} ${label}`;
                    return (
                      <div key={rowKey} className="rounded bg-muted p-2">
                        <div className="flex items-center gap-2">
                          <span className="min-w-0 flex-1 truncate text-xs font-mono text-muted-foreground">
                            {s.cmd}
                          </span>
                          {canExpand ? (
                            <button
                              type="button"
                              aria-expanded={expanded}
                              onClick={() =>
                                setExpandedLspDetails((prev) => ({ ...prev, [rowKey]: !prev[rowKey] }))
                              }
                              title={expanded ? "Click to collapse" : `${label}\n\n(click to expand)`}
                              className={`min-w-0 cursor-pointer text-left font-mono text-xs ${color} ${
                                expanded ? "whitespace-pre-wrap break-words" : "truncate"
                              }`}
                            >
                              {statusText}
                            </button>
                          ) : (
                            // Truncated, never `flex-shrink-0`: the short
                            // labels (clean / N errors) fit today, and this keeps
                            // a future long one from widening the row either.
                            <span className={`min-w-0 truncate font-mono text-xs ${color}`}>
                              {statusText}
                            </span>
                          )}
                        </div>
                        {s.lang_id && (
                          <div className="text-[11px] text-muted-foreground truncate">
                            {s.lang_id}
                            {s.root ? ` · ${s.root}` : ""}
                          </div>
                        )}
                        {/* A failed server's `detail` used to repeat here on its
                            own line. The toggle above now owns the full text, so
                            keeping it would just print the same error twice. */}
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="text-xs text-muted-foreground">No LSP servers</div>
              )}
            </div>
          )}
        </div>

        {/* MCP Section — per-chat on/off for each configured MCP server. The
            toggle persists the global config (matching `/mcp`) AND rebuilds
            only this chat's agent, so the newly enabled/disabled tools take
            effect here without a restart or affecting other chats. */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("mcp")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.mcp ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <Radio className="w-4 h-4 text-emerald-400" />
            MCP
            {mcpServers.length > 0 && (
              <span className="ml-auto text-[11px] font-mono text-muted-foreground">
                {mcpServers.filter((s) => s.enabled).length}/{mcpServers.length}
              </span>
            )}
          </button>
          {expandedSections.mcp && (
            <div className="px-4 pb-3">
              <button
                type="button"
                onClick={reloadAllMcp}
                disabled={mcpReloading}
                className="mb-2 text-xs text-muted-foreground hover:text-foreground disabled:opacity-50"
              >
                {mcpReloading ? "Reloading…" : "Reload all MCP"}
              </button>
              {mcpServers.length > 0 ? (
                <div className="space-y-1">
                  {mcpServers.map((s) => (
                    <label
                      key={s.name}
                      className="flex items-center justify-between gap-2 cursor-pointer rounded px-1 py-1 hover:bg-muted"
                      title={`${s.name} (${s.type})`}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <span
                          className={`font-mono text-[11px] ${s.enabled ? "text-emerald-400" : "text-muted-foreground"}`}
                        >
                          {s.enabled ? "●" : "○"}
                        </span>
                        <span className="truncate font-mono text-xs text-foreground" title={s.name}>
                          {s.name}
                        </span>
                      </span>
                      <input
                        type="checkbox"
                        aria-label={`MCP server ${s.name}`}
                        checked={s.enabled}
                        disabled={mcpBusy === s.name}
                        onChange={() => toggleMcp(s.name)}
                        className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
                      />
                    </label>
                  ))}
                </div>
              ) : (
                <div className="text-xs text-muted-foreground">No MCP servers</div>
              )}
            </div>
          )}
        </div>

        {/* Skills Section — per-project discoverability. Enabled skills are
            listed first; disabled ones stay visible but dimmed below so they can
            be restored. Disabling does NOT retract a skill body already attached
            to the running conversation. */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("skills")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.skills ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <BookOpen className="w-4 h-4 text-sky-400" />
            Skills
            {skills.length > 0 && (
              <span className="ml-auto text-[11px] font-mono text-muted-foreground">
                {enabledSkillCount}/{skills.length}
              </span>
            )}
          </button>
          {expandedSections.skills && (
            <div className="px-4 pb-3">
              {skills.length > 0 && (
                <Input
                  aria-label="Filter skills"
                  placeholder="Filter skills by keyword"
                  value={skillQuery}
                  onChange={(e) => setSkillQuery(e.target.value)}
                  className="h-7 text-xs mb-2"
                />
              )}
              {skillsLoading && skills.length === 0 ? (
                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                  <Loader2 className="w-3 h-3 animate-spin" />
                  Loading…
                </div>
              ) : visibleSkills.length > 0 ? (
                <div className="space-y-1">
                  {visibleSkills.map((s) => (
                    <div
                      key={s.name}
                      className={`flex items-center justify-between gap-2 cursor-pointer rounded px-1 py-1 hover:bg-muted${
                        s.enabled ? "" : " opacity-60"
                      }`}
                      title={s.description || s.name}
                      role="button"
                      tabIndex={0}
                      onClick={() => {
                        if (!s.source || sessionHost) return;
                        void api.revealInFileManager?.(s.source, activeProject?.path).catch((e) => {
                          console.error("reveal skill folder error", e);
                        });
                      }}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <span
                          className={`font-mono text-[11px] ${s.enabled ? "text-emerald-400" : "text-muted-foreground"}`}
                        >
                          {s.enabled ? "●" : "○"}
                        </span>
                        <span
                          className={`truncate font-mono text-xs ${s.enabled ? "text-foreground" : "text-muted-foreground"}`}
                          title={s.name}
                        >
                          {s.name}
                        </span>
                      </span>
                      <input
                        type="checkbox"
                        aria-label={`Skill ${s.name}`}
                        checked={s.enabled}
                        disabled={skillBusy === s.name}
                        onChange={() => toggleSkill(s.name)}
                        onClick={(e) => e.stopPropagation()}
                        className="w-8 h-4 rounded-full appearance-none bg-accent checked:bg-emerald-600 relative before:content-[''] before:absolute before:w-3 before:h-3 before:bg-white before:rounded-full before:top-0.5 before:left-0.5 checked:before:translate-x-4 before:transition-all disabled:opacity-50"
                      />
                    </div>
                  ))}
                </div>
              ) : (
                <div className="text-xs text-muted-foreground">
                  {skills.length > 0 ? `No skills match "${skillQuery.trim()}".` : "No skills found"}
                </div>
              )}
            </div>
          )}
        </div>

        {/* Plugins Section — opens the full plugin manager dialog. */}
        <div className="border-b border-border">
          <button
            onClick={() => pluginsPanelRef.current?.open()}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            <ChevronRight className="w-4 h-4" />
            <Puzzle className="w-4 h-4 text-fuchsia-400" />
            Plugins
          </button>
        </div>

        {/* Extra Dirs Section — collapsed by default. Lists the pre-authorized
            extra_allowed_paths so the user can see which additional roots the
            agent may access without re-prompting. */}
        <div className="border-b border-border">
          <button
            onClick={() => toggleSection("extra_dirs")}
            className="flex items-center gap-2 w-full px-4 py-2.5 text-sm font-medium text-foreground hover:bg-muted"
          >
            {expandedSections.extra_dirs ? (
              <ChevronDown className="w-4 h-4" />
            ) : (
              <ChevronRight className="w-4 h-4" />
            )}
            <FolderTree className="w-4 h-4 text-teal-400" />
            Extra Dirs
            {extraDirs.length > 0 && (
              <span className="ml-auto text-xs font-mono text-muted-foreground">
                {extraDirs.length}
              </span>
            )}
          </button>
          {expandedSections.extra_dirs && (
            <div className="px-4 pb-3">
              <form
                className="flex gap-2 mb-1"
                onSubmit={(e) => {
                  e.preventDefault();
                  void addExtraDir();
                }}
              >
                <Input
                  value={newExtraDir}
                  onChange={(e) => setNewExtraDir(e.target.value)}
                  placeholder="/absolute/path"
                  aria-label="Extra dir path"
                  className="h-9 text-xs font-mono"
                />
                <Button
                  type="submit"
                  variant="outline"
                  size="sm"
                  disabled={addingExtraDir || newExtraDir.trim() === ""}
                >
                  Add
                </Button>
              </form>
              <div className="text-[11px] text-muted-foreground mb-2">
                The agent may access these folders without asking.
              </div>
              {extraDirs.length > 0 ? (
                <ul className="space-y-1">
                  {extraDirs.map((p) => (
                    <li key={p} className="flex items-center gap-1">
                      <span
                        className="flex-1 min-w-0 text-xs font-mono text-muted-foreground break-all"
                        title={p}
                      >
                        {p}
                      </span>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-6 w-6 shrink-0"
                        aria-label={`Remove ${p}`}
                        onClick={() => setExtraDirToRemove(p)}
                      >
                        <X className="w-3.5 h-3.5" />
                      </Button>
                    </li>
                  ))}
                </ul>
              ) : (
                <div className="text-xs text-muted-foreground">No extra dirs</div>
              )}
            </div>
          )}
          <ConfirmDialog
            open={extraDirToRemove !== null}
            title="Remove extra dir?"
            description={
              <>
                The agent loses access to{" "}
                <span className="font-mono break-all">{extraDirToRemove}</span>{" "}
                without asking. The folder itself is not deleted. It is also
                removed from <span className="font-mono">.ocode/settings.json</span>{" "}
                when listed there.
              </>
            }
            confirmLabel="Remove"
            pendingLabel="Removing…"
            onConfirm={removeExtraDir}
            onCancel={() => setExtraDirToRemove(null)}
          />
        </div>
      </div>

      <PluginsPanelHost ref={pluginsPanelRef} />
    </>
  );

  if (isMobile) {
    return (
      <>
        {/* Backdrop to dismiss the overlay on mobile. */}
        {isOpen && (
          <div
            className="fixed inset-0 z-40 bg-black/50"
            onClick={onClose}
            aria-hidden="true"
          />
        )}
        <aside
          className={`fixed inset-y-0 right-0 z-50 w-72 border-l border-border bg-card flex flex-col min-h-0 overflow-hidden transition-transform duration-200 ${
            isOpen ? "translate-x-0" : "translate-x-full"
          }`}
        >
          {content}
        </aside>
      </>
    );
  }

  return (
    <aside className="w-full flex-1 min-h-0 border-l border-border bg-card flex flex-col overflow-hidden">
      {content}
    </aside>
  );
}

function formatTokenCount(n: number): string {
  if (n <= 0) return "0";
  if (n < 1000) return String(n);
  if (n < 1_000_000) return `${(n / 1000).toFixed(1)}k`;
  return `${(n / 1_000_000).toFixed(1)}M`;
}
