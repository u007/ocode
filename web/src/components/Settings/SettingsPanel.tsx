import { useCallback, useEffect, useState } from "react";
import { Menu, Search, X } from "lucide-react";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { matchesKeywords, parseKeywords } from "../../lib/keywordFilter";
import { useIsMobile } from "../../hooks/useIsMobile";
import { useResizableSidebar } from "../../hooks/useResizableSidebar";
import ModelDefaultsForm from "./ModelDefaultsForm";
import CommitMsgForm from "./CommitMsgForm";
import GitForm from "./GitForm";
import CompactForm from "./CompactForm";
import SpeechSummaryForm from "./SpeechSummaryForm";
import AdvisorForm from "./AdvisorForm";
import PermissionsForm from "./PermissionsForm";
import SystemPermissionsForm from "./SystemPermissionsForm";
import SecurityForm from "./SecurityForm";
import TerminalForm from "./TerminalForm";
import LogsForm from "./LogsForm";
import OcrForm from "./OcrForm";
import ComputerUseForm from "./ComputerUseForm";
import DiscoveryForm from "./DiscoveryForm";
import TUIForm from "./TUIForm";
import EditorModeForm from "./EditorModeForm";
import PathsForm from "./PathsForm";
import VeloForm from "./VeloForm";
import FeaturesForm from "./FeaturesForm";
import AutoShareForm from "./AutoShareForm";
import LimitsForm from "./LimitsForm";
import ImageGenForm from "./ImageGenForm";
import VideoGenForm from "./VideoGenForm";
import AudioGenForm from "./AudioGenForm";
import OcodePluginsForm from "./OcodePluginsForm";
import ThemeForm from "./ThemeForm";
import InterfaceForm from "./InterfaceForm";
import McpLogsCard from "./McpLogsCard";
import OpencodeMcpForm from "./OpencodeMcpForm";
import OpencodeReadOnlyForm from "./OpencodeReadOnlyForm";
import ProfilesManager from "./ProfilesManager";
import ProfileDebugForm from "./ProfileDebugForm";
import BackendForm from "./BackendForm";
import BrowserForm from "./BrowserForm";
import VaultForm from "./VaultForm";
import TTSForm from "./TTSForm";
import SttForm from "./SttForm";
import ChatDisplayForm from "./ChatDisplayForm";
import QuickActionsForm from "./QuickActionsForm";
import SkillsForm from "./SkillsForm";
import ConnectorsForm from "./ConnectorsForm";
import ChatConnectorsForm from "./ChatConnectorsForm";
import CloudConnectorsForm from "./CloudConnectorsForm";
import PulseAssistantForm from "./PulseAssistantForm";
import PromptsForm from "./PromptsForm";
import UpstashBoxForm from "./UpstashBoxForm";
import { OPEN_PULSE_ASSISTANT_SETTINGS_EVENT } from "../../lib/pulseAssistant";
import { useOptionalProjectState } from "../../stores/projectStore";
import { useSimpleMode } from "../../lib/simpleMode";

export type SettingsGroupId =
  | "backend"
  | "browser"
  | "upstash-box"
  | "vault"
  | "tts"
  | "stt"
  | "connectors"
  | "cloud-connectors"
  | "chat-connectors"
  | "profiles"
  | "profile-debug"
  | "model-defaults"
  | "commit-msg"
  | "git"
  | "compact"
  | "speech-summary"
  | "chat-display"
  | "quick-actions"
  | "advisor"
  | "pulse-assistant"
  | "prompts"
  | "permissions"
  | "system-permissions"
  | "security"
  | "terminal"
  | "logs"
  | "ocr"
  | "computer-use"
  | "discovery"
  | "tui"
  | "editor"
  | "imagegen"
  | "videogen"
  | "audiogen"
  | "paths"
  | "velo"
  | "limits"
  | "features"
  | "auto-share"
  | "plugins"
  | "skills"
  | "theme"
  | "interface"
  | "opencode-mcp"
  | "opencode-plugins"
  | "opencode-model-state";

interface GroupDef {
  id: SettingsGroupId;
  label: string;
  category?: string;
  /** Extra words the filter matches besides the label and category, for a
   *  section known by other names (e.g. "sandbox" for a remote box). */
  keywords?: string;
}

