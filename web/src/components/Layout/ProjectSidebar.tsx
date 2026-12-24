import { Fragment, useState, useMemo, useCallback, useRef, useEffect } from "react";
import { useProjectState } from "../../stores/projectStore";
import { useChatSelector, type ChatState } from "../../stores/chatStore";
import { useTerminalState } from "../../stores/terminalStore";
import { prefetchSession } from "../../lib/sessionPrefetch";
import { api, ApiError } from "../../api/client";
import { eventBus } from "../../lib/eventBus";
import { reportActionErrorMessage } from "../../lib/actionErrors";
import { runProjectGitAction, type ProjectGitOp } from "../../lib/projectGitActions";
import type { Project, ProjectGroup, VeloStatus } from "../../api/types";
import {
  DndContext,
  closestCenter,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
  useSortable,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  FolderGit2,
  LayoutDashboard,
  Plus,
  Trash2,
  ChevronLeft,
  ChevronDown,
  ChevronRight,
  FolderOpen,
  Loader2,
  FolderSearch,
  GripVertical,
  Pencil,
  FolderTree,
  X,
  Bell,
  AlertTriangle,
  Pause,
  ShieldAlert,
  MessageSquare,
  Server,
  Globe,
  SquareTerminal,
  AppWindow,
  RotateCw,
  GitBranch,
  Copy,
  UserCog,
  ArrowDown,
  ArrowUp,
  RefreshCw,
} from "lucide-react";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import ConfirmDialog from "../common/ConfirmDialog";
import { ScrollArea } from "../ui/scroll-area";
import { Tooltip, TooltipTrigger, TooltipContent, TooltipProvider } from "../ui/tooltip";
import { Separator } from "../ui/separator";
import DirectoryBrowser from "./DirectoryBrowser";
import { ContextMenu, type ContextMenuItem } from "./ContextMenu";
import { RemoteProjectStatus } from "./RemoteProjectStatus";
import { useRemoteHostStatus } from "../../hooks/useRemoteHostStatus";
import { useProjectGitCounts } from "../../lib/projectGitCounts";
import { useProjectBrowserTabCounts, useProjectTerminalTabCounts } from "../../lib/projectTabCounts";
import { projectTerminalsKey } from "../Terminal/terminalPersistence";
import { computeProjectDrag, projectDragKey } from "../../lib/projectDrag";
import { cn } from "@/lib/utils";

type SessionStatus = "none" | "idle" | "running";

/** Applies a profile binding chosen from a project's context menu. Returns
 *  false when the server rejects it (unknown profile, remote failure) so the
 *  menu stays open, and surfaces the reason through the app-wide action-error
 *  toast — a binding failure must not look like a successful no-op. */
async function applyProjectProfile(
  onSetProfile: (profile: string) => Promise<void>,
  profile: string,
): Promise<boolean> {
  try {
    await onSetProfile(profile);
    return true;
  } catch (err) {
    const reason = err instanceof Error && err.message ? `: ${err.message}` : ".";
    reportActionErrorMessage(`Could not change the project profile${reason}`);
    return false;
  }
}

type ProjectIndicators = {
  sessionCount: number;
  streamingCount: number;
  stalledCount: number;
  pendingCount: number;
  terminalAlertCount: number;
  /** Open terminal tabs, from the server's shared tab list (every project, not
   *  just the ones this window has activated). */
  terminalTabCount: number;
  /** Open browser tabs, from the server's shared browser strip. */
  browserTabCount: number;
  /** Git working tree: staged, unstaged (incl. untracked), and their total —
   *  the number the Git tab badge shows for the same project. Zero when the
   *  project has no changes, is not a repo, or its remote host is not
   *  connected. */
  gitStaged: number;
  gitUnstaged: number;
  gitChanged: number;
  hasRealSession: boolean;
  anyStreaming: boolean;
  anyStalled: boolean;
  status: SessionStatus;
};

type ProjectSidebarItem = {
  type: "group" | "project";
  data: Project | ProjectGroup;
  groupProjects?: Project[];
  /** Saved linked worktrees of this project, folded under it as a sub tree. */
  worktrees?: Project[];
};

const normProjectPath = (v: string) => v.replace(/\\/g, "/").replace(/\/+$/, "");

/** The directory ocode creates worktree checkouts in, under the main checkout. */
const WORKTREE_DIR_MARK = "/.worktrees/";

/** Identity of a saved project for the worktree maps: host + normalised path,
 *  so a local and a remote project that share a path never mix. */
const worktreeKey = (host: string | undefined, path: string) =>
  `${host ?? ""}\u0000${normProjectPath(path)}`;

/** The saved project a linked worktree belongs under, as a normalised path, or
 *  null. A local row carries the server-derived `worktree_of`. A remote row
 *  never does (the server must not dial a host to list projects), so its
 *  parent is the path before "/.worktrees/". */
function worktreeParentPath(project: Project): string | null {
  if (project.host) {
    const path = normProjectPath(project.path);
    const at = path.indexOf(WORKTREE_DIR_MARK);
    return at > 0 ? path.slice(0, at) : null;
  }
  return project.worktree_of ? normProjectPath(project.worktree_of) : null;
}

/** The tree label for a checkout. A remote row still carrying the server's
 *  default `${host}:${path}` name shows the part after "/.worktrees/" instead. */
function worktreeRowLabel(w: Project): string {
  if (w.host && w.name === `${w.host}:${w.path}`) {
    const path = normProjectPath(w.path);
    const at = path.indexOf(WORKTREE_DIR_MARK);
    if (at >= 0) return path.slice(at + WORKTREE_DIR_MARK.length);
  }
  return w.name;
}

/**
 * Single source of truth for the project-sidebar list. Both the expanded list
 * and the collapsed rail render from this, so a project can never appear in one
 * and not the other. Group order is by `group.order`; projects keep their
 * persisted order within a group (never a name sort). Projects belonging to a
 * collapsed group are omitted, and so are projects whose `group` no longer
 * matches a known group (the backend ungroups on delete/rename, so those are
 * stale/race states), matching the expanded view.
 */
export function buildProjectSidebarOrder(
  projects: Project[],
  groups: ProjectGroup[],
): ProjectSidebarItem[] {
  // Keep the input order within each group. It is the persisted project order
  // used by the expanded sidebar and must not be replaced with a name sort.
  const sortedGroups = [...groups].sort((a, b) => a.order - b.order);
  // A linked worktree whose main checkout is also saved (on the same host)
  // belongs under that project, not in the list. Without a saved parent it
  // stays top-level.
  const savedKeys = new Set(projects.map((p) => worktreeKey(p.host, p.path)));
  const worktreesByParent: Record<string, Project[]> = {};
  const topLevel: Project[] = [];
  for (const project of projects) {
    const parent = worktreeParentPath(project);
    if (
      parent &&
      parent !== normProjectPath(project.path) &&
      savedKeys.has(worktreeKey(project.host, parent))
    ) {
      (worktreesByParent[worktreeKey(project.host, parent)] ??= []).push(project);
    } else {
      topLevel.push(project);
    }
  }
  const withWorktrees = (project: Project): ProjectSidebarItem => ({
    type: "project",
    data: project,
    worktrees: worktreesByParent[worktreeKey(project.host, project.path)],
  });
  const projectsByGroup: Record<string, Project[]> = {};
  for (const project of topLevel) {
    const key = project.group || "";
    if (!projectsByGroup[key]) projectsByGroup[key] = [];
    projectsByGroup[key].push(project);
  }

  const visibleItems: ProjectSidebarItem[] = [];

  for (const group of sortedGroups) {
    const groupProjects = projectsByGroup[group.name] || [];
    visibleItems.push({ type: "group", data: group, groupProjects });
    if (!group.collapsed) {
      for (const project of groupProjects) {
        visibleItems.push(withWorktrees(project));
      }
    }
  }

  // Ungrouped projects remain after all groups.
  const ungrouped = projectsByGroup[""] || [];
  for (const project of ungrouped) {
    visibleItems.push(withWorktrees(project));
  }

  return visibleItems;
}

/** Case-insensitive substring match of the filter keyword against a project's
 *  searchable fields: name, path, host, group, and profile. */
function matchProject(project: Project, needle: string): boolean {
  const h = (project.host ?? "").toLowerCase();
  const g = project.group.toLowerCase();
  const p = (project.profile ?? "").toLowerCase();
  return (
    project.name.toLowerCase().includes(needle) ||
    project.path.toLowerCase().includes(needle) ||
    h.includes(needle) ||
    g.includes(needle) ||
    p.includes(needle)
  );
}

/** Derive per-project indicators from open tabs, chat slices, terminal alerts,
 *  and the project's own git working tree. Covers: # sessions open, streaming
 *  count / stalled (chat streaming stopped), pending permission, terminal beep
 *  (alerted), and changed-file counts. Optimized to only re-render when the
 *  aggregate counts actually change, not on every streamed token. */
