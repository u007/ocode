import { useEffect, useState } from "react";
import { AlertTriangle, Check, ChevronDown, ChevronRight, GitBranch, Plus, Trash2 } from "lucide-react";
import { ApiError, api } from "@/api/client";
import type { GitWorktree } from "@/api/types";
import ConfirmDialog from "@/components/common/ConfirmDialog";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { isHostConnecting } from "@/lib/remoteHostGate";
import { cn } from "@/lib/utils";

/** How long the list waits before asking again while the host is still
 *  connecting (the local server answers 503 `remote-connecting`). */
const CONNECTING_RETRY_MS = 2000;

interface Props {
  projectPath: string | undefined;
  projectHost: string | undefined;
  expanded: boolean;
  onToggle: () => void;
  /** Registers the checkout as a project and activates it. Rejects with the
   *  reason when it cannot. Omitted: the list has no Open action. */
  onOpenWorktree?: (path: string) => Promise<void>;
  className: string;
}

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function shortHead(head: string): string {
  return head.slice(0, 7);
}

/**
 * The saved project spelling for a checkout the host reported by ABSOLUTE
 * path. A remote project is usually saved as "~/app", and opening the main
 * checkout must find that saved row instead of adding a duplicate. The
 * conversion is only made when the open project's own checkout (`currentPath`,
 * the list's is_current entry) ends with the saved path's tail ("/app"); that
 * gives the host's home, and a path under it becomes "~" + the rest. Anything
 * else is returned unchanged.
 */
export function savedPathForWorktree(
  absPath: string,
  projectPath: string,
  currentPath: string | undefined,
): string {
  if (!projectPath.startsWith("~/") || !currentPath) return absPath;
  const tail = projectPath.slice(1);
  if (!currentPath.endsWith(tail)) return absPath;
  const home = currentPath.slice(0, currentPath.length - tail.length);
  if (home === "" || !absPath.startsWith(`${home}/`)) return absPath;
  return `~${absPath.slice(home.length)}`;
}

/**
 * Derived-state line for one checkout. Every entry is a fact the server
 * computed (`ahead`/`behind`/`contained_in_base`/`dirty`/`owner_session_count`)
 * or omitted entirely when the value is unknown — an older server must not
 * make a checkout look clean, merged or unowned.
 */
function worktreeStateBits(wt: GitWorktree): string[] {
  const bits: string[] = [];
  const ahead = typeof wt.ahead === "number" ? wt.ahead : -1;
  const behind = typeof wt.behind === "number" ? wt.behind : -1;

  if (!wt.is_main && wt.base_known === false) {
    bits.push("base unknown");
  } else if (!wt.is_main && (ahead > 0 || behind > 0)) {
    const parts: string[] = [];
    if (ahead > 0) parts.push(`↑${ahead}`);
    if (behind > 0) parts.push(`↓${behind}`);
    bits.push(`${parts.join(" ")} vs ${wt.base_ref ?? "base"}`);
  }
  if (wt.contained_in_base === true) {
    bits.push(`contained in ${wt.base_ref ?? "base"}`);
  }
  if (typeof wt.dirty === "number" && wt.dirty > 0) {
    bits.push(`${wt.dirty} changed`);
  }
  if (
    typeof wt.owner_session_count === "number" &&
    wt.owner_session_count > 0
  ) {
    bits.push(
      `${wt.owner_session_count} session${wt.owner_session_count === 1 ? "" : "s"}`,
    );
  }
  if (wt.last_commit) {
    bits.push(`last commit ${wt.last_commit.slice(0, 10)}`);
  }
  return bits;
}

function worktreeStateTitle(wt: GitWorktree): string {
  const bits: string[] = [];
  if (wt.contained_in_base === true) {
    bits.push(
      `Every commit here is reachable from ${wt.base_ref ?? "the base"} (ancestor check; squash/rebase merges are not detected).`,
    );
  } else if (wt.contained_in_base === false && wt.base_known) {
    bits.push(`Not contained in ${wt.base_ref ?? "the base"}.`);
  }
  if (typeof wt.dirty === "number" && wt.dirty > 0) {
    bits.push(`${wt.dirty} changed path${wt.dirty === 1 ? "" : "s"} in this checkout.`);
  }
  if (typeof wt.owner_session_count === "number") {
    bits.push(
      wt.owner_session_count === 0
        ? "No chat session is rooted at this checkout."
        : `${wt.owner_session_count} chat session${wt.owner_session_count === 1 ? " is" : "s are"} rooted here.`,
    );
  }
  return bits.join(" ");
}

