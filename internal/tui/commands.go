package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/commandctx"
	"github.com/u007/ocode/internal/commands"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/memory"
	"github.com/u007/ocode/internal/plugins"
	clitools "github.com/u007/ocode/internal/plugins/clitools"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/skill"
)

type commandSpec struct {
	name          string
	aliases       []string
	usage         string
	help          string
	takesModelArg bool
	handler       func(*model, []string) tea.Cmd
}

var commandSpecs []commandSpec
var commandLookup map[string]*commandSpec
var commandHelpOutput string

var loadedCustomCommands []commands.Command
var customCommandLookup map[string]*commands.Command

func enabledPluginMap(cfg *config.Config) map[string]bool {
	if cfg == nil || len(cfg.Plugins) == 0 {
		return nil
	}
	enabled := make(map[string]bool, len(cfg.Plugins))
	for name, p := range cfg.Plugins {
		enabled[name] = p.Enabled
	}
	return enabled
}

// refreshCustomCommands reloads plugin commands + skill-as-slash entries for
// the given project root and active model. Kaizen (tuned_for) skills are
// admitted only when activeModel matches (see skill.LoadSkillsForModel), so
// switching model/workDir must call this again for the slash popup to update.
// Empty workDir falls back to cwd; empty activeModel excludes all Kaizen skills.
func refreshCustomCommands(cfg *config.Config, workDir, activeModel string) {
	loadedCustomCommands = commands.LoadCommands(enabledPluginMap(cfg))
	customCommandLookup = make(map[string]*commands.Command, len(loadedCustomCommands))
	for i := range loadedCustomCommands {
		cmd := &loadedCustomCommands[i]
		customCommandLookup["/"+cmd.Name] = cmd
	}

	// Register skills as slash commands. Skills loaded later in the search path
	// (e.g. .claude/skills) are already deduplicated by LoadSkillsForRoot
	// (first-seen wins). Kaizen skills gate on activeModel. We only register a
	// skill if no built-in command or custom command already claims that name.
	for _, s := range skill.LoadSkillsForModel(workDir, activeModel) {
		// Use the directory name as the command key so names with spaces still
		// produce valid slash commands. Plugin skills use "<plugin>:<skill>",
		// as Claude Code names them.
		name := filepath.Base(filepath.Dir(s.Source))
		if s.Plugin != "" {
			name = s.Name
		}
		key := "/" + name
		if _, isBuiltin := commandLookup[key]; isBuiltin {
			continue
		}
		if _, isCustom := customCommandLookup[key]; isCustom {
			continue
		}
		sc := s // capture
		cmd := &commands.Command{
			Name:        name,
			Description: sc.Description,
			Prompt:      sc.Content,
			HasArgs:     commands.PromptHasArgs(sc.Content),
		}
		customCommandLookup[key] = cmd
		loadedCustomCommands = append(loadedCustomCommands, *cmd)
	}

	agent.ApplyAgentConfig(cfg)
}

// refreshCustomCommands reloads slash skill entries for this model's workDir
// and current model (Kaizen admit depends on both).
func (m *model) refreshCustomCommands() {
	if m == nil {
		refreshCustomCommands(nil, "", "")
		return
	}
	refreshCustomCommands(m.config, m.workDir, m.currentModelName())
}

func init() {
	commandSpecs = []commandSpec{
		{name: "/models", aliases: []string{"/model"}, usage: "/models [name]", help: "List and switch available models", takesModelArg: true, handler: runModelsCmd},
		{name: "/advisor", usage: "/advisor [provider/model|default]", help: "Set the advisor model (used by the advisor() tool for strategic guidance)", handler: runAdvisorCmd},
		{name: "/connect", help: "Show/Set provider API keys", handler: runConnectCmd},
		{name: "/secret", usage: "/secret <init|encrypt|decrypt|rekey> [path]", help: "Encrypt/decrypt a file or dir, or change the project passphrase", handler: runSecretCmd},
		{name: "/login", help: "Log in and enable encrypted config sync", handler: runSyncLoginCmd},
		{name: "/logout", aliases: []string{"/sync-logout"}, help: "Log out and stop config sync", handler: runSyncLogoutCmd},
		{name: "/session", aliases: []string{"/sessions", "/resume"}, usage: "/session [list|load <id>]", help: "Choose a session to resume", handler: runSessionCmd},
		{name: "/reset-id", usage: "/reset-id", help: "Re-key this chat with a fresh session id (keeps the conversation)", handler: runResetIDCmd},
		{name: "/compact", usage: "/compact [focus]", help: "Summarise older context to free tokens; optional focus guides the summary", handler: runCompactCmd},
		{name: "/recap", usage: "/recap [model|status|enable|disable]", help: "Summarize conversation / manage recap model", handler: runRecapCmd},
		{name: "/lsp", usage: "/lsp [show|open <path>|errors|all]", help: "Show current LSP diagnostics and error counts", handler: runLSPCmd},
		{name: "/undo", help: "Revert last file change", handler: runUndoCmd},
		{name: "/redo", help: "Restore last undone change", handler: runRedoCmd},
		{name: "/export", help: "Save chat as Markdown", handler: runExportCmd},
		{name: "/export-claude", help: "Append chat to Claude Code JSONL", handler: runExportClaudeCmd},
		{name: "/new", aliases: []string{"/clear"}, help: "Start a fresh session", handler: runNewCmd},
		{name: "/thinking", help: "Toggle visibility of agent thoughts", handler: runThinkingCmd},
		{name: "/display", usage: "/display [full|balanced|quiet]", help: "Show or set the chat display preset (thinking block defaults)", handler: runDisplayCmd},
		{name: "/effort", usage: "/effort [off|low|med|high|xhigh|max]", help: "Show or set the reasoning effort (thinking budget) level", handler: runEffortCmd},
		{name: "/sound", usage: "/sound [on|off|test]", help: "Show status / toggle terminal bell on task completion", handler: runSoundCmd},
		{name: "/voice", usage: "/voice [status|list|model <id>]", help: "Voice input status, models, and the transcription model (ctrl+x v records)", handler: runVoiceCmd},
		{name: "/details", help: "Toggle tool execution details", handler: runDetailsCmd},
		{name: "/init", usage: "/init [focus]", help: "Analyze project and generate AGENTS.md", handler: runInitCmd},
		{name: "/learn", usage: "/learn [focus]", help: "List project-root skills and guide skill creation/update", handler: runLearnCmd},
		{name: "/doc-sync", usage: "/doc-sync [session|all]", help: "Update AGENTS.md/rules/skills to reflect current changes (small model)", handler: runDocSyncCmd},
		{name: "/help", help: "Show this help", handler: runHelpCmd},
		{name: "/themes", aliases: []string{"/theme"}, usage: "/themes [name]", help: "Choose or switch themes", handler: runThemesCmd},
		{name: "/share", help: "Export a shareable session summary", handler: runShareCmd},
		{name: "/title", usage: "/title [text]", help: "Set session title (no arg = reset to auto-generate)", handler: runTitleCmd},
		{name: "/editor", usage: "/editor [command]", help: "Choose default external editor", handler: runEditorCmd},
		{name: "/editor-mode", usage: "/editor-mode [external|tmux-split|tmux-window]", help: "Set editor open mode", handler: runEditorModeCmd},
		{name: "/sidebar", help: "Toggle sidebar placeholder", handler: runSidebarCmd},
		{name: "/skills", help: "List available skills", handler: runSkillsCmd},
		{name: "/context", help: "Show context window token budget", handler: runContextCmd},
		{name: "/commands", help: "List all available commands (built-in + custom)", handler: runCommandsCmd},
		{name: "/mcp", usage: "/mcp [list|enable <server>|disable <server>|reload]", help: "List or toggle MCP servers", handler: runMCPCmd},
		{name: "/mcp-auth", usage: "/mcp-auth <server>", help: "Authenticate with remote MCP server via OAuth", handler: runMCPAuthCmd},
		{name: "/agent", usage: "/agent <name>", help: "Switch agent (build, plan, review, debug, docs)", handler: runAgentCmd},
		{name: "/permissions", usage: "/permissions [auto-add|auto-remove|mode|auto|model|<tool>]", help: "View or set tool, bash auto-allow, and LLM auto-permissions (model test runs tests)", handler: runPermissionsCmd},
		{name: "/ban", usage: "/ban [list|add <command...>|remove <command...>|clear]", help: "List or manage banned bash command prefixes, including multi-word prefixes; no prefixes are banned by default; /ban clear confirms before wiping them", handler: runBanCmd},
		{name: "/allow", usage: "/allow [list|add <command...>|remove <command...>]", help: "List or manage allowed bash command prefixes, including multi-word prefixes; a bare /allow <cmd> is shorthand for add", handler: runAllowCmd},
		{name: "/yolo", usage: "/yolo [on|off|status]", help: "Toggle YOLO permissions mode", handler: runYoloCmd},
		{name: "/auto-share", usage: "/auto-share [on|off|status]", help: "Auto share on start: share this session's web UI over Tailscale at launch instead of opening the Share dialog (tailnet-only, never public). Takes effect on the next launch", handler: runAutoShareCmd},
		{name: "/sandbox", usage: "/sandbox [on|off|status]", help: "Sandbox: runs shell commands without prompts, but the OS blocks writes outside the workspace/allowed dirs, and touching secrets (auth.json, ~/.ssh, .env) or config still asks. Network stays open — write protection, not full containment", handler: runSandboxCmd},
		{name: "/small-model", usage: "/small-model [model]", help: "Show or switch the small model (used for lightweight tasks)", handler: runSmallModelCmd},
		{name: "/explorer-model", usage: "/explorer-model [status|enable|disable|model [name]]", help: "Show or switch the explorer agent (explore/scout) model; falls back to small model, then main model", handler: runExplorerModelCmd},
		{name: "/context-model", usage: "/context-model [status|enable|disable|model [name]]", help: "Show or switch the context agent (context/doc-sync) model; falls back to small model, then main model", handler: runContextModelCmd},
		{name: "/github", usage: "/github <action> [args]", help: "GitHub actions (pr, issue, workflow)", handler: runGitHubCmd},
		{name: "/usage", usage: "/usage [hour|day|week|month|last-month|last-3-month|all]", help: "Show LLM token usage summary by model and date range", handler: runUsageCmd},
		{name: "/plugin", usage: "/plugin [list|install <url[@ref]|skill|@tanstack/intent>|remove <name>|enable <name>|disable <name>|info <name>|create <name> [desc]|sync [name]|update [name]|tools [name]|confirm|cancel]", help: "List, install, update, or sync plugins; install a bundled skill name into ~/.claude/skills; 'install @tanstack/intent' fetches the latest TanStack Intent skills and lets you pick which to install; 'tools' detects/installs CLI utilities (fd, rg, fzf, eza, bat, grep)", handler: runPluginCmd},
		{name: "/tools", aliases: []string{"/tool"}, usage: "/tools [name]", help: "Detect/install CLI utilities (fd, rg, fzf, eza, bat, grep); bare lists status, with name installs it", handler: runToolsCmd},
		{name: "/review", usage: "/review [file|commit|branch|pr]", help: "AI code review with actionable findings", handler: runReviewCmd},
		{name: "/rc", aliases: []string{"/remote-control"}, usage: "/rc [port|off]", help: "Start/stop web UI to remote-control this session", handler: runRemoteControlCmd},
		{name: "/ide", usage: "/ide [claude|off|status]", help: "Connect to VS Code (Claude Code extension) for live file/selection context", handler: runIDECmd},
		{name: "/max-step", aliases: []string{"/max-steps"}, usage: "/max-step [n]", help: "Show or set the max tool-call steps before auto-summary", handler: runMaxStepCmd},
		{name: "/agents", usage: "/agents [status|limit <n>]", help: "Show active/queued subagents, or set max concurrent subagents (0 = unlimited)", handler: runAgentsCmd},
		{name: "/mask", usage: "/mask [on|off|status|mode [lenient|full]|model [name]|pii [on|off <group>|none]|list]", help: "Show secret/PII redaction status, manage the tier-2 model, opt into PII groups, or list secrets", handler: runMaskCmd},
		{name: "/mem", usage: "/mem [on|off|status|update [user|project|global] [focus]]", help: "Toggle memory context injection, inspect memory files, or update a memory scope", handler: runMemCmd},
		{name: "/paths", help: "Show all relevant filesystem paths: root, extra allowed paths, config files, and data directories", handler: runPathsCmd},
		{name: "/btw", aliases: []string{"/by-the-way"}, usage: "/btw <message>", help: "Add a quick aside to the conversation (by the way)", handler: runBtwCmd},
		{name: "/cd", aliases: []string{"/cwd"}, usage: "/cd <path>", help: "Change the project root to another directory", handler: runCdCmd},
		{name: "/add-dir", aliases: []string{"/add-dirs"}, usage: "/add-dir <path>", help: "Add a directory to extra allowed paths so the agent can work with files there", handler: runAddDirCmd},
		{name: "/upload", aliases: []string{"/uploads"}, usage: "/upload [path]", help: "Show or set the file upload directory used by /api/uploads", handler: runUploadCmd},
		{name: "/search", aliases: []string{"/find"}, usage: "/search <query>", help: "Find a message by keyword (opens the in-chat find bar)", handler: runSearchCmd},
		{name: "/discover", usage: "/discover [enable|disable|status|model [name]|ignore [add|remove|clear] [path]]", help: "Enable/disable retrieval-based skill/MCP discovery, show status, choose the query-embedding model, or manage ignored paths", handler: runDiscoverCmd},
		{name: "/localmodel", usage: localModelUsage,
			help:    "Manage locally-run chat/completion model instances (e.g. Bonsai 8B 1-bit) that LM Studio can't serve",
			handler: runLocalModelCmd},
		{name: "/localserver", usage: "/localserver [status|fix|reinstall|path]", help: "Inspect or repair the cached local embed server (llama-server) binary; fix reinstalls it", handler: runLocalServerCmd},
		{name: "/docs", aliases: []string{"/doc-mode"}, usage: "/docs [on|off|status|init|update|cleanup]", help: "Manage documentation-first development and OKF knowledge bundle: on/off toggle, status show counts, init create bundle, update force maintenance, cleanup remove deprecated docs", handler: runDocsCmd},
		{name: "/orchestrate", usage: "/orchestrate <goal>", help: "Run the multi-agent orchestration pipeline on a coding goal", handler: runOrchestrateCmd},
		{name: "/autocontinue", usage: "/autocontinue [on|off|status|model [name]]", help: "Auto-resume any turn cut off by /max-step (or judged interrupted by an optional judge model — chat YES/NO or typesafe decision-only), across TUI and web turns", handler: runAutoContinueCmd},
		{name: "/goal", usage: "/goal [<condition> | clear]", help: "Keep working toward a condition: a judge checks after every turn and resumes until it is met, impossible, or paused. No args shows status; clear removes it", handler: runGoalCmd},
		{name: "/ocr", usage: "/ocr [status|enable|disable|model [name]]", help: "Show OCR status, toggle OCR, or set the OCR model (from LM Studio)", handler: runOcrCmd},
		{name: "/computer", usage: "/computer [status|enable|disable]", help: "Show computer-use status or enable/disable desktop control for new sessions", handler: runComputerCmd},
		{name: "/image", usage: "/image [status|enable|disable|model [provider/model]]", help: "Show imagegen status, toggle image generation, or set the image model/provider", handler: runImageCmd},
		{name: "/video", usage: "/video [status|enable|disable|model <id>|aspect 16:9|9:16|resolution 360p|720p|1080p|4k|timeout <s>]", help: "Show videogen status, toggle video generation (Gemini Omni Flash), or set its model/aspect/resolution/timeout", handler: runVideoCmd},
		{name: "/audio", usage: "/audio [status|enable|disable|model <id>|voice <name>|timeout <s>]", help: "Show audiogen status, toggle speech generation (Gemini TTS), or set its model/voice/timeout", handler: runAudioCmd},
		{name: "/cron", usage: "/cron [list|describe <id>|remove <id>|add <kind> <args> <message...>]", help: "Manage scheduled jobs (see docs/scheduled-jobs.md). Jobs fire in the long-lived serve/web/desktop host, not the TUI.", handler: runCronCmd},
		{name: "/fake-agent", usage: "/fake-agent [name|status]", help: "Show or switch the harness identity the LLM loop presents (ocode, opencode, claude-code, cline, kilo-code, codex); default ocode", handler: runFakeAgentCmd},
		{name: "/exit", aliases: []string{"/quit", "/q"}, help: "Quit the app", handler: runExitCmd},
	}

	commandLookup = make(map[string]*commandSpec, len(commandSpecs))
	for i := range commandSpecs {
		spec := &commandSpecs[i]
		commandLookup[spec.name] = spec
		for _, alias := range spec.aliases {
			commandLookup[alias] = spec
		}
	}

	commandHelpOutput = buildCommandHelpText(commandSpecs)
	refreshCustomCommands(nil, "", "")
}

