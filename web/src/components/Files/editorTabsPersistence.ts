// Persists which editor tabs are open in the Files view, each tab's scroll
// position, and — for dirty tabs — the unsaved draft content, across page
// reloads. Clean content is always re-fetched from the server on restore;
// only edits that differ from the last-saved state are stored as drafts.

import { relativeToRoot } from "../../lib/outOfProjectFiles";

export type EditorTabKind = "velo-history";

export interface PersistedEditorTab {
  path: string;
  projectRoot?: string;
  /** Registered remote target (SSH/WSL) this tab was opened from. Must be
   *  persisted: without it a restored remote tab is re-fetched against the
   *  local server (correct path, wrong host) or collides with a local tab. */
  projectHost?: string;
  /** Chat-context opt-in. Absent in lists written before the default flipped;
   *  absent means excluded. */
  includeInContext?: boolean;
  /** Set for the read-only Velo version-history tab; absent for file tabs. */
  kind?: EditorTabKind;
}

/** The Velo history tab is a read-only view over another file's snapshots, not
 *  an editor buffer: it has no content, never saves or attaches to context. */
export function isVeloHistoryTab(tab: { kind?: string }): boolean {
  return tab.kind === "velo-history";
}

/** Host-qualified identity of the project an editor tab belongs to. Mirrors
 *  `projectSessionKey` in `stores/projectStore.tsx` (`${host}::${path}`); the
 *  two must stay in sync so a remote `(host, path)` and a local `path` with
 *  the same string never share editor state. */
export function editorTabProjectKey(tab: { projectRoot?: string; projectHost?: string }): string {
  const host = tab.projectHost ?? "";
  const root = tab.projectRoot ?? "";
  return host ? `${host}::${root}` : root;
}

/** Whether an opened tab is opted into the chat/LLM context. Only an explicit
 *  true counts: an absent value (a tab persisted before the default flipped)
 *  stays excluded. */
export function tabIncludedInContext(tab: { includeInContext?: boolean; kind?: string }): boolean {
  return tab.kind !== "velo-history" && tab.includeInContext === true;
}

/** The subset of editor tabs that belong to the active project. With no active
 *  project (boot, before the project list resolves) every tab is returned so
 *  persisted tabs aren't briefly hidden. */
/** A local cloud connector's tab has no project: its connector is global, so the
 *  tab stays visible under every project. A kakiit hub file carries the project
 *  it was opened from and filters like any project tab. */
function isLocalCloudTab(t: { path?: string; projectRoot?: string }): boolean {
  return !!t.path?.startsWith("cloud://") && !t.projectRoot;
}

export function visibleEditorTabs<T extends { path?: string; projectRoot?: string; projectHost?: string }>(
  tabs: T[],
  activeProject: { path?: string; host?: string } | null | undefined,
): T[] {
  if (!activeProject?.path) return tabs;
  const key = editorTabProjectKey({ projectRoot: activeProject.path, projectHost: activeProject.host });
  return tabs.filter((t) => isLocalCloudTab(t) || editorTabProjectKey(t) === key);
}

/** As `visibleEditorTabs`, plus tabs under a folder the user granted to the
 *  editor. A granted file's tab is rooted at the granted folder, so the project
 *  filter alone hides it and the Files tab shows "No file open". Grants carry
 *  no host, so the match is on the root only. */
export function visibleEditorTabsWithGrants<T extends { path?: string; projectRoot?: string; projectHost?: string }>(
  tabs: T[],
  activeProject: { path?: string; host?: string } | null | undefined,
  grantedRoots: ReadonlySet<string>,
): T[] {
  if (!activeProject?.path) return tabs;
  const key = editorTabProjectKey({ projectRoot: activeProject.path, projectHost: activeProject.host });
  // intentional: grants are server-global by design, so a granted root matches
  // tabs from any project or host that shares it.
  return tabs.filter((t) => isLocalCloudTab(t) || editorTabProjectKey(t) === key || grantedRoots.has(t.projectRoot ?? ""));
}

/** Whether a tab's include-in-chat checkbox is hidden. A tab of another project
 *  is hidden unless it sits under a granted folder: a granted tab is rooted at
 *  its granted folder, and its checkbox adds the absolute path to the active
 *  chat (see `bucketContextPaths`). No active project means nothing is hidden. */
