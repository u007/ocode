import { useEffect, useRef, useState } from "react";
import { CloudCog } from "lucide-react";
import { api } from "../../api/client";
import type { SyncStatusResponse } from "../../api/types";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { isDesktopShell } from "../../lib/desktopShell";
import { openExternalURL, requestURLOpen } from "../../lib/externalLinks";
import MarkdownLink from "../common/MarkdownLink";

const POLL_INTERVAL_MS = 2000;

function formatSyncedAt(iso: string): string {
  const ms = Date.now() - new Date(iso).getTime();
  const mins = Math.round(ms / 60000);
  if (mins < 1) return "just now";
  if (mins < 60) return `${mins}m ago`;
  const hours = Math.round(mins / 60);
  if (hours < 24) return `${hours}h ago`;
  return `${Math.round(hours / 24)}d ago`;
}

export default function SyncStatusWidget() {
  const [open, setOpen] = useState(false);
  const [status, setStatus] = useState<SyncStatusResponse | null>(null);
  const loggedIn = status?.loggedIn ?? false;
  // Default on: a missing persisted intent means auto-sync is enabled.
  const syncEnabled = status?.syncEnabled ?? true;
  const [loginState, setLoginState] = useState<
    | { phase: "idle" }
    | { phase: "starting" }
    | { phase: "waiting"; userCode: string; verifyUrl: string; deviceCode: string; autoOpened: boolean }
    | { phase: "error"; message: string }
  >({ phase: "idle" });
  const [copiedCode, setCopiedCode] = useState(false);
  const [copiedUrl, setCopiedUrl] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [syncError, setSyncError] = useState<string | null>(null);
  // Surface status-read failures so "not logged in" is never silent.
  const [statusError, setStatusError] = useState<string | null>(null);
  // Login poll only; stopPolling() clears this one.
  const pollTimer = useRef<ReturnType<typeof setInterval> | null>(null);
  // The 30 s status poll, cleared only by its own effect's cleanup.
  const statusTimer = useRef<ReturnType<typeof setInterval> | null>(null);
  // Last time a sync attempt (manual or auto) was started, for backoff.
  const lastSyncAttempt = useRef(0);
  // Latest status for the interval callback, which otherwise closes over the first render.
  const statusRef = useRef<SyncStatusResponse | null>(null);

  // How long to wait between automatic retry attempts while a blob is still
  // not synced. Matches the status poll interval so a failed sync is retried
  // at most once per poll tick.
  const AUTO_SYNC_RETRY_MS = 30000;

  const applyStatus = (next: SyncStatusResponse) => {
    statusRef.current = next;
    setStatus(next);
    setStatusError(null); // a successful read clears any previous status error
  };

  const refreshStatus = () => {
    api.getSyncStatus()
      .then(applyStatus)
      .catch((err) => {
        // Surface the error so the user can see why sync shows "not logged in"
        // instead of being stuck with no explanation. A 401 here usually means
        // the local server has auth configured and the frontend is not sending
        // credentials; a network error means the server is unreachable.
        setStatusError(err instanceof Error ? err.message : "failed to read sync status");
      });
  };

  // Sync every blob (server <-> local) and refresh the displayed status.
  const syncNow = async () => {
    setSyncing(true);
    setSyncError(null);
    lastSyncAttempt.current = Date.now();
    try {
      const updated = await api.syncNow();
      applyStatus(updated);
    } catch (err) {
      const message = err instanceof Error ? err.message : "Sync failed";
      setSyncError(message);
      // Log so the failure is visible server-side/operator-side, not swallowed.
      console.error("sync: sync now failed:", err);
      // A failed sync can still have synced one blob, so re-read the real state.
      refreshStatus();
    } finally {
      setSyncing(false);
    }
  };

  const toggleAutoSync = async (enabled: boolean) => {
    setSyncError(null);
    try {
      const updated = await api.setSyncEnabled(enabled);
      applyStatus(updated);
    } catch (err) {
      const message = err instanceof Error ? err.message : "Failed to update sync setting";
      console.error("sync: setSyncEnabled failed:", err);
      setSyncError(message);
    }
  };

  useEffect(() => {
    refreshStatus();

    // Keep the displayed status fresh while logged in (status reads are cheap;
    // they never start a sync). On each tick, auto-retry sync if a blob is
    // still not synced and the backoff has elapsed.
    statusTimer.current = setInterval(() => {
      refreshStatus();
      maybeAutoSync();
    }, 30000);
    return () => {
      if (statusTimer.current) clearInterval(statusTimer.current);
      statusTimer.current = null;
    };
  }, []);

  // Auto-sync catch-up: when logged in and any blob shows "not synced yet",
  // sync once so the machine converges without the user clicking the button.
  // Retries automatically on each poll tick while still not synced, gated by
  // lastSyncAttempt so a failed sync is retried at most once per backoff
  // window instead of being stuck forever.
  const maybeAutoSync = () => {
    const current = statusRef.current;
    if (!current?.loggedIn || !current.syncEnabled) return;
    const needsSync =
      !current.config.synced ||
      !current.auth.synced ||
      !current.authProfiles.synced;
    if (!needsSync) return;
    if (Date.now() - lastSyncAttempt.current < AUTO_SYNC_RETRY_MS) return;
    void syncNow();
  };

  // Fire an initial auto-sync shortly after mount when not yet synced.
  useEffect(() => {
    if (!loggedIn || !syncEnabled || !status) return;
    const needsSync =
      !status.config.synced ||
      !status.auth.synced ||
      !status.authProfiles.synced;
    if (!needsSync) return;
    const t = setTimeout(() => syncNow(), 800);
    return () => clearTimeout(t);
  }, [
    loggedIn,
    syncEnabled,
    status?.config.synced,
    status?.auth.synced,
    status?.authProfiles.synced,
  ]);

  const stopPolling = () => {
    if (pollTimer.current) {
      clearInterval(pollTimer.current);
      pollTimer.current = null;
    }
  };

  // Unmount: the login poll has no effect of its own, so clear it here.
  useEffect(() => () => stopPolling(), []);

  const startLogin = async () => {
    setLoginState({ phase: "starting" });
    setCopiedCode(false);
    setCopiedUrl(false);
    setStatusError(null);
    // Open the tab synchronously, inside the click handler, so browsers treat
    // it as a user-gesture navigation instead of a popup. Opening it after
    // the `await` below breaks that chain and Chrome/Safari silently block
    // it — the dialog said "a browser tab opened" but nothing did.
    // WKWebView does not reliably create external windows for window.open;
    // let openExternalURL use Wails' native browser bridge in the desktop
    // shell instead.
    const popup = isDesktopShell() ? null : window.open("", "_blank");
    if (popup) popup.opener = null;
    try {
      const result = await api.syncLoginStart();
      const autoOpened = !!popup;
      setLoginState({
        phase: "waiting",
        userCode: result.userCode,
        verifyUrl: result.verifyUrl,
        deviceCode: result.deviceCode,
        autoOpened,
      });
      if (popup) {
        popup.location.href = result.verifyUrl;
      } else {
        openExternalURL(result.verifyUrl);
      }

      pollTimer.current = setInterval(async () => {
        try {
          const poll = await api.syncLoginPoll(result.deviceCode);
          if (poll.status === "approved") {
            stopPolling();
            setLoginState({ phase: "idle" });
            refreshStatus();
          } else if (poll.status === "expired") {
            stopPolling();
            setLoginState({ phase: "error", message: "Code expired — try again." });
          }
        } catch {
          // transient network error while polling; keep trying until expiry
        }
      }, POLL_INTERVAL_MS);
    } catch (err) {
      popup?.close();
      setLoginState({
        phase: "error",
        message: err instanceof Error ? err.message : "Failed to start login",
      });
    }
  };

  const logout = async () => {
    stopPolling();
    try {
      await api.syncLogout();
    } catch {
      // best-effort; local token is cleared server-side regardless
    }
    setLoginState({ phase: "idle" });
    refreshStatus();
  };

  return (
    <>
      <button
        onClick={() => setOpen(true)}
        className="relative flex items-center justify-center w-8 h-8 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted transition-colors shrink-0"
        title={loggedIn ? "Config sync active" : "Sync not connected"}
      >
        <CloudCog className="w-4 h-4" />
        <span
          className={`absolute top-1 right-1 w-1.5 h-1.5 rounded-full ${
            loggedIn ? "bg-emerald-500" : "bg-accent"
          }`}
        />
      </button>

      <Dialog
        open={open}
        onOpenChange={(isOpen) => {
          setOpen(isOpen);
          if (!isOpen) {
            stopPolling();
            setLoginState({ phase: "idle" });
          }
        }}
      >
        <DialogContent className="sm:max-w-md bg-card border-border">
          <DialogHeader>
            <DialogTitle className="text-foreground">Account Sync</DialogTitle>
            <DialogDescription>
              Encrypted config sync across your machines.
            </DialogDescription>
          </DialogHeader>

          {!loggedIn && loginState.phase === "idle" && (
            <div className="space-y-3">
              <p className="text-sm text-muted-foreground">
                Log in to sync your settings and provider credentials to other
                machines.
              </p>
              {statusError && (
                <p className="text-sm text-red-400">
                  {statusError}
                </p>
              )}
              <Button onClick={startLogin} className="w-full">
                Log In
              </Button>
            </div>
          )}

          {loginState.phase === "starting" && (
            <p className="text-sm text-muted-foreground">Starting login…</p>
          )}

          {loginState.phase === "waiting" && (
            <div className="space-y-3 text-center">
              <p className="text-sm text-muted-foreground">
                {loginState.autoOpened
                  ? "A browser tab opened — enter this code to authorize:"
                  : "Your popup blocker stopped the automatic tab — click below to open the verification page:"}
              </p>
              <div className="font-mono text-lg tracking-widest bg-muted rounded-md py-3 select-all">
                {loginState.userCode}
              </div>
              <div className="flex gap-2">
                <Button
                  onClick={() => requestURLOpen(loginState.verifyUrl)}
                  className="flex-1"
                >
                  Open verification page
                </Button>
                <Button
                  variant="outline"
                  onClick={() => {
                    navigator.clipboard?.writeText(loginState.userCode).then(
                      () => {
                        setCopiedCode(true);
                        setTimeout(() => setCopiedCode(false), 2000);
                      },
                      () => {},
                    );
                  }}
                >
                  {copiedCode ? "Copied!" : "Copy code"}
                </Button>
              </div>
              <div className="flex items-center gap-2">
                <MarkdownLink
                  href={loginState.verifyUrl}
                  className="flex-1 text-xs text-blue-400 hover:underline break-all"
                >
                  {loginState.verifyUrl}
                </MarkdownLink>
                <Button
                  variant="ghost"
                  size="sm"
                  className="text-xs shrink-0"
                  onClick={() => {
                    navigator.clipboard?.writeText(loginState.verifyUrl).then(
                      () => {
                        setCopiedUrl(true);
                        setTimeout(() => setCopiedUrl(false), 2000);
                      },
                      () => {},
                    );
                  }}
                >
                  {copiedUrl ? "Copied!" : "Copy link"}
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">Waiting for approval…</p>
            </div>
          )}

          {loginState.phase === "error" && (
            <div className="space-y-3">
              <p className="text-sm text-red-400">{loginState.message}</p>
              <Button onClick={startLogin} className="w-full">
                Try Again
              </Button>
            </div>
          )}

          {loggedIn && loginState.phase === "idle" && status && (
            <div className="space-y-4">
              <div className="space-y-2 text-sm">
                <div className="flex justify-between text-muted-foreground">
                  <span>Settings</span>
                  <span>
                    {status.config.synced
                      ? `v${status.config.version} · ${formatSyncedAt(status.config.syncedAt)}`
                      : "not synced yet"}
                  </span>
                </div>
                <div className="flex justify-between text-muted-foreground">
                  <span>Credentials</span>
                  <span>
                    {status.auth.synced
                      ? `v${status.auth.version} · ${formatSyncedAt(status.auth.syncedAt)}`
                      : "not synced yet"}
                  </span>
                </div>
                <div className="flex justify-between text-muted-foreground">
                  <span>Profile credentials</span>
                  <span>
                    {status.authProfiles.synced
                      ? `v${status.authProfiles.version} · ${formatSyncedAt(status.authProfiles.syncedAt)}`
                      : "not synced yet"}
                  </span>
                </div>
              </div>
              {syncError && (
                <p className="text-sm text-red-400">{syncError}</p>
              )}
              <div className="flex items-center justify-between">
                <span className="text-sm text-muted-foreground">Sync automatically</span>
                <Switch
                  checked={syncEnabled}
                  onCheckedChange={toggleAutoSync}
                  aria-label="Enable automatic sync"
                />
              </div>
              <Button
                onClick={syncNow}
                disabled={syncing}
                className="w-full"
              >
                {syncing ? "Syncing…" : "Sync now"}
              </Button>
              <Button onClick={logout} variant="outline" className="w-full">
                Log Out
              </Button>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}