func lookupCommand(name string) *commandSpec {
	return commandLookup[name]
}

func commandNames() []string {
	names := make([]string, 0, len(commandSpecs)+len(loadedCustomCommands))
	for _, spec := range commandSpecs {
		names = append(names, spec.name)
	}
	for _, cmd := range loadedCustomCommands {
		names = append(names, "/"+cmd.Name)
	}
	return names
}

func commandDisplayName(spec commandSpec) string {
	name := spec.name
	if spec.usage != "" {
		name = spec.usage
	}
	if len(spec.aliases) == 0 {
		return name
	}
	parts := append([]string{name}, spec.aliases...)
	return strings.Join(parts, ", ")
}

func autocompleteSlashInput(m *model, text string) []string {
	if !strings.HasPrefix(text, "/") {
		return nil
	}

	if strings.HasSuffix(text, " ") {
		cmd := strings.TrimSpace(text)
		spec := lookupCommand(cmd)
		if spec != nil && spec.takesModelArg {
			return modelSuggestions(m)
		}
		return nil
	}

	prefix := strings.TrimSpace(text)
	suggestions := slashSuggestions(prefix)
	matches := make([]string, 0, len(suggestions))
	for _, s := range suggestions {
		matches = append(matches, s.name)
	}
	if prefix == "/m" {
		for i, name := range matches {
			if name == "/models" {
				copy(matches[1:i+1], matches[0:i])
				matches[0] = name
				break
			}
		}
	}
	return matches
}

func modelSuggestions(m *model) []string {
	// Called on the main loop during slash-input autocomplete — use the cached
	// variant so we never block on a network fetch.
	return agent.AllProviderModelsCached()
}

func commandHelpText() string {
	return commandHelpOutput
}

func buildCommandHelpText(specs []commandSpec) string {
	var b strings.Builder
	b.WriteString("Available Commands:\n")
	for _, spec := range specs {
		if spec.help == "" {
			continue
		}
		fmt.Fprintf(&b, "%-20s : %s\n", commandDisplayName(spec), spec.help)
	}
	b.WriteString("\nShortcuts:\n")
	b.WriteString("!command       : Prefix the input with ! to run a shell command (double-esc exits shell mode)\n")
	b.WriteString("@path          : Reference a file (attach an image, or pass the path to the model)\n")
	b.WriteString("Enter          : Send message\n")
	b.WriteString("Shift+Enter    : New line in input\n")
	b.WriteString("Up/Down        : Navigate input history\n")
	b.WriteString("Alt+Up/Down    : Jump between your messages in the transcript\n")
	b.WriteString("Tab            : Autocomplete slash commands\n")
	b.WriteString("Shift+Tab      : Toggle agent strip focus (cycle through running agents)\n")
	b.WriteString("Ctrl+P         : Search and open files\n")
	b.WriteString("Ctrl+X         : Leader key for quick actions (u:undo, r:redo, n:new, l:list, c:compact, t:thinking level)\n")
	b.WriteString("Ctrl+D         : Cycle thinking effort level (off -> low -> med -> high)\n")
	b.WriteString("Ctrl+B         : Move running bash command to background\n")
	b.WriteString("Ctrl+G         : Open process list\n")
	b.WriteString("Ctrl+O         : Toggle YOLO permissions mode\n")
	b.WriteString("Ctrl+Y         : Retry last LLM timeout or I/O error\n")
	b.WriteString("Ctrl+C         : Clear input / Cancel / Quit (double-tap to quit)\n")
	b.WriteString("Esc            : Close popup / Exit shell mode / Cancel detail view\n")
	b.WriteString("\nPermission examples:\n")
	b.WriteString("/permissions bash:git allow\n")
	b.WriteString("/permissions auto-add jq\n")
	b.WriteString("/permissions auto-remove jq\n")
	b.WriteString("/permissions mode sed mutating\n")
	return b.String()
}

func runModelCmd(m *model, args []string) tea.Cmd {
	return m.handleModelCmd(args)
}

func runConnectCmd(m *model, args []string) tea.Cmd {
	m.handleConnectCmd(args)
	return nil
}

func runSessionCmd(m *model, args []string) tea.Cmd {
	return m.handleSessionCmd(args)
}

func runCompactCmd(m *model, args []string) tea.Cmd {
	m.handleCompactCmd(args)
	return nil
}

func runRecapCmd(m *model, args []string) tea.Cmd {
	return m.handleRecapCmd(args)
}

func runDocSyncCmd(m *model, args []string) tea.Cmd {
	return m.handleDocSyncCmd(args)
}

func runLSPCmd(m *model, args []string) tea.Cmd {
	m.handleLSPCmd(args)
	return nil
}

func runUndoCmd(m *model, args []string) tea.Cmd {
	m.handleUndoCmd(args)
	return nil
}

func runRedoCmd(m *model, args []string) tea.Cmd {
	m.handleRedoCmd(args)
	return nil
}

func runExportCmd(m *model, args []string) tea.Cmd {
	m.handleExportCmd(args)
	return nil
}

func runExportClaudeCmd(m *model, args []string) tea.Cmd {
	m.handleExportClaudeCmd(args)
	return nil
}

func runNewCmd(m *model, args []string) tea.Cmd {
	return m.handleNewCmd(args)
}

func runResetIDCmd(m *model, args []string) tea.Cmd {
	m.handleResetIDCmd(args)
	return nil
}

func runThinkingCmd(m *model, args []string) tea.Cmd {
	m.handleThinkingCmd(args)
	return nil
}

