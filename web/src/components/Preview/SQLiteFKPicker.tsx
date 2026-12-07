import { useEffect, useRef, useState } from "react";
import { Loader2 } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "../ui/dialog";
import type { DBFKOptions } from "../../api/client";

/** Parent rows per picker page. */
export const FK_PICKER_PAGE = 50;

/** Search is applied this long after the last keystroke. */
const SEARCH_DEBOUNCE_MS = 300;

const BTN = "rounded border border-border px-2 py-0.5 text-xs hover:bg-muted disabled:opacity-50";
const INPUT = "w-full rounded border border-border bg-transparent px-2 py-1 font-mono text-xs";

/**
 * Lists the parent rows a foreign-key column can reference, with search and
 * paging. Search and paging are server-side, so the list is exact at any size.
 * Mounted only while open: each opening starts from an empty search on page 1.
 */
export function ForeignKeyPickerDialog({
  column,
  load,
  onCancel,
  onPick,
}: {
  /** The child column whose value the picked row supplies. */
  column: string;
  load: (column: string, query: string, offset: number, limit: number) => Promise<DBFKOptions>;
  onCancel: () => void;
  onPick: (key: string) => void;
}) {
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [offset, setOffset] = useState(0);
  const [data, setData] = useState<DBFKOptions | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // The query the last debounce applied. Starts empty so mounting does not
  // count as a search and does not reset the page.
  const appliedQuery = useRef("");

  // A changed search restarts at the first page. The timer resets on every
  // keystroke, so only a pause in typing reaches the server. A debounce that
  // lands on the query already applied leaves the page where it is.
  useEffect(() => {
    const t = setTimeout(() => {
      const next = draft.trim();
      if (next === appliedQuery.current) return;
      appliedQuery.current = next;
      setQuery(next);
      setOffset(0);
    }, SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(t);
  }, [draft]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    load(column, query, offset, FK_PICKER_PAGE)
      .then((res) => {
        if (!cancelled) setData(res);
      })
      .catch((e: unknown) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [load, column, query, offset]);

  const shownFrom = data && data.total > 0 ? offset + 1 : 0;
  const shownTo = data ? offset + data.rows.length : 0;
  const hasPrev = offset > 0;
  const hasNext = data ? offset + data.rows.length < data.total : false;

  return (
    <Dialog open onOpenChange={(o) => !o && onCancel()}>
      <DialogContent className="max-w-lg" data-testid="sqlite-fk-picker">
        <DialogHeader>
          <DialogTitle className="text-sm">Choose {column}</DialogTitle>
          <DialogDescription className="text-xs">
            Pick a row to store its key in {column}.
          </DialogDescription>
        </DialogHeader>
        <input
          autoFocus
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="Search"
          aria-label="Search parent rows"
          data-testid="fk-picker-search"
          className={INPUT}
        />
        <div className="max-h-[50vh] min-h-[6rem] overflow-auto" data-testid="fk-picker-list">
          {error ? (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          ) : null}
          {data ? (
            <table className="w-full border-collapse text-left text-xs">
              <thead className="sticky top-0 bg-muted/80">
                <tr>
                  <th className="border-b border-border px-2 py-1 font-semibold">{data.key_column}</th>
                  {data.label_column ? (
                    <th className="border-b border-border px-2 py-1 font-semibold">{data.label_column}</th>
                  ) : null}
                </tr>
              </thead>
              <tbody>
                {data.rows.map((row) => (
                  <tr key={row.key} className="odd:bg-muted/20">
                    <td className="px-2 py-1">
                      <button
                        type="button"
                        onClick={() => onPick(row.key)}
                        data-testid="fk-picker-row"
                        className="font-mono hover:underline"
                      >
                        {row.key}
                      </button>
                    </td>
                    {data.label_column ? <td className="px-2 py-1">{row.label ?? "NULL"}</td> : null}
                  </tr>
                ))}
              </tbody>
            </table>
          ) : null}
          {data && data.rows.length === 0 && !loading ? (
            <p className="p-2 text-xs text-muted-foreground">No matching rows.</p>
          ) : null}
          {loading ? (
            <div className="flex items-center gap-1 p-2 text-xs text-muted-foreground">
              <Loader2 className="h-3 w-3 animate-spin" /> Loading…
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <span className="mr-auto text-[11px] text-muted-foreground" data-testid="fk-picker-range">
            {data ? `${shownFrom}–${shownTo} of ${data.total}` : ""}
          </span>
          <button
            type="button"
            onClick={() => setOffset((o) => Math.max(0, o - FK_PICKER_PAGE))}
            disabled={!hasPrev || loading}
            className={BTN}
          >
            Previous
          </button>
          <button
            type="button"
            onClick={() => setOffset((o) => o + FK_PICKER_PAGE)}
            disabled={!hasNext || loading}
            className={BTN}
          >
            Next
          </button>
          <button type="button" onClick={onCancel} className={BTN}>
            Cancel
          </button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
