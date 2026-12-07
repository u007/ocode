import { useEffect, useState } from "react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { FolderOpen, Loader2 } from "lucide-react";
import { looksLikeAbsolutePath, normalizeUserPath } from "@/lib/outOfProjectFiles";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /**
   * Called with the trimmed absolute path the user typed. Rejecting surfaces
   * the error message in the dialog and keeps it open.
   */
  onSubmit: (path: string) => Promise<void>;
  /** Registered remote target (SSH/WSL). The folder is resolved on that host. */
  projectHost?: string;
}

/**
 * OpenFolderDialog asks for an absolute folder path so the Files tree can
 * browse a folder OUTSIDE the project roots. It mirrors OpenPathDialog's
 * structure and validation, but the copy describes a folder, not a file.
 */
export default function OpenFolderDialog({ open, onOpenChange, onSubmit, projectHost }: Props) {
  const [value, setValue] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (open) {
      setValue("");
      setError("");
      setBusy(false);
    }
  }, [open]);

  const submit = async () => {
    const path = normalizeUserPath(value);
    if (!path) {
      setError("Enter a folder path");
      return;
    }
    if (!looksLikeAbsolutePath(path)) {
      setError("Enter an absolute path (starting with / or ~)");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await onSubmit(path);
      onOpenChange(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Open folder</DialogTitle>
          <DialogDescription>
            {projectHost ? (
              <>
                The folder is resolved on the remote host{" "}
                <span className="font-mono">{projectHost}</span>.
              </>
            ) : (
              <>The folder is resolved on the machine running this server.</>
            )}{" "}
            It is granted to the <strong>file editor only</strong> — the agent is not given
            access to it, and the grant lasts only as long as this server runs.
          </DialogDescription>
        </DialogHeader>

        <div className="flex items-center gap-2">
          <FolderOpen className="h-4 w-4 shrink-0 text-muted-foreground" />
          <Input
            value={value}
            onChange={(e) => {
              setValue(e.target.value);
              if (error) setError("");
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !busy) {
                e.preventDefault();
                void submit();
              }
            }}
            placeholder="/Users/you/Downloads"
            aria-label="Folder path"
            disabled={busy}
            autoFocus
          />
        </div>

        {error && (
          <p role="alert" className="text-xs text-destructive">
            {error}
          </p>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={() => void submit()} disabled={busy}>
            {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : null}
            Open
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
