import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Archive,
  Check,
  ChevronRight,
  Clipboard,
  Columns2,
  Copy,
  Download,
  Eye,
  EyeOff,
  File,
  FilePlus2,
  Files,
  Folder,
  FolderOpen,
  FolderPlus,
  FolderSearch,
  GitCommit,
  History,
  Link2,
  MessageSquare,
  List,
  Loader2,
  Lock,
  Pencil,
  RefreshCw,
  Scissors,
  Search,
  Terminal,
  Trash2,
  Unlock,
  X,
} from "lucide-react";
import { api, apiPath, authHeaders, readSSEStream } from "@/api/client";
import { parseKeywords, matchesKeywords, scoreMatch } from "@/lib/keywordFilter";
import { pathSegmentCount } from "@/lib/filePathOrder";
import { dispatchOpenPreview, previewKindForPath } from "../../lib/previewKind";
import SecretActionDialog from "./SecretActionDialog";
import OpenFolderDialog from "./OpenFolderDialog";
import { loadFileTreeView, saveFileTreeView, type FileTreeViewMode } from "./fileTreeViewPersistence";
import { loadFileSearchFilters, saveFileSearchFilters } from "./fileSearchFiltersPersistence";
import { fileTreeRootKey, loadExpandedDirs, saveExpandedDirs } from "./fileTreeExpansionPersistence";
import { loadShowHiddenFiles, saveShowHiddenFiles, subscribeShowHiddenFiles, showHiddenFilesProjectKey } from "./showHiddenFilesPersistence";
import {
  ancestorDirs,
  hiddenTreeSegment,
  isAbsoluteTreePath,
  normalizeTreePath,
  sameTreeRoot,
  treeDirOf,
  treeRelativePath,
} from "./fileTreeReveal";
import { useKeyedLoad, type LoadingEventHandler } from "@/hooks/useKeyedLoad";
import { saveResponseAsFile } from "@/lib/saveBlob";
import { eventBus } from "@/lib/eventBus";
import { isMutatingTool, mutatedPathsFromToolCall } from "@/lib/previewLiveMutations";
import { treeRootQuery } from "./treeRootQuery";

// Suppress unused-import errors for in-progress secret/file-tree work (dirty
// working tree from parallel feature). The build is strict (`noUnusedLocals`).
void Lock;
void Unlock;

interface FileNode {
  name: string;
  path: string;
  is_dir: boolean;
  children?: FileNode[];
  git_status?: string;
}

interface FileTreeResponse {
  children: FileNode[];
  truncated: boolean;
  is_git_repo?: boolean;
}

interface FileSearchResult {
  path: string;
  line: number;
  text: string;
}

type SecretMode = "encrypt" | "decrypt";

// All actions the file-tree context menu can perform, shared by every node so
// the menu can act on either the right-clicked node or the whole multi-selection.
interface FileMenuActions {
  isGitRepo: boolean;
  selectedPaths: Set<string>;
  clipboard: { op: "copy" | "cut"; paths: string[] } | null;
  toggleSelect: (p: string) => void;
  rangeSelect: (paths: string[]) => void;
  deselectRange: (paths: string[]) => void;
  setSelection: (paths: string[]) => void;
  /** Remember the row the user last acted on (kind included): it decides the
   *  destination for the ⌘V shortcut and the node menu's Paste item. */
  setFocus: (node: { path: string; isDir: boolean }) => void;
  open: (p: string) => void;
  /** Open (or focus) the Velo version-history tab for a file. Defined only
   *  when the active root is the project and Velo is enabled for it. */
  openHistory?: (p: string) => void;
  /** Re-check whether the active project has Velo enabled (on menu open). */
  refreshVelo?: () => void;
  copyPath: (p: string) => void;
  /** Reveal a path in the OS-native file manager (server host). */
  reveal: (p: string) => void;
  /** Open a terminal rooted at this path. */
  startTerminalHere?: (p: string) => void;
  /** Open a new chat session tab rooted at this path. */
  startChatHere?: (p: string) => void;
  /** Human name of the server OS's file manager ("Finder"/"Explorer"/…),
   *  used to label the reveal menu item. */
  fileManager: string;
  /** False when the tree targets a remote host: reveal runs on the local
   *  server, so it must be hidden for remote projects. */
  canReveal: boolean;
  copy: (paths: string[]) => void;
  cut: (paths: string[]) => void;
  paste: (destDir: string) => void;
  /** Save the given project files to this machine, one browser download each. */
  download: (paths: string[]) => void;
  /** Bundle the given paths into one zip/tgz and save it. */
  downloadArchive: (paths: string[], format: "zip" | "tgz") => void;
  /** Write an archive of the paths into the project next to them. */
  compressArchive: (paths: string[], format: "zip" | "tgz") => void;
  remove: (paths: string[]) => void;
  rename: (path: string) => void;
  /** File row currently renamed inline (null when none). */
  renamingPath: string | null;
  beginInlineRename: (path: string) => void;
  commitInlineRename: (path: string, value: string) => void;
  cancelInlineRename: () => void;
  newFile: (dir: string) => void;
  newFolder: (dir: string) => void;
  duplicate: (paths: string[]) => void;
  secret: (path: string, name: string, isDir: boolean, mode: SecretMode) => void;
  gitStage: (paths: string[]) => void;
  gitUnstage: (paths: string[]) => void;
  gitDiscard: (paths: string[]) => void;
  gitStash: (paths: string[]) => void;
  gitCommit: (paths: string[]) => void;
}

interface FileTreeProps {
  onOpenFile: (path: string, projectRoot?: string, line?: number, query?: string) => void;
  /** Opens the read-only Velo version-history tab for a file (shown in the
   *  node context menu when the project has Velo enabled). */
  onOpenVeloHistory?: (path: string, projectRoot?: string) => void;
  /** Opens the "open a file outside the project" dialog. The dialog itself
   *  lives in App (one instance serves the Files tab AND chat file links),
   *  so the tree only asks for it. When omitted the affordance is hidden. */
  onRequestOpenOutsideProject?: () => void;
  projectPath?: string;
  /** Registered remote target (SSH/WSL) when this is a remote project;
   *  every tree/content/fs/git request carries it so the server routes the
   *  work to the remote host (same ?host= contract as the terminal). */
  projectHost?: string;
  /** Paths currently included in the chat/LLM context (opened editor tabs with includeInContext). Shown as a subtle indicator, separate from the bulk-selection checkbox. */
  onStartTerminalHere?: (path: string) => void;
  /** Open a new chat session tab rooted at this path. */
  onStartChatHere?: (path: string) => void;
  includedPaths?: string[];
  /** Stable host/project/tab key used by the shared tab loading store. */
  loadingKey?: string;
  onLoadingEvent?: LoadingEventHandler;
  /** "Show in file tree" from the editor/preview tab bar. A NEW object with a
   *  fresh `nonce` is what re-triggers a reveal of the same file. */
  revealRequest?: TreeRevealRequest | null;
}

/**
 * One "reveal this file in the tree" request. `path` is the editor tab's path
 * (absolute or root-relative), `root` its project root — the tree switches to
 * that root when it is one of the browsable roots, and says so when it is not.
 * `nonce` makes a repeat request for the SAME file a distinct event.
 */
export interface TreeRevealRequest {
  path: string;
  root?: string;
  nonce: number;
  /** The target is a folder: reveal it AND open it, so its contents show,
   *  not just its row. Set by the ctrl/cmd+p picker's folder results. */
  isDir?: boolean;
}

/** Transient highlight state for a row the reveal just brought into view. */
export interface RevealFlash {
  path: string;
  seq: number;
}

// How long the just-revealed row keeps its transient highlight.
const REVEAL_FLASH_MS = 1600;
// Backstop for a reveal whose target row never materializes (its parent node
// itself never appears). Generous, because a remote project's ancestors are
// fetched one SSH round trip at a time; it only fires where the tree could
// not resolve the request at all.
const REVEAL_TIMEOUT_MS = 15000;
/** How long the ⌘V keydown waits for the native `paste` event before falling
 *  back to the in-app clipboard. Same keystroke, so it must stay imperceptible. */
const PASTE_EVENT_FALLBACK_MS = 100;
/** Two paste deliveries inside this window are one user action. The desktop
 *  shell routes one ⌘V through its native Edit-menu role AND the key's default
 *  action (see TerminalPanel's DUPLICATE_PASTE_WINDOW_MS). */
const PASTE_DEDUPE_MS = 150;

const langIcons: Record<string, string> = {
  ts: "🔷",
  tsx: "⚛️",
  js: "🟨",
  jsx: "⚛️",
  go: "🐹",
  py: "🐍",
  rs: "🦀",
  json: "📋",
  md: "📝",
  css: "🎨",
  html: "🌐",
  yaml: "⚙️",
  toml: "⚙️",
};

// Tree responses keep paths relative to their selected root so they can be
// opened in the editor with the same projectRoot. Expansion requests are
// different: the server must receive the selected root as well, otherwise a
// relative child path is resolved against its default workDir.
export function treePathForRequest(projectRoot: string | undefined, nodePath: string): string {
  if (!projectRoot) return nodePath;
  const root = projectRoot.replace(/[\\/]+$/, "");
  const relative = nodePath.replace(/^[\\/]+/, "");
  if (!relative || relative === ".") return projectRoot;
  return `${root}/${relative}`;
}

/** Archive filename from the response's Content-Disposition header. The server
 *  owns the naming rule; only fall back to `archive.<ext>` when an
 *  intermediary stripped the header. */
export function archiveNameFromResponse(res: Response, format: "zip" | "tgz"): string {
  const cd = res.headers.get("Content-Disposition") ?? "";
  const star = /filename\*=UTF-8''([^;]+)/i.exec(cd);
  if (star) {
    try {
      return decodeURIComponent(star[1].trim());
    } catch {
      // intentionally not logged: malformed header falls back to the plain filename
    }
  }
  const plain = /filename="([^"]+)"/i.exec(cd);
  return plain ? plain[1] : `archive.${format}`;
}

function parentDir(p: string): string {
  // Both separators: a Windows project root arrives as C:\proj while the
  // tree joins relative children with "/", so a mixed path is normal.
  const i = Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\"));
  return i >= 0 ? p.slice(0, i) : p;
}

/**
 * The directory a "New file…" / "New folder…" menu item creates in. A focused
 * folder takes the new entry; a focused file creates it BESIDE itself, in its
 * parent.
 *
 * Node paths arrive in two shapes: the tree view passes a root-anchored path
 * (`treePathForRequest`), the columns (Miller) view a root-RELATIVE one. Join
 * the root FIRST in both cases, exactly like every other request path, so a
 * ROOT-LEVEL file's parent is the project root — `parentDir("Makefile")` is
 * "Makefile", which sent the request to "Makefile/newfile.txt" and failed with
 * a parent-that-is-not-a-directory error. Shared and exported so the rule can
 * be tested without driving the Radix menus.
 */
export function newEntryDir(
  projectRoot: string | undefined,
  nodePath: string,
  isDir: boolean,
): string {
  const abs = treePathForRequest(projectRoot, nodePath);
  return isDir ? abs : parentDir(abs);
}

/**
 * Where a paste should land. A focused folder is the destination, a focused
 * file pastes beside itself (its parent), and no focus — or a multi-selection,
 * which has no single "current folder" — falls back to the tree root.
 *
 * ONE rule for every entry point: the ⌘V shortcut, the node context menu, the
 * empty-area/root menus and the toolbar button. The toolbar and the root menus
 * are the explicit "paste to project root" override; they pass the root
 * directly instead of calling this. Shared and exported so the rule can be
 * tested without driving the Radix menus.
 */
export function pasteDestination(
  root: string,
  focus: { path: string; isDir: boolean } | null,
  selectionSize: number,
): string {
  if (!focus || selectionSize > 1) return root;
  const abs = treePathForRequest(root, focus.path);
  return focus.isDir ? abs : parentDir(abs);
}

/** Where a file dropped on the tree lands: a folder row takes it, a file row
 *  sends it beside itself (its parent), and anything else (empty space, the
 *  search results) lands in the browsed root. Reads the row markers the tree
 *  renders (`data-tree-path`, and `data-tree-dir` on folder rows). */
export function dropDestination(root: string, target: EventTarget | null): string {
  const row = target instanceof Element ? target.closest<HTMLElement>("[data-tree-path]") : null;
  if (!row?.dataset.treePath) return root;
  const abs = treePathForRequest(root, row.dataset.treePath);
  return row.hasAttribute("data-tree-dir") ? abs : parentDir(abs);
}

/** True when a paste or drop payload carries a directory entry. Browsers hand a
 *  copied or dropped folder over as a file-less entry they cannot read. */
export function transferHasFolder(data: DataTransfer): boolean {
  return Array.from(data.items ?? []).some((item) => {
    if (item.kind !== "file") return false;
    const entry = (
      item as DataTransferItem & {
        webkitGetAsEntry?: () => { isDirectory: boolean } | null;
      }
    ).webkitGetAsEntry?.();
    return !!entry && entry.isDirectory;
  });
}

/** Human label for a paste destination: the root-relative folder, or the
 *  project folder name when the destination IS the tree root. Used in the
 *  post-paste notice so the user can see where the items landed. */
export function pasteDestinationLabel(root: string, dest: string): string {
  // Compare on a normalized separator so a Windows root (`C:\proj`) still
  // matches the `/`-joined destination the tree builds.
  const norm = (p: string) => p.replace(/\\/g, "/").replace(/\/+$/, "");
  const base = norm(root);
  const target = norm(dest);
  if (!base || target === base) {
    const name = base.split("/").filter(Boolean).pop();
    return name ? `${name}/` : "project root";
  }
  if (target.startsWith(base + "/")) return `${target.slice(base.length + 1)}/`;
  return `${target}/`;
}

// Human name of the OS-native file manager for the "reveal" menu action. The
// server reports its own GOOS via GET /api/config/ocode/paths (platform), so
// the label matches the machine the reveal command actually runs on rather
// than the browser's platform. Falls back to a neutral label when unknown.
function fileManagerLabel(platform?: string): string {
  switch (platform) {
    case "darwin":
      return "Finder";
    case "windows":
      return "Explorer";
    case "linux":
      return "File Manager";
    default:
      return "File Manager";
  }
}

// Context-menu label for the reveal action: "Open in Finder" for a directory
// (the folder opens) vs "Show in Finder" for a file (it is selected inside its
// containing folder). Takes the OS-appropriate file-manager name.
function revealMenuLabel(isDir: boolean, fileManager: string): string {
  return `${isDir ? "Open" : "Show"} in ${fileManager}`;
}

// Parse the two git-status columns into coarse flags for menu visibility.
function gitFlags(status?: string): { staged: boolean; working: boolean; tracked: boolean } {
  if (!status) return { staged: false, working: false, tracked: true };
  const staged = status[0] !== " " && status[0] !== "?" && status[0] !== "U";
  const working = status[1] !== " " || status === "??";
  const tracked = status !== "??" && status[0] !== "?";
  return { staged, working, tracked };
}

function nodeMatchesKeywords(node: FileNode, keywords: string[]): boolean {
  return matchesKeywords(`${node.name} ${node.path}`, keywords);
}

function filterTreeNodes(nodes: FileNode[], keywords: string[]): FileNode[] {
  const out: FileNode[] = [];
  for (const n of nodes) {
    const childFiltered = n.children ? filterTreeNodes(n.children, keywords) : [];
    const selfMatch = nodeMatchesKeywords(n, keywords);
    if (selfMatch || childFiltered.length > 0) {
      out.push({
        ...n,
        children: childFiltered.length > 0 ? childFiltered : undefined,
      });
    }
  }
  // Sort by relevance score descending, then shortest path first. Siblings
  // share a depth, so the tiebreak is normally a no-op; it keeps the shared
  // shortest-path rule explicit for the filtered result set.
  if (keywords.length > 0) {
    out.sort((a, b) => {
      const scoreA = scoreMatch(`${a.name} ${a.path}`, keywords);
      const scoreB = scoreMatch(`${b.name} ${b.path}`, keywords);
      if (scoreA !== scoreB) return scoreB - scoreA;
      return pathSegmentCount(a.path) - pathSegmentCount(b.path);
    });
  }
  return out;
}

function countTreeNodes(nodes: FileNode[]): number {
  let c = 0;
  for (const n of nodes) {
    c += 1;
    if (n.children) c += countTreeNodes(n.children);
  }
  return c;
}

const RIPGREP_INSTALL_STEPS: ReadonlyArray<{ label: string; command: string }> = [
  { label: "Debian / Ubuntu", command: "sudo apt install ripgrep" },
  { label: "Fedora", command: "sudo dnf install ripgrep" },
  { label: "Arch", command: "sudo pacman -S ripgrep" },
  { label: "Alpine", command: "sudo apk add ripgrep" },
  { label: "macOS", command: "brew install ripgrep" },
];

