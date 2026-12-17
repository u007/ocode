import {
  createContext,
  useContext,
  useEffect,
  useCallback,
  useMemo,
  useRef,
  type ReactNode,
} from "react";
import { Store, useSelector } from "@tanstack/react-store";
import { api } from "../api/client";
import type {
  Project,
  ProjectGroup,
  SessionInfo,
  ServerProjectTabs,
} from "../api/types";
import { eventBus } from "../lib/eventBus";
import {
  loadCachedProjects,
  projectCacheKey,
  pruneProjectCache,
  removeProjectFromCache,
} from "../lib/offlineSync";
import { truncateTitle, MAX_TITLE_TOOLTIP_CHARS } from "../lib/title";

// "preview" is no longer a button in the session sub-tab strip: it means the
// session's top-strip preview tab is the focused surface.
export type SessionSubTabId =
  "chat" | "agents" | "changes" | "logs" | "status" | "preview" | "uml";
export type ProjectMetadataStatus = "loading" | "ready" | "error";

export interface Tab {
  id: string; // session ID (or `new-<ts>` temp ID before first message)
  projectPath: string;
  title: string;
  activeSubTab: SessionSubTabId;
  /** Set once the user explicitly renames this tab (double-click). Guards
   *  against a later auto-generated title (status SSE broadcast) silently
   *  overwriting the user's own choice. */
  titleManual?: boolean;
  /** SSH/WSL host this tab was opened against, when the opener knew it (the
   *  remote inventory, a jump from the Pulse dashboard). `undefined` means
   *  "infer from the project path" (legacy/restored tabs); `""` means
   *  explicitly local. Without this, a path saved on two hosts (duplicate as
   *  remote) made resolveSessionHost reject the path as ambiguous and silently
   *  fall back to the LOCAL server. */
  host?: string;
  /** Checkout root this tab's session is rooted at when it is a linked Git
   *  worktree rather than the owning project's main checkout. `undefined`
   *  resolves to `projectPath` (legacy/restored tabs). */
  worktreePath?: string;
  /** The named checkout no longer exists on disk. Render this tab disabled;
   *  `worktreePath` is deliberately kept so a reappearing checkout recovers and
   *  so the tab is never silently retargeted to `projectPath`. Not persisted. */
  worktreeMissing?: boolean;
  /** The session's preview tab is shown in the top tab strip beside its chat pill; in-memory only (a restored `sub_tab: "preview"` reopens it). */
  previewOpen?: boolean;
  /** Absolute folder a NOT-YET-STARTED chat (a `new-*` draft) will start in,
   *  inside its checkout (`tabRoot`). Sent as `active_cwd` on the request that
   *  creates the session, then dropped: a real session reports its own folder
   *  in the status snapshot. Never a checkout root (`worktreePath` and
   *  `projectPath` carry those), and never inherited from the tab a new one
   *  opens beside. Undefined means the checkout root itself. In-memory only. */
  chatFolder?: string;
}

/** One project's cached session list, plus when it landed. */
export interface ProjectSessionCache {
  sessions: SessionInfo[];
  fetchedAt: number;
}

/** One checkout's session list, with its own loading/error state and request
 *  generation so the Sessions dialog can request any checkout of the active
 *  project without one checkout's spinner or failure covering another's. */
export interface CheckoutSessionCache {
  sessions: SessionInfo[];
  fetchedAt: number;
  loading: boolean;
  error: string | null;
  /** Monotonic per-key request generation; a reply carrying an older one is
   *  dropped rather than painted over a newer request's result. */
  request: number;
}

/** Cache key for a project's session list. `host`-qualified so a remote
 *  `(host, path)` and a local `path` with the same string never collide. */
export function projectSessionKey(path: string, host?: string): string {
  return host ? `${host}::${path}` : path;
}

/** Spelling-tolerant key for matching a tab's checkout against a discovery
 *  listing: the server canonicalises both, but a trailing separator or a
 *  Windows backslash must not make one look absent. */
function checkoutPathKey(path: string): string {
  return path.replace(/\\/g, "/").replace(/\/+$/, "");
}

/** Turn a session-list failure into one readable line for the Sessions dialog.
 *  `ApiError` already carries the route, status and a content-type hint (see
 *  api/client.ts fetchJSON), so a message is preferred over a bare fallback; an
 *  empty or whitespace-only one is ignored so we never render a blank error. */
function sessionListErrorText(err: unknown): string {
  const raw = err instanceof Error ? err.message : String(err ?? "");
  const text = raw.trim();
  return text || "Could not reach the server.";
}

export interface ProjectState {
  projects: Project[];
  loading: boolean;
  /** The project list is trusted only after at least one request succeeds. */
  projectsStatus: ProjectMetadataStatus;
  offline: boolean;
  activeProject: Project | null;
  /** The active project's session list (derived from `sessionsByProject`). Kept
   *  as its own field so `SessionDialog` and friends read the current project's
   *  list without a lookup. */
  projectSessions: SessionInfo[];
  sessionsLoading: boolean;
  /** Why the active project's session list could not be loaded, or null. Set
   *  only by the caller that raised the spinner, so the Sessions dialog can say
   *  "couldn't load" instead of the indistinguishable "No sessions yet". */
  sessionsError: string | null;
  /** Per-project session-list cache keyed by `projectSessionKey(path, host)`.
   *  Lets a project switch paint from the last-known list immediately and
   *  revalidate in the background, instead of blocking on a round-trip. */
  sessionsByProject: Record<string, ProjectSessionCache>;
  /** Per-checkout session lists keyed by `projectSessionKey(checkoutPath, host)`.
   *  Separate from `sessionsByProject` (the active project's list) so the
   *  Sessions dialog can request a checkout without disturbing its consumers. */
  checkoutSessions: Record<string, CheckoutSessionCache>;
  /** Open tabs per project path (canonical). Never contains `new-*` temp tabs
   *  after persistence; those live in memory only. */
  tabsByProject: Record<string, Tab[]>;
  activeTabByProject: Record<string, string | null>;
  /** Project paths whose tabs this window deleted (closed the last tab, or
   *  rekeyed the project to a new path) but whose deletion has not yet been
   *  acknowledged by a successful server write. While a path is pending it is
   *  sent to the server as an explicit empty entry AND ignored by
   *  `mergeExternalTabs`, so a `tabs_changed` refetch that races the debounced
   *  write can't resurrect tabs the user just closed. Cleared on write success. */
  pendingTabDeletes: string[];
  sessionPickerOpen: boolean;
  /** Persisted-tab restore bookkeeping: set once restore ran so the deep-link
   *  opener doesn't race it. */
  tabsRestored: boolean;
  /** Project groups for sidebar organization. */
  groups: ProjectGroup[];
}

export type ProjectAction =
  | { type: "SET_PROJECTS"; projects: Project[] }
  /** Drops one project the server has just confirmed removed. Matches on path AND
   *  host, since a local and a remote project can share a path. */
  | { type: "REMOVE_PROJECT"; path: string; host?: string }
  | { type: "SET_CACHED_PROJECTS"; projects: Project[]; offline?: boolean }
  | { type: "HYDRATE_CACHED_PROJECTS"; projects: Project[] }
  | { type: "SET_PROJECTS_ERROR"; offline?: boolean }
  | { type: "SET_LOADING"; loading: boolean }
  | { type: "SET_ACTIVE_PROJECT"; project: Project | null }
  | { type: "SET_PROJECT_SESSIONS"; sessions: SessionInfo[] }
  | {
      type: "SET_PROJECT_SESSIONS_CACHE";
      key: string;
      sessions: SessionInfo[];
      fetchedAt: number;
    }
  | { type: "SET_SESSIONS_LOADING"; loading: boolean }
  | { type: "SET_SESSIONS_ERROR"; error: string | null }
  | { type: "START_CHECKOUT_SESSIONS"; key: string; request: number }
  | {
      type: "SET_CHECKOUT_SESSIONS";
      key: string;
      request: number;
      sessions: SessionInfo[];
      fetchedAt: number;
    }
  | {
      type: "SET_CHECKOUT_SESSIONS_ERROR";
      key: string;
      request: number;
      error: string;
    }
  | {
      type: "SET_WORKTREE_AVAILABILITY";
      projectPath: string;
      available: string[];
    }
  | { type: "ADD_TAB"; tab: Tab }
  | { type: "REMOVE_TAB"; id: string }
  | { type: "SET_ACTIVE_TAB"; id: string | null }
  | { type: "SET_TAB_SUB_TAB"; id: string; subTab: SessionSubTabId }
  | { type: "CLOSE_TAB_PREVIEW"; id: string }
  | { type: "UPDATE_TAB_TITLE"; id: string; title: string; manual?: boolean }
  | { type: "UPDATE_TAB_ID"; oldId: string; newId: string; newTitle?: string }
  /** Sets (or, with `chatFolder` undefined, clears) the folder a `new-*` draft
   *  tab will start its chat in. Ignored for a tab that already has a session. */
  | { type: "SET_TAB_CHAT_FOLDER"; id: string; chatFolder?: string }
  | {
      type: "RESTORE_TABS";
      tabsByProject: Record<string, Tab[]>;
      activeTabByProject: Record<string, string | null>;
    }
  | { type: "SET_SESSION_PICKER"; open: boolean }
  | { type: "SET_GROUPS"; groups: ProjectGroup[] }
  | { type: "REKEY_TABS"; oldPath: string; newPath: string }
  | { type: "FLUSH_TAB_DELETES"; paths: string[] };

/** How long a cached project session list is considered fresh. Within this
 *  window a switch reuses the cache without revalidating; past it the cached
 *  list is still painted immediately (no spinner) but revalidated in the
 *  background. Bounds staleness without putting a fetch on the click path. */
const SESSION_LIST_TTL_MS = 15_000;

const initialState: ProjectState = {
  projects: [],
  loading: false,
  projectsStatus: "loading",
  offline: false,
  activeProject: null,
  projectSessions: [],
  sessionsLoading: false,
  sessionsError: null,
  sessionsByProject: {},
  checkoutSessions: {},
  tabsByProject: {},
  activeTabByProject: {},
  pendingTabDeletes: [],
  sessionPickerOpen: false,
  tabsRestored: false,
  groups: [],
};

/** Shared empty tab list. Selectors must return a stable reference: a fresh
 *  `[]` per call would re-render every subscriber on every store change. */
const EMPTY_TABS: Tab[] = [];