func runDisplayCmd(m *model, args []string) tea.Cmd {
	m.handleDisplayCmd(args)
	return nil
}

func runEffortCmd(m *model, args []string) tea.Cmd {
	m.handleEffortCmd(args)
	return nil
}

func runModelsCmd(m *model, args []string) tea.Cmd {
	return m.handleModelsCmd(args)
}

func runAdvisorCmd(m *model, args []string) tea.Cmd {
	return m.handleAdvisorCmd(args)
}

func runDetailsCmd(m *model, args []string) tea.Cmd {
	m.handleDetailsCmd(args)
	return nil
}

func runSoundCmd(m *model, args []string) tea.Cmd {
	m.handleSoundCmd(args)
	return nil
}
func runInitCmd(m *model, args []string) tea.Cmd {
	return m.handleInitCmd(args)
}

func runLearnCmd(m *model, args []string) tea.Cmd {
	return m.handleLearnCmd(args)
}

func runHelpCmd(m *model, args []string) tea.Cmd {
	m.handleHelpCmd(args)
	return nil
}

// runSearchCmd opens the in-chat find bar. The optional <query> argument
// prefills the query (matches go straight to the first hit, the same UX
// as ctrl+f then enter). Instant — does not get queued while the agent is
// streaming, so the user can pivot mid-stream.
//
// /search with no args is equivalent to pressing ctrl+f on the chat tab:
// an empty bar opens, ready to type.
func runSearchCmd(m *model, args []string) tea.Cmd {
	if m.activeTab != tabChat {
		// Switch to chat first so the bar is visible.
		m.activeTab = tabChat
		m.chatUnread = false
	}
	prefill := strings.TrimSpace(strings.Join(args, " "))
	m.openChatSearch(prefill)
	return nil
}

func runThemesCmd(m *model, args []string) tea.Cmd {
	m.handleThemesCmd(args)
	return nil
}

func runShareCmd(m *model, args []string) tea.Cmd {
	m.handleShareCmd(args)
	return nil
}

func runTitleCmd(m *model, args []string) tea.Cmd {
	return m.handleTitleCmd(args)
}

func runEditorCmd(m *model, args []string) tea.Cmd {
	return m.handleEditorCmd(args)
}

func runSidebarCmd(m *model, args []string) tea.Cmd {
	m.toggleSidebar()
	return nil
}

func runMCPAuthCmd(m *model, args []string) tea.Cmd {
	if len(args) < 1 {
		return func() tea.Msg {
			return statusMsg{text: "Usage: /mcp-auth <server-name>"}
		}
	}
	serverName := args[0]
	return func() tea.Msg {
		err := m.handleMCPAuth(serverName)
		if err != nil {
			return statusMsg{text: fmt.Sprintf("MCP auth failed: %s", err.Error())}
		}
		return statusMsg{text: fmt.Sprintf("MCP authentication successful for %s", serverName)}
	}
}

func runMCPCmd(m *model, args []string) tea.Cmd {
	action := "list"
	if len(args) > 0 {
		action = strings.ToLower(args[0])
	}
	// Reload must run with an empty in-memory config: that is exactly the case
	// where the on-disk config has servers the running TUI has not read yet.
	reload := action == "reload" || action == "refresh" || action == "restart"
	if !reload && (m.config == nil || len(m.config.MCP) == 0) {
		m.messages = append(m.messages, message{role: roleAssistant, text: "No MCP servers configured in opencode config."})
		return nil
	}
	switch action {
	case "reload", "refresh", "restart":
		cfg, err := config.Load()
		if err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to reload MCP config: %v", err)})
			return nil
		}
		// MergeMCPServers mutates cfg.MCP, so it must run before cfg is assigned.
		m.pluginMCP = plugins.MergeMCPServers(cfg, m.workDir)
		m.config = cfg
		agent.ApplyAgentConfig(cfg)
		reloadCmd := m.rebuildAgentWithExternalTools()
		if reloadCmd == nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Failed to reload MCP servers: no usable model configured. Restart ocode to apply the config."})
			return nil
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Reloading MCP servers..."})
		return reloadCmd
	case "list", "ls", "status":
		m.messages = append(m.messages, message{role: roleAssistant, text: m.renderMCPList()})
		return nil
	case "enable", "on", "disable", "off":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /mcp enable <server> or /mcp disable <server>"})
			return nil
		}
		name := args[1]
		mcpCfg, ok := m.config.MCP[name]
		if !ok {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("MCP server %q not found.", name)})
			return nil
		}
		if plugin, fromPlugin := m.pluginMCP[name]; fromPlugin {
			m.messages = append(m.messages, message{role: roleAssistant, text: plugins.MCPProvidedByPluginMessage(name, plugin)})
			return nil
		}
		enabled := action == "enable" || action == "on"
		if err := config.SaveMCPEnabled(name, enabled); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to update MCP config: %v", err)})
			return nil
		}
		mcpCfg.Enabled = enabled
		m.config.MCP[name] = mcpCfg
		listenCmd := m.rebuildAgentWithExternalTools()
		state := "enabled"
		if !enabled {
			state = "disabled"
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("MCP server %q %s.", name, state)})
		return listenCmd
	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /mcp [list|enable <server>|disable <server>|reload]"})
		return nil
	}
}

func runPluginCmd(m *model, args []string) tea.Cmd {
	action := "list"
	if len(args) > 0 {
		action = strings.ToLower(args[0])
	}

	switch action {
	case "list", "ls", "":
		m.messages = append(m.messages, message{role: roleAssistant, text: m.renderPluginList()})
		return nil

	case "info":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /plugin info <name>"})
			return nil
		}
		name := args[1]
		p, ok := m.config.Plugins[name]
		if !ok {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Plugin %q not found.", name)})
			return nil
		}
		text := fmt.Sprintf("Plugin: %s\nSource: %s\nDir: %s\nEnabled: %v", name, p.Source, p.Dir, p.Enabled)
		for _, pl := range plugins.LoadAllPluginsForProject(m.workDir) {
			if pl.Name == name {
				if pl.Description != "" {
					text += "\nDescription: " + pl.Description
				}
				if len(pl.Tools) > 0 {
					text += "\nTools: " + strings.Join(pl.Tools, ", ")
				}
				if len(pl.Commands) > 0 {
					text += "\nCommands: " + strings.Join(pl.Commands, ", ")
				}
				break
			}
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: text})
		return nil

	case "enable", "on", "disable", "off":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /plugin enable <name> or /plugin disable <name>"})
			return nil
		}
		name := args[1]
		enabled := action == "enable" || action == "on"
		// Builtin opt-in tools (disabled by default, persisted in ocode config).
		if name == "ast" {
			if err := config.SaveOcodeASTPlugin(enabled); err != nil {
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to update ast plugin: %v", err)})
				return nil
			}
			m.config.Ocode.Plugins.AST = enabled
			state := "enabled"
			if !enabled {
				state = "disabled"
			}
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Plugin %q %s (ast-grep structural search/rewrite; requires the ast-grep CLI on PATH). The LSP-backed 'ast' tool is always on when a language server is installed.", name, state)})
			return m.rebuildAgentWithExternalTools()
		}
		if _, ok := m.config.Plugins[name]; !ok {
			// Discovered but never configured (e.g. a Claude Code install):
			// record the choice in ocode's config only — Claude Code's own
			// settings are never written.
			dir := ""
			for _, pl := range plugins.LoadAllPluginsForProject(m.workDir) {
				if pl.Name == name {
					dir = pl.Dir
					break
				}
			}
			if dir == "" {
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Plugin %q not found.", name)})
				return nil
			}
			pc := config.PluginConfig{Dir: dir, Enabled: enabled}
			if err := config.SavePlugin(name, pc); err != nil {
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to update plugin config: %v", err)})
				return nil
			}
			if m.config.Plugins == nil {
				m.config.Plugins = map[string]config.PluginConfig{}
			}
			m.config.Plugins[name] = pc
		} else if err := config.SavePluginEnabled(name, enabled); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to update plugin config: %v", err)})
			return nil
		}
		p := m.config.Plugins[name]
		p.Enabled = enabled
		m.config.Plugins[name] = p
		m.refreshCustomCommands()
		state := "enabled"
		if !enabled {
			state = "disabled"
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Plugin %q %s.", name, state)})
		return m.rebuildAgentWithExternalTools()

	case "create":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /plugin create <name> [description]"})
			return nil
		}
		name := args[1]
		desc := ""
		if len(args) > 2 {
			desc = strings.Join(args[2:], " ")
		}
		return func() tea.Msg { return pluginCreateMsg{name: name, description: desc} }

	case "install":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /plugin install <github.com/user/repo[@ref] | bundled-skill | @tanstack/intent>"})
			return nil
		}
		source := args[1]
		// The latest @tanstack/intent is fetched from npm and its skills are
		// offered as a checklist. It is matched before the bundled and git
		// installers, which would both reject it.
		if source == skill.IntentPackageName {
			return func() tea.Msg { return pluginIntentListMsg{} }
		}
		// A bare name is a bundled skill, installed into ~/.claude/skills.
		// It never falls through to the GitHub installer.
		if skill.IsBundledSkillRef(source) {
			return func() tea.Msg {
				out, err := skill.InstallBundledToClaude(source)
				if err != nil {
					return skillsOutputMsg{text: fmt.Sprintf("/plugin install %s: %v", source, err)}
				}
				return skillsOutputMsg{text: out}
			}
		}
		ref := ""
		if at := strings.LastIndex(source, "@"); at > 0 {
			ref = source[at+1:]
			source = source[:at]
		}
		return func() tea.Msg { return pluginInstallMsg{source: source, ref: ref} }

	case "remove":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /plugin remove <name>"})
			return nil
		}
		return func() tea.Msg { return pluginRemoveMsg{name: args[1]} }

	case "update", "upgrade":
		if len(args) < 2 {
			// Update all plugins.
			return func() tea.Msg { return pluginUpdateAllMsg{} }
		}
		name := args[1]
		cfg, ok := m.config.Plugins[name]
		if !ok {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Plugin %q not found.", name)})
			return nil
		}
		return func() tea.Msg {
			return pluginUpdateMsg{name: name, source: cfg.Source, ref: cfg.Ref}
		}

	case "sync":
		if len(args) < 2 {
			// Sync all plugins.
			return func() tea.Msg { return pluginSyncAllMsg{} }
		}
		name := args[1]
		cfg, ok := m.config.Plugins[name]
		if !ok {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Plugin %q not found.", name)})
			return nil
		}
		return func() tea.Msg {
			return pluginSyncMsg{name: name, source: cfg.Source, ref: cfg.Ref}
		}

	case "tools":
		// /plugin tools [name] — detect/install common CLI utilities
		// (fd, rg, fzf, eza, bat, grep) for the current platform.
		// Bare invocation lists every tool with detected status and the
		// platform's package manager; with a name it installs that tool.
		emitCliToolsProgress(m, args[1:])
		return runCliToolsCmd(args[1:])

	case "confirm":
		if m.pendingPluginInstall == nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: "No pending plugin install."})
			return nil
		}
		pending := m.pendingPluginInstall
		m.pendingPluginInstall = nil
		return func() tea.Msg {
			if err := plugins.RunOnInstall(pending.dirName, pending.p); err != nil {
				return pluginInstalledMsg{source: pending.source, err: err}
			}
			if err := plugins.AutoRegisterMCP(pending.dirName, pending.p); err != nil {
				return pluginInstalledMsg{source: pending.source, err: err}
			}
			cfg := config.PluginConfig{Source: pending.source, Ref: pending.ref, Dir: pending.dirName, Enabled: true}
			if err := config.SavePlugin(pending.p.Name, cfg); err != nil {
				return pluginInstalledMsg{source: pending.source, err: err}
			}
			return pluginInstalledMsg{name: pending.p.Name, source: pending.source, ref: pending.ref, dir: pending.dirName}
		}

	case "cancel":
		if m.pendingPluginInstall == nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: "No pending plugin install."})
			return nil
		}
		pending := m.pendingPluginInstall
		m.pendingPluginInstall = nil
		if err := plugins.Remove(pending.dirName); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Warning: could not clean up plugin dir %s: %v", pending.dirName, err)})
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Plugin install cancelled."})
		return nil

	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /plugin [list|install <url[@ref]>|remove <name>|enable <name>|disable <name>|info <name>|create <name> [desc]|sync [name]|update [name]|tools [name]|confirm|cancel]  — 'tools' detects/installs CLI utilities (fd, rg, fzf, eza, bat, grep)"})
		return nil
	}
}

