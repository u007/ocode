import { useCallback, useEffect, useRef, useState } from "react";
import { Download } from "lucide-react";
import { api } from "../../api/client";
import { providerLabel } from "../../lib/cloudProviderLabel";
import { saveResponseAsFile } from "../../lib/saveBlob";
import { Button } from "../ui/button";

interface CloudEntry {
  id: string;
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
}

interface HubConnection {
  provider: string;
  connection_id: string;
  root_path?: string;
  expires_at?: string;
}

interface LocalConnector {
  id: string;
  provider: string;
}

/**
 * One connector in the tree. A hub row (kakiit) is scoped to the active
 * project: its token is registered in that project's manager, so every call
 * for it must name the project. A local row lives in the default manager and
 * never gets a project.
 */
interface CloudRow {
  id: string;
  provider: string;
  hub: boolean;
}

/** What a file click hands the editor. `project` is set only for hub rows. */
export interface CloudOpenTarget {
  connectorId: string;
  path: string;
  project?: string;
  host?: string;
}

interface CloudFileTreeProps {
  onOpenFile?: (target: CloudOpenTarget) => void;
  projectPath?: string;
  projectHost?: string;
}

const HUB_UNREACHABLE = "Kakiit is unreachable, showing local connections only.";

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function listOf<T>(value: unknown, key: string): T[] {
  if (Array.isArray(value)) return value as T[];
  const nested = (value as Record<string, unknown> | null | undefined)?.[key];
  return Array.isArray(nested) ? (nested as T[]) : [];
}

