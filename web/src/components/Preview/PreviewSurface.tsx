import { lazy, Suspense } from "react";
import ImageViewer from "./ImageViewer";
import MediaViewer from "./MediaViewer";
import type { PreviewKind } from "../../lib/previewKind";
import { cn } from "../../lib/utils";
import { editorAppearanceClass, type EditorAppearance } from "../../lib/editorAppearance";

// Heavy viewers are code-split. pdf.js, xlsx, docx-preview and mermaid (and,
// transitively through TextViewer/MarkdownViewer → FileEditor, all of Monaco)
// used to sit in the initial bundle purely because this file imported them
// statically — that is what made the entry chunk ~6.7 MB and its parse/compile
// cost part of every cold start. Splitting them behind `lazy` moves them into
// hashed chunks that load on first use and are then immutable-cached.
//
// ImageViewer/MediaViewer stay static: they pull nothing heavy, and the common
// image path should never pay a Suspense round-trip.
const PdfViewer = lazy(() => import("./PdfViewer"));
const PdfEditor = lazy(() => import("./PdfEditor"));
const DocxViewer = lazy(() => import("./DocxViewer"));
const DocxEditor = lazy(() => import("./DocxEditor"));
const PptxViewer = lazy(() => import("./PptxViewer"));
const ExcelViewer = lazy(() => import("./ExcelViewer"));
const MmdViewer = lazy(() => import("./MmdViewer"));
const OwnerMarkdownViewer = lazy(() => import("./OwnerMarkdownViewer"));
const HtmlViewer = lazy(() => import("./HtmlViewer"));
const JsonViewer = lazy(() => import("./JsonViewer"));
const TextViewer = lazy(() => import("./TextViewer"));
const SQLiteViewer = lazy(() => import("./SQLiteViewer"));
const Model3DViewer = lazy(() => import("./Model3DViewer"));

/** Minimal placeholder while a heavy viewer's chunk downloads. Intentionally
 *  chrome-free so it does not flash a layout the viewer then replaces. */
function ViewerLoading() {
  return (
    <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
      Loading viewer…
    </div>
  );
}

export interface PreviewSurfaceProps {
  path: string;
  kind: PreviewKind;
  projectRoot?: string;
  /** Registered remote target (SSH/WSL) for this path's project. When set,
   *  every surface reads through the remote pipeline (same ?host= routing
   *  the editor tabs use): text/markdown via /api/files/content, binary
   *  viewers (pdf/docx/pptx/excel/image/mmd) via /api/files/raw. Without
   *  it a remote path would silently read the server-local filesystem
   *  (or 400 when the remote root isn't a local root). Derived from the
   *  active project at the PreviewHost boundary. */
  projectHost?: string;
  page?: number;
  onPageChange?: (p: number) => void;
  slide?: number;
  onSlideChange?: (s: number) => void;
  onOpenFile?: (p: string) => void;
  /** Live editor source: the Files tab's Split view passes the current editor
   *  content so the rendered pane tracks unsaved edits. Consumed by `markdown`
   *  and `html`; every other kind reads from disk. */
  content?: string;
  /** False while the owning pane is hidden. Passed to viewers that must react
   *  to visibility (PDF finds/rendered window, media playback). Defaults to
   *  true so single-surface hosts (sidebar PreviewHost, PreviewTabPage) need
   *  not thread it. */
  active?: boolean;
  /** Live-refresh revision from the sidebar PreviewHost: bumped whenever the
   *  active session's tool stream mutates this file. Text-surface viewers
   *  (markdown/text/mmd) plus html refetch when it changes; other viewers ignore
   *  it. Omitted (undefined) by hosts without live refresh (Files tab, Preview
   *  tab page) — those keep the fetch-once behaviour. */
  revision?: number;
  /** True while the driving chat turn is running. Text-surface viewers use
   *  it to keep tail-following armed so streaming file growth stays visible
   *  (the "auto scroll" half of the sidebar preview behaviour). */
  followTail?: boolean;
  /** Light/dark override for the rendered preview (Files-tab Edit/Preview/Split
   *  toggle). When set, the surface is wrapped in a scoped palette class and the
   *  polarity-aware viewers (markdown prose, mermaid) follow it. Omitted by the
   *  sidebar/Preview-tab hosts so they keep inheriting the app theme. */
  appearance?: EditorAppearance;
  /** Editable .xlsx (Files-tab preview-only branch): dirty notifications. */
  onDirtyChange?: (dirty: boolean) => void;
  /** Editable .xlsx (Files-tab preview-only branch): exposed save handler. */
  onSaveRef?: { current: (() => Promise<boolean>) | null };
  /** Editable .xlsx (Files-tab preview-only branch): fired when the save handler
   *  is registered, so the host can pick up the ref value (ref writes don't
   *  trigger re-renders). */
  onSaveHandlerRegistered?: () => void;
  /** When true, render the editable variant of a viewer (e.g. PdfEditor). */
  editable?: boolean;
  /** PDF reader only: show the Highlight toolbar button (rewrites the file on
   *  disk). Passed by the Files tab alone. */
  allowHighlight?: boolean;
}

