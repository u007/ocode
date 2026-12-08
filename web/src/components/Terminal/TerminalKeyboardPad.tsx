import { useEffect, useState } from "react";
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ChevronDown, ChevronUp } from "lucide-react";
import { softKeySequence } from "./terminalSoftKeyboard";
import { quickActionIconComponent } from "../../lib/quickActions";
import type { QuickActionChip } from "../../api/types";

/** One shortcut exposed by the terminal's on-screen key bar.
 *
 *  Clicking an item feeds its byte sequence to the pty through `term.input(..., true)` —
 *  the same typed-input path a hardware key uses — so the shell sees exactly what a
 *  real keyboard would send (arrows as CSI sequences in normal or application-cursor
 *  mode, ^C as \x03, Esc as \x1b).
 */
type Shortcut = {
  /** Stable test id suffix; explicit because labels like `|` make poor ids. */
  id: string;
  /** Key name for the escape-sequence table (nav keys); null for literal bytes. */
  keyName: string | null;
  /** Literal bytes written to the pty when `keyName` is null. */
  bytes: string;
  /** Accessible name / visible text for the item. */
  label: string;
  /** On-screen icon; null means render the `label` as text instead. */
  icon: React.ElementType | null;
  /** Toggles the sticky Ctrl modifier instead of sending anything. */
  modifier?: boolean;
};

const CTRL_SHORTCUTS: Shortcut[] = [
  { id: "esc", keyName: null, bytes: "\x1b", label: "Esc", icon: null },
  { id: "tab", keyName: null, bytes: "\t", label: "Tab", icon: null },
  { id: "ctrl", keyName: null, bytes: "", label: "Ctrl", icon: null, modifier: true },
  { id: "c-c", keyName: null, bytes: "\x03", label: "^C", icon: null },
  { id: "c-d", keyName: null, bytes: "\x04", label: "^D", icon: null },
  { id: "c-z", keyName: null, bytes: "\x1a", label: "^Z", icon: null },
  { id: "c-l", keyName: null, bytes: "\x0c", label: "^L", icon: null },
  { id: "c-r", keyName: null, bytes: "\x12", label: "^R", icon: null },
  { id: "c-a", keyName: null, bytes: "\x01", label: "^A", icon: null },
];

const ARROW_SHORTCUTS: Shortcut[] = [
  { id: "left", keyName: "ArrowLeft", bytes: "", label: "Arrow left", icon: ArrowLeft },
  { id: "up", keyName: "ArrowUp", bytes: "", label: "Arrow up", icon: ArrowUp },
  { id: "down", keyName: "ArrowDown", bytes: "", label: "Arrow down", icon: ArrowDown },
  { id: "right", keyName: "ArrowRight", bytes: "", label: "Arrow right", icon: ArrowRight },
];

const NAV_SHORTCUTS: Shortcut[] = [
  { id: "home", keyName: "Home", bytes: "", label: "Home", icon: null },
  { id: "end", keyName: "End", bytes: "", label: "End", icon: null },
  { id: "pgup", keyName: "PageUp", bytes: "", label: "PgUp", icon: null },
  { id: "pgdn", keyName: "PageDown", bytes: "", label: "PgDn", icon: null },
  { id: "delete", keyName: "Delete", bytes: "", label: "Del", icon: null },
  { id: "pipe", keyName: null, bytes: "|", label: "|", icon: null },
  { id: "tilde", keyName: null, bytes: "~", label: "~", icon: null },
  { id: "slash", keyName: null, bytes: "/", label: "/", icon: null },
  { id: "dash", keyName: null, bytes: "-", label: "-", icon: null },
];

const COLLAPSED_KEY = "ocode.terminal.keybar.collapsed";

function loadCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSED_KEY) === "1";
  } catch (err) {
    console.error("terminal: failed to read key bar state", err);
    return false;
  }
}

function saveCollapsed(collapsed: boolean): void {
  try {
    localStorage.setItem(COLLAPSED_KEY, collapsed ? "1" : "0");
  } catch (err) {
    console.error("terminal: failed to persist key bar state", err);
  }
}

interface TerminalKeyboardPadProps {
  /** Getter for the live terminal instance; null until ghostty-web has attached. */
  getTerm: () => { input: (data: string, typed: boolean) => void; getMode: (id: number, defaultValue?: boolean) => boolean } | null;
  /** True once the terminal shell is attached and input is accepted (`shellReady`). */
  enabled: boolean;
  inputGuard: { noteInput: () => void };
  /** Sticky Ctrl: armed means the NEXT typed character is sent as a control byte. */
  ctrlArmed: boolean;
  onToggleCtrl: () => void;
  /** Composer quick-action chips; a tap types the chip's message into the shell line, never Enter. */
  quickActions: readonly QuickActionChip[];
  /** Keeps the bar expanded while true (a voice recording must stay stoppable). */
  pinOpen: boolean;
  /** Trailing actions pinned to the right of the last row (the voice mic). */
  children?: React.ReactNode;
}

