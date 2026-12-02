import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { Columns2, Eye, Moon, Pencil, Sun } from "lucide-react";
import type { FileEditorProps } from "./FileEditor";
import PreviewSurface from "../Preview/PreviewSurface";
import LegacyOfficePane from "../Preview/LegacyOfficePane";
import { PrintPreviewButton } from "../Preview/PrintPreviewButton";
import { isLegacyOfficePath, previewOnlyKindForPath, splitPreviewKindForPath } from "../../lib/previewKind";
import { isPrintableKind } from "../Preview/printPreview";
import { useResizableSplit } from "../../hooks/useResizableSplit";
import { useResolvedEditorTheme } from "../../hooks/useResolvedEditorTheme";
import { loadPreviewViewState, previewViewKey, savePreviewViewState } from "../../lib/previewViewState";
import { cn } from "../../lib/utils";
import { toggleEditorAppearance } from "../../lib/editorAppearance";

// Monaco (and its workers) is the single largest dependency in the app. It is
// only ever needed once a text/code tab actually renders, so load it on demand
// instead of shipping it in the entry chunk. `FileEditorProps` above is a
// type-only import and erases at build time, so it does not re-introduce the
// module into the initial graph.
const FileEditor = lazy(() => import("./FileEditor"));

/** Chrome-free placeholder for the Monaco chunk so it does not flash a frame
 *  the editor then replaces. */
function EditorLoading() {
  return (
    <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
      Loading editor…
    </div>
  );
}

type SplitMode = "edit" | "preview" | "split";

const SPLIT_KIND_LABELS: Record<string, string> = {
  markdown: "Markdown",
  html: "HTML",
  image: "SVG",
  excel: "CSV",
  json: "JSON",
  mermaid: "Mermaid",
};

const SPLIT_MODES: { mode: SplitMode; label: string; title: (kind: string) => string; Icon: typeof Pencil }[] = [
  { mode: "edit", label: "Edit", title: (kind) => `Edit the ${SPLIT_KIND_LABELS[kind] ?? kind} source`, Icon: Pencil },
  { mode: "preview", label: "Preview", title: () => "Rendered preview", Icon: Eye },
  { mode: "split", label: "Split", title: () => "Editor and preview side by side", Icon: Columns2 },
];

/** Trailing debounce for the live preview source. React-markdown (plus the
 *  optional Mermaid pane) re-renders on every change, so feeding it the raw
 *  keystroke stream makes a long document janky to type in. 200ms is short
 *  enough to feel live and long enough to coalesce a typing burst. */
const PREVIEW_DEBOUNCE_MS = 200;

function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setDebounced(value), delayMs);
    return () => clearTimeout(t);
  }, [value, delayMs]);
  return debounced;
}

/**
 * Body of a Files-tab editor tab. Binary preview-only formats (PDF, Office
 * documents, images) render the shared PreviewSurface instead of Monaco — the
 * editor only ever showed a "Binary File — Edit anyway" dead end for them.
 * Legacy .doc/.ppt (no in-browser renderer) land on the OS-open fallback pane.
 * Text and code still open in the Monaco editor.
 *
 * **Markdown**, **HTML**, **SVG**, **CSV/TSV**, **JSON**, and **Mermaid**
 * additionally get an Edit / Preview / Split mode switch, with Edit as the
 * default. The Monaco instance is never unmounted when the mode changes
 * (it is hidden with CSS instead), so cursor, scroll, and undo history
 * survive a trip through the preview — and because every editor tab stays
 * mounted (hidden, not unmounted) the chosen mode also survives tab
 * switches. Split feeds PreviewSurface the live editor content so the
 * rendered pane tracks unsaved edits.
 *
 * Routing lives here rather than in `FileEditor` so `FileEditor` stays a pure
 * Monaco surface (it is reused by TextViewer / MarkdownViewer for real text).
 */