/** Tabs of the active project (derived so consumers can keep reading `tabs`). */
function activeTabs(state: ProjectState): Tab[] {
  if (!state.activeProject) return EMPTY_TABS;
  return state.tabsByProject[state.activeProject.path] || EMPTY_TABS;
}

function activeTabId(state: ProjectState): string | null {
  if (!state.activeProject) return null;
  return state.activeTabByProject[state.activeProject.path] || null;
}

/** Selector: tabs of the active project (stable reference). */
export function selectActiveTabs(state: ProjectState): Tab[] {
  return activeTabs(state);
}

/** Selector: active tab id of the active project. */
export function selectActiveTabId(state: ProjectState): string | null {
  return activeTabId(state);
}

/** Finds which project's tab list contains this tab id, regardless of which
 *  project is currently active. Needed because tab rename/rekey can be
 *  triggered by a background session (SessionTabSync, ChatPanel) whose
 *  project isn't the one the user is currently looking at. */
export function findProjectPathForTab(
  state: ProjectState,
  tabId: string,
): string | null {
  for (const [path, list] of Object.entries(state.tabsByProject)) {
    if (list.some((t) => t.id === tabId)) return path;
  }
  return null;
}

/** One tab per session id across every project. The server file is merged by
 *  several processes and an older client could persist a session under two
 *  paths; the first path (iteration order) keeps it, later copies are dropped.
 *  Returns the same object when nothing had to change. */
export function dropCrossProjectDuplicateTabs(
  tabsByProject: Record<string, Tab[]>,
): Record<string, Tab[]> {
  const seen = new Set<string>();
  let changed = false;
  const out: Record<string, Tab[]> = {};
  for (const [path, list] of Object.entries(tabsByProject)) {
    const kept = list.filter((t) => {
      if (seen.has(t.id)) return false;
      seen.add(t.id);
      return true;
    });
    if (kept.length !== list.length) changed = true;
    if (kept.length > 0) out[path] = kept;
    else if (list.length > 0) changed = true;
  }
  return changed ? out : tabsByProject;
}

/** Reconciles active ids against a FINAL tab map: a project left with no tabs
 *  loses its entry, and an id naming a tab that is not in its list (dropped as a
 *  cross-project duplicate) moves to the last surviving tab.
 *
 *  Both tab-assembly paths MUST run this after `dropCrossProjectDuplicateTabs`,
 *  because every id they resolved earlier was resolved against the pre-dedupe
 *  lists. Without it the two paths disagree about which tab is active: the
 *  restore leaves a dangling id while the refetch re-points it. */
function reconcileActiveTabs(
  tabsByProject: Record<string, Tab[]>,
  activeTabByProject: Record<string, string | null>,
): Record<string, string | null> {
  const out = { ...activeTabByProject };
  for (const path of Object.keys(out)) {
    const list = tabsByProject[path];
    if (!list) delete out[path];
    else if (!list.some((t) => t.id === out[path]))
      out[path] = list[list.length - 1].id;
  }
  return out;
}

/** The Tab bound to a session id, across every project. Lets host resolution
 *  read the tab's own host instead of re-deriving it from the (possibly
 *  ambiguous) project path. */
export function findTabForSession(
  state: ProjectState,
  tabId: string,
): Tab | undefined {
  for (const list of Object.values(state.tabsByProject)) {
    const found = list.find((t) => t.id === tabId);
    if (found) return found;
  }
  return undefined;
}

