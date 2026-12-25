import { useCallback, useEffect, useRef, useState } from "react";
import { api, apiPath, authHeaders } from "../api/client";
import {
  clearEditorDraft,
  hashContent,
  loadEditorDraft,
  loadEditorTabs,
  saveEditorDraft,
  saveEditorTabs,
  isVeloHistoryTab,
  type EditorTabKind,
  type PersistedEditorTab,
} from "../components/Files/editorTabsPersistence";
import { recordRecentFile } from "../components/Files/recentFilesPersistence";
import { showHiddenFilesProjectKey } from "../components/Files/showHiddenFilesPersistence";
import { isLegacyOfficePath, previewOnlyKindForPath } from "../lib/previewKind";
import { isHostUnreachable, noteRemoteHostUnreachable, remoteHostRetryInMs } from "../lib/remoteHostGate";
import { anchorForGrant } from "../lib/outOfProjectFiles";
import { createRemoteLoadGate, decodeRemoteFileContent, isAbortError, loadRemoteFile, type RemoteLoadGate } from "../lib/remoteFileLoad";
import { noteDraftPersistFailure, noteDraftPersistPending, noteDraftPersistSuccess, reconcileDraftGuard } from "../lib/editorDraftGuard";

export interface EditorTab {
  id: string;
  path: string;
  /** Set only for the read-only Velo version-history tab. Absent means a
   *  normal file editor tab. */
  kind?: EditorTabKind;
  projectRoot?: string;
  /** Registered remote target (SSH/WSL) for this tab's project; routes the
   *  content fetch/save and git decorations to the remote host. Empty for
   *  local projects. */
  projectHost?: string;
  content: string;
  originalContent: string;
  /** Server-computed binary detection (bytes.IndexByte(data, 0) >= 0), from
   *  the same /api/files/content response as `content`. */
  isBinary: boolean;
  isDirty: boolean;
  diffVersion: number;
  /** The file changed (or vanished) on disk outside this app while this tab
   *  held unsaved edits — surfaced as a banner until reloaded or dismissed. */
  externalChange: boolean;
  /** When true the opened file is attached to the LLM loop / chat context on
   *  send. Off by default: opening a file never attaches it; the user opts in
   *  with the tab-bar checkbox. Unchecking excludes it without closing the tab. */
  includeInContext: boolean;
  /** Hash of the disk content at the last accepted point (load or successful
   *  save). Used as the expected_hash for the save guard; not rebased on
   *  external-change detection for dirty tabs so a normal save correctly 409s. */
  baseHash: string;
}
export interface ActiveEditorContext {
  path: string;
  projectRoot?: string;
  selection?: { startLine: number; endLine: number };
}

export interface UseEditorTabsResult {
  editorTabs: EditorTab[];
  activeEditorTabId: string | null;
  setActiveEditorTabId: (id: string | null) => void;
  handleOpenFile: (path: string, projectRoot?: string, host?: string) => Promise<boolean>;
  /** Opens (or focuses) the read-only Velo version-history tab for a file. */
  openVeloHistory: (path: string, projectRoot?: string, host?: string) => void;
  /** Grants the file editor access to a path OUTSIDE any project root and
   *  opens it anchored to the granted directory. The grant is editor-only —
   *  it never widens the agent's file scope. */
  openOutsideProject: (path: string, host?: string, projectPath?: string) => Promise<boolean>;
  openFolderPath: (path: string, host?: string, projectPath?: string) => Promise<boolean>;
  reloadTabFromDisk: (id: string) => Promise<void>;
  dismissExternalChange: (id: string) => void;
  handleEditorChange: (id: string, content: string) => void;
  handleSelectionChange: (sel: { startLine: number; endLine: number } | null) => void;
  toggleIncludeInContext: (id: string) => void;
  closeTabsForPaths: (paths: string[], projectRoot?: string, host?: string) => void;
  renameTabPath: (oldPath: string, newPath: string, projectRoot?: string, host?: string) => void;
  activeEditorContext: ActiveEditorContext | null;
  requestCloseTab: (id: string) => void;
  saveEditorTab: (id: string, opts?: { force?: boolean }) => Promise<void>;
  forceSaveEditorTab: (id: string) => Promise<void>;
  pendingClose: { id: string; path: string } | null;
  confirmSaveAndClose: () => Promise<void>;
  confirmDiscardAndClose: () => void;
  cancelClose: () => void;
  saveError: string | null;
  /** Marks a tab's `isDirty` flag (used by preview-only tabs with an in-viewer
   *  editor, such as Excel grids and PDF/DOCX edits, to report dirtiness up to
   *  the tab level for close-confirm / quit guard). */
  setTabDirty: (id: string, dirty: boolean) => void;
  /** Registers a preview-only tab's save handler (Excel, PDF, DOCX viewers) so
   *  `saveEditorTab` can delegate to it. Preview-only tabs never reach
   *  `api.saveFileContent`. */
  registerExcelSaveHandler: (tabId: string, handler: () => Promise<boolean>) => void;
  /** Unregisters a preview-only tab's save handler (tab closed / unmounted). */
  unregisterExcelSaveHandler: (tabId: string) => void;
}

/**
 * Preview-only files (PDF/Office/media and legacy .doc/.ppt) are rendered by a
 * viewer, never Monaco. They carry no editable buffer and their bytes are read
 * by the viewer through /api/files/raw, so the external-change watchers must
 * not fetch /api/files/content for them (that would re-download the whole
 * binary just to compare a hash nothing uses).
 */
/** Decodes a cloud file's bytes as UTF-8, or returns null when they are not text.
 *  `fatal` makes invalid UTF-8 throw instead of becoming U+FFFD, which would
 *  silently change the bytes on save. `ignoreBOM` keeps a leading BOM in the text
 *  so the save writes it back. */
function decodeCloudText(bytes: Uint8Array): string | null {
  try {
    return new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
  } catch {
    return null;
  }
}

/** Cloud tabs have no disk copy the file endpoint can serve. Re-reading one
 *  through /api/files/content would replace its bytes with whatever that
 *  endpoint returns, so every refresh path skips them. */
function isCloudPath(path: string): boolean {
  return path.startsWith("cloud://");
}

function isPreviewOnlyPath(path: string): boolean {
  return previewOnlyKindForPath(path) !== null || isLegacyOfficePath(path);
}

/**
 * Stable id for an editor tab. Host-qualified (`host::projectRoot::path`) so
 * the same projectRoot+path on two projects — a remote SSH project and a local
 * one — are two distinct tabs instead of one tab that silently switches
 * content/host. The local-project form is byte-identical to the historical
 * `editor-<projectRoot>::<path>` so existing persisted ids keep resolving.
 */
function editorTabId(path: string, projectRoot?: string, host?: string): string {
  const scope = [host || "", projectRoot || ""].filter(Boolean).join("::");
  return scope ? `editor-${scope}::${path}` : `editor-${path}`;
}

/** Host/project-qualified id for a file's Velo history tab. Prefixed so it
 *  can stay open beside the file's own editor tab. */