export default function FileTabContent(props: FileEditorProps & { active?: boolean; tabId?: string; onDirtyChange?: (dirty: boolean) => void; registerExcelSaveHandler?: (tabId: string, handler: () => Promise<boolean>) => void; unregisterExcelSaveHandler?: (tabId: string) => void }) {
  const previewKind = previewOnlyKindForPath(props.path);
  const isExcelPreview = previewKind === "excel" && /\.xlsx$/i.test(props.path);
  const isPdfPreview = previewKind === "pdf";
  const isDocxPreview = previewKind === "docx";
  const showPreviewToolbar = previewKind !== null && (isExcelPreview || isPrintableKind(previewKind));
  const [excelDirty, setExcelDirty] = useState(false);
  const excelSaveRef = useRef<(() => Promise<boolean>) | null>(null);
  // PDFs open in the reader (PdfViewer); the page editor (PdfEditor) is opt-in
  // through the "Edit pages" toggle, so highlighting happens in the reader.
  const [pdfEditing, setPdfEditing] = useState(false);

  // Report viewer dirtiness (Excel, PDF, DOCX) to the parent (useEditorTabs) so
  // close-confirm and the quit guard see this tab as dirty. `excelDirty` is the
  // source of truth for these preview-only tabs; `props.dirty` (from
  // FileEditorProps) is only for Monaco tabs.
  const { onDirtyChange, registerExcelSaveHandler, unregisterExcelSaveHandler } = props;
  useEffect(() => {
    if (!isExcelPreview && !isPdfPreview && !isDocxPreview) return;
    onDirtyChange?.(excelDirty);
  }, [isExcelPreview, isPdfPreview, isDocxPreview, excelDirty, onDirtyChange]);

  // Stable for the life of this tab. ExcelViewer replaces `excelSaveRef.current`
  // on every edit (its save closes over the revision), so this reads the ref
  // when it runs; a handler captured at registration would save a stale revision.
  const invokeExcelSave = useCallback(async (): Promise<boolean> => {
    const save = excelSaveRef.current;
    if (save === null) throw new Error("Spreadsheet viewer is not mounted, so its edits cannot be saved");
    return save();
  }, []);
  // Registered on mount for every viewer that writes through excelSaveRef (Excel,
  // PDF, DOCX): the handler above resolves the viewer lazily, so it does not need
  // to wait for a dirty change. saveEditorTab refuses a preview-only tab without it.
  const excelTabKey = props.tabId ?? props.path;
  useEffect(() => {
    if (!isExcelPreview && !isPdfPreview && !isDocxPreview) return;
    registerExcelSaveHandler?.(excelTabKey, invokeExcelSave);
    return () => {
      unregisterExcelSaveHandler?.(excelTabKey);
    };
  }, [isExcelPreview, isPdfPreview, isDocxPreview, excelTabKey, invokeExcelSave, registerExcelSaveHandler, unregisterExcelSaveHandler]);

  useEffect(() => {
    if (!isExcelPreview && !isPdfPreview && !isDocxPreview) return;
    const onKeyDown = (e: KeyboardEvent) => {
      // Every editor tab stays mounted, so a background dirty workbook must not
      // save on someone else's keystroke. The App's Cmd/Ctrl+S also saves the
      // active tab; ExcelViewer joins the two calls into one PUT.
      if (!props.active) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s" && excelDirty && excelSaveRef.current) {
        e.preventDefault();
        void excelSaveRef.current();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isExcelPreview, isPdfPreview, isDocxPreview, excelDirty, props.active]);
  // Page/slide for the paginated viewers (PDF, PPTX). PreviewSurface's viewers
  // are controlled by their host, so the Files tab owns the state; it survives
  // tab switches AND project switches because every editor tab stays mounted
  // (hidden, not unmounted). It is also persisted (under the file's canonical
  // identity, shared with PdfViewer's own zoom/scroll entry) so an app reload —
  // the one case that does unmount — resumes where the reader left off.
  const fileViewKey = previewViewKey(props.path, props.projectRoot, props.projectHost);
  const [page, setPage] = useState(() => Math.max(1, loadPreviewViewState(fileViewKey)?.page ?? 1));
  const [slide, setSlide] = useState(() => Math.max(1, loadPreviewViewState(fileViewKey)?.page ?? 1));
  const [mode, setMode] = useState<SplitMode>("edit");
  const split = useResizableSplit();
  const previewContent = useDebouncedValue(props.content, PREVIEW_DEBOUNCE_MS);
  // Shared light/dark override for the editor and its rendered preview (see
  // editorAppearance.ts). Global + persisted, so it follows the user across
  // files and reloads. Polarity comes from the SAME hook FileEditor paints
  // with — derived from the RESOLVED Monaco theme, not from the stored
  // preference or the colour theme's `kind` — so a light `monaco.theme` under a
  // dark colour theme labels the toggle correctly (and its first click visibly
  // changes the palette).
  const { effectiveAppearance } = useResolvedEditorTheme();

  // Persist the paginated viewer's position for this file. Only one of the two
  // viewers is ever mounted for a given file, so pick the index that belongs to
  // this format (a PPTX drives `slide`, a PDF drives `page`) — `page || slide`
  // would be wrong because the unused one stays at its initial 1.
  useEffect(() => {
    if (!previewKind) return;
    savePreviewViewState(fileViewKey, { page: previewKind === "pptx" ? slide : page });
  }, [fileViewKey, previewKind, page, slide]);

  const { onOpenFile, projectRoot: propsProjectRoot } = props;
  const handleOpenFile = useCallback(
    (path: string) => onOpenFile?.(path, propsProjectRoot),
    [onOpenFile, propsProjectRoot],
  );

  // Split-preview formats (markdown, html, svg, csv/tsv) are excluded from
  // previewOnlyKindForPath, so their tabs load real content (isBinary false) and
  // reach the split branch with Monaco still mounted.
  // Other images (png/jpg/etc.) and Excel formats (xlsx/xls) remain preview-only.
  const splitKind = splitPreviewKindForPath(props.path);
  const fileName = props.path.split("/").pop() || props.path;
  if (splitKind && !props.isBinary) {
    return (
      <div className="flex h-full min-h-0 flex-col">
        <div className="flex shrink-0 items-center gap-1 border-b border-border bg-muted/30 px-2 py-1">
          <div
            role="group"
            aria-label={`${SPLIT_KIND_LABELS[splitKind] ?? splitKind} view mode`}
            className="flex shrink-0 items-center overflow-hidden rounded-md border border-border"
          >
            {SPLIT_MODES.map(({ mode: m, label, title, Icon }) => (
              <button
                key={m}
                type="button"
                title={title(splitKind)}
                aria-pressed={mode === m}
                onClick={() => setMode(m)}
                className={cn(
                  "flex items-center gap-1 px-2 py-1 text-xs transition-colors",
                  mode === m
                    ? "bg-accent text-accent-foreground"
                    : "text-muted-foreground hover:bg-muted hover:text-foreground",
                )}
              >
                <Icon className="h-3.5 w-3.5" />
                <span>{label}</span>
              </button>
            ))}
          </div>

          <div className="ml-auto flex items-center gap-1">
            {/* Prints the LIVE editor text, unsaved edits included. */}
            <PrintPreviewButton
              kind={splitKind}
              title={fileName}
              source={{ origin: "editor", path: props.path, content: props.content, projectRoot: props.projectRoot, projectHost: props.projectHost }}
              className="flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            />
            {/* Light/dark override for the Monaco pane AND the rendered preview.
                Lives here (not in FileEditor's header) because the editor pane is
                hidden in Preview mode; this toolbar is visible in all three. */}
            <button
              type="button"
              onClick={() => toggleEditorAppearance(effectiveAppearance)}
              aria-pressed={effectiveAppearance === "light"}
              aria-label="Toggle light or dark theme"
              title={effectiveAppearance === "light" ? "Switch to dark theme" : "Switch to light theme"}
              className="flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              {effectiveAppearance === "light" ? <Moon className="h-3.5 w-3.5" /> : <Sun className="h-3.5 w-3.5" />}
              <span className="hidden sm:inline">{effectiveAppearance === "light" ? "Dark" : "Light"}</span>
            </button>
          </div>
        </div>

        <div ref={split.containerRef} className="relative flex min-h-0 flex-1 overflow-hidden">
          {/* The Monaco pane stays mounted in every mode; `hidden` (not
              unmount) is what preserves cursor/scroll/undo across a preview. */}
          <div
            className={cn(
              "h-full min-w-0",
              mode === "preview" ? "hidden" : mode === "split" ? "shrink-0" : "flex-1",
            )}
            style={mode === "split" ? { width: `${split.ratio * 100}%` } : undefined}
          >
            <Suspense fallback={<EditorLoading />}>
              <FileEditor {...props} hideAppearanceToggle />
            </Suspense>
          </div>

          {mode === "split" && (
            <div
              role="separator"
              aria-orientation="vertical"
              aria-label="Resize editor and preview"
              title="Drag to resize · double-click to reset"
              onPointerDown={split.onPointerDown}
              onDoubleClick={split.resetToDefault}
              className="w-1 shrink-0 cursor-col-resize bg-border hover:bg-accent active:bg-accent"
            />
          )}

          {mode !== "edit" && (
            // Flex column so PreviewSurface's `min-h-0 flex-1` root (and the
            // `h-full` viewer inside it) get a definite height — the same host
            // shape the binary preview-only branch above provides. An
            // auto-height block parent would make `h-full` resolve to auto and
            // the rendered document would overflow instead of scrolling.
            <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
              <PreviewSurface
                path={props.path}
                kind={splitKind}
                projectRoot={props.projectRoot}
                projectHost={props.projectHost}
                content={previewContent}
                onOpenFile={handleOpenFile}
                appearance={effectiveAppearance}
              />
            </div>
          )}
        </div>
      </div>
    );
  }

  if (previewKind) {
    const saveDocumentButton = (
      <button
        type="button"
        onClick={() => void excelSaveRef.current?.()}
        disabled={!excelDirty}
        aria-label="Save document"
        title={excelDirty ? "Save document" : "No unsaved edits"}
        className="rounded border border-border px-2 py-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-50 disabled:hover:bg-transparent disabled:hover:text-muted-foreground"
      >
        Save
      </button>
    );
    return (
      // PreviewSurface's root is `min-h-0 flex-1` and the viewers size
      // themselves with `h-full`, so they need a definite-height flex column
      // (the tab body is `absolute inset-0`). This is the same host shape
      // PreviewHost / PreviewTabPage provide.
      <div className="flex h-full min-h-0 flex-col">
        {showPreviewToolbar && (
          <div className="flex shrink-0 items-center gap-1 border-b border-border bg-muted/30 px-2 py-1 text-xs">
            <span className="truncate text-muted-foreground" title={props.path}>{fileName}</span>
            <div className="ml-auto flex items-center gap-1">
              {(isExcelPreview || isPdfPreview || isDocxPreview) && saveDocumentButton}
              <PrintPreviewButton
                kind={previewKind}
                title={fileName}
                source={{ origin: "disk", path: props.path, projectRoot: props.projectRoot, projectHost: props.projectHost }}
                className="flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              />
            </div>
          </div>
        )}
        {/* The PDF toolbar is its own row: the shared header above is gated on
            printable kinds, and PdfViewer owns print. Save appears only while
            the page editor is open, since that is the only place edits happen. */}
        {isPdfPreview && (
          <div className="flex shrink-0 items-center gap-1 border-b border-border bg-muted/30 px-2 py-1 text-xs">
            <span className="truncate text-muted-foreground" title={props.path}>{fileName}</span>
            <div className="ml-auto flex items-center gap-1">
              {pdfEditing && saveDocumentButton}
              <button
                type="button"
                onClick={() => setPdfEditing((editing) => !editing)}
                disabled={pdfEditing && excelDirty}
                aria-label={pdfEditing ? "Done editing pages" : "Edit pages"}
                title={
                  pdfEditing && excelDirty
                    ? "Save or discard changes first"
                    : pdfEditing
                      ? "Return to the reader"
                      : "Rotate, delete, merge, or annotate pages"
                }
                className="rounded border border-border px-2 py-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-50 disabled:hover:bg-transparent disabled:hover:text-muted-foreground"
              >
                {pdfEditing ? "Done" : "Edit pages"}
              </button>
            </div>
          </div>
        )}
        <PreviewSurface
          path={props.path}
          kind={previewKind}
          projectRoot={props.projectRoot}
          projectHost={props.projectHost}
          page={page}
          onPageChange={setPage}
          slide={slide}
          onSlideChange={setSlide}
          active={props.active}
          editable={isDocxPreview || (isPdfPreview && pdfEditing)}
          allowHighlight={isPdfPreview}
          onDirtyChange={setExcelDirty}
          onSaveRef={excelSaveRef}
        />
      </div>
    );
  }

  if (isLegacyOfficePath(props.path)) {
    return <LegacyOfficePane path={props.path} projectRoot={props.projectRoot} projectHost={props.projectHost} />;
  }

  return (
    <Suspense fallback={<EditorLoading />}>
      <FileEditor {...props} />
    </Suspense>
  );
}
