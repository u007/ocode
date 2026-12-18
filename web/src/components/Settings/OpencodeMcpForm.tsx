import { useCallback, useEffect, useState } from "react";
import { api } from "../../api/client";
import type { MCPStatus, MCPClientStatus, MCPCloudStatus } from "../../api/types";
import { Button } from "../ui/button";
import { Switch } from "../ui/switch";
import { Loader2, RefreshCw } from "lucide-react";

const MCP_ACCESS_LABEL = "Let other AI tools access this app (MCP)";

export default function OpencodeMcpForm() {
  const [servers, setServers] = useState<MCPStatus[]>([]);
  // The access toggle has its own load and save state: a failed read disables
  // the switch (null = unknown), so the UI never shows a stale "on".
  const [mcpAccess, setMcpAccess] = useState<boolean | null>(null);
  const [mcpAccessBusy, setMcpAccessBusy] = useState(false);
  const [mcpAccessError, setMcpAccessError] = useState<string | null>(null);
  const [clients, setClients] = useState<MCPClientStatus[]>([]);
  const [clientsLoading, setClientsLoading] = useState(false);
  const [clientsError, setClientsError] = useState<string | null>(null);
  const [connectingClient, setConnectingClient] = useState<string | null>(null);
  const [clientNote, setClientNote] = useState<{ message: string; command?: string } | null>(null);
  const [copiedCommand, setCopiedCommand] = useState(false);
  const [cloud, setCloud] = useState<MCPCloudStatus | null>(null);
  const [cloudLoading, setCloudLoading] = useState(false);
  const [cloudError, setCloudError] = useState<string | null>(null);
  const [cloudBusy, setCloudBusy] = useState(false);
  const [copiedCloud, setCopiedCloud] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [reloading, setReloading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [connecting, setConnecting] = useState(false);
  const [connectNote, setConnectNote] = useState<string | null>(null);
  const [connectingOcode, setConnectingOcode] = useState(false);
  const connected = servers.some((m) => m.name === "elevenlabs");
  const ocodeConnected = servers.some((m) => m.name === "ocode" && m.enabled);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setServers(await api.getMCP());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    let cancelled = false;
    api
      .getMCPAccessConfig()
      .then((res) => {
        if (!cancelled) setMcpAccess(res.enabled);
      })
      .catch((err) => {
        if (cancelled) return;
        console.error("load MCP access setting failed", err);
        setMcpAccessError(`Could not read the MCP access setting: ${err instanceof Error ? err.message : String(err)}`);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const loadClients = useCallback(async () => {
    setClientsLoading(true);
    setClientsError(null);
    try {
      const res = await api.getMCPClients();
      setClients(res.clients);
    } catch (err) {
      console.error("load MCP desktop clients failed", err);
      setClients([]);
      setClientsError(err instanceof Error ? err.message : String(err));
    } finally {
      setClientsLoading(false);
    }
  }, []);

  const loadCloud = useCallback(async () => {
    setCloudLoading(true);
    setCloudError(null);
    try {
      setCloud(await api.getMCPCloudConfig());
    } catch (err) {
      console.error("load MCP cloud connector failed", err);
      setCloud(null);
      setCloudError(err instanceof Error ? err.message : String(err));
    } finally {
      setCloudLoading(false);
    }
  }, []);

  useEffect(() => {
    if (mcpAccess !== true) {
      setClients([]);
      setClientsError(null);
      setClientNote(null);
      setCloud(null);
      setCloudError(null);
      setCopiedCloud(false);
      return;
    }
    loadClients();
    loadCloud();
  }, [mcpAccess, loadClients, loadCloud]);

  const toggleCloud = async (next: boolean) => {
    setCloudBusy(true);
    setCloudError(null);
    setCopiedCloud(false);
    try {
      setCloud(await api.setMCPCloudConfig(next));
    } catch (err) {
      console.error("toggle MCP cloud connector failed", err);
      setCloudError(err instanceof Error ? err.message : String(err));
    } finally {
      setCloudBusy(false);
    }
  };

  const copyCloudURL = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url);
      setCopiedCloud(true);
    } catch (err) {
      console.error("copy MCP cloud URL failed", err);
      setCloudError("Could not copy the URL; select it and copy manually.");
    }
  };

  const connectClient = async (client: MCPClientStatus) => {
    setConnectingClient(client.id);
    setClientsError(null);
    setClientNote(null);
    setCopiedCommand(false);
    try {
      const res = await api.connectMCPClient(client.id);
      setClients((prev) => prev.map((c) => (c.id === res.client.id ? res.client : c)));
      setClientNote({ message: res.message, command: res.command });
    } catch (err) {
      console.error("connect MCP desktop client failed", err);
      setClientsError(err instanceof Error ? err.message : String(err));
    } finally {
      setConnectingClient(null);
    }
  };

  const connectOcode = async () => {
    setConnectingOcode(true);
    setError(null);
    try {
      await api.connectOcodeMCP();
      // Refresh the server list so the newly installed ocode entry appears with
      // its on/off toggle. Tools attach on the next MCP reload or session start.
      await load();
    } catch (err) {
      console.error("connect ocode MCP failed", err);
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setConnectingOcode(false);
    }
  };

  const copyClientCommand = async (command: string) => {
    try {
      await navigator.clipboard.writeText(command);
      setCopiedCommand(true);
    } catch (err) {
      console.error("copy MCP client path failed", err);
      setClientsError("Could not copy the path; select it and copy manually.");
    }
  };

  const toggleMcpAccess = async (next: boolean) => {
    setMcpAccessBusy(true);
    setMcpAccessError(null);
    try {
      const res = await api.setMCPAccessConfig(next);
      setMcpAccess(res.enabled);
    } catch (err) {
      console.error("save MCP access setting failed", err);
      setMcpAccessError(`Could not save the MCP access setting: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setMcpAccessBusy(false);
    }
  };

  const reloadAll = async () => {
    setReloading(true);
    setError(null);
    try {
      const res = await api.reloadMCPAndWait();
      // load() clears the error, so surface reload errors AFTER it — the POST
      // body is only an acknowledgement now, the poll carries the outcome.
      await load();
      if (res.errors.length) {
        setError(res.errors.join("; "));
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setReloading(false);
    }
  };

  // connectElevenLabs installs the preset and starts a browser OAuth flow. The
  // flow's own timeout is 2 minutes; poll slightly longer so its error lands.
  const connectElevenLabs = async () => {
    setConnecting(true);
    setError(null);
    setConnectNote(null);
    try {
      const start = await api.connectElevenLabs();
      setConnectNote(start.browser_note ?? "Waiting for the browser sign-in…");
      const startedAt = Date.now();
      let status: { status: string; error?: string };
      for (;;) {
        status = await api.getMCPAuthStatus(start.job_id);
        if (status.status === "done" || status.status === "error") break;
        if (Date.now() - startedAt > 130_000) throw new Error("authorization timed out after 130s");
        await new Promise((resolve) => setTimeout(resolve, 1000));
      }
      if (status.status !== "done") throw new Error(status.error || "authorization failed");
      const res = await api.reloadMCPAndWait();
      await load();
      if (res.errors.length) setError(res.errors.join("; "));
      setConnectNote("Connected. ElevenLabs tools are attached to new turns.");
    } catch (err) {
      // The preset is written before the flow starts, so refresh the list: the
      // card must show the entry even when authorization failed. load() clears
      // the error first, so set the message after it.
      await load();
      setError(err instanceof Error ? err.message : String(err));
      setConnectNote(null);
    } finally {
      setConnecting(false);
    }
  };

  const toggle = async (m: MCPStatus) => {
    setBusy(m.name);
    setError(null);
    try {
      await api.setMCPEnabled(m.name, !m.enabled);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(null);
    }
  };

  if (loading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="w-5 h-5 text-muted-foreground animate-spin" />
      </div>
    );
  }

  return (
    <div className="p-6 max-w-lg space-y-4">
      <div className="rounded-md border border-border p-3 space-y-2">
        <div className="flex items-center justify-between gap-3">
          <span className="text-xs font-medium text-foreground">{MCP_ACCESS_LABEL}</span>
          <Switch
            checked={mcpAccess === true}
            onCheckedChange={toggleMcpAccess}
            disabled={mcpAccess === null || mcpAccessBusy}
            aria-label={MCP_ACCESS_LABEL}
          />
        </div>
        <p className="text-xs text-muted-foreground">
          Lets other AI tools read, message and approve sessions in this app.
        </p>
        {mcpAccessError && <div className="text-xs text-red-400">{mcpAccessError}</div>}
      </div>
      {mcpAccess === true && (
        <div className="rounded-md border border-border p-3 space-y-3">
          <div className="space-y-1">
            <span className="text-xs font-medium text-foreground">Connect a desktop AI app</span>
            <p className="text-xs text-muted-foreground">
              Adds ocode as an MCP server so the app can read and message sessions here.
            </p>
          </div>
          {clientsLoading && clients.length === 0 ? (
            <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <Loader2 className="w-3 h-3 animate-spin" />
              Checking installed apps…
            </div>
          ) : (
            <div className="space-y-2">
              {clients.map((client) => (
                <div key={client.id} className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-foreground">{client.name}</div>
                    <div className="text-xs text-muted-foreground">{client.detail}</div>
                  </div>
                  <Button
                    size="sm"
                    className="h-8 text-xs shrink-0"
                    disabled={!client.available || connectingClient !== null}
                    onClick={() => connectClient(client)}
                  >
                    {connectingClient === client.id && (
                      <Loader2 className="w-3.5 h-3.5 animate-spin mr-1.5" />
                    )}
                    {client.connected ? "Reconnect" : "Connect"}
                  </Button>
                </div>
              ))}
            </div>
          )}
          {clientNote && (
            <div className="rounded bg-muted/50 p-2 space-y-1.5">
              <div className="text-xs text-muted-foreground">{clientNote.message}</div>
              {clientNote.command && (
                <div className="flex items-center gap-2">
                  <code
                    className="flex-1 min-w-0 truncate rounded border border-border bg-background px-1.5 py-1 text-xs text-foreground"
                    title={clientNote.command}
                  >
                    {clientNote.command}
                  </code>
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-7 text-xs shrink-0"
                    onClick={() => copyClientCommand(clientNote.command!)}
                  >
                    {copiedCommand ? "Copied" : "Copy"}
                  </Button>
                </div>
              )}
            </div>
          )}
          {clientsError && <div className="text-xs text-red-400">{clientsError}</div>}
        </div>
      )}
      {mcpAccess === true && (
        <div className="rounded-md border border-border p-3 space-y-3">
          <div className="space-y-1">
            <span className="text-xs font-medium text-foreground">Cloud connector</span>
            <p className="text-xs text-muted-foreground">
              Public HTTPS MCP endpoint for ChatGPT and Gemini. Tool calls transit hub.mercstudio.com while
              enabled.
            </p>
          </div>
          {cloudLoading && cloud === null ? (
            <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <Loader2 className="w-3 h-3 animate-spin" />
              Checking cloud connector…
            </div>
          ) : cloud ? (
            <div className="space-y-2">
              <div className="text-xs text-foreground">
                Target machine: <span className="font-medium">{cloud.device_name}</span>
                <span className="text-muted-foreground"> ({cloud.device_id})</span>
              </div>
              <div className="text-xs">
                <span className={cloud.enabled && cloud.relay.running ? "text-emerald-400" : "text-muted-foreground"}>
                  {cloud.enabled
                    ? cloud.relay.running
                      ? "Relay connected"
                      : "Enabled, relay not connected"
                    : "Disabled"}
                </span>
                {cloud.relay.last_error && <span className="text-red-400"> — {cloud.relay.last_error}</span>}
              </div>
              {cloud.public_url && (
                <div className="flex items-center gap-2">
                  <code
                    className="flex-1 min-w-0 truncate rounded border border-border bg-background px-1.5 py-1 text-xs text-foreground"
                    title={cloud.public_url}
                  >
                    {cloud.public_url}
                  </code>
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-7 text-xs shrink-0"
                    onClick={() => copyCloudURL(cloud.public_url!)}
                  >
                    {copiedCloud ? "Copied" : "Copy"}
                  </Button>
                </div>
              )}
              {!cloud.available && (
                <div className="text-xs text-muted-foreground">
                  Sign in to sync (kakiit) before enabling the cloud connector.
                </div>
              )}
              <Button
                size="sm"
                className="h-8 text-xs"
                disabled={cloudBusy || (!cloud.enabled && !cloud.available)}
                onClick={() => toggleCloud(!cloud.enabled)}
              >
                {cloudBusy && <Loader2 className="w-3.5 h-3.5 animate-spin mr-1.5" />}
                {cloud.enabled ? "Disable cloud connector" : "Enable cloud connector"}
              </Button>
            </div>
          ) : null}
          {cloudError && <div className="text-xs text-red-400">{cloudError}</div>}
        </div>
      )}
      <div className="flex items-center justify-between">
        <h2 className="text-sm font-semibold text-foreground">MCP Servers</h2>
        <button
          type="button"
          onClick={reloadAll}
          disabled={reloading}
          className="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground disabled:opacity-50"
        >
          <RefreshCw className={`w-3 h-3 ${reloading ? "animate-spin" : ""}`} />
          Reload all
        </button>
      </div>
      <div className="rounded-md border border-border p-3 space-y-2">
        <div className="flex items-center justify-between">
          <span className="text-xs font-medium text-foreground">ElevenLabs</span>
          <span className={`text-xs ${connected ? "text-emerald-400" : "text-muted-foreground"}`}>
            {connected ? "configured" : "not connected"}
          </span>
        </div>
        <p className="text-xs text-muted-foreground">
          Speech, music, image and video generation through ElevenLabs. Signs in with your ElevenLabs account
          (OAuth); the callback reaches this machine only.
        </p>
        <Button size="sm" onClick={connectElevenLabs} disabled={connecting} className="h-8 text-xs">
          {connecting && <Loader2 className="w-3.5 h-3.5 animate-spin mr-1.5" />}
          {connecting ? "Waiting for browser…" : connected ? "Reconnect ElevenLabs" : "Connect ElevenLabs"}
        </Button>
        {connectNote && <div className="text-xs text-muted-foreground">{connectNote}</div>}
      </div>
      <div className="rounded-md border border-border p-3 space-y-2">
        <div className="flex items-center justify-between">
          <span className="text-xs font-medium text-foreground">ocode (this app)</span>
          <span className={`text-xs ${ocodeConnected ? "text-emerald-400" : "text-muted-foreground"}`}>
            {ocodeConnected ? "configured" : "not connected"}
          </span>
        </div>
        <p className="text-xs text-muted-foreground">
          Lets ocode's own agent (desktop app, web UI, TUI) use ocode's MCP server
          (`ocode mcp serve`) as a client of itself, for session read, message and
          management tools. Tools attach on the next MCP reload or session start.
        </p>
        <Button
          size="sm"
          onClick={connectOcode}
          disabled={connectingOcode}
          className="h-8 text-xs"
        >
          {connectingOcode && <Loader2 className="w-3.5 h-3.5 animate-spin mr-1.5" />}
          {ocodeConnected ? "Reconnect ocode" : "Connect ocode"}
        </Button>
      </div>
      {error && <div className="text-xs text-red-400">{error}</div>}
      {servers.length === 0 ? (
        <div className="text-xs text-muted-foreground">No MCP servers configured.</div>
      ) : (
        <div className="space-y-1">
          {servers.map((m) => (
            <div key={m.name} className="flex items-center justify-between gap-2 py-2 px-3 rounded-md hover:bg-muted">
              <span className="truncate font-mono text-sm text-foreground">{m.name}</span>
              <button
                type="button"
                onClick={() => toggle(m)}
                disabled={busy === m.name}
                className="flex items-center gap-2 disabled:opacity-50"
              >
                <span className={`text-xs ${m.enabled ? "text-emerald-400" : "text-muted-foreground"}`}>
                  {m.enabled ? "on" : "off"}
                </span>
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