function veloHistoryTabId(path: string, projectRoot?: string, host?: string): string {
  const scope = [host || "", projectRoot || ""].filter(Boolean).join("::");
  return scope ? `velo-history-${scope}::${path}` : `velo-history-${path}`;
}

function tabIdForKind(kind: EditorTabKind | undefined, path: string, projectRoot?: string, host?: string): string {
  return kind === "velo-history" ? veloHistoryTabId(path, projectRoot, host) : editorTabId(path, projectRoot, host);
}

function newVeloHistoryTab(id: string, path: string, projectRoot?: string, host?: string): EditorTab {
  return {
    id,
    kind: "velo-history",
    path,
    projectRoot,
    projectHost: host,
    content: "",
    originalContent: "",
    isBinary: false,
    isDirty: false,
    diffVersion: 0,
    externalChange: false,
    includeInContext: false,
    baseHash: "",
  };
}

// Runs one tab's external-change check unless a previous check for that tab is
// still in flight. The poll, the focus/visibility re-check and the activation
// re-check all go through this, so they cannot stack full downloads of one file.
async function runTabCheckOnce(inFlight: Set<string>, tabId: string, check: () => Promise<void>): Promise<void> {
  if (inFlight.has(tabId)) return;
  inFlight.add(tabId);
  try {
    await check();
  } finally {
    inFlight.delete(tabId);
  }
}

/** Remote restore loads allowed to hold a browser connection at once. */
const RESTORE_LOAD_LIMIT = 3;

/** One saved tab whose restore has not finished (loading, parked or dormant). */
interface RestoreSlot {
  /** Position in the saved list; orders restored tabs against each other. */
  rank: number;
  id: string;
  path: string;
  projectRoot?: string;
  projectHost?: string;
  includeInContext: boolean;
  kind?: EditorTabKind;
  /**
   * Cancelled or failed while holding unsaved edits: the tab is not open and
   * not loading, but it stays in the saved list while that draft exists, so the
   * draft is neither pruned nor lost across a reload.
   */
  dormant: boolean;
}

/** One entry of the list the save writes, with its restore rank when it has one. */
interface PersistItem {
  id: string;
  rank?: number;
  entry: PersistedEditorTab;
}

/**
 * Inserts `item` by restore rank: right after the nearest restored entry saved
 * before it, else right before the nearest one saved after it, else at the
 * front. Entries without a rank (tabs the user opened) keep their order.
 */
function insertRanked<T>(list: T[], item: T, rankOf: (x: T) => number | undefined, rank: number): T[] {
  let after = -1;
  let before = -1;
  list.forEach((x, i) => {
    const r = rankOf(x);
    if (r === undefined) return;
    if (r < rank) after = i;
    else if (r > rank && before === -1) before = i;
  });
  const at = after >= 0 ? after + 1 : before >= 0 ? before : 0;
  return [...list.slice(0, at), item, ...list.slice(at)];
}

