// DB project tab: Postgres connector. Saved connections are global
// (ocodeconfig.json, encrypted); each panel unlocks them under its own surface
// id and locks them on close. Every statement runs read-only first; a write is
// shown to the user and runs only after an explicit confirmation.
//
// An environment-backed connection ("${DATABASE_URL}") carries no secret: its
// URL is read from the project's .env / .env.local at load time, with no master
// password. A literal URL stays sealed and needs the password that sealed it.
import {
  Database,
  Loader2,
  Lock,
  Pencil,
  PanelLeft,
  PanelLeftClose,
  Play,
  PlugZap,
  Trash2,
  Unlock,
  X,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ApiError,
  api,
  type DBConnectConnection,
  type DBConnectQueryResult,
  type DBConnectTarget,
  type DBConnectTunnel,
  type DBConnectUnlockFailure,
  type DBUnlockScope,
} from "../../api/client";
import { useResizableSidebar } from "../../hooks/useResizableSidebar";
import { isEnvTemplateURL as isEnvTemplate } from "../../lib/dbConnectTemplate";
import { cn } from "../../lib/utils";
import { ConfirmDialog } from "../Preview/SQLiteDialogs";
import { ResultGrid } from "../Preview/SQLiteResultGrid";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "../ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../ui/select";
import DBTableBrowser, { dbCallErrorText } from "./DBTableBrowser";
import { toResultSet } from "./dbConnectCells";

// Matches the server's default page size for the tables endpoint.
const TABLE_PAGE_SIZE = 100;

// Table list width bounds, and the room side by side needs beyond the list: the
// resize handle, then the narrowest data pane the toolbar and grid stay usable in.
const LIST_MIN_PX = 120;
const LIST_MAX_PX = 480;
const LIST_DEFAULT_PX = 160;
const HANDLE_PX = 4;
const DATA_MIN_PX = 320;

// Per-mount id for the unlock surface. The surface must be unique per panel, not
// only per project: two windows viewing the same project would otherwise share
// it, and closing one would revoke the other's grant (and close its pools).
//
// A module-scope counter alone is NOT enough: module scope is per DOCUMENT, so
// every browser window restarts at 1 and two windows on one project collide on
// `p1`. The document tag makes the id unique across windows too.
const dbPanelDocumentTag = (() => {
  const c = globalThis.crypto;
  if (c && typeof c.randomUUID === "function") return c.randomUUID().slice(0, 8);
  return Array.from({ length: 8 }, () => Math.floor(Math.random() * 16).toString(16)).join("");
})();
let dbPanelSurfaceSeq = 0;
function newDbPanelSurfaceID(): string {
  dbPanelSurfaceSeq += 1;
  return `${dbPanelDocumentTag}-${dbPanelSurfaceSeq}`;
}

// The server refuses a tunnel that carries ${VAR} references under a literal URL,
// and a template tunnel with no env file. The same text is shown inline in the
// form, and Save is disabled meanwhile.
const TUNNEL_ENV_LITERAL_URL_MESSAGE =
  "SSH tunnel fields that use ${VAR} need a template URL (with an env file); use literal tunnel values with a literal URL";
const TUNNEL_ENV_NEEDS_ENV_FILE_MESSAGE = "SSH tunnel fields that use ${VAR} need an env file";

// The outcome of a connection test, shown inline next to the header buttons. A
// failure carries the server's message verbatim.
type TestOutcome = { ok: true; elapsedMs: number } | { ok: false; error: string };

interface TunnelFormFields {
  enabled: boolean;
  host: string;
  port: string;
  remoteHost: string;
  remotePort: string;
  identity: string;
}

// Whether an enabled tunnel carries a ${VAR} reference the server expands. Mirrors
// dbTunnelHasEnv on the server: the SSH host, remote host, identity file and both
// ports. The SSH password is never expanded and the auth method is a fixed select,
// so neither counts.
function tunnelUsesEnvRef(tunnel: TunnelFormFields): boolean {
  if (!tunnel.enabled) return false;
  return [tunnel.host, tunnel.port, tunnel.remoteHost, tunnel.remotePort, tunnel.identity].some((v) =>
    isEnvTemplate(v.trim()),
  );
}

// A ${VAR} tunnel field under a literal URL. An empty URL is not literal, and Save
// is already disabled for it.
function tunnelEnvWithLiteralURL(url: string, tunnel: TunnelFormFields): boolean {
  const trimmed = url.trim();
  return trimmed !== "" && !isEnvTemplate(trimmed) && tunnelUsesEnvRef(tunnel);
}

// A ${VAR} tunnel field under a template URL with no env file typed. The server
// needs the file to resolve those references.
function tunnelEnvWithoutEnvFile(url: string, envFile: string, tunnel: TunnelFormFields): boolean {
  return isEnvTemplate(url.trim()) && envFile.trim() === "" && tunnelUsesEnvRef(tunnel);
}

