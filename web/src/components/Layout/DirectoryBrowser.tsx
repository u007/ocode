import { useState, useEffect, useCallback, useMemo, useRef } from "react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "../ui/dialog";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { ScrollArea } from "../ui/scroll-area";
import { Loader2, Folder, ArrowUp, Home, Search, X } from "lucide-react";
import { api } from "../../api/client";
import type { DirectoryEntry } from "../../api/types";
import { cn } from "../../lib/utils";
import { parseKeywords, matchesKeywords } from "../../lib/keywordFilter";
import { useListNavigation } from "../../hooks/useListNavigation";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSelect: (path: string) => void;
  /** Initial directory to browse when the dialog opens. */
  initialPath?: string;
  /** Remote SSH/WSL host; paths resolve on that host. */
  host?: string;
  /** Saved project path the browse belongs to, sent with `host` so the remote
   *  proxy admits it against that project. */
  projectPath?: string;
}

export default function DirectoryBrowser({ open, onOpenChange, onSelect, initialPath, host, projectPath }: Props) {
  const [currentPath, setCurrentPath] = useState("");
  const [parentPath, setParentPath] = useState("");
  const [directories, setDirectories] = useState<DirectoryEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [selectedPath, setSelectedPath] = useState("");
  const [filter, setFilter] = useState("");
  const filterInputRef = useRef<HTMLInputElement>(null);

  const browse = useCallback(async (path?: string) => {
    setLoading(true);
    setError("");
    try {
      const res = host !== undefined ? await api.browseDirectory(path, host, projectPath) : await api.browseDirectory(path);
      setCurrentPath(res.current_path);
      setParentPath(res.parent_path);
      setDirectories(res.directories);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to browse directory");
      setDirectories([]);
    } finally {
      setLoading(false);
    }
  }, [host, projectPath]);

  // Start at roots when dialog opens. Opening at `initialPath` selects that
  // folder, as entering a folder does, so an empty folder can be confirmed.
  useEffect(() => {
    if (open) {
      setSelectedPath(initialPath ?? "");
      setFilter("");
      browse(initialPath);
    }
  }, [open, browse, initialPath]);

  const navigateInto = (entry: DirectoryEntry) => {
    setSelectedPath(entry.path);
    browse(entry.path);
  };

  const navigateUp = () => {
    if (parentPath) {
      setSelectedPath(parentPath);
      browse(parentPath);
    }
  };

  const navigateToHome = () => {
    setSelectedPath("");
    browse();
  };

  const keywords = useMemo(() => parseKeywords(filter), [filter]);
  const filteredDirectories = useMemo(() => {
    if (keywords.length === 0) return directories;
    return directories.filter((d) => matchesKeywords(`${d.name} ${d.path}`, keywords));
  }, [directories, keywords]);

  const directoryNavIds = useMemo(
    () => filteredDirectories.map((directory) => `directory:${directory.path}`),
    [filteredDirectories],
  );
  const directoryNavigation = useListNavigation({
    itemIds: directoryNavIds,
    inputRef: filterInputRef,
    onActivate: (index) => {
      const entry = filteredDirectories[index];
      if (!entry) return;
      setSelectedPath(entry.path);
      onSelect(entry.path);
      onOpenChange(false);
    },
    resetKey: `${open}|${currentPath}`,
  });

  const handleConfirm = () => {
    if (selectedPath) {
      onSelect(selectedPath);
      onOpenChange(false);
    }
  };

  const handleDoubleClick = (entry: DirectoryEntry) => {
    navigateInto(entry);
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Enter" && selectedPath) {
      handleConfirm();
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="sm:max-w-md"
        onKeyDown={directoryNavigation.onKeyDown}
      >
        <DialogHeader>
          <DialogTitle>Browse for Folder</DialogTitle>
        </DialogHeader>

        {/* Current path bar. min-w-0 on it and on the path box lets `truncate`
            shrink; without it the nowrap path sets the dialog grid's width. */}
        <div className="flex min-w-0 items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            className="h-8 w-8 p-0 shrink-0"
            onClick={navigateToHome}
            title="Show root directories"
          >
            <Home className="w-4 h-4" />
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className="h-8 w-8 p-0 shrink-0"
            disabled={!parentPath}
            onClick={navigateUp}
            title="Go up one level"
          >
            <ArrowUp className="w-4 h-4" />
          </Button>
          <div
            className="min-w-0 flex-1 truncate text-xs text-muted-foreground px-2 py-1 bg-muted rounded"
            title={currentPath || "Root directories"}
          >
            {currentPath || "Root directories"}
          </div>
        </div>

        {/* Keyword filter for directory listing */}
        <div className="relative min-w-0">
          <Search className="absolute left-2 top-1/2 -translate-y-1/2 w-3.5 h-3.5 text-muted-foreground/50 pointer-events-none" />
          <Input
            autoFocus
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            ref={filterInputRef}
            placeholder="Filter by keywords..."
            className="h-8 pl-7 pr-7 text-xs"
          />
          {filter && (
            <button
              type="button"
              onClick={() => setFilter("")}
              className="absolute right-1 top-1/2 -translate-y-1/2 p-1 rounded hover:bg-accent text-muted-foreground hover:text-accent-foreground"
              aria-label="Clear filter"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
        {filter.trim() && !loading && !error && (
          <div className="text-[11px] text-muted-foreground">
            {filteredDirectories.length} match{filteredDirectories.length === 1 ? "" : "es"}
            {filteredDirectories.length !== directories.length ? ` of ${directories.length}` : ""}
          </div>
        )}

        {/* Directory listing */}
        <ScrollArea className="h-64 min-w-0 border border-border rounded-md">
          {loading ? (
            <div className="flex items-center justify-center h-full">
              <Loader2 className="w-5 h-5 text-muted-foreground animate-spin" />
            </div>
          ) : error ? (
            <div className="flex items-center justify-center h-full text-xs text-destructive px-4 text-center">
              {error}
            </div>
          ) : directories.length === 0 ? (
            <div className="flex items-center justify-center h-full text-xs text-muted-foreground">
              No subdirectories found
            </div>
          ) : filteredDirectories.length === 0 ? (
            <div className="flex items-center justify-center h-full text-xs text-muted-foreground">
              No matching folders
            </div>
          ) : (
            <div className="py-1">
              {filteredDirectories.map((entry, index) => (
                <button
                  key={entry.path}
                  {...directoryNavigation.getItemProps(index)}
                  type="button"
                  className={cn(
                    "w-full flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-accent hover:text-accent-foreground transition-colors",
                    selectedPath === entry.path && "bg-accent text-accent-foreground",
                    directoryNavigation.isActive(index) && "ring-2 ring-inset ring-accent-foreground/60",
                  )}
                  onClick={() => setSelectedPath(entry.path)}
                  onDoubleClick={() => handleDoubleClick(entry)}
                >
                  <Folder className="w-4 h-4 shrink-0 text-muted-foreground/70" />
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium">{entry.name}</div>
                    <div className="truncate text-xs text-muted-foreground/60" title={entry.path}>
                      {entry.path}
                    </div>
                  </div>
                </button>
              ))}
            </div>
          )}
        </ScrollArea>

        {/* Selected path input */}
        <div className="flex min-w-0 items-center gap-2">
          <Input
            value={selectedPath}
            onChange={(e) => setSelectedPath(e.target.value)}
            placeholder="Selected folder path"
            className="h-8 min-w-0 flex-1 text-xs"
            onKeyDown={handleKeyDown}
          />
        </div>

        {/* Action buttons */}
        <div className="flex justify-end gap-2">
          <Button
            variant="outline"
            size="sm"
            className="h-8"
            onClick={() => onOpenChange(false)}
          >
            Cancel
          </Button>
          <Button
            size="sm"
            className="h-8"
            disabled={!selectedPath}
            onClick={handleConfirm}
          >
            Select Folder
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
