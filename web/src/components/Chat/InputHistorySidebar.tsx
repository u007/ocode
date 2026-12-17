/**
 * InputHistorySidebar — a right-edge rail of the user's own submitted chat
 * inputs, revealed as a floating list on hover. Clicking a row scrolls the
 * transcript to that input's message.
 *
 * Design (matches the requested pill-at-mid-right look):
 * - A narrow tick column is always visible, semi-transparent (opacity-40)
 *   until the mouse is over it or it has focus, then fully opaque. The rail
 *   itself is a focusable button so keyboard users can open the list too.
 * - Hovering/focusing opens a floating list to the LEFT of the rail. Each row
 *   is one line (full text in the title tooltip), clickable, capped height
 *   with its own scroll. The hidden list is `invisible pointer-events-none`
 *   so it cannot block text selection, links, or clicks beside the rail; it
 *   becomes `visible` on hover/focus (opacity and pointer events reverse too).
 * - Ticks are capped so long sessions cannot overflow the messages window
 *   (every input still appears in the list). Ticks carry `aria-hidden` since
 *   the rail button carries the accessible name.
 * - The rail is an absolute sibling of the transcript scroll container (placed
 *   by ChatPanel at `right-4`), so it never covers the native scrollbar, which
 *   paints at the scroll container's extreme right edge.
 *
 * Purely presentational: the parent (ChatPanel) decides which inputs to show
 * (filtered from `messages` with `isRecentUserInput`) and how to jump
 * (via the virtualizer, by `renderEntries` position / `originalIndex`).
 *
 * Scope: this covers only loaded transcript messages. Inputs from pages not yet
 * fetched (Alt+↑/↓'s server indices / prefix loading) are not shown here.
 */

interface Item {
  /** The typed input text. */
  input: string;
  /** Index of the matching user message inside the transcript `messages` array. */
  messageIndex: number;
}

interface Props {
  /** Oldest → newest, already filtered to real typed input. */
  items: Item[];
  /** Scroll the transcript to the matching message index. */
  onJump: (messageIndex: number) => void;
}

/** Most ticks to draw on the rail. The full list is always rendered, so capping
 *  ticks only limits the rail's visual height, not what can be jumped to. */
export const MAX_RAIL_TICKS = 6;

/** Newlines would make one input render as several rows and grow the band. */
function oneLine(text: string): string {
  return text.replace(/\s+/g, " ").trim();
}

export default function InputHistorySidebar({ items, onJump }: Props) {
  if (items.length === 0) return null;
  const latest = items.length - 1; // newest / current input sits last (oldest → newest)
  const railTicks = items.slice(-MAX_RAIL_TICKS);

  return (
    <div className="group relative inline-block">
      {/* Always-visible tick column: semi-transparent until hovered or focused. */}
      <button
        type="button"
        className="flex flex-col gap-1 items-center px-1.5 py-2 rounded-l-full border border-border/60 bg-card/60 opacity-40 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:ring-2 focus-visible:ring-ring transition-opacity duration-200"
        aria-label="Show input history"
      >
        {railTicks.map((_, i) => {
          const itemIndex = items.length - railTicks.length + i;
          const isLatest = itemIndex === latest;
          return (
            <span
              key={i}
              className={`w-5 h-1 rounded-full transition-all ${isLatest ? "bg-foreground" : "bg-muted-foreground"}`}
              title={isLatest ? "Current input" : `Earlier input (${itemIndex + 1})`}
              aria-hidden="true"
            />
          );
        })}
      </button>

      {/* Floating list to the LEFT of the rail, shown on hover/focus. No header gap:
          rail and list share the same `group` ancestor so hovering either keeps
          it open, and `right-full` leaves no gap between them. Hidden by default
          (`invisible pointer-events-none opacity-0`) so it cannot take clicks or
          block selection beside the rail; revealed on hover/focus. */}
      <div
        className="absolute right-full top-1/2 -translate-y-1/2 z-20 max-h-[45vh] overflow-y-auto pr-2 invisible pointer-events-none opacity-0 transition-all duration-200 group-hover:visible group-hover:opacity-100 group-hover:pointer-events-auto group-focus-within:visible group-focus-within:opacity-100 group-focus-within:pointer-events-auto"
      >
        <ul className="max-w-[320px] w-max flex flex-col gap-1 rounded-lg border border-border bg-card/95 p-1.5 shadow-lg ring-1 ring-black/5">
          {items.map(({ input, messageIndex }) => {
            const short = oneLine(input);
            return (
              <li key={messageIndex}>
                <button
                  type="button"
                  onClick={(e) => { onJump(messageIndex); e.currentTarget.blur(); }}
                  className="flex items-center gap-1.5 w-full min-w-0 px-2 py-1.5 rounded-md text-left text-xs text-foreground/90 hover:bg-accent/40 transition-colors"
                  title={input}
                >
                  <span className="shrink-0 h-3 w-3 opacity-60">↪</span>
                  <span className="truncate">{short}</span>
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}