function useProjectIndicators(projectPath: string, host?: string): ProjectIndicators {
  const { state: projectState } = useProjectState();
  // Git counts for a remote project are gated on its host being connected:
  // GET /api/git/status?host= is the cold-connect path, so an unconnected
  // host must not be dialed by merely rendering its row (see
  // useProjectGitCounts / SortableProjectRow's hover guard).
  const hostStatus = useRemoteHostStatus(host, !!host);
  const gitCounts = useProjectGitCounts(projectPath, host, !host || !!hostStatus.status?.connected);
  const tabs = projectState.tabsByProject[projectPath] ?? [];
  const sessionCount = tabs.length;
  const hasRealSession = useMemo(
    () => tabs.some((t) => !t.id.startsWith("new-")),
    [tabs],
  );

  // Chat-derived aggregates: streamingCount, stalledCount, pendingCount.
  // The selector closes over `tabs` so the derived counts update even without
  // a chat dispatch when tabs are added/removed.
  const chatAgg = useChatSelector(
    (s: ChatState) => {
      let streamingCount = 0;
      let stalledCount = 0;
      let pendingCount = 0;
      for (const tab of tabs) {
        if (tab.id.startsWith("new-")) continue;
        const slice = s.sessions[tab.id];
        if (!slice) continue;
        const active = slice.isStreaming || slice.turnActive;
        if (slice.turnStalled) stalledCount++;
        else if (active) streamingCount++;
        if (slice.pendingPermission || slice.pendingQuestion) pendingCount++;
      }
      return { streamingCount, stalledCount, pendingCount };
    },
    (a, b) =>
      a.streamingCount === b.streamingCount &&
      a.stalledCount === b.stalledCount &&
      a.pendingCount === b.pendingCount,
  );

  // Terminal-derived aggregate: how many backgrounded terminals emitted a bell.
  // Read through the same host-aware key the store writes (a remote project's
  // entry is `host::path`, never the bare path) and count only terminals that
  // still exist. Counting raw alert-map values let an alert stranded by a
  // cross-window sync (its terminal closed elsewhere) keep the bell lit with no
  // tab to focus; deriving from the terminal list makes that impossible.
  const { state: terminalState } = useTerminalState();
  const terminalAlertCount = useMemo(() => {
    const entry = terminalState.byProject[projectTerminalsKey(projectPath, host)];
    if (!entry?.alerts) return 0;
    let c = 0;
    for (const t of entry.terminals) if (entry.alerts[t.id]) c++;
    return c;
  }, [terminalState, projectPath, host]);

  // Open terminal / browser tabs come from the SHARED server lists, not the
  // live stores: terminalStore.byProject only holds projects this window
  // opened, and the browser strip is only synced for the project on screen.
  // Both are keyed by projectTerminalsKey(path, host).
  const tabCountKey = projectTerminalsKey(projectPath, host);
  const terminalTabCounts = useProjectTerminalTabCounts();
  const browserTabCounts = useProjectBrowserTabCounts();
  const terminalTabCount = terminalTabCounts[tabCountKey] ?? 0;
  const browserTabCount = browserTabCounts[tabCountKey] ?? 0;

  const anyStreaming = chatAgg.streamingCount > 0;
  const anyStalled = chatAgg.stalledCount > 0;

  const status: SessionStatus = useMemo(() => {
    if (sessionCount === 0) return "none";
    if (anyStreaming) return "running";
    return hasRealSession ? "idle" : "none";
  }, [sessionCount, anyStreaming, hasRealSession]);

  return {
    sessionCount,
    streamingCount: chatAgg.streamingCount,
    stalledCount: chatAgg.stalledCount,
    pendingCount: chatAgg.pendingCount,
    terminalAlertCount,
    terminalTabCount,
    browserTabCount,
    gitStaged: gitCounts.staged,
    gitUnstaged: gitCounts.unstaged,
    gitChanged: gitCounts.total,
    hasRealSession,
    anyStreaming,
    anyStalled,
    status,
  };
}

function SessionDot({ status }: { status: SessionStatus }) {
  if (status === "none") return null;
  return (
    <span
      className={`shrink-0 h-1.5 w-1.5 rounded-full ${
        status === "running"
          ? "bg-blue-500 animate-pulse"
          : "bg-muted-foreground/25"
      }`}
    />
  );
}

function ProjectBadges({ indicators }: { indicators: ProjectIndicators }) {
  const {
    sessionCount,
    streamingCount,
    stalledCount,
    pendingCount,
    terminalAlertCount,
    terminalTabCount,
    browserTabCount,
    gitStaged,
    gitUnstaged,
    gitChanged,
  } = indicators;
  const hasAny =
    sessionCount > 0 ||
    streamingCount > 0 ||
    stalledCount > 0 ||
    pendingCount > 0 ||
    terminalAlertCount > 0 ||
    terminalTabCount > 0 ||
    browserTabCount > 0 ||
    gitChanged > 0;
  if (!hasAny) return null;
  // Unified attention signal: chat stopped (stalled), waiting for input
  // (pending permission/question), or terminal emitted a bell/notification
  // sound. A single Bell badge makes the "needs you" state scannable while
  // the detailed badges below preserve the exact breakdown.
  const attentionTotal = stalledCount + pendingCount + terminalAlertCount;
  const hasAttention = attentionTotal > 0;
  const attentionTitle = [
    stalledCount > 0 ? `${stalledCount} stopped` : null,
    pendingCount > 0 ? `${pendingCount} waiting for input` : null,
    terminalAlertCount > 0 ? `${terminalAlertCount} notification sound` : null,
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <span className="flex items-center gap-1 shrink-0">
      {hasAttention && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-red-500/15 px-1.5 text-[10px] font-medium leading-none text-red-600 dark:text-red-400"
          title={`${attentionTotal} need attention (${attentionTitle})`}
        >
          <Bell className="w-2.5 h-2.5" />
          {attentionTotal}
        </span>
      )}
      {/* # sessions open */}
      {sessionCount > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-foreground/[0.06] px-1.5 text-[10px] font-medium leading-none text-muted-foreground"
          title={`${sessionCount} session${sessionCount === 1 ? "" : "s"} open`}
        >
          <MessageSquare className="w-2.5 h-2.5" />
          {sessionCount}
        </span>
      )}
      {/* streaming count */}
      {streamingCount > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-blue-500/15 px-1.5 text-[10px] font-medium leading-none text-blue-600 dark:text-blue-400"
          title={`${streamingCount} streaming`}
        >
          <Loader2 className="w-2.5 h-2.5 animate-spin" />
          {streamingCount}
        </span>
      )}
      {/* chat streaming stopped / stalled */}
      {stalledCount > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-amber-500/15 px-1.5 text-[10px] font-medium leading-none text-amber-600 dark:text-amber-400"
          title={`${stalledCount} stalled (streaming stopped)`}
        >
          <Pause className="w-2.5 h-2.5" />
          {stalledCount}
          <AlertTriangle className="w-2.5 h-2.5" />
        </span>
      )}
      {/* pending permission / question */}
      {pendingCount > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-amber-500/20 px-1.5 text-[10px] font-medium leading-none text-amber-700 dark:text-amber-300"
          title={`${pendingCount} pending permission`}
        >
          <ShieldAlert className="w-2.5 h-2.5" />
          {pendingCount}
        </span>
      )}
      {/* terminal beep / bell */}
      {terminalAlertCount > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-red-500/15 px-1.5 text-[10px] font-medium leading-none text-red-600 dark:text-red-400"
          title={`${terminalAlertCount} terminal beep`}
        >
          <Bell className="w-2.5 h-2.5" />
          {terminalAlertCount}
        </span>
      )}
      {/* git working-tree changes (staged + unstaged) — informational, not an
          attention signal, so it never joins the Bell total above */}
      {gitChanged > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-violet-500/15 px-1.5 text-[10px] font-medium leading-none text-violet-600 dark:text-violet-400"
          title={`${gitChanged} changed file${gitChanged === 1 ? "" : "s"} (${gitStaged} staged · ${gitUnstaged} unstaged)`}
          aria-label={`${gitChanged} git changed files`}
        >
          <GitBranch className="w-2.5 h-2.5" />
          {gitChanged}
        </span>
      )}
      {/* Open terminal / browser tabs. Informational like the git chip: an
          open tab is not an attention signal, so neither joins the Bell. */}
      {terminalTabCount > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-foreground/[0.06] px-1.5 text-[10px] font-medium leading-none text-muted-foreground"
          title={`${terminalTabCount} terminal tab${terminalTabCount === 1 ? "" : "s"} open`}
        >
          <SquareTerminal className="w-2.5 h-2.5" />
          {terminalTabCount}
        </span>
      )}
      {browserTabCount > 0 && (
        <span
          className="inline-flex h-[18px] items-center gap-1 rounded-md bg-foreground/[0.06] px-1.5 text-[10px] font-medium leading-none text-muted-foreground"
          title={`${browserTabCount} browser tab${browserTabCount === 1 ? "" : "s"} open`}
        >
          <AppWindow className="w-2.5 h-2.5" />
          {browserTabCount}
        </span>
      )}
    </span>
  );
}

// ── Inline Rename Hook ──────────────────────────────────────────────────────

function useInlineRename(
  initialName: string,
  onRename: (name: string) => Promise<void>,
) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(initialName);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (editing) {
      inputRef.current?.focus();
      inputRef.current?.select();
    }
  }, [editing]);

  const start = useCallback(() => {
    setValue(initialName);
    setError(null);
    setEditing(true);
  }, [initialName]);

  const commit = useCallback(async () => {
    const trimmed = value.trim();
    if (trimmed && trimmed !== initialName) {
      try {
        await onRename(trimmed);
        setError(null);
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
        return;
      }
    }
    setEditing(false);
  }, [value, initialName, onRename]);

  const cancel = useCallback(() => {
    setEditing(false);
    setError(null);
    setValue(initialName);
  }, [initialName]);

  return { editing, value, setValue, inputRef, start, commit, cancel, error };
}

// ── Worktree sub tree ───────────────────────────────────────────────────────

interface ProjectWorktreeTreeProps {
  project: Project;
  worktrees: Project[];
  isActive: (p: Project) => boolean;
  onSelect: (p: Project) => void;
}

/** Sub tree under a project that has linked worktrees: the original checkout
 *  first, then each worktree. Selecting a row opens that checkout's sessions. */
function ProjectWorktreeTree({ project, worktrees, isActive, onSelect }: ProjectWorktreeTreeProps) {
  const rows: { key: string; label: string; target: Project }[] = [
    { key: project.path, label: "original", target: project },
    ...worktrees.map((w) => ({ key: w.path, label: worktreeRowLabel(w), target: w })),
  ];
  return (
    <div className="ml-4 border-l border-border/60 pl-1.5" role="group" aria-label={`${project.name} checkouts`}>
      {rows.map((row) => (
        <button
          key={row.key}
          type="button"
          title={row.target.path}
          onClick={() => onSelect(row.target)}
          className={cn(
            "flex w-full items-center gap-1.5 rounded-md px-2 py-1 text-left text-[12px] transition-colors duration-150 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring",
            isActive(row.target)
              ? "bg-foreground/[0.08] text-foreground"
              : "text-muted-foreground hover:bg-foreground/[0.04]",
          )}
        >
          <GitBranch className="w-3 h-3 shrink-0" />
          <span className="truncate">{row.label}</span>
        </button>
      ))}
    </div>
  );
}