export default function DBPanel({
  projectPath,
  projectHost,
  onClose,
}: {
  projectPath?: string;
  projectHost?: string;
  onClose: () => void;
}) {
  // A remote project's calls carry its path as X-Ocode-Project. Without it the host
  // would act on its own default project, so refuse to render rather than misroute.
  if (projectHost && !projectPath) {
    throw new Error(`db panel: remote project on ${projectHost} has no project path`);
  }
  const surfaceID = useRef<string>("");
  if (!surfaceID.current) surfaceID.current = newDbPanelSurfaceID();
  // Stable for this panel's lifetime. The project is kept in the id for
  // diagnostics only; the per-mount suffix is what makes the grant ours.
  const surface = useMemo(
    () => `db-panel:${projectHost ?? ""}:${projectPath ?? ""}:${surfaceID.current}`,
    [projectHost, projectPath],
  );
  // Routes every dbconnect call. A remote project's calls go to its host's server,
  // which holds that project's .env, saved connections, grants and pools.
  const target = useMemo<DBConnectTarget | undefined>(
    () => (projectHost ? { host: projectHost, projectPath } : undefined),
    [projectHost, projectPath],
  );
  // Where the env file picker reads the project's env files. A local project has
  // no host, so this carries only the path; the picker is inert without one.
  const envFilesTarget = useMemo<DBConnectTarget | undefined>(
    () => (projectPath ? { host: projectHost, projectPath } : undefined),
    [projectHost, projectPath],
  );
  // The unlock's project scope: a remote project's path travels with its host.
  const unlockScope = useMemo<DBUnlockScope>(() => {
    if (projectHost && projectPath) return [projectPath, { host: projectHost, projectPath }];
    return projectPath ? [projectPath] : [];
  }, [projectHost, projectPath]);
  // The unlock-on-close cleanup reads the target through this ref, so it is keyed on
  // the surface alone: a target change must never lock the grant mid-session.
  const targetRef = useRef(target);
  useEffect(() => {
    targetRef.current = target;
  }, [target]);

  // Table-list pane width: drag-to-resize + collapse, persisted per panel kind.
  const tablePane = useResizableSidebar({
    storageKey: "ocode.ui.dbconnect-table-pane.width",
    defaultWidth: LIST_DEFAULT_PX,
    minWidth: LIST_MIN_PX,
    maxWidth: LIST_MAX_PX,
    collapsible: true,
  });

  // Measures the table-and-data area, not the viewport: the panel sits in a pane the
  // user can resize. Stacking is decided on the narrowest list, so a wide saved width
  // never locks the layout. Side by side, the list is clamped at render time to the
  // room that is left. Neither the saved width nor the collapsed state is changed.
  const [paneEl, setPaneEl] = useState<HTMLDivElement | null>(null);
  const [paneWidth, setPaneWidth] = useState<number | null>(null);
  useEffect(() => {
    if (!paneEl) return;
    const observer = new ResizeObserver(([entry]) => setPaneWidth(entry.contentRect.width));
    observer.observe(paneEl);
    return () => observer.disconnect();
  }, [paneEl]);
  const stacked =
    paneWidth !== null &&
    !tablePane.collapsed &&
    paneWidth < LIST_MIN_PX + HANDLE_PX + DATA_MIN_PX;
  const listWidth =
    paneWidth === null || stacked
      ? tablePane.width
      : Math.min(tablePane.width, paneWidth - HANDLE_PX - DATA_MIN_PX);

  const [connections, setConnections] = useState<DBConnectConnection[] | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [panelError, setPanelError] = useState<string | null>(null);
  // Connections this attempt could not unlock. The ones that did are still
  // granted, so this is a warning, not a panel error.
  const [unlockFailures, setUnlockFailures] = useState<DBConnectUnlockFailure[]>([]);

  const [addName, setAddName] = useState("");
  const [addUrl, setAddUrl] = useState("");
  const [addPassword, setAddPassword] = useState("");
  const [addEnvFile, setAddEnvFile] = useState("");
  // Only read on first setup, where the typed master password must be confirmed.
  const [addConfirm, setAddConfirm] = useState("");
  const [addTunnelEnabled, setAddTunnelEnabled] = useState(false);
  const [addTunnelHost, setAddTunnelHost] = useState("");
  const [addTunnelPort, setAddTunnelPort] = useState("");
  const [addTunnelRemoteHost, setAddTunnelRemoteHost] = useState("");
  const [addTunnelRemotePort, setAddTunnelRemotePort] = useState("");
  const [addTunnelIdentity, setAddTunnelIdentity] = useState("");
  const [addTunnelAuthMethod, setAddTunnelAuthMethod] = useState<"key" | "password" | "auto">("key");
  const [addTunnelPassword, setAddTunnelPassword] = useState("");
  const [unlockPassword, setUnlockPassword] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [confirmRemove, setConfirmRemove] = useState<string | null>(null);
  // The connection being edited, or null. Its edit form reuses the add fields above.
  const [editingName, setEditingName] = useState<string | null>(null);
  const editingRef = useRef<string | null>(null);
  useEffect(() => {
    editingRef.current = editingName;
  }, [editingName]);
  // The last connection test on the selected connection, shown inline (not in the panel banner).
  const [testOutcome, setTestOutcome] = useState<TestOutcome | null>(null);

  const [tables, setTables] = useState<string[]>([]);
  const [tablesHasMore, setTablesHasMore] = useState(false);
  // The open table (Data view) and which right-pane tab is showing.
  const [activeTable, setActiveTable] = useState<string | null>(null);
  const [view, setView] = useState<"data" | "query">("data");
  const [sql, setSql] = useState("");
  const [result, setResult] = useState<DBConnectQueryResult | null>(null);
  const [queryError, setQueryError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  // The statement the server refused as a write, awaiting the user's confirmation.
  const [pendingWrite, setPendingWrite] = useState<string | null>(null);

  const current = connections?.find((c) => c.name === selected) ?? null;
  const unlocked = current?.unlocked ?? false;
  // A template URL needs no master password, so the add form neither asks for
  // one nor blocks Save on it.
  const addIsTemplate = isEnvTemplate(addUrl.trim());

  // Clears every add/edit field. The add form and the edit form share these fields.
  const resetAddForm = () => {
    setAddName("");
    setAddUrl("");
    setAddPassword("");
    setAddEnvFile("");
    setAddConfirm("");
    setAddTunnelEnabled(false);
    setAddTunnelHost("");
    setAddTunnelPort("");
    setAddTunnelRemoteHost("");
    setAddTunnelRemotePort("");
    setAddTunnelIdentity("");
    setAddTunnelAuthMethod("key");
    setAddTunnelPassword("");
  };

  // The tunnel the form describes, or undefined when the tunnel box is off. An edit
  // passes the saved local port through: the form has no field for it, so without
  // this an edit would drop it.
  const tunnelFromForm = (kept?: Pick<DBConnectTunnel, "local_port" | "local_port_env">): DBConnectTunnel | undefined => {
    if (!addTunnelEnabled) return undefined;
    const sshPort = addTunnelPort.trim();
    const dbPort = addTunnelRemotePort.trim();
    return {
      host: addTunnelHost.trim(),
      port: sshPort && !isEnvTemplate(sshPort) ? Number(sshPort) : undefined,
      port_env: isEnvTemplate(sshPort) ? sshPort : undefined,
      local_port: kept?.local_port,
      local_port_env: kept?.local_port_env,
      remote_host: addTunnelRemoteHost.trim(),
      remote_port: dbPort && !isEnvTemplate(dbPort) ? Number(dbPort) : undefined,
      remote_port_env: isEnvTemplate(dbPort) ? dbPort : undefined,
      identity_file: addTunnelIdentity.trim() || undefined,
      auth_method: addTunnelAuthMethod,
      password: addTunnelAuthMethod === "password" ? addTunnelPassword : undefined,
    };
  };

  const refresh = useCallback(async () => {
    const res = await api.dbConnectList(surface, target);
    // Normalise at the fetch boundary: the api client already turns a null
    // list into [], but a partial mock (or an older server) must not crash the
    // panel with an undefined list.
    const list = res?.connections ?? [];
    setConnections(list);
    setSelected((prev) => {
      if (prev && list.some((c) => c.name === prev)) return prev;
      return list[0]?.name ?? null;
    });
  }, [surface, target]);

  // offset 0 starts a fresh list; a later offset appends the next page.
  const loadTables = useCallback(
    async (connection: string, offset: number) => {
      const page = await api.dbConnectTables(surface, connection, TABLE_PAGE_SIZE, offset, target);
      setTables((prev) => (offset === 0 ? page.tables : [...prev, ...page.tables]));
      setTablesHasMore(page.hasMore);
    },
    [surface, target],
  );

  // Retryable load. A failure keeps `connections` null, so the loading branch
  // must render this error (and a Retry) instead of an endless spinner.
  const reload = useCallback(() => {
    setPanelError(null);
    refresh().catch((err: unknown) => setPanelError(dbCallErrorText(err, target)));
  }, [refresh]);

  useEffect(() => {
    reload();
  }, [reload]);

  // Drop the unlock grant when the panel goes away. A failed lock is only logged:
  // the grant also dies with the server process.
  useEffect(() => {
    return () => {
      const lockTarget = targetRef.current;
      api.dbConnectLock(surface, lockTarget).catch((err: unknown) => {
        console.warn("db panel: lock on close failed", dbCallErrorText(err, lockTarget));
      });
    };
  }, [surface]);

  // Switching connection clears everything tied to the previous one. An edit in
  // progress ends here, and its prefilled fields go with it. A plain add form is
  // left alone, as before.
  useEffect(() => {
    setTables([]);
    setTablesHasMore(false);
    setResult(null);
    setQueryError(null);
    setNotice(null);
    setPendingWrite(null);
    setSql("");
    setActiveTable(null);
    setView("data");
    setUnlockPassword("");
    setConfirmRemove(null);
    setUnlockFailures([]);
    setTestOutcome(null);
    if (editingRef.current !== null) {
      setEditingName(null);
      resetAddForm();
    }
  }, [selected]);

  useEffect(() => {
    if (!selected || !unlocked) return;
    loadTables(selected, 0).catch((err: unknown) => setPanelError(dbCallErrorText(err, target)));
  }, [selected, unlocked, loadTables]);

  // A statement runs read-only first. The server answers 409 when it is a write;
  // that opens the confirmation. Only a confirmed run commits.
  const run = async (text: string, confirmed: boolean) => {
    if (!selected || !text.trim()) return;
    setBusy("run");
    setQueryError(null);
    setNotice(null);
    try {
      const res = await api.dbConnectQuery(surface, selected, text, confirmed, target);
      setPendingWrite(null);
      setResult(res);
      if (res.rowsAffected !== null) {
        // With columns, the count is the rows the statement returned. Postgres does not
        // report the rows a data-modifying CTE changed, so "affected" would overstate it.
        setNotice(
          res.columns.length > 0
            ? `${res.rowsAffected} row(s) returned. Committed.`
            : `${res.rowsAffected} row(s) affected. Committed.`,
        );
      }
    } catch (err: unknown) {
      setResult(null);
      if (err instanceof ApiError && err.status === 409 && !confirmed) {
        setPendingWrite(text);
      } else {
        setPendingWrite(null);
        setQueryError(dbCallErrorText(err, target));
      }
    } finally {
      setBusy(null);
    }
  };

  // Opening a table shows it in the Data view. The browser reads the table through
  // the server's keyed endpoints, not through the SQL editor.
  const openTable = (table: string) => {
    setActiveTable(table);
    setView("data");
  };

  const withBusy = async (label: string, fn: () => Promise<void>) => {
    setBusy(label);
    setPanelError(null);
    try {
      await fn();
    } catch (err: unknown) {
      setPanelError(dbCallErrorText(err, target));
    } finally {
      setBusy(null);
    }
  };

  // Unlocks every connection this password opens, for this panel's surface.
  const unlockWith = async (password: string) => {
    // The project path lets the server resolve an environment-backed
    // connection against THIS project's .env / .env.local. The password is
    // empty for that flow; only sealed connections need it. For a remote project
    // the same path goes to the host's server, which validates it against its own
    // allowed roots and reads the host's .env.
    try {
      const res = await api.dbConnectUnlock(surface, password, undefined, ...unlockScope);
      setUnlockFailures(res.failed);
      // Apply the server's answer locally as well, so a failed refresh below
      // cannot leave the panel claiming the opposite of what the server did:
      // granted connections become unlocked, failed ones lose the flag, and
      // anything the attempt did not mention keeps its previous state (the
      // password-less flow MERGES, so a sealed connection already unlocked
      // stays unlocked and is never listed in `unlocked`).
      const grantedNames = new Set(res.unlocked);
      const failedNames = new Set(res.failed.map((f) => f.name));
      setConnections((prev) =>
        prev
          ? prev.map((c) => ({
              ...c,
              unlocked: !failedNames.has(c.name) && (c.unlocked || grantedNames.has(c.name)),
            }))
          : prev,
      );
    } finally {
      // A rejected attempt can still have changed the grant, and the panel
      // must not keep claiming a connection is locked when the server has
      // it (or vice versa). Keep the original unlock error if this fails.
      await refresh().catch((err: unknown) => {
        console.warn("db panel: refresh after unlock failed", dbCallErrorText(err, target));
      });
    }
    // No explicit loadTables: the [selected, unlocked] effect above reloads
    // when the connection becomes unlocked, and doing both sent two requests.
  };

  const unlockConnection = () =>
    withBusy("unlock", async () => {
      // The password is empty for an environment-backed connection (see unlockWith).
      await unlockWith(current?.fromEnv ? "" : unlockPassword);
      setUnlockPassword("");
    });

  const addConnection = () =>
    withBusy("add", async () => {
      const name = addName.trim();
      const password = addPassword;
      // A template URL is saved in the clear and needs no password; a literal
      // URL is sealed under it. The server enforces the same rule.
      const literal = !addIsTemplate;
      const tunnel = tunnelFromForm();
      // The env file field is shown only for a template URL. Its state survives a
      // switch to a literal URL, so it is gated here too: a literal save must not
      // carry a file the user can no longer see.
      const envFile = addIsTemplate ? addEnvFile.trim() || undefined : undefined;
      await api.dbConnectAdd(name, addUrl.trim(), password, target, tunnel, envFile);
      resetAddForm();
      // The connection set changed; a failure recorded for a name that was just
      // (re)added no longer describes the saved state.
      setUnlockFailures((prev) => prev.filter((f) => f.name !== name));
      await refresh();
      setSelected(name);
      // A literal URL was just sealed under this password, so it is unlocked
      // now. A template is not sealed: it loads through "Load from .env".
      if (literal) {
        // The save already committed and the form is cleared, so an unlock failure
        // must not read as a failed add: a retry would hit the duplicate-name error.
        try {
          await unlockWith(password);
        } catch (err: unknown) {
          console.warn("db panel: auto-unlock after add failed", name, dbCallErrorText(err, target));
          setPanelError(
            `Connection ${name} was saved, but unlocking it failed: ${dbCallErrorText(err, target)}. Unlock it manually with the master password.`,
          );
        }
      }
    });

  // Opens the edit form for a saved connection. The URL is never returned by the
  // server, so the URL field starts empty. Everything else is prefilled from the
  // connection, and the tunnel password is never returned, so it is re-entered.
  const startEdit = (conn: DBConnectConnection) => {
    resetAddForm();
    setPanelError(null);
    setTestOutcome(null);
    setEditingName(conn.name);
    setAddName(conn.name);
    setAddEnvFile(conn.envFile ?? "");
    const t = conn.tunnel;
    if (t) {
      setAddTunnelEnabled(true);
      setAddTunnelHost(t.host);
      setAddTunnelPort(t.port_env ?? (t.port !== undefined ? String(t.port) : ""));
      setAddTunnelRemoteHost(t.remote_host);
      setAddTunnelRemotePort(t.remote_port_env ?? (t.remote_port !== undefined ? String(t.remote_port) : ""));
      setAddTunnelIdentity(t.identity_file ?? "");
      setAddTunnelAuthMethod(t.auth_method);
    }
  };

  const cancelEdit = () => {
    setEditingName(null);
    resetAddForm();
  };

  // Saves the edit. The server drops the unlock grant, so the connection is shown
  // locked; it is not unlocked again here, unlike a fresh add.
  const saveEdit = (name: string) =>
    withBusy("update", async () => {
      const saved = connections?.find((c) => c.name === name);
      const envFile = addIsTemplate ? addEnvFile.trim() || undefined : undefined;
      await api.dbConnectUpdate(
        name,
        {
          url: addUrl.trim(),
          password: addPassword,
          tunnel: tunnelFromForm(saved?.tunnel),
          envFile,
        },
        target,
      );
      resetAddForm();
      setEditingName(null);
      setTestOutcome(null);
      setTables([]);
      setTablesHasMore(false);
      setResult(null);
      setActiveTable(null);
      setUnlockFailures((prev) => prev.filter((f) => f.name !== name));
      setConnections((prev) => (prev ? prev.map((c) => (c.name === name ? { ...c, unlocked: false } : c)) : prev));
      await refresh();
    });

  // Runs the connection test. Its result is shown inline, so a thrown refusal
  // (locked, unknown connection) is shown as its own server message here, and
  // never goes to the panel banner.
  const testConnection = async () => {
    if (!selected) return;
    setBusy("test");
    setTestOutcome(null);
    try {
      const res = await api.dbConnectTest(surface, selected, target);
      setTestOutcome(res.ok ? { ok: true, elapsedMs: res.elapsedMs } : { ok: false, error: res.error });
    } catch (err: unknown) {
      setTestOutcome({ ok: false, error: dbCallErrorText(err, target) });
    } finally {
      setBusy(null);
    }
  };

  const closeTable = () => {
    setActiveTable(null);
    setView("query");
  };

  const lockConnections = () =>
    withBusy("lock", async () => {
      await api.dbConnectLock(surface, target);
      setTables([]);
      setTablesHasMore(false);
      setResult(null);
      setUnlockFailures([]);
      setTestOutcome(null);
      setConnections((prev) => (prev ? prev.map((c) => ({ ...c, unlocked: false })) : prev));
      await refresh();
    });

  const removeConnection = (name: string) =>
    withBusy("remove", async () => {
      await api.dbConnectRemove(name, target);
      setConfirmRemove(null);
      setUnlockFailures((prev) => prev.filter((f) => f.name !== name));
      await refresh();
    });

  if (connections === null) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 p-4 text-xs text-muted-foreground">
        {panelError ? (
          <>
            <div
              role="alert"
              className="max-w-xl rounded-md border border-destructive/40 bg-destructive/10 p-2 text-xs text-destructive"
            >
              {panelError}
            </div>
            <Button size="sm" variant="outline" onClick={reload}>
              Retry
            </Button>
          </>
        ) : (
          <div className="flex items-center">
            <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" /> Loading connections…
          </div>
        )}
      </div>
    );
  }

  // Only one add form renders at a time: the first-run form when nothing is saved,
  // the "Add another connection" form otherwise. The first save fixes the master
  // password, so its confirmation must match; later saves are checked by the server.
  const firstSetup = connections.length === 0;
  const addPasswordMismatch = firstSetup && !addIsTemplate && addPassword !== addConfirm;
  const addTunnelFields: TunnelFormFields = {
    enabled: addTunnelEnabled,
    host: addTunnelHost,
    port: addTunnelPort,
    remoteHost: addTunnelRemoteHost,
    remotePort: addTunnelRemotePort,
    identity: addTunnelIdentity,
  };
  const addTunnelEnvConflict =
    tunnelEnvWithLiteralURL(addUrl, addTunnelFields) || tunnelEnvWithoutEnvFile(addUrl, addEnvFile, addTunnelFields);
  const addSaveDisabled =
    busy !== null ||
    !addName ||
    !addUrl ||
    (!addIsTemplate && !addPassword) ||
    addPasswordMismatch ||
    addTunnelEnvConflict;
  // An edit keeps every add rule, and the SSH password is never returned by the
  // server, so a password-auth tunnel must be typed again before it can be saved.
  const editTunnelPasswordMissing = addTunnelEnabled && addTunnelAuthMethod === "password" && addTunnelPassword === "";
  const editSaveDisabled = addSaveDisabled || editTunnelPasswordMissing;
  // The fields both the add forms and the edit form render. The form owns which
  // mode it is in (firstSetup, editing).
  const addFieldProps = {
    name: addName,
    url: addUrl,
    password: addPassword,
    confirmPassword: addConfirm,
    envFile: addEnvFile,
    envFilesTarget,
    tunnelEnabled: addTunnelEnabled,
    tunnelHost: addTunnelHost,
    tunnelPort: addTunnelPort,
    tunnelRemoteHost: addTunnelRemoteHost,
    tunnelRemotePort: addTunnelRemotePort,
    tunnelIdentity: addTunnelIdentity,
    tunnelAuthMethod: addTunnelAuthMethod,
    tunnelPassword: addTunnelPassword,
    onName: setAddName,
    onUrl: setAddUrl,
    onPassword: setAddPassword,
    onConfirmPassword: setAddConfirm,
    onEnvFile: setAddEnvFile,
    onTunnelEnabled: setAddTunnelEnabled,
    onTunnelHost: setAddTunnelHost,
    onTunnelPort: setAddTunnelPort,
    onTunnelRemoteHost: setAddTunnelRemoteHost,
    onTunnelRemotePort: setAddTunnelRemotePort,
    onTunnelIdentity: setAddTunnelIdentity,
    onTunnelAuthMethod: setAddTunnelAuthMethod,
    onTunnelPassword: setAddTunnelPassword,
  };

  return (
    <div
      className="flex h-full min-h-0 flex-col gap-3 overflow-auto p-4"
      data-project-path={projectPath}
      aria-busy={busy !== null}
    >
      <div className="flex flex-wrap items-center gap-2">
        <Database className="h-4 w-4" aria-hidden="true" />
        <h2 className="text-sm font-semibold">PostgreSQL</h2>
        <div className="ml-auto flex items-center gap-2">
          {connections.length > 0 && (
            <Select value={selected ?? undefined} onValueChange={setSelected}>
              <SelectTrigger aria-label="Connection" className="h-8 w-48 text-xs">
                <SelectValue placeholder="Choose a connection" />
              </SelectTrigger>
              <SelectContent>
                {connections.map((c) => (
                  <SelectItem key={c.name} value={c.name} className="text-xs">
                    {c.name}
                    {c.unlocked ? " (unlocked)" : ""}
                    {c.fromEnv ? " (env)" : ""}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
          <DBPanelCloseMenu onClose={onClose} />
        </div>
      </div>

      {panelError && (
        <div role="alert" className="rounded-md border border-destructive/40 bg-destructive/10 p-2 text-xs text-destructive">
          {panelError}
        </div>
      )}

      {unlockFailures.length > 0 && (
        <div
          role="status"
          className="rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs text-amber-600"
        >
          <div className="font-medium">Some connections could not be unlocked:</div>
          <ul className="mt-1 list-disc space-y-0.5 pl-4">
            {unlockFailures.map((f) => (
              <li key={f.name}>
                <span className="font-mono">{f.name}</span>: {f.error}
              </li>
            ))}
          </ul>
        </div>
      )}

      {connections.length === 0 && (
        <form
          className="max-w-xl space-y-3 rounded-lg border border-border bg-card p-4"
          onSubmit={(e) => {
            e.preventDefault();
            void addConnection();
          }}
        >
          <h3 className="text-sm font-medium">Add a PostgreSQL connection</h3>
          <AddFields {...addFieldProps} firstSetup={true} editing={false} />
          <Button type="submit" size="sm" disabled={addSaveDisabled}>
            Save connection
          </Button>
        </form>
      )}

      {current && (
        <div className="flex items-center gap-2 text-xs">
          <span className="font-medium">{current.name}</span>
          {current.fromEnv && (
            <span
              className="rounded border border-border px-1 py-0.5 font-mono text-[10px] text-muted-foreground"
              title="The connection URL is read from this project's .env / .env.local when loaded — no stored secret. A project connection never reads the server's environment; a global one reads it first."
            >
              env
            </span>
          )}
          <div className="ml-auto flex items-center gap-2">
            {unlocked && (
              <Button
                size="sm"
                variant="outline"
                className="h-7"
                disabled={busy !== null}
                aria-busy={busy === "test"}
                onClick={() => void testConnection()}
              >
                {busy === "test" ? <Loader2 className="mr-1 h-3 w-3 animate-spin" /> : <PlugZap className="mr-1 h-3 w-3" />}
                Test
              </Button>
            )}
            {unlocked && (
              <Button size="sm" variant="outline" className="h-7" disabled={busy !== null} onClick={() => void lockConnections()}>
                <Lock className="mr-1 h-3 w-3" /> Lock
              </Button>
            )}
            <Button
              size="sm"
              variant="outline"
              className="h-7"
              disabled={busy !== null || editingName !== null}
              onClick={() => startEdit(current)}
            >
              <Pencil className="mr-1 h-3 w-3" /> Edit
            </Button>
            {confirmRemove === current.name ? (
              <Button size="sm" variant="destructive" className="h-7" disabled={busy !== null} onClick={() => void removeConnection(current.name)}>
                Confirm remove
              </Button>
            ) : (
              <Button
                size="sm"
                variant="ghost"
                className="h-7"
                aria-label="Remove connection"
                disabled={busy !== null}
                onClick={() => setConfirmRemove(current.name)}
              >
                <Trash2 className="h-3 w-3" />
              </Button>
            )}
          </div>
        </div>
      )}

      {unlocked && testOutcome?.ok === true && (
        <p role="status" className="text-xs text-emerald-600">
          {`Connected in ${testOutcome.elapsedMs} ms`}
        </p>
      )}
      {unlocked && testOutcome?.ok === false && (
        <div role="alert" className="rounded-md border border-destructive/40 bg-destructive/10 p-2 text-xs text-destructive">
          {testOutcome.error}
        </div>
      )}

      {current && editingName === current.name && (
        <form
          className="max-w-xl space-y-3 rounded-lg border border-border bg-card p-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (!editSaveDisabled) void saveEdit(current.name);
          }}
        >
          <h3 className="text-sm font-medium">Edit {current.name}</h3>
          <AddFields {...addFieldProps} firstSetup={false} editing={true} />
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" disabled={editSaveDisabled} aria-busy={busy === "update"}>
              Save changes
            </Button>
            <Button type="button" size="sm" variant="outline" disabled={busy !== null} onClick={cancelEdit}>
              Cancel
            </Button>
          </div>
        </form>
      )}

      {/* Hidden while an edit is open: the edit form above replaces the unlock card. */}
      {connections.length > 0 && current && !unlocked && editingName === null && (
        <div className="max-w-xl space-y-3 rounded-lg border border-border bg-card p-4">
          {current.fromEnv ? (
            <>
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <Database className="h-3.5 w-3.5" aria-hidden="true" /> {current.name} reads its URL from the
                project&apos;s <code className="font-mono">{current.envFile ?? ".env + .env.local"}</code>
              </div>
              <form
                className="flex items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  void unlockConnection();
                }}
              >
                <Button type="submit" size="sm" disabled={busy !== null} aria-busy={busy === "unlock"}>
                  {busy === "unlock" ? (
                    <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Unlock className="mr-1 h-3.5 w-3.5" />
                  )}
                  Load from .env
                </Button>
              </form>
              <p className="text-[11px] text-muted-foreground">
                No password needed — nothing is stored or encrypted. The URL is read from{" "}
                <code className="font-mono">.env</code> / <code className="font-mono">.env.local</code> in the
                project root when you load it. A project connection never reads the server&apos;s environment; a
                global one reads it first.
              </p>
            </>
          ) : (
            <>
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <Lock className="h-3.5 w-3.5" aria-hidden="true" /> {current.name} is locked
              </div>
              {/* Outside the label: it must not become part of the field's accessible name. */}
              <p className="text-[11px] text-muted-foreground">
                The URL is encrypted and never shown again. Enter your master password to connect.
              </p>
              <form
                className="flex items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  void unlockConnection();
                }}
              >
                <label className="flex-1 space-y-1 text-xs font-medium text-muted-foreground">
                  Master password
                  <Input
                    type="password"
                    autoComplete="off"
                    value={unlockPassword}
                    onChange={(e) => setUnlockPassword(e.target.value)}
                    className="h-8 text-xs"
                  />
                </label>
                <Button
                  type="submit"
                  size="sm"
                  disabled={busy !== null || !unlockPassword}
                  aria-busy={busy === "unlock"}
                >
                  <Unlock className="mr-1 h-3.5 w-3.5" /> Unlock &amp; connect
                </Button>
              </form>
            </>
          )}
          <details className="text-xs text-muted-foreground">
            <summary className="cursor-pointer">Add another connection</summary>
            <form
              className="mt-2 space-y-2"
              onSubmit={(e) => {
                e.preventDefault();
                void addConnection();
              }}
            >
              <AddFields {...addFieldProps} firstSetup={false} editing={false} />
              <Button type="submit" size="sm" variant="outline" disabled={addSaveDisabled}>
                Save connection
              </Button>
            </form>
          </details>
        </div>
      )}

      {current && unlocked && (
        <div ref={setPaneEl} className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-md border border-border">
          <div className="flex shrink-0 items-center gap-1 border-b border-border px-2 py-1">
            <button
              type="button"
              onClick={tablePane.toggleCollapsed}
              aria-label={tablePane.collapsed ? "Show table list" : "Hide table list"}
              aria-expanded={!tablePane.collapsed}
              title={tablePane.collapsed ? "Show table list" : "Hide table list"}
              className="mr-1 rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
            >
              {tablePane.collapsed ? <PanelLeft className="h-3.5 w-3.5" /> : <PanelLeftClose className="h-3.5 w-3.5" />}
            </button>
            <span className="text-xs text-muted-foreground">Data &amp; query</span>
          </div>

          <div className={cn("flex min-h-0 min-w-0 flex-1", stacked && "flex-col")}>
            {/* Table list: width is drag-resizable and persisted; collapsing sets it to zero.
                Stacked, it takes the full width with a capped height instead. */}
            <div
              data-testid="dbconnect-table-pane"
              data-layout={stacked ? "stacked" : "side"}
              className={cn(
                "flex shrink-0 flex-col overflow-hidden transition-[width] duration-100",
                stacked ? (tablePane.collapsed ? "h-0" : "max-h-40 w-full border-b border-border") : "border-r border-border",
              )}
              style={stacked ? undefined : { width: tablePane.collapsed ? 0 : listWidth }}
            >
              <div className="border-b border-border px-2 py-1 text-[11px] font-semibold text-muted-foreground">Tables</div>
              <ul className="min-h-0 flex-1 overflow-auto p-1 text-xs" aria-label="Tables">
                {tables.length === 0 && <li className="p-2 text-muted-foreground">No tables in public schema.</li>}
                {tables.map((t) => (
                  <li key={t}>
                    <button
                      type="button"
                      onClick={() => openTable(t)}
                      className="w-full truncate rounded px-2 py-1 text-left font-mono hover:bg-muted"
                    >
                      {t}
                    </button>
                  </li>
                ))}
              </ul>
              {tablesHasMore && (
                <div className="shrink-0 p-1">
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-7 w-full text-xs"
                    disabled={busy !== null}
                    onClick={() =>
                      void withBusy("tables", () => loadTables(current.name, tables.length))
                    }
                  >
                    Load more tables
                  </Button>
                </div>
              )}
            </div>

            {!tablePane.collapsed && !stacked && (
              <div
                ref={tablePane.handleRef}
                role="separator"
                aria-orientation="vertical"
                aria-label="Resize table list"
                title="Drag to resize · double-click to reset"
                onPointerDown={tablePane.onPointerDown}
                onDoubleClick={tablePane.resetToDefault}
                className="w-1 shrink-0 cursor-col-resize touch-none bg-border hover:bg-accent active:bg-accent"
              />
            )}

            <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-2 p-2">
              {activeTable && (
                <div className="flex items-center gap-2 text-xs">
                  <div role="tablist" aria-label="View" className="flex min-w-0 items-center gap-1 text-xs">
                    {(["data", "query"] as const).map((v) => (
                      <button
                        key={v}
                        type="button"
                        role="tab"
                        aria-selected={view === v}
                        onClick={() => setView(v)}
                        className={cn(
                          "rounded px-2 py-0.5 capitalize",
                          view === v ? "bg-muted font-medium" : "text-muted-foreground hover:bg-muted/50",
                        )}
                      >
                        {v}
                      </button>
                    ))}
                    <span className="ml-2 truncate font-mono text-muted-foreground">{activeTable}</span>
                  </div>
                  <Button size="sm" variant="ghost" className="ml-auto h-7" aria-label="Close table" onClick={closeTable}>
                    <X className="mr-1 h-3 w-3" /> Close
                  </Button>
                </div>
              )}
              {activeTable && view === "data" ? (
                <DBTableBrowser
                  key={activeTable}
                  surface={surface}
                  connection={current.name}
                  table={activeTable}
                  target={target}
                />
              ) : (
              <>
              <textarea
                aria-label="SQL"
                value={sql}
                onChange={(e) => setSql(e.target.value)}
                onKeyDown={(e) => {
                  if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                    e.preventDefault();
                    void run(sql, false);
                  }
                }}
                placeholder="SELECT …  (Cmd/Ctrl+Enter runs)"
                rows={4}
                className="w-full resize-y rounded-md border border-border bg-background px-3 py-2 font-mono text-xs focus:outline-none focus:ring-2 focus:ring-ring/30"
              />
              <div className="flex items-center gap-2">
                <Button size="sm" disabled={busy !== null || !sql.trim()} onClick={() => void run(sql, false)}>
                  {busy === "run" ? <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" /> : <Play className="mr-1 h-3.5 w-3.5" />}
                  Run
                </Button>
                {result?.truncated && (
                  <span className="text-[11px] text-muted-foreground">Showing the first 1000 rows.</span>
                )}
              </div>
              {notice && <div className="text-xs text-muted-foreground">{notice}</div>}
              {queryError && (
                <pre className="whitespace-pre-wrap rounded-md bg-destructive/10 p-2 font-mono text-xs text-destructive">
                  {queryError}
                </pre>
              )}
              {result && (
                <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-md border border-border">
                  <ResultGrid
                    result={toResultSet(result.columns, result.rows, result.truncated)}
                    testId="dbconnect-result"
                  />
                </div>
              )}
              </>
              )}
            </div>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={pendingWrite !== null}
        title="Run this write?"
        message={
          <div className="space-y-2">
            <pre className="whitespace-pre-wrap font-mono text-[11px]">{pendingWrite}</pre>
            <p>
              This commits to the database as soon as it runs. PostgreSQL has no undo here, so the change cannot be reverted from ocode.
            </p>
          </div>
        }
        confirmLabel="Run and commit"
        busy={busy === "run"}
        onCancel={() => setPendingWrite(null)}
        onConfirm={() => {
          if (pendingWrite !== null) void run(pendingWrite, true);
        }}
      />
    </div>
  );
}