function projectReducer(
  state: ProjectState,
  action: ProjectAction,
): ProjectState {
  const path = state.activeProject?.path || "";
  switch (action.type) {
    case "SET_PROJECTS":
      return {
        ...state,
        projects: Array.isArray(action.projects) ? action.projects : [],
        loading: false,
        projectsStatus: "ready",
        offline: false,
      };
    case "REMOVE_PROJECT":
      // Only the list changes, exactly as SET_PROJECTS leaves the active project
      // and tabs alone for a project that is no longer listed.
      return {
        ...state,
        projects: state.projects.filter(
          (p) =>
            !(p.path === action.path && (p.host || "") === (action.host || "")),
        ),
      };
    case "SET_CACHED_PROJECTS":
      return {
        ...state,
        projects: Array.isArray(action.projects)
          ? action.projects
          : state.projects,
        loading: false,
        // Keep the metadata status non-ready so terminals/agent runs stay
        // paused; the sidebar still renders the cached project list.
        projectsStatus: state.projectsStatus === "ready" ? "ready" : "error",
        offline: action.offline ?? true,
      };
    case "HYDRATE_CACHED_PROJECTS":
      // Paint the last-known list from the offline cache while the first
      // request is still in flight, so a cold start never blanks the sidebar.
      // Only before any list is on screen: a server answer (even an empty one)
      // always wins, so a late cache read cannot resurrect a deleted project or
      // roll back a fresher list. `loading`/`projectsStatus` stay untouched so
      // terminals and agent runs still wait for trusted metadata.
      if (!state.loading || state.projects.length > 0) return state;
      return { ...state, projects: action.projects };
    case "SET_PROJECTS_ERROR":
      return {
        ...state,
        loading: false,
        // A later refresh failure must not revoke the last trusted metadata
        // snapshot or make live remote terminals look local.
        projectsStatus: state.projectsStatus === "ready" ? "ready" : "error",
        // A non-offline failure means the server answered and refused the list
        // (e.g. 401 after the auth purge). While `offline` was set, the shown
        // projects came from the cache, so drop them rather than keep showing
        // them to a viewer the server no longer admits.
        projects:
          action.offline === false && state.offline ? [] : state.projects,
        offline: action.offline ?? true,
      };
    case "SET_LOADING":
      return { ...state, loading: action.loading };
    case "SET_ACTIVE_PROJECT": {
      // Hydrate the active project's session list from the cache so a switch
      // paints the last-known list immediately. A miss clears it; the caller
      // then shows the spinner while the fetch runs.
      const key = action.project
        ? projectSessionKey(action.project.path, action.project.host)
        : "";
      const cached = key ? state.sessionsByProject[key] : undefined;
      return {
        ...state,
        activeProject: action.project,
        projectSessions: cached?.sessions ?? [],
        // A new active project starts with no fetch of its own in flight, so
        // any pending spinner belongs to the project we just left. Carrying it
        // over stranded the "Sessions" dialog: selecting a project with a warm
        // cache returns early without raising a spinner, so nothing would ever
        // clear the previous project's flag. Its error is stale for the same
        // reason, and the dialog prefers the error over the list, so a failure
        // on a project the user has left must not cover the new one's sessions.
        sessionsLoading: false,
        sessionsError: null,
      };
    }
    case "SET_PROJECT_SESSIONS":
      return {
        ...state,
        projectSessions: action.sessions,
        sessionsLoading: false,
      };
    case "SET_PROJECT_SESSIONS_CACHE": {
      const sessionsByProject = {
        ...state.sessionsByProject,
        [action.key]: {
          sessions: action.sessions,
          fetchedAt: action.fetchedAt,
        },
      };
      const activeKey = state.activeProject
        ? projectSessionKey(state.activeProject.path, state.activeProject.host)
        : "";
      // Only the active project's entry drives the rendered list; a background
      // revalidation for another project must not clobber it.
      if (action.key === activeKey) {
        return {
          ...state,
          sessionsByProject,
          projectSessions: action.sessions,
          sessionsLoading: false,
          // The list is now real, so a recorded failure no longer describes it.
          // Without this a hover warm or the dialog's forced revalidation
          // recovered the list but left the error panel on top of it.
          sessionsError: null,
        };
      }
      return { ...state, sessionsByProject };
    }
    case "SET_SESSIONS_LOADING":
      return { ...state, sessionsLoading: action.loading };
    case "SET_SESSIONS_ERROR":
      return { ...state, sessionsError: action.error };
    case "START_CHECKOUT_SESSIONS": {
      const prev = state.checkoutSessions[action.key];
      return {
        ...state,
        checkoutSessions: {
          ...state.checkoutSessions,
          [action.key]: {
            // Keep the last-known list paintable while the new request runs.
            sessions: prev?.sessions ?? [],
            fetchedAt: prev?.fetchedAt ?? 0,
            loading: true,
            error: null,
            request: action.request,
          },
        },
      };
    }
    case "SET_CHECKOUT_SESSIONS": {
      const prev = state.checkoutSessions[action.key];
      // A newer request for this checkout superseded this reply: drop it.
      if (!prev || prev.request !== action.request) return state;
      return {
        ...state,
        checkoutSessions: {
          ...state.checkoutSessions,
          [action.key]: {
            sessions: action.sessions,
            fetchedAt: action.fetchedAt,
            loading: false,
            error: null,
            request: action.request,
          },
        },
      };
    }
    case "SET_CHECKOUT_SESSIONS_ERROR": {
      const prev = state.checkoutSessions[action.key];
      if (!prev || prev.request !== action.request) return state;
      return {
        ...state,
        checkoutSessions: {
          ...state.checkoutSessions,
          [action.key]: { ...prev, loading: false, error: action.error },
        },
      };
    }
    case "SET_WORKTREE_AVAILABILITY": {
      const list = state.tabsByProject[action.projectPath];
      // An empty list is a failed discovery, not "every linked checkout is
      // gone": keep the flags as they are rather than disabling every tab.
      if (!list || action.available.length === 0) return state;
      const available = new Set(action.available.map(checkoutPathKey));
      let changed = false;
      const next = list.map((tab) => {
        // This availability list is fed by local discovery only, so it can
        // speak for the local machine alone: a remote project sharing this
        // path keeps its own tabs untouched.
        if (tab.host) return tab;
        // A legacy or main-checkout tab resolves through `projectPath`, which is
        // the saved root; only a named linked checkout can be missing.
        if (!tab.worktreePath || tab.worktreePath === tab.projectPath)
          return tab;
        const missing = !available.has(checkoutPathKey(tab.worktreePath));
        if (!!tab.worktreeMissing === missing) return tab;
        changed = true;
        if (missing) return { ...tab, worktreeMissing: true };
        const recovered = { ...tab };
        delete recovered.worktreeMissing;
        return recovered;
      });
      return changed
        ? {
            ...state,
            tabsByProject: {
              ...state.tabsByProject,
              [action.projectPath]: next,
            },
          }
        : state;
    }
    case "ADD_TAB": {
      const key = action.tab.projectPath || path;
      // A session is open under at most ONE project. A second copy under
      // another project (deep link / picker while a different project is
      // active) gave App.tsx two panes with the same React key for one
      // session; React then re-created the pane on every render and the
      // transcript reloaded and re-pinned under the reader. Activate the copy
      // that already exists instead.
      const owner = findProjectPathForTab(state, action.tab.id);
      if (owner && owner !== key) {
        return {
          ...state,
          activeTabByProject: {
            ...state.activeTabByProject,
            [owner]: action.tab.id,
          },
        };
      }
      const list = state.tabsByProject[key] || [];
      if (list.find((t) => t.id === action.tab.id)) {
        return {
          ...state,
          activeTabByProject: {
            ...state.activeTabByProject,
            [key]: action.tab.id,
          },
        };
      }
      return {
        ...state,
        tabsByProject: { ...state.tabsByProject, [key]: [...list, action.tab] },
        activeTabByProject: {
          ...state.activeTabByProject,
          [key]: action.tab.id,
        },
      };
    }
    case "REMOVE_TAB": {
      if (!path) return state;
      const list = (state.tabsByProject[path] || []).filter(
        (t) => t.id !== action.id,
      );
      let newActive = state.activeTabByProject[path] || null;
      if (newActive === action.id) {
        newActive = list.length > 0 ? list[list.length - 1].id : null;
      }
      // Closing a project's last tab is a deletion that must be sent to the
      // server explicitly. Mark it pending so a `tabs_changed` refetch racing
      // the debounced write can't restore the tabs we just closed.
      const pending =
        list.length === 0 && !state.pendingTabDeletes.includes(path)
          ? [...state.pendingTabDeletes, path]
          : state.pendingTabDeletes;
      return {
        ...state,
        tabsByProject: { ...state.tabsByProject, [path]: list },
        activeTabByProject: { ...state.activeTabByProject, [path]: newActive },
        pendingTabDeletes: pending,
      };
    }
    case "SET_ACTIVE_TAB":
      return path
        ? {
            ...state,
            activeTabByProject: {
              ...state.activeTabByProject,
              [path]: action.id,
            },
          }
        : state;
    case "SET_TAB_SUB_TAB": {
      const ownerPath = findProjectPathForTab(state, action.id);
      if (!ownerPath) return state;
      const list = state.tabsByProject[ownerPath].map((t) =>
        t.id === action.id
          ? {
              ...t,
              activeSubTab: action.subTab,
              ...(action.subTab === "preview" ? { previewOpen: true } : {}),
            }
          : t,
      );
      return {
        ...state,
        tabsByProject: { ...state.tabsByProject, [ownerPath]: list },
      };
    }
    case "CLOSE_TAB_PREVIEW": {
      const ownerPath = findProjectPathForTab(state, action.id);
      if (!ownerPath) return state;
      const list = state.tabsByProject[ownerPath].map((t): Tab =>
        t.id === action.id
          ? {
              ...t,
              previewOpen: false,
              activeSubTab:
                t.activeSubTab === "preview" ? "chat" : t.activeSubTab,
            }
          : t,
      );
      return {
        ...state,
        tabsByProject: { ...state.tabsByProject, [ownerPath]: list },
      };
    }
    case "SET_SESSION_PICKER":
      return { ...state, sessionPickerOpen: action.open };
    case "SET_TAB_CHAT_FOLDER": {
      const ownerPath = findProjectPathForTab(state, action.id);
      if (!ownerPath || !action.id.startsWith("new-")) return state;
      const list = state.tabsByProject[ownerPath];
      const target = list.find((t) => t.id === action.id);
      if (!target) return state;
      const next: Tab = { ...target };
      if (action.chatFolder) next.chatFolder = action.chatFolder;
      else delete next.chatFolder;
      return {
        ...state,
        tabsByProject: {
          ...state.tabsByProject,
          [ownerPath]: list.map((t) => (t.id === action.id ? next : t)),
        },
      };
    }
    case "UPDATE_TAB_TITLE": {
      const ownerPath = findProjectPathForTab(state, action.id);
      if (!ownerPath) return state;
      const target = state.tabsByProject[ownerPath].find(
        (t) => t.id === action.id,
      );
      if (!target) return state;
      const manual = !!action.manual;
      // An auto title (e.g. the generated-title status broadcast) must not
      // clobber a title the user explicitly set — only an explicit rename
      // (action.manual) may overwrite another manual title.
      if (target.titleManual && !manual) return state;
      // No-op guard: background title application (reconcile / cross-process
      // revalidation) re-sends the same authoritative title on every pass. A
      // fresh tabsByProject object would re-render the tab bar and re-trigger
      // the debounced server persistence write for no change — return the same
      // state when the title and manual flag already match.
      if (target.title === action.title && !!target.titleManual === manual)
        return state;
      const list = state.tabsByProject[ownerPath].map((t) =>
        t.id === action.id
          ? { ...t, title: action.title, titleManual: manual }
          : t,
      );
      return {
        ...state,
        tabsByProject: { ...state.tabsByProject, [ownerPath]: list },
      };
    }
    case "UPDATE_TAB_ID": {
      const ownerPath = findProjectPathForTab(state, action.oldId);
      if (!ownerPath) return state;
      const list = state.tabsByProject[ownerPath];
      const tab = list.find((t) => t.id === action.oldId);
      if (!tab) return state;
      const newTab: Tab = {
        ...tab,
        id: action.newId,
        title: tab.titleManual ? tab.title : action.newTitle || tab.title,
      };
      // The folder only steered the chat that was not started yet; the real
      // session reports its own active_cwd from the server.
      delete newTab.chatFolder;
      return {
        ...state,
        tabsByProject: {
          ...state.tabsByProject,
          [ownerPath]: list.map((t) => (t.id === action.oldId ? newTab : t)),
        },
        activeTabByProject: {
          ...state.activeTabByProject,
          [ownerPath]:
            state.activeTabByProject[ownerPath] === action.oldId
              ? action.newId
              : state.activeTabByProject[ownerPath],
        },
      };
    }
    case "RESTORE_TABS": {
      // The restore is async (server fetch); a deep link or user action may
      // have already opened tabs. Restored tabs come first, locally-added
      // ones that the server doesn't know yet are kept after them.
      const tabsByProject: Record<string, Tab[]> = { ...action.tabsByProject };
      const activeTabByProject: Record<string, string | null> = {
        ...action.activeTabByProject,
      };
      for (const [path, local] of Object.entries(state.tabsByProject)) {
        const merged = carryPreviewOpen(tabsByProject[path] || [], local);
        for (const t of local)
          if (!merged.some((m) => m.id === t.id)) merged.push(t);
        if (merged.length === 0) continue;
        tabsByProject[path] = merged;
        const localActive = state.activeTabByProject[path];
        if (localActive && merged.some((m) => m.id === localActive))
          activeTabByProject[path] = localActive;
        else if (!activeTabByProject[path])
          activeTabByProject[path] = merged[merged.length - 1].id;
      }
      const deduped = dropCrossProjectDuplicateTabs(tabsByProject);
      return {
        ...state,
        tabsByProject: deduped,
        // Reconciled AFTER the dedupe: the ids above were resolved against the
        // pre-dedupe lists, so one can name a tab this pass just dropped.
        activeTabByProject: reconcileActiveTabs(deduped, activeTabByProject),
        tabsRestored: true,
      };
    }
    case "SET_GROUPS":
      return {
        ...state,
        groups: Array.isArray(action.groups) ? action.groups : [],
      };
    case "FLUSH_TAB_DELETES": {
      // A write carrying these deletions reached the server; they no longer
      // need to shadow incoming refetches.
      const flushed = new Set(action.paths);
      const pending = state.pendingTabDeletes.filter((p) => !flushed.has(p));
      return pending.length === state.pendingTabDeletes.length
        ? state
        : { ...state, pendingTabDeletes: pending };
    }
    case "REKEY_TABS": {
      // When a remote project's path changes, its tabs must move
      // to the new path key; otherwise they are orphaned under the
      // old path. Local + remote sharing one path still share one
      // tab list (the broader identity fix is tracked separately).
      const { oldPath, newPath } = action;
      if (!oldPath || !newPath || oldPath === newPath) return state;
      const tabs = state.tabsByProject[oldPath];
      if (!tabs || tabs.length === 0) return state;
      const nextTabs = { ...state.tabsByProject };
      // Drop the old path locally and mark it a pending delete: the persist
      // effect sends it as an explicit empty entry, and `mergeExternalTabs`
      // ignores it until the write is acknowledged, so a refetch can't
      // restore the orphaned old-path tabs before the delete lands.
      delete nextTabs[oldPath];
      const existing = nextTabs[newPath] || [];
      nextTabs[newPath] = [
        ...existing,
        ...tabs.filter((t) => !existing.some((e) => e.id === t.id)),
      ];
      const nextActive = { ...state.activeTabByProject };
      if (nextActive[oldPath] != null) {
        nextActive[newPath] = nextActive[oldPath];
        delete nextActive[oldPath];
      }
      const pending = state.pendingTabDeletes.includes(oldPath)
        ? state.pendingTabDeletes
        : [...state.pendingTabDeletes, oldPath];
      return {
        ...state,
        tabsByProject: nextTabs,
        activeTabByProject: nextActive,
        pendingTabDeletes: pending,
      };
    }
    default:
      return state;
  }
}

// ── Persistence ────────────────────────────────────────────────────────────
// Open tabs + active tab live server-side (GET/PUT /api/tabs → internal/tabs,
// tabs.json under the global data dir), not in localStorage: localStorage is
// per-origin, so a shared Tailscale URL, a second browser, or the desktop
// shell's per-launch random port each saw an empty tab bar. The server is
// the single source of truth; every window converges via the `tabs_changed`
// bus event. Writes are debounced; failures are logged (tabs are a
// convenience, not data).
//
// LEGACY_STORAGE_KEY is the pre-server localStorage key, read once when the
// server has no state yet so existing users keep their tabs, then removed.
const LEGACY_STORAGE_KEY = "ocode.ui.tabs.v1";

interface RestoredTabs {
  tabsByProject: Record<string, Tab[]>;
  activeTabByProject: Record<string, string | null>;
}

const EMPTY_RESTORE: RestoredTabs = {
  tabsByProject: {},
  activeTabByProject: {},
};

