/** Helpers for choosing the folder a chat starts in (`Tab.chatFolder` for a
 *  draft, `active_cwd` for a real session).
 *
 *  Paths are compared on whole segments, never with a bare `startsWith`:
 *  `/repo/app` is not inside `/repo/ap`. */

/** Drops trailing slashes, keeping a lone `/` as the root. */
function normalizePath(p: string): string {
  const trimmed = p.replace(/\/+$/, "");
  return trimmed === "" && p.startsWith("/") ? "/" : trimmed;
}

/** True when `folder` is `root` itself or lies beneath it. */
export function isPathWithin(folder: string, root: string): boolean {
  const f = normalizePath(folder);
  const r = normalizePath(root);
  if (!f || !r) return false;
  if (f === r) return true;
  const prefix = r.endsWith("/") ? r : r + "/";
  return f.startsWith(prefix);
}

/** The folder value to store for a pick inside `checkoutRoot`: `undefined`
 *  when the pick is the checkout root itself (the chat then starts there with
 *  no folder recorded), otherwise the normalized folder. */
export function chatFolderFor(
  folder: string,
  checkoutRoot: string,
): string | undefined {
  const f = normalizePath(folder);
  return f === normalizePath(checkoutRoot) ? undefined : f;
}
