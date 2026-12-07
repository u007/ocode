import type { GitStatus } from "../api/types";
import type { BusEnvelope } from "./eventBus";

/**
 * The `git_status` bus frame. The server publishes the full GitStatus struct
 * (internal/server/emitters.go), and a local action that changes a repo
 * publishes the same shape through eventBus.emitLocal. Every subscriber reads
 * `env.data` as a GitStatus, so every producer builds its frame here.
 */
export function gitStatusEvent(
  project: string,
  host: string | undefined,
  status: GitStatus,
): BusEnvelope<GitStatus> {
  return { event: "git_status", project, seq: 0, data: status, host };
}

/**
 * The branch a `git_status` frame reports. A frame whose payload is not a
 * GitStatus is a producer bug, so this throws with the event named instead of
 * reading `undefined` off it. The bus logs the throw and keeps delivering to
 * the other subscribers.
 */
export function branchFromGitStatusEvent(env: BusEnvelope): string {
  const data: unknown = env.data;
  if (typeof data !== "object" || data === null || !("branch" in data) || typeof data.branch !== "string") {
    throw new TypeError(
      `git_status event for ${env.project ?? "(no project)"} has no GitStatus payload (got ${JSON.stringify(data)})`,
    );
  }
  return data.branch;
}