// ── Sortable Project Row ────────────────────────────────────────────────────

interface SortableProjectRowProps {
  project: Project;
  isActive: boolean;
  onSelect: () => void;
  /** Mobile only: dismiss the off-canvas drawer once a tab has been opened
   *  from the row's remote inventory (whose controls stop propagation). */
  onRevealTab?: () => void;
  onEdit?: () => void;
  /** "Duplicate as remote…" — offered on every row (local, SSH and WSL). */
  onDuplicate: () => void;
  onRemove: () => void;
  onRename: (name: string) => Promise<void>;
  onCreateGroup: (name: string) => Promise<void>;
  onAddToGroup: (group: string) => Promise<void>;
  onRemoveFromGroup: () => Promise<void>;
  onSetProfile: (profile: string) => Promise<void>;
  groups: ProjectGroup[];
  profiles: string[];
}

/** Velo snapshot-watcher actions for a project's context menu. Status is read
 *  once when the menu opens (never polled per project). A remote 404 means the
 *  host's ocode predates /api/velo, so the only thing to offer is a restart:
 *  never fall back to the local watcher, which would watch the wrong machine. */
function useVeloMenu(project: Project): {
  items: ContextMenuItem[];
  onOpen: () => void;
} {
  const [velo, setVelo] = useState<VeloStatus | null>(null);
  const [error, setError] = useState<string | null>(null);

  const onOpen = useCallback(() => {
    setError(null);
    // Drop the previous status until this open's fetch resolves: a failed load
    // must not leave an update enabled with a stale/unknown configured_binary.
    setVelo(null);
    api
      .getVeloStatus(project.path, project.host)
      .then(setVelo)
      .catch((err: unknown) => {
        if (project.host && err instanceof ApiError && err.status === 404) {
          setError("Restart the host to enable Velo");
          return;
        }
        setError(err instanceof Error && err.message ? err.message : String(err));
      });
  }, [project.path, project.host]);

  const update = useCallback(
    async (enabled: boolean): Promise<boolean> => {
      try {
        const next = await api.setVelo(
          { project: project.path, enabled, binary: velo?.configured_binary ?? "" },
          project.host,
        );
        setVelo(next);
        window.dispatchEvent(new CustomEvent("ocode:velo-changed"));
        setError(null);
        return true;
      } catch (err) {
        const reason =
          project.host && err instanceof ApiError && err.status === 404
            ? ": Restart the host to enable Velo"
            : err instanceof Error && err.message ? `: ${err.message}` : ".";
        reportActionErrorMessage(`Could not update Velo${reason}`);
        // Returning false keeps the menu open so the failure is visible here.
        return false;
      }
    },
    [project.path, project.host, velo?.configured_binary],
  );

  const items = useMemo<ContextMenuItem[]>(() => {
    const list: ContextMenuItem[] = [
      {
        label: "Enable Velo watch",
        // A failed status load leaves `velo` null, so there is no known
        // configured_binary; allowing an update would send binary: "" and drop
        // a persisted override. Keep both actions off until a status loads.
        disabled: !velo || velo.enabled,
        onClick: () => update(true),
      },
      {
        label: "Disable Velo watch",
        disabled: !velo || !velo.enabled,
        onClick: () => update(false),
      },
    ];
    if (error) {
      list.push({ label: error, onClick: () => {}, disabled: true });
    } else if (velo) {
      list.push({ label: `Velo: ${velo.state}`, onClick: () => {}, disabled: true });
    }
    return list;
  }, [velo, error, update]);

  return { items, onOpen };
}

function SortableProjectRow({
  project,
  isActive,
  onSelect,
  onRevealTab,
  onEdit,
  onDuplicate,
  onRemove,
  onRename,
  onCreateGroup,
  onAddToGroup,
  onRemoveFromGroup,
  onSetProfile,
  groups,
  profiles,
}: SortableProjectRowProps) {
  const indicators = useProjectIndicators(project.path, project.host);
  const status = indicators.status;
  const rename = useInlineRename(project.name, onRename);
  // Remote host status is owned here (not inside RemoteProjectStatus) so the
  // row's context menu can trigger the same Restart. Disabled for local rows.
  const hostStatus = useRemoteHostStatus(project.host, !!project.host);
  // Restarting a remote host kills its running chats and terminals, so the
  // context menu and the status line's Restart buttons all open ONE confirm
  // owned here; only its confirm calls `hostStatus.restart`.
  const [restartConfirmOpen, setRestartConfirmOpen] = useState(false);
  const requestRestart = useCallback(() => setRestartConfirmOpen(true), []);
  const confirmRestart = useCallback(async () => {
    setRestartConfirmOpen(false);
    hostStatus.restart();
  }, [hostStatus.restart]);
  // Warm both of the project's loads while the pointer is still on the row:
  // the session list (so `selectProject` finds a cache hit and the switch never
  // blocks on a round-trip) and the project's active transcript (so the chat
  // tab paints from data already in flight).
  const { state: sidebarState, prefetchProjectSessions } = useProjectState();
  // A remote project must NOT be warmed while its host is unconnected: the
  // session-list fetch goes through /api/remote/{host}/... which cold-connects
  // the host server-side (SSH reachability → provision → server start →
  // tunnel). That is a multi-second-to-minutes operation, and doing it on a
  // pointer crossing the row made the SPA look hung. Connection is an explicit
  // action (the row's Connect button); hover warm-up resumes once connected.
  const remoteReady = !project.host || !!hostStatus.status?.connected;
  const veloMenu = useVeloMenu(project);
  const prefetchProjectActiveTab = useCallback(() => {
    if (!remoteReady) return;
    prefetchProjectSessions(project);
    const tabId = sidebarState.activeTabByProject[project.path];
    if (tabId) prefetchSession(tabId, project.host);
  }, [prefetchProjectSessions, sidebarState.activeTabByProject, project, remoteReady]);

  const contextItems: ContextMenuItem[] = useMemo(() => {
    const items: ContextMenuItem[] = [
      ...projectGitMenuItems(project.name, project.path, project.host, remoteReady),
      { separator: true, label: "", onClick: () => {} },
      ...veloMenu.items,
      { separator: true, label: "", onClick: () => {} },
      ...(project.host && onEdit ? [{ label: "Edit connection", icon: <Pencil className="w-3.5 h-3.5" />, onClick: onEdit }] : []),
      ...(project.host
        ? [{ label: "Restart remote server", icon: <RotateCw className="w-3.5 h-3.5" />, onClick: requestRestart }]
        : []),
      { label: "Duplicate as remote…", icon: <Copy className="w-3.5 h-3.5" />, onClick: onDuplicate },
      { label: "Rename", icon: <Pencil className="w-3.5 h-3.5" />, onClick: rename.start },
      { label: "Remove", icon: <Trash2 className="w-3.5 h-3.5" />, onClick: onRemove, destructive: true },
      { separator: true, label: "", onClick: () => {} },
    ];

    if (groups.length === 0) {
      items.push({
        label: "Create group",
        icon: <FolderTree className="w-3.5 h-3.5" />,
        onClick: () => onCreateGroup("New group"),
      });
    } else {
      // Add to group submenu items
      const availableGroups = groups.filter((g) => g.name !== project.group);
      if (availableGroups.length > 0) {
        for (const g of availableGroups) {
          items.push({
            label: `Move to "${g.name}"`,
            icon: <FolderTree className="w-3.5 h-3.5" />,
            onClick: () => onAddToGroup(g.name),
          });
        }
      }
      if (project.group) {
        items.push({
          label: "Remove from group",
          icon: <X className="w-3.5 h-3.5" />,
          onClick: onRemoveFromGroup,
        });
      }
      if (!project.group) {
        items.push({
          label: "Create group",
          icon: <FolderTree className="w-3.5 h-3.5" />,
          onClick: () => onCreateGroup("New group"),
        });
      }
    }

    // Offered when profiles exist OR this project has a binding, so a stale
    // binding (profile renamed/deleted elsewhere) stays clearable even when no
    // profiles are defined.
    if (profiles.length > 0 || project.profile) {
      const missing = !!project.profile && !profiles.includes(project.profile);
      items.push({ separator: true, label: "", onClick: () => {} });
      items.push({
        label: project.profile
          ? missing
            ? `Profile: ${project.profile} (missing)`
            : `Profile: ${project.profile}`
          : "Profile: window default",
        icon: <UserCog className="w-3.5 h-3.5" />,
        onClick: () => {},
        disabled: true,
      });
      for (const name of ["", ...profiles]) {
        if (name === (project.profile ?? "")) continue;
        items.push({
          label: name ? `Use profile "${name}"` : "Use window profile",
          icon: <UserCog className="w-3.5 h-3.5" />,
          onClick: () => applyProjectProfile(onSetProfile, name),
        });
      }
    }

    return items;
  }, [groups, project.name, project.path, project.group, project.host, remoteReady, veloMenu.items, rename.start, onRemove, onCreateGroup, onAddToGroup, onRemoveFromGroup, onEdit, onDuplicate, requestRestart, project.profile, profiles, onSetProfile]);

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: projectDragKey(project.path, project.host) });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : 1,
  };

  return (
    <div ref={setNodeRef} style={style} className="group relative py-0.5">
      <ContextMenu items={contextItems} onOpen={veloMenu.onOpen}>
        <div
          className={cn(
            "flex w-full flex-wrap items-start gap-x-2 gap-y-1 rounded-lg px-2 py-[7px] text-left cursor-pointer select-none transition-colors duration-150 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring",
            isActive
              ? "bg-foreground/[0.08] text-foreground"
              : "text-muted-foreground hover:bg-foreground/[0.04]"
          )}
          onClick={onSelect}
          onMouseEnter={prefetchProjectActiveTab}
          onFocus={prefetchProjectActiveTab}
          role="button"
          tabIndex={0}
          aria-current={isActive ? "true" : undefined}
        >
          <span
            className="-ml-1 mt-[3px] shrink-0 cursor-grab active:cursor-grabbing opacity-0 group-hover:opacity-40 hover:!opacity-100 touch-none"
            {...attributes}
            {...listeners}
          >
            <GripVertical className="w-3.5 h-3.5" />
          </span>
          {project.host ? (
            <Server className="mt-[1px] w-4 h-4 shrink-0 text-sky-600/90 dark:text-sky-400/90" />
          ) : (
            <FolderGit2
              className={cn(
                "mt-[1px] w-4 h-4 shrink-0",
                isActive ? "text-foreground/80" : "text-muted-foreground/70",
              )}
            />
          )}
          <div data-testid="project-label" className="flex-1 min-w-[5rem] text-left">
            {rename.editing ? (
              <>
                <Input
                  ref={rename.inputRef}
                  value={rename.value}
                  onChange={(e) => rename.setValue(e.target.value)}
                  onBlur={rename.commit}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") rename.commit();
                    if (e.key === "Escape") rename.cancel();
                  }}
                  className="h-5 py-0 px-1 text-sm"
                  onClick={(e) => e.stopPropagation()}
                  onMouseDown={(e) => e.preventDefault()}
                />
                {rename.error && (
                  <div className="text-xs text-destructive truncate">{rename.error}</div>
                )}
              </>
            ) : (
              <>
                <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="min-w-[5rem] flex-1 truncate text-[13px] font-medium leading-5 text-foreground">{project.name}</span>
                  <span className="ml-auto flex shrink-0 items-center gap-1">
                    <ProjectBadges indicators={indicators} />
                    <SessionDot status={status} />
                  </span>
                </div>
                <div className="mt-0.5 flex min-w-0 items-center gap-1.5">
                  <span
                    className="min-w-0 flex-1 truncate text-[11px] leading-4 text-muted-foreground"
                    title={project.host ? `${project.host}:${project.path}` : project.path}
                  >
                    {project.host ? project.host : project.path}
                  </span>
                  {project.profile && (
                    <span
                      className="shrink-0 max-w-[6rem] truncate rounded bg-foreground/[0.07] px-1.5 text-[10px] font-medium leading-4 text-muted-foreground"
                      title={`Profile ${project.profile}`}
                    >
                      {project.profile}
                    </span>
                  )}
                </div>
              </>
            )}
            {project.host && (
              <RemoteProjectStatus
                project={project}
                statusState={hostStatus}
                onRevealTab={onRevealTab}
                onRequestRestart={requestRestart}
              />
            )}
          </div>
        </div>
      </ContextMenu>
      {/* Sibling of the clickable row, outside it: dialog portal clicks
          bubble through the React tree and would otherwise select the
          project (closing the mobile drawer) behind the dialog. */}
      {project.host && (
        <ConfirmDialog
          open={restartConfirmOpen}
          title="Restart remote server?"
          description={
            <>
              Restart ocode on <span className="font-medium text-foreground break-all">{project.host}</span>. Running
              chats and terminals on that host will be interrupted.
            </>
          }
          confirmLabel="Restart host"
          onConfirm={confirmRestart}
          onCancel={() => setRestartConfirmOpen(false)}
        />
      )}
    </div>
  );
}

