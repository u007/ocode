import { useVirtualizer } from "@tanstack/react-virtual";
import { Eye, EyeOff, Folder, FolderOpen, Loader2 } from "lucide-react";
import { useEffect, useState, useMemo, useRef } from "react";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "../ui/command";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "../ui/dialog";
import { apiPath, authHeaders } from "../../api/client";
import { parseKeywords, matchesKeywords, scoreMatch } from "../../lib/keywordFilter";
import { compareByShortestPath } from "../../lib/filePathOrder";
import { loadShowHiddenFiles, saveShowHiddenFiles, subscribeShowHiddenFiles, showHiddenFilesProjectKey } from "./showHiddenFilesPersistence";
import { isAbsoluteTreePath, isWindowsTreePath, normalizeTreePath } from "./fileTreeReveal";
import { loadRecentFiles, rankByRecent } from "./recentFilesPersistence";
import { treeRootQuery } from "./treeRootQuery";

interface FileNode {
  name: string;
  path: string;
  is_dir: boolean;
  children?: FileNode[];
}

interface FileTreeResponse {
  children: FileNode[];
  truncated: boolean;
}

interface Props {
  open: boolean;
  onClose: () => void;
  onOpenFile: (path: string, projectRoot?: string) => void;
  projectPath?: string;
  /** Registered remote target for the project; routes the tree fetch to
   *  the remote host (?host=). Without it a remote project's picker lists
   *  the server-local tree instead. */
  projectHost?: string;
  /** Query prefilled into the filter when the dialog opens. Used by the
   *  "file link didn't resolve" fallback, which seeds the basename so the
   *  user can find where the file actually lives. */
  initialQuery?: string;
  /** When set, folders are listed alongside files and selecting one calls
   *  this instead of `onOpenFile`. Left unset, the picker lists files only. */
  onOpenFolder?: (path: string, projectRoot?: string) => void;
  /** When set, typed text naming a path OUTSIDE the project gets an "open
   *  outside the project" row. That row hands the path back untouched: the
   *  server confines every file surface to the project root, so an outside
   *  path exists only after the editor grant the caller opens next. */
  onOpenOutsideProject?: (path: string) => void;
}

interface FlatTree {
  files: string[];
  folders: string[];
}

// Response of GET /api/files/stat. `path` is the server's canonical,
// tree-spelled path whenever `exists` is true.
interface FileStatResponse {
  exists?: boolean;
  is_dir?: boolean;
  path?: string;
}

interface DirectHit {
  path: string;
  isDir: boolean;
}

// The hit a stat answered, keyed by the query and project it was asked for.
interface DirectHitState {
  query: string;
  scope: string;
  hit: DirectHit;
}

// A stat answer is only valid for the project and host it was asked under.
function directHitScope(projectPath?: string, projectHost?: string): string {
  return JSON.stringify([projectPath, projectHost]);
}

// Height of one result row, in pixels.
//
// The row is a cmdk item with `py-3` (12px top + 12px bottom) around a
// single 20px line of `text-sm`, so the content box is 44px. The path text is
// truncated to one line (see the `truncate` class on the path span) so a long
// path cannot wrap and grow the row — a fixed height is what lets the
// virtualizer compute the exact scroll extent.
//
// This MUST match the virtualizer's `estimateSize`. If the estimate is
// smaller than the real row height, the virtualizer's total size is shorter
// than the real content and the last rows are clipped off the bottom of the
// list: they exist in the DOM but can never be scrolled into view.
const FILE_ROW_HEIGHT = 44;

function flattenTree(nodes: FileNode[], out: FlatTree = { files: [], folders: [] }): FlatTree {
  for (const n of nodes) {
    if (n.is_dir) {
      out.folders.push(n.path);
      if (n.children) flattenTree(n.children, out);
    } else {
      out.files.push(n.path);
    }
  }
  return out;
}

/**
 * The typed text when it names a path OUTSIDE the project root, else null.
 *
 * The server's stat can never resolve such a path — containment rejects it
 * before the disk is read, so it answers "does not exist" — which used to end
 * a pasted path in a silent "No files found". This is lexical on purpose: the
 * row appears without waiting for a round trip, and an absolute path INSIDE
 * the project is never offered twice.
 */
function outsideProjectPath(typed: string, projectRoot?: string): string | null {
  const path = normalizeTreePath(typed);
  const root = normalizeTreePath(projectRoot ?? "");
  if (!root || !isAbsoluteTreePath(path)) return null;
  // Windows drive paths are case-insensitive, so compare folded there.
  if (isWindowsTreePath(path) || isWindowsTreePath(root)) {
    const p = path.toLowerCase();
    const r = root.toLowerCase();
    return p === r || p.startsWith(r + "/") ? null : path;
  }
  return path === root || path.startsWith(root + "/") ? null : path;
}

