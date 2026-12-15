import { useEffect, useRef, useState } from "react";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { api, apiPath, authHeaders } from "../../api/client";
import { eventBus } from "../../lib/eventBus";

interface Account {
  id: string;
  provider: string;
  label: string;
  status: string;
  error?: string;
}

export default function ChatConnectorsForm() {
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [provider, setProvider] = useState("telegram");
  const [label, setLabel] = useState("");
  const [credentials, setCredentials] = useState("");
  const [fbPageToken, setFbPageToken] = useState("");
  const [fbVerifyToken, setFbVerifyToken] = useState("");
  const [fbAppSecret, setFbAppSecret] = useState("");
  const [fbAllowed, setFbAllowed] = useState("");
  const [busy, setBusy] = useState(false);
  const [addError, setAddError] = useState<string | null>(null);
  const [addOk, setAddOk] = useState(false);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [testResult, setTestResult] = useState<{ id: string; ok: boolean; text: string } | null>(null);
  // Resolved server-side from sync_url (production hub by default); this form
  // only reports it. There is deliberately no editable URL input.
  const [syncTarget, setSyncTarget] = useState("");
  const [recent, setRecent] = useState<any[]>([]);
  const [qrMap, setQrMap] = useState<Record<string, string>>({});
  const [loadError, setLoadError] = useState<string | null>(null);
  // True while a QR poll tick's account refresh is in flight; a tick that
  // fires meanwhile is skipped rather than stacking another request.
  const pollInFlight = useRef(false);

  const isAwaitingQR = (a: Account) => String(a.status || "").startsWith("awaiting_qr");
  const awaitingQR = accounts.some(isAwaitingQR);

  const load = async () => {
    try {
      const res = await fetch(apiPath("/api/messaging/accounts"), { headers: authHeaders() });
      if (!res.ok) {
        const body = await res.text().catch(() => "");
        throw new Error(body || `HTTP ${res.status}`);
      }
      const accs: Account[] = await res.json();
      setAccounts(accs);
      setLoadError(null);
      // Drop QR images for accounts that are no longer waiting to be paired.
      const waiting = new Set(accs.filter(isAwaitingQR).map((a) => a.id));
      setQrMap((m) => Object.fromEntries(Object.entries(m).filter(([id]) => waiting.has(id))));
      for (const a of accs) {
        if (isAwaitingQR(a)) {
          fetch(apiPath(`/api/messaging/accounts/${a.id}/qr`), { headers: authHeaders() })
            .then((r) => r.json())
            .then((d) => {
              if (d.qr && String(d.status || "").startsWith("awaiting_qr")) {
                setQrMap((m) => ({ ...m, [a.id]: d.qr }));
              }
            })
            .catch((err) => console.error("fetch WhatsApp QR failed", err));
        }
      }
    } catch (err) {
      // Keep the last known account list; say why it is stale.
      console.error("load messaging accounts failed", err);
      setLoadError(err instanceof Error ? err.message : String(err));
    }
  };

  // The pairing code rotates roughly every 20s and pairing completes outside
  // this form, so re-read the account list while any account awaits its QR.
  // The interval stops once none does.
  useEffect(() => {
    if (!awaitingQR) return;
    const timer = setInterval(() => {
      if (pollInFlight.current) return;
      pollInFlight.current = true;
      void load().finally(() => {
        pollInFlight.current = false;
      });
    }, 3000);
    return () => clearInterval(timer);
  }, [awaitingQR]);

  useEffect(() => {
    load();
    api
      .getSyncURLConfig()
      .then((cfg) => setSyncTarget(cfg.resolved_url))
      .catch((err) => {
        if (err.name === "AbortError") {
          // intentionally not logged: fetch aborted on unmount is expected, not a failure
          return;
        }
        console.error("getSyncURLConfig failed", err);
      });
    // The push resolves its URL server-side, so an empty resolved target here
    // is cosmetic only — sync still targets the configured sync server.
    const off = eventBus.on("messaging_message", (env) => {
      setRecent((r) => [env.data, ...r].slice(0, 20));
    });
    return () => off();
  }, []);

  const add = async () => {
    setAddError(null);
    setAddOk(false);
    setBusy(true);
    try {
      let creds = credentials;
      if (provider === "facebook") {
        creds = JSON.stringify({ page_token: fbPageToken, verify_token: fbVerifyToken, app_secret: fbAppSecret, allowed_senders: fbAllowed.split(",").map((x) => x.trim()).filter(Boolean) });
      }
      const res = await fetch(apiPath("/api/messaging/accounts"), {
        method: "POST",
        headers: { ...authHeaders(), "Content-Type": "application/json" },
        body: JSON.stringify({ provider, label, credentials: creds }),
      });
      if (!res.ok) {
        const t = await res.text();
        throw new Error(t || `HTTP ${res.status}`);
      }
      setLabel("");
      setCredentials("");
      setAddOk(true);
      await load();
    } catch (err) {
      // Logged for debugging; surfaced to the user via addError below.
      console.error("add messaging account failed", err);
      setAddError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const start = async (id: string) => {
    await fetch(apiPath(`/api/messaging/accounts/${id}/start`), { method: "POST", headers: authHeaders() });
    await load();
  };
  const stop = async (id: string) => {
    await fetch(apiPath(`/api/messaging/accounts/${id}/stop`), { method: "POST", headers: authHeaders() });
    await load();
  };
  const remove = async (id: string) => {
    await fetch(apiPath(`/api/messaging/accounts/${id}`), { method: "DELETE", headers: authHeaders() });
    await load();
  };

  const test = async (id: string) => {
    setTestingId(id);
    setTestResult(null);
    try {
      const res = await fetch(apiPath(`/api/messaging/accounts/${id}/test`), { method: "POST", headers: authHeaders() });
      let body: { ok?: boolean; error?: string } = {};
      try {
        body = await res.json();
      } catch {}
      setTestResult({
        id,
        ok: res.ok && body.ok === true,
        text: body.ok ? "Token valid."
          : body.error || `HTTP ${res.status}`,
      });
    } catch (err) {
      console.error("test messaging account failed", err);
      setTestResult({ id, ok: false, text: err instanceof Error ? err.message : String(err) });
    } finally {
      setTestingId(null);
    }
  };

  return (
    <div className="p-6 max-w-2xl space-y-4">
      <h3 className="text-lg font-medium">Chat Connectors (WhatsApp / Telegram / Facebook)</h3>
      {addOk && (
        <div role="status" className="rounded border border-green/50 bg-green/10 p-3 text-sm">
          Account added.
        </div>
      )}
      {addError && (
        <div role="alert" className="rounded border border-destructive/50 bg-destructive/10 p-3 text-sm">
          Add failed: {addError}
        </div>
      )}
      {loadError && (
        <div role="alert" className="rounded border border-destructive/50 bg-destructive/10 p-3 text-sm">
          Could not load accounts: {loadError}
        </div>
      )}
      {recent.length > 0 && (
        <div className="border rounded p-2 space-y-1 max-h-40 overflow-auto">
          <div className="text-xs font-medium">Recent inbound messages</div>
          {recent.map((m, i) => (
            <div key={i} className="text-xs text-muted-foreground">
              {m.account_id} / {m.chat_id}: {m.text}
            </div>
          ))}
        </div>
      )}
      <div className="space-y-2">
        {accounts.map((a) => (
          <div key={a.id} className="flex items-center gap-2 border rounded p-2">
            <span className="font-mono text-sm">{a.provider}</span>
            <span>{a.label || a.id}</span>
            <span className="text-xs text-muted-foreground">{a.status}{a.error ? " - " + a.error : ""}</span>
            {qrMap[a.id] && <img src={qrMap[a.id]} alt="WhatsApp QR" className="w-32 h-32" />}
            <div className="ml-auto flex gap-1">
              <Button size="sm" onClick={() => start(a.id)}>Start</Button>
              <Button size="sm" variant="outline" onClick={() => stop(a.id)}>Stop</Button>
              {a.provider === "telegram" && (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => void test(a.id)}
                  disabled={testingId === a.id}
                >
                  {testingId === a.id ? "Testing…" : "Test"}
                </Button>
              )}
              <Button size="sm" variant="destructive" onClick={() => remove(a.id)}>Remove</Button>
            </div>
            {testResult?.id === a.id && (
              <div className={`text-xs ml-auto ${testResult.ok ? "text-green-600" : "text-destructive"}`}>
                {testResult.text}
              </div>
            )}
          </div>
        ))}
        {accounts.length === 0 && <p className="text-sm text-muted-foreground">No accounts configured.</p>}
      </div>
      <div className="space-y-2 border rounded p-3">
        <select className="border rounded px-2 py-1" value={provider} onChange={(e) => setProvider(e.target.value)}>
          <option value="telegram">Telegram (bot token)</option>
          <option value="whatsapp">WhatsApp (QR pairing)</option>
          <option value="facebook">Facebook Messenger (page token JSON)</option>
        </select>
        <Input placeholder="Label" value={label} onChange={(e) => setLabel(e.target.value)} />
        {provider === "facebook" ? (
          <>
            <Input placeholder="Page access token" value={fbPageToken} onChange={(e) => setFbPageToken(e.target.value)} />
            <Input placeholder="Verify token (must match Meta app dashboard)" value={fbVerifyToken} onChange={(e) => setFbVerifyToken(e.target.value)} />
            <Input placeholder="App secret (required for webhook signatures)" value={fbAppSecret} onChange={(e) => setFbAppSecret(e.target.value)} />
            <Input placeholder="Allowed sender PSIDs (comma-separated, optional)" value={fbAllowed} onChange={(e) => setFbAllowed(e.target.value)} />
            <p className="text-xs text-muted-foreground">Webhook URL: /api/messaging/messenger/webhook (must be publicly reachable; Meta requires HTTPS). App secret is required.</p>
          </>
        ) : (
          <Input placeholder={provider === "telegram" ? "Bot token" : "Session dir (optional)"} value={credentials} onChange={(e) => setCredentials(e.target.value)} />
        )}
        <Button onClick={add} disabled={busy}>Add account</Button>
        <div className="space-y-1">
          <Button size="sm" onClick={async () => {
            const res = await fetch(apiPath("/api/messaging/sync"), { method: "POST", headers: { ...authHeaders(), "Content-Type": "application/json" }, body: JSON.stringify({ dir: "push" }) });
            if (!res.ok) { const t = await res.text(); alert("Sync failed: " + t); }
          }}>Sync push</Button>
          <p className="text-xs text-muted-foreground">
            Syncs via {syncTarget || "the configured sync server"}. Set it in Backend → Sync server.
          </p>
        </div>
      </div>
    </div>
  );
}
