import { useState, useRef, useCallback, useEffect, useMemo } from "react";
import Editor, { type OnMount } from "@monaco-editor/react";
import type { editor } from "monaco-editor";
import { Loader2, Settings2, HelpCircle, Save, Sun, Moon } from "lucide-react";
import { api } from "../../api/client";
import { Button } from "../ui/button";
import { cn } from "../../lib/utils";
import { toggleEditorAppearance } from "../../lib/editorAppearance";
import { applyMonacoTheme } from "../../lib/monacoTheme";
import {
  setPersistedMonacoTheme,
  useResolvedEditorTheme,
} from "../../hooks/useResolvedEditorTheme";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "../ui/dialog";
import MonacoSettingsPanel from "./MonacoSettingsPanel";
import EditorHelpDialog from "./EditorHelpDialog";
import { loadEditorScroll, saveEditorScroll } from "./editorTabsPersistence";
import { parseDiffPatch, type DiffLine, type Hunk } from "../../lib/parseDiffPatch";
import { resolveEditorDiffSource } from "../../lib/editorDiffSource";
import { raiseViewZoneForClicks } from "../../lib/monacoViewZone";
import type { ChangeDiff, GitDiffFile, GitStatus } from "../../api/types";

// Ensure Monaco is configured before any editor mounts.
import "../../lib/monaco-setup";
import { languageForFile } from "../../lib/editorLanguage";
import { consumePendingHighlight, setPendingHighlight } from "../../lib/fileSearchHighlight";
import {
  clearEditorModelInfo,
  ensureEditorLinks,
  setEditorModelInfo,
} from "../../lib/editorLinks";
import { VIEWER_VISIBLE_MAX } from "../../lib/viewerContext";
import { throttleTrailing } from "../../lib/viewerDom";

export interface FileEditorProps {
  path: string;
  projectRoot?: string;
  /** Registered remote target (SSH/WSL) for this tab's project; routes git
   *  status/diff decoration fetches to the remote host. */
  projectHost?: string;
  content: string;
  /** Server-computed binary detection for `content`. When omitted, falls back
   *  to a NUL-byte heuristic (callers that don't fetch via the files API). */
  isBinary?: boolean;
  language?: string;
  onChange?: (value: string) => void;
  readOnly?: boolean;
  onOpenSettings?: () => void;
  /** Active session ID for fetching change diffs. Decorations skip when omitted. */
  session?: string;
  /** Bumps when the file is saved so diff decorations refresh from the server. */
  diffVersion?: number;
  /** Called when the selection (non-collapsed range) changes in the editor. */
  onSelectionChange?: (sel: { startLine: number; endLine: number } | null) => void;
  /** Stable id to persist/restore the scroll position under. Skips when omitted. */
  persistKey?: string;
  /** The file changed on disk outside the app while this tab held unsaved
   *  edits — shows a warning banner with reload/dismiss actions. */
  externalChange?: boolean;
  onReloadFromDisk?: () => void;
  onDismissExternalChange?: () => void;
  onForceSave?: () => void;
  /** Called when the user clicks the header Save button. The button is only
   *  rendered when this is provided — read-only preview surfaces (TextViewer /
   *  MarkdownViewer) pass nothing. It exists so touch devices, which have no
   *  Cmd/Ctrl+S, can still save; desktop users keep the shortcut. */
  onSave?: () => void;
  /** Whether the buffer has unsaved edits. Enables the header Save button. */
  dirty?: boolean;
  /** Initial highlight to apply (from content search). If provided, highlights all matches after mount. */
  initialHighlight?: { query: string; line?: number } | null;
  /** Open another file in the Files tab. Only consumed by `FileTabContent`'s
   *  Markdown preview pane (internal links in a rendered `.md`); the Monaco
   *  editor itself ignores it. */
  onOpenFile?: (path: string, projectRoot?: string) => void;
  /** Hide the header's light/dark toggle. `FileTabContent` sets this in its
   *  split-view branch, where the same toggle lives in the mode toolbar (and
   *  the editor header is visible at the same time) — without it a split tab
   *  would show two identical toggles. */
  hideAppearanceToggle?: boolean;
  /** Called once the Monaco instance has mounted, with the live editor. */
  onEditorMount?: (ed: editor.IStandaloneCodeEditor) => void;
  /** Called (throttled) with the 1-based line span in the viewport and its text,
   *  on scroll and on content change. Only wired when provided. */
  onViewportChange?: (view: { start: number; end: number; text: string }) => void;
}

import { memo } from "react";

/**
 * Determine whether a hunk represents a modification (mix of del+add at the
 * same position) vs a pure addition (only add lines).
 */
function isModifiedHunk(hunk: Hunk): boolean {
  return hunk.lines.some((l: DiffLine) => l.type === "del") && hunk.lines.some((l: DiffLine) => l.type === "add");
}

// Extra vertical padding around a deleted-block view zone: 2px top + 2px
// bottom (matching .monaco-deleted-block padding) + 2px slack so a wrap-point
// mismatch can only ever leave a little background, never paint the deleted
// text over the line below.
const DELETED_BLOCK_EXTRA_PX = 6;
// Background of the ocode-light Monaco theme; the editor wrapper paints the
// same colour so no dark seam shows around the editor in light mode.
const LIGHT_EDITOR_BG = "#ffffff";

// Cached 2D context for measuring wrapped deleted-line text. null (canvas
// unavailable, e.g. jsdom) after the first failed attempt.
let deletedBlockMeasureCtx: CanvasRenderingContext2D | null | undefined;

/**
 * Measure the pixel height a deleted-block view zone needs once rendered,
 * accounting for word-wrap (each deleted line may span multiple visual rows).
 * Returns null when measurement is unavailable (no canvas context) — callers
 * fall back to the line-count estimate.
 */