const OCODE_GROUPS: GroupDef[] = [
  // Models & Providers
  { id: "backend", label: "Backend", category: "Models & Providers" },
  { id: "model-defaults", label: "Model Defaults & Recap", category: "Models & Providers" },
  // Chat & Composition
  { id: "chat-display", label: "Chat display", category: "Chat & Composition" },
  { id: "commit-msg", label: "Commit Message", category: "Chat & Composition" },
  { id: "compact", label: "Compact", category: "Chat & Composition" },
  { id: "quick-actions", label: "Quick actions", category: "Chat & Composition" },
  { id: "speech-summary", label: "Speech Summary", category: "Chat & Composition" },
  { id: "advisor", label: "Advisor", category: "Chat & Composition" },
  { id: "auto-share", label: "Auto Share", category: "Chat & Composition" },
  { id: "prompts", label: "System Prompts", category: "Chat & Composition" },
  { id: "features", label: "Features", category: "Chat & Composition" },
  // Voice & Media
  { id: "tts", label: "Speech playback", category: "Voice & Media" },
  { id: "stt", label: "Speech to text", category: "Voice & Media" },
  { id: "ocr", label: "OCR", category: "Voice & Media" },
  { id: "imagegen", label: "Image Generation", category: "Voice & Media" },
  { id: "videogen", label: "Video Generation", category: "Voice & Media" },
  { id: "audiogen", label: "Audio Generation", category: "Voice & Media" },
  // Permissions & Security
  { id: "permissions", label: "Permissions", category: "Permissions & Security" },
  { id: "system-permissions", label: "System Permissions", category: "Permissions & Security" },
  { id: "security", label: "Security & Redaction", category: "Permissions & Security" },
  { id: "vault", label: "Passwords", category: "Permissions & Security" },
  // Terminal & Tools
  { id: "terminal", label: "Terminal", category: "Terminal & Tools" },
  { id: "computer-use", label: "Computer Use", category: "Terminal & Tools" },
  { id: "browser", label: "Browser", category: "Terminal & Tools" },
  {
    id: "upstash-box",
    label: "Upstash Box",
    category: "Terminal & Tools",
    keywords: "upstash box browser sandbox remote browser",
  },
  { id: "git", label: "Git", category: "Terminal & Tools" },
  // Discovery & Skills
  { id: "discovery", label: "Discovery", category: "Discovery & Skills" },
  { id: "connectors", label: "Connectors", category: "Discovery & Skills" },
  { id: "cloud-connectors", label: "Cloud Connectors", category: "Discovery & Skills" },
  { id: "chat-connectors", label: "Chat Connectors", category: "Discovery & Skills" },
  { id: "plugins", label: "Plugins & Local Models", category: "Discovery & Skills" },
  { id: "skills", label: "Skills", category: "Discovery & Skills" },
  // Appearance
  { id: "interface", label: "Interface", category: "Appearance", keywords: "simple mode layout minimal" },
  { id: "theme", label: "Theme", category: "Appearance" },
  { id: "tui", label: "TUI", category: "Appearance" },
  { id: "editor", label: "Editor Mode", category: "Appearance" },
  // Files & Data
  { id: "paths", label: "Paths & Uploads", category: "Files & Data" },
  { id: "velo", label: "Velo", category: "Files & Data" },
  { id: "logs", label: "Logs", category: "Files & Data" },
  { id: "limits", label: "Limits", category: "Files & Data" },
  // Profiles
  { id: "profiles", label: "Profiles", category: "Profiles" },
  { id: "profile-debug", label: "Profile Debug", category: "Profiles" },
  // Pulse
  { id: "pulse-assistant", label: "Pulse assistant", category: "Pulse" },
];

const OPENCODE_GROUPS: GroupDef[] = [
  { id: "opencode-mcp", label: "MCP Servers" },
  { id: "opencode-plugins", label: "Legacy Plugins Key" },
  { id: "opencode-model-state", label: "Model Selection State" },
];

const ALL_GROUPS = [...OCODE_GROUPS, ...OPENCODE_GROUPS];

// Sections that stay in the menu when simple mode hides advanced settings.
const SIMPLE_MODE_GROUP_IDS: ReadonlySet<SettingsGroupId> = new Set<SettingsGroupId>([
  "backend",
  "model-defaults",
  "chat-display",
  "features",
  "permissions",
  "profiles",
  "theme",
  "interface",
]);