// RipgrepMissingNotice replaces "No matching content" when the remote host has
// no rg: the search did not run, so an empty result would be a lie.
function RipgrepMissingNotice({ message }: { message: string }) {
  return (
    <div role="alert" className="px-4 py-6 text-xs space-y-3">
      <p className="text-amber-300">{message}</p>
      <p className="text-muted-foreground">Install ripgrep on that host, then search again:</p>
      <ul className="space-y-1.5">
        {RIPGREP_INSTALL_STEPS.map((step) => (
          <li key={step.label} className="flex flex-col">
            <span className="text-muted-foreground">{step.label}</span>
            <code className="font-mono text-[11px] text-foreground break-all">{step.command}</code>
          </li>
        ))}
      </ul>
      <p className="text-muted-foreground">On WSL, run the install command inside the distro.</p>
    </div>
  );
}

function FileIcon({ name, isDir, expanded }: { name: string; isDir: boolean; expanded: boolean }) {
  if (isDir) {
    return expanded ? (
      <FolderOpen className="w-4 h-4 text-amber-500 shrink-0" />
    ) : (
      <Folder className="w-4 h-4 text-amber-500 shrink-0" />
    );
  }
  const ext = name.split(".").pop()?.toLowerCase() || "";
  const icon = langIcons[ext];
  if (icon) {
    return <span className="w-4 h-4 text-[10px] shrink-0 leading-none">{icon}</span>;
  }
  return <File className="w-4 h-4 text-blue-400 shrink-0" />;
}

function GitBadge({ status }: { status: string }) {
  const map: Record<string, { label: string; cls: string }> = {
    M: { label: "M", cls: "bg-amber-500/20 text-amber-400 border-amber-500/30" },
    "?": { label: "N", cls: "bg-emerald-500/20 text-emerald-400 border-emerald-500/30" },
    A: { label: "A", cls: "bg-emerald-500/20 text-emerald-400 border-emerald-500/30" },
    D: { label: "D", cls: "bg-red-500/20 text-red-400 border-red-500/30" },
    R: { label: "R", cls: "bg-purple-500/20 text-purple-400 border-purple-500/30" },
  };
  const cfg = map[status] || { label: status, cls: "bg-accent text-accent-foreground border-border" };
  const title =
    status === "?"
      ? "Untracked (new)"
      : status === "M"
        ? "Modified"
        : status === "A"
          ? "Added"
          : status === "D"
            ? "Deleted"
            : status === "R"
              ? "Renamed"
              : status;
  return (
    <span
      title={title}
      className={`inline-flex items-center justify-center w-4 h-4 text-[9px] font-bold rounded border shrink-0 ${cfg.cls}`}
    >
      {cfg.label}
    </span>
  );
}

function highlightKeywords(text: string, keywords: string[]): React.ReactNode {
  if (keywords.length === 0) return text;
  const lower = text.toLowerCase();
  const ranges: [number, number][] = [];
  for (const kw of keywords) {
    const lk = kw.toLowerCase();
    let idx = 0;
    while (true) {
      const pos = lower.indexOf(lk, idx);
      if (pos === -1) break;
      ranges.push([pos, pos + lk.length]);
      idx = pos + lk.length;
    }
  }
  if (ranges.length === 0) return text;
  ranges.sort((a, b) => a[0] - b[0]);
  const merged: [number, number][] = [ranges[0]];
  for (let i = 1; i < ranges.length; i++) {
    const last = merged[merged.length - 1];
    const cur = ranges[i];
    if (cur[0] <= last[1]) last[1] = Math.max(last[1], cur[1]);
    else merged.push(cur);
  }
  const parts: React.ReactNode[] = [];
  let lastIdx = 0;
  for (const [s, e] of merged) {
    if (s > lastIdx) parts.push(text.slice(lastIdx, s));
    parts.push(
      <mark key={`${s}-${e}`} className="bg-yellow-500/30 text-yellow-200 rounded px-0.5">
        {text.slice(s, e)}
      </mark>,
    );
    lastIdx = e;
  }
  if (lastIdx < text.length) parts.push(text.slice(lastIdx));
  return <>{parts}</>;
}

interface TreeNodeProps {
  node: FileNode;
  depth: number;
  selectedPath: string | null;
  siblings: FileNode[];
  lastClickedPath: string | null;
  onPlainClick: (node: FileNode, e: React.MouseEvent) => void;
  projectRoot?: string;
  /** Registered remote target for this tree; routed into child-expansion
   *  requests so nested directories resolve on the remote host. */
  projectHost?: string;
  forceExpanded?: boolean;
  menu: FileMenuActions;
  includedPaths?: Set<string>;
  generation: number;
  showHiddenFiles: boolean;
  /** Persisted expansion state for the tree root; undefined disables it. */
  expandedPaths?: Set<string>;
  /** Reports a user (or auto-prune) expansion change so it can be persisted. */
  onToggleExpanded?: (path: string, expanded: boolean) => void;
  /** Root-relative path the tree is currently revealing, or null. The node whose
   *  path matches scrolls itself into view and reports back through onRevealed. */
  revealTarget?: string | null;
  /** The just-revealed row: its path (for the highlight) plus a sequence number,
   *  so revealing the SAME file again is a distinct state and re-runs the
   *  scroll/highlight instead of being a no-op on an unchanged value. */
  revealFlash?: RevealFlash | null;
  onRevealed?: (path: string) => void;
  /** The reveal target's parent directory loaded without it — the row can never
   *  render, so the tree reports the miss (naming the path) instead of waiting
   *  on a timeout. */
  onRevealMiss?: (path: string) => void;
}

function TreeNode({
  node,
  depth,
  selectedPath,
  siblings,
  lastClickedPath,
  onPlainClick,
  projectRoot,
  projectHost,
  forceExpanded,
  menu,
  includedPaths,
  generation,
  showHiddenFiles,
  expandedPaths,
  onToggleExpanded,
  revealTarget,
  revealFlash,
  onRevealed,
  onRevealMiss,
}: TreeNodeProps) {
  // Expansion keys, node paths and reveal paths all go through
  // normalizeTreePath so a Windows `src\app` node still matches a computed
  // `src/app` (the tree walk reports filepath.Rel, which uses `\` there).
  const nodePath = normalizeTreePath(node.path);
  const isRevealTarget = !!revealTarget && nodePath === revealTarget;
  const isRevealed = !!revealFlash && nodePath === revealFlash.path;
  const rowRef = useRef<HTMLDivElement | null>(null);
  const [expanded, setExpanded] = useState(
    () => !!forceExpanded || (expandedPaths?.has(nodePath) ?? false),
  );
  const [children, setChildren] = useState<FileNode[] | null>(node.children ?? null);
  const [loadingChildren, setLoadingChildren] = useState(false);
  const abortRef = useRef<AbortController | null>(null);

  // Restore/refresh expansion from the persisted set. Nodes are remounted when
  // the tree is rebuilt (project switch, reload), so seeding alone would miss
  // a set that arrives in a later commit; reacting to its identity keeps the
  // node in sync both ways (the parent set is updated on every toggle).
  useEffect(() => {
    if (forceExpanded || !expandedPaths) return;
    const next = expandedPaths.has(nodePath);
    if (!next) {
      // Mirror toggle(): a collapse must cancel an in-flight children fetch
      // so it cannot complete into a collapsed node with a stale spinner.
      abortRef.current?.abort();
      setLoadingChildren(false);
    }
    setExpanded(next);
  }, [expandedPaths, forceExpanded, nodePath]);

  useEffect(() => {
    if (forceExpanded) {
      setExpanded(true);
      if (node.children !== undefined) setChildren(node.children ?? []);
    }
  }, [forceExpanded, node.children]);

  // A parent-level refresh (e.g. after deleting/moving files elsewhere in the
  // tree) bumps `generation`. Invalidate this node's cached children so the
  // effect below refetches them — without unmounting the node, so its own
  // `expanded` state (and any deeper expanded descendants) survive the refresh.
  const seenGenerationRef = useRef(generation);
  useEffect(() => {
    if (seenGenerationRef.current === generation) return;
    seenGenerationRef.current = generation;
    if (forceExpanded || !node.is_dir) return;
    abortRef.current?.abort();
    setChildren(null);
  }, [generation, forceExpanded, node.is_dir]);

  useEffect(() => {
    if (!node.is_dir || forceExpanded) return;
    abortRef.current?.abort();
    setChildren(null);
  }, [showHiddenFiles, node.is_dir, forceExpanded]);

  useEffect(() => {
    if (!node.is_dir || !expanded || children !== null || forceExpanded) return;
    const controller = new AbortController();
    abortRef.current = controller;
    setLoadingChildren(true);
    (async () => {
      try {
        const isCloud = node.path.startsWith("cloud://");
        const res = await fetch(
          apiPath(
            isCloud
              ? `/api/cloud/browse?path=${encodeURIComponent(node.path)}`
              : `/api/files/tree?path=${encodeURIComponent(treePathForRequest(projectRoot, node.path))}&depth=1&show_hidden=${showHiddenFiles ? "1" : "0"}${projectHost ? `&host=${encodeURIComponent(projectHost)}` : ""}${treeRootQuery(projectRoot)}`,
          ),
          { headers: authHeaders(), signal: controller.signal },
        );
        if (!res.ok) {
          // A persisted expansion can outlive its directory (deleted or
          // renamed while another project was active). Collapse it and drop
          // the stale entry instead of surfacing an error.
          if (!controller.signal.aborted) {
            console.warn(
              `File tree: directory unavailable for ${node.path} (HTTP ${res.status}); collapsing`,
            );
            setExpanded(false);
            onToggleExpanded?.(node.path, false);
          }
          return;
        }
        if (isCloud) {
          const cdata: { entries?: Array<{ name: string; path: string; is_dir: boolean; size: number; mime_type: string }> } = await res.json();
          const cloudChildren: FileNode[] = (cdata.entries || []).map((e) => ({
            name: e.name,
            path: e.path,
            is_dir: e.is_dir,
            size: e.size,
            mime_type: e.mime_type,
          }));
          setChildren(cloudChildren);
        } else {
          const data: FileTreeResponse = await res.json();
          if (data.truncated) {
            console.warn(`File tree truncated under ${node.path}; not all entries were loaded`);
          }
          setChildren(data.children);
        }
      } catch (err) {
        if ((err as Error).name !== "AbortError") {
          console.error("File tree children error:", err);
        }
      } finally {
        if (!controller.signal.aborted) setLoadingChildren(false);
      }
    })();
    return () => controller.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [expanded, node.is_dir, node.path, children, showHiddenFiles, projectRoot, projectHost]);

  // Reveal (see FileTree's revealRequest effect): this node IS the row the
  // caller asked for, so report back — the tree turns that into the transient
  // highlight, and that highlight is what drives the scroll below.
  useEffect(() => {
    if (!isRevealTarget) return;
    onRevealed?.(nodePath);
  }, [isRevealTarget, onRevealed, nodePath]);

  // Bring the revealed row into view. Keyed on the flash rather than on
  // revealTarget, because the report above clears that immediately — and the
  // flash is what the user actually sees. The tree pane animating its width open
  // (`transition-[width]`) when the reveal un-collapses it is NOT a hazard here:
  // the pane's inner content keeps a fixed width, so the Radix viewport already
  // has real scrollable geometry in that same commit (verified in a real browser:
  // scrollTop advances to the centered row with no retry). jsdom has no layout
  // engine and no scrollIntoView at all, hence the optional call.
  useEffect(() => {
    if (!isRevealed) return;
    rowRef.current?.scrollIntoView?.({ block: "center", inline: "nearest" });
  }, [isRevealed, revealFlash?.seq]);

  // Miss: this node holds the target's directory but its children do not
  // contain it (deleted, renamed, or filtered out server-side). Reported from
  // the authoritative listing instead of waiting on a timeout, and only once
  // per target so a later reload cannot re-report a settled miss.
  const missReportedRef = useRef<string | null>(null);
  useEffect(() => {
    if (!revealTarget || children === null) return;
    if (nodePath !== treeDirOf(revealTarget)) return;
    if (missReportedRef.current === revealTarget) return;
    if (children.some((c) => normalizeTreePath(c.path) === revealTarget)) return;
    missReportedRef.current = revealTarget;
    onRevealMiss?.(revealTarget);
  }, [revealTarget, children, nodePath, onRevealMiss]);

  const toggle = () => {
    if (forceExpanded) return;
    const next = !expanded;
    if (!next) {
      abortRef.current?.abort();
      setLoadingChildren(false);
    }
    setExpanded(next);
    onToggleExpanded?.(node.path, next);
  };

  const requestPath = treePathForRequest(projectRoot, node.path);
  const selected = menu.selectedPaths.has(node.path);
  const flags = gitFlags(node.git_status);
  const isDir = node.is_dir;
  // Directories have no per-node git_status, but git add/reset/discard on a
  // directory operate on every file beneath it, so enable those actions for
  // folders unconditionally (within a repo).
  const stageEnabled = isDir || flags.working;
  const unstageEnabled = isDir || flags.staged;
  const discardEnabled = isDir || (flags.working && flags.tracked);

  // Effective targets for this menu: the whole selection when the node is part
  // of it, otherwise just this node (and the selection is narrowed to it so
  // the checkbox state matches what the actions will operate on).
  const effectivePaths = menu.selectedPaths.has(node.path)
    ? Array.from(menu.selectedPaths)
    : [node.path];

  const handleRowClick = (e: React.MouseEvent) => {
    if (isInlineRenameClick(e, node.path, isDir, menu.selectedPaths, selectedPath)) {
      menu.beginInlineRename(node.path);
      return;
    }
    menu.setFocus({ path: node.path, isDir: node.is_dir });
    if (e.shiftKey && lastClickedPath && siblings.some((s) => s.path === lastClickedPath)) {
      const idxA = siblings.findIndex((s) => s.path === lastClickedPath);
      const idxB = siblings.findIndex((s) => s.path === node.path);
      if (idxA >= 0 && idxB >= 0) {
        const [lo, hi] = idxA < idxB ? [idxA, idxB] : [idxB, idxA];
        const range = siblings.slice(lo, hi + 1).map((s) => s.path);
        // Shift-click selects the block, or clears it when both ends are
        // already selected — that is how a range gets deselected.
        if (menu.selectedPaths.has(lastClickedPath) && menu.selectedPaths.has(node.path)) {
          menu.deselectRange(range);
        } else {
          menu.rangeSelect(range);
        }
        return;
      }
    }
    if (e.metaKey || e.ctrlKey) {
      menu.toggleSelect(node.path);
      return;
    }
    onPlainClick(node, e);
  };

  const CheckBox = (
    <button
      type="button"
      aria-label={`${node.name} — ${selected ? "deselect" : "select"}`}
      onClick={(e) => {
        e.stopPropagation();
        menu.setFocus({ path: node.path, isDir: node.is_dir });
        menu.toggleSelect(node.path);
      }}
      className={`shrink-0 w-3.5 h-3.5 rounded-sm border flex items-center justify-center transition-colors ${
        selected ? "bg-primary border-primary text-primary-foreground" : "border-border hover:border-foreground/50"
      }`}
    >
      {selected && <Check className="w-3 h-3" />}
    </button>
  );

  const rowBase = `w-full justify-start h-7 px-2 text-xs gap-1.5 font-normal flex items-center text-left transition-colors ${
    forceExpanded ? "cursor-default" : ""
  }`;
  const rowState = selected
    ? "bg-accent text-accent-foreground"
    : selectedPath === node.path
      ? "bg-muted text-foreground"
      : "text-muted-foreground hover:bg-muted";

  const openMenu = () => {
    menu.refreshVelo?.();
    menu.setFocus({ path: node.path, isDir: node.is_dir });
    if (!menu.selectedPaths.has(node.path)) menu.setSelection([node.path]);
  };

  const dirItems = (
    <>
      {menu.isGitRepo && (
        <>
          <ContextMenuItem onSelect={() => menu.gitStage(effectivePaths)} disabled={!stageEnabled}>
            <GitCommit className="w-3.5 h-3.5 mr-2" /> Stage
          </ContextMenuItem>
          <ContextMenuItem onSelect={() => menu.gitUnstage(effectivePaths)} disabled={!unstageEnabled}>
            <GitCommit className="w-3.5 h-3.5 mr-2 opacity-60" /> Unstage
          </ContextMenuItem>
          <ContextMenuItem onSelect={() => menu.gitDiscard(effectivePaths)} disabled={!discardEnabled}>
            <GitCommit className="w-3.5 h-3.5 mr-2 opacity-60" /> Discard changes
          </ContextMenuItem>
          <ContextMenuSeparator />
          <ContextMenuItem onSelect={() => menu.gitStash(effectivePaths)}>
            <Archive className="w-3.5 h-3.5 mr-2" /> Stash…
          </ContextMenuItem>
          <ContextMenuItem onSelect={() => menu.gitCommit(effectivePaths)}>
            <GitCommit className="w-3.5 h-3.5 mr-2" /> Commit…
          </ContextMenuItem>
          <ContextMenuSeparator />
        </>
      )}
      <ContextMenuItem onSelect={() => menu.copy(effectivePaths)}>
        <Copy className="w-3.5 h-3.5 mr-2" /> Copy
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.cut(effectivePaths)}>
        <Scissors className="w-3.5 h-3.5 mr-2" /> Cut
      </ContextMenuItem>
      {menu.clipboard && (
        <ContextMenuItem onSelect={() => menu.paste(isDir ? requestPath : parentDir(requestPath))}>
          <Clipboard className="w-3.5 h-3.5 mr-2" /> Paste
        </ContextMenuItem>
      )}
      {!isDir && menu.openHistory && (
        <ContextMenuItem onSelect={() => menu.openHistory?.(node.path)}>
          <History className="w-3.5 h-3.5 mr-2" /> History
        </ContextMenuItem>
      )}
      <ContextMenuItem onSelect={() => menu.duplicate(effectivePaths)}>
        <Files className="w-3.5 h-3.5 mr-2" /> Duplicate
      </ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem onSelect={() => menu.newFile(newEntryDir(projectRoot, node.path, isDir))}>
        <FilePlus2 className="w-3.5 h-3.5 mr-2" /> New file…
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.newFolder(newEntryDir(projectRoot, node.path, isDir))}>
        <FolderPlus className="w-3.5 h-3.5 mr-2" /> New folder…
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.rename(node.path)}>
        <Pencil className="w-3.5 h-3.5 mr-2" /> Rename…
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.copyPath(effectivePaths.map((p) => treePathForRequest(projectRoot, p)).join("\n"))}>
        <Link2 className="w-3.5 h-3.5 mr-2" /> Copy path
      </ContextMenuItem>
      {isDir && menu.startTerminalHere && (
        <ContextMenuItem onSelect={() => menu.startTerminalHere?.(requestPath)}>
          <Terminal className="w-3.5 h-3.5 mr-2" /> Start terminal here
        </ContextMenuItem>
      )}
      {isDir && menu.startChatHere && (
        <ContextMenuItem onSelect={() => menu.startChatHere?.(requestPath)}>
          <MessageSquare className="w-3.5 h-3.5 mr-2" /> Start chat here
        </ContextMenuItem>
      )}
      {menu.canReveal && (
        <ContextMenuItem onSelect={() => menu.reveal(requestPath)}>
          <FolderSearch className="w-3.5 h-3.5 mr-2" /> {revealMenuLabel(isDir, menu.fileManager)}
        </ContextMenuItem>
      )}
      <ContextMenuItem
        onSelect={() =>
          isDir && effectivePaths.length === 1
            ? menu.downloadArchive(effectivePaths, "zip")
            : menu.download(effectivePaths)
        }
      >
        <Download className="w-3.5 h-3.5 mr-2" /> Download
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.downloadArchive(effectivePaths, "zip")}>
        <Archive className="w-3.5 h-3.5 mr-2" /> Download as ZIP
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.downloadArchive(effectivePaths, "tgz")}>
        <Archive className="w-3.5 h-3.5 mr-2" /> Download as TGZ
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.compressArchive(effectivePaths, "zip")}>
        <Archive className="w-3.5 h-3.5 mr-2" /> Compress as ZIP
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => menu.compressArchive(effectivePaths, "tgz")}>
        <Archive className="w-3.5 h-3.5 mr-2" /> Compress as TGZ
      </ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem onSelect={() => menu.remove(effectivePaths)} className="text-red-400 focus:text-red-300">
        <Trash2 className="w-3.5 h-3.5 mr-2" /> Delete
      </ContextMenuItem>
    </>
  );

  if (isDir) {
    return (
      <div>
        <ContextMenu onOpenChange={(open) => open && openMenu()}>
          <ContextMenuTrigger asChild>
            <div
              ref={rowRef}
              data-tree-path={nodePath}
              data-tree-dir=""
              data-revealed={isRevealed ? "" : undefined}
              className={`flex items-center gap-0.5 ${isRevealed ? "bg-amber-400/10 ring-1 ring-inset ring-amber-400/70" : ""}`}
              style={{ paddingLeft: `${depth * 12 + 4}px` }}
            >
              {CheckBox}
              <button
                className={`${rowBase} ${rowState} flex-1 min-w-0`}
                onClick={(e) => {
                  handleRowClick(e);
                  if (!e.defaultPrevented) toggle();
                }}
              >
                <ChevronRight
                  className={`w-3 h-3 shrink-0 text-muted-foreground transition-transform ${
                    expanded ? "rotate-90" : ""
                  }`}
                />
                <FileIcon name={node.name} isDir expanded={expanded} />
                <span className="truncate flex-1 min-w-0 text-left">{node.name}</span>
                {loadingChildren && (
                  <Loader2 className="w-3 h-3 shrink-0 text-muted-foreground animate-spin" />
                )}
              </button>
            </div>
          </ContextMenuTrigger>
          <ContextMenuContent>{dirItems}</ContextMenuContent>
        </ContextMenu>
        {expanded &&
          children?.map((child) => (
            <TreeNode
              key={child.path}
              node={child}
              siblings={children}
              showHiddenFiles={showHiddenFiles}
              depth={depth + 1}
              selectedPath={selectedPath}
              lastClickedPath={lastClickedPath}
              onPlainClick={onPlainClick}
              projectRoot={projectRoot}
              projectHost={projectHost}
              forceExpanded={forceExpanded}
              menu={menu}
              includedPaths={includedPaths}
              generation={generation}
              expandedPaths={expandedPaths}
              onToggleExpanded={onToggleExpanded}
              revealTarget={revealTarget}
              revealFlash={revealFlash}
              onRevealed={onRevealed}
              onRevealMiss={onRevealMiss}
            />
          ))}
      </div>
    );
  }

  const isIncluded = !isDir && !!includedPaths?.has(node.path);
  return (
    <ContextMenu onOpenChange={(open) => open && openMenu()}>
      <ContextMenuTrigger asChild>
        <div
          ref={rowRef}
          data-tree-path={nodePath}
          data-revealed={isRevealed ? "" : undefined}
          className={`flex items-center gap-0.5 ${isRevealed ? "bg-amber-400/10 ring-1 ring-inset ring-amber-400/70" : ""}`}
          style={{ paddingLeft: `${depth * 12 + 16}px` }}
        >
          {CheckBox}
          {menu.renamingPath === node.path ? (
            <div className={`${rowBase} ${rowState} flex-1 min-w-0`}>
              <FileIcon name={node.name} isDir={false} expanded={false} />
              <InlineRenameInput
                name={node.name}
                onCommit={(value) => menu.commitInlineRename(node.path, value)}
                onCancel={menu.cancelInlineRename}
              />
            </div>
          ) : (
            <button className={`${rowBase} ${rowState} flex-1 min-w-0`} onClick={handleRowClick}>
              <FileIcon name={node.name} isDir={false} expanded={false} />
              <span data-tree-name="" className="truncate flex-1 min-w-0 text-left">{node.name}</span>
              {node.git_status && <GitBadge status={node.git_status} />}
              {isIncluded && (
                <span
                  title="Included in chat context — uncheck in the file preview to remove"
                  className="ml-1 w-1.5 h-1.5 rounded-full bg-blue-500 shrink-0"
                  aria-label="Included in chat context"
                />
              )}
            </button>
          )}
        </div>
      </ContextMenuTrigger>
      <ContextMenuContent>{dirItems}</ContextMenuContent>
    </ContextMenu>
  );
}