function measureDeletedBlockHeight(
  textLines: string[],
  fontInfo: { fontWeight: string; fontSize: number; fontFamily: string; lineHeight: number },
  contentWidthPx: number,
): number | null {
  if (deletedBlockMeasureCtx === undefined) {
    deletedBlockMeasureCtx = document.createElement("canvas").getContext("2d");
  }
  if (!deletedBlockMeasureCtx) return null;
  // Zone chrome: 8px padding each side + 3px left border + copy button (12px)
  // + 6px flex gap. Biased 2px narrower so a borderline wrap rounds UP to an
  // extra row (a slightly-too-tall zone is harmless; a too-short one paints
  // deleted text over the line below).
  const availWidth = Math.max(contentWidthPx - 8 - 8 - 3 - 12 - 6 - 2, 60);
  deletedBlockMeasureCtx.font = `${fontInfo.fontWeight} ${fontInfo.fontSize}px ${fontInfo.fontFamily}`;
  let rows = 0;
  for (const t of textLines) {
    const w = deletedBlockMeasureCtx.measureText(t).width;
    rows += Math.max(1, Math.ceil(w / availWidth));
  }
  return rows * fontInfo.lineHeight + DELETED_BLOCK_EXTRA_PX;
}

/**
 * Height (px) for a deleted-block view zone, accounting for wrapping. The
 * zone's span always wraps (pre-wrap + break-all) regardless of the editor's
 * wordWrap setting, so the height must always be measured — the line-count
 * estimate is only the fallback when canvas measurement is unavailable.
 */
function computeDeletedZoneHeight(
  ed: editor.IStandaloneCodeEditor,
  monaco: typeof import("monaco-editor"),
  textLines: string[],
): number {
  const fontInfo = ed.getOption(monaco.editor.EditorOption.fontInfo);
  const fallback = textLines.length * fontInfo.lineHeight + DELETED_BLOCK_EXTRA_PX;
  return (
    measureDeletedBlockHeight(textLines, fontInfo, ed.getLayoutInfo().contentWidth) ??
    fallback
  );
}