export function contextToggleHidden(
  tab: { path?: string; projectRoot?: string; projectHost?: string; kind?: string },
  activeProject: { path?: string; host?: string } | null | undefined,
  grantedRoots: ReadonlySet<string>,
): boolean {
  if (tab.kind === "velo-history") return true;
  if (!activeProject?.path) return false;
  const activeKey = editorTabProjectKey({ projectRoot: activeProject.path, projectHost: activeProject.host });
  const granted = grantedRoots.has(tab.projectRoot ?? "");
  if (granted) return !isGrantedReferenceable(tab.projectRoot ?? "", tab.path ?? "");
  // A file opened from outside the active project needs no grant to open, so the
  // toggle is gated on the path itself: an image, or a path that would not parse
  // as one reference, is never sent.
  if (outsideReferenceBlocked(activeProject.path, tab.projectRoot || activeProject.path, tab.path ?? "")) return true;
  return editorTabProjectKey(tab) !== activeKey;
}

// Mirrors `imageExtensions` in internal/agent/images.go. The server embeds these
// into the request with no permission check, so a granted image must never be
// sent as an `@path` reference.
const IMAGE_EXTENSIONS = new Set([".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".tiff", ".ico"]);

function isImageFile(path: string): boolean {
  const dot = path.lastIndexOf(".");
  return dot >= 0 && IMAGE_EXTENSIONS.has(path.slice(dot).toLowerCase());
}

/** Whether `path`, read against `ownerRoot` (the tab's own root), lies outside
 *  `root` (the project the chat attaches it to). A home-relative "~/..." path is
 *  never provably inside a root, so it counts as outside. Fails closed: with no
 *  usable root, everything counts as outside. */
function isOutsideRoot(root: string, ownerRoot: string, path: string): boolean {
  if (path.startsWith("~")) return true;
  return relativeToRoot(absoluteGrantedPath(ownerRoot, path), root) === null;
}

/** Whether a reference to `path` from outside `root` must not reach the model.
 *  The server embeds @image references with no permission check, so an image
 *  outside the project is never sent, grant or not. Any other outside path must
 *  also parse as one `@path` token, or the chat parser could split it into
 *  extra references. Inside the project nothing is blocked here. */
function outsideReferenceBlocked(root: string, ownerRoot: string, path: string): boolean {
  if (!isOutsideRoot(root, ownerRoot, path)) return false;
  if (isImageFile(path)) return true;
  return /[\s@"'`]/.test(absoluteGrantedPath(ownerRoot, path));
}

// The `@path` reference is split on whitespace and `@` by the chat parser, so a
// granted path containing either could carry extra or different references into
// the message. Such files are not sent (shortcut: rejects names with spaces, quotes
// or `@`; upgrade to escaping once the server's reference parser is confirmed).
function isGrantedReferenceable(root: string, path: string): boolean {
  if (isImageFile(path)) return false;
  return !/[\s@"'`]/.test(absoluteGrantedPath(root, path));
}

/** Joins a granted tab's root-relative path onto its granted root. The result is
 *  the absolute path the LLM receives as an `@path` reference. */
function absoluteGrantedPath(root: string, path: string): string {
  if (path.startsWith("/") || /^[a-zA-Z]:[\\/]/.test(path) || path.startsWith("\\\\")) return path;
  if (root.endsWith("/") || root.endsWith("\\")) return `${root}${path}`;
  return `${root}/${path}`;
}

/** Opted-in context files bucketed by the project they are attached to. A tab's
 *  own root keeps its relative path (unchanged). A granted entry is also added to
 *  the active project's bucket as an absolute path, so the active chat session
 *  sees it as an `@path` reference. Each granted file is added once. */
export function bucketContextPaths(
  entries: ReadonlyArray<{ path: string; projectRoot?: string }>,
  activePath: string | undefined,
  grantedRoots: ReadonlySet<string>,
): Record<string, string[]> {
  const byProject: Record<string, string[]> = {};
  const push = (key: string, value: string) => {
    if (byProject[key]) byProject[key].push(value);
    else byProject[key] = [value];
  };
  const grantedAdded = new Set<string>();
  for (const e of entries) {
    const root = e.projectRoot ?? "";
    const granted = grantedRoots.has(root);
    if (granted && !isGrantedReferenceable(root, e.path)) continue;
    if (outsideReferenceBlocked(root, root, e.path)) continue;
    push(root, e.path);
    if (!activePath || root === activePath || !granted) continue;
    const absolute = absoluteGrantedPath(root, e.path);
    if (grantedAdded.has(absolute)) continue;
    grantedAdded.add(absolute);
    push(activePath, absolute);
  }
  return byProject;
}

/** The active tab id constrained to a visible set: the requested id when it is
 *  visible, else the most recently opened visible tab, else null. Prevents a
 *  hidden tab from another project from being "active" for save/close/context. */
export function resolveVisibleEditorTabId<T extends { id: string }>(
  visible: T[],
  activeId: string | null,
): string | null {
  if (activeId && visible.some((t) => t.id === activeId)) return activeId;
  return visible.length > 0 ? visible[visible.length - 1].id : null;
}

interface PersistedEditorTabsFile {
  version: 1;
  tabs: PersistedEditorTab[];
  activeId: string | null;
}

const TABS_KEY = "ocode.ui.editorTabs.v1";
const SCROLL_KEY_PREFIX = "ocode.editor.scroll.";
const DRAFT_KEY_PREFIX = "ocode.editor.draft.";

export function loadEditorTabs(): PersistedEditorTabsFile | null {
  try {
    const raw = window.localStorage.getItem(TABS_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as PersistedEditorTabsFile;
    if (!parsed || parsed.version !== 1 || !Array.isArray(parsed.tabs)) return null;
    return parsed;
  } catch (err) {
    console.error("Failed to load persisted editor tabs:", err);
    return null;
  }
}

/** Saves the open tab list and garbage-collects scroll positions and drafts
 *  for any tab id no longer open. */
export function saveEditorTabs(tabs: PersistedEditorTab[], activeId: string | null, liveIds: string[]) {
  try {
    window.localStorage.setItem(TABS_KEY, JSON.stringify({ version: 1, tabs, activeId } satisfies PersistedEditorTabsFile));
  } catch (err) {
    console.error("Failed to persist editor tabs:", err);
    return;
  }
  const live = new Set(liveIds);
  for (let i = window.localStorage.length - 1; i >= 0; i--) {
    const key = window.localStorage.key(i);
    if (!key) continue;
    const prefix = key.startsWith(SCROLL_KEY_PREFIX)
      ? SCROLL_KEY_PREFIX
      : key.startsWith(DRAFT_KEY_PREFIX)
        ? DRAFT_KEY_PREFIX
        : null;
    if (prefix && !live.has(key.slice(prefix.length))) window.localStorage.removeItem(key);
  }
}

export function loadEditorScroll(tabId: string): number {
  try {
    const raw = window.localStorage.getItem(SCROLL_KEY_PREFIX + tabId);
    if (!raw) return 0;
    const top = Number(raw);
    return Number.isFinite(top) && top > 0 ? top : 0;
  } catch (err) {
    console.error("Failed to load editor scroll position:", err);
    return 0;
  }
}

export function saveEditorScroll(tabId: string, scrollTop: number) {
  try {
    window.localStorage.setItem(SCROLL_KEY_PREFIX + tabId, String(scrollTop));
  } catch (err) {
    console.error("Failed to persist editor scroll position:", err);
  }
}

export interface EditorDraft {
  content: string;
  /** hashContent() of the on-disk content the draft was edited against, so a
   *  restore can tell "disk unchanged, just reapply" from "disk moved under
   *  the draft" without storing the full base text. */
  baseHash: string;
}

/** Cheap stable content fingerprint (djb2, base36). Collision risk is
 *  irrelevant here — a false "unchanged" only skips a conflict banner. */
export function hashContent(text: string): string {
  let h = 5381;
  for (let i = 0; i < text.length; i++) {
    h = ((h << 5) + h + text.charCodeAt(i)) | 0;
  }
  return (h >>> 0).toString(36);
}

/** Returns the unsaved draft for a tab, or null when none exists. */
export function loadEditorDraft(tabId: string): EditorDraft | null {
  try {
    const raw = window.localStorage.getItem(DRAFT_KEY_PREFIX + tabId);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as EditorDraft;
    if (!parsed || typeof parsed.content !== "string" || typeof parsed.baseHash !== "string") return null;
    return parsed;
  } catch (err) {
    console.error("Failed to load editor draft:", err);
    return null;
  }
}

/** Persists unsaved content. Returns false when the write failed (typically the
 *  localStorage quota on a very large file). The caller reports the failure to
 *  the user and blocks quit rather than silently dropping the draft. */
export function saveEditorDraft(tabId: string, draft: EditorDraft): boolean {
  try {
    window.localStorage.setItem(DRAFT_KEY_PREFIX + tabId, JSON.stringify(draft));
    return true;
  } catch (err) {
    console.error("Failed to persist editor draft:", err);
    return false;
  }
}

export function clearEditorDraft(tabId: string) {
  try {
    window.localStorage.removeItem(DRAFT_KEY_PREFIX + tabId);
  } catch (err) {
    console.error("Failed to clear editor draft:", err);
  }
}