function toSubTab(v: unknown): SessionSubTabId {
  // A tab persisted while "db" was a session sub-tab falls back to chat; DB is
  // now a project-level tab.
  return (
    v === "agents" ||
    v === "changes" ||
    v === "logs" ||
    v === "status" ||
    v === "preview" ||
    v === "uml"
      ? v
      : "chat"
  ) as SessionSubTabId;
}

/** Converts the server's `{root: {tabs, active}}` map into store shape,
 *  dropping malformed entries and never-persisted `new-*` tabs. */
function fromServerTabs(
  projects: Record<string, ServerProjectTabs> | null | undefined,
): RestoredTabs {
  const tabsByProject: Record<string, Tab[]> = {};
  const activeTabByProject: Record<string, string | null> = {};
  if (!projects || typeof projects !== "object")
    return { tabsByProject, activeTabByProject };
  for (const [path, entry] of Object.entries(projects)) {
    if (!entry || !Array.isArray(entry.tabs)) continue;
    const tabs = entry.tabs
      .filter((t) => t && typeof t.id === "string" && !t.id.startsWith("new-"))
      .map((t) => ({
        id: t.id,
        projectPath: path,
        // A legacy tab carries no worktree_path and resolves to `path` at read
        // time (tabRoot); never invent a different checkout here.
        ...(typeof t.worktree_path === "string" && t.worktree_path
          ? { worktreePath: t.worktree_path }
          : {}),
        title:
          typeof t.title === "string"
            ? truncateTitle(t.title, MAX_TITLE_TOOLTIP_CHARS)
            : t.id,
        activeSubTab: toSubTab(t.sub_tab),
        ...(toSubTab(t.sub_tab) === "preview" ? { previewOpen: true } : {}),
      }));
    if (tabs.length === 0) continue;
    tabsByProject[path] = tabs;
    activeTabByProject[path] =
      entry.active && tabs.some((t) => t.id === entry.active)
        ? entry.active
        : tabs[tabs.length - 1].id;
  }
  return { tabsByProject, activeTabByProject };
}

function toServerTabs(state: ProjectState): Record<string, ServerProjectTabs> {
  const projects: Record<string, ServerProjectTabs> = {};
  for (const [path, tabs] of Object.entries(state.tabsByProject)) {
    const real = tabs.filter((t) => !t.id.startsWith("new-"));
    // Emit an explicit entry even when a known project has no real tabs left:
    // the server treats an empty tab list as a deletion. Omitting the project
    // instead would be read as "this window has never heard of it" and the
    // server would preserve the old entry (it merges), so closed tabs would
    // reappear on the next restore.
    projects[path] = {
      tabs: real.map((t) => ({
        id: t.id,
        title: t.title,
        sub_tab: t.activeSubTab,
        ...(t.worktreePath ? { worktree_path: t.worktreePath } : {}),
      })),
      active: real.length > 0 ? (state.activeTabByProject[path] ?? "") : "",
    };
  }
  // Pending deletions are sent even when the path is no longer a known
  // project (e.g. after REKEY_TABS removed the key).
  for (const path of state.pendingTabDeletes) {
    projects[path] = { tabs: [], active: "" };
  }
  return projects;
}

/** One-time read of the pre-server localStorage state (shape
 *  `{version:1, projects:{path:{tabs:[{id,title,subTab}], active}}}`). */
function loadLegacyLocalTabs(): RestoredTabs {
  try {
    const raw = window.localStorage.getItem(LEGACY_STORAGE_KEY);
    if (!raw) return EMPTY_RESTORE;
    const parsed = JSON.parse(raw) as {
      version: number;
      projects: Record<
        string,
        {
          tabs: { id: string; title: string; subTab?: string }[];
          active: string | null;
        }
      >;
    };
    if (!parsed || parsed.version !== 1 || typeof parsed.projects !== "object")
      return EMPTY_RESTORE;
    const projects: Record<string, ServerProjectTabs> = {};
    for (const [path, entry] of Object.entries(parsed.projects)) {
      if (!entry || !Array.isArray(entry.tabs)) continue;
      projects[path] = {
        tabs: entry.tabs.map((t) => ({
          id: t.id,
          title: t.title,
          sub_tab: t.subTab,
        })),
        active: entry.active ?? "",
      };
    }
    return fromServerTabs(projects);
  } catch (err) {
    console.error("Failed to load legacy persisted tabs:", err);
    return EMPTY_RESTORE;
  }
}

function clearLegacyLocalTabs() {
  try {
    window.localStorage.removeItem(LEGACY_STORAGE_KEY);
  } catch (err) {
    console.error("Failed to clear legacy persisted tabs:", err);
  }
}

/** Carries the in-memory `previewOpen` flag from local tabs onto server-derived
 *  tabs with the same id. A server literal has no such flag, so without this a
 *  refetch would make an open preview pill vanish. Always returns a new array. */
function carryPreviewOpen(next: Tab[], local: Tab[] | undefined): Tab[] {
  const openLocal = new Set(
    (local ?? []).filter((t) => t.previewOpen).map((t) => t.id),
  );
  return next.map((t) =>
    openLocal.has(t.id) && !t.previewOpen ? { ...t, previewOpen: true } : t,
  );
}

/** Merges tab state fetched from the server into the current state: real
 *  tabs come from the server, local `new-*` tabs stay. Returns null when the
 *  merge would not change anything. */
function mergeExternalTabs(
  prev: ProjectState,
  external: RestoredTabs,
): RestoredTabs | null {
  const mergedByProject: Record<string, Tab[]> = {};
  const mergedActive: Record<string, string | null> = {
    ...prev.activeTabByProject,
  };
  // A deletion this window made but hasn't persisted yet is authoritative:
  // the server may still hold the old tabs for a moment, and re-adding them
  // here would undo the close (and make the next PUT re-create them).
  const pendingDeletes = new Set(prev.pendingTabDeletes);
  const allProjects = new Set<string>([
    ...Object.keys(prev.tabsByProject),
    ...Object.keys(external.tabsByProject),
  ]);
  for (const path of allProjects) {
    if (pendingDeletes.has(path)) continue;
    const local = prev.tabsByProject[path] || [];
    const localNew = local.filter((t: Tab) => t.id.startsWith("new-"));
    const extReal = carryPreviewOpen(external.tabsByProject[path] || [], local);
    if (extReal.length === 0 && localNew.length === 0) continue;
    const merged = [...extReal];
    for (const nt of localNew) {
      if (!merged.some((t) => t.id === nt.id)) merged.push(nt);
    }
    if (merged.length > 0) mergedByProject[path] = merged;
    const extActive = external.activeTabByProject[path];
    const localActive = prev.activeTabByProject[path] || null;
    // Keep a local new-* active tab over the external active.
    if (
      localActive &&
      localActive.startsWith("new-") &&
      localNew.some((t: Tab) => t.id === localActive)
    ) {
      mergedActive[path] = localActive;
    } else if (extActive && merged.some((t) => t.id === extActive)) {
      mergedActive[path] = extActive;
    } else if (localActive && merged.some((t) => t.id === localActive)) {
      mergedActive[path] = localActive;
    } else {
      mergedActive[path] =
        merged.length > 0 ? merged[merged.length - 1].id : null;
      if (merged.length === 0) delete mergedActive[path];
    }
  }
  const dedupedByProject = dropCrossProjectDuplicateTabs(mergedByProject);
  // Remove projects that were deleted externally (no real nor new tabs), and
  // re-point an active id whose tab was dropped as a cross-project duplicate.
  const dedupedActive = reconcileActiveTabs(dedupedByProject, mergedActive);
  const prevStr = JSON.stringify({
    tbp: prev.tabsByProject,
    atb: prev.activeTabByProject,
  });
  const nextStr = JSON.stringify({ tbp: dedupedByProject, atb: dedupedActive });
  if (prevStr === nextStr) return null;
  return { tabsByProject: dedupedByProject, activeTabByProject: dedupedActive };
}

interface ProjectContextType {
  state: ProjectState;
  /** Derived: tabs of the active project (kept for existing consumers). */
  tabs: Tab[];
  /** Derived: active tab id of the active project. */
  activeTabId: string | null;
  dispatch: React.Dispatch<ProjectAction>;
  refreshProjects: () => Promise<void>;
  refreshGroups: () => Promise<void>;
  selectProject: (project: Project) => Promise<void>;
  /** Warm a project's cached session list (hover preload). `force` revalidates
   *  even when the entry is still fresh. */
  prefetchProjectSessions: (
    project: Project,
    opts?: { force?: boolean },
  ) => void;
  /** Load one checkout's session list into `checkoutSessions`. The checkout is
   *  rooted at `checkoutPath` (a worktree) and keyed with the project's host.
   *  A newer request for the same checkout supersedes an older in-flight one. */
  loadCheckoutSessions: (
    project: Project,
    checkoutPath: string,
    opts?: { force?: boolean },
  ) => Promise<void>;
  /** Mark tabs of `projectPath` whose named checkout is absent from `available`
   *  as disabled, and clear the flag once it reappears. `worktreePath` itself is
   *  never changed, so a missing checkout is never retargeted. The list comes
   *  from local discovery, so only local tabs are marked; a remote project
   *  sharing the path keeps its tabs untouched. */
  applyWorktreeAvailability: (projectPath: string, available: string[]) => void;
  /** Open (or focus) a session tab, bound to `projectPath` when given (for a
   *  session picked from a non-active project's list) or to the active project
   *  otherwise. `worktreePath` names the checkout the session is rooted at
   *  while `projectPath` stays the owning project. */
  openSessionTab: (
    sessionId: string,
    sessionTitle: string,
    projectPath?: string,
    host?: string,
    worktreePath?: string,
  ) => void;
  closeSessionTab: (sessionId: string) => void;
  addProject: (path: string) => Promise<void>;
  /** Register `path` as a project (on `host` with its SSH `port` when given,
   *  local otherwise; idempotent on the server) and make it the active one.
   *  Unlike addProject it rejects on failure, so the caller can show why the
   *  checkout did not open. */
  openProjectPath: (path: string, host?: string, port?: number) => Promise<void>;
  addRemoteProject: (
    host: string,
    path: string,
    port?: number,
  ) => Promise<void>;
  /** Create a NEW remote (SSH/WSL) project reusing an existing project's path,
   *  name and group. Rejects with an ApiError on a (host, path) conflict. */
  duplicateProjectAsRemote: (input: {
    host: string;
    path: string;
    port?: number;
    name?: string;
    group?: string;
  }) => Promise<void>;
  updateRemoteProject: (input: {
    old_host: string;
    old_path: string;
    path: string;
    kind: "ssh" | "wsl";
    user?: string;
    host?: string;
    port?: number;
    distro?: string;
  }) => Promise<void>;
  removeProject: (path: string, host?: string) => Promise<void>;
  renameProject: (path: string, name: string, host?: string) => Promise<void>;
  reorderProjects: (
    refs: Array<{ path: string; host?: string }>,
  ) => Promise<void>;
  setProjectGroup: (
    path: string,
    group: string,
    host?: string,
  ) => Promise<void>;
  setProjectProfile: (
    path: string,
    profile: string,
    host?: string,
  ) => Promise<void>;
  createGroup: (name: string) => Promise<void>;
  deleteGroup: (name: string) => Promise<void>;
  renameGroup: (oldName: string, newName: string) => Promise<void>;
  reorderGroups: (names: string[]) => Promise<void>;
  setGroupCollapsed: (name: string, collapsed: boolean) => Promise<void>;
  toggleSessionPicker: () => void;
  /** Opens the project's "New session" tab — always adds a fresh tab (keeping
   *  the current running one), unless `reuseIfEmpty` is set and the active tab
   *  is an empty `new-*` tab (no draft, no session) with the same `chatFolder`
   *  as requested, in which case it just activates it. A new tab inherits the
   *  checkout of the tab it opens beside unless `worktreePath` names one.
   *  `chatFolder` is never inherited: it is set only when passed, and an
   *  omitted one means the new chat starts at the checkout root. */
  openNewSessionTab: (
    reuseIfEmpty?: boolean,
    projectPath?: string,
    worktreePath?: string,
    chatFolder?: string,
  ) => string | null;
  /** Opens a session tab for the active project. If no project is active yet
   *  (boot race), remembers it and applies once a project is selected. */
  openDeepLinkSession: (sessionId: string, sessionTitle?: string) => void;
}