function FileEditorImpl({
  path,
  projectRoot,
  projectHost,
  content,
  isBinary: isBinaryProp,
  language,
  onChange,
  readOnly = false,
  onOpenSettings,
  session,
  diffVersion,
  onSelectionChange,
  persistKey,
  externalChange = false,
  onReloadFromDisk,
  onDismissExternalChange,
  onForceSave,
  onSave,
  dirty = false,
  initialHighlight,
  hideAppearanceToggle = false,
  onEditorMount,
  onViewportChange,
}: FileEditorProps) {
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null);
  // Store the Monaco API object so it's available in effects that can't reach
  // the onMount closure.
  const monacoRef = useRef<typeof import("monaco-editor") | null>(null);
  const [persistedSettings, setPersistedSettings] = useState<editor.IStandaloneEditorConstructionOptions | null>(null);
  // ONE resolution of the editor palette (lib/monacoTheme.ts, spec §8.6): the
  // Monaco theme to paint, the polarity it actually paints with (toggle label,
  // rendered preview), and whether the wrapper needs the light seam colour.
  // `FileTabContent`'s split toolbar reads the SAME hook, so they cannot
  // disagree about which palette is on screen.
  const { resolved: monacoTheme, effectiveAppearance, isLightSurface } = useResolvedEditorTheme();
  // onMount runs once; read the latest theme through a ref so the mount
  // callback's identity (and therefore the editor instance) never changes when
  // the theme does.
  const monacoThemeRef = useRef(monacoTheme);
  useEffect(() => {
    monacoThemeRef.current = monacoTheme;
  }, [monacoTheme]);
  // Re-apply after mount when the toggle (or the Settings theme) changes. The
  // @monaco-editor/react wrapper also re-applies its `theme` prop, but keeping
  // this explicit covers a change that races the async mount. A VS Code
  // theme's `defineTheme` happens here too, once per id.
  useEffect(() => {
    if (monacoRef.current) applyMonacoTheme(monacoTheme, monacoRef.current);
  }, [monacoTheme]);
  // When the parent doesn't provide onOpenSettings (the current default), the
  // Settings button opens the Monaco settings/extensions panel in a dialog.
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [helpOpen, setHelpOpen] = useState(false);
  // Incremented each time a Monaco editor instance mounts. The diff
  // decorations effect needs to run after mount (editorRef is null during the
  // initial render because Monaco mounts async), and grouping the effects by
  // [path, session, diffVersion, projectRoot] means that effect only ever
  // re-ran on save — so decorations never showed until you saved. Reading this
  // as a dependency re-triggers the decoration fetch once the instance is real.
  const [editorMountVersion, setEditorMountVersion] = useState(0);
  // Binary / unsupported format detection
  const [forceEdit, setForceEdit] = useState(false);
  const lang = language || languageForFile(path);
  const isBinary = isBinaryProp ?? (content !== null && content !== undefined && content.indexOf("\0") >= 0);

  // Refs for diff decoration cleanup
  const decorationIdsRef = useRef<string[]>([]);
  // Deleted-block view zones: id + the live IViewZone delegate (mutable
  // heightInPx) so wrap-aware relayout can resize an existing zone in place.
  const viewZonesRef = useRef<{ id: string; delegate: editor.IViewZone }[]>([]);
  const searchDecorationIdsRef = useRef<string[]>([]);
  const diffLayoutDisposablesRef = useRef<{ dispose: () => void }[]>([]);
  const selectionDisposableRef = useRef<{ dispose: () => void } | null>(null);
  const scrollDisposableRef = useRef<{ dispose: () => void } | null>(null);
  // Viewport listeners, kept apart from scrollDisposableRef (the persisted
  // scroll saver), so each can be disposed without touching the other.
  const viewportScrollDisposableRef = useRef<{ dispose: () => void } | null>(null);
  const viewportContentDisposableRef = useRef<{ dispose: () => void } | null>(null);
  const [activeHighlight, setActiveHighlight] = useState<{ query: string; path: string } | null>(null);

  // Resize deleted-block view zones when the editor geometry or typography
  // changes (window resize, font-size setting, word-wrap toggle). Monaco only
  // re-reads a zone's height when layoutZone() is called, so mutations to the
  // delegate need this explicit pass; unchanged heights are skipped to avoid
  // pointless re-renders.
  const relayoutDeletedZones = useCallback(() => {
    const ed = editorRef.current;
    const monaco = monacoRef.current;
    if (!ed || !monaco || viewZonesRef.current.length === 0) return;
    ed.changeViewZones((accessor) => {
      for (const z of viewZonesRef.current) {
        const textLines = (z.delegate as unknown as { __deletedTextLines?: string[] }).__deletedTextLines ?? [];
        const heightPx = computeDeletedZoneHeight(ed, monaco, textLines);
        if (Math.abs(heightPx - (z.delegate.heightInPx ?? 0)) < 1) continue;
        z.delegate.heightInPx = heightPx;
        accessor.layoutZone(z.id);
      }
    });
  }, []);

  // ── Stable callback refs ──
  // The parent recreates onChange / onSelectionChange on every render (App.tsx
  // inlines `(v) => handleEditorChange(id, v)`). If we pass those identities
  // straight through to Monaco, the @monaco-editor/react wrapper tears down
  // and re-creates its onDidChangeModelContent listener on every keystroke.
  // That shows up as a stutter when typing over a selection (selection
  // replacement fires content + selection events in quick succession). Keep a
  // stable caller that forwards through a ref.
  const onChangeRef = useRef(onChange);
  const onSelectionChangeRef = useRef(onSelectionChange);
  // The parent inlines `() => saveEditorTab(id)` on every render; the memoized
  // outer wrapper skips re-rendering on identity changes, so forward through a
  // ref (same reason as onChangeRef) to always call the latest handler.
  const onSaveRef = useRef(onSave);
  // Last model value this component forwarded to the parent via onChange.
  const lastEmittedRef = useRef<string>(content);
  // Latest incoming content, readable from mount/async callbacks.
  const contentRef = useRef(content);
  useEffect(() => {
    onChangeRef.current = onChange;
  }, [onChange]);
  useEffect(() => {
    onSelectionChangeRef.current = onSelectionChange;
  }, [onSelectionChange]);
  useEffect(() => {
    onSaveRef.current = onSave;
  }, [onSave]);
  const onEditorMountRef = useRef(onEditorMount);
  const onViewportChangeRef = useRef(onViewportChange);
  useEffect(() => {
    onEditorMountRef.current = onEditorMount;
  }, [onEditorMount]);
  useEffect(() => {
    onViewportChangeRef.current = onViewportChange;
  }, [onViewportChange]);
  // Reads the visible span from the live editor and reports it. Throttled so a
  // burst of scroll or typing events reports once per 250 ms, trailing.
  const reportViewport = useMemo(
    () =>
      throttleTrailing(() => {
        const ed = editorRef.current;
        const cb = onViewportChangeRef.current;
        const model = ed?.getModel();
        if (!ed || !cb || !model) return;
        const ranges = ed.getVisibleRanges();
        if (ranges.length === 0) return;
        const start = ranges[0].startLineNumber;
        const end = ranges[ranges.length - 1].endLineNumber;
        const text = model.getValueInRange({
          startLineNumber: start,
          startColumn: 1,
          endLineNumber: end,
          endColumn: model.getLineMaxColumn(end),
        });
        cb({ start, end, text: text.slice(0, VIEWER_VISIBLE_MAX) });
      }, 250),
    [],
  );

  const stableOnChange = useCallback((val: string | undefined) => {
    // Remember what WE emitted so the external-content sync effect can tell
    // "parent echoed our own keystroke back" (skip) from "parent has new
    // content from disk/draft/reload" (apply). Without this, any momentary
    // prop/model divergence makes @monaco-editor/react's controlled sync fire
    // a full-document executeEdits — visually reverting the in-flight
    // keystroke and slamming the caret (the "first keypress is eaten" /
    // "cursor jumps while typing" bug class).
    lastEmittedRef.current = val || "";
    onChangeRef.current?.(val || "");
  }, []);

  // ── Memoized editor options ──
  // Building this object inline makes it a new reference every render, which
  // drives Monaco's `updateOptions` and contributes to jank on the typing
  // hot path. Memoize so options only change when an actual setting does.
  const editorOptions = useMemo<editor.IStandaloneEditorConstructionOptions>(
    () => ({
      readOnly,
      fontFamily: "'JetBrains Mono', 'Fira Code', 'Cascadia Code', 'SF Mono', 'Menlo', monospace",
      scrollBeyondLastLine: false,
      // The editor's width is not fixed: the file-tree pane is drag-resizable
      // and the Markdown Split view animates the pane width while dragging the
      // divider. Without this, Monaco keeps painting at its last laid-out width
      // and wraps/lays out the viewport lines against stale geometry.
      automaticLayout: true,
      insertSpaces: true,
      renderWhitespace: "selection",
      bracketPairColorization: { enabled: true },
      autoClosingBrackets: "always",
      autoClosingQuotes: "always",
      formatOnPaste: true,
      smoothScrolling: true,
      cursorBlinking: "smooth",
      // Smooth caret animation renders the caret ~30-60ms BEHIND the insertion
      // point; during fast typing it visibly trails the text and appears to
      // land in the wrong place (user-reported "cursor lags / mispositions
      // while typing"). Keep blinking smooth, drop the position animation.
      cursorSmoothCaretAnimation: "off",
      padding: { top: 8 },
      suggest: {
        showKeywords: true,
        showSnippets: true,
      },
      multiCursorModifier: "alt",
      selectionClipboard: true,
      links: true,
      // Persisted settings override defaults — intentionally spread last so a
      // user's saved fontSize/tabSize etc. win without recreating the object
      // when `persistedSettings` hasn't changed.
      ...persistedSettings,
    }),
    [readOnly, persistedSettings],
  );

  // Load persisted Monaco settings on mount
  useEffect(() => {
    api
      .getMonacoSettings()
      .then((s) => {
        // The persisted `monaco.theme` reaches the shared resolver store; other
        // surfaces (FileTabContent's toolbar) read it from there, so there is
        // exactly one request.
        setPersistedMonacoTheme(s.theme);
        setPersistedSettings({
          fontSize: s.font_size,
          tabSize: s.tab_size,
          wordWrap: s.word_wrap ? "on" : "off",
          minimap: { enabled: s.minimap },
          lineNumbers: s.line_numbers ? "on" : "off",
        });
      })
      .catch((err: unknown) => {
        // Keep the last known theme (the store starts at the default); a
        // transient settings failure must not discard the user's palette.
        console.warn("[FileEditor] failed to load persisted Monaco settings", err);
      });
  }, []);

  const scrollSaveTimer = useRef<number | null>(null);

  // Keep contentRef in sync for mount-time and async readers.
  useEffect(() => {
    contentRef.current = content;
  }, [content]);

  // ── External content sync (uncontrolled editor) ──
  // The editor is UNCONTROLLED: it owns its model while the user types, and
  // this effect applies only GENUINE external content changes (reload from
  // disk, draft restore, clean-tab disk follow). A change that merely echoes
  // what we emitted via onChange is skipped — feeding user edits back through
  // the value prop is what made @monaco-editor/react's controlled sync fire a
  // full-document executeEdits on any divergence, eating keystrokes over a
  // selection and yanking the caret.
  useEffect(() => {
    const ed = editorRef.current;
    const model = ed?.getModel();
    if (!ed || !model) return;
    const incoming = content;
    if (incoming === model.getValue()) return;
    if (incoming === lastEmittedRef.current) return;

    lastEmittedRef.current = incoming;
    const sel = ed.getSelection();
    model.pushEditOperations(
      sel ? [sel] : [],
      [{ range: model.getFullModelRange(), text: incoming }],
      () => null,
    );
    // Restore the caret/selection (clamped to the new text automatically).
    if (sel) {
      try {
        ed.setSelection(sel);
      } catch {
        // Selection no longer valid in the new text — Monaco already clamped.
      }
    }
  }, [content]);

  // Cleanup Monaco disposables on unmount.
  useEffect(() => {
    return () => {
      selectionDisposableRef.current?.dispose();
      scrollDisposableRef.current?.dispose();
      selectionDisposableRef.current = null;
      scrollDisposableRef.current = null;
      reportViewport.cancel();
      viewportScrollDisposableRef.current?.dispose();
      viewportContentDisposableRef.current?.dispose();
      viewportScrollDisposableRef.current = null;
      viewportContentDisposableRef.current = null;
    };
  }, [reportViewport]);

  // ── Selection tracking ──
  // Wired inside handleEditorMount (where the editor instance is guaranteed
  // non-null) and forwarded through a ref so we never tear down the Monaco
  // listener on parent renders. The previous empty-deps effect read
  // editorRef.current during the first commit — always null, because Monaco
  // is created asynchronously by @monaco-editor/loader AFTER effects run — so
  // the subscription silently never attached. Disposables are tracked so they
  // can be cleaned up on unmount.
  const wireSelectionTracking = useCallback((ed: editor.IStandaloneCodeEditor) => {
    selectionDisposableRef.current?.dispose();
    const d = ed.onDidChangeCursorSelection((e) => {
      const cb = onSelectionChangeRef.current;
      if (!cb) return;
      const sel = e.selection;
      if (sel.startLineNumber === sel.endLineNumber && sel.startColumn === sel.endColumn) {
        cb(null);
      } else {
        cb({
          startLine: sel.startLineNumber,
          endLine: sel.endColumn === 1 ? sel.endLineNumber - 1 : sel.endLineNumber,
        });
      }
    });
    selectionDisposableRef.current = d;
    return d;
  }, []);

  const handleEditorMount: OnMount = useCallback((ed, monaco) => {
    editorRef.current = ed;
    monacoRef.current = monaco;
    // Focus only a visible editor, and never while the user is typing
    // elsewhere: hidden background tabs and preview panes mount too, and
    // stealing focus from the composer mid-keystroke edits the file.
    const active = document.activeElement as HTMLElement | null;
    const typing =
      !!active && (active.tagName === "TEXTAREA" || active.tagName === "INPUT" || active.isContentEditable);
    if (!typing && ed.getDomNode()?.offsetParent !== null) {
      ed.focus();
    }
    // Register clickable import / file-path links inside the editor.
    try {
      ensureEditorLinks(monaco);
    } catch {
      // ignore provider registration failures (test env, older Monaco)
    }
    const initialModel = ed.getModel();
    if (initialModel) setEditorModelInfo(initialModel.uri.toString(), { path, projectRoot });

    // Selection tracking (see wireSelectionTracking above).
    wireSelectionTracking(ed);

    // Viewport tracking, wired only when the parent asks for it. Content
    // changes cover the initial set, external syncs and typing.
    if (onViewportChangeRef.current) {
      viewportScrollDisposableRef.current?.dispose();
      viewportContentDisposableRef.current?.dispose();
      viewportScrollDisposableRef.current = ed.onDidScrollChange(() => reportViewport());
      viewportContentDisposableRef.current = ed.onDidChangeModelContent(() => reportViewport());
      reportViewport();
    }

    // Content may have arrived between the first render and this async mount
    // (loader resolution). Reconcile once so the model never starts stale.
    const model = ed.getModel();
    if (model && contentRef.current !== model.getValue()) {
      lastEmittedRef.current = contentRef.current;
      model.pushEditOperations(
        [],
        [{ range: model.getFullModelRange(), text: contentRef.current }],
        () => null,
      );
    }

    // Restore the persisted scroll position and keep it saved (debounced) as
    // the user scrolls, so reopening this file lands where they left off.
    if (persistKey) {
      const savedTop = loadEditorScroll(persistKey);
      if (savedTop > 0) ed.setScrollTop(savedTop);
      scrollDisposableRef.current?.dispose();
      const scrollDisp = ed.onDidScrollChange(() => {
        if (scrollSaveTimer.current !== null) window.clearTimeout(scrollSaveTimer.current);
        scrollSaveTimer.current = window.setTimeout(() => {
          saveEditorScroll(persistKey, ed.getScrollTop());
        }, 300);
      });
      scrollDisposableRef.current = scrollDisp;
    }

    // Match the shadcn dark theme
    monaco.editor.defineTheme("ocode-dark", {
      base: "vs-dark",
      inherit: true,
      rules: [],
      colors: {
        "editor.background": "#09090b", // zinc-950
        "editor.foreground": "#e4e4e7", // zinc-200
        "editorCursor.foreground": "#e4e4e7",
        "editor.lineHighlightBackground": "#27272a1a", // zinc-800 at 10%
        "editorLineNumber.foreground": "#52525b", // zinc-600
        "editorLineNumber.activeForeground": "#a1a1aa", // zinc-400
        "editor.selectionBackground": "#264f78", // blue-800
        "editor.inactiveSelectionBackground": "#264f7840",
        "editor.selectionHighlightBackground": "#3a3d410a",
        "editorBracketMatch.background": "#3a3d4150",
        "editorBracketMatch.border": "#3a3d41",
        "editorGutter.background": "#09090b",
        "editorWidget.background": "#18181b", // zinc-900
        "editorWidget.border": "#27272a", // zinc-800
        "input.background": "#18181b",
        "input.border": "#27272a",
        "input.foreground": "#e4e4e7",
        "list.activeSelectionBackground": "#27272a",
        "list.hoverBackground": "#27272a50",
        "editorSuggestWidget.background": "#18181b",
        "editorSuggestWidget.border": "#27272a",
        "editorSuggestWidget.selectedBackground": "#27272a",
        "editorHoverWidget.background": "#18181b",
        "editorHoverWidget.border": "#27272a",
        "scrollbar.shadow": "#00000000",
        "scrollbarSlider.background": "#52525b60",
        "scrollbarSlider.hoverBackground": "#52525b90",
        "scrollbarSlider.activeBackground": "#52525b",
        "minimap.background": "#09090b",
      },
    });

    // Light counterpart of the custom dark theme; matches the neutral light
    // preview palette (index.css .editor-appearance-light).
    monaco.editor.defineTheme("ocode-light", {
      base: "vs",
      inherit: true,
      rules: [],
      colors: {
        "editor.background": LIGHT_EDITOR_BG,
        "editor.foreground": "#18181b",
        "editorCursor.foreground": "#18181b",
        "editor.lineHighlightBackground": "#f4f4f5",
        "editorLineNumber.foreground": "#a1a1aa",
        "editorLineNumber.activeForeground": "#52525b",
        "editor.selectionBackground": "#bfdbfe",
        "editor.inactiveSelectionBackground": "#bfdbfe80",
        "editor.selectionHighlightBackground": "#d4d4d80a",
        "editorBracketMatch.background": "#d4d4d850",
        "editorBracketMatch.border": "#a1a1aa",
        "editorGutter.background": "#ffffff",
        "editorWidget.background": "#fafafa",
        "editorWidget.border": "#e4e4e7",
        "input.background": "#ffffff",
        "input.border": "#e4e4e7",
        "input.foreground": "#18181b",
        "list.activeSelectionBackground": "#e4e4e7",
        "list.hoverBackground": "#f4f4f5",
        "editorSuggestWidget.background": "#ffffff",
        "editorSuggestWidget.border": "#e4e4e7",
        "editorSuggestWidget.selectedBackground": "#e4e4e7",
        "editorHoverWidget.background": "#ffffff",
        "editorHoverWidget.border": "#e4e4e7",
        "scrollbar.shadow": "#00000000",
        "scrollbarSlider.background": "#a1a1aa60",
        "scrollbarSlider.hoverBackground": "#a1a1aa90",
        "scrollbarSlider.activeBackground": "#a1a1aa",
        "minimap.background": "#ffffff",
      },
    });

    applyMonacoTheme(monacoThemeRef.current, monaco);
    // Inject search highlight style once
    if (!document.getElementById("ocode-search-highlight-style")) {
      const style = document.createElement("style");
      style.id = "ocode-search-highlight-style";
      style.textContent = `
        .search-highlight { background-color: rgba(250, 204, 21, 0.35) !important; border: 1px solid rgba(250, 204, 21, 0.6); border-radius: 2px; }
        .search-highlight-current { background-color: rgba(250, 204, 21, 0.65) !important; }
      `;
      document.head.appendChild(style);
    }
    setEditorMountVersion((v) => v + 1);
    onEditorMountRef.current?.(ed);
  }, [persistKey, wireSelectionTracking, reportViewport]);

