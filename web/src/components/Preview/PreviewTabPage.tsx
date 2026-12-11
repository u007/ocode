import { memo, useEffect, useRef, useState } from "react";
import { FileCode, RefreshCw } from "lucide-react";
import FilePicker from "../Files/FilePicker";
import PreviewSurface from "./PreviewSurface";
import { PreviewWidthMenu } from "./PreviewWidthMenu";
import { previewKindForPath, type PreviewKind, type PreviewOpenRequest } from "../../lib/previewKind";
import { resolveAgainstRoot } from "../../lib/outOfProjectFiles";
import { PrintPreviewButton } from "./PrintPreviewButton";
import { OutsideRootGrantPrompt, type GrantAnchor } from "./OutsideRootGrantPrompt";
import { isOutsideProjectRoot } from "./outsideRootAccess";

interface SelectedFile {
  path: string;
  kind: PreviewKind;
  projectRoot?: string;
  projectHost?: string;
  page?: number;
  line?: number;
}

// Every PreviewKind, typed so adding a kind to the union fails to compile until
// it is listed here.
const PREVIEW_KINDS: Record<PreviewKind, true> = {
  pdf: true,
  docx: true,
  pptx: true,
  excel: true,
  image: true,
  audio: true,
  video: true,
  mermaid: true,
  markdown: true,
  html: true,
  json: true,
  sqlite: true,
  model3d: true,
  text: true,
};

/** Narrows an untyped kind string (e.g. parsed from a `preview_open` directive). */
function isPreviewKind(value: string): value is PreviewKind {
  return Object.prototype.hasOwnProperty.call(PREVIEW_KINDS, value);
}