// ── Project Git Menu ────────────────────────────────────────────────────────

const PROJECT_GIT_OPS: { op: ProjectGitOp; icon: React.ReactNode }[] = [
  { op: "fetch", icon: <RefreshCw className="w-3.5 h-3.5" /> },
  { op: "pull", icon: <ArrowDown className="w-3.5 h-3.5" /> },
  { op: "push", icon: <ArrowUp className="w-3.5 h-3.5" /> },
];

/** Git fetch / pull / push for a project row. A click runs in the background
 *  and closes the menu at once (no `return` from onClick, so the menu never
 *  waits on the network); the outcome lands in the toast and the Git tab.
 *  `enabled` is false for a remote whose host is not connected, because a
 *  click would cold-connect it. */
function projectGitMenuItems(
  name: string,
  path: string,
  host: string | undefined,
  enabled: boolean,
): ContextMenuItem[] {
  return PROJECT_GIT_OPS.map(({ op, icon }) => ({
    label: `Git ${op}`,
    icon,
    disabled: !enabled,
    onClick: () => {
      void runProjectGitAction(op, { name, path, host });
    },
  }));
}

// ── Sortable Group Header ───────────────────────────────────────────────────

interface SortableGroupHeaderProps {
  group: ProjectGroup;
  projectCount: number;
  onToggle: () => void;
  onRename: (name: string) => Promise<void>;
  /** Opens the delete confirm; the header never deletes the group itself. */
  onDelete: () => void;
}

function SortableGroupHeader({
  group,
  projectCount,
  onToggle,
  onRename,
  onDelete,
}: SortableGroupHeaderProps) {
  const rename = useInlineRename(group.name, onRename);

  const contextItems: ContextMenuItem[] = useMemo(
    () => [
      { label: "Rename", icon: <Pencil className="w-3.5 h-3.5" />, onClick: rename.start },
      { label: "Delete group", icon: <Trash2 className="w-3.5 h-3.5" />, onClick: onDelete, destructive: true },
    ],
    [rename.start, onDelete],
  );

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: `group:${group.name}` });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : 1,
  };

  return (
    <div ref={setNodeRef} style={style} className="group/header pt-1.5">
      <ContextMenu items={contextItems}>
        <div className="flex items-center gap-1 rounded-md px-1.5 py-1 transition-colors hover:bg-foreground/[0.04]">
          <span
            className="shrink-0 cursor-grab active:cursor-grabbing opacity-0 group-hover/header:opacity-60 hover:!opacity-100 touch-none"
            {...attributes}
            {...listeners}
          >
            <GripVertical className="w-3 h-3" />
          </span>
          <Button
            variant="ghost"
            size="sm"
            className="h-6 px-1 py-0 text-[11px] font-semibold uppercase tracking-[0.08em] text-muted-foreground/80 hover:bg-transparent hover:text-foreground gap-1"
            onClick={onToggle}
          >
            {group.collapsed ? (
              <ChevronRight className="w-3.5 h-3.5 opacity-70" />
            ) : (
              <ChevronDown className="w-3.5 h-3.5 opacity-70" />
            )}
            {rename.editing ? (
              <>
                <Input
                  ref={rename.inputRef}
                  value={rename.value}
                  onChange={(e) => rename.setValue(e.target.value)}
                  onBlur={rename.commit}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") rename.commit();
                    if (e.key === "Escape") rename.cancel();
                  }}
                  className="h-4 py-0 px-1 text-xs w-24"
                  onClick={(e) => e.stopPropagation()}
                  onMouseDown={(e) => e.preventDefault()}
                />
                {rename.error && (
                  <div className="text-xs text-destructive truncate">{rename.error}</div>
                )}
              </>
            ) : (
              <span>{group.name}</span>
            )}
            <span className="font-normal text-muted-foreground/60">({projectCount})</span>
          </Button>
        </div>
      </ContextMenu>
    </div>
  );
}

// ── Create Group Dialog ─────────────────────────────────────────────────────

function CreateGroupDialog({
  open,
  onClose,
  onCreate,
}: {
  open: boolean;
  onClose: () => void;
  onCreate: (name: string) => Promise<void>;
}) {
  const [name, setName] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setName("New group");
      setTimeout(() => inputRef.current?.select(), 50);
    }
  }, [open]);

  if (!open) return null;

  return (
    <div className="px-3 py-2 border-t border-border">
      <div className="flex gap-2">
        <Input
          ref={inputRef}
          value={name}
          onChange={(e) => setName(e.target.value)}
          onKeyDown={async (e) => {
            if (e.key === "Enter" && name.trim()) {
              await onCreate(name.trim());
              onClose();
            }
            if (e.key === "Escape") onClose();
          }}
          className="h-7 text-xs flex-1"
          autoFocus
        />
        <Button
          size="sm"
          className="h-7 text-xs"
          onClick={async () => {
            if (name.trim()) {
              await onCreate(name.trim());
              onClose();
            }
          }}
        >
          Create
        </Button>
        <Button variant="ghost" size="sm" className="h-7 text-xs" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

// ── Add Remote Project Dialog ───────────────────────────────────────────────

function AddRemoteDialog({
  open,
  onClose,
  onAdd,
  initialPath = "",
  initialHost = "",
  initialPort,
  initialName = "",
  allowName = false,
  heading = "Add Remote Project",
  submitLabel = "Add Remote",
}: {
  open: boolean;
  onClose: () => void;
  onAdd: (host: string, path: string, port?: number, name?: string) => Promise<void>;
  /** Prefill for the remote path — used by "Duplicate as remote…" so the
   *  source project's path does not have to be retyped. */
  initialPath?: string;
  /** Prefill for the remote host — used by "Duplicate as remote…" so a
   *  duplicated remote project keeps its host (editable). */
  initialHost?: string;
  /** Prefill for the remote SSH port (optional). */
  initialPort?: number;
  /** Prefill for the display name (optional). Used by "Duplicate as remote…"
   *  to carry the source project's name, editable by the user. */
  initialName?: string;
  /** When true, show an editable display-name field. Only meaningful for the
   *  duplicate flow; plain "Add Remote" derives the name from host:path. */
  allowName?: boolean;
  heading?: string;
  submitLabel?: string;
}) {
  const [host, setHost] = useState("");
  const [path, setPath] = useState("");
  const [port, setPort] = useState("");
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const hostRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setHost(initialHost);
      setPath(initialPath);
      setPort(initialPort ? String(initialPort) : "");
      setName(initialName);
      setError(null);
      setLoading(false);
      setTimeout(() => hostRef.current?.focus(), 50);
    }
  }, [open, initialPath, initialHost, initialPort, initialName]);

  if (!open) return null;

  const handleAdd = async () => {
    const h = host.trim();
    const p = path.trim();
    if (!h) { setError("Host is required (e.g. user@host or wsl:Ubuntu)"); return; }
    if (!p) { setError("Remote path is required"); return; }
    const parsedPort = port.trim() ? Number(port) : undefined;
    if (parsedPort !== undefined && (!Number.isInteger(parsedPort) || parsedPort < 1 || parsedPort > 65535)) { setError("SSH port must be between 1 and 65535"); return; }
    setLoading(true);
    setError(null);
    try {
      await onAdd(h, p, parsedPort, name.trim() || undefined);
      onClose();
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="px-3 py-2 border-t border-border bg-muted/30">
      <div className="text-xs font-semibold text-foreground mb-2 flex items-center gap-1.5">
        <Server className="w-3.5 h-3.5 text-sky-600" />
        {heading}
      </div>
      <div className="flex flex-col gap-2">
        <Input
          ref={hostRef}
          value={host}
          onChange={(e) => setHost(e.target.value)}
          placeholder="user@host or wsl:Ubuntu"
          className="h-7 text-xs"
          onKeyDown={(e) => { if (e.key === "Enter") handleAdd(); if (e.key === "Escape") onClose(); }}
        />
        <Input
          value={path}
          onChange={(e) => setPath(e.target.value)}
          placeholder="/home/user/project or ~/project"
          className="h-7 text-xs"
          onKeyDown={(e) => { if (e.key === "Enter") handleAdd(); if (e.key === "Escape") onClose(); }}
        />
        <Input value={port} onChange={(e) => setPort(e.target.value)} placeholder="SSH port (optional; ignored for WSL)" inputMode="numeric" className="h-7 text-xs" />
        {allowName && (
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Display name (optional)" className="h-7 text-xs" />
        )}
        {error && <div className="text-[11px] text-destructive">{error}</div>}
        <div className="text-[11px] text-muted-foreground">
          SSH: uses system <code className="bg-muted px-1 rounded">ssh</code> config. WSL: <code className="bg-muted px-1 rounded">wsl:</code>distro on Windows.
        </div>
        <div className="flex gap-2">
          <Button size="sm" className="flex-1 h-7 text-xs" onClick={handleAdd} disabled={loading}>
            {loading ? <Loader2 className="w-3 h-3 animate-spin" /> : null}
            {submitLabel}
          </Button>
          <Button variant="outline" size="sm" className="h-7 text-xs" onClick={onClose} disabled={loading}>
            Cancel
          </Button>
        </div>
      </div>
    </div>
  );
}