const ProjectContext = createContext<ProjectContextType | null>(null);

/** Dispatch-only sibling of `ProjectContext`. `dispatch` is a `useCallback`
 *  over the store and never changes identity, so a component that only
 *  dispatches project actions can subscribe here and stop re-rendering whenever
 *  project state changes. That is what makes the per-tab chat surfaces safely
 *  `memo`-able: they re-render for their own chat slice, not for every tab or
 *  project switch. */
export const ProjectDispatchContext =
  createContext<React.Dispatch<ProjectAction> | null>(null);

/** Every `ProjectContext` member except the state and the two derived values.
 *  Served through `ProjectActionsContext` as one memoised object. */
export type ProjectActions = Omit<
  ProjectContextType,
  "state" | "tabs" | "activeTabId"
>;

/** The store instance itself. Read by `useProjectSelector` / `useProjectStateRef`
 *  so a consumer can subscribe to one field instead of the whole state. */
const ProjectStoreContext = createContext<Store<ProjectState> | null>(null);

/** Callback-only sibling of `ProjectContext`. Its value is one object whose
 *  members never change identity while their own deps are stable, so a
 *  component that only fires actions subscribes here and does not re-render on
 *  project state changes. */
const ProjectActionsContext = createContext<ProjectActions | null>(null);

/** How often an offline project list is re-requested while `offline` is set. */
const OFFLINE_RETRY_MS = 10_000;
/** How long one offline retry may stay unsettled before the retry chain moves on. */
const OFFLINE_ATTEMPT_TIMEOUT_MS = 30_000;

