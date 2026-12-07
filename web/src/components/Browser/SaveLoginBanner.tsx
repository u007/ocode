import { useCallback, useEffect, useMemo, useState } from "react";
import { api } from "../../api/client";
import type { VaultItemMeta } from "../../api/types";
import { Button } from "../ui/button";
import { VaultUnlockInline } from "./VaultUnlockInline";
import { vaultPageOf } from "./vaultPage";

/**
 * A login the page submitted, held in the panel's React state only. `pageUrl`
 * is the URL the panel had loaded when the capture arrived, snapshotted then:
 * a login submit can navigate the page away, and the save must still match the
 * host the login was for.
 */
export interface PendingLogin {
  username: string;
  password: string;
  pageUrl: string;
}

type Phase = "checking" | "no-vault" | "locked" | "ready";

/**
 * "Save login?" strip shown above a local-mode page after a login submit. It
 * creates a new saved login, or updates the existing one for the same host and
 * username. The password is shown masked and is never rendered.
 */
export function SaveLoginBanner({
  stateKey,
  login,
  onDone,
}: {
  stateKey: string;
  login: PendingLogin;
  onDone: () => void;
}) {
  const page = useMemo(() => vaultPageOf(login.pageUrl), [login.pageUrl]);
  const [phase, setPhase] = useState<Phase>("checking");
  const [existing, setExisting] = useState<VaultItemMeta | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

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
      const res = await api.vaultMatch(login.pageUrl, stateKey);
      setExisting(res.items.find((it) => it.username === login.username) ?? null);
      setPhase("ready");
    } catch (err) {
      console.error("vault: save-login status", err);
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [login.pageUrl, login.username, page, stateKey]);

  useEffect(() => {
    void load();
  }, [load]);

  async function save() {
    if (!page || busy) return;
    // The match is for the login this banner was shown for. Anything else is stale
    // state, and writing it would put this login's password into another item.
    if (existing && existing.username !== login.username) {
      console.error("vault: save login refused, matched item is for another username");
      setError("The saved login does not match this login; nothing was saved.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      if (existing) {
        // The server's update replaces the whole item, so send the stored
        // fields back unchanged with only the password replaced.
        const cur = await api.vaultReveal(existing.id, stateKey);
        await api.vaultUpdate(
          existing.id,
          { site: cur.site, url: cur.url, title: cur.title, username: cur.username, notes: cur.notes, password: login.password },
          stateKey,
        );
      } else {
        await api.vaultCreate(
          { site: page.host, url: page.url, title: page.host, username: login.username, password: login.password },
          stateKey,
        );
      }
      onDone();
    } catch (err) {
      // The error is logged by operation only: never the login or the password.
      console.error(existing ? "vault: update login" : "vault: create login", err);
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
    }
  }

  const host = page?.host ?? "unknown site";
  const title = existing ? "Update saved login?" : "Save login?";

  return (
    <section
      aria-label="Save login"
      className="border-b border-neutral-200 dark:border-neutral-800 bg-neutral-50 dark:bg-neutral-900 px-3 py-2 text-sm space-y-2"
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{title}</span>
        <span className="truncate text-neutral-600 dark:text-neutral-400">{host}</span>
        <span className="truncate text-neutral-600 dark:text-neutral-400">{login.username || "(no username)"}</span>
        <span aria-label="Password (hidden)" className="tabular-nums text-neutral-500">
          ••••••••
        </span>
      </div>
      {error && (
        <p role="alert" className="text-xs text-red-500">
          {error}
        </p>
      )}
      {!page && <p className="text-xs">This page has no host to save a login against.</p>}
      {page && phase === "checking" && <p className="text-xs text-muted-foreground">Checking vault…</p>}
      {page && phase === "no-vault" && (
        <p className="text-xs">No password vault yet — create one in Settings → Passwords.</p>
      )}
      {page && phase === "locked" && (
        <VaultUnlockInline
          surface={stateKey}
          onUnlocked={() => {
            setPhase("checking");
            void load();
          }}
        />
      )}
      <div className="flex gap-2">
        {page && phase === "ready" && (
          <Button size="sm" onClick={() => void save()} disabled={busy}>
            {existing ? "Update" : "Save"}
          </Button>
        )}
        <Button size="sm" variant="outline" onClick={onDone}>
          {!page || phase === "no-vault" ? "Dismiss" : "Never mind"}
        </Button>
      </div>
    </section>
  );
}