type RemoteEditInput = {
  old_host: string;
  old_path: string;
  path: string;
  kind: "ssh" | "wsl";
  user?: string;
  host?: string;
  port?: number;
  distro?: string;
};

function remoteEditDefaults(project: Project) {
  const kind = project.remote_kind ?? (project.host?.startsWith("wsl:") ? "wsl" : "ssh");
  if (kind === "wsl") {
    return { kind: "wsl" as const, user: "", host: "", port: "", distro: project.remote_distro ?? project.host?.slice(4) ?? "", path: project.path };
  }
  const target = project.host ?? "";
  const at = target.indexOf("@");
  return {
    kind: "ssh" as const,
    user: project.remote_user ?? (at >= 0 ? target.slice(0, at) : ""),
    host: project.remote_host ?? (at >= 0 ? target.slice(at + 1) : target),
    port: project.remote_port ? String(project.remote_port) : "",
    distro: "",
    path: project.path,
  };
}

function EditRemoteDialog({
  project,
  onClose,
  onSave,
}: {
  project: Project | null;
  onClose: () => void;
  onSave: (input: RemoteEditInput) => Promise<void>;
}) {
  const [form, setForm] = useState(() => project ? remoteEditDefaults(project) : remoteEditDefaults({ path: "", host: "", name: "", added_at: "", last_used_at: "", order: 0, group: "" }));
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (project) {
      setForm(remoteEditDefaults(project));
      setError(null);
    }
  }, [project]);

  if (!project) return null;
  const set = (key: string, value: string) => setForm((current) => ({ ...current, [key]: value }));
  const handleSave = async () => {
    if (!form.path.trim()) { setError("Remote path is required"); return; }
    if (form.kind === "ssh" && !form.host.trim()) { setError("SSH host is required"); return; }
    // An empty WSL distro selects the Windows default distribution.
    const port = form.kind === "ssh" && form.port ? Number(form.port) : undefined;
    if (port !== undefined && (!Number.isInteger(port) || port < 1 || port > 65535)) { setError("SSH port must be between 1 and 65535"); return; }
    setLoading(true);
    setError(null);
    try {
      await onSave({
        old_host: project.host ?? "",
        old_path: project.path,
        path: form.path.trim(),
        kind: form.kind,
        ...(form.kind === "ssh" ? { user: form.user.trim() || undefined, host: form.host.trim(), port } : { distro: form.distro.trim() }),
      });
      onClose();
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  };
  return (
    <div className="px-3 py-2 border-t border-border bg-muted/30">
      <div className="text-xs font-semibold text-foreground mb-2 flex items-center gap-1.5"><Server className="w-3.5 h-3.5 text-sky-600" />Edit Remote Project</div>
      <div className="flex flex-col gap-2">
        <select value={form.kind} onChange={(e) => set("kind", e.target.value)} className="h-7 rounded-md border border-input bg-background px-2 text-xs">
          <option value="ssh">SSH</option><option value="wsl">WSL</option>
        </select>
        {form.kind === "ssh" ? <>
          <Input value={form.user} onChange={(e) => set("user", e.target.value)} placeholder="Username (optional)" className="h-7 text-xs" />
          <Input value={form.host} onChange={(e) => set("host", e.target.value)} placeholder="Hostname or SSH alias" className="h-7 text-xs" />
          <Input value={form.port} onChange={(e) => set("port", e.target.value)} placeholder="SSH port (optional, default 22)" inputMode="numeric" className="h-7 text-xs" />
        </> : <Input value={form.distro} onChange={(e) => set("distro", e.target.value)} placeholder="WSL distribution (blank = default)" className="h-7 text-xs" />}
        <Input value={form.path} onChange={(e) => set("path", e.target.value)} placeholder="Remote project path" className="h-7 text-xs" />
        {error && <div className="text-[11px] text-destructive">{error}</div>}
        <div className="text-[11px] text-muted-foreground">Saving disconnects existing terminals for this project; open terminals reconnect with the new destination.</div>
        <div className="flex gap-2"><Button size="sm" className="flex-1 h-7 text-xs" onClick={handleSave} disabled={loading}>{loading ? <Loader2 className="w-3 h-3 animate-spin" /> : null}Save</Button><Button variant="outline" size="sm" className="h-7 text-xs" onClick={onClose} disabled={loading}>Cancel</Button></div>
      </div>
    </div>
  );
}

// ── Main Sidebar ────────────────────────────────────────────────────────────