function groupLabel(id: SettingsGroupId): string {
  return ALL_GROUPS.find((g) => g.id === id)?.label ?? "Settings";
}

// Placeholder content renderer — later tasks replace each case with the
// group's real form component. Kept as a single switch (not a lookup map)
// so each task's diff is a localized one-case addition.
function renderGroup(
  id: SettingsGroupId,
  cloudProject?: string,
  cloudHost?: string,
) {
  switch (id) {
    case "interface":
      return <InterfaceForm />;
    case "backend":
      return <BackendForm />;
    case "browser":
      return <BrowserForm />;
    case "upstash-box":
      return <UpstashBoxForm project={cloudProject} host={cloudHost} />;
    case "vault":
      return <VaultForm />;
    case "tts":
      return <TTSForm />;
    case "stt":
      return <SttForm />;
    case "connectors":
      // No `host`: the Settings panel is a GLOBAL surface by convention (see
      // the same choice in PermissionsForm), so this manages THIS machine's
      // base credentials. ConnectorsForm still accepts a host for a future
      // project-scoped surface — do not delete the prop as "unused".
      return <ConnectorsForm />;
    case "chat-connectors":
      return <ChatConnectorsForm />;
    case "cloud-connectors":
      return (
        <CloudConnectorsForm
          project={cloudProject}
          host={cloudHost}
        />
      );
    case "profiles":
      return <ProfilesManager />;
    case "profile-debug":
      return <ProfileDebugForm />;
    case "model-defaults":
      return <ModelDefaultsForm />;
    case "commit-msg":
      return <CommitMsgForm />;
    case "git":
      return <GitForm />;
    case "compact":
      return <CompactForm />;
    case "speech-summary":
      return <SpeechSummaryForm />;
    case "chat-display":
      return <ChatDisplayForm />;
    case "quick-actions":
      return <QuickActionsForm />;
    case "advisor":
      return <AdvisorForm />;
    case "pulse-assistant":
      return <PulseAssistantForm />;
    case "prompts":
      return <PromptsForm />;
    case "permissions":
      return <PermissionsForm />;
    case "system-permissions":
      return <SystemPermissionsForm />;
    case "security":
      return <SecurityForm />;
    case "terminal":
      return <TerminalForm />;
    case "logs":
      return <LogsForm />;
    case "ocr":
      return <OcrForm />;
    case "computer-use":
      return <ComputerUseForm />;
    case "discovery":
      return <DiscoveryForm />;
    case "tui":
      return <TUIForm />;
    case "editor":
      return <EditorModeForm />;
    case "paths":
      return <PathsForm project={cloudProject} host={cloudHost} />;
    case "velo":
      return <VeloForm project={cloudProject} host={cloudHost} />;
    case "features":
      return <FeaturesForm />;
    case "auto-share":
      return <AutoShareForm />;
    case "limits":
      return <LimitsForm />;
    case "imagegen":
      return <ImageGenForm />;
    case "videogen":
      return <VideoGenForm />;
    case "audiogen":
      return <AudioGenForm />;
    case "plugins":
      return <OcodePluginsForm />;
    case "skills":
      return <SkillsForm />;
    case "theme":
      return <ThemeForm />;
    case "opencode-mcp":
      // The logs card sits beside the form, not inside it: the form swaps its
      // whole tree for a spinner on every reload, which would reset the card.
      return (
        <div>
          <OpencodeMcpForm />
          <div className="px-6 pb-6 max-w-lg">
            <McpLogsCard />
          </div>
        </div>
      );
    case "opencode-plugins":
      return (
        <OpencodeReadOnlyForm
          title="Legacy Plugins Key"
          note="opencode.json's legacy plugins key is read by ocode for migration only and is never written back — this value is informational."
          data={{ note: "not yet exposed via API" }}
        />
      );
    case "opencode-model-state":
      return (
        <OpencodeReadOnlyForm
          title="Model Selection State"
          note="opencode/model.json (recent/favorite model selections) is owned exclusively by opencode — ocode only reads it as a fallback."
          data={{ note: "not yet exposed via API" }}
        />
      );
    default:
      return (
        <div className="text-sm text-muted-foreground p-6">
          {ALL_GROUPS.find((g) => g.id === id)?.label} — coming soon.
        </div>
      );
  }
}