// runCliToolsCmd is the shared handler for CLI utility detection/installation.
// Both /tools [name] and /plugin tools [name] route here so /tools rg
// is not misinterpreted as a plugin action. Bare invocation lists every
// tool with detected status; with a name it installs that tool.
// The documented syntax is exactly `/tools <name>` (no verb, no slashes:
// `/tools/eza install` is rejected with a visible usage message by the
// caller — see handleCommand's /tools/ prefix guard).
func runCliToolsCmd(args []string) tea.Cmd {
	if len(args) < 1 {
		return func() tea.Msg { return clitoolListMsg{statuses: clitools.DetectAll()} }
	}
	name := args[0]
	return func() tea.Msg {
		res := clitools.Install(name)
		return clitoolInstalledMsg{name: name, result: res}
	}
}

// emitCliToolsProgress prints an immediate "Installing …" line so a slow
// package-manager run (brew can take minutes) never looks silent while the
// async install tea.Cmd works. List (no args) needs no progress line.
func emitCliToolsProgress(m *model, args []string) {
	if len(args) < 1 || m == nil {
		return
	}
	name := args[0]
	if _, ok := clitools.FindTool(name); !ok {
		return
	}
	pm := clitools.Manager()
	if pm == "" {
		return
	}
	m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Installing %s via %s… (output will follow when done)", name, pm)})
	m.rerenderTranscriptAndMaybeScroll()
}

// runToolsCmd handles the top-level /tools (alias /tool) command.
func runToolsCmd(m *model, args []string) tea.Cmd {
	emitCliToolsProgress(m, args)
	return runCliToolsCmd(args)
}

func runExitCmd(m *model, args []string) tea.Cmd {
	// Cleanup runs post-Run (tui.go's deferred cleanupProgramModel), not here:
	// see the cleanupRequestMsg comment in model.go for why it must not block
	// this goroutine.
	return tea.Quit
}

func runAgentCmd(m *model, args []string) tea.Cmd {
	if len(args) == 0 {
		var b strings.Builder
		b.WriteString("Available agents:\n")
		for _, spec := range agent.PrimaryAgentSpecs() {
			current := ""
			if m.agent != nil && m.agent.Spec() != nil && m.agent.Spec().Name == spec.Name {
				current = " (active)"
			}
			b.WriteString(fmt.Sprintf("  %-10s %s%s\n", spec.Name, spec.Description, current))
		}
		b.WriteString("\nUse '/agent <name>' to switch. Press Tab to cycle.")
		m.messages = append(m.messages, message{role: roleAssistant, text: b.String()})
		return nil
	}
	m.switchAgent(args[0])
	return nil
}

func runPermissionsCmd(m *model, args []string) tea.Cmd {
	usage := "Usage: /permissions [<tool> <allow|deny|ask> | bash:<prefix> <allow|deny|ask> | auto-add <prefix> | auto-remove <prefix> | mode <prefix> <read_only|mutating|never_auto> | auto <on|off|status|prompt <status|install|upgrade|edit>> | model [test|<provider/model>|auto]]"
	if len(args) == 0 {
		if m.agent == nil || m.agent.Permissions() == nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: "No permission manager configured.\n\n" + usage})
			return nil
		}
		rules := m.agent.Permissions().Rules()
		if len(rules) == 0 {
			autoEnabled := m.agent.Permissions().AutoPermissionEnabled()
			autoStatus := map[bool]string{true: "on", false: "off"}[autoEnabled]
			msg := fmt.Sprintf("Permission mode: %s\nLLM auto-allow: %s\n\nNo permission rules configured. All tools allowed by default.\n\n%s", m.agent.Permissions().Mode(), autoStatus, usage)
			m.messages = append(m.messages, message{role: roleAssistant, text: msg})
			return nil
		}
		var b strings.Builder
		b.WriteString(fmt.Sprintf("Permission mode: %s\n", m.agent.Permissions().Mode()))
		autoEnabled := m.agent.Permissions().AutoPermissionEnabled()
		b.WriteString(fmt.Sprintf("LLM auto-allow: %s\n\n", map[bool]string{true: "on", false: "off"}[autoEnabled]))
		b.WriteString("Tool permission rules:\n")
		ruleNames := make([]string, 0, len(rules))
		for toolName := range rules {
			ruleNames = append(ruleNames, toolName)
		}
		sort.Strings(ruleNames)
		for _, toolName := range ruleNames {
			level := rules[toolName]
			b.WriteString(fmt.Sprintf("  %-20s %s\n", toolName, level))
		}
		prefixRules := m.agent.Permissions().BashPrefixRules()
		if len(prefixRules) > 0 {
			b.WriteString("\nBash prefix rules:\n")
			prefixNames := make([]string, 0, len(prefixRules))
			for prefix := range prefixRules {
				prefixNames = append(prefixNames, prefix)
			}
			sort.Strings(prefixNames)
			for _, prefix := range prefixNames {
				level := prefixRules[prefix]
				b.WriteString(fmt.Sprintf("  %-20s %s\n", prefix, level))
			}
		}
		auto := m.agent.Permissions().BashAutoAllowPrefixes()
		sort.Strings(auto)
		if len(auto) > 0 {
			b.WriteString("\nBash auto-allow prefixes:\n")
			for _, prefix := range auto {
				b.WriteString(fmt.Sprintf("  %s\n", prefix))
			}
		}
		modes := m.agent.Permissions().BashPrefixModes()
		if len(modes) > 0 {
			modeNames := make([]string, 0, len(modes))
			for prefix := range modes {
				modeNames = append(modeNames, prefix)
			}
			sort.Strings(modeNames)
			b.WriteString("\nBash prefix modes:\n")
			for _, prefix := range modeNames {
				b.WriteString(fmt.Sprintf("  %-20s %s\n", prefix, modes[prefix]))
			}
		}
		b.WriteString("\n" + usage)
		m.messages = append(m.messages, message{role: roleAssistant, text: b.String()})
		return nil
	}
	if m.agent == nil || m.agent.Permissions() == nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: "No permission manager configured."})
		return nil
	}
	if len(args) >= 1 {
		action := strings.ToLower(args[0])
		switch action {
		case "auto-add":
			if len(args) < 2 {
				m.messages = append(m.messages, message{role: roleAssistant, text: usage})
				return nil
			}
			prefix := strings.TrimSpace(args[1])
			if prefix == "" {
				m.messages = append(m.messages, message{role: roleAssistant, text: usage})
				return nil
			}
			m.agent.Permissions().SetBashAutoAllowPrefix(prefix, true)
			if m.permDirty.bashAutoAllow == nil {
				m.permDirty.bashAutoAllow = make(map[string]bool)
			}
			m.permDirty.bashAutoAllow[prefix] = true
			m.persistPermissions()
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Added bash auto-allow prefix %q.", prefix)})
			return nil
		case "auto-remove":
			if len(args) < 2 {
				m.messages = append(m.messages, message{role: roleAssistant, text: usage})
				return nil
			}
			prefix := strings.TrimSpace(args[1])
			if prefix == "" {
				m.messages = append(m.messages, message{role: roleAssistant, text: usage})
				return nil
			}
			m.agent.Permissions().SetBashAutoAllowPrefix(prefix, false)
			if m.permDirty.bashAutoAllow == nil {
				m.permDirty.bashAutoAllow = make(map[string]bool)
			}
			m.permDirty.bashAutoAllow[prefix] = false
			m.persistPermissions()
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Removed bash auto-allow prefix %q.", prefix)})
			return nil
		case "mode":
			if len(args) < 3 {
				m.messages = append(m.messages, message{role: roleAssistant, text: usage})
				return nil
			}
			prefix := strings.TrimSpace(args[1])
			mode := strings.TrimSpace(args[2])
			if !m.agent.Permissions().SetBashPrefixMode(prefix, mode) {
				m.messages = append(m.messages, message{role: roleAssistant, text: "Invalid mode. Use read_only, mutating, or never_auto."})
				return nil
			}
			if m.permDirty.bashPrefixMode == nil {
				m.permDirty.bashPrefixMode = make(map[string]string)
			}
			m.permDirty.bashPrefixMode[prefix] = mode
			m.persistPermissions()
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Set bash prefix mode for %q to %q.", prefix, mode)})
			return nil
		case "auto":
			if len(args) < 2 {
				m.messages = append(m.messages, message{role: roleAssistant, text: usage})
				return nil
			}
			sub := strings.ToLower(args[1])
			switch sub {
			case "on", "true", "yes", "1":
				m.agent.Permissions().SetAutoPermissionEnabled(true)
				m.permDirty.autoEnabled = true
				m.persistPermissions()
				m.messages = append(m.messages, message{role: roleAssistant, text: "LLM auto-allow enabled."})
			case "off", "false", "no", "0":
				m.agent.Permissions().SetAutoPermissionEnabled(false)
				m.permDirty.autoEnabled = true
				m.persistPermissions()
				m.messages = append(m.messages, message{role: roleAssistant, text: "LLM auto-allow disabled."})
			case "status":
				enabled := m.agent.Permissions().AutoPermissionEnabled()
				status := map[bool]string{true: "on", false: "off"}[enabled]
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("LLM auto-allow is %s.", status)})
			case "prompt":
				if len(args) >= 3 && strings.ToLower(args[2]) == "edit" {
					if err := config.EnsureCustomAutoPermissionPromptFile(); err != nil {
						m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to create custom auto-permission prompt file: %v", err)})
						return nil
					}
					path, err := config.CustomAutoPermissionPromptFilePath()
					if err != nil {
						m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to resolve custom auto-permission prompt path: %v", err)})
						return nil
					}
					return m.openPathInEditorCmd(path)
				}
				m.messages = append(m.messages, message{role: roleAssistant, text: runAutoPermissionPromptCmd(args[2:])})
			default:
				m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /permissions auto <on|off|status|prompt <status|install|upgrade|edit>>"})
			}
			return nil
		case "model":
			return m.handlePermissionModelCmd(args[1:])
		case "grants":
			if m.agent == nil || m.agent.Permissions() == nil {
				m.messages = append(m.messages, message{role: roleAssistant, text: "No permission manager configured."})
				return nil
			}
			pm := m.agent.Permissions()
			cfg := pm.AutoPermissionConfig()
			grants := []config.AutoGrant{}
			if cfg != nil {
				grants = cfg.Grants
			}
			if len(args) >= 2 && strings.ToLower(args[1]) == "remove" {
				if len(args) < 3 {
					m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /permissions grants remove <N>"})
					return nil
				}
				n, err := strconv.Atoi(strings.TrimSpace(args[2]))
				if err != nil || n < 1 || n > len(grants) {
					m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Invalid grant number. Use 1..%d.", len(grants))})
					return nil
				}
				target := grants[n-1]
				if err := config.RemoveAutoGrant(target); err != nil {
					m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to revoke grant: %v", err)})
					return nil
				}
				pm.RemoveAutoGrant(n - 1)
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Revoked whitelisted script grant %d (%s).", n, target.EntrypointPath)})
				return nil
			}
			if len(grants) == 0 {
				m.messages = append(m.messages, message{role: roleAssistant, text: "No whitelisted interpreter scripts.\n\nUsage: /permissions grants remove <N>"})
				return nil
			}
			var b strings.Builder
			b.WriteString("Whitelisted interpreter scripts:\n")
			for i, g := range grants {
				sha := g.EntrypointSHA256
				if len(sha) > 12 {
					sha = sha[:12]
				}
				b.WriteString(fmt.Sprintf("  %d. %s  %s  %s%s\n", i+1, g.Language, g.EntrypointPath, sha, func() string {
					if g.Destructive {
						return "  [destructive]"
					}
					return ""
				}()))
			}
			b.WriteString("\nRevoke with: /permissions grants remove <N>")
			m.messages = append(m.messages, message{role: roleAssistant, text: b.String()})
			return nil
		}
	}
	if len(args) >= 2 {
		toolName := args[0]
		level := agent.PermissionLevel(args[1])
		if level != agent.PermissionAllow && level != agent.PermissionDeny && level != agent.PermissionAsk {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Invalid permission level. Use: allow, deny, or ask."})
			return nil
		}
		if strings.HasPrefix(toolName, "bash:") {
			prefix := strings.TrimSpace(strings.TrimPrefix(toolName, "bash:"))
			// Validate before the setter, not after: SetBashPrefixRule SILENTLY
			// discards a rule it refuses (a blanket `git` allow, an empty prefix),
			// so reporting success here used to persist nothing — the same bug
			// the HTTP write paths just lost. Shared with the server so both
			// surfaces accept and reject exactly the same rules.
			if err := agent.ValidateBashPrefixRule(prefix, level); err != nil {
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Cannot set bash rule %q: %v", prefix, err)})
				return nil
			}
			m.agent.Permissions().SetBashPrefixRule(prefix, level)
			if m.permDirty.bashPrefixes == nil {
				m.permDirty.bashPrefixes = make(map[string]string)
			}
			m.permDirty.bashPrefixes[prefix] = string(level)
		} else {
			m.setToolPermission(toolName, level)
		}
		m.persistPermissions()
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Set %s permission for %q to %s.", level, toolName, level)})
		return nil
	}
	m.messages = append(m.messages, message{role: roleAssistant, text: usage})
	return nil
}