function PreviewTabPage({
  projectRoot,
  projectHost,
  request,
  nonce,
  onConsumeActivation,
  onOpenInEditor,
}: {
  projectRoot?: string;
  projectHost?: string;
  /** One-shot preview activation, supplied by App on MOBILE only: the side
   *  pane that normally owns it is not rendered at that breakpoint, so this
   *  full-width sub-tab consumes it instead (AI `preview_open` tool /
   *  "Preview in sidebar"). Undefined on desktop. */
  request?: PreviewOpenRequest | null;
  /** Monotonic activation nonce; a fresh value re-applies `request` even when
   *  the path is unchanged. */
  nonce?: number;
  /** Acknowledge the activation so a remount does not replay it. */
  onConsumeActivation?: () => void;
  /** Open the selected file in the project editor (Files tab). Supplied by
   *  App for the "Open in editor" button. */
  onOpenInEditor?: (path: string, projectRoot?: string, line?: number) => void;
}) {
  const [filePickerOpen, setFilePickerOpen] = useState(false);
  const [selected, setSelected] = useState<SelectedFile | null>(null);
  // A file the server refused as outside the project, waiting for the user to
  // grant its folder. Shown in place of the viewer until granted or superseded.
  const [pendingGrant, setPendingGrant] = useState<SelectedFile | null>(null);
  // Each selection takes a new token; an access check resolving under an older
  // token is stale and dropped.
  const selectTokenRef = useRef(0);
  // Bumped by the refresh button. Keying the surface on it remounts the viewer,
  // which refetches the file from disk (viewers have no other reload path here:
  // this host passes no live-refresh revision).
  const [refreshNonce, setRefreshNonce] = useState(0);

  // Select a file, asking the server first. An outside-root path waits on the
  // grant prompt instead of a viewer that would fail with the refusal. A relative
  // path is granted by its ABSOLUTE form, resolved against the file's root.
  const select = (next: SelectedFile) => {
    const token = ++selectTokenRef.current;
    void isOutsideProjectRoot(next.path, next.projectRoot, next.projectHost).then((outside) => {
      if (token !== selectTokenRef.current) return;
      const grantPath = outside ? resolveAgainstRoot(next.projectRoot ?? "", next.path) : null;
      if (grantPath !== null) {
        setPendingGrant({ ...next, path: grantPath });
        return;
      }
      setPendingGrant(null);
      setSelected(next);
    });
  };

  // The user confirmed the grant: show the file under the granted root. The
  // token bump keeps an in-flight selection from overriding the grant.
  const grantPending = (anchor: GrantAnchor) => {
    if (!pendingGrant) return;
    selectTokenRef.current += 1;
    setSelected({ ...pendingGrant, path: anchor.path, projectRoot: anchor.projectRoot });
    setPendingGrant(null);
  };

  // Apply a mobile preview activation. Keyed on the monotonic nonce (not the
  // request identity) so re-requesting the same file still re-selects it; the
  // request itself is read at apply time.
  useEffect(() => {
    if (!nonce || !request) return;
    select({
      path: request.path,
      kind: isPreviewKind(request.kind) ? request.kind : previewKindForPath(request.path) ?? "text",
      projectRoot: request.projectRoot ?? projectRoot,
      projectHost: request.projectHost ?? projectHost,
      page: request.page,
      line: request.line,
    });
    onConsumeActivation?.();
    // Only the nonce is a trigger; request/projectRoot/host are read when it fires.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [nonce]);

  return (
    <div className="flex h-full w-full min-h-0">
      <aside className="w-72 shrink-0 border-r border-border overflow-y-auto p-3 bg-muted/20">
        <div className="text-xs font-semibold text-muted-foreground mb-2">Files</div>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => setFilePickerOpen(true)}
            className="min-w-0 flex-1 truncate rounded border border-border bg-background px-2 py-1.5 text-xs hover:bg-muted transition-colors text-left"
          >
            {selected ? selected.path.split("/").pop() || selected.path : "Select file…"}
          </button>
          {selected && (
            <button
              type="button"
              onClick={() => setRefreshNonce((n) => n + 1)}
              title="Refresh preview"
              aria-label="Refresh preview"
              className="shrink-0 rounded border border-border bg-background p-1.5 hover:bg-muted transition-colors"
            >
              <RefreshCw className="h-3.5 w-3.5" />
            </button>
          )}
          {selected && (
            <PrintPreviewButton
              iconOnly
              kind={selected.kind}
              title={selected.path.split("/").pop() || selected.path}
              source={{ origin: "disk", path: selected.path, projectRoot: selected.projectRoot, projectHost: selected.projectHost }}
              className="shrink-0 rounded border border-border bg-background p-1.5 hover:bg-muted transition-colors"
            />
          )}
          {/* Reading-column control. Markdown only: every other kind either
              ignores it (PDF/deck/image) or is code, which stays full width.
              No extra wrapper: the control owns its own chrome, so it looks the
              same here as in the sidebar preview header. */}
          {selected?.kind === "markdown" && <PreviewWidthMenu />}
          {selected && onOpenInEditor && (
            <button
              type="button"
              onClick={() =>
                onOpenInEditor(selected.path, selected.projectRoot ?? projectRoot, selected.line)
              }
              title="Open in editor"
              aria-label="Open in editor"
              className="shrink-0 rounded border border-border bg-background p-1.5 hover:bg-muted transition-colors flex items-center justify-center"
            >
              <FileCode className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
        <FilePicker
          open={filePickerOpen}
          onClose={() => setFilePickerOpen(false)}
          onOpenFile={(path, root) => {
            select({ path, kind: previewKindForPath(path) || "text", projectRoot: root ?? projectRoot, projectHost });
            setFilePickerOpen(false);
          }}
          projectPath={projectRoot}
          projectHost={projectHost}
        />
      </aside>
      <main className="flex min-h-0 flex-1 flex-col overflow-hidden bg-background">
        {pendingGrant ? (
          <OutsideRootGrantPrompt path={pendingGrant.path} host={pendingGrant.projectHost} onGrant={grantPending} />
        ) : !selected ? (
          <div className="flex items-center justify-center h-full text-muted-foreground text-sm">
            Select a file to preview or edit.
          </div>
        ) : (
          <PreviewSurface
            key={refreshNonce}
            path={selected.path}
            kind={selected.kind}
            projectRoot={selected.projectRoot}
            projectHost={selected.projectHost}
            page={selected.page}
          />
        )}
      </main>
    </div>
  );
}

/** Props are primitives (`projectRoot`, `projectHost`) plus a one-shot
 *  activation (`request`/`nonce`/`onConsumeActivation` — the request identity
 *  is stable while pending and the callback is memoised), so a parent
 *  re-render — e.g. another tab or project becoming active — is a no-op here. */
export default memo(PreviewTabPage);