function NavSection({
  title,
  groups,
  active,
  onSelect,
}: {
  title: string;
  groups: GroupDef[];
  active: SettingsGroupId;
  onSelect: (id: SettingsGroupId) => void;
}) {
  return (
    <div className="mb-4">
      <div className="px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        {title}
      </div>
      {groups.map((g, i) => {
        const newCategory = g.category && (i === 0 || groups[i - 1].category !== g.category);
        return (
          <div key={g.id} className="mb-2">
            {newCategory && (
              <div className="px-3 py-1 text-[11px] font-bold uppercase tracking-wide text-muted-foreground mb-1">
                {g.category}
              </div>
            )}
            <button
              key={g.id}
              type="button"
              onClick={() => onSelect(g.id)}
              className={`w-full text-left px-3 py-1.5 text-sm rounded-md transition-colors ${
                active === g.id
                  ? "bg-accent text-accent-foreground"
                  : "text-muted-foreground hover:bg-muted hover:text-foreground"
              }`}
            >
              {g.label}
            </button>
          </div>
        );
      })}
    </div>
  );
}

export default function SettingsPanel() {
  const projectState = useOptionalProjectState();
  const activeProject = projectState?.state.activeProject;
  const [active, setActive] = useState<SettingsGroupId>("model-defaults");
  // Filters the section menu (desktop column and mobile drawer). Matching is
  // case-insensitive keyword AND over the label plus its category, so typing a
  // category name ("voice") lists that whole group.
  const [navFilter, setNavFilter] = useState("");
  const navKeywords = parseKeywords(navFilter);
  const matchesFilter = (g: GroupDef) =>
    matchesKeywords(
      [g.label, g.category ?? "", g.keywords ?? ""].join(" "),
      navKeywords,
    );
  const simpleMode = useSimpleMode();
  const hideAdvanced = simpleMode.enabled && !simpleMode.show.advancedSettings;
  const ocodeMatches = OCODE_GROUPS.filter(
    (g) => matchesFilter(g) && (!hideAdvanced || SIMPLE_MODE_GROUP_IDS.has(g.id)),
  );
  // The opencode sections are all advanced, so simple mode drops them whole.
  const opencodeMatches = hideAdvanced ? [] : OPENCODE_GROUPS.filter(matchesFilter);
  // Mobile only: the section list is an overlay drawer, not a column. Without
  // this the <=md layout rendered the two <NavSection> stacks side by side
  // across the full width and pushed the selected form below the viewport —
  // the nav looked like an enormous sidebar and the form was unreachable.
  const [navOpen, setNavOpen] = useState(false);
  const isMobile = useIsMobile();
  const navPane = useResizableSidebar({
    storageKey: "ocode.ui.settings-panel.width",
    defaultWidth: 256,
    minWidth: 160,
    maxWidth: 420,
  });

  // Selecting a section always dismisses the drawer. On desktop the drawer is
  // not mounted, so this is a no-op there.
  const selectGroup = useCallback((id: SettingsGroupId) => {
    setActive(id);
    setNavOpen(false);
  }, []);

  useEffect(() => {
    const h = () => setActive("profiles")
    window.addEventListener("ocode:open-settings-profiles", h)
    return () => window.removeEventListener("ocode:open-settings-profiles", h)
  }, [])
  useEffect(() => {
    const h = () => setActive("pulse-assistant")
    window.addEventListener(OPEN_PULSE_ASSISTANT_SETTINGS_EVENT, h)
    return () => window.removeEventListener(OPEN_PULSE_ASSISTANT_SETTINGS_EVENT, h)
  }, [])

  // Turning on simple mode while an advanced section is open would leave the
  // form showing something the menu no longer lists: move to Interface.
  useEffect(() => {
    if (hideAdvanced && !SIMPLE_MODE_GROUP_IDS.has(active)) setActive("interface");
  }, [hideAdvanced, active]);

  // A drawer opened on a phone must not reopen when the viewport widens again
  // (the desktop split view would then be rendered with a stale overlay flag).
  useEffect(() => {
    if (!isMobile) setNavOpen(false);
  }, [isMobile]);

  useEffect(() => {
    if (!navOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setNavOpen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [navOpen]);

  const navSections = (
    <>
      <div className="px-3 pb-2">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={navFilter}
            onChange={(e) => setNavFilter(e.target.value)}
            placeholder="Filter settings…"
            aria-label="Filter settings sections"
            className="h-8 pl-7 pr-7 text-xs"
          />
          {navFilter && (
            <button
              type="button"
              onClick={() => setNavFilter("")}
              aria-label="Clear settings filter"
              className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      </div>
      {ocodeMatches.length > 0 && (
        <NavSection
          title="ocode"
          groups={ocodeMatches}
          active={active}
          onSelect={selectGroup}
        />
      )}
      {opencodeMatches.length > 0 && (
        <NavSection
          title="opencode"
          groups={opencodeMatches}
          active={active}
          onSelect={selectGroup}
        />
      )}
      {ocodeMatches.length === 0 && opencodeMatches.length === 0 && (
        <div className="px-3 py-2 text-xs text-muted-foreground">
          No settings match “{navFilter.trim()}”.
        </div>
      )}
    </>
  );

  // ONE tree for both layouts. The form's slot (third child) keeps the same
  // element type and position across the breakpoint, so a viewport change
  // (rotation, split-screen, window resize) does not remount it and drop
  // unsaved input. Only the chrome around it differs.
  return (
    <div
      className={`absolute inset-0 flex min-w-0 overflow-hidden bg-card ${
        isMobile ? "flex-col" : "flex-row"
      }`}
    >
      {isMobile ? (
        // Full-width section switcher. The selected form gets the whole
        // viewport below it; the list itself lives in the overlay.
        <div className="flex shrink-0 items-center gap-2 border-b border-border px-3 py-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 shrink-0 gap-1.5 px-2.5"
            aria-label="Open settings sections"
            aria-expanded={navOpen}
            aria-controls="settings-nav-drawer"
            onClick={() => setNavOpen(true)}
          >
            <Menu className="h-4 w-4" />
            Sections
          </Button>
          <span
            data-testid="settings-active-group"
            className="min-w-0 flex-1 truncate text-sm font-medium"
          >
            {groupLabel(active)}
          </span>
        </div>
      ) : (
        <nav
          className="flex w-[var(--nav-width)] shrink-0 flex-col overflow-auto border-r border-border py-3"
          style={{ "--nav-width": `${navPane.width}px` } as { [key: string]: string }}
        >
          {navSections}
        </nav>
      )}
      {!isMobile && (
        <div
          ref={navPane.handleRef}
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize settings navigation"
          title="Drag to resize · double-click to reset"
          onPointerDown={navPane.onPointerDown}
          onDoubleClick={navPane.resetToDefault}
          className="w-1 shrink-0 cursor-col-resize bg-border hover:bg-accent active:bg-accent"
        />
      )}
      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto">{renderGroup(active, activeProject?.path, activeProject?.host ?? undefined)}</div>
      {isMobile && navOpen && (
        // Off-canvas drawer + backdrop, matching ProjectSidebar/CoworkSidebar's
        // mobile pattern.
        <div
          className="fixed inset-0 z-40 bg-black/50"
          onClick={() => setNavOpen(false)}
          aria-hidden="true"
        />
      )}
      {isMobile && (
        // Kept mounted so it can slide; `inert` and `aria-hidden` keep the
        // closed drawer out of the tab order and the accessibility tree.
        <nav
          id="settings-nav-drawer"
          aria-label="Settings sections"
          aria-hidden={!navOpen}
          inert={!navOpen}
          className={`fixed inset-y-0 left-0 z-50 flex w-72 max-w-[85vw] flex-col border-r border-border bg-card shadow-xl transition-transform duration-200 ${
            navOpen ? "translate-x-0" : "-translate-x-full"
          }`}
        >
          <div className="flex shrink-0 items-center justify-between border-b border-border px-3 py-2">
            <span className="text-sm font-semibold">Settings</span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-8 w-8 shrink-0 p-0"
              aria-label="Close settings sections"
              onClick={() => setNavOpen(false)}
            >
              <X className="h-4 w-4" />
            </Button>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto px-2 py-2">{navSections}</div>
        </nav>
      )}
    </div>
  );
}