func runBanCmd(m *model, args []string) tea.Cmd {
	usage := "Usage: /ban [list|add <command...>|remove <command...>|clear]"
	if m.agent == nil || m.agent.Permissions() == nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: "No permission manager configured.\n\n" + usage})
		return nil
	}
	pm := m.agent.Permissions()
	if len(args) == 0 || strings.EqualFold(strings.TrimSpace(args[0]), "list") {
		banned := pm.BashBannedPrefixes()
		var b strings.Builder
		b.WriteString("Banned bash command prefixes:\n")
		if len(banned) == 0 {
			b.WriteString("  (none)\n")
		} else {
			for _, prefix := range banned {
				b.WriteString(fmt.Sprintf("  %s\n", prefix))
			}
		}
		b.WriteString("\n" + usage)
		m.messages = append(m.messages, message{role: roleAssistant, text: b.String()})
		return nil
	}

	action := strings.ToLower(strings.TrimSpace(args[0]))
	prefix := ""
	switch action {
	case "clear":
		if len(args) != 1 {
			m.messages = append(m.messages, message{role: roleAssistant, text: usage})
			return nil
		}
		m.banClearConfirm = true
		return nil
	case "add", "remove":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: usage})
			return nil
		}
		prefix = strings.TrimSpace(strings.Join(args[1:], " "))
	default:
		prefix = strings.TrimSpace(strings.Join(args, " "))
		action = "add"
	}
	if prefix == "" {
		m.messages = append(m.messages, message{role: roleAssistant, text: usage})
		return nil
	}

	level := agent.PermissionDeny
	msg := fmt.Sprintf("Banned bash command prefix %q.", prefix)
	existing, found := pm.BashPrefixRules()[prefix]
	if action == "remove" && (!found || existing != agent.PermissionDeny) {
		// Only a ban is removable here; an allow rule on the same prefix
		// belongs to /allow and the Settings editor.
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("%q is not a banned bash prefix.", prefix)})
		return nil
	}
	if action == "add" && found && existing == agent.PermissionDeny {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Bash command prefix %q is already banned.", prefix)})
		return nil
	}
	if action == "add" && found && existing == agent.PermissionAllow {
		msg = fmt.Sprintf("Banned bash command prefix %q (replaced its allow rule).", prefix)
	}
	if action == "remove" {
		// Unban is a DELETE, matching the Settings editor's Remove and
		// config.DeleteBashPrefixRule. Downgrading to "ask" left an inert rule
		// behind that outlived the ban and still appeared in /permissions.
		pm.RemoveBashPrefixRule(prefix)
		// A set queued earlier in this session for the same prefix is
		// superseded; last write wins.
		delete(m.permDirty.bashPrefixes, prefix)
		if m.permDirty.bashPrefixRemovals == nil {
			m.permDirty.bashPrefixRemovals = make(map[string]bool)
		}
		m.permDirty.bashPrefixRemovals[prefix] = true
		m.persistPermissions()
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Removed bash rule for %q — it now follows the default policy.", prefix)})
		return nil
	}
	if m.permDirty.bashPrefixes == nil {
		m.permDirty.bashPrefixes = make(map[string]string)
	}
	pm.SetBashPrefixRule(prefix, level)
	m.permDirty.bashPrefixes[prefix] = string(level)
	delete(m.permDirty.bashPrefixRemovals, prefix)
	m.persistPermissions()
	m.messages = append(m.messages, message{role: roleAssistant, text: msg})
	return nil
}

func runAllowCmd(m *model, args []string) tea.Cmd {
	usage := "Usage: /allow [list|add <command...>|remove <command...>]"
	if m.agent == nil || m.agent.Permissions() == nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: "No permission manager configured.\n\n" + usage})
		return nil
	}
	pm := m.agent.Permissions()
	if len(args) == 0 || strings.EqualFold(strings.TrimSpace(args[0]), "list") {
		allowed := pm.BashAllowedPrefixes()
		var b strings.Builder
		b.WriteString("Allowed bash command prefixes:\n")
		if len(allowed) == 0 {
			b.WriteString("  (none)\n")
		} else {
			for _, prefix := range allowed {
				b.WriteString(fmt.Sprintf("  %s\n", prefix))
			}
		}
		b.WriteString("\n" + usage)
		m.messages = append(m.messages, message{role: roleAssistant, text: b.String()})
		return nil
	}

	action := strings.ToLower(strings.TrimSpace(args[0]))
	prefix := ""
	switch action {
	case "add", "remove":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: usage})
			return nil
		}
		prefix = strings.TrimSpace(strings.Join(args[1:], " "))
	default:
		prefix = strings.TrimSpace(strings.Join(args, " "))
		action = "add"
	}
	if prefix == "" {
		m.messages = append(m.messages, message{role: roleAssistant, text: usage})
		return nil
	}

	existing, found := pm.BashPrefixRules()[prefix]
	if action == "remove" {
		// Only an allow rule is removable here; a ban or ask rule on the same
		// prefix belongs to /ban and the Settings editor.
		if !found || existing != agent.PermissionAllow {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("%q is not an allowed bash prefix.", prefix)})
			return nil
		}
		pm.RemoveBashPrefixRule(prefix)
		delete(m.permDirty.bashPrefixes, prefix)
		if m.permDirty.bashPrefixRemovals == nil {
			m.permDirty.bashPrefixRemovals = make(map[string]bool)
		}
		m.permDirty.bashPrefixRemovals[prefix] = true
		m.persistPermissions()
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Removed bash rule for %q — it now follows the default policy.", prefix)})
		return nil
	}
	if found && existing == agent.PermissionAllow {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Bash command prefix %q is already allowed.", prefix)})
		return nil
	}
	// SetBashPrefixRule silently discards an invalid rule (bare `git` allow),
	// so validate first and report the reason.
	if err := agent.ValidateBashPrefixRule(prefix, agent.PermissionAllow); err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Cannot allow %q: %v", prefix, err)})
		return nil
	}
	if m.permDirty.bashPrefixes == nil {
		m.permDirty.bashPrefixes = make(map[string]string)
	}
	pm.SetBashPrefixRule(prefix, agent.PermissionAllow)
	m.permDirty.bashPrefixes[prefix] = string(agent.PermissionAllow)
	delete(m.permDirty.bashPrefixRemovals, prefix)
	m.persistPermissions()
	msg := fmt.Sprintf("Allowed bash command prefix %q.", prefix)
	if found && existing == agent.PermissionDeny {
		msg = fmt.Sprintf("Allowed bash command prefix %q (replaced its ban).", prefix)
	}
	m.messages = append(m.messages, message{role: roleAssistant, text: msg})
	return nil
}

func runYoloCmd(m *model, args []string) tea.Cmd {
	if m.agent == nil || m.agent.Permissions() == nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: "No permission manager configured."})
		return nil
	}
	mode := m.agent.Permissions().Mode()
	if len(args) == 0 {
		if mode == agent.PermissionModeYOLO {
			m.agent.Permissions().SetMode(agent.PermissionModeNormal)
			mode = agent.PermissionModeNormal
		} else {
			m.agent.Permissions().SetMode(agent.PermissionModeYOLO)
			mode = agent.PermissionModeYOLO
		}
		m.permDirty.mode = true
		m.persistPermissions()
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Permission mode: %s", mode)})
		return nil
	}
	switch strings.ToLower(args[0]) {
	case "on", "true", "yes", "yolo":
		m.agent.Permissions().SetMode(agent.PermissionModeYOLO)
	case "off", "false", "no", "normal":
		m.agent.Permissions().SetMode(agent.PermissionModeNormal)
	case "locked", "lock":
		m.agent.Permissions().SetMode(agent.PermissionModeLocked)
	case "status":
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Permission mode: %s", mode)})
		return nil
	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /yolo [on|off|status]"})
		return nil
	}
	m.permDirty.mode = true
	m.persistPermissions()
	m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Permission mode: %s", m.agent.Permissions().Mode())})
	return nil
}

