import { useEffect, useRef } from "react";
import { api, type EditorTabsPayload } from "../api/client";
import type { EditorTab } from "./useEditorTabs";

/** A background tab's timers are throttled, so the list is also re-sent on a
 *  fixed cadence. The server drops a window that has been silent for 150 s. */
const EDITOR_TABS_PUSH_MS = 30_000;

/** One id per window load. The server keeps each window's list under it. */
export const windowViewerId = crypto.randomUUID();

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/**
 * Maps open tabs to the push body. Only the fields open_tabs reports leave the
 * browser: project, path, whether the tab is active and whether it has unsaved
 * edits. Content is never sent. A remote (SSH/WSL) tab belongs to its host and
 * is left out.
 */
export function editorTabsPayload(
  tabs: readonly EditorTab[],
  activeId: string | null,
  viewerId: string = windowViewerId,
): EditorTabsPayload {
  return {
    viewer_id: viewerId,
    tabs: tabs
      .filter((t) => !t.projectHost && t.kind !== "velo-history")
      .map((t) => ({
        project: t.projectRoot ?? "",
        path: t.path,
        active: t.id === activeId,
        dirty: t.isDirty,
      })),
  };
}

function push(body: EditorTabsPayload): void {
  api.putEditorTabs(body).catch((err: unknown) => {
    console.warn("editor tabs sync: PUT failed", { error: errorMessage(err) });
  });
}

/**
 * Mirrors this window's open file tabs to the local server, so the open_tabs
 * peer tool can report them. The list is pushed on mount and whenever it
 * changes, and again every 30 seconds. On unmount an empty list is pushed, so
 * the server drops this window at once instead of after the expiry.
 */
export function useEditorTabsSync(tabs: readonly EditorTab[], activeId: string | null): void {
  const payload = editorTabsPayload(tabs, activeId);
  const tabsKey = JSON.stringify(payload.tabs);

  const latest = useRef(payload);
  useEffect(() => {
    latest.current = payload;
  });

  // Runs on mount and whenever the pushed content changes. tabsKey is the
  // content; the body itself is read through latest.
  useEffect(() => {
    push(latest.current);
  }, [tabsKey]);

  useEffect(() => {
    const timer = setInterval(() => push(latest.current), EDITOR_TABS_PUSH_MS);
    return () => clearInterval(timer);
  }, []);

  useEffect(
    () => () => {
      push({ viewer_id: latest.current.viewer_id, tabs: [] });
    },
    [],
  );
}