export default function FilePicker({ open, onClose, onOpenFile, onOpenFolder, onOpenOutsideProject, projectPath, projectHost, initialQuery }: Props) {
  const [tree, setTree] = useState<FlatTree>({ files: [], folders: [] });
  // The full-tree index is fetched when the dialog opens. Show progress inline
  // but keep the list mounted so direct-hit / outside-project rows stay usable.
  const [treeLoading, setTreeLoading] = useState(false);
  const [query, setQuery] = useState("");
  // True when the server's tree walk hit its node cap, so the index is
  // incomplete and some files on disk are not searchable.
  const [treeTruncated, setTreeTruncated] = useState(false);
  // The choice is per project (and remote host); follow a project switch.
  const hiddenProjectKey = showHiddenFilesProjectKey(projectPath, projectHost);
  const [showHiddenFiles, setShowHiddenFiles] = useState(() => loadShowHiddenFiles(hiddenProjectKey));

  useEffect(() => {
    setShowHiddenFiles(loadShowHiddenFiles(hiddenProjectKey));
  }, [hiddenProjectKey]);

  // Keep the picker and the Files-tab tree in sync for the active project.
  useEffect(
    () => subscribeShowHiddenFiles(hiddenProjectKey, setShowHiddenFiles),
    [hiddenProjectKey],
  );

  const toggleShowHiddenFiles = () => {
    const next = !showHiddenFiles;
    saveShowHiddenFiles(hiddenProjectKey, next);
    setShowHiddenFiles(next);
  };

  // Recently opened files, re-read each time the dialog opens so files opened
  // since the last showing rank first. Derived, not stored: nothing else
  // changes it while the dialog is open.
  const recentFiles = useMemo(
    () => (open ? loadRecentFiles(hiddenProjectKey) : []),
    [open, hiddenProjectKey],
  );

  useEffect(() => {
    if (!open) return;
    if (!projectPath) {
      setTree({ files: [], folders: [] });
      setTreeLoading(false);
      return;
    }
    setTreeLoading(true);
    const controller = new AbortController();
    // depth=0 asks the server for the full tree (no depth cap) so files
    // nested deep in the project are searchable, not just the shallow ones.
    // An explicit path anchors the request to the active project instead of
    // the server's own workDir (fixed at launch, e.g. home dir on desktop).
    const query = `path=${encodeURIComponent(projectPath)}&depth=0&show_hidden=${showHiddenFiles ? "1" : "0"}${projectHost ? `&host=${encodeURIComponent(projectHost)}` : ""}${treeRootQuery(projectPath)}`;
    fetch(apiPath(`/api/files/tree?${query}`), { headers: authHeaders(), signal: controller.signal })
      .then((res) => res.json())
      .then((data: FileTreeResponse) => {
        if (controller.signal.aborted) return;
        // The server caps the tree walk (maxTreeNodes) so a huge project
        // cannot hang the request. When it truncates, files that exist are
        // missing from the index — say so in the UI, otherwise the user
        // searches for a file that is on disk and is told it does not exist.
        setTreeTruncated(!!data.truncated);
        setTree(flattenTree(data.children));
        setTreeLoading(false);
      })
      .catch((err) => {
        if ((err as Error).name !== "AbortError") console.error("Failed to load file tree:", err);
        if (!controller.signal.aborted) setTreeLoading(false);
      });
    return () => controller.abort();
  }, [open, projectPath, projectHost, showHiddenFiles]);

  useEffect(() => {
    if (!open) setQuery("");
    else setQuery(initialQuery ?? "");
  }, [open, initialQuery]);

  // Direct path hit: the typed text, when it is a single token naming a path
  // that exists. Stat'd on its own request so it does not wait for the slow,
  // capped tree walk above.
  const typedPath = query.trim().replace(/\/+$/, "");
  const [directHitState, setDirectHitState] = useState<DirectHitState | null>(null);
  // Used only while the dialog is open, and only for the exact query, project
  // and host it was stat'd for. Typing on hides it at once, so the row of a
  // previous query is never drawn, and nothing is reset mid-typing.
  const directHit =
    open && directHitState && directHitState.query === typedPath && directHitState.scope === directHitScope(projectPath, projectHost)
      ? directHitState.hit
      : null;
  // A typed absolute path outside the project: the tree index and the stat can
  // never reach it, so offer the editor grant instead of an empty list.
  const outsidePath = open && onOpenOutsideProject ? outsideProjectPath(typedPath, projectPath) : null;
  useEffect(() => {
    if (!open) {
      setDirectHitState(null);
      return;
    }
    if (!projectPath || !typedPath || /\s/.test(typedPath)) return;
    const scope = directHitScope(projectPath, projectHost);
    const controller = new AbortController();
    const timer = setTimeout(() => {
      const qs = `path=${encodeURIComponent(typedPath)}&project_root=${encodeURIComponent(projectPath)}${projectHost ? `&host=${encodeURIComponent(projectHost)}` : ""}`;
      fetch(apiPath(`/api/files/stat?${qs}`), { headers: authHeaders(), signal: controller.signal })
        .then(async (res) => {
          if (!res.ok) {
            console.error(`Failed to stat typed path "${typedPath}" in ${projectPath}: HTTP ${res.status}`);
            return;
          }
          const data = (await res.json()) as FileStatResponse;
          if (controller.signal.aborted || !data.exists) return;
          if (!data.path) {
            console.error(`Stat of typed path "${typedPath}" in ${projectPath} returned exists without a path`);
            return;
          }
          setDirectHitState({ query: typedPath, scope, hit: { path: data.path, isDir: !!data.is_dir } });
        })
        .catch((err) => {
          // An aborted request is a superseded keystroke, which is expected.
          if ((err as Error).name !== "AbortError") console.error(`Failed to stat typed path "${typedPath}":`, err);
        });
    }, 120);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [open, typedPath, projectPath, projectHost]);

  const keywords = useMemo(() => parseKeywords(query), [query]);
  // Folder rows only exist when the caller can act on them. A path is either a
  // file or a folder, never both, so membership alone tells the rows apart.
  // The memos key on the boolean, not on the callback: callers pass an inline
  // arrow, and a new identity every render would re-sort the whole listing
  // (even while the picker is closed).
  const listFolders = !!onOpenFolder;
  const entries = useMemo(
    () => (listFolders ? [...tree.files, ...tree.folders] : tree.files),
    [tree, listFolders],
  );
  const folderPaths = useMemo(() => {
    const set = new Set(listFolders ? tree.folders : []);
    if (listFolders && directHit?.isDir) set.add(directHit.path);
    return set;
  }, [tree, listFolders, directHit]);
  const rankedFiles = useMemo(() => {
    // Folders are never "recent", so they are excluded from the recent move.
    const folders = new Set(tree.folders);
    // Unfiltered: shortest path first so root-level files surface above deep ones.
    if (keywords.length === 0) {
      return rankByRecent([...entries].sort(compareByShortestPath), recentFiles, projectPath, folders);
    }
    // Filtered: relevance first, then shortest path as the tiebreaker.
    const matches = entries
      .filter((p) => matchesKeywords(p, keywords))
      .sort((a, b) => {
        const scoreA = scoreMatch(a, keywords);
        const scoreB = scoreMatch(b, keywords);
        if (scoreA !== scoreB) return scoreB - scoreA;
        return compareByShortestPath(a, b);
      });
    return rankByRecent(matches, recentFiles, projectPath, folders);
  }, [tree, entries, keywords, recentFiles, projectPath]);
  // An exact path hit is listed first, folder or file, even when the tree
  // index is still loading, truncated, or lacks it.
  const filteredFiles = useMemo(() => {
    if (!directHit || (directHit.isDir && !listFolders)) return rankedFiles;
    return [directHit.path, ...rankedFiles.filter((p) => p !== directHit.path)];
  }, [rankedFiles, directHit, listFolders]);

  const listRef = useRef<HTMLDivElement>(null);
  const scrollContainerRef = useRef<HTMLDivElement>(null);
  const virtualizer = useVirtualizer({
    count: filteredFiles.length,
    getScrollElement: () => scrollContainerRef.current,
    // The row height is FIXED (see FILE_ROW_HEIGHT): the path text is
    // truncated to one line, so every row is exactly the same height. The
    // estimate must match it exactly — a mismatch makes the virtualizer's
    // total size shorter than the real content, which clips the tail of the
    // list and leaves the last matches unreachable by scrolling.
    estimateSize: () => FILE_ROW_HEIGHT,
    overscan: 8,
  });

  return (
    <Dialog open={open} onOpenChange={(isOpen) => !isOpen && onClose()}>
      <DialogContent className="overflow-hidden p-0 shadow-lg">
        <DialogHeader className="sr-only">
          <DialogTitle>Open a project file</DialogTitle>
          <DialogDescription>Search for a file to open in the editor.</DialogDescription>
        </DialogHeader>
        {/* shouldFilter=false disables cmdk's built-in fuzzy filter so our
            shared whitespace-AND keyword semantics (case-insensitive, matches
            name/path) apply uniformly across all file managers. */}
        <Command
          shouldFilter={false}
          className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-muted-foreground [&_[cmdk-group]:not([hidden])_~[cmdk-group]]:pt-0 [&_[cmdk-group]]:px-2 [&_[cmdk-input-wrapper]_svg]:h-5 [&_[cmdk-input-wrapper]_svg]:w-5 [&_[cmdk-input]]:h-12 [&_[cmdk-item]]:px-2 [&_[cmdk-item]]:py-3 [&_[cmdk-item]_svg]:h-5 [&_[cmdk-item]_svg]:w-5"
        >
          <div className="flex items-center gap-1 px-2 pt-1">
            <button
              type="button"
              onClick={toggleShowHiddenFiles}
              aria-pressed={showHiddenFiles}
              className={`flex items-center gap-1 text-[10px] px-2 py-0.5 rounded border transition-colors ${showHiddenFiles ? "bg-amber-500/20 text-amber-600 border-amber-500/30" : "bg-transparent text-muted-foreground border-border hover:bg-muted"}`}
              title={showHiddenFiles ? "Showing hidden/ignored files (click to hide)" : "Showing normal files only (click to show hidden/ignored)"}
            >
              {showHiddenFiles ? <Eye className="w-3 h-3" /> : <EyeOff className="w-3 h-3" />}
              <span>Hidden</span>
            </button>
          </div>
          <CommandInput placeholder="Filter by keywords..." value={query} onValueChange={setQuery} />
          <CommandList ref={scrollContainerRef}>
            <CommandEmpty>{treeLoading ? "Loading files…" : keywords.length > 0 ? "No matching files" : "No files found"}</CommandEmpty>
            {outsidePath && (
              <CommandGroup heading="Outside this project">
                <CommandItem
                  value={`outside:${outsidePath}`}
                  onSelect={() => {
                    onOpenOutsideProject?.(outsidePath);
                    onClose();
                  }}
                >
                  <FolderOpen className="shrink-0 text-muted-foreground" />
                  <span className="min-w-0 truncate font-mono text-sm" title={outsidePath}>
                    Open outside the project: {outsidePath}
                  </span>
                </CommandItem>
              </CommandGroup>
            )}
            <CommandGroup
              heading={
                <>
                  {treeLoading && <Loader2 className="mr-1 inline-block h-3 w-3 animate-spin align-[-1px]" aria-label="Loading files" />}
                  Files
                  {treeLoading
                    ? " — Loading files…"
                    : keywords.length > 0
                      ? ` — ${filteredFiles.length} match${filteredFiles.length === 1 ? "" : "es"}${filteredFiles.length !== entries.length ? ` of ${entries.length}` : ""}`
                      : ""}
                  {treeTruncated ? " — results may be incomplete (truncated)" : ""}
                </>
              }
            >
              <div
                ref={listRef}
                style={{ height: virtualizer.getTotalSize(), width: "100%", position: "relative" }}
              >
                {virtualizer.getVirtualItems().map((item) => {
                  const path = filteredFiles[item.index];
                  const isFolder = folderPaths.has(path);
                  return (
                    <div
                      key={item.key}
                      style={{
                        position: "absolute",
                        top: 0,
                        left: 0,
                        width: "100%",
                        transform: `translateY(${item.start}px)`,
                        height: item.size,
                      }}
                    >
                      <CommandItem
                        value={path}
                        onSelect={() => {
                          if (isFolder) onOpenFolder?.(path, projectPath);
                          else onOpenFile(path, projectPath);
                          onClose();
                        }}
                      >
                        {isFolder && <Folder className="shrink-0 text-muted-foreground" />}
                        {/* truncate + min-w-0 keep the path on ONE line. Without
                            it a long path wraps, the row grows past
                            FILE_ROW_HEIGHT, and the virtualizer's scroll extent
                            no longer matches the content — the tail of the
                            list becomes unreachable by scrolling. */}
                        <span className="min-w-0 truncate font-mono text-sm" title={path}>
                          {path}
                        </span>
                        {isFolder && <span className="ml-auto shrink-0 text-[10px] text-muted-foreground">folder</span>}
                      </CommandItem>
                    </div>
                  );
                })}
              </div>
            </CommandGroup>
          </CommandList>
        </Command>
      </DialogContent>
    </Dialog>
  );
}
