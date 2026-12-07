import { useId, useState, type FormEvent } from "react";
import { api, ApiError } from "../../api/client";
import { Button } from "../ui/button";
import { Input } from "../ui/input";

/**
 * Inline master-password unlock for a browser surface. The save banner and the
 * credential picker both show it when the vault is locked for that surface.
 * The master is held only in this input and cleared after every attempt.
 */
export function VaultUnlockInline({ surface, onUnlocked }: { surface: string; onUnlocked: () => void }) {
  const inputId = useId();
  const [master, setMaster] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function unlock(e: FormEvent) {
    e.preventDefault();
    if (!master || busy) return;
    const attempt = master;
    setMaster("");
    setBusy(true);
    setError(null);
    let unlocked = false;
    try {
      await api.vaultUnlock(attempt, surface);
      unlocked = true;
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setError("Wrong master password");
      } else {
        console.error("vault: unlock", err);
        setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setBusy(false);
    }
    if (unlocked) onUnlocked();
  }

  return (
    <form onSubmit={(e) => void unlock(e)} className="space-y-2">
      <label className="text-xs font-medium" htmlFor={inputId}>
        Vault master password
      </label>
      <div className="flex gap-2">
        <Input
          id={inputId}
          type="password"
          autoComplete="current-password"
          value={master}
          onChange={(e) => setMaster(e.target.value)}
        />
        <Button type="submit" size="sm" disabled={busy || !master}>
          Unlock
        </Button>
      </div>
      {error && (
        <p role="alert" className="text-xs text-red-500">
          {error}
        </p>
      )}
    </form>
  );
}
