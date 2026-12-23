import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, GitBranch } from "lucide-react";
import { api } from "@/api/client";
import { cn } from "@/lib/utils";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import type { GitCommit, GitWorkspace } from "@/api/types";

interface SquashDialogProps {
  projectPath?: string;
  projectHost?: string;
  branch: string;
  /** Commit the user right-clicked; selected by default when it can squash. */
  initialHash: string;
  workspace: GitWorkspace | null;
  onWorkspaceChanged: (ws: GitWorkspace) => void;
  onClose: () => void;
  onSquashed: (workspace: GitWorkspace, output: string) => void;
}

function errorText(e: unknown, fallback: string): string {
  return e instanceof Error && e.message ? e.message : fallback;
}

/** A 409 from the squash endpoint carries the refreshed workspace. */
function workspaceFromError(e: unknown): GitWorkspace | null {
  if (typeof e !== "object" || e === null || !("body" in e)) return null;
  const body = (e as { body?: unknown }).body;
  if (typeof body !== "object" || body === null || !("workspace" in body)) return null;
  const ws = (body as { workspace?: unknown }).workspace;
  return typeof ws === "object" && ws !== null ? (ws as GitWorkspace) : null;
}

/** Follow first parents from HEAD through the loaded log, newest first. */
function firstParentChain(log: GitCommit[]): GitCommit[] {
  if (log.length === 0) return [];
  const byHash = new Map(log.map((c) => [c.hash, c]));
  const head = log.find((c) => c.refs.some((r) => r.kind === "head" && r.current)) ?? log[0];
  const chain: GitCommit[] = [];
  const seen = new Set<string>();
  let cur: GitCommit | undefined = head;
  while (cur && !seen.has(cur.hash)) {
    seen.add(cur.hash);
    chain.push(cur);
    const parent: string | undefined = cur.parents[0];
    cur = parent ? byHash.get(parent) : undefined;
  }
  return chain;
}

/** Why chain[i] cannot be folded into the commit before it, or null if it can. */
function squashBlockReason(chain: GitCommit[], i: number): string | null {
  const commit = chain[i];
  // The rewritten range runs from chain[i + 1] (the receiver) to HEAD, so a
  // merge anywhere in it would be flattened by the rebase.
  for (let j = 0; j <= Math.min(i + 1, chain.length - 1); j++) {
    if (chain[j].parents.length > 1) {
      return `Merge commit ${chain[j].short} cannot be squashed across`;
    }
  }
  if (i + 1 >= chain.length) {
    if (commit.parents.length === 0) return "The first commit has no previous commit";
    return "The previous commit is not in the loaded history";
  }
  if (commit.parents.length !== 1 || commit.parents[0] !== chain[i + 1].hash) {
    return "Cannot determine the previous commit";
  }
  return null;
}