/** On-screen key bar docked under the web terminal.
 *
 *  Keys a phone soft keyboard cannot send (arrows, ^C, Esc, `|`) are always
 *  visible instead of hidden behind a floating button: the bar is the last row
 *  of the terminal panel, so it never covers output and never steals the soft
 *  keyboard's height. It is always ONE row: the keys scroll sideways on a
 *  narrow phone, and the bar collapses to a slim handle (remembered per browser).
 *
 *  Pointer/mousedown is cancelled on every key so tapping keeps focus in the
 *  terminal and the mobile keyboard stays open.
 */
export function TerminalKeyboardPad({ getTerm, enabled, inputGuard, ctrlArmed, onToggleCtrl, quickActions, pinOpen, children }: TerminalKeyboardPadProps) {
  const [collapsed, setCollapsed] = useState(loadCollapsed);
  const open = !collapsed || pinOpen;
  // However the keys region gets hidden (collapse, or a voice pin releasing),
  // the Ctrl key goes with it. Disarm, or the user's next typed character
  // silently goes out as a control byte. Only fires while armed, so the
  // toggle's own state update ends the loop.
  useEffect(() => {
    if (!open && ctrlArmed) onToggleCtrl();
  }, [open, ctrlArmed, onToggleCtrl]);
  const toggleCollapsed = () => {
    const next = !collapsed;
    saveCollapsed(next);
    setCollapsed(next);
  };
  const ToggleIcon = open ? ChevronDown : ChevronUp;

  const typeText = (text: string) => {
    const term = getTerm();
    if (!term) return;
    inputGuard.noteInput();
    term.input(text, true);
  };

  const send = (item: Shortcut) => {
    if (!enabled) return;
    if (item.modifier) {
      onToggleCtrl();
      return;
    }
    if (item.keyName !== null) {
      const term = getTerm();
      if (!term) return;
      inputGuard.noteInput();
      const seq = softKeySequence(item.keyName, term.getMode(1, false));
      if (seq !== null) term.input(seq, true);
    } else {
      typeText(item.bytes);
    }
  };

  const renderQuickAction = (chip: QuickActionChip) => {
    const Icon = quickActionIconComponent(chip.icon);
    return (
      <button
        key={`quick-${chip.id}`}
        type="button"
        aria-label={chip.label}
        data-testid={`terminal-quick-action-${chip.id}`}
        disabled={!enabled}
        onPointerDown={(e) => e.preventDefault()}
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => {
          if (enabled) typeText(chip.message);
        }}
        title={chip.message}
        className="flex h-8 shrink-0 items-center gap-1 rounded-md border border-border bg-card px-2 text-xs leading-none text-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50"
      >
        <Icon className="h-3.5 w-3.5" aria-hidden="true" />
        <span>{chip.label}</span>
      </button>
    );
  };

  const renderKey = (item: Shortcut) => {
    const Icon = item.icon;
    const armed = item.modifier === true && ctrlArmed;
    return (
      <button
        key={item.id}
        type="button"
        aria-label={item.label}
        aria-pressed={item.modifier ? ctrlArmed : undefined}
        data-testid={`terminal-keyboard-${item.id}`}
        disabled={!enabled}
        onPointerDown={(e) => e.preventDefault()}
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => send(item)}
        title={item.label}
        className={`flex h-8 min-w-[1.75rem] shrink-0 items-center justify-center rounded-md border px-1 font-mono text-[10px] leading-none transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 ${
          armed
            ? "border-primary bg-primary text-primary-foreground"
            : "border-border bg-card text-foreground hover:bg-accent hover:text-accent-foreground"
        }`}
      >
        {Icon ? (
          <Icon className="h-4 w-4" aria-hidden="true" />
        ) : (
          <span>{item.label}</span>
        )}
      </button>
    );
  };

  return (
    <div
      data-testid="terminal-keyboard-pad"
      data-terminal-chrome=""
      role="toolbar"
      aria-label="Terminal keys"
      className={`relative flex shrink-0 items-center gap-1 border-t border-border bg-card ${open ? "px-1.5 py-1" : ""}`}
      // The bar sits inside the panel root, whose context menu is the terminal's.
      onContextMenu={(e) => e.stopPropagation()}
    >
      <button
        type="button"
        aria-label={open ? "Hide terminal keys" : "Show terminal keys"}
        aria-expanded={open}
        data-testid="terminal-keyboard-toggle"
        disabled={pinOpen}
        onPointerDown={(e) => e.preventDefault()}
        onMouseDown={(e) => e.preventDefault()}
        onClick={toggleCollapsed}
        className={`flex items-center justify-center text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 ${
          open ? "h-8 w-6 shrink-0 rounded-md" : "h-5 min-w-0 flex-1"
        }`}
      >
        <ToggleIcon className="h-4 w-4" aria-hidden="true" />
      </button>
      {/* The scroll region excludes `children`: its overflow would clip the voice status bubble. */}
      {open && (
        <div data-testid="terminal-keyboard-keys" className="scrollbar-hide flex min-w-0 flex-1 touch-pan-x items-center gap-1 overflow-x-auto overscroll-x-contain">
          {CTRL_SHORTCUTS.map(renderKey)}
          {ARROW_SHORTCUTS.map(renderKey)}
          {NAV_SHORTCUTS.map(renderKey)}
          {quickActions.map(renderQuickAction)}
        </div>
      )}
      {/* Outside the keys region so the voice mic stays reachable while the bar is collapsed. */}
      {children}
    </div>
  );
}