// Finder-style rename gesture, shared by the tree and Miller-column views: a
// plain single click on a file's NAME that was already the sole selection
// before this click (the first click selected it) starts an inline rename.
function isInlineRenameClick(
  e: React.MouseEvent,
  path: string,
  isDir: boolean,
  selectedPaths: Set<string>,
  selectedPath: string | null,
): boolean {
  if (isDir || e.shiftKey || e.metaKey || e.ctrlKey || e.altKey || e.detail >= 2) return false;
  if (!(e.target instanceof Element && e.target.closest("[data-tree-name]"))) return false;
  return selectedPaths.size === 1 && selectedPaths.has(path) && selectedPath === path;
}

// Inline rename for a file row. Enter and blur commit, Escape cancels. The ref
// flag stops one edit committing twice (Enter, then the blur from unmounting).
function InlineRenameInput({
  name,
  onCommit,
  onCancel,
}: {
  name: string;
  onCommit: (value: string) => void;
  onCancel: () => void;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  const doneRef = useRef(false);
  useEffect(() => {
    const el = inputRef.current;
    if (!el) return;
    el.focus();
    const dot = name.lastIndexOf(".");
    el.setSelectionRange(0, dot > 0 ? dot : name.length);
  }, [name]);
  const finish = (commit: boolean, value: string) => {
    if (doneRef.current) return;
    doneRef.current = true;
    if (commit) onCommit(value);
    else onCancel();
  };
  return (
    <Input
      ref={inputRef}
      aria-label={`Rename ${name}`}
      defaultValue={name}
      className="h-6 px-1 py-0 text-xs flex-1 min-w-0"
      onClick={(e) => e.stopPropagation()}
      onMouseDown={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
      onContextMenu={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Enter") finish(true, e.currentTarget.value);
        else if (e.key === "Escape") {
          e.preventDefault();
          finish(false, "");
        }
      }}
      onBlur={(e) => finish(true, e.currentTarget.value)}
    />
  );
}

interface PromptState {
  title: string;
  label: string;
  defaultValue: string;
  onConfirm: (value: string) => void;
}

// In-app replacement for window.confirm(): native JS dialogs are not supported
// in the Wails/WKWebView desktop webview (confirm() silently returns false), so
// the delete flow must use a rendered dialog like every other confirmation.
function ConfirmDeleteDialog({
  paths,
  onCancel,
  onConfirm,
}: {
  paths: string[];
  onCancel: () => void;
  onConfirm: () => Promise<void>;
}) {
  const [deleting, setDeleting] = useState(false);
  const shown = paths.slice(0, 5);
  const rest = paths.length - shown.length;
  return (
    <Dialog open onOpenChange={(o) => !o && !deleting && onCancel()}>
      <DialogContent className="max-w-sm">
        <DialogHeader>
          <DialogTitle className="text-sm">
            Delete {paths.length} item{paths.length === 1 ? "" : "s"}?
          </DialogTitle>
        </DialogHeader>
        <p className="text-xs text-muted-foreground">This cannot be undone.</p>
        <ul className="mt-2 space-y-0.5 max-h-36 overflow-y-auto rounded border border-border p-2">
          {shown.map((p) => (
            <li key={p} className="font-mono text-[11px] text-foreground truncate" title={p}>
              {p}
            </li>
          ))}
          {rest > 0 && <li className="text-[11px] text-muted-foreground/70">…and {rest} more</li>}
        </ul>
        <div className="flex justify-end gap-2 mt-3">
          <Button
            variant="ghost"
            onClick={onCancel}
            disabled={deleting}
            data-dialog-default-action
          >
            Cancel
          </Button>
          <Button
            variant="destructive"
            disabled={deleting}
            onClick={async () => {
              setDeleting(true);
              try {
                await onConfirm();
              } finally {
                setDeleting(false);
              }
            }}
          >
            {deleting ? "Deleting…" : "Delete"}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function PromptDialog({ state, onCancel }: { state: PromptState | null; onCancel: () => void }) {
  const [value, setValue] = useState("");
  useEffect(() => {
    setValue(state?.defaultValue ?? "");
  }, [state]);
  return (
    <Dialog
      open={state !== null}
      onOpenChange={(o) => !o && onCancel()}
    >
      {state ? (
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle className="text-sm">{state.title}</DialogTitle>
          </DialogHeader>
          <Input
            autoFocus
            value={value}
            placeholder={state.label}
            onChange={(e) => setValue(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                state?.onConfirm(value.trim());
              }
              if (e.key === "Escape") {
                e.preventDefault();
                onCancel();
              }
            }}
          />
          <div className="flex justify-end gap-2 mt-3">
            <Button variant="ghost" onClick={onCancel}>
              Cancel
            </Button>
            <Button
              onClick={() => state.onConfirm(value.trim())}
              disabled={value.trim().length === 0}
            >
              OK
            </Button>
          </div>
        </DialogContent>
      ) : null}
    </Dialog>
  );
}


// Root-selector item that opens the Open-folder dialog instead of switching
// roots. A real root is always an absolute path, so this value cannot collide.
const OPEN_FOLDER_ITEM = "__open_folder__";

// Remounts the whole tree when the project or its host changes. The folder
// (activeRoot) starts from projectPath and is reset only in an effect, so the
// first render after a switch can list the old project's folder on the new
// host. A fresh mount starts clean; expansion is restored from storage.
export default function FileTree(props: FileTreeProps) {
  return <FileTreeView key={`${props.projectHost ?? ""}\u0000${props.projectPath ?? ""}`} {...props} />;
}

function FileTreeView({
  onOpenFile,
  onOpenVeloHistory,
  onRequestOpenOutsideProject,
  projectPath,
  projectHost,
  includedPaths,
  onStartTerminalHere,
  onStartChatHere,
  loadingKey,
  onLoadingEvent,
  revealRequest = null,
}: FileTreeProps) {
  const runKeyedLoad = useKeyedLoad(loadingKey, onLoadingEvent);
  const includedSet = new Set(includedPaths ?? []);
  const [tree, setTree] = useState<FileNode[]>([]);
  const [loading, setLoading] = useState(true);
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [selectedPaths, setSelectedPaths] = useState<Set<string>>(new Set());
  const [lastClickedPath, setLastClickedPath] = useState<string | null>(null);
  const [renamingPath, setRenamingPath] = useState<string | null>(null);
  // The row whose inline rename just ended; focus is restored to its button so
  // keyboard users keep their place (the input unmounts and takes focus with it).
  const renameFocusRef = useRef<string | null>(null);
  const restoreRenameFocus = () => {
    const path = renameFocusRef.current;
    if (!path) return;
    renameFocusRef.current = null;
    document
      .querySelector<HTMLElement>(`[data-tree-path="${CSS.escape(path)}"] button`)
      ?.focus();
  };
  const [clipboard, setClipboard] = useState<{ op: "copy" | "cut"; paths: string[] } | null>(null);
  // The row the user last acted on, WITH its kind: a directory is a paste
  // destination, a file means "paste beside me" (see pasteDestination).
  const [focusNode, setFocusNode] = useState<{ path: string; isDir: boolean } | null>(null);
  // True after the window lost focus since the last in-app copy. The OS
  // clipboard is then the more likely intent (the user copied something in
  // another app), so an OS-file paste wins over the in-app clipboard.
  const appClipboardStaleRef = useRef(false);
  const uploadAbortRef = useRef<AbortController | null>(null);
  const [uploadProgress, setUploadProgress] = useState<string | null>(null);
  const [fileDragOver, setFileDragOver] = useState(false);
  const dragDepthRef = useRef(0);
  const [isGitRepo, setIsGitRepo] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  // Config roots (Settings) and granted roots (editor grants) load from
  // different endpoints and can resolve in either order, so each keeps its own
  // state and the root list is derived from both (see rootOptions).
  const [configExtraPaths, setConfigExtraPaths] = useState<string[]>([]);
  const [grantedRoots, setGrantedRoots] = useState<string[]>([]);
  const grantsSeqRef = useRef(0);
  // Extra allowed roots load asynchronously; until they arrive the tree cannot
  // tell "this file is in another browsable root" from "this file is outside the
  // tree", and a reveal that guesses wrong is cancelled for good (see below).
  const [rootsConfigLoaded, setRootsConfigLoaded] = useState(false);
  // Server OS (GOOS) for the "reveal in file manager" menu label; loaded from
  // GET /api/config/ocode/paths alongside the extra roots. Undefined until the
  // fetch resolves, which the label helper maps to a neutral "File Manager".
  const [serverPlatform, setServerPlatform] = useState<string | undefined>(undefined);
  const [activeRoot, setActiveRoot] = useState<string | undefined>(projectPath);
  // Velo version history is a per-project setting: only offer History when
  // the browsed root IS the active project (not an extra/granted folder) and
  // the project's velo watcher is enabled. Refresh on root change and again
  // whenever a context menu opens, so a toggle takes effect without reload.
  const veloBrowseRoot =
    onOpenVeloHistory && activeRoot && projectPath && sameTreeRoot(activeRoot, projectPath) ? activeRoot : undefined;
  const [veloEnabled, setVeloEnabled] = useState(false);
  const veloStatusSeqRef = useRef(0);
  const refreshVeloStatus = useCallback(() => {
    if (!onOpenVeloHistory || !veloBrowseRoot) {
      setVeloEnabled(false);
      return;
    }
    const seq = ++veloStatusSeqRef.current;
    api
      .getVeloStatus(veloBrowseRoot, projectHost)
      .then((st) => {
        if (seq === veloStatusSeqRef.current) setVeloEnabled(!!st?.enabled);
      })
      .catch((err) => {
        if (seq === veloStatusSeqRef.current) {
          console.warn("[file-tree] velo status lookup failed:", err);
          setVeloEnabled(false);
        }
      });
  }, [onOpenVeloHistory, veloBrowseRoot, projectHost]);
  useEffect(() => {
    refreshVeloStatus();
  }, [refreshVeloStatus]);
  const [openFolderOpen, setOpenFolderOpen] = useState(false);
  // "Open folder…": resolve the typed folder to its canonical root
  // (grantFilePath, which also feeds the root list), then switch this tree to
  // it. Failures are logged and rethrown so the dialog shows them.
  const openFolderGrant = async (path: string) => {
    try {
      const grant = await api.grantFilePath(path, projectHost);
      if (!grant.root) throw new Error("The server returned no folder for this path.");
      window.dispatchEvent(new CustomEvent("ocode:file-grants-changed"));
      setActiveRoot(grant.root);
    } catch (err) {
      console.error("File tree open folder error:", err);
      throw err;
    }
  };
  const [keyword, setKeyword] = useState("");
  const [searchMode, setSearchMode] = useState<"path" | "content">("path");
  const [contentQuery, setContentQuery] = useState("");
  const [contentResults, setContentResults] = useState<FileSearchResult[] | null>(null);
  const [contentLoading, setContentLoading] = useState(false);
  const [contentCapped, setContentCapped] = useState(false);
  // Set when the host has no ripgrep: the one search failure the panel explains.
  // Every other failure is logged server-side only (the Logs tab).
  const [contentRipgrepMissing, setContentRipgrepMissing] = useState<string | null>(null);
  // Content-search filters — persisted per-project (wildcards, toggles)
  const [contentExts, setContentExts] = useState(() => loadFileSearchFilters(projectPath).exts);
  const [contentIgnore, setContentIgnore] = useState(() => loadFileSearchFilters(projectPath).ignore);
  const [contentRegex, setContentRegex] = useState(() => loadFileSearchFilters(projectPath).regex);
  const [contentCaseSensitive, setContentCaseSensitive] = useState(() => loadFileSearchFilters(projectPath).caseSensitive);
  const [contentWholeWord, setContentWholeWord] = useState(() => loadFileSearchFilters(projectPath).wholeWord);
  const [contentIncludeIgnored, setContentIncludeIgnored] = useState(() => loadFileSearchFilters(projectPath).includeIgnored);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const scrollViewportRef = useRef<HTMLDivElement | null>(null);
  const searchAbortRef = useRef<AbortController | null>(null);
  const searchGenRef = useRef(0);
  const fullTreeAbortRef = useRef<AbortController | null>(null);
  const [fullTree, setFullTree] = useState<FileNode[] | null>(null);
  const [fullTreeLoading, setFullTreeLoading] = useState(false);
  const [fullTreeTruncated, setFullTreeTruncated] = useState(false);
  const [secretAction, setSecretAction] = useState<{
    path: string;
    name: string;
    isDir: boolean;
    mode: SecretMode;
  } | null>(null);
  const [prompt, setPrompt] = useState<PromptState | null>(null);
  // Snapshot of paths awaiting delete confirmation. Native window.confirm() is
  // unsupported in the Wails/WKWebView desktop webview, so deletion goes through
  // a rendered dialog (ConfirmDeleteDialog) instead.
  const [pendingDelete, setPendingDelete] = useState<string[] | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const noticeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  // Reveal ("show in file tree"): the root-relative path being brought into
  // view, and the flash on the row that was revealed. `revealTarget` is cleared
  // by the row itself once it has scrolled, or by failReveal() when the row
  // cannot exist. The flash carries a sequence number so a repeat reveal of the
  // same file is a new state rather than a same-value no-op.
  const [revealTarget, setRevealTarget] = useState<string | null>(null);
  const [revealFlash, setRevealFlash] = useState<RevealFlash | null>(null);
  const revealFlashSeqRef = useRef(0);
  const revealNonceRef = useRef(-1);
  const revealTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const revealFlashTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Miller-columns view (macOS Finder-style) — persisted view mode
  const [viewMode, setViewMode] = useState<FileTreeViewMode>(() => loadFileTreeView());
  // The hidden-files choice is remembered per project (and remote host), so
  // switching projects does not carry one project's preference into another.
  const hiddenProjectKey = showHiddenFilesProjectKey(projectPath, projectHost);
  const [showHiddenFiles, setShowHiddenFiles] = useState(() => loadShowHiddenFiles(hiddenProjectKey));

  // Follow a project switch: adopt the newly active project's saved choice.
  useEffect(() => {
    setShowHiddenFiles(loadShowHiddenFiles(hiddenProjectKey));
  }, [hiddenProjectKey]);

  // Keep the tree and the Cmd/Ctrl+P picker in sync for the active project.
  useEffect(
    () => subscribeShowHiddenFiles(hiddenProjectKey, setShowHiddenFiles),
    [hiddenProjectKey],
  );

  const toggleShowHiddenFiles = useCallback(() => {
    const next = !showHiddenFiles;
    saveShowHiddenFiles(hiddenProjectKey, next);
    setShowHiddenFiles(next);
  }, [hiddenProjectKey, showHiddenFiles]);

  // Persisted directory expansion, keyed by host + the root being browsed.
  // Nodes remount when the tree is rebuilt on project/root switch, so this is
  // what restores the folders the user had open (and survives app restarts).
  const treeRootKey = useMemo(
    () => fileTreeRootKey(projectPath, projectHost, activeRoot ?? projectPath),
    [projectPath, projectHost, activeRoot],
  );
  const [expandedDirs, setExpandedDirs] = useState<Set<string>>(() => loadExpandedDirs(treeRootKey));

  useEffect(() => {
    setExpandedDirs(loadExpandedDirs(treeRootKey));
  }, [treeRootKey]);

  const handleToggleExpanded = useCallback(
    (path: string, isExpanded: boolean) => {
      const key = normalizeTreePath(path);
      setExpandedDirs((prev) => {
        const next = new Set(prev);
        if (isExpanded) next.add(key);
        else next.delete(key);
        saveExpandedDirs(treeRootKey, next);
        return next;
      });
    },
    [treeRootKey],
  );

  type ColumnEntry = { path: string; nodes: FileNode[] | null; loading: boolean; error?: string | null };
  const [columns, setColumns] = useState<ColumnEntry[]>([]);
  const [columnSelections, setColumnSelections] = useState<(string | null)[]>([]);
  const columnScrollRef = useRef<HTMLDivElement | null>(null);
  const columnFetchSeq = useRef(0);

  useEffect(() => {
    saveFileTreeView(viewMode);
  }, [viewMode]);

  // Persist per-project content-search filters (exts, ignore globs, toggles)
  useEffect(() => {
    saveFileSearchFilters(activeRoot ?? projectPath, {
      exts: contentExts,
      ignore: contentIgnore,
      regex: contentRegex,
      caseSensitive: contentCaseSensitive,
      wholeWord: contentWholeWord,
      includeIgnored: contentIncludeIgnored,
    });
  }, [activeRoot, projectPath, contentExts, contentIgnore, contentRegex, contentCaseSensitive, contentWholeWord, contentIncludeIgnored]);

  // Reload filters when switching project/root
  useEffect(() => {
    const filters = loadFileSearchFilters(activeRoot ?? projectPath);
    setContentExts(filters.exts);
    setContentIgnore(filters.ignore);
    setContentRegex(filters.regex);
    setContentCaseSensitive(filters.caseSensitive);
    setContentWholeWord(filters.wholeWord);
    setContentIncludeIgnored(filters.includeIgnored);
  }, [activeRoot, projectPath]);

  const keywords = useMemo(() => parseKeywords(keyword), [keyword]);
  const contentKeywords = useMemo(() => parseKeywords(contentQuery), [contentQuery]);

  const showNotice = useCallback((msg: string) => {
    setNotice(msg);
    if (noticeTimer.current) clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(null), 3500);
  }, []);

  // The active project is the default root; extra allowed paths (configured
  // in Settings) are additional roots the user can switch the tree to. Editor
  // grants (directories the user opened out-of-project files from) are also
  // browsable roots, so a granted folder shows up in the root selector.
  const refreshGrantedRoots = useCallback(() => {
    const seq = ++grantsSeqRef.current;
    api
      .listFileGrants(projectHost)
      .then((res) => {
        // A response for a superseded request (e.g. the previous host) must not
        // overwrite the list for the current one.
        if (seq !== grantsSeqRef.current) return;
        setGrantedRoots(res.roots || []);
      })
      .catch((err) => {
        // Grants are best-effort for the tree, so a failure only logs.
        console.warn("[file-tree] file grants lookup failed:", err);
      });
  }, [projectHost]);

  useEffect(() => {
    api
      .getPathsConfig(projectHost, projectPath)
      .then((cfg) => {
        setConfigExtraPaths(cfg.extra_allowed_paths || []);
        setServerPlatform(cfg.platform);
        setRootsConfigLoaded(true);
      })
      .catch((err) => {
        console.error("Failed to load extra allowed paths:", err);
        // An empty list is now definitive — the request failed, not pending.
        setRootsConfigLoaded(true);
      });
    refreshGrantedRoots();
  }, [refreshGrantedRoots, projectHost, projectPath]);

  useEffect(() => {
    const handler = () => refreshGrantedRoots();
    window.addEventListener("ocode:file-grants-changed", handler);
    return () => window.removeEventListener("ocode:file-grants-changed", handler);
  }, [refreshGrantedRoots]);

  // Every mounted tree hears this event (hidden project tabs stay mounted), so
  // a grant made for another project or host must not switch this tree. An
  // absent host is local on both sides; an absent projectPath matches any tree.
  useEffect(() => {
    const handler = (e: Event) => {
      const detail = (e as CustomEvent).detail as
        | { root?: string; host?: string | null; projectPath?: string | null }
        | undefined;
      if (!detail?.root) return;
      if ((detail.host || "") !== (projectHost || "")) return;
      if (detail.projectPath && detail.projectPath !== projectPath) return;
      setActiveRoot(detail.root);
    };
    window.addEventListener("ocode:open-folder", handler);
    return () => window.removeEventListener("ocode:open-folder", handler);
  }, [projectHost, projectPath]);

  useEffect(() => {
    setActiveRoot(projectPath);
  }, [projectPath]);

  // Dependencies include projectHost: the tree mounts before a project is
  // active (host undefined); without it the memoized closure keeps sending
  // tree requests WITHOUT &host= once a remote project activates, so the
  // server answers with its LOCAL directory instead of the remote tree.
  const fetchRootChildren = useCallback(async (root: string, signal: AbortSignal) => {
    const query = `path=${encodeURIComponent(root)}&depth=1&show_hidden=${showHiddenFiles ? "1" : "0"}${projectHost ? `&host=${encodeURIComponent(projectHost)}` : ""}${treeRootQuery(root)}`;
    const res = await fetch(apiPath(`/api/files/tree?${query}`), {
      headers: authHeaders(),
      signal,
    });
    if (!res.ok) throw new Error("Failed to load file tree");
    const data: FileTreeResponse = await res.json();
    if (data.truncated) {
      console.warn("File tree truncated at the root; not all entries were loaded");
    }
    return data;
  }, [showHiddenFiles, projectHost]);

  const loadRoot = useCallback(
    (root: string) => {
      setLoading(true);
      void runKeyedLoad(
        ({ signal }) => fetchRootChildren(root, signal),
        {
          empty: (data) => data.children.length === 0,
          retry: () => {
            void loadRoot(root);
          },
        },
      ).then((result) => {
        if (result.status === "success" || result.status === "empty") {
          // Append cloud connectors as top-level nodes (unified tree)
          void fetch(apiPath("/api/cloud/connectors"), { headers: authHeaders() })
            .then((r) => r.json())
            .then((data: { connectors?: Array<{ id: string; name: string; provider: string }> }) => {
              const cloudNodes: FileNode[] = (data.connectors || []).map((c) => ({
                name: c.name || c.id,
                path: `cloud://${c.id}/`,
                is_dir: true,
                size: 0,
                mime_type: "",
              }));
              setTree([...(result.value.children || []), ...cloudNodes]);
            })
            .catch(() => {
              setTree(result.value.children);
            });
          setIsGitRepo(!!result.value.is_git_repo);
          setLoading(false);
          setRefreshing(false);
        } else if (result.status === "error") {
          console.error("File tree error:", result.error);
          setLoading(false);
          setRefreshing(false);
        }
      });
    },
    [fetchRootChildren, runKeyedLoad],
  );

  // Re-fetches the root listing and bumps `refreshKey` (which each TreeNode
  // watches to invalidate its own cached children) — without touching
  // `loading`, so the tree list itself never unmounts and every node's local
  // `expanded` state survives a delete/move/git refresh.
  const refresh = useCallback(() => {
    const root = activeRoot ?? projectPath;
    setRefreshKey((k) => k + 1);
    if (!root) return;
    setRefreshing(true);
    void runKeyedLoad(
      ({ signal }) => fetchRootChildren(root, signal),
      { empty: (data) => data.children.length === 0 },
    ).then((result) => {
      if (result.status !== "stale" && result.status !== "aborted") {
        setRefreshing(false);
      }
      if (result.status === "success" || result.status === "empty") {
        void fetch(apiPath("/api/cloud/connectors"), { headers: authHeaders() })
          .then((r) => r.json())
          .then((data: { connectors?: Array<{ id: string; name: string; provider: string }> }) => {
            const cloudNodes: FileNode[] = (data.connectors || []).map((c) => ({
              name: c.name || c.id,
              path: `cloud://${c.id}/`,
              is_dir: true,
              size: 0,
              mime_type: "",
            }));
            setTree([...(result.value.children || []), ...cloudNodes]);
          })
          .catch(() => {
            setTree(result.value.children);
          });
        setIsGitRepo(!!result.value.is_git_repo);
      } else if (result.status === "error") {
        console.error("File tree refresh error:", result.error);
      }
    });
  }, [activeRoot, projectPath, runKeyedLoad, fetchRootChildren]);

  useEffect(() => {
    const root = activeRoot ?? projectPath;
    if (!root) {
      setTree([]);
      setLoading(false);
      setIsGitRepo(false);
      return;
    }
    void loadRoot(root);
  }, [activeRoot, projectPath, projectHost, loadRoot]);

  useEffect(() => {
    setFullTree(null);
    setFullTreeTruncated(false);
  }, [activeRoot, projectHost, showHiddenFiles]);

  // Reset column state when hidden-file visibility changes so columns
  // are rebuilt with the new filter rather than caching old results.
  useEffect(() => {
    if (viewMode !== "columns") return;
    setColumns([]);
    setColumnSelections([]);
  }, [showHiddenFiles, viewMode]);

  // Auto-refresh: when a mutating tool targets a path within the tree root,
  // debounce a refresh so bursts of edits collapse into one refetch and the
  // fetch lands after the write completes (tool_start fires before the write).
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | null = null;
    const off = eventBus.on("tool_start", (env) => {
      const data = env.data as { tool?: string; command?: string };
      if (!data?.tool || !isMutatingTool(data.tool)) return;
      const root = activeRoot ?? projectPath;
      if (!root) return;
      const paths = mutatedPathsFromToolCall(data.tool, data.command);
      if (paths.length === 0) return;
      const rootNormalized = root.replace(/\\/g, "/").replace(/\/+$/, "");
      const inRoot = paths.some((p) => {
        // Normalize Windows separators; absolute = POSIX `/…` or drive `C:/…`
        const normalized = p.replace(/\\/g, "/");
        const isAbs = normalized.startsWith("/") || /^[A-Za-z]:\//.test(normalized);
        const abs = isAbs ? normalized : `${rootNormalized}/${normalized}`;
        return abs === rootNormalized || abs.startsWith(rootNormalized + "/");
      });
      if (!inRoot) return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        refresh();
      }, 500);
    });
    return () => {
      off();
      if (timer) clearTimeout(timer);
    };
  }, [activeRoot, projectPath, refresh]);

  // Fetch full tree for keyword filtering.
  useEffect(() => {
    const q = keyword.trim();
    if (!q) return;
    const root = activeRoot ?? projectPath;
    if (!root) return;
    if (fullTree !== null) return;
    const controller = new AbortController();
    fullTreeAbortRef.current?.abort();
    fullTreeAbortRef.current = controller;
    setFullTreeLoading(true);
    (async () => {
      try {
        const query = `path=${encodeURIComponent(root)}&depth=0&show_hidden=${showHiddenFiles ? "1" : "0"}${projectHost ? `&host=${encodeURIComponent(projectHost)}` : ""}${treeRootQuery(root)}`;
        const res = await fetch(apiPath(`/api/files/tree?${query}`), { headers: authHeaders(), signal: controller.signal });
        if (!res.ok) throw new Error("Failed to load full file tree for filtering");
        const data: FileTreeResponse = await res.json();
        if (data.truncated) {
          console.warn("File tree truncated for filter; not all files are searchable");
          setFullTreeTruncated(true);
        }
        if (data.is_git_repo) setIsGitRepo(true);
        if (controller.signal.aborted) return;
        setFullTree(data.children);
      } catch (err) {
        if ((err as Error).name !== "AbortError") console.error("Full tree error:", err);
      } finally {
        if (!controller.signal.aborted) setFullTreeLoading(false);
      }
    })();
    return () => controller.abort();
  }, [keyword, activeRoot, projectPath, projectHost, fullTree, showHiddenFiles]);

  // ---- Miller-columns state sync ----
  useEffect(() => {
    if (viewMode !== "columns") return;
    const rootPath = activeRoot ?? projectPath ?? "";
    setColumns((prev) => {
      if (prev.length === 0) return [{ path: rootPath, nodes: tree, loading }];
      const next = [...prev];
      next[0] = { ...next[0], path: rootPath, nodes: tree, loading, error: null };
      return next;
    });
  }, [tree, loading, activeRoot, projectPath, viewMode]);

  useEffect(() => {
    if (viewMode !== "columns") return;
    const rootPath = activeRoot ?? projectPath ?? "";
    setColumns((prev) => {
      if (prev.length === 0 || prev[0].path !== rootPath) {
        return [{ path: rootPath, nodes: tree, loading, error: null }];
      }
      return prev;
    });
    setColumnSelections((prev) => {
      if (prev.length === 0) return prev;
      const rootPath2 = activeRoot ?? projectPath ?? "";
      if (columns.length > 0 && columns[0]?.path !== rootPath2) return [];
      return prev;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeRoot, projectPath, viewMode]);

  const fetchColumnChildren = useCallback(
    async (dirPath: string, seq: number): Promise<FileNode[] | null> => {
      const root = activeRoot ?? projectPath ?? "";
      const reqPath = treePathForRequest(root || undefined, dirPath);
      try {
        const query = `path=${encodeURIComponent(reqPath)}&depth=1&show_hidden=${showHiddenFiles ? "1" : "0"}${projectHost ? `&host=${encodeURIComponent(projectHost)}` : ""}${treeRootQuery(root || undefined)}`;
        const res = await fetch(apiPath(`/api/files/tree?${query}`), { headers: authHeaders() });
        if (!res.ok) throw new Error("Failed to load directory");
        if (columnFetchSeq.current !== seq) return null;
        const data: FileTreeResponse = await res.json();
        return data.children;
      } catch (err) {
        if (columnFetchSeq.current !== seq) return null;
        throw err;
      }
    },
    [activeRoot, projectPath, projectHost, showHiddenFiles],
  );

  const handleColumnSelect = useCallback(
    async (colIdx: number, node: FileNode) => {
      setSelectedPath(node.path);
      setSelectedPaths(new Set([node.path]));
      setLastClickedPath(node.path);

      setColumnSelections((prev) => {
        const next = prev.slice(0, colIdx + 1);
        while (next.length <= colIdx) next.push(null);
        next[colIdx] = node.path;
        return next;
      });

      if (!node.is_dir) {
        setColumns((prev) => prev.slice(0, colIdx + 1));
        if (searchMode === "content" && contentQuery.trim()) {
          onOpenFile(node.path, activeRoot, undefined, contentQuery.trim());
        } else {
          onOpenFile(node.path, activeRoot);
        }
        return;
      }

      const targetDepth = colIdx + 1;
      const seq = ++columnFetchSeq.current;
      setColumns((prev) => {
        const base = prev.slice(0, targetDepth);
        if (base.length > targetDepth && base[targetDepth]?.path === node.path) return base;
        return [...base, { path: node.path, nodes: null, loading: true, error: null }];
      });
      setColumnSelections((prev) => {
        const next = prev.slice(0, targetDepth);
        while (next.length < targetDepth) next.push(null);
        return next;
      });

      try {
        const children = await fetchColumnChildren(node.path, seq);
        if (children === null) return;
        setColumns((prev) => {
          if (columnFetchSeq.current !== seq) return prev;
          const at = prev.findIndex((c) => c.path === node.path && c.loading);
          const idx = at >= 0 ? at : targetDepth;
          if (idx >= prev.length) return prev;
          const next = [...prev];
          next[idx] = { ...next[idx], nodes: children, loading: false, error: null };
          return next;
        });
        requestAnimationFrame(() => {
          const sc = columnScrollRef.current;
          if (sc) sc.scrollLeft = sc.scrollWidth;
        });
      } catch (err) {
        if (columnFetchSeq.current !== seq) return;
        setColumns((prev) => {
          const idx = prev.findIndex((c) => c.path === node.path && c.loading);
          const at = idx >= 0 ? idx : targetDepth;
          if (at >= prev.length) return prev;
          const next = [...prev];
          next[at] = { ...next[at], nodes: [], loading: false, error: (err as Error).message };
          return next;
        });
      }
    },
    [activeRoot, contentQuery, fetchColumnChildren, onOpenFile, searchMode],
  );

  // Starts a streamed content search. Matches arrive as SSE `result` batches
  // the moment the backend finds them and are appended incrementally, so the
  // first results render long before the full scan finishes — no more waiting
  // for a whole page. The stream ends with a `done` frame carrying the total
  // and cap status.
  const startContentSearch = useCallback(() => {
    const root = activeRoot ?? projectPath;
    const q = contentQuery.trim();
    if (!root || q.length < 2) return;
    const gen = ++searchGenRef.current;
    const controller = new AbortController();
    searchAbortRef.current?.abort();
    searchAbortRef.current = controller;
    setContentLoading(true);
    setContentCapped(false);
    setContentRipgrepMissing(null);
    if (scrollViewportRef.current) scrollViewportRef.current.scrollTop = 0;
    const params = new URLSearchParams({ path: root, query: q });
    if (projectHost) params.set("host", projectHost);
    if (contentExts.trim()) params.set("exts", contentExts.trim());
    if (contentIgnore.trim()) params.set("ignore", contentIgnore.trim());
    if (contentRegex) params.set("regex", "1");
    if (contentCaseSensitive) params.set("caseSensitive", "1");
    if (contentWholeWord) params.set("wholeWord", "1");
    if (contentIncludeIgnored) params.set("includeIgnored", "1");
    (async () => {
      try {
        const res = await fetch(apiPath(`/api/files/search/stream?${params.toString()}`), {
          headers: authHeaders(),
          signal: controller.signal,
        });
        if (!res.ok) {
          const err = await res.json().catch(() => ({ error: res.statusText }));
          throw new Error(err.error || res.statusText || "Content search failed");
        }
        let gotDone = false;
        await readSSEStream<
          { results?: FileSearchResult[] } & { total?: number; capped?: boolean } & { error?: string; code?: string }
        >(
          res,
          {
            result: (data) => {
              if (gen !== searchGenRef.current || controller.signal.aborted) return;
              const batch = data.results ?? [];
              if (batch.length === 0) return;
              setContentResults((prev) => [...(prev ?? []), ...batch]);
            },
            done: (data) => {
              if (gen !== searchGenRef.current || controller.signal.aborted) return;
              gotDone = true;
              setContentCapped(!!data.capped);
              setContentLoading(false);
            },
            // A failed search sends no done frame. Only a missing ripgrep is
            // shown here; any other failure is in the server Logs tab.
            error: (data) => {
              if (gen !== searchGenRef.current || controller.signal.aborted) return;
              setContentLoading(false);
              if (data.code === "ripgrep-missing") {
                setContentRipgrepMissing(data.error || "Content search requires ripgrep (rg) on this host.");
              }
            },
          },
        );
        // Stream ended without a done frame (server died mid-walk): make sure
        // the loading indicator clears instead of spinning forever.
        if (gen === searchGenRef.current && !gotDone && !controller.signal.aborted) {
          setContentLoading(false);
        }
      } catch (err) {
        if ((err as Error).name !== "AbortError") console.error("Content search error:", err);
        if (!controller.signal.aborted && gen === searchGenRef.current) {
          setContentLoading(false);
        }
      }
    })();
  }, [activeRoot, projectPath, projectHost, contentQuery, contentExts, contentIgnore, contentRegex, contentCaseSensitive, contentWholeWord, contentIncludeIgnored]);

  useEffect(() => {
    if (searchMode !== "content") {
      setContentResults(null);
      setContentLoading(false);
      setContentCapped(false);
      setContentRipgrepMissing(null);
      searchGenRef.current++;
      searchAbortRef.current?.abort();
      return;
    }
    const q = contentQuery.trim();
    if (q.length < 2) {
      setContentResults(null);
      setContentLoading(false);
      setContentCapped(false);
      setContentRipgrepMissing(null);
      searchGenRef.current++;
      searchAbortRef.current?.abort();
      return;
    }
    // Invalidate any in-flight stream immediately so late `result`/`done`
    // frames from the previous query can't pollute the cleared results
    // or clear the loading state for the new query during the debounce.
    searchGenRef.current++;
    searchAbortRef.current?.abort();
    setContentResults(null);
    setContentCapped(false);
    setContentRipgrepMissing(null);
    const timer = setTimeout(() => {
      startContentSearch();
    }, 300);
    return () => {
      clearTimeout(timer);
    };
  }, [searchMode, contentQuery, activeRoot, projectPath, startContentSearch]);

  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "f" && searchMode === "path") {
        e.preventDefault();
        setSearchMode("content");
        setTimeout(() => searchInputRef.current?.focus(), 0);
      }
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [searchMode]);

  const rootOptions = useMemo(() => {
    const opts: { path: string; label: string }[] = [];
    if (projectPath) opts.push({ path: projectPath, label: projectPath.split("/").pop() || projectPath });
    for (const p of [...configExtraPaths, ...grantedRoots]) {
      if (p && !opts.some((o) => o.path === p)) {
        opts.push({ path: p, label: p.split("/").pop() || p });
      }
    }
    return opts;
  }, [projectPath, configExtraPaths, grantedRoots]);

  // ── Reveal: bring an editor/preview tab's file into view in this tree.
  //
  // The request carries the tab's path and root; everything the tree needs is
  // derived locally (fileTreeReveal.ts). Four things can stand between a request
  // and a visible row, and each is resolved up front rather than left to fail:
  //
  //   1. the browsed root is a different folder  → switch to the tab's root
  //      when it is one of the roots the tree can browse, otherwise hand the
  //      file to the OS file manager (it is open, so it is on this machine);
  //   2. a filter / content-search view is showing → clear the path filter and
  //      return to the plain tree (the filtered branch force-expands every node
  //      and renders a different surface, so the row is not the same element);
  //   3. Miller-column view has no ancestor rows at all → list view;
  //   4. the path lives under a directory the server walk omits while hidden
  //      files are off → notice now, instead of expanding folders that can
  //      never render it.
  //
  // Expansion then cascades on its own: every ancestor joins the persisted
  // expanded set, and each TreeNode that mounts with it expanded lazily fetches
  // its children, which materialises the next level. The row itself scrolls
  // into view and reports back (onRevealed), or its parent reports the miss
  // (onRevealMiss). The timeout below is only a backstop for the case where the
  // parent's node never appears at all.
  const cancelReveal = useCallback(() => {
    if (revealTimeoutRef.current) {
      clearTimeout(revealTimeoutRef.current);
      revealTimeoutRef.current = null;
    }
    setRevealTarget(null);
  }, []);

  const failReveal = useCallback(
    (message: string) => {
      cancelReveal();
      showNotice(message);
    },
    [cancelReveal, showNotice],
  );

  // A target this tree cannot browse is not a dead end: the file has a tab
  // open, so it is on the local machine. Hand it to the OS file manager
  // instead of refusing — the same action the tree's own context menu offers.
  // Reveal is local-only (see `canReveal`), so a remote project keeps the
  // explanation rather than opening an unrelated local path.
  const revealOutsideTree = useCallback(
    (req: TreeRevealRequest, root: string, message: string) => {
      cancelReveal();
      if (projectHost) {
        showNotice(message);
        return;
      }
      // An absolute path needs no anchor: the server then checks it against
      // every root the file surfaces may touch (project roots, extra paths,
      // editor grants). A root-relative one is only resolvable against the
      // root the tab came from.
      const projectRoot = isAbsoluteTreePath(normalizeTreePath(req.path)) ? undefined : (req.root ?? root);
      void api
        .revealInFileManager(req.path, projectRoot)
        .then(() => showNotice(`Opened in ${fileManagerLabel(serverPlatform)}`))
        .catch((err) => {
          console.warn("[file-tree] reveal outside the tree failed:", err);
          showNotice(message);
        });
    },
    [cancelReveal, projectHost, serverPlatform, showNotice],
  );

  const completeReveal = useCallback((path: string) => {
    if (revealTimeoutRef.current) {
      clearTimeout(revealTimeoutRef.current);
      revealTimeoutRef.current = null;
    }
    setRevealFlash({ path, seq: ++revealFlashSeqRef.current });
    if (revealFlashTimer.current) clearTimeout(revealFlashTimer.current);
    revealFlashTimer.current = setTimeout(() => setRevealFlash(null), REVEAL_FLASH_MS);
    setRevealTarget(null);
  }, []);

  // NOTE: there is deliberately NO root-level counterpart of the per-node miss
  // check below. A root-level target would be judged against `tree` + `loading`,
  // and both are one commit stale exactly when it matters: the commit that
  // switches `activeRoot` for a reveal still holds the PREVIOUS root's listing
  // and `loading === false` (loadRoot's effect runs after this one), so the
  // check would call a healthy reveal a miss and cancel it. Nested targets do
  // not have that problem — a TreeNode judges the children it fetched itself.
  // A root-level file that cannot exist is reported by the timeout below.

  // Clean up the reveal's timers when the tree unmounts mid-reveal.
  useEffect(
    () => () => {
      if (revealTimeoutRef.current) clearTimeout(revealTimeoutRef.current);
      if (revealFlashTimer.current) clearTimeout(revealFlashTimer.current);
    },
    [],
  );

  useEffect(() => {
    const req = revealRequest;
    if (!req) return;
    const root = activeRoot ?? projectPath;
    if (!root) return;

    // 1. Root switch. Returning WITHOUT marking the request handled is what
    //    lets the effect re-run (activeRoot is a dependency) and finish the job
    //    once the tree has reloaded against the new root.
    if (req.root && !sameTreeRoot(req.root, root)) {
      // Judging this against an empty rootOptions fails a reveal that is merely
      // early (the roots config has not resolved yet), and that failure records
      // the nonce — so the reveal is cancelled and never retried.
      if (!rootsConfigLoaded) return;
      const target = rootOptions.find((o) => sameTreeRoot(o.path, req.root));
      if (!target) {
        // One-shot: hand the path to the OS file manager exactly once per
        // request, even if a dependency change re-runs this effect.
        if (revealNonceRef.current === req.nonce) return;
        revealNonceRef.current = req.nonce;
        revealOutsideTree(req, root, `${req.path} is outside the folder this tree is browsing`);
        return;
      }
      setActiveRoot(target.path);
      return;
    }

    // One-shot per nonce: a repeat request for the same file carries a new one.
    if (revealNonceRef.current === req.nonce) return;
    revealNonceRef.current = req.nonce;

    const rel = treeRelativePath(req.path, root);
    if (!rel) {
      // The browsed root itself has no row to reveal — it is already the
      // folder the tree is showing, so do not hand it to the OS file manager.
      if (sameTreeRoot(req.path, root)) {
        cancelReveal();
        return;
      }
      revealOutsideTree(req, root, `${req.path} is outside the folder this tree is browsing`);
      return;
    }

    // 4. A directory the walk omits can never produce the row.
    if (!showHiddenFiles) {
      const hidden = hiddenTreeSegment(rel);
      if (hidden) {
        failReveal(`${rel} is hidden — turn on hidden files to show it in the tree`);
        return;
      }
    }

    // 2. A filtered / content-search surface hides the row entirely.
    setKeyword("");
    if (searchMode === "content") setSearchMode("path");
    // 3. Miller columns have no ancestor rows to expand.
    if (viewMode === "columns") setViewMode("tree");

    setSelectedPath(rel);
    setRevealTarget(rel);
    setExpandedDirs((prev) => {
      const next = new Set(prev);
      for (const dir of ancestorDirs(rel)) next.add(dir);
      if (req.isDir) next.add(rel);
      saveExpandedDirs(treeRootKey, next);
      return next;
    });
    if (revealTimeoutRef.current) clearTimeout(revealTimeoutRef.current);
    revealTimeoutRef.current = setTimeout(() => {
      revealTimeoutRef.current = null;
      failReveal(`Could not show ${rel} in the file tree`);
    }, REVEAL_TIMEOUT_MS);
    // `failReveal`/`completeReveal` are stable; the mutable state setters are
    // intentionally not dependencies (the nonce guard makes this one-shot).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    revealRequest,
    activeRoot,
    projectPath,
    rootOptions,
    showHiddenFiles,
    searchMode,
    viewMode,
    treeRootKey,
    rootsConfigLoaded,
    failReveal,
    revealOutsideTree,
    completeReveal,
  ]);

  const isFiltering = keywords.length > 0;
  const filteredTree = useMemo(() => {
    if (!isFiltering) return null;
    const source = fullTree ?? tree;
    return filterTreeNodes(source, keywords);
  }, [isFiltering, fullTree, tree, keywords]);
  const filteredCount = useMemo(
    () => (filteredTree ? countTreeNodes(filteredTree) : 0),
    [filteredTree],
  );

  const onRevealMiss = useCallback(
    (path: string) => {
      failReveal(`Could not show ${path} in the file tree`);
    },
    [failReveal],
  );

  const handleSelect = (path: string) => {
    setSelectedPath(path);
    if (searchMode === "content" && contentQuery.trim()) {
      onOpenFile(path, activeRoot, undefined, contentQuery.trim());
    } else {
      onOpenFile(path, activeRoot);
    }
  };
  void handleSelect;

  const onPlainClick = useCallback(
    (node: FileNode, _e: React.MouseEvent) => {
      setSelectedPath(node.path);
      setSelectedPaths(new Set([node.path]));
      setLastClickedPath(node.path);
      if (!node.is_dir) {
        if (searchMode === "content" && contentQuery.trim()) {
          onOpenFile(node.path, activeRoot, undefined, contentQuery.trim());
        } else {
          onOpenFile(node.path, activeRoot);
        }
      }
    },
    [searchMode, contentQuery, activeRoot, onOpenFile],
  );

  const toggleSelect = useCallback((p: string) => {
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (next.has(p)) next.delete(p);
      else next.add(p);
      return next;
    });
    setLastClickedPath(p);
  }, []);

  const rangeSelect = useCallback((paths: string[]) => {
    setSelectedPaths(new Set(paths));
  }, []);

  const deselectRange = useCallback((paths: string[]) => {
    setSelectedPaths((prev) => {
      if (prev.size === 0) return prev;
      const next = new Set(prev);
      for (const p of paths) next.delete(p);
      return next;
    });
  }, []);

  const runGit = useCallback(
    async (fn: (paths: string[]) => Promise<unknown>, paths: string[]) => {
      try {
        await fn(paths);
        showNotice("Git operation complete");
        refresh();
      } catch (err) {
        showNotice(`Git error: ${(err as Error).message}`);
      }
    },
    [refresh, showNotice],
  );

  const runFs = useCallback(
    async (fn: () => Promise<unknown>, successMessage = "Done"): Promise<boolean> => {
      try {
        await fn();
        showNotice(successMessage);
        refresh();
        return true;
      } catch (err) {
        showNotice(`Error: ${(err as Error).message}`);
        return false;
      }
    },
    [refresh, showNotice],
  );

  // EVERY file operation is anchored at the root the tree is BROWSING
  // (`activeRoot`, i.e. the registered project unless the user picked another
  // root), and every path handed to the API is anchored to it as well
  // (`treePathForRequest`). The server accepts either an anchored path or one
  // relative to `?project=`, but only when the two agree; anchoring at this
  // boundary keeps them in agreement even if the browsing root and the
  // registered project ever diverge. Selection state, the clipboard and the
  // `ocode:fs-*` event payloads deliberately stay NODE-RELATIVE.
  const requestRoot = activeRoot ?? projectPath ?? "";
  const anchorPath = (p: string) => treePathForRequest(requestRoot || undefined, p);

  // Upload pasted OS files (Finder/Explorer) one at a time into destDir.
  // Sequential, not parallel: a burst of parallel uploads would occupy every
  // connection slot for the whole batch (the 2026-09-18 stall class) and the
  // progress label would mean nothing. Cancelled when the project changes or a
  // newer paste supersedes it.
  const uploadFiles = useCallback(
    async (files: File[], destDir: string) => {
      if (files.length === 0 || !destDir) return;
      uploadAbortRef.current?.abort();
      const controller = new AbortController();
      uploadAbortRef.current = controller;
      const root = activeRoot ?? projectPath ?? "";
      const destLabel = pasteDestinationLabel(root, destDir);
      let done = 0;
      let firstError = "";
      for (let i = 0; i < files.length; i++) {
        if (controller.signal.aborted) return;
        setUploadProgress(`Uploading ${i + 1}/${files.length} to ${destLabel}…`);
        try {
          await api.fsUpload(destDir, files[i], requestRoot, projectHost, controller.signal);
          done++;
        } catch (err) {
          // An abort is not a failure: whoever aborted this batch (a newer paste or
          // a project change) already owns the progress label and the ref, so this
          // loop must leave both alone or it would clear the newer label.
          if (controller.signal.aborted) return;
          // Kept as data, not rethrown: one bad file must not abort the rest of
          // the batch. The first failure is surfaced in the notice below and
          // logged here like the rest of this component's async failures.
          console.error("File tree upload error:", err);
          if (!firstError) firstError = `${files[i].name}: ${(err as Error).message}`;
        }
      }
      if (controller.signal.aborted) return;
      if (uploadAbortRef.current === controller) uploadAbortRef.current = null;
      setUploadProgress(null);
      refresh();
      const noun = done === 1 ? "file" : "files";
      if (firstError) {
        showNotice(`Added ${done} ${noun} to ${destLabel} — ${firstError}`);
      } else {
        showNotice(`Added ${done} ${noun} to ${destLabel}`);
      }
    },
    [requestRoot, projectHost, refresh, showNotice],
  );

  // Download the selected files one at a time: parallel fetches would hold every
  // connection slot (WebKit allows ~6 per origin), and each save is its own
  // browser download. A folder in the selection fails on its own entry; the rest
  // still download.
  const downloadFiles = useCallback(
    async (paths: string[]) => {
      if (paths.length === 0) return;
      let done = 0;
      let firstError = "";
      for (let i = 0; i < paths.length; i++) {
        const name = paths[i].split(/[\\/]/).pop() || paths[i];
        setUploadProgress(`Downloading ${i + 1}/${paths.length}…`);
        try {
          await saveResponseAsFile(await api.fsDownloadStream(anchorPath(paths[i]), requestRoot, projectHost), name);
          done++;
        } catch (err) {
          // Kept as data, not rethrown: one failed file must not stop the rest.
          console.error("File tree download error:", err);
          if (!firstError) firstError = `${name}: ${(err as Error).message}`;
        }
      }
      setUploadProgress(null);
      const noun = done === 1 ? "file" : "files";
      if (firstError) {
        showNotice(`Downloaded ${done} ${noun} — ${firstError}`);
      } else {
        showNotice(`Downloaded ${done} ${noun}`);
      }
    },
    [requestRoot, projectHost, showNotice],
  );

  const downloadArchive = useCallback(
    async (paths: string[], format: "zip" | "tgz") => {
      if (paths.length === 0) return;
      setUploadProgress("Downloading archive…");
      try {
        const response = await api.fsArchiveStream(paths.map(anchorPath), format, requestRoot, projectHost);
        const name = archiveNameFromResponse(response, format);
        await saveResponseAsFile(response, name);
        showNotice(`Downloaded ${name}`);
      } catch (err) {
        // Kept as a notice, like the per-file download errors above.
        console.error("File tree archive download error:", err);
        showNotice(`Error: ${(err as Error).message}`);
      } finally {
        setUploadProgress(null);
      }
    },
    [requestRoot, projectHost, showNotice],
  );

  const compressArchive = useCallback(
    async (paths: string[], format: "zip" | "tgz") => {
      if (paths.length === 0) return;
      await runFs(
        () => api.fsCompress(paths.map(anchorPath), format, requestRoot, projectHost),
        `Compressed as ${format.toUpperCase()}`,
      );
    },
    [requestRoot, projectHost, runFs],
  );

  const confirmDelete = useCallback(async () => {
    const paths = pendingDelete;
    if (!paths || paths.length === 0) return;
    const ok = await runFs(async () => {
      await api.fsDelete(paths.map(anchorPath), requestRoot, projectHost);
      window.dispatchEvent(
        new CustomEvent("ocode:fs-delete", { detail: { paths, projectRoot: activeRoot, ...(projectHost ? { host: projectHost } : {}) } }),
      );
    });
    // Close and prune the selection only on success; on failure keep the dialog
    // open so the user can retry after seeing the error notice.
    if (ok) {
      setPendingDelete(null);
      setSelectedPaths((prev) => {
        if (prev.size === 0) return prev;
        const next = new Set(prev);
        for (const p of paths) next.delete(p);
        return next;
      });
    }
  }, [pendingDelete, activeRoot, projectHost, runFs]);

  // The one rename call, shared by the Rename dialog and the inline editor.
  const performRename = (path: string, value: string) => {
    runFs(async () => {
      const res = (await api.fsRename(anchorPath(path), value, requestRoot, projectHost)) as { path?: string };
      const dir = path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "";
      const newPath = res?.path ?? (dir ? `${dir}/${value}` : value);
      window.dispatchEvent(new CustomEvent("ocode:fs-rename", { detail: { oldPath: path, newPath, projectRoot: activeRoot, ...(projectHost ? { host: projectHost } : {}) } }));
    });
  };

  const menu: FileMenuActions = {
    isGitRepo,
    selectedPaths,
    clipboard,
    toggleSelect,
    rangeSelect,
    deselectRange,
    setSelection: (paths) => setSelectedPaths(new Set(paths)),
    setFocus: (node) => setFocusNode(node),
    open: (p) => onOpenFile(p, activeRoot),
    refreshVelo: refreshVeloStatus,
    openHistory:
      veloEnabled && onOpenVeloHistory && veloBrowseRoot
        ? (p) => onOpenVeloHistory(p, veloBrowseRoot)
        : undefined,
    // Reveal runs on the LOCAL server host (no remote branch), so it is only
    // offered for a local project — see canReveal below.
    reveal: async (p) => {
      try {
        await api.revealInFileManager(p, activeRoot);
        showNotice(`Opened in ${fileManagerLabel(serverPlatform)}`);
      } catch (err) {
        showNotice(`Error: ${(err as Error).message}`);
      }
    },
    fileManager: fileManagerLabel(serverPlatform),
    canReveal: !projectHost,
    startTerminalHere: (p) => onStartTerminalHere?.(p),
    // Undefined without a handler, so the "Start chat here" item is hidden
    // (the menu tests `menu.startChatHere` for truthiness).
    startChatHere: onStartChatHere ? (p) => onStartChatHere(p) : undefined,
    copyPath: async (p) => {
      try {
        if (navigator.clipboard?.writeText) {
          await navigator.clipboard.writeText(p);
          showNotice("Path copied");
          return;
        }
      } catch {
        // fall through
      }
      const ta = document.createElement("textarea");
      ta.value = p;
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      try {
        document.execCommand("copy");
        showNotice("Path copied");
      } catch {
        showNotice("Copy failed");
      }
      ta.remove();
    },
    copy: (paths) => {
      appClipboardStaleRef.current = false;
      setClipboard({ op: "copy", paths });
      showNotice(`Copied ${paths.length} item(s)`);
    },
    cut: (paths) => {
      appClipboardStaleRef.current = false;
      setClipboard({ op: "cut", paths });
      showNotice(`Cut ${paths.length} item(s)`);
    },
    download: (paths) => {
      void downloadFiles(paths);
    },
    downloadArchive: (paths, format) => {
      void downloadArchive(paths, format);
    },
    compressArchive: (paths, format) => {
      void compressArchive(paths, format);
    },
    paste: (destDir) => {
      if (!clipboard) return;
      const cut = clipboard.op === "cut";
      const paths = [...clipboard.paths];
      const verb = cut ? "Moved" : "Copied";
      const destLabel = pasteDestinationLabel(activeRoot ?? projectPath ?? "", destDir);
      const count = `${paths.length} item${paths.length === 1 ? "" : "s"}`;
      void runFs(async () => {
        if (cut) {
          await api.fsMove(paths.map(anchorPath), destDir, requestRoot, projectHost);
          setClipboard(null);
          window.dispatchEvent(new CustomEvent("ocode:fs-delete", { detail: { paths, projectRoot: activeRoot, ...(projectHost ? { host: projectHost } : {}) } }));
        } else {
          await api.fsCopy(paths.map(anchorPath), destDir, requestRoot, projectHost);
        }
      }, `${verb} ${count} to ${destLabel}`);
    },
    remove: (paths) => {
      // Snapshot into dialog state; selection can change while the dialog is open.
      setPendingDelete(paths);
    },
    rename: (path) => {
      const name = path.split("/").pop() || "";
      setPrompt({
        title: "Rename",
        label: "New name",
        defaultValue: name,
        onConfirm: (value) => {
          setPrompt(null);
          if (!value) return;
          performRename(path, value);
        },
      });
    },
    renamingPath,
    beginInlineRename: (path) => {
      renameFocusRef.current = path;
      setRenamingPath(path);
    },
    commitInlineRename: (path, value) => {
      setRenamingPath(null);
      // The row button re-renders after setRenamingPath; restore on the next
      // tick so the replaced <div> is back to the interactive <button>.
      queueMicrotask(restoreRenameFocus);
      const next = value.trim();
      if (!next || next === (path.split("/").pop() || "")) return;
      performRename(path, next);
    },
    cancelInlineRename: () => {
      setRenamingPath(null);
      queueMicrotask(restoreRenameFocus);
    },
    newFile: (dir) => {
      setPrompt({
        title: "New file",
        label: "File name",
        defaultValue: "newfile.txt",
        onConfirm: (value) => {
          setPrompt(null);
          if (!value) return;
          runFs(() => api.fsNewFile(`${dir}/${value}`, requestRoot, projectHost));
        },
      });
    },
    newFolder: (dir) => {
      setPrompt({
        title: "New folder",
        label: "Folder name",
        defaultValue: "newfolder",
        onConfirm: (value) => {
          setPrompt(null);
          if (!value) return;
          runFs(() => api.fsNewFolder(`${dir}/${value}`, requestRoot, projectHost));
        },
      });
    },
    duplicate: (paths) =>
      runFs(async () => {
        for (const p of paths) await api.fsDuplicate(anchorPath(p), requestRoot, projectHost);
      }),
    secret: (path, name, isDir, mode) => setSecretAction({ path, name, isDir, mode }),
    gitStage: (paths) => runGit((p) => api.gitStage(p, requestRoot, projectHost), paths),
    gitUnstage: (paths) => runGit((p) => api.gitUnstage(p, requestRoot, projectHost), paths),
    gitDiscard: (paths) => runGit((p) => api.gitDiscard(p, requestRoot, projectHost), paths),
    gitStash: (paths) =>
      setPrompt({
        title: "Stash changes",
        label: "Stash message (optional)",
        defaultValue: "",
        onConfirm: (value) => {
          setPrompt(null);
          runGit((p) => api.gitStash(value, p, requestRoot, projectHost), paths);
        },
      }),
    gitCommit: (paths) =>
      setPrompt({
        title: "Commit changes",
        label: "Commit message",
        defaultValue: "",
        onConfirm: (value) => {
          setPrompt(null);
          if (!value) {
            showNotice("Commit message required");
            return;
          }
          runGit((p) => api.gitCommit(value, p, requestRoot, projectHost), paths);
        },
      }),
  };

  // The root currently being browsed: the paste destination for the explicit
  // "paste to project root" affordances (empty-area/root menus, toolbar) and
  // the fallback when no single row is focused.
  const treeRoot = requestRoot;
  // "2 items · copy" for the toolbar tooltip, so the user can see what a paste
  // would apply before clicking.
  const clipboardSummary = clipboard
    ? `${clipboard.paths.length} item${clipboard.paths.length === 1 ? "" : "s"} · ${clipboard.op}`
    : "";

  // Right-clicking blank space below the rows (or the columns-view root
  // header) targets the PROJECT ROOT. Radix composes this outer trigger with
  // the per-node triggers inside it: a node's menu calls preventDefault, and
  // composeEventHandlers skips this handler when the event was already
  // handled, so a row never opens both menus.
  const rootMenuItems = (
    <>
      <ContextMenuItem
        disabled={!clipboard || !treeRoot}
        onSelect={() => treeRoot && menu.paste(treeRoot)}
      >
        <Clipboard className="w-3.5 h-3.5 mr-2" /> Paste to project root
      </ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem disabled={!treeRoot} onSelect={() => treeRoot && menu.newFile(treeRoot)}>
        <FilePlus2 className="w-3.5 h-3.5 mr-2" /> New file…
      </ContextMenuItem>
      <ContextMenuItem disabled={!treeRoot} onSelect={() => treeRoot && menu.newFolder(treeRoot)}>
        <FolderPlus className="w-3.5 h-3.5 mr-2" /> New folder…
      </ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem onSelect={refresh}>
        <RefreshCw className="w-3.5 h-3.5 mr-2" /> Refresh
      </ContextMenuItem>
    </>
  );

  // ---- clipboard shortcuts ------------------------------------------------
  // Cmd/Ctrl+C and Cmd/Ctrl+X copy/cut the selection. Cmd/Ctrl+V is owned by
  // the native `paste` event — the only channel that can also carry files
  // copied in Finder/Explorer — with a short keydown fallback timer for a
  // webview that never dispatches it. preventDefault on V is deliberately
  // absent: it would suppress the paste event and with it every file paste.
  //
  // The gate is "the last pointer interaction landed inside this pane", not
  // document.activeElement: WebKit does not focus a <button> on click, so a
  // focus-based gate makes the shortcuts dead in the desktop shell. The Files
  // pane is mounted with forceMount, hence the offsetParent check as well.
  const selectionForClipboard = useCallback((): string[] => {
    if (selectedPaths.size > 0) return Array.from(selectedPaths);
    return selectedPath ? [selectedPath] : [];
  }, [selectedPaths, selectedPath]);

  const clipboardOpsRef = useRef<{
    copy: () => void;
    cut: () => void;
    paste: () => void;
    hasClipboard: boolean;
    isClipboardStale: () => boolean;
    upload: (files: File[]) => void;
    hasSelection: () => boolean;
  }>({
    copy: () => {},
    cut: () => {},
    paste: () => {},
    hasSelection: () => false,
    hasClipboard: false,
    isClipboardStale: () => false,
    upload: (_files: File[]) => {},
  });
  clipboardOpsRef.current = {
    copy: () => {
      const paths = selectionForClipboard();
      if (paths.length > 0) menu.copy(paths);
    },
    cut: () => {
      const paths = selectionForClipboard();
      if (paths.length > 0) menu.cut(paths);
    },
    paste: () => {
      const dest = pasteDestination(treeRoot, focusNode, selectedPaths.size);
      if (dest) menu.paste(dest);
    },
    hasSelection: () => selectionForClipboard().length > 0,
    hasClipboard: clipboard !== null,
    // Read through the ref: leaving the window flips it with no re-render, so
    // a snapshot value here would still report "fresh" when it matters.
    isClipboardStale: () => appClipboardStaleRef.current,
    upload: (files) => {
      const dest = pasteDestination(treeRoot, focusNode, selectedPaths.size);
      if (dest) void uploadFiles(files, dest);
    },
  };

  const treePaneRef = useRef<HTMLDivElement | null>(null);
  const engagedRef = useRef(false);
  const pasteFallbackTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const lastInternalPasteAt = useRef(0);

  useEffect(() => {
    const pane = () => treePaneRef.current;
    const isEditableTarget = (t: EventTarget | null) =>
      t instanceof Element &&
      t.closest("input, textarea, select, [contenteditable], .monaco-editor, .terminal-host") !== null;
    const engaged = () => {
      const el = pane();
      if (!engagedRef.current || el === null) return false;
      // The Files pane is mounted with forceMount and merely hidden (Tailwind
      // `hidden` on an ancestor) while another tab is in front, so a pane that
      // is not rendered must not swallow the shortcut. offsetParent is null in
      // jsdom (no layout engine), hence the class fallback.
      return el.offsetParent !== null || el.closest(".hidden, [hidden]") === null;
    };
    const onPointerDown = (e: PointerEvent) => {
      const el = pane();
      engagedRef.current = el !== null && e.target instanceof Node && el.contains(e.target);
    };
    const cancelFallback = () => {
      if (pasteFallbackTimer.current !== null) {
        clearTimeout(pasteFallbackTimer.current);
        pasteFallbackTimer.current = null;
      }
    };
    const pasteInternalNow = () => {
      const now = Date.now();
      // The desktop shell delivers one Cmd+V through two routes (its native
      // Edit-menu role and the key's default action), and the fallback timer
      // can race the event. One paste per keystroke, as in TerminalPanel.
      if (now - lastInternalPasteAt.current < PASTE_DEDUPE_MS) return;
      lastInternalPasteAt.current = now;
      clipboardOpsRef.current.paste();
    };
    // Cmd/Ctrl+C/X belong to the tree only when it has a selection and the user
    // has not selected native text (the browser's own copy must win then). The
    // check runs before preventDefault so an unclaimed key keeps its default.
    const treeOwnsCopyKey = () => {
      const sel = window.getSelection();
      const nativeTextSelected = sel !== null && !sel.isCollapsed;
      return !nativeTextSelected && clipboardOpsRef.current.hasSelection();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (!engaged() || e.defaultPrevented) return;
      if (!(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey) return;
      if (isEditableTarget(e.target)) return;
      const key = e.key.toLowerCase();
      if (key === "c") {
        if (!treeOwnsCopyKey()) return;
        e.preventDefault();
        clipboardOpsRef.current.copy();
        return;
      }
      if (key === "x") {
        if (!treeOwnsCopyKey()) return;
        e.preventDefault();
        clipboardOpsRef.current.cut();
        return;
      }
      if (key === "v") {
        cancelFallback();
        pasteFallbackTimer.current = setTimeout(() => {
          pasteFallbackTimer.current = null;
          pasteInternalNow();
        }, PASTE_EVENT_FALLBACK_MS);
      }
    };
    const onPaste = (e: ClipboardEvent) => {
      if (!engaged() || isEditableTarget(e.target)) return;
      // A paste event arrived for this keystroke, so the fallback must not fire.
      cancelFallback();
      const data = e.clipboardData;
      const files = data ? Array.from(data.files ?? []) : [];
      // A copied FOLDER reaches the page as a file-less directory entry, which
      // the browser cannot read — say so instead of silently pasting nothing.
      const hasFolder = data ? transferHasFolder(data) : false;
      if (hasFolder) {
        setUploadProgress(null);
        showNotice("Folders can't be pasted — copy the files inside instead");
        return;
      }
      if (files.length > 0) {
        const ops = clipboardOpsRef.current;
        if (ops.hasClipboard && !ops.isClipboardStale()) {
          // Copied in this app and never left it: the in-app clipboard is what
          // the user means, so a stray OS file does not hijack the paste.
          pasteInternalNow();
          return;
        }
        ops.upload(files);
        return;
      }
      pasteInternalNow();
    };

    document.addEventListener("pointerdown", onPointerDown, true);
    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("paste", onPaste);
    return () => {
      cancelFallback();
      document.removeEventListener("pointerdown", onPointerDown, true);
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("paste", onPaste);
    };
  }, []);

  // Leaving the window makes the OS clipboard the more likely paste intent: a
  // user who copies a file in Finder/Explorer and comes back must not have the
  // stale in-app clipboard win.
  useEffect(() => {
    const onBlur = () => {
      appClipboardStaleRef.current = true;
    };
    window.addEventListener("blur", onBlur);
    return () => window.removeEventListener("blur", onBlur);
  }, []);

  // Never keep uploading into a project the user already left.
  useEffect(() => {
    uploadAbortRef.current?.abort();
    uploadAbortRef.current = null;
    setUploadProgress(null);
  }, [activeRoot, projectHost]);

  // Drag OS files onto the tree to upload them. Only a "Files" drag is claimed,
  // so drags of tree rows and text pass straight through. A folder row takes the
  // files, a file row sends them beside itself, and empty space lands in the root.
  const onTreeFileDragEnter = (e: React.DragEvent) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    dragDepthRef.current++;
    setFileDragOver(true);
  };
  const onTreeFileDragLeave = (e: React.DragEvent) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    dragDepthRef.current--;
    if (dragDepthRef.current === 0) setFileDragOver(false);
  };
  const onTreeFileDragOver = (e: React.DragEvent) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
  };
  const onTreeFileDrop = (e: React.DragEvent) => {
    if (!e.dataTransfer.types.includes("Files")) return;
    e.preventDefault();
    dragDepthRef.current = 0;
    setFileDragOver(false);
    if (transferHasFolder(e.dataTransfer)) {
      showNotice("Folders can't be added — drop the files inside instead");
      return;
    }
    const files = Array.from(e.dataTransfer.files);
    if (files.length > 0) uploadFiles(files, dropDestination(treeRoot, e.target));
  };

  return (
    <div className="flex flex-col h-full">
      {openFolderOpen && (
        <OpenFolderDialog
          open
          onOpenChange={setOpenFolderOpen}
          onSubmit={openFolderGrant}
          projectHost={projectHost}
        />
      )}
      {(uploadProgress ?? notice) && (
        <div className="px-3 py-1 text-[11px] bg-accent text-accent-foreground border-b border-border shrink-0">
          {uploadProgress ?? notice}
        </div>
      )}
      <div className="flex items-center px-3 h-9 border-b border-border shrink-0 gap-2">
        <h3 className="text-xs font-medium text-muted-foreground shrink-0">Files</h3>
        {selectedPaths.size > 0 && (
          <button
            type="button"
            onClick={() => setSelectedPaths(new Set())}
            className="text-[11px] text-muted-foreground hover:text-foreground shrink-0"
            title="Clear selection"
          >
            {selectedPaths.size} selected ✕
          </button>
        )}
        <Select
          value={activeRoot}
          onValueChange={(v) => (v === OPEN_FOLDER_ITEM ? setOpenFolderOpen(true) : setActiveRoot(v))}
        >
          <SelectTrigger className="h-6 w-auto min-w-0 max-w-[45%] text-xs px-2 gap-1 border-none bg-transparent">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {rootOptions.map((o) => (
              <SelectItem key={o.path} value={o.path} className="text-xs">
                {o.label}
              </SelectItem>
            ))}
            <SelectItem value={OPEN_FOLDER_ITEM} className="text-xs">
              Open folder…
            </SelectItem>
          </SelectContent>
        </Select>
        <div className="flex-1" />
        {clipboard && (
          <button
            type="button"
            onClick={() => treeRoot && menu.paste(treeRoot)}
            disabled={!treeRoot}
            title={`Paste to project root — ${clipboardSummary}`}
            aria-label="Paste to project root"
            className="p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground transition-colors rounded-md disabled:opacity-50 shrink-0"
          >
            <Clipboard className="h-3.5 w-3.5" />
          </button>
        )}
        {onRequestOpenOutsideProject && (
          <button
            type="button"
            onClick={onRequestOpenOutsideProject}
            title="Open a file outside the project"
            aria-label="Open a file outside the project"
            className="p-1.5 text-muted-foreground hover:text-foreground transition-colors rounded-md shrink-0"
          >
            <FolderOpen className="h-3.5 w-3.5" />
          </button>
        )}
        <button
          type="button"
          onClick={refresh}
          disabled={refreshing}
          title="Refresh file tree"
          aria-label="Refresh file tree"
          className="p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground transition-colors rounded-md disabled:opacity-50 shrink-0"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? "animate-spin" : ""}`} />
        </button>
        <div className="flex items-center rounded-md border border-border overflow-hidden shrink-0" role="group" aria-label="View mode">
          <button
            type="button"
            title="List view"
            aria-label="List view"
            aria-pressed={viewMode === "tree"}
            onClick={() => setViewMode("tree")}
            className={`p-1.5 transition-colors ${viewMode === "tree" ? "bg-accent text-accent-foreground" : "text-muted-foreground hover:bg-muted hover:text-foreground"}`}
          >
            <List className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            title="Column view"
            aria-label="Column view"
            aria-pressed={viewMode === "columns"}
            onClick={() => setViewMode("columns")}
            className={`p-1.5 transition-colors ${viewMode === "columns" ? "bg-accent text-accent-foreground" : "text-muted-foreground hover:bg-muted hover:text-foreground"}`}
          >
            <Columns2 className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
      <div className="px-2 py-1.5 border-b border-border shrink-0 space-y-1.5">
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={toggleShowHiddenFiles}
            aria-pressed={showHiddenFiles}
            title={showHiddenFiles ? "Showing hidden and ignored files (click to hide)" : "Showing normal files only (click to show hidden/ignored)"}
            className={`flex items-center gap-1 shrink-0 h-7 px-2 text-[11px] font-medium rounded border transition-colors ${showHiddenFiles ? "bg-amber-500/20 text-amber-600 border-amber-500/30" : "bg-transparent text-muted-foreground border-border hover:bg-muted hover:text-foreground"}`}
          >
            {showHiddenFiles ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
            <span>Hidden files</span>
          </button>
          <button
            type="button"
            onClick={() => setSearchMode(searchMode === "content" ? "path" : "content")}
            className={`shrink-0 h-7 px-2 text-[11px] font-medium rounded border transition-colors ${
              searchMode === "content"
                ? "bg-accent text-accent-foreground border-border"
                : "bg-transparent text-muted-foreground border-border hover:bg-accent hover:text-accent-foreground"
            }`}
            title={searchMode === "content" ? "Searching file contents (click for path filter)" : "Filtering by path (click for content search)"}
          >
            {searchMode === "content" ? "Content" : "Path"}
          </button>
          <div className="relative flex-1">
            <Search className="absolute left-2 top-1/2 -translate-y-1/2 w-3.5 h-3.5 text-muted-foreground/50 pointer-events-none" />
            <Input
              ref={searchInputRef}
              value={searchMode === "path" ? keyword : contentQuery}
              onChange={(e) => (searchMode === "path" ? setKeyword(e.target.value) : setContentQuery(e.target.value))}
              placeholder={searchMode === "content" ? "Search file contents..." : "Filter by keywords..."}
              className="h-7 pl-7 pr-7 text-xs"
            />
            {(searchMode === "path" ? keyword : contentQuery) && (
              <button
                type="button"
                onClick={() => (searchMode === "path" ? setKeyword("") : setContentQuery(""))}
                className="absolute right-1 top-1/2 -translate-y-1/2 p-1 rounded hover:bg-accent text-muted-foreground hover:text-accent-foreground"
                aria-label="Clear filter"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            )}
          </div>
        </div>
        {searchMode === "content" && (
          <div className="flex gap-1">
            <Input
              value={contentExts}
              onChange={(e) => setContentExts(e.target.value)}
              placeholder="*.go,*.ts include"
              title="Filter by extensions (comma-separated). Example: *.go,*.ts"
              className="h-7 text-xs flex-1"
              aria-label="Include extensions"
            />
            <Input
              value={contentIgnore}
              onChange={(e) => setContentIgnore(e.target.value)}
              placeholder="*.log,*.min.js ignore"
              title="Ignore files by wildcard (comma-separated globs, * and **). Example: *.log,dist/**"
              className="h-7 text-xs flex-1"
              aria-label="Ignore patterns"
            />
          </div>
        )}
        {searchMode === "content" && (
          <div className="flex gap-1 flex-wrap">
            <button
              type="button"
              onClick={() => setContentRegex((v) => !v)}
              aria-pressed={contentRegex}
              aria-label="Use regular expression"
              title={contentRegex ? "Regex: on (query is a regular expression)" : "Regex: off (literal search)"}
              className={`h-7 px-2 text-[11px] font-mono rounded border transition-colors ${contentRegex ? "bg-accent text-accent-foreground border-border" : "bg-transparent text-muted-foreground border-border hover:bg-accent hover:text-accent-foreground"}`}
            >
              .*
            </button>
            <button
              type="button"
              onClick={() => setContentCaseSensitive((v) => !v)}
              aria-pressed={contentCaseSensitive}
              aria-label="Match case"
              title={contentCaseSensitive ? "Match case: on (case-sensitive)" : "Match case: off (case-insensitive)"}
              className={`h-7 px-2 text-[11px] font-mono rounded border transition-colors ${contentCaseSensitive ? "bg-accent text-accent-foreground border-border" : "bg-transparent text-muted-foreground border-border hover:bg-accent hover:text-accent-foreground"}`}
            >
              Aa
            </button>
            <button
              type="button"
              onClick={() => setContentWholeWord((v) => !v)}
              aria-pressed={contentWholeWord}
              aria-label="Match whole word"
              title={contentWholeWord ? "Whole word: on" : "Whole word: off"}
              className={`h-7 px-2 text-[11px] font-mono rounded border transition-colors ${contentWholeWord ? "bg-accent text-accent-foreground border-border" : "bg-transparent text-muted-foreground border-border hover:bg-accent hover:text-accent-foreground"}`}
            >
              "ab"
            </button>
            <button
              type="button"
              onClick={() => setContentIncludeIgnored((v) => !v)}
              aria-pressed={contentIncludeIgnored}
              aria-label="Include ignored files"
              title={contentIncludeIgnored ? "Ignored: included (searches hidden/.gitignore files)" : "Ignored: excluded (skips hidden files)"}
              className={`h-7 px-2 text-[11px] font-medium rounded border transition-colors ${contentIncludeIgnored ? "bg-accent text-accent-foreground border-border" : "bg-transparent text-muted-foreground border-border hover:bg-accent hover:text-accent-foreground"}`}
            >
              {contentIncludeIgnored ? "⊕ ignored" : "⊘ ignored"}
            </button>
            {(contentExts || contentIgnore || contentRegex || contentCaseSensitive || contentWholeWord || contentIncludeIgnored) && (
              <button
                type="button"
                onClick={() => {
                  setContentExts("");
                  setContentIgnore("");
                  setContentRegex(false);
                  setContentCaseSensitive(false);
                  setContentWholeWord(false);
                  setContentIncludeIgnored(false);
                }}
                title="Clear filters"
                className="h-7 px-2 text-[11px] rounded border bg-transparent text-muted-foreground border-border hover:bg-accent hover:text-accent-foreground"
              >
                Clear
              </button>
            )}
          </div>
        )}
        <div className="text-[11px] text-muted-foreground/70 hidden sm:block">
          {searchMode === "content" ? "Tip: Ctrl+F toggles content search · wildcards * and ** in ignore · filters persist per project" : "Tip: checkbox or ⌘/Ctrl-click to multi-select · right-click for actions"}
        </div>
        {isFiltering && searchMode === "path" && (
          <div className="mt-1 flex items-center gap-1 text-[11px] text-muted-foreground truncate">
            {fullTreeLoading ? (
              <>
                <Loader2 className="h-3 w-3 shrink-0 animate-spin" aria-label="Searching files" />
                Searching…
              </>
            ) : (
              `${filteredCount} match${filteredCount === 1 ? "" : "es"}${fullTreeTruncated ? " — results may be incomplete (truncated)" : ""}`
            )}
          </div>
        )}
        {searchMode === "content" && contentQuery.trim().length >= 2 && (
          <div className="mt-1 text-[11px] text-muted-foreground truncate">
            {contentLoading
              ? "Searching contents…"
              : contentResults
                ? `${contentResults.length} match${contentResults.length === 1 ? "" : "es"}${contentCapped ? " (capped — more may exist)" : ""}`
                : ""}
          </div>
        )}
      </div>
      <ContextMenu>
        <ContextMenuTrigger asChild>
          <div
            ref={treePaneRef}
            className={`flex flex-1 min-h-0 flex-col ${fileDragOver ? "ring-1 ring-inset ring-accent" : ""}`}
            onDragEnter={onTreeFileDragEnter}
            onDragLeave={onTreeFileDragLeave}
            onDragOver={onTreeFileDragOver}
            onDrop={onTreeFileDrop}
          >
      <ScrollArea className="flex-1" ref={useCallback((el: HTMLDivElement | null) => {
        scrollViewportRef.current = el ? el.querySelector<HTMLDivElement>("[data-radix-scroll-area-viewport]") : null;
      }, [])}>
        {searchMode === "content" && contentQuery.trim().length >= 2 ? (
          contentLoading && (!contentResults || contentResults.length === 0) ? (
            <div className="flex items-center justify-center py-12 text-xs text-muted-foreground gap-2">
              <Loader2 className="w-4 h-4 animate-spin" />
              Searching contents…
            </div>
          ) : contentRipgrepMissing ? (
            <RipgrepMissingNotice message={contentRipgrepMissing} />
          ) : !contentResults || contentResults.length === 0 ? (
            <div className="px-4 py-12 text-center text-xs text-muted-foreground">No matching content</div>
          ) : (
            <div className="py-1" key={refreshKey}>
              {contentResults.map((r, idx) => (
                <button
                  key={`${r.path}:${r.line}:${idx}`}
                  onClick={() => {
                    setSelectedPath(r.path);
                    onOpenFile(r.path, activeRoot, r.line, contentQuery.trim());
                  }}
                  className={`w-full text-left px-3 py-1.5 hover:bg-muted transition-colors border-l-2 ${
                    selectedPath === r.path ? "bg-muted border-border" : "border-transparent"
                  }`}
                  title={r.text}
                >
                  <div className="text-[11px] font-mono text-amber-300 truncate">{r.path}:{r.line}</div>
                  <div className="text-xs text-foreground font-mono mt-0.5 whitespace-pre-wrap break-words" style={{ wordBreak: "break-all" }}>
                    {highlightKeywords(r.text, contentKeywords)}
                  </div>
                </button>
              ))}
              {contentLoading && (
                <div className="flex items-center justify-center py-2 text-xs text-muted-foreground gap-2">
                  <Loader2 className="w-3 h-3 animate-spin" /> Streaming more results…
                </div>
              )}
              {!contentLoading && !contentCapped && contentResults.length > 0 && (
                <div className="text-center py-2 text-[11px] text-muted-foreground/60">— end of results —</div>
              )}
            </div>
          )
        ) : loading ? (
          <div className="flex items-center justify-center py-12 text-xs text-muted-foreground">Loading…</div>
        ) : !(activeRoot ?? projectPath) ? (
          <div className="px-4 py-12 text-center text-xs text-muted-foreground">
            <FolderOpen className="w-8 h-8 mx-auto mb-2 text-muted-foreground/60" />
            <p>No project added yet</p>
            <p className="mt-1">Add a project from the sidebar to browse files</p>
          </div>
        ) : isFiltering ? (
          !filteredTree || filteredTree.length === 0 ? (
            <div className="px-4 py-12 text-center text-xs text-muted-foreground">No matching files</div>
          ) : (
            <div className="py-1">
              {filteredTree.map((node) => (
                <TreeNode
                  key={node.path}
                  node={node}
                  siblings={filteredTree}
                  showHiddenFiles={showHiddenFiles}
                  depth={0}
                  selectedPath={selectedPath}
                  lastClickedPath={lastClickedPath}
                  onPlainClick={onPlainClick}
                  projectRoot={activeRoot}
                  projectHost={projectHost}
                  forceExpanded
                  menu={menu}
                  includedPaths={includedSet}
                  generation={refreshKey}
                  revealTarget={revealTarget}
                  revealFlash={revealFlash}
                  onRevealed={completeReveal}
                  onRevealMiss={onRevealMiss}
                />
              ))}
            </div>
          )
        ) : tree.length === 0 ? (
          <div className="px-4 py-12 text-center text-xs text-muted-foreground">No files</div>
        ) : viewMode === "columns" ? (
          <div className="flex flex-1 overflow-hidden min-h-0">
            <div ref={columnScrollRef} className="flex flex-1 overflow-x-auto overflow-y-hidden">
              {columns.length === 0 ? (
                <div className="flex items-center justify-center flex-1 text-xs text-muted-foreground">Loading…</div>
              ) : (
                columns.map((col, colIdx) => {
                  const colSelected = columnSelections[colIdx] ?? null;
                  const columnHeader = (
                    <>
                      <span className="truncate flex-1 text-left">
                        {colIdx === 0 ? (activeRoot?.split("/").pop() || col.path?.split("/").pop() || "Root") : col.path.split("/").pop() || col.path}
                      </span>
                      {col.loading && <Loader2 className="w-3 h-3 shrink-0 animate-spin" />}
                    </>
                  );
                  return (
                    <div
                      key={`${col.path}-${colIdx}`}
                      className="w-[200px] min-w-[180px] max-w-[260px] shrink-0 border-r border-border flex flex-col overflow-hidden bg-background"
                    >
                      {colIdx === 0 ? (
                        <ContextMenu>
                          <ContextMenuTrigger asChild>
                            <div
                              className="px-2 py-1.5 text-[11px] font-medium text-muted-foreground border-b border-border bg-muted/30 truncate shrink-0 flex items-center gap-1 text-left"
                              title={col.path || "/"}
                            >
                              {columnHeader}
                            </div>
                          </ContextMenuTrigger>
                          <ContextMenuContent>{rootMenuItems}</ContextMenuContent>
                        </ContextMenu>
                      ) : (
                        <div
                          className="px-2 py-1.5 text-[11px] font-medium text-muted-foreground border-b border-border bg-muted/30 truncate shrink-0 flex items-center gap-1 text-left"
                          title={col.path || "/"}
                        >
                          {columnHeader}
                        </div>
                      )}
                      <div className="flex-1 overflow-y-auto overflow-x-hidden">
                        {col.loading && !col.nodes ? (
                          <div className="flex items-center justify-center py-8 text-xs text-muted-foreground gap-1.5">
                            <Loader2 className="w-3.5 h-3.5 animate-spin" /> Loading…
                          </div>
                        ) : col.error ? (
                          <div className="px-3 py-4 text-xs text-red-400 text-center">{col.error}</div>
                        ) : !col.nodes || col.nodes.length === 0 ? (
                          <div className="px-3 py-8 text-center text-xs text-muted-foreground">Empty folder</div>
                        ) : (
                          <div className="py-1">
                            {col.nodes.map((node) => {
                              const isSelected = colSelected === node.path;
                              const isActiveFile = selectedPath === node.path && !node.is_dir;
                              const rowBase = "flex items-center gap-1.5 px-2 py-1 text-xs w-full text-left truncate transition-colors";
                              const rowState = isSelected || isActiveFile ? "bg-accent text-accent-foreground" : "hover:bg-muted text-foreground";
                              const isDir = node.is_dir;
                              return (
                                <ContextMenu
                                  key={node.path}
                                  onOpenChange={(open) => {
                                    if (open) {
                                      menu.refreshVelo?.();
                                      if (!selectedPaths.has(node.path)) {
                                        setSelectedPaths(new Set([node.path]));
                                        setSelectedPath(node.path);
                                      }
                                    }
                                  }}
                                >
                                  <ContextMenuTrigger asChild>
                                    {menu.renamingPath === node.path ? (
                                      <div data-tree-path={normalizeTreePath(node.path)} className={`${rowBase} ${rowState}`}>
                                        <FileIcon name={node.name} isDir={isDir} expanded={isSelected && isDir} />
                                        <InlineRenameInput
                                          name={node.name}
                                          onCommit={(value) => menu.commitInlineRename(node.path, value)}
                                          onCancel={menu.cancelInlineRename}
                                        />
                                      </div>
                                    ) : (
                                      <button
                                        type="button"
                                        data-tree-path={normalizeTreePath(node.path)}
                                        data-tree-dir={isDir ? "" : undefined}
                                        onClick={(e) => {
                                          if (isInlineRenameClick(e, node.path, isDir, selectedPaths, selectedPath)) {
                                            menu.beginInlineRename(node.path);
                                            return;
                                          }
                                          menu.setFocus({ path: node.path, isDir });
                                          handleColumnSelect(colIdx, node);
                                        }}
                                        className={`${rowBase} ${rowState}`}
                                        title={node.path}
                                      >
                                        <FileIcon name={node.name} isDir={isDir} expanded={isSelected && isDir} />
                                        <span data-tree-name="" className="truncate flex-1 min-w-0 text-left">{node.name}</span>
                                        {isDir ? (
                                          <ChevronRight className={`w-3 h-3 shrink-0 ${isSelected ? "text-accent-foreground" : "text-muted-foreground"}`} />
                                        ) : (
                                          <>
                                            {node.git_status && <GitBadge status={node.git_status} />}
                                            {includedSet.has(node.path) && (
                                              <span
                                                title="Included in chat context — uncheck in the file preview to remove"
                                                className="ml-1 w-1.5 h-1.5 rounded-full bg-blue-500 shrink-0"
                                                aria-label="Included in chat context"
                                              />
                                            )}
                                          </>
                                        )}
                                      </button>
                                    )}
                                  </ContextMenuTrigger>
                                  <ContextMenuContent>
                                    {(() => {
                                      const effectivePaths = selectedPaths.has(node.path)
                                        ? Array.from(selectedPaths)
                                        : [node.path];
                                      const flags = gitFlags(node.git_status);
                                      const stageEnabled = isDir || flags.working;
                                      const unstageEnabled = isDir || flags.staged;
                                      const discardEnabled = isDir || (flags.working && flags.tracked);
                                      const requestPath = treePathForRequest(activeRoot, node.path);
                                      return (
                                        <>
                                          <ContextMenuItem onSelect={() => menu.open(node.path)}>
                                            <File className="w-3.5 h-3.5 mr-2" /> Open
                                          </ContextMenuItem>
                                          {!isDir && menu.openHistory && (
                                            <ContextMenuItem onSelect={() => menu.openHistory?.(node.path)}>
                                              <History className="w-3.5 h-3.5 mr-2" /> History
                                            </ContextMenuItem>
                                          )}
                                          {!isDir && previewKindForPath(node.path) && (
                                            <ContextMenuItem onSelect={() => dispatchOpenPreview(node.path, 1, activeRoot, projectHost)}>
                                              <Eye className="w-3.5 h-3.5 mr-2" /> Preview in sidebar
                                            </ContextMenuItem>
                                          )}
                                          <ContextMenuItem onSelect={() => menu.copyPath(effectivePaths.map((p) => treePathForRequest(activeRoot, p)).join("\n"))}>
                                            <Link2 className="w-3.5 h-3.5 mr-2" /> Copy path
                                          </ContextMenuItem>
                                          {isDir && menu.startTerminalHere && (
                                            <ContextMenuItem onSelect={() => menu.startTerminalHere?.(requestPath)}>
                                              <Terminal className="w-3.5 h-3.5 mr-2" /> Start terminal here
                                            </ContextMenuItem>
                                          )}
                                          {isDir && menu.startChatHere && (
                                            <ContextMenuItem onSelect={() => menu.startChatHere?.(requestPath)}>
                                              <MessageSquare className="w-3.5 h-3.5 mr-2" /> Start chat here
                                            </ContextMenuItem>
                                          )}
                                          {menu.canReveal && (
                                            <ContextMenuItem onSelect={() => menu.reveal(requestPath)}>
                                              <FolderSearch className="w-3.5 h-3.5 mr-2" /> {revealMenuLabel(isDir, menu.fileManager)}
                                            </ContextMenuItem>
                                          )}
                                          <ContextMenuItem
                                            onSelect={() =>
                                              isDir && effectivePaths.length === 1
                                                ? menu.downloadArchive(effectivePaths, "zip")
                                                : menu.download(effectivePaths)
                                            }
                                          >
                                            <Download className="w-3.5 h-3.5 mr-2" /> Download
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.downloadArchive(effectivePaths, "zip")}>
                                            <Archive className="w-3.5 h-3.5 mr-2" /> Download as ZIP
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.downloadArchive(effectivePaths, "tgz")}>
                                            <Archive className="w-3.5 h-3.5 mr-2" /> Download as TGZ
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.compressArchive(effectivePaths, "zip")}>
                                            <Archive className="w-3.5 h-3.5 mr-2" /> Compress as ZIP
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.compressArchive(effectivePaths, "tgz")}>
                                            <Archive className="w-3.5 h-3.5 mr-2" /> Compress as TGZ
                                          </ContextMenuItem>
                                          <ContextMenuSeparator />
                                          <ContextMenuItem onSelect={() => menu.copy(effectivePaths)}>
                                            <Copy className="w-3.5 h-3.5 mr-2" /> Copy
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.cut(effectivePaths)}>
                                            <Scissors className="w-3.5 h-3.5 mr-2" /> Cut
                                          </ContextMenuItem>
                                          {menu.clipboard && (
                                            <ContextMenuItem disabled={!isDir} onSelect={() => isDir && menu.paste(newEntryDir(activeRoot, node.path, isDir))}>
                                              <Clipboard className="w-3.5 h-3.5 mr-2" /> Paste
                                            </ContextMenuItem>
                                          )}
                                          <ContextMenuSeparator />
                                          <ContextMenuItem onSelect={() => menu.newFile(newEntryDir(activeRoot, node.path, isDir))}>
                                            <FilePlus2 className="w-3.5 h-3.5 mr-2" /> New file…
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.newFolder(newEntryDir(activeRoot, node.path, isDir))}>
                                            <FolderPlus className="w-3.5 h-3.5 mr-2" /> New folder…
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.rename(node.path)}>
                                            <Pencil className="w-3.5 h-3.5 mr-2" /> Rename…
                                          </ContextMenuItem>
                                          <ContextMenuItem onSelect={() => menu.duplicate(effectivePaths)}>
                                            <Files className="w-3.5 h-3.5 mr-2" /> Duplicate
                                          </ContextMenuItem>
                                          <ContextMenuSeparator />
                                          {menu.isGitRepo && (
                                            <>
                                              <ContextMenuItem disabled={!stageEnabled} onSelect={() => stageEnabled && menu.gitStage(effectivePaths)}>
                                                <GitCommit className="w-3.5 h-3.5 mr-2" /> Stage
                                              </ContextMenuItem>
                                              <ContextMenuItem disabled={!unstageEnabled} onSelect={() => unstageEnabled && menu.gitUnstage(effectivePaths)}>
                                                <GitCommit className="w-3.5 h-3.5 mr-2" /> Unstage
                                              </ContextMenuItem>
                                              <ContextMenuItem disabled={!discardEnabled} onSelect={() => discardEnabled && menu.gitDiscard(effectivePaths)}>
                                                <Trash2 className="w-3.5 h-3.5 mr-2" /> Discard
                                              </ContextMenuItem>
                                              <ContextMenuItem onSelect={() => menu.gitStash(effectivePaths)}>
                                                <Archive className="w-3.5 h-3.5 mr-2" /> Stash
                                              </ContextMenuItem>
                                              <ContextMenuItem onSelect={() => menu.gitCommit(effectivePaths)}>
                                                <GitCommit className="w-3.5 h-3.5 mr-2" /> Commit…
                                              </ContextMenuItem>
                                              <ContextMenuSeparator />
                                            </>
                                          )}
                                          <ContextMenuItem onSelect={() => menu.remove(effectivePaths)} className="text-red-400 focus:text-red-300">
                                            <Trash2 className="w-3.5 h-3.5 mr-2" /> Delete
                                          </ContextMenuItem>
                                        </>
                                      );
                                    })()}
                                  </ContextMenuContent>
                                </ContextMenu>
                              );
                            })}
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </div>
        ) : (
          <div className="py-1">
            {tree.map((node) => (
              <TreeNode
                key={node.path}
                node={node}
                siblings={tree}
                showHiddenFiles={showHiddenFiles}
                depth={0}
                selectedPath={selectedPath}
                lastClickedPath={lastClickedPath}
                onPlainClick={onPlainClick}
                projectRoot={activeRoot}
                projectHost={projectHost}
                menu={menu}
                includedPaths={includedSet}
                generation={refreshKey}
                expandedPaths={expandedDirs}
                onToggleExpanded={handleToggleExpanded}
                revealTarget={revealTarget}
                revealFlash={revealFlash}
                onRevealed={completeReveal}
                onRevealMiss={onRevealMiss}
              />
            ))}
          </div>
        )}
      </ScrollArea>
          </div>
        </ContextMenuTrigger>
        <ContextMenuContent>{rootMenuItems}</ContextMenuContent>
      </ContextMenu>
      {secretAction && (
        <SecretActionDialog
          open
          onOpenChange={(open) => !open && setSecretAction(null)}
          path={secretAction.path}
          name={secretAction.name}
          isDir={secretAction.isDir}
          mode={secretAction.mode}
        />
      )}
      <PromptDialog state={prompt} onCancel={() => setPrompt(null)} />
      {pendingDelete && (
        <ConfirmDeleteDialog
          paths={pendingDelete}
          onCancel={() => setPendingDelete(null)}
          onConfirm={confirmDelete}
        />
      )}
    </div>
  );
}