function CollapsedProjectButton({
  project,
  isActive,
  onSelect,
  onEdit,
  onDuplicate,
  onToggleExpand,
  onRemove,
  onAddToGroup,
  onRemoveFromGroup,
  onSetProfile,
  groups,
  profiles,
}: {
  project: Project;
  isActive: boolean;
  onSelect: () => void;
  onEdit?: () => void;
  onDuplicate: () => void;
  onToggleExpand: () => void;
  onRemove: () => void;
  onAddToGroup: (group: string) => void;
  onRemoveFromGroup: () => void;
  onSetProfile: (profile: string) => Promise<void>;
  groups: ProjectGroup[];
  profiles: string[];
}) {
  const indicators = useProjectIndicators(project.path, project.host);
  // Same hover-warming as the expanded row, with the same cold-connect guard:
  // an unconnected remote host must not be connected by a pointer crossing the
  // rail icon (see SortableProjectRow for the full rationale).
  const { state: railState, prefetchProjectSessions } = useProjectState();
  const hostStatus = useRemoteHostStatus(project.host, !!project.host);
  const remoteReady = !project.host || !!hostStatus.status?.connected;
  const veloMenu = useVeloMenu(project);
  const prefetchProjectActiveTab = useCallback(() => {
    if (!remoteReady) return;
    prefetchProjectSessions(project);
    const tabId = railState.activeTabByProject[project.path];
    if (tabId) prefetchSession(tabId, project.host);
  }, [prefetchProjectSessions, railState.activeTabByProject, project, remoteReady]);
  const showCount = indicators.sessionCount > 0;
  // Prioritize overlays: pending > terminal alert > streaming > stalled.
  // Any attention state (chat stopped / waiting for input / terminal bell)
  // renders a Bell glyph so the collapsed rail signals "needs you" at a
  // glance; pure streaming keeps the pulsing dot.
  const hasPending = indicators.pendingCount > 0;
  const hasAlert = indicators.terminalAlertCount > 0;
  const hasStreaming = indicators.streamingCount > 0;
  const hasStalled = indicators.stalledCount > 0;
  const hasAttention = hasPending || hasAlert || hasStalled;
  const attentionTotal =
    indicators.pendingCount + indicators.terminalAlertCount + indicators.stalledCount;
  const overlayColor = hasPending
    ? "bg-amber-500"
    : hasAlert
      ? "bg-red-500"
      : hasStreaming
        ? "bg-blue-500"
        : hasStalled
          ? "bg-amber-400"
          : null;
  const overlayTitle = hasPending
    ? `${indicators.pendingCount} waiting for input`
    : hasAlert
      ? `${indicators.terminalAlertCount} notification sound`
      : hasStreaming && !hasStalled
        ? `${indicators.streamingCount} streaming`
        : hasStalled
          ? `${indicators.stalledCount} stopped`
          : "";
  const tooltipDetails = [
    `${indicators.sessionCount} session${indicators.sessionCount === 1 ? "" : "s"}`,
    hasStreaming ? `${indicators.streamingCount} streaming` : null,
    hasStalled ? `${indicators.stalledCount} stalled` : null,
    hasPending ? `${indicators.pendingCount} pending` : null,
    hasAlert ? `${indicators.terminalAlertCount} beep` : null,
  ]
    .filter(Boolean)
    .join(" · ");
  // The rail has one tooltip line; the git detail rides along with it so a
  // project with changes but no open session still explains its badge.
  const gitChanged = indicators.gitChanged;
  const gitDetail =
    gitChanged > 0
      ? `${gitChanged} changed file${gitChanged === 1 ? "" : "s"} (${indicators.gitStaged} staged · ${indicators.gitUnstaged} unstaged)`
      : null;
  // Open terminal / browser tabs ride along too: the rail has no badge row,
  // so the tooltip is the only place they can show.
  const tabDetail = [
    indicators.terminalTabCount > 0
      ? `${indicators.terminalTabCount} terminal tab${indicators.terminalTabCount === 1 ? "" : "s"}`
      : null,
    indicators.browserTabCount > 0
      ? `${indicators.browserTabCount} browser tab${indicators.browserTabCount === 1 ? "" : "s"}`
      : null,
  ]
    .filter(Boolean)
    .join(" · ");
  const tooltipLine = [showCount ? tooltipDetails : null, gitDetail, tabDetail || null]
    .filter(Boolean)
    .join(" · ");
  // Collapsed rail has no inline editor, so rename can't complete here;
  // expanding lets the rename finish in the expanded row (the expanded
  // row's Rename is the inline-edit entry point for remote SSH/WSL).
  const contextItems: ContextMenuItem[] = useMemo(() => {
    const items: ContextMenuItem[] = [
      ...projectGitMenuItems(project.name, project.path, project.host, remoteReady),
      { separator: true, label: "", onClick: () => {} },
      ...veloMenu.items,
      { separator: true, label: "", onClick: () => {} },
      ...(onEdit ? [{ label: "Edit connection", icon: <Pencil className="w-3.5 h-3.5" />, onClick: onEdit }] : []),
      { label: "Duplicate as remote…", icon: <Copy className="w-3.5 h-3.5" />, onClick: onDuplicate },
      {
        label: "Rename",
        icon: <Pencil className="w-3.5 h-3.5" />,
        onClick: () => {
          onSelect();
          onToggleExpand();
        },
      },
      { label: "Remove", icon: <Trash2 className="w-3.5 h-3.5" />, onClick: onRemove, destructive: true },
      { separator: true, label: "", onClick: () => {} },
    ];
    const availableGroups = (groups || []).filter((g) => g.name !== project.group);
    for (const g of availableGroups) {
      items.push({
        label: `Move to "${g.name}"`,
        icon: <FolderTree className="w-3.5 h-3.5" />,
        onClick: () => onAddToGroup(g.name),
      });
    }
    if (project.group) {
      items.push({
        label: "Remove from group",
        icon: <X className="w-3.5 h-3.5" />,
        onClick: onRemoveFromGroup,
      });
    }
    // Offered when profiles exist OR this project has a binding, so a stale
    // binding (profile renamed/deleted elsewhere) stays clearable even when no
    // profiles are defined.
    if (profiles.length > 0 || project.profile) {
      const missing = !!project.profile && !profiles.includes(project.profile);
      items.push({ separator: true, label: "", onClick: () => {} });
      items.push({
        label: project.profile
          ? missing
            ? `Profile: ${project.profile} (missing)`
            : `Profile: ${project.profile}`
          : "Profile: window default",
        icon: <UserCog className="w-3.5 h-3.5" />,
        onClick: () => {},
        disabled: true,
      });
      for (const name of ["", ...profiles]) {
        if (name === (project.profile ?? "")) continue;
        items.push({
          label: name ? `Use profile "${name}"` : "Use window profile",
          icon: <UserCog className="w-3.5 h-3.5" />,
          onClick: () => applyProjectProfile(onSetProfile, name),
        });
      }
    }

    return items;
  }, [groups, project.name, project.path, project.host, project.group, remoteReady, veloMenu.items, onRemove, onAddToGroup, onRemoveFromGroup, onSelect, onToggleExpand, onEdit, onDuplicate, project.profile, profiles, onSetProfile]);

  return (
    <ContextMenu items={contextItems} onOpen={veloMenu.onOpen}>
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          variant="ghost"
          size="sm"
          aria-label={project.host ? `${project.host}:${project.path}` : project.name}
          className={`relative p-2 h-9 w-9 rounded-lg transition-colors ${
            isActive
              ? "bg-foreground/[0.08] text-foreground"
              : "text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground"
          }`}
          onClick={onSelect}
          onMouseEnter={prefetchProjectActiveTab}
          onFocus={prefetchProjectActiveTab}
        >
          {project.host ? <Server className="w-4 h-4 text-sky-600" /> : <FolderGit2 className="w-4 h-4" />}
          {showCount && (
            <span className="absolute -top-1 -right-1 min-w-[14px] h-[14px] px-0.5 rounded-full bg-muted-foreground text-white text-[8px] leading-[14px] font-bold text-center border border-background">
              {indicators.sessionCount}
            </span>
          )}
          {/* git changed-file count: bottom-left so it never collides with the
              session count (top-right) or the attention/streaming dot
              (bottom-right) */}
          {gitChanged > 0 && (
            <span
              title={gitDetail ?? undefined}
              aria-label={`${gitChanged} git changed files`}
              className="absolute -bottom-0.5 -left-0.5 min-w-[14px] h-[14px] px-0.5 rounded-full bg-violet-600 text-white text-[8px] leading-[14px] font-bold text-center border border-background"
            >
              {gitChanged}
            </span>
          )}
          {overlayColor && (
            <span
              title={hasAttention ? `${attentionTotal} need attention (${overlayTitle})` : overlayTitle}
              className={`absolute -bottom-0.5 -right-0.5 flex h-4 w-4 items-center justify-center rounded-full border-2 border-background text-white ${overlayColor} ${hasStreaming && !hasAttention ? "animate-pulse" : ""}`}
            >
              {hasAttention ? (
                <Bell className="h-2 w-2" />
              ) : (
                <span className="h-2.5 w-2.5 rounded-full" />
              )}
            </span>
          )}
        </Button>
      </TooltipTrigger>
      <TooltipContent side="right">
        <div className="text-xs">
          <div className="font-medium">{project.name}</div>
          {project.profile && (
            <div className="text-xs text-muted-foreground">Profile: {project.profile}</div>
          )}
          {project.host && <div className="text-sky-600 dark:text-sky-400 flex items-center gap-1"><Globe className="w-3 h-3" />{project.host}:{project.path}</div>}
          {tooltipLine && <div className="text-muted-foreground">{tooltipLine}</div>}
        </div>
      </TooltipContent>
    </Tooltip>
    </ContextMenu>
  );
}

interface Props {
  isOpen: boolean;
  onToggle: () => void;
  /** Current width in pixels. When set, overrides the default w-60. */
  width?: number;
  /**
   * When true, render as an off-canvas left drawer with a backdrop instead of
   * an inline flex column. Mirrors CoworkSidebar's mobile branch: the drawer is
   * always mounted (so it can slide) and the collapsed rail is skipped.
   */
  isMobile?: boolean;
  /**
   * Open the Pulse cross-project dashboard. The dashboard is GLOBAL — it spans
   * every project — so it is a SIBLING of the project list: a direct icon
   * button beside the "Projects" heading, not a project row (which would
   * wrongly imply project scope) and not an item inside a menu (which buries a
   * top-level view and reads the same way). Omit it and the button is not
   * rendered at all, so a half-mounted tree never offers a dead control.
   */
  onOpenDashboard?: () => void;
}

