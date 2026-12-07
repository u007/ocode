/**
 * The page a vault lookup or save is about. It is derived from the URL the
 * browser panel itself loaded, never from a value a page reported in a message.
 */
export interface VaultPage {
  /** Host with port. Used as the stored `site` label and in match copy. */
  host: string;
  /** origin + path, with no query or fragment: the stored login's `url`. */
  url: string;
  /** The page's security origin (scheme + host + port). Sent with a fill, which the frame verifies against its own page. */
  origin: string;
}

/** The vault page for an http(s) URL, or null when the URL has no usable host. */
export function vaultPageOf(rawURL: string): VaultPage | null {
  let u: URL;
  try {
    u = new URL(rawURL);
  } catch {
    // intentionally not logged: a URL that does not parse has no host to match
    return null;
  }
  if ((u.protocol !== "http:" && u.protocol !== "https:") || !u.host) return null;
  return { host: u.host, url: u.origin + u.pathname, origin: u.origin };
}
