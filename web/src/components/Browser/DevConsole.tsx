import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Check, Copy, Crosshair, RotateCw, X } from "lucide-react";
import {
  isLocalRequestId,
  type ConsoleEvent,
  type DomInspectState,
  type NetworkEvent,
  type ResponseBody,
} from "../../lib/browserStore";
import { copyTextToClipboard } from "../../lib/clipboard";
import { findNode, selectorFor, serializeNode } from "../../lib/domInspector";
import { DomTree } from "./DomTree";

export interface DevConsoleProps {
  consoleEvents: ConsoleEvent[];
  networkEvents: NetworkEvent[];
  responseBodies: Record<string, ResponseBody>;
  perfMetrics: Record<string, number>;
  /** Live-collection state (server-authoritative via `perfState`). */
  perfRecording: boolean;
  /** False on non-CDP surfaces (local proxy): the toggle is disabled. */
  perfAvailable: boolean;
  onClearConsole: () => void;
  /** Run JavaScript in the page from the console prompt; the caller echoes it. */
  onEvaluate?: (expression: string) => void;
  onClearNetwork: () => void;
  onClearPerformance: () => void;
  onTogglePerfRecording: () => void;
  onRequestBody: (requestId: string) => void;
  /** DOM inspector state for the active surface (absent until the page is inspected). */
  dom?: DomInspectState | null;
  onSelectNode?: (id: string | null) => void;
  onHoverNode?: (id: string | null) => void;
  onSetPick?: (on: boolean) => void;
  onRefreshDom?: () => void;
}

const levelColor: Record<string, string> = {
  error: "text-red-400",
  warn: "text-yellow-400",
  info: "text-sky-400",
  log: "text-neutral-200",
  debug: "text-neutral-400",
};

const levelBadge: Record<string, string> = {
  error: "Error",
  warn: "Warning",
  info: "Info",
  log: "",
  debug: "Debug",
};

/** Every level the capture paths can emit, in DevTools filter order. */
const CONSOLE_LEVELS = ["error", "warn", "info", "log", "debug"] as const;
type ConsoleLevel = (typeof CONSOLE_LEVELS)[number];

const levelToggleLabel: Record<ConsoleLevel, string> = {
  error: "Errors",
  warn: "Warnings",
  info: "Info",
  log: "Logs",
  debug: "Debug",
};

const DEFAULT_ENABLED_LEVELS: ReadonlySet<ConsoleLevel> = new Set(CONSOLE_LEVELS);

const DEFAULT_HEIGHT = 240;
const MIN_HEIGHT = 80;
const MAX_HEIGHT_RATIO = 0.6;
const COPY_FLASH_MS = 1500;
/** Distance from the tail (CSS px) still counted as "at the bottom". */
const STICK_THRESHOLD_PX = 8;
const CONSOLE_HISTORY_CAP = 200;
const CONSOLE_INPUT_MAX_ROWS = 6;

type CopyState = "idle" | "copied" | "failed";

/** Tab order is fixed: console, network, dom, performance. */
type DevTab = "console" | "network" | "dom" | "performance";

const TAB_LABELS: Record<DevTab, string> = {
  console: "Console",
  network: "Network",
  dom: "DOM",
  performance: "Performance",
};

function statusClass(status: number): string {
  if (status >= 500) return "text-red-400";
  if (status >= 400) return "text-orange-400";
  if (status >= 300) return "text-yellow-400";
  if (status >= 200) return "text-green-400";
  return "text-neutral-400";
}