// ── Inline diff decorations ──
  // Fetch the diffs whenever path/session/diffVersion changes, pick the source
  // (git working-tree/unstaged diff in a repo via resolveEditorDiffSource,
  // else the per-session change diff), parse it, and apply deltaDecorations
  // (for added/modified lines) and view zones (for deleted lines).
  useEffect(() => {
    const ed = editorRef.current;
    const monaco = monacoRef.current;
    if (!ed || !monaco || !session) return;

    let cancelled = false;

    // Clear previous decorations/zones before each fetch so switching files
    // never leaves the previous path's highlights behind.
    if (decorationIdsRef.current.length > 0) {
      ed.deltaDecorations(decorationIdsRef.current, []);
      decorationIdsRef.current = [];
    }
    // View zones must be removed one at a time; their layout subscriptions
    // go with them.
    for (const { id: zoneId } of viewZonesRef.current) {
      ed.changeViewZones((accessor) => {
        accessor.removeZone(zoneId);
      });
    }
    viewZonesRef.current = [];
    for (const d of diffLayoutDisposablesRef.current) d.dispose();
    diffLayoutDisposablesRef.current = [];

    const applyPatch = (patch: string) => {
      if (cancelled) return;
      const hunks = parseDiffPatch(patch);
      if (hunks.length === 0) return;

      const decorations: editor.IModelDeltaDecoration[] = [];
      const zoneDefs: { afterLine: number; lines: { text: string }[] }[] = [];

      for (const hunk of hunks) {
        const modified = isModifiedHunk(hunk);
        const delRunLines: string[] = [];
        let currentNewLine = hunk.newStart;

        const flushDeletionRun = () => {
          if (delRunLines.length === 0) return;
          zoneDefs.push({
            afterLine: Math.max(currentNewLine - 1, 1),
            lines: delRunLines.map((t: string) => ({ text: t })),
          });
          delRunLines.length = 0;
        };

        for (const line of hunk.lines) {
          if (line.type === "add") {
            // If this add is replacing one or more deleted lines, emit the
            // deleted block before the added text so the visual order matches
            // the diff hunk.
            flushDeletionRun();

            // Added/modified line — highlight with decoration
            const className = modified
              ? "diff-line-modified"
              : "diff-line-added";
            const gutter = modified ? "diff-gutter-modified" : "diff-gutter-added";
            decorations.push({
              range: new monaco.Range(currentNewLine, 1, currentNewLine, 1),
              options: {
                isWholeLine: true,
                className,
                linesDecorationsClassName: gutter,
                minimap: {
                  color: modified ? "#eab308" : "#22c55e",
                  position: monaco.editor.MinimapPosition.Gutter,
                },
              },
            });
            currentNewLine++;
          } else if (line.type === "del") {
            delRunLines.push(line.text);
          } else {
            // Context line — flush any pending deletion run as a view zone
            // above THIS line (since it's the line after the deletion).
            flushDeletionRun();
            currentNewLine++;
          }
        }

        // Flush trailing deletion run at end of hunk
        flushDeletionRun();
      }

      // Apply decorations
      decorationIdsRef.current = ed.deltaDecorations([], decorations);

      // Apply view zones
      const fontInfo = ed.getOption(monaco.editor.EditorOption.fontInfo);
      const layoutDisposables: { dispose: () => void }[] = [];
      ed.changeViewZones((accessor) => {
        for (const zd of zoneDefs) {
          const textLines = zd.lines.map((l) => l.text);
          const domNode = document.createElement("div");
          domNode.className = "monaco-deleted-block";
          domNode.style.cssText = [
            "background: rgba(127, 17, 17, 0.15);",
            "border-left: 3px solid rgba(239, 68, 68, 0.6);",
            "padding: 2px 8px;",
            // Match the editor's own typography so the zone's wrap points and
            // line heights agree with the code around it. A hardcoded 12px
            // drifts from the user's font size and desyncs the measured zone
            // height from the real render.
            `font-family: ${fontInfo.fontFamily};`,
            `font-size: ${fontInfo.fontSize}px;`,
            `font-weight: ${fontInfo.fontWeight};`,
            `line-height: ${fontInfo.lineHeight}px;`,
            "color: rgba(239, 68, 68, 0.7);",
            "display: flex;",
            "align-items: flex-start;",
            "gap: 6px;",
            "user-select: text;",
            "overflow: hidden;",
          ].join(" ");

          // Copy button
          const copyBtn = document.createElement("button");
          copyBtn.innerHTML = [
            '<svg width="12" height="12" viewBox="0 0 24 24" fill="none"',
            '  stroke="currentColor" stroke-width="2"',
            '  stroke-linecap="round" stroke-linejoin="round">',
            '  <rect x="9" y="9" width="13" height="13" rx="2" ry="2"/>',
            '  <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
            "</svg>",
          ].join("\n");
          copyBtn.title = "Copy deleted text";
          copyBtn.style.cssText = [
            "background: none;",
            "border: none;",
            "cursor: pointer;",
            "color: rgba(239, 68, 68, 0.5);",
            "padding: 0;",
            "flex-shrink: 0;",
            "margin-top: 2px;",
          ].join(" ");
          copyBtn.onmouseover = () => { copyBtn.style.color = "rgba(239, 68, 68, 0.9)"; };
          copyBtn.onmouseout = () => { copyBtn.style.color = "rgba(239, 68, 68, 0.5)"; };
          copyBtn.onclick = (e: MouseEvent) => {
            e.stopPropagation();
            const text = zd.lines.map((l) => l.text).join("\n");
            navigator.clipboard.writeText(text).catch(console.error);
          };

          const textSpan = document.createElement("span");
          textSpan.style.cssText = "white-space: pre-wrap; word-break: break-all; overflow-wrap: anywhere; flex: 1; min-width: 0;";
          textSpan.textContent = zd.lines.map((l) => l.text).join("\n");

          domNode.appendChild(copyBtn);
          domNode.appendChild(textSpan);

          // Word-wrap-aware zone height: a fixed heightInLines undercounts
          // whenever a deleted line wraps, and the overflowing red text then
          // paints over the lines below the block (user-reported bug). The
          // delegate object is kept so relayoutDeletedZones() can resize the
          // zone when the editor is resized or its typography changes.
          const zone: editor.IViewZone = {
            afterLineNumber: Math.max(zd.afterLine, 1),
            heightInPx: computeDeletedZoneHeight(ed, monaco, textLines),
            domNode,
          };
          (zone as unknown as { __deletedTextLines?: string[] }).__deletedTextLines = textLines;
          raiseViewZoneForClicks(domNode);
          const id = accessor.addZone(zone);
          viewZonesRef.current.push({ id, delegate: zone });
        }
      });

      // Keep zone heights in sync while they are alive: onDidLayoutChange
      // covers window resizes / panel resizes; onDidChangeConfiguration
      // covers font-size and word-wrap setting changes.
      layoutDisposables.push(
        ed.onDidLayoutChange(() => relayoutDeletedZones()),
        ed.onDidChangeConfiguration((e) => {
          if (
            e.hasChanged(monaco.editor.EditorOption.fontInfo) ||
            e.hasChanged(monaco.editor.EditorOption.wordWrap)
          ) {
            relayoutDeletedZones();
          }
        }),
      );
      diffLayoutDisposablesRef.current = layoutDisposables;
    };

    // All sources are fetched in parallel: the agent-session change diff, the
    // repo-ness status, and the git working-tree (unstaged) diff for this
    // path. Errors degrade per-source (non-repo dirs fail the git calls,
    // unchanged files 404 the session diff) without failing the others.
    const sessionDiffP: Promise<ChangeDiff | null> =
      api.getChangeDiff(session, path, projectHost, projectRoot).catch(() => null);
    const gitStatusP: Promise<GitStatus | undefined> = projectRoot
      ? api.getGitStatus(projectRoot, projectHost).catch(() => undefined)
      : Promise.resolve(undefined);
    const gitDiffP: Promise<GitDiffFile[]> = projectRoot
      ? api.getGitDiff(path, projectRoot, false, projectHost).catch(() => [])
      : Promise.resolve([]);

    Promise.all([sessionDiffP, gitStatusP, gitDiffP]).then(
      ([sessionDiff, gitStatus, gitFiles]) => {
        if (cancelled) return;
        const { kind, patch } = resolveEditorDiffSource({
          projectRoot,
          gitStatus,
          gitFiles,
          path,
          sessionPatch: sessionDiff?.patch ?? "",
        });
        // "git" with an empty patch is deliberate — a clean repo / a file
        // with no unstaged changes shows no decorations and must NOT fall
        // back to the session diff.
        if (kind === "git" && patch === "") return;
        if (kind !== "none") applyPatch(patch);
      },
    );

    return () => {
      cancelled = true;
    };
  }, [path, session, diffVersion, projectRoot, projectHost, editorMountVersion]);

  // ── Search highlight decorations (content search) ──
  // Single mechanism: pending highlight store keyed by path+projectRoot.
  // FileTree sets pending before opening; FileEditor consumes it after mount/content load.
  // Window event is retained for already-mounted editors (e.g., switching tabs).
  const applyHighlight = (query: string, line?: number) => {
    const ed = editorRef.current;
    if (!ed) return;
    const model = ed.getModel();
    if (!model) return;
    if (searchDecorationIdsRef.current.length > 0) {
      ed.deltaDecorations(searchDecorationIdsRef.current, []);
      searchDecorationIdsRef.current = [];
    }
    const keywords = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (keywords.length === 0) {
      if (line && line > 0) {
        ed.revealLineInCenter(line);
        ed.setPosition({ lineNumber: line, column: 1 });
      }
      setActiveHighlight(null);
      return;
    }
    const decorations: import("monaco-editor").editor.IModelDeltaDecoration[] = [];
    for (const kw of keywords) {
      const matches = model.findMatches(kw, false, false, false, null, false);
      for (const m of matches) {
        decorations.push({
          range: m.range,
          options: {
            inlineClassName: "search-highlight",
            overviewRuler: { color: "#facc15", position: 4 },
            minimap: { color: "#facc15", position: 1 },
          },
        });
      }
    }
    searchDecorationIdsRef.current = ed.deltaDecorations([], decorations);
    setActiveHighlight({ query, path });
    if (line && line > 0) {
      ed.revealLineInCenter(line);
      ed.setPosition({ lineNumber: line, column: 1 });
    } else if (decorations.length > 0) {
      const first = decorations[0].range;
      ed.revealLineInCenter(first.startLineNumber);
    }
  };

  // Consume pending highlight after mount or when content/path changes
  useEffect(() => {
    const pending = consumePendingHighlight(path, projectRoot);
    const init = pending || (initialHighlight && initialHighlight.query ? { query: initialHighlight.query, line: initialHighlight.line, ts: Date.now() } : null);
    if (!init) {
      // Clear stale highlight if path changed
      if (activeHighlight && activeHighlight.path !== path) {
        const ed = editorRef.current;
        if (ed && searchDecorationIdsRef.current.length > 0) {
          ed.deltaDecorations(searchDecorationIdsRef.current, []);
          searchDecorationIdsRef.current = [];
        }
        setActiveHighlight(null);
      }
      return;
    }
    // Defer to allow Monaco model to be ready with new content. A single
    // 50ms timer raced the lazy model load: revealLineInCenter on an empty
    // or short model clamps to line 1 and the click looked broken (chat file
    // links and the UML tab both depend on this). Poll until the model
    // covers the target line, bounded to ~2s.
    const target = init.line && init.line > 0 ? init.line : 1;
    let attempts = 0;
    let cancelled = false;
    let timer: number | undefined;
    const tryApply = () => {
      if (cancelled) return;
      const model = editorRef.current?.getModel();
      attempts += 1;
      if (model && (model.getLineCount() >= target || attempts >= 40 || !init.line)) {
        applyHighlight(init.query, init.line);
        return;
      }
      if (attempts >= 40) {
        // Model never grew; apply anyway so a non-line highlight still lands.
        applyHighlight(init.query, init.line);
        return;
      }
      timer = window.setTimeout(tryApply, 50);
    };
    timer = window.setTimeout(tryApply, 50);
    return () => {
      cancelled = true;
      if (timer) window.clearTimeout(timer);
    };
  }, [path, projectRoot, content, initialHighlight]);

  // Also handle window event for already-mounted editors
  useEffect(() => {
    const handler = (e: Event) => {
      const detail = (e as CustomEvent).detail as { path: string; query: string; line?: number; projectRoot?: string };
      if (!detail || (!detail.query && !detail.line)) return;
      if (detail.path !== path) return;
      // If projectRoot provided, ensure it matches (avoid cross-root collisions)
      if (detail.projectRoot && projectRoot && detail.projectRoot !== projectRoot) return;
      const ed = editorRef.current;
      if (!ed || !ed.getModel()) {
        // Editor not yet mounted — stash as pending so mount effect will pick it up
        setPendingHighlight(detail.path, detail.query, detail.line, detail.projectRoot ?? projectRoot);
        return;
      }
      applyHighlight(detail.query || "", detail.line);
    };
    window.addEventListener("ocode:highlight" as any, handler);
    return () => window.removeEventListener("ocode:highlight" as any, handler);
  }, [path, projectRoot]);

  // Re-apply highlights when content reloads for the same highlighted file
  useEffect(() => {
    if (!activeHighlight || activeHighlight.path !== path) return;
    const ed = editorRef.current;
    if (!ed) return;
    const model = ed.getModel();
    if (!model) return;
    const timer = setTimeout(() => {
      const keywords = activeHighlight.query.trim().toLowerCase().split(/\s+/).filter(Boolean);
      if (keywords.length === 0) return;
      if (searchDecorationIdsRef.current.length > 0) {
        ed.deltaDecorations(searchDecorationIdsRef.current, []);
        searchDecorationIdsRef.current = [];
      }
      const decorations: import("monaco-editor").editor.IModelDeltaDecoration[] = [];
      for (const kw of keywords) {
        const matches = model.findMatches(kw, false, false, false, null, false);
        for (const m of matches) {
          decorations.push({
            range: m.range,
            options: {
              inlineClassName: "search-highlight",
              overviewRuler: { color: "#facc15", position: 4 },
              minimap: { color: "#facc15", position: 1 },
            },
          });
        }
      }
      searchDecorationIdsRef.current = ed.deltaDecorations([], decorations);
    }, 100);
    return () => clearTimeout(timer);
  }, [content, path, activeHighlight]);

  // Keep modelInfo in sync when path/projectRoot changes and clear on unmount
  useEffect(() => {
    const model = editorRef.current?.getModel();
    if (model) setEditorModelInfo(model.uri.toString(), { path, projectRoot });
  }, [path, projectRoot]);

  // Reset editor ref and modelInfo when path changes
  useEffect(() => {
    return () => {
      const uri = editorRef.current?.getModel()?.uri.toString();
      if (uri) clearEditorModelInfo(uri);
      editorRef.current = null;
      monacoRef.current = null;
    };
  }, [path, projectRoot]);

  return (
    <div className="h-full flex flex-col overflow-hidden" data-url-project-path={projectRoot} data-url-project-host={projectHost}>
      {/* Editor header */}
      <div className="flex items-center justify-between gap-2 px-4 py-1.5 border-b border-border bg-muted/30 text-xs text-muted-foreground">
        <span className="font-mono truncate min-w-0">{path}</span>
        <div className="flex shrink-0 items-center gap-2">
          {readOnly && (
            <span className="hidden text-muted-foreground/60 italic sm:inline">read-only</span>
          )}
          {onSave && (
            <Button
              variant="ghost"
              size="sm"
              className={cn(
                "h-6 px-1.5 gap-1",
                dirty ? "text-foreground hover:bg-muted" : "text-muted-foreground",
              )}
              disabled={!dirty}
              onClick={() => onSaveRef.current?.()}
              title={dirty ? "Save file (Cmd/Ctrl+S)" : "No unsaved changes"}
              aria-label="Save file"
            >
              <Save className="w-3.5 h-3.5" />
              <span className="text-xs">Save</span>
            </Button>
          )}
          {!hideAppearanceToggle && (
            <Button
              variant="ghost"
              size="icon"
              className="h-6 w-6 text-muted-foreground hover:text-foreground"
              onClick={() => toggleEditorAppearance(effectiveAppearance)}
              aria-pressed={effectiveAppearance === "light"}
              aria-label="Toggle light or dark theme"
              title={effectiveAppearance === "light" ? "Switch to dark theme" : "Switch to light theme"}
            >
              {effectiveAppearance === "light" ? <Moon className="w-3.5 h-3.5" /> : <Sun className="w-3.5 h-3.5" />}
            </Button>
          )}
          <Button
            variant="ghost"
            size="icon"
            className="h-6 w-6 text-muted-foreground hover:text-foreground"
            onClick={() => setHelpOpen(true)}
            title="Editor help & shortcuts"
            aria-label="Editor help & shortcuts"
          >
            <HelpCircle className="w-3.5 h-3.5" />
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className="h-6 px-1.5 gap-1 text-muted-foreground hover:text-foreground"
            onClick={() => (onOpenSettings ? onOpenSettings() : setSettingsOpen(true))}
            title="Editor settings & extensions"
          >
            <Settings2 className="w-3.5 h-3.5" />
            <span className="hidden text-xs sm:inline">Settings</span>
          </Button>
        </div>
      </div>

      {/* External-change conflict banner */}
      {externalChange && (
        <div className="flex items-center justify-between gap-2 border-b border-amber-500/30 bg-amber-500/10 px-4 py-1.5 text-xs text-amber-500">
          <span>This file was modified or deleted outside ocode. Your unsaved edits are kept; saving will overwrite the on-disk version (conflict-checked on save).</span>
          <div className="flex shrink-0 items-center gap-1">
            {onReloadFromDisk && (
              <Button
                variant="ghost"
                size="sm"
                className="h-6 px-2 text-xs text-amber-500 hover:text-amber-400"
                onClick={onReloadFromDisk}
                title="Discard your edits and load the on-disk content"
              >
                Reload from disk
              </Button>
            )}
            {onForceSave && (
              <Button
                variant="ghost"
                size="sm"
                className="h-6 px-2 text-xs text-amber-500 hover:text-amber-400"
                onClick={onForceSave}
                title="Overwrite the on-disk file with your editor content, even though it changed"
              >
                Overwrite
              </Button>
            )}
            {onDismissExternalChange && (
              <Button
                variant="ghost"
                size="sm"
                className="h-6 px-2 text-xs text-muted-foreground hover:text-foreground"
                onClick={onDismissExternalChange}
                title="Keep editing your version"
              >
                Dismiss
              </Button>
            )}
          </div>
        </div>
      )}

      {/* Editor settings & extensions panel */}
      <Dialog open={settingsOpen} onOpenChange={setSettingsOpen}>
        <DialogContent className="max-w-md h-[70vh] p-0 overflow-hidden gap-0 !flex flex-col">
          <DialogHeader className="px-4 py-2 border-b border-border">
            <DialogTitle className="text-sm">Editor Settings</DialogTitle>
          </DialogHeader>
          <div className="flex-1 min-h-0 overflow-hidden">
            <MonacoSettingsPanel />
          </div>
        </DialogContent>
      </Dialog>

      {/* Editor help & shortcuts */}
      <EditorHelpDialog open={helpOpen} onOpenChange={setHelpOpen} />

      {/* Binary / unsupported detection */}
      {isBinary && !forceEdit && (
        <div className="flex h-full flex-col items-center justify-center gap-4 p-8 text-center">
          <div className="text-2xl font-bold text-amber-500">Binary File</div>
          <p className="text-sm text-muted-foreground">This file contains binary data and cannot be edited as text.</p>
          <Button onClick={() => setForceEdit(true)} variant="outline">Edit anyway</Button>
          <p className="text-xs text-muted-foreground">Note: editing binary content as text cannot preserve original bytes when saved.</p>
        </div>
      )}
      {(forceEdit || !isBinary) && (
        <div className="flex-1 overflow-hidden" style={{ backgroundColor: isLightSurface ? LIGHT_EDITOR_BG : undefined }}>
          <Editor
            key={projectRoot ? `${projectRoot}::${path}` : path}
            path={projectRoot ? `${projectRoot}::${path}` : path}
            language={lang}
            defaultValue={content}
            onChange={stableOnChange}
            onMount={handleEditorMount}
            loading={
              <div className="flex items-center justify-center h-full">
                <Loader2 className="w-5 h-5 text-muted-foreground animate-spin" />
              </div>
            }
            options={editorOptions}
            theme={monacoTheme.id}
          />
        </div>
      )}
    </div>
  );
}

