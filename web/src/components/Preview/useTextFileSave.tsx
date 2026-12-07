import { useCallback, useEffect, useRef, useState } from "react";
import type { editor } from "monaco-editor";
import { hashContent } from "../Files/editorTabsPersistence";
import { api } from "../../api/client";

/**
 * Save state for a text file edited in a preview's Monaco editor: the dirty
 * baseline, the 409 conflict flow and the Cmd/Ctrl+S shortcut. Mount it only in
 * the component that owns the editor, because the Cmd/Ctrl+S listener lives as
 * long as the hook does.
 *
 * The caller owns the loaded text (its FileEditor `content`) and reports each
 * external load through `setBaseline`, so a save never writes back through the
 * editor's external-content channel.
 */
export function useTextFileSave({
  path,
  projectRoot,
  projectHost,
}: {
  path: string;
  projectRoot?: string;
  projectHost?: string;
}) {
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The last save was refused with 409: the file changed on disk. Drives the
  // Reload from disk action; the buffer stays dirty so the draft is kept.
  const [conflict, setConflict] = useState(false);
  const [savedTick, setSavedTick] = useState(false);
  // The mounted Monaco instance, so the Cmd/Ctrl+S listener below can tell
  // whether THIS preview (not the Files editor or the sidebar) has focus.
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null);
  // The mount callback runs once, so the save listener reads the latest
  // draft/save through a ref instead of closing over a stale render.
  const saveRef = useRef<() => void>(() => {});
  // Latest keystrokes. save() reads it when the PUT starts and again when it
  // completes, so a keystroke typed mid-save is never the captured copy.
  const draftRef = useRef("");
  // Text last loaded from or successfully saved to disk: the dirty baseline.
  // Kept apart from the caller's `content`, the external-load channel FileEditor
  // pushes into Monaco, so a save never writes back through it.
  const savedRef = useRef("");
  // In-flight gate: a second Cmd+S or Save click must not start a parallel PUT.
  const savingRef = useRef(false);

  const save = async () => {
    if (!dirty || savingRef.current) return;
    savingRef.current = true;
    const text = draftRef.current;
    // Base hash of the disk text this draft was loaded or last saved against.
    // The server compares it with the file on disk and answers 409 on a
    // mismatch; an empty expected_hash skips that check entirely.
    const baseHash = hashContent(savedRef.current);
    setSaving(true);
    setError(null);
    setConflict(false);
    try {
      await api.saveFileContent(path, text, projectRoot, baseHash, undefined, projectHost);
      // Do not feed `text` back through `content`: FileEditor would push the
      // stale snapshot over keystrokes typed during the PUT. Only the baseline
      // moves; dirty is judged against the newest draft.
      savedRef.current = text;
      setDirty(draftRef.current !== text);
      setSavedTick(true);
      setTimeout(() => setSavedTick(false), 1500);
    } catch (e) {
      // 409 = the file changed on disk since it was loaded. The save was refused,
      // so the draft stays dirty and the user chooses between reloading and
      // (later) overwriting. Same status check as useEditorTabs.
      const isConflict = e instanceof Error && (e as Error & { status?: number }).status === 409;
      setConflict(isConflict);
      if (isConflict) {
        setError("File changed on disk. Save refused; your edits are kept.");
      } else {
        setError(e instanceof Error ? e.message : String(e));
      }
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };
  saveRef.current = () => {
    void save();
  };

  // Discard the draft and show the disk text. `apply` puts the fetched text into
  // the editor; the caller remounts FileEditor there, since its Monaco value is
  // set only at mount.
  const reload = async (apply: (c: { content: string; is_binary: boolean }) => void) => {
    try {
      const c = await api.getFileContent(path, projectRoot, projectHost);
      apply(c);
      draftRef.current = c.content;
      savedRef.current = c.content;
      setDirty(false);
      setConflict(false);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  // Cmd/Ctrl+S saves the file the user is editing in THIS preview. Monaco's
  // own key handling does not bind Save, and the app-level handler only saves
  // Files editor tabs — so without this the preview's Monaco ignores the
  // shortcut. Capture phase + stopImmediatePropagation keeps the app handler
  // from also saving a (hidden) Files tab; the focus gate keeps a background
  // or sidebar preview from stealing the keystroke from the Files editor.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s" && (editorRef.current?.hasTextFocus() || editorRef.current?.hasWidgetFocus())) {
        e.preventDefault();
        e.stopImmediatePropagation();
        saveRef.current();
      }
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, []);

  const setBaseline = useCallback((text: string) => {
    draftRef.current = text;
    savedRef.current = text;
  }, []);

  const onChange = useCallback((v: string) => {
    draftRef.current = v;
    setDirty(v !== savedRef.current);
  }, []);

  const recordEditorMount = useCallback((ed: editor.IStandaloneCodeEditor) => {
    editorRef.current = ed;
  }, []);

  return {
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
  };
}

/** Status row and Save / Reload controls. Renders nothing until there is something to show. */
export function TextSaveBar({
  dirty,
  saving,
  error,
  conflict,
  savedTick,
  onSave,
  onReloadFromDisk,
}: {
  dirty: boolean;
  saving: boolean;
  error: string | null;
  conflict: boolean;
  savedTick: boolean;
  onSave: () => void;
  onReloadFromDisk: () => void;
}) {
  if (!(dirty || error || savedTick)) return null;
  return (
    <div className="flex shrink-0 items-center gap-2 border-b border-border px-2 py-1 text-xs">
      {dirty && <span className="text-amber-400">Unsaved changes</span>}
      {error && <span className="truncate text-red-400">{error}</span>}
      {savedTick && <span className="text-green-400">Saved</span>}
      {conflict && (
        <button
          type="button"
          onClick={onReloadFromDisk}
          className="rounded border border-border px-2 py-0.5 hover:bg-muted"
        >
          Reload from disk
        </button>
      )}
      <button
        type="button"
        onClick={onSave}
        disabled={saving || !dirty}
        className="ml-auto rounded bg-primary px-2 py-0.5 text-primary-foreground hover:opacity-90 disabled:opacity-40"
      >
        {saving ? "Saving…" : "Save"}
      </button>
    </div>
  );
}