export default function PreviewSurface({
  path,
  kind,
  projectRoot,
  projectHost,
  page,
  onPageChange,
  slide,
  onSlideChange,
  onOpenFile,
  content,
  active,
  revision,
  followTail,
  appearance,
  onDirtyChange,
  onSaveRef,
  onSaveHandlerRegistered,
  editable,
  allowHighlight,
}: PreviewSurfaceProps) {
  const handlePageChange = onPageChange ?? (() => {});
  const handleSlideChange = onSlideChange ?? (() => {});
  const handleOpenFile = onOpenFile ?? (() => {});
  return (
    <div className={cn("min-h-0 flex-1", editorAppearanceClass(appearance), appearance && "bg-background text-foreground")}>
      <Suspense fallback={<ViewerLoading />}>
        {kind === "pdf" && editable && <PdfEditor path={path} projectRoot={projectRoot} projectHost={projectHost} onDirtyChange={onDirtyChange} onSaveRef={onSaveRef} onSaveHandlerRegistered={onSaveHandlerRegistered} />}
        {kind === "pdf" && !editable && <PdfViewer path={path} projectRoot={projectRoot} projectHost={projectHost} page={page ?? 1} onPageChange={handlePageChange} active={active} allowHighlight={allowHighlight} />}
        {kind === "docx" && editable && <DocxEditor path={path} projectRoot={projectRoot} projectHost={projectHost} onDirtyChange={onDirtyChange} onSaveRef={onSaveRef} onSaveHandlerRegistered={onSaveHandlerRegistered} />}
        {kind === "docx" && !editable && <DocxViewer path={path} projectRoot={projectRoot} projectHost={projectHost} />}
        {kind === "pptx" && <PptxViewer path={path} projectRoot={projectRoot} projectHost={projectHost} slide={slide ?? 1} onSlideChange={handleSlideChange} />}
        {kind === "excel" && <ExcelViewer path={path} projectRoot={projectRoot} projectHost={projectHost} content={content} onDirtyChange={onDirtyChange} onSaveRef={onSaveRef} onSaveHandlerRegistered={onSaveHandlerRegistered} />}
        {kind === "mermaid" && <MmdViewer path={path} projectRoot={projectRoot} projectHost={projectHost} onOpenFile={handleOpenFile} revision={revision} content={content} appearance={appearance} />}
        {kind === "markdown" && <OwnerMarkdownViewer path={path} projectRoot={projectRoot} projectHost={projectHost} onOpenFile={handleOpenFile} content={content} revision={revision} followTail={followTail} appearance={appearance} />}
        {/* `content` stays undefined for the sidebar/Preview-tab hosts: HtmlViewer
            then fetches the file itself (the Files tab always passes live text). */}
        {kind === "html" && <HtmlViewer path={path} projectRoot={projectRoot} projectHost={projectHost} content={content} revision={revision} />}
        {kind === "json" && <JsonViewer content={content ?? ""} />}
        {kind === "text" && <TextViewer path={path} projectRoot={projectRoot} projectHost={projectHost} revision={revision} />}
        {kind === "sqlite" && <SQLiteViewer path={path} projectRoot={projectRoot} projectHost={projectHost} revision={revision} />}
        {kind === "image" && <ImageViewer path={path} projectRoot={projectRoot} projectHost={projectHost} content={content} />}
        {/* Keyed by project and path: a new model remounts the viewer so notes,
            dirty/stale flags and the open-note dialog never carry over from the
            previous model. revision is deliberately not in the key (live reload). */}
        {kind === "model3d" && (
          <Model3DViewer
            key={`${projectHost ?? ""}|${projectRoot ?? ""}|${path}`}
            path={path}
            projectRoot={projectRoot}
            projectHost={projectHost}
            revision={revision}
          />
        )}
        {kind === "audio" && <MediaViewer path={path} projectRoot={projectRoot} projectHost={projectHost} kind="audio" active={active} />}
        {kind === "video" && <MediaViewer path={path} projectRoot={projectRoot} projectHost={projectHost} kind="video" active={active} />}
      </Suspense>
    </div>
  );
}