// Memoized outer wrapper — inactive tabs skip re-render when another tab's
// content changes. Without this every keystroke re-renders *every* FileEditor
// (App maps over editorTabs) and each runs `editor.getValue()` in the
// Monaco wrapper, multiplying work by tab count. The lag is most visible
// when replacing a selection because that fires both a content and a
// selection event back-to-back.
function arePropsEqual(prev: FileEditorProps, next: FileEditorProps): boolean {
  return (
    prev.path === next.path &&
    prev.projectRoot === next.projectRoot &&
    prev.content === next.content &&
    prev.language === next.language &&
    prev.readOnly === next.readOnly &&
    prev.session === next.session &&
    prev.diffVersion === next.diffVersion &&
    prev.persistKey === next.persistKey &&
    prev.externalChange === next.externalChange &&
    // Static per host, but compare it so a host that flips it re-renders the
    // header toggle visibility without a remount.
    prev.hideAppearanceToggle === next.hideAppearanceToggle &&
    // `dirty` drives the header Save button's enabled state; `onSave` identity
    // is deliberately ignored (forwarded through onSaveRef, like onChange).
    prev.dirty === next.dirty &&
    // Callbacks are forwarded through refs inside the component (stable
    // `stableOnChange` / selection ref), so their identity is intentionally
    // ignored here — the parent inlines `(v) => handleEditorChange(id, v)`
    // on every render and that would otherwise defeat memoization.
    prev.onOpenSettings === next.onOpenSettings
  );
}

export default memo(FileEditorImpl, arePropsEqual);