function isOfflineFailure(err: unknown): boolean {
  // Network-level or server-unreachable failures. Auth/validation errors
  // (401/403/400/404) mean the server answered, so not "offline".
  if (!(err instanceof Error)) return true;
  const status = (err as { status?: number }).status;
  if (typeof status === "number") {
    if (status === 0) return true;
    if (
      status === 401 ||
      status === 403 ||
      status === 400 ||
      status === 404 ||
      status === 409
    )
      return false;
    return status >= 500;
  }
  // fetch throws TypeError on network failure; any other untyped error
  // (e.g. a rejected mock) is treated as unreachable.
  return true;
}
export function ProjectProvider({ children }: { children: ReactNode }) {
  // Backed by a @tanstack/store Store instance rather than useReducer — same
  // action-dispatch shape (projectReducer + ProjectAction) so the large body
  // of effects/callbacks below (which close over `state` and `dispatch`
  // exactly as useReducer produced them) needed no changes.
  const storeRef = useRef<Store<ProjectState> | null>(null);
  if (!storeRef.current) storeRef.current = new Store(initialState);
  const store = storeRef.current;
  const state = useSelector(store);
  const dispatch = useCallback(
    (action: ProjectAction) =>
      store.setState((prev) => projectReducer(prev, action)),
    [store],
  );
  const projectsRequestRef = useRef(0);
  /** In-flight session-list fetches, keyed by `projectSessionKey`. Dedupes a
   *  hover prefetch against the fetch `selectProject` would otherwise start for
   *  the same project. */
  const sessionsInflightRef = useRef<Map<string, Promise<void>>>(new Map());
  /** Per-checkout request generation, keyed like `checkoutSessions`. A reply
   *  whose generation is no longer current was superseded and is dropped. */
  const checkoutRequestRef = useRef<Map<string, number>>(new Map());

  // Server sync state shared by the persist, restore, and bus effects below.
  // `dirty` = a debounced write is scheduled, `writing` = a PUT is in flight,
  // `refetchQueued` = a tabs_changed event arrived mid-write; the refetch is
  // deferred until the write lands so the server reply can't clobber newer
  // local state with what it held a moment earlier.
  const syncRef = useRef({
    dirty: false,
    writing: false,
    refetchQueued: false,
  });

  const applyServerTabs = useCallback(
    (projects: Record<string, ServerProjectTabs>) => {
      const merged = mergeExternalTabs(store.state, fromServerTabs(projects));
      if (merged) store.setState((s) => ({ ...s, ...merged }));
    },
    [store],
  );

  const refetchTabs = useCallback(async () => {
    const sync = syncRef.current;
    if (sync.dirty || sync.writing) {
      sync.refetchQueued = true;
      return;
    }
    try {
      const res = await api.getTabs();
      // A write may have started while the GET was in flight; its completion
      // re-runs this via refetchQueued, so don't apply a now-stale snapshot.
      if (sync.dirty || sync.writing) {
        sync.refetchQueued = true;
        return;
      }
      applyServerTabs(res.projects);
    } catch (err) {
      console.error("Failed to refetch tabs from server:", err);
    }
  }, [applyServerTabs]);

  // Debounced persistence of tabs + active tab to the server. Runs on every
  // tabs change once the initial restore settled.
  useEffect(() => {
    if (!state.tabsRestored) return; // never write before a restore settled
    const sync = syncRef.current;
    sync.dirty = true;
    // Snapshot the deletions this write carries so we only clear the ones it
    // actually persisted (a new deletion added mid-debounce is flushed by the
    // next write).
    const deletes = [...store.state.pendingTabDeletes];
    const t = setTimeout(async () => {
      sync.dirty = false;
      sync.writing = true;
      try {
        await api.setTabs(toServerTabs(store.state));
        if (deletes.length > 0)
          dispatch({ type: "FLUSH_TAB_DELETES", paths: deletes });
      } catch (err) {
        console.error("Failed to persist tabs to server:", err);
      } finally {
        sync.writing = false;
        if (sync.refetchQueued && !sync.dirty) {
          sync.refetchQueued = false;
          void refetchTabs();
        }
      }
    }, 400);
    return () => clearTimeout(t);
  }, [
    state.tabsByProject,
    state.activeTabByProject,
    state.pendingTabDeletes,
    state.tabsRestored,
    store,
    refetchTabs,
    dispatch,
  ]);

  // Restore persisted tabs once on mount (before projects load; applied for
  // whatever projects the server reports). If the server holds nothing yet,
  // the pre-server localStorage state is migrated once; the persist effect
  // then writes it through. A failed fetch leaves tabsRestored false (so no
  // write can wipe the server copy) and retries on the next bus reconnect.
  const restoreTabs = useCallback(async () => {
    try {
      const res = await api.getTabs();
      let restored = fromServerTabs(res.projects);
      if (Object.keys(restored.tabsByProject).length === 0) {
        const legacy = loadLegacyLocalTabs();
        if (Object.keys(legacy.tabsByProject).length > 0) restored = legacy;
      }
      dispatch({ type: "RESTORE_TABS", ...restored });
      clearLegacyLocalTabs();
    } catch (err) {
      console.error(
        "Failed to restore tabs from server (will retry on reconnect):",
        err,
      );
    }
  }, [dispatch]);

  useEffect(() => {
    void restoreTabs();
  }, [restoreTabs]);

  // Keep tabs in sync across every window on this server — another browser,
  // a shared Tailscale URL, the desktop shell. The server publishes an
  // unscoped `tabs_changed` bus event after each PUT; on it (and on every bus
  // reconnect, which may have missed one) refetch and merge.
  useEffect(() => {
    const onChanged = () => {
      if (!store.state.tabsRestored) return; // initial restore still pending
      void refetchTabs();
    };
    const offEvent = eventBus.on("tabs_changed", onChanged);
    const offReconnect = eventBus.onReconnect(() => {
      if (!store.state.tabsRestored) void restoreTabs();
      else void refetchTabs();
    });
    return () => {
      offEvent();
      offReconnect();
    };
  }, [store, refetchTabs, restoreTabs]);

  // `signal` is only passed by the offline retry, to abort an attempt it has
  // given up on or that belongs to an unmounted/recovered chain.
  const refreshProjects = useCallback(
    async (signal?: AbortSignal) => {
      const requestId = ++projectsRequestRef.current;
      dispatch({ type: "SET_LOADING", loading: true });
      try {
        const projects = await api.listProjects(signal);
        if (requestId !== projectsRequestRef.current) return;
        dispatch({ type: "SET_PROJECTS", projects });
        // Only a successful answer may prune the offline cache: a failed request
        // says nothing about which projects still exist.
        if (Array.isArray(projects)) {
          void pruneProjectCache(projects.map((p) => projectCacheKey(p)));
        }
      } catch (err) {
        if (requestId !== projectsRequestRef.current) return;
        // The caller aborted this attempt, so its failure is not news: no error
        // state, no cache hydrate, no log line.
        if (signal?.aborted) return;
        console.error("Failed to load projects:", err);
        const offline = isOfflineFailure(err);
        // Only an unreachable server falls back to the cache. A 401/403 means the
        // server answered, so an unauthenticated viewer must not see cached projects.
        const canHydrate =
          offline &&
          (store.state.projects.length === 0 ||
            store.state.projectsStatus !== "ready");
        if (canHydrate) {
          try {
            const cached = await loadCachedProjects();
            if (requestId !== projectsRequestRef.current) return;
            if (cached.length > 0) {
              dispatch({
                type: "SET_CACHED_PROJECTS",
                projects: cached,
                offline,
              });
              return;
            }
          } catch {
            // ignore cache read failures
          }
        }
        if (requestId !== projectsRequestRef.current) return;
        dispatch({ type: "SET_PROJECTS_ERROR", offline });
      }
    },
    [dispatch, store],
  );

  // A project's bound profile is server state shared by every window, so a
  // binding changed elsewhere must refresh this client's project list (the
  // sidebar tag and picker read `project.profile`).
  useEffect(() => {
    return eventBus.on("profile.changed", (env) => {
      const data = env.data as { action?: string } | undefined;
      if (data?.action !== "project_bound") return;
      void refreshProjects();
    });
  }, [refreshProjects]);

  const refreshGroups = useCallback(async () => {
    try {
      const groups = await api.listGroups();
      dispatch({ type: "SET_GROUPS", groups });
    } catch (err) {
      console.error("Failed to load groups:", err);
    }
  }, []);

  // Load the saved project list once on mount so the sidebar is populated on
  // startup (previously only add/remove re-fetched, leaving the list empty).
  // The offline cache is painted as soon as it is read, so a cold start shows
  // the last-known list instead of a spinner while the request is in flight.
  useEffect(() => {
    void loadCachedProjects().then((cached) => {
      if (cached.length > 0) {
        dispatch({ type: "HYDRATE_CACHED_PROJECTS", projects: cached });
      }
    });
    refreshProjects();
    refreshGroups();
  }, [refreshProjects, refreshGroups, dispatch]);

  // Retry project loading when connectivity returns, so the offline banner
  // clears after the server comes back.
  useEffect(() => {
    const handler = () => {
      void refreshProjects();
    };
    window.addEventListener("online", handler);
    const onFocus = () => {
      if (store.state.offline) void refreshProjects();
    };
    window.addEventListener("focus", onFocus);
    return () => {
      window.removeEventListener("online", handler);
      window.removeEventListener("focus", onFocus);
    };
  }, [refreshProjects, store]);

  // A local server that restarts while this tab stays focused and online fires
  // neither `online` nor `focus`. The event bus reconnects when the server is
  // back, so refetch then.
  useEffect(() => {
    return eventBus.onReconnect(() => {
      void refreshProjects();
    });
  }, [refreshProjects]);

  // While offline, retry on a timer. Each attempt is awaited before the next is
  // scheduled, so retries never overlap. An attempt that has not settled within
  // OFFLINE_ATTEMPT_TIMEOUT_MS is abandoned: its request is aborted, so a server
  // that hangs cannot leave one open request per cycle, and the chain moves on.
  // An aborted attempt records nothing (refreshProjects returns early on abort).
  // The timers stop as soon as `offline` clears, and on unmount, and the in-flight
  // request is aborted with them.
  useEffect(() => {
    if (!state.offline) return;
    let cancelled = false;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    let boundTimer: ReturnType<typeof setTimeout> | undefined;
    let inflight: AbortController | undefined;
    const schedule = () => {
      if (!cancelled) retryTimer = setTimeout(attempt, OFFLINE_RETRY_MS);
    };
    const attempt = async () => {
      const controller = new AbortController();
      inflight = controller;
      const bound = new Promise<void>((resolve) => {
        boundTimer = setTimeout(() => {
          controller.abort();
          resolve();
        }, OFFLINE_ATTEMPT_TIMEOUT_MS);
      });
      try {
        await Promise.race([refreshProjects(controller.signal), bound]);
      } catch (err) {
        console.error("Offline project retry failed:", err);
      } finally {
        clearTimeout(boundTimer);
        if (inflight === controller) inflight = undefined;
        schedule();
      }
    };
    retryTimer = setTimeout(attempt, OFFLINE_RETRY_MS);
    return () => {
      cancelled = true;
      clearTimeout(retryTimer);
      clearTimeout(boundTimer);
      inflight?.abort();
      inflight = undefined;
    };
  }, [state.offline, refreshProjects]);

  /** Fetch a project's session list into the cache. Deduped per project, so a
   *  hover prefetch already in flight is joined rather than duplicated.
   *
   *  This deliberately never touches `sessionsLoading`. The spinner is owned by
   *  the caller that RAISED it (selectProject), which is the only place that
   *  knows whether a failure is user-visible. Clearing it here instead — keyed
   *  on the initiating caller's own "background" flag — strands the spinner
   *  whenever a foreground caller JOINS a run a background caller started,
   *  because the joined run keeps the background caller's flag and so stays
   *  silent on error. A failed remote listing then spun forever. */
  const refreshProjectSessions = useCallback(
    async (project: Project): Promise<void> => {
      const key = projectSessionKey(project.path, project.host);
      const inflight = sessionsInflightRef.current.get(key);
      if (inflight) return inflight;
      const run = (async () => {
        try {
          const sessions = await api.listProjectSessions(
            project.path,
            project.host,
          );
          dispatch({
            type: "SET_PROJECT_SESSIONS_CACHE",
            key,
            sessions,
            fetchedAt: Date.now(),
          });
        } catch (err) {
          // Logged here so every caller gets the reason even when it only
          // swallows the rejection, then rethrown so the caller that owns the
          // spinner can decide whether the failure is user-visible. Swallowing
          // it here is what made a failed listing indistinguishable from an
          // empty one.
          console.error("Failed to load project sessions:", err);
          throw err;
        } finally {
          sessionsInflightRef.current.delete(key);
        }
      })();
      sessionsInflightRef.current.set(key, run);
      return run;
    },
    [dispatch],
  );

  /** Hover-warm a project's session list so the click finds it already cached.
   *  No-op while the entry is still fresh (bounds hover traffic); `force` is
   *  for callers that know the list may have changed (e.g. the picker opening). */
  const prefetchProjectSessions = useCallback(
    (project: Project, opts?: { force?: boolean }) => {
      const key = projectSessionKey(project.path, project.host);
      if (!opts?.force) {
        const cached = store.state.sessionsByProject[key];
        if (cached && Date.now() - cached.fetchedAt < SESSION_LIST_TTL_MS)
          return;
      }
      // Intentionally not rethrown: a hover warm has no UI to fail. The reason is
      // already logged inside refreshProjectSessions, and selectProject runs its
      // own reporting when it is the one that raised the spinner.
      void refreshProjectSessions(project).catch(() => {});
    },
    [refreshProjectSessions, store],
  );

  /** Fetch one checkout's session list into `checkoutSessions`. Bare `await` is
   *  deliberate: the entry carries its own loading/error state, so a failure is
   *  recorded for that checkout instead of rejecting an unawaited caller. */
  const loadCheckoutSessions = useCallback(
    async (
      project: Project,
      checkoutPath: string,
      opts?: { force?: boolean },
    ): Promise<void> => {
      const key = projectSessionKey(checkoutPath, project.host);
      if (!opts?.force) {
        const cached = store.state.checkoutSessions[key];
        if (
          cached &&
          !cached.error &&
          Date.now() - cached.fetchedAt < SESSION_LIST_TTL_MS
        )
          return;
      }
      const request = (checkoutRequestRef.current.get(key) ?? 0) + 1;
      checkoutRequestRef.current.set(key, request);
      dispatch({ type: "START_CHECKOUT_SESSIONS", key, request });
      try {
        const sessions = await api.listProjectSessions(
          checkoutPath,
          project.host,
        );
        // A newer request for this checkout superseded this reply.
        if (checkoutRequestRef.current.get(key) !== request) return;
        dispatch({
          type: "SET_CHECKOUT_SESSIONS",
          key,
          request,
          sessions,
          fetchedAt: Date.now(),
        });
      } catch (err) {
        if (checkoutRequestRef.current.get(key) !== request) return;
        console.error("Failed to load checkout sessions:", err);
        dispatch({
          type: "SET_CHECKOUT_SESSIONS_ERROR",
          key,
          request,
          error: sessionListErrorText(err),
        });
      }
    },
    [dispatch, store],
  );

  const applyWorktreeAvailability = useCallback(
    (projectPath: string, available: string[]) => {
      dispatch({ type: "SET_WORKTREE_AVAILABILITY", projectPath, available });
    },
    [dispatch],
  );

  const selectProject = useCallback(
    async (project: Project) => {
      dispatch({ type: "SET_ACTIVE_PROJECT", project });
      // A cache hit (warm or stale) paints the last-known list immediately and
      // revalidates silently, so the switch never blocks on a round-trip. Only a
      // true miss shows the loading state.
      const key = projectSessionKey(project.path, project.host);
      if (store.state.sessionsByProject[key]) {
        // Intentionally not rethrown, same as the hover warm: a silent
        // revalidation of an already-painted list has no spinner to clear and no
        // empty state to explain. The reason is logged in refreshProjectSessions,
        // and a failed cold fetch below does report it.
        void refreshProjectSessions(project).catch(() => {});
        return;
      }
      // This is the only place the spinner is raised, so this is the only place
      // that clears it — on success, on failure, and when the fetch was deduped
      // into a run someone else started. `refreshProjectSessions` deliberately
      // stays out of it: a run's error path cannot know whether the spinner on
      // screen was raised by its initiator or by a later joiner, so clearing
      // there stranded the "Sessions" dialog spinning forever on a failed remote
      // listing.
      dispatch({ type: "SET_SESSIONS_LOADING", loading: true });
      // Only the project still on screen may report a result. A superseded
      // selection must not stamp its failure — or its recovery — onto whatever the
      // user switched to while the round-trip was in the air, and clearing the
      // spinner here would cut short the successor's own.
      const stillActive = () => {
        const active = store.state.activeProject;
        return !!active && projectSessionKey(active.path, active.host) === key;
      };
      try {
        await refreshProjectSessions(project);
        if (stillActive())
          dispatch({ type: "SET_SESSIONS_ERROR", error: null });
      } catch (err) {
        // Fail loudly: the dialog shows this instead of a misleading
        // "No sessions yet" for a project that was never actually listed.
        if (stillActive()) {
          dispatch({
            type: "SET_SESSIONS_ERROR",
            error: sessionListErrorText(err),
          });
        }
      } finally {
        if (stillActive())
          dispatch({ type: "SET_SESSIONS_LOADING", loading: false });
      }
      // No auto-ensured "New session" tab: the frontend must not force a tab
      // into existence. A New tab is created only on explicit user action
      // ("+" button, Cmd/Ctrl+N, /new) via openNewSessionTab.
    },
    [dispatch, refreshProjectSessions, store],
  );

  /** Open (or focus) a session tab. The tab is bound to `projectPath` when
   *  given, else to the current active project. That binding is what
   *  `resolveSessionHost` later reads to route every session-scoped call, so a
   *  caller resuming a session from a non-active project's list must thread
   *  that project through — a tab bound to the local active project silently
   *  routes the resumed remote session locally. The owning project must
   *  separately be made active for the tab to be visible.
   *
   *  `worktreePath` names the checkout the session is rooted at; `projectPath`
   *  stays the owning project, so a worktree session is filed under (and keeps
   *  active) the saved project rather than the checkout path. */
  const { tabsByProject, projects, activeProject } = state;
  const openSessionTab = useCallback(
    (
      sessionId: string,
      sessionTitle: string,
      projectPath?: string,
      host?: string,
      worktreePath?: string,
    ) => {
      const path = projectPath || activeProject?.path || "";
      // The session is already open under another project: show THAT tab (the
      // reducer refuses a second copy) and bring its project forward, so a deep
      // link for another project's session does not land on an empty bar.
      const owner =
        Object.entries(tabsByProject).find(([, list]) =>
          list.some((t) => t.id === sessionId),
        )?.[0] ?? null;
      if (owner && owner !== path) {
        const ownerProject = projects.find((p) => p.path === owner);
        if (ownerProject && activeProject?.path !== owner)
          void selectProject(ownerProject);
        dispatch({
          type: "ADD_TAB",
          tab: {
            id: sessionId,
            projectPath: owner,
            title: sessionTitle || sessionId,
            activeSubTab: "chat",
          },
        });
        return;
      }
      // Only stamp host when the caller supplied one. `undefined` keeps the
      // legacy path-inference behaviour; passing "" records an explicit local
      // binding (which survives a same-path remote duplicate ambiguity).
      const tab: Tab = {
        id: sessionId,
        projectPath: path,
        title: sessionTitle || sessionId,
        activeSubTab: "chat",
        ...(host !== undefined ? { host } : {}),
        // Only a linked checkout is carried; the owner path stays `projectPath`.
        ...(worktreePath && worktreePath !== path ? { worktreePath } : {}),
      };
      dispatch({ type: "ADD_TAB", tab });
    },
    [tabsByProject, projects, activeProject, selectProject],
  );

  // Deep-link sessions (desktop -session, /session/:id) may arrive before the
  // active project is resolved. Defer via a pending marker applied when a
  // project becomes active.
  const pendingDeepLink = useCallback(
    (sessionId: string, sessionTitle?: string) => {
      if (state.activeProject) {
        openSessionTab(sessionId, sessionTitle || sessionId);
        return;
      }
      // No active project yet — stash and let selectProject apply it.
      (
        window as unknown as { __ocodePendingSession?: string }
      ).__ocodePendingSession = sessionTitle || sessionId;
    },
    [state.activeProject, openSessionTab],
  );

  const openDeepLinkSession = useCallback(
    (sessionId: string, sessionTitle?: string) => {
      pendingDeepLink(sessionId, sessionTitle);
    },
    [pendingDeepLink],
  );

  const closeSessionTab = useCallback((sessionId: string) => {
    dispatch({ type: "REMOVE_TAB", id: sessionId });
    // Terminals are now project-scoped (survive session close) so closing a
    // chat session no longer drops its terminal tabs. Project-scoped
    // terminals are GC'd only when their buffers become orphaned across all
    // projects.
  }, []);

  const addProject = useCallback(
    async (path: string) => {
      try {
        await api.addProject(path);
        await refreshProjects();
      } catch (err) {
        console.error("Failed to add project:", err);
      }
    },
    [refreshProjects],
  );

  const openProjectPath = useCallback(
    async (path: string, host?: string, port?: number) => {
      // The server stores the cleaned path; compare with separators and
      // trailing slashes normalised so git's spelling still matches.
      const norm = (v: string) => v.replace(/\\/g, "/").replace(/\/+$/, "");
      if (host) {
        // The port is part of the saved identity: the server rebuilds the
        // canonical host from it, so it must travel with the path.
        await api.addRemoteProject(host, path, port);
        const fresh = await api.listProjects();
        const match = fresh.find((p) => p.host === host && norm(p.path) === norm(path));
        if (!match) {
          throw new Error(`project not found after registering ${path} on ${host}`);
        }
        dispatch({ type: "SET_PROJECTS", projects: fresh });
        await selectProject(match);
        return;
      }
      await api.addProject(path);
      const fresh = await api.listProjects();
      const match = fresh.find((p) => norm(p.path) === norm(path) && !p.host);
      if (!match) {
        throw new Error(`project not found after registering ${path}`);
      }
      dispatch({ type: "SET_PROJECTS", projects: fresh });
      await selectProject(match);
    },
    [dispatch, selectProject],
  );

  const addRemoteProject = useCallback(
    async (host: string, path: string, port?: number) => {
      try {
        await api.addRemoteProject(host, path, port);
        await refreshProjects();
      } catch (err) {
        console.error("Failed to add remote project:", err);
        throw err;
      }
    },
    [refreshProjects],
  );

  const duplicateProjectAsRemote = useCallback(
    async (input: {
      host: string;
      path: string;
      port?: number;
      name?: string;
      group?: string;
    }) => {
      try {
        await api.duplicateProjectAsRemote(input);
        await refreshProjects();
      } catch (err) {
        // Re-thrown so the duplicate dialog can stay open and show the reason
        // (a 409 "already in the list", invalid host, …). Same contract as
        // removeProject/renameProject.
        console.error("Failed to duplicate project as remote:", err);
        throw err;
      }
    },
    [refreshProjects],
  );

  const updateRemoteProject = useCallback(
    async (
      input: Parameters<NonNullable<typeof api.updateRemoteProject>>[0],
    ) => {
      const updated = await api.updateRemoteProject(input);
      dispatch({
        type: "SET_PROJECTS",
        projects: state.projects.map((project) =>
          project.host === input.old_host && project.path === input.old_path
            ? updated
            : project,
        ),
      });
      const active = state.activeProject;
      if (active?.host === input.old_host && active.path === input.old_path) {
        dispatch({ type: "SET_ACTIVE_PROJECT", project: updated });
      }
      // Rekey tabs when a remote project's path changes so they
      // are not orphaned under the old path.
      if (input.old_host && input.old_path !== updated.path) {
        dispatch({
          type: "REKEY_TABS",
          oldPath: input.old_path,
          newPath: updated.path,
        });
      }
      // The server now lists the project under its new host and path, so the record
      // cached under the old key is stale. Drop it now, not on the next list load.
      const oldKey = projectCacheKey({
        path: input.old_path,
        host: input.old_host,
      });
      if (oldKey !== projectCacheKey(updated)) {
        await removeProjectFromCache({
          path: input.old_path,
          host: input.old_host,
        });
      }
      await refreshProjects();
    },
    [dispatch, refreshProjects, state.activeProject, state.projects],
  );

  const removeProject = useCallback(
    async (path: string, host?: string) => {
      try {
        if (host) {
          await api.removeRemoteProject(path, host);
        } else {
          await api.removeProject(path);
        }
        // The server confirmed the removal, so drop the project from memory now. The
        // follow-up list may fail while the store is ready, and a failed list keeps
        // the old list, so without this the project would stay on screen.
        dispatch({ type: "REMOVE_PROJECT", path, host });
        // The server confirmed the removal, so drop the cache record now. Left for
        // the next list load, it would come back from the cache if that load fails.
        await removeProjectFromCache({ path, host });
        await refreshProjects();
      } catch (err) {
        // Re-thrown so the sidebar's removal confirm can keep the dialog open
        // with the reason attached; a swallowed failure closes the dialog as if
        // the project were gone. Same contract as renameProject below.
        console.error("Failed to remove project:", err);
        throw err;
      }
    },
    [dispatch, refreshProjects],
  );

  const renameProject = useCallback(
    async (path: string, name: string, host?: string) => {
      try {
        await api.renameProject(path, name, host);
        await refreshProjects();
      } catch (err) {
        console.error("Failed to rename project:", err);
        throw err;
      }
    },
    [refreshProjects],
  );

  const reorderProjects = useCallback(
    async (refs: Array<{ path: string; host?: string }>) => {
      try {
        await api.reorderProjects(refs);
        await refreshProjects();
      } catch (err) {
        console.error("Failed to reorder projects:", err);
      }
    },
    [refreshProjects],
  );

  const setProjectGroup = useCallback(
    async (path: string, group: string, host?: string) => {
      try {
        await api.setProjectGroup(path, group, host);
        await refreshProjects();
      } catch (err) {
        console.error("Failed to set project group:", err);
      }
    },
    [refreshProjects],
  );

  const setProjectProfile = useCallback(
    async (path: string, profile: string, host?: string) => {
      try {
        await api.setProjectProfile(path, profile, host);
        await refreshProjects();
      } catch (err) {
        console.error("Failed to set project profile:", err);
        // Re-thrown for the same reason as renameProject: the menu must be able
        // to report a rejected binding (unknown profile, remote failure) instead
        // of closing as if it succeeded.
        throw err;
      }
    },
    [refreshProjects],
  );

  const createGroup = useCallback(
    async (name: string) => {
      try {
        await api.createGroup(name);
        await refreshGroups();
      } catch (err) {
        console.error("Failed to create group:", err);
      }
    },
    [refreshGroups],
  );

  const deleteGroup = useCallback(
    async (name: string) => {
      try {
        await api.deleteGroup(name);
        await refreshGroups();
        await refreshProjects();
      } catch (err) {
        // Re-thrown for the same reason as removeProject: the group-delete
        // confirm must survive a failure instead of closing as if it worked.
        console.error("Failed to delete group:", err);
        throw err;
      }
    },
    [refreshGroups, refreshProjects],
  );

  const renameGroup = useCallback(
    async (oldName: string, newName: string) => {
      try {
        await api.renameGroup(oldName, newName);
        await refreshGroups();
        await refreshProjects();
      } catch (err) {
        console.error("Failed to rename group:", err);
      }
    },
    [refreshGroups, refreshProjects],
  );

  const reorderGroups = useCallback(
    async (names: string[]) => {
      try {
        await api.reorderGroups(names);
        await refreshGroups();
      } catch (err) {
        console.error("Failed to reorder groups:", err);
      }
    },
    [refreshGroups],
  );

  const setGroupCollapsed = useCallback(
    async (name: string, collapsed: boolean) => {
      try {
        await api.setGroupCollapsed(name, collapsed);
        await refreshGroups();
      } catch (err) {
        console.error("Failed to set group collapsed:", err);
      }
    },
    [refreshGroups],
  );

  const toggleSessionPicker = useCallback(() => {
    dispatch({ type: "SET_SESSION_PICKER", open: !state.sessionPickerOpen });
  }, [state.sessionPickerOpen]);

  const openNewSessionTab = useCallback(
    (
      reuseIfEmpty = false,
      projectPath?: string,
      worktreePath?: string,
      chatFolder?: string,
    ): string | null => {
      const path = projectPath ?? state.activeProject?.path ?? "";
      const activeId = state.activeTabByProject[path] || null;
      const activeTab = activeId
        ? state.tabsByProject[path]?.find((t) => t.id === activeId)
        : undefined;
      // A new tab inherits the checkout of the tab it opens beside unless the
      // caller names one; a legacy/owner tab contributes no checkout.
      const checkout = worktreePath ?? activeTab?.worktreePath;
      const activeCheckout = activeTab?.worktreePath || path;
      // Reuse the active tab when it is a completely empty new-session tab for the
      // SAME checkout and the SAME chat folder (both undefined counts as equal).
      // A tab bound to another checkout must not be retargeted, and a folder
      // draft must not be reused for a project-root chat or the reverse.
      if (
        reuseIfEmpty &&
        activeId &&
        activeId.startsWith("new-") &&
        (worktreePath === undefined || activeCheckout === worktreePath) &&
        (activeTab?.chatFolder || undefined) === (chatFolder || undefined)
      ) {
        dispatch({ type: "SET_ACTIVE_TAB", id: activeId });
        return activeId;
      }
      // A per-millisecond suffix keeps two new tabs opened in the same tick from
      // sharing an id; ADD_TAB would otherwise treat the second as a duplicate.
      const tempId = `new-${Date.now()}-${crypto.randomUUID()}`;
      const activeHost =
        state.activeProject && state.activeProject.path === path
          ? state.activeProject.host
          : undefined;
      dispatch({
        type: "ADD_TAB",
        tab: {
          id: tempId,
          projectPath: path,
          title: "New session",
          activeSubTab: "chat",
          ...(activeHost !== undefined ? { host: activeHost } : {}),
          ...(checkout && checkout !== path ? { worktreePath: checkout } : {}),
          ...(chatFolder ? { chatFolder } : {}),
        },
      });
      return tempId;
    },
    [state.activeProject, state.activeTabByProject, state.tabsByProject],
  );

  // Apply a stashed deep-link session once the first project is selected.
  const appliedPending = useRef(false);
  useEffect(() => {
    if (appliedPending.current || !state.activeProject) return;
    const stashed = (window as unknown as { __ocodePendingSession?: string })
      .__ocodePendingSession;
    if (stashed) {
      appliedPending.current = true;
      openSessionTab(stashed, stashed);
    }
  }, [state.activeProject, openSessionTab]);

  // ── Boot: auto-select the server's working-directory project ─────────────
  // On open the desktop/web UI should land on the current project: the server
  // reports which saved project root matches its cwd (auto-adding it to the
  // sidebar when the cwd is a real project root). We select it once the saved
  // project list has loaded, unless the user (or a deep-link flow) already
  // picked a project.
  const bootAutoSelect = useRef<{ ran: boolean }>({ ran: false });
  const sawLoading = useRef(false);
  const activeProjectRef = useRef<Project | null>(null);
  activeProjectRef.current = state.activeProject;
  useEffect(() => {
    if (state.loading) {
      sawLoading.current = true;
      return;
    }
    if (!sawLoading.current || bootAutoSelect.current.ran) return;
    bootAutoSelect.current.ran = true;
    if (state.activeProject) return; // user already picked one — don't override
    const persistedPaths = Object.keys(store.state.tabsByProject);
    const hasPersistedTabs = persistedPaths.length > 0;
    (async () => {
      try {
        // If the user already has persisted session tabs, restore the project
        // that owns them instead of auto-switching to the server's cwd project.
        // Auto-switching to cwd steals focus to a different project's New tab
        // and is perceived as a random popup on boot. Only the cwd fallback
        // runs on a fresh install (no persisted tabs).
        if (hasPersistedTabs) {
          if (activeProjectRef.current) return;
          await refreshProjects();
          if (activeProjectRef.current) return;
          const fresh = await api.listProjects();
          // Prefer the project that owns the most-recent active tab, else the
          // first persisted path that still exists in the project list.
          const persistedActive = store.state.activeTabByProject;
          let targetPath: string | null = null;
          for (const [path, tabId] of Object.entries(persistedActive)) {
            if (
              tabId &&
              persistedPaths.includes(path) &&
              fresh.some((p) => p.path === path)
            ) {
              targetPath = path;
              break;
            }
          }
          if (!targetPath) {
            targetPath =
              persistedPaths.find((p) => fresh.some((fp) => fp.path === p)) ??
              null;
          }
          if (targetPath) {
            const match = fresh.find((p) => p.path === targetPath);
            if (match) {
              if (activeProjectRef.current) return;
              selectProject(match);
              return;
            }
          }
          // Persisted project no longer exists (deleted) — fall through to cwd.
        }
        const res = await api.getCurrentProject();
        const proj = res?.project;
        if (!proj) return;
        // The user may have clicked a project while the fetch was in flight.
        if (activeProjectRef.current) return;
        // Refresh so the sidebar shows the project (the server may have just
        // auto-added it), then select the freshest copy.
        if (!hasPersistedTabs) await refreshProjects();
        if (activeProjectRef.current) return;
        const fresh = await api.listProjects();
        const match = fresh.find((p) => p.path === proj.path);
        if (match) selectProject(match);
      } catch (err) {
        console.error("Failed to auto-select current project:", err);
      }
    })();
  }, [state.loading, state.activeProject, refreshProjects, selectProject]);

  const actions = useMemo<ProjectActions>(
    () => ({
      dispatch,
      refreshProjects,
      refreshGroups,
      selectProject,
      prefetchProjectSessions,
      loadCheckoutSessions,
      applyWorktreeAvailability,
      openSessionTab,
      closeSessionTab,
      addProject,
      openProjectPath,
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
      toggleSessionPicker,
      openNewSessionTab,
      openDeepLinkSession,
    }),
    [
      dispatch,
      refreshProjects,
      refreshGroups,
      selectProject,
      prefetchProjectSessions,
      loadCheckoutSessions,
      applyWorktreeAvailability,
      openSessionTab,
      closeSessionTab,
      addProject,
      openProjectPath,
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
      toggleSessionPicker,
      openNewSessionTab,
      openDeepLinkSession,
    ],
  );

  return (
    <ProjectStoreContext.Provider value={store}>
      <ProjectDispatchContext.Provider value={dispatch}>
        <ProjectActionsContext.Provider value={actions}>
          <ProjectContext.Provider
            value={{
              state,
              tabs: activeTabs(state),
              activeTabId: activeTabId(state),
              ...actions,
            }}
          >
            {children}
          </ProjectContext.Provider>
        </ProjectActionsContext.Provider>
      </ProjectDispatchContext.Provider>
    </ProjectStoreContext.Provider>
  );
}

