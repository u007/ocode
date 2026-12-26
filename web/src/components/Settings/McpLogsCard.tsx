import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { api } from "../../api/client";
import type { MCPLogsPage } from "../../api/types";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { Loader2, RefreshCw } from "lucide-react";
import McpLogRetention from "./McpLogRetention";
import McpLogsTable from "./McpLogsTable";

const PAGE_SIZE = 50;

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/** MCP traffic log: searchable, paginated, newest first. Readable with MCP access off. */
export default function McpLogsCard() {
  const [draftQuery, setDraftQuery] = useState("");
  // The applied search. Only submitting the search changes it.
  const [query, setQuery] = useState("");
  const [offset, setOffset] = useState(0);
  const [refreshTick, setRefreshTick] = useState(0);
  const [page, setPage] = useState<MCPLogsPage | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  // Only the newest request may write state, so a slow older page cannot win.
  const requestSeq = useRef(0);

  useEffect(() => {
    const seq = ++requestSeq.current;
    const run = async () => {
      setLoading(true);
      setError(null);
      try {
        const res = await api.getMCPLogs(query, PAGE_SIZE, offset);
        if (seq !== requestSeq.current) return;
        // Rows were pruned past this page (retention lowered): jump to the last page that has rows.
        if (res.entries.length === 0 && res.total > 0 && offset > 0) {
          setOffset(Math.floor((res.total - 1) / PAGE_SIZE) * PAGE_SIZE);
          return;
        }
        setPage(res);
      } catch (err) {
        if (seq !== requestSeq.current) return;
        console.error("load MCP logs failed", err);
        setPage(null);
        setError(errorMessage(err));
      } finally {
        if (seq === requestSeq.current) setLoading(false);
      }
    };
    void run();
  }, [query, offset, refreshTick]);

  const search = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setQuery(draftQuery.trim());
    setOffset(0);
  };

  // The label and paging come from the loaded page, not the requested offset,
  // so they change together with the rows.
  const shown = page?.entries.length ?? 0;
  const total = page?.total ?? 0;
  const pageOffset = page?.offset ?? 0;
  const hasPrev = pageOffset > 0;
  const hasNext = pageOffset + PAGE_SIZE < total;

  let body: ReactNode;
  if (error) {
    body = <div className="text-xs text-red-400">{error}</div>;
  } else if (!page) {
    body = loading ? (
      <div className="flex items-center justify-center py-6">
        <Loader2 className="w-4 h-4 text-muted-foreground animate-spin" />
      </div>
    ) : null;
  } else if (page.entries.length === 0) {
    body = <div className="text-xs text-muted-foreground">No MCP activity in the retention window</div>;
  } else {
    body = <McpLogsTable entries={page.entries} />;
  }

  return (
    <div className="rounded-md border border-border p-3 space-y-3">
      <div className="flex items-center justify-between gap-3">
        <span className="text-xs font-medium text-foreground">MCP logs</span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 text-xs"
          onClick={() => setRefreshTick((t) => t + 1)}
          disabled={loading}
        >
          <RefreshCw className={`w-3 h-3 mr-1 ${loading ? "animate-spin" : ""}`} />
          Refresh
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        Requests in and out over MCP. Arguments and results are not shown.
      </p>
      <form onSubmit={search} className="flex items-center gap-2">
        <Input
          type="search"
          aria-label="Search MCP logs"
          placeholder="Search method, tool, peer, detail…"
          value={draftQuery}
          onChange={(e) => setDraftQuery(e.target.value)}
          className="h-8 text-xs"
        />
        <Button type="submit" size="sm" className="h-8 text-xs shrink-0">
          Search
        </Button>
      </form>
      {body}
      {page && total > 0 && (
        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <span>{`Showing ${shown ? pageOffset + 1 : 0}-${pageOffset + shown} of ${total}`}</span>
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="outline"
              className="h-7 text-xs"
              disabled={!hasPrev || loading}
              onClick={() => setOffset(Math.max(0, pageOffset - PAGE_SIZE))}
            >
              Previous
            </Button>
            <Button
              size="sm"
              variant="outline"
              className="h-7 text-xs"
              disabled={!hasNext || loading}
              onClick={() => setOffset(pageOffset + PAGE_SIZE)}
            >
              Next
            </Button>
          </div>
        </div>
      )}
      <McpLogRetention />
    </div>
  );
}
