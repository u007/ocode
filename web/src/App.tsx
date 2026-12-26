import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import pkg from "../package.json";
import { Routes, Route } from "react-router-dom";
import { Maximize2, PanelLeft, PanelLeftClose, PanelRight, PanelRightClose, Plus, Smartphone, X } from "lucide-react";
import { useIsMobile } from "./hooks/useIsMobile";
import { useEditorTabsSync } from "./hooks/useEditorTabsSync";
import { useOfflineStatus } from "./hooks/useOfflineStatus";
import { OfflineBanner } from "./components/OfflineBanner";
import { ChatProvider, useChatDispatch, useChatStateRef, getSessionSlice } from "./stores/chatStore";
import { ProjectProvider, findProjectPathForTab, findTabForSession, selectActiveTabId, selectActiveTabs, useProjectSelector, useProjectState } from "./stores/projectStore";
import { PulseProvider } from "./stores/pulseStore";
import { TerminalProvider, useTerminalState } from "./stores/terminalStore";
import { BrowserTabsProvider, useAllBrowserTabs, useBrowserTabs, useBrowserTabsDispatch } from "./stores/browserTabsStore";
import { BrowserPanel } from "./components/Browser/BrowserPanel";
import { BROWSER_ANNOTATION_EVENT, resolveAnnotationTarget, type BrowserAnnotationDetail } from "./components/Browser/annotation";
import PreviewHost from "./components/Preview/PreviewHost";
import PreviewTabPage from "./components/Preview/PreviewTabPage";
import { usePreviewActivation } from "./components/Preview/usePreviewActivation";
import { useViewerControl } from "./lib/viewerControl";
import { rekeyViewerState } from "./lib/viewerContext";
import { dispatchOpenPreview, PREVIEW_CONTEXT_EVENT, type PreviewSelection } from "./lib/previewKind";
import { useBrowserStore, browserActions, hostForProject, projectBrowseHost, type StateKey } from "./lib/browserStore";
import { loadViewStateForProject, consumePendingJumpView, resolveViewOnProjectSwitch, saveViewStateForProject, type FocusedKind } from "./lib/viewPersistence";
import { usePulseViewState } from "./lib/pulseViewState";
import { sessionAskSurfaceVisible } from "./lib/dialogScope";
import { api, isRemoteSession, authToken, setAuthFailureHandler } from "./api/client";
import ErrorBoundary from "./components/common/ErrorBoundary";
import ActionErrorToast from "./components/common/ActionErrorToast";
import { reportActionErrorMessage } from "./lib/actionErrors";
import { looksLikeAbsolutePath } from "./lib/outOfProjectFiles";
import OpenPathDialog from "./components/Files/OpenPathDialog";
import { reportActionError } from "./lib/actionErrors";
import { installQuitBlockedListener, reportDraftGuardState } from "./lib/editorDraftGuard";
import AttentionSoundBridge from "./components/common/AttentionSoundBridge";
import RemoteReconnect from "./components/RemoteReconnect";
import OwnerChatPanel from "./components/Chat/OwnerChatPanel";
import RemoteVersionBanner from "./components/Chat/RemoteVersionBanner";
import AgentPreview from "./components/Chat/AgentPreview";
import PlanPanel from "./components/Chat/PlanPanel";
import { BtwPanel } from "./components/Chat/BtwPanel";
import DBPanel from "./components/Layout/DBPanel";
import AgentsPanel from "./components/Agents/AgentsPanel";
import ChatInput, { type SlashCommandResult } from "./components/Chat/ChatInput";
import StatusBar from "./components/common/StatusBar";
import StatusPanel from "./components/Status/StatusPanel";
import CommandPalette from "./components/common/CommandPalette";
import GitPanel from "./components/Git/GitPanel";
import ChangesPanel from "./components/Changes/ChangesPanel";
import FileTree from "./components/Files/FileTree";
import CloudFileTree from "./components/Files/CloudFileTree";
import FileTabContent from "./components/Files/FileTabContent";
import VeloHistoryTab from "./components/Files/VeloHistoryTab";
import type { TreeRevealRequest } from "./components/Files/FileTree";
import LogPanel from "./components/Logs/LogPanel";
const UmlPanel = lazy(() => import("./components/UML/UmlPanel"));
import TerminalTabs, { type TerminalTabsHandle } from "./components/Terminal/TerminalTabs";
import AssetsPanel from "./components/Assets/AssetsPanel";
import CronPanel from "./components/Cron/CronPanel";
import { Tabs, TabsContent } from "@/components/ui/tabs";
import TopTabs from "./components/Layout/TopTabs";
import { ProfileSwitcher } from "./components/ProfileSwitcher";
import SettingsPanel from "./components/Settings/SettingsPanel";
import MobilePanel from "./components/Mobile/MobilePanel";
import MobileSidePane from "./components/Mobile/MobileSidePane";
import { OPEN_PULSE_ASSISTANT_SETTINGS_EVENT } from "./lib/pulseAssistant";
import EditorTabBar from "./components/Layout/EditorTabBar";
import ProjectSidebar from "./components/Layout/ProjectSidebar";
import SessionDialog from "./components/Layout/SessionDialog";
import UnifiedTabBar from "./components/Layout/UnifiedTabBar";
import SessionSubTabs from "./components/Layout/SessionSubTabs";
import AppBridge from "./components/Layout/AppBridge";
import CoworkSidebar from "./components/Layout/CoworkSidebar";
import { shouldRenderCoworkSidebar } from "./components/Layout/coworkSidebarVisibility";
import { isSimpleShown, useSimpleMode } from "./lib/simpleMode";
import { shouldRenderSidePane } from "./lib/sidePaneVisibility";
import { shouldRenderReaderPreview } from "./lib/readerMode";
import { ReaderChatHeader } from "./components/Layout/ReaderChatHeader";
import { shouldLeaveTerminalView } from "./lib/terminalFocusExit";
import { basename, cn } from "./lib/utils";
import { ModelDialogHost, type ModelDialogHostHandle } from "./components/Layout/ModelDialogHost";
import IntentSkillsDialog from "./components/Layout/IntentSkillsDialog";
import ShareDialog from "./components/Layout/ShareDialog";
import ArtifactPublishDialog from "./components/Artifacts/ArtifactPublishDialog";
import ArtifactList from "./components/Artifacts/ArtifactList";
import { ensureArtifact, publishArtifact, unpublishArtifact, deleteArtifact } from "./api/artifacts";
import ConfirmDialog from "./components/common/ConfirmDialog";
import PermissionDialog from "./components/Chat/PermissionDialog";
import QuestionDialog from "./components/Chat/QuestionDialog";
import GenUIAskDialog from "./components/Chat/genui/GenUIAskDialog";
import { useKeyboard } from "./hooks/useKeyboard";
import { useTheme } from "./hooks/useTheme";
import { useResizableSidebar } from "./hooks/useResizableSidebar";
import { useEditorTabs } from "./hooks/useEditorTabs";
import {
  bucketContextPaths,
  contextToggleHidden,
  isVeloHistoryTab,
  resolveVisibleEditorTabId,
  tabIncludedInContext,
  visibleEditorTabsWithGrants,
} from "./components/Files/editorTabsPersistence";
import { useChat } from "./hooks/useChat";
import { dispatchCommand } from "./components/Chat/commands";
import SessionPage from "./pages/SessionPage";
import FilePicker from "./components/Files/FilePicker";
import RemoteFileLoads from "./components/Files/RemoteFileLoads";
import { isAbortError } from "./lib/remoteFileLoad";
import ConfirmCloseDialog from "./components/Files/ConfirmCloseDialog";
import { isNewSessionTabEmpty, rekeyDraft } from "./lib/tabDrafts";
import { chatFolderFor, isPathWithin } from "./lib/chatFolder";
import { tabRoot } from "./lib/tabRoot";
import { rekeyPendingRewind } from "./lib/pendingRewindStore";
import { rekeyQueue, clearQueue } from "./lib/tabQueue";
import { rekeyInputHistory, clearInputHistory } from "./lib/tabInputHistory";
import { rekeySidePaneState, sideChatKey, sideTermKey } from "./lib/sidePaneState";
import { cancelLiveDeltas, closeSessionBackend } from "./lib/sessionEvents";
import {
  clearCommandActivity,
  rekeySessionActivity,
  setCommandActivity,
} from "./lib/commandActivity";
import { rekeyBtw, startBtw } from "./lib/btwStore";
import { notifyWailsRuntimeReady } from "./lib/wails";
import { setPendingHighlight, peekPendingHighlight } from "./lib/fileSearchHighlight";
import { eventBus } from "./lib/eventBus";
import { OPEN_FILE_EVENT } from "./lib/fileLinks";
import { tabFocusActions, useTabFocusRequest } from "./lib/tabFocus";
import { useSessionStatus } from "./hooks/useSessionStatus";
import { useTurnWatchdogAll } from "./hooks/useTurnWatchdog";
import { useSessionRevisionSync } from "./hooks/useSessionRevisionSync";
import FrontendMemoryReporter from "./lib/debug/frontendMemoryReporter";
import FrontendStallReporter from "./lib/debug/frontendStallReporter";
import { __setRevoker } from "./lib/browserStore";
import { revokeBrowseSession } from "./api/client";
import { getTrustedTerminalProject } from "./lib/trustedProject";
import { resolveSessionHost, useSessionHost } from "./hooks/useSessionHost";
import { SpeechProvider } from "./components/Speech/SpeechProvider";
import { PulseView } from "./components/Pulse/PulseView";
import { PulseAssistantWindow } from "./components/Pulse/PulseAssistantWindow";
import { toggleAssistantWindow } from "./components/Pulse/pulseAssistantPrefs";
import { PulseBadge } from "./components/Pulse/PulseBadge";
import { PulseShellSignal } from "./components/Pulse/PulseShellSignal";
import { ModelsView } from "./components/Models/ModelsView";
import { ModelsButton } from "./components/Models/ModelsButton";
import { focusDesktopWindow } from "./lib/wails";
import { PulseJumpProvider } from "./lib/jumpToSession";
import SpeechToolbar from "./components/Speech/SpeechToolbar";
import { TabLoadingOverlay } from "./components/common/TabLoadingOverlay";
import {
  clearTabLoadingForProject,
  emitTabLoadEvent,
  tabLoadKey,
  useTabLoadingStore,
  type LoadRequestEvent,
} from "./hooks/useKeyedLoad";

/** Shared frozen empty array. Used as the default for props that would
 *  otherwise be a fresh `[]` on every render, which would defeat `memo` on the
 *  component receiving it. */
const EMPTY_STRING_ARRAY: string[] = [];

// Browse panel close → revoke the server-side browse session. Wired here
// (module scope, once) rather than inside browserStore.ts to avoid a
// client→store→client import cycle.
__setRevoker(revokeBrowseSession);

// Canonical union lives on ModelDialog (PURPOSE_TITLES keys) — re-aliased here
// so App and ModelDialog can never drift apart when a new purpose is added.
type ModelDialogTab = import("./components/Layout/ModelDialog").ModelDialogTab;

/**
 * Resolve terminal routing only from the latest successful project snapshot.
 * An absent path is deliberately not treated as local: persisted tabs can
 * outlive a project, and connecting them without trusted metadata could turn
 * a previously remote shell into a local one.
 *
 * Kept re-exported here for existing importers (App.browser.test.tsx); the
 * implementation lives in lib/trustedProject so the Port forwards panel can use
 * the same rule without an App ↔ Layout import cycle.
 */
export { getTrustedTerminalProject };

function StatusMetricsHydrator() {
  const dispatch = useChatDispatch();

  // Spending is server-pushed on the unified bus (`spending` envelopes) — the
  // 60s client poll is gone. Seed with one fetch so the value renders before
  // the first event (the emitter only publishes on change).
  useEffect(() => {
    let cancelled = false;
    api
      .getSpending()
      .then((res) => {
        if (!cancelled) dispatch({ type: "SET_SPENDING", spendingUSD: res.spending_usd });
      })
      .catch(console.error);
    const off = eventBus.on("spending", (env) => {
      const data = env.data as { spending_usd?: number };
      if (typeof data.spending_usd === "number") {
        dispatch({ type: "SET_SPENDING", spendingUSD: data.spending_usd });
      }
    });
    return () => {
      cancelled = true;
      off();
    };
  }, [dispatch]);

  return null;
}