export function useProjectState() {
  const ctx = useContext(ProjectContext);
  if (!ctx)
    throw new Error("useProjectState must be used within ProjectProvider");
  return ctx;
}

/** For surfaces that may render without a ProjectProvider (e.g. Settings in tests). */
export function useOptionalProjectState() {
  return useContext(ProjectContext);
}

/** Subscribe to the stable project dispatch only. Prefer this over
 *  `useProjectState()` in components that just fire project actions — it never
 *  re-renders the caller when project state changes. */
export function useProjectDispatch(): React.Dispatch<ProjectAction> {
  const dispatch = useContext(ProjectDispatchContext);
  if (!dispatch)
    throw new Error("useProjectDispatch must be used within ProjectProvider");
  return dispatch;
}

function useProjectStore(hookName: string): Store<ProjectState> {
  const store = useContext(ProjectStoreContext);
  if (!store)
    throw new Error(`${hookName} must be used within ProjectProvider`);
  return store;
}

/** Subscribes only to the projection `selector` returns, re-rendering when that
 *  value changes (default Object.is compare). The selector must return a stored
 *  field, a primitive, or a stable reference (see `selectActiveTabs`); never a
 *  new object, array, or `.filter()`/`.map()` result. */
export function useProjectSelector<T>(
  selector: (state: ProjectState) => T,
  isEqual?: (a: T, b: T) => boolean,
): T {
  return useSelector(
    useProjectStore("useProjectSelector"),
    selector,
    isEqual ? { compare: isEqual } : undefined,
  );
}

/** Every project action (dispatch, selectProject, openSessionTab, ...) as one
 *  memoised object. Never re-renders the caller on project state changes, only
 *  when an action's own dependencies change. */
export function useProjectActions(): ProjectActions {
  const actions = useContext(ProjectActionsContext);
  if (!actions)
    throw new Error("useProjectActions must be used within ProjectProvider");
  return actions;
}

/** For consumers that read the latest project state only imperatively (inside a
 *  callback, effect, or event handler) and never use it to drive JSX or hook
 *  dependencies. Subscribes without re-rendering the caller. */
export function useProjectStateRef(): { readonly current: ProjectState } {
  const store = useProjectStore("useProjectStateRef");
  const ref = useRef(store.state);
  ref.current = store.state;
  useEffect(() => {
    const sub = store.subscribe(() => {
      ref.current = store.state;
    });
    return () => sub.unsubscribe();
  }, [store]);
  return ref;
}