/**
 * Worktrees section of the Git tab: the project's checkouts, with open,
 * create and remove. The parent keys this component by project path, so
 * switching projects discards the old list instead of showing it.
 *
 * A remote project (`projectHost` set) runs the same calls through its host:
 * the proxy hands them to the host's own server, which answers with absolute
 * paths. Opening a checkout converts that path back to the saved spelling
 * (see savedPathForWorktree). A list read that finds the host still connecting
 * keeps showing Loading and asks again; any other failure offers a Retry.
 */
export default function WorktreesSection({
  projectPath,
  projectHost,
  expanded,
  onToggle,
  onOpenWorktree,
  className,
}: Props) {
  const [worktrees, setWorktrees] = useState<GitWorktree[] | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [opError, setOpError] = useState<string | null>(null);
  const [openingPath, setOpeningPath] = useState<string | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [branchInput, setBranchInput] = useState("");
  const [createBusy, setCreateBusy] = useState(false);
  const [createError, setCreateError] = useState<string | null>(null);

  const [pendingRemove, setPendingRemove] = useState<GitWorktree | null>(null);
  // Set only after git refuses a plain remove (409): the dialog then offers
  // Force delete, which passes --force and discards uncommitted changes.
  const [removeForce, setRemoveForce] = useState(false);
  // Bumped by Retry and by the connecting poll to run the list read again.
  const [loadTick, setLoadTick] = useState(0);

  // Loaded even while collapsed: the header uses the result to flag checkouts
  // that no chat session is rooted at, which is the "we forgot a worktree"
  // signal and is useless if it only appears after the user expands the
  // section. The fetch is one request (the server probes each checkout under
  // its own timeout), not one per row.
  const shouldLoad = Boolean(projectPath);

  useEffect(() => {
    if (!shouldLoad || !projectPath) return;
    let cancelled = false;
    let retryTimer: ReturnType<typeof setTimeout> | null = null;
    api.gitWorktrees(projectPath, { host: projectHost }).then(
      (list) => {
        if (cancelled) return;
        setWorktrees(list);
        setLoadError(null);
      },
      (err: unknown) => {
        if (cancelled) return;
        if (isHostConnecting(err)) {
          // Still connecting in the background: not a failure, so keep Loading
          // and ask again shortly.
          retryTimer = setTimeout(() => setLoadTick((t) => t + 1), CONNECTING_RETRY_MS);
          return;
        }
        console.error("Failed to list worktrees:", err);
        setLoadError(errorMessage(err));
      },
    );
    return () => {
      cancelled = true;
      if (retryTimer !== null) clearTimeout(retryTimer);
    };
  }, [shouldLoad, projectPath, projectHost, loadTick]);

  const retryLoad = () => {
    setLoadError(null);
    setLoadTick((t) => t + 1);
  };

  const openWorktree = async (wt: GitWorktree, open: (path: string) => Promise<void>) => {
    setOpError(null);
    setOpeningPath(wt.path);
    try {
      // A remote host reports absolute paths; the saved project may be "~/app".
      const openPath =
        projectHost && projectPath
          ? savedPathForWorktree(
              wt.path,
              projectPath,
              worktrees?.find((w) => w.is_current)?.path,
            )
          : wt.path;
      await open(openPath);
    } catch (err) {
      console.error("Failed to open worktree:", wt.path, err);
      setOpError(`Could not open ${wt.path}: ${errorMessage(err)}`);
    } finally {
      setOpeningPath(null);
    }
  };

  const submitCreate = async () => {
    const name = branchInput.trim();
    if (!name || !projectPath) return;
    setCreateBusy(true);
    setCreateError(null);
    try {
      const list = await api.gitWorktreeCreate(name, projectPath, projectHost);
      setWorktrees(list);
      setLoadError(null);
      setBranchInput("");
      setCreateOpen(false);
    } catch (err) {
      console.error("Failed to create worktree:", name, err);
      setCreateError(errorMessage(err));
    } finally {
      setCreateBusy(false);
    }
  };

  const confirmRemove = async () => {
    if (!pendingRemove || !projectPath) return;
    try {
      const list = await api.gitWorktreeRemove(pendingRemove.path, removeForce, projectPath, projectHost);
      setWorktrees(list);
      setPendingRemove(null);
      setRemoveForce(false);
    } catch (err) {
      console.error("Failed to remove worktree:", pendingRemove.path, { force: removeForce }, err);
      // Only git's refusal (409) is offered a force retry; other failures
      // (network, 5xx, a stale path) would fail the same way with --force.
      setRemoveForce(err instanceof ApiError && err.status === 409);
      // Rethrow so ConfirmDialog shows the reason and keeps the dialog open.
      throw err;
    }
  };

  const count = worktrees ? worktrees.length : 0;
  // Only linked checkouts count: the main checkout having no session is normal.
  // `owner_session_count` absent = an older server, which must not be read as
  // "zero sessions".
  const unusedCount = worktrees
    ? worktrees.filter(
        (wt) => !wt.is_main && typeof wt.owner_session_count === "number" && wt.owner_session_count === 0,
      ).length
    : 0;

  return (
    <div className={`min-h-0 flex flex-col border-t border-border ${className}`}>
      <div className="px-3 py-1.5 text-xs uppercase tracking-wider text-muted-foreground flex items-center justify-between">
        <button
          onClick={onToggle}
          title={expanded ? "Collapse worktrees" : "Expand worktrees"}
          className="flex items-center gap-1 min-w-0 text-left cursor-pointer hover:text-foreground"
        >
          {expanded ? (
            <ChevronDown className="w-3.5 h-3.5 shrink-0" />
          ) : (
            <ChevronRight className="w-3.5 h-3.5 shrink-0" />
          )}
          <span className="truncate">
            Worktrees{" "}
            {worktrees && <span className="text-foreground/50">({count})</span>}
            {unusedCount > 0 && (
              <span
                className="text-amber-500 normal-case tracking-normal"
                data-testid="worktrees-unused-flag"
                title={`${unusedCount} linked checkout${unusedCount === 1 ? " has" : "s have"} no chat session rooted at them`}
              >
                {" "}· {unusedCount} no session
              </span>
            )}
            {loadError && (
              // The list now loads on mount, so a failure must be visible in
              // the COLLAPSED header instead of only inside the expanded body
              // (where it used to be unreachable without opening the section).
              <span
                className="text-muted-foreground normal-case tracking-normal"
                data-testid="worktrees-load-error-flag"
                title={loadError}
              >
                {" "}· unavailable
              </span>
            )}
          </span>
        </button>
        <button
          onClick={() => {
            setCreateError(null);
            setCreateOpen(true);
          }}
          disabled={!projectPath}
          title="Create a worktree for a branch"
          className="flex items-center gap-0.5 text-[10px] normal-case text-purple-400 hover:text-purple-300 hover:underline disabled:opacity-40 disabled:no-underline"
        >
          <Plus className="w-3 h-3" />
          New
        </button>
      </div>

      {expanded && (
        // No `flex-1`: the section is content-sized when expanded (the parent
        // caps it with a max-height), so the list must contribute its natural
        // height instead of flexing to a share of it.
        <div className="min-h-0 overflow-y-auto overscroll-contain divide-y divide-border/60">
          {loadError ? (
            <div role="alert" className="px-3 py-2 text-xs text-red-400 break-words flex items-center gap-2">
              <span className="min-w-0">Could not list worktrees: {loadError}</span>
              <button
                type="button"
                onClick={retryLoad}
                className="shrink-0 text-purple-400 hover:text-purple-300 hover:underline"
              >
                Retry
              </button>
            </div>
          ) : worktrees === null ? (
            <div className="px-3 py-2 text-xs text-muted-foreground/70 italic">Loading…</div>
          ) : (
            worktrees.map((wt) => {
              const label = wt.branch || (wt.detached ? `detached ${shortHead(wt.head)}` : shortHead(wt.head));
              const stateBits = worktreeStateBits(wt);
              const stateTitle = worktreeStateTitle(wt);
              const isCurrent = wt.is_current;
              return (
                <div
                  key={wt.path}
                  data-testid="worktree-row"
                  data-current={isCurrent || undefined}
                  aria-current={isCurrent || undefined}
                  className={cn(
                    "group flex items-center gap-1 pl-2 pr-1.5 py-1.5 hover:bg-muted/50",
                    // The opened checkout gets a full-row tint + left bar so it
                    // reads at a glance (the old 10px "open" word did not). The
                    // 3px bar swaps 3px of the base pl-2 so content stays aligned
                    // with the other rows.
                    isCurrent &&
                      "border-l-[3px] border-purple-500 bg-purple-500/10 pl-[5px] hover:bg-purple-500/15 dark:border-purple-400",
                  )}
                >
                  <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-1.5 text-xs font-mono text-foreground min-w-0">
                      <GitBranch
                        className={cn(
                          "w-3 h-3 shrink-0",
                          isCurrent ? "text-purple-600 dark:text-purple-400" : "text-muted-foreground",
                        )}
                      />
                      <span className="truncate">{label}</span>
                      {wt.is_main && <span className="text-[10px] text-muted-foreground shrink-0">main</span>}
                      {isCurrent && (
                        <span
                          data-testid="worktree-current-badge"
                          title="This project is open on this checkout"
                          className="inline-flex shrink-0 items-center gap-0.5 rounded-full border border-purple-600/40 bg-purple-500/15 px-1.5 py-px text-[10px] font-medium leading-tight text-purple-700 dark:border-purple-400/40 dark:text-purple-300"
                        >
                          <Check className="h-2.5 w-2.5" aria-hidden />
                          Current
                        </span>
                      )}
                      {wt.locked && <span className="text-[10px] text-amber-500 shrink-0">locked</span>}
                      {(wt.prunable || wt.exists === false) && (
                        <span className="text-[10px] text-red-400 shrink-0">missing</span>
                      )}
                      {!wt.is_main && wt.owner_session_count === 0 && (
                        <span
                          className="text-[10px] text-amber-500 shrink-0"
                          title="No chat session is rooted at this checkout"
                        >
                          no session
                        </span>
                      )}
                    </div>
                    <div className="pl-5 text-[11px] text-muted-foreground truncate" title={wt.path}>
                      {wt.path}
                    </div>
                    {stateBits.length > 0 && (
                      <div
                        className="pl-5 text-[11px] text-muted-foreground/80 truncate"
                        title={stateTitle}
                      >
                        {stateBits.join(" · ")}
                      </div>
                    )}
                  </div>
                  {onOpenWorktree && !isCurrent && (
                    <button
                      onClick={() => openWorktree(wt, onOpenWorktree)}
                      disabled={openingPath !== null}
                      title="Open as project"
                      className="text-[10px] text-purple-600 hover:text-purple-500 hover:underline disabled:opacity-40 disabled:no-underline px-1 dark:text-purple-400 dark:hover:text-purple-300"
                    >
                      {openingPath === wt.path ? "Opening…" : "Open"}
                    </button>
                  )}
                  {!wt.is_main && (
                    <button
                      onClick={() => setPendingRemove(wt)}
                      disabled={wt.is_current}
                      title={wt.is_current ? "Switch to another project before removing this worktree" : "Remove worktree"}
                      aria-label={`Remove worktree ${wt.path}`}
                      className="p-1 rounded text-muted-foreground hover:text-red-400 disabled:opacity-40"
                    >
                      <Trash2 className="w-3 h-3" />
                    </button>
                  )}
                </div>
              );
            })
          )}
          {opError && (
            <div role="alert" className="px-3 py-1.5 text-[11px] text-red-400 break-words">
              {opError}
            </div>
          )}
        </div>
      )}

      <Dialog open={createOpen} onOpenChange={(open) => !open && !createBusy && setCreateOpen(false)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>New worktree</DialogTitle>
          </DialogHeader>
          <p className="text-sm text-muted-foreground mt-2">
            Checks out the branch into <span className="font-mono text-foreground">.worktrees/</span>.
            An existing local branch is reused; otherwise a new branch is created from HEAD.
          </p>
          <Input
            autoFocus
            value={branchInput}
            placeholder="feature/my-change"
            onChange={(e) => setBranchInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void submitCreate();
            }}
            className="font-mono text-sm mt-2"
            aria-label="Branch name"
          />
          {createError && (
            <div role="alert" className="text-xs text-red-400 break-words">
              {createError}
            </div>
          )}
          <DialogFooter className="mt-4">
            <Button variant="outline" onClick={() => setCreateOpen(false)} disabled={createBusy}>
              Cancel
            </Button>
            <Button onClick={() => void submitCreate()} disabled={createBusy || !branchInput.trim()}>
              {createBusy ? "Creating…" : "Create"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={pendingRemove !== null}
        title="Remove worktree"
        description={
          pendingRemove ? (
            <>
              <AlertTriangle className="inline w-4 h-4 text-amber-500 mr-1" />
              {removeForce ? (
                <>
                  Git refused to remove <span className="font-mono text-foreground break-all">{pendingRemove.path}</span>:
                  it has uncommitted or untracked changes, or is locked. Force delete discards all uncommitted and
                  untracked changes in that checkout and cannot be undone. The branch is kept.
                </>
              ) : (
                <>
                  Remove <span className="font-mono text-foreground break-all">{pendingRemove.path}</span>? Git
                  refuses if it has uncommitted or untracked changes, or is locked. The directory is deleted; the
                  branch is kept.
                </>
              )}
            </>
          ) : null
        }
        confirmLabel={removeForce ? "Force delete" : "Remove"}
        pendingLabel={removeForce ? "Deleting…" : "Removing…"}
        onConfirm={confirmRemove}
        onCancel={() => {
          setPendingRemove(null);
          setRemoveForce(false);
        }}
      />
    </div>
  );
}
