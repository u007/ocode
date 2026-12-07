import { useCallback, useEffect, useState } from "react";
import type { editor } from "monaco-editor";
import FileEditor from "../Files/FileEditor";
import { api } from "../../api/client";
import { previewKindForPath } from "../../lib/previewKind";
import { languageForFile } from "../../lib/editorLanguage";
import { useMonacoViewerReport } from "./useMonacoViewerReport";
import { TextSaveBar, useTextFileSave } from "./useTextFileSave";
import { Button } from "../ui/button";

export default function TextViewer({
  path,
  projectRoot,
  projectHost,
  revision,
}: {
  path: string;
  projectRoot?: string;
  projectHost?: string;
  /** Live-refresh revision from the sidebar PreviewHost. Refetched SILENTLY
   *  (no loading flash) when it changes — but never while the reader has
   *  unsaved edits, which would clobber their draft. */
  revision?: number;
}) {
  const [content, setContent] = useState<string | null>(null);
  // Bumped on reload so FileEditor remounts with the disk text (see reloadFromDisk).
  const [reloadCount, setReloadCount] = useState(0);
  const [isBinary, setIsBinary] = useState(false);
  const [forceEdit, setForceEdit] = useState(false);
  const monaco = useMonacoViewerReport(path);
  const {
    dirty,
    setDirty,
    saving,
    error,
    setError,
    conflict,
    setConflict,
    savedTick,
    setBaseline,
    onChange,
    recordEditorMount,
    save,
    reload,
  } = useTextFileSave({ path, projectRoot, projectHost });
  const { onEditorMount: reportEditorMount } = monaco;
  const handleEditorMount = useCallback(
    (ed: editor.IStandaloneCodeEditor) => {
      recordEditorMount(ed);
      reportEditorMount(ed);
    },
    [recordEditorMount, reportEditorMount],
  );

  useEffect(() => {
    let cancelled = false;
    setContent(null);
    setDirty(false);
    setError(null);
    setConflict(false);
    setIsBinary(false);
    setForceEdit(false);
    api
      .getFileContent(path, projectRoot, projectHost)
      .then((c) => {
        if (cancelled) return;
        setContent(c.content);
        setBaseline(c.content);
        setIsBinary(c.is_binary);
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      cancelled = true;
    };
  }, [path, projectRoot, projectHost]);

  // Live refresh on revision bumps (AI edited the file mid-turn). Skipped
  // while `dirty`: overwriting the draft would destroy the reader's unsaved
  // edits. The next revision after they save/reload picks the new disk state.
  useEffect(() => {
    if (revision === undefined || revision === 0 || dirty) return;
    let cancelled = false;
    api
      .getFileContent(path, projectRoot, projectHost)
      .then((c) => {
        if (cancelled || dirty) return;
        setContent(c.content);
        setBaseline(c.content);
        setIsBinary(c.is_binary);
        setError(null);
        setConflict(false);
      })
      .catch(() => {
        // Keep the last good content on a transient refresh failure.
      });
    return () => {
      cancelled = true;
    };
  }, [revision, dirty, path, projectRoot, projectHost]);

  // Discard the draft and show the disk text. Bumping reloadCount remounts
  // FileEditor: its Monaco value is set only at mount, and a content prop equal
  // to the previous one would not push the reloaded text into the editor.
  const reloadFromDisk = () =>
    reload((c) => {
      setContent(c.content);
      setIsBinary(c.is_binary);
      setReloadCount((n) => n + 1);
    });

  const previewSupported = previewKindForPath(path) !== null;
  const unsupported = !isBinary && !previewSupported && !forceEdit;

  if (error && content === null) return <div className="p-4 text-xs text-red-400">Load failed: {error}</div>;
  if (content === null) return <div className="p-4 text-xs text-muted-foreground">Loading file…</div>;

  // Binary file detected: show binary indicator + edit button
  if (isBinary && !forceEdit) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-4 p-8 text-center">
        <div className="text-2xl font-bold text-amber-500">Binary File</div>
        <p className="text-sm text-muted-foreground">This file contains binary data and cannot be previewed as text.</p>
        <Button onClick={() => setForceEdit(true)} variant="outline">Edit as text</Button>
      </div>
    );
  }

  // Unsupported format: show unsupported message + edit button
  if (unsupported && !forceEdit) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-4 p-8 text-center">
        <div className="text-2xl font-bold text-muted-foreground">Format Not Supported</div>
        <p className="text-sm text-muted-foreground">This file format is not supported for preview.</p>
        <Button onClick={() => setForceEdit(true)} variant="outline">Edit via file editor</Button>
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <TextSaveBar
        dirty={dirty}
        saving={saving}
        error={error}
        conflict={conflict}
        savedTick={savedTick}
        onSave={save}
        onReloadFromDisk={reloadFromDisk}
      />
      <div className="min-h-0 flex-1">
        <FileEditor
          key={reloadCount}
          path={path}
          projectRoot={projectRoot}
          projectHost={projectHost}
          content={content}
          language={languageForFile(path)}
          onChange={onChange}
          onEditorMount={handleEditorMount}
          onSelectionChange={monaco.onSelectionChange}
          onViewportChange={monaco.onViewportChange}
        />
      </div>
    </div>
  );
}
