import { useRef } from "react";
import { MessageSquare, Bot, History, ScrollText, Activity, Network } from "lucide-react";
import { useProjectState, type SessionSubTabId } from "../../stores/projectStore";
import { getSessionSlice, useChatSelector } from "../../stores/chatStore";
import { resolveSessionHost } from "@/hooks/useSessionHost";
import { tabLoadKey, type TabLoadingSnapshot } from "@/hooks/useKeyedLoad";
import { TabLoadingIndicator } from "@/components/common/TabLoadingIndicator";

const subTabs: { id: SessionSubTabId; label: string; icon: typeof MessageSquare }[] = [
  { id: "chat", label: "Chat", icon: MessageSquare },
  { id: "agents", label: "Agents", icon: Bot },
  { id: "changes", label: "Changes", icon: History },
  { id: "logs", label: "Logs", icon: ScrollText },
  { id: "status", label: "Status", icon: Activity },
  { id: "uml", label: "UML", icon: Network },
];

interface Props {
  loadingStates?: ReadonlyMap<string, TabLoadingSnapshot>;
}

export default function SessionSubTabs({ loadingStates }: Props) {
  const { state: projectState, tabs, activeTabId, dispatch } = useProjectState();
  // Selector must run unconditionally (before the early return below), so
  // it's keyed on activeTabId directly rather than activeSessionTab.id.
  const chatSlice = useChatSelector((s) => getSessionSlice(s, activeTabId));
  // The terminal is now a project-level top tab (beside Sessions), not a
  // session sub-tab.
  const activeSessionTab = tabs.find((t) => t.id === activeTabId);
  const scrollRef = useRef<HTMLDivElement>(null);
  const handleWheel = (e: React.WheelEvent<HTMLDivElement>) => {
    const el = scrollRef.current;
    if (!el || el.scrollWidth <= el.clientWidth + 1) return;
    const delta = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY;
    if (delta === 0) return;
    const atLeft = el.scrollLeft <= 0;
    const atRight = el.scrollLeft + el.clientWidth >= el.scrollWidth - 1;
    if ((delta < 0 && atLeft) || (delta > 0 && atRight)) return;
    e.preventDefault();
    el.scrollLeft += delta;
  };

  if (!activeSessionTab) return null;
  // The preview is its own top-strip tab, so the session's sub-tab strip is
  // not shown over it.
  if (activeSessionTab.activeSubTab === "preview") return null;

  const changesKey = tabLoadKey(
    resolveSessionHost(projectState, activeSessionTab.id),
    activeSessionTab.projectPath,
    `${activeSessionTab.id}:changes`,
  );
  const changesState = loadingStates?.get(changesKey);
  const changesLoading = changesState?.phase === "refresh";
  const changesError = changesState?.phase === "error";

  const contextCurrent = chatSlice.tuiStatus?.context_current_tokens ?? 0;
  const contextMax = chatSlice.tuiStatus?.context_max_tokens ?? 0;
  const contextPct =
    contextMax > 0 && contextCurrent > 0
      ? Math.min(100, Math.round((contextCurrent / contextMax) * 100))
      : null;

  function formatTokenCount(n: number): string {
    if (n <= 0) return "0";
    if (n < 1000) return String(n);
    if (n < 1_000_000) return `${(n / 1000).toFixed(1)}k`;
    return `${(n / 1_000_000).toFixed(1)}M`;
  }

  // Human-readable memory usage for the Chat tab badge.
  // When context window is known: "45%" (with tooltip showing tokens).
  // When only current tokens known: formatted count e.g. "12.3k".
  // When nothing known: badge hidden (null).
  const chatMemoryLabel: string | null =
    contextPct !== null
      ? `${contextPct}%`
      : contextCurrent > 0
        ? formatTokenCount(contextCurrent)
        : null;
  const chatMemoryTooltip =
    contextMax > 0
      ? `${formatTokenCount(contextCurrent)} / ${formatTokenCount(contextMax)} tokens${contextPct !== null ? ` (${contextPct}%)` : ""}`
      : contextCurrent > 0
        ? `${formatTokenCount(contextCurrent)} tokens`
        : undefined;

  return (
    <div
      ref={scrollRef}
      onWheel={handleWheel}
      className="flex items-center h-9 px-2 gap-1 bg-card border-b border-border overflow-x-auto overflow-y-hidden scrollbar-hide flex-nowrap min-w-0 w-full touch-pan-x overscroll-x-contain"
      style={{ WebkitOverflowScrolling: "touch" } as React.CSSProperties}
    >
      {subTabs.map((tab) => {
        const Icon = tab.icon;
        const isActive = activeSessionTab.activeSubTab === tab.id;
        const isChat = tab.id === "chat";
        const tabLoading = tab.id === "changes" ? changesLoading : false;
        const tabLoadError = tab.id === "changes" ? changesError : false;
        const badgeLabel = isChat ? chatMemoryLabel : undefined;
        const badgeTooltip = isChat ? chatMemoryTooltip : undefined;
        // Color-code memory pressure similar to CoworkSidebar: green <65%, yellow <85%, red >=85%
        const memoryBadgeColor =
          isChat && contextPct !== null
            ? contextPct >= 85
              ? isActive
                ? "bg-red-500 text-white"
                : "bg-red-900/60 text-red-200"
              : contextPct >= 65
                ? isActive
                  ? "bg-yellow-500 text-foreground"
                  : "bg-yellow-900/60 text-yellow-200"
                : isActive
                  ? "bg-accent text-accent-foreground"
                  : "bg-muted text-foreground"
            : isActive
              ? "bg-accent text-accent-foreground"
              : "bg-muted text-foreground";
        return (
          <button
            key={tab.id}
            onClick={() => dispatch({ type: "SET_TAB_SUB_TAB", id: activeSessionTab.id, subTab: tab.id })}
            aria-busy={tabLoading || undefined}
            className={`flex items-center gap-1.5 px-2.5 py-1 rounded-sm text-xs leading-4 transition-colors whitespace-nowrap shrink-0 ${
              isActive
                ? "text-foreground font-medium border-b-2 border-accent bg-accent/10"
                : "text-muted-foreground/80 hover:text-foreground hover:bg-muted/60"
            }`}
          >
            <Icon className="w-3.5 h-3.5" />
            {tab.label}
            {tab.id === "changes" && (
              <TabLoadingIndicator active={tabLoading} error={tabLoadError} label="Loading Changes" />
            )}
            {badgeLabel !== undefined && badgeLabel !== null && (
              <span
                className={`inline-flex items-center justify-center min-w-[1.25rem] h-5 px-1 rounded-full text-xs font-semibold leading-none ${memoryBadgeColor}`}
                aria-label={`${tab.label} memory ${badgeLabel}`}
                title={badgeTooltip}
              >
                {badgeLabel}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}
