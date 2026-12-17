import { useEffect, useState } from "react";
import { api } from "../../api/client";
import MermaidViewer from "./MermaidViewer";
import type { EditorAppearance } from "../../lib/editorAppearance";

/** Plain .mmd file → interactive diagram (same viewer as mermaid fences). */
export default function MmdViewer({
  path,
  projectRoot,
  projectHost,
  onOpenFile,
  revision,
  content,
  appearance,
}: {
  path: string;
  projectRoot?: string;
  projectHost?: string;
  onOpenFile: (path: string) => void;
  /** Live-refresh revision from the sidebar PreviewHost; refetched silently
   *  when it changes (AI edited the diagram mid-turn). */
  revision?: number;
  /** Controlled mode (Files-tab split preview): when provided, the diagram
   *  renders from this live editor content instead of fetching from disk. */
  content?: string;
  /** Light/dark override forwarded from PreviewSurface. */
  appearance?: EditorAppearance;
}) {
  const [code, setCode] = useState<string | null>(content ?? null);
  const [error, setError] = useState<string | null>(null);

  // Controlled mode: content prop provided, skip fetch
  useEffect(() => {
    if (content !== undefined) {
      setCode(content);
      setError(null);
      return;
    }
    let cancelled = false;
    const controller = new AbortController();
    setCode(null);
    setError(null);
    api
      .fetchFileRaw(path, projectRoot, projectHost, controller.signal)
      .then((buf) => {
        if (!cancelled) setCode(new TextDecoder().decode(buf));
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [path, projectRoot, projectHost, content]);

  // Live refresh on revision bumps (sidebar live mode only).
  useEffect(() => {
    if (content !== undefined) return;
    if (revision === undefined || revision === 0) return;
    let cancelled = false;
    const controller = new AbortController();
    api
      .fetchFileRaw(path, projectRoot, projectHost, controller.signal)
      .then((buf) => {
        if (!cancelled) setCode(new TextDecoder().decode(buf));
      })
      .catch(() => {
        // Keep the last good diagram on a transient refresh failure.
      });
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [revision, path, projectRoot, projectHost, content]);

  if (error) return <div className="p-4 text-xs text-red-400">Diagram failed: {error}</div>;
  if (code === null) return <div className="p-4 text-xs text-muted-foreground">Loading diagram…</div>;
  return <MermaidViewer path={path} code={code} projectRoot={projectRoot} projectHost={projectHost} onOpenFile={onOpenFile} appearance={appearance} />;
}