export function useEditorTabs(): UseEditorTabsResult {
  const [editorTabs, setEditorTabs] = useState<EditorTab[]>([]);
  const [activeEditorTabId, setActiveEditorTabId] = useState<string | null>(null);
  const [pendingClose, setPendingClose] = useState<{ id: string; path: string } | null>(null);
  // Mirrors `pendingClose` synchronously so close/save handlers that resolve
  // after an await can tell whether the dialog was dismissed meanwhile.
  const pendingCloseRef = useRef<{ id: string; path: string } | null>(null);
  // Tab id → in-flight save promise. A second save joins the running write
  // instead of racing it, and closing a tab waits for it to settle first.
  const saveInFlightRef = useRef<Map<string, Promise<void>>>(new Map());
  const [saveError, setSaveError] = useState<string | null>(null);
  const [activeEditorContext, setActiveEditorContext] = useState<ActiveEditorContext | null>(null);
  const openFileIdsRef = useRef<Set<string>>(new Set());
  // Restore bookkeeping (see the restore effect below).
  const [restoreRev, setRestoreRev] = useState(0);
  const pendingRestoreRef = useRef<RestoreSlot[]>([]);
  const restoreRanksRef = useRef(new Map<string, number>());
  const restoreGateRef = useRef(createRemoteLoadGate(RESTORE_LOAD_LIMIT));
  const savedActiveIdRef = useRef<string | null>(null);
  const restoreActivatedRef = useRef(false);
  /** Set by any open or tab pick the user makes: restored tabs then never steal focus. */
  const userChoseTabRef = useRef(false);
  /** Tab id → save handler, for preview-only tabs whose bytes are written by
   *  their viewer (Univer grid, PDF, DOCX) rather than `api.saveFileContent`. */
  const excelSaveHandlers = useRef<Map<string, () => Promise<boolean>>>(new Map());

  // Refs so callbacks that fire on the typing hot path don't need to close
  // over `editorTabs` / `activeEditorTabId` and thus don't change identity
  // on every keystroke (which would churn downstream Monaco subscriptions).
  const activeEditorTabIdRef = useRef<string | null>(null);
  // Tab ids with an external-change check still downloading. Remote reads have
  // no total timeout, so a check is skipped while the previous one is pending.
  const checkInFlightRef = useRef(new Set<string>());
  useEffect(() => {
    activeEditorTabIdRef.current = activeEditorTabId;
  }, [activeEditorTabId]);

  const fetchFileContent = useCallback(async (path: string, projectRoot?: string, host?: string): Promise<{ content: string; isBinary: boolean }> => {
    const query = new URLSearchParams({ path });
    if (projectRoot) query.set("project_root", projectRoot);
    if (host) query.set("host", host);
    const res = await fetch(apiPath(`/api/files/content?${query.toString()}`), {
      headers: authHeaders(),
    });
    if (!res.ok) {
      // Surface the server's message, not a generic one: the caller has to be
      // able to tell "this file is outside the project root" (grantable) from
      // "this file does not exist" (not grantable). The server's body is
      // {"error": "..."} — a JSON parse failure falls back to the status text.
      const body = await res.json().catch(() => null as { error?: string } | null);
      throw new Error(body?.error || `Failed to load file (${res.status})`);
    }
    const data = await res.json();
    return { content: data.content as string, isBinary: !!data.is_binary };
  }, []);

  // Loads one editor tab WITHOUT placing it: claims the id, reads the file and
  // returns the tab. Resolves null when the file cannot be opened (the claim is
  // released). Rejects with an AbortError when a remote read is cancelled (the
  // claim is released first). `gate` bounds the remote read (see loadRemoteFile).
  // Callers check openFileIdsRef first; this claims the id synchronously.
  const loadEditorTab = useCallback(
    async (path: string, projectRoot?: string, host?: string, gate?: RemoteLoadGate): Promise<EditorTab | null> => {
      const id = editorTabId(path, projectRoot, host);
      // Claim the id SYNCHRONOUSLY before any await. The fetch below is async;
      // claiming only after it resolved let two rapid open calls (double-click
      // on a tree row, restore racing a user click) both pass the guard and
      // append two tabs with the same id — two stacked Monaco editors fighting
      // over focus, selection sync, and caret position.
      openFileIdsRef.current.add(id);

      // Cloud-backed files: fetch content from the connector, open in Monaco,
      // and save back through the cloud write endpoint. Path format:
      // cloud://<connector_id>/<path-within-connector>.
      if (path.startsWith("cloud://")) {
        const rest = path.slice("cloud://".length);
        const slash = rest.indexOf("/");
        const connectorId = slash === -1 ? rest : rest.slice(0, slash);
        const cloudPath = slash === -1 ? "" : rest.slice(slash + 1);
        try {
          // projectRoot is set only for a kakiit hub file; a local file passes none.
          // Bytes, not text: a binary file read as text and saved back is corrupted.
          const res = await api.downloadCloudConnector(connectorId, cloudPath, host, projectRoot || undefined);
          const decoded = isPreviewOnlyPath(path) ? null : decodeCloudText(new Uint8Array(await res.arrayBuffer()));
          const isBinary = decoded === null;
          const content = decoded ?? "";
          return {
            id,
            path,
            projectRoot: projectRoot ?? "",
            projectHost: host,
            content,
            originalContent: content,
            isBinary,
            isDirty: false,
            diffVersion: 0,
            externalChange: false,
            includeInContext: false,
            baseHash: hashContent(content),
          };
        } catch (err) {
          openFileIdsRef.current.delete(id);
          console.error("Failed to open cloud file:", err);
          return null;
        }
      }

      // Preview-only formats (PDF/Office/media) and legacy .doc/.ppt render a
      // viewer (or the OS-open pane) for the Files tab, never Monaco. Skip the
      // /api/files/content fetch: the viewers read their own bytes via
      // /api/files/raw, and a large binary would otherwise be transferred — and
      // JSON-decoded into a JS string — a second time for nothing.
      if (isPreviewOnlyPath(path)) {
        // Preview-only kinds skip the content fetch, so nothing else checks the
        // path before the tab is created. Ask the server to resolve the path and
        // check access, and refuse here so the caller can fall back (folder
        // re-root, or the quick file lookup for a file link). The probe does not
        // stat the file, so it does not report a missing file.
        try {
          await api.checkFileAccess(path, projectRoot, host);
        } catch (err) {
          openFileIdsRef.current.delete(id);
          console.error("Failed to open file:", err);
          return null;
        }
        return {
          id,
          path,
          projectRoot,
          projectHost: host,
          content: "",
          originalContent: "",
          isBinary: true,
          isDirty: false,
          diffVersion: 0,
          externalChange: false,
          includeInContext: false,
          baseHash: "",
        };
      }

      const draft = loadEditorDraft(id);
      let tab: EditorTab;
      try {
        // A remote read streams through the resumable loader (no total timeout,
        // progress card, Cancel). Local reads stay on the plain fetch.
        let disk: { content: string; isBinary: boolean };
        if (host) {
          const decoded = decodeRemoteFileContent(await loadRemoteFile("content", path, projectRoot, host, undefined, gate));
          disk = { content: decoded.content, isBinary: decoded.is_binary };
        } else {
          disk = await fetchFileContent(path, projectRoot, host);
        }
        if (draft && draft.content !== disk.content) {
          // Unsaved edits survive the reload. If the on-disk content no longer
          // matches what the draft was edited against, the file moved under the
          // draft — flag it so the tab shows a conflict banner.
          // Keep baseHash as the old draft base so the save guard still 409s
          // until the user reloads or force-saves; originalContent reflects
          // the current disk for diff display.
          tab = {
            id,
            path,
            projectRoot,
            projectHost: host,
            content: draft.content,
            originalContent: disk.content,
            isBinary: disk.isBinary,
            isDirty: true,
            diffVersion: 0,
            externalChange: draft.baseHash !== hashContent(disk.content),
            includeInContext: false,
            baseHash: draft.baseHash,
          };
        } else {
          if (draft) clearEditorDraft(id); // draft matches disk — it was saved elsewhere
          tab = {
            id,
            path,
            projectRoot,
            projectHost: host,
            content: disk.content,
            originalContent: disk.content,
            isBinary: disk.isBinary,
            isDirty: false,
            diffVersion: 0,
            externalChange: false,
            includeInContext: false,
            baseHash: hashContent(disk.content),
          };
        }
      } catch (err) {
        if (isAbortError(err)) {
          // The user cancelled the load. That says nothing about the file, so the
          // claim is released and the draft is left alone. The rejection reaches
          // the caller, which must not treat a cancel as a missing file.
          openFileIdsRef.current.delete(id);
          throw err;
        }
        if (!draft) {
          // Release the claim — the tab was never created and must be openable
          // again once the failure clears. Returning false lets the caller fall
          // back (e.g. the quick file lookup for an unresolvable file link).
          openFileIdsRef.current.delete(id);
          console.error("Failed to open file:", err);
          return null;
        }
        // The file is gone (deleted/renamed outside the app) but we still hold
        // unsaved edits — open the tab from the draft so the user can inspect
        // and re-save rather than silently losing their work.
        console.error("Failed to open file, restoring unsaved draft instead:", err);
        tab = {
          id,
          path,
          projectRoot,
          projectHost: host,
          content: draft.content,
          originalContent: "",
          isBinary: false,
          isDirty: true,
          diffVersion: 0,
          externalChange: true,
          includeInContext: false,
          baseHash: draft.baseHash,
        };
      }
      return tab;
    },
    [fetchFileContent],
  );

  // Opens a file the user asked for: loads it, then appends and activates it.
  const handleOpenFile = useCallback(
    async (path: string, projectRoot?: string, host?: string): Promise<boolean> => {
      const id = editorTabId(path, projectRoot, host);
      // Any open the user starts is a choice: a restored tab that finishes later must not take focus.
      userChoseTabRef.current = true;
      if (openFileIdsRef.current.has(id)) {
        setActiveEditorTabId(id);
        return true;
      }
      const tab = await loadEditorTab(path, projectRoot, host);
      if (!tab) return false;
      // Defensive dedupe: never append a second tab for an id that slipped
      // through (e.g. a concurrent call that raced ahead of this one).
      setEditorTabs((prev) => (prev.some((t) => t.id === id) ? prev : [...prev, tab]));
      setActiveEditorTabId(id);
      return true;
    },
    [loadEditorTab],
  );

  // The tab bar's selection is the user's choice, so a restored tab that opens
  // later must not take focus from it.
  const selectEditorTab = useCallback((id: string | null) => {
    userChoseTabRef.current = true;
    setActiveEditorTabId(id);
  }, []);

  // Opens the read-only Velo history tab for a file. Its id is separate from
  // the file editor tab's, so both stay open; re-opening focuses the existing
  // history tab instead of duplicating it.
  const openVeloHistory = useCallback((path: string, projectRoot?: string, host?: string) => {
    const id = veloHistoryTabId(path, projectRoot, host);
    userChoseTabRef.current = true;
    if (openFileIdsRef.current.has(id)) {
      setActiveEditorTabId(id);
      return;
    }
    openFileIdsRef.current.add(id);
    const tab = newVeloHistoryTab(id, path, projectRoot, host);
    setEditorTabs((prev) => (prev.some((t) => t.id === id) ? prev : [...prev, tab]));
    setActiveEditorTabId(id);
  }, []);

  // ── Absolute paths outside the active project ─────────────────────────
  //
  // The file surfaces read any absolute path, so a file outside the project
  // opens in place with no grant and no prompt. Only a FOLDER needs the server:
  // it cannot be opened in the editor, so `openFolderPath` asks the server for
  // its canonical root (grantFilePath) and re-roots the Files tree there.
  //
  // Grants are not a permission for the agent, and a folder re-root does not
  // widen the agent's file scope.

  // Re-roots the Files tree on a folder path. False when the path is a file
  // (already tried in place by the caller) or the server cannot resolve it.
  const openFolderPath = useCallback(
    async (path: string, host?: string, projectPath?: string): Promise<boolean> => {
      const clean = path.trim();
      if (!clean) return false;
      let grant: { root: string; path: string };
      try {
        grant = await api.grantFilePath(clean, host);
      } catch (err) {
        console.error("Failed to resolve path:", err);
        return false;
      }
      // Refresh the root list: the server records the path it just resolved.
      window.dispatchEvent(new CustomEvent("ocode:file-grants-changed"));
      if (!grant.root) return false;
      const anchor = anchorForGrant(grant);
      if (anchor === null) {
        throw new Error(`Cannot open ${clean}: it is not inside the granted folder ${grant.root}.`);
      }
      // A file the server resolved: open its canonical path. The first open may
      // have sent a spelling the server could not read (e.g. "~/...").
      if (anchor.path !== "." && anchor.path !== "") {
        return handleOpenFile(grant.path, projectPath, host);
      }
      // host and projectPath scope the event to the tree that asked for it:
      // every mounted FileTree listens, and the root is per server.
      window.dispatchEvent(
        new CustomEvent("ocode:open-folder", { detail: { root: grant.root, host, projectPath } }),
      );
      return true;
    },
    [handleOpenFile],
  );

  // Opens an absolute path in place; when that fails, tries it as a folder.
  const openOutsideProject = useCallback(
    async (path: string, host?: string, projectPath?: string): Promise<boolean> => {
      const clean = path.trim();
      if (!clean) return false;
      let opened = false;
      try {
        opened = await handleOpenFile(clean, projectPath, host);
      } catch (err) {
        // A user cancel is not "not a file": let it reach the caller unchanged.
        if (isAbortError(err)) throw err;
        opened = false;
      }
      if (opened) return true;
      return openFolderPath(clean, host, projectPath);
    },
    [handleOpenFile, openFolderPath],
  );

  // Restores the saved editor tabs once on mount. Every saved tab loads at once,
  // so one parked remote tab blocks nothing, and each tab takes its saved place
  // when it opens. Remote loads share a small gate (see loadRemoteFile). The
  // save below starts at once and keeps every unfinished tab in the saved list.
  const restored = useRef(false);
  const restoreDone = useRef(false);
  const restoreSlot = useCallback(
    async (slot: RestoreSlot): Promise<void> => {
      // Leaves the pending list. A cancelled or failed tab keeps its entry only
      // while it still holds unsaved edits (see RestoreSlot.dormant).
      const leave = (keepIfDraft: boolean) => {
        const keep = keepIfDraft && loadEditorDraft(slot.id) !== null;
        pendingRestoreRef.current = pendingRestoreRef.current.flatMap((s) => {
          if (s !== slot) return [s];
          return keep ? [{ ...s, dormant: true }] : [];
        });
        setRestoreRev((r) => r + 1);
      };
      if (openFileIdsRef.current.has(slot.id)) {
        leave(false);
        return;
      }
      if (slot.kind === "velo-history") {
        const placed = newVeloHistoryTab(slot.id, slot.path, slot.projectRoot, slot.projectHost);
        openFileIdsRef.current.add(slot.id);
        restoreRanksRef.current.set(slot.id, slot.rank);
        setEditorTabs((prev) =>
          prev.some((t) => t.id === slot.id)
            ? prev
            : insertRanked(prev, placed, (t) => restoreRanksRef.current.get(t.id), slot.rank),
        );
        const takesFocus =
          slot.id === savedActiveIdRef.current || (!restoreActivatedRef.current && activeEditorTabIdRef.current === null);
        if (!userChoseTabRef.current && takesFocus) {
          restoreActivatedRef.current = true;
          setActiveEditorTabId(slot.id);
        }
        leave(false);
        return;
      }
      let tab: EditorTab | null;
      try {
        tab = await loadEditorTab(slot.path, slot.projectRoot, slot.projectHost, restoreGateRef.current);
      } catch (err) {
        // Only a user Cancel rejects here. Skip the tab; its draft, if any, survives.
        console.warn("Restoring editor tab was cancelled:", slot.path, err);
        leave(true);
        return;
      }
      if (!tab) {
        leave(true);
        return;
      }
      // Opt-in is applied per tab, so a tab that opens late gets it too.
      const placed: EditorTab = { ...tab, includeInContext: slot.includeInContext };
      restoreRanksRef.current.set(slot.id, slot.rank);
      setEditorTabs((prev) =>
        prev.some((t) => t.id === slot.id)
          ? prev
          : insertRanked(prev, placed, (t) => restoreRanksRef.current.get(t.id), slot.rank),
      );
      // The saved active tab takes focus once it opens. Otherwise a restored tab
      // is shown only while nothing else is, and only until the first one. Neither
      // applies once the user has chosen a tab.
      const takesFocus =
        slot.id === savedActiveIdRef.current || (!restoreActivatedRef.current && activeEditorTabIdRef.current === null);
      if (!userChoseTabRef.current && takesFocus) {
        restoreActivatedRef.current = true;
        setActiveEditorTabId(slot.id);
      }
      leave(false);
    },
    [loadEditorTab],
  );
  useEffect(() => {
    if (restored.current) return;
    restored.current = true;
    const saved = loadEditorTabs();
    if (!saved || saved.tabs.length === 0) {
      restoreDone.current = true;
      return;
    }
    savedActiveIdRef.current = saved.activeId;
    pendingRestoreRef.current = saved.tabs.map((t, rank) => ({
      rank,
      id: tabIdForKind(t.kind, t.path, t.projectRoot, t.projectHost),
      path: t.path,
      projectRoot: t.projectRoot,
      projectHost: t.projectHost,
      includeInContext: t.includeInContext === true,
      kind: t.kind,
      dormant: false,
    }));
    restoreDone.current = true;
    setRestoreRev((r) => r + 1);
    for (const slot of pendingRestoreRef.current) void restoreSlot(slot);
  }, [restoreSlot]);

  // Persist the open tab list whenever it changes. A restore still loading or
  // parked keeps its place in the list, and every id with a live entry (open,
  // loading, parked or dormant) is passed as live, so its draft is never pruned.
  useEffect(() => {
    if (!restoreDone.current) return;
    const live = new Set<string>();
    const pendingIds = new Set<string>();
    let items: PersistItem[] = editorTabs.map((t) => {
      live.add(t.id);
      return {
        id: t.id,
        rank: restoreRanksRef.current.get(t.id),
        entry: {
          path: t.path,
          projectRoot: t.projectRoot,
          projectHost: t.projectHost,
          includeInContext: t.includeInContext,
          ...(t.kind ? { kind: t.kind } : {}),
        },
      };
    });
    for (const slot of pendingRestoreRef.current) {
      if (live.has(slot.id)) continue;
      // A dormant entry keeps its place only while its unsaved draft exists and no tab has it open.
      if (slot.dormant && (loadEditorDraft(slot.id) === null || openFileIdsRef.current.has(slot.id))) continue;
      live.add(slot.id);
      pendingIds.add(slot.id);
      items = insertRanked(
        items,
        {
          id: slot.id,
          rank: slot.rank,
          entry: {
            path: slot.path,
            projectRoot: slot.projectRoot,
            projectHost: slot.projectHost,
            includeInContext: slot.includeInContext,
            ...(slot.kind ? { kind: slot.kind } : {}),
          },
        },
        (x) => x.rank,
        slot.rank,
      );
    }
    const savedActiveId = savedActiveIdRef.current;
    const savedActiveStillPending =
      !userChoseTabRef.current && savedActiveId !== null && pendingIds.has(savedActiveId);
    saveEditorTabs(
      items.map((i) => i.entry),
      savedActiveStillPending ? savedActiveId : activeEditorTabId,
      Array.from(live),
    );
  }, [editorTabs, activeEditorTabId, restoreRev]);

  // Latest tabs, readable from timers/listeners without re-subscribing.
  const editorTabsRef = useRef<EditorTab[]>([]);
  useEffect(() => {
    editorTabsRef.current = editorTabs;
  }, [editorTabs]);

  // Record the active tab in the quick-open picker's recent list. The effect is
  // keyed on the tab's project and path as strings, so typing (which changes
  // only `content`) does not re-record, while a tab that lands after its id is
  // activated still records once it appears.
  const activeTab = editorTabs.find((t) => t.id === activeEditorTabId);
  const recentProjectKey =
    activeTab && !isVeloHistoryTab(activeTab) && activeTab.projectRoot && !activeTab.path.startsWith("cloud://")
      ? showHiddenFilesProjectKey(activeTab.projectRoot, activeTab.projectHost)
      : null;
  const recentPath = activeTab?.path ?? "";
  useEffect(() => {
    if (recentProjectKey === null) return;
    recordRecentFile(recentProjectKey, recentPath);
  }, [recentProjectKey, recentPath]);

  // Keep the quit guard in sync with which tabs are still dirty: closing,
  // discarding, reloading, or saving a tab clears its guard entry (and the
  // native block once none remain).
  useEffect(() => {
    reconcileDraftGuard(editorTabs.filter((t) => t.isDirty).map((t) => t.id));
  }, [editorTabs]);

  // Draft writes are debounced per tab so a localStorage write doesn't run on
  // every keystroke. A trailing debounce alone can be pushed out forever by
  // continuous typing (every keystroke resets the timer), leaving the whole
  // tail of edits in memory — and the quit guard none the wiser. These bound
  // it: a write lands at most DRAFT_WRITE_MAX_WAIT_MS after the first
  // unpersisted keystroke, and at least DRAFT_WRITE_MIN_DELAY_MS after the last
  // one, so the flush always reads a committed buffer.
  const DRAFT_WRITE_DEBOUNCE_MS = 500;
  const DRAFT_WRITE_MAX_WAIT_MS = 1000;
  const DRAFT_WRITE_MIN_DELAY_MS = 50;

  // Debounced draft persistence per tab (localStorage write per keystroke
  // would be wasteful on large files).
  const draftTimers = useRef<Map<string, number>>(new Map());
  // When the current unpersisted batch for a tab started (Date.now()), used to
  // clamp the debounce into an absolute deadline.
  const draftPendingSince = useRef<Map<string, number>>(new Map());

  const flushDraft = useCallback((id: string) => {
    const tab = editorTabsRef.current.find((t) => t.id === id);
    if (!tab) return;
    if (tab.isDirty) {
      const ok = saveEditorDraft(id, { content: tab.content, baseHash: tab.baseHash });
      if (ok) noteDraftPersistSuccess(id);
      else noteDraftPersistFailure(id, tab.path);
    } else {
      clearEditorDraft(id);
      noteDraftPersistSuccess(id);
    }
  }, []);

  const handleEditorChange = useCallback(
    (id: string, content: string) => {
      const applyEdit = (t: EditorTab) =>
        t.id === id ? { ...t, content, isDirty: content !== t.originalContent } : t;
      // Mirror the new content into the synchronous ref immediately: a max-wait
      // flush can fire ~50ms from now, before the effect that syncs
      // editorTabsRef has run, and writing a stale draft would drop the newest
      // keystrokes.
      editorTabsRef.current = editorTabsRef.current.map(applyEdit);
      setEditorTabs((prev) => prev.map(applyEdit));

      // Arm the quit guard right away: until the draft is written these edits
      // exist only in memory, so quitting would drop them silently.
      noteDraftPersistPending(id, editorTabsRef.current.find((t) => t.id === id)?.path ?? "");

      const timers = draftTimers.current;
      const pendingTimer = timers.get(id);
      if (pendingTimer !== undefined) window.clearTimeout(pendingTimer);

      const now = Date.now();
      const startedAt = draftPendingSince.current.get(id);
      if (startedAt === undefined) draftPendingSince.current.set(id, now);
      const elapsed = startedAt === undefined ? 0 : now - startedAt;
      const delay = Math.max(
        DRAFT_WRITE_MIN_DELAY_MS,
        Math.min(DRAFT_WRITE_DEBOUNCE_MS, DRAFT_WRITE_MAX_WAIT_MS - elapsed),
      );
      timers.set(
        id,
        window.setTimeout(() => {
          timers.delete(id);
          draftPendingSince.current.delete(id);
          flushDraft(id);
        }, delay),
      );
    },
    [flushDraft],
  );

  // A reload/quit inside the debounce window would drop the last keystrokes —
  // flush every pending draft synchronously on the way out.
  useEffect(() => {
    const flushAll = () => {
      for (const [id, timer] of draftTimers.current) {
        window.clearTimeout(timer);
        draftPendingSince.current.delete(id);
        flushDraft(id);
      }
      draftTimers.current.clear();
    };
    window.addEventListener("beforeunload", flushAll);
    return () => window.removeEventListener("beforeunload", flushAll);
  }, [flushDraft]);

  const handleSelectionChange = useCallback(
    (sel: { startLine: number; endLine: number } | null) => {
      const current = editorTabsRef.current.find((t) => t.id === activeEditorTabIdRef.current);
      if (current && isVeloHistoryTab(current)) return;
      setActiveEditorContext((prev) => {
        if (prev) {
          return { ...prev, selection: sel ?? undefined };
        }

        const activeId = activeEditorTabIdRef.current;
        if (!activeId) return null;
        const tab = editorTabsRef.current.find((t) => t.id === activeId);
        if (!tab) return null;
        return {
          path: tab.path,
          projectRoot: tab.projectRoot,
          selection: sel ?? undefined,
        };
      });
    },
    [],
  );

  useEffect(() => {
    if (editorTabs.length === 0) {
      setActiveEditorContext(null);
      return;
    }

    if (!activeEditorTabId) {
      setActiveEditorContext(null);
      return;
    }

    const tab = editorTabs.find((t) => t.id === activeEditorTabId);
    if (!tab || isVeloHistoryTab(tab)) {
      setActiveEditorContext(null);
      return;
    }

    setActiveEditorContext((prev) => {
      if (prev?.path === tab.path && prev?.projectRoot === tab.projectRoot) return prev;
      return { path: tab.path, projectRoot: tab.projectRoot };
    });
  }, [activeEditorTabId, editorTabs]);

  const closeTabNow = useCallback((id: string) => {
    openFileIdsRef.current.delete(id);
    const remaining = editorTabsRef.current.filter((t) => t.id !== id);
    editorTabsRef.current = remaining;
    setEditorTabs((prev) => prev.filter((t) => t.id !== id));
    setActiveEditorTabId((prev) => {
      if (prev !== id) return prev;
      return remaining[0]?.id ?? null;
    });
  }, []);

  const setTabDirty = useCallback((id: string, dirty: boolean) => {
    // Returns `prev` when nothing changes, so a caller that re-reports the same
    // flag from an effect does not re-render the whole editor. Mirrored into the
    // synchronous ref too, so a save/close read sees the flag before re-render.
    const apply = (prev: EditorTab[]) => {
      const tab = prev.find((t) => t.id === id);
      if (tab === undefined || tab.isDirty === dirty) return prev;
      return prev.map((t) => (t.id === id ? { ...t, isDirty: dirty } : t));
    };
    editorTabsRef.current = apply(editorTabsRef.current);
    setEditorTabs(apply);
    // Arm the quit guard while an Excel preview tab holds unsaved grid edits, and
    // disarm it once they're saved or discarded. Monaco tabs arm/disarm via
    // noteDraftPersistPending/Success on keystroke/flush; Excel tabs go through
    // this path instead. Kept out of the updater: React may run it twice, and the
    // guard is module-level state.
    const tab = editorTabsRef.current.find((t) => t.id === id);
    if (tab === undefined) return;
    if (dirty) noteDraftPersistPending(id, tab.path);
    else noteDraftPersistSuccess(id);
  }, []);

  const registerExcelSaveHandler = useCallback((tabId: string, handler: () => Promise<boolean>) => {
    excelSaveHandlers.current.set(tabId, handler);
  }, []);

  const unregisterExcelSaveHandler = useCallback((tabId: string) => {
    excelSaveHandlers.current.delete(tabId);
  }, []);

  const setPendingCloseBoth = useCallback((next: { id: string; path: string } | null) => {
    pendingCloseRef.current = next;
    setPendingClose(next);
  }, []);

  // Applies a state change to one tab in BOTH the synchronous ref and React
  // state. Save-success handlers must mirror into the ref: a close request
  // waiting on the save promise resumes in the same microtask, before the
  // effect that would sync the ref after a re-render.
  const patchTab = useCallback((id: string, patch: (t: EditorTab) => EditorTab) => {
    editorTabsRef.current = editorTabsRef.current.map((t) => (t.id === id ? patch(t) : t));
    setEditorTabs((prev) => prev.map((t) => (t.id === id ? patch(t) : t)));
  }, []);

  // Latest save callback, read by a force-save that joined a normal in-flight
  // write (declared before it so the recursive call sees the current function).
  const saveEditorTabRef = useRef<(id: string, opts?: { force?: boolean }) => Promise<void>>(
    () => Promise.resolve(),
  );

  const proceedCloseTab = useCallback(
    (id: string) => {
      const tab = editorTabsRef.current.find((t) => t.id === id);
      if (!tab) return;
      if (tab.isDirty) {
        setPendingCloseBoth({ id, path: tab.path });
      } else {
        closeTabNow(id);
      }
    },
    [closeTabNow, setPendingCloseBoth],
  );

  const requestCloseTab = useCallback(
    (id: string) => {
      const tab = editorTabsRef.current.find((t) => t.id === id);
      if (!tab) return;
      // A save for this tab is still running: wait for it to settle before
      // deciding what closing means. A successful save leaves the tab clean
      // (close with no prompt); a failed one falls through to the confirm
      // dialog. Closing or prompting mid-save let a second write race the
      // first, or a Discard drop a draft the in-flight write still committed.
      const inFlight = saveInFlightRef.current.get(id);
      if (inFlight) {
        void inFlight.then(
          () => proceedCloseTab(id),
          () => proceedCloseTab(id),
        );
        return;
      }
      proceedCloseTab(id);
    },
    [proceedCloseTab],
  );

  const saveEditorTab = useCallback(
    (id: string, opts?: { force?: boolean }): Promise<void> => {
      // A second Cmd+S, Save click or close-confirm while the previous write is
      // still running joins it instead of starting a parallel PUT (which would
      // race the base hash). Every caller settles with the same result.
      const inFlight = saveInFlightRef.current.get(id);
      if (inFlight) {
        if (!opts?.force) return inFlight;
        // A force-save must not be swallowed by a running normal save: wait for
        // it to settle, then start the forced write.
        const next = () => saveEditorTabRef.current(id, opts);
        return inFlight.then(next, next);
      }
      // The synchronous ref is the freshest tab copy on the typing path; a
      // state snapshot captured when this callback was built can lag a keystroke
      // and would save stale bytes / leave the tab dirty.
      const tab = editorTabsRef.current.find((t) => t.id === id);
      if (!tab) return Promise.resolve();
      // The Velo history tab is a read-only view: it has no editor buffer and
      // saving it would write an empty string over the real file.
      if (isVeloHistoryTab(tab)) return Promise.resolve();
      // The bytes this write commits. Clean state afterwards is judged against
      // this snapshot, never against whatever is in the buffer when the
      // response lands: keystrokes typed mid-save were NOT written and must
      // stay dirty (marking them clean cleared the draft and lost them).
      const savedContent = tab.content;
      const savedHash = hashContent(savedContent);

      const run = (async () => {
        // Cloud-backed tabs save through the cloud write endpoint.
        if (tab.path.startsWith("cloud://")) {
          const rest = tab.path.slice("cloud://".length);
          const slash = rest.indexOf("/");
          const connectorId = slash === -1 ? rest : rest.slice(0, slash);
          const cloudPath = slash === -1 ? "" : rest.slice(slash + 1);
          // A binary cloud file was never loaded as text: saving its empty buffer
          // would overwrite the file. Refuse, including a tab restored as binary.
          if (tab.isBinary || isPreviewOnlyPath(tab.path)) {
            const message = "Binary cloud files cannot be saved from the editor; download them instead";
            setSaveError(message);
            throw new Error(message);
          }
          try {
            await api.writeCloudConnector(connectorId, cloudPath, savedContent, tab.projectHost, tab.projectRoot || undefined);
            setSaveError(null);
            patchTab(id, (t) => ({ ...t, originalContent: savedContent, isDirty: t.content !== savedContent, diffVersion: t.diffVersion + 1, externalChange: false, baseHash: savedHash }));
          } catch (err) {
            setSaveError(err instanceof Error ? err.message : "Failed to save cloud file");
            throw err;
          }
          return;
        }
        try {
          // Preview-only tabs (Excel, PDF, DOCX, and the other viewer-only kinds)
          // save through the handler registered via registerExcelSaveHandler, never
          // api.saveFileContent: tab.content is "" for them, so sending it would
          // overwrite the file with zero bytes. A dirty tab with no handler fails
          // loudly; a clean one has nothing to save, so it is a no-op.
          if (isPreviewOnlyPath(tab.path)) {
            const handler = excelSaveHandlers.current.get(id);
            if (!handler) {
              if (!tab.isDirty) return;
              throw new Error(`No save handler is registered for ${tab.path}; refusing to overwrite it with an empty buffer`);
            }
            const success = await handler();
            if (!success) throw new Error("Save failed or was cancelled");
            patchTab(id, (t) => ({ ...t, isDirty: false, diffVersion: t.diffVersion + 1 }));
            clearEditorDraft(id);
            noteDraftPersistSuccess(id);
            setSaveError(null);
            return;
          }
          const expectedHash = tab.baseHash;
          await api.saveFileContent(tab.path, savedContent, tab.projectRoot, expectedHash, opts?.force, tab.projectHost);
          setSaveError(null);
          // Only drop the local draft when the buffer still equals what was
          // written; newer keystrokes keep their draft and their dirty flag.
          const latest = editorTabsRef.current.find((t) => t.id === id);
          if (latest === undefined || latest.content === savedContent) {
            clearEditorDraft(id);
            noteDraftPersistSuccess(id);
          }
          patchTab(id, (t) => ({ ...t, originalContent: savedContent, isDirty: t.content !== savedContent, diffVersion: t.diffVersion + 1, externalChange: false, baseHash: savedHash }));
        } catch (err) {
          const isConflict = err instanceof Error && (err as any).status === 409;
          if (isConflict) {
            patchTab(id, (t) => ({ ...t, externalChange: true }));
            setSaveError("File changed on disk since you opened it — reload from disk or force-save to overwrite.");
          } else {
            setSaveError(err instanceof Error ? err.message : "Failed to save file");
          }
          throw err;
        }
      })();
      saveInFlightRef.current.set(id, run);
      const clear = () => {
        if (saveInFlightRef.current.get(id) === run) saveInFlightRef.current.delete(id);
      };
      run.then(clear, clear);
      return run;
    },
    [patchTab],
  );
  useEffect(() => {
    saveEditorTabRef.current = saveEditorTab;
  }, [saveEditorTab]);

  const forceSaveEditorTab = useCallback(
    async (id: string) => saveEditorTab(id, { force: true }),
    [saveEditorTab],
  );

  const confirmSaveAndClose = useCallback(async () => {
    if (!pendingClose) return;
    const { id } = pendingClose;
    try {
      await saveEditorTab(id);
      // The dialog may have been cancelled/dismissed while the save ran; do
      // not close a tab behind the user's back once it has been dismissed.
      if (pendingCloseRef.current?.id !== id) return;
      closeTabNow(id);
      setPendingCloseBoth(null);
    } catch {
      // saveError is already set by saveEditorTab; keep the dialog open so
      // the user can retry or fall back to Discard/Cancel.
    }
  }, [pendingClose, saveEditorTab, closeTabNow, setPendingCloseBoth]);

  const confirmDiscardAndClose = useCallback(() => {
    if (!pendingClose) return;
    // Discard is the user's way out of a stuck save: close immediately. A late
    // save completion only patches a tab that is already gone.
    closeTabNow(pendingClose.id);
    setPendingCloseBoth(null);
    setSaveError(null);
  }, [pendingClose, closeTabNow, setPendingCloseBoth]);

  const cancelClose = useCallback(() => {
    setPendingCloseBoth(null);
    setSaveError(null);
  }, [setPendingCloseBoth]);

  // Discards in-editor state (and any draft) in favour of the current on-disk
  // content — the "Reload from disk" action on the external-change banner.
  const reloadTabFromDisk = useCallback(
    async (id: string) => {
      const tab = editorTabsRef.current.find((t) => t.id === id);
      if (!tab || isVeloHistoryTab(tab)) return;
      if (isPreviewOnlyPath(tab.path) || isCloudPath(tab.path)) return;
      try {
        const disk = await fetchFileContent(tab.path, tab.projectRoot, tab.projectHost);
        clearEditorDraft(id);
        noteDraftPersistSuccess(id);
        patchTab(id, (t) => ({
          ...t,
          content: disk.content,
          originalContent: disk.content,
          isBinary: disk.isBinary,
          isDirty: false,
          diffVersion: t.diffVersion + 1,
          externalChange: false,
          baseHash: hashContent(disk.content),
        }));
      } catch (err) {
        console.error("Failed to reload file from disk:", err);
      }
    },
    [fetchFileContent, patchTab],
  );

  const dismissExternalChange = useCallback((id: string) => {
    setEditorTabs((prev) => prev.map((t) => (t.id === id ? { ...t, externalChange: false } : t)));
  }, []);

  const closeTabsForPaths = useCallback((paths: string[], projectRoot?: string, host?: string) => {
    const norm = (p: string) => p.replace(/\/+$/, "");
    const targets = paths.map(norm);
    const keepIfOpen = (t: EditorTab) => {
      // History tabs stay open when their file disappears: restoring a
      // deleted file is exactly when the tab is most useful.
      if (isVeloHistoryTab(t)) return true;
      if ((t.projectRoot ?? "") !== (projectRoot ?? "")) return true;
      // Host-qualified: deleting a file in a local project must not close a
      // remote project tab that happens to share the same absolute path.
      if ((t.projectHost ?? "") !== (host ?? "")) return true;
      const tp = norm(t.path);
      for (const del of targets) {
        if (tp === del || tp.startsWith(del + "/")) return false;
      }
      return true;
    };
    editorTabsRef.current = editorTabsRef.current.filter(keepIfOpen);
    setEditorTabs((prev) => {
      const keep = prev.filter(keepIfOpen);
      // Drop orphaned open ids.
      const keepIds = new Set(keep.map((t) => t.id));
      for (const id of Array.from(openFileIdsRef.current)) {
        if (!keepIds.has(id)) openFileIdsRef.current.delete(id);
      }
      return keep;
    });
    setActiveEditorTabId((prev) => {
      if (prev && openFileIdsRef.current.has(prev)) return prev;
      // Active was removed — will be reconciled by render via remaining tabs.
      return prev;
    });
  }, []);

  const renameTabPath = useCallback((oldPath: string, newPath: string, projectRoot?: string, host?: string) => {
    const normOld = oldPath.replace(/\/+$/, "");
    const normNew = newPath.replace(/\/+$/, "");
    const rename = (t: EditorTab) => {
      if ((t.projectRoot ?? "") !== (projectRoot ?? "")) return t;
      if ((t.projectHost ?? "") !== (host ?? "")) return t;
      if (t.path === normOld) {
        return { ...t, path: normNew, id: tabIdForKind(t.kind, normNew, projectRoot, host) };
      }
      if (t.path.startsWith(normOld + "/")) {
        const suffix = t.path.slice(normOld.length);
        const np = normNew + suffix;
        return { ...t, path: np, id: tabIdForKind(t.kind, np, projectRoot, host) };
      }
      return t;
    };
    editorTabsRef.current = editorTabsRef.current.map(rename);
    setEditorTabs((prev) => prev.map(rename));
  }, []);

  // Watch all open tabs for modifications made outside the app: re-fetch
  // each file every 10s (and on window focus / visibility, the moment
  // users typically come back from an external editor). A clean tab
  // silently follows the disk; a dirty tab keeps the user's edits,
  // rebases originalContent onto the new disk state, and raises the
  // externalChange banner. This covers inactive tabs too, so switching
  // back never shows stale content.
  useEffect(() => {
    let cancelled = false;

    const checkTab = async (tab: EditorTab) => {
      if (isVeloHistoryTab(tab)) return;
      if (isPreviewOnlyPath(tab.path) || isCloudPath(tab.path)) return;
      try {
        const disk = await fetchFileContent(tab.path, tab.projectRoot, tab.projectHost);
        if (cancelled) return;
        // Use baseHash for change detection so dirty tabs that haven't rebased
        // don't compare against a stale originalContent that was already
        // updated to the new disk.
        const diskHash = hashContent(disk.content);
        if (diskHash === tab.baseHash) return;
        setEditorTabs((prev) =>
          prev.map((t) => {
            if (t.id !== tab.id || hashContent(disk.content) === t.baseHash) return t;
            if (!t.isDirty) {
              return { ...t, content: disk.content, originalContent: disk.content, isBinary: disk.isBinary, baseHash: diskHash, diffVersion: t.diffVersion + 1 };
            }
            // Dirty: if external edit happens to match the buffer, resolve
            // to clean; otherwise keep the user's edits and flag conflict
            // without rebasing baseHash/originalContent so the save guard 409s.
            if (t.content === disk.content) {
              return { ...t, originalContent: disk.content, isBinary: disk.isBinary, baseHash: diskHash, isDirty: false, externalChange: false, diffVersion: t.diffVersion + 1 };
            }
            return { ...t, externalChange: true };
          }),
        );
      } catch (err) {
        if (tab.projectHost && isHostUnreachable(err)) {
          // The host did not answer. That says nothing about the file, so the
          // tab keeps its state; the host's retry window opens instead.
          noteRemoteHostUnreachable(tab.projectHost);
          return;
        }
        console.error("External-change check failed (file unreadable):", err);
        if (!cancelled) {
          setEditorTabs((prev) =>
            prev.map((t) => (t.id === tab.id && t.isDirty ? { ...t, externalChange: true } : t)),
          );
        }
      }
    };
    const checkOne = (tab: EditorTab) => runTabCheckOnce(checkInFlightRef.current, tab.id, () => checkTab(tab));

    const checkAll = async () => {
      if (document.hidden) return;
      const tabs = editorTabsRef.current;
      if (tabs.length === 0) return;
      // Sequential to avoid thundering reads; parallel is fine too but
      // sequential keeps server contention low when many tabs are open.
      for (const tab of tabs) {
        if (cancelled) break;
        // A host inside its retry window is not asked again until it ends.
        if (tab.projectHost && remoteHostRetryInMs(tab.projectHost) > 0) continue;
        // eslint-disable-next-line no-await-in-loop
        await checkOne(tab);
      }
    };

    const interval = window.setInterval(checkAll, 10_000);
    window.addEventListener("focus", checkAll);
    document.addEventListener("visibilitychange", checkAll);
    return () => {
      cancelled = true;
      window.clearInterval(interval);
      window.removeEventListener("focus", checkAll);
      document.removeEventListener("visibilitychange", checkAll);
    };
  }, [fetchFileContent]);

  // Also re-check the newly activated tab immediately when switching,
  // so the user never briefly sees stale content before the next poll.
  useEffect(() => {
    if (!activeEditorTabId) return;
    let cancelled = false;
    void runTabCheckOnce(checkInFlightRef.current, activeEditorTabId, async () => {
      if (document.hidden) return;
      const tab = editorTabsRef.current.find((t) => t.id === activeEditorTabId);
      if (!tab || isVeloHistoryTab(tab)) return;
      if (isPreviewOnlyPath(tab.path) || isCloudPath(tab.path)) return;
      try {
        const disk = await fetchFileContent(tab.path, tab.projectRoot, tab.projectHost);
        if (cancelled) return;
        const diskHash = hashContent(disk.content);
        if (diskHash === tab.baseHash) return;
        setEditorTabs((prev) =>
          prev.map((t) => {
            if (t.id !== tab.id || hashContent(disk.content) === t.baseHash) return t;
            if (!t.isDirty) {
              return { ...t, content: disk.content, originalContent: disk.content, isBinary: disk.isBinary, baseHash: diskHash, diffVersion: t.diffVersion + 1 };
            }
            if (t.content === disk.content) {
              return { ...t, originalContent: disk.content, isBinary: disk.isBinary, baseHash: diskHash, isDirty: false, externalChange: false, diffVersion: t.diffVersion + 1 };
            }
            return { ...t, externalChange: true };
          }),
        );
      } catch (err) {
        // The periodic check will flag a real problem; this one is only a
        // fast refresh on tab switch.
        console.warn("Activation external-change check failed:", err);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [activeEditorTabId, fetchFileContent]);

  const toggleIncludeInContext = useCallback((id: string) => {
    setEditorTabs((prev) =>
      prev.map((t) =>
        t.id === id && !isVeloHistoryTab(t) ? { ...t, includeInContext: !t.includeInContext } : t,
      ),
    );
  }, []);

  return {
    editorTabs,
    activeEditorTabId,
    setActiveEditorTabId: selectEditorTab,
    handleOpenFile,
    openVeloHistory,
    openOutsideProject,
    openFolderPath,
    reloadTabFromDisk,
    dismissExternalChange,
    handleEditorChange,
    handleSelectionChange,
    toggleIncludeInContext,
    closeTabsForPaths,
    renameTabPath,
    activeEditorContext,
    requestCloseTab,
    saveEditorTab,
    forceSaveEditorTab,
    pendingClose,
    confirmSaveAndClose,
    confirmDiscardAndClose,
    cancelClose,
    saveError,
    setTabDirty,
    registerExcelSaveHandler,
    unregisterExcelSaveHandler,
  };
}
