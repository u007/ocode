import { useCallback, useEffect, useMemo, useState } from "react";
import { api } from "../../api/client";
import type { VaultItemMeta } from "../../api/types";
import { Button } from "../ui/button";
import { ScopedDialogHeader, ScopedDialogTitle, ScopedDialogDescription } from "../ui/scoped-dialog";
import { VaultUnlockInline } from "./VaultUnlockInline";
import { vaultPageOf } from "./vaultPage";

export interface PickedCredential {
  username: string;
  password: string;
}

type Phase = "checking" | "no-vault" | "locked" | "ready";

/**
 * Chooses a saved login for the page the browser panel is showing. The surface
 * is the browser tab's stateKey, so the vault unlock is per tab. The password is
 * revealed only after the user clicks an entry, and goes straight to `onPick`.
 */
export function CredentialPicker({
  stateKey,
  pageUrl,
  onPick,
  onClose,
}: {
  stateKey: string;
  pageUrl: string;
  onPick: (cred: PickedCredential) => void;
  onClose: () => void;
}) {
  const page = useMemo(() => vaultPageOf(pageUrl), [pageUrl]);
  const [phase, setPhase] = useState<Phase>("checking");
  const [items, setItems] = useState<VaultItemMeta[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [picking, setPicking] = useState(false);

  const load = useCallback(async () => {
    if (!page) return;
    try {
      const status = await api.vaultStatus(stateKey);
      if (!status.exists) {
        setPhase("no-vault");
        return;
      }
      if (!status.unlocked) {
        setPhase("locked");
        return;
      }
      const res = await api.vaultMatch(pageUrl, stateKey);
      setItems(res.items);
      setPhase("ready");
    } catch (err) {
      console.error("vault: picker load", err);
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [page, pageUrl, stateKey]);

  useEffect(() => {
    void load();
  }, [load]);

  async function pick(id: string) {
    setPicking(true);
    setError(null);
    try {
      const item = await api.vaultReveal(id, stateKey);
      onPick({ username: item.username, password: item.password });
    } catch (err) {
      console.error("vault: reveal for fill", err);
      setError(err instanceof Error ? err.message : String(err));
      setPicking(false);
    }
  }

  const host = page?.host ?? "this page";

  return (
    <div className="space-y-3">
      <ScopedDialogHeader>
        <ScopedDialogTitle>Fill saved login</ScopedDialogTitle>
        <ScopedDialogDescription>{host}</ScopedDialogDescription>
      </ScopedDialogHeader>
      {error && (
        <p role="alert" className="text-xs text-red-500">
          {error}
        </p>
      )}
      {!page && <p className="text-sm">This page has no host to match saved logins against.</p>}
      {page && phase === "checking" && <p className="text-sm text-muted-foreground">Checking vault…</p>}
      {phase === "no-vault" && (
        <p className="text-sm">No password vault yet — create one in Settings → Passwords.</p>
      )}
      {phase === "locked" && <VaultUnlockInline surface={stateKey} onUnlocked={() => void load()} />}
      {phase === "ready" && items.length === 0 && (
        <p className="text-sm text-muted-foreground">No saved logins for {host}.</p>
      )}
      {phase === "ready" && items.length > 0 && (
        <ul className="max-h-64 overflow-y-auto space-y-1">
          {items.map((it) => (
            <li key={it.id}>
              <Button
                variant="ghost"
                className="w-full justify-start h-auto py-2 text-left hover:bg-accent hover:text-accent-foreground focus:bg-accent focus:text-accent-foreground"
                disabled={picking}
                onClick={() => void pick(it.id)}
              >
                <span className="flex flex-col min-w-0">
                  <span className="truncate font-medium">{it.site || it.url}</span>
                  {/* Inherits the row's foreground (accent-foreground when highlighted) rather than muted grey. */}
                  <span className="truncate text-xs opacity-70">{it.username || "(no username)"}</span>
                </span>
              </Button>
            </li>
          ))}
        </ul>
      )}
      <div className="flex justify-end">
        <Button variant="outline" size="sm" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