export default function CloudFileTree({ onOpenFile, projectPath, projectHost }: CloudFileTreeProps) {
  const [rows, setRows] = useState<CloudRow[]>([]);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [children, setChildren] = useState<Record<string, CloudEntry[]>>({});
  const [loading, setLoading] = useState<Record<string, boolean>>({});
  const [error, setError] = useState<string | null>(null);
  // Bumped on every project/host change. A response from an older scope is
  // compared against this and dropped, so it cannot repopulate the new tree.
  const generation = useRef(0);

  const hubProject = (row: CloudRow): string | undefined => (row.hub ? projectPath : undefined);

  const loadConnectors = useCallback(
    async (gen: number) => {
      const [hubResult, localResult] = await Promise.allSettled([
        projectPath ? api.listHubCloudConnections(projectPath, projectHost) : Promise.resolve([]),
        api.listCloudConnectors(projectHost),
      ]);
      if (gen !== generation.current) return;

      const messages: string[] = [];
      let hub: HubConnection[] = [];
      if (hubResult.status === "fulfilled") {
        hub = listOf<HubConnection>(hubResult.value, "connections");
      } else {
        console.error("cloud connectors: hub connections failed to load", hubResult.reason);
        messages.push(HUB_UNREACHABLE);
      }
      let local: LocalConnector[] = [];
      if (localResult.status === "fulfilled") {
        local = listOf<LocalConnector>(localResult.value, "connectors");
      } else {
        console.error("cloud connectors: local connectors failed to load", localResult.reason);
        messages.push(`Could not load cloud connectors: ${errorMessage(localResult.reason)}`);
      }

      // A hub connection and a local connector can share an id; list it once,
      // as the hub row (its token is the one that works for this project).
      const hubIDs = new Set(hub.map((h) => h.connection_id));
      setRows([
        ...hub.map((h) => ({ id: h.connection_id, provider: h.provider, hub: true })),
        ...local
          .filter((l) => !hubIDs.has(l.id))
          .map((l) => ({ id: l.id, provider: l.provider, hub: false })),
      ]);
      setError(messages.length > 0 ? messages.join(" ") : null);
    },
    [projectPath, projectHost],
  );

  // Connector state belongs to one project and host: drop it and reload on change.
  useEffect(() => {
    generation.current += 1;
    setRows([]);
    setExpanded({});
    setChildren({});
    setLoading({});
    setError(null);
    void loadConnectors(generation.current);
  }, [loadConnectors]);

  const reportError = (what: string, err: unknown) => {
    console.error(`cloud files: ${what} failed`, err);
    setError(`${what} failed: ${errorMessage(err)}`);
  };

  const loadChildren = async (row: CloudRow, path: string) => {
    const key = `${row.id}::${path}`;
    const gen = generation.current;
    setLoading((l) => ({ ...l, [key]: true }));
    try {
      const res: any = await api.browseCloudConnector(row.id, path, projectHost, hubProject(row));
      if (gen !== generation.current) return;
      setChildren((c) => ({ ...c, [key]: Array.isArray(res) ? res : (res?.entries ?? []) }));
    } catch (err) {
      if (gen !== generation.current) return;
      reportError(`Opening ${providerLabel(row.provider)}${path ? ` / ${path}` : ""}`, err);
      // Collapse so the next click retries: no children are cached for this key.
      setExpanded((e) => ({ ...e, [key]: false }));
    } finally {
      if (gen === generation.current) setLoading((l) => ({ ...l, [key]: false }));
    }
  };

  const handleUpload = async (row: CloudRow, dirPath: string, file: File) => {
    try {
      const target = dirPath ? `${dirPath}/${file.name}` : file.name;
      await api.uploadCloudConnector(row.id, target, file, projectHost, hubProject(row));
      await loadChildren(row, dirPath);
    } catch (err) {
      reportError(`Upload of ${file.name}`, err);
    }
  };

  const handleDelete = async (row: CloudRow, path: string) => {
    if (!confirm(`Delete ${path}?`)) return;
    try {
      await api.deleteCloudConnector(row.id, path, projectHost, hubProject(row));
      const parent = path.includes("/") ? path.substring(0, path.lastIndexOf("/")) : "";
      await loadChildren(row, parent);
    } catch (err) {
      reportError(`Delete of ${path}`, err);
    }
  };

  const handleDownload = async (row: CloudRow, entry: CloudEntry) => {
    try {
      const res = await api.downloadCloudConnector(row.id, entry.path, projectHost, hubProject(row));
      await saveResponseAsFile(res, entry.name);
    } catch (err) {
      reportError(`Download of ${entry.name}`, err);
    }
  };

  const openFile = async (row: CloudRow, entry: CloudEntry) => {
    try {
      onOpenFile?.({ connectorId: row.id, path: entry.path, project: hubProject(row), host: projectHost });
    } catch (err) {
      reportError(`Opening ${entry.name}`, err);
    }
  };

  const toggle = (row: CloudRow, path: string) => {
    const key = `${row.id}::${path}`;
    const next = !expanded[key];
    setExpanded((e) => ({ ...e, [key]: next }));
    if (next && !children[key]) {
      void loadChildren(row, path);
    }
  };

  const renderEntries = (row: CloudRow, path: string, depth: number): any[] => {
    const key = `${row.id}::${path}`;
    const list = children[key] || [];
    return list.map((e) => {
      const childKey = `${row.id}::${e.path}`;
      const isExpanded = !!expanded[childKey];
      return (
        <div key={e.path} style={{ paddingLeft: depth * 12 }}>
          <div
            className="flex items-center gap-1 cursor-pointer hover:bg-accent/40 rounded px-1 py-0.5 text-sm group"
            onClick={() => {
              if (e.is_dir) toggle(row, e.path);
              else void openFile(row, e);
            }}
          >
            <span>{e.is_dir ? (isExpanded ? "📂" : "📁") : "📄"}</span>
            <span className="truncate flex-1">{e.name}</span>
            {e.is_dir && (
              <label
                className="opacity-0 group-hover:opacity-100 text-blue-500 text-xs px-1 cursor-pointer"
                onClick={(ev) => ev.stopPropagation()}
                title="Upload"
              >
                ↑
                <input
                  type="file"
                  className="hidden"
                  onChange={(ev) => {
                    const f = ev.target.files?.[0];
                    if (f) void handleUpload(row, e.path, f);
                    ev.target.value = "";
                  }}
                />
              </label>
            )}
            {!e.is_dir && (
              <Button
                size="sm"
                variant="ghost"
                aria-label={`Download ${e.name}`}
                title="Download"
                className="h-5 px-1 opacity-0 group-hover:opacity-100"
                onClick={(ev) => {
                  ev.stopPropagation();
                  void handleDownload(row, e);
                }}
              >
                <Download className="h-3 w-3" aria-hidden="true" />
              </Button>
            )}
            {!e.is_dir && (
              <button
                className="opacity-0 group-hover:opacity-100 text-red-500 text-xs px-1"
                onClick={(ev) => {
                  ev.stopPropagation();
                  void handleDelete(row, e.path);
                }}
                title="Delete"
              >
                ✕
              </button>
            )}
          </div>
          {e.is_dir && isExpanded && (
            <div>
              {loading[childKey] ? (
                <div style={{ paddingLeft: (depth + 1) * 12 }} className="text-xs text-gray-400">Loading…</div>
              ) : (
                renderEntries(row, e.path, depth + 1)
              )}
            </div>
          )}
        </div>
      );
    });
  };

  if (rows.length === 0 && !error) return null;

  return (
    <div className="border-t mt-2 pt-2">
      <div className="text-xs font-semibold text-gray-500 px-2 mb-1">Cloud Storage</div>
      {error && (
        <div role="alert" className="flex items-center gap-2 px-2 py-1 text-xs text-destructive">
          <span className="flex-1">{error}</span>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              setError(null);
              void loadConnectors(generation.current);
            }}
          >
            Retry
          </Button>
        </div>
      )}
      {rows.map((row) => {
        const rootKey = `${row.id}::`;
        const isExpanded = !!expanded[rootKey];
        return (
          <div key={row.id}>
            <div
              className="flex items-center gap-1 cursor-pointer hover:bg-accent/40 rounded px-2 py-0.5 text-sm font-medium"
              onClick={() => toggle(row, "")}
            >
              <span>{isExpanded ? "📂" : "📁"}</span>
              <span className="truncate flex-1">{row.hub ? providerLabel(row.provider) : row.id}</span>
              <span className="text-xs text-gray-400 ml-1">{row.hub ? "(kakiit)" : `(${row.provider})`}</span>
              <label
                className="text-blue-500 text-xs px-1 cursor-pointer"
                onClick={(ev) => ev.stopPropagation()}
                title="Upload to root"
              >
                ↑
                <input
                  type="file"
                  className="hidden"
                  onChange={(ev) => {
                    const f = ev.target.files?.[0];
                    if (f) void handleUpload(row, "", f);
                    ev.target.value = "";
                  }}
                />
              </label>
            </div>
            {isExpanded && (
              <div>
                {loading[rootKey] ? (
                  <div className="text-xs text-gray-400 px-4">Loading…</div>
                ) : (
                  renderEntries(row, "", 1)
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
