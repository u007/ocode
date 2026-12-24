import { useEffect, useState } from "react";
import { useChatDispatch, useChatSelector, useChatStateRef, getSessionSlice } from "../../stores/chatStore";
import { findProjectPathForTab, findTabForSession, useProjectState } from "../../stores/projectStore";
import { resolveSessionHost } from "../../hooks/useSessionHost";
import { api } from "../../api/client";
import { reportActionError } from "../../lib/actionErrors";
import { chatFolderFor } from "../../lib/chatFolder";
import { isTempSessionTabId } from "../../lib/tabDrafts";
import { tabRoot } from "../../lib/tabRoot";
import {
  describeSessionWorkspace,
  useSessionWorkspace,
  type WorkspaceTone,
} from "../../lib/sessionWorkspace";
import { useIsMobile } from "../../hooks/useIsMobile";
import { Button } from "@/components/ui/button";
import DirectoryBrowser from "../Layout/DirectoryBrowser";
import { PanelRight, Mic, MicOff, Activity, ChevronDown, ChevronUp, Loader2 } from "lucide-react";
import { CopyableValue } from "./CopyValueButton";
import { useSpeech } from "../../components/Speech/SpeechProvider";
import {
  loadStatusBarCollapsed,
  saveStatusBarCollapsed,
  subscribeStatusBarCollapsed,
} from "./statusBarCollapse";
import type { ToolActivityStatus } from "../../api/types";

interface Props {
  onCoworkToggle?: () => void;
  onStatusClick?: () => void;
}

/** What the chat-folder picker applies to, captured when it opens. Picking
 *  writes to this target even if the user switches tabs while it is open. */
interface CwdPickerTarget {
  /** The tab's id: a session id for a real chat, a `new-*` id for a draft. */
  tabId: string;
  /** A not-yet-started chat: the folder is stored on the tab, not sent. */
  draft: boolean;
  /** SSH/WSL host of the session; undefined or "" for local. */
  host?: string;
  /** The root the picked folder is relative to: the session's project root
   *  (`cwd`) for a real chat, the checkout (`tabRoot`) for a draft. */
  checkoutRoot: string;
  /** Saved project the remote browse belongs to. */
  projectPath: string;
  /** The folder the picker opens at: what the button shows. */
  initialPath: string;
}