// runSandboxCmd toggles sandbox permission mode. Sandbox now persists as the
// durable default like any other mode (Decision 2 superseded, see
// persistPermissions). Entering/leaving sandbox does not touch auto-permission
// (unlike YOLO).
func runSandboxCmd(m *model, args []string) tea.Cmd {
	if m.agent == nil || m.agent.Permissions() == nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: "No permission manager configured."})
		return nil
	}
	mode := m.agent.Permissions().Mode()
	if len(args) == 0 {
		if mode == agent.PermissionModeSandbox {
			m.agent.Permissions().SetMode(agent.PermissionModeNormal)
			mode = agent.PermissionModeNormal
		} else {
			m.agent.Permissions().SetMode(agent.PermissionModeSandbox)
			mode = agent.PermissionModeSandbox
		}
		m.permDirty.mode = true
		m.persistPermissions()
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Permission mode: %s", mode)})
		return nil
	}
	switch strings.ToLower(args[0]) {
	case "on", "true", "yes", "sandbox":
		m.agent.Permissions().SetMode(agent.PermissionModeSandbox)
	case "off", "false", "no", "normal":
		m.agent.Permissions().SetMode(agent.PermissionModeNormal)
	case "status":
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Permission mode: %s", mode)})
		return nil
	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /sandbox [on|off|status]"})
		return nil
	}
	m.permDirty.mode = true
	m.persistPermissions()
	m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Permission mode: %s", m.agent.Permissions().Mode())})
	return nil
}

// runAutoShareCmd toggles auto-share-on-start: the desktop app starts the
// tailscale share exposure at boot, so the instance is reachable on your tailnet
// without opening the Share dialog.
//
// Same on|off|status shape as /sandbox and /yolo so the verb is predictable.
// The toggle is read from and written to ocodeconfig; the live exposure is
// unaffected either way (it is created at boot and torn down at shutdown), which
// is why the status line says so instead of implying an immediate change.
func runAutoShareCmd(m *model, args []string) tea.Cmd {
	report := func(state string) {
		verb := "off"
		if state == "on" {
			verb = "on"
		}
		m.messages = append(m.messages, message{role: roleAssistant, skipLLM: true,
			text: fmt.Sprintf("Auto share on start: %s (takes effect on the next launch; other tailnet devices can reach this instance when on)", verb)})
	}

	current := func() bool {
		if m.config != nil {
			return m.config.Ocode.AutoShareOnStart
		}
		// No live config: fall back to disk rather than reporting a false OFF.
		if cfg, err := config.LoadOcodeConfigCopy(); err == nil {
			return cfg.AutoShareOnStart
		}
		return false
	}

	apply := func(want bool) {
		if err := config.SaveAutoShareOnStart(want); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, skipLLM: true,
				text: fmt.Sprintf("Could not save auto-share setting: %v", err)})
			return
		}
		if m.config != nil {
			m.config.Ocode.AutoShareOnStart = want
		}
		if want {
			report("on")
		} else {
			report("off")
		}
	}

	if len(args) == 0 {
		next := !current()
		apply(next)
		return nil
	}
	switch strings.ToLower(args[0]) {
	case "on", "true", "yes", "enable":
		apply(true)
	case "off", "false", "no", "disable":
		apply(false)
	case "status":
		if current() {
			report("on")
		} else {
			report("off")
		}
	default:
		m.messages = append(m.messages, message{role: roleAssistant, skipLLM: true,
			text: "Usage: /auto-share [on|off|status]"})
	}
	return nil
}

func runFakeAgentCmd(m *model, args []string) tea.Cmd {
	presets := agent.HarnessNames()
	current := agent.ActiveHarness()
	if len(args) == 0 || strings.ToLower(args[0]) == "status" {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Harness identity: %s (current active agent; default ocode; options: %s)", current, strings.Join(presets, ", ")), skipLLM: true})
		return nil
	}
	normalized, err := config.NormalizeFakeAgent(args[0])
	if err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Unknown harness %q (want one of: %s)", args[0], strings.Join(presets, ", ")), skipLLM: true})
		return nil
	}
	if _, err := agent.SetActiveHarness(normalized); err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Could not switch harness: %v", err), skipLLM: true})
		return nil
	}
	if err := config.SaveFakeAgent(normalized); err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Harness identity: %s (live for this session, but could not persist: %v)", normalized, err), skipLLM: true})
		return nil
	}
	m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Harness identity: %s (applies to the next LLM request; current active agent)", normalized), skipLLM: true})
	return nil
}

func runSmallModelCmd(m *model, args []string) tea.Cmd {
	return m.handleSmallModelCmd(args)
}

func runSkillsCmd(m *model, args []string) tea.Cmd {
	sub := "list"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	switch sub {
	case "install", "upgrade", "update":
		// I/O-bound: run off the Update goroutine, communicate back via message
		// so model state is only mutated in Update — no data race.
		rest := args[1:]
		return func() tea.Msg {
			return skillsOutputMsg{text: m.runInstaller(sub, rest)}
		}
	default:
		m.handleSkillsCmd(args)
		return nil
	}
}

// runAutoPermissionPromptCmd handles `/permissions auto prompt [status|install|upgrade]`,
// which manages the user-installed copy of the auto-LLM gatekeeper prompt
// addendum (~/.config/opencode/auto-permission-prompt.md) the same way
// `/skills install|upgrade` manages bundled skills: detect missing/outdated/
// custom-modified, and only overwrite a customized file when the user
// explicitly upgrades. Loading never writes to disk — a missing file falls
// back to the embedded bundled body (config.LoadAutoPermissionPromptBody) —
// so this command exists to materialize a disk copy or force an upgrade
// over local edits.
//
// The `edit` subcommand is handled by the caller (runPermissionsCmd) rather
// than here, since opening $EDITOR needs the tea.Cmd / *model plumbing this
// string-returning helper doesn't have — it opens
// auto-permission-prompt.local.md, the user's own addendum appended after
// the bundled prompt (see CustomAutoPermissionPromptFilePath).
func runAutoPermissionPromptCmd(args []string) string {
	sub := "status"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	switch sub {
	case "status":
		status, err := config.GetAutoPermissionPromptStatus()
		if err != nil {
			return fmt.Sprintf("Failed to check auto-permission prompt status: %v", err)
		}
		path, _ := config.AutoPermissionPromptFilePath()
		msg := fmt.Sprintf("Auto-permission prompt addendum: %s\n  path: %s\n  bundled version: %s", status, path, config.BundledAutoPermissionPromptVersion)
		switch status {
		case config.AutoPermissionPromptOutdated:
			msg += "\n  the current bundled rules are served (the stale copy is superseded); run \"/permissions auto prompt upgrade\" to update the installed copy"
		case config.AutoPermissionPromptCustomModified:
			msg += "\n  the custom copy is served verbatim; \"/permissions auto prompt install force\" restores the bundled body"
		}
		return msg
	case "install", "upgrade", "update":
		force := false
		for _, a := range args[1:] {
			if strings.EqualFold(a, "force") {
				force = true
			}
		}
		action, err := config.InstallAutoPermissionPrompt(force)
		if err != nil {
			return fmt.Sprintf("Failed to install auto-permission prompt: %v", err)
		}
		return fmt.Sprintf("Auto-permission prompt addendum: %s.", action)
	default:
		return "Usage: /permissions auto prompt <status|install|upgrade|edit> [force]"
	}
}

func runContextCmd(m *model, args []string) tea.Cmd {
	m.handleContextCmd(args)
	return nil
}

func runCommandsCmd(m *model, args []string) tea.Cmd {
	return func() tea.Msg {
		var b strings.Builder
		b.WriteString("Built-in commands:\n")
		for _, spec := range commandSpecs {
			if spec.help == "" {
				continue
			}
			name := spec.name
			if spec.usage != "" {
				name = spec.usage
			}
			b.WriteString(fmt.Sprintf("  %-22s %s\n", name, spec.help))
		}
		if len(loadedCustomCommands) > 0 {
			b.WriteString("\nCustom commands:\n")
			for _, cmd := range loadedCustomCommands {
				desc := cmd.Description
				if desc == "" {
					desc = "(no description)"
				}
				b.WriteString(fmt.Sprintf("  /%-22s %s\n", cmd.Name, desc))
			}
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: b.String()})
		return nil
	}
}

func runGitHubCmd(m *model, args []string) tea.Cmd {
	return func() tea.Msg {
		if len(args) < 2 {
			var b strings.Builder
			b.WriteString("GitHub commands:\n")
			b.WriteString("  /github pr <owner> <repo> <number>     — Get PR diff and details\n")
			b.WriteString("  /github issue list <owner> <repo> [state] — List issues\n")
			b.WriteString("  /github issue get <owner> <repo> <number> — Get issue details\n")
			b.WriteString("  /github workflow <name>                — Generate workflow (test/lint/build/deploy)\n")
			m.messages = append(m.messages, message{role: roleAssistant, text: b.String()})
			return nil
		}

		action := args[1]
		switch action {
		case "pr":
			if len(args) < 5 {
				return statusMsg{text: "Usage: /github pr <owner> <repo> <number>"}
			}
			owner, repo := args[2], args[3]
			prNum, err := strconv.Atoi(args[4])
			if err != nil {
				return statusMsg{text: "Invalid PR number"}
			}
			return func() tea.Msg {
				pr, err := m.handleGitHubPR(owner, repo, prNum)
				if err != nil {
					return statusMsg{text: fmt.Sprintf("GitHub PR error: %s", err.Error())}
				}
				m.messages = append(m.messages, message{role: roleAssistant, text: pr})
				return nil
			}
		case "issue":
			if len(args) < 3 {
				return statusMsg{text: "Usage: /github issue <list|get> ..."}
			}
			subAction := args[2]
			switch subAction {
			case "list":
				if len(args) < 5 {
					return statusMsg{text: "Usage: /github issue list <owner> <repo> [state]"}
				}
				state := "open"
				if len(args) >= 6 {
					state = args[5]
				}
				return func() tea.Msg {
					result, err := m.handleGitHubIssueList(args[3], args[4], state)
					if err != nil {
						return statusMsg{text: fmt.Sprintf("GitHub issue error: %s", err.Error())}
					}
					m.messages = append(m.messages, message{role: roleAssistant, text: result})
					return nil
				}
			case "get":
				if len(args) < 6 {
					return statusMsg{text: "Usage: /github issue get <owner> <repo> <number>"}
				}
				num, err := strconv.Atoi(args[5])
				if err != nil {
					return statusMsg{text: "Invalid issue number"}
				}
				return func() tea.Msg {
					result, err := m.handleGitHubIssueGet(args[3], args[4], num)
					if err != nil {
						return statusMsg{text: fmt.Sprintf("GitHub issue error: %s", err.Error())}
					}
					m.messages = append(m.messages, message{role: roleAssistant, text: result})
					return nil
				}
			default:
				return statusMsg{text: "Unknown issue action: " + subAction}
			}
		case "workflow":
			if len(args) < 3 {
				return statusMsg{text: "Usage: /github workflow <test|lint|build|deploy>"}
			}
			return func() tea.Msg {
				result := m.handleGitHubWorkflow(args[2])
				m.messages = append(m.messages, message{role: roleAssistant, text: result})
				return nil
			}
		default:
			return statusMsg{text: "Unknown GitHub action: " + action}
		}
	}
}