export default function SquashDialog({
  projectPath,
  projectHost,
  branch,
  initialHash,
  workspace,
  onWorkspaceChanged,
  onClose,
  onSquashed,
}: SquashDialogProps) {
  const [chain, setChain] = useState<GitCommit[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError(null);
    setError(null);
    setSelected(new Set());
    void api
      .gitLog(projectPath, { limit: 200, all: false }, projectHost)
      .then((log) => {
        if (cancelled) return;
        const next = firstParentChain(log);
        setChain(next);
        const initialIndex = next.findIndex((c) => c.hash === initialHash);
        if (initialIndex >= 0 && squashBlockReason(next, initialIndex) === null) {
          setSelected(new Set([initialHash]));
        }
      })
      .catch((e: unknown) => {
        console.error("Git squash: loading the branch commits failed", { error: e });
        if (!cancelled) setLoadError(errorText(e, "failed to load branch commits"));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [projectPath, projectHost, initialHash]);

  const reasons = useMemo(() => {
    if (!chain) return [];
    return chain.map((_, i) => squashBlockReason(chain, i));
  }, [chain]);

  const initialIndex = chain ? chain.findIndex((c) => c.hash === initialHash) : -1;
  const initialOffBranch =
    selected.size === 0 && !loading && !loadError && chain !== null && initialIndex < 0;
  const initialBlocked =
    selected.size === 0 && !loading && !loadError && chain !== null && initialIndex >= 0
      ? reasons[initialIndex]
      : null;

  const operation = workspace?.status.operation;
  const dirty = Boolean(workspace?.status.has_changes);
  const workspaceBlocked = Boolean(operation) || dirty;

  const pushedSelected = Boolean(
    chain &&
      workspace?.status.has_upstream &&
      chain.some((c, i) => selected.has(c.hash) && i >= workspace.status.ahead),
  );

  const toggle = (hash: string) => {
    if (busy) return;
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(hash)) next.delete(hash);
      else next.add(hash);
      return next;
    });
  };

  const submit = async () => {
    if (!chain || chain.length === 0 || selected.size === 0 || busy) return;
    setBusy(true);
    setError(null);
    try {
      const res = await api.gitSquash(
        {
          commits: chain.filter((c) => selected.has(c.hash)).map((c) => c.hash),
          head: chain[0].hash,
        },
        projectPath,
        projectHost,
      );
      onSquashed(res.workspace, res.output);
    } catch (e) {
      console.error("Git squash: squashing commits failed", { error: e });
      const conflictWorkspace = workspaceFromError(e);
      if (conflictWorkspace) onWorkspaceChanged(conflictWorkspace);
      setError(errorText(e, "git squash failed"));
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose();
      }}
    >
      <DialogContent data-testid="squash-dialog" className="max-w-xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <GitBranch className="w-4 h-4 text-blue-400" />
            Squash commits on {branch}
          </DialogTitle>
        </DialogHeader>

        <p className="text-xs text-muted-foreground">
          Check commits to combine each one with the commit just before it (the next row down).
          The branch is rewritten; pushing afterward may require a force push.
        </p>

        {operation && (
          <div
            role="alert"
            data-testid="squash-warning"
            className="flex items-start gap-2 rounded border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-300"
          >
            <AlertTriangle className="mt-0.5 w-3.5 h-3.5 shrink-0" />
            <span>Finish or abort the {operation.kind} in progress first.</span>
          </div>
        )}
        {!operation && dirty && (
          <div
            role="alert"
            data-testid="squash-warning"
            className="flex items-start gap-2 rounded border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-300"
          >
            <AlertTriangle className="mt-0.5 w-3.5 h-3.5 shrink-0" />
            <span>Commit or stash your changes first; squash needs a clean working tree.</span>
          </div>
        )}
        {initialOffBranch && (
          <div
            role="alert"
            data-testid="squash-warning"
            className="flex items-start gap-2 rounded border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-300"
          >
            <AlertTriangle className="mt-0.5 w-3.5 h-3.5 shrink-0" />
            <span>
              This commit is not in the 200 loaded commits for {branch}; it may be older or on
              another branch.
            </span>
          </div>
        )}
        {initialBlocked && (
          <div
            role="alert"
            data-testid="squash-warning"
            className="flex items-start gap-2 rounded border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-300"
          >
            <AlertTriangle className="mt-0.5 w-3.5 h-3.5 shrink-0" />
            <span>{initialBlocked}.</span>
          </div>
        )}
        {pushedSelected && (
          <div
            role="alert"
            data-testid="squash-warning"
            className="flex items-start gap-2 rounded border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-300"
          >
            <AlertTriangle className="mt-0.5 w-3.5 h-3.5 shrink-0" />
            <span>
              Some selected commits are already on the remote. Squashing rewrites history, so
              pushing afterward requires a force push.
            </span>
          </div>
        )}

        {loading && (
          <div className="px-1 py-4 text-sm text-muted-foreground">Loading commits…</div>
        )}
        {loadError && (
          <div role="alert" className="rounded bg-red-500/10 px-3 py-2 text-xs text-red-400">
            {loadError}
          </div>
        )}
        {!loading && !loadError && chain && chain.length > 0 && (
          <div className="max-h-72 overflow-auto rounded border border-border divide-y divide-border">
            {chain.map((c, i) => {
              const block = reasons[i];
              const disabled = block !== null || busy;
              const checked = selected.has(c.hash);
              return (
                <label
                  key={c.hash}
                  data-testid="squash-row"
                  data-hash={c.hash}
                  className={cn(
                    "flex items-start gap-2 px-3 py-2 text-xs",
                    disabled ? "opacity-60" : "cursor-pointer hover:bg-muted/40",
                  )}
                >
                  <input
                    type="checkbox"
                    className="mt-0.5"
                    checked={checked}
                    disabled={disabled}
                    onChange={() => toggle(c.hash)}
                    aria-label={`Squash ${c.short} into previous commit`}
                  />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-muted-foreground">{c.short}</span>
                      <span className="truncate font-medium">{c.message}</span>
                      {i === 0 && (
                        <span className="shrink-0 rounded border border-blue-500/50 bg-blue-500/15 px-1 text-[10px] text-blue-300">
                          HEAD
                        </span>
                      )}
                    </div>
                    <div className="truncate text-muted-foreground">
                      {c.author}
                      {block ? ` · ${block}` : ` · combine with ${chain[i + 1].short}`}
                    </div>
                  </div>
                </label>
              );
            })}
          </div>
        )}
        {!loading && !loadError && chain && chain.length === 0 && (
          <div className="px-1 py-4 text-sm text-muted-foreground">No commits on this branch</div>
        )}

        {error && (
          <div
            role="alert"
            data-testid="squash-error"
            className="whitespace-pre-wrap break-words rounded bg-red-500/10 px-3 py-2 text-xs text-red-400"
          >
            {error}
          </div>
        )}

        <DialogFooter className="mt-2">
          <Button variant="outline" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button
            data-testid="squash-confirm"
            onClick={() => void submit()}
            disabled={busy || loading || loadError !== null || selected.size === 0 || workspaceBlocked}
          >
            {busy
              ? "Squashing…"
              : selected.size > 0
                ? `Squash ${selected.size} commit${selected.size === 1 ? "" : "s"}`
                : "Squash"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