export default function ProjectSidebar({ isOpen, onToggle, width, isMobile, onOpenDashboard }: Props) {
  const {
    state,
    selectProject,
    addProject,
    addRemoteProject,
    duplicateProjectAsRemote,
    updateRemoteProject,
    removeProject,
    renameProject,
    reorderProjects,
    setProjectGroup,
    setProjectProfile,
    createGroup,
    deleteGroup,
    renameGroup,
    reorderGroups,
    setGroupCollapsed,
  } = useProjectState();
  // Profile names offered by each project row's "Use profile" menu items.
  const [profileNames, setProfileNames] = useState<string[]>([]);
  useEffect(() => {
    const refresh = () => {
      api
        .listProfiles()
        .then((d) => setProfileNames(d.profiles.map((p) => p.name).sort()))
        .catch((err) => console.error("Failed to load profiles", err));
    };
    refresh();
    return eventBus.on("profile.changed", refresh);
  }, []);
  const [adding, setAdding] = useState(false);
  const [newPath, setNewPath] = useState("");
  const [browserOpen, setBrowserOpen] = useState(false);
  const [creatingGroup, setCreatingGroup] = useState(false);
  const [addingRemote, setAddingRemote] = useState(false);
  const [editingRemote, setEditingRemote] = useState<Project | null>(null);
  // Source of a "Duplicate as remote…" action; while set, the Add Remote
  // dialog is reused with the source's path prefilled and its name/group
  // carried into the new entry.
  const [duplicatingRemote, setDuplicatingRemote] = useState<Project | null>(null);
  /** Keyword filter applied to the project list (name, path, host, group, profile). */
  const [filter, setFilter] = useState("");
  // Removing a project or a group is a one-click, un-undoable list edit, so
  // every entry point (context menus, the row's trash button) only sets one of
  // these and lets the shared ConfirmDialog do the mutation. They hold the
  // subject (not just a callback) so each confirm can name exactly what it is
  // about to drop.
  const [pendingRemove, setPendingRemove] = useState<Project | null>(null);
  // Group + how many projects the server will ungroup (HandleDeleteGroup).
  const [pendingGroupDelete, setPendingGroupDelete] = useState<{
    name: string;
    projectCount: number;
  } | null>(null);

  const confirmRemoveProject = useCallback(async () => {
    const target = pendingRemove;
    if (!target) return;
    // No catch: the store re-throws, and ConfirmDialog renders the reason
    // inline and stays open so a failed removal never looks like a done one.
    await removeProject(target.path, target.host);
    setPendingRemove(null);
  }, [pendingRemove, removeProject]);

  const confirmDeleteGroup = useCallback(async () => {
    const target = pendingGroupDelete;
    if (!target) return;
    await deleteGroup(target.name);
    setPendingGroupDelete(null);
  }, [pendingGroupDelete, deleteGroup]);

  // Rendered in every surface (expanded list, mobile drawer, collapsed rail) —
  // the rail branch has no dialogs of its own, and a confirm that is missing
  // from the surface the user clicked is a confirm that never appears.
  const renderConfirms = () => (
    <>
      <ConfirmDialog
        open={pendingRemove !== null}
        title="Remove project from the list?"
        // Deliberately NOT "this cannot be undone": removal only drops the
        // entry from projects.json (projects.Store.Remove), so files and
        // transcripts survive and the folder can be re-added. The host+path is
        // shown because two projects can share a path across hosts.
        description={
          pendingRemove && (
            <>
              <span className="font-medium text-foreground break-all">{pendingRemove.name}</span>{" "}
              <span className="font-mono text-xs break-all">
                ({pendingRemove.host ? `${pendingRemove.host}:${pendingRemove.path}` : pendingRemove.path})
              </span>
              <div className="mt-1 text-xs">
                Its files and chat sessions are not deleted — you can add this folder again at any
                time.
              </div>
            </>
          )
        }
        confirmLabel="Remove"
        pendingLabel="Removing…"
        onConfirm={confirmRemoveProject}
        onCancel={() => setPendingRemove(null)}
      />
      <ConfirmDialog
        open={pendingGroupDelete !== null}
        title="Delete group?"
        description={
          pendingGroupDelete && (
            <>
              <span className="font-medium text-foreground break-all">
                {pendingGroupDelete.name}
              </span>{" "}
              will be deleted.
              <div className="mt-1 text-xs">
                {pendingGroupDelete.projectCount === 0 ? (
                  <>No projects are in this group.</>
                ) : (
                  <>
                    Its {pendingGroupDelete.projectCount}{" "}
                    {pendingGroupDelete.projectCount === 1 ? "project" : "projects"} will move to
                    Ungrouped — to put {pendingGroupDelete.projectCount === 1 ? "it" : "them"} back
                    you would have to move {pendingGroupDelete.projectCount === 1 ? "it" : "them"} one
                    by one.
                  </>
                )}
              </div>
            </>
          )
        }
        confirmLabel="Delete group"
        pendingLabel="Deleting…"
        onConfirm={confirmDeleteGroup}
        onCancel={() => setPendingGroupDelete(null)}
      />
    </>
  );

  const toggleGroupCollapse = useCallback((name: string, currentlyCollapsed: boolean) => {
    setGroupCollapsed(name, !currentlyCollapsed);
  }, [setGroupCollapsed]);

  const handleAdd = async () => {
    const path = newPath.trim();
    if (!path) return;
    await addProject(path);
    setNewPath("");
    setAdding(false);
  };

  const handleAddRemote = useCallback(async (host: string, path: string, port?: number) => {
    await addRemoteProject(host, path, port);
  }, [addRemoteProject]);

  // "Duplicate as remote…": reuse the source project's path, name and group
  // for a NEW (host, path) entry. The backend rejects a target that is already
  // saved (409), which the dialog surfaces verbatim.
  const handleDuplicateRemote = useCallback(async (host: string, path: string, port?: number, name?: string) => {
    const source = duplicatingRemote;
    if (!source) return;
    const resolvedName = (name && name.trim()) ? name.trim() : source.name;
    await duplicateProjectAsRemote({
      host,
      path,
      ...(port ? { port } : {}),
      ...(resolvedName ? { name: resolvedName } : {}),
      ...(source.group ? { group: source.group } : {}),
    });
  }, [duplicatingRemote, duplicateProjectAsRemote]);

  // Rendered in BOTH the expanded list and the collapsed rail: "Duplicate as
  // remote…" is offered on every row, and the rail (a separate render branch)
  // has no dialogs of its own — a dialog missing from the surface the user
  // clicked is a dialog that never appears.
  const renderDuplicateRemoteDialog = () => (
    <AddRemoteDialog
      open={duplicatingRemote !== null}
      onClose={() => setDuplicatingRemote(null)}
      onAdd={handleDuplicateRemote}
      initialPath={duplicatingRemote?.path ?? ""}
      initialHost={duplicatingRemote?.host ?? ""}
      initialPort={duplicatingRemote?.remote_port}
      initialName={duplicatingRemote?.name ?? ""}
      allowName
      heading={duplicatingRemote ? `Duplicate "${duplicatingRemote.name}" as remote` : "Duplicate as remote"}
      submitLabel="Duplicate"
    />
  );

  // Build the sorted list: groups first (in group order), then ungrouped projects
  const sortedItems = useMemo(() => {
    return buildProjectSidebarOrder(state.projects || [], state.groups || []);
  }, [state.projects, state.groups]);

  // Keyword filter over the project list: name, path, host, group, profile.
  // Collapsed groups are opened for the filtered view so a keyword can surface
  // a project nested under them. A group header only renders when it has at
  // least one matching project.
  const filteredItems = useMemo(() => {
    if (!filter) return sortedItems;
    const needle = filter.toLowerCase();
    const result: ProjectSidebarItem[] = [];
    for (const item of sortedItems) {
      if (item.type === "project") {
        if (matchProject(item.data as Project, needle)) result.push(item);
      } else {
        const group = item.data as ProjectGroup;
        const matching = (item.groupProjects || []).filter((p) => matchProject(p, needle));
        if (matching.length > 0) {
          result.push({ type: "group", data: group, groupProjects: matching });
        }
      }
    }
    return result;
  }, [sortedItems, filter]);

  // The collapsed rail mirrors the expanded list exactly — same projects, same
  // order, projects in a collapsed group hidden — so a project never appears in
  // one surface and not the other. Uncapped: the rail scrolls instead.
  const railProjects = useMemo(
    () =>
      filteredItems
        .filter((item) => item.type === "project")
        .flatMap((item) => [item.data as Project, ...(item.worktrees ?? [])]),
    [filteredItems],
  );

  // DnD sensors
  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: { distance: 5 },
    }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );

  const handleDragEnd = useCallback(
    (event: DragEndEvent) => {
      const { active, over } = event;
      if (!over || active.id === over.id) return;

      const activeId = String(active.id);
      const overId = String(over.id);

      // Check if this is a group reorder
      if (activeId.startsWith("group:") && overId.startsWith("group:")) {
        const groupNames = (state.groups ?? []).map((g) => g.name);
        const oldIndex = groupNames.indexOf(activeId.replace("group:", ""));
        const newIndex = groupNames.indexOf(overId.replace("group:", ""));
        if (oldIndex !== -1 && newIndex !== -1) {
          const newOrder = arrayMove(groupNames, oldIndex, newIndex);
          reorderGroups(newOrder);
        }
        return;
      }

      // Project drop — resolve to a reorder (same bucket) or a cross-bucket
      // move (group change + position). Dropping on a group header moves the
      // project into that group. Refs carry {path, host?} so remote (host,
      // verbatim path) entries keep their own identity and order.
      const result = computeProjectDrag(state.projects, state.groups || [], activeId, overId);
      if (result.type === "reorder") {
        reorderProjects(result.refs);
      } else if (result.type === "move") {
        void (async () => {
          await setProjectGroup(result.ref.path, result.group, result.ref.host);
          await reorderProjects(result.refs);
        })();
      }
    },
    [state.groups, state.projects, reorderGroups, reorderProjects, setProjectGroup],
  );

  // Shared sortable identity for projects: local entries key on the path,
  // remote (SSH/WSL) entries on (host, verbatim path) — the same key
  // computeProjectDrag uses, so DnD ids always resolve.
  const sortableIds = useMemo(
    () => sortedItems.map((item) => {
      if (item.type === "group") return `group:${(item.data as ProjectGroup).name}`;
      const p = item.data as Project;
      return projectDragKey(p.path, p.host);
    }),
    [sortedItems],
  );

  const handleCreateGroup = useCallback(
    async (name: string) => {
      await createGroup(name);
      // Move active project into the new group if one is selected
      if (state.activeProject) {
        await setProjectGroup(state.activeProject.path, name, state.activeProject.host);
      }
    },
    [createGroup, setProjectGroup, state.activeProject],
  );

  // Mobile: off-canvas left drawer + backdrop. The body is shared with the
  // desktop expanded branch via the hoisted renderExpandedInner() below; the
  // collapsed rail is intentionally skipped on mobile (a 40px rail would still
  // consume a column of an already narrow viewport, and the drawer's closed
  // state — translate-x-full — already means "hidden").
  if (isMobile) {
    return (
      <>
        {isOpen && (
          <div className="fixed inset-0 z-40 bg-black/50" onClick={onToggle} aria-hidden="true" />
        )}
        <div
          className={`fixed inset-y-0 left-0 z-50 flex w-72 max-w-[85vw] flex-col border-r border-border bg-card transition-transform duration-200 ${
            isOpen ? "translate-x-0" : "-translate-x-full"
          }`}
        >
          {renderExpandedInner()}
        </div>
      </>
    );
  }

  // Collapsed state for sidebar
  if (!isOpen) {
    return (
      <TooltipProvider delayDuration={300}>
        <div
          className="flex flex-col items-center py-2.5 w-12 shrink-0 border-r border-border bg-card"
          data-testid="sidebar-collapsed-rail"
        >
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                className="p-2 h-9 w-9 rounded-lg text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground"
                onClick={onToggle}
              >
                <ChevronLeft className="w-4 h-4 rotate-180" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="right">Show project sidebar</TooltipContent>
          </Tooltip>
          <Separator className="my-1.5 w-6" />
          {railProjects.length > 0 && (
            // Scroll instead of capping, so every project in the expanded list
            // is reachable from the rail. ScrollArea's overlay scrollbar keeps
            // a classic one from eating the 40px column. `min-h-0` lets the
            // flex child shrink below its content height so it scrolls.
            <ScrollArea className="flex-1 min-h-0 w-full [&_[data-radix-scroll-area-viewport]>div]:w-full [&_[data-radix-scroll-area-viewport]>div]:table-fixed">
              <div className="flex flex-col items-center gap-2 py-1">
                {railProjects.map((p) => (
                  <CollapsedProjectButton
                    key={projectDragKey(p.path, p.host)}
                    project={p}
                    isActive={state.activeProject?.path === p.path && (state.activeProject?.host ?? "") === (p.host ?? "")}
                    onSelect={() => selectProject(p)}
                    onEdit={p.host ? () => setEditingRemote(p) : undefined}
                    onDuplicate={() => setDuplicatingRemote(p)}
                    onToggleExpand={onToggle}
                    onRemove={() => setPendingRemove(p)}
                    onAddToGroup={(group) => setProjectGroup(p.path, group, p.host)}
                    onRemoveFromGroup={() => setProjectGroup(p.path, "", p.host)}
                    onSetProfile={(profile) => setProjectProfile(p.path, profile, p.host)}
                    groups={state.groups}
                    profiles={profileNames}
                  />
                ))}
              </div>
            </ScrollArea>
          )}
        </div>
        {renderConfirms()}
        {renderDuplicateRemoteDialog()}
      </TooltipProvider>
    );
  }

  // Shared body of the expanded sidebar (header + project list + add-project
  // footer + dialogs). A hoisted function declaration (not a const) so the
  // mobile drawer branch above can call it without duplicating ~140 lines.
  //
  // The TooltipProvider lives HERE, inside the shared body, not in the
  // branches: the header's dashboard icon is a Radix Tooltip and both callers
  // (mobile drawer, desktop expanded column) previously rendered this body
  // with no provider ancestor, which throws "Tooltip must be used within
  // TooltipProvider". Only the collapsed rail brought its own.
  function renderExpandedInner() {
    // The list rows, shared between the filtered (no drag) and unfiltered
    // (draggable) render branches so the map is written once. Drag is
    // disabled while a filter is active: handleDragEnd reorders the full
    // project list from only the visible refs, which would silently drop
    // filtered-out projects.
    const rows = filteredItems.map((item) => {
      if (item.type === "group") {
        const group = item.data as ProjectGroup;
        const groupProjects = item.groupProjects || [];
        return (
          <SortableGroupHeader
            key={`group:${group.name}`}
            group={group}
            projectCount={groupProjects.length}
            onToggle={() => toggleGroupCollapse(group.name, !!group.collapsed)}
            onRename={(name) => renameGroup(group.name, name)}
            onDelete={() => setPendingGroupDelete({ name: group.name, projectCount: groupProjects.length })}
          />
        );
      }
      const project = item.data as Project;
      const isProjectActive = (p: Project) =>
        state.activeProject?.path === p.path && (state.activeProject?.host ?? "") === (p.host ?? "");
      return (
        <Fragment key={projectDragKey(project.path, project.host)}>
        <SortableProjectRow
          project={project}
          isActive={isProjectActive(project)}
          onSelect={() => {
            selectProject(project);
            // On mobile the list is a drawer: picking a project
            // should dismiss it so the workspace is visible.
            if (isMobile) onToggle();
          }}
          // Same drawer dismissal when a tab is opened from the
          // row's remote inventory, whose controls stop
          // propagation (so the onSelect above never runs).
          onRevealTab={isMobile ? onToggle : undefined}
          onEdit={project.host ? () => setEditingRemote(project) : undefined}
          onDuplicate={() => setDuplicatingRemote(project)}
          onRemove={() => setPendingRemove(project)}
          onRename={(name) => renameProject(project.path, name, project.host)}
          onCreateGroup={async (name) => {
            await createGroup(name);
            await setProjectGroup(project.path, name, project.host);
          }}
          onAddToGroup={(group) => setProjectGroup(project.path, group, project.host)}
          onRemoveFromGroup={() => setProjectGroup(project.path, "", project.host)}
          onSetProfile={(profile) => setProjectProfile(project.path, profile, project.host)}
          groups={state.groups}
          profiles={profileNames}
        />
        {item.worktrees && item.worktrees.length > 0 && (
          <ProjectWorktreeTree
            project={project}
            worktrees={item.worktrees}
            isActive={isProjectActive}
            onSelect={(p) => {
              selectProject(p);
              if (isMobile) onToggle();
            }}
          />
        )}
        </Fragment>
      );
    });
    return (
      <TooltipProvider delayDuration={300}>
      <>

      {/* Header */}
      <div className="flex items-center gap-1 px-2.5 h-12 shrink-0 border-b border-border/60">
        <h2 className="flex-1 min-w-0 px-1 text-[13px] font-semibold tracking-tight text-foreground truncate">Projects</h2>
        <div className="flex shrink-0">
          <Input
            type="text"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder="Filter projects…"
            className="h-7 text-xs w-[180px] shrink-0"
          />
          {filter && (
            <Button
              variant="outline"
              size="sm"
              className="h-7 w-7 p-0 shrink-0 rounded-md ml-1 text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground"
              onClick={() => setFilter("")}
              aria-label="Clear filter"
            >
              <X className="w-3 h-3" />
            </Button>
          )}
        </div>
        {state.loading && state.projects.length > 0 && (
          // A refresh (reconnect, focus, profile change) keeps the loaded list
          // on screen and shows this instead of replacing it with a spinner.
          <Loader2
            data-testid="projects-refreshing"
            aria-label="Refreshing projects"
            className="w-3.5 h-3.5 shrink-0 text-muted-foreground animate-spin"
          />
        )}
        {onOpenDashboard && (
          // The Pulse dashboard is GLOBAL — it spans every project — so it is a
          // sibling of the project list, not an action inside it. A hamburger
          // menu here (the previous shape) buried a top-level view two clicks
          // deep and read as project-scoped, so it is a direct icon button
          // beside the heading instead. aria-label carries the name, since the
          // control is an icon with no visible text.
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                className="h-7 w-7 p-0 shrink-0 rounded-md text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground"
                onClick={onOpenDashboard}
                data-testid="open-dashboard"
                aria-label="Open dashboard"
              >
                <LayoutDashboard className="w-4 h-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom">Dashboard — all projects</TooltipContent>
          </Tooltip>
        )}
        <Button
          variant="ghost"
          size="sm"
          className="h-7 w-7 p-0 shrink-0 rounded-md text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground"
          onClick={onToggle}
          aria-label="Collapse project sidebar"
        >
          <ChevronLeft className="w-4 h-4" />
        </Button>
      </div>

      {/* Project list */}
      <ScrollArea className="flex-1 [&_[data-radix-scroll-area-viewport]>div]:w-full [&_[data-radix-scroll-area-viewport]>div]:table-fixed">
        {state.loading && state.projects.length === 0 ? (
          <div data-testid="projects-loading" className="flex items-center justify-center py-12">
            <Loader2 className="w-5 h-5 text-muted-foreground animate-spin" />
          </div>
        ) : filter && !filteredItems.some((item) => item.type === "project") ? (
          <div className="px-4 py-10 text-center text-[12px] text-muted-foreground">
            <FolderOpen className="w-7 h-7 mx-auto mb-2.5 text-muted-foreground/40" />
            <p className="font-medium text-foreground/80">No matching projects</p>
            <p className="mt-1 text-muted-foreground/70">Clear the filter or add a project root</p>
          </div>
        ) : state.projects.length === 0 ? (
          <div className="px-4 py-10 text-center text-[12px] text-muted-foreground">
            <FolderOpen className="w-7 h-7 mx-auto mb-2.5 text-muted-foreground/40" />
            <p className="font-medium text-foreground/80">No projects yet</p>
            <p className="mt-1 text-muted-foreground/70">Add a project root below</p>
          </div>
        ) : (
          filter ? (
            <div className="px-1.5 py-1.5">{rows}</div>
          ) : (
            <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
              <SortableContext items={sortableIds} strategy={verticalListSortingStrategy}>
                <div className="px-1.5 py-1.5">{rows}</div>
              </SortableContext>
            </DndContext>
          )
        )}
      </ScrollArea>

      {/* Add project */}
      <div className="border-t border-border/60 p-2">
        {adding ? (
          <div className="flex flex-col gap-2">
            <div className="flex gap-2">
              <Input
                type="text"
                value={newPath}
                onChange={(e) => setNewPath(e.target.value)}
                placeholder="/path/to/project"
                className="h-8 text-xs flex-1"
                onKeyDown={(e) => {
                  if (e.key === "Enter") handleAdd();
                  if (e.key === "Escape") setAdding(false);
                }}
                autoFocus
              />
              <Button
                variant="outline"
                size="sm"
                className="h-8 w-8 p-0 shrink-0"
                onClick={() => setBrowserOpen(true)}
                title="Browse for folder"
              >
                <FolderSearch className="w-3.5 h-3.5" />
              </Button>
            </div>
            <div className="flex gap-2">
              <Button size="sm" className="flex-1 h-7 text-xs" onClick={handleAdd}>
                Add
              </Button>
              <Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => setAdding(false)}>
                Cancel
              </Button>
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-0.5">
            <Button
              variant="ghost"
              size="sm"
              className="w-full justify-start gap-2 h-8 px-2 rounded-md text-[12px] font-normal text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground"
              onClick={() => setAdding(true)}
            >
              <Plus className="w-3.5 h-3.5 shrink-0" />
              <span className="min-w-0 truncate">Add project</span>
            </Button>
            <Button
              variant="ghost"
              size="sm"
              className="w-full justify-start gap-2 h-8 px-2 rounded-md text-[12px] font-normal text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground"
              onClick={() => setAddingRemote(true)}
            >
              <Server className="w-3.5 h-3.5 shrink-0 text-sky-600/80 dark:text-sky-400/80" />
              <span className="min-w-0 truncate">Add remote (SSH / WSL)</span>
            </Button>
            {state.projects.length > 0 && (
              <Button
                variant="ghost"
                size="sm"
                className="w-full justify-start gap-2 h-8 px-2 rounded-md text-[12px] font-normal text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground"
                onClick={() => setCreatingGroup(true)}
              >
                <FolderTree className="w-3.5 h-3.5 shrink-0" />
                <span className="min-w-0 truncate">New group</span>
              </Button>
            )}
          </div>
        )}
      </div>

      <AddRemoteDialog open={addingRemote} onClose={() => setAddingRemote(false)} onAdd={handleAddRemote} />
      {renderDuplicateRemoteDialog()}
      <EditRemoteDialog project={editingRemote} onClose={() => setEditingRemote(null)} onSave={updateRemoteProject} />
      <CreateGroupDialog open={creatingGroup} onClose={() => setCreatingGroup(false)} onCreate={handleCreateGroup} />
      <DirectoryBrowser open={browserOpen} onOpenChange={setBrowserOpen} onSelect={(path) => { setNewPath(path); setBrowserOpen(false); }} />
      {renderConfirms()}
      </>
      </TooltipProvider>
    );
  }

  // Expanded state (desktop inline column; mobile is handled by the drawer
  // branch above).
  return (
    <div
      className="flex flex-col border-r border-border bg-card flex-shrink-0"
      style={width ? { width: `${width}px` } : undefined}
    >
      {renderExpandedInner()}
    </div>
  );
}