function formatSize(bytes: number | undefined): string {
  if (bytes == null || bytes <= 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatDuration(ms: number): string {
  if (ms < 1) return "<1ms";
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(2)}s`;
}

/** Human-readable labels for common performance metrics. */
const perfLabels: Record<string, string> = {
  "Nodes": "DOM Nodes",
  "JSEventListeners": "JS Event Listeners",
  "Documents": "Documents",
  "Frames": "Frames",
  "JSMemoryUsed": "JS Memory Used",
  "Memory": "Heap Size",
  "LayoutCount": "Layout Count",
  "RecalcStyleCount": "Style Recalc Count",
  "LayoutDuration": "Layout Duration",
  "RecalcStyleDuration": "Style Recalc Duration",
  "ScriptDuration": "Script Duration",
  "TaskDuration": "Task Duration",
  "JSHeapUsedSize": "JS Heap Used",
  "JSHeapTotalSize": "JS Heap Total",
};

function formatPerfValue(key: string, value: number): string {
  if (key.includes("Duration")) return `${(value * 1000).toFixed(1)}ms`;
  if (key.includes("Size") || key === "Memory") return formatSize(value);
  if (Number.isInteger(value)) return value.toLocaleString();
  return value.toFixed(2);
}

/** Plain-text lines for the rows the active tab shows (filtered, in display order). */
function tabCopyLines(
  tab: DevTab,
  consoleRows: ConsoleEvent[],
  netRows: NetworkEvent[],
  perfRows: [string, number][],
): string[] {
  // The DOM tab has its own per-node copy actions in the toolbar.
  if (tab === "dom") return [];
  if (tab === "console") return consoleRows.map((e) => `${e.level.toUpperCase()} ${e.text}`);
  if (tab === "network") {
    return netRows.map((e) =>
      [e.status || "—", e.method, e.url, e.blocked ? "blocked" : "", formatDuration(e.durationMs), formatSize(e.size)]
        .filter(Boolean)
        .join(" "),
    );
  }
  return perfRows.map(([key, value]) => `${perfLabels[key] ?? key}: ${formatPerfValue(key, value)}`);
}

export function DevConsole(props: DevConsoleProps) {
  const [tab, setTab] = useState<DevTab>("console");
  const [filter, setFilter] = useState("");
  const [enabledLevels, setEnabledLevels] = useState<ReadonlySet<ConsoleLevel>>(DEFAULT_ENABLED_LEVELS);
  const toggleLevel = useCallback((level: ConsoleLevel) => {
    setEnabledLevels((prev) => {
      const next = new Set(prev);
      if (next.has(level)) next.delete(level);
      else next.add(level);
      return next;
    });
  }, []);
  const [open, setOpen] = useState(false);
  const selectTab = (t: DevTab) => {
    setTab(t);
    setOpen(true);
  };
  const [height, setHeight] = useState(DEFAULT_HEIGHT);
  const [expandedRow, setExpandedRow] = useState<string | null>(null);
  const [bodyTab, setBodyTab] = useState<"headers" | "body">("headers");
  const dragRef = useRef<{ startY: number; startHeight: number } | null>(null);
  const [copyState, setCopyState] = useState<CopyState>("idle");
  const [domCopy, setDomCopy] = useState<{ which: "selector" | "html"; state: CopyState } | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);
  // True while the output view follows the tail. Any real upward scroll clears
  // it; returning to (or landing on) the bottom re-arms it.
  const stickRef = useRef(true);
  const [input, setInput] = useState("");
  const inputRef = useRef<HTMLTextAreaElement | null>(null);
  const [history, setHistory] = useState<string[]>([]);
  const historyIndexRef = useRef<number | null>(null);
  const draftRef = useRef("");
  const caretToEndRef = useRef(false);

  const dom = props.dom;
  const domReady = dom?.status === "ready" && !!dom.root;
  const selectedId = dom?.selectedId ?? null;
  const selectedNode = useMemo(
    () => (dom?.root && selectedId ? findNode(dom.root, selectedId) : null),
    [dom?.root, selectedId],
  );
  const selectedSelector = useMemo(
    () => (dom?.root && selectedId ? selectorFor(dom.root, selectedId) : null),
    [dom?.root, selectedId],
  );
  const selectedHtml = useMemo(() => (selectedNode ? serializeNode(selectedNode) : null), [selectedNode]);

  // A DOM inspection started from the page (context menu "Inspect element",
  // annotation) must be visible: open the console on the DOM tab when a fetch
  // begins or a node becomes selected. Only the transition fires, so a user
  // who then switches tab or collapses the console is left alone. The refs
  // start at the mount values, so mounting onto an existing selection does not
  // force the console open.
  const prevDomLoad = useRef({ status: dom?.status ?? null, gen: dom?.gen ?? null });
  const prevSelectedId = useRef(selectedId);
  useEffect(() => {
    const prev = prevDomLoad.current;
    const startedLoading = dom?.status === "loading" && (prev.status !== "loading" || prev.gen !== (dom?.gen ?? null));
    const selectedNow = selectedId !== null && selectedId !== prevSelectedId.current;
    prevDomLoad.current = { status: dom?.status ?? null, gen: dom?.gen ?? null };
    prevSelectedId.current = selectedId;
    if (startedLoading || selectedNow) selectTab("dom");
  }, [dom?.status, dom?.gen, selectedId, selectTab]);

  const consoleRows = useMemo(
    () =>
      props.consoleEvents.filter(
        (e) =>
          // A level outside the closed set (ConsoleEvent.level is a plain
          // string) stays visible rather than vanishing under the toggles;
          // the text filter still applies to it.
          (!(e.level in levelToggleLabel) || enabledLevels.has(e.level as ConsoleLevel)) &&
          e.text.toLowerCase().includes(filter.toLowerCase()),
      ),
    [props.consoleEvents, filter, enabledLevels],
  );
  const netRows = useMemo(
    () => props.networkEvents.filter((e) => e.url.toLowerCase().includes(filter.toLowerCase())),
    [props.networkEvents, filter],
  );
  const perfRows = useMemo(
    () => Object.entries(props.perfMetrics).sort(([a], [b]) => a.localeCompare(b)),
    [props.perfMetrics],
  );
  const copyLines = useMemo(
    () => tabCopyLines(tab, consoleRows, netRows, perfRows),
    [tab, consoleRows, netRows, perfRows],
  );

  const pinToBottom = useCallback(() => {
    const el = contentRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, []);

  const onContentScroll = useCallback(() => {
    const el = contentRef.current;
    if (!el) return;
    stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight <= STICK_THRESHOLD_PX;
  }, []);

  // An upward wheel is intent the `scroll` event reports a frame late. Reading
  // it here keeps a burst of network rows from pinning the view back down in
  // that gap (the same reason ChatPanel gates its pins on wheel intent).
  const onContentWheel = useCallback((e: React.WheelEvent) => {
    const el = contentRef.current;
    if (!el || e.deltaY >= 0) return;
    // Only a gesture that can actually move THIS scroller means "left the
    // tail". A short list has no overflow, so no `scroll` event would follow to
    // re-arm the follow once output grows — the reader never left the bottom.
    if (el.scrollHeight > el.clientHeight) stickRef.current = false;
  }, []);

  // The DOM tab is a tree, not a log: it keeps its own scroll and its own
  // scroll-into-view for the selected node. Only the output tabs follow.
  const followsTail = tab !== "dom";

  // A tab switch or a fresh open starts at the newest output. The DOM tree is
  // the exception: it starts at its root (its selected node is scrolled into
  // view by DomTree itself).
  useLayoutEffect(() => {
    stickRef.current = true;
    const el = contentRef.current;
    if (el) el.scrollTop = followsTail ? el.scrollHeight : 0;
  }, [tab, open, followsTail]);

  // Follow new output, but never yank a reader who scrolled away from the tail.
  useLayoutEffect(() => {
    if (followsTail && stickRef.current) pinToBottom();
  }, [followsTail, props.consoleEvents, props.networkEvents, props.perfMetrics, height, pinToBottom]);

  useEffect(() => {
    if (copyState === "idle") return;
    const timer = window.setTimeout(() => setCopyState("idle"), COPY_FLASH_MS);
    return () => window.clearTimeout(timer);
  }, [copyState]);

  useEffect(() => {
    if (!domCopy) return;
    const timer = window.setTimeout(() => setDomCopy(null), COPY_FLASH_MS);
    return () => window.clearTimeout(timer);
  }, [domCopy]);

  // History recall replaces the value programmatically: put the caret at the
  // end where the user was editing, not where the previous value left it.
  useLayoutEffect(() => {
    const el = inputRef.current;
    if (!el || !caretToEndRef.current) return;
    caretToEndRef.current = false;
    el.setSelectionRange(el.value.length, el.value.length);
  }, [input]);

  const onCopy = () => {
    void copyTextToClipboard(copyLines.join("\n")).then((ok) => setCopyState(ok ? "copied" : "failed"));
  };

  const copyDom = (which: "selector" | "html", text: string | null) => {
    if (!text) return;
    void copyTextToClipboard(text).then((ok) => setDomCopy({ which, state: ok ? "copied" : "failed" }));
  };

  const onDragStart = useCallback((e: React.PointerEvent) => {
    e.preventDefault();
    const container = containerRef.current;
    const maxHeight = container ? Math.floor(container.parentElement!.clientHeight * MAX_HEIGHT_RATIO) : 600;
    dragRef.current = { startY: e.clientY, startHeight: height };
    const onMove = (ev: PointerEvent) => {
      if (!dragRef.current) return;
      const delta = dragRef.current.startY - ev.clientY;
      const newH = Math.min(maxHeight, Math.max(MIN_HEIGHT, dragRef.current.startHeight + delta));
      setHeight(newH);
    };
    const onUp = () => {
      dragRef.current = null;
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }, [height]);

  const toggleRow = useCallback((id: string, requestId?: string) => {
    setExpandedRow((prev) => {
      const next = prev === id ? null : id;
      // Response bodies are fetched on demand ONLY for CDP events. A local-mode
      // row carries its body inline (`local-` prefix, already in the store), and
      // a synthetic row id (a legacy message with no requestId) has nothing to
      // fetch — asking the CDP socket for either would be a request for a
      // request id the backend has never seen.
      if (next && requestId && !isLocalRequestId(requestId) && !props.responseBodies[requestId]) {
        props.onRequestBody(requestId);
      }
      return next;
    });
    setBodyTab("headers");
  }, [props.responseBodies, props.onRequestBody]);

  const submitConsole = () => {
    if (!input.trim()) return;
    const expression = input;
    setHistory((prev) => {
      if (prev[prev.length - 1] === expression) return prev;
      const next = [...prev, expression];
      return next.length > CONSOLE_HISTORY_CAP ? next.slice(next.length - CONSOLE_HISTORY_CAP) : next;
    });
    historyIndexRef.current = null;
    draftRef.current = "";
    setInput("");
    props.onEvaluate?.(expression);
    inputRef.current?.focus();
  };

  const recall = (value: string) => {
    if (value === input) return;
    caretToEndRef.current = true;
    setInput(value);
  };

  const navigateHistory = (dir: -1 | 1) => {
    const idx = historyIndexRef.current;
    if (dir < 0) {
      if (history.length === 0) return;
      if (idx === null) {
        draftRef.current = input;
        historyIndexRef.current = history.length - 1;
        recall(history[history.length - 1]);
      } else if (idx > 0) {
        historyIndexRef.current = idx - 1;
        recall(history[idx - 1]);
      }
      return;
    }
    if (idx === null) return;
    if (idx < history.length - 1) {
      historyIndexRef.current = idx + 1;
      recall(history[idx + 1]);
    } else {
      historyIndexRef.current = null;
      recall(draftRef.current);
    }
  };

  const onInputKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    // keyCode 229 is the IME process key; some browsers send the confirming
    // Enter after compositionend, when isComposing is already false.
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return;
    if (e.key === "Enter") {
      // Shift+Enter inserts a newline; Ctrl/Cmd+Enter runs too.
      if (e.shiftKey && !(e.metaKey || e.ctrlKey)) return;
      e.preventDefault();
      submitConsole();
      return;
    }
    if (e.altKey || e.metaKey || e.ctrlKey || e.shiftKey) return;
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget;
    if (el.selectionStart !== el.selectionEnd) return;
    const caret = el.selectionStart;
    if (e.key === "ArrowUp") {
      // Only the first line recalls history; deeper lines move the caret.
      if (history.length === 0 || input.slice(0, caret).includes("\n")) return;
      e.preventDefault();
      navigateHistory(-1);
      return;
    }
    if (historyIndexRef.current === null || input.slice(caret).includes("\n")) return;
    e.preventDefault();
    navigateHistory(1);
  };

  return (
    <div
      ref={containerRef}
      className="flex flex-col shrink-0 border-t border-neutral-700 dark:border-neutral-800 bg-neutral-900 dark:bg-neutral-950 text-xs font-mono min-h-0"
      style={open ? { height } : undefined}
    >
      {open && (
        <div
          role="separator"
          aria-orientation="horizontal"
          aria-label="Resize console"
          tabIndex={0}
          onPointerDown={onDragStart}
          onKeyDown={(e) => {
            const step = e.shiftKey ? 50 : 10;
            if (e.key === "ArrowUp") { e.preventDefault(); setHeight((h) => Math.min(h + step, 600)); }
            else if (e.key === "ArrowDown") { e.preventDefault(); setHeight((h) => Math.max(h - step, MIN_HEIGHT)); }
          }}
          className="h-1.5 cursor-row-resize flex items-center justify-center hover:bg-neutral-700 active:bg-neutral-600 transition-colors shrink-0 group select-none"
        >
          <div className="w-8 h-0.5 rounded-full bg-neutral-600 group-hover:bg-neutral-400" />
        </div>
      )}
      {/* Tab bar */}
      <div className="flex flex-wrap items-center gap-x-1 gap-y-0.5 px-1 py-0.5 shrink-0 border-b border-neutral-700 dark:border-neutral-800 select-none">
        <button
          aria-label={open ? "Collapse console" : "Expand console"}
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          className="px-1.5 py-1 text-neutral-400 hover:text-neutral-200 transition-colors"
        >
          {open ? "▾" : "▸"}
        </button>
        {(["console", "network", "dom", "performance"] as const).map((t) => (
          <button
            key={t}
            role="tab"
            aria-selected={tab === t}
            onClick={() => selectTab(t)}
            className={`px-3 py-1.5 text-[11px] transition-colors border-b-2 ${
              tab === t
                ? "border-sky-500 text-neutral-100"
                : "border-transparent text-neutral-400 hover:text-neutral-200"
            }`}
          >
            {TAB_LABELS[t]}
          </button>
        ))}
        <div className="flex-1" />
        {tab === "performance" ? (
          <>
            <span
              role="status"
              aria-label={props.perfRecording ? "Recording performance metrics" : "Performance recording paused"}
              title={props.perfRecording ? "Collecting live metrics" : "Collection paused — showing last snapshot"}
              className={`flex items-center gap-1 px-1.5 text-[11px] ${props.perfRecording ? "text-red-400" : "text-neutral-500"}`}
            >
              <span
                aria-hidden
                className={`inline-block w-1.5 h-1.5 rounded-full ${props.perfRecording ? "bg-red-500 animate-pulse" : "bg-neutral-600"}`}
              />
              {props.perfRecording ? "Recording" : "Paused"}
            </span>
            <button
              aria-label={props.perfRecording ? "Stop performance recording" : "Start performance recording"}
              title={props.perfAvailable ? undefined : "Performance recording needs Chrome mode"}
              disabled={!props.perfAvailable}
              onClick={props.onTogglePerfRecording}
              className="px-2 py-0.5 ml-1 text-[11px] text-neutral-300 hover:text-neutral-100 hover:bg-neutral-800 disabled:opacity-40 disabled:cursor-not-allowed rounded transition-colors"
            >
              {props.perfRecording ? "⏹ Stop" : "⏺ Record"}
            </button>
            <button
              aria-label="Clear performance metrics"
              onClick={props.onClearPerformance}
              className="px-2 py-0.5 ml-1 text-[11px] text-neutral-400 hover:text-neutral-200 hover:bg-neutral-800 rounded transition-colors"
            >
              Clear
            </button>
          </>
        ) : tab === "dom" ? (
          <>
            <button
              type="button"
              aria-label="Pick element"
              aria-pressed={!!dom?.pick}
              title={domReady ? "Click an element on the page to select it" : "Inspect an element first"}
              disabled={!domReady}
              onClick={() => props.onSetPick?.(!dom?.pick)}
              className={`flex items-center px-2 py-0.5 ml-1 text-[11px] rounded transition-colors disabled:opacity-40 disabled:cursor-not-allowed ${
                dom?.pick
                  ? "bg-sky-900/50 text-sky-200"
                  : "text-neutral-400 hover:text-neutral-200 hover:bg-neutral-800"
              }`}
            >
              <Crosshair className="h-3 w-3 mr-1" />
              Pick
            </button>
            <button
              type="button"
              aria-label="Refresh DOM"
              title={dom ? "Fetch the DOM tree again" : "Inspect an element first"}
              disabled={!dom}
              onClick={props.onRefreshDom}
              className="flex items-center px-2 py-0.5 ml-1 text-[11px] text-neutral-400 hover:text-neutral-200 hover:bg-neutral-800 rounded transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
            >
              <RotateCw className="h-3 w-3 mr-1" />
              Refresh
            </button>
            <button
              type="button"
              aria-label="Copy selector"
              title="Copy this node's CSS selector"
              data-state={domCopy?.which === "selector" ? domCopy.state : "idle"}
              disabled={!selectedSelector}
              onClick={() => copyDom("selector", selectedSelector)}
              className="flex items-center px-2 py-0.5 ml-1 text-[11px] text-neutral-400 hover:text-neutral-200 hover:bg-neutral-800 rounded transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
            >
              {domCopy?.which === "selector" && domCopy.state === "copied" ? (
                <Check className="h-3 w-3 mr-1 text-green-400" />
              ) : domCopy?.which === "selector" && domCopy.state === "failed" ? (
                <X className="h-3 w-3 mr-1 text-red-400" />
              ) : (
                <Copy className="h-3 w-3 mr-1" />
              )}
              Selector
            </button>
            <button
              type="button"
              aria-label="Copy HTML"
              title="Copy this node's outer HTML"
              data-state={domCopy?.which === "html" ? domCopy.state : "idle"}
              disabled={!selectedHtml}
              onClick={() => copyDom("html", selectedHtml)}
              className="flex items-center px-2 py-0.5 ml-1 text-[11px] text-neutral-400 hover:text-neutral-200 hover:bg-neutral-800 rounded transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
            >
              {domCopy?.which === "html" && domCopy.state === "copied" ? (
                <Check className="h-3 w-3 mr-1 text-green-400" />
              ) : domCopy?.which === "html" && domCopy.state === "failed" ? (
                <X className="h-3 w-3 mr-1 text-red-400" />
              ) : (
                <Copy className="h-3 w-3 mr-1" />
              )}
              HTML
            </button>
          </>
        ) : (
          <>
            {tab === "console" && (
              <div className="flex items-center gap-1 shrink-0" role="group" aria-label="Console log levels">
                {CONSOLE_LEVELS.map((level) => {
                  const on = enabledLevels.has(level);
                  return (
                    <button
                      key={level}
                      type="button"
                      aria-label={`Show ${levelToggleLabel[level].toLowerCase()}`}
                      aria-pressed={on}
                      title={`${levelToggleLabel[level]} messages`}
                      onClick={() => toggleLevel(level)}
                      className={`px-1.5 py-0.5 text-[11px] rounded border transition-colors ${
                        on
                          ? `${levelColor[level]} border-current bg-neutral-800`
                          : "text-neutral-500 border-neutral-700 hover:text-neutral-300"
                      }`}
                    >
                      {levelToggleLabel[level]}
                    </button>
                  );
                })}
              </div>
            )}
            <input
              aria-label="Filter"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder="Filter"
              className="w-32 rounded bg-neutral-800 border border-neutral-700 text-neutral-300 px-2 py-0.5 text-[11px] placeholder:text-neutral-500 focus:outline-none focus:border-neutral-500"
            />
            <button
              aria-label="Clear"
              onClick={tab === "console" ? props.onClearConsole : props.onClearNetwork}
              className="px-2 py-0.5 ml-1 text-[11px] text-neutral-400 hover:text-neutral-200 hover:bg-neutral-800 rounded transition-colors"
            >
              Clear
            </button>
          </>
        )}
        {tab !== "dom" && (
          <button
            type="button"
            aria-label={`Copy ${tab} output`}
            title={`Copy ${tab} output`}
            data-state={copyState}
            disabled={copyLines.length === 0}
            onClick={onCopy}
            className="flex items-center px-1 py-0.5 ml-1 text-neutral-400 hover:text-neutral-200 hover:bg-neutral-800 rounded transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
          >
            {copyState === "copied" ? (
              <Check className="h-3 w-3 text-green-400" />
            ) : copyState === "failed" ? (
              <X className="h-3 w-3 text-red-400" />
            ) : (
              <Copy className="h-3 w-3" />
            )}
          </button>
        )}
      </div>
      {/* Content */}
      {open && (
        <div
          ref={contentRef}
          onScroll={onContentScroll}
          onWheel={onContentWheel}
          data-testid="devconsole-content"
          className="flex-1 overflow-auto text-[11px] leading-relaxed select-text"
        >
          {/* Console tab */}
          {tab === "console" && (
            <div className="px-2 py-1">
              {consoleRows.length === 0 ? (
                <div className="text-neutral-500 italic">
                  {props.consoleEvents.length > 0
                    ? "No messages match the selected levels"
                    : "No console output"}
                </div>
              ) : (
                consoleRows.map((e, i) => (
                  <div key={i} className={`flex items-start gap-1.5 py-px ${levelColor[e.level] ?? "text-neutral-200"}`}>
                    {levelBadge[e.level] && (
                      <span className="text-[10px] font-semibold uppercase opacity-70 shrink-0 mt-px select-none">{levelBadge[e.level]}</span>
                    )}
                    <span className="whitespace-pre-wrap break-all">{e.text}</span>
                  </div>
                ))
              )}
            </div>
          )}
          {/* Network tab */}
          {tab === "network" && (
            <div>
              {netRows.length === 0 ? (
                <div className="px-2 py-2 text-neutral-500 italic">No network activity</div>
              ) : (
                netRows.map((e, i) => {
                  const id = e.requestId || `${e.ts}-${i}`;
                  const isExpanded = expandedRow === id;
                  // Every row expands. A local-mode row always has something to
                  // show (URL, timing and, when the page's JS could read it, the
                  // headers/body); a row with nothing recorded still shows the
                  // explicit "No … available" sections rather than silently
                  // refusing the click.
                  const body: ResponseBody | undefined = props.responseBodies[e.requestId];
                  return (
                    <div key={id}>
                      <div
                        className="flex items-center gap-2 px-2 py-0.5 border-b border-neutral-800/50 hover:bg-neutral-800/30 cursor-pointer"
                        onClick={() => {
                          // A drag-selection inside the row ends in a click; don't let it toggle the row.
                          const selection = window.getSelection();
                          if (selection && !selection.isCollapsed) return;
                          toggleRow(id, e.requestId);
                        }}
                      >
                        <span className={`w-16 shrink-0 font-medium ${statusClass(e.status)}`}>
                          {e.status || "—"}
                        </span>
                        <span className="w-12 shrink-0 text-neutral-400">{e.method}</span>
                        <span className="flex-1 truncate text-neutral-200">{e.url}</span>
                        {e.blocked && (
                          <span className="shrink-0 px-1 py-0.5 rounded bg-red-900/40 text-red-400 text-[10px]">blocked</span>
                        )}
                        <span className="shrink-0 text-neutral-500 tabular-nums w-16 text-right">{formatDuration(e.durationMs)}</span>
                        <span className="shrink-0 text-neutral-500 tabular-nums w-14 text-right">{formatSize(e.size)}</span>
                        <span className="shrink-0 text-neutral-600 select-none">{isExpanded ? "▾" : "▸"}</span>
                      </div>
                      {/* Expanded detail */}
                      {isExpanded && (
                        <div className="px-3 py-2 bg-neutral-900/50 border-b border-neutral-800">
                          {e.contentType && (
                            <div className="mb-2">
                              <span className="text-neutral-500">Type: </span>
                              <span className="text-neutral-300">{e.contentType}</span>
                            </div>
                          )}
                          {e.blocked && (
                            <div className="mb-2 px-2 py-1 rounded bg-red-900/20 border border-red-800/40">
                              <span className="text-red-400 font-medium">Blocked: </span>
                              <span className="text-red-300">{e.blocked}</span>
                            </div>
                          )}
                          {/* Sub-tabs for headers/body */}
                          <div className="flex gap-2 mb-2 border-b border-neutral-800 pb-1">
                            <button
                              className={`text-[10px] ${bodyTab === "headers" ? "text-neutral-100 border-b border-sky-500" : "text-neutral-500"}`}
                              onClick={() => setBodyTab("headers")}
                            >
                              Headers
                            </button>
                            <button
                              className={`text-[10px] ${bodyTab === "body" ? "text-neutral-100 border-b border-sky-500" : "text-neutral-500"}`}
                              onClick={() => setBodyTab("body")}
                            >
                              Body
                            </button>
                          </div>
                          {bodyTab === "headers" && (
                            <div className="space-y-2">
                              {e.requestHeaders && Object.keys(e.requestHeaders).length > 0 && (
                                <div>
                                  <div className="text-neutral-500 mb-1 font-medium">Request Headers</div>
                                  <div className="pl-2 space-y-0.5">
                                    {Object.entries(e.requestHeaders).map(([k, v]) => (
                                      <div key={k}>
                                        <span className="text-sky-400">{k}</span>
                                        <span className="text-neutral-500">: </span>
                                        <span className="text-neutral-300 break-all">{v}</span>
                                      </div>
                                    ))}
                                  </div>
                                </div>
                              )}
                              {e.responseHeaders && Object.keys(e.responseHeaders).length > 0 && (
                                <div>
                                  <div className="text-neutral-500 mb-1 font-medium">Response Headers</div>
                                  <div className="pl-2 space-y-0.5">
                                    {Object.entries(e.responseHeaders).map(([k, v]) => (
                                      <div key={k}>
                                        <span className="text-green-400">{k}</span>
                                        <span className="text-neutral-500">: </span>
                                        <span className="text-neutral-300 break-all">{v}</span>
                                      </div>
                                    ))}
                                  </div>
                                </div>
                              )}
                              {!e.requestHeaders && !e.responseHeaders && (
                                <div className="text-neutral-500 italic">No headers available</div>
                              )}
                            </div>
                          )}
                          {bodyTab === "body" && (
                            <div className="space-y-3">
                              {/* Request Body */}
                              {e.postData && (
                                <div>
                                  <div className="text-neutral-500 mb-1 font-medium">Request Body</div>
                                  <pre className="whitespace-pre-wrap break-all text-neutral-300 max-h-32 overflow-auto bg-neutral-800/30 rounded p-2">{e.postData}</pre>
                                </div>
                              )}
                              {/* Response Body */}
                              <div>
                                <div className="text-neutral-500 mb-1 font-medium">Response Body</div>
                                {body?.error && (
                                  <div className="text-red-400 mb-1">{body.error}</div>
                                )}
                                {body?.body != null && (
                                  <div>
                                    {body.truncated && (
                                      <div className="text-yellow-400 mb-1 text-[10px]">Body truncated at 256KB</div>
                                    )}
                                    {body.base64Encoded ? (
                                      <div className="text-neutral-500 italic">Binary content ({formatSize(body.body.length)} base64)</div>
                                    ) : (
                                      <pre className="whitespace-pre-wrap break-all text-neutral-300 max-h-32 overflow-auto bg-neutral-800/30 rounded p-2">{body.body}</pre>
                                    )}
                                  </div>
                                )}
                                {body == null && (
                                  <div className="text-neutral-500 italic">
                                    {e.requestId && !isLocalRequestId(e.requestId) ? "Loading body…" : "Body not captured in local mode"}
                                  </div>
                                )}
                              </div>
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  );
                })
              )}
            </div>
          )}
          {/* DOM inspector tab */}
          {tab === "dom" && (
            <div className="py-1">
              {!dom || dom.status === "idle" ? (
                <div className="px-2 py-1 text-neutral-500 italic">Right-click the page and choose Inspect</div>
              ) : dom.status === "loading" ? (
                <div className="px-2 py-1 text-neutral-500 italic">Loading DOM…</div>
              ) : dom.status === "error" ? (
                <div className="px-2 py-1 text-red-400 break-all">{dom.error ?? "Could not load the DOM"}</div>
              ) : dom.root ? (
                <DomTree
                  root={dom.root}
                  selectedId={dom.selectedId}
                  truncated={dom.truncated}
                  onSelectNode={props.onSelectNode}
                  onHoverNode={props.onHoverNode}
                />
              ) : (
                <div className="px-2 py-1 text-neutral-500 italic">Right-click the page and choose Inspect</div>
              )}
            </div>
          )}
          {/* Performance tab */}
          {tab === "performance" && (
            <div className="px-2 py-1">
              {Object.keys(props.perfMetrics).length === 0 ? (
                <div className="text-neutral-500 italic">
                  {props.perfRecording ? "No performance data yet" : "No performance data — press Record to collect"}
                </div>
              ) : (
                <table className="w-full text-left">
                  <thead>
                    <tr className="text-neutral-500 border-b border-neutral-800">
                      <th className="font-normal pr-4 pb-0.5">Metric</th>
                      <th className="font-normal pb-0.5 text-right">Value</th>
                    </tr>
                  </thead>
                  <tbody>
                    {perfRows.map(([key, value]) => (
                        <tr key={key} className="border-b border-neutral-800/50">
                          <td className="py-0.5 pr-4 text-neutral-300">{perfLabels[key] ?? key}</td>
                          <td className="py-0.5 text-right tabular-nums text-neutral-200">{formatPerfValue(key, value)}</td>
                        </tr>
                      ))}
                  </tbody>
                </table>
              )}
            </div>
          )}
        </div>
      )}
      {open && tab === "console" && (
        <div className="flex items-end gap-1.5 px-2 py-1.5 shrink-0 border-t border-neutral-800 bg-neutral-900 dark:bg-neutral-950">
          <span aria-hidden className="select-none text-sky-400 leading-5">
            ›
          </span>
          <textarea
            ref={inputRef}
            aria-label="Console input"
            value={input}
            rows={Math.min(CONSOLE_INPUT_MAX_ROWS, Math.max(1, input.split("\n").length))}
            onChange={(e) => {
              setInput(e.target.value);
              historyIndexRef.current = null;
            }}
            onKeyDown={onInputKeyDown}
            placeholder="Run JavaScript (Enter to run, Shift+Enter for new line)"
            spellCheck={false}
            className="flex-1 min-w-0 resize-none bg-transparent text-neutral-100 placeholder:text-neutral-600 focus:outline-none leading-5 max-h-32 overflow-auto"
          />
          <button
            type="button"
            aria-label="Run script"
            disabled={!input.trim()}
            onClick={submitConsole}
            className="px-2 py-0.5 shrink-0 rounded text-[11px] bg-sky-900/50 text-sky-200 hover:bg-sky-800 disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
          >
            Run
          </button>
        </div>
      )}
    </div>
  );
}