// Closes the panel in two steps: the icon opens a menu, and its item arms a
// confirmation. A single stray click never closes the panel.
function DBPanelCloseMenu({ onClose }: { onClose: () => void }) {
  const [open, setOpen] = useState(false);
  const [armed, setArmed] = useState(false);
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setArmed(false);
      }}
    >
      <PopoverTrigger asChild>
        <Button size="sm" variant="ghost" className="h-8 w-8 p-0" aria-label="DB panel menu">
          <X className="h-4 w-4" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-40 p-1">
        <Button
          size="sm"
          variant={armed ? "default" : "ghost"}
          className="h-7 w-full justify-start text-xs"
          onClick={() => (armed ? onClose() : setArmed(true))}
        >
          {armed ? "Confirm close" : "Close panel"}
        </Button>
      </PopoverContent>
    </Popover>
  );
}

// Radix Select rejects an empty item value, so the default option carries a
// sentinel that maps back to "" (the server's default: .env + .env.local).
const DEFAULT_ENV_FILE_VALUE = "__default_env_files__";
const DEFAULT_ENV_FILE_LABEL = "Default (.env + .env.local)";

// The env file picker for a template URL. It lists the project's env files from
// the server on mount. A failed load is shown inline; there is deliberately no
// fallback to a free-text field, because a typed name the server does not have
// would be saved as-is.
function EnvFileSelect({
  value,
  onChange,
  target,
}: {
  value: string;
  onChange: (v: string) => void;
  target: DBConnectTarget | undefined;
}) {
  const host = target?.host;
  const projectPath = target?.projectPath;
  const hasProject = Boolean(projectPath);
  const [files, setFiles] = useState<string[]>([]);
  const [loadError, setLoadError] = useState<string | null>(null);

  useEffect(() => {
    if (!projectPath) {
      setFiles([]);
      setLoadError(null);
      return;
    }
    let cancelled = false;
    setLoadError(null);
    api
      .dbConnectEnvFiles({ host, projectPath })
      .then((list) => {
        if (!cancelled) setFiles(list);
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setFiles([]);
          setLoadError(dbCallErrorText(err, { host, projectPath }));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [host, projectPath]);

  // A stored name the project no longer lists stays visible, so the picker never
  // shows a blank value for a selection the user made earlier.
  const options = value && !files.includes(value) ? [...files, value] : files;

  return (
    <div className="space-y-1">
      <span className="block text-xs font-medium text-muted-foreground">Env file (optional)</span>
      <Select
        value={value === "" ? DEFAULT_ENV_FILE_VALUE : value}
        onValueChange={(v) => onChange(v === DEFAULT_ENV_FILE_VALUE ? "" : v)}
        disabled={!hasProject}
      >
        <SelectTrigger aria-label="Env file (optional)" className="h-8 font-mono text-xs">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={DEFAULT_ENV_FILE_VALUE} className="text-xs">
            {DEFAULT_ENV_FILE_LABEL}
          </SelectItem>
          {options.map((file) => (
            <SelectItem key={file} value={file} className="font-mono text-xs">
              {file}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {!hasProject && (
        <p className="text-[11px] text-muted-foreground">Open a project to pick an env file</p>
      )}
      {loadError && (
        <p className="text-[11px] text-destructive">Could not load env files: {loadError}</p>
      )}
    </div>
  );
}

function AddFields({
  name,
  url,
  password,
  confirmPassword,
  envFile,
  envFilesTarget,
  firstSetup,
  editing,
  tunnelEnabled,
  tunnelHost,
  tunnelPort,
  tunnelRemoteHost,
  tunnelRemotePort,
  tunnelIdentity,
  tunnelAuthMethod,
  tunnelPassword,
  onName,
  onUrl,
  onPassword,
  onConfirmPassword,
  onEnvFile,
  onTunnelEnabled,
  onTunnelHost,
  onTunnelPort,
  onTunnelRemoteHost,
  onTunnelRemotePort,
  onTunnelIdentity,
  onTunnelAuthMethod,
  onTunnelPassword,
}: {
  name: string;
  url: string;
  password: string;
  confirmPassword: string;
  envFile: string;
  /** Where the env file list is read from: the project, and its host if remote. */
  envFilesTarget: DBConnectTarget | undefined;
  firstSetup: boolean;
  /** Edit mode: the name is fixed, and the URL is re-entered. The env file may change. */
  editing: boolean;
  tunnelEnabled: boolean;
  tunnelHost: string;
  tunnelPort: string;
  tunnelRemoteHost: string;
  tunnelRemotePort: string;
  tunnelIdentity: string;
  tunnelAuthMethod: "key" | "password" | "auto";
  tunnelPassword: string;
  onName: (v: string) => void;
  onUrl: (v: string) => void;
  onPassword: (v: string) => void;
  onConfirmPassword: (v: string) => void;
  onEnvFile: (v: string) => void;
  onTunnelEnabled: (v: boolean) => void;
  onTunnelHost: (v: string) => void;
  onTunnelPort: (v: string) => void;
  onTunnelRemoteHost: (v: string) => void;
  onTunnelRemotePort: (v: string) => void;
  onTunnelIdentity: (v: string) => void;
  onTunnelAuthMethod: (v: "key" | "password" | "auto") => void;
  onTunnelPassword: (v: string) => void;
}) {
  // A URL that references an environment variable is not a secret, so the
  // password field is neither required nor meaningful for it.
  const template = isEnvTemplate(url.trim());
  // The first literal save creates the master password, so it is typed twice.
  const creating = firstSetup && !template;
  const tunnelFields: TunnelFormFields = {
    enabled: tunnelEnabled,
    host: tunnelHost,
    port: tunnelPort,
    remoteHost: tunnelRemoteHost,
    remotePort: tunnelRemotePort,
    identity: tunnelIdentity,
  };
  const tunnelEnvConflict = tunnelEnvWithLiteralURL(url, tunnelFields);
  const tunnelNeedsEnvFile = tunnelEnvWithoutEnvFile(url, envFile, tunnelFields);
  return (
    <div className="space-y-2">
      <label className="block space-y-1 text-xs font-medium text-muted-foreground">
        Name
        <Input
          value={name}
          readOnly={editing}
          onChange={(e) => onName(e.target.value)}
          className="h-8 text-xs"
        />
      </label>
      <div className="space-y-1">
        <label className="block text-xs font-medium text-muted-foreground">
          Connection URL
          <Input
            type={template ? "text" : "password"}
            autoComplete="off"
            placeholder={"postgres://user:pass@host:5432/db  or  ${DATABASE_URL}"}
            data-1p-ignore="true"
            data-lpignore="true"
            value={url}
            onChange={(e) => onUrl(e.target.value)}
            className="h-8 font-mono text-xs"
          />
        </label>
        {/* The hints sit OUTSIDE the label: text inside a label becomes part
            of the input's accessible name, and the field's name must stay
            "Connection URL". */}
        {editing && (
          <p className="text-[11px] text-muted-foreground">Enter the URL again. The saved URL is never shown.</p>
        )}
        <p className="text-[11px] text-muted-foreground">
          Use <code className="font-mono">{"${DATABASE_URL}"}</code> to read the URL from the
          project&apos;s <code className="font-mono">.env</code> /{" "}
          <code className="font-mono">.env.local</code>. Connections saved to the project read only the
          project&apos;s env files, never the server environment. Global connections read the server
          environment first unless an env file is selected. No password is needed for that, and the password must
          itself be a{" "}
          <code className="font-mono">{"${VAR}"}</code> reference — a literal password is refused
          because a template is stored unencrypted.
        </p>
      </div>
      {/* An edit shows the saved env file even when the URL is re-typed as a literal,
          so a connection that has one never silently loses the picker. */}
      {(template || (editing && envFile !== "")) && (
        <EnvFileSelect value={envFile} onChange={onEnvFile} target={envFilesTarget} />
      )}
      {template && tunnelNeedsEnvFile && (
        <p className="text-[11px] text-destructive">{TUNNEL_ENV_NEEDS_ENV_FILE_MESSAGE}</p>
      )}
      {template && (
        <p className="text-[11px] text-muted-foreground">
          Select one file instead of the defaults, for example <code className="font-mono">.env.staging</code>.
          That file is authoritative: its values
          win over the server environment, and a missing key stays unset.
        </p>
      )}
      <div className="space-y-1">
        <label className="block text-xs font-medium text-muted-foreground">
          {template
            ? "Master password (not needed for an environment URL)"
            : creating
              ? "Create master password"
              : "Master password (must match the one you created first)"}
          <Input
            type="password"
            autoComplete={creating ? "new-password" : "off"}
            value={password}
            onChange={(e) => onPassword(e.target.value)}
            disabled={template}
            className="h-8 text-xs"
          />
        </label>
        {creating && (
          <label className="block space-y-1 text-xs font-medium text-muted-foreground">
            Confirm master password
            <Input
              type="password"
              autoComplete="new-password"
              value={confirmPassword}
              onChange={(e) => onConfirmPassword(e.target.value)}
              className="h-8 text-xs"
            />
          </label>
        )}
        <p className="text-[11px] text-muted-foreground">
          {template
            ? "Nothing is stored or encrypted: the value is read from the project's .env files when the connection is loaded."
            : creating
              ? "Choose a new password now. It is not an existing account password. You will enter it each time you connect, and it cannot be recovered if forgotten."
              : "Required for a literal URL: it seals the value that is saved."}
        </p>
      </div>
      <div className="space-y-2 rounded-md border border-border p-2">
        <label className="flex items-center gap-2 text-xs font-medium text-muted-foreground">
          <input type="checkbox" checked={tunnelEnabled} onChange={(e) => onTunnelEnabled(e.target.checked)} />
          Use SSH tunnel
        </label>
        {tunnelEnabled && (
          <div className="space-y-2">
            <label className="block space-y-1 text-xs font-medium text-muted-foreground">
              SSH host
              <Input value={tunnelHost} onChange={(e) => onTunnelHost(e.target.value)} className="h-8 text-xs" />
            </label>
            <label className="block space-y-1 text-xs font-medium text-muted-foreground">
              SSH port (optional)
              <Input value={tunnelPort} onChange={(e) => onTunnelPort(e.target.value)} className="h-8 text-xs" />
            </label>
            <label className="block space-y-1 text-xs font-medium text-muted-foreground">
              Remote DB host
              <Input value={tunnelRemoteHost} onChange={(e) => onTunnelRemoteHost(e.target.value)} className="h-8 text-xs" />
            </label>
            <label className="block space-y-1 text-xs font-medium text-muted-foreground">
              Remote DB port
              <Input value={tunnelRemotePort} onChange={(e) => onTunnelRemotePort(e.target.value)} className="h-8 text-xs" />
            </label>
            <label className="block space-y-1 text-xs font-medium text-muted-foreground">
              Identity file (optional)
              <Input value={tunnelIdentity} onChange={(e) => onTunnelIdentity(e.target.value)} className="h-8 text-xs" />
            </label>
            <label className="block space-y-1 text-xs font-medium text-muted-foreground">
              Auth method
              <select value={tunnelAuthMethod} onChange={(e) => onTunnelAuthMethod(e.target.value as any)} className="h-8 w-full rounded-md border border-border bg-background px-2 text-xs">
                <option value="key">Key / agent</option>
                <option value="password">Password</option>
                <option value="auto">Auto</option>
              </select>
            </label>
            {tunnelAuthMethod === "password" && (
              <label className="block space-y-1 text-xs font-medium text-muted-foreground">
                {editing ? "SSH password (re-enter: the saved one is never shown)" : "SSH password"}
                <Input type="password" value={tunnelPassword} onChange={(e) => onTunnelPassword(e.target.value)} className="h-8 text-xs" />
              </label>
            )}
            {tunnelEnvConflict && (
              <p className="text-[11px] text-destructive">{TUNNEL_ENV_LITERAL_URL_MESSAGE}</p>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
