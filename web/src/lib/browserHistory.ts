import { useSyncExternalStore } from "react";
import { normalizeBrowseURL } from "./browseURL";

/**
 * browserHistory — the embedded browser's visited-URL list, per project key
 * (`host::path`, the same composite the server keys browser state by).
 *
 * It feeds the address bar's autocomplete and its history menu (open, remove
 * one entry, clear all). It is display-only: nothing here reaches a model.
 *
 * The list is shared server state, synced by browserPersistence through
 * GET/PUT /api/browser-tabs (internal/browsertabs), so every client of a
 * project sees the same history. This module is the client-side store: the
 * persistence layer hydrates it from the server and saves it back when it
 * changes. Entries are most recent first, deduped, and capped at
 * URL_HISTORY_CAP, which mirrors the Go bound.
 */

export const URL_HISTORY_CAP = 100;

/** The server's UTF-8 byte cap for one stored URL (internal/browsertabs
 *  MaxURLBytes), shared with browserPersistence's surface sanitizing. An entry
 *  over it would make the server reject the whole project PUT, stopping tab
 *  sync too, so it is dropped client-side. */
export const MAX_URL_BYTES = 2048;

const EMPTY: string[] = [];

/** One URL in normalized form, or null when it is not an absolute http(s) URL. */
function normalizeEntry(raw: unknown): string | null {
  if (typeof raw !== "string") return null;
  let url: string;
  try {
    url = normalizeBrowseURL(raw);
  } catch {
    // intentionally not logged: an unsupported scheme is an expected input,
    // and null is the caller's signal to skip it.
    return null;
  }
  if (!/^https?:\/\//i.test(url)) return null;
  // Count BYTES, as the server does: a multibyte URL can pass a UTF-16 length
  // check and still be rejected by the Go side.
  if (new TextEncoder().encode(url).length > MAX_URL_BYTES) return null;
  return url;
}

/** Cuts a raw list down to the storable shape: http(s) only, first occurrence
 *  wins (the list is most recent first), capped. Used on server reads and on
 *  legacy data, which may hold anything. */
export function sanitizeURLHistory(raw: unknown): string[] {
  if (!Array.isArray(raw)) return [];
  const out: string[] = [];
  const seen = new Set<string>();
  for (const entry of raw) {
    const url = normalizeEntry(entry);
    if (!url || seen.has(url)) continue;
    seen.add(url);
    out.push(url);
    if (out.length >= URL_HISTORY_CAP) break;
  }
  return out;
}

/** Records a visit: the URL moves to the front, so the list stays deduped and
 *  most recent first. An unparseable URL leaves the list unchanged. */
export function recordURLInHistory(list: string[], url: string): string[] {
  const entry = normalizeEntry(url);
  if (!entry) return list;
  // Same list back when nothing moves: callers use identity to skip work, and
  // a visit to the URL already first changes nothing.
  if (list[0] === entry) return list;
  const next = [entry, ...list.filter((u) => u !== entry)];
  return next.length > URL_HISTORY_CAP ? next.slice(0, URL_HISTORY_CAP) : next;
}

export function removeURLFromHistory(list: string[], url: string): string[] {
  const next = list.filter((u) => u !== url);
  return next.length === list.length ? list : next;
}

/** Autocomplete matches for `query`, most recent first, capped at `limit`.
 *  An empty query offers the most recent entries, as a browser does on focus. */
export function matchURLHistory(list: string[], query: string, limit = 8): string[] {
  const q = query.trim().toLowerCase();
  const matched = q ? list.filter((u) => u.toLowerCase().includes(q)) : list;
  return matched.slice(0, limit);
}

// ── Store (one list per project key) ────────────────────────────────────────

const byKey = new Map<string, string[]>();
// What this client changed locally and the server has not confirmed yet, per
// project key. A server read is authoritative EXCEPT for these: an unsent
// visit is kept, and a pending removal is not resurrected by a read that still
// lists it. A save acknowledges only the entries its payload carried, so a
// change made while it was in flight is not lost.
interface LocalChanges {
  visits: Set<string>;
  removals: Set<string>;
}
const pending = new Map<string, LocalChanges>();
const listeners = new Set<() => void>();

function pendingFor(key: string): LocalChanges {
  let p = pending.get(key);
  if (!p) {
    p = { visits: new Set(), removals: new Set() };
    pending.set(key, p);
  }
  return p;
}

function emit(): void {
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function urlHistoryOf(key: string): string[] {
  return byKey.get(key) ?? EMPTY;
}

/** Makes `urls` this project's history (a server read). No-op when unchanged,
 *  so a re-read does not re-render every subscriber or trigger a save. */
export function hydrateURLHistory(key: string, urls: string[]): void {
  // The server's list wins, with two exceptions for changes this client made
  // and has not saved yet: its unsent visits are kept in front (they are
  // newer), and URLs it removed stay removed. Without that, a read in the
  // middle of a save would drop the edit, or bring a removed URL back for
  // every client.
  const current = byKey.get(key) ?? EMPTY;
  const changes = pending.get(key);
  // The visits Set is oldest-first; the history is newest-first, so it is
  // replayed reversed or an older unsent visit would land ahead of a newer one.
  const unsentVisits = changes ? [...changes.visits].reverse() : [];
  const clean = sanitizeURLHistory([...unsentVisits, ...urls]).filter((u) => !changes?.removals.has(u));
  if (clean.length === current.length && clean.every((u, i) => u === current[i])) return;
  if (clean.length === 0) byKey.delete(key);
  else byKey.set(key, clean);
  emit();
}

export function recordURLVisit(key: string, url: string): void {
  if (!key) return;
  const entry = sanitizeURLHistory([url])[0];
  if (!entry) return;
  const current = byKey.get(key) ?? EMPTY;
  const next = recordURLInHistory(current, url);
  if (next === current) return;
  // Only a visit that changed the list is pending as unsent: an unchanged one
  // (the URL was already first) has nothing to save, and marking it pending
  // would let a later hydrate keep a URL another client removed, and restore
  // it for everyone on the next save.
  const changes = pendingFor(key);
  changes.removals.delete(entry);
  // Delete before add so the Set's order tracks recency: it is replayed
  // newest-first by hydrateURLHistory.
  changes.visits.delete(entry);
  changes.visits.add(entry);
  byKey.set(key, next);
  emit();
}

export function removeURLHistoryEntry(key: string, url: string): void {
  const current = byKey.get(key) ?? EMPTY;
  const next = removeURLFromHistory(current, url);
  if (next === current) return;
  const changes = pendingFor(key);
  changes.removals.add(url);
  changes.visits.delete(url);
  if (next.length === 0) byKey.delete(key);
  else byKey.set(key, next);
  emit();
}

export function clearURLHistory(key: string): void {
  const current = byKey.get(key) ?? EMPTY;
  const changes = pendingFor(key);
  for (const u of current) changes.removals.add(u);
  changes.visits.clear();
  if (!byKey.delete(key)) return;
  emit();
}

/** Called once a save of `key` carrying `sent` (the payload's history list)
 *  has been accepted. Only the changes that payload carried are confirmed: a
 *  removal or visit made while the save was in flight stays pending, so the
 *  read-back cannot undo it. */
export function acknowledgeURLHistorySave(key: string, sent: string[]): void {
  const changes = pending.get(key);
  if (!changes) return;
  const inPayload = new Set(sent);
  // A pending visit whose URL is in the payload: the payload carried it.
  for (const u of [...changes.visits]) if (inPayload.has(u)) changes.visits.delete(u);
  // A pending removal whose URL is AbsENT from the payload: the payload
  // carried that removal. A removal of a URL the payload LISTED cannot be from
  // that payload (a listed URL was not removed when it was built), so it was
  // made while the save was in flight and must stay pending.
  for (const u of [...changes.removals]) if (!inPayload.has(u)) changes.removals.delete(u);
  if (changes.removals.size === 0 && changes.visits.size === 0) pending.delete(key);
}

/** Drops every project's history (tests only). */
export function resetURLHistory(): void {
  byKey.clear();
  pending.clear();
  emit();
}

/** React hook: one project's history, most recent first. */
export function useURLHistory(key: string): string[] {
  return useSyncExternalStore(subscribe, () => urlHistoryOf(key));
}