func runUsageCmd(m *model, args []string) tea.Cmd {
	return m.handleUsageCmd(args)
}

func runEditorModeCmd(m *model, args []string) tea.Cmd {
	return m.handleEditorModeCmd(args)
}

func runReviewCmd(m *model, args []string) tea.Cmd {
	return m.handleReviewCmd(args)
}

func runRemoteControlCmd(m *model, args []string) tea.Cmd {
	return m.handleRemoteControlCmd(args)
}

func runIDECmd(m *model, args []string) tea.Cmd {
	return m.handleIDECmd(args)
}

func maskStatusText(m *model, includeHint bool) string {
	state := "disabled"
	if m.redactionEnabled {
		state = "enabled"
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Secret redaction: %s\n", state))
	b.WriteString(fmt.Sprintf("Scan mode: %s\n", m.redactMode))

	if m.llmScanner != nil {
		state := "active"
		if !m.redactionEnabled {
			state = "inactive (redaction disabled)"
		}
		baseURL := m.llmScanner.BaseURL
		// For local/* models the scanner resolves the live port at scan time;
		// surface that live endpoint in the status so it matches what the
		// scanner actually targets.
		if strings.HasPrefix(m.redactionModel, "local/") {
			if live := discovery.LocalModelBaseURL(m.redactionModel); live != "" {
				baseURL = live
			}
		}
		if len(baseURL) > 40 {
			baseURL = baseURL[:37] + "..."
		}
		b.WriteString(fmt.Sprintf("Tier-2 scanner: %s (model=%s, base_url=%s)", state, m.redactionModel, baseURL))
	} else if m.redactionModel != "" {
		b.WriteString(fmt.Sprintf("Tier-2 scanner: inactive (model=%s, base_url not configured)", m.redactionModel))
	} else {
		b.WriteString("Tier-2 scanner: not configured")
	}

	b.WriteString("\n")
	b.WriteString(maskPIISummary(m))

	if includeHint {
		b.WriteString("\n\nTry: /mask [on|off|status|mode [lenient|full]|model [name]|pii [on|off <group>|none]|list]")
	}
	return b.String()
}

// maskPIISummary renders the opt-in PII groups on one line for the status view.
func maskPIISummary(m *model) string {
	if m.redactionPIIErr != nil {
		return fmt.Sprintf("PII categories: invalid (%v)", m.redactionPIIErr)
	}
	if len(m.redactionPII) == 0 {
		return "PII categories: none"
	}
	names := make([]string, 0, len(m.redactionPII))
	for _, c := range m.redactionPII {
		names = append(names, string(c))
	}
	return "PII categories: " + strings.Join(names, ", ")
}

// maskPIIStatusText lists every group and its state for `/mask pii`.
func maskPIIStatusText(m *model) string {
	enabled := make(map[redact.PIICategory]bool, len(m.redactionPII))
	for _, c := range m.redactionPII {
		enabled[c] = true
	}
	var b strings.Builder
	b.WriteString("PII redaction groups (opt-in; dormant unless redaction is enabled):\n")
	for _, c := range redact.AllPIICategories {
		state := "off"
		if enabled[c] {
			state = "on"
		}
		note := ""
		if c == redact.PIINetwork || c == redact.PIIMoney {
			note = " (high-noise: may mask legitimate code)"
		}
		b.WriteString(fmt.Sprintf("  %s: %s%s\n", c, state, note))
	}
	if m.redactionPIIErr != nil {
		b.WriteString(fmt.Sprintf("\nInvalid configuration: %v", m.redactionPIIErr))
	}
	b.WriteString("\nTry: /mask pii [on|off <group>|none] — high-noise groups are network and money")
	return b.String()
}

func memoryStatusText(m *model, includeHint bool) string {
	enabled := false
	if m.config != nil {
		enabled = m.config.Ocode.MemoryEnabled
	} else if m.agent != nil {
		enabled = m.agent.MemoryEnabled()
	}
	state := "disabled"
	if enabled {
		state = "enabled"
	}

	snap, err := memory.Status(m.workDir)
	if err != nil {
		return fmt.Sprintf("Memory context injection: %s\nError loading memory files: %v", state, err)
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Memory context injection: %s\n", state))
	b.WriteString("\n")
	for _, scope := range []memory.Scope{snap.Project, snap.User, snap.Global} {
		b.WriteString(scope.Name)
		b.WriteString("\n")
		b.WriteString("  Path: ")
		b.WriteString(scope.Path)
		b.WriteString("\n")
		preview := scope.Preview
		if preview == "" {
			if scope.Present {
				preview = "(empty)"
			} else {
				preview = "(not set)"
			}
		}
		b.WriteString("  Preview: ")
		b.WriteString(preview)
		b.WriteString("\n\n")
	}
	b.WriteString("Files:\n")
	for _, path := range []string{
		"internal/memory/memory.go",
		"internal/tui/memory.go",
		"internal/tui/commands.go",
		"internal/config/ocodeconfig.go",
		"skills/ocode-mem/SKILL.md",
	} {
		b.WriteString("  - ")
		b.WriteString(path)
		b.WriteString("\n")
	}
	if includeHint {
		b.WriteString("Try: /mem on|off|status|update [user|project|global] [focus]")
	}
	return strings.TrimRight(b.String(), "\n")
}

func setMemoryEnabled(m *model, enabled bool) error {
	if m.config != nil {
		if err := config.SaveMemoryEnabled(enabled); err != nil {
			return err
		}
		m.config.Ocode.MemoryEnabled = enabled
	}
	if m.agent != nil {
		m.agent.SetMemoryEnabled(enabled)
	}
	return nil
}

func setDocPromptEnabled(m *model, enabled bool) error {
	if m.config != nil {
		if err := config.SaveDocPromptEnabled(enabled); err != nil {
			return err
		}
		m.config.Ocode.DocPromptEnabled = enabled
	}
	if m.agent != nil {
		m.agent.SetDocPromptEnabled(enabled)
	}
	return nil
}

func runMemCmd(m *model, args []string) tea.Cmd {
	if len(args) == 0 {
		m.messages = append(m.messages, message{role: roleAssistant, text: memoryStatusText(m, true)})
		return nil
	}

	switch strings.ToLower(args[0]) {
	case "on", "true", "yes", "enable":
		if err := setMemoryEnabled(m, true); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return nil
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Memory context injection: enabled."})
	case "off", "false", "no", "disable":
		if err := setMemoryEnabled(m, false); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return nil
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Memory context injection: disabled."})
	case "status":
		m.messages = append(m.messages, message{role: roleAssistant, text: memoryStatusText(m, false)})
	case "update":
		prompt, err := buildMemUpdatePrompt(m.workDir, args[1:])
		if err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("/mem update: %v", err)})
			return nil
		}
		if m.agent != nil {
			m.agent.ResetSubagentDispatch()
		}
		m.rerenderTranscriptAndMaybeScroll()
		return m.sendCustomCommandPrompt(prompt)
	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /mem [on|off|status|update [user|project|global] [focus]]"})
	}
	return nil
}

func runMaskCmd(m *model, args []string) tea.Cmd {
	if len(args) == 0 {
		m.messages = append(m.messages, message{role: roleAssistant, text: maskStatusText(m, true)})
		return nil
	}
	switch strings.ToLower(args[0]) {
	case "on", "true", "yes", "enable":
		if err := m.setRedactionEnabled(true); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return nil
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Secret redaction: enabled"})
	case "off", "false", "no", "disable":
		if err := m.setRedactionEnabled(false); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return nil
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Secret redaction: disabled"})
	case "status":
		m.messages = append(m.messages, message{role: roleAssistant, text: maskStatusText(m, false)})
	case "mode":
		// Show or set the redaction mode (lenient/full)
		if len(args) > 1 {
			mode := strings.ToLower(args[1])
			if err := m.setRedactionMode(mode); err != nil {
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
				return nil
			}
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Scan mode: %s", mode)})
		} else {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Current mode: %s\n\n• lenient — LLM scans only when input contains a sensitive keyword or value pattern\n• full — LLM scans every message", m.redactMode)})
		}
	case "model":
		// Show or set the tier-2 scanning model
		if len(args) > 1 {
			// Set model
			resolved := m.resolveMaskModelArg(args[1])
			if err := m.setRedactionModel(resolved); err != nil {
				m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
				return nil
			}
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Tier-2 model: %s", resolved)})
		} else {
			// Open the model picker to select the tier-2 scanning model
			return m.openRedactionModelPicker()
		}
	case "pii":
		m.handleMaskPIICmd(args[1:])
	case "list":
		// List registered secrets, keeping PII entries in their own section.
		if m.redactionRegistry == nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: "No secrets registered in this session."})
		} else if entries := m.redactionRegistry.All(); len(entries) == 0 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "No secrets registered in this session."})
		} else {
			m.messages = append(m.messages, message{role: roleAssistant, text: maskListText(entries)})
		}
	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /mask [on|off|status|mode [lenient|full]|model [name]|pii [on|off <group>|none]|list]"})
	}
	return nil
}

// handleMaskPIICmd implements /mask pii [on|off <group>|none]. Group names are
// validated against the closed set; an invalid name is reported verbatim and
// changes nothing.
func (m *model) handleMaskPIICmd(args []string) {
	sub := ""
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	switch sub {
	case "", "status":
		m.messages = append(m.messages, message{role: roleAssistant, text: maskPIIStatusText(m)})
	case "none":
		if err := m.setRedactionPIICategories(nil); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "PII categories: none"})
	case "on", "off":
		if len(args) < 2 {
			m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /mask pii [on|off <group>|none]"})
			return
		}
		group := strings.ToLower(args[1])
		if err := config.ValidatePIICategories([]string{group}); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return
		}
		want := redact.PIICategory(group)
		// Rebuild in the canonical order so the persisted list is deterministic.
		var cats []redact.PIICategory
		for _, c := range redact.AllPIICategories {
			if c == want {
				if sub == "on" {
					cats = append(cats, c)
				}
				continue
			}
			for _, have := range m.redactionPII {
				if have == c {
					cats = append(cats, c)
					break
				}
			}
		}
		if err := m.setRedactionPIICategories(cats); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: maskPIISummary(m)})
	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /mask pii [on|off <group>|none]"})
	}
}

// maskListText renders /mask list, keeping PII entries (kind "pii:<TYPE>") in
// their own section instead of mixing them into the secrets list.
func maskListText(entries []redact.Entry) string {
	var secrets, pii []redact.Entry
	for _, e := range entries {
		if strings.HasPrefix(e.Kind, "pii:") {
			pii = append(pii, e)
		} else {
			secrets = append(secrets, e)
		}
	}
	var b strings.Builder
	writeSection := func(header string, list []redact.Entry) {
		if len(list) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(fmt.Sprintf("%s (%d):\n", header, len(list)))
		for i, e := range list {
			source := e.Source
			if source == "" {
				source = "(unknown)"
			}
			b.WriteString(fmt.Sprintf("  %d. [%s] %s (source=%s)\n", i+1, e.Kind, redact.MaskedPreview(e.Value), source))
		}
	}
	writeSection("Registered secrets", secrets)
	writeSection("Registered PII", pii)
	return b.String()
}