/** Trigger a browser file download from an in-memory string. */
function triggerDownload(filename: string, content: string, mimeType: string) {
  const blob = new Blob([content], { type: mimeType });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

function HomeApp() {
  const dispatch = useChatDispatch();
  // Imperative-only: getMessages() below reads this at call time, not during
  // render, so HomeApp must not re-render on every dispatch (every streamed
  // token) just to keep this reference "fresh" — see useChatStateRef's docs.
  const chatStateRef = useChatStateRef();
  const { state: projectState, tabs, activeTabId, dispatch: projectDispatch, openSessionTab, openNewSessionTab, closeSessionTab, openProjectPath } = useProjectState();
  useEffect(() => {
    const activeTab = activeTabId ? tabs.find((t) => t.id === activeTabId) || Object.values(projectState.tabsByProject).flat().find((t) => t.id === activeTabId) : null;
    const sessionTitle = activeTab?.title?.trim() || projectState.activeProject?.path?.split("/").pop() || "";
    document.title = sessionTitle ? "ocode - " + sessionTitle : ("ocode - " + (pkg.version || ""));
  }, [activeTabId, projectState.activeProject, tabs, projectState.tabsByProject]);
  const {
    resolvePermission,
    pendingPermission,
    pendingQuestion,
    hiddenQuestionRequestId,
    hiddenPermissionRequestId,
    askContext,
    submitQuestionAnswers,
    cancelQuestion,
    hideQuestion,
    hidePermission,
  } = useChat(activeTabId);
  // Host of the active session's project. The model dialog and the command
  // context route their session-scoped calls there so a remote session's model
  // list and context come from that host's server, never the local one.
  const activeSessionHost = useSessionHost(activeTabId ?? undefined);
  // Start collapsed on phones: the sidebar is an off-canvas drawer there, and
  // an inline open drawer would cover the whole viewport on first paint (the
  // media-query listener below only reacts to a breakpoint *change*, so a
  // direct load at ≤767px never fires it). Desktop keeps the previous default.
  const [sidebarOpen, setSidebarOpen] = useState(() =>
    typeof window === "undefined" ? true : window.innerWidth >= 768,
  );
  // Same phone default for the right rail: on mobile it is a fixed overlay
  // with a scrim, so opening by default would cover the workspace on load.
  const [coworkOpen, setCoworkOpen] = useState(() =>
    typeof window === "undefined" ? true : window.innerWidth >= 768,
  );
  // Desktop phone preview docked beside the chat (MobileSidePane). Off by default.
  const [mobilePaneOpen, setMobilePaneOpen] = useState(false);
  // The model dialog owns its open state (ModelDialogHost): keeping it here
  // re-rendered the whole app on every open and close.
  const modelDialogRef = useRef<ModelDialogHostHandle>(null);
  const [publishTarget, setPublishTarget] = useState<{
    artifactId: string;
    projectPath: string;
    host?: string;
  } | null>(null);
  // Unpublish/delete confirm target; the list reloads after either succeeds.
  const [artifactAction, setArtifactAction] = useState<{
    kind: "unpublish" | "delete";
    artifact: any;
  } | null>(null);
  const [artifactRefreshKey, setArtifactRefreshKey] = useState(0);
  const [intentSkillsOpen, setIntentSkillsOpen] = useState(false);
  const sidebar = useResizableSidebar();
  const fileTreePane = useResizableSidebar({
    storageKey: "ocode.ui.filetree_width",
    defaultWidth: 260,
    minWidth: 160,
    maxWidth: 500,
    collapsible: true,
  });

  // Part 05: per-session status on tab activation + streaming watchdog.
  useSessionStatus(activeTabId, activeSessionHost);
  // Watches every open tab (any project), not just the active one, so a
  // turn stalling in a backgrounded tab still gets detected and reconciled.
  const openSessionIds = useMemo(
    () => new Set(Object.values(projectState.tabsByProject).flat().map((t) => t.id)),
    [projectState.tabsByProject],
  );
  // Per-session SSH/WSL host for the watchdog's reconcile fetch. A remote
  // session's /state + transcript live on its host's server; without the host
  // the reconcile 404s and a stalled remote turn is never recovered.
  const sessionHosts = useMemo(() => {
    const map = new Map<string, string | undefined>();
    for (const tab of Object.values(projectState.tabsByProject).flat()) {
      map.set(tab.id, resolveSessionHost(projectState, tab.id));
    }
    return map;
  }, [projectState, projectState.tabsByProject]);
  useTurnWatchdogAll(openSessionIds, sessionHosts);
  // Cross-process sync: an ocode server sharing this project (desktop + dev
  // server, TUI) writes the same session files, but its live events never
  // reach our bus. Revalidate every open tab's stored revision so its writes
  // — e.g. a /compact in the other UI — converge here too.
  useSessionRevisionSync(openSessionIds, sessionHosts);

  // Declare the viewed projects on the shared bus (drives the server's
  // subscriber-aware git/spending emitters). All open tabs' projects count,
  // so background tabs in other projects keep receiving their events.
  useEffect(() => {
    const paths = [...new Set(Object.values(projectState.tabsByProject).flat().map((t) => t.projectPath))];
    eventBus.setProjects(paths);
  }, [projectState.tabsByProject]);

  const [cmdOpen, setCmdOpen] = useState(false);
  const [selectedAgentRunId, setSelectedAgentRunId] = useState<string | null>(null);
  // "pulse" is the cross-project live-sessions dashboard. This app has no
  // client router, so a "view" is a value in this union — there is no /pulse
  // URL. It is deliberately NOT persisted per project (see the saveViewState
  // effect below): it is global, so switching projects must not strand the
  // user in it, and leaving it must restore whatever that project was showing.
  // Which half of the merged Sessions tab (chat vs terminal) is currently
  // shown. Restored from per-project persistence on project switch.
  const [focusedKind, setFocusedKind] = useState<FocusedKind>("chat");
  // Pulse transitions, including the Cmd+J toggle and the card-jump arm the
  // project-switch effect below consumes. See lib/pulseViewState.
  const {
    activeView,
    setActiveView,
    openPulse,
    togglePulse,
    leavePulseFor,
    pendingJumpRef: pendingJumpViewRef,
  } = usePulseViewState();
  // The DB panel issues a connection-list request on mount. Mount it on first
  // visit PER PROJECT (its surface is project-scoped), so switching to a
  // project whose DB tab was never opened does not fetch for it. The panel is
  // keyed by the same pair in the render below: switching remounts it and drops
  // the previous project's grant.
  const dbProjectKey = `${projectState.activeProject?.host ?? ""}:${projectState.activeProject?.path ?? ""}`;
  const [dbVisitedProjects, setDbVisitedProjects] = useState<Record<string, boolean>>({});
  // Recorded ONLY where the DB tab actually becomes visible for a project: an
  // explicit view selection, and the per-project view restore. A passive effect
  // keyed on (activeView, dbProjectKey) used to do it, and it raced the restore:
  // on a project switch the first render still carries the OLD view with the NEW
  // key, so the effect marked the new project as visited even when its restored
  // view was not DB — mounting (and fetching for) a project whose DB tab had
  // never been opened.
  const markDBVisited = useCallback((key: string) => {
    setDbVisitedProjects((prev) => (prev[key] ? prev : { ...prev, [key]: true }));
  }, []);
  const selectView = useCallback(
    (v: string) => {
      setActiveView(v as typeof activeView);
      if (v === "db") markDBVisited(dbProjectKey);
    },
    [dbProjectKey, markDBVisited, setActiveView],
  );
  // Models is global like Pulse, but a plain switch: it has no Cmd+J-style
  // return point, so it does not touch the Pulse toggle's previous-view ref.
  const openModels = useCallback(() => setActiveView("models"), [setActiveView]);
  // "Show in file tree" from an editor/preview tab's context menu, and folder
  // picks from the ctrl/cmd+p picker: switch to the Files view, un-collapse the
  // tree pane (a reveal into a collapsed tree would be invisible), and hand the
  // tree a request carrying the path and root. The nonce makes revealing the
  // SAME path twice a distinct request — the tree treats an already-seen nonce
  // as done. `setCollapsed` (a state setter) is the dependency rather than
  // `fileTreePane`, which is a fresh object per render.
  const [treeRevealRequest, setTreeRevealRequest] = useState<TreeRevealRequest | null>(null);
  // Below the mobile breakpoint the Files tab has no room for a side-by-side
  // tree+editor split, so the file tree is an overlay drawer over the editor.
  // It starts closed (an opened file gets the full width) and is deliberately
  // NOT the persisted desktop `fileTreePane.collapsed` — a desktop layout
  // preference must not decide the phone's initial state.
  const isMobile = useIsMobile();
  const simpleMode = useSimpleMode();
  // Phones keep the sidebar: it is a drawer and the only route to the project list.
  const showSidebar = isMobile || isSimpleShown(simpleMode, "sidebar");
  const showCowork = isSimpleShown(simpleMode, "coworkPanel");
  const showSessionTabs = isSimpleShown(simpleMode, "sessionTabs");
  const showSubTabs = isSimpleShown(simpleMode, "subTabs");
  const showStatusBar = isSimpleShown(simpleMode, "statusBar");
  const showHeaderButtons = isSimpleShown(simpleMode, "headerButtons");
  const centerChat = simpleMode.enabled && simpleMode.centerChat;
  const offlineStatus = useOfflineStatus();
  const [mobileTreeOpen, setMobileTreeOpen] = useState(false);
  // Tab contents stay mounted, so leaving the Files view would otherwise keep
  // the drawer open for the rest of the session. Coming back should show the
  // editor, not a tree the user never re-opened.
  useEffect(() => {
    if (activeView !== "files") setMobileTreeOpen(false);
  }, [activeView]);
  // Esc dismisses the drawer, matching the backdrop tap and every other
  // dismissable surface (the desktop split has no such notion).
  useEffect(() => {
    if (!mobileTreeOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMobileTreeOpen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [mobileTreeOpen]);
  const treeRevealSeqRef = useRef(0);
  const revealPathInTree = useCallback(
    (target: { path: string; projectRoot?: string; isDir?: boolean }) => {
      setActiveView("files");
      fileTreePane.setCollapsed(false);
      // A reveal into a closed mobile drawer would be invisible, so "Show in
      // file tree" must actually show the tree on a phone as well.
      setMobileTreeOpen(isMobile);
      setTreeRevealRequest({
        path: target.path,
        root: target.projectRoot,
        nonce: ++treeRevealSeqRef.current,
        isDir: target.isDir,
      });
    },
    [fileTreePane.setCollapsed, isMobile],
  );

  const activeProjectPath = projectState.activeProject?.path ?? "";
  const activeProjectHost = projectState.activeProject?.host;
  const activeProjectPort = projectState.activeProject?.remote_port;
  const loadingStates = useTabLoadingStore();
  const handleTabLoadingEvent = useCallback((event: LoadRequestEvent, owner?: symbol) => {
    emitTabLoadEvent(event, owner);
  }, []);
  const previousLoadingProject = useRef<{ host?: string; path: string } | null>(null);
  useEffect(() => {
    const previous = previousLoadingProject.current;
    if (previous && (previous.host !== activeProjectHost || previous.path !== activeProjectPath)) {
      // Clear only the previous project's scope. Child effects have already
      // claimed the new project's keys by the time this parent effect runs;
      // clearing the whole map here would cancel those fresh requests.
      clearTabLoadingForProject(previous.host, previous.path);
    }
    previousLoadingProject.current = { host: activeProjectHost, path: activeProjectPath };
  }, [activeProjectHost, activeProjectPath]);
  const filesLoadingKey = tabLoadKey(activeProjectHost, activeProjectPath, "files");
  const gitLoadingKey = tabLoadKey(activeProjectHost, activeProjectPath, "git");
  const cronLoadingKey = tabLoadKey(activeProjectHost, activeProjectPath, "cron");
  const assetsLoadingKey = tabLoadKey(activeProjectHost, activeProjectPath, "assets");
  const filesLoading = loadingStates.get(filesLoadingKey);
  const gitLoading = loadingStates.get(gitLoadingKey);
  const cronLoading = loadingStates.get(cronLoadingKey);
  const assetsLoading = loadingStates.get(assetsLoadingKey);
  const filesBusy = filesLoading?.phase === "initial" || filesLoading?.phase === "refresh";
  const gitBusy = gitLoading?.phase === "initial" || gitLoading?.phase === "refresh";
  const cronBusy = cronLoading?.phase === "initial" || cronLoading?.phase === "refresh";
  const assetsBusy = assetsLoading?.phase === "initial" || assetsLoading?.phase === "refresh";
  // Every open session tab (any project) + whether the chat half of the
  // Sessions view is actually on screen — feeds AttentionSoundBridge so a
  // backgrounded chat can chime when it finishes / stalls / waits on a dialog.
  const attentionTabs = useMemo(
    () =>
      Object.values(projectState.tabsByProject)
        .flat()
        .map((t) => ({ id: t.id, projectPath: t.projectPath })),
    [projectState.tabsByProject],
  );
  const chatVisible = activeView === "sessions" && focusedKind === "chat";
  const { activeId: activeBrowserId, closeBrowserTab } = useBrowserTabs(activeProjectPath);
  const allBrowserTabs = useAllBrowserTabs();
  const [activatedBrowserKeys, setActivatedBrowserKeys] = useState<Set<string>>(() => new Set());
  const browserTabsDispatch = useBrowserTabsDispatch();
  // browse_newtab: file the tab under its owning project when the event
  // names one; an unknown owner lands in the active project's strip.
  const openBackgroundBrowserTab = useCallback(
    (id: string, project?: string) =>
      browserTabsDispatch({ type: "OPEN_BACKGROUND", project: project || activeProjectPath, id }),
    [browserTabsDispatch, activeProjectPath],
  );
  // Closing the last browser tab (X button or Cmd+W) must not leave the
  // center region blank while "browser" is still the focused kind.
  useEffect(() => {
    if (focusedKind === "browser" && !activeBrowserId) setFocusedKind("chat");
  }, [focusedKind, activeBrowserId]);
  const activeBrowserKey = focusedKind === "browser" && activeBrowserId ? `tab:${activeBrowserId}` : null;
  useEffect(() => {
    if (!activeBrowserKey) return;
    setActivatedBrowserKeys((current) => {
      if (current.has(activeBrowserKey)) return current;
      const next = new Set(current);
      next.add(activeBrowserKey);
      return next;
    });
  }, [activeBrowserKey]);
  useEffect(() => {
    const liveKeys = new Set(allBrowserTabs.map(({ tab }) => `tab:${tab.id}`));
    setActivatedBrowserKeys((current) => {
      let changed = false;
      const next = new Set<string>();
      for (const key of current) {
        if (liveKeys.has(key)) next.add(key);
        else changed = true;
      }
      return changed ? next : current;
    });
  }, [allBrowserTabs]);
  // Declare the remote hosts this client is viewing so the bus keeps a per-host
  // `/api/events` stream alongside the local one. Two sources:
  //   - every open chat tab (`resolveSessionHost` reads only `tabsByProject` and
  //     `projects`);
  //   - every ACTIVATED standalone browser tab (`hostForProject` reads only
  //     `projects`). A remote project whose only open surface is a browser tab
  //     still needs its browse_nav/title/newtab events. Only activated tabs count,
  //     so a persisted tab that was never opened does not start a relay.
  // Derived from all open surfaces, not the active project: a host leaves the set
  // only when its last such surface closes.
  useEffect(() => {
    const hosts = new Set<string>();
    for (const tab of Object.values(projectState.tabsByProject).flat()) {
      const host = resolveSessionHost(projectState, tab.id);
      if (host) hosts.add(host);
    }
    for (const { projectPath, tab } of allBrowserTabs) {
      if (!activatedBrowserKeys.has(`tab:${tab.id}`)) continue;
      const host = hostForProject(projectState.projects, projectPath);
      if (host) hosts.add(host);
    }
    eventBus.setHosts([...hosts]);
  }, [projectState.tabsByProject, projectState.projects, allBrowserTabs, activatedBrowserKeys]);
  // The side browser panel accompanies chat/terminal focus (never the
  // full-width browser *tab*, which has its own `tab:` state surface).
  const sidePanelKind = focusedKind === "terminal" ? "term" : "chat";
  const sideStateKey: StateKey | null =
    activeTabId && focusedKind !== "browser"
      ? sidePanelKind === "term"
        ? sideTermKey(activeTabId)
        : sideChatKey(activeTabId)
      : null;
  const sideTabState = useBrowserStore(sideStateKey ?? ("side:chat:" as StateKey));
  const browserOpen = !!sideStateKey && !!sideTabState?.panelOpen;
  // Browse host of the active project, for revoking the side pane's and the
  // active browser tab's grants on the server that minted them. Null when no
  // project is active, in which case neither surface exists.
  const activeBrowseHost = projectState.activeProject ? projectBrowseHost(projectState.activeProject) : null;
  const browserPane = useResizableSidebar({
    storageKey: "ocode.ui.browser_width",
    defaultWidth: 480,
    minWidth: 320,
    maxWidth: 1400,
    collapsible: true,
    side: "right",
  });
  // Chat column width while reader mode puts the preview in the main area.
  const readerChatPane = useResizableSidebar({
    storageKey: "ocode.ui.reader_chat_width",
    defaultWidth: 440,
    minWidth: 340,
    maxWidth: 900,
    side: "right",
  });
  // Restore per-project view state on project switch. Falls back to defaults
  // for new/unknown projects.
  //
  // useLayoutEffect, NOT useEffect: the active project changes on a normal
  // render, so a passive effect would let the browser PAINT the new project
  // with the outgoing project's tab (e.g. Files) before swapping to the saved
  // one (e.g. Sessions) — a visible one-frame flash on every project switch
  // whose saved view differs. A layout effect applies the restore in the same
  // commit, before paint, so the first frame is already correct. It runs on
  // mount too, which is what makes a deep-linked session open on the right tab
  // without a flash.
  useLayoutEffect(() => {
    const path = projectState.activeProject?.path;
    if (!path) return;
    // A Pulse jump armed for exactly this project wins over the saved view —
    // the user asked for a session, not for whatever this project was left on.
    // The arm is always consumed here: a same-project jump never re-runs this
    // effect, so a leftover arm must not dictate a later, unrelated switch.
    const forced = consumePendingJumpView(pendingJumpViewRef, path);
    const next = resolveViewOnProjectSwitch(loadViewStateForProject(path), forced, path);
    setActiveView(next.view);
    setFocusedKind(next.focusedKind);
    // A project whose last view was DB restores straight onto it, so the panel
    // must be allowed to mount for that project too.
    if (next.view === "db") {
      markDBVisited(`${projectState.activeProject?.host ?? ""}:${path}`);
    }
  }, [projectState.activeProject?.path, markDBVisited]);
  // Persist view state whenever it changes (debounced).
  useEffect(() => {
    const path = projectState.activeProject?.path;
    if (!path) return;
    // "pulse" is global, not a per-project view: persisting it would make the
    // NEXT project open straight into the dashboard, stranding the user away
    // from their own sessions. Leaving it therefore also leaves the previous
    // view stored, so returning lands back where they were. Models and Mobile
    // are global the same way.
    if (activeView === "pulse" || activeView === "models" || activeView === "mobile") return;
    const t = setTimeout(() => {
      saveViewStateForProject(path, { view: activeView, focusedKind });
    }, 300);
    return () => clearTimeout(t);
  }, [projectState.activeProject?.path, activeView, focusedKind]);

  // Reveal a tab opened from outside this component (the remote project's
  // chat/terminal inventory in the sidebar). Three properties make the reveal
  // win over the per-project view restore above:
  //  - it is declared AFTER that restore, so on a project switch the restore
  //    has already run in the same commit (layout effects run in declaration
  //    order); this pass then overwrites it (last writer wins — both setters
  //    batch into one re-render);
  //  - it is a PASSIVE effect, so it flushes before paint — no one-frame flash
  //    of the restored view;
  //  - it waits until the request's (path, host) is the active project,
  //    otherwise it stays queued, so it can't be applied against the outgoing
  //    project while the switch lands. The sidebar selects the project and
  //    binds the tab to it as part of the same click.
  const pendingTabFocus = useTabFocusRequest();
  const { setActiveId: setActiveTerminalId, openTerminal } = useTerminalState();
  useEffect(() => {
    if (!pendingTabFocus) return;
    if (pendingTabFocus.projectPath !== (projectState.activeProject?.path ?? "")) return;
    // Path alone is not identity: a local and a remote project can share an
    // absolute path. The producer (RemoteProjectStatus.revealTab) gates on
    // (path, host); mirror that here so a request for the remote `/srv` is
    // never applied to the local one.
    if ((pendingTabFocus.host ?? "") !== (projectState.activeProject?.host ?? "")) return;
    if (pendingTabFocus.kind === "terminal" && pendingTabFocus.terminalId) {
      setActiveTerminalId(pendingTabFocus.projectPath, pendingTabFocus.terminalId, pendingTabFocus.host);
    }
    setActiveView("sessions");
    setFocusedKind(pendingTabFocus.kind);
    tabFocusActions.clear();
  }, [pendingTabFocus, projectState.activeProject?.path, projectState.activeProject?.host, setActiveTerminalId]);
  useEffect(() => {
    const h = () => setActiveView("settings")
    window.addEventListener("ocode:open-settings-profiles", h)
    return () => window.removeEventListener("ocode:open-settings-profiles", h)
  }, [])
  // The Pulse assistant drawer's gear: leave the dashboard for Settings.
  // SettingsPanel (force-mounted) selects the section from the same event.
  useEffect(() => {
    const h = () => setActiveView("settings")
    window.addEventListener(OPEN_PULSE_ASSISTANT_SETTINGS_EVENT, h)
    return () => window.removeEventListener(OPEN_PULSE_ASSISTANT_SETTINGS_EVENT, h)
  }, [])
  const {
    editorTabs,
    activeEditorTabId,
    setActiveEditorTabId,
    handleOpenFile,
    openVeloHistory,
    openOutsideProject,
    openFolderPath,
    handleEditorChange,
    handleSelectionChange,
    activeEditorContext,
    requestCloseTab,
    toggleIncludeInContext,
    closeTabsForPaths,
    renameTabPath,
    pendingClose,
    confirmSaveAndClose,
    confirmDiscardAndClose,
    cancelClose,
    saveError,
    saveEditorTab,
    forceSaveEditorTab,
    reloadTabFromDisk,
    dismissExternalChange,
    setTabDirty,
    registerExcelSaveHandler,
    unregisterExcelSaveHandler,
  } = useEditorTabs();
  // Mirror this window's file tabs to the local server for the open_tabs peer tool.
  useEditorTabsSync(editorTabs, activeEditorTabId);

  // Editor tabs are global state (so switching projects preserves each
  // project's open files), but the Files tab must only ever SHOW the ACTIVE
  // project's tabs. Otherwise a file left open in a remote SSH project stays
  // on screen after switching to a local project (and vice versa) — the
  // "files tab shows remote files while a local project is focused" bug.
  //
  // Scoping is a visibility concern only, NOT a mounting one: every project's
  // panes stay mounted and are hidden with CSS (same convention the chat,
  // terminal, and browser surfaces use). Unmounting them reset the viewer
  // state to page 1 / zoom 100% / scroll 0 on every project switch — the
  // "PDF re-rendered from the start" bug. `visibleEditorTabs` still drives the
  // tab bar, the active id, context attachments, and Cmd+S/Cmd+W; only the
  // pane rendering below iterates the full `editorTabs`.
  // Folders the user granted to the editor. A granted file's tab is rooted at
  // its granted folder, so it is shown with the active project's tabs. The list
  // is re-read on every grant change and when the active host changes.
  const [grantedRoots, setGrantedRoots] = useState<ReadonlySet<string>>(() => new Set());
  const grantHost = projectState.activeProject?.host;
  useEffect(() => {
    // A response from a previous host (or a previous effect run) must not land
    // on the current host's roots, so each run ignores its own late results.
    let cancelled = false;
    const load = () => {
      api
        .listFileGrants(grantHost)
        .then((res) => {
          if (!cancelled) setGrantedRoots(new Set(res.roots));
        })
        .catch((err) => {
          if (!cancelled) console.error("Failed to list file grants:", { host: grantHost, err });
        });
    };
    // Clear first so a host switch never shows the previous host's roots while
    // the new host loads or after its load fails.
    setGrantedRoots(new Set());
    load();
    window.addEventListener("ocode:file-grants-changed", load);
    return () => {
      cancelled = true;
      window.removeEventListener("ocode:file-grants-changed", load);
    };
  }, [grantHost]);
  const visibleEditorTabs = useMemo(
    () => visibleEditorTabsWithGrants(editorTabs, projectState.activeProject, grantedRoots),
    [editorTabs, projectState.activeProject, grantedRoots],
  );
  // The globally-active tab id may point at a tab that belongs to another
  // project (hidden). Everything user-facing (tab bar, panes, Cmd+S/Cmd+W,
  // chat attachment) must use an id that is actually visible here.
  const visibleActiveEditorTabId = useMemo(
    () => resolveVisibleEditorTabId(visibleEditorTabs, activeEditorTabId),
    [visibleEditorTabs, activeEditorTabId],
  );
  // Identity set of visible tab ids: pane rendering keeps every project's tabs
  // mounted, so a per-tab props decision (e.g. which session's diff
  // decorations to fetch) needs a fast "is this tab in the active project".
  const visibleEditorTabIds = useMemo(() => new Set(visibleEditorTabs.map((t) => t.id)), [visibleEditorTabs]);

  // Editor tabs opted into the LLM loop, preserving their project root so we
  // can filter per session-tab and avoid leaking files across projects. Off by
  // default: opening a file attaches nothing until the user checks its tab.
  const contextFileEntries = useMemo(
    () => visibleEditorTabs.filter(tabIncludedInContext).map((t) => ({ path: t.path, projectRoot: t.projectRoot })),
    [visibleEditorTabs],
  );

  // Effective active editor context respects the include toggle. Unchecking
  // the file in the preview (EditorTabBar) must immediately remove it from
  // the chat attachment, otherwise the next send still includes it via
  // ChatInput's `activeEditorContext` even though the tab is excluded.
  const effectiveActiveEditorContext = useMemo(() => {
    if (!activeEditorContext) return null;
    const tab = visibleEditorTabs.find(
      (t) =>
        !isVeloHistoryTab(t) &&
        t.path === activeEditorContext.path &&
        (t.projectRoot ?? "") === (activeEditorContext.projectRoot ?? ""),
    );
    // Not opted in (the default), or hidden by a project switch: attach nothing.
    if (!tab || !tabIncludedInContext(tab)) return null;
    return activeEditorContext;
  }, [activeEditorContext, visibleEditorTabs]);

  // Mobile responsive

  // Files-tab tree visibility. On a phone the drawer's transient state governs
  // it; from the tablet/desktop layout up the persisted, drag-resizable pane
  // does (so `toggleTreePane` keeps meaning "collapse the split" there).
  const treePaneCollapsed = isMobile ? !mobileTreeOpen : fileTreePane.collapsed;
  const toggleTreePane = useCallback(() => {
    if (isMobile) setMobileTreeOpen((open) => !open);
    else fileTreePane.toggleCollapsed();
  }, [isMobile, fileTreePane.toggleCollapsed]);
  // Crossing the breakpoint drops the drawer: the desktop split has its own
  // persisted state, and returning to a phone must start closed.
  useEffect(() => {
    if (!isMobile) setMobileTreeOpen(false);
  }, [isMobile]);

  // ── Sidebar PreviewHost: AI/file-tree activation + highlight context ──
  // The `preview_open` agent tool and `ocode:open-preview` events (file tree
  // "Preview in sidebar", diagram node links) arrive as request + nonce; a
  // fresh nonce opens the side panel so the file is actually visible.
  const { request: previewRequest, nonce: previewNonce, consume: consumePreviewActivation } = usePreviewActivation(activeTabId);
  // Agent viewer-control directives (scroll/select/find) for the chat's preview.
  useViewerControl(sidePanelKind === "chat" ? activeTabId : null);
  const [previewContext, setPreviewContext] = useState<PreviewSelection | null>(null);

  useEffect(() => {
    if (previewNonce === 0) return;
    // Mobile has no side pane, so surface the activation in the session's
    // preview tab instead — PreviewTabPage consumes the request + nonce.
    if (isMobile) {
      if (activeTabId) projectDispatch({ type: "SET_TAB_SUB_TAB", id: activeTabId, subTab: "preview" });
      return;
    }
    if (!sideStateKey) return;
    browserActions.open(sideStateKey);
  }, [previewNonce, sideStateKey, isMobile, activeTabId, projectDispatch]);

  // Preview highlight (Ask LLM) → chat composer chip; cleared on tab switch.
  useEffect(() => {
    const onCtx = (e: Event) => {
      const detail = (e as CustomEvent<PreviewSelection>).detail;
      if (detail?.path) setPreviewContext(detail);
    };
    window.addEventListener(PREVIEW_CONTEXT_EVENT, onCtx as EventListener);
    return () => window.removeEventListener(PREVIEW_CONTEXT_EVENT, onCtx as EventListener);
  }, []);
  useEffect(() => {
    setPreviewContext(null);
  }, [activeTabId]);

  // The side pane is scoped PER SESSION: `sideStateKey` includes the session
  // tab id, so opening the pane in one chat never opens it in another. We
  // deliberately do NOT propagate the open state across a tab switch — each
  // session remembers its own pane (open/collapsed) and its own previewed
  // file (see PreviewHost + sidebarPreviewState, keyed by the same stateKey).
  // Returning to a session restores exactly what it had.

  useEffect(() => {
    const onDelete = (e: Event) => {
      const d = (e as CustomEvent).detail as { paths: string[]; projectRoot?: string; host?: string };
      if (d?.paths?.length) closeTabsForPaths(d.paths, d.projectRoot, d.host);
    };
    const onRename = (e: Event) => {
      const d = (e as CustomEvent).detail as { oldPath: string; newPath: string; projectRoot?: string; host?: string };
      if (d?.oldPath && d?.newPath) renameTabPath(d.oldPath, d.newPath, d.projectRoot, d.host);
    };
    window.addEventListener("ocode:fs-delete", onDelete as EventListener);
    window.addEventListener("ocode:fs-rename", onRename as EventListener);
    return () => {
      window.removeEventListener("ocode:fs-delete", onDelete as EventListener);
      window.removeEventListener("ocode:fs-rename", onRename as EventListener);
    };
  }, [closeTabsForPaths, renameTabPath]);

  // Opening a file from anywhere (tree, git diff, file picker) shows the
  // Files view and selects the editor tab. When line/query are provided (content search),
  // highlight is set via pending store (for newly mounted editors) and via event
  // (for already-mounted editors) with bounded retry.

  const [filePickerOpen, setFilePickerOpen] = useState(false);
  const [filePickerQuery, setFilePickerQuery] = useState<string | undefined>(undefined);

  // The quick file lookup (Ctrl/Cmd+P) doubles as the fallback when a file
  // link resolves to a path that is not in the project: the picker opens
  // seeded with the link's basename so the user can find where it really
  // lives instead of getting a silent no-op.
  const openFilePicker = useCallback((query?: string) => {
    setFilePickerQuery(query);
    setFilePickerOpen(true);
  }, []);
  const closeFilePicker = useCallback(() => {
    setFilePickerOpen(false);
    setFilePickerQuery(undefined);
  }, []);
  // "Open a path" dialog: the user types an absolute path to open a file or
  // re-root the Files tree on a folder. ONE instance serves the Files tab's
  // toolbar button and any caller that pre-fills it with a seed path.
  const [openPathDialogOpen, setOpenPathDialogOpen] = useState(false);
  // The seed path the dialog is pre-filled with, so the user does not have to
  // retype it.
  const [openPathSeed, setOpenPathSeed] = useState<string | undefined>(undefined);

  const openFileAndShow = useCallback(
    async (
      path: string,
      projectRoot?: string,
      line?: number,
      query?: string,
      fallbackQuickOpen = false,
      hostOverride?: string,
    ) => {
      // Resolve the host for this project root. When the root is the ACTIVE
      // project's, the active project is authoritative — a path-only lookup
      // would be ambiguous if a remote SSH project and a local project share an
      // absolute path, and could route a local open through the remote host.
      const activeProject = projectState.activeProject;
      const host = hostOverride ?? (activeProject && activeProject.path === projectRoot
        ? activeProject.host
        : projectState.projects.find((p) => p.path === projectRoot)?.host);
      if (query && query.trim()) {
        setPendingHighlight(path, query.trim(), line, projectRoot);
      } else if (line && line > 0) {
        // Line-only highlight (from chat file links) still needs dispatch
        setPendingHighlight(path, "", line, projectRoot);
      }
      let opened: boolean;
      try {
        opened = await handleOpenFile(path, projectRoot, host);
      } catch (err) {
        // The user cancelled a remote load. That is not a missing file, so
        // return "handled" (true): no picker, no grant dialog, no fallback.
        if (isAbortError(err)) return true;
        throw err;
      }
      if (!opened) {
        // A file LINK (chat / terminal / editor) that does not resolve in the
        // project: silently doing nothing reads as a broken click. Open the
        // quick file lookup seeded with the basename so the user can find the
        // file wherever it actually lives (renamed, moved, or relative to a
        // different root). Tree/git/picker callers pass false — they are
        // already looking at a real file and must not get a modal.
        //
        // An ABSOLUTE path is opened in place above, from any location (the file
        // surfaces read any absolute path). One that does not open may name a
        // FOLDER: a chat link to a folder re-roots the Files tree there. A path
        // that is neither falls through to the picker below.
        if (fallbackQuickOpen && looksLikeAbsolutePath(path)) {
          let rerooted = false;
          try {
            rerooted = await openFolderPath(path, host, projectRoot);
          } catch (err) {
            reportActionErrorMessage(err instanceof Error ? err.message : `Could not open ${path}.`);
            return false;
          }
          if (rerooted) {
            fileTreePane.setCollapsed(false);
            setActiveView("files");
            return true;
          }
        }
        if (fallbackQuickOpen) openFilePicker(basename(path));
        return false;
      }
      if (fallbackQuickOpen) {
        // Chat / terminal / editor file link: open in-session preview first
        // instead of jumping to the Files tab. The "Open in editor" button on
        // the preview opens the Files editor. Only switch the active tab when
        // it owns the linked file's project (a remote and a local project can
        // share an absolute path).
        const activeTab = tabs.find((t) => t.id === activeTabId);
        if (activeTabId && activeTab?.projectPath === projectRoot) {
          projectDispatch({ type: "SET_TAB_SUB_TAB", id: activeTabId, subTab: "preview" });
        }
        // Tag chat-link activations so the desktop preview tab consumes them while
        // the side pane keeps AI `preview_open` activations.
        dispatchOpenPreview(path, 1, projectRoot, host, line, "chat");
        return true;
      }
      setActiveView("files");
      if ((query && query.trim()) || (line && line > 0)) {
        const detail = { path, query: query?.trim() ?? "", line, projectRoot };
        // Immediate dispatch for already-mounted editors
        window.dispatchEvent(new CustomEvent("ocode:highlight", { detail }));
        // Bounded retry for mount race: FileEditor consumes the pending highlight on mount
        // via consumePendingHighlight. If peek still returns a value for this path,
        // the editor hasn't mounted yet, so re-dispatch. Caps at 10 attempts (~1.6s)
        // to avoid indefinite retries if the file fails to open.
        let attempts = 0;
        const retry = () => {
          attempts++;
          if (attempts > 10) return;
          const stillPending = !!peekPendingHighlight(path, projectRoot);
          if (stillPending) {
            window.dispatchEvent(new CustomEvent("ocode:highlight", { detail }));
            setTimeout(retry, 150);
          }
        };
       setTimeout(retry, 100);
     }
      return true;
   },
   [handleOpenFile, openFolderPath, openFilePicker, projectState.projects, projectState.activeProject, activeTabId, projectDispatch, fileTreePane.setCollapsed],
  );

  // FileTree open handler. On a phone the tree is an overlay drawer over the
  // editor, so picking a file must dismiss the drawer to reveal what was
  // opened; the desktop split keeps the tree in place.
  // The tree always shows the active project (FileTree gets its path and host
  // from activeProject), so its host is the active project's host. Passing
  // "" for a local tree stops openFileAndShow's path-only lookup from picking
  // a remote project that shares the path.
  const openTreeFile = useCallback(
    (path: string, projectRoot?: string, line?: number, query?: string) => {
      if (isMobile) setMobileTreeOpen(false);
      void openFileAndShow(path, projectRoot, line, query, false, projectState.activeProject?.host ?? "");
    },
    [isMobile, openFileAndShow, projectState.activeProject?.host],
  );

  // Opens the read-only Velo history tab from the file tree's History item.
  // The tree only offers the item for the active project root when its velo
  // watcher is enabled; the tab re-checks and shows a notice if it was turned
  // off in the meantime.
  const openTreeVeloHistory = useCallback(
    (path: string, projectRoot?: string) => {
      if (isMobile) setMobileTreeOpen(false);
      setActiveView("files");
      openVeloHistory(
        path,
        projectRoot ?? projectState.activeProject?.path,
        projectState.activeProject?.host ?? "",
      );
    },
    [isMobile, openVeloHistory, projectState.activeProject?.path, projectState.activeProject?.host],
  );

  // After a Velo restore writes disk, reload matching CLEAN editor tabs right
  // away instead of waiting for the external-change poll. Dirty tabs keep
  // their buffer and surface the existing external-change warning.
  const handleVeloRestored = useCallback(
    (path: string, projectRoot?: string, projectHost?: string) => {
      for (const t of editorTabs) {
        if (isVeloHistoryTab(t) || t.isDirty) continue;
        if (sameEditorFile(t, { path, projectRoot, projectHost })) {
          void reloadTabFromDisk(t.id);
        }
      }
    },
    [editorTabs, reloadTabFromDisk],
  );

  // ── Open an absolute path (file or folder) from the path dialog ──────────
  //
  // The file surfaces read any absolute path, so a file opens in place with no
  // grant. A folder re-roots the Files tree (see openOutsideProject).
  //
  // The host is the ACTIVE project's host, because the path is resolved on
  // the machine that serves that project — a remote project's path lives on
  // the remote host, not here.
  const openPathOutsideProject = useCallback(
    async (path: string) => {
      const activeProject = projectState.activeProject;
      const host = activeProject?.host;
      let opened: boolean;
      try {
        opened = await openOutsideProject(path, host, activeProject?.path);
      } catch (err) {
        // The hook throws when the granted root does not contain the file the
        // server returned; surface that exact reason to the user.
        // A user Cancel on a remote load is not an error to report.
        if (isAbortError(err)) return;
        reportActionErrorMessage(err instanceof Error ? err.message : `Could not open ${path}.`);
        return;
      }
      if (!opened) {
        reportActionErrorMessage(`Could not open ${path}. It is neither a readable file nor a folder on the host (check that the path exists; ~ is expanded on the host).`);
        return;
      }
      // A granted FOLDER re-roots the tree, and the file case lands in this
      // view too: a collapsed tree would hide what was just opened.
      fileTreePane.setCollapsed(false);
      setActiveView("files");
    },
    [openOutsideProject, projectState.activeProject, fileTreePane.setCollapsed],
  );

  // Open the dialog, optionally pre-filled with a path the user clicked.
  const requestOpenOutsideProject = useCallback((seed?: string) => {
    setOpenPathSeed(seed);
    setOpenPathDialogOpen(true);
  }, []);

  const openInterpreterScript = useCallback(
    async (path: string) => {
      const projectRoot = projectState.activeProject?.path;
      const host = projectState.activeProject?.host;
      const opened = await openFileAndShow(path, projectRoot, undefined, undefined, false, host);
      if (!opened && looksLikeAbsolutePath(path)) {
        await openOutsideProject(path, host, projectRoot);
      }
    },
    [openFileAndShow, openOutsideProject, projectState.activeProject],
  );

  // File links in chat (markdown + plain text) dispatch this event.
  // Also handles editor link clicks (which carry projectRoot).
  //
  // Open in-session preview FIRST: `openFileAndShow` is called with
  // `fallbackQuickOpen=true`, which (when the file exists) switches the
  // session to its preview tab and surfaces the file there instead of
  // jumping to the Files tab. The "Open in editor" button then opens the file
  // in the Files editor. When the file does not resolve, the existing
  // unresolved-file fallback (quick file picker) still runs.
  useEffect(() => {
    const handler = (e: Event) => {
      const detail = (e as CustomEvent).detail as { path: string; line?: number; projectRoot?: string };
      if (!detail?.path) return;
      const projectRoot = detail.projectRoot ?? projectState.activeProject?.path;
      void openFileAndShow(detail.path, projectRoot, detail.line, undefined, true);
    };
    window.addEventListener(OPEN_FILE_EVENT, handler as EventListener);
    return () => window.removeEventListener(OPEN_FILE_EVENT, handler as EventListener);
  }, [openFileAndShow, projectState.activeProject?.path]);

  useEffect(() => {
    setSelectedAgentRunId(null);
  }, [activeTabId]);

  const openAgentDetail = (sessionId: string, runId: string) => {
    setSelectedAgentRunId(runId);
    projectDispatch({ type: "SET_TAB_SUB_TAB", id: sessionId, subTab: "agents" });
  };

  // Mobile responsive: auto-dismiss the project drawer when the viewport
  // crosses into mobile. (`isMobile` itself is derived once, near the preview
  // activation block, so both consumers share the same value.)
  useEffect(() => {
    const mq = window.matchMedia("(max-width: 767px)");
    let lastWasMobile = mq.matches;
    const handler = (e: MediaQueryListEvent) => {
      if (e.matches && !lastWasMobile) {
        setSidebarOpen(false);
      }
      lastWasMobile = e.matches;
    };
    mq.addEventListener("change", handler);
    return () => mq.removeEventListener("change", handler);
  }, []);

  // Seed config values
  useEffect(() => {
    api
      .getAdvisorEnabled()
      .then((res) => dispatch({ type: "SET_ADVISOR_ENABLED", enabled: res.enabled }))
      .catch(console.error);
    api
      .getConfigModel()
      .then((res) => dispatch({ type: "SET_MODEL", model: res.model }))
      .catch(console.error);
    api
      .getSmallModelWithEnabled()
      .then((res) => {
        dispatch({ type: "SET_SMALL_MODEL", model: res.model || "" });
        dispatch({ type: "SET_SMALL_MODEL_ENABLED", enabled: res.enabled });
      })
      .catch(console.error);
    api
      .getAdvisor()
      .then((res) => dispatch({ type: "SET_ADVISOR_MODEL", model: res.model || "" }))
      .catch(console.error);
    // OCR settings are global config, not session state — seed them here.
    // (Session status itself arrives via session-tagged bus events; the old
    // full SET_TUI_STATUS seed stays removed.)
    api
      .getTUIStatus()
      .then((res) => {
        if (res.ocr_backend !== undefined) {
          dispatch({ type: "SET_OCR_BACKEND", backend: res.ocr_backend || "openai-compat" });
        }
        if (res.ocr_enabled !== undefined) {
          dispatch({ type: "SET_OCR_ENABLED", enabled: !!res.ocr_enabled });
        }
        if (res.ocr_model !== undefined) {
          dispatch({ type: "SET_OCR_MODEL", model: res.ocr_model || "" });
        }
      })
      .catch(console.error);
  }, [dispatch]);

  // Desktop-only: complete the Wails "runtime ready" handshake by hand.
  // Every navigation gets a minimal native bridge unconditionally injected
  // as window._wails.invoke (see wails/v3 internal/runtime/runtime_*.go) —
  // that's why JS→Go calls already work. But WebviewWindow.ExecJS (used
  // below and by the native "Settings…" menu handler in
  // cmd/ocode-desktop/main.go) only runs immediately once the Go side's
  // internal `runtimeLoaded` flag is set; until then every ExecJS call is
  // queued forever. That flag is only set when the page posts the literal
  // message "wails:runtime:ready" — normally done by Wails' own
  // @wailsio/runtime JS module, reachable only via /wails/runtime.js on
  // Wails' own asset server. This SPA is served by ocode's own HTTP server
  // at an external origin and never loads that module, so nothing ever
  // sends that message and runtimeLoaded stays false for the app's entire
  // lifetime. Sending it ourselves via the already-injected invoke bridge
  // completes the same handshake without pulling in the full runtime.
  useEffect(() => {
    let timer: number | undefined;
    let attempts = 0;
    const maxAttempts = 200; // Five seconds; enough for desktop navigation, bounded in browsers.
    const attemptHandshake = () => {
      if (notifyWailsRuntimeReady()) {
        // An idle page may have armed nothing, so nothing else re-reports the
        // quit guard after the bridge appears — and the shell may still hold a
        // block left by the previous page life (a reload keeps its QuitGuard).
        reportDraftGuardState();
        return;
      }
      attempts++;
      if (attempts < maxAttempts) {
        timer = window.setTimeout(attemptHandshake, 25);
      }
    };
    attemptHandshake();
    return () => {
      if (timer !== undefined) {
        window.clearTimeout(timer);
      }
    };
  }, []);

  // The native "Settings…" menu item's OnClick handler runs window.ExecJS to
  // dispatch this plain DOM CustomEvent directly into the page (see
  // cmd/ocode-desktop/main.go buildAppMenu). This does not depend on any
  // Wails-injected runtime global beyond the handshake above —
  // window.EmitEvent/window.wails.Events remain structurally unavailable
  // since this page never loads the full runtime module. No-op in the
  // browser (the event is simply never dispatched there).
  useEffect(() => {
    const handler = () => setActiveView("settings");
    window.addEventListener("ocode:open-settings", handler);
    return () => window.removeEventListener("ocode:open-settings", handler);
  }, []);

  // The desktop app menu's "Dashboard…" item and the tray's "Open Pulse" item
  // both ExecJS a plain CustomEvent into the page (see PulseShellSignal for why
  // that is the only available transport). Focusing the window matters: the
  // user invoked this from the tray or the menu bar, so the dashboard must not
  // open behind whatever app is in front.


  // The desktop shell refuses to quit while unsaved editor drafts could not be
  // persisted and dispatches this event so the reason is re-surfaced (the user
  // may have dismissed the original toast). No-op in a plain browser.
  useEffect(() => installQuitBlockedListener(), []);

  // Open a new chat tab AND reveal it — the keyboard/UI entry point shared by
  // Ctrl/Cmd+N and Ctrl/Cmd+T's non-Sessions fallback. Mirrors UnifiedTabBar's
  // "new chat" button (`handleNewChat`), which switches focus to the chat half
  // before opening; without the view switch a shortcut pressed from
  // Files/Settings would add the tab invisibly. `reuseIfEmpty` keeps the active
  // blank `new-*` tab instead of stacking duplicates.
  const openNewChat = useCallback(() => {
    setActiveView("sessions");
    setFocusedKind("chat");
    openNewSessionTab(isNewSessionTabEmpty(activeTabId));
  }, [activeTabId, openNewSessionTab]);

  useKeyboard({
    focusedKind,
    activeBrowserId,
    onTogglePulse: togglePulse,
    onToggleAssistant: toggleAssistantWindow,
    onToggleCoworkSidebar: () => setCoworkOpen((open) => !open),
    onCloseBrowserTab: (id) => {
      // Mirrors the browser pill's X: strip identity + page state + session.
      // The active browser tab belongs to the active project.
      if (activeBrowseHost === null) return;
      closeBrowserTab(id);
      browserActions.close(`tab:${id}`, activeBrowseHost);
    },
    onNewSession: () => {
      // Ctrl/Cmd+N: the new-chat shortcut. Also reveals the chat half so it
      // works from any view (the standard "new" binding; Ctrl/Cmd+T is the
      // terminal counterpart).
      openNewChat();
    },
    onNewTerminal: () => {
      // Ctrl/Cmd+T: on the merged sessions tab, always opens a new terminal
      // for the active project (terminal pills are reachable there
      // regardless of whether a chat or terminal tab currently has focus);
      // elsewhere it creates a new chat session (same as Ctrl/Cmd+N).
      // Terminal is project-scoped so the handle is keyed by project path.
      if (activeView === "sessions") {
        setFocusedKind("terminal");
        const proj = projectState.activeProject?.path ?? "";
        terminalRefs.current.get(proj)?.openTerminal();
      } else {
        openNewChat();
      }
    },
    onCommandPalette: () => setCmdOpen(true),
    onFilePicker: () => openFilePicker(),
    onSave: () => {
      if (visibleActiveEditorTabId) {
        void saveEditorTab(visibleActiveEditorTabId).catch((err) => reportActionError(err, "Save file"));
      }
    },
    onCloseSession: () => {
      // Cmd/Ctrl+W: close whatever is frontmost. On the Files view that is
      // the active editor tab; on the merged sessions tab it is the active
      // terminal instance or the active chat tab, depending on which
      // currently has focus. Mirrors each tab bar's X button.
      if (activeView === "sessions" && focusedKind === "terminal") {
        const proj = projectState.activeProject?.path ?? "";
        // The handle reports the POST-close remaining count from the store, so
        // this does not depend on a count captured at render time going stale
        // against a cross-client sync.
        const remaining = terminalRefs.current.get(proj)?.closeActiveTerminal() ?? null;
        if (shouldLeaveTerminalView({ remaining, focusedKind })) {
          setFocusedKind("chat");
        }
        return;
      }
      if (activeView === "files") {
        if (visibleActiveEditorTabId) {
          requestCloseTab(visibleActiveEditorTabId);
        }
        return;
      }
      if (activeView !== "sessions" || focusedKind !== "chat" || !activeTabId) return;
      // A focused preview tab closes first; the chat session stays open.
      if (tabs.find((t) => t.id === activeTabId)?.activeSubTab === "preview") {
        projectDispatch({ type: "CLOSE_TAB_PREVIEW", id: activeTabId });
        return;
      }
      closeSessionBackend(activeTabId, activeSessionHost);
      closeSessionTab(activeTabId);
      cancelLiveDeltas(activeTabId);
      clearQueue(activeTabId);
      clearInputHistory(activeTabId);
      dispatch({ type: "RESET", sessionId: activeTabId });
    },
    onEscape: () => {
      setCmdOpen(false);
      closeFilePicker();
    },
  });

  const openModelDialog = (tab: ModelDialogTab = "main") => {
    modelDialogRef.current?.open(tab);
  };

  // `placeholderTitle` is set only for a brand-new `new-*` tab; a /reset-id
  // rekey passes nothing so it keeps the tab's existing (preserved) title.
  const rekeySession = useCallback((tempTabId: string, sessionId: string, placeholderTitle?: string) => {
    dispatch({ type: "REKEY_SESSION", oldId: tempTabId, newId: sessionId });
    rekeyQueue(tempTabId, sessionId);
    rekeyDraft(tempTabId, sessionId);
    rekeyInputHistory(tempTabId, sessionId);
    // The side pane's state is keyed by the tab id (`side:chat:<id>`), so it
    // must move with the tab or the pane would detach and close on the first
    // message of a brand-new chat (and on /reset-id).
    rekeySidePaneState(tempTabId, sessionId);
    rekeyViewerState(tempTabId, sessionId);
    // CLAUDE.md: every session-keyed map must move with the rekey or it is
    // stranded under the deleted id. This one holds the in-flight
    // command/skill bar.
    rekeySessionActivity(tempTabId, sessionId);
    // ...and the /btw panel (CLAUDE.md: every session-keyed map moves with the
    // rekey). The server cancels the old run, so the moved panel simply stops
    // receiving frames.
    rekeyBtw(tempTabId, sessionId);
    projectDispatch({
      type: "UPDATE_TAB_ID",
      oldId: tempTabId,
      newId: sessionId,
      newTitle: placeholderTitle,
    });
    // The REKEY/UPDATE_TAB_ID dispatches above are batched, so this render's
    // projectState still owns the tab under its OLD id. Resolve the host from
    // the temp tab (the rekeyed session inherits its project) so a remote
    // session's authoritative title is fetched from its own server, not the
    // local one (which would 404 and leave the tab titled "New session").
    const host = resolveSessionHost(projectState, tempTabId, { fallbackToActive: true });
    // Move any pending rewind with the tab id so a restored draft/banner
    // survives the temp-tab -> real-session and /reset-id transitions.
    rekeyPendingRewind(host, tempTabId, host, sessionId);
    // Replace the placeholder with the authoritative session title once the
    // server has persisted it (auto title from first message). This covers
    // the race where the api.chat() 202 response wins before the
    // session_started SSE event's own fetch. Wrap in Promise.resolve for
    // test mocks that may return synchronously.
    void Promise.resolve(api.getSession(sessionId, undefined, host)).then((detail: any) => {
      const t = detail?.title?.trim() || "";
      if (t && t !== "New session") {
        projectDispatch({ type: "UPDATE_TAB_TITLE", id: sessionId, title: t });
      }
    }).catch(() => {});
  }, [dispatch, projectDispatch, projectState]);

  // Commands may be drained by a hidden ChatInput belonging to a background
  // tab. Keep the originating session explicit rather than routing a command
  // through whichever tab is active when its async work completes.
  const sendCommandToSession = useCallback(async (sessionId: string | null, content: string): Promise<boolean> => {
    if (!sessionId) return false;
    dispatch({ type: "SET_STREAMING", sessionId, isStreaming: true });
    dispatch({ type: "SET_ERROR", sessionId, error: null });
    try {
      if (sessionId.startsWith("new-")) {
        // Same create request as useChat's first-message send: the tab's own
        // checkout (a worktree draft stays in its worktree), the draft's model
        // and permission-mode picks, and the folder the chat starts in.
        const tab = findTabForSession(projectState, sessionId);
        const projectPath = (tab ? tabRoot(tab) : undefined) ?? findProjectPathForTab(projectState, sessionId) ?? projectState.activeProject?.path;
        if (!projectPath) throw new Error("Select a project before starting a chat.");
        const host = resolveSessionHost(projectState, sessionId, { fallbackToActive: true });
        const draft = getSessionSlice(chatStateRef.current, sessionId);
        const result = await api.chat(content, undefined, draft.model, sessionId, projectPath, host, draft.permissionMode, tab?.chatFolder);
        rekeySession(sessionId, result.sessionId, "New session");
        const dispatchedModel = typeof result?.model === "string" ? result.model.trim() : "";
        if (dispatchedModel) {
          dispatch({ type: "SET_LAST_DISPATCHED_MODEL", sessionId: result.sessionId, model: dispatchedModel });
        }
      } else {
        const host = resolveSessionHost(projectState, sessionId);
        const result = await api.sendMessage(
          sessionId,
          content,
          host,
          undefined,
          findProjectPathForTab(projectState, sessionId) ?? projectState.activeProject?.path,
        );
        const dispatchedModel = typeof result?.model === "string" ? result.model.trim() : "";
        if (dispatchedModel) {
          dispatch({ type: "SET_LAST_DISPATCHED_MODEL", sessionId, model: dispatchedModel });
        }
      }
      return true;
    } catch (err) {
      dispatch({ type: "SET_ERROR", sessionId, error: err instanceof Error ? err.message : "send failed" });
      dispatch({ type: "SET_STREAMING", sessionId, isStreaming: false });
      return false;
    }
  }, [dispatch, projectState, rekeySession, chatStateRef]);

  // Continue an interrupted turn (ChatPanel's notice): the same path as a typed
  // message, with the literal text "continue". ChatPanel owns the optimistic
  // hide; this owns the transport (busy-queueing, remote host, persistence).
  const handleContinueInterrupted = useCallback(
    (sessionId: string) => {
      void sendCommandToSession(sessionId, "continue");
    },
    [sendCommandToSession],
  );

  // ConfirmDialog drives this; a rejected promise keeps the dialog open and
  // shows the error, so a failed unpublish/delete is never reported as done.
  const runArtifactAction = async () => {
    const target = artifactAction;
    const id = target?.artifact?.id;
    if (!target || !id) return;
    const host = target.artifact?.project_host || undefined;
    const path = target.artifact?.project_path || undefined;
    if (target.kind === "delete") {
      await deleteArtifact(id, host, path);
    } else {
      await unpublishArtifact(id, host, path);
    }
    setArtifactAction(null);
    setArtifactRefreshKey((k) => k + 1);
  };

  const handleCommand = async (cmd: string, targetSessionId: string | null = activeTabId): Promise<SlashCommandResult> => {
    const baseCmd = cmd.split(" ")[0];
    const targetProjectPath = targetSessionId
      ? findProjectPathForTab(projectState, targetSessionId) ?? projectState.activeProject?.path
      : projectState.activeProject?.path;
    const targetHost = resolveSessionHost(projectState, targetSessionId ?? undefined, { fallbackToActive: true });
    // Built-in quick actions that don't need the dispatch pipeline
    if (baseCmd === "/clear" || baseCmd === "/new") {
      openNewSessionTab(isNewSessionTabEmpty(targetSessionId), targetProjectPath);
      return { handled: true, accepted: true };
    }
    // Bare /model opens the model dialog. With a name argument it falls
    // through to the shared dispatch (TUI /models <name> parity).
    if (baseCmd === "/model" && !cmd.slice(baseCmd.length).trim()) {
      openModelDialog("main");
      return { handled: true, accepted: true };
    }
    // /publish [hub|local] opens the publish dialog for the current project:
    // find-or-create its artifact, then let the dialog carry notify + access.
    if (baseCmd === "/publish") {
      const modeArg = cmd.slice(baseCmd.length).trim().toLowerCase();
      const hostingMode: "hub" | "local" = modeArg === "local" ? "local" : "hub";
      if (!targetProjectPath) {
        reportActionErrorMessage("/publish needs an active project.");
        return { handled: true, accepted: false };
      }
      // Hub publish needs a sync token on the machine that owns the project.
      // Check before creating an artifact, so a missing login is an actionable
      // message instead of a 502 after the snapshot walk. A remote project's
      // token lives on its own server, so the local check does not apply.
      if (hostingMode === "hub" && !targetHost) {
        try {
          const sync = await api.getSyncStatus();
          if (!sync?.loggedIn) {
            reportActionErrorMessage(
              "Sync is not connected. Connect the hub with /sync, or publish locally with /publish local.",
            );
            return { handled: true, accepted: false };
          }
        } catch (e) {
          // The status read is advisory; the publish itself reports the real
          // hub error, so a failed probe must not block it.
          console.warn("publish: sync status check failed", e);
        }
      }
      try {
        const artifact = await ensureArtifact(
          targetProjectPath,
          targetHost,
          hostingMode,
        );
        setPublishTarget({
          artifactId: artifact.id,
          projectPath: targetProjectPath,
          host: targetHost,
        });
        return { handled: true, accepted: true };
      } catch (e) {
        reportActionError(e, "prepare the publish");
        return { handled: true, accepted: false };
      }
    }

    // Every client-side command funnels through this one await, so recording
    // activity here covers /recap, /share, /mask, /btw and anything added
    // later without per-command bookkeeping. Instant handlers simply never
    // paint (CommandActivityBar holds the bar back 400ms), so this costs fast
    // commands nothing visible.
    const activityEntry = targetSessionId ? setCommandActivity(targetSessionId, baseCmd) : null;
    let result: Awaited<ReturnType<typeof dispatchCommand>>;
    try {
      // Delegate to the shared command dispatch
      result = await dispatchCommand(cmd, {
      commandName: baseCmd,
      args: cmd.slice(baseCmd.length).trim(),
      api: {
        listSessions: (host) => api.listSessions(undefined, host).then((r) => r.sessions),
        getSession: (id, opts?, host?) => api.getSession(id, opts, host),
        getOcrConfig: () => api.getOcrConfig(),
        setOcrConfig: (cfg) => api.setOcrConfig(cfg),
        getComputerUseConfig: () => api.getComputerUseConfig(),
        setComputerUseConfig: (enabled) => api.setComputerUseConfig(enabled),
        getOcrModels: () => api.getOcrModels(),
        getOcrEnabled: () => api.getOcrEnabled(),
        setOcrEnabled: (enabled) => api.setOcrEnabled(enabled),
        setOcrModel: (model) => api.setOcrModel(model),
        compactSession: (id, host?, focus?) => api.compactSession(id, host, focus),
        recapSession: (id, host?) => api.recapSession(id, host),
        shareSession: (id, host?) => api.shareSession(id, host),
        btwSession: (id, content, host?) => api.btwSession(id, content, host),
        cancelBtw: (id, host?) => api.cancelBtw(id, host),
        getMaskConfig: () => api.getMaskConfig(),
        setMaskEnabled: (enabled) => api.setMaskEnabled(enabled),
        setMaskMode: (mode) => api.setMaskMode(mode),
        setMaskModel: (model) => api.setMaskModel(model),
        getCommandContext: (name, args, project, host) => api.getCommandContext(name, args, project, host),
        getSessionContext: (id, host) => api.getSessionContext(id, host),
        getLSPStatuses: (host) => api.getLSPStatuses(host),
        listSkills: (host, projectPath) => api.listSkills(host, projectPath),
        getMCP: (host, sessionId) => api.getMCP(host, sessionId),
        reloadMCP: (host) => api.reloadMCP(host),
        reloadMCPAndWait: (host) => api.reloadMCPAndWait(host),
        startMCPAuth: (name, host) => api.startMCPAuth(name, host),
        getMCPAuthStatus: (jobId, host) => api.getMCPAuthStatus(jobId, host),
        resetSessionId: (sessionId, host) => api.resetSessionId(sessionId, host),
        getSessionGoal: (sessionId, host) => api.getSessionGoal(sessionId, host),
        setSessionGoal: (sessionId, condition, host) => api.setSessionGoal(sessionId, condition, host),
        clearSessionGoal: (sessionId, host) => api.clearSessionGoal(sessionId, host),
        getGithubPR: (owner, repo, number) => api.getGithubPR(owner, repo, number),
        getGithubIssues: (owner, repo, state) => api.getGithubIssues(owner, repo, state),
        getAgentRuns: (host) => api.listAgentRuns(undefined, host),
        getCronJobs: () => api.listCronJobs().then((r) => r.jobs),
        getCronJob: (id) => api.getCronJob(id),
        deleteCronJob: (id) => api.deleteCronJob(id),
        getSmallModelWithEnabled: (host?) => api.getSmallModelWithEnabled(host),
        getAdvisor: (host?, sessionId?) => api.getAdvisor(host, sessionId),
        setAdvisorFull: (fields, host?, sessionId?) => api.setAdvisorFull(fields, host, sessionId),
        getLimitsConfig: () => api.getLimitsConfig(),
        setLimitsConfig: (fields) => api.setLimitsConfig(fields),
        getThinkingBudget: (host?) => api.getThinkingBudget(host),
        setThinkingBudget: (budget, host?) => api.setThinkingBudget(budget, host),
        listModels: (host) => api.listModels(undefined, host),
        getConfigModel: (host?) => api.getConfigModel(host),
        setConfigModel: (model, host?) => api.setConfigModel(model, host),
        // Scoped model pick for /models <name>: a live chat switches its OWN
        // model; only a draft/no-tab pick moves the default new chats start with.
        setSessionModel: (sessionId, model, host?) => api.setSessionModel(sessionId, model, host),
        getFeaturesConfig: () => api.getFeaturesConfig(),
        setFeaturesConfig: (memoryEnabled, docPromptEnabled, suggestedResponsesEnabled, communicationStyleEnabled, preferenceMemoryEnabled) => api.setFeaturesConfig(memoryEnabled, docPromptEnabled, suggestedResponsesEnabled, communicationStyleEnabled, preferenceMemoryEnabled),
        getPathsInfo: () => api.getPathsInfo(),
        getPathsConfig: () => api.getPathsConfig(targetHost, targetProjectPath),
        setPathsConfig: (paths, uploadDir) => api.setPathsConfig(paths, uploadDir, targetHost, targetProjectPath),
        getMemoryStatus: () => api.getMemoryStatus(),
        setBashRule: (prefix, level, host?) => api.setBashRule(prefix, level, host),
        setBashRules: (delta, host?) => api.setBashRules(delta, host),
        getPermissions: (sessionId, host) => api.getPermissions(sessionId, host),
        getAutoContinue: (host?) => api.getAutoContinue(host),
        setAutoContinue: (fields, host?) => api.setAutoContinue(fields, host),
        connectProvider: (provider, apiKey) => api.connectProvider(provider, apiKey),
        addProject: (path) => api.addProject(path),
        getDocsStatus: (project, host) => api.getDocsStatus(project, host),
        docsInit: (project, host) => api.docsInit(project, host),
        docsUpdate: (sessionId, focus, project, host) => api.docsUpdate(sessionId, focus, project, host),
        docsCleanup: (confirm, project, host) => api.docsCleanup(confirm, project, host),
        getImageGenConfig: () => api.getImageGenConfig(),
        setImageGenConfig: (cfg) => api.setImageGenConfig(cfg),
        getDiscoveryConfig: (host?) => api.getDiscoveryConfig(host),
        setDiscoveryConfig: (cfg, host?) => api.setDiscoveryConfig(cfg, host),
        getDiscoveryStatus: (id, host) => api.getDiscoveryStatus(id, host),
        getLocalModelsConfig: (host?) => api.getLocalModelsConfig(host),
        setLocalModelsConfig: (models, host?) => api.setLocalModelsConfig(models, host),
        syncLoginStart: () => api.syncLoginStart(),
        syncLogout: () => api.syncLogout(),
        getFakeAgent: () => api.getFakeAgentConfig(),
        setFakeAgent: (name) => api.setFakeAgentConfig(name),
        getEditorConfig: () => api.getEditorConfig(),
        setEditorConfig: (editor, editorMode, ideMode) => api.setEditorConfig(editor, editorMode, ideMode),
        // `/themes` gates on this method, so leaving it unwired reports
        // "not available" in every real build while unit tests (which inject
        // the api bag themselves) stay green. The list endpoint is the only
        // theme read the command needs; "current" comes from the appearance
        // store. `commands.productionContext.test.ts` pins that wiring.
        getAppearanceThemes: () => api.getAppearanceThemes(),
        getExplorerModel: (host?) => api.getExplorerModel(host),
        setExplorerModel: (model, host?) => api.setExplorerModel(model, host),
        setExplorerModelEnabled: (enabled, host?) => api.setExplorerModelEnabled(enabled, host),
        getContextModel: (host?) => api.getContextModel(host),
        setContextModel: (model, host?) => api.setContextModel(model, host),
        setContextModelEnabled: (enabled, host?) => api.setContextModelEnabled(enabled, host),
        getCliTools: (host) => api.getCliTools(host),
        startCliToolsInstall: (tool, host) => api.startCliToolsInstall(tool, host),
        getCliToolsInstallStatus: (jobId, host) => api.getCliToolsInstallStatus(jobId, host),
        getRecapConfig: (host) => api.getRecapConfig(host),
        setRecapConfig: (model, enabled, timeout, host) => api.setRecapConfig(model, enabled, timeout, host),
      },
      getMessages: () => getSessionSlice(chatStateRef.current, targetSessionId).messages,
      getSessionId: () => targetSessionId,
      // Delivers a command result that arrives AFTER the handler returned
      // (/tools install reports its outcome here once the background job
      // finishes). No-op without a target tab — a draft has no transcript yet.
      notify: (content) => {
        if (!targetSessionId) return;
        dispatch({
          type: "ADD_MESSAGE",
          sessionId: targetSessionId,
          message: { role: "assistant", content },
        });
      },
      setDraftPermissionMode: (mode) => {
        if (targetSessionId) {
          dispatch({ type: "SET_SESSION_PERMISSION_MODE", sessionId: targetSessionId, mode });
        }
      },
      host: targetHost,
      // Repo/docs-scoped commands (/lsp, /mcp, /review, /docs) must
      // read the tab's own project, not the server's default workdir.
      projectPath: targetProjectPath,
    });
    } finally {
      // Identity-checked: if this slow command resolved after the user already
      // sent a new message and the model loaded a skill, that newer live
      // indicator must survive. Clearing before the result effects below also
      // means a `{prompt}` command hands off to the turn's own indicator with
      // no uncovered gap — sendCommandToSession sets streaming synchronously.
      if (targetSessionId && activityEntry) clearCommandActivity(targetSessionId, activityEntry);
    }

    if (!result.handled) return { handled: false, accepted: true };

    if (result.openModelPicker) {
      openModelDialog(result.modelPickerPurpose ?? "main");
      return { handled: true, accepted: true };
    }

    if (result.openIntentSkillsDialog) {
      setIntentSkillsOpen(true);
      return { handled: true, accepted: true };
    }

    // Apply result effects
    if (result.advisorOverride) {
      dispatch({
        type: "SET_SESSION_ADVISOR_CONFIG",
        sessionId: result.advisorOverride.sessionId,
        model: result.advisorOverride.model,
      });
    }
    if (result.messages) {
      for (const msg of result.messages) {
        if (targetSessionId) {
          dispatch({ type: "ADD_MESSAGE", sessionId: targetSessionId, message: msg });
        }
      }
    }
    if (result.prompt) {
      // Server-assembled prompt (/review, /learn,
      // /doc-sync, /mem update, /docs init): send through the normal chat
      // pipeline exactly like the TUI dispatching the same command.
      const accepted = await sendCommandToSession(targetSessionId, result.prompt);
      return { handled: true, startedTurn: true, accepted };
    }
    if (result.sessionId) {
      openSessionTab(result.sessionId, result.sessionId, targetProjectPath, targetHost);
    }
    if (result.newSession) {
      openNewSessionTab(isNewSessionTabEmpty(targetSessionId), targetProjectPath);
    }
    if (result.rekeyTo) {
      // /reset-id: the server re-keyed the session under a new id and returned
      // the old/new pair. Reuse the same tab-rekey machinery a `new-*` tab uses
      // on first send, so the chat slice, draft, queue and project tab all
      // follow the new id. Re-key BEFORE returning so the tab the user is
      // looking at already points at the new session when the next render runs.
      rekeySession(result.rekeyTo.oldId, result.rekeyTo.newId);
    }
    if (result.download) {
      triggerDownload(result.download.filename, result.download.content, result.download.mimeType);
    }
    if (result.btw) {
      // /btw: the server started an independent side query. Open the docked
      // panel for it; the answer streams over the `btw` bus event and nothing
      // is written to the transcript.
      startBtw(result.btw.sessionId, result.btw.host, result.btw.question);
    }
    return { handled: true, accepted: true };
  };

  // Direct fallback for the temp-tab → real-session rename: SessionTabSync
  // does the same rekey off the "session_started" SSE event, whichever
  // arrives first. REKEY_SESSION/UPDATE_TAB_ID are both idempotent (no-op if
  // the old id is already gone), so running this twice is safe.
  const handleSessionCreated = (tempTabId: string, sessionId: string) => {
    rekeySession(tempTabId, sessionId, "New session");
  };

  // --- Stable callbacks for the memoized per-tab children -------------------
  // A trampoline keeps the prop identity constant across renders while always
  // invoking the latest closure. Without it, every tab switch would hand
  // ChatInput a freshly-created callback and defeat its `memo`, re-rendering
  // every mounted (hidden) composer just because a sibling tab became active.
  const handleCommandRef = useRef(handleCommand);
  handleCommandRef.current = handleCommand;
  const stableHandleCommand = useCallback(
    (cmd: string, targetSessionId?: string | null) =>
      handleCommandRef.current(cmd, targetSessionId),
    [],
  );
  const handleSessionCreatedRef = useRef(handleSessionCreated);
  handleSessionCreatedRef.current = handleSessionCreated;
  const stableHandleSessionCreated = useCallback(
    (tempTabId: string, sessionId: string) =>
      handleSessionCreatedRef.current(tempTabId, sessionId),
    [],
  );

  // Continue an interrupted turn is handed to every mounted ChatPanel, so its
  // identity must be stable — an inline arrow would re-render all of them on
  // any App render (see the memo on ChatPanel).
  const handleContinueInterruptedRef = useRef(handleContinueInterrupted);
  handleContinueInterruptedRef.current = handleContinueInterrupted;
  const stableHandleContinueInterrupted = useCallback(
    (sessionId: string) => handleContinueInterruptedRef.current(sessionId),
    [],
  );
  const handleClearPreviewContext = useCallback(() => setPreviewContext(null), []);

  // Editor files opted into the loop, bucketed by project root so each tab's
  // ChatInput receives a stable array reference across renders. Filtering
  // inline in the tab map produced a fresh array per render per tab, which
  // would defeat the memo on every one of them.
  // A granted file is also listed under the active project as its absolute path,
  // so the active chat session receives an `@path` reference for it. The content
  // is never injected: the LLM reads the file through its normal permission prompt.
  const contextFilePathsByProject = useMemo(
    () => bucketContextPaths(contextFileEntries, activeProjectPath, grantedRoots),
    [contextFileEntries, activeProjectPath, grantedRoots],
  );

  // Every project that owns a terminal, so the project-scoped TerminalTabs
  // instances stay mounted across both session-tab and project switches (their
  // ptys/WebSockets must never be torn down by a switch). Hoisted out of the
  // render-time IIFE below so this set is rebuilt only when the project/tab set
  // actually changes, not on every render.
  const terminalProjectPaths = useMemo(() => {
    const paths = [
      ...((projectState.projects ?? []) as { path: string }[]).map((p) => p.path),
      ...Object.keys(projectState.tabsByProject ?? {}),
      ...(projectState.activeProject ? [projectState.activeProject.path] : []),
    ].filter(Boolean) as string[];
    return Array.from(new Set(paths));
  }, [projectState.projects, projectState.tabsByProject, projectState.activeProject]);

  // Stable prop array for EditorTabBar (which is a plain child of App, so a
  // fresh array each render is a needless prop change). Scoped to the active
  // project so another project's tab never appears in the Files tab.
  // A granted tab (rooted at a granted folder, not the active project) keeps its
  // include checkbox: its absolute path reaches the active chat (see
  // `contextFilePathsByProject`). Only a non-granted tab of another project is
  // hidden. No active project means nothing is hidden.
  const editorTabBarItems = useMemo(() => {
    const activeProject = projectState.activeProject;
    return visibleEditorTabs.map((t) => ({
      id: t.id,
      path: t.path,
      isDirty: t.isDirty,
      includeInContext: t.includeInContext,
      projectRoot: t.projectRoot,
      hideContextToggle: contextToggleHidden(t, activeProject, grantedRoots),
      isHistory: isVeloHistoryTab(t),
    }));
  }, [visibleEditorTabs, projectState.activeProject, grantedRoots]);

  // Computed once per tab-set change instead of six times per render (one per
  // sub-tab block below) — each `Object.values(...).flat()` over every open tab
  // in every project was a real per-render cost on large tab counts.
  const allChatTabs = useMemo(
    () => Object.values(projectState.tabsByProject).flat(),
    [projectState.tabsByProject],
  );
  const activeSessionTab = tabs.find((t) => t.id === activeTabId);
  // The side pane accompanies a chat session (or the terminal); it must not
  // show over the session tab's non-chat sub-tabs (Agents/Changes/Logs/
  // Status) or its preview tab. Pure gate, same pattern as shouldRenderCoworkSidebar.
  const sidePaneVisible = shouldRenderSidePane({
    activeView,
    activeSubTab: activeSessionTab?.activeSubTab,
    focusedKind,
    isMobile,
  });
  // Reader mode: the preview fills the session area and the chat is a narrow
  // right-hand column. Computed once here; the per-tab block reads it.
  const readerActive = shouldRenderReaderPreview({
    sideStateKey,
    sidePanelKind,
    browserOpen,
    collapsed: sideTabState?.collapsed,
    reader: sideTabState?.reader,
    sidePaneVisible,
    isMobile,
  });
  // Reader mode hides the sessions and cowork sidebars. Exit restores what the
  // user had open before entering it.
  const readerSidebarsRef = useRef<{ sidebarOpen: boolean; coworkOpen: boolean } | null>(null);
  useEffect(() => {
    if (readerActive) {
      readerSidebarsRef.current = { sidebarOpen, coworkOpen };
      setSidebarOpen(false);
      setCoworkOpen(false);
    } else if (readerSidebarsRef.current) {
      setSidebarOpen(readerSidebarsRef.current.sidebarOpen);
      setCoworkOpen(readerSidebarsRef.current.coworkOpen);
      readerSidebarsRef.current = null;
    }
  }, [readerActive]);
  // The sidebar PreviewHost. One element at one tree position (the side pane
  // slot in the row beside the main column). Reader mode only changes that
  // slot's classes and order, so the instance is never remounted by a toggle.
  const sidePreviewHost = sideStateKey ? (
    <PreviewHost
      key={sideStateKey}
      stateKey={sideStateKey}
      projectRoot={projectState.activeProject?.path}
      projectHost={projectState.activeProject?.host}
      request={previewRequest}
      nonce={previewNonce}
      onConsumeActivation={consumePreviewActivation}
      sessionId={sidePanelKind === "chat" ? activeTabId : null}
    />
  ) : null;
  // Chat-session-bound dialogs (the permission/question asks, and any future
  // session-scoped prompt) may only mount while this session's Chat sub-tab is
  // actually on screen. Otherwise they render a full-screen Radix modal over a
  // view the user is not working in — blocking the whole app for a session they
  // cannot see. The pending ask stays in its per-session store slice, so an
  // unhidden ask re-opens on return; a locally hidden question stays hidden
  // until its transcript "Open question" action is used. The sidebar Bell badge
  // and attention chime cover the out-of-sight case. See lib/dialogScope.
  const sessionAskVisible =
    activeView !== "mobile" &&
    sessionAskSurfaceVisible({
      activeView,
      focusedKind,
      activeSubTab: activeSessionTab?.activeSubTab,
    });

  // The active session's chat surface — the element the ask dialogs are confined
  // to, so a permission/question prompt covers THIS session's chat pane and
  // nothing else: the project list, the sub-tab bar and every other session stay
  // visible and clickable. Captured with a callback ref (not useRef) because
  // `.current` is null during the first render, so a ref would leave the portal
  // unresolvable until something else re-rendered this component.
  const [chatSurfaceEl, setChatSurfaceEl] = useState<HTMLDivElement | null>(null);
  // Lazy display:none: keep visited tabs mounted (hidden) so scroll/virtualizer
  // state survives switches (instant CSS toggle), but avoid mounting all 40
  // panels eagerly on first load. Only tabs that have been visited once are
  // kept in the DOM — the rest return null until first activated.
  const visitedTabsRef = useRef<Set<string>>(new Set());
  if (activeSessionTab) {
    visitedTabsRef.current.add(`${activeSessionTab.projectPath ?? ""}:${activeSessionTab.id}:${activeSessionTab.activeSubTab}`);
  }
  // Same lazy display:none policy for editor panes: a tab mounts once it has
  // been the visible active tab for its project, then stays mounted (hidden)
  // so its viewer/Monaco state survives tab AND project switches. The gate
  // matters because pane rendering iterates ALL projects' tabs now — without
  // it an app reload would eagerly spin up Monaco/pdf.js for every restored
  // tab in every project. A never-visited tab has no in-memory state to lose;
  // it restores its page/scroll from `previewViewState` when first shown.
  const visitedEditorTabsRef = useRef<Set<string>>(new Set());
  if (visibleActiveEditorTabId) visitedEditorTabsRef.current.add(visibleActiveEditorTabId);


  // Refs to TerminalTabs instances so Ctrl/Cmd+T can open a new terminal.
  // Keyed by project path (terminal is project-scoped, not session-scoped,
  // so switching chat sessions never kills the pty).
  const terminalRefs = useRef<Map<string, TerminalTabsHandle>>(new Map());
  const chatInputRefs = useRef<Map<string, import("./components/Chat/ChatInput").ChatInputHandle>>(new Map());

  // A browser annotation (note + optional screenshot) is handed to the CHAT
  // COMPOSER, never sent: the user edits it before pressing Enter. The event
  // names the surface's state key (`tab:<browserTabId>` for a browser tab,
  // `side:chat:<sessionId>` for the side pane), so the owning chat is resolved
  // here. Live tab data sits in a ref and the listener is registered once, so
  // a streaming turn does not re-subscribe on every render.
  const annotationTargetsRef = useRef({ allChatTabs, activeTabId, allBrowserTabs });
  useEffect(() => {
    annotationTargetsRef.current = { allChatTabs, activeTabId, allBrowserTabs };
  }, [allChatTabs, activeTabId, allBrowserTabs]);
  useEffect(() => {
    // The sender reads `detail.accepted` to decide whether to close its popover.
    // Routing (and the no-cross-project rule) lives in resolveAnnotationTarget.
    const onAnnotation = (event: Event) => {
      const detail = (event as CustomEvent<BrowserAnnotationDetail>).detail;
      if (!detail || typeof detail.stateKey !== "string" || typeof detail.text !== "string") return;
      const { allChatTabs: chatTabs, activeTabId: activeId, allBrowserTabs: browserTabs } = annotationTargetsRef.current;
      const targetId = resolveAnnotationTarget({
        stateKey: detail.stateKey,
        activeTabId: activeId,
        chatTabs,
        browserTabs,
        hasComposer: (id) => chatInputRefs.current.has(id),
      });
      if (!targetId) return;
      chatInputRefs.current.get(targetId)?.addAnnotation({
        text: detail.text,
        image: detail.image,
        imageName: detail.imageName,
      });
      detail.accepted = true;
    };
    window.addEventListener(BROWSER_ANNOTATION_EVENT, onAnnotation);
    return () => window.removeEventListener(BROWSER_ANNOTATION_EVENT, onAnnotation);
  }, []);

  return (
    // `app-viewport` (index.css) — 100dvh, not 100vh: on a phone the large
    // viewport pushed the StatusBar, the speech toolbar and the bottom of the
    // composer below the visible screen.
    <div className="app-viewport flex flex-col bg-background">
      <AppBridge onNewTab={openBackgroundBrowserTab} />
      <OfflineBanner isOffline={offlineStatus.isOffline || projectState.offline} lastSynced={offlineStatus.lastSynced} />
      <AttentionSoundBridge
        tabs={attentionTabs}
        activeTabId={activeTabId}
        activeProjectPath={activeProjectPath}
        chatVisible={chatVisible}
      />

      {/* Main content area */}
      <div className="flex flex-1 overflow-hidden">
        {/* Left sidebar - project roots */}
        <div className={showSidebar ? "contents" : "hidden"}>
          <ProjectSidebar
            isOpen={sidebarOpen}
            onToggle={() => setSidebarOpen(!sidebarOpen)}
            width={sidebarOpen && !isMobile ? sidebar.width : undefined}
            isMobile={isMobile}
            onOpenDashboard={openPulse}
          />
        </div>

        {/* Sidebar resize handle — desktop only: the mobile sidebar is a fixed
            overlay, so an inline handle would be a dead 1px divider at x=0. */}
        {showSidebar && sidebarOpen && !isMobile && (
          <div
            ref={sidebar.handleRef}
            role="separator"
            aria-orientation="vertical"
            aria-valuemin={sidebar.minWidth}
            aria-valuemax={sidebar.maxWidth}
            aria-valuenow={sidebar.width}
            tabIndex={0}
            className="w-1 flex-shrink-0 cursor-col-resize bg-transparent hover:bg-primary/40 active:bg-primary/60 transition-colors"
            onPointerDown={sidebar.onPointerDown}
            onDoubleClick={sidebar.resetToDefault}
            onKeyDown={(e) => {
              const step = e.shiftKey ? 50 : 10;
              if (e.key === "ArrowLeft") {
                e.preventDefault();
                sidebar.setWidth(sidebar.width - step);
              } else if (e.key === "ArrowRight") {
                e.preventDefault();
                sidebar.setWidth(sidebar.width + step);
              } else if (e.key === "Home") {
                e.preventDefault();
                sidebar.resetToDefault();
              }
            }}
          />
        )}

        {/* Center content */}
        <main
          className="flex flex-1 flex-col overflow-hidden"
          data-active-view={activeView}
          data-focused-kind={focusedKind}
        >
          <Tabs value={activeView} onValueChange={selectView} className="flex flex-col flex-1 overflow-hidden">
            <div className="flex items-center justify-between gap-2 border-b pr-2">
              <div className="flex-1 min-w-0">
                <TopTabs
                  activeTab={activeView}
                  onTabSelect={selectView}
                  onMenuToggle={isMobile ? () => setSidebarOpen((open) => !open) : undefined}
                  loadingStates={loadingStates}
                />
              </div>
{showHeaderButtons && (
              <>
                            <PulseBadge onClick={openPulse} />
              {/* Always visible (PulseBadge hides at zero counts). Global, like
                  Pulse: opening it is a plain switch, not a toggle. */}
              <ModelsButton onClick={openModels} />
              {/* Desktop only: the shell signal has no meaning in a browser
                  tab, and it is inert there anyway. Rendered beside the badge
                  because both drive `openPulse`. */}
              {!isMobile && (
                <PulseShellSignal
                  onOpen={openPulse}
                  // False in a plain browser, where there is no window to raise.
                  onFocus={() => focusDesktopWindow()}
                />
              )}
              <ProfileSwitcher />
              </>
              )}
            </div>

              {/* The unified tab bar must live outside both the terminal container and the
                  chat content wrapper: each of those is hidden when the other kind is focused,
                  so a bar nested in either would vanish with it. It also sits above the
                  content+side-panel row so its width never depends on the per-tab side
                  browser panel: with the bar inside the center column, switching to a tab
                  whose side panel is open/closed/wider re-wrapped every pill. */}
              {activeView === "sessions" && (
                <div className={showSessionTabs ? "p-1" : "hidden"}>
                  <UnifiedTabBar
                    focusedKind={focusedKind}
                    onFocusKindChange={setFocusedKind}
                    // The side pane is desktop-only (shouldRenderSidePane gates
                    // on isMobile), so its toggle is hidden on phones — the
                    // browser lives in the tab strip's browser pills / "New
                    // browser tab" button there. It is passed INTO the bar's
                    // action row (not rendered beside the bar) so it stays
                    // aligned with the other buttons when the pill column
                    // wraps: the bar is top-aligned, so a sibling centered
                    // against its full height drifted down by half the extra
                    // wrapped rows.
                    trailingAction={
                      !isMobile ? (
                        <div className="flex shrink-0 items-center">
                          <button
                            type="button"
                            aria-label="Toggle browser panel"
                            disabled={focusedKind === "browser" || !sideStateKey || !sidePaneVisible}
                            title={sidePaneVisible ? "Toggle browser panel" : "Browser panel is available on the chat sub-tab"}
                            onClick={() => {
                              if (!sideStateKey || activeBrowseHost === null) return;
                              if (browserOpen) {
                                browserActions.close(sideStateKey, activeBrowseHost);
                              } else {
                                browserActions.open(sideStateKey);
                              }
                            }}
                            className="mx-1 flex shrink-0 items-center rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground transition-colors border border-border disabled:opacity-40"
                          >
                            🌐
                          </button>
                          <button
                            type="button"
                            aria-label="Toggle phone preview"
                            aria-pressed={mobilePaneOpen}
                            title="Toggle phone preview"
                            onClick={() => setMobilePaneOpen((open) => !open)}
                            className="mx-1 flex shrink-0 items-center rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground transition-colors border border-border"
                          >
                            <Smartphone className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      ) : undefined
                    }
                  />
                </div>
              )}
            <div className="flex flex-1 min-h-0">
            <div
              className="flex-1 min-w-0 overflow-hidden flex flex-col pb-2"
              style={readerActive ? { width: readerChatPane.width, flex: "none" } : undefined}
            >
              {/* Terminal is project-scoped and must stay mounted even when not visible. It lives inside the Tabs root
                  so TopTabs (which uses TabsList/TabsTrigger) keeps its Radix context, but outside the non-terminal
                  content region so switching away never unmounts the WebSocket/pty. Visibility is toggled via CSS only. */}
              {(() => {
                const terminalFocused = activeView === "sessions" && focusedKind === "terminal";
                return (
                  <div className={terminalFocused ? "flex flex-1 overflow-hidden m-0 flex-col" : "hidden"}>
                    <div className="relative flex-1 min-h-0 overflow-hidden">
                      {projectState.projectsStatus !== "ready" ? (
                        terminalFocused && (
                          <div data-testid="terminal-project-metadata-status" className="p-4 text-sm text-muted-foreground">
                            Project metadata is unavailable; terminals are paused until it loads successfully.
                          </div>
                        )
                      ) : (
                        terminalProjectPaths.map((pp) => {
                          const metadata = getTrustedTerminalProject(projectState.projects, pp);
                          return (
                            <div
                              key={`${pp}:terminal`}
                              className={
                                pp === activeProjectPath ? "absolute inset-0" : "absolute inset-0 hidden"
                              }
                            >
                              {metadata.known ? (
                                <ErrorBoundary scope={`terminal:${pp}`}>
                                  <TerminalTabs
                                    ref={(handle) => {
                                      if (handle) terminalRefs.current.set(pp, handle);
                                      else terminalRefs.current.delete(pp);
                                    }}
                                    active={pp === activeProjectPath && terminalFocused}
                                    projectPath={pp}
                                    host={metadata.host}
                                  />
                                </ErrorBoundary>
                              ) : (
                                <div
                                  data-testid="terminal-project-unavailable"
                                  data-project-path={pp}
                                  className="p-4 text-sm text-muted-foreground"
                                >
                                  Project metadata is no longer available; this terminal was not opened locally.
                                </div>
                              )}
                            </div>
                          );
                        })
                      )}
                    </div>
                  </div>
                );
              })()}

              <div className={activeView === "sessions" && focusedKind === "terminal" ? "hidden" : "flex flex-1 overflow-hidden flex-col"}>
                <ErrorBoundary resetKey={activeProjectPath ?? "none"} scope={`project:${activeProjectPath ?? ""}`} fallback={(err, reset) => (
                  <div className="flex h-full w-full items-center justify-center p-4">
                    <div className="text-center max-w-md">
                      <h2 className="text-lg font-semibold mb-2">This project failed to render</h2>
                      <p className="text-muted-foreground text-sm mb-4 break-words">{err?.message ?? "Unknown error"}</p>
                      <button type="button" className="rounded-md border border-border px-3 py-1.5 text-sm hover:bg-muted" onClick={reset}>Retry</button>
                    </div>
                  </div>
                )}>
              <TabsContent value="files" forceMount className="flex-1 overflow-hidden m-0 flex" aria-busy={filesBusy}>
                <div className="relative flex min-h-0 flex-1 overflow-hidden">
                {/* Mobile: the file tree is an overlay drawer, so a backdrop
                    sits behind it (tap to dismiss). The desktop split keeps
                    the tree in flow, where a backdrop would be wrong. */}
                {isMobile && !treePaneCollapsed && (
                  <div
                    data-testid="file-tree-backdrop"
                    aria-hidden="true"
                    onClick={() => setMobileTreeOpen(false)}
                    className="absolute inset-0 z-20 bg-black/50"
                  />
                )}
                <div
                  data-testid="file-tree-pane"
                  aria-hidden={isMobile && treePaneCollapsed ? true : undefined}
                  inert={isMobile && treePaneCollapsed}
                  className={cn(
                    "shrink-0 h-full overflow-hidden border-r border-border",
                    isMobile
                      ? cn(
                          "absolute inset-y-0 left-0 z-30 w-72 max-w-[85vw] bg-card shadow-xl transition-transform duration-200",
                          treePaneCollapsed && "-translate-x-full",
                        )
                      : "relative transition-[width] duration-100",
                  )}
                  style={isMobile ? undefined : { width: treePaneCollapsed ? 0 : fileTreePane.width }}
                >
                  <div
                    className="absolute inset-0"
                    style={isMobile ? undefined : { width: fileTreePane.width }}
                  >
                    <FileTree
                      onOpenFile={openTreeFile}
                      onOpenVeloHistory={openTreeVeloHistory}
                      onRequestOpenOutsideProject={() => requestOpenOutsideProject()}
                      projectPath={projectState.activeProject?.path}
                      projectHost={projectState.activeProject?.host}
                      includedPaths={contextFileEntries.filter((e) => (e.projectRoot ?? "") === (projectState.activeProject?.path ?? "")).map((e) => e.path)}
                      loadingKey={filesLoadingKey}
                      onLoadingEvent={handleTabLoadingEvent}
                      revealRequest={treeRevealRequest}
                      onStartTerminalHere={(folderPath) => {
                        const proj = projectState.activeProject;
                        if (!proj) return;
                        setFocusedKind("terminal");
                        openTerminal(proj.path, proj.host, folderPath);
                      }}
                      onStartChatHere={(folderPath) => {
                        // The new chat starts in `folderPath` (sent as active_cwd
                        // on create). The checkout stays the project's own, unless
                        // the active chat is on a linked worktree that contains the
                        // folder: then the new chat stays on that worktree. The
                        // project path is passed explicitly so a worktree is never
                        // inherited from the active tab by accident.
                        const proj = projectState.activeProject;
                        if (!proj) return;
                        const activeWorktree = activeSessionTab?.worktreePath;
                        const checkoutRoot =
                          activeWorktree && isPathWithin(folderPath, activeWorktree)
                            ? activeWorktree
                            : proj.path;
                        openNewSessionTab(
                          true,
                          proj.path,
                          checkoutRoot,
                          chatFolderFor(folderPath, checkoutRoot),
                        );
                        setFocusedKind("chat");
                        setActiveView("sessions");
                      }}
                    />
                    <CloudFileTree
                      projectPath={projectState.activeProject?.path}
                      projectHost={projectState.activeProject?.host}
                      onOpenFile={({ connectorId, path, project, host }) => {
                        void openFileAndShow(`cloud://${connectorId}/${path}`, project, undefined, undefined, false, host);
                      }}
                    />
                  </div>
                  <TabLoadingOverlay
                    active={filesLoading?.phase === "initial"}
                    label="Loading Files"
                    error={filesLoading?.phase === "error" ? filesLoading.error : undefined}
                    onRetry={filesLoading?.retry}
                  />
                </div>
                {!treePaneCollapsed && !isMobile && (
                  <div
                    ref={fileTreePane.handleRef}
                    onPointerDown={fileTreePane.onPointerDown}
                    onDoubleClick={fileTreePane.resetToDefault}
                    className="w-1 shrink-0 cursor-col-resize hover:bg-accent active:bg-accent"
                  />
                )}
                <button
                  onClick={toggleTreePane}
                  title={treePaneCollapsed ? "Show file tree" : "Hide file tree"}
                  className="shrink-0 self-start mt-1 p-0.5 rounded hover:bg-muted text-muted-foreground hover:text-foreground"
                >
                  {treePaneCollapsed ? <PanelLeft className="w-3.5 h-3.5" /> : <PanelLeftClose className="w-3.5 h-3.5" />}
                </button>
                <div className="flex-1 min-w-0 flex flex-col overflow-hidden">
                  <EditorTabBar
                    editorTabs={editorTabBarItems}
                    activeEditorTabId={visibleActiveEditorTabId}
                    onSelectTab={setActiveEditorTabId}
                    onCloseTab={requestCloseTab}
                    onToggleInclude={toggleIncludeInContext}
                    onRevealInTree={revealPathInTree}
                  />
                  <div className="relative flex-1 overflow-hidden">
                    {visibleEditorTabs.length === 0 && (
                      <div className="absolute inset-0 flex items-center justify-center text-sm text-muted-foreground">
                        No file open
                      </div>
                    )}
                    {/* Each open tab mounts once it has been viewed, then stays
                        mounted (hidden) — so a viewer keeps its page/zoom/scroll
                        and Monaco its cursor/undo across tab AND project
                        switches. Tabs from other projects are kept too (hidden),
                        which is what makes a switch back instant and
                        state-preserving; the `visitedEditorTabsRef` gate avoids
                        eagerly mounting every restored tab on first load.

                        Memory tradeoff (accepted): because nothing unmounts, a
                        visited tab's parsed document / Monaco model stays
                        resident for the app's lifetime. The big per-page canvas
                        cost is NOT retained — `active` tells viewers when their
                        pane is hidden and PdfViewer releases its rasterized
                        window (rebuilt on show) while MediaViewer pauses
                        playback. The parsed pdf.js document and the blob copy
                        are deliberately kept (re-parsing on every switch-back
                        would be slow); that residual is bounded by the number
                        of PDF tabs actually opened. */}
                    {editorTabs.map((et) => {
                      if (!visitedEditorTabsRef.current.has(et.id) && et.id !== visibleActiveEditorTabId) return null;
                      return (
                        <div
                          key={et.id}
                          data-editor-pane={et.id}
                          className={et.id === visibleActiveEditorTabId ? "absolute inset-0" : "absolute inset-0 hidden"}
                        >
                          {isVeloHistoryTab(et) ? (
                            <VeloHistoryTab
                              path={et.path}
                              projectRoot={et.projectRoot}
                              projectHost={et.projectHost}
                              hasUnsavedEditor={editorTabs.some(
                                (t) =>
                                  t.id !== et.id &&
                                  !isVeloHistoryTab(t) &&
                                  t.isDirty &&
                                  sameEditorFile(t, et),
                              )}
                              onRestored={handleVeloRestored}
                            />
                          ) : (
                          <FileTabContent
                            path={et.path}
                            projectRoot={et.projectRoot}
                            projectHost={et.projectHost}
                            persistKey={et.id}
                            content={et.content}
                            isBinary={et.isBinary}
                            active={et.id === visibleActiveEditorTabId}
                            onChange={(value) => handleEditorChange(et.id, value)}
                            onOpenFile={openFileAndShow}
                            readOnly={false}
                            session={visibleEditorTabIds.has(et.id) ? activeTabId ?? undefined : undefined}
                            diffVersion={et.diffVersion}
                            onSelectionChange={handleSelectionChange}
                            externalChange={et.externalChange}
                            onReloadFromDisk={() => reloadTabFromDisk(et.id)}
                            onDismissExternalChange={() => dismissExternalChange(et.id)}
                            onForceSave={() => forceSaveEditorTab(et.id)}
                            // Header Save button (touch devices have no Cmd/Ctrl+S).
                            // saveEditorTab sets its own conflict banner / dialog
                            // error and rethrows; surface the rest as a toast so a
                            // failed tap is never silent.
                            dirty={et.isDirty}
                            onSave={() => {
                              void saveEditorTab(et.id).catch((err) => reportActionError(err, "Save file"));
                            }}
                            tabId={et.id}
                            onDirtyChange={(dirty) => setTabDirty(et.id, dirty)}
                            registerExcelSaveHandler={(tabId: string, saveFn: () => Promise<boolean>) => {
                              const reg = registerExcelSaveHandler;
                              reg(tabId, saveFn);
                            }}
                            unregisterExcelSaveHandler={(tabId: string) => {
                              const unreg = unregisterExcelSaveHandler;
                              unreg(tabId);
                            }}
                          />
                          )}
                        </div>
                      );
                    })}
                  </div>
                </div>
                </div>
              </TabsContent>

              <TabsContent value="git" forceMount className="flex-1 overflow-hidden m-0" aria-busy={gitBusy}>
                <div className="relative h-full">
                  <GitPanel
                    onOpenFile={openFileAndShow}
                    projectPath={projectState.activeProject?.path}
                    projectHost={projectState.activeProject?.host}
                    active={activeView === "git"}
                    loadingKey={gitLoadingKey}
                    onLoadingEvent={handleTabLoadingEvent}
                    onOpenWorktree={(path) => openProjectPath(path, activeProjectHost, activeProjectPort)}
                  />
                  <TabLoadingOverlay
                    active={gitLoading?.phase === "initial"}
                    label="Loading Git"
                    error={gitLoading?.phase === "error" ? gitLoading.error : undefined}
                    onRetry={gitLoading?.retry}
                  />
                </div>
              </TabsContent>
              <TabsContent value="cron" forceMount className="flex-1 overflow-hidden m-0" aria-busy={cronBusy}>
                <div className="relative h-full">
                  <CronPanel
                    project={activeProjectPath}
                    host={activeProjectHost}
                    active={activeView === "cron"}
                    loadingKey={cronLoadingKey}
                    onLoadingEvent={handleTabLoadingEvent}
                  />
                  <TabLoadingOverlay
                    active={cronLoading?.phase === "initial"}
                    label="Loading Cron"
                    error={cronLoading?.phase === "error" ? cronLoading.error : undefined}
                    onRetry={cronLoading?.retry}
                  />
                </div>
              </TabsContent>
              <TabsContent value="assets" forceMount className="flex-1 overflow-hidden m-0" aria-busy={assetsBusy}>
                <div className="relative h-full">
                  <AssetsPanel
                    loadingKey={assetsLoadingKey}
                    onLoadingEvent={handleTabLoadingEvent}
                    projectHost={projectState.activeProject?.host}
                  />
                  <TabLoadingOverlay
                    active={assetsLoading?.phase === "initial"}
                    label="Loading Assets"
                    error={assetsLoading?.phase === "error" ? assetsLoading.error : undefined}
                    onRetry={assetsLoading?.retry}
                  />
                </div>
              </TabsContent>
              {/* Project-level published artifacts. The list is scoped to the
                  active project client-side (the owner endpoint is not
                  project-filtered); Publish opens the same dialog as /publish. */}
              <TabsContent value="artifacts" forceMount className="flex-1 overflow-hidden m-0">
                <div className="h-full overflow-auto p-3">
                  <ArtifactList
                    projectPath={projectState.activeProject?.path}
                    host={projectState.activeProject?.host}
                    limit={50}
                    active={activeView === "artifacts"}
                    refreshKey={artifactRefreshKey}
                    onUnpublish={(a) =>
                      setArtifactAction({ kind: "unpublish", artifact: a })
                    }
                    onDelete={(a) =>
                      setArtifactAction({ kind: "delete", artifact: a })
                    }
                    onPublish={(a) =>
                      setPublishTarget({
                        artifactId: a?.id,
                        projectPath: a?.project_path || projectState.activeProject?.path || "",
                        host: a?.project_host || projectState.activeProject?.host,
                      })
                    }
                  />
                </div>
              </TabsContent>
              {/* Project-level DB connector (beside Assets). Its surface is keyed
                  by project so an environment-backed connection resolves against
                  this project's .env, and a project switch drops the old grant.
                  With no active project there is nothing to resolve against, so
                  the panel is not mounted (it would only offer an unlock that
                  the server must refuse). */}
              <TabsContent value="db" forceMount className="flex-1 overflow-hidden m-0">
                {dbVisitedProjects[dbProjectKey] &&
                  (projectState.activeProject ? (
                    <DBPanel
                      key={dbProjectKey}
                      projectPath={projectState.activeProject.path}
                      projectHost={projectState.activeProject.host}
                      onClose={() => selectView("sessions")}
                    />
                  ) : (
                    <div className="flex h-full items-center justify-center p-4 text-xs text-muted-foreground">
                      Select a project to use the database connector.
                    </div>
                  ))}
              </TabsContent>
              <TabsContent value="settings" forceMount className="relative flex-1 min-h-0 overflow-hidden m-0">
                <SettingsPanel />
              </TabsContent>

              {/* Pulse — the cross-project live-sessions dashboard. Global, not
                  per-project, so it renders no matter which project is active.
                  PulseJumpProvider supplies the "leave the dashboard" transition,
                  because activeView lives here and the cards need to drive it.

                  A card click means "open this session", so exitPulse lands on
                  the chat surface — NOT on `previousViewRef`, which is the
                  pre-dashboard view and belongs to the Cmd+J toggle alone.
                  Restoring it put the user on Files/Git in the target project
                  with the chat tab invisibly opened behind it, and then saved
                  that foreign view against the target project. */}
              {activeView === "pulse" && (
                <div className="relative flex-1 min-h-0 overflow-hidden flex">
                  <PulseJumpProvider
                    exitPulse={(targetPath) => {
                      leavePulseFor(targetPath);
                      setFocusedKind("chat");
                    }}
                  >
                    <PulseView />
                  </PulseJumpProvider>
                </div>
              )}

              {/* Models — the app-wide local model hub (catalog, library,
                  downloads). Global like Pulse: never persisted per project. */}
              {activeView === "models" && (
                <div className="relative flex-1 min-h-0 overflow-hidden flex">
                  <ModelsView />
                </div>
              )}

              {/* Mobile — global Android phone mirroring view. Never persisted
                  per project, like Pulse and Models. */}
              {activeView === "mobile" && (
                <div className="relative flex-1 min-h-0 overflow-hidden flex">
                  <MobilePanel />
                </div>
              )}

              <TabsContent value="sessions" forceMount className="flex-1 overflow-hidden m-0">
                <div className="relative flex flex-col h-full">
                  <div className={focusedKind === "chat" ? "flex flex-col flex-1 min-h-0" : "hidden"}>
                  <div className={showSubTabs ? "contents" : "hidden"}>
                    <SessionSubTabs loadingStates={loadingStates} />
                  </div>
                  <div className="relative flex-1 min-h-0 overflow-hidden">
                    {tabs.length === 0 && (
                      <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 text-muted-foreground">
                        <p className="text-sm">No open sessions for this project</p>
                        <button
                          onClick={() => openNewSessionTab(false)}
                          className="inline-flex items-center gap-1.5 rounded-md border border-border px-3 py-1.5 text-sm text-foreground hover:bg-muted hover:text-foreground transition-colors"
                        >
                          <Plus className="w-3.5 h-3.5" />
                          New session
                        </button>
                      </div>
                   )}
                    {allChatTabs.map((tab) => {
                      const isActive = tab.projectPath === projectState.activeProject?.path && tab.id === activeTabId && tab.activeSubTab === "chat";
                      const key = `${tab.projectPath ?? ""}:${tab.id}:chat`;
                      if (!visitedTabsRef.current.has(key) && !isActive) return null;
                      const readerHere = isActive && readerActive;
                      return (
                        <div
                          key={key}
                          className={isActive ? "absolute inset-0 flex flex-col" : "absolute inset-0 hidden"}
                        >
                          {/* Remote (SSH/WSL) server version mismatch for the
                              active chat tab's project. One instance only.
                              Deliberately a SIBLING of the row that holds the
                              ask's container, not a child of it: this banner is interactive (expand,
                              Update -> confirm), and covering it would make the
                              one piece of session chrome a pending ask can act
                              on unreachable. Same flex column as before — the
                              wrapper's children are the banner (auto) plus this
                              `flex-1 min-h-0` column, whose own children keep
                              their original `flex-1` / auto sizing. */}
                          {isActive && <RemoteVersionBanner host={projectState.activeProject?.host} />}
                          <div className="flex min-h-0 flex-1 flex-row">
                            {/* Only the ACTIVE chat tab is a container: the others
                                are `hidden`, so portalling into one would render an
                                invisible dialog. React detaches this ref with null
                                when the active tab changes. */}
                            <div
                              ref={isActive ? setChatSurfaceEl : undefined}
                              data-testid="chat-ask-surface"
                              className="relative flex min-h-0 min-w-0 flex-1 flex-col"
                              style={readerHere ? { width: readerChatPane.width, flex: "none" } : undefined}
                            >
                              <ErrorBoundary scope={`chat-surface:${tab.projectPath ?? ""}:${tab.id}`}>
                              {readerHere && (
                                <ReaderChatHeader
                                  onToggleSidebar={() => setSidebarOpen((open) => !open)}
                                  onExit={() => {
                                    if (sideStateKey) browserActions.setReader(sideStateKey, false);
                                  }}
                                />
                              )}
                              {/* No overflow class: the composer must stay in the
                                  flow, and the tab pane's overflow-hidden wrapper
                                  clips whatever does not fit. ChatPanel's
                                  transcript scroller is the one vertical scroller.
                                  The transcript slot is `flex-[1_1_10rem] min-h-0`:
                                  grow to fill the column, but with a 10rem BASIS,
                                  so it carries shrink weight. A basis-0 transcript
                                  gets no share of a squeeze and is left with
                                  whatever the panels did not take (blank messages).
                                  When the column is over-full the transcript and the
                                  panel BODIES shrink in proportion to their basis;
                                  the composer (min-content) and the panel headers
                                  (`shrink-0`) never give way. No viewport media
                                  query: the proportion does the work at every height. */}
                              <div
                                data-testid="chat-transcript-slot"
                                className={`relative flex-[1_1_10rem] min-h-0${centerChat ? " mx-auto w-full max-w-3xl" : ""}`}
                              >
                                <ErrorBoundary scope={`chat:${tab.projectPath ?? ""}:${tab.id}`}>
                                  <OwnerChatPanel
                                    sessionId={tab.id}
                                    host={resolveSessionHost(projectState, tab.id)}
                                    onContinueInterrupted={stableHandleContinueInterrupted}
                                  />
                                </ErrorBoundary>
                              </div>
                              <PlanPanel
                                sessionId={tab.id}
                                host={resolveSessionHost(projectState, tab.id)}
                                onOpenRun={(runId) => openAgentDetail(tab.id, runId)}
                              />
                              <AgentPreview onOpenDetail={(runId) => openAgentDetail(tab.id, runId)} />
                              {isActive && (
                                <BtwPanel
                                  sessionId={tab.id}
                                  host={resolveSessionHost(projectState, tab.id)}
                                />
                              )}
                              <div className={centerChat ? "mx-auto w-full max-w-3xl shrink-0" : "contents"}>
                              <ChatInput
                                ref={(handle) => {
                                  if (handle) chatInputRefs.current.set(tab.id, handle);
                                  else chatInputRefs.current.delete(tab.id);
                                }}
                                projectPath={tab.projectPath}
                                onSlashCommand={stableHandleCommand}
                                activeEditorContext={
                                  effectiveActiveEditorContext && (effectiveActiveEditorContext.projectRoot ?? "") === (tab.projectPath ?? "") ? effectiveActiveEditorContext : null
                                }
                                contextFilePaths={contextFilePathsByProject[tab.projectPath ?? ""] ?? EMPTY_STRING_ARRAY}
                                previewContext={
                                  previewContext && (previewContext.projectRoot ?? "") === (tab.projectPath ?? "") ? previewContext : null
                                }
                                onClearPreviewContext={handleClearPreviewContext}
                                sessionTabId={tab.id}
                                onSessionCreated={stableHandleSessionCreated}
                                isOffline={offlineStatus.isOffline}
                              />
                              </div>
                                                          </ErrorBoundary>
</div>
                          </div>
                        </div>
                      );
                    })}
                    {allChatTabs.map((tab) => {
                      const isActive = tab.projectPath === projectState.activeProject?.path && tab.id === activeTabId && tab.activeSubTab === "agents";
                      const key = `${tab.projectPath ?? ""}:${tab.id}:agents`;
                      if (!visitedTabsRef.current.has(key) && !isActive) return null;
                      return (
                        <div key={key} className={isActive ? "absolute inset-0" : "absolute inset-0 hidden"}>
                          <AgentsPanel sessionId={tab.id} selectedRunId={selectedAgentRunId} onSelectRun={setSelectedAgentRunId} />
                        </div>
                      );
                    })}
                    {allChatTabs.map((tab) => {
                      const isActive = tab.projectPath === projectState.activeProject?.path && tab.id === activeTabId && tab.activeSubTab === "changes";
                      const key = `${tab.projectPath ?? ""}:${tab.id}:changes`;
                      const changesLoadingKey = tabLoadKey(
                        resolveSessionHost(projectState, tab.id),
                        tab.projectPath,
                        `${tab.id}:changes`,
                      );
                      const changesLoading = loadingStates.get(changesLoadingKey);
                      const changesBusy = changesLoading?.phase === "initial" || changesLoading?.phase === "refresh";
                      if (!visitedTabsRef.current.has(key) && !isActive) return null;
                      return (
                        <div
                          key={key}
                          className={isActive ? "absolute inset-0" : "absolute inset-0 hidden"}
                          aria-busy={changesBusy || undefined}
                        >
                          <div className="relative h-full">
                            <ChangesPanel
                              session={tab.id}
                              host={resolveSessionHost(projectState, tab.id)}
                              active={isActive}
                              projectRoot={tab.projectPath}
                              onOpenFile={(path, projectRoot) => openFileAndShow(path, projectRoot, undefined, undefined, false, resolveSessionHost(projectState, tab.id))}
                              loadingKey={changesLoadingKey}
                              onLoadingEvent={handleTabLoadingEvent}
                            />
                            <TabLoadingOverlay
                              active={changesLoading?.phase === "initial"}
                              label="Loading Changes"
                              error={changesLoading?.phase === "error" ? changesLoading.error : undefined}
                              onRetry={changesLoading?.retry}
                            />
                          </div>
                        </div>
                      );
                    })}
                    {allChatTabs.map((tab) => {
                      const isActive = tab.projectPath === projectState.activeProject?.path && tab.id === activeTabId && tab.activeSubTab === "logs";
                      const key = `${tab.projectPath ?? ""}:${tab.id}:logs`;
                      if (!visitedTabsRef.current.has(key) && !isActive) return null;
                      return (
                        <div key={key} className={isActive ? "absolute inset-0" : "absolute inset-0 hidden"}>
                          <LogPanel active={isActive} sessionId={tab.id} host={resolveSessionHost(projectState, tab.id)} />
                        </div>
                      );
                    })}
                    {allChatTabs.map((tab) => {
                      const isActive = tab.projectPath === projectState.activeProject?.path && tab.id === activeTabId && tab.activeSubTab === "status";
                      const key = `${tab.projectPath ?? ""}:${tab.id}:status`;
                      if (!visitedTabsRef.current.has(key) && !isActive) return null;
                      return (
                        <div key={key} className={isActive ? "absolute inset-0" : "absolute inset-0 hidden"}>
                          <StatusPanel onClose={() => projectDispatch({ type: "SET_TAB_SUB_TAB", id: tab.id, subTab: "chat" })} />
                        </div>
                      );
                    })}
                    {allChatTabs.map((tab) => {
                      const isActive = tab.projectPath === projectState.activeProject?.path && tab.id === activeTabId && tab.activeSubTab === "uml";
                      const key = `${tab.projectPath ?? ""}:${tab.id}:uml`;
                      if (!visitedTabsRef.current.has(key) && !isActive) return null;
                      return (
                        <div key={key} className={isActive ? "absolute inset-0" : "absolute inset-0 hidden"}>
                          <Suspense fallback={<div className="grid h-full place-items-center text-xs text-[#8b98a9]">Loading UML…</div>}>
                            <UmlPanel
                              sessionId={tab.id}
                              projectRoot={tab.projectPath}
                              host={resolveSessionHost(projectState, tab.id)}
                              embedded={false}
                            />
                          </Suspense>
                        </div>
                      );
                    })}
                    {allChatTabs.map((tab) => {
                      const isActive = tab.projectPath === projectState.activeProject?.path && tab.id === activeTabId && tab.activeSubTab === "preview";
                      const key = `${tab.projectPath ?? ""}:${tab.id}:preview`;
                      if (!tab.previewOpen) return null;
                      // The preview activation is consumed by this full-width
                      // preview tab so the file opens in-session instead of jumping
                      // to the Files tab. On mobile there is no side pane, so
                      // both chat links and AI `preview_open` activations open
                      // here. On desktop the preview tab only consumes chat-link
                      // activations; AI `preview_open` keeps opening in the
                      // side pane (PreviewHost shares the same nonce).
                      const takesActivation =
                        tab.id === activeTabId && (isMobile || previewRequest?.source === "chat");
                      return (
                        <div key={key} className={isActive ? "absolute inset-0" : "absolute inset-0 hidden"}>
                          <PreviewTabPage
                            projectRoot={tab.projectPath}
                            projectHost={projectState.projects.find((p) => p.path === tab.projectPath)?.host}
                            request={takesActivation ? previewRequest : null}
                            nonce={takesActivation ? previewNonce : 0}
                            onConsumeActivation={takesActivation ? consumePreviewActivation : undefined}
                            onOpenInEditor={openFileAndShow}
                          />
                        </div>
                      );
                    })}
                  </div>
                  </div>
                  <div
                    className={
                      activeView === "sessions" && focusedKind === "browser"
                        ? "absolute inset-0"
                        : "absolute inset-0 invisible pointer-events-none"
                    }
                  >
                    {allBrowserTabs.map(({ projectPath, tab }) => {
                      const stateKey = `tab:${tab.id}` as StateKey;
                      if (!activatedBrowserKeys.has(stateKey)) return null;
                      const isActive = activeView === "sessions" && focusedKind === "browser" &&
                        projectPath === activeProjectPath && tab.id === activeBrowserId;
                      return (
                        <div
                          key={stateKey}
                          data-testid={`browser-surface-${tab.id}`}
                          className={isActive ? "absolute inset-0" : "absolute inset-0 invisible pointer-events-none"}
                        >
                          <BrowserPanel
                            stateKey={stateKey}
                            mode="full"
                            active={isActive}
                            host={hostForProject(projectState.projects, projectPath)}
                            projectPath={projectPath}
                          />
                        </div>
                      );
                    })}
                  </div>
                </div>
              </TabsContent>
                </ErrorBoundary>
              </div>
            </div>

          {/* Side browser panel — resizable/collapsible, accompanies the focused
              chat/terminal session (never the full-width browser tab). Its live
              page state lives in browserStore under the side: stateKey.
              Collapse keeps the surface mounted (BrowserPanel suppresses the
              iframe while `collapsed`, so the browse grant/session survives);
              close deletes the state and revokes the server session. */}
          {sideStateKey && browserOpen && sidePaneVisible && (
            <>
              {sideTabState?.collapsed ? (
                <button
                  type="button"
                  onClick={() => browserActions.setCollapsed(sideStateKey, false)}
                  title="Show browser panel"
                  aria-label="Show browser panel"
                  className="flex shrink-0 items-center justify-center self-stretch w-7 border-l border-border text-muted-foreground hover:bg-muted hover:text-foreground transition-colors"
                >
                  <PanelRight className="w-4 h-4" />
                </button>
              ) : (
                <>
                  {!readerActive && (
                    <div
                      ref={browserPane.handleRef}
                      role="separator"
                      aria-orientation="vertical"
                      aria-valuemin={browserPane.minWidth}
                      aria-valuemax={browserPane.maxWidth}
                      aria-valuenow={browserPane.width}
                      aria-label="Resize browser panel"
                      tabIndex={0}
                      className="w-1 flex-shrink-0 cursor-col-resize bg-transparent hover:bg-primary/40 active:bg-primary/60 transition-colors"
                      onPointerDown={browserPane.onPointerDown}
                      onDoubleClick={browserPane.resetToDefault}
                      onKeyDown={(e) => {
                        const step = e.shiftKey ? 50 : 10;
                        // Right-docked pane: moving the handle left grows it.
                        if (e.key === "ArrowLeft") {
                          e.preventDefault();
                          browserPane.setWidth(browserPane.width + step);
                        } else if (e.key === "ArrowRight") {
                          e.preventDefault();
                          browserPane.setWidth(browserPane.width - step);
                        } else if (e.key === "Home") {
                          e.preventDefault();
                          browserPane.resetToDefault();
                        }
                      }}
                    />
                  )}
                  <div
                    style={readerActive ? undefined : { width: browserPane.width }}
                    className={
                      readerActive
                        ? "order-first flex min-h-0 min-w-0 flex-1 flex-col pb-2"
                        : "flex-shrink-0 h-full min-h-0 flex flex-col border-l border-border"
                    }
                  >
                    {!readerActive && (
                      <div className="flex shrink-0 items-center justify-between h-8 pl-3 pr-1.5 border-b border-border">
                        <span className="min-w-0 truncate text-xs font-medium text-muted-foreground">Browser / Preview</span>
                        <div className="flex shrink-0 items-center gap-0.5">
                          <button
                            type="button"
                            onClick={() => browserActions.setReader(sideStateKey, true)}
                            title="Focus preview (reader mode)"
                            aria-label="Focus preview (reader mode)"
                            className="p-1 rounded hover:bg-muted text-muted-foreground hover:text-foreground transition-colors"
                          >
                            <Maximize2 className="w-3.5 h-3.5" />
                          </button>
                          <button
                            type="button"
                            onClick={() => browserActions.setCollapsed(sideStateKey, true)}
                            title="Collapse browser panel"
                            aria-label="Collapse browser panel"
                            className="p-1 rounded hover:bg-muted text-muted-foreground hover:text-foreground transition-colors"
                          >
                            <PanelRightClose className="w-3.5 h-3.5" />
                          </button>
                          <button
                            type="button"
                            onClick={() => {
                              if (activeBrowseHost === null) return;
                              browserActions.close(sideStateKey, activeBrowseHost);
                            }}
                            title="Close browser panel"
                            aria-label="Close browser panel"
                            className="p-1 rounded hover:bg-muted text-muted-foreground hover:text-foreground transition-colors"
                          >
                            <X className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </div>
                    )}
                    <div className="flex-1 min-h-0">
                      {sidePreviewHost}
                    </div>
                  </div>
                  {readerActive && (
                    <div
                      ref={readerChatPane.handleRef}
                      role="separator"
                      aria-orientation="vertical"
                      aria-valuemin={readerChatPane.minWidth}
                      aria-valuemax={readerChatPane.maxWidth}
                      aria-valuenow={readerChatPane.width}
                      aria-label="Resize chat panel"
                      tabIndex={0}
                      className="order-first w-1 flex-shrink-0 cursor-col-resize bg-transparent hover:bg-primary/40 active:bg-primary/60 transition-colors"
                      onPointerDown={readerChatPane.onPointerDown}
                      onDoubleClick={readerChatPane.resetToDefault}
                      onKeyDown={(e) => {
                        const step = e.shiftKey ? 50 : 10;
                        // Right-docked chat: moving the handle left grows it.
                        if (e.key === "ArrowLeft") {
                          e.preventDefault();
                          readerChatPane.setWidth(readerChatPane.width + step);
                        } else if (e.key === "ArrowRight") {
                          e.preventDefault();
                          readerChatPane.setWidth(readerChatPane.width - step);
                        } else if (e.key === "Home") {
                          e.preventDefault();
                          readerChatPane.resetToDefault();
                        }
                      }}
                    />
                  )}
                </>
              )}
            </>
          )}
          {/* Phone preview beside the chat. Never mounted with the full Mobile
              view (activeView === "mobile"): one viewer per device. */}
          {!isMobile && mobilePaneOpen && activeView === "sessions" && (
            <MobileSidePane onClose={() => setMobilePaneOpen(false)} />
          )}
            </div>
          </Tabs>

          {/* Status bar — only on chat sub-tab; hidden when terminal is focused */}
          {showStatusBar && activeView === "sessions" && activeSessionTab?.activeSubTab === "chat" && focusedKind === "chat" && (
            <StatusBar
              onCoworkToggle={() => setCoworkOpen(!coworkOpen)}
              onStatusClick={() => {
                setActiveView("sessions");
                if (activeTabId) {
                  projectDispatch({ type: "SET_TAB_SUB_TAB", id: activeTabId, subTab: "status" });
                } else {
                  const newId = openNewSessionTab(true);
                  if (newId) {
                    projectDispatch({ type: "SET_TAB_SUB_TAB", id: newId, subTab: "status" });
                  }
                }
              }}
            />
          )}
        </main>

        {/* Right sidebar - cowork panel. Only mounted on the chat sub-tab
            (shouldRenderCoworkSidebar) and only while open, so terminal and every
            other view get the full width. */}
        {shouldRenderCoworkSidebar({
          activeView,
          activeSubTab: activeSessionTab?.activeSubTab,
          focusedKind,
        }) && coworkOpen && showCowork && (
          // On mobile CoworkSidebar renders itself as a `fixed` right overlay,
          // so the wrapper must NOT reserve its desktop width — a `w-72`
          // flex-shrink-0 box would still eat 288px of the flex row and squeeze
          // the session tab list to zero width.
          <div className={isMobile ? "" : "w-72 flex-shrink-0 flex flex-col min-h-0 self-stretch overflow-hidden"}>
            <CoworkSidebar
              isOpen={coworkOpen}
              onClose={() => setCoworkOpen(false)}
              activeAgent="build"
              onModelClick={openModelDialog}
              isMobile={isMobile}
            />
          </div>
        )}
      </div>

      {/* Dialogs */}
      <SessionDialog />
      <ShareDialog />
      {publishTarget && (
        <ArtifactPublishDialog
          open
          artifactId={publishTarget.artifactId}
          projectPath={publishTarget.projectPath}
          host={publishTarget.host}
          onOpenChange={(open) => {
            if (!open) setPublishTarget(null);
          }}
          onPublish={(payload) =>
            publishArtifact(
              publishTarget.artifactId,
              payload,
              publishTarget.host,
              publishTarget.projectPath,
            )
          }
        />
      )}
      <ConfirmDialog
        open={artifactAction !== null}
        title={
          artifactAction?.kind === "delete"
            ? "Delete artifact?"
            : "Unpublish artifact?"
        }
        description={
          artifactAction?.kind === "delete"
            ? `Delete ${artifactAction?.artifact?.name || artifactAction?.artifact?.id} permanently? Its files are removed and the link stops working.`
            : `Unpublish ${artifactAction?.artifact?.name || artifactAction?.artifact?.id}? The link stops working until you publish again.`
        }
        confirmLabel={
          artifactAction?.kind === "delete" ? "Delete artifact" : "Unpublish"
        }
        pendingLabel={
          artifactAction?.kind === "delete" ? "Deleting…" : "Unpublishing…"
        }
        onConfirm={runArtifactAction}
        onCancel={() => setArtifactAction(null)}
      />
      <CommandPalette
        open={cmdOpen}
        onClose={() => setCmdOpen(false)}
        onExecute={handleCommand}
      />
      <ModelDialogHost
        ref={modelDialogRef}
        sessionId={activeTabId ?? undefined}
        host={activeSessionHost}
      />
      <IntentSkillsDialog open={intentSkillsOpen} onOpenChange={setIntentSkillsOpen} />

      {/* Permission Dialog — only while this session's Chat sub-tab is on
          screen, so an ask never blocks a view the user is not working in. The
          surface gate AND the container are both required: off-view this panel
          is `display:none` (ui/tabs.tsx `data-[state=inactive]:hidden`), so
          confining alone would render an invisible dialog with no signal. */}
      {pendingPermission &&
        hiddenPermissionRequestId !== pendingPermission.request_id &&
        sessionAskVisible &&
        chatSurfaceEl && (
        <PermissionDialog
          open={true}
          container={chatSurfaceEl}
          tool={pendingPermission.tool}
          command={pendingPermission.command}
          args={pendingPermission.args}
          rule={pendingPermission.rule}
          summary={pendingPermission.summary}
          denyReason={pendingPermission.deny_reason}
          modelUnavailable={pendingPermission.model_unavailable}
          scope={pendingPermission.scope}
          prefix={pendingPermission.prefix}
          prefixCandidates={pendingPermission.prefix_candidates}
          outOfScopePath={pendingPermission.out_of_scope_path}
          alwaysRuleAvailable={pendingPermission.always_rule_available}
          untrustedContent={pendingPermission.untrusted_content}
          untrustedSource={pendingPermission.untrusted_source}
          untrustedSummary={pendingPermission.untrusted_summary}
          untrustedScores={pendingPermission.untrusted_scores}
          untrustedFailure={pendingPermission.untrusted_failure}
          agentName={pendingPermission.agent_name}
          needsPassword={pendingPermission.needs_password}
          elevationCommand={pendingPermission.elevation_command}
          context={askContext}
          sessionId={activeTabId ?? undefined}
          host={activeSessionHost}
          requestId={pendingPermission.request_id}
          onDecide={resolvePermission}
          onOpenFile={openInterpreterScript}
          onHide={hidePermission}
        />
      )}

      {/* Question Dialog (agent `question` tool prompt) — same surface gate as
          the permission dialog above, plus the request-scoped local hide. */}
      {pendingQuestion &&
        pendingQuestion.questions[0]?.kind !== "ui" &&
        hiddenQuestionRequestId !== pendingQuestion.request_id &&
        sessionAskVisible &&
        chatSurfaceEl && (
        <QuestionDialog
          key={pendingQuestion.request_id}
          open={true}
          container={chatSurfaceEl}
          requestId={pendingQuestion.request_id}
          questions={pendingQuestion.questions}
          onSubmit={submitQuestionAnswers}
          onHide={hideQuestion}
          onCancel={cancelQuestion}
          context={askContext}
        />
      )}
      {pendingQuestion &&
        pendingQuestion.questions[0]?.kind === "ui" &&
        hiddenQuestionRequestId !== pendingQuestion.request_id &&
        sessionAskVisible &&
        chatSurfaceEl && (
        <GenUIAskDialog
          key={pendingQuestion.request_id}
          open={true}
          container={chatSurfaceEl}
          requestId={pendingQuestion.request_id}
          question={pendingQuestion.questions[0]}
          onSubmit={submitQuestionAnswers}
          onHide={hideQuestion}
          onCancel={cancelQuestion}
          context={askContext}
        />
      )}

      <RemoteFileLoads />
      <FilePicker
        open={filePickerOpen}
        onClose={closeFilePicker}
        onOpenFile={openFileAndShow}
        onOpenFolder={(path, root) => revealPathInTree({ path, projectRoot: root, isDir: true })}
        onOpenOutsideProject={requestOpenOutsideProject}
        projectPath={projectState.activeProject?.path}
        projectHost={projectState.activeProject?.host}
        initialQuery={filePickerQuery}
      />
      <ConfirmCloseDialog
        path={pendingClose?.path ?? ""}
        open={pendingClose !== null}
        error={saveError}
        onSave={confirmSaveAndClose}
        onDiscard={confirmDiscardAndClose}
        onCancel={cancelClose}
      />
      <OpenPathDialog
        open={openPathDialogOpen}
        onOpenChange={setOpenPathDialogOpen}
        onSubmit={openPathOutsideProject}
        projectPath={projectState.activeProject?.path}
        projectHost={projectState.activeProject?.host}
        initialPath={openPathSeed}
      />
    </div>
  );
}

/**
 * Resolves the active chat session and its host for <SpeechProvider>.
 *
 * This has to be its own component rendered INSIDE <ProjectProvider>.
 * useProjectState() throws when called outside a provider, and App() is the
 * component that RENDERS that provider — so reading the store directly in App()
 * was outside its own provider and threw at mount, breaking every App-level
 * test. The provider sits below App() in this tree, so the read has to happen
 * in something below it too.
 */
function SpeechProviderInsideProject({ children }: { children: ReactNode }) {
  const activeTabId = useProjectSelector(selectActiveTabId);
  const tabs = useProjectSelector(selectActiveTabs);
  const host = useSessionHost(activeTabId ?? undefined);
  // Labelled for the speech toolbar: while a queued message plays, the bar says
  // which project and chat session it came from. Read here, at the bridge,
  // because the provider itself is rendered bare (no ProjectProvider) in its
  // own tests and must not reach for this store.
  const projectTitle = useProjectSelector((s) => s.activeProject?.name);
  const sessionTitle = tabs.find((tab) => tab.id === activeTabId)?.title;
  return (
    <SpeechProvider
      sessionId={activeTabId ?? undefined}
      host={host}
      projectTitle={projectTitle}
      sessionTitle={sessionTitle}
    >
      {children}
    </SpeechProvider>
  );
}

/** Resolve an editor tab path to a comparable absolute form for the same
 *  project (tree paths may be root-relative while picker/grant paths are
 *  absolute). Used only to match a history tab to its dirty file editor tab. */
function normalizedEditorPath(path: string | undefined, root: string | undefined): string {
  if (!path) return "";
  let out = path.replace(/\\/g, "/");
  if (root && !out.startsWith("/") && !/^[A-Za-z]:\//.test(out)) {
    out = `${root.replace(/\\/g, "/").replace(/\/+$/, "")}/${out.replace(/^\.\//, "")}`;
  }
  return out;
}

function sameEditorFile(
  a: { path?: string; projectRoot?: string; projectHost?: string },
  b: { path?: string; projectRoot?: string; projectHost?: string },
): boolean {
  if ((a.projectRoot ?? "") !== (b.projectRoot ?? "")) return false;
  if ((a.projectHost ?? "") !== (b.projectHost ?? "")) return false;
  return normalizedEditorPath(a.path, a.projectRoot) === normalizedEditorPath(b.path, b.projectRoot);
}

export default function App() {
  // Applies the server (terminal) theme to the CSS variables once on load.
  useTheme();

  // `!authToken()` alone only catches "no token at all" (a tab that never
  // had one). The realistic failure is the remote server restarting: the
  // cached token goes stale, every API call starts 401ing, but authToken()
  // still returns that (now-invalid) cached value. reportAuthFailure (in
  // client.ts) detects that 401 and calls this handler so the app can
  // switch to RemoteReconnect immediately instead of the user staring at a
  // silently broken app.
  const [remoteAuthFailed, setRemoteAuthFailed] = useState(false);
  useEffect(() => {
    if (!isRemoteSession()) return;
    setAuthFailureHandler(() => {
      eventBus.stop(); // stop retrying the stream with the now-dead token
      setRemoteAuthFailed(true);
    });
    return () => setAuthFailureHandler(null);
  }, []);

  if (isRemoteSession() && (!authToken() || remoteAuthFailed)) {
    return <RemoteReconnect />;
  }
	return (
	    <ErrorBoundary allowReload>
	      <ChatProvider>
        <PulseProvider>
	        <ProjectProvider>
	          <TerminalProvider>
	            <BrowserTabsProvider>
	              {/* sessionId + host: the speech-summary endpoint is session-scoped
	                  (it reuses that session's agent) and must be reached on the host
	                  that runs the session, so a remote project summarises remotely.
	                  Resolved by the bridge, which is inside <ProjectProvider>. */}
	              <SpeechProviderInsideProject>
	              <FrontendMemoryReporter />
	              <FrontendStallReporter />
              <StatusMetricsHydrator />
              <Routes>
                <Route path="/session/:id" element={<SessionPage />} />
	                <Route path="*" element={<HomeApp />} />
	              </Routes>
              <SpeechToolbar />
              {/* The Pulse assistant is a floating window at app level, so it is
                  available on every view. Mounted here, not inside PulseView. */}
              <PulseAssistantWindow />
              {/* Settings-action failures (sidebar toggles, model picks) are
                  otherwise only console.error'd. Root-mounted so it survives
                  the ModelDialog closing on pick. */}
              <ActionErrorToast />
	              </SpeechProviderInsideProject>
	            </BrowserTabsProvider>
          </TerminalProvider>
        </ProjectProvider>
        </PulseProvider>
      </ChatProvider>
    </ErrorBoundary>
  );
}
