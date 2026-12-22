import { api } from "../api/client";
import type { GitStatus } from "../api/types";
import {
  reportActionError,
  reportActionErrorMessage,
  reportActionNotice,
} from "./actionErrors";
import { eventBus } from "./eventBus";
import { gitStatusEvent } from "./gitStatusEvent";

/**
 * projectGitActions — network git actions (fetch / pull / push) run on a
 * project from outside the Git tab, i.e. the sidebar's right-click menu.
 *
 * The Git tab and this helper share one message formatter so the toast and the
 * panel notice can never disagree about how many commits moved.
 */

export type ProjectGitOp = "fetch" | "pull" | "push";

export interface ProjectGitTarget {
  name: string;
  path: string;
  host?: string;
}

const inFlight = new Set<string>();

// commitsTransferred reports how many commits the mutation moved. For push
// and fetch that is the ahead/behind delta between the status before and
// after; for pull it is the server's own count.
// `ahead` = local commits not yet pushed; `behind` = remote commits not yet
// integrated. A successful push clears ahead; a successful fetch grows
// behind.
//
// A PULL CANNOT USE THE DELTA. `behind` only reflects the remote-tracking ref,
// which is stale until a fetch runs: pulling commits the user never fetched
// leaves behind at 0 before AND after, so the delta is always 0 and the toast
// said "nothing to pull" right after a pull that brought commits in. The pull
// handler counts `oldHEAD..@{u}` itself and returns it as `pulled_commits`.
//
// DO NOT gate on `has_upstream` here. The server's HasUpstream does NOT mean
// "the branch has an upstream" — it means "the branch currently DIVERGES
// from its upstream": internal/server/handler_git.go skips the "+0"/"-0"
// entries of `git status --porcelain=v2 --branch`, and only falls back to
// `rev-parse @{upstream}` when that line is ABSENT. So HasUpstream is FALSE
// whenever the branch is in sync. Gating on it therefore forced the count to
// 0 for every successful push ("nothing to push" after pushing 2 commits).
//
// `ahead`/`behind` are real numbers in both states (0 when in sync), so the
// delta is computable without the flag.
export function commitsTransferred(
  op: "pull" | "push" | "fetch",
  before: GitStatus | null,
  after: GitStatus | null,
): number {
  if (op === "pull") return after?.pulled_commits ?? 0;
  if (!before || !after) return 0;
  const clamp = (n: number) => Math.max(0, n);
  switch (op) {
    case "push":
      return clamp(clamp(before.ahead) - clamp(after.ahead));
    case "fetch":
      // A fetch advances the remote-tracking ref without moving HEAD, so
      // `behind` GROWS when newly discovered remote commits appear. A fetch
      // that discovers nothing leaves both counts unchanged → 0.
      return clamp(clamp(after.behind) - clamp(before.behind));
  }
}

// networkActionMessage builds the success notice for a network action:
// "pulled 3 commits" / "pushed 1 commit" / "fetched 2 commits", or an
// explicit "nothing to pull" / "nothing to push" / "nothing fetched" when
// nothing changed.
export function networkActionMessage(
  op: "pull" | "push" | "fetch",
  before: GitStatus | null,
  after: GitStatus | null,
): string | null {
  const n = commitsTransferred(op, before, after);
  const noun = n === 1 ? "commit" : "commits";
  switch (op) {
    case "pull":
      return n === 0 ? "nothing to pull" : `pulled ${n} ${noun}`;
    case "push":
      return n === 0 ? "nothing to push" : `pushed ${n} ${noun}`;
    case "fetch":
      return n === 0 ? "nothing fetched" : `fetched ${n} ${noun}`;
  }
  return null;
}

/** Runs one network git action on a project and reports the outcome. A
 *  non-repo is named as such rather than surfaced as a git error. The status
 *  read before the action is the "before" snapshot for the commit count. */
export async function runProjectGitAction(op: ProjectGitOp, target: ProjectGitTarget): Promise<void> {
  const key = `${target.host ?? ""}\u0000${target.path}`;
  if (inFlight.has(key)) {
    reportActionNotice(`${target.name}: git ${op} already running`);
    return;
  }
  inFlight.add(key);
  // What the network op returned. Stays null when the op failed, which the
  // finally block handles by re-reading the status.
  let after: GitStatus | null = null;
  let opStarted = false;
  try {
    const before = await api.getGitStatus(target.path, target.host);
    if (!before.is_repo) {
      reportActionErrorMessage(`${target.name} is not a git repo`);
      eventBus.emitLocal(gitStatusEvent(target.path, target.host, before));
      return;
    }
    opStarted = true;
    after = await sendOp(op, target);
    const message = networkActionMessage(op, before, after);
    if (message) reportActionNotice(`${target.name}: ${message}`);
  } catch (e) {
    reportActionError(e, `${target.name}: git ${op}`);
  } finally {
    inFlight.delete(key);
    // The Git tab, the sidebar badge and the sidebar branch refetch or read
    // this frame, so it always carries a real GitStatus. Pull and fetch can
    // move refs or stop on a conflict, so after a failed op the status is
    // re-read rather than reused from before the op.
    if (after) {
      eventBus.emitLocal(gitStatusEvent(target.path, target.host, after));
    } else if (opStarted) {
      await rereadAndPublishStatus(op, target);
    }
  }
}

/** Re-reads the project's status after a failed op and publishes it. A failed
 *  read publishes nothing: a fabricated frame would claim a state nobody read. */
async function rereadAndPublishStatus(op: ProjectGitOp, target: ProjectGitTarget): Promise<void> {
  try {
    const status = await api.getGitStatus(target.path, target.host);
    eventBus.emitLocal(gitStatusEvent(target.path, target.host, status));
  } catch (err) {
    console.error(`${target.name}: could not re-read git status after git ${op}`, err);
  }
}

function sendOp(op: ProjectGitOp, target: ProjectGitTarget): Promise<GitStatus> {
  switch (op) {
    case "fetch":
      return api.gitFetch(target.path, target.host);
    case "pull":
      return api.gitPull(target.path, target.host);
    case "push":
      return api.gitPush(target.path, false, target.host);
  }
}