// Format a token count for the context window. Shows "12.3k" / "1.2M" style
// values, similar to the TUI's formatTok helper.
function formatTok(n: number): string {
  if (!isFinite(n) || n < 0) return "0";
  if (n < 1000) return String(n);
  if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`;
  return `${(n / 1_000_000).toFixed(1)}M`;
}

// Percentage of the context window in use, or null when the provider
// hasn't reported occupancy yet (cur unknown) or the window is unknown
// (max 0) — no percentage is shown rather than a fabricated 0% or NaN.
// Values over 100% (e.g. a provider that rounds past the window) clamp
// to 100 so the gauge stays honest.
function contextPercent(cur: number, max: number): number | null {
  return cur > 0 && max > 0
    ? Math.min(100, Math.round((cur / max) * 100))
    : null;
}

// Context-window pressure color, matching the CoworkSidebar gauge and
// the Chat tab memory badge: green under 65%, yellow from 65%, red
// from 85%. The percent text is the non-color signal, so color alone
// never carries the meaning.
function contextPressureClass(pct: number): string {
  if (pct >= 85) return "text-red-500";
  if (pct >= 65) return "text-yellow-500";
  return "text-emerald-500";
}

// Format a USD amount for the spend gauge.
function formatUSD(n: number): string {
  if (!isFinite(n) || n < 0) return "$0";
  if (n < 0.01) return "<$0.01";
  if (n < 100) return `$${n.toFixed(2)}`;
  return `$${n.toFixed(0)}`;
}

// Reused across renders: constructing Intl.DateTimeFormat does full ICU locale
// resolution and is too expensive to redo on every render — this component
// re-renders once per streamed token while a tool is active.
const activityTimeFormatter = new Intl.DateTimeFormat([], { hour12: false, timeStyle: "medium" });
const doneTimeFormatter = new Intl.DateTimeFormat([], { hour12: true, timeStyle: "medium" });

function formatDuration(ms: number): string {
  if (!isFinite(ms) || ms < 0) return "0s";
  const totalSec = Math.round(ms / 1000);
  if (totalSec < 60) return `${totalSec}s`;
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  if (m < 60) return s === 0 ? `${m}m` : `${m}m ${s}s`;
  const h = Math.floor(m / 60);
  const rm = m % 60;
  if (rm === 0 && s === 0) return `${h}h`;
  if (s === 0) return `${h}h ${rm}m`;
  return `${h}h ${rm}m ${s}s`;
}

function elapsedMsSince(iso: string | undefined, nowMs: number): number | null {
  if (!iso) return null;
  const t = new Date(iso).getTime();
  if (!isFinite(t)) return null;
  return Math.max(0, nowMs - t);
}

// Render one in-flight tool the way the TUI activity row does: `name [HH:MM:SS]`.
// Long tool names are truncated so the status bar stays readable on one row.
// When elapsed is known it mirrors the TUI's `name [HH:MM:SS · 12s]` form.
function toolActivityLabel(t: ToolActivityStatus, nowMs: number): string {
  const name = t.name.length > 24 ? t.name.slice(0, 21) + "…" : t.name;
  if (!t.started_at) return `⚙ ${name}`;
  const started = new Date(t.started_at);
  if (isNaN(started.getTime())) return `⚙ ${name}`;
  const elapsed = elapsedMsSince(t.started_at, nowMs);
  if (elapsed != null && elapsed >= 1000) {
    return `⚙ ${name} [${activityTimeFormatter.format(started)} · ${formatDuration(elapsed)}]`;
  }
  return `⚙ ${name} [${activityTimeFormatter.format(started)}]`;
}

// Builds the "current running status" segment shown at the bottom, mirroring the
// TUI's activity row (⟳ LLM · ⚙ tool · @ agent). Presence is driven solely by
// the per-session turn state (isStreaming || turnActive) — the same signal the
// chat "Working…" label used before it was removed — so the status bar is the
// single synchronized working indicator. Within a running turn, details prefer
// the consolidated TUI activity snapshot (RC-bridge mode) and fall back to the
// in-flight live tool, then to a base "working…" label for headless/desktop
// mode where no TUI is attached.
function runningStatusParts(
  isRunning: boolean,
  snap: import("../../api/types").TUIStatus | null,
  liveToolName: string | undefined,
  nowMs: number,
): string[] {
  // Stale or late "status" snapshots must not resurrect the indicator after
  // turn_done/turn_error, so everything below is gated on the authoritative
  // per-session liveness flag.
  if (!isRunning) return [];
  const parts: string[] = [];
  let llmLabel = "⟳ llm";
  if (snap?.llm_running) {
    const elapsed = elapsedMsSince(snap.turn_started_at, nowMs);
    if (elapsed != null && elapsed >= 1000) {
      llmLabel += ` · ${formatDuration(elapsed)}`;
    } else if (snap.turn_elapsed_ms && snap.turn_elapsed_ms >= 1000) {
      llmLabel += ` · ${formatDuration(snap.turn_elapsed_ms)}`;
    }
    parts.push(llmLabel);
  }
  for (const agent of snap?.active_agents ?? []) parts.push(`@ ${agent}`);
  for (const t of snap?.active_tools ?? []) parts.push(toolActivityLabel(t, nowMs));
  if (parts.length === 0 && liveToolName) {
    parts.push(`⚙ ${liveToolName.length > 24 ? liveToolName.slice(0, 21) + "…" : liveToolName}`);
  }
  if (parts.length > 0) return parts;
  // While a turn is active, always surface at least a base "working" indicator
  // so the row never looks idle during the silent gaps of a turn when no
  // deltas flow and the TUI snapshot reports nothing.
  // Include live elapsed even on the fallback label.
  const fallbackElapsed = elapsedMsSince(snap?.turn_started_at, nowMs);
  if (fallbackElapsed != null && fallbackElapsed >= 1000) {
    return [`working… · ${formatDuration(fallbackElapsed)}`];
  }
  if (snap?.turn_elapsed_ms && snap.turn_elapsed_ms >= 1000) {
    return [`working… · ${formatDuration(snap.turn_elapsed_ms)}`];
  }
  return ["working…"];
}

// Exported for unit tests (StatusBar.test.ts) — the component keeps using the
// local function directly.
export const runningStatusPartsForTests = runningStatusParts;
export const formatDurationForTests = formatDuration;
export const elapsedMsSinceForTests = elapsedMsSince;

const WORKSPACE_TONE_CLASS: Record<WorkspaceTone, string> = {
  muted: "text-muted-foreground",
  accent: "text-cyan-400",
  ok: "text-emerald-500",
  warn: "text-amber-500",
  danger: "text-red-400",
};

export default function StatusBar({ onCoworkToggle, onStatusClick }: Props) {
  const projectContext = useProjectState();
  const chatDispatch = useChatDispatch();
  // Read at the moment a folder change resolves, not through the render closure.
  const chatStateRef = useChatStateRef();
  const { activeTabId } = projectContext;
  const projectState = projectContext.state;
  // Collapsible: collapsed keeps a slim row with the working indicator + error
  // (this bar is the single synchronized "working" signal — see
  // runningStatusParts) and hides the detail rows. Preference persists across
  // reloads and syncs across windows/tabs.
  const [collapsed, setCollapsed] = useState(loadStatusBarCollapsed);
  useEffect(() => subscribeStatusBarCollapsed(setCollapsed), []);
  // Phones start on the slim row: the expanded bar wraps into ~6 rows at 390px
  // (measured 191px = 23% of an 844px viewport), which squeezed the transcript
  // into a strip. The chevron still expands it for the session — `mobileExpanded`
  // is local and deliberately NOT persisted, so the desktop preference
  // (`saveStatusBarCollapsed`) is untouched and a phone always starts compact.
  const isMobile = useIsMobile();
  const [mobileExpanded, setMobileExpanded] = useState(false);
  const [cwdPicker, setCwdPicker] = useState<CwdPickerTarget | null>(null);
  const collapsedNow = isMobile ? !mobileExpanded : collapsed;
  const toggleCollapsed = () => {
    if (isMobile) {
      setMobileExpanded((v) => !v);
      return;
    }
    const next = !collapsed;
    setCollapsed(next);
    saveStatusBarCollapsed(next);
  };
  const spendingUSD = useChatSelector((s) => s.spendingUSD);
  // Show the active project's name instead of a fixed brand label, on both the
  // expanded bar and the collapsed slim row. No project → no label.
  const projectName = projectState.activeProject?.name ?? "";
  // Scoped to the active tab's session: other tabs' streamed tokens don't
  // re-render this always-mounted status bar.
  const { isStreaming, error, live, tuiStatus, turnActive, lastDispatchedModel } = useChatSelector((s) => getSessionSlice(s, activeTabId));
  const isRunning = isStreaming || turnActive;
  const [veloInitializing, setVeloInitializing] = useState(false);
  const [veloStartedAt, setVeloStartedAt] = useState<number | null>(null);

  // Live tick for elapsed counters — updates once per second while a turn is
  // running or Velo is initializing, otherwise idle. Frozen labels (done at /
  // took) need no tick, and the session timer is only shown while running (see
  // below) so there is nothing to tick when idle.
  const [nowMs, setNowMs] = useState(() => Date.now());
  useEffect(() => {
    if (!isRunning && !veloInitializing) return;
    const id = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [isRunning, veloInitializing]);

  // Pull every field from the consolidated snapshot when present; fall back to
  // the per-field store state for older TUI builds that don't push "status".
  const snap = tuiStatus;
  // The in-flight tool from the per-session live buffer (headless/desktop
  // fallback): the most recent tool part that hasn't produced a result yet.
  const liveToolName = [...live]
    .reverse()
    .find(
      (p): p is Extract<import("../../api/types").LivePart, { kind: "tool" }> =>
        p.kind === "tool" && p.output === undefined,
    )?.tool;
  const runningParts = runningStatusParts(isRunning, snap, liveToolName, nowMs);
  const ideStatus = snap?.ide_status || "";
  const sessionTitle = snap?.session_title || "";
  const sessionId = snap?.session_id || "";
  // `cwd` is the session's project root. It keeps driving the workspace chip
  // and everything else that reads the root; the folder the chat works in is
  // `active_cwd` (a subfolder) and is what the cwd button shows.
  const cwd = snap?.cwd || "";
  // A `new-*` draft has no snapshot yet. Its folder is the tab's chatFolder,
  // else the checkout the chat will start in (`tabRoot`).
  const draftTab = isTempSessionTabId(activeTabId)
    ? findTabForSession(projectState, activeTabId ?? "")
    : undefined;
  const isDraft = isTempSessionTabId(activeTabId);
  const checkoutRoot = isDraft ? (draftTab ? tabRoot(draftTab) : "") : cwd;
  const shownCwd = isDraft
    ? (draftTab?.chatFolder || checkoutRoot)
    : (snap?.active_cwd || cwd);
  // The checkout this chat is rooted in — main or a linked worktree. The host
  // is resolved per session, so a remote session's checkouts come from its own
  // host. The proxy admits only SAVED project paths, while `cwd` is the host's
  // absolute path, so a remote read is keyed on the saved project path and
  // `cwd` only matches the answer. An empty cwd keeps the read idle.
  const workspaceHost = resolveSessionHost(projectState, snap?.session_id, {
    fallbackToActive: true,
  });
  const savedProjectPath =
    findProjectPathForTab(projectState, sessionId) ?? projectState.activeProject?.path ?? "";
  const workspaceProject = workspaceHost ? (cwd ? savedProjectPath : "") : cwd;
  const workspace = useSessionWorkspace(workspaceProject, workspaceHost);
  const workspaceChip = describeSessionWorkspace(cwd, workspace.worktrees);
  // Show a small "velo initializing" indicator while the watcher is starting
  // or taking its first snapshot. Poll only until initialisation ends; re-read
  // on toggle (ocode:velo-changed) so enabling from Settings or the project
  // menu updates a mounted status bar immediately.
  useEffect(() => {
    if (!workspaceProject) {
      setVeloInitializing(false);
      setVeloStartedAt(null);
      return;
    }
    setVeloInitializing(false);
    setVeloStartedAt(null);
    let cancelled = false;
    let gen = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      const mine = ++gen;
      try {
        const velo = await api.getVeloStatus(workspaceProject, workspaceHost || undefined);
        if (cancelled || mine !== gen) return;
        const active = velo.state === "starting" || velo.initializing === true;
        setVeloInitializing(active);
        setVeloStartedAt((prev) => (active ? (prev ?? Date.now()) : null));
        if (active) timer = setTimeout(read, 1500);
      } catch {
        // An older host answers 404; hide the indicator rather than surface it.
        if (!cancelled && mine === gen) {
          setVeloInitializing(false);
          setVeloStartedAt(null);
        }
      }
    };
    const onChanged = () => {
      clearTimeout(timer);
      void read();
    };
    window.addEventListener("ocode:velo-changed", onChanged);
    void read();
    return () => {
      cancelled = true;
      clearTimeout(timer);
      window.removeEventListener("ocode:velo-changed", onChanged);
    };
  }, [workspaceProject, workspaceHost]);
  const ctxCur = snap?.context_current_tokens ?? 0;
  const ctxMax = snap?.context_max_tokens ?? 0;
  // Percentage of the context window in use (null = unknown), so the
  // ctx segment can show pressure like the CoworkSidebar gauge.
  const ctxPct = contextPercent(ctxCur, ctxMax);
  // Prefer the per-session snapshot value (populated for headless sessions by
  // the server's per-session accumulator); the global store value is the
  // process-wide daily total, used only as a fallback before a snapshot lands.
  const spending = snap?.spending_usd ?? spendingUSD ?? 0;
  // Per-session token totals, mirroring the TUI sidebar's
  // "In … Cache … Out …" usage line. Absent/0 means unknown (omitted on the
  // wire), so the segment is hidden rather than showing a fabricated 0.
  const inTok = snap?.input_tokens ?? 0;
  const cachedTok = snap?.cached_tokens ?? 0;
  const outTok = snap?.output_tokens ?? 0;
  const totalTok = snap?.total_tokens ?? 0;
  const modifiedCount = snap?.modified_files?.length ?? 0;
  const lspCount = snap?.lsp_servers?.length ?? 0;
  const extraPathsCount = snap?.extra_allowed_paths?.length ?? 0;
  const subagent = snap?.subagent_model || "";
  // This is deliberately independent of snap.main_model. The latter is the
  // sidebar's current configured/effective selection; this row reports the
  // model that was actually dispatched for the most recent accepted send.
  const dispatchedModel = lastDispatchedModel || "";
  const reasoningLevel = snap?.thinking_budget ?? null;

  // Elapsed timers — mirror the TUI's stream timing.
  const sessionElapsedMs = elapsedMsSince(snap?.session_created_at, nowMs);
  const sessionElapsedLabel = sessionElapsedMs != null ? formatDuration(sessionElapsedMs) : null;
  const lastTookMs = snap?.turn_took_ms ?? null;
  const lastTookLabel = lastTookMs != null && lastTookMs >= 1000 ? formatDuration(lastTookMs) : null;
  const lastEndedAt = snap?.turn_ended_at ? new Date(snap.turn_ended_at) : null;
  const lastEndedLabel =
    lastEndedAt && !isNaN(lastEndedAt.getTime()) ? doneTimeFormatter.format(lastEndedAt) : null;
  const currentInputElapsedMs = isRunning
    ? elapsedMsSince(snap?.turn_started_at, nowMs) ?? snap?.turn_elapsed_ms ?? null
    : null;
  const currentInputElapsedLabel =
    currentInputElapsedMs != null && currentInputElapsedMs >= 1000
      ? formatDuration(currentInputElapsedMs)
      : null;

  // Compact display of the cwd — strip the user's HOME prefix if present so
  // long paths don't dominate the row. The full path is in the title attribute.
  const homePrefix = (() => {
    if (!shownCwd) return "";
    const home = "/Users/"; // macOS / Linux home base — the only platforms the web targets.
    const idx = shownCwd.indexOf(home);
    if (idx < 0) return "";
    const slash = shownCwd.indexOf("/", home.length);
    if (slash < 0) return "";
    return shownCwd.substring(0, slash);
  })();
  const displayCwd = homePrefix && shownCwd.startsWith(homePrefix + "/")
    ? "~/" + shownCwd.substring(homePrefix.length + 1)
    : shownCwd;

  // Picking a folder is refused by the server while a turn runs, so the
  // button is disabled for the same window (TUI-started turns count too).
  const openCwdPicker = () => {
    if (!activeTabId) return;
    setCwdPicker({
      tabId: activeTabId,
      draft: isDraft,
      host: resolveSessionHost(projectState, activeTabId, { fallbackToActive: true }),
      checkoutRoot,
      projectPath: findProjectPathForTab(projectState, activeTabId) ?? projectState.activeProject?.path ?? "",
      initialPath: shownCwd,
    });
  };

  const pickCwd = async (picked: string) => {
    const target = cwdPicker;
    setCwdPicker(null);
    if (!target) return;
    // Undefined when the pick is the checkout root itself: no folder recorded.
    const folder = chatFolderFor(picked, target.checkoutRoot);
    if (target.draft) {
      projectContext.dispatch({ type: "SET_TAB_CHAT_FOLDER", id: target.tabId, chatFolder: folder });
      return;
    }
    let saved: { active_cwd: string };
    try {
      saved = await api.setSessionCwd(target.tabId, folder ?? "", target.host);
    } catch (e) {
      reportActionError(e, "Changing chat folder");
      return;
    }
    // The folder is saved. Show it now from the server's reply, onto the
    // snapshot as it is at this moment. The refresh below is a separate step,
    // so its failure is not reported as a failed change.
    const current = getSessionSlice(chatStateRef.current, target.tabId).tuiStatus;
    if (current) {
      chatDispatch({
        type: "SET_TUI_STATUS",
        sessionId: target.tabId,
        status: { ...current, active_cwd: saved.active_cwd || undefined },
      });
    }
    try {
      const status = await api.getSessionStatus(target.tabId, target.host);
      chatDispatch({ type: "SET_TUI_STATUS", sessionId: target.tabId, status });
    } catch (e) {
      reportActionError(e, "Refreshing chat status");
    }
  };

  // The running signal — shared by the expanded row 1 and the collapsed slim
  // row so collapsing never hides the working indicator.
  const runningIndicator =
    runningParts.length > 0 ? (
      <span className="flex items-center gap-1 text-blue-400" title="Agent running status">
        <span className="inline-block h-2 w-2 animate-pulse rounded-full bg-blue-500" />
        <span className="truncate max-w-[28rem]">{runningParts.join("  ·  ")}</span>
      </span>
    ) : isRunning && currentInputElapsedLabel ? (
      <span className="text-blue-400" title="Elapsed since current input">
        · {currentInputElapsedLabel}
      </span>
    ) : null;

  const veloIndicator = veloInitializing ? (
    <span
      role="status"
      className="inline-flex items-center gap-1 text-muted-foreground"
      title="Velo is initializing (starting its watcher or taking the first snapshot)"
    >
      <Loader2 className="h-3 w-3 animate-spin" />
      <span>velo initializing</span>
      {veloStartedAt !== null && (
        <span className="tabular-nums">· {formatDuration(Math.max(0, nowMs - veloStartedAt))}</span>
      )}
    </span>
  ) : null;

  if (collapsedNow) {
    return (
      <div className="flex items-center border-t border-border px-4 py-1 text-xs text-muted-foreground">
        <div className="flex items-center gap-3 min-w-0 flex-1 flex-wrap">
          {runningIndicator}
          {veloIndicator}
          {/* Compact context gauge — the slim row keeps the
              pressure signal visible, not just the expanded rows. */}
          {ctxPct !== null && (
            <span
              className={contextPressureClass(ctxPct)}
              title={`Context: ${ctxCur} / ${ctxMax} tokens (${ctxPct}% of window)`}
            >
              ctx {ctxPct}%
            </span>
          )}
          {error && (
            <span className="text-red-400 truncate max-w-[28rem]" title={error}>
              {error}
            </span>
          )}
          {projectName && (
            <span className="truncate min-w-0" title={projectName}>
              {projectName}
            </span>
          )}
          {/* The cowork/sidebar toggle stays reachable while collapsed: this
              status bar is its ONLY trigger on desktop (and the only one at
              all on a phone, where the slim row is the default), so hiding it
              with the detail rows left no way to open the panel. */}
          <div className="ml-auto flex shrink-0 items-center gap-1">
            {onCoworkToggle && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                onClick={onCoworkToggle}
                title="Toggle cowork panel (⌘/Ctrl+B)"
                aria-label="Toggle cowork panel"
              >
                <PanelRight className="h-4 w-4" />
              </Button>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon"
              onClick={toggleCollapsed}
              title="Expand status bar"
              aria-label="Expand status bar"
            >
              <ChevronUp className="h-4 w-4" />
            </Button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="flex flex-col border-t border-border px-4 py-1.5 text-xs text-muted-foreground gap-0.5">
      {/* Row 1: IDE, subagent, streaming */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-3 min-w-0 flex-wrap">
          {ideStatus && (
            <span className="text-muted-foreground" title="IDE integration">
              · {ideStatus}
            </span>
          )}
          {subagent && (
            <span className="text-foreground" title="Active subagent model">
              · subagent: {subagent}
            </span>
          )}
          {dispatchedModel && (
            <span className="text-foreground" title="Last dispatched model">
              · last model: {dispatchedModel}{reasoningLevel !== null ? ` (reasoning=${reasoningLevel})` : ""}
            </span>
          )}
          {runningIndicator}
          {veloIndicator}
          {/* Last turn took — mirrors TUI's "✓ done at … · took …" */}
          {!isRunning && lastTookLabel && (
            <span className="text-muted-foreground" title={lastEndedLabel ? `Done at ${lastEndedLabel}` : "Last turn duration"}>
              {lastEndedLabel ? `✓ done at ${lastEndedLabel} · took ${lastTookLabel}` : `took ${lastTookLabel}`}
            </span>
          )}
          {/* Entire-session elapsed — only while a turn is running. When the
              turn is done the row shows the frozen "✓ done at … · took …"
              label; keeping a live session clock next to it looks like the
              timer never stopped and keeps re-rendering every second. */}
          {isRunning && sessionElapsedLabel && (
            <span className="text-muted-foreground" title={`Session created at ${snap?.session_created_at}`}>
              session {sessionElapsedLabel}
            </span>
          )}
        </div>
        {error && <span className="text-red-400">{error}</span>}
        <div className="flex items-center gap-3">
          {onStatusClick && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              onClick={onStatusClick}
              title="Show status details"
              aria-label="Show status details"
            >
              <Activity className="h-4 w-4" />
            </Button>
          )}
          {onCoworkToggle && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              onClick={onCoworkToggle}
              title="Toggle cowork panel (⌘/Ctrl+B)"
            >
              <PanelRight className="h-4 w-4" />
            </Button>
          )}
          <SpeechToolbarToggle />
          {projectName && (
            <span className="truncate min-w-0" title={projectName}>
              {projectName}
            </span>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            onClick={toggleCollapsed}
            title="Collapse status bar"
            aria-label="Collapse status bar"
          >
            <ChevronDown className="h-4 w-4" />
          </Button>
        </div>
      </div>
      {/* Row 2: session, cwd, context, spend, files, lsp, extra paths */}
      <div className="flex items-center justify-between gap-3 min-w-0 flex-wrap">
        <div className="flex items-center gap-3 min-w-0 flex-wrap">
          {sessionTitle && (
            <span className="text-muted-foreground truncate max-w-[16rem]" title={sessionTitle}>
              {sessionTitle}
            </span>
          )}
          {sessionId && (
            <CopyableValue
              value={sessionId}
              label="Copy session ID"
              valueClassName="text-foreground"
              testId="statusbar-copy-session-id"
            />
          )}
          {displayCwd && (
            <>
              <button
                type="button"
                data-testid="statusbar-cwd"
                aria-label="Change chat folder"
                className="text-foreground truncate max-w-[18rem] hover:underline cursor-pointer disabled:cursor-not-allowed disabled:no-underline disabled:opacity-60"
                title={isRunning ? `${shownCwd} (change the chat folder after this turn finishes)` : shownCwd}
                disabled={isRunning}
                onClick={openCwdPicker}
              >
                cwd: {displayCwd}
              </button>
              <DirectoryBrowser
                open={cwdPicker !== null}
                onOpenChange={(open) => {
                  if (!open) setCwdPicker(null);
                }}
                initialPath={cwdPicker?.initialPath}
                host={cwdPicker?.host}
                projectPath={cwdPicker?.projectPath}
                onSelect={(path) => {
                  void pickCwd(path);
                }}
              />
            </>
          )}
          {workspaceChip && (
            <span
              className={`${WORKSPACE_TONE_CLASS[workspaceChip.tone]} truncate max-w-[18rem]`}
              title={workspaceChip.title}
              data-testid="statusbar-workspace"
            >
              {workspaceChip.text}
            </span>
          )}
        </div>
        <div className="flex items-center gap-3">
          {(ctxCur > 0 || ctxMax > 0) && (
            <span
              className={
                ctxPct !== null ? contextPressureClass(ctxPct) : "text-muted-foreground"
              }
              title={
                ctxCur > 0
                  ? `Context: ${ctxCur} / ${ctxMax > 0 ? ctxMax : "unknown"} tokens${ctxPct !== null ? ` (${ctxPct}% of window)` : ""}`
                  : `Context: unknown / ${ctxMax} tokens (no provider reading yet)`
              }
            >
              ctx: {ctxCur > 0 ? formatTok(ctxCur) : "?"}/{formatTok(ctxMax)}
              {ctxPct !== null ? ` (${ctxPct}%)` : ""}
            </span>
          )}
          {(inTok > 0 || cachedTok > 0 || outTok > 0) && (
            <span
              className="text-muted-foreground"
              title={`Session tokens — in ${inTok.toLocaleString()} · cached ${cachedTok.toLocaleString()} · out ${outTok.toLocaleString()}${
                totalTok > 0 ? ` · total ${totalTok.toLocaleString()}` : ""
              }`}
            >
              in {formatTok(inTok)} · cache {formatTok(cachedTok)} · out {formatTok(outTok)}
            </span>
          )}
          {spending > 0 && (
            <span
              className="text-muted-foreground"
              title="USD spent on this session (today)"
            >
              ${formatUSD(spending)}
            </span>
          )}
          {modifiedCount > 0 && (
            <span
              className="text-amber-500"
              title="Files modified in this session"
            >
              {modifiedCount} file{modifiedCount === 1 ? "" : "s"}
            </span>
          )}
          {lspCount > 0 && (
            <span
              className="text-muted-foreground"
              title="Active LSP servers"
            >
              lsp: {lspCount}
            </span>
          )}
          {extraPathsCount > 0 && (
            <span
              className="text-muted-foreground"
              title="Extra paths the user has pre-authorized"
            >
              paths: {extraPathsCount}
            </span>
          )}
        </div>
      </div>
    </div>
  );
}

function SpeechToolbarToggle() {
  const { toolbarVisible, toggleToolbar } = useSpeech();
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      onClick={() => toggleToolbar()}
      title={toolbarVisible ? "Hide speech toolbar" : "Show speech toolbar"}
      aria-label={toolbarVisible ? "Hide speech toolbar" : "Show speech toolbar"}
    >
      {toolbarVisible ? <MicOff className="h-4 w-4" /> : <Mic className="h-4 w-4" />}
    </Button>
  );
}