func runMaxStepCmd(m *model, args []string) tea.Cmd {
	m.handleMaxStepCmd(args)
	return nil
}

func runAgentsCmd(m *model, args []string) tea.Cmd {
	m.handleAgentsCmd(args)
	return nil
}

func runBtwCmd(m *model, args []string) tea.Cmd {
	m.handleBtwCmd(args)
	return nil
}

func runCdCmd(m *model, args []string) tea.Cmd {
	if len(args) == 0 {
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /cd <path> — change the project root directory"})
		return nil
	}
	target := strings.Join(args, " ")
	// Expand ~ to home directory
	if strings.HasPrefix(target, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			target = filepath.Join(home, target[2:])
		}
	}
	// Resolve relative to current workDir
	if !filepath.IsAbs(target) {
		target = filepath.Join(m.workDir, target)
	}
	target = filepath.Clean(target)

	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		m.messages = append(m.messages, message{role: roleAssistant, text: "Error: not a directory: " + target})
		return nil
	}
	if err := os.Chdir(target); err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: "Error: unable to change directory: " + err.Error()})
		return nil
	}

	m.workDir = target
	session.SetWorkDir(target)
	// Re-register skills for the new root (project-local + Kaizen stack gate).
	m.refreshCustomCommands()
	m.files = newFilesModel(target)
	var initDiffCmd tea.Cmd
	m.git, initDiffCmd = newGitModel(target)
	m.git.SetLogger(func(kind DebugEntryKind, msg string) {
		DebugLog.Append(DebugEntry{Kind: kind, Message: msg})
	})
	if m.config != nil {
		editor := config.ResolveEditor(&m.config.Ocode)
		editorMode := m.config.Ocode.EditorMode
		m.files.SetEditor(editor)
		m.files.SetEditorMode(editorMode)
		m.files.SetEditorOpener(m.secretEditorOpener(editor, editorMode))
		m.git.SetEditor(editor)
		m.git.SetEditorOpener(m.secretEditorOpener(editor, editorMode))
		m.git.generateCommitMsg = m.makeCommitMsgGenerator(m.config)
	}
	m.files.SetSaveEditor(config.SaveEditor)
	if m.agent != nil && m.agent.Permissions() != nil {
		m.agent.Permissions().SetWorkDir(target)
	}
	// Update the agent's workDir so the environment prompt reflects the change
	if m.agent != nil {
		m.agent.SetWorkDir(target)
	}
	// SetWorkDir cleared the chat's folder. Re-apply the stored one when it still
	// lies inside the new root; otherwise settle drops it and says so.
	m.applyChatFolder(m.agent)
	m.messages = append(m.messages, message{role: roleAssistant, text: "Project root changed to: " + target})
	return initDiffCmd
}

// runAddDirCmd adds a directory to extra_allowed_paths so the agent can read
// and write files under that directory without re-prompting.
func runAddDirCmd(m *model, args []string) tea.Cmd {
	return m.handleAddDirCmd(args)
}

// runUploadCmd shows the configured upload directory when invoked with no
// args, or sets a new upload directory (the same path used by /api/uploads).
// Mirrors the layout used by runEditorCmd: a one-line status read followed by
// a load-modify-write SaveXxx that preserves any other config fields that

// might be on disk.
func runUploadCmd(m *model, args []string) tea.Cmd {
	effective := func() string {
		if m.config != nil && m.config.Ocode.UploadDir != "" {
			return m.config.Ocode.UploadDir
		}
		return filepath.Join(m.workDir, ".ocode", "uploads")
	}

	if len(args) == 0 {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Upload directory: %s", effective())})
		return nil
	}

	target := strings.Join(args, " ")
	// Expand ~ to home directory
	if strings.HasPrefix(target, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			target = filepath.Join(home, target[2:])
		}
	}
	// Resolve relative paths against the current workDir so a /upload ./foo
	// means "relative to the project root", matching /cd's behaviour.
	if !filepath.IsAbs(target) {
		target = filepath.Join(m.workDir, target)
	}
	target = filepath.Clean(target)

	if err := os.MkdirAll(target, 0o755); err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to create upload directory: %v", err)})
		return nil
	}

	if m.config != nil && m.config.Ocode.UploadDir == target {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Upload directory already set to: %s", target)})
		return nil
	}

	if err := config.SaveUploadDir(target); err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Failed to save upload directory: %v", err)})
		return nil
	}
	if m.config != nil {
		m.config.Ocode.UploadDir = target
	}
	m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Upload directory set to: %s", target)})
	return nil
}

func runPathsCmd(m *model, args []string) tea.Cmd {
	activeOpenCodePath := ""
	if m.config != nil {
		if p, err := m.config.ActiveConfigPath(); err == nil {
			activeOpenCodePath = p
		}
	}
	extraPaths, uploadDir := []string(nil), ""
	if m.config != nil {
		extraPaths = m.config.Ocode.ExtraAllowedPaths
		uploadDir = m.config.Ocode.UploadDir
	}
	m.messages = append(m.messages, message{role: roleAssistant, text: commandctx.PathsInfo(m.workDir, extraPaths, uploadDir, activeOpenCodePath)})
	return nil
}

// runOrchestrateCmd is never reached: handleCommand rewrites /orchestrate to
// /orchestrator before lookupCommand. The table entry exists for /help and
// autocomplete, so the guard reports a broken route instead of panicking.
func runOrchestrateCmd(m *model, args []string) tea.Cmd {
	m.messages = append(m.messages, message{role: roleAssistant, text: "/orchestrate was not rewritten to /orchestrator; this is a routing bug."})
	return nil
}

func runAutoContinueCmd(m *model, args []string) tea.Cmd {
	if len(args) == 0 {
		m.messages = append(m.messages, message{role: roleAssistant, text: autoContinueStatusText(m)})
		return nil
	}
	switch strings.ToLower(args[0]) {
	case "model":
		return m.handleAutoContinueModelSub(args[1:])
	case "on", "true", "yes", "enable":
		if err := config.SaveAutoContinueEnabled(true); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return nil
		}
		m.autoContinueEnabled = true
		if m.config != nil {
			m.config.Ocode.AutoContinueEnabled = true
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Auto-continue: enabled — a turn cut off by /max-step will auto-resume (up to " + strconv.Itoa(autoContinueMaxChain) + " times in a row, reset on your next message)."})
	case "off", "false", "no", "disable":
		if err := config.SaveAutoContinueEnabled(false); err != nil {
			m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
			return nil
		}
		m.autoContinueEnabled = false
		if m.config != nil {
			m.config.Ocode.AutoContinueEnabled = false
		}
		m.messages = append(m.messages, message{role: roleAssistant, text: "Auto-continue: disabled"})
	case "status":
		m.messages = append(m.messages, message{role: roleAssistant, text: autoContinueStatusText(m)})
	default:
		m.messages = append(m.messages, message{role: roleAssistant, text: "Usage: /autocontinue [on|off|status|model [name]]"})
	}
	return nil
}

// runGoalCmd sets, shows or clears the session's /goal condition. Setting one
// starts a turn with the kickoff prompt; the judge then runs after every turn.
func runGoalCmd(m *model, args []string) tea.Cmd {
	if m.agent == nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: "Error: no agent configured"})
		return nil
	}
	if len(args) == 0 {
		m.messages = append(m.messages, message{role: roleAssistant, text: m.agent.GoalStatusText()})
		return nil
	}
	if len(args) == 1 && isGoalClearVerb(args[0]) {
		m.agent.ClearGoal()
		m.goalGen++
		m.goalResumePending = false
		m.messages = append(m.messages, message{role: roleAssistant, text: "Goal cleared."})
		m.saveSession()
		return nil
	}
	if err := m.agent.SetGoal(strings.Join(args, " ")); err != nil {
		m.messages = append(m.messages, message{role: roleAssistant, text: fmt.Sprintf("Error: %v", err)})
		return nil
	}
	m.goalGen++
	m.goalResumePending = false
	m.messages = append(m.messages, message{role: roleAssistant, text: hintStyle.Render("◎ goal set — evaluating after every turn"), transient: true})
	kickoff := m.agent.GoalKickoffPrompt()
	m.messages = append(m.messages, message{role: roleUser, text: kickoff, raw: &agent.Message{Role: "user", Content: kickoff}})
	m.rerenderTranscriptAndMaybeScroll()
	m.saveSession()
	return m.askAgent()
}

// isGoalClearVerb reports whether a lone /goal argument clears the goal rather
// than naming a new condition.
func isGoalClearVerb(s string) bool {
	switch strings.ToLower(s) {
	case "clear", "stop", "off", "reset", "none", "cancel":
		return true
	}
	return false
}

func autoContinueStatusText(m *model) string {
	state := "disabled"
	if m.autoContinueEnabled {
		state = "enabled"
	}
	judgeModel := "(none — StepLimitHit only)"
	if m.config != nil && m.config.Ocode.AutoContinueModel != "" {
		judgeModel = m.config.Ocode.AutoContinueModel
	}
	judgeKind := ""
	if backend := agent.DecisionBackendName(judgeModel); backend != "" {
		judgeKind = fmt.Sprintf("\nJudge kind: %s (decision-only triage — the transcript tail travels as structured state and the model answers a typed continue/end choice; no chat call is made)", backend)
	}
	return fmt.Sprintf("Auto-continue: %s (chain so far this session: %d/%d)\nJudge model: %s%s\n\n"+
		"When enabled, any turn cut off by the /max-step cap — not just /orchestrate — is automatically resumed with a \"continue\" prompt, general-purpose across whatever command or task is running (including /rc web and headless server turns). "+
		"If a judge model is set (see /autocontinue model), it's also asked to check replies that did NOT hit /max-step but might still look interrupted. Capped at %d consecutive auto-fires and reset whenever you send a new message, so a stuck local model can't loop forever. "+
		"Structured question prompts (the question tool) can be answered on your behalf when the transcript already settles the answer; anything the user has not stated, or anything destructive, is left to you.",
		state, m.autoContinueCount, autoContinueMaxChain, judgeModel, judgeKind, autoContinueMaxChain)
}

func runDiscoverCmd(m *model, args []string) tea.Cmd {
	return m.handleDiscoverCmd(args)
}

func runLocalModelCmd(m *model, args []string) tea.Cmd {
	return m.handleLocalModelCmd(args)
}

func runLocalServerCmd(m *model, args []string) tea.Cmd {
	return m.handleLocalServerCmd(args)
}

func runDocsCmd(m *model, args []string) tea.Cmd {
	return m.handleDocsCmd(args)
}

func runOcrCmd(m *model, args []string) tea.Cmd {
	return m.handleOcrCmd(args)
}

func runComputerCmd(m *model, args []string) tea.Cmd {
	return m.handleComputerCmd(args)
}

func runExplorerModelCmd(m *model, args []string) tea.Cmd {
	return m.handleExplorerModelCmd(args)
}

func runContextModelCmd(m *model, args []string) tea.Cmd {
	return m.handleContextModelCmd(args)
}

func runImageCmd(m *model, args []string) tea.Cmd {
	return m.handleImageCmd(args)
}

func runVideoCmd(m *model, args []string) tea.Cmd {
	return m.handleVideoCmd(args)
}

func runAudioCmd(m *model, args []string) tea.Cmd {
	return m.handleAudioCmd(args)
}
