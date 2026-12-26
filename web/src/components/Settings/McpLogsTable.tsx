import type { MCPLogEntry } from "../../api/types";
import { Badge } from "../ui/badge";

const HEADERS = [
  "Time (local)",
  "Direction / transport",
  "Peer",
  "Method",
  "Tool",
  "Status",
  "Duration",
  "Detail",
  "Error",
];

// A blank field reads as "none" rather than an empty cell.
const orDash = (value: string) => (value ? value : "—");

function formatTime(ts: string): string {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleString();
}

function StatusBadge({ status }: { status: MCPLogEntry["status"] }) {
  if (status === "error") return <Badge variant="destructive">error</Badge>;
  if (status === "refused") {
    return (
      <Badge variant="secondary" className="text-amber-400">
        refused
      </Badge>
    );
  }
  if (status === "ok") {
    return (
      <Badge variant="outline" className="text-emerald-400">
        ok
      </Badge>
    );
  }
  return <Badge variant="outline">{status}</Badge>;
}

/** Renders entries in the order given: the server already returns newest first. */
export default function McpLogsTable({ entries }: { entries: MCPLogEntry[] }) {
  return (
    <div className="overflow-x-auto rounded-md border border-border">
      <table className="w-full text-left text-xs">
        <thead className="bg-muted/50 text-muted-foreground">
          <tr>
            {HEADERS.map((h) => (
              <th key={h} className="px-2 py-1.5 font-medium whitespace-nowrap">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {entries.map((e) => (
            <tr key={e.id} className="border-t border-border align-top">
              <td className="px-2 py-1.5 whitespace-nowrap">{formatTime(e.ts)}</td>
              <td className="px-2 py-1.5 whitespace-nowrap">{`${e.direction} / ${e.transport}`}</td>
              <td className="px-2 py-1.5 font-mono">{orDash(e.peer)}</td>
              <td className="px-2 py-1.5 font-mono">{orDash(e.method)}</td>
              <td className="px-2 py-1.5 font-mono">{orDash(e.tool)}</td>
              <td className="px-2 py-1.5">
                <StatusBadge status={e.status} />
              </td>
              <td className="px-2 py-1.5 whitespace-nowrap">{`${e.duration_ms} ms`}</td>
              <td className="px-2 py-1.5">
                <div className="max-w-[10rem] truncate" title={e.detail || undefined}>
                  {orDash(e.detail)}
                </div>
              </td>
              <td className="px-2 py-1.5 text-red-400">
                <div className="max-w-[10rem] truncate" title={e.error || undefined}>
                  {orDash(e.error)}
                </div>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
